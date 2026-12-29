import AVFoundation
import Mobilecore
import Speech
import SwiftUI

/// Dictation recognition language, switchable right on the dictation card.
enum VoiceLanguage: String, CaseIterable, Equatable {
    case zhHans = "zh-CN"
    case enUS = "en-US"

    var title: String {
        switch self {
        case .zhHans: return "简体中文"
        case .enUS: return "English"
        }
    }

    var next: VoiceLanguage { self == .zhHans ? .enUS : .zhHans }

    static var saved: VoiceLanguage {
        get {
            if let raw = UserDefaults.standard.string(forKey: "voiceLanguage"),
               let lang = VoiceLanguage(rawValue: raw) {
                return lang
            }
            let first = Locale.preferredLanguages.first?.lowercased() ?? ""
            return first.hasPrefix("en") ? .enUS : .zhHans
        }
        set {
            UserDefaults.standard.set(newValue.rawValue, forKey: "voiceLanguage")
        }
    }
}

/// 对 agent 说话 / 听写: live speech-to-text into the focused computer window, SSH, or draft,
/// or raw audio recording when a terminal agent can hear directly (Codex).
@MainActor
final class VoiceInput: NSObject, ObservableObject {
    enum Target: Equatable {
        case agent(TermSession)
        case ssh
        case draft
        /// submit: press Enter after it. toggleAppID: an AI IDE window where the user can toggle
        /// between type-only (safe around code editors) and one-tap auto-submit ("直发").
        case window(UInt32, submit: Bool, toggleAppID: String? = nil)
    }

    static func autoSubmit(for app: AppEntry) -> Bool {
        let key = "voiceAutoSubmit.\(app.id)"
        if UserDefaults.standard.object(forKey: key) != nil {
            return UserDefaults.standard.bool(forKey: key)
        }
        return app.effectiveWindowVoice == "submit"
    }

    static func setAutoSubmit(_ on: Bool, for appID: String) {
        UserDefaults.standard.set(on, forKey: "voiceAutoSubmit.\(appID)")
    }

    enum Phase: Equatable {
        case idle
        case recording(since: Date)
        case working(String)
        case sent(String)
        /// Typed into a local draft (e.g. SkydiveBar).
        case typed(String)
        /// Kept for compatibility; window dictation now inserts directly without confirmation.
        case unsure(String)
        case failed(String, canRetry: Bool)
    }

    @Published private(set) var phase = Phase.idle
    /// Live recognized words while listening.
    @Published private(set) var heard = ""
    /// Normalized microphone input level (0...1) for the listening indicator.
    @Published private(set) var level: Float = 0
    @Published var language: VoiceLanguage = .saved

    /// Long enough for any request; raw recording stops and is kept, to send or drop.
    private static let longest: TimeInterval = 300

    private var recorder: AVAudioRecorder?
    private var file: URL?
    private var engine: AVAudioEngine?
    private var liveRequest: SFSpeechAudioBufferRecognitionRequest?
    private var liveTask: SFSpeechRecognitionTask?
    private var liveFinal: String?
    private var liveDone: CheckedContinuation<String, Never>?
    private var liveGeneration: UInt64 = 0
    private var lastLevelTick: CFTimeInterval = 0

    private var starting: Task<Void, Never>?
    /// What was said, once made into text: trying again needn't listen again.
    private var text: String?
    private weak var model: AppModel?
    private var sending: Task<Void, Never>?
    private var usingRawAudio = false

    func start(_ model: AppModel, rawAudio: Bool = false) {
        self.model = model
        self.usingRawAudio = rawAudio
        guard starting == nil else { return }
        switch phase {
        case .recording, .working: return
        default: break
        }
        dropAll()
        #if DEBUG
        if ProcessInfo.processInfo.environment["ANYREMOTE_VOICE_FILE"] != nil { // sent in place of a recording
            phase = .recording(since: Date())
            return
        }
        #endif
        starting = Task {
            defer { starting = nil }
            let granted = await AVAudioApplication.requestRecordPermission()
            guard !Task.isCancelled else { return }
            guard granted else {
                phase = .failed("没有麦克风权限，请在系统设置里打开", canRetry: false)
                return
            }
            if !rawAudio {
                let speechStatus = await withCheckedContinuation { c in
                    SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0) }
                }
                guard !Task.isCancelled else { return }
                guard speechStatus == .authorized else {
                    phase = .failed("没有语音识别权限，请在系统设置里打开", canRetry: false)
                    return
                }
            }
            await model.startListening()
            guard !Task.isCancelled else { model.stopListening(); return }
            do {
                if rawAudio {
                    try startRawRecorder()
                } else {
                    try startLiveRecognition()
                }
                phase = .recording(since: Date())
                UIImpactFeedbackGenerator(style: .medium).impactOccurred()
            } catch {
                stopAudioCapture()
                endSession()
                phase = .failed(error.localizedDescription, canRetry: false)
            }
        }
    }

    func switchLanguage() {
        let next = language.next
        language = next
        VoiceLanguage.saved = next
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        if case .recording = phase, !usingRawAudio, let model {
            stopAudioCapture()
            heard = ""
            liveFinal = nil
            text = nil
            level = 0
            do {
                try startLiveRecognition()
            } catch {
                stopAudioCapture()
                endSession()
                phase = .failed(error.localizedDescription, canRetry: false)
                _ = model
            }
        }
    }

    private func startRawRecorder() throws {
        let s = AVAudioSession.sharedInstance()
        try s.setCategory(.playAndRecord, mode: .default, options: [.duckOthers, .defaultToSpeaker, .allowBluetoothHFP])
        try s.setActive(true)
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("voice-\(UUID().uuidString).m4a")
        let r = try AVAudioRecorder(url: url, settings: [
            AVFormatIDKey: kAudioFormatMPEG4AAC,
            AVSampleRateKey: 24000,
            AVNumberOfChannelsKey: 1,
            AVEncoderBitRateKey: 32000,
        ])
        guard r.record(forDuration: Self.longest) else { throw Failure("麦克风现在用不了") }
        recorder = r
        file = url
    }

    private func startLiveRecognition() throws {
        let locale = Locale(identifier: language.rawValue)
        let recognizer = SFSpeechRecognizer(locale: locale) ?? SFSpeechRecognizer()
        guard let recognizer, recognizer.isAvailable else {
            throw Failure("语音识别现在用不了，稍后再试")
        }
        let s = AVAudioSession.sharedInstance()
        try s.setCategory(.playAndRecord, mode: .measurement, options: [.duckOthers, .defaultToSpeaker, .allowBluetoothHFP])
        try s.setActive(true, options: .notifyOthersOnDeactivation)

        let eng = AVAudioEngine()
        let req = SFSpeechAudioBufferRecognitionRequest()
        req.shouldReportPartialResults = true
        req.addsPunctuation = true
        if recognizer.supportsOnDeviceRecognition {
            req.requiresOnDeviceRecognition = true
        }

        let input = eng.inputNode
        let format = input.outputFormat(forBus: 0)
        guard format.sampleRate > 0, format.channelCount > 0 else {
            throw Failure("麦克风现在用不了")
        }

        liveGeneration &+= 1
        let gen = liveGeneration
        liveFinal = nil
        heard = ""
        level = 0

        input.removeTap(onBus: 0)
        input.installTap(onBus: 0, bufferSize: 1024, format: format) { [weak self, weak req] buffer, _ in
            req?.append(buffer)
            guard let ch = buffer.floatChannelData?[0] else { return }
            let count = Int(buffer.frameLength)
            guard count > 0 else { return }
            var sum: Float = 0
            for i in 0..<count {
                let v = ch[i]
                sum += v * v
            }
            let rms = sqrt(sum / Float(count))
            // Map typical speech RMS (~0.005..0.15) to 0...1.
            let norm = min(max((rms - 0.004) / 0.11, 0), 1)
            let now = CACurrentMediaTime()
            Task { @MainActor [weak self] in
                guard let self, self.liveGeneration == gen else { return }
                if now - self.lastLevelTick >= 0.05 {
                    self.lastLevelTick = now
                    self.level = self.level * 0.45 + norm * 0.55
                }
            }
        }

        eng.prepare()
        try eng.start()
        engine = eng
        liveRequest = req

        liveTask = recognizer.recognitionTask(with: req) { [weak self] result, error in
            Task { @MainActor [weak self] in
                guard let self, self.liveGeneration == gen else { return }
                if let result {
                    let transcript = result.bestTranscription.formattedString.trimmingCharacters(in: .whitespacesAndNewlines)
                    if !transcript.isEmpty {
                        self.heard = transcript
                    }
                    if result.isFinal {
                        let finalWords = transcript.isEmpty ? self.heard : transcript
                        self.liveFinal = finalWords
                        self.resolveLiveDone(finalWords)
                    }
                }
                if error != nil {
                    let fallback = self.heard.trimmingCharacters(in: .whitespacesAndNewlines)
                    self.liveFinal = fallback
                    self.resolveLiveDone(fallback)
                }
            }
        }
    }

    private func resolveLiveDone(_ value: String) {
        if let c = liveDone {
            liveDone = nil
            c.resume(returning: value)
        }
    }

    private func stopAudioCapture() {
        liveGeneration &+= 1
        if let eng = engine {
            eng.inputNode.removeTap(onBus: 0)
            eng.stop()
            engine = nil
        }
        liveRequest?.endAudio()
        liveRequest = nil
        liveTask?.cancel()
        liveTask = nil
        resolveLiveDone(heard)
        if let r = recorder {
            r.stop()
            recorder = nil
        }
        level = 0
    }

    func cancel() {
        starting?.cancel()
        sending?.cancel() // nothing is typed or sent after this
        sending = nil
        stopAudioCapture()
        endSession()
        dropAll()
        phase = .idle
    }

    /// Leaving the terminal or the app: the microphone goes off, and nothing half said is sent.
    func cancelRecording() {
        if starting != nil { cancel() }
        if case .recording = phase { cancel() }
    }

    /// Ends the recording and sends/inserts it immediately without secondary confirmation.
    func send(to target: Target, core: MobilecoreCore?, force: Bool = true) {
        if case .working = phase { return }
        let fresh = isRecording

        // Stop raw recorder if active.
        if let r = recorder {
            r.stop()
            recorder = nil
            endSession()
        }

        // Handle DEBUG test file override.
        #if DEBUG
        if fresh, let path = ProcessInfo.processInfo.environment["ANYREMOTE_VOICE_FILE"] {
            dropFile()
            let copy = FileManager.default.temporaryDirectory.appendingPathComponent("voice-\(UUID().uuidString).m4a")
            try? FileManager.default.copyItem(atPath: path, toPath: copy.path)
            file = copy
        }
        #endif

        // Live speech recognition path.
        if engine != nil || liveRequest != nil || (file == nil && (text != nil || !heard.isEmpty)) {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            let eng = engine
            let req = liveRequest
            engine = nil
            liveRequest = nil
            level = 0
            if let eng {
                eng.inputNode.removeTap(onBus: 0)
                eng.stop()
            }
            endSession()

            sending = Task {
                do {
                    let said: String
                    if let cached = self.text, !cached.isEmpty {
                        said = cached
                    } else if let req {
                        phase = .working("正在识别…")
                        req.endAudio()
                        let awaited = await waitForLiveFinal(timeout: 0.7)
                        liveTask?.cancel()
                        liveTask = nil
                        let clean = awaited.trimmingCharacters(in: .whitespacesAndNewlines)
                        guard !clean.isEmpty else { throw Failure("没听到说话") }
                        said = clean
                    } else {
                        let clean = heard.trimmingCharacters(in: .whitespacesAndNewlines)
                        guard !clean.isEmpty else { throw Failure("没听到说话") }
                        said = clean
                    }
                    try Task.checkCancellation()
                    self.text = said
                    try await dispatch(text: said, to: target, core: core, force: force)
                } catch {
                    guard !Task.isCancelled else { return }
                    phase = .failed(error.localizedDescription, canRetry: text != nil)
                }
            }
            return
        }

        // Raw audio file path (Codex / DEBUG file).
        guard let file, let core else {
            phase = .failed("没听到说话", canRetry: false)
            return
        }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        sending = Task {
            do {
                if case .agent(let session) = target {
                    var heardAudio = false
                    if session.voice == .audio, text == nil {
                        phase = .working("正在发送…")
                        heardAudio = try await Task.detached {
                            var ok: ObjCBool = false
                            try core.sendVoice(session.sessionID, path: file.path, ret0_: &ok)
                            return ok.boolValue
                        }.value
                        try Task.checkCancellation()
                    }
                    if heardAudio {
                        phase = .sent("已发送语音")
                        await finish()
                        return
                    }
                }
                let said = try await words(file)
                try await dispatch(text: said, to: target, core: core, force: force)
            } catch {
                guard !Task.isCancelled else { return }
                phase = .failed(error.localizedDescription, canRetry: true)
            }
        }
    }

    private func waitForLiveFinal(timeout: TimeInterval) async -> String {
        if let f = liveFinal, !f.isEmpty { return f }
        return await withCheckedContinuation { cont in
            self.liveDone = cont
            let gen = self.liveGeneration
            Task { @MainActor [weak self] in
                try? await Task.sleep(for: .seconds(timeout))
                guard let self, self.liveGeneration == gen else { return }
                self.resolveLiveDone(self.heard)
            }
        }
    }

    private func dispatch(text said: String, to target: Target, core: MobilecoreCore?, force: Bool) async throws {
        if case .draft = target {
            dropAll()
            phase = .typed(said)
            return
        }
        guard let core else { throw Failure("还没有连接电脑") }
        switch target {
        case .window(let id, let submit, _):
            phase = .working(submit ? "正在发送…" : "正在填入…")
            let done: String = try await Task.detached {
                var err: NSError?
                let r = core.sendVoice(toWindow: Int64(id), text: said, submit: submit, force: force, error: &err)
                if let err { throw err }
                return r
            }.value
            try Task.checkCancellation()
            if done == "unsure" && !force {
                phase = .unsure(said)
            } else {
                phase = .sent(said)
                await finish()
            }
        case .ssh:
            phase = .working("正在发送…")
            try await Task.detached { try core.sendSSHVoiceText(said) }.value
            try Task.checkCancellation()
            phase = .sent(said)
            await finish()
        case .agent(let session):
            phase = .working("正在发送…")
            try await Task.detached { try core.sendVoiceText(session.sessionID, text: said) }.value
            try Task.checkCancellation()
            phase = .sent(said)
            await finish()
        case .draft:
            break
        }
    }

    private var isRecording: Bool { if case .recording = phase { true } else { false } }

    private func words(_ file: URL) async throws -> String {
        if let text { return text }
        phase = .working("正在转成文字…")
        let t = try await Self.transcribe(file, locale: Locale(identifier: language.rawValue))
        try Task.checkCancellation()
        text = t
        return t
    }

    /// What was typed is sent (its Enter pressed): the bar goes.
    func typedSent() { if case .typed(let t) = phase { phase = .sent(t); Task { await finish() } } }

    private func finish() async {
        dropAll()
        let shown = phase
        try? await Task.sleep(for: .seconds(1.6))
        if !Task.isCancelled, phase == shown { phase = .idle }
    }

    private func endSession() {
        try? AVAudioSession.sharedInstance().setActive(false, options: [.notifyOthersOnDeactivation])
        model?.stopListening()
    }

    private func dropFile() {
        if let file { try? FileManager.default.removeItem(at: file) }
        file = nil
    }

    private func dropAll() {
        dropFile()
        text = nil
        heard = ""
        liveFinal = nil
        level = 0
    }

    // MARK: File speech-to-text fallback (used for raw audio fallback / DEBUG)

    private struct Failure: LocalizedError {
        let errorDescription: String?
        init(_ s: String) { errorDescription = s }
    }

    /// One recognition, answered once: by the recognizer, the time limit or a cancel.
    private final class Recognition: @unchecked Sendable {
        private let lock = NSLock()
        private var waiting: CheckedContinuation<String, Error>?
        private var ended: Result<String, Error>?
        var task: SFSpeechRecognitionTask?

        func begin(_ c: CheckedContinuation<String, Error>) {
            lock.lock()
            let r = ended
            if r == nil { waiting = c }
            lock.unlock()
            if let r { c.resume(with: r) }
        }

        func end(_ r: Result<String, Error>) {
            lock.lock()
            let first = ended == nil
            if first { ended = r }
            let c = waiting
            waiting = nil
            lock.unlock()
            c?.resume(with: r)
            if first, case .failure = r { task?.cancel() }
        }
    }

    private static func transcribe(_ url: URL, locale: Locale) async throws -> String {
        let status = await withCheckedContinuation { c in
            SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0) }
        }
        guard status == .authorized else { throw Failure("没有语音识别权限，请在系统设置里打开") }
        guard let recognizer = SFSpeechRecognizer(locale: locale) ?? SFSpeechRecognizer(), recognizer.isAvailable else {
            throw Failure("语音识别现在用不了，稍后再试")
        }
        let request = SFSpeechURLRecognitionRequest(url: url)
        request.shouldReportPartialResults = false
        request.addsPunctuation = true
        request.requiresOnDeviceRecognition = recognizer.supportsOnDeviceRecognition
        let job = Recognition()
        let limit = Task {
            try await Task.sleep(for: .seconds(60))
            job.end(.failure(Failure("转文字太久了，再试一次")))
        }
        defer { limit.cancel() }
        let text = try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { c in
                job.begin(c)
                job.task = recognizer.recognitionTask(with: request) { result, error in
                    if let result, result.isFinal {
                        job.end(.success(result.bestTranscription.formattedString))
                    } else if let error {
                        let e = error as NSError
                        job.end(.failure(e.code == 1110 ? Failure("没听到说话") : Failure("没能转成文字：\(e.localizedDescription)")))
                    }
                }
            }
        } onCancel: {
            job.end(.failure(CancellationError()))
        }
        let said = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !said.isEmpty else { throw Failure("没听到说话") }
        return said
    }
}

/// Inline dictation bar shown in the bottom bar slot while dictating.
/// Tapping Stop immediately inserts without secondary confirmation.
struct DictationBar: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var voice: VoiceInput
    let target: VoiceInput.Target
    var onToggleAutoSubmit: () -> Void = {}

    private var toggleApp: (id: String, submit: Bool)? {
        if case .window(_, let submit, let appID?) = target { return (appID, submit) }
        return nil
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            switch voice.phase {
            case .idle:
                EmptyView()

            case .recording:
                HStack(alignment: .top, spacing: 12) {
                    Text(voice.heard.isEmpty ? "正在听…" : voice.heard)
                        .font(.system(size: 16, weight: .medium))
                        .foregroundStyle(voice.heard.isEmpty ? .white.opacity(0.62) : .white)
                        .lineLimit(3)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    ListeningDots(level: voice.level)
                        .padding(.top, 6)
                }
                HStack(spacing: 10) {
                    circleButton("取消", "xmark", fill: .white.opacity(0.16), foreground: .white) {
                        voice.cancel()
                    }
                    stopButton {
                        voice.send(to: target, core: model.core, force: true)
                    }
                    Button {
                        voice.switchLanguage()
                    } label: {
                        Text(voice.language.title)
                            .font(.system(size: 15, weight: .medium))
                            .foregroundStyle(.white)
                            .padding(.horizontal, 16)
                            .frame(height: 44)
                            .background(.white.opacity(0.16), in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("切换识别语言，当前\(voice.language.title)")
                    if let t = toggleApp {
                        Button {
                            VoiceInput.setAutoSubmit(!t.submit, for: t.id)
                            onToggleAutoSubmit()
                        } label: {
                            Text(t.submit ? "直发" : "仅填")
                                .font(.system(size: 13, weight: .semibold))
                                .foregroundStyle(.white)
                                .padding(.horizontal, 12)
                                .frame(height: 44)
                                .background(t.submit ? Color.accentColor.opacity(0.75) : .white.opacity(0.14), in: Capsule())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(t.submit ? "已开启自动回车发送，点击改为仅填入" : "当前仅填入文字，点击开启自动回车发送")
                    }
                    Spacer(minLength: 0)
                }

            case .working(let what):
                HStack(spacing: 12) {
                    ProgressView().tint(.white)
                    Text(what)
                        .font(.system(size: 15, weight: .medium))
                        .foregroundStyle(.white)
                    Spacer(minLength: 0)
                    circleButton("取消", "xmark", fill: .white.opacity(0.16), foreground: .white) {
                        voice.cancel()
                    }
                }

            case .sent(let what):
                HStack(spacing: 10) {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 18, weight: .semibold))
                        .foregroundStyle(.green)
                    Text(what)
                        .font(.system(size: 15, weight: .medium))
                        .foregroundStyle(.white)
                        .lineLimit(2)
                    Spacer(minLength: 0)
                }

            case .typed(let what):
                HStack(spacing: 10) {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 18, weight: .semibold))
                        .foregroundStyle(.green)
                    Text(what)
                        .font(.system(size: 15, weight: .medium))
                        .foregroundStyle(.white)
                        .lineLimit(2)
                    Spacer(minLength: 0)
                }

            case .unsure(let what):
                HStack(spacing: 10) {
                    Text(what).font(.footnote).foregroundStyle(.white).lineLimit(2)
                    Spacer(minLength: 0)
                    circleButton("取消", "xmark", fill: .white.opacity(0.16), foreground: .white) { voice.cancel() }
                }

            case .failed(let why, let canRetry):
                Text(why)
                    .font(.system(size: 14, weight: .medium))
                    .foregroundStyle(.white.opacity(0.9))
                    .lineLimit(2)
                HStack(spacing: 10) {
                    circleButton("取消", "xmark", fill: .white.opacity(0.16), foreground: .white) {
                        voice.cancel()
                    }
                    if canRetry {
                        circleButton("重试", "arrow.clockwise", fill: .white.opacity(0.16), foreground: .white) {
                            voice.send(to: target, core: model.core, force: true)
                        }
                    }
                    Button {
                        voice.start(model)
                    } label: {
                        Label("再说一次", systemImage: "mic.fill")
                            .font(.system(size: 14, weight: .semibold))
                            .foregroundStyle(.white)
                            .padding(.horizontal, 16)
                            .frame(height: 44)
                            .background(Color.accentColor.opacity(0.85), in: Capsule())
                    }
                    .buttonStyle(.plain)
                    Spacer(minLength: 0)
                }
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity)
        .background(Color.black)
    }

    private func circleButton(_ label: String, _ symbol: String, fill: Color, foreground: Color, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(foreground)
                .frame(width: 44, height: 44)
                .background(fill, in: Circle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }

    private func stopButton(action: @escaping () -> Void) -> some View {
        Button(action: action) {
            ZStack {
                Circle()
                    .fill(Color.accentColor.opacity(0.28))
                    .frame(width: 44, height: 44)
                RoundedRectangle(cornerRadius: 3.5, style: .continuous)
                    .fill(Color.accentColor)
                    .frame(width: 14, height: 14)
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel("完成听写并填入")
    }
}

/// Seven animated dots that respond to live microphone amplitude.
private struct ListeningDots: View {
    let level: Float
    private let weights: [CGFloat] = [0.45, 0.7, 0.9, 1.0, 0.85, 0.65, 0.45]

    var body: some View {
        HStack(spacing: 4) {
            ForEach(0..<weights.count, id: \.self) { i in
                let active = CGFloat(level) * weights[i]
                Capsule()
                    .fill(Color.accentColor)
                    .frame(width: 4.5, height: 5 + active * 14)
                    .opacity(0.55 + Double(active) * 0.45)
            }
        }
        .frame(height: 20, alignment: .center)
        .animation(.easeOut(duration: 0.1), value: level)
    }
}

/// The bar under an agent's terminal or SSH: tap to speak, tap again to send.
struct VoiceBar: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var voice: VoiceInput
    let target: VoiceInput.Target
    /// Presses Enter in the window what was said was typed into.
    var pressEnter: () -> Void = {}
    /// Notifies StreamView when the per-app auto-submit toggle changes.
    var onToggleAutoSubmit: () -> Void = {}

    private var toWindow: Bool { if case .window(_, submit: false, _) = target { true } else { false } }
    private var toggleApp: (id: String, submit: Bool)? {
        if case .window(_, let submit, let appID?) = target { return (appID, submit) }
        return nil
    }

    var body: some View {
        HStack(spacing: 10) {
            switch voice.phase {
            case .idle:
                main("说话", "mic.fill", tint: .white.opacity(0.16)) { voice.start(model) }
            case .recording(let since):
                side("取消", "xmark") { voice.cancel() }
                Button { send() } label: {
                    HStack(spacing: 10) {
                        Image(systemName: "waveform").symbolEffect(.variableColor.iterative)
                        if !voice.heard.isEmpty {
                            Text(voice.heard).lineLimit(1)
                        } else {
                            Text(since, style: .timer).monospacedDigit()
                            Text(toWindow ? "点一下填入" : "点一下发送")
                        }
                    }
                    .barLabel(tint: .red)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(toWindow ? "填入" : "发送")
                if let t = toggleApp {
                    autoToggleButton(t.id, isOn: t.submit)
                }
            case .working(let what):
                side("取消", "xmark") { voice.cancel() }
                HStack(spacing: 10) {
                    ProgressView().tint(.white)
                    Text(what)
                }
                .barLabel(tint: .white.opacity(0.1))
            case .sent(let what):
                Button { voice.start(model) } label: {
                    Label(what, systemImage: "checkmark.circle.fill").lineLimit(1).barLabel(tint: .green.opacity(0.45))
                }
                .buttonStyle(.plain)
            case .typed(let what):
                side("完成", "xmark") { voice.cancel() }
                Text(what).font(.footnote).lineLimit(2).foregroundStyle(.white).frame(maxWidth: .infinity, alignment: .leading)
                if let t = toggleApp, !t.submit {
                    autoToggleButton(t.id, isOn: false)
                }
                main("发送", "return", tint: .accentColor) { pressEnter(); voice.typedSent() }
                    .frame(width: 112)
            case .unsure(let what):
                side("取消", "xmark") { voice.cancel() }
                Text("看不出光标在不在输入框里：\(what)").font(.footnote).lineLimit(3).foregroundStyle(.white)
                    .frame(maxWidth: .infinity, alignment: .leading)
                main("仍然填入", "text.cursor", tint: .white.opacity(0.16)) { send(force: true) }
                    .frame(width: 150)
            case .failed(let why, let canRetry):
                side("取消", "xmark") { voice.cancel() }
                Text(why).font(.footnote).lineLimit(3).foregroundStyle(.white).frame(maxWidth: .infinity, alignment: .leading)
                if canRetry {
                    side("重新发送", "arrow.clockwise") { send() }
                }
                side("重新说", "mic.fill") { voice.start(model) }
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(Color.black)
    }

    private func send(force: Bool = true) { voice.send(to: target, core: model.core, force: force) }

    private func main(_ title: String, _ symbol: String, tint: Color, action: @escaping () -> Void) -> some View {
        Button(action: action) { Label(title, systemImage: symbol).barLabel(tint: tint) }
            .buttonStyle(.plain)
    }

    private func side(_ title: String, _ symbol: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.headline)
                .foregroundStyle(.white)
                .frame(width: 48, height: 48)
                .background(.white.opacity(0.16), in: Circle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(title)
    }

    private func autoToggleButton(_ appID: String, isOn: Bool) -> some View {
        Button {
            VoiceInput.setAutoSubmit(!isOn, for: appID)
            onToggleAutoSubmit()
        } label: {
            Text(isOn ? "直发" : "仅填")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.white)
                .padding(.horizontal, 12)
                .frame(height: 48)
                .background(isOn ? Color.accentColor.opacity(0.75) : .white.opacity(0.16), in: Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(isOn ? "已开启自动回车发送，点击改为仅填入" : "当前仅填入文字，点击开启自动回车发送")
    }
}

private extension View {
    func barLabel(tint: Color) -> some View {
        font(.headline)
            .foregroundStyle(.white)
            .padding(.horizontal, 16)
            .frame(maxWidth: .infinity, minHeight: 48)
            .background(tint, in: Capsule())
            .contentShape(Capsule())
    }
}

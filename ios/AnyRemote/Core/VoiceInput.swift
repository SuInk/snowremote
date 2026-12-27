import AVFoundation
import Mobilecore
import Speech
import SwiftUI

/// 听写: records what's said, then hands it to the AI agent in a terminal — the recording
/// itself when the agent can hear (Codex), else its text, made on this phone (Claude Code). Said to
/// a window, its text goes into the text box with the focus there.
@MainActor
final class VoiceInput: NSObject, ObservableObject {
    enum Target: Equatable {
        case agent(TermSession)
        case ssh
        case draft // transcribe for local review, without sending
        /// submit: press Enter after it. toggleAppID: an AI IDE window where the user can toggle
        /// between type-only (safe around code editors) and one-tap auto-submit ("直发").
        case window(UInt32, submit: Bool, toggleAppID: String? = nil)
    }

    static let desktopAppID = "__desktop__"

    static func autoSubmit(for app: AppEntry) -> Bool {
        autoSubmit(forAppID: app.id, default: app.effectiveWindowVoice == "submit")
    }

    static func autoSubmit(forAppID appID: String, default fallback: Bool) -> Bool {
        let key = "voiceAutoSubmit.\(appID)"
        if UserDefaults.standard.object(forKey: key) != nil {
            return UserDefaults.standard.bool(forKey: key)
        }
        return fallback
    }

    static func setAutoSubmit(_ on: Bool, for appID: String) {
        UserDefaults.standard.set(on, forKey: "voiceAutoSubmit.\(appID)")
    }

    enum Phase: Equatable {
        case idle
        case recording(since: Date)
        case working(String)
        case sent(String)
        /// Typed into a window, not sent yet.
        case typed(String)
        /// The computer can't tell whether a text box has the focus; nothing typed.
        case unsure(String)
        case failed(String, canRetry: Bool)
    }

    @Published private(set) var phase = Phase.idle
    /// What has been said so far, as it is being said.
    @Published private(set) var heard = ""
    private var live: LiveSpeech?

    /// Long enough for any request; the recording stops and is kept, to send or drop.
    private static let longest: TimeInterval = 300

    private var recorder: AVAudioRecorder?
    private var file: URL?
    private var starting: Task<Void, Never>?
    /// What was said, once made into text: trying again needn't listen again.
    private var text: String?
    private weak var model: AppModel?
    private var sending: Task<Void, Never>?

    /// hears: who it is for takes the recording itself (Codex). Its words show too where they may
    /// be recognized, but that isn't asked for.
    func start(_ model: AppModel, hears: Bool = false) {
        self.model = model
        guard starting == nil else { return }
        switch phase {
        case .recording, .working: return
        default: break
        }
        dropFile()
        #if DEBUG
        if ProcessInfo.processInfo.environment["ANYREMOTE_VOICE_FILE"] != nil { // sent in place of a recording
            starting = Task {
                defer { starting = nil }
                await askForWords(hears)
                guard !Task.isCancelled else { return }
                phase = .recording(since: Date())
                listenAlong()
            }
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
            await askForWords(hears)
            guard !Task.isCancelled else { return }
            await model.startListening()
            guard !Task.isCancelled else { model.stopListening(); return }
            do {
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
                r.isMeteringEnabled = true
                guard r.record(forDuration: Self.longest) else { throw Failure("麦克风现在用不了") }
                recorder = r
                file = url
                phase = .recording(since: Date())
                UIImpactFeedbackGenerator(style: .medium).impactOccurred()
                listenAlong()
            } catch {
                endSession()
                phase = .failed("录不了音：\(error.localizedDescription)", canRetry: false)
            }
        }
    }

    /// Before the recording starts: a question over it would hide the first words.
    private func askForWords(_ hears: Bool) async {
        if !hears, SFSpeechRecognizer.authorizationStatus() == .notDetermined { _ = await Self.allowed() }
    }

    /// The words appear as they are said. Without that (no permission, no microphone to share) the
    /// recording is made into text at the end, as before.
    private func listenAlong() {
        guard SFSpeechRecognizer.authorizationStatus() == .authorized,
              let recognizer = Self.recognizer(), recognizer.isAvailable else { return }
        let l = LiveSpeech(recognizer: recognizer) { [weak self] words in
            Task { @MainActor in
                guard let self, self.isRecording else { return }
                self.heard = words
            }
        }
        #if DEBUG
        if let path = ProcessInfo.processInfo.environment["ANYREMOTE_VOICE_FILE"] {
            live = l
            l.open()
            Self.play(path, to: l)
            return
        }
        #endif
        if (try? l.start()) != nil { live = l }
    }

    #if DEBUG
    /// Tests: a recording heard as fast as it was spoken.
    nonisolated private static func play(_ path: String, to live: LiveSpeech) {
        Task.detached {
            guard let f = try? AVAudioFile(forReading: URL(fileURLWithPath: path)) else { return }
            while f.framePosition < f.length {
                guard let b = AVAudioPCMBuffer(pcmFormat: f.processingFormat, frameCapacity: AVAudioFrameCount(f.processingFormat.sampleRate / 10)),
                      (try? f.read(into: b)) != nil, b.frameLength > 0 else { return }
                live.hear(b)
                try? await Task.sleep(for: .milliseconds(100))
            }
        }
    }
    #endif

    /// How loud it is now, 0 to 1.
    var level: Double {
        guard let recorder else { return 0 }
        recorder.updateMeters()
        return min(1, max(0, Double(recorder.averagePower(forChannel: 0) + 50) / 40))
    }

    func cancel() {
        starting?.cancel()
        sending?.cancel() // nothing is typed or sent after this
        sending = nil
        if let r = recorder {
            r.stop()
            recorder = nil
            endSession()
        }
        dropFile()
        phase = .idle
    }

    /// Leaving the terminal or the app: the microphone goes off, and nothing half said is sent.
    func cancelRecording() {
        if starting != nil { cancel() }
        if case .recording = phase { cancel() }
    }

    /// Ends the recording and sends/inserts it directly without secondary confirmation.
    func send(to target: Target, core: MobilecoreCore?, force: Bool = true) {
        if case .working = phase { return }
        let fresh = isRecording
        starting?.cancel()
        let live = live // it has the last words in a moment, and the audio session until then
        self.live = nil
        if let r = recorder {
            r.stop()
            recorder = nil
            if live == nil { endSession() }
        }
        #if DEBUG
        // Tests: the simulator may have no microphone, and has nobody to speak.
        if fresh, let path = ProcessInfo.processInfo.environment["ANYREMOTE_VOICE_FILE"] {
            let copy = FileManager.default.temporaryDirectory.appendingPathComponent("voice-\(UUID().uuidString).m4a")
            try? FileManager.default.copyItem(atPath: path, toPath: copy.path)
            file = copy
        }
        #endif
        guard let file, let core else {
            live?.cancel()
            endSession()
            phase = .failed("还没有连接电脑", canRetry: file != nil)
            return
        }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        var asSound = false
        if case .agent(let session) = target { asSound = session.voice == .audio }
        phase = .working("正在发送…")
        sending = Task {
            if let live {
                var words: String?
                if asSound { live.cancel() } else { words = await live.finish() }
                endSession()
                guard !Task.isCancelled else { return }
                if let words {
                    text = words
                    heard = words
                }
            }
            do {
                if case .draft = target {
                    let draft = try await words(file)
                    dropFile()
                    phase = .typed(draft)
                    return
                }
                if case .window(let id, let submit, _) = target {
                    try await type(file, into: id, submit: submit, force: force, core: core)
                    return
                }
                if case .ssh = target {
                    let text = try await words(file)
                    phase = .working("正在发送…")
                    try await Task.detached { try core.sendSSHVoiceText(text) }.value
                    phase = .sent(text)
                    await finish()
                    return
                }
                guard case .agent(let session) = target else { return }
                var heard = false
                if session.voice == .audio {
                    phase = .working("正在发送…")
                    heard = try await Task.detached {
                        var ok: ObjCBool = false
                        try core.sendVoice(session.sessionID, path: file.path, ret0_: &ok)
                        return ok.boolValue
                    }.value
                    try Task.checkCancellation()
                }
                if heard {
                    phase = .sent("已发送语音")
                } else {
                    let text = try await words(file)
                    phase = .working("正在发送…")
                    try await Task.detached { try core.sendVoiceText(session.sessionID, text: text) }.value
                    phase = .sent(text)
                }
                await finish()
            } catch {
                guard !Task.isCancelled else { return }
                phase = .failed(error.localizedDescription, canRetry: true)
            }
        }
    }

    private var isRecording: Bool { if case .recording = phase { true } else { false } }

    private func words(_ file: URL) async throws -> String {
        if let text { return text }
        phase = .working("正在转成文字…")
        let t = try await Self.transcribe(file)
        try Task.checkCancellation()
        text = t
        return t
    }

    private func type(_ file: URL, into window: UInt32, submit: Bool, force: Bool, core: MobilecoreCore) async throws {
        let said = try await words(file)
        phase = .working("正在填入…")
        let done: String = try await Task.detached {
            var err: NSError?
            let r = core.sendVoice(toWindow: Int64(window), text: said, submit: submit, force: force, error: &err)
            if let err { throw err }
            return r
        }.value
        try Task.checkCancellation()
        if done == "unsure" && !force {
            phase = .unsure(said)
        } else if done == "sent" {
            phase = .sent("已发送：\(said)")
            await finish(after: 1.6)
        } else {
            phase = .sent("已填入：\(said)")
            await finish(after: 1.6)
        }
    }

    /// Sends an edited draft string directly to a window without re-recording.
    func submitDraft(_ draft: String, to target: Target, core: MobilecoreCore?, submit: Bool = false) {
        let cleaned = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleaned.isEmpty else { cancel(); return }
        guard let core else { phase = .failed("还没连上电脑", canRetry: false); return }
        sending?.cancel()
        sending = Task {
            defer { sending = nil }
            do {
                if case .window(let id, _, _) = target {
                    phase = .working("正在填入…")
                    let done: String = try await Task.detached {
                        var err: NSError?
                        let r = core.sendVoice(toWindow: Int64(id), text: cleaned, submit: submit, force: true, error: &err)
                        if let err { throw err }
                        return r
                    }.value
                    try Task.checkCancellation()
                    UIImpactFeedbackGenerator(style: .light).impactOccurred()
                    dropFile()
                    heard = ""
                    phase = .idle
                }
            } catch {
                guard !Task.isCancelled else { return }
                phase = .failed(error.localizedDescription, canRetry: false)
            }
        }
    }

    /// What was typed is sent (its Enter pressed): the bar goes.
    func typedSent() { if case .typed(let t) = phase { phase = .sent(t); Task { await finish() } } }

    private func finish(after seconds: Double = 1.6) async {
        dropFile()
        let shown = phase
        try? await Task.sleep(for: .seconds(seconds))
        if !Task.isCancelled, phase == shown { phase = .idle }
    }

    private func endSession() {
        try? AVAudioSession.sharedInstance().setActive(false, options: [.notifyOthersOnDeactivation])
        model?.stopListening()
    }

    private func dropFile() {
        if let file { try? FileManager.default.removeItem(at: file) }
        file = nil
        text = nil
        live?.cancel()
        live = nil
        heard = ""
    }

    // MARK: Speech to text

    private struct Failure: LocalizedError {
        let errorDescription: String?
        var silent = false
        init(_ s: String, silent: Bool = false) {
            errorDescription = s
            self.silent = silent
        }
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

    nonisolated private static func allowed() async -> Bool {
        await withCheckedContinuation { c in
            SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0 == .authorized) }
        }
    }

    /// Chinese when it is among the phone's languages, though the phone itself be in English: that is
    /// what one who uses this app speaks, and it takes English words too. English takes no Chinese.
    nonisolated static func spoken(_ languages: [String]) -> [String] {
        let chinese = languages.filter { $0.hasPrefix("zh") || $0.hasPrefix("yue") }
        return chinese + languages.filter { !chinese.contains($0) }
    }

    /// The language picked for 听写; "" goes by the phone's (spoken).
    nonisolated static var language: String {
        get { UserDefaults.standard.string(forKey: "voiceLanguage") ?? "" }
        set { UserDefaults.standard.set(newValue, forKey: "voiceLanguage") }
    }
    /// Those there are to pick, each in its own words, and what the button shows for it.
    nonisolated static let languages: [(id: String, name: String, short: String)] = [
        ("", "自动", "自动"), ("zh-CN", "简体中文", "中"), ("yue-CN", "粤语", "粤"), ("en-US", "English", "EN"),
        ("ja-JP", "日本語", "日"), ("ko-KR", "한국어", "한"),
    ]

    /// Resolves "" (follow phone) to the concrete language ID from `languages` that iOS will actually use.
    nonisolated static func resolvedLanguage(_ picked: String, phone: [String] = Locale.preferredLanguages) -> String {
        if !picked.isEmpty, languages.contains(where: { $0.id == picked }) { return picked }
        for code in spoken(phone) {
            let lower = code.lowercased()
            if lower.hasPrefix("yue") || lower.hasPrefix("zh-hk") { return "yue-CN" }
            if lower.hasPrefix("zh") { return "zh-CN" }
            if lower.hasPrefix("ja") { return "ja-JP" }
            if lower.hasPrefix("ko") { return "ko-KR" }
            if lower.hasPrefix("en") { return "en-US" }
        }
        return "zh-CN"
    }

    nonisolated static func languageDisplayName(_ id: String, phone: [String] = Locale.preferredLanguages) -> String {
        let concrete = resolvedLanguage(id, phone: phone)
        let name = languages.first { $0.id == concrete }?.name ?? "简体中文"
        return id.isEmpty ? "自动（\(name)）" : name
    }
    /// The languages to try, best first.
    nonisolated static func toTry(_ picked: String, phone: [String]) -> [String] {
        (picked.isEmpty ? [] : picked == "yue-CN" ? ["yue-CN", "zh-HK"] : [picked]) + spoken(phone)
    }

    /// Another language, also for what is being said now: it begins again.
    func speak(_ id: String, _ model: AppModel, hears: Bool) {
        guard id != Self.language else { return }
        Self.language = id
        guard isRecording else { return }
        cancel()
        start(model, hears: hears)
    }

    private static func recognizer() -> SFSpeechRecognizer? {
        toTry(language, phone: Locale.preferredLanguages).lazy.compactMap { SFSpeechRecognizer(locale: Locale(identifier: $0)) }.first ?? SFSpeechRecognizer()
    }

    private static func transcribe(_ url: URL) async throws -> String {
        guard await allowed() else { throw Failure("没有语音识别权限，请在系统设置里打开") }
        guard let recognizer = recognizer(), recognizer.isAvailable else {
            throw Failure("语音识别现在用不了，稍后再试")
        }
        // On the phone when it has the language; else, or when that fails, Apple's service, as with
        // the keyboard's dictation.
        if recognizer.supportsOnDeviceRecognition {
            do {
                return try await transcribe(url, with: recognizer, onDevice: true)
            } catch let f as Failure where f.silent {
                throw f
            } catch {
                try Task.checkCancellation()
            }
        }
        return try await transcribe(url, with: recognizer, onDevice: false)
    }

    private static func transcribe(_ url: URL, with recognizer: SFSpeechRecognizer, onDevice: Bool) async throws -> String {
        let request = SFSpeechURLRecognitionRequest(url: url)
        request.shouldReportPartialResults = false
        request.addsPunctuation = true
        request.requiresOnDeviceRecognition = onDevice
        let job = Recognition()
        let limit = Task { // Apple's service may never answer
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
                        // 1110: no speech in it.
                        job.end(.failure(e.code == 1110 ? Failure("没听到说话", silent: true) : Failure("没能转成文字：\(e.localizedDescription)")))
                    }
                }
            }
        } onCancel: {
            job.end(.failure(CancellationError()))
        }
        let said = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !said.isEmpty else { throw Failure("没听到说话", silent: true) }
        return said
    }
}

/// The bar under an agent's terminal or a window: tap to speak, tap again to send. Big targets,
/// nothing to hold.
struct VoiceBar: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var voice: VoiceInput
    let target: VoiceInput.Target
    /// Presses Enter in the window what was said was typed into.
    var pressEnter: () -> Void = {}
    /// Notifies StreamView when the per-app auto-submit toggle changes.
    var onToggleAutoSubmit: () -> Void = {}
    @AppStorage("voiceLanguage") private var language = ""

    private var hears: Bool { if case .agent(let s) = target { s.voice == .audio } else { false } }
    /// What to show over the bar: the words so far while speaking, and until they are sent.
    private var words: String? {
        switch voice.phase {
        case .recording: voice.heard.isEmpty ? "正在听，请说…" : voice.heard
        case .working: voice.heard.isEmpty ? nil : voice.heard
        default: nil
        }
    }
    private var toWindow: Bool { if case .window(_, submit: false, _) = target { true } else { false } }
    private var toggleApp: (id: String, submit: Bool)? {
        if case .window(_, let submit, let appID?) = target { return (appID, submit) }
        return nil
    }

    var body: some View {
        HStack(spacing: 6) {
            switch voice.phase {
            case .idle:
                Button { voice.start(model, hears: hears) } label: { Label("听写", systemImage: "mic").frame(maxWidth: .infinity, minHeight: 44) }
                    .buttonStyle(.plain)
            case .recording(let since):
                icon("取消", "xmark") { voice.cancel() }
                Spacer(minLength: 0)
                VoiceLevel(voice: voice).foregroundStyle(.red)
                Text(since, style: .timer).monospacedDigit().fixedSize()
                Spacer(minLength: 0)
                options
                if toWindow {
                    icon("仅填入", "checkmark") { send(submitOverride: false) }
                    done("发送", "arrow.up") { send(submitOverride: true) }
                } else {
                    done("发送", "arrow.up") { send() }
                }
            case .working(let what):
                icon("取消", "xmark") { voice.cancel() }
                Spacer(minLength: 0)
                ProgressView().tint(.white).accessibilityLabel(what)
                Spacer(minLength: 0)
                Color.clear.frame(width: 44, height: 44)
            case .sent(let what):
                Button { voice.start(model, hears: hears) } label: {
                    Label(what, systemImage: "checkmark").lineLimit(1).frame(maxWidth: .infinity, minHeight: 44)
                }
                .buttonStyle(.plain)
            case .typed(let what):
                icon("收起", "xmark") { voice.cancel() }
                said(what)
                icon("再说一句", "mic") { voice.start(model, hears: hears) }
                done("发送", "arrow.up") { pressEnter(); voice.typedSent() }
            case .unsure(let what):
                icon("取消", "xmark") { voice.cancel() }
                said("没找到输入框：\(what)")
                Button("仍然填入") { send(force: true) }.buttonStyle(.bordered).buttonBorderShape(.capsule).fixedSize()
            case .failed(let why, let canRetry):
                icon("取消", "xmark") { voice.cancel() }
                said(why)
                if canRetry { icon("重试", "arrow.clockwise") { send() } }
                icon("重新说", "mic") { voice.start(model, hears: hears) }
            }
        }
        .foregroundStyle(.white)
        .padding(.horizontal, 6)
        .frame(height: streamRowHeight)
        .barGlass(Capsule())
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
        // Over the picture: a taller bar would have the computer reshape its window or screen.
        .overlay(alignment: .top) {
            ZStack(alignment: .bottom) {
                if let words { VoiceWords(text: words, faint: voice.heard.isEmpty) }
            }
            .frame(height: 0, alignment: .bottom)
        }
    }

    private func send(force: Bool = true, submitOverride: Bool? = nil) {
        let resolved: VoiceInput.Target
        if let submitOverride, case .window(let id, _, let toggleAppID) = target {
            resolved = .window(id, submit: submitOverride, toggleAppID: toggleAppID)
        } else {
            resolved = target
        }
        voice.send(to: resolved, core: model.core, force: force)
    }

    private func said(_ what: String) -> some View {
        Text(what).font(.footnote).lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
    }

    private func icon(_ title: String, _ symbol: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol).font(.system(size: 16, weight: .semibold)).frame(width: 44, height: 44).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(title)
    }

    /// What a tap ends it with.
    private func done(_ title: String, _ symbol: String, action: @escaping () -> Void) -> some View {
        Button(action: action) { Image(systemName: symbol).fontWeight(.semibold).frame(width: 24, height: 28) }
            .buttonStyle(.borderedProminent)
            .buttonBorderShape(.capsule)
            .accessibilityLabel(title)
    }

    /// The language, and for an app that can be sent to at once whether it is.
    private var options: some View {
        Menu {
            Picker("语言", selection: Binding(get: { language }, set: { voice.speak($0, model, hears: hears) })) {
                ForEach(VoiceInput.languages, id: \.id) { Text(VoiceInput.languageDisplayName($0.id)).tag($0.id) }
            }
            if let t = toggleApp {
                Toggle("说完直接发送", isOn: Binding(get: { t.submit }, set: {
                    VoiceInput.setAutoSubmit($0, for: t.id)
                    onToggleAutoSubmit()
                }))
            }
        } label: {
            Image(systemName: "ellipsis").font(.system(size: 16, weight: .semibold)).frame(width: 44, height: 44).contentShape(Rectangle())
        }
        .accessibilityLabel("语言和选项")
    }
}

/// What is being said, in large letters; when it is long, its end.
private struct VoiceWords: View {
    let text: String
    let faint: Bool

    @State private var height: CGFloat = 0

    var body: some View {
        ScrollView {
            line.onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
        }
        .defaultScrollAnchor(.bottom)
        .scrollIndicators(.hidden)
        .frame(maxWidth: 560)
        .frame(height: min(max(height, 48), 150))
        .background(Color(white: 0.11), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        .padding(.horizontal, 8)
        .padding(.bottom, 8)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.updatesFrequently)
    }

    private var line: some View {
        Text(text)
            .font(.title3.weight(.medium))
            .foregroundStyle(.white.opacity(faint ? 0.55 : 1))
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
    }
}

/// FerryRemote-style unified frosted-glass dictation card floating above the persistent StreamBar.
struct VoiceOverlayCard: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var voice: VoiceInput
    let target: VoiceInput.Target
    var onClose: () -> Void = {}
    @AppStorage("voiceLanguage") private var language = ""
    @State private var draftText = ""

    private var languageName: String {
        let concrete = VoiceInput.resolvedLanguage(language)
        return VoiceInput.languages.first { $0.id == concrete }?.name ?? "简体中文"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            switch voice.phase {
            case .idle:
                Text("准备好后点右侧麦克风开始听写")
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(.white.opacity(0.65))
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 2)

                HStack(spacing: 8) {
                    Button(action: onClose) {
                        Image(systemName: "xmark")
                            .font(.system(size: 16, weight: .semibold))
                            .frame(width: 40, height: 40)
                            .background(Color.white.opacity(0.16), in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("关闭")

                    languageMenu

                    Spacer(minLength: 4)

                    Button { voice.start(model) } label: {
                        Image(systemName: "mic.fill")
                            .font(.system(size: 16, weight: .semibold))
                            .frame(width: 40, height: 40)
                            .background(Color.accentColor, in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("开始听写")
                }

            case .recording:
                HStack(alignment: .top, spacing: 10) {
                    ScrollView {
                        Text(voice.heard.isEmpty ? "正在听，请说…" : voice.heard)
                            .font(.title3.weight(.medium))
                            .foregroundStyle(.white.opacity(voice.heard.isEmpty ? 0.55 : 1))
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .defaultScrollAnchor(.bottom)
                    .scrollIndicators(.hidden)
                    .frame(minHeight: 28, maxHeight: 110)

                    VoiceLevel(voice: voice)
                        .foregroundStyle(Color.accentColor)
                        .padding(.top, 5)
                }

                HStack(spacing: 8) {
                    Button(action: onClose) {
                        Image(systemName: "xmark")
                            .font(.system(size: 16, weight: .semibold))
                            .frame(width: 40, height: 40)
                            .background(Color.white.opacity(0.16), in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("取消")

                    languageMenu

                    Spacer(minLength: 4)

                    Button { voice.send(to: .draft, core: model.core) } label: {
                        Image(systemName: "stop.fill")
                            .font(.system(size: 14, weight: .bold))
                            .frame(width: 40, height: 40)
                            .background(Color.accentColor, in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("停止录音")
                }

            case .working(let what):
                HStack(spacing: 10) {
                    Button(action: onClose) {
                        Image(systemName: "xmark")
                            .font(.system(size: 15, weight: .semibold))
                            .frame(width: 36, height: 36)
                            .background(Color.white.opacity(0.14), in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("取消")
                    Text(voice.heard.isEmpty ? what : voice.heard)
                        .font(.subheadline.weight(.medium))
                        .lineLimit(2)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    ProgressView().tint(.white)
                }

            case .sent(let what):
                Button { voice.start(model) } label: {
                    HStack(spacing: 8) {
                        Image(systemName: "checkmark.circle.fill").foregroundStyle(.green)
                        Text(what).font(.subheadline.weight(.medium)).lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .buttonStyle(.plain)

            case .typed(let what):
                TextField("核对或编辑识别文字", text: $draftText, axis: .vertical)
                    .font(.body.weight(.medium))
                    .foregroundStyle(.white)
                    .lineLimit(1...5)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .background(Color.white.opacity(0.1), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                    .onAppear { draftText = what }
                    .onChange(of: what) { _, next in draftText = next }

                HStack(spacing: 8) {
                    Button(action: onClose) {
                        Image(systemName: "xmark")
                            .font(.system(size: 16, weight: .semibold))
                            .frame(width: 40, height: 40)
                            .background(Color.white.opacity(0.16), in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("取消")

                    languageMenu

                    Spacer(minLength: 4)

                    Button { voice.start(model) } label: {
                        Image(systemName: "mic")
                            .font(.system(size: 16, weight: .semibold))
                            .frame(width: 40, height: 40)
                            .background(Color.white.opacity(0.16), in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("重新说")

                    Button {
                        voice.submitDraft(draftText, to: target, core: model.core, submit: false)
                    } label: {
                        HStack(spacing: 4) {
                            Text("填入").font(.subheadline.weight(.semibold))
                            Image(systemName: "arrow.up").font(.system(size: 13, weight: .bold))
                        }
                        .padding(.horizontal, 16)
                        .frame(height: 40)
                        .background(Color.accentColor, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .disabled(draftText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    .accessibilityLabel("填入电脑输入框")
                }

            case .unsure(let what):
                HStack(spacing: 8) {
                    Button(action: onClose) {
                        Image(systemName: "xmark").frame(width: 36, height: 36).background(Color.white.opacity(0.14), in: Circle())
                    }.buttonStyle(.plain)
                    Text("没找到输入框：\(what)").font(.footnote).lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
                    Button("仍然填入") { send(force: true, submitOverride: false) }
                        .buttonStyle(.bordered).buttonBorderShape(.capsule).fixedSize()
                }

            case .failed(let why, let canRetry):
                HStack(spacing: 8) {
                    Button(action: onClose) {
                        Image(systemName: "xmark").frame(width: 36, height: 36).background(Color.white.opacity(0.14), in: Circle())
                    }.buttonStyle(.plain)
                    Text(why).font(.footnote).lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
                    if canRetry {
                        Button("重试") { send() }
                            .font(.footnote.weight(.semibold))
                            .padding(.horizontal, 12).frame(height: 36)
                            .background(Color.white.opacity(0.16), in: Capsule())
                            .buttonStyle(.plain)
                    }
                    Button("重新说") { voice.start(model) }
                        .font(.footnote.weight(.semibold))
                        .padding(.horizontal, 12).frame(height: 36)
                        .background(Color.accentColor, in: Capsule())
                        .buttonStyle(.plain)
                }
            }
        }
        .foregroundStyle(.white)
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .frame(maxWidth: 560)
        .barGlass(RoundedRectangle(cornerRadius: 24, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 24, style: .continuous)
                .strokeBorder(Color.white.opacity(0.16), lineWidth: 0.5)
        )
    }

    private var languageMenu: some View {
        Menu {
            Picker("语言", selection: Binding(get: { language }, set: { voice.speak($0, model, hears: false) })) {
                ForEach(VoiceInput.languages, id: \.id) { Text(VoiceInput.languageDisplayName($0.id)).tag($0.id) }
            }
        } label: {
            HStack(spacing: 4) {
                Text(languageName).font(.subheadline.weight(.medium))
                Image(systemName: "chevron.up.chevron.down").font(.system(size: 10, weight: .semibold)).foregroundStyle(.white.opacity(0.7))
            }
            .padding(.horizontal, 12)
            .frame(height: 40)
            .background(Color.white.opacity(0.16), in: Capsule())
        }
        .accessibilityLabel("识别语言：\(languageName)")
    }

    private func send(force: Bool = true, submitOverride: Bool? = nil) {
        let resolved: VoiceInput.Target
        if let submitOverride, case .window(let id, _, let toggleAppID) = target {
            resolved = .window(id, submit: submitOverride, toggleAppID: toggleAppID)
        } else {
            resolved = target
        }
        voice.send(to: resolved, core: model.core, force: force)
    }
}

/// Bars as high as the voice is loud, the newest at the right.
private struct VoiceLevel: View {
    let voice: VoiceInput
    @State private var levels = [Double](repeating: 0, count: 7)

    var body: some View {
        HStack(spacing: 2.5) {
            ForEach(levels.indices, id: \.self) { i in
                Capsule().frame(width: 3, height: 4 + 18 * levels[i])
            }
        }
        .frame(height: 22)
        .animation(.linear(duration: 0.08), value: levels)
        .task {
            while !Task.isCancelled {
                levels = levels.dropFirst() + [voice.level]
                try? await Task.sleep(for: .milliseconds(80))
            }
        }
        .accessibilityHidden(true)
    }
}

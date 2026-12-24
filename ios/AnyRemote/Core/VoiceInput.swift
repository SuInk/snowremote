import AVFoundation
import Mobilecore
import Speech
import SwiftUI

/// 对 agent 说话: records what's said, then hands it to the AI agent in a terminal — the recording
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
        /// Typed into a window, not sent yet.
        case typed(String)
        /// The computer can't tell whether a text box has the focus; nothing typed.
        case unsure(String)
        case failed(String, canRetry: Bool)
    }

    @Published private(set) var phase = Phase.idle

    /// Long enough for any request; the recording stops and is kept, to send or drop.
    private static let longest: TimeInterval = 300

    private var recorder: AVAudioRecorder?
    private var file: URL?
    private var starting: Task<Void, Never>?
    /// What was said, once made into text: trying again needn't listen again.
    private var text: String?
    private weak var model: AppModel?
    private var sending: Task<Void, Never>?

    func start(_ model: AppModel) {
        self.model = model
        guard starting == nil else { return }
        switch phase {
        case .recording, .working: return
        default: break
        }
        dropFile()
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
                guard r.record(forDuration: Self.longest) else { throw Failure("麦克风现在用不了") }
                recorder = r
                file = url
                phase = .recording(since: Date())
                UIImpactFeedbackGenerator(style: .medium).impactOccurred()
            } catch {
                endSession()
                phase = .failed("录不了音：\(error.localizedDescription)", canRetry: false)
            }
        }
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

    /// Ends the recording and sends it; after a failure, sends the same recording again.
    func send(to target: Target, core: MobilecoreCore?, force: Bool = false) {
        if case .working = phase { return }
        let fresh = isRecording
        if let r = recorder {
            r.stop()
            recorder = nil
            endSession()
        }
        #if DEBUG
        // Tests: the simulator may have no microphone, and has nobody to speak.
        if fresh, let path = ProcessInfo.processInfo.environment["ANYREMOTE_VOICE_FILE"] {
            dropFile()
            let copy = FileManager.default.temporaryDirectory.appendingPathComponent("voice-\(UUID().uuidString).m4a")
            try? FileManager.default.copyItem(atPath: path, toPath: copy.path)
            file = copy
        }
        #endif
        guard let file, let core else { return }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        sending = Task {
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
                if session.voice == .audio, text == nil {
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
        switch done {
        case "unsure": phase = .unsure(said)
        case "sent":
            phase = .sent(said)
            await finish()
        default:
            dropFile()
            phase = .typed(said) // stays until sent or closed
        }
    }

    /// What was typed is sent (its Enter pressed): the bar goes.
    func typedSent() { if case .typed(let t) = phase { phase = .sent(t); Task { await finish() } } }

    private func finish() async {
        dropFile()
        let shown = phase
        try? await Task.sleep(for: .seconds(3))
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
    }

    // MARK: Speech to text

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

    private static func transcribe(_ url: URL) async throws -> String {
        let status = await withCheckedContinuation { c in
            SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0) }
        }
        guard status == .authorized else { throw Failure("没有语音识别权限，请在系统设置里打开") }
        let preferred = Locale.preferredLanguages.lazy.compactMap { SFSpeechRecognizer(locale: Locale(identifier: $0)) }.first
        guard let recognizer = preferred ?? SFSpeechRecognizer(), recognizer.isAvailable else {
            throw Failure("语音识别现在用不了，稍后再试")
        }
        let request = SFSpeechURLRecognitionRequest(url: url)
        request.shouldReportPartialResults = false
        request.addsPunctuation = true
        // On the phone when it has the language; else Apple's service, as with the keyboard's dictation.
        request.requiresOnDeviceRecognition = recognizer.supportsOnDeviceRecognition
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
                        Text(since, style: .timer).monospacedDigit()
                        Text(toWindow ? "点一下填入" : "点一下发送")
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

    private func send(force: Bool = false) { voice.send(to: target, core: model.core, force: force) }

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

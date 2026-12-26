import AVFoundation
import Speech

/// The words of one time speaking, put together from what the recognizer reports as it goes. It
/// corrects what it said before, and after a pause may begin again from nothing: what came before
/// the pause is kept.
struct LiveWords: Equatable {
    private var settled = ""
    private var current = ""
    private var paused = false

    var text: String { Self.join(settled, current) }

    /// Everything heard since the recognizer last began. pause: it takes this stretch as said.
    mutating func hear(_ words: String, pause: Bool = false) {
        let words = words.trimmingCharacters(in: .whitespacesAndNewlines)
        if !words.isEmpty {
            if beganAgain(words) { settle() }
            current = words
        }
        paused = pause
    }

    /// The recognizer is done; what comes next is another one's.
    mutating func settle() {
        settled = text
        current = ""
        paused = false
    }

    /// Not a correction, but words after those there: nothing in common with how they start, and
    /// said after a pause or far fewer.
    private func beganAgain(_ words: String) -> Bool {
        let old = Self.letters(current), new = Self.letters(words)
        guard !old.isEmpty, !new.isEmpty else { return false }
        let same = zip(old, new).prefix { $0 == $1 }.count
        if same >= min(2, old.count, new.count) { return false }
        return paused || new.count * 2 < old.count
    }

    private static func letters(_ s: String) -> [Character] { s.lowercased().filter { $0.isLetter || $0.isNumber } }

    /// A space between words of Latin script, none in Chinese.
    private static func join(_ a: String, _ b: String) -> String {
        guard let l = a.last, let f = b.first else { return a + b }
        return a + (l.isASCII && f.isASCII ? " " : "") + b
    }
}

/// Turns speech into words while it is said. It only listens along: the recording is made apart from
/// it (VoiceInput), and is there when this fails.
final class LiveSpeech: @unchecked Sendable { // everything below is under the lock
    private let lock = NSLock()
    private let recognizer: SFSpeechRecognizer
    private let engine = AVAudioEngine()
    private let onWords: @Sendable (String) -> Void
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private var task: SFSpeechRecognitionTask?
    /// Which recognition reports: one that was replaced has nothing more to say.
    private var turn = 0
    private var began = Date.distantPast
    /// On the phone when it has the language; else, or when that fails, Apple's service, as with the
    /// keyboard's dictation.
    private var onDevice: Bool
    /// What went to the recognizer on the phone before its first words: said again to Apple's
    /// service if it fails.
    private var early: [AVAudioPCMBuffer]? = []
    private var words = LiveWords()
    private var finishing: CheckedContinuation<Void, Never>?
    private var closed = false
    /// Heard from start to end. Not so once a recognition failed or the microphone changed.
    private var whole = true
    private var watch: NSObjectProtocol?

    init(recognizer: SFSpeechRecognizer, onWords: @escaping @Sendable (String) -> Void) {
        self.recognizer = recognizer
        self.onWords = onWords
        onDevice = recognizer.supportsOnDeviceRecognition
    }

    /// Listens to the microphone, which the audio session has been set up for.
    func start() throws {
        let input = engine.inputNode
        let format = input.outputFormat(forBus: 0)
        guard format.sampleRate > 0, format.channelCount > 0 else { throw CocoaError(.featureUnsupported) }
        open()
        input.installTap(onBus: 0, bufferSize: 2048, format: format) { [weak self] buffer, _ in self?.hear(buffer) }
        // Headphones came or went: the engine has stopped, and the rest is only in the recording.
        watch = NotificationCenter.default.addObserver(forName: .AVAudioEngineConfigurationChange, object: engine, queue: nil) { [weak self] _ in
            self?.lock.withLock { self?.whole = false }
        }
        engine.prepare()
        do { try engine.start() } catch {
            cancel()
            throw error
        }
    }

    /// Starts recognizing without a microphone; hear is given the sound.
    func open() { lock.withLock { begin() } }

    func hear(_ buffer: AVAudioPCMBuffer) {
        lock.withLock {
            request?.append(buffer)
            if onDevice, early != nil {
                early?.append(buffer)
                if early!.count > 1500 { early = nil } // a minute or so: it works, there is just nothing said
            }
        }
    }

    /// The microphone goes off. Everything that was said, or nil when some of it may be missing.
    func finish() async -> String? {
        stopEngine()
        let limit = Task { // the last words come within a moment, or not at all
            try await Task.sleep(for: .seconds(2))
            self.lock.withLock { self.whole = false }
            self.end()
        }
        await withCheckedContinuation { c in
            lock.lock()
            guard task != nil, !closed else { lock.unlock(); c.resume(); return }
            finishing = c
            let r = request
            lock.unlock()
            r?.endAudio()
        }
        limit.cancel()
        let (text, whole) = lock.withLock { (words.text, self.whole) }
        cancel()
        return whole && !text.isEmpty ? text : nil
    }

    func cancel() {
        stopEngine()
        let t = lock.withLock { () -> SFSpeechRecognitionTask? in
            closed = true
            turn += 1
            request = nil
            defer { task = nil }
            return task
        }
        t?.cancel()
        end()
    }

    private func stopEngine() {
        if let watch { NotificationCenter.default.removeObserver(watch) }
        watch = nil
        guard engine.isRunning else { return }
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
    }

    private func end() {
        let c = lock.withLock { () -> CheckedContinuation<Void, Never>? in
            defer { finishing = nil }
            return finishing
        }
        c?.resume()
    }

    /// A recognition of what comes from now on. Under the lock.
    private func begin() {
        let r = SFSpeechAudioBufferRecognitionRequest()
        r.shouldReportPartialResults = true
        r.addsPunctuation = true
        r.taskHint = .dictation
        r.requiresOnDeviceRecognition = onDevice
        turn += 1
        let mine = turn
        began = Date()
        request = r
        task = recognizer.recognitionTask(with: r) { [weak self] result, error in self?.got(result, error, turn: mine) }
    }

    private func got(_ result: SFSpeechRecognitionResult?, _ error: Error?, turn mine: Int) {
        lock.lock()
        guard mine == turn, !closed else { lock.unlock(); return }
        if error != nil, (error as NSError?)?.code != 1110, onDevice, let said = early { // it can't here
            onDevice = false
            early = nil
            begin()
            said.forEach { request?.append($0) }
            if finishing != nil { request?.endAudio() }
            lock.unlock()
            return
        }
        if let result {
            if !result.bestTranscription.formattedString.isEmpty { early = nil }
            words.hear(result.bestTranscription.formattedString, pause: result.speechRecognitionMetadata != nil)
        }
        // 1110: nothing was said in it, so nothing is missing.
        if let error, (error as NSError).code != 1110 { whole = false }
        let over = error != nil || result?.isFinal == true
        let done = over && finishing != nil
        if over, !done { // it stops by itself after a long silence, or a minute with Apple's service
            words.settle()
            if Date().timeIntervalSince(began) > 1 { begin() } else { whole = false; request = nil; task = nil }
        }
        let text = words.text
        lock.unlock()
        onWords(text)
        if done { end() }
    }
}

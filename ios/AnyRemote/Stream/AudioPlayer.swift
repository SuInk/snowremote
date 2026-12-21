import AVFoundation
import Mobilecore

/// Plays the computer's sound (远程声音): raw AAC-LC packets from mobilecore, decoded to PCM and
/// played through a short jitter buffer. Sound that falls behind is dropped rather than played
/// late, so it stays with the picture.
final class AudioPlayer: NSObject, MobilecoreAudioSinkProtocol, @unchecked Sendable {
    private let queue = DispatchQueue(label: "anyremote.audio.play")
    private let engine = AVAudioEngine()
    private let node = AVAudioPlayerNode()
    private var converter: AVAudioConverter?
    private var aacFormat: AVAudioFormat?
    private var pcmFormat: AVAudioFormat?
    private var running = false
    /// Buffers handed to the node and not yet played.
    private var queued = 0
    /// Waiting for a few packets before playing, at start and after running dry.
    private var priming = true
    #if DEBUG
    private var played = 0
    #endif

    /// Packets (~21 ms each) gathered before playing starts.
    private let primeCount = 3
    /// Beyond this many waiting (~170 ms), new packets are dropped until only drainTo wait: a
    /// backlog (a burst after a stall) would otherwise stay as a lasting delay.
    private let maxQueued = 8
    private let drainTo = 4
    private var draining = false

    override init() {
        super.init()
        engine.attach(node)
    }

    func start() {
        queue.async { [self] in
            guard !running else { return }
            let s = AVAudioSession.sharedInstance()
            try? s.setCategory(.playback, mode: .default, options: [.mixWithOthers])
            try? s.setActive(true)
            running = true
            priming = true
            queued = 0
        }
    }

    func stop() {
        queue.async { [self] in
            guard running else { return }
            running = false
            node.stop()
            engine.stop()
            queued = 0
            try? AVAudioSession.sharedInstance().setActive(false, options: [.notifyOthersOnDeactivation])
        }
    }

    /// Once what was asked before (a stop, and its giving up the audio session) is done.
    func settled() async {
        await withCheckedContinuation { c in queue.async { c.resume() } }
    }

    // MobilecoreAudioSinkProtocol: called on a goroutine of the core's.
    func onAudio(_ sampleRate: Int, channels: Int, data: Data?) {
        guard let data, !data.isEmpty else { return }
        queue.async { [self] in self.play(sampleRate: sampleRate, channels: channels, packet: data) }
    }

    private func setUp(sampleRate: Double, channels: AVAudioChannelCount) -> Bool {
        var asbd = AudioStreamBasicDescription(mSampleRate: sampleRate, mFormatID: kAudioFormatMPEG4AAC,
                                               mFormatFlags: 0, mBytesPerPacket: 0, mFramesPerPacket: 1024,
                                               mBytesPerFrame: 0, mChannelsPerFrame: channels,
                                               mBitsPerChannel: 0, mReserved: 0)
        guard let aac = AVAudioFormat(streamDescription: &asbd),
              let pcm = AVAudioFormat(standardFormatWithSampleRate: sampleRate, channels: channels),
              let conv = AVAudioConverter(from: aac, to: pcm) else { return false }
        node.stop()
        engine.stop()
        engine.disconnectNodeOutput(node)
        engine.connect(node, to: engine.mainMixerNode, format: pcm)
        aacFormat = aac
        pcmFormat = pcm
        converter = conv
        queued = 0
        priming = true
        return true
    }

    private func play(sampleRate: Int, channels: Int, packet: Data) {
        guard running, sampleRate > 0, channels > 0 else { return }
        if pcmFormat?.sampleRate != Double(sampleRate) || pcmFormat?.channelCount != AVAudioChannelCount(channels) {
            guard setUp(sampleRate: Double(sampleRate), channels: AVAudioChannelCount(channels)) else { return }
        }
        guard let conv = converter, let aac = aacFormat, let pcm = pcmFormat else { return }
        if queued >= maxQueued { draining = true }
        if draining {
            if queued > drainTo { return } // behind: skip packets until caught up
            draining = false
        }

        let input = AVAudioCompressedBuffer(format: aac, packetCapacity: 1, maximumPacketSize: packet.count)
        packet.withUnsafeBytes { raw in
            if let base = raw.baseAddress { input.data.copyMemory(from: base, byteCount: packet.count) }
        }
        input.byteLength = UInt32(packet.count)
        input.packetCount = 1
        input.packetDescriptions?.pointee = AudioStreamPacketDescription(mStartOffset: 0, mVariableFramesInPacket: 0,
                                                                         mDataByteSize: UInt32(packet.count))
        guard let out = AVAudioPCMBuffer(pcmFormat: pcm, frameCapacity: 1024) else { return }
        var fed = false
        var err: NSError?
        let status = conv.convert(to: out, error: &err) { _, st in
            if fed { st.pointee = .noDataNow; return nil }
            fed = true
            st.pointee = .haveData
            return input
        }
        guard status != .error, out.frameLength > 0 else { return }

        if !engine.isRunning {
            do { try engine.start() } catch { return }
        }
        queued += 1
        node.scheduleBuffer(out, completionCallbackType: .dataPlayedBack) { [weak self] _ in
            guard let self else { return }
            self.queue.async {
                self.queued = max(0, self.queued - 1)
                if self.queued == 0, self.running {
                    // Ran dry (the network stalled): gather a few packets again before playing on.
                    self.node.pause()
                    self.priming = true
                }
            }
        }
        #if DEBUG
        played += 1
        if played % 100 == 1 { NSLog("[audio] decoded %d packets, %d queued, playing %d", played, queued, node.isPlaying ? 1 : 0) }
        #endif
        if priming, queued >= primeCount {
            priming = false
            node.play()
        }
    }
}

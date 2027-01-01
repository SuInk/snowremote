import AVFoundation
import Mobilecore
import SwiftUI

/// One explicit recording session. The Go stream stays bound to the original Mac.
@MainActor
final class LiveMicrophone: ObservableObject {
    @Published private(set) var active = false
    @Published private(set) var started: Date?
    @Published var message: String?
    private weak var model: AppModel?
    private var engine: AVAudioEngine?
    private var output: MobilecoreMicrophone?
    var destination: String { output?.destination() ?? "" }
    private var task: Task<Void, Never>?
    private var session = UUID()
    private var ownsAudio = false

    func toggle(_ model: AppModel) {
        if active { stop(); return }
        guard let core = model.core else { message = "还没有连接电脑"; return }
        self.model = model
        message = nil
        active = true
        let id = UUID()
        session = id
        task = Task { [self] in
            let allowed = await AVAudioApplication.requestRecordPermission()
            guard id == session else { return }
            guard allowed else { stop("请在系统设置中允许麦克风"); return }
            ownsAudio = true
            await model.startListening()
            guard id == session else { return }
            do {
                let audio = AVAudioSession.sharedInstance()
                try audio.setCategory(.record, mode: .measurement)
                try audio.setActive(true)
                let e = AVAudioEngine()
                let input = e.inputNode
                let format = input.outputFormat(forBus: 0)
                let rate = Int(format.sampleRate)
                guard format.channelCount > 0, format.commonFormat == .pcmFormatFloat32,
                      !format.isInterleaved, (8000...96000).contains(rate) else {
                    stop("麦克风输入不可用"); return
                }
                let mic = try await Task.detached { try core.startMicrophone(rate) }.value
                guard id == session else { mic.close(); return }
                output = mic
                engine = e
                // installTap can deliver larger buffers than requested. Bound every packet.
                input.installTap(onBus: 0, bufferSize: AVAudioFrameCount(rate / 40), format: format,
                    block: Self.tap(mic) { [weak self] reason in
                        Task { @MainActor in
                            guard let self, self.session == id else { return }
                            self.stop(reason)
                        }
                    })
                try e.start()
                started = Date()
            } catch {
                if session == id { stop(error.localizedDescription) }
            }
        }
    }

    nonisolated private static func tap(_ mic: MobilecoreMicrophone, failed: @escaping @Sendable (String) -> Void) -> AVAudioNodeTapBlock {
        { buffer, _ in
            guard let channel = buffer.floatChannelData?[0] else { return }
            let n = Int(buffer.frameLength)
            for offset in stride(from: 0, to: n, by: 8192) {
                let count = min(n - offset, 8192)
                var data = Data(count: count * 2)
                data.withUnsafeMutableBytes { raw in
                    let out = raw.bindMemory(to: Int16.self)
                    for i in 0..<count {
                        out[i] = Int16(max(-1, min(1, channel[offset + i])) * 32767).littleEndian
                    }
                }
                do { try mic.write(data) } catch { failed(error.localizedDescription); return }
            }
        }
    }

    func engineChanged(_ sender: AnyObject?) {
        guard let engine, sender === engine, started != nil, !engine.isRunning else { return }
        stop("录音设备已切换，请重新点「说话」")
    }

    func stop(_ reason: String? = nil) {
        guard active else { return }
        session = UUID()
        task?.cancel()
        task = nil
        output?.close()
        output = nil
        engine?.inputNode.removeTap(onBus: 0)
        engine?.stop()
        engine = nil
        if ownsAudio {
            try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
            model?.stopListening()
            ownsAudio = false
        }
        active = false
        started = nil
        message = reason
    }
}

struct LiveMicStatus: View {
    @ObservedObject var mic: LiveMicrophone
    var body: some View {
        HStack {
            Image(systemName: "waveform")
            if let since = mic.started {
                Text("正在传音 · \(mic.destination)").lineLimit(1).minimumScaleFactor(0.75)
                Text(since, style: .timer).monospacedDigit()
            } else {
                ProgressView().tint(.white).accessibilityLabel("正在连接")
            }
            Spacer()
            Button(mic.started == nil ? "取消" : "停止传音") { mic.stop() }
                .buttonStyle(.bordered).tint(.white)
        }
        .font(.subheadline.weight(.semibold)).foregroundStyle(.white)
        .padding(.horizontal, 12).padding(.vertical, 4).background(Color.red.opacity(0.78))
    }
}

/// Asks before the microphone goes on, says why it went off, and stops it when a call or another
/// microphone takes over.
struct LiveMicPrompts: ViewModifier {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var mic: LiveMicrophone
    @Binding var ask: Bool

    private var listeners: String {
        model.snapshot?.host.os == "windows"
            ? "Windows 已有 VB-CABLE 时，选择 CABLE Output 的应用可以收听。否则仅支持当前账户下能读取本机 WAV 管道的应用，不会新增系统麦克风。"
            : "电脑上选择 AnyRemote Mic 的应用都能收听。"
    }

    func body(content: Content) -> some View {
        content
            .alert("开启远程麦克风？", isPresented: $ask) {
                Button("取消", role: .cancel) {}
                Button("开始传输") { mic.toggle(model) }
            } message: {
                Text(listeners + "麦克风音频将实时传输至远端电脑，锁屏或切换应用期间保持运行。点击「停止传音」或退出远程画面即可结束。")
            }
            .alert("说话", isPresented: Binding(get: { mic.message != nil }, set: { if !$0 { mic.message = nil } })) {
                Button("知道了", role: .cancel) {}
            } message: { Text(mic.message ?? "") }
            .onReceive(NotificationCenter.default.publisher(for: AVAudioSession.interruptionNotification)) { _ in
                if mic.started != nil { mic.stop("音频被中断，已停止传音") }
            }
            .onReceive(NotificationCenter.default.publisher(for: .AVAudioEngineConfigurationChange)) { change in
                mic.engineChanged(change.object as AnyObject?)
            }
    }
}

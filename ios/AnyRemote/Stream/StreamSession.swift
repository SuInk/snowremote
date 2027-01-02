import Combine
import Foundation
import ImageIO
import VideoToolbox
import CoreMedia
import IOSurface
import QuartzCore
import Mobilecore
import SwiftUI
import UIKit
import Network

/// How a landscape computer window fits a portrait phone.
enum PortraitMode: String, CaseIterable, Identifiable {
    case reflow     // the window itself is resized to a phone-shaped column
    case fitWidth   // the computer's own shape, as wide as the phone: all of it at once, pinch to look closer
    case custom     // the computer's screen at a size picked (ScreenSize): the whole desktop of a Mac only

    /// The ways any window has.
    static let general: [PortraitMode] = [.reflow, .fitWidth]

    var id: String { rawValue }

    static let onPad = UIDevice.current.userInterfaceIdiom == .pad

    /// How a single window opens until another way is picked: a phone is too narrow for a whole
    /// window, an iPad isn't.
    static func standard(pad: Bool = onPad) -> PortraitMode { pad ? .fitWidth : .reflow }

    /// How much a picture w × h is scaled in `space`, before any zoom.
    func scale(w: CGFloat, h: CGFloat, in space: CGSize, pad: Bool = onPad) -> CGFloat {
        let fit = min(space.width / w, space.height / h)
        switch self {
        case .fitWidth: return (pad || space.width > space.height) ? fit : space.width / w
        default: return fit
        }
    }

    var title: String {
        switch self {
        case .reflow: return Self.onPad ? "跟随 iPad" : "跟随手机"
        case .custom: return "自定义"
        case .fitWidth: return "跟随电脑"
        }
    }

    var symbol: String {
        switch self {
        case .reflow: return "rectangle.portrait"
        case .custom: return "aspectratio"
        case .fitWidth: return Self.onPad ? "rectangle.inset.filled" : "arrow.left.and.right"
        }
    }

    /// How a computer's whole desktop opens: as it last did for that computer, phone-shaped (跟随手机) at first.
    /// Up to 0.2.7 there were two more, 等高分栏 and 90° 满屏, which left the computer's screen as it was.
    static func desktop(_ own: ComputerPrefs) -> PortraitMode {
        if own.mode == "columns" || own.mode == "rotate" { return .fitWidth }
        return PortraitMode(rawValue: own.mode ?? "") ?? .reflow
    }

    /// How a single window of it opens: as last picked for that computer, else as picked for all of them
    /// up to 0.2.6, when there was one choice.
    static func window(_ own: ComputerPrefs) -> PortraitMode {
        let raw = savedWindowMode(own)
        return raw == "rotate" ? .fitWidth : PortraitMode(rawValue: raw) ?? .standard()
    }

    private static func savedWindowMode(_ own: ComputerPrefs) -> String {
        own.windowMode ?? UserDefaults.standard.string(forKey: "portraitMode") ?? ""
    }

    /// 显示方向: turned a quarter. It was a mode of its own, 90° 满屏, up to 0.2.7.
    static func turned(_ own: ComputerPrefs, desktop: Bool) -> Bool {
        own.turned ?? ((desktop ? own.mode ?? "" : savedWindowMode(own)) == "rotate")
    }

    /// Explicit saved orientation choice, or nil when following system auto-rotation.
    static func orientationPref(_ own: ComputerPrefs, desktop: Bool) -> Bool? {
        if let t = own.turned { return t }
        return (desktop ? own.mode ?? "" : savedWindowMode(own)) == "rotate" ? true : nil
    }

    func detail(desktop: Bool) -> String {
        desktop && self == .reflow ? "将远端屏幕临时适配为\(Self.onPad ? " iPad " : "手机")屏幕比例，退出时自动还原" : detail
    }

    var detail: String {
        switch self {
        case .reflow: return "将远端窗口临时适配为\(Self.onPad ? " iPad " : "手机")屏幕比例，退出时自动还原"
        case .custom: return "将远端屏幕临时调整为指定分辨率"
        case .fitWidth: return "保持远端原始比例显示完整画面，支持双指缩放"
        }
    }
}

enum StreamQuality: String, CaseIterable, Identifiable {
    case auto, hd, smooth, saver // "hd" is 原画: kept as rawValue so saved choices carry over

    var id: String { rawValue }

    var title: String {
        switch self {
        case .auto: return say("自动", "Auto")
        case .hd: return say("原画", "Original")
        case .smooth: return say("流畅", "Smooth")
        case .saver: return say("省流量", "Data saver")
        }
    }

    var detail: String {
        switch self {
        case .auto: return say("匹配屏幕清晰度，随网络实时调节", "Matches screen clarity and adapts to network")
        case .hd: return say("锁定原生最高分辨率，弱网优先降帧保清晰", "Locks native resolution; drops frame rate first when slow")
        case .smooth: return say("1080p 优先高帧率与低延迟响应", "1080p; prioritizes high frame rate and low latency")
        case .saver: return say("720p 低码率，适合移动热点与计费网络", "720p low bitrate for mobile hotspots")
        }
    }

    /// fps, max width in pixels, JPEG/video quality, adaptive.
    var params: (Int, Int, Int, Bool) {
        switch self {
        case .auto: return (60, 2880, 90, true)
        case .hd: return (60, 3840, 94, false)
        case .smooth: return (60, 1920, 74, true)
        case .saver: return (15, 1280, 52, false)
        }
    }

    var locksResolution: Bool { self == .hd }

    /// Whether to ask for full colour detail (HEVC 4:4:4, sharp coloured text): always at 原画;
    /// on 自动 when the phone isn't on a metered network and the computer is reached directly.
    func fullColour(direct: Bool) -> Bool {
        switch self {
        case .hd: return true
        case .auto: return direct && !NetworkWatch.shared.metered
        case .smooth, .saver: return false
        }
    }

    /// The old 彩色文字更清晰 switch, folded into 画质: if it was on, 原画.
    static func migrateFullChroma() {
        let d = UserDefaults.standard
        guard d.object(forKey: "fullChroma") != nil else { return }
        if d.bool(forKey: "fullChroma"), (d.string(forKey: "streamQuality") ?? "auto") == "auto" {
            d.set(StreamQuality.hd.rawValue, forKey: "streamQuality")
        }
        d.removeObject(forKey: "fullChroma")
    }
}

enum StreamCodecPref: String, CaseIterable, Identifiable {
    case auto = "auto"
    case hevc444 = "hevc444"
    case hevc = "hevc"
    case h264 = "h264"

    static let key = "streamCodec"
    var id: String { rawValue }

    var shortTitle: String {
        switch self {
        case .auto: return say("自动", "Auto")
        case .hevc444: return "4:4:4"
        case .hevc: return "HEVC"
        case .h264: return "H.264"
        }
    }
}

enum StreamFPSPref: Int, CaseIterable, Identifiable {
    case auto = 0
    case fps30 = 30
    case fps60 = 60
    case fps120 = 120

    static let key = "streamFPS"
    var id: Int { rawValue }

    var shortTitle: String {
        switch self {
        case .auto: return say("自动", "Auto")
        case .fps30: return say("30帧", "30")
        case .fps60: return say("60帧", "60")
        case .fps120: return say("120帧", "120")
        }
    }
}

enum StreamTitlePref: String, CaseIterable, Identifiable {
    case auto = "auto"
    case hidden = "hidden"
    case pinned = "pinned"

    static let key = "streamTitleMode"
    var id: String { rawValue }

    var shortTitle: String {
        switch self {
        case .auto: return say("自动", "Auto")
        case .hidden: return say("隐藏", "Hide")
        case .pinned: return say("常显", "Pin")
        }
    }
}

/// Whether the phone is on a metered network (cellular, a personal hotspot).
final class NetworkWatch {
    static let shared = NetworkWatch()
    /// Posted on the main thread when metered changes.
    static let changed = Notification.Name("anyremote.metered-changed")
    static let routeChanged = Notification.Name("anyremote.route-changed")

    struct LinkHistory {
        enum Link { case offline, wifi, cellular, wired, other }
        private var previous: Link?

        mutating func update(_ next: Link) -> Bool {
            defer { previous = next }
            return previous != nil && next != .offline && next != previous
        }
    }

    private var history = LinkHistory() // monitor's serial queue only
    private let monitor = NWPathMonitor()
    private let lock = NSLock()
    private var _metered = false
    var metered: Bool { lock.lock(); defer { lock.unlock() }; return _metered }

    private init() {
        monitor.pathUpdateHandler = { [weak self] path in
            guard let self else { return }
            let link: LinkHistory.Link
            if path.status != .satisfied { link = .offline }
            else if path.usesInterfaceType(.wifi) { link = .wifi }
            else if path.usesInterfaceType(.cellular) { link = .cellular }
            else if path.usesInterfaceType(.wiredEthernet) { link = .wired }
            else { link = .other }
            if self.history.update(link) {
                DispatchQueue.main.async { NotificationCenter.default.post(name: Self.routeChanged, object: nil) }
            }
            let now = path.isExpensive || path.isConstrained
            self.lock.lock()
            let changed = now != self._metered
            self._metered = now
            self.lock.unlock()
            if changed { DispatchQueue.main.async { NotificationCenter.default.post(name: Self.changed, object: nil) } }
        }
        monitor.start(queue: DispatchQueue(label: "anyremote.network-watch"))
    }
}

/// The window being shown full screen.
struct StreamTarget: Identifiable, Equatable {
    var app: AppEntry
    var window: WindowInfo

    var id: UInt32 { window.windowID }

    /// A whole screen rather than one window (protocol.DisplayStreamFlag).
    var isDesktop: Bool { window.windowID & 0x8000_0000 != 0 }

    /// Locked desktop entered before the host reports any active displays: shows LockPage and
    /// swaps to the real display as soon as it wakes/unlocks.
    var isPendingDesktop: Bool { window.windowID == 0x8000_0000 }

    static var pendingDesktop: StreamTarget {
        StreamTarget(app: AppEntry(id: "desktop", name: "整个桌面"),
                     window: WindowInfo(windowID: 0x8000_0000, appName: "整个桌面", title: "显示器", bounds: Rect()))
    }

    static func desktop(_ d: DisplayInfo) -> StreamTarget {
        StreamTarget(app: AppEntry(id: "desktop", name: "整个桌面"),
                     window: WindowInfo(windowID: d.displayID, appName: "整个桌面", title: d.name, bounds: d.bounds))
    }
}

/// Decodes the computer's H.264 or HEVC video (Annex-B, as the Go core passes it on) in hardware.
final class H264Decoder {
    private var session: VTDecompressionSession?
    private var format: CMVideoFormatDescription?
    private var vps = Data(), sps = Data(), pps = Data()
    private var hevc = false
    /// Whether the chip decodes the video; nil before any, or when the system doesn't tell.
    private(set) var hardware: Bool?

    deinit { reset() }

    func reset() {
        if let s = session { VTDecompressionSessionInvalidate(s) }
        session = nil
        format = nil
    }

    /// The NAL units in data, without their start codes.
    private static func nalUnits(_ data: Data) -> [Data] {
        var units: [Data] = []
        let b = [UInt8](data)
        var i = 0, start = -1
        while i + 2 < b.count {
            if b[i] == 0, b[i + 1] == 0, b[i + 2] == 1 {
                if start >= 0 {
                    var end = i
                    if end > start, b[end - 1] == 0 { end -= 1 } // a 4-byte start code's leading zero
                    units.append(Data(b[start..<end]))
                }
                i += 3
                start = i
                continue
            }
            i += 1
        }
        if start >= 0, start < b.count { units.append(Data(b[start...])) }
        return units
    }

    private func makeSession() -> Bool {
        reset()
        var fmt: CMVideoFormatDescription?
        let sets = hevc ? [vps, sps, pps] : [sps, pps]
        let ok: Bool = {
            let datas = sets.map { [UInt8]($0) }
            var ptrs: [UnsafePointer<UInt8>] = []
            var keep: [UnsafeMutablePointer<UInt8>] = []
            for d in datas {
                let m = UnsafeMutablePointer<UInt8>.allocate(capacity: d.count)
                m.initialize(from: d, count: d.count)
                keep.append(m)
                ptrs.append(UnsafePointer(m))
            }
            defer { keep.forEach { $0.deallocate() } }
            let sizes = datas.map(\.count)
            if hevc {
                return CMVideoFormatDescriptionCreateFromHEVCParameterSets(
                    allocator: nil, parameterSetCount: ptrs.count, parameterSetPointers: ptrs, parameterSetSizes: sizes,
                    nalUnitHeaderLength: 4, extensions: nil, formatDescriptionOut: &fmt) == noErr
            }
            return CMVideoFormatDescriptionCreateFromH264ParameterSets(
                allocator: nil, parameterSetCount: ptrs.count, parameterSetPointers: ptrs, parameterSetSizes: sizes,
                nalUnitHeaderLength: 4, formatDescriptionOut: &fmt) == noErr
        }()
        guard ok, let fmt else { return false }
        let attrs = [kCVPixelBufferPixelFormatTypeKey: kCVPixelFormatType_32BGRA,
                     kCVPixelBufferIOSurfacePropertiesKey: [:] as CFDictionary] as CFDictionary
        var s: VTDecompressionSession?
        guard VTDecompressionSessionCreate(allocator: nil, formatDescription: fmt, decoderSpecification: nil,
                                           imageBufferAttributes: attrs, outputCallback: nil,
                                           decompressionSessionOut: &s) == noErr, let s else { return false }
        VTSessionSetProperty(s, key: kVTDecompressionPropertyKey_RealTime, value: kCFBooleanTrue)
        var hw: CFTypeRef?
        hardware = VTSessionCopyProperty(s, key: kVTDecompressionPropertyKey_UsingHardwareAcceleratedVideoDecoder,
                                         allocator: nil, valueOut: &hw) == noErr ? hw as? Bool : nil
        session = s
        format = fmt
        return true
    }

    enum Result { case picture(CVPixelBuffer), nothing, failed }

    func decode(_ data: Data, hevc isHEVC: Bool) -> Result {
        if isHEVC != hevc {
            hevc = isHEVC
            reset()
            vps = Data(); sps = Data(); pps = Data()
        }
        var frame: [Data] = []
        var newVPS: Data?, newSPS: Data?, newPPS: Data?
        for n in Self.nalUnits(data) where !n.isEmpty {
            let b = n[n.startIndex]
            if hevc {
                switch (b >> 1) & 0x3f {
                case 32: newVPS = n
                case 33: newSPS = n
                case 34: newPPS = n
                case 0...31: frame.append(n)
                default: break
                }
            } else {
                switch b & 0x1f {
                case 7: newSPS = n
                case 8: newPPS = n
                case 1, 5: frame.append(n)
                default: break
                }
            }
        }
        if let newSPS, let newPPS, (!hevc || newVPS != nil),
           newSPS != sps || newPPS != pps || (newVPS ?? Data()) != vps || session == nil {
            sps = newSPS
            pps = newPPS
            vps = newVPS ?? Data()
            guard makeSession() else { return .failed }
        }
        guard let session, let format, !frame.isEmpty else { return session == nil ? .failed : .nothing }

        var avcc = Data()
        for n in frame {
            var len = UInt32(n.count).bigEndian
            avcc.append(Data(bytes: &len, count: 4))
            avcc.append(n)
        }
        var block: CMBlockBuffer?
        guard CMBlockBufferCreateWithMemoryBlock(allocator: nil, memoryBlock: nil, blockLength: avcc.count, blockAllocator: nil,
                                                 customBlockSource: nil, offsetToData: 0, dataLength: avcc.count, flags: 0,
                                                 blockBufferOut: &block) == noErr, let block else { return .failed }
        let copied = avcc.withUnsafeBytes { CMBlockBufferReplaceDataBytes(with: $0.baseAddress!, blockBuffer: block, offsetIntoDestination: 0, dataLength: avcc.count) }
        guard copied == noErr else { return .failed }
        var sample: CMSampleBuffer?
        var size = avcc.count
        guard CMSampleBufferCreateReady(allocator: nil, dataBuffer: block, formatDescription: format, sampleCount: 1,
                                        sampleTimingEntryCount: 0, sampleTimingArray: nil, sampleSizeEntryCount: 1,
                                        sampleSizeArray: &size, sampleBufferOut: &sample) == noErr, let sample else { return .failed }
        var image: CVPixelBuffer?
        var failed = false
        let st = VTDecompressionSessionDecodeFrame(session, sampleBuffer: sample, flags: [], infoFlagsOut: nil) { status, _, buffer, _, _ in
            if status == noErr, let buffer {
                image = buffer // shown as it is: no copy into an image
            } else {
                failed = true
            }
        }
        if st != noErr || failed {
            if st == kVTInvalidSessionErr { reset() } // the app was in the background
            return .failed
        }
        return image.map { .picture($0) } ?? .nothing
    }
}

/// A picture ready for the screen: a layer's contents (an image, or a decoded video frame's
/// surface, shown without copying) and its size in pixels.
struct Picture {
    let contents: Any
    let size: CGSize
    private let keep: CVPixelBuffer? // the decoded frame, alive while its surface is on screen

    init(_ image: CGImage) {
        contents = image
        size = CGSize(width: image.width, height: image.height)
        keep = nil
    }

    init?(_ buffer: CVPixelBuffer) {
        guard let surface = CVPixelBufferGetIOSurface(buffer)?.takeUnretainedValue() else { return nil }
        contents = surface
        size = CGSize(width: CVPixelBufferGetWidth(buffer), height: CVPixelBufferGetHeight(buffer))
        keep = buffer
    }

    /// As a video frame, for 画中画: an image is drawn into one.
    func pixels() -> CVPixelBuffer? {
        if let keep { return keep }
        let w = Int(size.width), h = Int(size.height)
        var made: CVPixelBuffer?
        CVPixelBufferCreate(nil, w, h, kCVPixelFormatType_32BGRA, [kCVPixelBufferIOSurfacePropertiesKey: [:] as CFDictionary] as CFDictionary, &made)
        guard let made else { return nil }
        CVPixelBufferLockBaseAddress(made, [])
        defer { CVPixelBufferUnlockBaseAddress(made, []) }
        CGContext(data: CVPixelBufferGetBaseAddress(made), width: w, height: h, bitsPerComponent: 8, bytesPerRow: CVPixelBufferGetBytesPerRow(made),
                  space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedFirst.rawValue | CGBitmapInfo.byteOrder32Little.rawValue)?
            .draw(contents as! CGImage, in: CGRect(origin: .zero, size: size))
        return made
    }
}

/// Checks whether an Annex-B H.264/HEVC access unit contains an IDR / IRAP keyframe NAL.
private func isAnnexBKeyframe(_ data: Data, hevc: Bool) -> Bool {
    data.withUnsafeBytes { raw -> Bool in
        guard let base = raw.bindMemory(to: UInt8.self).baseAddress else { return false }
        let n = raw.count
        var i = 0
        while i + 3 < n {
            var start = -1
            if base[i] == 0 && base[i + 1] == 0 {
                if base[i + 2] == 1 {
                    start = i + 3
                } else if i + 4 < n && base[i + 2] == 0 && base[i + 3] == 1 {
                    start = i + 4
                }
            }
            if start >= 0 && start < n {
                let b = base[start]
                if hevc {
                    let t = (b >> 1) & 0x3F
                    if t >= 16 && t <= 21 { return true }
                } else {
                    let t = b & 0x1F
                    if t == 5 { return true }
                }
                i = start + 1
            } else {
                i += 1
            }
        }
        return false
    }
}

protocol StreamVideoDecoder: AnyObject {
    var hardware: Bool? { get }
    func decode(_ data: Data, hevc: Bool) -> H264Decoder.Result
}

extension H264Decoder: StreamVideoDecoder {}

/// Receives the Go core's pictures on its goroutine and decodes them off the main thread: JPEG
/// (only the newest matters) or H.264/HEVC video (bounded queue with keyframe preemption).
final class FrameReceiver: NSObject, MobilecoreFrameSinkProtocol {
    private static let maxPendingVideo = 6
    private static let keyframeReqInterval: CFTimeInterval = 0.38

    private let queue = DispatchQueue(label: "net.0oq.anyremote.decode", qos: .userInteractive)
    private var busy = false
    private let lock = NSLock()
    private let decoder: StreamVideoDecoder

    init(decoder: StreamVideoDecoder = H264Decoder()) {
        self.decoder = decoder
        super.init()
    }

    private var showing = false // a picture is on its way to the screen
    private var pending: Picture?
    private var pendingVideo: [(data: Data, hevc: Bool, key: Bool)] = []
    private var drainScheduled = false
    private var waitingForKeyframe = true
    private var lastKeyframeReqAt: CFTimeInterval = 0
    var onImage: ((Picture) -> Void)?
    /// A picture couldn't be decoded: the computer should send a keyframe.
    var onNeedKeyframe: (() -> Void)?
    /// Pictures keep failing to decode (this phone can't do what was asked): ask for plainer video.
    var onCantDecode: (() -> Void)?
    private var failures = 0
    /// How long decoding a picture takes, smoothed, in milliseconds.
    private(set) var decodeMs: Double = 0
    private var fpsWindowStart: CFTimeInterval = 0
    private var fpsFrames = 0
    private var lastDecodedAt: CFTimeInterval = 0
    private var measuredFPS: Double = 0
    var hardware: Bool? { decoder.hardware }

    /// Real locally decoded/rendered FPS over the recent window (0 when still).
    var decodedFPS: Double {
        lock.lock()
        let last = lastDecodedAt
        let fps = measuredFPS
        lock.unlock()
        if last == 0 || CACurrentMediaTime() - last > 1.5 { return 0 }
        return fps
    }

    private func noteDecode(_ t0: CFTimeInterval) {
        let now = CACurrentMediaTime()
        let ms = (now - t0) * 1000
        decodeMs = decodeMs == 0 ? ms : decodeMs * 0.8 + ms * 0.2
        lock.lock()
        lastDecodedAt = now
        if fpsWindowStart == 0 {
            fpsWindowStart = now
            fpsFrames = 1
        } else {
            fpsFrames += 1
            let elapsed = now - fpsWindowStart
            if elapsed >= 0.5 {
                measuredFPS = Double(fpsFrames) / elapsed
                fpsWindowStart = now
                fpsFrames = 0
            }
        }
        lock.unlock()
    }

    private var retryScheduled = false

    private func requestKeyframeThrottled() {
        lock.lock()
        guard waitingForKeyframe, !retryScheduled else { lock.unlock(); return }
        let now = CACurrentMediaTime()
        let delay = Self.keyframeReqInterval - (now - lastKeyframeReqAt)
        if delay > 0 {
            // A static Mac screen may send nothing else after a failed replacement
            // keyframe. Defer this request instead of relying on another delta.
            retryScheduled = true
            lock.unlock()
            queue.asyncAfter(deadline: .now() + delay) { [weak self] in
                guard let self else { return }
                self.lock.lock()
                self.retryScheduled = false
                self.lock.unlock()
                self.requestKeyframeThrottled()
            }
            return
        }
        lastKeyframeReqAt = now
        lock.unlock()
        onNeedKeyframe?()
    }

    private func drainVideo() {
        while true {
            lock.lock()
            if pendingVideo.isEmpty {
                drainScheduled = false
                lock.unlock()
                return
            }
            let item = pendingVideo.removeFirst()
            lock.unlock()

            let t0 = CACurrentMediaTime()
            switch decoder.decode(item.data, hevc: item.hevc) {
            case .picture(let buffer):
                failures = 0
                noteDecode(t0)
                if let pic = Picture(buffer) { show(pic) }
            case .failed:
                failures += 1
                if failures == 4 { onCantDecode?() }
                // A keyframe arriving during decode already replaced every dependent
                // picture. Keep that new sequence even if the old decode failed.
                lock.lock()
                if pendingVideo.first?.key == true {
                    lock.unlock()
                    continue
                }
                waitingForKeyframe = true
                pendingVideo.removeAll(keepingCapacity: true)
                lock.unlock()
                requestKeyframeThrottled()
            case .nothing:
                break
            }
        }
    }

    /// Shows img, skipping pictures the screen didn't get to.
    private func show(_ img: Picture) {
        lock.lock()
        pending = img
        let schedule = !showing
        showing = true
        lock.unlock()
        guard schedule else { return }
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            self.lock.lock()
            let img = self.pending
            self.pending = nil
            self.showing = false
            self.lock.unlock()
            if let img { self.onImage?(img) }
        }
    }

    func onFrame(_ windowID: Int64, codec: Int, width: Int, height: Int, seq: Int64, data: Data?) {
        guard let data else { return }
        if codec == 2 || codec == 4 {
            let hevc = codec == 4
            let isKey = isAnnexBKeyframe(data, hevc: hevc)
            var shouldSchedule = false
            var needKey = false
            lock.lock()
            if isKey {
                pendingVideo.removeAll(keepingCapacity: true)
                waitingForKeyframe = false
                pendingVideo.append((data, hevc, isKey))
            } else if waitingForKeyframe {
                needKey = true
            } else if pendingVideo.count >= Self.maxPendingVideo {
                pendingVideo.removeAll(keepingCapacity: true)
                waitingForKeyframe = true
                needKey = true
            } else {
                pendingVideo.append((data, hevc, isKey))
            }
            if !pendingVideo.isEmpty && !drainScheduled {
                drainScheduled = true
                shouldSchedule = true
            }
            lock.unlock()
            if needKey { requestKeyframeThrottled() }
            if shouldSchedule {
                queue.async { [weak self] in self?.drainVideo() }
            }
            return
        }
        guard codec == 1 else { return }
        lock.lock()
        if busy { lock.unlock(); return } // still decoding the last one: skip, a newer one follows
        busy = true
        lock.unlock()
        queue.async { [weak self] in
            defer {
                self?.lock.lock()
                self?.busy = false
                self?.lock.unlock()
            }
            let t0 = CACurrentMediaTime()
            let opts = [kCGImageSourceShouldCacheImmediately: true] as CFDictionary
            guard let src = CGImageSourceCreateWithData(data as CFData, nil),
                  let img = CGImageSourceCreateImageAtIndex(src, 0, opts) else { return }
            self?.noteDecode(t0)
            self?.show(Picture(img))
        }
    }
}

/// A display link's target that doesn't keep the session alive.
private final class FlingTick: NSObject {
    private let run: (CADisplayLink) -> Void
    init(_ run: @escaping (CADisplayLink) -> Void) { self.run = run }
    @objc func tick(_ link: CADisplayLink) { run(link) }
}

/// A lost picture can leave the decoder with no more input. Check only after
/// interaction, since an idle Mac can legitimately send no pictures for hours.
@MainActor
final class InputPictureCheck {
    private var pending: Task<Void, Never>?

    func afterInput(delay: Duration = .seconds(1.5), refresh: @escaping () -> Void) {
        guard pending == nil else { return }
        pending = Task { [weak self] in
            do { try await Task.sleep(for: delay) } catch { return }
            guard let self, !Task.isCancelled else { return }
            self.pending = nil
            refresh()
        }
    }

    func cancel() {
        pending?.cancel()
        pending = nil
    }
}

/// One window shown on the phone: its stream, how it fits the screen, and the input sent back.
@MainActor
final class StreamSession: ObservableObject {
    let target: StreamTarget
    @Published var mode: PortraitMode {
        didSet {
            guard mode != oldValue else { return }
            // Each computer keeps its own.
            if target.isDesktop { own.mode = mode.rawValue } else { own.windowMode = mode.rawValue }
            applyMode(from: oldValue)
        }
    }
    /// 显示方向: the picture turned a quarter, to hold the phone sideways with its rotation locked.
    @Published private(set) var turned: Bool {
        didSet {
            guard turned != oldValue else { return }
            own.turned = turned
            // The phone's shape, turned with it.
            guard mode == .reflow, running, viewport.width > 0 else { return }
            if target.isDesktop { pushSettings(restart: false) } else { shapeWindow() }
        }
    }

    private(set) var orientationPref: Bool?

    func turn(_ on: Bool) {
        orientationPref = on
        turned = on
        SystemOrientation.apply(on)
    }

    /// The space for the picture as the computer's side of it lies: turned with it.
    private var area: CGSize { laid(viewport) }

    private func laid(_ space: CGSize) -> CGSize {
        Self.turns(turned, in: space) ? CGSize(width: space.height, height: space.width) : space
    }

    /// Whether the picture is turned in this space: one that is wide already needs no turning.
    nonisolated static func turns(_ turned: Bool, in space: CGSize) -> Bool {
        turned && space.height > space.width
    }

    /// The picture is turned now, and the bar's words with it.
    var pictureTurned: Bool { Self.turns(turned, in: viewport) }

    @Published var quality: StreamQuality {
        didSet {
            own.quality = quality.rawValue
            pushSettings(restart: false)
        }
    }
    @Published var codecPref: StreamCodecPref {
        didSet {
            UserDefaults.standard.set(codecPref.rawValue, forKey: StreamCodecPref.key)
            if codecPref == .hevc444 || codecPref == .auto {
                cantFullColour = false
            }
            pushSettings(restart: false)
        }
    }
    @Published var fpsPref: StreamFPSPref {
        didSet {
            UserDefaults.standard.set(fpsPref.rawValue, forKey: StreamFPSPref.key)
            pushSettings(restart: false)
        }
    }
    @Published var titlePref: StreamTitlePref {
        didSet {
            UserDefaults.standard.set(titlePref.rawValue, forKey: StreamTitlePref.key)
        }
    }
    @Published private(set) var hasPicture = false
    // Keep the last image on screen while waiting for this stream to catch up.
    @Published private(set) var needsPicture = true

    func expectPicture() {
        if !needsPicture { needsPicture = true }
    }

    /// What was on this phone's screen when it switched here from another window or screen of the same
    /// computer: shown until the first picture, instead of nothing.
    let before: Picture?
    /// The newest picture of the stream in front, and whose it is.
    private static var latest: (session: ObjectIdentifier, host: String, picture: Picture)?
    @Published private(set) var frameSize: CGSize = .zero
    /// The space the picture has on the phone (keyboard down), which reflow shapes the window like.
    var viewport: CGSize = .zero {
        didSet {
            if Self.turns(turned, in: viewport) != Self.turns(turned, in: oldValue) {
                DispatchQueue.main.async { [weak self] in self?.objectWillChange.send() } // the bar's words turn
            }
            let reshaped = shape.take(viewport, known: target.isDesktop ? KnownHeights().height(at: viewport.width) : 0)
            if reshaped, target.isDesktop { KnownHeights().keep(shape.size) }
            guard mode == .reflow, running, viewport.width > 0 else { return }
            if target.isDesktop {
                // The computer's phone-shaped screen follows: made on the first measure, turned
                // with the phone. Less height doesn't reshape it (DesktopShape): that made it jump
                // while picking a window.
                guard oldValue.width > 0 else { pushSettings(restart: true); return }
                // Once it settles: a foldable opening passes through a shape in between, and each
                // one sent has the computer switch its screen.
                if reshaped { pushWhenSettled() }
                return
            }
            guard oldValue.width > 0 else { shapeWindow(); return } // the first measure: reshape to it
            let before = oldValue.height / oldValue.width, after = viewport.height / viewport.width
            if abs(after - before) / before > 0.03 { shapeWindow() } // e.g. the shortcut bar changed height
        }
    }
    private var shape = DesktopShape()

    /// How much the computer's phone-shaped screen (or reflowed window) has on it.
    @Published var room: ScreenRoom {
        didSet {
            guard room != oldValue else { return }
            own.room = room.rawValue
            guard running, mode == .reflow else { return }
            if target.isDesktop {
                pushSettings(restart: false)
            } else if viewport.width > 0 {
                shapeWindow()
            }
        }
    }
    /// The size of the computer's screen with 自定义.
    @Published var size: ScreenSize {
        didSet {
            guard size != oldValue else { return }
            own.size = size.saved
            if running, target.isDesktop, mode == .custom { pushSettings(restart: false) }
        }
    }
    /// The phone's keyboard is up for typing to the computer.
    @Published var keyboardUp = false { didSet { if !keyboardUp { command = false } } }
    /// Bumped each time a remote click lands in an editable text box.
    @Published var textFocusTick = 0
    /// ⌘ is held for the next key, as the terminal's Ctrl is.
    @Published var command = false
    /// The trackpad's cursor, relative to the window (the whole desktop's mouse).
    @Published var gameCamera = false
    @Published var cursor = CGPoint(x: 0.5, y: 0.5)
    /// How fingers control the whole desktop: trackpad (鼠标), direct touch (触摸), or virtual joystick (摇杆), per computer.
    @Published var controlMode: ControlMode {
        didSet { if target.isDesktop { own.controlMode = controlMode.rawValue } }
    }
    @Published var joystickAction: JoystickAction {
        didSet { own.joystickAction = joystickAction.rawValue }
    }
    @Published var leftStickKeys: LeftStickKeys {
        didSet { own.leftStickKeys = leftStickKeys.rawValue }
    }
    @Published var joystickSpeed: JoystickSpeed {
        didSet { own.joystickSpeed = joystickSpeed.rawValue }
    }
    var pointer: Bool { controlMode == .mouse }

    /// 隐私屏保: the computer's own screens go black while this phone watches its whole desktop.
    /// On unless turned off.
    @Published var privacy: Bool = UserDefaults.standard.object(forKey: "desktopPrivacy") as? Bool ?? true {
        didSet {
            if target.isDesktop || own.privacy != nil { own.privacy = privacy } else { UserDefaults.standard.set(privacy, forKey: "desktopPrivacy") }
            if running { pushSettings(restart: false) }
        }
    }

    /// The computer's own settings (编辑): what is set there is also changed there from here.
    private var own: ComputerPrefs {
        didSet {
            guard own != oldValue, let model else { return }
            own.sound = model.prefs(hostID).sound // the model's to change (声音)
            model.setPrefs(hostID, own)
        }
    }
    let hostID: String
    var hostOS: String? { model?.snapshot?.host.os }

    private weak var model: AppModel?
    private let receiver = FrameReceiver()
    private let pictureCheck = InputPictureCheck()
    var decodeMs: Double { receiver.decodeMs }
    var decodedFPS: Double { receiver.decodedFPS }
    /// Whether the chip decodes the video (H264Decoder.hardware).
    var hardwareDecoding: Bool? { receiver.hardware }
    private var resized = false // this session resized the window (reflow): restore it on the way out
    private(set) var running = false
    var onImage: ((Picture) -> Void)?
    var onClickPoint: ((CGPoint) -> Void)?

    /// Shown beside another window (split screen): its stream runs alongside the first one's.
    let alongside: Bool

    /// 画中画, where the phone has it; the first window's only.
    let pip: StreamPip?
    @Published private(set) var inPip = false

    init(target: StreamTarget, model: AppModel, alongside: Bool = false) {
        self.target = target
        self.model = model
        self.alongside = alongside
        pip = StreamPip.supported && !alongside ? StreamPip() : nil
        hostID = model.connection.host.hostID
        let own = model.prefs(hostID)
        self.own = own
        let d = UserDefaults.standard
        if d.object(forKey: "desktopDefaults2") == nil {
            // The whole desktop now starts worked with a mouse.
            d.set(true, forKey: "desktopDefaults2")
            d.removeObject(forKey: "desktopMode")
            d.removeObject(forKey: "desktopPointer")
            d.removeObject(forKey: ControlMode.desktopKey)
        }
        controlMode = target.isDesktop ? (own.controlMode.flatMap(ControlMode.init(rawValue:)) ?? ControlMode.loadDesktop(from: d)) : .touch
        joystickAction = own.joystickAction.flatMap(JoystickAction.init(rawValue:)) ?? JoystickAction(rawValue: d.string(forKey: JoystickAction.key) ?? "") ?? .dual
        leftStickKeys = own.leftStickKeys.flatMap(LeftStickKeys.init(rawValue:)) ?? LeftStickKeys(rawValue: d.string(forKey: JoystickAction.leftKeysKey) ?? "") ?? .wasd
        joystickSpeed = own.joystickSpeed.flatMap(JoystickSpeed.init(rawValue:)) ?? JoystickSpeed(rawValue: d.string(forKey: JoystickSpeed.key) ?? "") ?? .normal
        // Half a screen (split) shows the whole window, as it is: no trackpad, not turned.
        mode = alongside ? .fitWidth : target.isDesktop ? PortraitMode.desktop(own) : PortraitMode.window(own)
        orientationPref = alongside ? nil : PortraitMode.orientationPref(own, desktop: target.isDesktop)
        turned = !alongside && PortraitMode.turned(own, desktop: target.isDesktop)
        before = alongside || PortraitMode.turned(own, desktop: target.isDesktop) || Self.latest?.host != model.connection.host.hostID ? nil : Self.latest?.picture
        let macWindow = !target.isDesktop && model.snapshot?.host.os == "darwin"
        room = ScreenRoom.of(own, macWindowScale: macWindow ? UIScreen.main.scale : 0)
        size = ScreenSize.of(own)
        quality = StreamQuality(rawValue: own.quality ?? d.string(forKey: "streamQuality") ?? "") ?? .auto
        codecPref = StreamCodecPref(rawValue: d.string(forKey: StreamCodecPref.key) ?? "") ?? .auto
        fpsPref = StreamFPSPref(rawValue: d.integer(forKey: StreamFPSPref.key)) ?? .auto
        titlePref = StreamTitlePref(rawValue: d.string(forKey: StreamTitlePref.key) ?? "") ?? .auto
        if let p = own.privacy { privacy = p }
        // From Wi-Fi to cellular with the stream going on (Tailscale keeps the connection), or back.
        meteredWatch = NotificationCenter.default.publisher(for: NetworkWatch.changed).sink { [weak self] _ in
            guard let self, self.running else { return }
            self.pushSettings(restart: false)
        }
        let wid = Int64(target.window.windowID)
        receiver.onNeedKeyframe = { [weak self] in
            DispatchQueue.main.async {
                guard let self, self.running else { return }
                self.core?.requestWindowKeyframe(wid)
            }
        }
        receiver.onCantDecode = { [weak self] in
            DispatchQueue.main.async {
                guard let self, self.sentCodec == "hevc444", !self.cantFullColour else { return }
                self.cantFullColour = true // this phone can't decode full colour: plain HEVC instead
                if self.running { self.pushSettings(restart: true) }
            }
        }
        receiver.onImage = { [weak self] img in
            guard let self else { return }
            self.pictureCheck.cancel()
            let size = img.size
            if size != self.frameSize { self.frameSize = size }
            if !self.hasPicture { self.hasPicture = true }
            if self.needsPicture { self.needsPicture = false }
            if self.running, !self.alongside, !self.turned, let host = self.model?.connection.host.hostID {
                Self.latest = (ObjectIdentifier(self), host, img)
            }
            self.onImage?(img)
            self.pip?.show(img)
        }
        pip?.changed = { [weak self] in
            guard let self, let pip = self.pip else { return }
            self.inPip = pip.on
            if self.running { self.pushSettings(restart: false) } // as many pixels as it needs
        }
        pip?.left = { [weak self] in
            self?.stop()
            self?.model?.leftForGood()
        }
        pip?.locked = { [weak self] lock in lock ? self?.stop(away: true) : self?.start() } // nobody sees it on a locked phone
        // Dropped with the app away, where its page may not hear of it.
        reconnected = model.$connection.map(\.phase).removeDuplicates().dropFirst().sink { [weak self] phase in
            guard phase == .connected else { return }
            DispatchQueue.main.async { if let self, self.pip?.away == true, self.running { self.resume() } }
        }
    }

    private var reconnected: AnyCancellable?

    /// The picture's area as measured. With the app away it is the system trying the page on in other
    /// shapes: only what it is on coming back counts.
    func measured(_ size: CGSize) {
        if pip?.away == true { measuredAway = size } else { viewport = size }
    }
    private var measuredAway: CGSize?

    /// Back in front with the picture still running.
    func cameBack() {
        pip?.cameBack()
        if let size = measuredAway { viewport = size }
        measuredAway = nil
    }

    private var core: MobilecoreCore? {
        guard let model, model.connection.host.hostID == hostID else { return nil }
        return model.core
    }
    private var windowID: Int64 { Int64(target.window.windowID) }

    /// The window as the computer last described it, for its size in points.
    var liveWindow: WindowInfo {
        if target.isDesktop {
            var w = target.window
            if let d = model?.snapshot?.displays.first(where: { $0.displayID == w.windowID }) { w.bounds = d.bounds }
            return w
        }
        return model?.snapshot?.apps.lazy.flatMap(\.windows).first { $0.windowID == target.window.windowID } ?? target.window
    }

    func start() {
        // Not in front (opened in the background, or put away before it got here): no picture,
        // and no privacy curtain on the computer for nobody to look at. It starts on coming back.
        guard UIApplication.shared.applicationState != .background || pip?.on == true else { return }
        guard !target.isPendingDesktop else { return }
        expectPicture()
        running = true
        if let pip { model?.pip = pip }
        core?.setWindowSink(windowID, s: receiver)
        if awaitsViewport {
            // 跟随手机: the first measure of the picture area starts the stream (viewport's didSet).
            // Asked for before that, the computer would show the screen as it is, and then have to
            // start all over. Should no measure come, it starts anyway.
            DispatchQueue.main.asyncAfter(deadline: .now() + 1) { [weak self] in
                guard let self, self.running, self.awaitsViewport else { return }
                self.pushSettings(restart: true)
            }
        } else {
            pushSettings(restart: true)
        }
        // Reflow waits for the picture area's size when it isn't known yet (viewport's didSet).
        if !target.isDesktop, mode != .reflow || viewport.width > 0 { shapeWindow() }
    }

    func stop(away: Bool = false) {
        releasePhysicalModifiers()
        pictureCheck.cancel()
        running = false
        if Self.latest?.session == ObjectIdentifier(self) { Self.latest = nil }
        stopFling()
        core?.setWindowSink(windowID, s: nil)
        if alongside {
            core?.stopWindowStream(windowID) // only this pane: the other keeps going
        } else if model?.streaming.map({ $0.id == target.id }) ?? true {
            // Switching to another window: its session has (or will have) the stream, so leave it
            // alone and only give this window back its size.
            if away {
                core?.stopStreamAway()
            } else {
                core?.stopStream()
            }
            model?.streamStats = nil
        }
        if resized { model?.restore(target.window) }
        resized = false
    }

    /// Starts the stream again after the connection comes back.
    func resume() {
        start()
    }

    /// How wide the picture shows on the phone, in points. The computer sends no more pixels than
    /// that needs (a little over the screen's own, at most 2.5 a point), so a window shown small
    /// costs less to encode, send and decode; zooming in asks for more again.
    var shownWidth: CGFloat = 0 {
        didSet {
            guard running, shownWidth > 0 else { return }
            let want = widthCap(for: shownWidth)
            guard abs(Double(want - sentWidthCap)) / Double(max(1, sentWidthCap)) > 0.15 else { return }
            pushWhenSettled() // a pinch settles first
        }
    }

    /// Sends the settings once the picture's size has stopped changing.
    private func pushWhenSettled() {
        widthWork?.cancel()
        let work = DispatchWorkItem { [weak self] in
            guard let self, self.running else { return }
            self.pushSettings(restart: false)
        }
        widthWork = work
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.35, execute: work)
    }
    private var sentWidthCap = 0
    private var meteredWatch: AnyCancellable?
    private var widthWork: DispatchWorkItem?

    private func widthCap(for points: CGFloat) -> Int {
        Self.widthCap(pixels: points * UIScreen.main.scale)
    }

    /// As many pixels as the phone shows it with: fewer are blown up again there, and more scaled down
    /// twice, both of which blur small text.
    nonisolated static func widthCap(pixels: CGFloat) -> Int {
        max(640, Int((pixels / 2).rounded(.up)) * 2)
    }

    /// This phone failed to decode full colour once: plain HEVC from then on.
    private var cantFullColour = false
    /// The video last asked for.
    private var sentCodec = ""

    /// The video to ask for: respects user's explicit codec choice, or picks HEVC 4:4:4 / HEVC automatically.
    private var codec: String {
        switch codecPref {
        case .h264:
            return "h264"
        case .hevc:
            return "hevc"
        case .hevc444:
            return cantFullColour ? "hevc" : "hevc444"
        case .auto:
            guard !cantFullColour, let c = model?.connection else { return "hevc" }
            return quality.fullColour(direct: !c.throughRelay) ? "hevc444" : "hevc"
        }
    }

    /// The size of the screen the computer makes for this phone (跟随手机, 自定义), in its points; zero: its own.
    private var displayFit: (Int, Int) {
        if target.isDesktop, mode == .custom { return (size.width, size.height) }
        guard target.isDesktop, mode == .reflow, viewport.width > 0, viewport.height > 0 else { return (0, 0) }
        return room.screen(for: laid(shape.size), scale: UIScreen.main.scale)
    }

    /// The screen is to be phone-shaped, but the picture area's shape isn't known yet.
    private var awaitsViewport: Bool {
        target.isDesktop && mode == .reflow && (viewport.width <= 0 || viewport.height <= 0)
    }

    private func pushSettings(restart: Bool) {
        guard !target.isPendingDesktop else { return }
        // Nothing to change before the start that waits for the measure.
        if !restart, running, awaitsViewport { return }
        var restart = restart
        var (fps, w, q, adaptive) = quality.params
        let throughRelay = model?.connection.throughRelay != false
        // Zoomed in, 自动 shows more than 2880 pixels where they cost nothing; the computer still
        // sends them only while the network keeps up.
        let boost: Bool
        switch fpsPref {
        case .fps30:
            boost = false
        case .fps120:
            boost = !throughRelay
        case .auto, .fps60:
            boost = quality != .saver && !NetworkWatch.shared.metered && !throughRelay
        }
        core?.setBoost(boost)
        core?.setLockResolution(quality.locksResolution)
        if quality == .auto, boost { w = 3840 }
        switch fpsPref {
        case .fps30:
            fps = 30
        case .fps60:
            fps = 60
        case .fps120:
            fps = 120
        case .auto:
            if boost, UIScreen.main.maximumFramesPerSecond >= 120 { fps = 120 }
        }
        let (fitW, fitH) = displayFit
        // Its own size, not just the shape: the phone knows how many pixels it has.
        core?.setDisplaySize(fitW, height: fitH)
        core?.setPrivacy(privacy)
        let codec = self.codec
        if codec != sentCodec {
            core?.setStreamCodec(codec)
            if running, !sentCodec.isEmpty { restart = true } // a different video only comes with a new stream
            sentCodec = codec
        }
        if shownWidth > 0 { w = min(w, widthCap(for: shownWidth)) }
        if inPip { w = min(w, StreamPip.maxWidth) }
        sentWidthCap = w
        if restart {
            if alongside {
                core?.startStream(alongside: windowID, fps: fps, maxWidth: w, quality: q, adaptive: adaptive)
            } else {
                core?.startStream(windowID, fps: fps, maxWidth: w, quality: q, adaptive: adaptive)
            }
        } else {
            core?.updateStream(windowID, fps: fps, maxWidth: w, quality: q, adaptive: adaptive)
        }
    }

    private func applyMode(from old: PortraitMode) {
        if target.isDesktop {
            // To or from 跟随电脑, the computer drops or makes its screen for the phone with a new stream.
            if running { pushSettings(restart: (mode == .fitWidth) != (old == .fitWidth)) }
            return
        }
        if mode != .reflow || viewport.width > 0 { shapeWindow() }
    }

    /// The window's reflow size: scaled by ScreenRoom (大字 / 适中 / 更宽) so single-window streams match
    /// the desktop's text readability, as tall as the phone's picture area is in proportion.
    private var reflowSize: (Double, Double) {
        room.windowReflow(for: area, macWindowScale: hostOS == "darwin" ? UIScreen.main.scale : 0)
    }

    /// The size the window is to have while it is watched: the phone's shape. Nil: its own.
    private var wantedSize: (Double, Double)? { mode == .reflow ? reflowSize : nil }

    private func shapeWindow() {
        guard let (w, h) = wantedSize else {
            guard resized else { return }
            reflowGeneration += 1
            model?.restore(target.window)
            resized = false
            followResize()
            return
        }
        let before = liveWindow.bounds
        model?.resize(target.window, width: w, height: h)
        resized = true
        followResize()
        reflowGeneration += 1
        let gen = reflowGeneration
        // Once the computer reports the window's new size, see whether the app agreed to it.
        checkFit(gen: gen, before: before, tries: 6)
    }

    private var reflowGeneration = 0

    /// Waits for the computer to report the window at a new size before judging how narrow the app
    /// let it go. Judged on the size from before (news slow on a poor network, or not yet in after
    /// reconnecting), it looked like the app refused, and the window was stretched back out wide.
    private func checkFit(gen: Int, before: Rect, tries: Int) {
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.8) { [weak self] in
            guard let self, gen == self.reflowGeneration, self.running, let (w, h) = self.wantedSize else { return }
            let b = self.liveWindow.bounds
            let unchanged = abs(b.width - before.width) < 2 && abs(b.height - before.height) < 2
            if unchanged {
                // It may have come too early: the computer was still bringing the window from another
                // desktop or out of the Dock. Asked twice more; a window that can't be sized stays.
                if tries == 6 || tries == 4, abs(b.width - w) > 2 || abs(b.height - h) > 2 {
                    self.model?.resize(self.target.window, width: w, height: h)
                    self.followResize()
                }
                if tries > 1 {
                    self.model?.refreshState()
                    self.checkFit(gen: gen, before: before, tries: tries - 1)
                }
                return // still the old size: never widen the window on that
            }
            self.fitNarrowestWidth()
        }
    }

    /// Some apps won't go as narrow as reflow asks (Claude, for one, stops several hundred points
    /// wider). Then keep the width they allow and make the window taller, towards the phone's shape as
    /// far as text stays readable; the picture slides sideways over what is still wider (WideFill).
    private func fitNarrowestWidth() {
        guard mode == .reflow, running, resized, viewport.width > 0, viewport.height > 0 else { return }
        let b = liveWindow.bounds
        guard b.width > 0, b.height > 0 else { return }
        // Only ever a narrower window: wider than reflow asked means the news is stale, not that
        // the app refused (no app's minimum is past half the screen).
        guard b.width <= max(reflowSize.0 * 2.2, 1100) else { return }
        let want = area.width / area.height
        guard b.width / b.height > want * 1.04 else { return }
        let height = WideFill.height(width: b.width, screen: area, room: room)
        guard height > b.height * 1.04 else { return }
        model?.resize(target.window, width: b.width.rounded(), height: height.rounded())
        followResize()
    }

    /// The computer captures a window at the size it had when the stream began: once it has the new
    /// size, the stream is told again so the picture follows.
    private func followResize() {
        for delay in [0.15, 0.6] {
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak self] in
                guard let self, self.running else { return }
                self.pushSettings(restart: false)
            }
        }
    }

    // MARK: - Input

    private var lastClick: (at: Date, point: CGPoint, count: Int)?

    /// The computer is putting the windows in place: what is under a finger isn't what shows yet.
    var arranging: Bool { model?.arranging.contains(target.window.windowID) == true }

    private let physicalKeys = PhysicalKeyState()

    func handleHardwareKey(usage: UIKeyboardHIDUsage, isDown: Bool, typing: Bool, hasComposingText: Bool) -> Bool {
        physicalKeys.handle(
            usage: usage,
            isDown: isDown,
            typing: typing,
            hasComposingText: hasComposingText,
            onKeyHold: { [weak self] name, down, isRepeat in self?.keyHold(name, down: down, isRepeat: isRepeat) },
            onShortcut: { [weak self] name, mods in self?.key(name, modifiers: mods) }
        )
    }

    func releasePhysicalModifiers() {
        physicalKeys.releaseAll { [weak self] name, down, isRepeat in
            self?.keyHold(name, down: down, isRepeat: isRepeat)
        }
    }

    private func send(_ ev: [String: Any]) {
        // What was pressed before is still let go, and keys go to the window wherever it is.
        if arranging, let kind = ev["kind"] as? String, kind.hasPrefix("mouse"), kind != "mouse_up" { return }
        var e = ev
        if e["modifiers"] == nil, let kind = e["kind"] as? String,
           (kind == "mouse_down" || kind == "mouse_scroll"),
           !physicalKeys.activeModifiers.isEmpty {
            e["modifiers"] = physicalKeys.activeModifiers
        }
        e["window_id"] = Int(target.window.windowID)
        guard let data = try? JSONSerialization.data(withJSONObject: e), let json = String(data: data, encoding: .utf8) else { return }
        if alongside && (model?.connection.answers != true || model?.snapshot?.host.screenLocked == true) { return }
        core?.sendHostInput(hostID, eventJSON: json)
        if running, hasPicture, ev["kind"] as? String != "mouse_move" {
            pictureCheck.afterInput { [weak self] in
                guard let self, self.running, self.hasPicture else { return }
                self.core?.requestWindowKeyframe(self.windowID)
            }
        }
    }

    /// A click at p (relative to the window), counting quick repeats as double and triple clicks.
    /// A repeat goes where the first one went: Windows takes two clicks more than a few pixels
    /// apart, as a finger's are, for two single ones.
    func click(at finger: CGPoint, button: Int = 0) {
        stopFling()
        flushPending()
        var count = 1, p = finger
        if button == 0, let last = lastClick, Date().timeIntervalSince(last.at) < 0.35,
           hypot(last.point.x - p.x, last.point.y - p.y) < 0.03 {
            count = min(last.count + 1, 3)
            p = last.point
        }
        lastClick = button == 0 ? (Date(), p, count) : nil
        if button == 0 { onClickPoint?(p) }
        send(["kind": "mouse_down", "rx": p.x, "ry": p.y, "button": button, "click_count": count])
        send(["kind": "mouse_up", "rx": p.x, "ry": p.y, "button": button, "click_count": count])
    }

    func doubleClick(at p: CGPoint) {
        for n in 1...2 {
            send(["kind": "mouse_down", "rx": p.x, "ry": p.y, "button": 0, "click_count": n])
            send(["kind": "mouse_up", "rx": p.x, "ry": p.y, "button": 0, "click_count": n])
        }
    }

    func mouseDown(at p: CGPoint) { flushPending(); send(["kind": "mouse_down", "rx": p.x, "ry": p.y, "button": 0, "click_count": 1]) }
    // Moves and scrolls come faster than the computer's picture changes: send at most one of each
    // per screen refresh (the latest position; scroll amounts added up), so a quick swipe never
    // leaves a queue of stale steps for the computer to work through.
    private var pendingMove: [String: Any]?
    private var pendingScroll: (p: CGPoint, dx: Double, dy: Double)?
    private var scrollRest = ScrollRest()
    private var flushScheduled = false
    private var lastFlush: CFTimeInterval = 0

    private func scheduleFlush() {
        guard !flushScheduled else { return }
        // The first move after a pause goes at once; the ones close behind it wait their turn.
        let wait = lastFlush + 1.0 / 60 - CACurrentMediaTime()
        guard wait > 0.001 else { flushPending(); return }
        flushScheduled = true
        DispatchQueue.main.asyncAfter(deadline: .now() + wait) { [weak self] in
            guard let self, self.flushScheduled else { return } // a click sent it already
            self.flushPending()
        }
    }

    private func flushPending() {
        flushScheduled = false
        if pendingMove != nil || pendingScroll != nil { lastFlush = CACurrentMediaTime() }
        if let m = pendingMove { send(m) }
        pendingMove = nil
        if let sc = pendingScroll {
            let (dx, dy) = scrollRest.take(sc.dx, sc.dy)
            if dx != 0 || dy != 0 {
                send(["kind": "mouse_scroll", "rx": sc.p.x, "ry": sc.p.y, "delta_x": dx, "delta_y": dy])
            }
        }
        pendingScroll = nil
    }

    func mouseDrag(to p: CGPoint) {
        pendingMove = ["kind": "mouse_drag", "rx": p.x, "ry": p.y, "button": 0]
        scheduleFlush()
    }

    func mouseUp(at p: CGPoint) {
        onClickPoint?(p)
        flushPending() // the last move lands before the button goes up
        send(["kind": "mouse_up", "rx": p.x, "ry": p.y, "button": 0, "click_count": 1])
    }

    func mouseMove(to p: CGPoint) {
        pendingMove = ["kind": "mouse_move", "rx": p.x, "ry": p.y]
        scheduleFlush()
    }

    /// Scrolls at p by (dx, dy) points of the computer's window; positive dy shows what's above.
    func scroll(at p: CGPoint, dx: Double, dy: Double) {
        guard dx != 0 || dy != 0 else { return }
        let prev = pendingScroll
        pendingScroll = (p, (prev?.dx ?? 0) + dx, (prev?.dy ?? 0) + dy)
        scheduleFlush()
    }

    private var fling: ScrollFling?
    private var flingAt = CGPoint.zero
    private var flingLink: CADisplayLink?

    /// The finger let go while scrolling at p, at (vx, vy) points of the window a second: the
    /// scroll runs on and slows down.
    func fling(at p: CGPoint, vx: Double, vy: Double) {
        stopFling()
        guard running, let f = ScrollFling(vx: vx, vy: vy) else { return }
        fling = f
        flingAt = p
        let link = CADisplayLink(target: FlingTick { [weak self] in self?.flingStep($0) }, selector: #selector(FlingTick.tick(_:)))
        link.add(to: .main, forMode: .common)
        flingLink = link
    }

    private func flingStep(_ link: CADisplayLink) {
        guard running, !arranging, let (dx, dy) = fling?.step(min(0.1, link.targetTimestamp - link.timestamp)) else {
            stopFling()
            return
        }
        scroll(at: flingAt, dx: dx, dy: dy)
    }

    /// Stops a scroll that runs on; says whether there was one (the touch that stops it isn't a click).
    @discardableResult func stopFling() -> Bool {
        guard let link = flingLink else { return false }
        link.invalidate()
        flingLink = nil
        fling = nil
        return true
    }

    func key(_ name: String, modifiers: [String] = []) {
        stopFling()
        var modifiers = modifiers
        if command {
            command = false
            modifiers = StreamKey.held(modifiers)
        }
        send(["kind": "key_shortcut", "key": name, "modifiers": modifiers])
    }

    var supportsGameInput: Bool { model?.snapshot?.host.gameInput == true }

    func gameLook(_ delta: CGPoint) {
        send(["kind": "mouse_move", "game": true, "delta_x": delta.x, "delta_y": delta.y])
    }

    func gamePress(_ id: String, down: Bool) {
        if id.hasPrefix("m"), let button = Int(id.dropFirst()) {
            send(["kind": down ? "mouse_down" : "mouse_up", "game": true, "button": button])
        } else {
            send(["kind": down ? "key_down" : "key_up", "key": id, "game": true])
        }
    }

    func keyHold(_ name: String, down: Bool, isRepeat: Bool = false) {
        stopFling()
        send(["kind": down ? "key_down" : "key_up", "key": name, "repeat": isRepeat])
    }

    func type(_ text: String, submit: Bool) {
        var text = text
        while text.hasSuffix("\n") { text.removeLast() } // Return is the submit, not part of the text
        guard !text.isEmpty || submit else { return }
        if command {
            command = false
            if !submit, let k = StreamKey.typed(text) { return key(k.name, modifiers: k.modifiers) }
        }
        send(["kind": "ime_text", "text": text, "submit": submit ? "enter" : ""])
    }
}

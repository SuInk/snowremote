import Foundation
import AppKit
import CoreGraphics
import ApplicationServices
import ScreenCaptureKit
import CoreMedia
import CoreImage
import ImageIO
import UniformTypeIdentifiers
import Metal
import IOKit.pwr_mgt
import OpenDirectory
import dnssd
import VideoToolbox
import CoreVideo
import AVFoundation

// MARK: - Data Models (Matches internal/protocol JSON layout)

struct NativeRect: Codable {
    var x: Double
    var y: Double
    var width: Double
    var height: Double
}

struct NativeWindowInfo: Codable {
    var window_id: UInt32
    var pid: Int
    var app_id: String
    var app_name: String
    var bundle_id: String?
    var app_path: String?
    var title: String
    var bounds: NativeRect
    var minimized: Bool
    var focused: Bool
    var is_popup: Bool
    var layer: Int
}

struct NativeInputEvent: Decodable {
    var window_id: UInt32
    var kind: String
    var rx: Double?
    var ry: Double?
    var button: Int?
    var click_count: Int?
    var delta_x: Double?
    var delta_y: Double?
    var key_code: UInt16?
    var key: String?
    var `repeat`: Bool?
    var modifiers: [String]?
    var text: String?
    var submit: String?
}

private let lastErrorLock = NSLock()
private var lastStreamErrorMessage: String = ""
private var screenCaptureLiveVerified: Bool = false

private func setLastError(_ msg: String) {
    lastErrorLock.lock()
    lastStreamErrorMessage = msg
    lastErrorLock.unlock()
}

private func markScreenCaptureVerified() {
    lastErrorLock.lock()
    screenCaptureLiveVerified = true
    lastErrorLock.unlock()
}

private func isScreenCaptureVerified() -> Bool {
    lastErrorLock.lock()
    let ok = screenCaptureLiveVerified
    lastErrorLock.unlock()
    return ok
}

// MARK: - High-FPS Low-Latency ScreenCaptureKit Per-Window Stream

// MARK: - H.264

/// One encoded picture: H.264 in Annex-B form (start codes, parameter sets ahead of keyframes).
struct EncodedFrame {
    var data: Data
    var width: UInt32
    var height: UInt32
    var tsUs: UInt64
    var keyframe: Bool
    var hevc: Bool
}

/// Hardware H.264 for screen pictures: low-latency rate control, no frame reordering, so each
/// picture comes out as soon as it goes in. Mostly-still windows cost only what changed.
final class H264Encoder {
    private var session: VTCompressionSession?
    private var width = 0, height = 0
    private var bitrate = 0, fps = 60
    /// Use HEVC when the hardware has it: the same picture in about a third fewer bits.
    var preferHEVC = false
    /// Full colour detail (HEVC 4:4:4): coloured text stays sharp, at some more bits.
    var fullChroma = false
    private(set) var hevc = false
    private var transfer: VTPixelTransferSession?
    private var pool444: CVPixelBufferPool?
    private var poolSize = (0, 0)

    /// pb as 4:4:4 YUV (converted in hardware): given BGRA, the encoder would halve the colour detail.
    private func fullChromaCopy(_ pb: CVPixelBuffer) -> CVPixelBuffer? {
        let w = CVPixelBufferGetWidth(pb), h = CVPixelBufferGetHeight(pb)
        if transfer == nil { VTPixelTransferSessionCreate(allocator: nil, pixelTransferSessionOut: &transfer) }
        if pool444 == nil || poolSize != (w, h) {
            let attrs = [kCVPixelBufferPixelFormatTypeKey: kCVPixelFormatType_444YpCbCr8BiPlanarVideoRange,
                         kCVPixelBufferWidthKey: w, kCVPixelBufferHeightKey: h,
                         kCVPixelBufferIOSurfacePropertiesKey: [:] as CFDictionary] as CFDictionary
            pool444 = nil
            CVPixelBufferPoolCreate(nil, nil, attrs, &pool444)
            poolSize = (w, h)
        }
        guard let transfer, let pool444 else { return nil }
        var out: CVPixelBuffer?
        guard CVPixelBufferPoolCreatePixelBuffer(nil, pool444, &out) == kCVReturnSuccess, let out,
              VTPixelTransferSessionTransferImage(transfer, from: pb, to: out) == noErr else { return nil }
        return out
    }

    deinit { invalidate() }

    func invalidate() {
        if let s = session {
            VTCompressionSessionCompleteFrames(s, untilPresentationTimeStamp: .invalid)
            VTCompressionSessionInvalidate(s)
        }
        session = nil
    }

    /// Bits per second for a picture of this size at this quality (1–100) and frame rate.
    static func bitrate(width: Int, height: Int, quality: Int, fps: Int) -> Int {
        let q = Double(min(100, max(20, quality)))
        let bpp = 0.012 + (q - 20) / 80 * 0.06 // bits per pixel per frame
        let bps = Double(width * height) * Double(min(60, max(10, fps))) * bpp
        return Int(min(24_000_000, max(800_000, bps)))
    }

    private func makeSession(width: Int, height: Int) -> Bool {
        invalidate()
        // Try HEVC (with low-latency rate control, then without), then H.264 the same way.
        var tries: [(CMVideoCodecType, Bool)] = []
        if preferHEVC { tries += [(kCMVideoCodecType_HEVC, true), (kCMVideoCodecType_HEVC, false)] }
        tries += [(kCMVideoCodecType_H264, true), (kCMVideoCodecType_H264, false)]
        for (codec, lowLatency) in tries {
            var spec: [CFString: Any] = [kVTVideoEncoderSpecification_RequireHardwareAcceleratedVideoEncoder: true]
            if lowLatency {
                if #available(macOS 11.3, *) {
                    spec[kVTVideoEncoderSpecification_EnableLowLatencyRateControl] = true
                } else { continue }
            }
            var s: VTCompressionSession?
            let st = VTCompressionSessionCreate(
                allocator: nil, width: Int32(width), height: Int32(height), codecType: codec,
                encoderSpecification: spec as CFDictionary, imageBufferAttributes: nil, compressedDataAllocator: nil,
                outputCallback: nil, refcon: nil, compressionSessionOut: &s)
            guard st == noErr, let s else { continue }
            let isHEVC = codec == kCMVideoCodecType_HEVC
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_RealTime, value: kCFBooleanTrue)
            var profile: CFString = isHEVC ? kVTProfileLevel_HEVC_Main_AutoLevel : kVTProfileLevel_H264_High_AutoLevel
            if isHEVC, fullChroma { profile = "HEVC_Main444_AutoLevel" as CFString }
            if VTSessionSetProperty(s, key: kVTCompressionPropertyKey_ProfileLevel, value: profile) != noErr, isHEVC {
                VTSessionSetProperty(s, key: kVTCompressionPropertyKey_ProfileLevel, value: kVTProfileLevel_HEVC_Main_AutoLevel)
            }
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_AllowFrameReordering, value: kCFBooleanFalse)
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_MaxKeyFrameInterval, value: 3600 as CFNumber)
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_MaxKeyFrameIntervalDuration, value: 60 as CFNumber)
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_ExpectedFrameRate, value: fps as CFNumber)
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_AverageBitRate, value: rate(isHEVC) as CFNumber)
            VTCompressionSessionPrepareToEncodeFrames(s)
            session = s
            hevc = isHEVC
            self.width = width
            self.height = height
            return true
        }
        return false
    }

    /// HEVC needs about 70% of H.264's bits for the same picture; full colour about 30% more.
    private func rate(_ isHEVC: Bool) -> Int {
        guard isHEVC else { return bitrate }
        return fullChroma ? bitrate * 9 / 10 : bitrate * 7 / 10
    }

    func configure(bitrate: Int, fps: Int) {
        self.bitrate = bitrate
        self.fps = fps
        if let s = session {
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_AverageBitRate, value: rate(hevc) as CFNumber)
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_ExpectedFrameRate, value: fps as CFNumber)
        }
    }

    /// Encodes one picture and returns it, waiting for the encoder (a few milliseconds).
    func encode(_ pb: CVPixelBuffer, forceKeyframe: Bool) -> EncodedFrame? {
        let w = CVPixelBufferGetWidth(pb), h = CVPixelBufferGetHeight(pb)
        var force = forceKeyframe
        if session == nil || w != width || h != height {
            guard makeSession(width: w, height: h) else { return nil }
            force = true
        }
        guard let s = session else { return nil }
        var pb = pb
        if hevc, fullChroma, let full = fullChromaCopy(pb) { pb = full }
        let nowUs = UInt64(Date().timeIntervalSince1970 * 1_000_000.0)
        let pts = CMTime(value: CMTimeValue(nowUs), timescale: 1_000_000)
        var out: EncodedFrame?
        let props: CFDictionary? = force ? [kVTEncodeFrameOptionKey_ForceKeyFrame: kCFBooleanTrue] as CFDictionary : nil
        let st = VTCompressionSessionEncodeFrame(s, imageBuffer: pb, presentationTimeStamp: pts, duration: .invalid,
                                                 frameProperties: props, infoFlagsOut: nil) { status, _, sb in
            guard status == noErr, let sb else { return }
            var key = true
            if let atts = CMSampleBufferGetSampleAttachmentsArray(sb, createIfNecessary: false) as? [[CFString: Any]],
               let first = atts.first, (first[kCMSampleAttachmentKey_NotSync] as? Bool) == true {
                key = false
            }
            out = EncodedFrame(data: H264Encoder.annexB(sb, withParameterSets: key, hevc: self.hevc), width: UInt32(w), height: UInt32(h),
                               tsUs: nowUs, keyframe: key, hevc: self.hevc)
        }
        guard st == noErr else { invalidate(); return nil }
        VTCompressionSessionCompleteFrames(s, untilPresentationTimeStamp: pts)
        return out
    }

    private static func annexB(_ sb: CMSampleBuffer, withParameterSets: Bool, hevc: Bool) -> Data {
        let startCode: [UInt8] = [0, 0, 0, 1]
        var out = Data()
        if withParameterSets, let fmt = CMSampleBufferGetFormatDescription(sb) {
            func get(_ i: Int, _ p: UnsafeMutablePointer<UnsafePointer<UInt8>?>?, _ size: UnsafeMutablePointer<Int>?,
                     _ count: UnsafeMutablePointer<Int>?) -> OSStatus {
                hevc
                    ? CMVideoFormatDescriptionGetHEVCParameterSetAtIndex(fmt, parameterSetIndex: i, parameterSetPointerOut: p,
                                                                         parameterSetSizeOut: size, parameterSetCountOut: count, nalUnitHeaderLengthOut: nil)
                    : CMVideoFormatDescriptionGetH264ParameterSetAtIndex(fmt, parameterSetIndex: i, parameterSetPointerOut: p,
                                                                         parameterSetSizeOut: size, parameterSetCountOut: count, nalUnitHeaderLengthOut: nil)
            }
            var count = 0
            _ = get(0, nil, nil, &count)
            for i in 0..<count {
                var p: UnsafePointer<UInt8>?
                var size = 0
                if get(i, &p, &size, nil) == noErr, let p {
                    out.append(contentsOf: startCode)
                    out.append(p, count: size)
                }
            }
        }
        guard let bb = CMSampleBufferGetDataBuffer(sb) else { return out }
        let len = CMBlockBufferGetDataLength(bb)
        var buf = [UInt8](repeating: 0, count: len)
        guard CMBlockBufferCopyDataBytes(bb, atOffset: 0, dataLength: len, destination: &buf) == noErr else { return out }
        var i = 0
        while i + 4 <= len {
            let n = Int(buf[i]) << 24 | Int(buf[i + 1]) << 16 | Int(buf[i + 2]) << 8 | Int(buf[i + 3])
            i += 4
            guard n > 0, i + n <= len else { break }
            out.append(contentsOf: startCode)
            out.append(contentsOf: buf[i..<(i + n)])
            i += n
        }
        return out
    }
}

/// A BGRA pixel buffer holding image, for encoding a still picture.
func pixelBuffer(from image: CGImage) -> CVPixelBuffer? {
    let w = image.width, h = image.height
    var pb: CVPixelBuffer?
    let attrs = [kCVPixelBufferIOSurfacePropertiesKey: [:] as CFDictionary] as CFDictionary
    guard CVPixelBufferCreate(nil, w, h, kCVPixelFormatType_32BGRA, attrs, &pb) == kCVReturnSuccess, let pb else { return nil }
    CVPixelBufferLockBaseAddress(pb, [])
    defer { CVPixelBufferUnlockBaseAddress(pb, []) }
    guard let ctx = CGContext(data: CVPixelBufferGetBaseAddress(pb), width: w, height: h, bitsPerComponent: 8,
                              bytesPerRow: CVPixelBufferGetBytesPerRow(pb), space: CGColorSpaceCreateDeviceRGB(),
                              bitmapInfo: CGImageAlphaInfo.premultipliedFirst.rawValue | CGBitmapInfo.byteOrder32Little.rawValue)
    else { return nil }
    ctx.draw(image, in: CGRect(x: 0, y: 0, width: w, height: h))
    return pb
}

final class WindowStreamSession: NSObject, SCStreamOutput, SCStreamDelegate, @unchecked Sendable {
    let windowID: UInt32
    private let ciContext: CIContext

    private let lock = NSLock()
    private var stream: SCStream?
    private var targetWindowFrame: CGRect = CGRect(x: 0, y: 0, width: 1280, height: 800)
    private var maxWidth: Int
    private var quality: Double
    private var showCursor: Bool

    private var seq: UInt64 = 0
    private var latestJPEG: Data?
    private var latestWidth: UInt32 = 0
    private var latestHeight: UInt32 = 0
    private var latestTimestampUs: UInt64 = 0
    private var stopped = false

    // H.264 mode: every picture is kept, in order, until the host takes it.
    let h264: Bool
    private let encoder = H264Encoder()
    private let encodeQueue: DispatchQueue
    private var encoded: [EncodedFrame] = []
    private var encodedSeq: UInt64 = 0
    private var lastPixelBuffer: CVPixelBuffer?
    private var forceKeyframe = false
    private var fps = 60
    /// A whole display shown through the phone-shaped screen (PhoneScreen): the screen captured
    /// instead of the display itself, which mirrors it meanwhile.
    var captureDisplay: CGDirectDisplayID?
    /// The whole display captured, to leave the privacy curtain out of it as that comes and goes.
    private var scDisplay: SCDisplay?

    /// Leaves the privacy curtain's windows (PrivacyCurtain) out of a whole display's picture: the
    /// Mac's own screen is covered, the device watching sees what is under it.
    func refreshCurtain() {
        lock.lock()
        let s = stream, d = scDisplay
        lock.unlock()
        guard let s, let d else { return }
        let ids = PrivacyCurtain.shared.windowIDs
        SCShareableContent.getExcludingDesktopWindows(true, onScreenWindowsOnly: false) { content, _ in
            let curtain = content?.windows.filter { ids.contains($0.windowID) } ?? []
            let me = content?.applications.first { $0.processID == getpid() }
            s.updateContentFilter(displayFilter(d, selfApp: me, curtain: curtain)) { err in
                if let err { setLastError("privacy curtain: \(err.localizedDescription)") }
            }
        }
    }

    init(windowID: UInt32, maxWidth: Int, quality: Int, showCursor: Bool, h264: Bool = false, hevc: Bool = false, fullChroma: Bool = false) {
        self.windowID = windowID
        self.h264 = h264 || hevc
        encoder.preferHEVC = hevc
        encoder.fullChroma = fullChroma
        self.encodeQueue = DispatchQueue(label: "anyremote.sck.window.\(windowID)", qos: .userInteractive)
        self.maxWidth = max(480, maxWidth)
        self.quality = min(0.98, max(0.25, Double(quality) / 100.0))
        self.showCursor = showCursor
        if let mtl = MTLCreateSystemDefaultDevice() {
            self.ciContext = CIContext(mtlDevice: mtl, options: [
                .cacheIntermediates: false,
                .priorityRequestLow: false
            ])
        } else {
            self.ciContext = CIContext(options: [.useSoftwareRenderer: false])
        }
        super.init()
    }

    private func buildConfig(frame: CGRect, fps: Int, maxW: Int, cursor: Bool) -> SCStreamConfiguration {
        let cfg = SCStreamConfiguration()
        let naturalW = max(240.0, Double(frame.width) * 2.0)
        let naturalH = max(180.0, Double(frame.height) * 2.0)
        var outW = Int(naturalW)
        var outH = Int(naturalH)
        if outW > maxW {
            let scale = Double(maxW) / Double(outW)
            outW = maxW
            outH = max(140, Int(Double(outH) * scale))
        }
        outW = max(240, (outW / 2) * 2)
        outH = max(160, (outH / 2) * 2)

        cfg.width = outW
        cfg.height = outH
        cfg.pixelFormat = kCVPixelFormatType_32BGRA
        cfg.showsCursor = cursor
        cfg.scalesToFit = true
        cfg.minimumFrameInterval = CMTime(value: 1, timescale: CMTimeScale(min(60, max(10, fps))))
        cfg.queueDepth = 3
        return cfg
    }

    private func encodeCGImageToJPEG(_ cgImage: CGImage) {
        let w = cgImage.width
        let h = cgImage.height
        if w <= 0 || h <= 0 { return }

        lock.lock()
        let q = self.quality
        lock.unlock()

        let ciImage = CIImage(cgImage: cgImage)
        let colorSpace = CGColorSpace(name: CGColorSpace.sRGB) ?? CGColorSpaceCreateDeviceRGB()
        guard let jpegData = ciContext.jpegRepresentation(
            of: ciImage,
            colorSpace: colorSpace,
            options: [kCGImageDestinationLossyCompressionQuality as CIImageRepresentationOption: q]
        ) else {
            return
        }

        let nowUs = UInt64(Date().timeIntervalSince1970 * 1_000_000.0)
        lock.lock()
        seq &+= 1
        latestJPEG = jpegData
        latestWidth = UInt32(w)
        latestHeight = UInt32(h)
        latestTimestampUs = nowUs
        lock.unlock()
    }

    /// Encodes pb as the next H.264 picture (on encodeQueue).
    private func encodeH264(_ pb: CVPixelBuffer) {
        lock.lock()
        let force = forceKeyframe
        forceKeyframe = false
        let q = Int(quality * 100), f = fps
        lock.unlock()
        encoder.configure(bitrate: H264Encoder.bitrate(width: CVPixelBufferGetWidth(pb), height: CVPixelBufferGetHeight(pb), quality: q, fps: f), fps: f)
        lastPixelBuffer = pb
        guard let frame = encoder.encode(pb, forceKeyframe: force) else { return }
        lock.lock()
        if encoded.count >= 90 {
            // The host stopped taking pictures: start over from a keyframe once it does.
            encoded.removeAll()
            forceKeyframe = true
        }
        encoded.append(frame)
        lock.unlock()
    }

    /// The next H.264 picture, oldest first.
    func nextEncoded() -> (seq: UInt64, frame: EncodedFrame)? {
        lock.lock()
        defer { lock.unlock() }
        guard !encoded.isEmpty else { return nil }
        encodedSeq &+= 1
        return (encodedSeq, encoded.removeFirst())
    }

    /// The next picture is a keyframe; when the window isn't changing, send one now from the last picture.
    func requestKeyframe() {
        guard h264 else { return }
        encodeQueue.async { [weak self] in
            guard let self else { return }
            self.lock.lock()
            self.forceKeyframe = true
            self.lock.unlock()
            if let pb = self.lastPixelBuffer { self.encodeH264(pb) }
        }
    }

    func start(maxFPS: Int) -> Bool {
        fps = min(60, max(10, maxFPS))
        // Step 1: Query SCShareableContent and return IMMEDIATELY from its callback
        // so ScreenCaptureKit's internal XPC reply queue is never blocked!
        let contentSem = DispatchSemaphore(value: 0)
        var targetWindow: SCWindow?
        var targetDisplay: SCDisplay?
        var curtain: [SCWindow] = []
        var selfApp: SCRunningApplication?
        var contentError: Error?
        let displayID = captureDisplay ?? displayIDOfStream(self.windowID)
        let curtainIDs = PrivacyCurtain.shared.windowIDs

        // A display that just stopped mirroring the phone-shaped screen (or the screen just made)
        // takes ScreenCaptureKit a moment to list: ask again for a little while.
        for attempt in 0..<(displayID != nil ? 12 : 1) {
            if attempt > 0 { Thread.sleep(forTimeInterval: 0.25) }
            SCShareableContent.getExcludingDesktopWindows(true, onScreenWindowsOnly: false) { [weak self] content, err in
                contentError = err
                if let self = self, let content = content {
                    if let displayID {
                        targetDisplay = content.displays.first(where: { $0.displayID == displayID })
                        curtain = content.windows.filter { curtainIDs.contains($0.windowID) }
                        selfApp = content.applications.first { $0.processID == getpid() }
                    } else {
                        targetWindow = content.windows.first(where: { $0.windowID == self.windowID })
                    }
                }
                contentSem.signal()
            }

            // Allow up to 15s in case macOS displays the native ScreenCaptureKit "Allow" prompt for the user to click!
            if contentSem.wait(timeout: .now() + 15.0) == .timedOut {
                setLastError("SCShareableContent timed out")
                return false
            }
            if contentError != nil || displayID == nil || targetDisplay != nil { break }
        }
        if let err = contentError {
            setLastError("SCShareableContent error: \(err.localizedDescription)")
            return false
        }
        markScreenCaptureVerified()
        let filter: SCContentFilter
        let frame: CGRect
        if let displayID {
            // The whole display: every window, the menu bar and the Dock.
            guard let display = targetDisplay else {
                setLastError("Display #\(displayID) not found in SCShareableContent")
                return false
            }
            filter = displayFilter(display, selfApp: selfApp, curtain: curtain)
            frame = CGDisplayBounds(displayID)
            self.lock.lock()
            self.scDisplay = display
            self.lock.unlock()
        } else {
            guard let target = targetWindow else {
                setLastError("Window #\(self.windowID) not found in SCShareableContent")
                return false
            }
            // Another device is watching (the host refuses itself): bring the window forward even
            // when AnyRemote happens to be the frontmost app here.
            unminimizeAndFocusWindow(
                windowID: self.windowID,
                pid: pid_t(target.owningApplication?.processID ?? 0),
                activate: true
            )
            filter = SCContentFilter(desktopIndependentWindow: target)
            frame = target.frame
        }

        self.lock.lock()
        self.targetWindowFrame = frame
        let cfg = self.buildConfig(frame: frame, fps: maxFPS, maxW: self.maxWidth, cursor: self.showCursor)
        self.lock.unlock()

        // Seed instant Frame #1 via SCScreenshotManager so even a 100% static background window appears in <15ms!
        if #available(macOS 14.0, *) {
            SCScreenshotManager.captureImage(contentFilter: filter, configuration: cfg) { [weak self] cgImg, _ in
                if let self = self, let cgImg = cgImg {
                    if self.h264 {
                        if let pb = pixelBuffer(from: cgImg) {
                            self.encodeQueue.async { if self.lastPixelBuffer == nil { self.encodeH264(pb) } }
                        }
                    } else {
                        self.encodeCGImageToJPEG(cgImg)
                    }
                }
            }
        }

        // Step 2: Start continuous 60FPS SCStream outside SCShareableContent's callback queue!
        let scStream = SCStream(filter: filter, configuration: cfg, delegate: self)
        do {
            try scStream.addStreamOutput(self, type: .screen, sampleHandlerQueue: encodeQueue)
        } catch {
            setLastError("addStreamOutput failed: \(error.localizedDescription)")
            return false
        }

        let startSem = DispatchSemaphore(value: 0)
        var startError: Error?
        scStream.startCapture { err in
            startError = err
            startSem.signal()
        }

        if startSem.wait(timeout: .now() + 4.0) == .timedOut {
            setLastError("SCStream.startCapture timed out")
            return false
        }
        if let err = startError {
            setLastError("SCStream.startCapture failed: \(err.localizedDescription)")
            return false
        }

        self.lock.lock()
        self.stream = scStream
        self.lock.unlock()
        setLastError("")
        return true
    }

    func update(maxFPS: Int, maxWidth: Int, quality: Int, showCursor: Bool) {
        lock.lock()
        self.maxWidth = max(480, maxWidth)
        self.quality = min(0.98, max(0.25, Double(quality) / 100.0))
        self.showCursor = showCursor
        self.fps = min(60, max(10, maxFPS))
        let s = self.stream
        // Refresh live window bounds if resized
        if let shown = captureDisplay, CGDisplayBounds(shown).width > 0 {
            self.targetWindowFrame = CGDisplayBounds(shown)
        } else if let live = findWindowBoundsAndPID(windowID: self.windowID) {
            self.targetWindowFrame = live.bounds
        }
        let cfg = buildConfig(frame: self.targetWindowFrame, fps: maxFPS, maxW: self.maxWidth, cursor: self.showCursor)
        lock.unlock()

        s?.updateConfiguration(cfg, completionHandler: nil)
    }

    /// The phone-shaped screen took a new shape: capture it at its new size.
    func refit() {
        lock.lock()
        let f = fps, w = maxWidth, q = Int(quality * 100), c = showCursor
        lock.unlock()
        update(maxFPS: f, maxWidth: w, quality: q, showCursor: c)
    }

    func stop() {
        lock.lock()
        if stopped {
            lock.unlock()
            return
        }
        stopped = true
        let s = stream
        stream = nil
        let phone = captureDisplay != nil
        lock.unlock()
        s?.stopCapture(completionHandler: nil)
        if phone { PhoneScreen.shared.release() }
        encodeQueue.async { [encoder] in encoder.invalidate() }
    }

    func stream(_ stream: SCStream, didOutputSampleBuffer sampleBuffer: CMSampleBuffer, of outputType: SCStreamOutputType) {
        guard outputType == .screen, CMSampleBufferIsValid(sampleBuffer) else { return }

        if let attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]],
           let info = attachments.first,
           let statusRaw = info[.status] as? Int,
           let status = SCFrameStatus(rawValue: statusRaw),
           status != .complete {
            return
        }

        guard let imageBuffer = CMSampleBufferGetImageBuffer(sampleBuffer) else { return }
        let w = CVPixelBufferGetWidth(imageBuffer)
        let h = CVPixelBufferGetHeight(imageBuffer)
        if w <= 0 || h <= 0 { return }
        if h264 {
            encodeH264(imageBuffer)
            return
        }

        lock.lock()
        let q = self.quality
        lock.unlock()

        let ciImage = CIImage(cvPixelBuffer: imageBuffer)
        let colorSpace = CGColorSpace(name: CGColorSpace.sRGB) ?? CGColorSpaceCreateDeviceRGB()
        guard let jpegData = ciContext.jpegRepresentation(
            of: ciImage,
            colorSpace: colorSpace,
            options: [kCGImageDestinationLossyCompressionQuality as CIImageRepresentationOption: q]
        ) else {
            return
        }

        let nowUs = UInt64(Date().timeIntervalSince1970 * 1_000_000.0)
        lock.lock()
        seq &+= 1
        latestJPEG = jpegData
        latestWidth = UInt32(w)
        latestHeight = UInt32(h)
        latestTimestampUs = nowUs
        lock.unlock()
    }

    func copyLatestIfNewer(afterSeq: UInt64) -> (seq: UInt64, width: UInt32, height: UInt32, tsUs: UInt64, data: Data)? {
        lock.lock()
        defer { lock.unlock() }
        guard seq > afterSeq, let data = latestJPEG else { return nil }
        return (seq, latestWidth, latestHeight, latestTimestampUs, data)
    }
}

/// 隐私屏保: black over the Mac's screens while a device watches its whole desktop, so people by
/// the Mac don't see what is done from the phone. The windows let clicks through, and display
/// streams leave them out of their picture (refreshCurtain); they go with this process.
final class PrivacyCurtain: @unchecked Sendable {
    static let shared = PrivacyCurtain()

    private var windows: [NSWindow] = []
    private var wanted = false
    private var observer: NSObjectProtocol?
    private let idsLock = NSLock()
    private var ids: Set<UInt32> = []

    var windowIDs: Set<UInt32> {
        idsLock.lock()
        defer { idsLock.unlock() }
        return ids
    }

    func set(_ on: Bool) {
        DispatchQueue.main.async { self.apply(on) }
    }

    private func apply(_ on: Bool) {
        guard on != wanted else { return }
        wanted = on
        if on, observer == nil {
            // The phone-shaped screen comes, turns and goes: cover the screens as they are then.
            observer = NotificationCenter.default.addObserver(
                forName: NSApplication.didChangeScreenParametersNotification, object: nil, queue: .main
            ) { [weak self] _ in self?.rebuild() }
        } else if !on, let o = observer {
            NotificationCenter.default.removeObserver(o)
            observer = nil
        }
        rebuild()
    }

    private func rebuild() {
        for w in windows {
            w.orderOut(nil)
            w.close()
        }
        windows = []
        if wanted {
            for screen in NSScreen.screens {
                let w = NSWindow(contentRect: screen.frame, styleMask: .borderless, backing: .buffered, defer: false)
                w.isReleasedWhenClosed = false
                w.level = .screenSaver
                w.backgroundColor = .black
                w.isOpaque = true
                w.hasShadow = false
                w.ignoresMouseEvents = true
                w.collectionBehavior = [.canJoinAllSpaces, .stationary, .ignoresCycle, .fullScreenAuxiliary]
                w.backgroundColor = CurtainView.blue
                w.contentView = CurtainView(frame: NSRect(origin: .zero, size: screen.frame.size))
                w.setFrame(screen.frame, display: true)
                w.orderFrontRegardless()
                windows.append(w)
            }
        }
        idsLock.lock()
        ids = Set(windows.map { UInt32($0.windowNumber) })
        idsLock.unlock()
        // The streams of whole displays take the new windows out of their pictures, once
        // ScreenCaptureKit lists them.
        DispatchQueue.global().asyncAfter(deadline: .now() + 0.2) {
            sessionsLock.lock()
            let all = Array(sessions.values)
            sessionsLock.unlock()
            for s in all { s.refreshCurtain() }
        }
    }
}

/// What a whole display's picture shows: everything but this app's own windows, the privacy
/// curtain among them (listing the curtain's windows alone is not enough: ScreenCaptureKit may
/// not have them yet).
func displayFilter(_ d: SCDisplay, selfApp: SCRunningApplication?, curtain: [SCWindow]) -> SCContentFilter {
    if let selfApp {
        return SCContentFilter(display: d, excludingApplications: [selfApp], exceptingWindows: [])
    }
    return SCContentFilter(display: d, excludingWindows: curtain)
}

/// What the privacy curtain shows: a blue "updating" screen, which asks nobody anything and
/// explains why the computer can't be used for now.
final class CurtainView: NSView {
    static let blue = NSColor(srgbRed: 0, green: 0.47, blue: 0.84, alpha: 1)
    private let spinner = DotsSpinner()
    private let title = NSTextField(labelWithString: "")
    private let detail = NSTextField(labelWithString: "请不要关闭计算机，这可能需要一些时间。")
    private var timer: Timer?
    private var percent = 0
    private static var shared = 0 // the same number on every screen, kept between curtains

    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        layer?.backgroundColor = Self.blue.cgColor
        for l in [title, detail] {
            l.textColor = .white
            l.alignment = .center
            l.translatesAutoresizingMaskIntoConstraints = false
            addSubview(l)
        }
        title.font = .systemFont(ofSize: 26, weight: .light)
        detail.font = .systemFont(ofSize: 20, weight: .light)
        spinner.translatesAutoresizingMaskIntoConstraints = false
        addSubview(spinner)
        NSLayoutConstraint.activate([
            spinner.centerXAnchor.constraint(equalTo: centerXAnchor),
            spinner.bottomAnchor.constraint(equalTo: centerYAnchor, constant: -30),
            spinner.widthAnchor.constraint(equalToConstant: 64),
            spinner.heightAnchor.constraint(equalToConstant: 64),
            title.centerXAnchor.constraint(equalTo: centerXAnchor),
            title.topAnchor.constraint(equalTo: centerYAnchor, constant: 10),
            detail.centerXAnchor.constraint(equalTo: centerXAnchor),
            detail.topAnchor.constraint(equalTo: title.bottomAnchor, constant: 12),
        ])
        percent = Self.shared
        showPercent()
        // Creeps up and stops short of the end, as such screens do.
        timer = Timer.scheduledTimer(withTimeInterval: 20, repeats: true) { [weak self] _ in
            guard let self else { return }
            if Self.shared < 99 && Int.random(in: 0..<3) > 0 { Self.shared += 1 }
            self.percent = Self.shared
            self.showPercent()
        }
    }

    required init?(coder: NSCoder) { fatalError() }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        if newWindow == nil { timer?.invalidate() }
    }

    private func showPercent() {
        title.stringValue = "正在进行更新 \(percent)%"
    }
}

/// White dots chasing round a circle.
final class DotsSpinner: NSView {
    private var phase: CGFloat = 0
    private var timer: Timer?

    override init(frame: NSRect) {
        super.init(frame: frame)
        timer = Timer.scheduledTimer(withTimeInterval: 1.0 / 30, repeats: true) { [weak self] _ in
            guard let self else { return }
            self.phase += 0.09
            self.needsDisplay = true
        }
    }

    required init?(coder: NSCoder) { fatalError() }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        if newWindow == nil { timer?.invalidate() }
    }

    override func draw(_ dirtyRect: NSRect) {
        let c = CGPoint(x: bounds.midX, y: bounds.midY)
        let r = min(bounds.width, bounds.height) / 2 - 4
        NSColor.white.setFill()
        for i in 0..<5 {
            // Each dot a little behind the one before, quick at the bottom, slow at the top.
            var a = phase - CGFloat(i) * 0.42
            a += 0.6 * sin(a)
            let p = CGPoint(x: c.x + r * cos(.pi / 2 - a), y: c.y + r * sin(.pi / 2 - a))
            NSBezierPath(ovalIn: NSRect(x: p.x - 3, y: p.y - 3, width: 6, height: 6)).fill()
        }
    }
}

@_cdecl("ar_set_privacy_curtain")
public func ar_set_privacy_curtain(_ on: Int32) {
    PrivacyCurtain.shared.set(on != 0)
}

private let sessionsLock = NSLock()
private var sessions: [UInt64: WindowStreamSession] = [:]
private var nextSessionHandle: UInt64 = 1

// MARK: - Phone-shaped screen

/// A virtual screen shaped like the phone watching (CGVirtualDisplay, private in CoreGraphics), at
/// twice its points in pixels like a Retina screen, that the watched display mirrors while the
/// stream runs: the whole desktop then has the phone's shape instead of showing as a thin strip.
///
/// It goes away by itself with this process (WindowServer removes a process's virtual screens, and
/// the mirroring is set up for this app only), so neither a crash nor a quit leaves the Mac's
/// screens changed. A stream that stops lets it go a moment later, so a stream started again
/// straight after (a reconnect, a new setting) keeps it rather than rearranging the screen twice.
///
/// The process that makes a virtual screen can't see its display modes (CGDisplayCopyAllDisplayModes
/// is empty there), and the screen starts at one pixel a point: the app starts a copy of itself
/// (ar_display_mode_helper) to switch it to the two-pixels-a-point mode.
final class PhoneScreen: @unchecked Sendable {
    static let shared = PhoneScreen()

    private let lock = NSLock()
    private let queue = DispatchQueue(label: "anyremote.phone-screen")
    private var display: NSObject?            // the CGVirtualDisplay
    private(set) var virtualID: CGDirectDisplayID = 0
    private var physicalID: CGDirectDisplayID = 0
    private var size = (w: 0, h: 0)           // points
    private var users = 0
    private var generation = 0                // bumped by every acquire, to call off a pending release
    private var savedFrames: [UInt32: CGRect] = [:] // the display's windows before: macOS doesn't put back all of them

    /// Pixels the screen can have on either side, so both of a phone's shapes fit, upright and turned.
    private static let maxPixels = 3200

    /// The phone-shaped screen for the display physical, w × h points, made if need be; its ID, or
    /// nil when it can't be had (the stream then shows the display as it is).
    func acquire(physical: CGDirectDisplayID, w: Int, h: Int) -> CGDirectDisplayID? {
        lock.lock()
        defer { lock.unlock() }
        generation += 1
        if display != nil {
            if physicalID == physical {
                users += 1
                if size != (w, h) && !reshapeLocked(w: w, h: h) {
                    users -= 1
                    return nil
                }
                return virtualID
            }
            guard users == 0 else { return nil } // another display has it
            teardownLocked()
        }
        guard makeLocked(physical: physical, w: w, h: h) else {
            teardownLocked()
            return nil
        }
        users = 1
        return virtualID
    }

    /// Gives the screen its new shape (the phone turned).
    func reshape(w: Int, h: Int) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        guard display != nil else { return false }
        return size == (w, h) || reshapeLocked(w: w, h: h)
    }

    /// One stream is done with the screen: it goes once none uses it, after a moment.
    func release() {
        lock.lock()
        users = max(0, users - 1)
        let gen = generation
        let idle = users == 0
        lock.unlock()
        guard idle else { return }
        queue.asyncAfter(deadline: .now() + 2) { [weak self] in
            guard let self else { return }
            self.lock.lock()
            if self.users == 0 && self.generation == gen { self.teardownLocked() }
            self.lock.unlock()
        }
    }

    /// The display physical is about to be streamed as it is: a screen left over from a stream
    /// that just ended goes now, so the display isn't mirrored into it any more.
    func dropIdle(for physical: CGDirectDisplayID) {
        lock.lock()
        defer { lock.unlock() }
        if display != nil && users == 0 && (physicalID == physical || virtualID == physical) { teardownLocked() }
    }

    func isVirtual(_ id: CGDirectDisplayID) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        return display != nil && id == virtualID
    }

    // MARK: Making and unmaking

    private func makeLocked(physical: CGDirectDisplayID, w: Int, h: Int) -> Bool {
        guard let descClass = NSClassFromString("CGVirtualDisplayDescriptor") as? NSObject.Type,
              let displayClass = NSClassFromString("CGVirtualDisplay") else {
            setLastError("CGVirtualDisplay not available")
            return false
        }
        let desc = descClass.init()
        desc.setValue(queue, forKey: "queue")
        desc.setValue("AnyRemote 手机屏", forKey: "name")
        desc.setValue(NSNumber(value: UInt32(Self.maxPixels)), forKey: "maxPixelsWide")
        desc.setValue(NSNumber(value: UInt32(Self.maxPixels)), forKey: "maxPixelsHigh")
        // About a phone's density, 460 pixels an inch: what the Mac takes the screen's size for.
        let mm = Double(Self.maxPixels) / 460.0 * 25.4
        desc.setValue(NSValue(size: NSSize(width: mm, height: mm)), forKey: "sizeInMillimeters")
        desc.setValue(NSNumber(value: UInt32(0xA7E0)), forKey: "vendorID")
        desc.setValue(NSNumber(value: UInt32(0x0001)), forKey: "productID")
        desc.setValue(NSNumber(value: UInt32(0x0001)), forKey: "serialNum")

        // [[CGVirtualDisplay alloc] initWithDescriptor:desc]
        typealias InitFn = @convention(c) (UnsafeMutableRawPointer, Selector, AnyObject) -> UnsafeMutableRawPointer?
        let initSel = NSSelectorFromString("initWithDescriptor:")
        guard let allocated = (displayClass as AnyObject).perform(NSSelectorFromString("alloc")),
              let initIMP = class_getMethodImplementation(displayClass, initSel) else { return false }
        let raw = allocated.toOpaque() // owned (+1): init takes it over
        guard let made = unsafeBitCast(initIMP, to: InitFn.self)(raw, initSel, desc) else {
            setLastError("CGVirtualDisplay could not be made")
            return false
        }
        let vd = Unmanaged<NSObject>.fromOpaque(made).takeRetainedValue()
        guard let id = (vd.value(forKey: "displayID") as? NSNumber)?.uint32Value, id != 0 else {
            setLastError("CGVirtualDisplay has no display ID")
            return false
        }
        display = vd
        virtualID = id
        physicalID = physical
        savedFrames = Self.windowFrames(on: CGDisplayBounds(physical))
        guard reshapeLocked(w: w, h: h) else { return false }

        // The display shows what the phone-shaped screen shows. For this app only: undone when it quits.
        var cfg: CGDisplayConfigRef?
        guard CGBeginDisplayConfiguration(&cfg) == .success else { return false }
        if CGConfigureDisplayMirrorOfDisplay(cfg, physical, id) != .success {
            CGCancelDisplayConfiguration(cfg)
            setLastError("could not mirror display \(physical)")
            return false
        }
        guard CGCompleteDisplayConfiguration(cfg, .forAppOnly) == .success else {
            setLastError("could not mirror display \(physical)")
            return false
        }
        return waitForBounds(w: w, h: h)
    }

    /// Offers the modes of a w × h point screen and switches to the Retina one.
    private func reshapeLocked(w: Int, h: Int) -> Bool {
        let modes = [Self.mode(w * 2, h * 2), Self.mode(w, h)].compactMap { $0 }
        guard let vd = display, modes.count == 2,
              let settingsClass = NSClassFromString("CGVirtualDisplaySettings") as? NSObject.Type else { return false }
        let settings = settingsClass.init()
        settings.setValue(modes, forKey: "modes")
        settings.setValue(NSNumber(value: UInt32(1)), forKey: "hiDPI")
        typealias ApplyFn = @convention(c) (AnyObject, Selector, AnyObject) -> Bool
        let applySel = NSSelectorFromString("applySettings:")
        guard let imp = class_getMethodImplementation(type(of: vd), applySel),
              unsafeBitCast(imp, to: ApplyFn.self)(vd, applySel, settings) else {
            setLastError("CGVirtualDisplay refused its modes")
            return false
        }
        guard switchToRetina(w: w) else { return false }
        size = (w, h)
        return waitForBounds(w: w, h: h)
    }

    /// A CGVirtualDisplayMode of w × h at 60 Hz.
    private static func mode(_ w: Int, _ h: Int) -> NSObject? {
        guard let cls = NSClassFromString("CGVirtualDisplayMode") else { return nil }
        typealias InitFn = @convention(c) (UnsafeMutableRawPointer, Selector, UInt, UInt, Double) -> UnsafeMutableRawPointer?
        let sel = NSSelectorFromString("initWithWidth:height:refreshRate:")
        guard let allocated = (cls as AnyObject).perform(NSSelectorFromString("alloc")),
              let imp = class_getMethodImplementation(cls, sel),
              let made = unsafeBitCast(imp, to: InitFn.self)(allocated.toOpaque(), sel, UInt(w), UInt(h), 60) else { return nil }
        return Unmanaged<NSObject>.fromOpaque(made).takeRetainedValue()
    }

    /// Has a copy of the app switch the screen to w points at two pixels each.
    private func switchToRetina(w: Int) -> Bool {
        guard let exe = Bundle.main.executablePath ?? CommandLine.arguments.first else { return false }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: exe)
        p.arguments = [displayModeHelperFlag, "\(virtualID)", "\(w)", "\(w * 2)"]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        do { try p.run() } catch {
            setLastError("display mode helper: \(error.localizedDescription)")
            return false
        }
        let done = DispatchSemaphore(value: 0)
        p.terminationHandler = { _ in done.signal() }
        if p.isRunning && done.wait(timeout: .now() + 8) == .timedOut {
            p.terminate()
            setLastError("display mode helper timed out")
            return false
        }
        guard p.terminationStatus == 0 else {
            setLastError("display mode helper failed (\(p.terminationStatus))")
            return false
        }
        return true
    }

    /// Waits for the screen to take its new size, which a moment after the switch is what the
    /// stream will capture.
    private func waitForBounds(w: Int, h: Int) -> Bool {
        for _ in 0..<40 {
            let b = CGDisplayBounds(virtualID)
            if Int(b.width) == w && Int(b.height) == h { return true }
            Thread.sleep(forTimeInterval: 0.05)
        }
        setLastError("phone screen did not take \(w)×\(h)")
        return false
    }

    private func teardownLocked() {
        guard display != nil else { return }
        if physicalID != 0 {
            var cfg: CGDisplayConfigRef?
            if CGBeginDisplayConfiguration(&cfg) == .success {
                if CGConfigureDisplayMirrorOfDisplay(cfg, physicalID, kCGNullDirectDisplay) == .success {
                    CGCompleteDisplayConfiguration(cfg, .forAppOnly)
                } else {
                    CGCancelDisplayConfiguration(cfg)
                }
            }
        }
        display = nil // WindowServer takes the screen away
        // Wait for the display to be its own again, so a stream of it can start straight after.
        for _ in 0..<40 where physicalID != 0 && CGDisplayMirrorsDisplay(physicalID) != kCGNullDirectDisplay {
            Thread.sleep(forTimeInterval: 0.05)
        }
        virtualID = 0
        physicalID = 0
        size = (0, 0)
        users = 0
        // macOS puts most windows back where they were; one it squeezed onto the phone's screen
        // sometimes stays squeezed. Give those their place back, once the screen has settled.
        let frames = savedFrames
        savedFrames = [:]
        if !frames.isEmpty {
            Thread.sleep(forTimeInterval: 0.6)
            Self.restore(frames)
        }
    }

    /// The ordinary windows showing on the display with bounds display, by window number.
    private static func windowFrames(on display: CGRect) -> [UInt32: CGRect] {
        let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
        var out: [UInt32: CGRect] = [:]
        for w in list where (w[kCGWindowLayer as String] as? Int) == 0 {
            guard let num = w[kCGWindowNumber as String] as? UInt32,
                  let dict = w[kCGWindowBounds as String] as? NSDictionary,
                  let b = CGRect(dictionaryRepresentation: dict as CFDictionary),
                  b.intersects(display) else { continue }
            out[num] = b
        }
        return out
    }

    /// Moves and sizes each window that isn't where frames has it back there.
    private static func restore(_ frames: [UInt32: CGRect]) {
        for (id, want) in frames {
            guard let now = findWindowBoundsAndPID(windowID: id), now.pid > 0 else { continue } // closed meanwhile
            let b = now.bounds
            if abs(b.minX - want.minX) < 2 && abs(b.minY - want.minY) < 2 && abs(b.width - want.width) < 2 && abs(b.height - want.height) < 2 { continue }
            guard let axWin = matchAXWindow(appElem: AXUIElementCreateApplication(now.pid), targetBounds: b) else { continue }
            var pos = want.origin, size = want.size
            guard let p = AXValueCreate(.cgPoint, &pos), let sz = AXValueCreate(.cgSize, &size) else { continue }
            // Position first so the size fits on the screen, then once more in case the size moved it.
            AXUIElementSetAttributeValue(axWin, kAXPositionAttribute as CFString, p)
            AXUIElementSetAttributeValue(axWin, kAXSizeAttribute as CFString, sz)
            AXUIElementSetAttributeValue(axWin, kAXPositionAttribute as CFString, p)
        }
    }
}

/// The argument that starts the app as the helper switching a virtual screen's mode.
let displayModeHelperFlag = "--anyremote-display-mode"

/// Switches the display to the mode w points wide at pw pixels, from a process other than the one
/// that made the display (which can't see its modes): the app started again with
/// displayModeHelperFlag. 0 when switched; 1 when the mode never showed up; 2 when the switch failed.
@_cdecl("ar_display_mode_helper")
public func ar_display_mode_helper(_ displayID: UInt32, _ w: Int32, _ pw: Int32) -> Int32 {
    var mode: CGDisplayMode?
    for _ in 0..<60 { // the screen's modes show up a moment after it is made
        let opts = [kCGDisplayShowDuplicateLowResolutionModes: kCFBooleanTrue] as CFDictionary
        let all = (CGDisplayCopyAllDisplayModes(displayID, opts) as? [CGDisplayMode]) ?? []
        mode = all.first { $0.width == Int(w) && $0.pixelWidth == Int(pw) }
        if mode != nil { break }
        Thread.sleep(forTimeInterval: 0.1)
    }
    guard let mode else { return 1 }
    var cfg: CGDisplayConfigRef?
    guard CGBeginDisplayConfiguration(&cfg) == .success else { return 2 }
    guard CGConfigureDisplayWithDisplayMode(cfg, displayID, mode, nil) == .success else {
        CGCancelDisplayConfiguration(cfg)
        return 2
    }
    // For the session, not this helper only, which quits straight away. It belongs to the virtual
    // screen alone, so it goes with it.
    return CGCompleteDisplayConfiguration(cfg, .forSession) == .success ? 0 : 2
}

// MARK: - Window Lookup, Focus & Full Virtual Key Mapping

/// A stream "window" ID with the top bit set is a whole display: its CGDirectDisplayID in the low
/// bits. Window numbers never get that high, so the two can't collide.
let displayStreamFlag: UInt32 = 0x8000_0000

func displayIDOfStream(_ id: UInt32) -> CGDirectDisplayID? {
    id & displayStreamFlag != 0 ? CGDirectDisplayID(id & ~displayStreamFlag) : nil
}

private func findWindowBoundsAndPID(windowID: UInt32) -> (bounds: CGRect, pid: pid_t)? {
    if let did = displayIDOfStream(windowID) {
        // A whole display: its bounds in global points, and whatever app is in front on it.
        let b = CGDisplayBounds(did)
        guard b.width > 0 else { return nil }
        return (b, NSWorkspace.shared.frontmostApplication?.processIdentifier ?? 0)
    }
    guard let list = CGWindowListCopyWindowInfo([.optionAll, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] else {
        return nil
    }
    for entry in list {
        guard let wid = entry[kCGWindowNumber as String] as? UInt32, wid == windowID else { continue }
        let pid = pid_t((entry[kCGWindowOwnerPID as String] as? Int) ?? 0)
        if let boundsDict = entry[kCGWindowBounds as String] as? NSDictionary {
            var rect = CGRect.zero
            if CGRectMakeWithDictionaryRepresentation(boundsDict, &rect) {
                return (rect, pid)
            }
        }
    }
    return nil
}

private func matchAXWindow(appElem: AXUIElement, targetBounds: CGRect) -> AXUIElement? {
    var val: CFTypeRef?
    guard AXUIElementCopyAttributeValue(appElem, kAXWindowsAttribute as CFString, &val) == .success,
          let axWindows = val as? [AXUIElement], !axWindows.isEmpty else {
        return nil
    }
    var best: AXUIElement = axWindows[0]
    var bestDist = Double.greatestFiniteMagnitude
    for win in axWindows {
        var posRef: CFTypeRef?
        var sizeRef: CFTypeRef?
        var pt = CGPoint.zero
        var sz = CGSize.zero
        if AXUIElementCopyAttributeValue(win, kAXPositionAttribute as CFString, &posRef) == .success,
           let pVal = posRef, CFGetTypeID(pVal) == AXValueGetTypeID() {
            AXValueGetValue(pVal as! AXValue, .cgPoint, &pt)
        }
        if AXUIElementCopyAttributeValue(win, kAXSizeAttribute as CFString, &sizeRef) == .success,
           let sVal = sizeRef, CFGetTypeID(sVal) == AXValueGetTypeID() {
            AXValueGetValue(sVal as! AXValue, .cgSize, &sz)
        }
        let dist = hypot(Double(pt.x - targetBounds.origin.x), Double(pt.y - targetBounds.origin.y)) +
                   hypot(Double(sz.width - targetBounds.size.width), Double(sz.height - targetBounds.size.height))
        if dist < bestDist {
            bestDist = dist
            best = win
        }
    }
    return best
}

/// The window on top of every other ordinary (layer 0) window on screen. Read from the window
/// server, so it is current even in the headless host, which has no main run loop to refresh
/// NSWorkspace / NSRunningApplication state.
private func frontmostNormalWindowID() -> UInt32? {
    guard let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] else {
        return nil
    }
    for entry in list {
        guard (entry[kCGWindowLayer as String] as? Int) == 0 else { continue }
        if let alpha = entry[kCGWindowAlpha as String] as? Double, alpha <= 0 { continue }
        return entry[kCGWindowNumber as String] as? UInt32
    }
    return nil
}

private func unminimizeAndFocusWindow(windowID: UInt32, pid: pid_t, activate: Bool) {
    if displayIDOfStream(windowID) != nil { return } // a whole display: nothing to bring forward
    guard let info = findWindowBoundsAndPID(windowID: windowID) else { return }
    let targetPID = pid > 0 ? pid : info.pid
    if targetPID <= 0 { return }
    let wasFront = frontmostNormalWindowID() == windowID

    let appElem = AXUIElementCreateApplication(targetPID)
    if activate && !wasFront {
        // Since macOS 14 an app that isn't active can't activate another (NSRunningApplication's
        // activate is ignored); through Accessibility it can. Without this the app stays in the
        // background and most native apps swallow the first click as "activate this window".
        AXUIElementSetAttributeValue(appElem, kAXFrontmostAttribute as CFString, kCFBooleanTrue)
    }
    if let axWin = matchAXWindow(appElem: appElem, targetBounds: info.bounds) {
        AXUIElementSetAttributeValue(axWin, kAXMinimizedAttribute as CFString, kCFBooleanFalse)
        if activate {
            AXUIElementPerformAction(axWin, kAXRaiseAction as CFString)
            AXUIElementSetAttributeValue(axWin, kAXMainAttribute as CFString, kCFBooleanTrue)
        }
    }
    guard activate, !wasFront else { return }
    if let nsApp = NSRunningApplication(processIdentifier: targetPID) {
        nsApp.activate(options: [.activateAllWindows]) // older macOS, and a second try
    }
    // Activation is asynchronous: wait (briefly) until the window is really on top, so the click
    // or key that follows lands in it and not in whatever was in front.
    for _ in 0..<24 {
        if frontmostNormalWindowID() == windowID { break }
        usleep(15_000)
    }
}

private func macKeyCode(for name: String) -> CGKeyCode? {
    switch name.lowercased() {
    case "return", "enter": return 36
    case "tab": return 48
    case "space", " ": return 49
    case "backspace": return 51
    case "delete", "forwarddelete": return 117
    case "escape", "esc": return 53
    case "home": return 115
    case "pageup": return 116
    case "end": return 119
    case "pagedown": return 121
    case "left", "arrowleft": return 123
    case "right", "arrowright": return 124
    case "down", "arrowdown": return 125
    case "up", "arrowup": return 126
    case "f1": return 122
    case "f2": return 120
    case "f3": return 99
    case "f4": return 118
    case "f5": return 96
    case "f6": return 97
    case "f7": return 98
    case "f8": return 100
    case "f9": return 101
    case "f10": return 109
    case "f11": return 103
    case "f12": return 111
    case "a": return 0
    case "s": return 1
    case "d": return 2
    case "f": return 3
    case "h": return 4
    case "g": return 5
    case "z": return 6
    case "x": return 7
    case "c": return 8
    case "v": return 9
    case "b": return 11
    case "q": return 12
    case "w": return 13
    case "e": return 14
    case "r": return 15
    case "y": return 16
    case "t": return 17
    case "1": return 18
    case "2": return 19
    case "3": return 20
    case "4": return 21
    case "6": return 22
    case "5": return 23
    case "=", "+", "equal": return 24
    case "9": return 25
    case "7": return 26
    case "-", "_", "minus": return 27
    case "8": return 28
    case "0": return 29
    case "]", "bracketright": return 30
    case "o": return 31
    case "u": return 32
    case "[", "bracketleft": return 33
    case "i": return 34
    case "p": return 35
    case "l": return 37
    case "j": return 38
    case "'", "\"", "quote": return 39
    case "k": return 40
    case ";", ":", "semicolon": return 41
    case "\\", "|", "backslash": return 42
    case ",", "<", "comma": return 43
    case "/", "?", "slash": return 44
    case "n": return 45
    case "m": return 46
    case ".", ">", "period": return 47
    case "`", "~", "backquote": return 50
    default: return nil
    }
}

private func cgFlags(from mods: [String]?) -> CGEventFlags {
    guard let mods = mods else { return [] }
    var flags: CGEventFlags = []
    for m in mods {
        switch m.lowercased() {
        case "cmd", "meta", "super", "command": flags.insert(.maskCommand)
        case "ctrl", "control": flags.insert(.maskControl)
        case "alt", "option", "opt": flags.insert(.maskAlternate)
        case "shift": flags.insert(.maskShift)
        default: break
        }
    }
    return flags
}

private func postKeyEvent(pid: pid_t, toPIDOnly: Bool, code: CGKeyCode, down: Bool, isRepeat: Bool, flags: CGEventFlags) {
    let src = CGEventSource(stateID: .hidSystemState)
    guard let ke = CGEvent(keyboardEventSource: src, virtualKey: code, keyDown: down) else { return }
    ke.flags = flags
    if down && isRepeat {
        ke.setIntegerValueField(.keyboardEventAutorepeat, value: 1)
    }
    if toPIDOnly && pid > 0 {
        ke.postToPid(pid)
    } else {
        ke.post(tap: .cghidEventTap)
    }
}

private func postUnicodeText(_ text: String, pid: pid_t, toPIDOnly: Bool) {
    let src = CGEventSource(stateID: .hidSystemState)
    let utf16 = Array(text.utf16)
    let chunkSize = 16
    var idx = 0
    while idx < utf16.count {
        let end = min(idx + chunkSize, utf16.count)
        var slice = Array(utf16[idx..<end])
        if let down = CGEvent(keyboardEventSource: src, virtualKey: 0, keyDown: true),
           let up = CGEvent(keyboardEventSource: src, virtualKey: 0, keyDown: false) {
            down.keyboardSetUnicodeString(stringLength: slice.count, unicodeString: &slice)
            up.keyboardSetUnicodeString(stringLength: slice.count, unicodeString: &slice)
            if toPIDOnly && pid > 0 {
                down.postToPid(pid)
                up.postToPid(pid)
            } else {
                down.post(tap: .cghidEventTap)
                up.post(tap: .cghidEventTap)
            }
        }
        idx = end
    }
}

private let sleepAssertionLock = NSLock()
private var activeSleepAssertionID: IOPMAssertionID = 0
private var sleepAssertionHeld: Bool = false

private func isScreenLockedNow() -> Bool {
    guard let dict = CGSessionCopyCurrentDictionary() as? [String: Any] else {
        return false
    }
    if let locked = dict["CGSSessionScreenIsLocked"] as? Bool {
        return locked
    }
    if let num = dict["CGSSessionScreenIsLocked"] as? NSNumber {
        return num.boolValue
    }
    return false
}

private enum LocalPasswordCheck {
    case valid
    case invalid
    case unavailable
}

private func verifyLocalAccountPassword(_ password: String) -> LocalPasswordCheck {
    let user = NSUserName()
    guard !user.isEmpty else { return .unavailable }
    do {
        let node = try ODNode(session: .default(), type: ODNodeType(kODNodeTypeLocalNodes))
        let rec = try node.record(withRecordType: kODRecordTypeUsers, name: user, attributes: nil)
        try rec.verifyPassword(password)
        return .valid
    } catch let err as NSError {
        if err.code == Int(kODErrorCredentialsInvalid.rawValue) || err.code == 5000 {
            return .invalid
        }
        return .unavailable
    }
}

private func asciiVirtualKey(for ch: Character) -> (code: CGKeyCode, shift: Bool)? {
    switch ch {
    case "a": return (0, false);  case "A": return (0, true)
    case "s": return (1, false);  case "S": return (1, true)
    case "d": return (2, false);  case "D": return (2, true)
    case "f": return (3, false);  case "F": return (3, true)
    case "h": return (4, false);  case "H": return (4, true)
    case "g": return (5, false);  case "G": return (5, true)
    case "z": return (6, false);  case "Z": return (6, true)
    case "x": return (7, false);  case "X": return (7, true)
    case "c": return (8, false);  case "C": return (8, true)
    case "v": return (9, false);  case "V": return (9, true)
    case "b": return (11, false); case "B": return (11, true)
    case "q": return (12, false); case "Q": return (12, true)
    case "w": return (13, false); case "W": return (13, true)
    case "e": return (14, false); case "E": return (14, true)
    case "r": return (15, false); case "R": return (15, true)
    case "y": return (16, false); case "Y": return (16, true)
    case "t": return (17, false); case "T": return (17, true)
    case "1": return (18, false); case "!": return (18, true)
    case "2": return (19, false); case "@": return (19, true)
    case "3": return (20, false); case "#": return (20, true)
    case "4": return (21, false); case "$": return (21, true)
    case "6": return (22, false); case "^": return (22, true)
    case "5": return (23, false); case "%": return (23, true)
    case "=": return (24, false); case "+": return (24, true)
    case "9": return (25, false); case "(": return (25, true)
    case "7": return (26, false); case "&": return (26, true)
    case "-": return (27, false); case "_": return (27, true)
    case "8": return (28, false); case "*": return (28, true)
    case "0": return (29, false); case ")": return (29, true)
    case "]": return (30, false); case "}": return (30, true)
    case "o": return (31, false); case "O": return (31, true)
    case "u": return (32, false); case "U": return (32, true)
    case "[": return (33, false); case "{": return (33, true)
    case "i": return (34, false); case "I": return (34, true)
    case "p": return (35, false); case "P": return (35, true)
    case "l": return (37, false); case "L": return (37, true)
    case "j": return (38, false); case "J": return (38, true)
    case "'": return (39, false); case "\"": return (39, true)
    case "k": return (40, false); case "K": return (40, true)
    case ";": return (41, false); case ":": return (41, true)
    case "\\": return (42, false); case "|": return (42, true)
    case ",": return (43, false); case "<": return (43, true)
    case "/": return (44, false); case "?": return (44, true)
    case "n": return (45, false); case "N": return (45, true)
    case "m": return (46, false); case "M": return (46, true)
    case ".": return (47, false); case ">": return (47, true)
    case " ": return (49, false)
    case "`": return (50, false); case "~": return (50, true)
    default: return nil
    }
}

private func postLockScreenTap(src: CGEventSource?, code: CGKeyCode, flags: CGEventFlags) {
    if let down = CGEvent(keyboardEventSource: src, virtualKey: code, keyDown: true),
       let up = CGEvent(keyboardEventSource: src, virtualKey: code, keyDown: false) {
        down.flags = flags
        up.flags = flags
        down.post(tap: .cghidEventTap)
        usleep(8_000)
        up.post(tap: .cghidEventTap)
    }
}

@_cdecl("ar_is_screen_locked")
public func ar_is_screen_locked() -> Int32 {
    return isScreenLockedNow() ? 1 : 0
}

@_cdecl("ar_login_username")
public func ar_login_username() -> UnsafeMutablePointer<CChar>? {
    return allocCString(NSUserName())
}

@_cdecl("ar_set_prevent_sleep")
public func ar_set_prevent_sleep(_ enable: Int32) -> Int32 {
    sleepAssertionLock.lock()
    defer { sleepAssertionLock.unlock() }
    if enable != 0 {
        if sleepAssertionHeld {
            return 0
        }
        var aid: IOPMAssertionID = 0
        let kr = IOPMAssertionCreateWithName(
            kIOPMAssertionTypePreventUserIdleDisplaySleep as CFString,
            IOPMAssertionLevel(kIOPMAssertionLevelOn),
            "AnyRemote Active Remote Session" as CFString,
            &aid
        )
        if kr == kIOReturnSuccess {
            activeSleepAssertionID = aid
            sleepAssertionHeld = true
            return 0
        }
        return -1
    } else {
        if sleepAssertionHeld {
            IOPMAssertionRelease(activeSleepAssertionID)
            activeSleepAssertionID = 0
            sleepAssertionHeld = false
        }
        return 0
    }
}

@_cdecl("ar_unlock_screen")
public func ar_unlock_screen(_ cPassword: UnsafePointer<CChar>?, _ verifyOnly: Int32) -> Int32 {
    guard let cPassword = cPassword else {
        setLastError("Mac 登录密码不能为空")
        return -1
    }
    let password = String(cString: cPassword)
    if password.isEmpty {
        setLastError("Mac 登录密码不能为空")
        return -1
    }

    let check = verifyLocalAccountPassword(password)
    if check == .invalid {
        setLastError("Mac 登录密码不正确，请核对当前账户（\(NSUserName())）密码后重试")
        return -2
    }

    if verifyOnly != 0 {
        if check == .valid {
            setLastError("")
            return 0
        }
        setLastError("")
        return 1
    }

    if !isScreenLockedNow() {
        var wakeID: IOPMAssertionID = 0
        _ = IOPMAssertionDeclareUserActivity("AnyRemote Wake Display" as CFString, kIOPMUserActiveLocal, &wakeID)
        setLastError("")
        return check == .valid ? 0 : 1
    }

    // Wake sleeping display immediately
    var wakeAssertionID: IOPMAssertionID = 0
    _ = IOPMAssertionDeclareUserActivity("AnyRemote Unlock Mac" as CFString, kIOPMUserActiveLocal, &wakeAssertionID)

    if !AXIsProcessTrusted() {
        setLastError("远端 Mac 已点亮屏幕，但尚未开启「辅助功能」权限，无法自动输入锁屏密码")
        return -4
    }

    // Give LockScreen / loginwindow time to wake display and focus NSSecureTextField
    usleep(380_000)

    // Every keystroke goes to whatever has keyboard focus. If the Mac stops being locked part way
    // through (someone unlocked it by hand or with Touch ID), the rest would land in the app in
    // front — a chat box, say — and Return would send it. So check before each key and stop as
    // soon as the lock screen is gone.
    let src = CGEventSource(stateID: .privateState)
    func tap(_ code: CGKeyCode, _ flags: CGEventFlags) -> Bool {
        guard isScreenLockedNow() else { return false }
        postLockScreenTap(src: src, code: code, flags: flags)
        return true
    }
    func unlockedMeanwhile() -> Int32 {
        setLastError("")
        return check == .valid ? 0 : 1
    }
    // Tap Shift to ensure password prompt appears if previously dismissed via Esc
    guard tap(56, [.maskShift]) else { return unlockedMeanwhile() }
    usleep(120_000)

    // Clear any stale characters in the password box (Cmd+A then Backspace)
    guard tap(0, [.maskCommand]) else { return unlockedMeanwhile() }
    usleep(30_000)
    guard tap(51, []) else { return unlockedMeanwhile() }
    usleep(60_000)

    for ch in password {
        guard isScreenLockedNow() else { return unlockedMeanwhile() }
        if let vk = asciiVirtualKey(for: ch) {
            let flags: CGEventFlags = vk.shift ? [.maskShift] : []
            postLockScreenTap(src: src, code: vk.code, flags: flags)
        } else {
            var utf16 = Array(String(ch).utf16)
            if let down = CGEvent(keyboardEventSource: src, virtualKey: 0, keyDown: true),
               let up = CGEvent(keyboardEventSource: src, virtualKey: 0, keyDown: false) {
                down.flags = []
                up.flags = []
                down.keyboardSetUnicodeString(stringLength: utf16.count, unicodeString: &utf16)
                up.keyboardSetUnicodeString(stringLength: utf16.count, unicodeString: &utf16)
                down.post(tap: .cghidEventTap)
                usleep(8_000)
                up.post(tap: .cghidEventTap)
            }
        }
        usleep(14_000)
    }

    usleep(70_000)
    // Submit with Return
    guard tap(36, []) else { return unlockedMeanwhile() }

    // Poll up to ~3.2s for loginwindow to complete PAM authentication & unlock session
    for _ in 0..<27 {
        usleep(120_000)
        if !isScreenLockedNow() {
            setLastError("")
            return check == .valid ? 0 : 1
        }
    }

    setLastError("已点亮屏幕并输入密码，但 Mac 仍处于锁屏状态，请确认密码或系统首屏状态")
    return -5
}

// MARK: - Exported C-ABI Functions for purego (CGO_ENABLED=0)

@_cdecl("ar_check_permissions")
public func ar_check_permissions() -> Int32 {
    var mask: Int32 = 1
    // CGPreflightScreenCaptureAccess() caches false per-process on macOS 15+, whereas ScreenCaptureKit works live!
    if isScreenCaptureVerified() || CGPreflightScreenCaptureAccess() {
        mask |= 2
    }
    if AXIsProcessTrusted() {
        mask |= 4
    }
    return mask
}

@_cdecl("ar_request_permissions")
public func ar_request_permissions() {
    _ = CGRequestScreenCaptureAccess()
    let opts = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary
    _ = AXIsProcessTrustedWithOptions(opts)
}

@_cdecl("ar_last_error")
public func ar_last_error() -> UnsafeMutablePointer<CChar>? {
    lastErrorLock.lock()
    let msg = lastStreamErrorMessage
    lastErrorLock.unlock()
    return allocCString(msg)
}

@_cdecl("ar_free_buffer")
public func ar_free_buffer(_ ptr: UnsafeMutableRawPointer?) {
    if let ptr = ptr {
        free(ptr)
    }
}

private func allocCString(_ str: String) -> UnsafeMutablePointer<CChar>? {
    return strdup(str)
}

@_cdecl("ar_read_clipboard")
public func ar_read_clipboard(_ lastChange: Int64, _ outChange: UnsafeMutablePointer<Int64>?) -> UnsafeMutablePointer<CChar>? {
    let pb = NSPasteboard.general
    let cur = Int64(pb.changeCount)
    outChange?.pointee = cur
    if cur == lastChange {
        return nil
    }
    guard let s = pb.string(forType: .string), !s.isEmpty else {
        return nil
    }
    return allocCString(s)
}

@_cdecl("ar_write_clipboard")
public func ar_write_clipboard(_ cText: UnsafePointer<CChar>?) -> Int64 {
    guard let cText = cText else { return 0 }
    let str = String(cString: cText)
    let pb = NSPasteboard.general
    pb.clearContents()
    pb.setString(str, forType: .string)
    return Int64(pb.changeCount)
}

/// Puts files on the clipboard (paths separated by newlines), as Finder does when copying them:
/// each a file URL, an image also as image data, so apps that take a pasted picture (chat boxes)
/// get the picture. Returns the pasteboard's change count.
@_cdecl("ar_write_clipboard_files")
public func ar_write_clipboard_files(_ cPaths: UnsafePointer<CChar>?) -> Int64 {
    guard let cPaths else { return 0 }
    let paths = String(cString: cPaths).split(separator: "\n").map(String.init).filter { !$0.isEmpty }
    guard !paths.isEmpty else { return 0 }
    var items: [NSPasteboardItem] = []
    for path in paths {
        let url = URL(fileURLWithPath: path)
        let item = NSPasteboardItem()
        item.setString(url.absoluteString, forType: .fileURL)
        if paths.count == 1, let type = UTType(filenameExtension: url.pathExtension), type.conforms(to: .image),
           let image = NSImage(contentsOf: url), let tiff = image.tiffRepresentation {
            if let rep = NSBitmapImageRep(data: tiff), let png = rep.representation(using: .png, properties: [:]) {
                item.setData(png, forType: .png)
            }
            item.setData(tiff, forType: .tiff)
        }
        items.append(item)
    }
    let pb = NSPasteboard.general
    pb.clearContents()
    pb.writeObjects(items)
    return Int64(pb.changeCount)
}

/// The displays, as JSON: [{"display_id": <stream ID>, "name", "main", "bounds": {x,y,width,height}}].
/// display_id is what ar_stream_start and ar_inject_input_json take for the whole display.
@_cdecl("ar_list_displays_json")
public func ar_list_displays_json() -> UnsafeMutablePointer<CChar>? {
    var count: UInt32 = 0
    guard CGGetActiveDisplayList(0, nil, &count) == .success, count > 0 else { return allocCString("[]") }
    var ids = [CGDirectDisplayID](repeating: 0, count: Int(count))
    guard CGGetActiveDisplayList(count, &ids, &count) == .success else { return allocCString("[]") }
    var names: [CGDirectDisplayID: String] = [:]
    for screen in NSScreen.screens {
        if let n = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber {
            names[n.uint32Value] = screen.localizedName
        }
    }
    let main = CGMainDisplayID()
    // The phone-shaped screen is how a display is shown, not a display of its own.
    let out: [[String: Any]] = ids.prefix(Int(count)).filter { !PhoneScreen.shared.isVirtual($0) }.map { id in
        let b = CGDisplayBounds(id)
        return [
            "display_id": Int(id | displayStreamFlag),
            "name": AgentScreen.shared.isAgent(id) ? "AnyRemote 代理屏" : (names[id] ?? (CGDisplayIsBuiltin(id) != 0 ? "内建显示器" : "显示器")),
            "main": id == main,
            "agent": AgentScreen.shared.isAgent(id),
            "bounds": ["x": b.minX, "y": b.minY, "width": b.width, "height": b.height],
        ]
    }
    let data = (try? JSONSerialization.data(withJSONObject: out)) ?? Data("[]".utf8)
    return allocCString(String(decoding: data, as: UTF8.self))
}

@_cdecl("ar_list_windows_json")
public func ar_list_windows_json() -> UnsafeMutablePointer<CChar>? {
    var pidToApp: [pid_t: NSRunningApplication] = [:]
    var frontPID: pid_t = 0
    let myPID = ProcessInfo.processInfo.processIdentifier
    for app in NSWorkspace.shared.runningApplications {
        pidToApp[app.processIdentifier] = app
        if app.isActive {
            frontPID = app.processIdentifier
        }
    }

    guard let rawList = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] else {
        return allocCString("[]")
    }

    var result: [NativeWindowInfo] = []
    var seenPrimaryForPID = Set<Int>()

    for entry in rawList {
        let layer = (entry[kCGWindowLayer as String] as? Int) ?? 0
        if layer < 0 || layer > 25 {
            continue
        }
        let alpha = (entry[kCGWindowAlpha as String] as? Double) ?? 1.0
        if alpha <= 0.05 {
            continue
        }
        guard let wid = entry[kCGWindowNumber as String] as? UInt32 else { continue }
        let pid = (entry[kCGWindowOwnerPID as String] as? Int) ?? 0
        // Hide AnyRemote's own client window from remote capture list to prevent mirror hall-of-mirrors!
        if pid_t(pid) == myPID {
            continue
        }
        let ownerName = (entry[kCGWindowOwnerName as String] as? String) ?? ""
        let ignoredOwners: Set<String> = [
            "AnyRemote", "anyremote",
            "Window Server", "Dock", "Control Center", "Notification Center",
            "SystemUIServer", "universalAccessAuthWarn", "CoreServicesUIAgent",
            "UserNotificationCenter", "SecurityAgent", "Spotlight", "WallpaperAgent"
        ]
        if ignoredOwners.contains(ownerName) {
            continue
        }

        var rect = CGRect.zero
        if let bDict = entry[kCGWindowBounds as String] as? NSDictionary {
            CGRectMakeWithDictionaryRepresentation(bDict, &rect)
        }
        if rect.width < 120 || rect.height < 80 {
            continue
        }

        let nsApp = pidToApp[pid_t(pid)]
        if let policy = nsApp?.activationPolicy, policy == .prohibited {
            continue
        }
        let bundleID = nsApp?.bundleIdentifier
        let appPath = nsApp?.bundleURL?.path
        let rawTitle = (entry[kCGWindowName as String] as? String) ?? ""
        let title = rawTitle.isEmpty ? ownerName : rawTitle
        let isPopup = layer > 0 || (seenPrimaryForPID.contains(pid) && (rect.width < 700 && rect.height < 550))
        seenPrimaryForPID.insert(pid)

        result.append(NativeWindowInfo(
            window_id: wid,
            pid: pid,
            app_id: "",
            app_name: ownerName,
            bundle_id: bundleID,
            app_path: appPath,
            title: title,
            bounds: NativeRect(
                x: Double(rect.origin.x),
                y: Double(rect.origin.y),
                width: Double(rect.size.width),
                height: Double(rect.size.height)
            ),
            minimized: false,
            focused: pid_t(pid) == frontPID && result.filter({ $0.pid == pid }).isEmpty,
            is_popup: isPopup,
            layer: layer
        ))
    }

    guard let jsonData = try? JSONEncoder().encode(result),
          let jsonStr = String(data: jsonData, encoding: .utf8) else {
        return allocCString("[]")
    }
    return allocCString(jsonStr)
}

@_cdecl("ar_focus_window")
public func ar_focus_window(_ windowID: UInt32) -> Int32 {
    guard let info = findWindowBoundsAndPID(windowID: windowID) else { return -1 }
    unminimizeAndFocusWindow(windowID: windowID, pid: info.pid, activate: true)
    return 0
}

@_cdecl("ar_resize_window")
public func ar_resize_window(_ windowID: UInt32, _ width: Double, _ height: Double) -> Int32 {
    guard let info = findWindowBoundsAndPID(windowID: windowID), info.pid > 0 else { return -1 }
    let appElem = AXUIElementCreateApplication(info.pid)
    guard let axWin = matchAXWindow(appElem: appElem, targetBounds: info.bounds) else { return -2 }
    var newSize = CGSize(width: max(320.0, width), height: max(240.0, height))
    guard let axVal = AXValueCreate(.cgSize, &newSize) else { return -4 }
    guard AXUIElementSetAttributeValue(axWin, kAXSizeAttribute as CFString, axVal) == .success else { return -3 }
    // macOS won't grow a window past the bottom of its screen: one sitting low only gets narrower
    // instead of tall (the phone's portrait reflow came out square). Move it up as far as the new
    // height needs, then ask for the size again.
    if let disp = displayBounds(containing: info.bounds), info.bounds.minY + newSize.height > disp.maxY {
        var pos = CGPoint(x: info.bounds.minX, y: max(disp.minY, disp.maxY - newSize.height))
        if let p = AXValueCreate(.cgPoint, &pos) {
            AXUIElementSetAttributeValue(axWin, kAXPositionAttribute as CFString, p)
        }
        AXUIElementSetAttributeValue(axWin, kAXSizeAttribute as CFString, axVal)
    }
    return 0
}

/// Moves a window's top-left corner (global, top-left-origin coordinates) back where it was.
@_cdecl("ar_move_window")
public func ar_move_window(_ windowID: UInt32, _ x: Double, _ y: Double) -> Int32 {
    guard let info = findWindowBoundsAndPID(windowID: windowID), info.pid > 0 else { return -1 }
    let appElem = AXUIElementCreateApplication(info.pid)
    guard let axWin = matchAXWindow(appElem: appElem, targetBounds: info.bounds) else { return -2 }
    var pos = CGPoint(x: x, y: y)
    guard let p = AXValueCreate(.cgPoint, &pos) else { return -4 }
    return AXUIElementSetAttributeValue(axWin, kAXPositionAttribute as CFString, p) == .success ? 0 : -3
}

/// The bounds of the display holding most of rect, in the same coordinates as CGWindow bounds.
private func displayBounds(containing rect: CGRect) -> CGRect? {
    var count: UInt32 = 0
    guard CGGetActiveDisplayList(0, nil, &count) == .success, count > 0 else { return nil }
    var ids = [CGDirectDisplayID](repeating: 0, count: Int(count))
    guard CGGetActiveDisplayList(count, &ids, &count) == .success else { return nil }
    var best: CGRect?
    var bestArea: CGFloat = -1
    for id in ids.prefix(Int(count)) {
        let b = CGDisplayBounds(id)
        let i = b.intersection(rect)
        let area = i.isNull ? 0 : i.width * i.height
        if area > bestArea { bestArea = area; best = b }
    }
    return best
}

@_cdecl("ar_inject_input_json")
public func ar_inject_input_json(_ cJson: UnsafePointer<CChar>?) -> Int32 {
    guard let cJson = cJson else { return -1 }
    let str = String(cString: cJson)
    guard let data = str.data(using: .utf8),
          let ev = try? JSONDecoder().decode(NativeInputEvent.self, from: data) else {
        return -2
    }

    if let d = displayIDOfStream(ev.window_id), AgentScreen.shared.isAgent(d) {
        return agentInjectInput(ev)
    }

    guard let winInfo = findWindowBoundsAndPID(windowID: ev.window_id) else {
        return -3
    }

    // Input always comes from another device: the host refuses a connection from itself. So
    // AnyRemote being the frontmost app here (just launched, say) must not change anything: the
    // target window is raised and the events go to the screen, or clicks would land on AnyRemote.
    let localSelfActive = false

    let rx = min(1.0, max(0.0, ev.rx ?? 0.5))
    let ry = min(1.0, max(0.0, ev.ry ?? 0.5))
    let pt = CGPoint(
        x: winInfo.bounds.origin.x + CGFloat(rx) * winInfo.bounds.size.width,
        y: winInfo.bounds.origin.y + CGFloat(ry) * winInfo.bounds.size.height
    )

    let src = CGEventSource(stateID: .hidSystemState)
    let flags = cgFlags(from: ev.modifiers)
    let btnNum = ev.button ?? 0
    let cgBtn: CGMouseButton = (btnNum == 1) ? .right : ((btnNum == 2) ? .center : .left)

    switch ev.kind {
    case "mouse_move":
        if !localSelfActive, let e = CGEvent(mouseEventSource: src, mouseType: .mouseMoved, mouseCursorPosition: pt, mouseButton: .left) {
            e.flags = flags
            e.post(tap: .cghidEventTap)
        }
    case "mouse_drag":
        let dragType: CGEventType = (btnNum == 1) ? .rightMouseDragged : ((btnNum == 2) ? .otherMouseDragged : .leftMouseDragged)
        if let e = CGEvent(mouseEventSource: src, mouseType: dragType, mouseCursorPosition: pt, mouseButton: cgBtn) {
            e.flags = flags
            e.post(tap: .cghidEventTap)
        }
    case "mouse_down":
        if !localSelfActive {
            unminimizeAndFocusWindow(windowID: ev.window_id, pid: winInfo.pid, activate: true)
        } else {
            unminimizeAndFocusWindow(windowID: ev.window_id, pid: winInfo.pid, activate: false)
        }
        let downType: CGEventType = (btnNum == 1) ? .rightMouseDown : ((btnNum == 2) ? .otherMouseDown : .leftMouseDown)
        if let e = CGEvent(mouseEventSource: src, mouseType: downType, mouseCursorPosition: pt, mouseButton: cgBtn) {
            e.flags = flags
            if let cc = ev.click_count, cc > 1 {
                e.setIntegerValueField(.mouseEventClickState, value: Int64(cc))
            }
            e.post(tap: .cghidEventTap)
        }
    case "mouse_up":
        let upType: CGEventType = (btnNum == 1) ? .rightMouseUp : ((btnNum == 2) ? .otherMouseUp : .leftMouseUp)
        if let e = CGEvent(mouseEventSource: src, mouseType: upType, mouseCursorPosition: pt, mouseButton: cgBtn) {
            e.flags = flags
            if let cc = ev.click_count, cc > 1 {
                e.setIntegerValueField(.mouseEventClickState, value: Int64(cc))
            }
            e.post(tap: .cghidEventTap)
        }
    case "mouse_scroll":
        let dy = Int32(ev.delta_y ?? 0)
        let dx = Int32(ev.delta_x ?? 0)
        if !localSelfActive, let move = CGEvent(mouseEventSource: src, mouseType: .mouseMoved, mouseCursorPosition: pt, mouseButton: .left) {
            move.post(tap: .cghidEventTap)
        }
        if let scroll = CGEvent(scrollWheelEvent2Source: src, units: .pixel, wheelCount: 2, wheel1: dy, wheel2: dx, wheel3: 0) {
            scroll.flags = flags
            if localSelfActive && winInfo.pid > 0 {
                scroll.postToPid(winInfo.pid)
            } else {
                scroll.post(tap: .cghidEventTap)
            }
        }
    case "key_down", "key_up", "key_shortcut":
        if !localSelfActive {
            unminimizeAndFocusWindow(windowID: ev.window_id, pid: winInfo.pid, activate: true)
        }
        let code: CGKeyCode? = ev.key.flatMap { macKeyCode(for: $0) } ?? ev.key_code.map { CGKeyCode($0) }
        guard let keyCode = code else { return -4 }
        let isRep = ev.repeat ?? false
        if ev.kind == "key_shortcut" {
            postKeyEvent(pid: winInfo.pid, toPIDOnly: localSelfActive, code: keyCode, down: true, isRepeat: false, flags: flags)
            postKeyEvent(pid: winInfo.pid, toPIDOnly: localSelfActive, code: keyCode, down: false, isRepeat: false, flags: flags)
        } else {
            postKeyEvent(pid: winInfo.pid, toPIDOnly: localSelfActive, code: keyCode, down: ev.kind == "key_down", isRepeat: isRep, flags: flags)
        }
    case "ime_text":
        if !localSelfActive {
            unminimizeAndFocusWindow(windowID: ev.window_id, pid: winInfo.pid, activate: true)
        }
        if let txt = ev.text, !txt.isEmpty {
            postUnicodeText(txt, pid: winInfo.pid, toPIDOnly: localSelfActive)
        }
        if ev.submit == "enter" {
            usleep(15_000)
            postKeyEvent(pid: winInfo.pid, toPIDOnly: localSelfActive, code: 36, down: true, isRepeat: false, flags: [])
            postKeyEvent(pid: winInfo.pid, toPIDOnly: localSelfActive, code: 36, down: false, isRepeat: false, flags: [])
        } else if ev.submit == "cmd_enter" {
            usleep(15_000)
            postKeyEvent(pid: winInfo.pid, toPIDOnly: localSelfActive, code: 36, down: true, isRepeat: false, flags: [.maskCommand])
            postKeyEvent(pid: winInfo.pid, toPIDOnly: localSelfActive, code: 36, down: false, isRepeat: false, flags: [.maskCommand])
        }
    default:
        return -5
    }
    return 0
}

@_cdecl("ar_stream_start")
public func ar_stream_start(_ windowID: UInt32, _ maxFPS: Int32, _ maxWidth: Int32, _ quality: Int32, _ showCursor: Int32) -> UInt64 {
    if let d = displayIDOfStream(windowID) { PhoneScreen.shared.dropIdle(for: d) }
    let sess = WindowStreamSession(windowID: windowID, maxWidth: Int(maxWidth), quality: Int(quality), showCursor: showCursor != 0)
    guard sess.start(maxFPS: Int(maxFPS)) else {
        return 0
    }
    sessionsLock.lock()
    let handle = nextSessionHandle
    nextSessionHandle &+= 1
    sessions[handle] = sess
    sessionsLock.unlock()
    return handle
}

/// Like ar_stream_start; codec 2 sends H.264, 4 HEVC when the hardware has it (else H.264), 5 HEVC
/// with full colour detail (4:4:4). Take
/// pictures with ar_stream_poll_h264, whose outCodec says which.
@_cdecl("ar_stream_start2")
public func ar_stream_start2(_ windowID: UInt32, _ maxFPS: Int32, _ maxWidth: Int32, _ quality: Int32, _ showCursor: Int32, _ codec: Int32) -> UInt64 {
    ar_stream_start3(windowID, maxFPS, maxWidth, quality, showCursor, codec, 0, 0)
}

/// Like ar_stream_start2, and a whole display with fitW × fitH (points, both over 0) is shown
/// through a phone-shaped screen of that size (PhoneScreen); when there can't be one, the display
/// as it is. ar_stream_phone_screen tells which.
@_cdecl("ar_stream_start3")
public func ar_stream_start3(_ windowID: UInt32, _ maxFPS: Int32, _ maxWidth: Int32, _ quality: Int32, _ showCursor: Int32, _ codec: Int32,
                             _ fitW: Int32, _ fitH: Int32) -> UInt64 {
    var shown: CGDirectDisplayID?
    if let d = displayIDOfStream(windowID) {
        if AgentScreen.shared.isAgent(d) {
            // The agent screen is shown as it is: mirroring it into a phone-shaped screen would
            // change the screen the agent works on.
        } else if fitW > 0 && fitH > 0 {
            shown = PhoneScreen.shared.acquire(physical: d, w: Int(fitW), h: Int(fitH))
        } else {
            PhoneScreen.shared.dropIdle(for: d)
        }
    }
    let sess = WindowStreamSession(windowID: windowID, maxWidth: Int(maxWidth), quality: Int(quality), showCursor: showCursor != 0,
                                   h264: codec == 2, hevc: codec == 4 || codec == 5, fullChroma: codec == 5)
    sess.captureDisplay = shown
    guard sess.start(maxFPS: Int(maxFPS)) else {
        if shown != nil { PhoneScreen.shared.release() }
        return 0
    }
    sessionsLock.lock()
    let handle = nextSessionHandle
    nextSessionHandle &+= 1
    sessions[handle] = sess
    sessionsLock.unlock()
    return handle
}

/// The next H.264 picture of an H.264 stream, oldest first; outKey is 1 for a keyframe.
@_cdecl("ar_stream_poll_h264")
public func ar_stream_poll_h264(
    _ handle: UInt64,
    _ outSeq: UnsafeMutablePointer<UInt64>?,
    _ outWidth: UnsafeMutablePointer<UInt32>?,
    _ outHeight: UnsafeMutablePointer<UInt32>?,
    _ outTsUs: UnsafeMutablePointer<UInt64>?,
    _ outKey: UnsafeMutablePointer<Int32>?,
    _ outCodec: UnsafeMutablePointer<Int32>?,
    _ outLen: UnsafeMutablePointer<Int32>?
) -> UnsafeMutableRawPointer? {
    sessionsLock.lock()
    let sess = sessions[handle]
    sessionsLock.unlock()
    guard let sess, let item = sess.nextEncoded() else { return nil }
    outCodec?.pointee = item.frame.hevc ? 4 : 2
    let count = item.frame.data.count
    guard count > 0, let buf = malloc(count) else { return nil }
    item.frame.data.copyBytes(to: buf.assumingMemoryBound(to: UInt8.self), count: count)
    outSeq?.pointee = item.seq
    outWidth?.pointee = item.frame.width
    outHeight?.pointee = item.frame.height
    outTsUs?.pointee = item.frame.tsUs
    outKey?.pointee = item.frame.keyframe ? 1 : 0
    outLen?.pointee = Int32(count)
    return buf
}

@_cdecl("ar_stream_keyframe")
public func ar_stream_keyframe(_ handle: UInt64) {
    sessionsLock.lock()
    let sess = sessions[handle]
    sessionsLock.unlock()
    sess?.requestKeyframe()
}

// A standalone encoder, for pictures that don't come from a window (tests, the stream harness).
private let encodersLock = NSLock()
private var encoders: [UInt64: H264Encoder] = [:]
private var nextEncoderHandle: UInt64 = 1

@_cdecl("ar_h264_new")
public func ar_h264_new() -> UInt64 {
    encodersLock.lock()
    defer { encodersLock.unlock() }
    let h = nextEncoderHandle
    nextEncoderHandle &+= 1
    encoders[h] = H264Encoder()
    return h
}

@_cdecl("ar_h264_free")
public func ar_h264_free(_ handle: UInt64) {
    encodersLock.lock()
    let e = encoders.removeValue(forKey: handle)
    encodersLock.unlock()
    e?.invalidate()
}

/// Encodes a BGRA picture; returns Annex-B bytes (free with ar_free_buffer) and outKey.
@_cdecl("ar_h264_encode")
public func ar_h264_encode(_ handle: UInt64, _ bgra: UnsafeMutableRawPointer?, _ width: Int32, _ height: Int32, _ stride: Int32,
                           _ quality: Int32, _ fps: Int32, _ forceKey: Int32, _ codec: Int32,
                           _ outKey: UnsafeMutablePointer<Int32>?, _ outCodec: UnsafeMutablePointer<Int32>?,
                           _ outLen: UnsafeMutablePointer<Int32>?) -> UnsafeMutableRawPointer? {
    encodersLock.lock()
    let enc = encoders[handle]
    encodersLock.unlock()
    guard let enc, let bgra, width > 0, height > 0 else { return nil }
    var pb: CVPixelBuffer?
    let attrs = [kCVPixelBufferIOSurfacePropertiesKey: [:] as CFDictionary] as CFDictionary
    guard CVPixelBufferCreate(nil, Int(width), Int(height), kCVPixelFormatType_32BGRA, attrs, &pb) == kCVReturnSuccess, let pb else { return nil }
    CVPixelBufferLockBaseAddress(pb, [])
    let dst = CVPixelBufferGetBaseAddress(pb)!, dstStride = CVPixelBufferGetBytesPerRow(pb)
    for y in 0..<Int(height) {
        memcpy(dst + y * dstStride, bgra + y * Int(stride), Int(width) * 4)
    }
    CVPixelBufferUnlockBaseAddress(pb, [])
    enc.preferHEVC = codec == 4 || codec == 5
    enc.fullChroma = codec == 5
    enc.configure(bitrate: H264Encoder.bitrate(width: Int(width), height: Int(height), quality: Int(quality), fps: Int(fps)), fps: Int(fps))
    guard let f = enc.encode(pb, forceKeyframe: forceKey != 0), let buf = malloc(f.data.count) else { return nil }
    f.data.copyBytes(to: buf.assumingMemoryBound(to: UInt8.self), count: f.data.count)
    outKey?.pointee = f.keyframe ? 1 : 0
    outCodec?.pointee = f.hevc ? 4 : 2
    outLen?.pointee = Int32(f.data.count)
    return buf
}

@_cdecl("ar_stream_update")
public func ar_stream_update(_ handle: UInt64, _ maxFPS: Int32, _ maxWidth: Int32, _ quality: Int32, _ showCursor: Int32) {
    sessionsLock.lock()
    let sess = sessions[handle]
    sessionsLock.unlock()
    sess?.update(maxFPS: Int(maxFPS), maxWidth: Int(maxWidth), quality: Int(quality), showCursor: showCursor != 0)
}

/// Whether the stream shows its display through the phone-shaped screen: 1 when it does.
@_cdecl("ar_stream_phone_screen")
public func ar_stream_phone_screen(_ handle: UInt64) -> Int32 {
    sessionsLock.lock()
    let sess = sessions[handle]
    sessionsLock.unlock()
    return sess?.captureDisplay != nil ? 1 : 0
}

/// Gives the stream's phone-shaped screen a new size, w × h points (the phone turned): 1 when it
/// took it, 0 when the stream has none or the screen refused.
@_cdecl("ar_stream_fit")
public func ar_stream_fit(_ handle: UInt64, _ w: Int32, _ h: Int32) -> Int32 {
    sessionsLock.lock()
    let sess = sessions[handle]
    sessionsLock.unlock()
    guard let sess, sess.captureDisplay != nil, w > 0, h > 0 else { return 0 }
    guard PhoneScreen.shared.reshape(w: Int(w), h: Int(h)) else { return 0 }
    sess.refit()
    return 1
}

@_cdecl("ar_stream_stop")
public func ar_stream_stop(_ handle: UInt64) {
    sessionsLock.lock()
    let sess = sessions.removeValue(forKey: handle)
    sessionsLock.unlock()
    sess?.stop()
}

@_cdecl("ar_stream_poll_frame")
public func ar_stream_poll_frame(
    _ handle: UInt64,
    _ afterSeq: UInt64,
    _ outSeq: UnsafeMutablePointer<UInt64>?,
    _ outWidth: UnsafeMutablePointer<UInt32>?,
    _ outHeight: UnsafeMutablePointer<UInt32>?,
    _ outTsUs: UnsafeMutablePointer<UInt64>?,
    _ outLen: UnsafeMutablePointer<Int32>?
) -> UnsafeMutableRawPointer? {
    sessionsLock.lock()
    let sess = sessions[handle]
    sessionsLock.unlock()
    guard let sess = sess, let item = sess.copyLatestIfNewer(afterSeq: afterSeq) else {
        return nil
    }
    let count = item.data.count
    guard count > 0, let buf = malloc(count) else {
        return nil
    }
    item.data.copyBytes(to: buf.assumingMemoryBound(to: UInt8.self), count: count)
    outSeq?.pointee = item.seq
    outWidth?.pointee = item.width
    outHeight?.pointee = item.height
    outTsUs?.pointee = item.tsUs
    outLen?.pointee = Int32(count)
    return buf
}

// MARK: - Bonjour

/// Registers a Bonjour (DNS-SD) service, which iPhones find without the multicast entitlement that
/// UDP broadcast needs. txt is "key=value" pairs separated by newlines. Returns a handle for
/// ar_bonjour_unregister, or 0. No run loop is needed: mDNSResponder keeps the registration until
/// the handle is freed.
@_cdecl("ar_bonjour_register")
public func ar_bonjour_register(_ name: UnsafePointer<CChar>?, _ regtype: UnsafePointer<CChar>?, _ port: Int32,
                                _ txt: UnsafePointer<CChar>?) -> Int64 {
    guard let regtype, port > 0, port < 65536 else { return 0 }
    var record = [UInt8]()
    if let txt {
        for pair in String(cString: txt).split(separator: "\n") {
            let bytes = Array(pair.utf8.prefix(255))
            record.append(UInt8(bytes.count))
            record.append(contentsOf: bytes)
        }
    }
    var ref: DNSServiceRef?
    let err = record.withUnsafeBytes { buf in
        DNSServiceRegister(&ref, 0, 0, name, regtype, nil, nil, UInt16(port).bigEndian,
                           UInt16(buf.count), buf.baseAddress, nil, nil)
    }
    guard err == kDNSServiceErr_NoError, let ref else {
        setLastError("bonjour register failed (\(err))")
        return 0
    }
    return Int64(Int(bitPattern: UnsafeMutableRawPointer(ref)))
}

@_cdecl("ar_bonjour_unregister")
public func ar_bonjour_unregister(_ handle: Int64) {
    guard handle != 0, let p = UnsafeMutableRawPointer(bitPattern: Int(handle)) else { return }
    DNSServiceRefDeallocate(OpaquePointer(p))
}

// MARK: - App icons

/// Draws the icon of the app (or any file) at path as PNG, size pixels square. Returns a malloc'd
/// buffer (free with ar_free_buffer) and its size, or nil.
// Apps built on Chromium (Electron: Claude, VS Code, Slack…) build their accessibility tree only
// when asked; ask once per process so their text boxes can be seen.
private var axEnabledPIDs = Set<pid_t>()
private let axEnabledLock = NSLock()

private func axString(_ el: AXUIElement, _ attr: String) -> String? {
    var v: CFTypeRef?
    guard AXUIElementCopyAttributeValue(el, attr as CFString, &v) == .success else { return nil }
    return v as? String
}

private let textRoles: Set<String> = ["AXTextField", "AXTextArea", "AXComboBox", "AXSearchField"]

private func isTextBox(_ el: AXUIElement) -> Bool {
    let role = axString(el, kAXRoleAttribute as String) ?? ""
    if textRoles.contains(role) { return true }
    // Inside a contenteditable box in a web page (Chromium marks what's inside one).
    var anc: CFTypeRef?
    if AXUIElementCopyAttributeValue(el, "AXEditableAncestor" as CFString, &anc) == .success, anc != nil { return true }
    return false
}

private func axFrame(_ el: AXUIElement) -> CGRect? {
    var pv: CFTypeRef?, sv: CFTypeRef?
    guard AXUIElementCopyAttributeValue(el, kAXPositionAttribute as CFString, &pv) == .success,
          AXUIElementCopyAttributeValue(el, kAXSizeAttribute as CFString, &sv) == .success,
          let pv, let sv else { return nil }
    var pt = CGPoint.zero, sz = CGSize.zero
    guard AXValueGetValue(pv as! AXValue, .cgPoint, &pt), AXValueGetValue(sv as! AXValue, .cgSize, &sz) else { return nil }
    return CGRect(origin: pt, size: sz)
}

/// Whether the phone's click at (rx, ry) of windowID went into a text box: 1 yes, 0 no, -1 can't
/// tell. The focused element must be a text box and the click inside it: many apps keep their
/// input box focused while you click elsewhere.
@_cdecl("ar_focused_text_input")
public func ar_focused_text_input(_ windowID: UInt32, _ rx: Double, _ ry: Double) -> Int32 {
    guard AXIsProcessTrusted(), let info = findWindowBoundsAndPID(windowID: windowID), info.pid > 0 else { return -1 }
    let app = AXUIElementCreateApplication(info.pid)
    AXUIElementSetMessagingTimeout(app, 0.3)
    enableAppAX(info.pid, app)
    var focused: CFTypeRef?
    guard AXUIElementCopyAttributeValue(app, kAXFocusedUIElementAttribute as CFString, &focused) == .success,
          let f = focused, CFGetTypeID(f) == AXUIElementGetTypeID() else { return 0 }
    var el = f as! AXUIElement
    // A contenteditable box can report focus on a line inside it: walk up to the box itself.
    var box: AXUIElement?
    for _ in 0..<4 {
        let role = axString(el, kAXRoleAttribute as String) ?? ""
        if textRoles.contains(role) { box = el; break }
        if box == nil, isTextBox(el) { box = el }
        var parent: CFTypeRef?
        guard AXUIElementCopyAttributeValue(el, kAXParentAttribute as CFString, &parent) == .success,
              let p = parent, CFGetTypeID(p) == AXUIElementGetTypeID() else { break }
        el = p as! AXUIElement
    }
    guard let box, let frame = axFrame(box) else { return 0 }
    let pt = CGPoint(x: info.bounds.minX + info.bounds.width * rx, y: info.bounds.minY + info.bounds.height * ry)
    return frame.insetBy(dx: -6, dy: -6).contains(pt) ? 1 : 0
}

/// Editors built on VS Code take an accessibility client for a screen reader: they offer (or switch
/// to) "Screen Reader Optimized" mode, which changes how the editor behaves. Leave them alone.
private func isVSCodeFamily(_ pid: pid_t) -> Bool {
    guard let id = NSRunningApplication(processIdentifier: pid)?.bundleIdentifier?.lowercased() else { return false }
    let family = ["com.microsoft.vscode", "com.exafunction.windsurf", "com.todesktop.230313mzl4w4u92", "com.google.antigravity",
                  "com.trae.", "cn.trae.", "dev.kiro.", "qoder", "codebuddy", "com.vscodium"]
    return family.contains { id.hasPrefix($0) || id.contains($0) }
}

private func enableAppAX(_ pid: pid_t, _ app: AXUIElement) {
    if isVSCodeFamily(pid) { return }
    axEnabledLock.lock()
    let first = axEnabledPIDs.insert(pid).inserted
    axEnabledLock.unlock()
    if first {
        AXUIElementSetAttributeValue(app, "AXManualAccessibility" as CFString, kCFBooleanTrue)
        usleep(120_000)
    }
}

// What an AI app shows while it works, or while it waits for a yes/no. Labels are compared after
// dropping a shortcut hint such as "Stop (⌘⌫)" or "Cancel (Esc)".
private let aiWorkingLabels: Set<String> = ["stop", "stop generating", "stop response", "stop streaming", "stop agent",
                                            "stop run", "cancel generation", "cancel request", "cancel run", "interrupt",
                                            "停止", "停止生成", "停止响应", "停止回答", "中断", "终止"]
private let aiApprovalLabels: Set<String> = ["allow", "allow once", "always allow", "allow for this chat", "deny", "approve",
                                             "reject", "允许", "允许一次", "始终允许", "拒绝", "批准"]

private func normalizedLabel(_ s: String) -> String {
    var t = s.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if t.hasSuffix(")"), let open = t.lastIndex(of: "(") { t = String(t[..<open]) }
    if t.hasSuffix("）"), let open = t.lastIndex(of: "（") { t = String(t[..<open]) }
    return t.trimmingCharacters(in: .whitespaces)
}

/// What the AI app in windowID is doing, read from its buttons: 2 working, 3 waiting for the user's
/// approval, 1 idle (waiting for a message), -1 can't tell.
@_cdecl("ar_ai_status")
public func ar_ai_status(_ windowID: UInt32) -> Int32 {
    guard AXIsProcessTrusted(), let info = findWindowBoundsAndPID(windowID: windowID), info.pid > 0 else { return -1 }
    let app = AXUIElementCreateApplication(info.pid)
    AXUIElementSetMessagingTimeout(app, 0.4)
    enableAppAX(info.pid, app)
    guard let win = matchAXWindow(appElem: app, targetBounds: info.bounds) else { return -1 }
    var stack = [win], seen = 0, approval = false
    while let e = stack.popLast(), seen < 6000 {
        seen += 1
        if axString(e, kAXRoleAttribute as String) == "AXButton" {
            for attr in [kAXTitleAttribute as String, kAXDescriptionAttribute as String] {
                guard let raw = axString(e, attr) else { continue }
                let t = normalizedLabel(raw)
                if t.isEmpty { continue }
                if aiWorkingLabels.contains(t) { return 2 }
                if aiApprovalLabels.contains(t) { approval = true }
            }
        }
        var v: CFTypeRef?
        if AXUIElementCopyAttributeValue(e, kAXChildrenAttribute as CFString, &v) == .success, let kids = v as? [AXUIElement] {
            stack.append(contentsOf: kids)
        }
    }
    return approval ? 3 : 1
}

@_cdecl("ar_app_icon")
public func ar_app_icon(_ path: UnsafePointer<CChar>?, _ size: Int32, _ outLen: UnsafeMutablePointer<Int32>?) -> UnsafeMutableRawPointer? {
    guard let path, size > 0 else { return nil }
    let p = String(cString: path)
    guard FileManager.default.fileExists(atPath: p) else { return nil }
    let px = Int(min(max(size, 16), 512))
    // Drawn on the calling thread into an offscreen bitmap: the headless host has no main run loop.
    let icon = NSWorkspace.shared.icon(forFile: p)
    var rect = NSRect(x: 0, y: 0, width: px, height: px)
    guard let cg = icon.cgImage(forProposedRect: &rect, context: nil, hints: nil),
          let ctx = CGContext(data: nil, width: px, height: px, bitsPerComponent: 8, bytesPerRow: 0,
                              space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return nil }
    ctx.interpolationQuality = .high
    ctx.draw(cg, in: CGRect(x: 0, y: 0, width: px, height: px))
    guard let out = ctx.makeImage() else { return nil }
    let png = NSMutableData()
    guard let dest = CGImageDestinationCreateWithData(png as CFMutableData, "public.png" as CFString, 1, nil) else { return nil }
    CGImageDestinationAddImage(dest, out, nil)
    guard CGImageDestinationFinalize(dest) else { return nil }
    let data = png as Data
    guard !data.isEmpty, let buf = malloc(data.count) else { return nil }
    data.copyBytes(to: buf.assumingMemoryBound(to: UInt8.self), count: data.count)
    outLen?.pointee = Int32(data.count)
    return buf
}

// MARK: - Window thumbnails

/// Captures one still image of a window, scaled to at most maxWidth pixels wide, as JPEG. Returns a
/// malloc'd buffer (free with ar_free_buffer) and its size, or nil when the window cannot be captured.
@_cdecl("ar_window_thumbnail")
public func ar_window_thumbnail(
    _ windowID: UInt32,
    _ maxWidth: Int32,
    _ outWidth: UnsafeMutablePointer<UInt32>?,
    _ outHeight: UnsafeMutablePointer<UInt32>?,
    _ outLen: UnsafeMutablePointer<Int32>?
) -> UnsafeMutableRawPointer? {
    guard #available(macOS 14.0, *) else {
        setLastError("window thumbnails need macOS 14")
        return nil
    }
    let contentSem = DispatchSemaphore(value: 0)
    var target: SCWindow?
    var screen: SCDisplay?
    let displayID = displayIDOfStream(windowID) // a whole display: the computers list's still
    let curtainIDs = PrivacyCurtain.shared.windowIDs
    var curtain: [SCWindow] = []
    var selfApp: SCRunningApplication?
    SCShareableContent.getExcludingDesktopWindows(true, onScreenWindowsOnly: false) { content, _ in
        if let displayID {
            screen = content?.displays.first(where: { $0.displayID == displayID })
            curtain = content?.windows.filter { curtainIDs.contains($0.windowID) } ?? []
            selfApp = content?.applications.first { $0.processID == getpid() }
        } else {
            target = content?.windows.first(where: { $0.windowID == windowID })
        }
        contentSem.signal()
    }
    if contentSem.wait(timeout: .now() + 3.0) == .timedOut { return nil }
    let filter: SCContentFilter
    let frame: CGRect
    if let d = screen {
        filter = displayFilter(d, selfApp: selfApp, curtain: curtain)
        frame = CGRect(x: 0, y: 0, width: d.width, height: d.height)
    } else if let win = target {
        filter = SCContentFilter(desktopIndependentWindow: win)
        frame = win.frame
    } else {
        return nil
    }
    guard frame.width > 0, frame.height > 0 else { return nil }

    let cfg = SCStreamConfiguration()
    let natW = Double(frame.width) * 2.0
    let natH = Double(frame.height) * 2.0
    let scale = min(1.0, Double(max(64, maxWidth)) / natW)
    cfg.width = max(32, Int(natW * scale))
    cfg.height = max(24, Int(natH * scale))
    cfg.showsCursor = false
    cfg.scalesToFit = true

    let shotSem = DispatchSemaphore(value: 0)
    var image: CGImage?
    SCScreenshotManager.captureImage(contentFilter: filter, configuration: cfg) { img, _ in
        image = img
        shotSem.signal()
    }
    if shotSem.wait(timeout: .now() + 3.0) == .timedOut { return nil }
    guard let cg = image else { return nil }

    let data = NSMutableData()
    guard let dest = CGImageDestinationCreateWithData(data as CFMutableData, "public.jpeg" as CFString, 1, nil) else { return nil }
    CGImageDestinationAddImage(dest, cg, [kCGImageDestinationLossyCompressionQuality: 0.72] as CFDictionary)
    guard CGImageDestinationFinalize(dest), data.length > 0, let buf = malloc(data.length) else { return nil }
    memcpy(buf, data.bytes, data.length)
    outWidth?.pointee = UInt32(cg.width)
    outHeight?.pointee = UInt32(cg.height)
    outLen?.pointee = Int32(data.length)
    return buf
}

// MARK: - Agent screen

/// A screen of its own for an AI agent (Claude Code, Codex) to work on: a virtual display that
/// extends the desktop (no mirroring), named 「AnyRemote 代理屏」, at one pixel a point so the
/// agent's screenshots and clicks share coordinates. Mouse and keyboard events for it go to the
/// process owning the window under the point (CGEvent.postToPid), never through the HID system, so
/// the person's own cursor and keyboard focus stay where they are.
///
/// Like the phone-shaped screen it goes with this process: WindowServer removes a process's virtual
/// screens, and their windows move to the remaining screens.
final class AgentScreen: @unchecked Sendable {
    static let shared = AgentScreen()

    private let lock = NSLock()
    private let queue = DispatchQueue(label: "anyremote.agent-screen")
    private var display: NSObject?
    private(set) var displayID: CGDirectDisplayID = 0
    /// The app the agent last clicked or opened: keys and text go to it.
    var targetPID: pid_t = 0
    /// The agent's window last clicked or opened: keys are aimed at it.
    var targetWindow: UInt32 = 0
    /// The text box the agent last clicked: typing goes there when the app, in the background,
    /// says nothing has focus (Chromium).
    var lastText: (pid: pid_t, element: AXUIElement)?
    /// The window a mouse button went down in, so the drag and the release go there too.
    var pressTarget: (window: UInt32, pid: pid_t)?

    func currentID() -> CGDirectDisplayID {
        lock.lock()
        defer { lock.unlock() }
        return display != nil ? displayID : 0
    }

    func isAgent(_ id: CGDirectDisplayID) -> Bool {
        id != 0 && id == currentID()
    }

    /// The agent screen, w × h points, made if need be. Its ID, or 0.
    func start(w: Int, h: Int) -> CGDirectDisplayID {
        lock.lock()
        defer { lock.unlock() }
        if display != nil { return displayID }
        guard let descClass = NSClassFromString("CGVirtualDisplayDescriptor") as? NSObject.Type,
              let displayClass = NSClassFromString("CGVirtualDisplay"),
              let settingsClass = NSClassFromString("CGVirtualDisplaySettings") as? NSObject.Type,
              let modeClass = NSClassFromString("CGVirtualDisplayMode") else {
            setLastError("CGVirtualDisplay not available")
            return 0
        }
        let desc = descClass.init()
        desc.setValue(queue, forKey: "queue")
        desc.setValue("AnyRemote 代理屏", forKey: "name")
        desc.setValue(NSNumber(value: UInt32(w)), forKey: "maxPixelsWide")
        desc.setValue(NSNumber(value: UInt32(h)), forKey: "maxPixelsHigh")
        // About an ordinary monitor's density, 110 pixels an inch, so macOS picks one point a pixel.
        desc.setValue(NSValue(size: NSSize(width: Double(w) / 110 * 25.4, height: Double(h) / 110 * 25.4)), forKey: "sizeInMillimeters")
        desc.setValue(NSNumber(value: UInt32(0xA7E0)), forKey: "vendorID")
        desc.setValue(NSNumber(value: UInt32(0x0002)), forKey: "productID")
        desc.setValue(NSNumber(value: UInt32(0x0001)), forKey: "serialNum")

        typealias InitFn = @convention(c) (UnsafeMutableRawPointer, Selector, AnyObject) -> UnsafeMutableRawPointer?
        let initSel = NSSelectorFromString("initWithDescriptor:")
        guard let allocated = (displayClass as AnyObject).perform(NSSelectorFromString("alloc")),
              let initIMP = class_getMethodImplementation(displayClass, initSel),
              let made = unsafeBitCast(initIMP, to: InitFn.self)(allocated.toOpaque(), initSel, desc) else {
            setLastError("CGVirtualDisplay could not be made")
            return 0
        }
        let vd = Unmanaged<NSObject>.fromOpaque(made).takeRetainedValue()
        guard let id = (vd.value(forKey: "displayID") as? NSNumber)?.uint32Value, id != 0 else {
            setLastError("CGVirtualDisplay has no display ID")
            return 0
        }

        typealias ModeInitFn = @convention(c) (UnsafeMutableRawPointer, Selector, UInt, UInt, Double) -> UnsafeMutableRawPointer?
        let modeSel = NSSelectorFromString("initWithWidth:height:refreshRate:")
        guard let modeAlloc = (modeClass as AnyObject).perform(NSSelectorFromString("alloc")),
              let modeIMP = class_getMethodImplementation(modeClass, modeSel),
              let modeRaw = unsafeBitCast(modeIMP, to: ModeInitFn.self)(modeAlloc.toOpaque(), modeSel, UInt(w), UInt(h), 60) else {
            setLastError("CGVirtualDisplayMode could not be made")
            return 0
        }
        let mode = Unmanaged<NSObject>.fromOpaque(modeRaw).takeRetainedValue()
        let settings = settingsClass.init()
        settings.setValue([mode], forKey: "modes")
        settings.setValue(NSNumber(value: UInt32(0)), forKey: "hiDPI")
        typealias ApplyFn = @convention(c) (AnyObject, Selector, AnyObject) -> Bool
        let applySel = NSSelectorFromString("applySettings:")
        guard let applyIMP = class_getMethodImplementation(type(of: vd), applySel),
              unsafeBitCast(applyIMP, to: ApplyFn.self)(vd, applySel, settings) else {
            setLastError("CGVirtualDisplay refused its mode")
            return 0
        }
        display = vd
        displayID = id
        for _ in 0..<60 {
            if Int(CGDisplayBounds(id).width) == w { break }
            Thread.sleep(forTimeInterval: 0.05)
        }
        return id
    }

    func stop() {
        lock.lock()
        display = nil // WindowServer takes the screen away; its windows go to the other screens
        displayID = 0
        targetPID = 0
        targetWindow = 0
        lastText = nil
        pressTarget = nil
        lock.unlock()
    }

    /// The agent screen's bounds in global points, or nil when it is off.
    func bounds() -> CGRect? {
        let id = currentID()
        guard id != 0 else { return nil }
        let b = CGDisplayBounds(id)
        return b.width > 0 ? b : nil
    }
}

/// Owners whose windows are part of the system (menu bar, Dock, wallpaper), not an app's.
private let agentSystemOwners: Set<String> = ["Window Server", "Dock", "WallpaperAgent", "Control Center", "SystemUIServer", "Notification Center"]

/// The window on top at global point pt (and the process owning it), menus and popups included.
private func agentWindowAt(_ pt: CGPoint) -> (window: UInt32, pid: pid_t, owner: String)? {
    guard let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] else {
        return nil
    }
    let me = ProcessInfo.processInfo.processIdentifier
    for entry in list {
        let layer = (entry[kCGWindowLayer as String] as? Int) ?? 0
        if layer < 0 || layer >= 1000 { continue }
        if let alpha = entry[kCGWindowAlpha as String] as? Double, alpha <= 0.01 { continue }
        guard let dict = entry[kCGWindowBounds as String] as? NSDictionary,
              let b = CGRect(dictionaryRepresentation: dict as CFDictionary), b.contains(pt),
              let wid = entry[kCGWindowNumber as String] as? UInt32 else { continue }
        let owner = (entry[kCGWindowOwnerName as String] as? String) ?? ""
        let pid = pid_t((entry[kCGWindowOwnerPID as String] as? Int) ?? 0)
        if agentSystemOwners.contains(owner) || pid == me {
            // The menu bar and the Dock belong to the person's own apps: never a target.
            return nil
        }
        return (wid, pid, owner)
    }
    return nil
}

/// One mouse event at global point pt, for window wid of process pid only.
private func agentPostMouse(_ type: CGEventType, at pt: CGPoint, button: CGMouseButton, clicks: Int, window wid: UInt32, pid: pid_t, flags: CGEventFlags = []) {
    let src = CGEventSource(stateID: .privateState)
    guard let e = CGEvent(mouseEventSource: src, mouseType: type, mouseCursorPosition: pt, mouseButton: button) else { return }
    e.flags = flags
    e.setIntegerValueField(.mouseEventClickState, value: Int64(max(1, clicks)))
    // Which window the event is for: what WindowServer fills in for events it routes itself.
    e.setIntegerValueField(.mouseEventWindowUnderMousePointer, value: Int64(wid))
    e.setIntegerValueField(.mouseEventWindowUnderMousePointerThatCanHandleThisEvent, value: Int64(wid))
    e.postToPid(pid)
}

private func agentResult(_ obj: [String: Any]) -> UnsafeMutablePointer<CChar>? {
    let data = (try? JSONSerialization.data(withJSONObject: obj)) ?? Data("{}".utf8)
    return allocCString(String(decoding: data, as: UTF8.self))
}

/// Starts the agent screen at w × h points; its display ID (no stream flag), or 0 (ar_last_error).
@_cdecl("ar_agent_screen_start")
public func ar_agent_screen_start(_ w: Int32, _ h: Int32) -> UInt32 {
    AgentScreen.shared.start(w: Int(max(640, w)), h: Int(max(480, h)))
}

@_cdecl("ar_agent_screen_stop")
public func ar_agent_screen_stop() {
    AgentScreen.shared.stop()
}

/// The agent screen's display ID (no stream flag), 0 when it is off.
@_cdecl("ar_agent_screen_id")
public func ar_agent_screen_id() -> UInt32 {
    AgentScreen.shared.currentID()
}

private func agentAXString(_ e: AXUIElement, _ attr: String) -> String {
    var v: CFTypeRef?
    AXUIElementCopyAttributeValue(e, attr as CFString, &v)
    return (v as? String) ?? ""
}

private func agentAXParent(_ e: AXUIElement) -> AXUIElement? {
    var v: CFTypeRef?
    guard AXUIElementCopyAttributeValue(e, kAXParentAttribute as CFString, &v) == .success, let p = v else { return nil }
    return (p as! AXUIElement)
}

private func agentAXActions(_ e: AXUIElement) -> [String] {
    var names: CFArray?
    AXUIElementCopyActionNames(e, &names)
    return (names as? [String]) ?? []
}

/// A few words naming an element: its role and label, e.g. 「AXLink "Learn more"」.
private func agentAXLabel(_ e: AXUIElement) -> String {
    let role = agentAXString(e, kAXRoleAttribute as String)
    var label = agentAXString(e, kAXTitleAttribute as String)
    if label.isEmpty { label = agentAXString(e, kAXDescriptionAttribute as String) }
    if label.isEmpty { label = agentAXString(e, kAXValueAttribute as String) }
    if label.isEmpty {
        // A link or button often keeps its words in a text child.
        var v: CFTypeRef?
        AXUIElementCopyAttributeValue(e, kAXChildrenAttribute as CFString, &v)
        for c in (v as? [AXUIElement] ?? []).prefix(3) {
            let t = agentAXString(c, kAXValueAttribute as String)
            if !t.isEmpty { label = t; break }
        }
    }
    label = label.replacingOccurrences(of: "\n", with: " ")
    if label.count > 40 { label = String(label.prefix(40)) + "…" }
    return label.isEmpty ? role : "\(role) “\(label)”"
}

private let agentPressRoles: Set<String> = ["AXButton", "AXLink", "AXMenuItem", "AXMenuButton", "AXCheckBox", "AXRadioButton",
                                            "AXPopUpButton", "AXDisclosureTriangle", "AXTab", "AXMenuBarItem", "AXImage"]

/// Whether e is in a sidebar's list.
private func agentInSidebar(_ e: AXUIElement) -> Bool {
    var cur = agentAXParent(e)
    for _ in 0..<3 {
        guard let p = cur else { return false }
        if agentAXString(p, kAXRoleAttribute as String) == "AXOutline" {
            let d = agentAXString(p, kAXDescriptionAttribute as String).lowercased()
            return d.contains("sidebar") || d.contains("边栏") || agentAXString(p, kAXSubroleAttribute as String) == "AXSourceList"
        }
        cur = agentAXParent(p)
    }
    return false
}

/// Whether e is web content (inside an AXWebArea).
private func agentInWebArea(_ e: AXUIElement) -> Bool {
    var cur: AXUIElement? = e
    for _ in 0..<40 {
        guard let c = cur else { return false }
        if agentAXString(c, kAXRoleAttribute as String) == "AXWebArea" { return true }
        cur = agentAXParent(c)
    }
    return false
}

/// Chromium-based apps (Chrome, Edge, Electron apps): their web content ignores Accessibility
/// presses and events posted to the process, so clicks there borrow the cursor.
private var chromiumCache: [pid_t: Bool] = [:]
private let chromiumLock = NSLock()
func agentIsChromium(_ pid: pid_t) -> Bool {
    chromiumLock.lock()
    if let v = chromiumCache[pid] { chromiumLock.unlock(); return v }
    chromiumLock.unlock()
    var v = false
    if let url = NSRunningApplication(processIdentifier: pid)?.bundleURL {
        let fw = url.appendingPathComponent("Contents/Frameworks").path
        let names = (try? FileManager.default.contentsOfDirectory(atPath: fw)) ?? []
        v = names.contains { n in
            n.hasSuffix(".framework") && ["Electron", "Chrome", "Chromium", "Edge", "Brave", "Vivaldi", "Opera"].contains { n.contains($0) }
        }
    }
    chromiumLock.lock()
    chromiumCache[pid] = v
    chromiumLock.unlock()
    return v
}

/// What a click through Accessibility would do at pt: the element and the action. nil when there
/// is nothing there that takes one.
private struct AgentAXTarget {
    let element: AXUIElement
    let action: String // AXPress, AXOpen, AXShowMenu, AXFocused, AXSelected
    let label: String
}

private func agentAXTarget(pid: pid_t, at pt: CGPoint, clicks: Int, right: Bool, chromium: Bool) -> AgentAXTarget? {
    let app = AXUIElementCreateApplication(pid)
    enableAppAX(pid, app) // Chromium and Electron build their accessibility tree only when asked
    func decide(_ start: AXUIElement) -> AgentAXTarget? {
        var cur: AXUIElement? = start
        for _ in 0..<6 {
            guard let e = cur else { break }
            let role = agentAXString(e, kAXRoleAttribute as String)
            if role == "AXWindow" || role == "AXWebArea" || role == "AXApplication" { break }
            // In Chromium web content AX presses report success and do nothing: leave it to the cursor.
            if chromium && agentInWebArea(e) && !textRoles.contains(role) { return nil }
            let acts = agentAXActions(e)
            if right {
                if acts.contains(kAXShowMenuAction as String) && role != "AXGroup" {
                    return AgentAXTarget(element: e, action: "AXShowMenu", label: agentAXLabel(e))
                }
            } else if textRoles.contains(role) {
                return AgentAXTarget(element: e, action: "AXFocused", label: agentAXLabel(e))
            } else if acts.contains("AXOpen") && (clicks >= 2 || agentInSidebar(e)) {
                // A double click opens; in a sidebar (Finder's places) one click does.
                return AgentAXTarget(element: e, action: "AXOpen", label: agentAXLabel(e))
            } else if acts.contains(kAXPressAction as String) && (agentPressRoles.contains(role) || role.hasSuffix("Button")) {
                return AgentAXTarget(element: e, action: "AXPress", label: agentAXLabel(e))
            } else if role == "AXRow" || role == "AXOutlineRow" {
                return AgentAXTarget(element: e, action: "AXSelected", label: agentAXLabel(e))
            }
            cur = agentAXParent(e)
        }
        return nil
    }
    // The point itself, then a little around it: a click a few points beside a link's text
    // still means the link.
    let offsets: [(CGFloat, CGFloat)] = [(0, 0), (0, -4), (0, 4), (-6, 0), (6, 0), (0, -9), (0, 9), (-12, 0), (12, 0)]
    // Twice: a page that has just loaded may not have its accessibility tree yet (WebKit).
    for attempt in 0..<2 {
        if attempt == 1 {
            if chromium { break }
            usleep(250_000)
        }
        for (dx, dy) in offsets {
            var hit: AXUIElement?
            guard AXUIElementCopyElementAtPosition(app, Float(pt.x + dx), Float(pt.y + dy), &hit) == .success, let e = hit else { continue }
            if let t = decide(e) { return t }
        }
    }
    return nil
}

/// Does the Accessibility side of a click. Whether it took.
private func agentAXPerform(_ t: AgentAXTarget) -> Bool {
    switch t.action {
    case "AXFocused":
        return AXUIElementSetAttributeValue(t.element, kAXFocusedAttribute as CFString, kCFBooleanTrue) == .success
    case "AXSelected":
        return AXUIElementSetAttributeValue(t.element, kAXSelectedAttribute as CFString, kCFBooleanTrue) == .success
    default:
        return AXUIElementPerformAction(t.element, t.action as CFString) == .success
    }
}

/// LaunchServices' own idea of the front app (what lsappinfo front reads): live in any process.
private let agentLSFront: (() -> pid_t)? = {
    typealias FrontFn = @convention(c) (Int32) -> Unmanaged<CFTypeRef>?
    typealias InfoFn = @convention(c) (Int32, CFTypeRef, CFString) -> Unmanaged<CFTypeRef>?
    guard let ls = dlopen("/System/Library/Frameworks/CoreServices.framework/CoreServices", RTLD_LAZY),
          let f = dlsym(ls, "_LSCopyFrontApplication"), let i = dlsym(ls, "_LSCopyApplicationInformationItem"),
          let k = dlsym(ls, "_kLSPIDKey") else { return nil }
    let front = unsafeBitCast(f, to: FrontFn.self)
    let info = unsafeBitCast(i, to: InfoFn.self)
    let pidKey = k.assumingMemoryBound(to: CFString.self).pointee
    return {
        guard let asn = front(-2)?.takeRetainedValue(),
              let v = info(-2, asn, pidKey)?.takeRetainedValue() as? NSNumber else { return 0 }
        return pid_t(v.int32Value)
    }
}()

/// The app the person is using, live, or 0 when it can't be told. NSWorkspace is not asked: in a
/// process without a main run loop (anyremoted) it keeps the app that was in front long ago, and
/// handing the focus "back" to that is how the wrong app came to the front.
private func agentFocusedApp() -> pid_t {
    if let ls = agentLSFront {
        let pid = ls()
        if pid > 0 { return pid }
    }
    var v: CFTypeRef?
    if AXUIElementCopyAttributeValue(AXUIElementCreateSystemWide(), kAXFocusedApplicationAttribute as CFString, &v) == .success, let el = v {
        var pid: pid_t = 0
        AXUIElementGetPid(el as! AXUIElement, &pid)
        if pid > 0 { return pid }
    }
    return 0
}

private func agentActivate(_ pid: pid_t) {
    AXUIElementSetAttributeValue(AXUIElementCreateApplication(pid), kAXFrontmostAttribute as CFString, kCFBooleanTrue)
}

/// While the agent borrows the front on purpose (a key or click with borrow), the focus watch
/// below stands aside, or it would hand the focus back halfway through.
private var agentBorrowingUntil = Date.distantPast
private let agentBorrowLock = NSLock()
private func agentBorrowing(_ on: Bool) {
    agentBorrowLock.lock()
    agentBorrowingUntil = on ? Date().addingTimeInterval(3) : Date().addingTimeInterval(0.3)
    agentBorrowLock.unlock()
}
private func agentIsBorrowing() -> Bool {
    agentBorrowLock.lock(); defer { agentBorrowLock.unlock() }
    return Date() < agentBorrowingUntil
}

/// Runs body, then, if the agent's app (target) took the focus from the person's app, gives it
/// back. Only the agent's app is ever moved out of the way: if the person switched apps meanwhile,
/// that stays. watch is how long to keep looking; after: a while longer in the background, for
/// apps that activate themselves late (Finder, Electron apps after opening a window).
private func agentKeepingFocus<T>(target: @escaping () -> pid_t, watch: Double = 0.3, after: Double = 0, _ body: () -> T) -> T {
    let before = agentFocusedApp()
    let out = body()
    guard before > 0 else { return out }
    let check = {
        let t = target()
        guard t > 0, t != before, !agentIsBorrowing() else { return }
        if agentFocusedApp() == t { agentActivate(before) }
    }
    for _ in 0..<max(1, Int(watch / 0.05)) {
        usleep(50_000)
        check()
    }
    if after > 0 {
        DispatchQueue.global().async {
            for _ in 0..<Int(after / 0.1) {
                usleep(100_000)
                check()
            }
        }
    }
    return out
}

/// The windows on screen, front to back, with bounds: the top one at a point is the first.
private func agentOnScreenWindows() -> [(id: UInt32, pid: pid_t, owner: String, bounds: CGRect, layer: Int)] {
    let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
    var out: [(id: UInt32, pid: pid_t, owner: String, bounds: CGRect, layer: Int)] = []
    for w in list {
        let layer = (w[kCGWindowLayer as String] as? Int) ?? 0
        if let alpha = w[kCGWindowAlpha as String] as? Double, alpha <= 0.05 { continue } // fading out
        guard layer >= 0, layer < 1000, let num = w[kCGWindowNumber as String] as? UInt32,
              let dict = w[kCGWindowBounds as String] as? NSDictionary,
              let r = CGRect(dictionaryRepresentation: dict as CFDictionary) else { continue }
        out.append((num, pid_t((w[kCGWindowOwnerPID as String] as? Int) ?? 0), (w[kCGWindowOwnerName as String] as? String) ?? "", r, layer))
    }
    return out
}

/// Whether window wid is the top ordinary window on the agent screen where it is.
private func agentIsOnTop(_ wid: UInt32, screen b: CGRect) -> Bool {
    let wins = agentOnScreenWindows().filter { $0.layer == 0 && b.intersects($0.bounds) && !agentSystemOwners.contains($0.owner) }
    guard let me = wins.first(where: { $0.id == wid }) else { return false }
    for w in wins {
        if w.id == wid { return true }
        if w.bounds.intersects(me.bounds) { return false } // something above covers part of it
    }
    return true
}

/// Brings window wid of pid in front of the other windows on the agent screen. Within its app
/// Accessibility can raise it; above other apps' windows it takes the app being in front, so the
/// app is made active for a moment and the person's app gets the focus straight back. Whether that
/// was needed.
private func agentRaise(_ wid: UInt32, pid: pid_t, screen b: CGRect) -> (raised: Bool, borrowed: Bool) {
    if let info = findWindowBoundsAndPID(windowID: wid), let ax = matchAXWindow(appElem: AXUIElementCreateApplication(pid), targetBounds: info.bounds) {
        AXUIElementSetAttributeValue(ax, kAXMainAttribute as CFString, kCFBooleanTrue)
        AXUIElementPerformAction(ax, kAXRaiseAction as CFString)
    }
    usleep(60_000)
    if agentIsOnTop(wid, screen: b) { return (true, false) }
    // Activating the app would raise it; only if the person's app can be told, to give it back.
    let before = agentFocusedApp()
    guard before > 0 else { return (false, false) }
    agentActivate(pid)
    for _ in 0..<10 where !agentIsOnTop(wid, screen: b) { usleep(30_000) }
    if before != pid && agentFocusedApp() == pid { agentActivate(before) }
    return (agentIsOnTop(wid, screen: b), true)
}

/// Presses the app's own 「新建窗口」 menu item through Accessibility (works with the app in the
/// background). Whether there was one.
private func agentAXNewWindow(pid: pid_t) -> Bool {
    let app = AXUIElementCreateApplication(pid)
    var bar: CFTypeRef?
    guard AXUIElementCopyAttributeValue(app, kAXMenuBarAttribute as CFString, &bar) == .success, let menuBar = bar else { return false }
    func children(_ e: AXUIElement) -> [AXUIElement] {
        var v: CFTypeRef?
        AXUIElementCopyAttributeValue(e, kAXChildrenAttribute as CFString, &v)
        return (v as? [AXUIElement]) ?? []
    }
    func isNewWindow(_ t: String) -> Bool {
        let l = t.lowercased()
        if l.contains("private") || l.contains("incognito") || l.contains("隐私") || l.contains("无痕") || l.contains("tab") || l.contains("标签") { return false }
        return (l.hasPrefix("new") && l.contains("window")) || (t.hasPrefix("新建") && t.contains("窗口"))
    }
    for top in children(menuBar as! AXUIElement).dropFirst().prefix(3) {
        for menu in children(top) {
            for item in children(menu) where isNewWindow(agentAXString(item, kAXTitleAttribute as String)) {
                if AXUIElementPerformAction(item, kAXPressAction as CFString) == .success { return true }
            }
        }
    }
    return false
}

/// Borrows the cursor for one click: the real cursor goes to pt, clicks there as the person's
/// mouse would (which makes the app active), and goes straight back, the person's app getting the
/// focus back too.
@discardableResult
private func agentBorrowClick(at pt: CGPoint, button: Int, clicks: Int, pid: pid_t) -> Bool {
    let saved = CGEvent(source: nil)?.location ?? .zero
    let before = agentFocusedApp()
    // Without knowing the person's app the focus could not be given back: don't borrow.
    guard before > 0 else { return false }
    agentBorrowing(true)
    defer { agentBorrowing(false) }
    // A click on an app in the background often only brings it forward (no first mouse):
    // bring it forward first, so the click itself counts.
    if before != pid {
        agentActivate(pid)
        for _ in 0..<20 where agentFocusedApp() != pid { usleep(30_000) }
        usleep(80_000)
    }
    // And its window there the key one: a click on another of its windows only makes it key.
    agentFocusTargetWindow(pid: pid, raise: true)
    let src = CGEventSource(stateID: .hidSystemState)
    let btn: CGMouseButton = button == 1 ? .right : .left
    let down: CGEventType = button == 1 ? .rightMouseDown : .leftMouseDown
    let up: CGEventType = button == 1 ? .rightMouseUp : .leftMouseUp
    CGEvent(mouseEventSource: src, mouseType: .mouseMoved, mouseCursorPosition: pt, mouseButton: .left)?.post(tap: .cghidEventTap)
    usleep(20_000)
    for i in 1...max(1, clicks) {
        if let e = CGEvent(mouseEventSource: src, mouseType: down, mouseCursorPosition: pt, mouseButton: btn) {
            e.setIntegerValueField(.mouseEventClickState, value: Int64(i))
            e.post(tap: .cghidEventTap)
        }
        usleep(25_000)
        if let e = CGEvent(mouseEventSource: src, mouseType: up, mouseCursorPosition: pt, mouseButton: btn) {
            e.setIntegerValueField(.mouseEventClickState, value: Int64(i))
            e.post(tap: .cghidEventTap)
        }
        usleep(40_000)
    }
    CGWarpMouseCursorPosition(saved)
    CGAssociateMouseAndMouseCursorPosition(1)
    usleep(80_000)
    if before != pid && agentFocusedApp() == pid { agentActivate(before) }
    return true
}

/// A click at (x, y), points from the agent screen's top-left corner: button 0 left, 1 right;
/// clicks 2 for a double click; borrow 1 to borrow the cursor. JSON {"window_id","pid","app",
/// "via","element","done"} — via says how (AXPress, AXOpen, AXSelected, AXShowMenu, AXFocused,
/// postToPid, borrowCursor); done is false when an Accessibility action was refused — or {"error"}.
@_cdecl("ar_agent_click")
public func ar_agent_click(_ x: Double, _ y: Double, _ button: Int32, _ clicks: Int32, _ borrow: Int32) -> UnsafeMutablePointer<CChar>? {
    guard let b = AgentScreen.shared.bounds() else { return agentResult(["error": "代理屏没有打开"]) }
    let pt = CGPoint(x: b.minX + CGFloat(x), y: b.minY + CGFloat(y))
    guard b.contains(pt) else { return agentResult(["error": "坐标不在代理屏上"]) }
    guard let hit = agentWindowAt(pt) else { return agentResult(["error": "这个位置没有窗口"]) }
    let n = Int(max(1, clicks))
    let chromium = agentIsChromium(hit.pid)
    var out: [String: Any] = ["window_id": Int(hit.window), "pid": Int(hit.pid), "app": hit.owner]
    let screen = AgentScreen.shared
    screen.targetPID = hit.pid
    screen.targetWindow = hit.window

    if borrow != 0 {
        guard agentBorrowClick(at: pt, button: Int(button), clicks: n, pid: hit.pid) else {
            return agentResult(["error": "读不到你现在用的 App，没法借用光标再把焦点还回去，所以没有点"])
        }
        out["via"] = "borrowCursor"
        return agentResult(out)
    }
    agentKeepingFocus(target: { hit.pid }) {
        if let t = agentAXTarget(pid: hit.pid, at: pt, clicks: n, right: button == 1, chromium: chromium) {
            out["element"] = t.label
            screen.lastText = t.action == "AXFocused" ? (hit.pid, t.element) : nil
            if chromium && t.action == "AXFocused" {
                // A Chromium text box: only noted. type clicks it for real while it borrows the
                // front (Chromium drops the focus of a box in the background), once, so an address
                // bar's text is all selected and typing replaces it, as for a person.
                out["via"] = "deferred"
                return
            }
            do {
                out["via"] = t.action
                out["done"] = agentAXPerform(t)
                if t.action == "AXFocused" {
                    // Read focus back: a focused box often looks no different on screen.
                    usleep(50_000)
                    var v: CFTypeRef?
                    if AXUIElementCopyAttributeValue(t.element, kAXFocusedAttribute as CFString, &v) == .success,
                       let on = v as? Bool {
                        out["confirmed"] = on
                    }
                }
                // A text box: focused; a click as well puts the caret where it was asked for.
                if t.action != "AXFocused" { return }
            }
        }
        if chromium {
            // Chromium ignores events posted to its process: borrow the cursor.
            if agentBorrowClick(at: pt, button: Int(button), clicks: n, pid: hit.pid) {
                out["via"] = out["via"] == nil ? "borrowCursor" : "\(out["via"]!)+borrowCursor"
            }
            return
        }
        let btn: CGMouseButton = button == 1 ? .right : .left
        let down: CGEventType = button == 1 ? .rightMouseDown : .leftMouseDown
        let up: CGEventType = button == 1 ? .rightMouseUp : .leftMouseUp
        for i in 1...n {
            agentPostMouse(down, at: pt, button: btn, clicks: i, window: hit.window, pid: hit.pid)
            usleep(30_000)
            agentPostMouse(up, at: pt, button: btn, clicks: i, window: hit.window, pid: hit.pid)
            if i < n { usleep(60_000) }
        }
        out["via"] = out["via"] == nil ? "postToPid" : "\(out["via"]!)+postToPid"
    }
    return agentResult(out)
}

/// Scrolls at (x, y) on the agent screen by dx, dy pixels (dy > 0 scrolls the content down,
/// toward what is further on). JSON as ar_agent_click.
@_cdecl("ar_agent_scroll")
public func ar_agent_scroll(_ x: Double, _ y: Double, _ dx: Int32, _ dy: Int32) -> UnsafeMutablePointer<CChar>? {
    guard let b = AgentScreen.shared.bounds() else { return agentResult(["error": "代理屏没有打开"]) }
    let pt = CGPoint(x: b.minX + CGFloat(x), y: b.minY + CGFloat(y))
    guard let hit = agentWindowAt(pt) else { return agentResult(["error": "这个位置没有窗口"]) }
    let src = CGEventSource(stateID: .privateState)
    // Wheel deltas are the other way round: positive moves the content toward the top.
    guard let e = CGEvent(scrollWheelEvent2Source: src, units: .pixel, wheelCount: 2, wheel1: -dy, wheel2: -dx, wheel3: 0) else {
        return agentResult(["error": "scroll event"])
    }
    e.location = pt
    if agentIsChromium(hit.pid) {
        // Chromium ignores wheel events posted to it, but scrolls whatever is under the cursor,
        // active or not: the cursor goes there for the scroll and straight back, no focus moved.
        let saved = CGEvent(source: nil)?.location ?? .zero
        CGEvent(mouseEventSource: nil, mouseType: .mouseMoved, mouseCursorPosition: pt, mouseButton: .left)?.post(tap: .cghidEventTap)
        usleep(30_000)
        e.post(tap: .cghidEventTap)
        usleep(30_000)
        CGWarpMouseCursorPosition(saved)
        CGAssociateMouseAndMouseCursorPosition(1)
        return agentResult(["window_id": Int(hit.window), "pid": Int(hit.pid), "app": hit.owner, "via": "borrowCursor"])
    }
    e.setIntegerValueField(.mouseEventWindowUnderMousePointer, value: Int64(hit.window))
    e.setIntegerValueField(.mouseEventWindowUnderMousePointerThatCanHandleThisEvent, value: Int64(hit.window))
    e.postToPid(hit.pid)
    return agentResult(["window_id": Int(hit.window), "pid": Int(hit.pid), "app": hit.owner, "via": "postToPid"])
}

/// The process keys go to: the app last clicked or opened, else the one owning the top window on
/// the agent screen.
private func agentKeyTarget() -> pid_t {
    let pid = AgentScreen.shared.targetPID
    if pid > 0, NSRunningApplication(processIdentifier: pid) != nil { return pid }
    guard let b = AgentScreen.shared.bounds() else { return 0 }
    return agentWindowAt(CGPoint(x: b.midX, y: b.midY))?.pid ?? 0
}

/// Makes the agent's window the main (and key) one of its app, so keys sent to the app reach it
/// rather than one of the app's windows on the person's screen.
/// Makes the agent's window the one its app takes keys in (main and focused), and says whether
/// that holds: true too when there is nothing to check (no window known, or the app has no other).
@discardableResult
private func agentFocusTargetWindow(pid: pid_t, raise: Bool = false) -> Bool {
    let wid = AgentScreen.shared.targetWindow
    guard wid != 0, let info = findWindowBoundsAndPID(windowID: wid), info.pid == pid else { return true }
    let appEl = AXUIElementCreateApplication(pid)
    guard let ax = matchAXWindow(appElem: appEl, targetBounds: info.bounds) else { return true }
    for i in 0..<8 {
        AXUIElementSetAttributeValue(ax, kAXMainAttribute as CFString, kCFBooleanTrue)
        AXUIElementSetAttributeValue(ax, kAXFocusedAttribute as CFString, kCFBooleanTrue)
        if raise { AXUIElementPerformAction(ax, kAXRaiseAction as CFString) }
        var fw: CFTypeRef?
        if AXUIElementCopyAttributeValue(appEl, kAXFocusedWindowAttribute as CFString, &fw) == .success, let w = fw {
            if CFEqual(w, ax) { return true }
        } else if i == 0 {
            // The app doesn't say which window has focus: nothing to go by.
            return true
        }
        usleep(40_000)
    }
    // Keys would land in another of its windows. Fine if it has none off the agent screen.
    guard let b = AgentScreen.shared.bounds() else { return false }
    return agentAppWindows(pid).allSatisfy { b.intersects($0.1) }
}

/// A cmd shortcut as the app's own menu item, pressed through Accessibility: works with the app in
/// the background (⌘W, ⌘T, ⌘N …), where posted key events often don't. Returns the item's title.
private func agentPressMenuShortcut(pid: pid_t, key: String, mods: [String]) -> String? {
    guard key.count == 1, mods.contains("cmd") else { return nil }
    let want = key.uppercased()
    var bits = 0
    if mods.contains("shift") { bits |= 1 }
    if mods.contains("alt") || mods.contains("option") { bits |= 2 }
    if mods.contains("ctrl") || mods.contains("control") { bits |= 4 }
    var bar: CFTypeRef?
    guard AXUIElementCopyAttributeValue(AXUIElementCreateApplication(pid), kAXMenuBarAttribute as CFString, &bar) == .success,
          let menuBar = bar else { return nil }
    func children(_ e: AXUIElement) -> [AXUIElement] {
        var v: CFTypeRef?
        guard AXUIElementCopyAttributeValue(e, kAXChildrenAttribute as CFString, &v) == .success else { return [] }
        return (v as? [AXUIElement]) ?? []
    }
    func find(_ e: AXUIElement, depth: Int) -> AXUIElement? {
        for c in children(e) {
            if agentAXString(c, kAXRoleAttribute as String) == "AXMenuItem" {
                var ch: CFTypeRef?, md: CFTypeRef?, en: CFTypeRef?
                if AXUIElementCopyAttributeValue(c, "AXMenuItemCmdChar" as CFString, &ch) == .success,
                   let cs = ch as? String, cs.uppercased() == want {
                    AXUIElementCopyAttributeValue(c, "AXMenuItemCmdModifiers" as CFString, &md)
                    let m = (md as? Int) ?? 0
                    AXUIElementCopyAttributeValue(c, kAXEnabledAttribute as CFString, &en)
                    if m == bits && ((en as? Bool) ?? true) { return c }
                }
            }
            if depth < 4, let hit = find(c, depth: depth + 1) { return hit }
        }
        return nil
    }
    guard let item = find(menuBar as! AXUIElement, depth: 0) else { return nil }
    let title = agentAXString(item, kAXTitleAttribute as String)
    return AXUIElementPerformAction(item, kAXPressAction as CFString) == .success ? title : nil
}

private func agentAXFrame(_ e: AXUIElement) -> CGRect? {
    var p: CFTypeRef?, z: CFTypeRef?
    var pt = CGPoint.zero, sz = CGSize.zero
    guard AXUIElementCopyAttributeValue(e, kAXPositionAttribute as CFString, &p) == .success, let pv = p,
          AXUIElementCopyAttributeValue(e, kAXSizeAttribute as CFString, &z) == .success, let zv = z else { return nil }
    AXValueGetValue(pv as! AXValue, .cgPoint, &pt)
    AXValueGetValue(zv as! AXValue, .cgSize, &sz)
    return CGRect(origin: pt, size: sz)
}

/// Makes the agent's app the front app for body — keys posted to the HID tap then reach it, as
/// typing would — and gives the person's app the focus straight back. Checks at each step that
/// the keys can't land anywhere else (the person's app, another of this app's windows): the error
/// to report if they could, and body is then not run. focus: the element to put the keyboard
/// focus in first (else the one the app has).
private func agentWithBorrowedFront(pid: pid_t, app: String, focus: AXUIElement?, _ body: () -> Void) -> String? {
    let before = agentFocusedApp()
    guard before > 0 else { return "读不到你现在用的 App，没法借用前台再还回去，所以没有按键" }
    agentBorrowing(true)
    defer { agentBorrowing(false) }
    // What has focus inside the app (the text box the agent clicked): activating the app moves
    // its focus to its key window, so it is put back before the keys go.
    var inner: AXUIElement? = focus
    if inner == nil {
        var v: CFTypeRef?
        if AXUIElementCopyAttributeValue(AXUIElementCreateApplication(pid), kAXFocusedUIElementAttribute as CFString, &v) == .success, let e = v {
            inner = (e as! AXUIElement)
        } else if let last = AgentScreen.shared.lastText, last.pid == pid {
            inner = last.element
        }
    }
    if before != pid {
        agentActivate(pid)
        for _ in 0..<20 where agentFocusedApp() != pid { usleep(30_000) }
        guard agentFocusedApp() == pid else { return "\(app) 没能切到前台，按键会落到你正在用的 App，所以没有按键" }
        // The window server routes keys to the new app a moment after it says it is active.
        usleep(120_000)
    }
    let giveBack = { if before != pid && agentFocusedApp() == pid { agentActivate(before) } }
    guard agentFocusTargetWindow(pid: pid, raise: true) else {
        giveBack()
        return "\(app) 的键盘焦点在你屏幕上的另一个窗口，按键会落到那里，所以没有按键"
    }
    if let el = inner {
        AXUIElementSetAttributeValue(el, kAXFocusedAttribute as CFString, kCFBooleanTrue)
        usleep(40_000)
    }
    guard agentFocusedApp() == pid else { return "\(app) 没能留在前台（你可能刚切了 App），按键会落到别处，所以没有按键" }
    body()
    usleep(60_000)
    giveBack()
    return nil
}

/// Presses a key (macKeyCode names, or one character) with modifiers (comma-separated:
/// cmd, ctrl, alt, shift) in the agent's app. borrow 1, or a Chromium app: the app is made active
/// for the key and the person's app gets the focus straight back (borrowFocus). JSON
/// {"pid","app","via"} or {"error"}.
@_cdecl("ar_agent_key")
public func ar_agent_key(_ cKey: UnsafePointer<CChar>?, _ cMods: UnsafePointer<CChar>?, _ borrow: Int32) -> UnsafeMutablePointer<CChar>? {
    let key = cKey.map { String(cString: $0) } ?? ""
    let mods = (cMods.map { String(cString: $0) } ?? "").split(separator: ",").map { String($0).trimmingCharacters(in: .whitespaces) }
    let pid = agentKeyTarget()
    guard pid > 0 else { return agentResult(["error": "代理屏上没有 App：先 open_app 或 click"]) }
    var flags = cgFlags(from: mods)
    var code = macKeyCode(for: key)
    if code == nil, key.count == 1, let ascii = asciiVirtualKey(for: Character(key)) {
        code = ascii.code
        if ascii.shift { flags.insert(.maskShift) }
    }
    guard let keyCode = code else { return agentResult(["error": "不认识的按键：\(key)"]) }
    let app = NSRunningApplication(processIdentifier: pid)?.localizedName ?? ""
    let keyedHere = agentFocusTargetWindow(pid: pid)
    if borrow == 0, let title = agentPressMenuShortcut(pid: pid, key: key, mods: mods) {
        return agentResult(["pid": Int(pid), "app": app, "via": "AXMenu", "element": "菜单项 “\(title)”"])
    }
    let chromium = agentIsChromium(pid)
    // ⌘W in an app in the background: its menu is off and the key is ignored, but the window's
    // close button works. (Chromium takes the key itself, and there ⌘W closes a tab, not the window.)
    if borrow == 0, !chromium, key.lowercased() == "w", mods == ["cmd"] {
        let wid = AgentScreen.shared.targetWindow
        if wid != 0, let info = findWindowBoundsAndPID(windowID: wid), info.pid == pid,
           let b = AgentScreen.shared.bounds(), b.intersects(info.bounds),
           let r = agentPressClose(wid, pid: pid, bounds: info.bounds) {
            return agentResult(["pid": Int(pid), "app": app, "via": "AXCloseButton", "element": "窗口「\(r.title)」的关闭按钮"])
        }
    }
    if borrow != 0 || chromium {
        if let err = agentWithBorrowedFront(pid: pid, app: app, focus: nil, {
            let src = CGEventSource(stateID: .hidSystemState)
            for down in [true, false] {
                if let e = CGEvent(keyboardEventSource: src, virtualKey: keyCode, keyDown: down) {
                    e.flags = flags
                    e.post(tap: .cghidEventTap)
                }
                usleep(25_000)
            }
        }) {
            return agentResult(["error": err])
        }
        return agentResult(["pid": Int(pid), "app": app, "via": "borrowFocus"])
    }
    guard keyedHere else {
        return agentResult(["error": "\(app) 的键盘焦点在你屏幕上的另一个窗口，按键会落到那里，所以没有发送；可以加 borrow: true 重试"])
    }
    postKeyEvent(pid: pid, toPIDOnly: true, code: keyCode, down: true, isRepeat: false, flags: flags)
    usleep(20_000)
    postKeyEvent(pid: pid, toPIDOnly: true, code: keyCode, down: false, isRepeat: false, flags: flags)
    return agentResult(["pid": Int(pid), "app": app, "via": "postToPid"])
}

/// Types text in the agent's app. JSON {"pid","app","via","confirmed"} or {"error"}: confirmed
/// when the text box's value was read back with the text in it.
@_cdecl("ar_agent_type")
public func ar_agent_type(_ cText: UnsafePointer<CChar>?) -> UnsafeMutablePointer<CChar>? {
    let text = cText.map { String(cString: $0) } ?? ""
    let pid = agentKeyTarget()
    guard pid > 0 else { return agentResult(["error": "代理屏上没有 App：先 open_app 或 click"]) }
    let app = NSRunningApplication(processIdentifier: pid)?.localizedName ?? ""
    // Into the app's focused text box through Accessibility, which works with the app in the
    // background; else as key events for the process.
    if agentIsChromium(pid) {
        // Chromium takes text written through Accessibility in the background, then puts the box
        // back as it was when it comes forward (the address bar): type for real instead.
        let lines = text.components(separatedBy: "\n")
        // Where the box last clicked is: clicked again for real while the app is in front, since
        // Chromium drops a text box's focus when it goes to the background and comes back.
        var spot: CGPoint?
        if let last = AgentScreen.shared.lastText, last.pid == pid, let f = agentAXFrame(last.element),
           let b = AgentScreen.shared.bounds(), b.contains(CGPoint(x: f.midX, y: f.midY)) {
            spot = CGPoint(x: f.midX, y: f.midY)
        }
        if let err = agentWithBorrowedFront(pid: pid, app: app, focus: nil, {
            if let pt = spot {
                let saved = CGEvent(source: nil)?.location ?? .zero
                let src = CGEventSource(stateID: .hidSystemState)
                for t in [CGEventType.mouseMoved, .leftMouseDown, .leftMouseUp] {
                    CGEvent(mouseEventSource: src, mouseType: t, mouseCursorPosition: pt, mouseButton: .left)?.post(tap: .cghidEventTap)
                    usleep(25_000)
                }
                CGWarpMouseCursorPosition(saved)
                CGAssociateMouseAndMouseCursorPosition(1)
                usleep(200_000)
            }
            for (i, line) in lines.enumerated() {
                if !line.isEmpty { postUnicodeText(line, pid: pid, toPIDOnly: false); usleep(30_000) }
                if i < lines.count - 1 {
                    let src = CGEventSource(stateID: .hidSystemState)
                    for down in [true, false] {
                        CGEvent(keyboardEventSource: src, virtualKey: 36, keyDown: down)?.post(tap: .cghidEventTap)
                        usleep(25_000)
                    }
                }
            }
        }) {
            return agentResult(["error": err])
        }
        return agentResult(["pid": Int(pid), "app": app, "via": "borrowFocus"])
    }
    var focused: CFTypeRef?
    var el: AXUIElement?
    if AXUIElementCopyAttributeValue(AXUIElementCreateApplication(pid), kAXFocusedUIElementAttribute as CFString, &focused) == .success,
       let f = focused {
        el = (f as! AXUIElement)
    } else if let last = AgentScreen.shared.lastText, last.pid == pid {
        // Nothing has focus as far as the app says (Chromium in the background): the box last clicked.
        AXUIElementSetAttributeValue(last.element, kAXFocusedAttribute as CFString, kCFBooleanTrue)
        el = last.element
    }
    if let el {
        var settable: DarwinBoolean = false
        if AXUIElementIsAttributeSettable(el, kAXSelectedTextAttribute as CFString, &settable) == .success, settable.boolValue,
           AXUIElementSetAttributeValue(el, kAXSelectedTextAttribute as CFString, text as CFString) == .success {
            usleep(30_000)
            let now = agentAXString(el, kAXValueAttribute as String)
            return agentResult(["pid": Int(pid), "app": app, "via": "AXSelectedText", "confirmed": now.contains(text),
                                "element": agentAXLabel(el)])
        }
    }
    guard agentFocusTargetWindow(pid: pid) else {
        return agentResult(["error": "\(app) 的键盘焦点在你屏幕上的另一个窗口，文字会打到那里，所以没有输入；先 click 代理屏上的输入框"])
    }
    postUnicodeText(text, pid: pid, toPIDOnly: true)
    return agentResult(["pid": Int(pid), "app": app, "via": "postToPid"])
}

@_cdecl("ar_agent_screenshot")
public func ar_agent_screenshot(_ maxWidth: Int32, _ outWidth: UnsafeMutablePointer<UInt32>?, _ outHeight: UnsafeMutablePointer<UInt32>?,
                                _ outLen: UnsafeMutablePointer<Int32>?) -> UnsafeMutableRawPointer? {
    guard #available(macOS 14.0, *) else {
        setLastError("screenshots need macOS 14")
        return nil
    }
    let id = AgentScreen.shared.currentID()
    guard id != 0 else {
        setLastError("代理屏没有打开")
        return nil
    }
    let contentSem = DispatchSemaphore(value: 0)
    var target: SCDisplay?
    SCShareableContent.getExcludingDesktopWindows(false, onScreenWindowsOnly: true) { content, err in
        target = content?.displays.first(where: { $0.displayID == id })
        if target == nil { setLastError("代理屏截不到：\(err?.localizedDescription ?? "没有这块屏")") }
        contentSem.signal()
    }
    if contentSem.wait(timeout: .now() + 3.0) == .timedOut { return nil }
    guard let disp = target else { return nil }
    let cfg = SCStreamConfiguration()
    let scale = maxWidth > 0 ? min(1.0, Double(maxWidth) / Double(disp.width)) : 1.0
    cfg.width = max(64, Int(Double(disp.width) * scale))
    cfg.height = max(48, Int(Double(disp.height) * scale))
    cfg.showsCursor = false
    let shotSem = DispatchSemaphore(value: 0)
    var image: CGImage?
    SCScreenshotManager.captureImage(contentFilter: SCContentFilter(display: disp, excludingWindows: []), configuration: cfg) { img, err in
        image = img
        if img == nil { setLastError("代理屏截图失败：\(err?.localizedDescription ?? "")") }
        shotSem.signal()
    }
    if shotSem.wait(timeout: .now() + 5.0) == .timedOut { return nil }
    guard let cg = image else { return nil }
    let data = NSMutableData()
    guard let dest = CGImageDestinationCreateWithData(data as CFMutableData, "public.jpeg" as CFString, 1, nil) else { return nil }
    CGImageDestinationAddImage(dest, cg, [kCGImageDestinationLossyCompressionQuality: 0.8] as CFDictionary)
    guard CGImageDestinationFinalize(dest), data.length > 0, let buf = malloc(data.length) else { return nil }
    memcpy(buf, data.bytes, data.length)
    outWidth?.pointee = UInt32(cg.width)
    outHeight?.pointee = UInt32(cg.height)
    outLen?.pointee = Int32(data.length)
    return buf
}

/// The ordinary windows of process pid on screen: number and bounds.
private func agentAppWindows(_ pid: pid_t) -> [(UInt32, CGRect)] {
    let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
    var out: [(UInt32, CGRect)] = []
    for w in list where (w[kCGWindowLayer as String] as? Int) == 0 && pid_t((w[kCGWindowOwnerPID as String] as? Int) ?? 0) == pid {
        guard let num = w[kCGWindowNumber as String] as? UInt32,
              let dict = w[kCGWindowBounds as String] as? NSDictionary,
              let b = CGRect(dictionaryRepresentation: dict as CFDictionary), b.width >= 120, b.height >= 80 else { continue }
        out.append((num, b))
    }
    return out
}

/// Moves window (bounds now) of pid onto the agent screen b, shrunk to fit.
private func agentMoveWindow(pid: pid_t, now: CGRect, onto b: CGRect) -> Bool {
    guard let axWin = matchAXWindow(appElem: AXUIElementCreateApplication(pid), targetBounds: now) else { return false }
    let inset: CGFloat = 24
    var size = CGSize(width: min(now.width, b.width - 2 * inset), height: min(now.height, b.height - 2 * inset - 30))
    var pos = CGPoint(x: b.minX + inset, y: b.minY + inset + 30) // below the screen's menu bar
    guard let p = AXValueCreate(.cgPoint, &pos), let sz = AXValueCreate(.cgSize, &size) else { return false }
    // Onto the screen first, then the size (some apps refuse a size their old screen can't
    // hold), then both once more for the ones that moved or grew back.
    AXUIElementSetAttributeValue(axWin, kAXPositionAttribute as CFString, p)
    AXUIElementSetAttributeValue(axWin, kAXSizeAttribute as CFString, sz)
    usleep(100_000)
    AXUIElementSetAttributeValue(axWin, kAXSizeAttribute as CFString, sz)
    let ok = AXUIElementSetAttributeValue(axWin, kAXPositionAttribute as CFString, p) == .success
    AXUIElementPerformAction(axWin, kAXRaiseAction as CFString)
    return ok
}

/// Where an app is: a path to a .app, a bundle ID, or a name LaunchServices knows.
private func agentResolveApp(_ name: String) -> URL? {
    let fm = FileManager.default
    if name.hasPrefix("/"), fm.fileExists(atPath: name) { return URL(fileURLWithPath: name) }
    if name.contains("."), !name.hasSuffix(".app"), let u = NSWorkspace.shared.urlForApplication(withBundleIdentifier: name) { return u }
    let base = name.hasSuffix(".app") ? String(name.dropLast(4)) : name
    let dirs = ["/Applications", "/System/Applications", "/System/Applications/Utilities", "/Applications/Utilities",
                NSHomeDirectory() + "/Applications", "/System/Library/CoreServices"]
    for d in dirs {
        let p = d + "/" + base + ".app"
        if fm.fileExists(atPath: p) { return URL(fileURLWithPath: p) }
    }
    // Case and localized names: compare against what is in the folders.
    for d in dirs {
        guard let items = try? fm.contentsOfDirectory(atPath: d) else { continue }
        for it in items where it.hasSuffix(".app") {
            let n = String(it.dropLast(4))
            if n.caseInsensitiveCompare(base) == .orderedSame { return URL(fileURLWithPath: d + "/" + it) }
            if let bundle = Bundle(path: d + "/" + it),
               let disp = (bundle.localizedInfoDictionary?["CFBundleDisplayName"] ?? bundle.infoDictionary?["CFBundleDisplayName"] ?? bundle.localizedInfoDictionary?["CFBundleName"]) as? String,
               disp.caseInsensitiveCompare(base) == .orderedSame {
                return URL(fileURLWithPath: d + "/" + it)
            }
        }
    }
    return nil
}

/// Opens an app without bringing it in front of the person's screen, and puts its window on the
/// agent screen, in front of the others there: a window it opens now, or (already running, nothing
/// new) a new one asked for through its menu or with ⌘N. JSON {"pid","app","moved","window_id",
/// "on_top","borrowed_focus"} or {"error"}.
@_cdecl("ar_agent_open_app")
public func ar_agent_open_app(_ cName: UnsafePointer<CChar>?) -> UnsafeMutablePointer<CChar>? {
    let name = (cName.map { String(cString: $0) } ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    guard let b = AgentScreen.shared.bounds() else { return agentResult(["error": "代理屏没有打开"]) }
    guard !name.isEmpty, let url = agentResolveApp(name) else { return agentResult(["error": "找不到 App：\(name)"]) }
    let bundleID = Bundle(url: url)?.bundleIdentifier
    let running = NSWorkspace.shared.runningApplications.first { app in
        (bundleID != nil && app.bundleIdentifier == bundleID) || app.bundleURL?.standardizedFileURL == url.standardizedFileURL
    }
    let before = Set((running.map { agentAppWindows($0.processIdentifier) } ?? []).map { $0.0 })
    var launched: pid_t = running?.processIdentifier ?? 0
    // An app that opens a window may activate itself a while later (Finder, Electron apps): keep
    // giving the focus back for a few seconds after this returns.
    return agentKeepingFocus(target: { launched }, watch: 0.5, after: 6) {
        agentOpenApp(name: name, url: url, running: running, before: before, onto: b) { launched = $0 }
    }
}

private func agentOpenApp(name: String, url: URL, running: NSRunningApplication?, before: Set<UInt32>, onto b: CGRect,
                          started: (pid_t) -> Void) -> UnsafeMutablePointer<CChar>? {
    var pid = running?.processIdentifier ?? 0
    if running == nil {
        let cfg = NSWorkspace.OpenConfiguration()
        cfg.activates = false
        cfg.addsToRecentItems = false
        let sem = DispatchSemaphore(value: 0)
        var launchErr: String?
        NSWorkspace.shared.openApplication(at: url, configuration: cfg) { app, err in
            if let app { pid = app.processIdentifier }
            if let err { launchErr = err.localizedDescription }
            sem.signal()
        }
        if sem.wait(timeout: .now() + 20) == .timedOut || pid <= 0 {
            return agentResult(["error": "打不开 \(name)：\(launchErr ?? "超时")"])
        }
    }
    started(pid)

    // Already on the agent screen: bring that window forward rather than open another.
    if running != nil, let have = agentAppWindows(pid).first(where: { b.intersects($0.1) }) {
        AgentScreen.shared.targetPID = pid
        AgentScreen.shared.targetWindow = have.0
        let raise = agentRaise(have.0, pid: pid, screen: b)
        return agentResult(["pid": Int(pid), "app": running?.localizedName ?? name, "moved": 0, "window_id": Int(have.0),
                            "reused": true, "on_top": raise.raised, "borrowed_focus": raise.borrowed])
    }

    var fresh: [(UInt32, CGRect)] = []
    var askedNew = 0
    for i in 0..<100 {
        fresh = agentAppWindows(pid).filter { !before.contains($0.0) }
        if !fresh.isEmpty { break }
        if askedNew == 0 && (running != nil ? i >= 2 : i >= 25) {
            askedNew = 1
            if !agentAXNewWindow(pid: pid) { askedNew = 2 }
        }
        if askedNew == 2 || (askedNew == 1 && i >= 45) {
            askedNew = 3
            postKeyEvent(pid: pid, toPIDOnly: true, code: 45, down: true, isRepeat: false, flags: .maskCommand)
            postKeyEvent(pid: pid, toPIDOnly: true, code: 45, down: false, isRepeat: false, flags: .maskCommand)
        }
        Thread.sleep(forTimeInterval: 0.1)
    }
    AgentScreen.shared.targetPID = pid
    let appName = NSRunningApplication(processIdentifier: pid)?.localizedName ?? name
    guard let first = fresh.first else {
        return agentResult(["pid": Int(pid), "app": appName, "moved": 0,
                            "error": running != nil ? "\(appName) 已在运行，没开出新窗口；它的窗口还在你的屏幕上，没有移动" : "\(appName) 没有打开窗口"])
    }
    var moved = 0
    for (_, r) in fresh where !b.contains(r) {
        if agentMoveWindow(pid: pid, now: r, onto: b) { moved += 1 }
    }
    AgentScreen.shared.targetWindow = first.0
    usleep(150_000)
    let raise = agentRaise(first.0, pid: pid, screen: b)
    return agentResult(["pid": Int(pid), "app": appName, "moved": moved, "window_id": Int(first.0),
                        "on_top": raise.raised, "borrowed_focus": raise.borrowed])
}

/// The windows on the agent screen, front to back: JSON [{"window_id","pid","app","title","x","y","width","height"}],
/// positions in points from the screen's top-left corner. Read twice a moment apart, so a window
/// that is closing (still fading out) isn't listed.
@_cdecl("ar_agent_list_windows")
public func ar_agent_list_windows() -> UnsafeMutablePointer<CChar>? {
    guard let b = AgentScreen.shared.bounds() else { return allocCString("[]") }
    func read() -> [[String: Any]] {
        let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
        var out: [[String: Any]] = []
        for w in list {
            let layer = (w[kCGWindowLayer as String] as? Int) ?? 0
            let owner = (w[kCGWindowOwnerName as String] as? String) ?? ""
            if let alpha = w[kCGWindowAlpha as String] as? Double, alpha <= 0.05 { continue }
            guard layer >= 0, layer < 1000, !agentSystemOwners.contains(owner),
                  let num = w[kCGWindowNumber as String] as? UInt32,
                  let dict = w[kCGWindowBounds as String] as? NSDictionary,
                  let r = CGRect(dictionaryRepresentation: dict as CFDictionary), r.width >= 40, r.height >= 20, b.intersects(r) else { continue }
            out.append(["window_id": Int(num), "pid": (w[kCGWindowOwnerPID as String] as? Int) ?? 0, "app": owner,
                        "title": (w[kCGWindowName as String] as? String) ?? "",
                        "x": Int(r.minX - b.minX), "y": Int(r.minY - b.minY), "width": Int(r.width), "height": Int(r.height)])
        }
        return out
    }
    let first = read()
    usleep(250_000)
    let second = read()
    let firstIDs = Set(first.compactMap { $0["window_id"] as? Int })
    let out = second.filter { firstIDs.contains(($0["window_id"] as? Int) ?? -1) }
    let data = (try? JSONSerialization.data(withJSONObject: out)) ?? Data("[]".utf8)
    return allocCString(String(decoding: data, as: UTF8.self))
}

/// Presses a window's close button (Accessibility) and waits a moment for it to go: (title, gone),
/// or nil without a close button to press.
private func agentPressClose(_ wid: UInt32, pid: pid_t, bounds: CGRect) -> (title: String, gone: Bool)? {
    guard let ax = matchAXWindow(appElem: AXUIElementCreateApplication(pid), targetBounds: bounds) else { return nil }
    let title = agentAXString(ax, kAXTitleAttribute as String)
    var btn: CFTypeRef?
    guard AXUIElementCopyAttributeValue(ax, kAXCloseButtonAttribute as CFString, &btn) == .success, let close = btn,
          AXUIElementPerformAction(close as! AXUIElement, kAXPressAction as CFString) == .success else { return nil }
    // Wait for it to go (a document may ask to save first: then it stays).
    for _ in 0..<20 {
        usleep(50_000)
        if !agentOnScreenWindows().contains(where: { $0.id == wid }) { return (title, true) }
    }
    return (title, false)
}

/// Closes a window on the agent screen with its close button (Accessibility). JSON {"app","title"}
/// or {"error"}.
@_cdecl("ar_agent_close_window")
public func ar_agent_close_window(_ wid: UInt32) -> UnsafeMutablePointer<CChar>? {
    guard let b = AgentScreen.shared.bounds() else { return agentResult(["error": "代理屏没有打开"]) }
    guard let info = findWindowBoundsAndPID(windowID: wid), info.pid > 0 else { return agentResult(["error": "没有这个窗口：\(wid)"]) }
    guard b.intersects(info.bounds) else { return agentResult(["error": "这个窗口不在代理屏上，不关"]) }
    let app = NSRunningApplication(processIdentifier: info.pid)?.localizedName ?? ""
    guard let r = agentPressClose(wid, pid: info.pid, bounds: info.bounds) else {
        return agentResult(["error": "\(app) 的这个窗口没有可按的关闭按钮"])
    }
    return agentResult(["app": app, "title": r.title, "closed": r.gone])
}

/// Quits an app the agent opened: one whose every window is on the agent screen. JSON {"app","quit"}
/// or {"error"}.
@_cdecl("ar_agent_quit_app")
public func ar_agent_quit_app(_ cName: UnsafePointer<CChar>?) -> UnsafeMutablePointer<CChar>? {
    let name = (cName.map { String(cString: $0) } ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    guard let b = AgentScreen.shared.bounds() else { return agentResult(["error": "代理屏没有打开"]) }
    let url = agentResolveApp(name)
    let bundleID = url.flatMap { Bundle(url: $0)?.bundleIdentifier }
    guard let app = NSWorkspace.shared.runningApplications.first(where: { a in
        (bundleID != nil && a.bundleIdentifier == bundleID) || (a.localizedName ?? "").caseInsensitiveCompare(name) == .orderedSame
    }) else { return agentResult(["error": "\(name) 没在运行"]) }
    let appName = app.localizedName ?? name
    if app.bundleIdentifier == "com.apple.finder" {
        return agentResult(["error": "访达（Finder）不能退出；用 close_window 关掉它的窗口"])
    }
    let elsewhere = agentAppWindows(app.processIdentifier).filter { !b.intersects($0.1) }
    if !elsewhere.isEmpty {
        return agentResult(["error": "\(appName) 在用户的屏幕上也有 \(elsewhere.count) 个窗口，不能退出；用 close_window 关掉代理屏上的窗口"])
    }
    guard app.terminate() else { return agentResult(["error": "\(appName) 拒绝退出"]) }
    var quit = false
    for _ in 0..<80 {
        usleep(100_000)
        if app.isTerminated { quit = true; break }
    }
    return agentResult(["app": appName, "quit": quit])
}

/// Input from the phone for the agent screen: like the agent's own, to the window's process only,
/// so the person's cursor here doesn't jump to the agent screen.
private func agentInjectInput(_ ev: NativeInputEvent) -> Int32 {
    guard let b = AgentScreen.shared.bounds() else { return -3 }
    let pt = CGPoint(x: b.minX + CGFloat(min(1, max(0, ev.rx ?? 0.5))) * b.width,
                     y: b.minY + CGFloat(min(1, max(0, ev.ry ?? 0.5))) * b.height)
    let btnNum = ev.button ?? 0
    let btn: CGMouseButton = btnNum == 1 ? .right : .left
    let flags = cgFlags(from: ev.modifiers)
    let screen = AgentScreen.shared
    switch ev.kind {
    case "mouse_move":
        return 0
    case "mouse_down":
        guard let hit = agentWindowAt(pt) else { return 0 }
        screen.pressTarget = (hit.window, hit.pid)
        screen.targetPID = hit.pid
        agentPostMouse(btnNum == 1 ? .rightMouseDown : .leftMouseDown, at: pt, button: btn, clicks: ev.click_count ?? 1,
                       window: hit.window, pid: hit.pid, flags: flags)
    case "mouse_drag":
        guard let t = screen.pressTarget else { return 0 }
        agentPostMouse(btnNum == 1 ? .rightMouseDragged : .leftMouseDragged, at: pt, button: btn, clicks: 1, window: t.window, pid: t.pid, flags: flags)
    case "mouse_up":
        guard let t = screen.pressTarget ?? agentWindowAt(pt).map({ ($0.window, $0.pid) }) else { return 0 }
        screen.pressTarget = nil
        agentPostMouse(btnNum == 1 ? .rightMouseUp : .leftMouseUp, at: pt, button: btn, clicks: ev.click_count ?? 1,
                       window: t.window, pid: t.pid, flags: flags)
    case "mouse_scroll":
        guard let hit = agentWindowAt(pt),
              let e = CGEvent(scrollWheelEvent2Source: CGEventSource(stateID: .privateState), units: .pixel, wheelCount: 2,
                              wheel1: Int32(ev.delta_y ?? 0), wheel2: Int32(ev.delta_x ?? 0), wheel3: 0) else { return 0 }
        e.location = pt
        e.flags = flags
        e.setIntegerValueField(.mouseEventWindowUnderMousePointer, value: Int64(hit.window))
        e.postToPid(hit.pid)
    case "key_down", "key_up", "key_shortcut":
        let pid = agentKeyTarget()
        guard pid > 0 else { return 0 }
        let code: CGKeyCode? = ev.key.flatMap { macKeyCode(for: $0) } ?? ev.key_code.map { CGKeyCode($0) }
        guard let keyCode = code else { return -4 }
        if ev.kind == "key_shortcut" {
            postKeyEvent(pid: pid, toPIDOnly: true, code: keyCode, down: true, isRepeat: false, flags: flags)
            postKeyEvent(pid: pid, toPIDOnly: true, code: keyCode, down: false, isRepeat: false, flags: flags)
        } else {
            postKeyEvent(pid: pid, toPIDOnly: true, code: keyCode, down: ev.kind == "key_down", isRepeat: ev.repeat ?? false, flags: flags)
        }
    case "ime_text":
        let pid = agentKeyTarget()
        guard pid > 0 else { return 0 }
        if let txt = ev.text, !txt.isEmpty { postUnicodeText(txt, pid: pid, toPIDOnly: true) }
        if ev.submit == "enter" || ev.submit == "cmd_enter" {
            usleep(15_000)
            let f: CGEventFlags = ev.submit == "cmd_enter" ? .maskCommand : []
            postKeyEvent(pid: pid, toPIDOnly: true, code: 36, down: true, isRepeat: false, flags: f)
            postKeyEvent(pid: pid, toPIDOnly: true, code: 36, down: false, isRepeat: false, flags: f)
        }
    default:
        return -5
    }
    return 0
}

// MARK: - The computer's sound (远程声音)


/// Captures what the Mac plays (less AnyRemote's own sound) with ScreenCaptureKit and encodes it
/// as AAC-LC, 48 kHz stereo. Packets wait in a short queue for ar_audio_poll; when nobody takes
/// them the oldest go, so the sound never falls behind.
final class AudioCapture: NSObject, SCStreamOutput, SCStreamDelegate, @unchecked Sendable {
    static let sampleRate = 48000.0
    static let channels: AVAudioChannelCount = 2
    private var stream: SCStream?
    private let queue = DispatchQueue(label: "anyremote.audio")
    private var converter: AVAudioConverter?
    private var pcmFormat: AVAudioFormat?
    private let aacFormat: AVAudioFormat
    private let lock = NSLock()
    private var packets: [(ts: UInt64, data: Data)] = []
    // PCM not yet encoded: the encoder takes 1024 frames a packet.
    private var pending: AVAudioPCMBuffer?

    override init() {
        var asbd = AudioStreamBasicDescription(mSampleRate: AudioCapture.sampleRate, mFormatID: kAudioFormatMPEG4AAC,
                                               mFormatFlags: 0, mBytesPerPacket: 0, mFramesPerPacket: 1024,
                                               mBytesPerFrame: 0, mChannelsPerFrame: UInt32(AudioCapture.channels),
                                               mBitsPerChannel: 0, mReserved: 0)
        aacFormat = AVAudioFormat(streamDescription: &asbd)!
        super.init()
    }

    func start() -> Bool {
        let sem = DispatchSemaphore(value: 0)
        var content: SCShareableContent?
        var err: Error?
        SCShareableContent.getExcludingDesktopWindows(false, onScreenWindowsOnly: true) { c, e in
            content = c; err = e; sem.signal()
        }
        guard sem.wait(timeout: .now() + 5) == .success, let content, let display = content.displays.first else {
            setLastError("no display to capture sound from: \(err?.localizedDescription ?? "timed out")")
            return false
        }
        let filter = SCContentFilter(display: display, excludingWindows: [])
        let cfg = SCStreamConfiguration()
        cfg.capturesAudio = true
        cfg.excludesCurrentProcessAudio = true
        cfg.sampleRate = Int(AudioCapture.sampleRate)
        cfg.channelCount = Int(AudioCapture.channels)
        // The picture isn't wanted: as small and rare as ScreenCaptureKit allows.
        cfg.width = 2
        cfg.height = 2
        cfg.minimumFrameInterval = CMTime(value: 1, timescale: 1)
        cfg.queueDepth = 3
        let s = SCStream(filter: filter, configuration: cfg, delegate: self)
        do {
            try s.addStreamOutput(self, type: .audio, sampleHandlerQueue: queue)
            try s.addStreamOutput(self, type: .screen, sampleHandlerQueue: queue)
        } catch {
            setLastError("audio output: \(error.localizedDescription)")
            return false
        }
        var startErr: Error?
        let started = DispatchSemaphore(value: 0)
        s.startCapture { e in startErr = e; started.signal() }
        guard started.wait(timeout: .now() + 5) == .success else {
            setLastError("audio capture timed out")
            return false
        }
        if let startErr {
            setLastError("audio capture failed: \(startErr.localizedDescription)")
            return false
        }
        stream = s
        return true
    }

    func stop() {
        stream?.stopCapture { _ in }
        stream = nil
    }

    func stream(_ stream: SCStream, didStopWithError error: Error) {
        setLastError("audio capture stopped: \(error.localizedDescription)")
    }

    func stream(_ stream: SCStream, didOutputSampleBuffer sb: CMSampleBuffer, of type: SCStreamOutputType) {
        guard type == .audio, sb.isValid, let fd = CMSampleBufferGetFormatDescription(sb),
              let asbdPtr = CMAudioFormatDescriptionGetStreamBasicDescription(fd) else { return }
        let frames = AVAudioFrameCount(CMSampleBufferGetNumSamples(sb))
        guard frames > 0 else { return }
        var asbd = asbdPtr.pointee
        guard let inFormat = AVAudioFormat(streamDescription: &asbd) else { return }
        if pcmFormat == nil || pcmFormat! != inFormat {
            pcmFormat = inFormat
            converter = AVAudioConverter(from: inFormat, to: aacFormat)
            converter?.bitRate = 128_000
            pending = nil
        }
        guard let buf = AVAudioPCMBuffer(pcmFormat: inFormat, frameCapacity: frames) else { return }
        buf.frameLength = frames
        let st = CMSampleBufferCopyPCMDataIntoAudioBufferList(sb, at: 0, frameCount: Int32(frames), into: buf.mutableAudioBufferList)
        guard st == noErr else { return }
        append(buf)
        encodeWhole()
    }

    private func append(_ buf: AVAudioPCMBuffer) {
        guard let fmt = pcmFormat else { return }
        let have = pending?.frameLength ?? 0
        guard let joined = AVAudioPCMBuffer(pcmFormat: fmt, frameCapacity: have + buf.frameLength) else { return }
        for src in [pending, buf].compactMap({ $0 }) {
            copyFrames(src, into: joined)
        }
        pending = joined
    }

    private func copyFrames(_ src: AVAudioPCMBuffer, into dst: AVAudioPCMBuffer, from: AVAudioFrameCount = 0, count: AVAudioFrameCount? = nil) {
        let n = count ?? (src.frameLength - from)
        let srcList = UnsafeMutableAudioBufferListPointer(src.mutableAudioBufferList)
        let dstList = UnsafeMutableAudioBufferListPointer(dst.mutableAudioBufferList)
        let bpf = Int(src.format.streamDescription.pointee.mBytesPerFrame)
        for i in 0..<min(srcList.count, dstList.count) {
            guard let s = srcList[i].mData, let d = dstList[i].mData else { continue }
            memcpy(d + Int(dst.frameLength) * bpf, s + Int(from) * bpf, Int(n) * bpf)
            dstList[i].mDataByteSize = UInt32((Int(dst.frameLength) + Int(n)) * bpf)
        }
        dst.frameLength += n
    }

    /// Encodes every whole 1024 frames waiting; the rest waits for more.
    private func encodeWhole() {
        guard let conv = converter, let fmt = pcmFormat, let all = pending else { return }
        var used: AVAudioFrameCount = 0
        while all.frameLength - used >= 1024 {
            guard let chunk = AVAudioPCMBuffer(pcmFormat: fmt, frameCapacity: 1024) else { return }
            copyFrames(all, into: chunk, from: used, count: 1024)
            used += 1024
            let out = AVAudioCompressedBuffer(format: aacFormat, packetCapacity: 4, maximumPacketSize: conv.maximumOutputPacketSize)
            var fed = false
            var cerr: NSError?
            let status = conv.convert(to: out, error: &cerr) { _, outStatus in
                if fed { outStatus.pointee = .noDataNow; return nil }
                fed = true
                outStatus.pointee = .haveData
                return chunk
            }
            if status == .error { continue }
            let ts = UInt64(Date().timeIntervalSince1970 * 1_000_000)
            for i in 0..<Int(out.packetCount) {
                guard let desc = out.packetDescriptions?[i] else { continue }
                let data = Data(bytes: out.data + Int(desc.mStartOffset), count: Int(desc.mDataByteSize))
                lock.lock()
                packets.append((ts, data))
                if packets.count > 50 { packets.removeFirst(packets.count - 50) } // ~1 s
                lock.unlock()
            }
        }
        if used > 0 {
            let rest = all.frameLength - used
            if let left = AVAudioPCMBuffer(pcmFormat: fmt, frameCapacity: max(rest, 1)) {
                if rest > 0 { copyFrames(all, into: left, from: used, count: rest) }
                pending = left
            }
        }
    }

    func next() -> (ts: UInt64, data: Data)? {
        lock.lock(); defer { lock.unlock() }
        return packets.isEmpty ? nil : packets.removeFirst()
    }
}

private var audioCaptures: [UInt64: AudioCapture] = [:]
private var nextAudioHandle: UInt64 = 1
private let audioLock = NSLock()

/// Starts capturing the Mac's sound; 0 when it can't (ar_last_error says why).
@_cdecl("ar_audio_start")
public func ar_audio_start() -> UInt64 {
    let cap = AudioCapture()
    guard cap.start() else { return 0 }
    audioLock.lock(); defer { audioLock.unlock() }
    let h = nextAudioHandle
    nextAudioHandle &+= 1
    audioCaptures[h] = cap
    return h
}

@_cdecl("ar_audio_stop")
public func ar_audio_stop(_ handle: UInt64) {
    audioLock.lock()
    let cap = audioCaptures.removeValue(forKey: handle)
    audioLock.unlock()
    cap?.stop()
}

/// The next AAC packet (malloc'd, free with ar_free_buffer), or nil when none waits.
@_cdecl("ar_audio_poll")
public func ar_audio_poll(_ handle: UInt64, _ outTsUs: UnsafeMutablePointer<UInt64>?, _ outLen: UnsafeMutablePointer<Int32>?) -> UnsafeMutableRawPointer? {
    audioLock.lock()
    let cap = audioCaptures[handle]
    audioLock.unlock()
    guard let cap, let pk = cap.next(), pk.data.count > 0, let buf = malloc(pk.data.count) else { return nil }
    pk.data.copyBytes(to: buf.assumingMemoryBound(to: UInt8.self), count: pk.data.count)
    outTsUs?.pointee = pk.ts
    outLen?.pointee = Int32(pk.data.count)
    return buf
}

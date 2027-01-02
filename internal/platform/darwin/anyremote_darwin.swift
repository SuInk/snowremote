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
import Carbon.HIToolbox
import OpenDirectory
import dnssd
import VideoToolbox
import CoreVideo
import AVFoundation
import Accelerate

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
    var other_space: Bool?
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
    /// boost, for a network with room: twice the bits, and half as many again at 120 a
    /// second (each picture then differs less from the last).
    static func bitrate(width: Int, height: Int, quality: Int, fps: Int, boost: Bool = false) -> Int {
        let q = Double(min(100, max(20, quality)))
        let bpp = 0.014 + (q - 20) / 80 * 0.086 // bits per pixel per frame (up to 0.10 bpp for crisp Retina UI text)
        let bps = Double(width * height) * Double(min(60, max(10, fps))) * bpp
        if boost { return Int(min(150_000_000, max(800_000, bps * (fps > 60 ? 3 : 2)))) }
        return Int(min(48_000_000, max(800_000, bps)))
    }

    private func makeSession(width: Int, height: Int) -> Bool {
        invalidate()
        // For full-chroma HEVC 4:4:4 (high-clarity desktop mode), avoid FaceTime's strict per-frame
        // EnableLowLatencyRateControl CBR cap (which cuts UI text keyframe quality in half on static
        // screens); RealTime + AllowFrameReordering=false still encodes with 0-frame reordering delay!
        var tries: [(CMVideoCodecType, Bool)] = []
        if preferHEVC {
            if fullChroma {
                tries += [(kCMVideoCodecType_HEVC, false), (kCMVideoCodecType_HEVC, true)]
            } else {
                tries += [(kCMVideoCodecType_HEVC, true), (kCMVideoCodecType_HEVC, false)]
            }
        }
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
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_MaxFrameDelayCount, value: 0 as CFNumber)
            // Single-reference zero-sublayer DPB drops HEVC max_dec_pic_buffering_minus1 (5 -> 1) and
            // H.264 max_dec_frame_buffering (4 -> 1) so Android hardware MediaCodec decoders emit every
            // frame immediately instead of holding 4-5 frames in their output delay queue.
            VTSessionSetProperty(s, key: "ReferenceBufferCount" as CFString, value: 1 as CFNumber)
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_BaseLayerFrameRateFraction, value: 1.0 as CFNumber)
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_MaxKeyFrameInterval, value: 3600 as CFNumber)
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_MaxKeyFrameIntervalDuration, value: 60 as CFNumber)
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_ExpectedFrameRate, value: fps as CFNumber)
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_AverageBitRate, value: rate(isHEVC) as CFNumber)
            limitRate(s, isHEVC)
            if !lowLatency && fullChroma {
                VTSessionSetProperty(s, key: kVTCompressionPropertyKey_Quality, value: 0.94 as CFNumber)
            }
            VTCompressionSessionPrepareToEncodeFrames(s)
            session = s
            hevc = isHEVC
            self.width = width
            self.height = height
            return true
        }
        return false
    }

    /// HEVC needs ~80% of H.264's bits for sharp UI text; full colour (4:4:4) uses the full budget.
    private func rate(_ isHEVC: Bool) -> Int {
        guard isHEVC else { return bitrate }
        return fullChroma ? bitrate : bitrate * 4 / 5
    }

    /// Full colour is encoded to a quality, which AverageBitRate doesn't hold back: a film filling
    /// a 4K window came to 3 Gbit/s. A second's worth is limited instead, with room for a keyframe.
    private func limitRate(_ s: VTCompressionSession, _ isHEVC: Bool) {
        guard isHEVC, fullChroma else { return }
        VTSessionSetProperty(s, key: kVTCompressionPropertyKey_DataRateLimits, value: [rate(true) / 8 * 5 / 4, 1] as CFArray)
    }

    func configure(bitrate: Int, fps: Int) {
        guard bitrate != self.bitrate || fps != self.fps else { return }
        self.bitrate = bitrate
        self.fps = fps
        if let s = session {
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_AverageBitRate, value: rate(hevc) as CFNumber)
            VTSessionSetProperty(s, key: kVTCompressionPropertyKey_ExpectedFrameRate, value: fps as CFNumber)
            limitRate(s, hevc)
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
    private var idleSeq: UInt64 = 0
    private var idleWork: DispatchWorkItem?
    private var forceKeyframe = false
    private var fps = 60
    private var boost = false
    private var screenHz = 60 // how often the screen captured refreshes
    /// Encoding 120 pictures a second of this many pixels took too long: 60 for those and larger.
    private var slowPixels = Int.max
    private var encodeMs = 0.0, encodeCount = 0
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

    private func nativeBackingScale(for frame: CGRect) -> Double {
        let did: CGDirectDisplayID? = captureDisplay ?? displayIDOfStream(windowID)
        if let did, let mode = CGDisplayCopyDisplayMode(did), mode.width > 0 {
            return min(2.0, max(1.0, Double(mode.pixelWidth) / Double(mode.width)))
        }
        // Single window: match the display holding most of the window so 1x monitors stay 1x and Retina stays 2x.
        var count: UInt32 = 0
        if CGGetActiveDisplayList(0, nil, &count) == .success, count > 0 {
            var ids = [CGDirectDisplayID](repeating: 0, count: Int(count))
            if CGGetActiveDisplayList(count, &ids, &count) == .success {
                var bestID: CGDirectDisplayID = 0
                var bestArea: CGFloat = -1
                for id in ids.prefix(Int(count)) {
                    let inter = CGDisplayBounds(id).intersection(frame)
                    let area = inter.isNull ? 0 : inter.width * inter.height
                    if area > bestArea { bestArea = area; bestID = id }
                }
                if bestID != 0, let mode = CGDisplayCopyDisplayMode(bestID), mode.width > 0 {
                    return min(2.0, max(1.0, Double(mode.pixelWidth) / Double(mode.width)))
                }
            }
        }
        return 2.0
    }

    /// How often the screen captured refreshes: more pictures than that don't exist, and an encoder
    /// told to expect them would spend too few bits on each.
    private func refreshRate(for frame: CGRect) -> Int {
        if captureDisplay != nil { return PhoneScreen.shared.hz }
        var id = displayIDOfStream(windowID) ?? 0
        if id == 0 {
            var ids = [CGDirectDisplayID](repeating: 0, count: 16)
            var count: UInt32 = 0
            guard CGGetActiveDisplayList(16, &ids, &count) == .success else { return 60 }
            var most: CGFloat = 0
            for d in ids.prefix(Int(count)) {
                let i = CGDisplayBounds(d).intersection(frame)
                if !i.isNull, i.width * i.height > most { most = i.width * i.height; id = d }
            }
        }
        guard id != 0, let mode = CGDisplayCopyDisplayMode(id), mode.refreshRate > 0 else { return 60 }
        return Int(mode.refreshRate.rounded())
    }

    /// The pictures a second to capture. Called under lock.
    private func effectiveFPS(pixels: Int, asked: Int) -> Int {
        let most = pixels < slowPixels && screenHz > 60 ? min(120, screenHz) : 60
        return min(most, max(10, asked))
    }

    func setBoost(_ on: Bool) {
        lock.lock()
        boost = on
        lock.unlock()
    }

    /// Notes how long a picture took: when the encoder can't do 120 a second, back to 60.
    private func noteEncode(ms: Double, pixels: Int, fps f: Int) {
        guard f > 60 else { encodeCount = 0; return }
        encodeMs = encodeCount == 0 ? ms : encodeMs * 0.95 + ms * 0.05
        encodeCount += 1
        guard encodeCount > 90, encodeMs > 7.8 else { return }
        encodeCount = 0
        lock.lock()
        slowPixels = min(slowPixels, pixels)
        lock.unlock()
        NSLog("SnowRemote: %.1f ms a picture is too slow for 120 a second, back to 60", encodeMs)
        refit()
    }

    private func buildConfig(frame: CGRect, fps: Int, maxW: Int, cursor: Bool) -> SCStreamConfiguration {
        let cfg = SCStreamConfiguration()
        let backing = nativeBackingScale(for: frame)
        let naturalW = max(240.0, Double(frame.width) * backing)
        let naturalH = max(180.0, Double(frame.height) * backing)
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
        if #available(macOS 14.0, *) {
            // Always sample from the 2x Retina backing store even when outW < naturalW.
            cfg.captureResolution = .best
        }
        screenHz = refreshRate(for: frame)
        cfg.minimumFrameInterval = CMTime(value: 1, timescale: CMTimeScale(effectiveFPS(pixels: outW * outH, asked: fps)))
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

    /// Encodes pb as the next H.264/HEVC picture (on encodeQueue). After rapid scrolling/motion
    /// stops for 180ms, scheduleIdleRefine re-encodes the static frame up to 4 delta passes so
    /// VideoToolbox spends delta budgets on high-frequency text edges until residual < 512 B.
    @discardableResult
    private func encodeH264(_ pb: CVPixelBuffer, fromIdle: Bool = false) -> Int? {
        if !fromIdle {
            idleWork?.cancel()
            idleWork = nil
            idleSeq &+= 1
        }
        lock.lock()
        let force = fromIdle ? false : forceKeyframe
        if !fromIdle { forceKeyframe = false }
        let pixels = CVPixelBufferGetWidth(pb) * CVPixelBufferGetHeight(pb)
        let q = Int(quality * 100), f = effectiveFPS(pixels: pixels, asked: fps), more = boost
        lock.unlock()
        encoder.configure(bitrate: H264Encoder.bitrate(width: CVPixelBufferGetWidth(pb), height: CVPixelBufferGetHeight(pb), quality: q, fps: f, boost: more), fps: f)
        lastPixelBuffer = pb
        let began = DispatchTime.now().uptimeNanoseconds
        guard let frame = encoder.encode(pb, forceKeyframe: force) else { return nil }
        if !fromIdle {
            noteEncode(ms: Double(DispatchTime.now().uptimeNanoseconds - began) / 1e6, pixels: pixels, fps: f)
        }
        lock.lock()
        if encoded.count >= 90 {
            // The host stopped taking pictures: start over from a keyframe once it does.
            encoded.removeAll()
            forceKeyframe = true
        }
        encoded.append(frame)
        let isStopped = stopped
        lock.unlock()
        if !fromIdle && !isStopped && !encoder.fullChroma {
            scheduleIdleRefine(seq: idleSeq, passesLeft: 4, delay: 0.18)
        }
        return frame.data.count
    }

    private func scheduleIdleRefine(seq: UInt64, passesLeft: Int, delay: Double) {
        guard passesLeft > 0 else { return }
        let item = DispatchWorkItem { [weak self] in
            guard let self, self.idleSeq == seq else { return }
            self.lock.lock()
            let canRefine = !self.stopped && self.encoded.count < 3
            self.lock.unlock()
            guard canRefine, let pb = self.lastPixelBuffer else { return }
            if let bytes = self.encodeH264(pb, fromIdle: true), bytes >= 512 {
                self.scheduleIdleRefine(seq: seq, passesLeft: passesLeft - 1, delay: 0.05)
            }
        }
        idleWork = item
        encodeQueue.asyncAfter(deadline: .now() + delay, execute: item)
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
        fps = min(120, max(10, maxFPS))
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
        for attempt in 0..<(displayID != nil ? 60 : 1) {
            if attempt > 0 { Thread.sleep(forTimeInterval: 0.05) }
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
            // when SnowRemote happens to be the frontmost app here.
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
        self.fps = min(120, max(10, maxFPS))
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

    func stop(restoreNow: Bool = false, grace: Double = 10) {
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
        if phone { PhoneScreen.shared.release(restoreNow: restoreNow, grace: grace) }
        encodeQueue.async { [weak self, encoder] in
            self?.idleWork?.cancel()
            self?.idleWork = nil
            self?.idleSeq &+= 1
            encoder.invalidate()
        }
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

/// 隐私屏保: a covering over the Mac's screens while a device watches its whole desktop, so people by
/// the Mac don't see what is done from the phone. The windows let clicks through, and display
/// streams leave them out of their picture (refreshCurtain); they go with this process.
/// A display's modes by their number, through SkyLight: CGDisplayCopyAllDisplayModes lists only
/// modes like the current one, so a Retina mode can't be found again from a plain one.
enum DisplayLink {
    private typealias CurrentFn = @convention(c) (UInt32, UnsafeMutablePointer<Int32>) -> Int32
    private typealias CountFn = @convention(c) (UInt32, UnsafeMutablePointer<Int32>) -> Int32
    private typealias DescFn = @convention(c) (UInt32, Int32, UnsafeMutableRawPointer, Int32) -> Int32
    private typealias ConfigureFn = @convention(c) (CGDisplayConfigRef?, UInt32, Int32) -> Int32

    private static let sky = dlopen("/System/Library/PrivateFrameworks/SkyLight.framework/SkyLight", RTLD_NOW)
    private static func fn<T>(_ name: String, _: T.Type) -> T? {
        guard let sky, let p = dlsym(sky, name) else { return nil }
        return unsafeBitCast(p, to: T.self)
    }

    static func currentMode(_ d: CGDirectDisplayID) -> Int32 {
        guard let get = fn("CGSGetCurrentDisplayMode", CurrentFn.self) else { return -1 }
        var m: Int32 = -1
        return get(d, &m) == 0 ? m : -1
    }

    /// Width, height and scale of mode number i.
    private static func describe(_ d: CGDirectDisplayID, _ i: Int32) -> (UInt32, UInt32, Float)? {
        guard let desc = fn("CGSGetDisplayModeDescriptionOfLength", DescFn.self) else { return nil }
        let buf = UnsafeMutableRawPointer.allocate(byteCount: 212, alignment: 8)
        defer { buf.deallocate() }
        memset(buf, 0, 212)
        guard desc(d, i, buf, 212) == 0 else { return nil }
        return (buf.load(fromByteOffset: 8, as: UInt32.self), buf.load(fromByteOffset: 12, as: UInt32.self),
                buf.load(fromByteOffset: 0xD0, as: Float.self))
    }

    private static func set(_ d: CGDirectDisplayID, _ i: Int32) -> Bool {
        guard let configure = fn("CGSConfigureDisplayMode", ConfigureFn.self) else { return false }
        var cfg: CGDisplayConfigRef?
        guard CGBeginDisplayConfiguration(&cfg) == .success else { return false }
        guard configure(cfg, d, i) == 0 else {
            CGCancelDisplayConfiguration(cfg)
            return false
        }
        return CGCompleteDisplayConfiguration(cfg, .forSession) == .success
    }

    /// Switches d to a plain mode of the same size and back to mode, then checks it is back. It takes
    /// seconds: once hurry says so it only puts the mode back.
    static func renegotiate(_ d: CGDirectDisplayID, mode: Int32, hurry: () -> Bool) {
        func pause(_ seconds: Double) {
            let end = Date().addingTimeInterval(seconds)
            while Date() < end && !hurry() { Thread.sleep(forTimeInterval: 0.02) }
        }
        guard let want = describe(d, mode),
              let count = fn("CGSGetNumberOfDisplayModes", CountFn.self) else { return }
        var n: Int32 = 0
        _ = count(d, &n)
        var other: Int32 = -1
        for i in 0..<n where i != mode {
            if let m = describe(d, i), m.0 == want.0, m.1 == want.1, m.2 != want.2 {
                other = i
                break
            }
        }
        guard other >= 0, !hurry(), set(d, other) else { return }
        pause(1.5)
        for _ in 0..<3 {
            if set(d, mode) {
                pause(1)
                if currentMode(d) == mode { return }
            }
            Thread.sleep(forTimeInterval: 0.5)
        }
        NSLog("SnowRemote: display %u did not go back to mode %d", d, mode)
    }
}

/// Marks the keys a remote device types, so that the curtain's Esc is the one pressed at this Mac.
let remoteKeyMark: Int64 = 0x4152_4b59 // "ARKY"

final class PrivacyCurtain: @unchecked Sendable {
    static let shared = PrivacyCurtain()

    private var windows: [NSWindow] = []
    private var wanted = false
    /// Esc at this Mac took the curtain away: it stays away until the stream that wanted it ends.
    private var dismissed = false
    private var keyMonitors: [Any] = []
    var wantedNow: Bool { wanted }
    var dismissedNow: Bool { dismissed }
    func dismissNow() {
        dismissed = true
        rebuild()
    }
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
        if !on { dismissed = false }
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

    /// What the curtain shows; read and set on the main thread.
    private var look = CurtainLook()

    func setLook(_ l: CurtainLook) {
        DispatchQueue.main.async {
            guard l != self.look else { return }
            self.look = l
            if !self.windows.isEmpty { self.rebuild() }
        }
    }

    private func rebuild() {
        for w in windows {
            w.orderOut(nil)
            w.close()
        }
        windows = []
        watchEsc(wanted && !dismissed)
        if wanted && !dismissed {
            for screen in NSScreen.screens {
                let w = NSWindow(contentRect: screen.frame, styleMask: .borderless, backing: .buffered, defer: false)
                w.isReleasedWhenClosed = false
                w.level = .screenSaver
                w.isOpaque = true
                w.hasShadow = false
                w.ignoresMouseEvents = true
                w.sharingType = .none
                w.collectionBehavior = [.canJoinAllSpaces, .stationary, .ignoresCycle, .fullScreenAuxiliary]
                w.backgroundColor = look.background
                w.contentView = CurtainView(frame: NSRect(origin: .zero, size: screen.frame.size), look: look)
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

    /// Esc pressed at this Mac (not typed from the phone) takes the curtain away: whoever is at the
    /// computer can always get their screen back.
    private func watchEsc(_ on: Bool) {
        escHotKey(on)
        if !on {
            for m in keyMonitors { NSEvent.removeMonitor(m) }
            keyMonitors = []
            return
        }
        guard keyMonitors.isEmpty else { return }
        let handle: (NSEvent) -> Void = { [weak self] e in
            guard e.keyCode == 53, // Esc
                  e.cgEvent?.getIntegerValueField(.eventSourceUserData) != remoteKeyMark else { return }
            DispatchQueue.main.async {
                guard let self, self.wanted, !self.dismissed else { return }
                self.dismissed = true
                self.rebuild()
            }
        }
        if !AXIsProcessTrusted() {
            NSLog("SnowRemote: privacy curtain: not trusted for Accessibility, Esc comes through the hot key alone")
        }
        if let g = NSEvent.addGlobalMonitorForEvents(matching: .keyDown, handler: handle) { keyMonitors.append(g) }
        if let l = NSEvent.addLocalMonitorForEvents(matching: .keyDown, handler: { e in handle(e); return e }) {
            keyMonitors.append(l)
        }
    }
}

extension PrivacyCurtain {
    /// Esc as a system hot key while the curtain is up: it needs no Accessibility or Input
    /// Monitoring permission, so the person at the Mac can always take the curtain away, even when
    /// the key monitors above get nothing (a rebuilt app whose old grant no longer matches).
    fileprivate func escHotKey(_ on: Bool) {
        curtainHotKey.lock.lock()
        defer { curtainHotKey.lock.unlock() }
        curtainHotKey.wanted = on
        curtainHotKey.sync()
    }

    /// Esc pressed at this Mac, through the hot key.
    fileprivate func escPressedHere() {
        DispatchQueue.main.async {
            guard self.wantedNow, !self.dismissedNow else { return }
            self.dismissNow()
        }
    }
}

/// The curtain's Esc hot key. A remote Esc is posted with it let go for a moment, or the hot key
/// would swallow the key the phone meant for an app.
final class CurtainHotKey: @unchecked Sendable {
    let lock = NSLock()
    var wanted = false
    var pausedUntil = Date.distantPast
    private var ref: EventHotKeyRef?
    private var handlerInstalled = false

    /// Registers or unregisters as wanted and not paused. Called with lock held.
    func sync() {
        let on = wanted && Date() >= pausedUntil
        if on, ref == nil {
            if !handlerInstalled {
                var spec = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
                InstallEventHandler(GetApplicationEventTarget(), { _, _, _ in
                    PrivacyCurtain.shared.escPressedHere()
                    return noErr
                }, 1, &spec, nil, nil)
                handlerInstalled = true
            }
            var r: EventHotKeyRef?
            let id = EventHotKeyID(signature: OSType(0x4152_4553), id: 1) // "ARES"
            if RegisterEventHotKey(UInt32(kVK_Escape), 0, id, GetApplicationEventTarget(), 0, &r) == noErr {
                ref = r
            } else {
                NSLog("SnowRemote: privacy curtain: Esc hot key not registered")
            }
        } else if !on, let r = ref {
            UnregisterEventHotKey(r)
            ref = nil
        }
    }

    /// Lets go of the hot key around a remote Esc.
    func passRemoteEsc(_ post: () -> Void) {
        let run = {
            self.lock.lock()
            self.pausedUntil = Date().addingTimeInterval(0.25)
            self.sync()
            self.lock.unlock()
        }
        if Thread.isMainThread { run() } else { DispatchQueue.main.sync(execute: run) }
        post()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) {
            self.lock.lock()
            self.sync()
            self.lock.unlock()
        }
    }
}

let curtainHotKey = CurtainHotKey()

/// What a whole display's picture shows: everything including SnowRemote's own main window,
/// excluding only the privacy curtain windows (which also set sharingType = .none so they are
/// never captured even before ScreenCaptureKit refreshes its window list).
func displayFilter(_ d: SCDisplay, selfApp: SCRunningApplication?, curtain: [SCWindow]) -> SCContentFilter {
    _ = selfApp
    return SCContentFilter(display: d, excludingWindows: curtain)
}

/// How the privacy curtain looks, as set in 设置 (platform.CurtainLook).
struct CurtainLook: Equatable {
    enum Style: String { case updating = "", black, picture }
    var style = Style.updating
    var text = ""
    var picture = ""
    var pictureDate: Date? // another picture may take the same file name

    var background: NSColor { style == .updating ? CurtainView.blue : .black }
}

/// What the privacy curtain shows: a blue "updating" screen, which asks nobody anything and
/// explains why the computer can't be used for now, or the black or picture chosen in 设置, with
/// words of the user's own. SnowRemote's mark is at the bottom of each, so that someone new to it
/// knows where the screen comes from.
final class CurtainView: NSView {
    static let blue = NSColor(srgbRed: 0, green: 0.47, blue: 0.84, alpha: 1)
    private let title = NSTextField(wrappingLabelWithString: "")
    private var timer: Timer?
    private static var percent = 0 // the same number on every screen, kept between curtains

    init(frame: NSRect, look: CurtainLook) {
        super.init(frame: frame)
        wantsLayer = true
        layer?.backgroundColor = look.background.cgColor
        if look.style == .picture { addPicture(look.picture) }
        addBrand()
        addLabel(title, size: 26)
        if look.style == .updating {
            addUpdating()
        } else {
            title.stringValue = look.text
            title.centerYAnchor.constraint(equalTo: centerYAnchor).isActive = true
        }
        if look.style == .picture {
            // With the picture dimmed (addPicture), words stay readable on a light one.
            for v in subviews.dropFirst() {
                let s = NSShadow()
                s.shadowColor = NSColor.black.withAlphaComponent(0.6)
                s.shadowBlurRadius = 8
                v.wantsLayer = true
                v.shadow = s
            }
        }
    }

    required init?(coder: NSCoder) { fatalError() }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        if newWindow == nil { timer?.invalidate() }
    }

    /// The picture fills the screen, its edges cut off where the shapes differ.
    private func addPicture(_ path: String) {
        let v = NSView(frame: bounds)
        v.autoresizingMask = [.width, .height]
        v.wantsLayer = true
        v.layer?.contentsGravity = .resizeAspectFill
        v.layer?.masksToBounds = true
        // Turned upright as the camera held it, and no larger than a big screen needs.
        let opts: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: 6016,
        ]
        if let src = CGImageSourceCreateWithURL(URL(fileURLWithPath: path) as CFURL, nil) {
            v.layer?.contents = CGImageSourceCreateThumbnailAtIndex(src, 0, opts as CFDictionary)
        }
        let dim = CALayer() // white words need it on a light picture
        dim.frame = v.bounds
        dim.autoresizingMask = [.layerWidthSizable, .layerHeightSizable]
        dim.backgroundColor = NSColor.black.withAlphaComponent(0.35).cgColor
        v.layer?.addSublayer(dim)
        addSubview(v)
    }

    private func addLabel(_ l: NSTextField, size: CGFloat) {
        l.textColor = .white
        l.alignment = .center
        l.font = .systemFont(ofSize: size, weight: .light)
        l.isSelectable = false
        l.translatesAutoresizingMaskIntoConstraints = false
        addSubview(l)
        NSLayoutConstraint.activate([
            l.centerXAnchor.constraint(equalTo: centerXAnchor),
            l.widthAnchor.constraint(lessThanOrEqualTo: widthAnchor, constant: -48),
        ])
    }

    private func addBrand() {
        let mark = AppMark()
        let name = NSTextField(labelWithString: "SnowRemote")
        name.textColor = .white
        name.font = .systemFont(ofSize: 20, weight: .medium)
        let brand = NSStackView(views: [mark, name])
        brand.spacing = 12
        brand.translatesAutoresizingMaskIntoConstraints = false
        addSubview(brand)
        NSLayoutConstraint.activate([
            mark.widthAnchor.constraint(equalToConstant: 36),
            mark.heightAnchor.constraint(equalToConstant: 36),
            brand.centerXAnchor.constraint(equalTo: centerXAnchor),
            brand.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -48),
        ])
    }

    private func addUpdating() {
        let spinner = DotsSpinner()
        spinner.translatesAutoresizingMaskIntoConstraints = false
        addSubview(spinner)
        let detail = NSTextField(wrappingLabelWithString: "请不要关闭计算机，这可能需要一些时间。")
        addLabel(detail, size: 20)
        NSLayoutConstraint.activate([
            spinner.centerXAnchor.constraint(equalTo: centerXAnchor),
            spinner.bottomAnchor.constraint(equalTo: centerYAnchor, constant: -30),
            spinner.widthAnchor.constraint(equalToConstant: 64),
            spinner.heightAnchor.constraint(equalToConstant: 64),
            title.topAnchor.constraint(equalTo: centerYAnchor, constant: 10),
            detail.topAnchor.constraint(equalTo: title.bottomAnchor, constant: 12),
        ])
        showPercent()
        // Creeps up and stops short of the end, as such screens do.
        timer = Timer.scheduledTimer(withTimeInterval: 20, repeats: true) { [weak self] _ in
            guard let self else { return }
            if Self.percent < 99 && Int.random(in: 0..<3) > 0 { Self.percent += 1 }
            self.showPercent()
        }
    }

    private func showPercent() {
        title.stringValue = "正在进行更新 \(Self.percent)%"
    }
}

/// SnowRemote's icon (assets/icon.png), drawn: a screen with a phone in front of its corner.
final class AppMark: NSView {
    override var isFlipped: Bool { true }

    override func draw(_ dirtyRect: NSRect) {
        // The icon's own 1024-point square, y down.
        let k = min(bounds.width, bounds.height) / 1024
        func shape(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat, _ r: CGFloat) -> NSBezierPath {
            NSBezierPath(roundedRect: NSRect(x: x * k, y: y * k, width: w * k, height: h * k),
                         xRadius: r * k, yRadius: r * k)
        }
        let screen = shape(295, 214, 526, 370, 67)
        let phone = shape(198, 427, 231, 381, 58)
        NSColor(srgbRed: 0.06, green: 0.07, blue: 0.08, alpha: 1).setFill()
        shape(0, 0, 1024, 1024, 230).fill()
        NSColor(srgbRed: 0.96, green: 0.96, blue: 0.95, alpha: 1).setFill()
        screen.fill()
        NSColor(srgbRed: 0.24, green: 0.42, blue: 1, alpha: 1).setFill()
        phone.fill()
        NSGraphicsContext.saveGraphicsState()
        screen.addClip()
        NSColor(srgbRed: 0.66, green: 0.75, blue: 1, alpha: 1).setFill()
        phone.fill()
        NSGraphicsContext.restoreGraphicsState()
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

@_cdecl("ar_set_privacy_look")
public func ar_set_privacy_look(_ style: UnsafePointer<CChar>?, _ text: UnsafePointer<CChar>?,
                                _ picture: UnsafePointer<CChar>?) {
    func str(_ p: UnsafePointer<CChar>?) -> String { p.map { String(cString: $0) } ?? "" }
    var look = CurtainLook()
    look.style = CurtainLook.Style(rawValue: str(style)) ?? .updating
    look.text = str(text)
    look.picture = str(picture)
    look.pictureDate = (try? FileManager.default.attributesOfItem(atPath: look.picture))?[.modificationDate] as? Date
    PrivacyCurtain.shared.setLook(look)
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
/// screens changed. Explicit stops restore immediately. A lost stream gets up to ten seconds
/// to reconnect, unless somebody uses the Mac itself (watchIdle).
///
/// It has the phone's shape whatever app is in front. A window that won't go that narrow hangs over
/// its right side, and scrolling sideways slides it (slide).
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
    private let hzLock = NSLock()
    private var _hz = 60, _wantHz = 60
    private var no120 = false                 // this Mac didn't take a 120 Hz screen: don't ask again
    /// How often it refreshes now, and should from the next change of its shape.
    private(set) var hz: Int {
        get { hzLock.lock(); defer { hzLock.unlock() }; return _hz }
        set { hzLock.lock(); _hz = newValue; hzLock.unlock() }
    }
    var wantHz: Int {
        get { hzLock.lock(); defer { hzLock.unlock() }; return _wantHz }
        set { hzLock.lock(); _wantHz = newValue; hzLock.unlock() }
    }
    private var users = 0
    private var generation = 0                // bumped by every acquire, to call off a pending release
    private var savedFrames: [UInt32: CGRect] = [:] // the display's windows before: macOS doesn't put back all of them
    private var fillToken = 0 // the screen's shape last taken: calls off filling an earlier one
    private var savedMode: Int32 = -1 // the display's own mode before, to bring its picture back sharp
    private var screenParamObserver: NSObjectProtocol?
    private var lastDockHeight: CGFloat?

    /// What a display given back still needs, done a little later and off the lock, so that a stream
    /// started again meanwhile doesn't wait seconds for it: it takes these over instead.
    private struct Settling {
        let token: Int
        var frames: [UInt32: CGRect]
        let mode: Int32
        var sharp = false // the monitor's part is done; the windows wait for the Mac to be unlocked
    }
    private var settling: [CGDirectDisplayID: Settling] = [:]
    private var settleToken = 0
    private var quitting = false // see settleNow: no new screen is made any more
    private let settleQueue = DispatchQueue(label: "anyremote.phone-screen.settle")
    private let modeLock = NSLock() // held while a display's mode is switched away and back; taken after lock, never before
    private let calledOffLock = NSLock()
    private var calledOff = Set<Int>() // tokens of settling that a new stream took over

    /// Pixels the screen can have on either side, so both of a phone's shapes fit, upright and turned,
    /// and 1920 points at two pixels each (platform.exactScreenMax).
    private static let maxPixels = 3840

    /// The phone-shaped screen for the display physical, w × h points, made if need be; its ID, or
    /// nil when it can't be had (the stream then shows the display as it is).
    func acquire(physical: CGDirectDisplayID, w: Int, h: Int) -> CGDirectDisplayID? {
        lock.lock()
        defer { lock.unlock() }
        if quitting { return nil }
        generation += 1
        if display != nil {
            if physicalID == physical {
                users += 1
                Self.wakeDisplay() // kept for a while, it may have gone to sleep
                let same = size == (w, h)
                if !same && !reshapeLocked(w: w, h: h) {
                    users -= 1
                    if users == 0 { teardownLocked() } // the next try makes it anew
                    arranged(token: nil)
                    return nil
                }
                fillSoonLocked(moved: !same) // come back to as it was left: nothing moves
                keepMirrored()
                return virtualID
            }
            // Another display has it. Switching from that one, its stream is just about to end.
            for _ in 0..<50 where users > 0 {
                lock.unlock()
                Thread.sleep(forTimeInterval: 0.02)
                lock.lock()
            }
            guard users == 0 else {
                setLastError("the phone screen shows another display")
                return nil
            }
            teardownLocked()
        }
        let began = Date()
        if !makeLocked(physical: physical, w: w, h: h) {
            teardownLocked()
            // Once more, unless that already took long: the Mac may have been busy with its screens.
            guard Date().timeIntervalSince(began) < 7 else { return nil }
            guard makeLocked(physical: physical, w: w, h: h) else {
                teardownLocked()
                return nil
            }
        }
        users = 1
        fillSoonLocked()
        keepMirrored()
        return virtualID
    }

    /// Gives the screen its new shape (the phone turned).
    func reshape(w: Int, h: Int) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        guard display != nil else { return false }
        if size == (w, h) { return true }
        guard reshapeLocked(w: w, h: h) else { return false }
        fillSoonLocked()
        return true
    }

    /// Only the last viewer can release the shared display.
    func release(restoreNow: Bool = false, grace: Double = 10) {
        lock.lock()
        users = max(0, users - 1)
        let gen = generation
        let idle = users == 0
        lock.unlock()
        if idle { watchIdle(gen, since: ProcessInfo.processInfo.systemUptime, restoreNow: restoreNow, grace: grace) }
    }

    /// Looks, while no stream uses the screen, whether it is time to let it go (phoneScreenGoes).
    /// Uptime, which stands still while the Mac sleeps, rather than the time of day.
    private func watchIdle(_ gen: Int, since: Double, restoreNow: Bool, grace: Double, retry: Bool = false) {
        queue.asyncAfter(deadline: .now() + (restoreNow && !retry ? 0 : 0.5)) { [self] in
            lock.lock()
            defer { lock.unlock() }
            guard users == 0, generation == gen, display != nil else { return }
            sessionsLock.lock()
            let window = sessions.values.contains { $0.captureDisplay == nil }
            sessionsLock.unlock()
            let now = ProcessInfo.processInfo.systemUptime
            let asleep = CGDisplayIsAsleep(CGMainDisplayID()) != 0
            if phoneScreenGoes(idle: now - since, usedAgo: LocalUse.secondsAgo(), window: window, asleep: asleep, restoreNow: restoreNow, grace: grace) {
                teardownLocked()
            } else {
                watchIdle(gen, since: since, restoreNow: restoreNow, grace: grace, retry: true)
            }
        }
    }

    /// The display physical is about to be streamed as it is: a screen left over from a stream
    /// that just ended goes now, so the display isn't mirrored into it any more.
    func dropIdle(for physical: CGDirectDisplayID) {
        lock.lock()
        defer { lock.unlock() }
        if display != nil && users == 0 && (physicalID == physical || virtualID == physical) { teardownLocked() }
    }

    func isVirtual(_ id: CGDirectDisplayID) -> Bool { shownNow?.virtual == id }

    /// The display being shown as a phone's screen, as it was before: macOS lists it as a mirror
    /// of the phone's screen meanwhile, without a name or a place.
    struct Shown {
        let virtual, physical: CGDirectDisplayID
        let name: String?
        let bounds: CGRect
        let main: Bool
    }

    // MARK: Arranging

    /// Until when windows and the screen may still move about, so that a tap could land on the wrong
    /// thing. A time rather than a flag: whatever goes wrong, taps get through again.
    private let arrangeLock = NSLock() // of its own: lock is held for seconds while a screen is made
    private var arrangeUntil = Date.distantPast
    private var tried: [UInt32: CGRect] = [:] // where each window was last sent, on settleQueue
    private var arrangeToken = 0 // the shape being filled; an earlier one's fill doesn't end it

    var arranging: Bool {
        arrangeLock.lock()
        defer { arrangeLock.unlock() }
        return Date() < arrangeUntil
    }

    private func arrange(token: Int? = nil, atMost seconds: Double) {
        arrangeLock.lock()
        defer { arrangeLock.unlock() }
        if let token { arrangeToken = token }
        arrangeUntil = Date().addingTimeInterval(seconds)
    }

    /// The windows are where they go, or (nil) the screen is gone.
    private func arranged(token: Int?) {
        arrangeLock.lock()
        defer { arrangeLock.unlock() }
        if token == nil || token == arrangeToken { arrangeUntil = .distantPast }
    }

    private let shownLock = NSLock() // of its own: lock is held for seconds while a screen is made
    private var shown: Shown?
    var shownNow: Shown? {
        get { shownLock.lock(); defer { shownLock.unlock() }; return shown }
        set { shownLock.lock(); defer { shownLock.unlock() }; shown = newValue }
    }

    // MARK: Making and unmaking

    // Each in an autorelease pool of its own: the threads that come here (Go's) have none that
    // drains, and a reference left in one kept a screen alive for good after it was let go.
    private func makeLocked(physical: CGDirectDisplayID, w: Int, h: Int) -> Bool {
        autoreleasepool { makePooled(physical: physical, w: w, h: h) }
    }

    private func reshapeLocked(w: Int, h: Int, mirrorPhysical: CGDirectDisplayID = 0, mirrored: UnsafeMutablePointer<Bool>? = nil) -> Bool {
        arrange(atMost: 8)
        forgetSlid()
        return autoreleasepool { reshapePooled(w: w, h: h, mirrorPhysical: mirrorPhysical, mirrored: mirrored) }
    }

    private func teardownLocked() {
        autoreleasepool { teardownPooled() }
    }

    private static let vendor: UInt32 = 0xA7E0

    fileprivate static func onlineDisplays() -> [CGDirectDisplayID] {
        var ids = [CGDirectDisplayID](repeating: 0, count: 32)
        var n: UInt32 = 0
        guard CGGetOnlineDisplayList(UInt32(ids.count), &ids, &n) == .success else { return [] }
        return Array(ids.prefix(Int(n)))
    }

    /// Lights the Mac's screen. While it sleeps macOS puts off changes to its screens: windows aren't
    /// moved, and a virtual screen stays after it is let go.
    private static func wakeDisplay() {
        guard CGDisplayIsAsleep(CGMainDisplayID()) != 0 else { return }
        var id: IOPMAssertionID = 0
        _ = IOPMAssertionDeclareUserActivity("SnowRemote phone screen" as CFString, kIOPMUserActiveLocal, &id)
        for _ in 0..<100 where CGDisplayIsAsleep(CGMainDisplayID()) != 0 { Thread.sleep(forTimeInterval: 0.02) }
        Thread.sleep(forTimeInterval: 0.3) // a Mac without a monitor makes its stand-in anew
    }

    /// A serial number no phone screen there is now has (another SnowRemote's, or one still going
    /// away): macOS doesn't bring up a second screen with the same one.
    private static func freeSerial() -> UInt32 {
        let taken = Set(onlineDisplays().filter { CGDisplayVendorNumber($0) == vendor }.map { CGDisplaySerialNumber($0) })
        return (1...32).first { !taken.contains($0) } ?? 1
    }

    private func makePooled(physical: CGDirectDisplayID, w: Int, h: Int) -> Bool {
        arrange(atMost: 10)
        Self.wakeDisplay()
        // What was left to do for the display is taken over, and its mode is its own again.
        let before = settling.removeValue(forKey: physical)
        if let before {
            calledOffLock.lock()
            calledOff.insert(before.token)
            calledOffLock.unlock()
            modeLock.lock()
            modeLock.unlock()
        }
        // Taken before there is another screen: a Mac without a monitor drops the stand-in it had then.
        let bounds = CGDisplayBounds(physical), main = CGMainDisplayID() == physical
        let name = displayNames()[physical], frames = Self.windowFrames(on: bounds)
        let mode = DisplayLink.currentMode(physical)
        guard let descClass = NSClassFromString("CGVirtualDisplayDescriptor") as? NSObject.Type,
              let displayClass = NSClassFromString("CGVirtualDisplay") else {
            setLastError("CGVirtualDisplay not available")
            return false
        }
        let desc = descClass.init()
        desc.setValue(queue, forKey: "queue")
        desc.setValue("SnowRemote 手机屏", forKey: "name")
        desc.setValue(NSNumber(value: UInt32(Self.maxPixels)), forKey: "maxPixelsWide")
        desc.setValue(NSNumber(value: UInt32(Self.maxPixels)), forKey: "maxPixelsHigh")
        // About a phone's density, 460 pixels an inch: what the Mac takes the screen's size for.
        let mm = Double(Self.maxPixels) / 460.0 * 25.4
        desc.setValue(NSValue(size: NSSize(width: mm, height: mm)), forKey: "sizeInMillimeters")
        desc.setValue(NSNumber(value: Self.vendor), forKey: "vendorID")
        desc.setValue(NSNumber(value: UInt32(0x0001)), forKey: "productID")
        desc.setValue(NSNumber(value: Self.freeSerial()), forKey: "serialNum")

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
        shownNow = Shown(virtual: id, physical: physical, name: name, bounds: bounds, main: main)
        savedFrames = before.flatMap { $0.frames.isEmpty ? nil : $0.frames } ?? frames
        savedMode = before?.mode ?? mode
        settleQueue.async { [self] in
            tried = [:]
            lastDockHeight = nil
        }
        forgetSlid()
        startObservingScreenParams(for: id)
        watchNewcomers(id)
        var mirrored = false
        guard reshapeLocked(w: w, h: h, mirrorPhysical: physical, mirrored: &mirrored) else { return false }
        if mirrored { return true }

        return mirrorLocked()
    }

    /// Makes the display show what the phone-shaped screen shows.
    private func mirrorLocked() -> Bool {
        // Committed for the session so WindowServer's post-hotplug settling doesn't revert an
        // app-only overlay; teardownPooled unmirrors with .forSession, and if this process dies
        // WindowServer destroys the virtual display which unmirrors physicalID automatically.
        // A Mac without a monitor: its stand-in for one went as the phone's screen came, which is now
        // the only screen, with every window on it. Nothing to mirror.
        if !Self.onlineDisplays().contains(physicalID) { return waitForBounds(w: size.0, h: size.1) }
        var cfg: CGDisplayConfigRef?
        guard CGBeginDisplayConfiguration(&cfg) == .success else {
            setLastError("could not begin mirroring display \(physicalID)")
            return false
        }
        if CGConfigureDisplayMirrorOfDisplay(cfg, physicalID, virtualID) != .success {
            CGCancelDisplayConfiguration(cfg)
            setLastError("could not mirror display \(physicalID)")
            return false
        }
        guard CGCompleteDisplayConfiguration(cfg, .forSession) == .success else {
            setLastError("could not mirror display \(physicalID)")
            return false
        }
        return waitForBounds(w: size.0, h: size.1)
    }

    /// The display was once seen to stop mirroring a second or so after it began, which leaves the
    /// phone an empty screen beside it: looks after it, and mirrors again.
    private func keepMirrored() {
        let id = virtualID
        for delay in [0.3, 0.7, 1.5, 3.0] {
            settleQueue.asyncAfter(deadline: .now() + delay) { [self] in
                let online = Self.onlineDisplays()
                lock.lock()
                let needRepair = display != nil && online.contains(physicalID) && virtualID == id && users > 0 && CGDisplayMirrorsDisplay(physicalID) != id
                var repaired = false
                if needRepair {
                    NSLog("SnowRemote: display %u stopped showing the phone's screen, once more", physicalID)
                    repaired = mirrorLocked()
                    if repaired { fillSoonLocked() }
                }
                lock.unlock()
                if repaired {
                    sessionsLock.lock()
                    let active = sessions.values.filter { $0.captureDisplay == id }
                    sessionsLock.unlock()
                    for s in active { s.requestKeyframe() }
                }
            }
        }
    }

    private enum HelperResult {
        case done     // mode switched (and mirrored when mirrorPhysical != 0)
        case modeOnly // mode switched, caller must mirror separately
        case failed
    }

    /// Offers the modes of a w × h point screen and switches to the Retina one (optionally
    /// mirroring mirrorPhysical onto it in the same atomic display configuration transaction).
    private func reshapePooled(w: Int, h: Int, mirrorPhysical: CGDirectDisplayID = 0, mirrored: UnsafeMutablePointer<Bool>? = nil) -> Bool {
        let physHz = mirrorPhysical != 0 ? (CGDisplayCopyDisplayMode(mirrorPhysical)?.refreshRate ?? 0) : 0
        let can120 = physHz <= 0 || physHz > 66
        if wantHz > 60, !no120, can120 {
            if reshapeOnce(w: w, h: h, hz: wantHz, mirrorPhysical: mirrorPhysical, mirrored: mirrored) { return true }
            no120 = true
        }
        return reshapeOnce(w: w, h: h, hz: 60, mirrorPhysical: mirrorPhysical, mirrored: mirrored)
    }

    private func reshapeOnce(w: Int, h: Int, hz: Int, mirrorPhysical: CGDirectDisplayID, mirrored: UnsafeMutablePointer<Bool>?) -> Bool {
        let modes = [Self.mode(w * 2, h * 2, hz), Self.mode(w, h, hz)].compactMap { $0 }
        guard let vd = display, modes.count == 2,
              let settingsClass = NSClassFromString("CGVirtualDisplaySettings") as? NSObject.Type else {
            setLastError("phone screen: no modes to offer")
            return false
        }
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
        let res = switchToRetina(w: w, h: h, mirrorPhysical: mirrorPhysical)
        guard res != .failed else { return false }
        mirrored?.pointee = (mirrorPhysical != 0 && res == .done)
        size = (w, h)
        self.hz = hz
        return waitForBounds(w: w, h: h)
    }

    /// A CGVirtualDisplayMode of w × h at hz.
    private static func mode(_ w: Int, _ h: Int, _ hz: Int) -> NSObject? {
        guard let cls = NSClassFromString("CGVirtualDisplayMode") else { return nil }
        typealias InitFn = @convention(c) (UnsafeMutableRawPointer, Selector, UInt, UInt, Double) -> UnsafeMutableRawPointer?
        let sel = NSSelectorFromString("initWithWidth:height:refreshRate:")
        guard let allocated = (cls as AnyObject).perform(NSSelectorFromString("alloc")),
              let imp = class_getMethodImplementation(cls, sel),
              let made = unsafeBitCast(imp, to: InitFn.self)(allocated.toOpaque(), sel, UInt(w), UInt(h), Double(hz)) else { return nil }
        return Unmanaged<NSObject>.fromOpaque(made).takeRetainedValue()
    }

    /// Has a copy of the app switch the screen to w points at two pixels each (and optionally
    /// mirror mirrorPhysical onto it in the same transaction).
    private func switchToRetina(w: Int, h: Int, mirrorPhysical: CGDirectDisplayID = 0) -> HelperResult {
        guard let exe = Bundle.main.executablePath ?? CommandLine.arguments.first else { return .failed }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: exe)
        p.arguments = [displayModeHelperFlag, "\(virtualID)", "\(w)", "\(w * 2)", "\(mirrorPhysical)", "\(h)"]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        do { try p.run() } catch {
            setLastError("display mode helper: \(error.localizedDescription)")
            return .failed
        }
        let done = DispatchSemaphore(value: 0)
        p.terminationHandler = { _ in done.signal() }
        if p.isRunning && done.wait(timeout: .now() + 8) == .timedOut {
            p.terminate()
            setLastError("display mode helper timed out")
            return .failed
        }
        if p.terminationStatus == 0 { return .done }
        if p.terminationStatus == 3 { return .modeOnly }
        setLastError("display mode helper failed (\(p.terminationStatus))")
        return .failed
    }

    /// Waits for the screen to take its new size, which a moment after the switch is what the
    /// stream will capture.
    private func waitForBounds(w: Int, h: Int) -> Bool {
        for _ in 0..<300 { // usually well under a second, up to 6s on a busy Mac
            let b = CGDisplayBounds(virtualID)
            if Int(b.width) == w && Int(b.height) == h { return true }
            Thread.sleep(forTimeInterval: 0.02)
        }
        setLastError("phone screen did not take \(w)×\(h)")
        return false
    }

    private func teardownPooled() {
        arranged(token: nil)
        guard display != nil else { return }
        if physicalID != 0 {
            var cfg: CGDisplayConfigRef?
            if CGBeginDisplayConfiguration(&cfg) == .success {
                if CGConfigureDisplayMirrorOfDisplay(cfg, physicalID, kCGNullDirectDisplay) == .success {
                    CGCompleteDisplayConfiguration(cfg, .forSession)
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
        // And for the screen to be gone, before another is made.
        let gone = virtualID
        for _ in 0..<20 where Self.onlineDisplays().contains(gone) { Thread.sleep(forTimeInterval: 0.05) }
        if physicalID != 0 {
            settleToken += 1
            settling[physicalID] = Settling(token: settleToken, frames: savedFrames, mode: savedMode)
            settle(physicalID, token: settleToken)
        }
        savedMode = -1
        savedFrames = [:]
        virtualID = 0
        physicalID = 0
        shownNow = nil
        size = (0, 0)
        users = 0
        stopObservingScreenParams()
    }

    private func startObservingScreenParams(for id: CGDirectDisplayID) {
        stopObservingScreenParams()
        let observer = NotificationCenter.default.addObserver(
            forName: NSApplication.didChangeScreenParametersNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            guard let self else { return }
            self.lock.lock()
            let active = self.display != nil && self.virtualID == id
            let token = self.fillToken
            self.lock.unlock()
            guard active else { return }
            let size = CGDisplayBounds(id).size
            guard let screen = NSScreen.screens.first(where: {
                ($0.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber)?.uint32Value == id
            }) ?? NSScreen.screens.first(where: { $0.frame.size == size }) else { return }
            let dock = screen.visibleFrame.minY - screen.frame.minY
            self.settleQueue.async { [self] in
                if let prev = self.lastDockHeight, abs(dock - prev) <= 1 { return }
                self.lastDockHeight = dock
                self.fill(token: token, gapOnly: true)
            }
        }
        screenParamObserver = observer
    }

    private func stopObservingScreenParams() {
        if let observer = screenParamObserver {
            NotificationCenter.default.removeObserver(observer)
            screenParamObserver = nil
        }
        settleQueue.async { [self] in lastDockHeight = nil }
    }

    /// Before the process ends: gives the display back and does at once what is otherwise done a
    /// little later (settle), which would be lost with the process and could leave the monitor
    /// blurry. Takes no time when nothing is left to do, else some seconds, never more than 15.
    func settleNow() {
        let done = DispatchSemaphore(value: 0)
        // Off the caller's thread, usually the main one: lock can be held for seconds.
        DispatchQueue.global(qos: .userInitiated).async { [self] in
            lock.lock()
            quitting = true
            teardownLocked()
            let any = !settling.isEmpty
            lock.unlock()
            guard any else {
                done.signal()
                return
            }
            // On settleQueue, so after a sharpening under way, which leaves nothing to do here.
            settleQueue.async { [self] in
                lock.lock()
                let left = settling
                lock.unlock()
                if !left.isEmpty { Thread.sleep(forTimeInterval: 1.5) } // the display has just come back
                for (physical, s) in left {
                    Self.restore(s.frames)
                    if !s.sharp { sharpen(physical, token: s.token, evenIfWatched: true) }
                }
                done.signal()
            }
        }
        if done.wait(timeout: .now() + 15) == .timedOut { NSLog("SnowRemote: quit before the display was settled") }
    }

    /// Finishes giving a display back, unless a stream takes it again first.
    private func settle(_ physical: CGDirectDisplayID, token: Int) {
        // macOS puts most windows back where they were; one it squeezed onto the phone's screen
        // sometimes stays squeezed. Give those their place back, once the screen has settled.
        putBack(physical, token: token, after: 0.6)
        settleQueue.asyncAfter(deadline: .now() + 5) { [self] in sharpen(physical, token: token) }
    }

    /// Windows don't move behind the lock screen, where somebody coming back to the Mac begins: theirs
    /// waits until it is unlocked.
    private func putBack(_ physical: CGDirectDisplayID, token: Int, after delay: Double) {
        settleQueue.asyncAfter(deadline: .now() + delay) { [self] in
            lock.lock()
            defer { lock.unlock() }
            guard let s = settling[physical], s.token == token else { return }
            if isScreenLockedNow() {
                putBack(physical, token: token, after: 1)
                return
            }
            Self.restore(s.frames)
            settling[physical]?.frames = [:]
            if s.sharp { settling[physical] = nil }
        }
    }

    /// Back from showing the phone's screen, a monitor sometimes keeps a blurry signal while the
    /// picture itself is sharp (screenshots look fine): another mode and back makes the Mac and
    /// the monitor agree on the signal again.
    private func sharpen(_ physical: CGDirectDisplayID, token: Int, evenIfWatched: Bool = false) {
        // Not under a stream of the display as it is, which would show it: once that has ended.
        sessionsLock.lock()
        let watched = sessions.values.contains { $0.captureDisplay == nil && displayIDOfStream($0.windowID) == physical }
        sessionsLock.unlock()
        lock.lock()
        let left = settling[physical]
        lock.unlock()
        guard let left, left.token == token else {
            calledOffLock.lock()
            calledOff.remove(token)
            calledOffLock.unlock()
            return
        }
        if watched && !evenIfWatched {
            settleQueue.asyncAfter(deadline: .now() + 5) { [self] in sharpen(physical, token: token) }
            return
        }
        // Not under lock: a stream that wants the display holds that while it waits for modeLock.
        modeLock.lock()
        if left.mode >= 0 {
            DisplayLink.renegotiate(physical, mode: left.mode) { [self] in
                calledOffLock.lock()
                defer { calledOffLock.unlock() }
                return calledOff.contains(token)
            }
        }
        modeLock.unlock()
        calledOffLock.lock()
        calledOff.remove(token)
        calledOffLock.unlock()
        lock.lock()
        if let s = settling[physical], s.token == token {
            if s.frames.isEmpty { settling[physical] = nil } else { settling[physical]?.sharp = true }
        }
        lock.unlock()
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

    // MARK: Filling the phone's screen

    /// macOS squeezes the windows onto the phone's screen while the Dock still has the height it had
    /// on the display, and only then makes the Dock smaller, which leaves a strip of desktop between
    /// them. Once the Dock has settled, the squeezed windows get that strip.
    private func fillSoonLocked(moved: Bool = true) {
        fillToken += 1
        let token = fillToken
        if moved || arranging { arrange(token: token, atMost: 4) } // an earlier shape's fill, called off now, may have been under way
        for delay in [1.0, 3.0] {
            settleQueue.asyncAfter(deadline: .now() + delay) { [self] in fill(token: token) }
        }
        // The Dock can still occupy its old height at both passes. Recheck only
        // windows still spanning the work area from the menu bar, once.
        settleQueue.asyncAfter(deadline: .now() + 6) { [self] in fill(token: token, gapOnly: true) }
    }

    /// A window that comes later (an app opened from the phone, a window restored or come to from
    /// another desktop) keeps the size it has on a real display, and sticks out: it is fitted like
    /// the ones that were there. Looks for as long as this screen is up.
    private func watchNewcomers(_ id: CGDirectDisplayID) {
        settleQueue.asyncAfter(deadline: .now() + 0.8) { [self] in
            lock.lock()
            guard display != nil, virtualID == id else {
                lock.unlock()
                return
            }
            let known = savedFrames, token = fillToken
            lock.unlock()
            if isScreenLockedNow() {
                watchNewcomers(id)
                return
            }
            let bounds = CGDisplayBounds(id)
            let out = Self.windowFrames(on: bounds).filter {
                known[$0.key] == nil && ($0.value.minX < bounds.minX - 2 || $0.value.maxX > bounds.maxX + 2 ||
                    phoneSpansScreen($0.value, screen: bounds))
            }
            if !out.isEmpty {
                lock.lock()
                let still = display != nil && virtualID == id && fillToken == token
                if still {
                    for (num, f) in out where savedFrames[num] == nil {
                        savedFrames[num] = f.offsetBy(dx: max(0, bounds.minX - f.minX), dy: 0)
                    }
                }
                lock.unlock()
                if still {
                    let ids = Set(out.keys)
                    arrange(token: token, atMost: 2)
                    fill(token: token, only: ids)
                    // Electron/Chromium windows can asynchronously clamp their own height back
                    // shortly after appearing or being resized; recheck gaps briefly.
                    for delay in [0.8, 2.0] {
                        settleQueue.asyncAfter(deadline: .now() + delay) { [self] in
                            fill(token: token, gapOnly: true, only: ids)
                        }
                    }
                }
            }
            watchNewcomers(id)
        }
    }

    private func fill(token: Int, gapOnly: Bool = false, only: Set<UInt32>? = nil, retries: Int = 6) {
        lock.lock()
        let current = display != nil && fillToken == token
        let id = virtualID, was = savedFrames
        lock.unlock()
        guard current, AXIsProcessTrusted() else {
            arranged(token: token)
            return
        }
        if isScreenLockedNow() {
            // Windows don't move behind the lock screen, and would pass for ones that won't get
            // narrower: once it is unlocked.
            arranged(token: token)
            settleQueue.asyncAfter(deadline: .now() + 1) { [self] in fill(token: token, gapOnly: gapOnly, only: only, retries: retries) }
            return
        }
        // AppKit's screens are the main thread's. The headless host has no main run loop: it goes without.
        DispatchQueue.main.async { [self] in
            // By its number, or its size: a screen made after one like it can keep that one's number here.
            let size = CGDisplayBounds(id).size
            guard let screen = NSScreen.screens.first(where: {
                ($0.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber)?.uint32Value == id
            }) ?? NSScreen.screens.first(where: { $0.frame.size == size }) else {
                if retries > 0 {
                    settleQueue.asyncAfter(deadline: .now() + 0.5) { [self] in
                        fill(token: token, gapOnly: gapOnly, only: only, retries: retries - 1)
                    }
                    return
                }
                arranged(token: token)
                NSLog("SnowRemote: the phone's screen %u isn't among AppKit's: %@", id, NSScreen.screens.map { "\($0.frame) \($0.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] ?? "")" }.joined(separator: ", "))
                return
            }
            let frame = screen.frame, dock = screen.visibleFrame.minY - frame.minY, bar = frame.maxY - screen.visibleFrame.maxY
            settleQueue.async { [self] in
                let bounds = CGDisplayBounds(id)
                guard bounds.size == frame.size else { // turned meanwhile, or AppKit is behind
                    if retries > 0 {
                        settleQueue.asyncAfter(deadline: .now() + 0.5) { [self] in
                            fill(token: token, gapOnly: gapOnly, only: only, retries: retries - 1)
                        }
                        return
                    }
                    NSLog("SnowRemote: the phone's screen %u is %.0f×%.0f, %.0f×%.0f to AppKit", id, bounds.width, bounds.height, frame.width, frame.height)
                    return
                }
                lastDockHeight = dock
                let top = bounds.minY + bar, bottom = bounds.maxY - dock
                for (num, now) in Self.windowFrames(on: bounds) {
                    if let only, !only.contains(num) { continue }
                    if gapOnly && !phoneHasBottomGap(now, screen: bounds, top: top, bottom: bottom) { continue }
                    // One too wide for the screen that was slid stays where it was slid to.
                    if now.width > bounds.width + 2, isSlid(num) { continue }
                    guard let want = was[num],
                          let to = phoneFittedFrame(now: now, was: want, screen: bounds, top: top, bottom: bottom) else { continue }
                    lock.lock()
                    let still = display != nil && fillToken == token
                    lock.unlock()
                    guard still else { return } // the display is its own again: its windows are being put back
                    // One that won't go there was tried before: no reason to hold the phone again.
                    if tried[num] != to { arrange(token: token, atMost: 2) }
                    tried[num] = to
                    Self.place(num, to)
                }
                arranged(token: token)
            }
        }
    }

    // MARK: Windows wider than the phone's screen

    /// The window being slid sideways: found when a swipe begins, kept until it is over.
    private struct Sliding {
        let num: UInt32
        let win: AXUIElement? // nil: one of this app's own, see restoreOwn
        var frame: CGRect
        var at: CFAbsoluteTime
        var moved = false
    }
    private let slideLock = NSLock()
    private let slideQueue = DispatchQueue(label: "anyremote.phone-screen.slide")
    private var sliding: Sliding?
    private var slidePending = false          // slideQueue is about to move it to where it is by then
    private var slid = Set<UInt32>()

    private func isSlid(_ num: UInt32) -> Bool {
        slideLock.lock()
        defer { slideLock.unlock() }
        return slid.contains(num)
    }

    private func forgetSlid() {
        slideLock.lock()
        slid = []
        sliding = nil
        slideLock.unlock()
    }

    /// Some apps' windows won't go as narrow as a phone's screen, whose edge cuts them off. Scrolling
    /// sideways over one slides it, until its other side shows; the next swipe that way is the app's.
    /// True when the scroll was for that and shouldn't reach the app.
    func slide(at p: CGPoint, dx: CGFloat, dy: CGFloat) -> Bool {
        guard abs(dx) > abs(dy) * 1.2, let shown = shownNow, AXIsProcessTrusted() else { return false }
        let screen = CGDisplayBounds(shown.virtual)
        guard screen.contains(p) else { return false }
        slideLock.lock()
        defer { slideLock.unlock() }
        let now = CFAbsoluteTimeGetCurrent()
        if sliding == nil || now - sliding!.at > 0.4 || !sliding!.frame.contains(p) { sliding = Self.tooWide(at: p, on: screen, now: now) }
        guard var s = sliding else { return false }
        s.at = now
        let x = phoneSlidX(s.frame, by: dx, on: screen)
        if x != s.frame.minX {
            s.frame.origin.x = x
            s.moved = true
            slid.insert(s.num)
            // Apps take longer to move than a finger takes to send the next: only the newest place counts.
            if !slidePending {
                slidePending = true
                slideQueue.async { [self] in moveSlid() }
            }
        }
        sliding = s
        return s.moved // also at its end: the rest of this swipe isn't the app's
    }

    private func moveSlid() {
        slideLock.lock()
        slidePending = false
        let s = sliding
        slideLock.unlock()
        guard let s else { return }
        guard let win = s.win else {
            Self.restoreOwn(s.num, s.frame)
            return
        }
        var pos = s.frame.origin
        if let p = AXValueCreate(.cgPoint, &pos) { AXUIElementSetAttributeValue(win, kAXPositionAttribute as CFString, p) }
    }

    /// The window in front at p, when it is wider than the screen.
    private static func tooWide(at p: CGPoint, on screen: CGRect, now: CFAbsoluteTime) -> Sliding? {
        let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
        for w in list where (w[kCGWindowLayer as String] as? Int) == 0 { // from the front to the back
            guard (w[kCGWindowAlpha as String] as? Double ?? 1) > 0.01, let num = w[kCGWindowNumber as String] as? UInt32,
                  let pid = w[kCGWindowOwnerPID as String] as? Int, let dict = w[kCGWindowBounds as String] as? NSDictionary,
                  let b = CGRect(dictionaryRepresentation: dict as CFDictionary), b.contains(p) else { continue }
            guard b.width > screen.width + 2 else { return nil }
            if pid_t(pid) == getpid() { return Sliding(num: num, win: nil, frame: b, at: now) }
            guard let win = matchAXWindow(appElem: AXUIElementCreateApplication(pid_t(pid)), targetBounds: b) else { return nil }
            return Sliding(num: num, win: win, frame: b, at: now)
        }
        return nil
    }

    /// Moves and sizes a window.
    private static func place(_ num: UInt32, _ to: CGRect) {
        guard let info = findWindowBoundsAndPID(windowID: num), info.pid > 0 else { return }
        if info.pid == getpid() { // not through Accessibility: see restoreOwn
            restoreOwn(num, to)
            return
        }
        guard let axWin = matchAXWindow(appElem: AXUIElementCreateApplication(info.pid), targetBounds: info.bounds, windowID: num) else { return }
        var size = to.size, pos = to.origin
        guard let sz = AXValueCreate(.cgSize, &size), let p = AXValueCreate(.cgPoint, &pos) else { return }
        if info.bounds.origin != to.origin { AXUIElementSetAttributeValue(axWin, kAXPositionAttribute as CFString, p) }
        AXUIElementSetAttributeValue(axWin, kAXSizeAttribute as CFString, sz)
    }

    /// Moves and sizes each window that isn't where frames has it back there.
    private static func restore(_ frames: [UInt32: CGRect]) {
        for (id, want) in frames {
            guard let now = findWindowBoundsAndPID(windowID: id), now.pid > 0 else { continue } // closed meanwhile
            let b = now.bounds
            if abs(b.minX - want.minX) < 2 && abs(b.minY - want.minY) < 2 && abs(b.width - want.width) < 2 && abs(b.height - want.height) < 2 { continue }
            if now.pid == getpid() {
                restoreOwn(id, want)
                continue
            }
            guard let axWin = matchAXWindow(appElem: AXUIElementCreateApplication(now.pid), targetBounds: b) else { continue }
            var pos = want.origin, size = want.size
            guard let p = AXValueCreate(.cgPoint, &pos), let sz = AXValueCreate(.cgSize, &size) else { continue }
            // Position first so the size fits on the screen, then once more in case the size moved it.
            AXUIElementSetAttributeValue(axWin, kAXPositionAttribute as CFString, p)
            AXUIElementSetAttributeValue(axWin, kAXSizeAttribute as CFString, sz)
            AXUIElementSetAttributeValue(axWin, kAXPositionAttribute as CFString, p)
        }
    }

    /// The same for a window of this app. Accessibility changes one's own windows on the calling
    /// thread, and AppKit ends the process when that isn't the main one.
    private static func restoreOwn(_ id: UInt32, _ want: CGRect) {
        DispatchQueue.main.async {
            guard let win = NSApplication.shared.window(withWindowNumber: Int(id)),
                  let top = NSScreen.screens.first?.frame.maxY else { return }
            // From the top down, as windows are listed, to AppKit's from the bottom up.
            win.setFrame(NSRect(x: want.minX, y: top - want.maxY, width: want.width, height: want.height), display: true)
        }
    }
}

/// The height for a window at now on the phone's screen, was on the display before, with the Dock's
/// top (or the screen's end) at bottom: down to there, at most as tall as it was. Nil for a window
/// that isn't shorter than it was, or that has no room below.
func phoneFilledHeight(now: CGRect, was: CGRect, bottom: CGFloat) -> CGFloat? {
    guard now.height < was.height - 2 else { return nil }
    let h = min(was.height, bottom - now.minY).rounded(.down)
    return h > now.height + 2 ? h : nil
}

/// A large window may already have been squeezed to exactly the display width
/// before it first appears in the window list. Exclude short panels and sheets.
func phoneSpansScreen(_ frame: CGRect, screen: CGRect) -> Bool {
    abs(frame.minX - screen.minX) <= 2 && abs(frame.maxX - screen.maxX) <= 2 &&
        frame.height >= screen.height / 2 && abs(frame.minY - screen.minY) <= 64
}

func phoneHasBottomGap(_ frame: CGRect, screen: CGRect, top: CGFloat, bottom: CGFloat) -> Bool {
    phoneSpansScreen(frame, screen: screen) && abs(frame.minY - top) <= 4 && frame.maxY < bottom - 2
}

/// Where a window at now on the phone's screen, was on the display before, goes: no wider than the
/// screen and within its sides, as wide as it was when there is room, and filled down to bottom
/// (phoneFilledHeight). One as wide as the screen gets all of it, from the menu bar at top down,
/// however tall it was. Nil when it is there already.
func phoneFittedFrame(now: CGRect, was: CGRect, screen: CGRect, top: CGFloat, bottom: CGFloat) -> CGRect? {
    let w = min(was.width, screen.width)
    if was.width >= screen.width || (phoneSpansScreen(now, screen: screen) && abs(now.minY - top) <= 4) {
        let full = CGRect(x: screen.minX, y: top, width: screen.width, height: bottom - top)
        let there = abs(now.minX - full.minX) <= 2 && abs(now.minY - full.minY) <= 2 && abs(now.width - full.width) <= 2 && abs(now.height - full.height) <= 2
        return there ? nil : full
    }
    let x = max(screen.minX, min(now.minX, screen.maxX - w))
    let h = phoneFilledHeight(now: now, was: was, bottom: bottom)
    if h == nil && abs(now.width - w) <= 2 && abs(now.minX - x) <= 2 { return nil }
    return CGRect(x: x, y: now.minY, width: w, height: h ?? now.height)
}

/// Where the left side of a window at frame, wider than the screen, goes when slid by dx: never so far
/// that the screen shows past either of its sides.
func phoneSlidX(_ frame: CGRect, by dx: CGFloat, on screen: CGRect) -> CGFloat {
    max(screen.maxX - frame.width, min(screen.minX, frame.minX + dx))
}

/// Whether a phone's screen no stream has used for idle seconds goes now. usedAgo: how long ago
/// somebody used the Mac itself; window: a single window is being watched, which wants the Mac's own
/// screen. Allow a brief reconnect or a settings change unless the user explicitly stopped.
/// Never while the display is asleep, when macOS puts off such changes: once it is woken.
func phoneScreenGoes(idle: Double, usedAgo: Double, window: Bool, asleep: Bool, restoreNow: Bool, grace: Double = 10) -> Bool {
    guard !asleep else { return false }
    return restoreNow || idle >= grace || (window && idle >= 5) || usedAgo < idle
}

/// When somebody last used this Mac's own mouse or keyboard.
enum LocalUse {
    private static let lock = NSLock()
    private static var injectedAt = -Double.infinity

    /// Input from another device is about to be passed on, which macOS counts like the Mac's own.
    static func injected() {
        lock.lock()
        injectedAt = ProcessInfo.processInfo.systemUptime
        lock.unlock()
    }

    /// Infinity when the last input was another device's.
    static func secondsAgo() -> Double {
        guard let any = CGEventType(rawValue: ~0) else { return .infinity } // kCGAnyInputEventType
        // HID state can report uptime even while the user is typing on this Mac.
        let ago = CGEventSource.secondsSinceLastEventType(.combinedSessionState, eventType: any)
        lock.lock()
        defer { lock.unlock() }
        return ProcessInfo.processInfo.systemUptime - ago > injectedAt + 1 ? ago : .infinity
    }
}

/// The argument that starts the app as the helper switching a virtual screen's mode.
let displayModeHelperFlag = "--anyremote-display-mode"

/// Switches the display to the mode w × h points (macOS has some of its own as wide, 800 × 600) at pw pixels wide, from a process other than the one
/// that made the display (which can't see its modes): the app started again with
/// displayModeHelperFlag. When mirrorPhysicalID != 0, mirrors that physical display onto displayID
/// in the same atomic .forSession transaction.
/// Returns 0 when switched (and mirrored if asked); 1 when the mode never showed up; 2 on failure;
/// 3 when mode switched but combined mirroring was rejected (caller should mirror separately).
@_cdecl("ar_display_mode_helper")
public func ar_display_mode_helper(_ displayID: UInt32, _ w: Int32, _ pw: Int32, _ mirrorPhysicalID: UInt32, _ h: Int32) -> Int32 {
    var mode: CGDisplayMode?
    var seenModes = 0
    for _ in 0..<300 { // the screen's modes show up a moment after it is made (up to 6s)
        let opts = [kCGDisplayShowDuplicateLowResolutionModes: kCFBooleanTrue] as CFDictionary
        let all = (CGDisplayCopyAllDisplayModes(displayID, opts) as? [CGDisplayMode]) ?? []
        mode = all.first { $0.width == Int(w) && $0.height == Int(h) && $0.pixelWidth == Int(pw) }
        if mode != nil { break }
        if !all.isEmpty {
            seenModes += 1
            if seenModes >= 25 { break } // modes are published already (0.5s): an unsupported refresh rate won't appear
        }
        Thread.sleep(forTimeInterval: 0.02)
    }
    guard let mode else { return 1 }
    var cfg: CGDisplayConfigRef?
    guard CGBeginDisplayConfiguration(&cfg) == .success else { return 2 }
    guard CGConfigureDisplayWithDisplayMode(cfg, displayID, mode, nil) == .success else {
        CGCancelDisplayConfiguration(cfg)
        return 2
    }
    if mirrorPhysicalID != 0 {
        if CGConfigureDisplayMirrorOfDisplay(cfg, mirrorPhysicalID, displayID) == .success {
            if CGCompleteDisplayConfiguration(cfg, .forSession) == .success {
                return 0
            }
            var modeOnly: CGDisplayConfigRef?
            guard CGBeginDisplayConfiguration(&modeOnly) == .success else { return 2 }
            guard CGConfigureDisplayWithDisplayMode(modeOnly, displayID, mode, nil) == .success else {
                CGCancelDisplayConfiguration(modeOnly)
                return 2
            }
            return CGCompleteDisplayConfiguration(modeOnly, .forSession) == .success ? 3 : 2
        }
        return CGCompleteDisplayConfiguration(cfg, .forSession) == .success ? 3 : 2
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
    guard id & displayStreamFlag != 0 else { return nil }
    let d = CGDirectDisplayID(id & ~displayStreamFlag)
    if PhoneScreen.onlineDisplays().contains(d) { return d } // CGDisplayIsOnline says yes for one that is gone
    // Gone. A Mac without a monitor gets a new stand-in, with another number, each time the phone's
    // screen goes: the display it has now is the one meant.
    let shown = PhoneScreen.shared.shownNow
    if shown?.physical == d { return d }
    let main = CGMainDisplayID()
    return main == shown?.virtual ? shown?.physical : main
}

private let cachedWinBoundsLock = NSLock()
private var cachedWinBoundsID: UInt32 = 0
private var cachedWinBoundsRect: CGRect = .zero
private var cachedWinBoundsPID: pid_t = 0
private var cachedWinBoundsAt: CFAbsoluteTime = 0
private let sharedHIDEventSource = CGEventSource(stateID: .hidSystemState)

private func findWindowBoundsAndPID(windowID: UInt32, needPID: Bool = true) -> (bounds: CGRect, pid: pid_t)? {
    if let did = displayIDOfStream(windowID) {
        // A whole display: its bounds in global points. Skip AppKit NSWorkspace lookup on high-rate
        // pointer moves/drags where PID is unused.
        var b = CGDisplayBounds(did)
        // The phone's screen in place of a display that is gone (a Mac without a monitor).
        if b.width <= 0, let shown = PhoneScreen.shared.shownNow, shown.physical == did { b = CGDisplayBounds(shown.virtual) }
        guard b.width > 0 else { return nil }
        if !needPID {
            return (b, 0)
        }
        let pid = autoreleasepool { NSWorkspace.shared.frontmostApplication?.processIdentifier ?? 0 }
        return (b, pid)
    }
    let now = CFAbsoluteTimeGetCurrent()
    if !needPID {
        cachedWinBoundsLock.lock()
        if cachedWinBoundsID == windowID && (now - cachedWinBoundsAt) < 0.05 && cachedWinBoundsRect.width > 0 {
            let hit = (cachedWinBoundsRect, cachedWinBoundsPID)
            cachedWinBoundsLock.unlock()
            return hit
        }
        cachedWinBoundsLock.unlock()
    }
    // Query only the target window (O(1)) instead of .optionAll across hundreds of system windows!
    var list = CGWindowListCopyWindowInfo([.optionIncludingWindow], windowID) as? [[String: Any]] ?? []
    if list.isEmpty { // minimized: only its description by number has it
        var id = UnsafeRawPointer(bitPattern: UInt(windowID))
        if let ids = CFArrayCreate(nil, &id, 1, nil) { list = CGWindowListCreateDescriptionFromArray(ids) as? [[String: Any]] ?? [] }
    }
    for entry in list {
        guard let wid = entry[kCGWindowNumber as String] as? UInt32, wid == windowID else { continue }
        let pid = pid_t((entry[kCGWindowOwnerPID as String] as? Int) ?? 0)
        if let boundsDict = entry[kCGWindowBounds as String] as? NSDictionary {
            var rect = CGRect.zero
            if CGRectMakeWithDictionaryRepresentation(boundsDict, &rect) {
                cachedWinBoundsLock.lock()
                cachedWinBoundsID = windowID
                cachedWinBoundsRect = rect
                cachedWinBoundsPID = pid
                cachedWinBoundsAt = now
                cachedWinBoundsLock.unlock()
                return (rect, pid)
            }
        }
    }
    return nil
}

/// The app's window with this number, else (no number given or found) the one nearest these bounds.
private func matchAXWindow(appElem: AXUIElement, targetBounds: CGRect, windowID: UInt32 = 0) -> AXUIElement? {
    var val: CFTypeRef?
    guard AXUIElementCopyAttributeValue(appElem, kAXWindowsAttribute as CFString, &val) == .success,
          let axWindows = val as? [AXUIElement], !axWindows.isEmpty else {
        return nil
    }
    if windowID != 0, let exact = axWindows.first(where: { Spaces.windowID(of: $0) == windowID }) { return exact }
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

    // On another desktop: go there first. Accessibility only knows the windows of this one, and
    // would raise another window of the app instead.
    let away = !wasFront && Spaces.elsewhere(windowID)
    if away {
        guard activate else { return }
        Spaces.goTo(windowID, pid: targetPID)
    }
    let appElem = AXUIElementCreateApplication(targetPID)
    func raise() {
        guard let axWin = matchAXWindow(appElem: appElem, targetBounds: info.bounds, windowID: windowID) else { return }
        AXUIElementSetAttributeValue(axWin, kAXMinimizedAttribute as CFString, kCFBooleanFalse)
        if activate {
            AXUIElementPerformAction(axWin, kAXRaiseAction as CFString)
            AXUIElementSetAttributeValue(axWin, kAXMainAttribute as CFString, kCFBooleanTrue)
        }
    }
    func bringForward() {
        // Since macOS 14 an app that isn't active can't activate another (NSRunningApplication's
        // activate is ignored); through Accessibility it can. Without this the app stays in the
        // background and most native apps swallow the first click as "activate this window".
        AXUIElementSetAttributeValue(appElem, kAXFrontmostAttribute as CFString, kCFBooleanTrue)
    }
    if away { raise() } // the window first: the app would come forward with its last one, on that one's desktop
    if activate && !wasFront { bringForward() }
    raise()
    guard activate, !wasFront else { return }
    if !away {
        autoreleasepool {
            _ = NSRunningApplication(processIdentifier: targetPID)?.activate(options: [.activateAllWindows])
        }
    }
    // Activation is asynchronous: wait (briefly) until the window is really on top, so the click
    // or key that follows lands in it and not in whatever was in front.
    for _ in 0..<24 {
        if frontmostNormalWindowID() == windowID { break }
        usleep(15_000)
    }
    // Restored on, or the app came forward on, another desktop: over to the window's.
    if Spaces.elsewhere(windowID) {
        usleep(300_000)
        Spaces.goTo(windowID, pid: targetPID)
        raise()
    }
}

private func macKeyCode(for name: String) -> CGKeyCode? {
    switch name.lowercased() {
    case "cmd", "command", "meta", "super": return 55
    case "shift": return 56
    case "alt", "option", "opt": return 58
    case "ctrl", "control": return 59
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
    ke.setIntegerValueField(.eventSourceUserData, value: remoteKeyMark)
    if down && isRepeat {
        ke.setIntegerValueField(.keyboardEventAutorepeat, value: 1)
    }
    if toPIDOnly && pid > 0 {
        ke.postToPid(pid)
    } else if code == 53 && down {
        curtainHotKey.passRemoteEsc { ke.post(tap: .cghidEventTap) }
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
            // Committed text is literal. Inheriting Command from a file paste turns
            // virtual key 0 into ⌘A until another event (such as a click) clears it.
            down.flags = []
            up.flags = []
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
        down.setIntegerValueField(.eventSourceUserData, value: remoteKeyMark)
        up.setIntegerValueField(.eventSourceUserData, value: remoteKeyMark)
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
            "SnowRemote Active Remote Session" as CFString,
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
        setLastError("请输入登录密码")
        return -1
    }

    let check = verifyLocalAccountPassword(password)
    if check == .invalid {
        setLastError("密码错误，请重试")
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
        _ = IOPMAssertionDeclareUserActivity("SnowRemote Wake Display" as CFString, kIOPMUserActiveLocal, &wakeID)
        setLastError("")
        return check == .valid ? 0 : 1
    }

    // Wake sleeping display immediately
    var wakeAssertionID: IOPMAssertionID = 0
    _ = IOPMAssertionDeclareUserActivity("SnowRemote Unlock Mac" as CFString, kIOPMUserActiveLocal, &wakeAssertionID)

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

    setLastError(check == .valid ? "未能解锁，请重试" : "密码错误，请重试")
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

// Clipboard polling and image conversion run on Go workers. Keep pasteboard
// objects local to the call; returned text and PNG bytes are independent copies.
@_cdecl("ar_read_clipboard")
public func ar_read_clipboard(_ lastChange: Int64, _ outChange: UnsafeMutablePointer<Int64>?) -> UnsafeMutablePointer<CChar>? {
    autoreleasepool { readClipboard(lastChange, outChange) }
}

private func readClipboard(_ lastChange: Int64, _ outChange: UnsafeMutablePointer<Int64>?) -> UnsafeMutablePointer<CChar>? {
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
    autoreleasepool { writeClipboard(cText) }
}

private func writeClipboard(_ cText: UnsafePointer<CChar>?) -> Int64 {
    guard let cText = cText else { return 0 }
    let str = String(cString: cText)
    let pb = NSPasteboard.general
    pb.clearContents()
    pb.setString(str, forType: .string)
    return Int64(pb.changeCount)
}

@_cdecl("ar_read_clipboard_image")
public func ar_read_clipboard_image(
    _ lastChange: Int64,
    _ outChange: UnsafeMutablePointer<Int64>?,
    _ outLen: UnsafeMutablePointer<Int64>?
) -> UnsafeMutableRawPointer? {
    autoreleasepool { readClipboardImage(lastChange, outChange, outLen) }
}

private func readClipboardImage(
    _ lastChange: Int64,
    _ outChange: UnsafeMutablePointer<Int64>?,
    _ outLen: UnsafeMutablePointer<Int64>?
) -> UnsafeMutableRawPointer? {
    let pb = NSPasteboard.general
    let cur = Int64(pb.changeCount)
    outChange?.pointee = cur
    outLen?.pointee = 0
    if cur == lastChange {
        return nil
    }
    var pngData: Data? = pb.data(forType: .png)
    if pngData == nil, let tiff = pb.data(forType: .tiff),
       let rep = NSBitmapImageRep(data: tiff) {
        pngData = rep.representation(using: .png, properties: [:])
    }
    guard let data = pngData, !data.isEmpty else {
        return nil
    }
    guard let buf = malloc(data.count) else {
        return nil
    }
    data.copyBytes(to: buf.assumingMemoryBound(to: UInt8.self), count: data.count)
    outLen?.pointee = Int64(data.count)
    return buf
}

@_cdecl("ar_write_clipboard_image")
public func ar_write_clipboard_image(_ raw: UnsafeRawPointer?, _ len: Int64) -> Int64 {
    autoreleasepool { writeClipboardImage(raw, len) }
}

private func writeClipboardImage(_ raw: UnsafeRawPointer?, _ len: Int64) -> Int64 {
    guard let raw, len > 0 else { return 0 }
    let data = Data(bytes: raw, count: Int(len))
    let pb = NSPasteboard.general
    pb.clearContents()
    let item = NSPasteboardItem()
    item.setData(data, forType: .png)
    if let img = NSImage(data: data), let tiff = img.tiffRepresentation {
        item.setData(tiff, forType: .tiff)
    }
    pb.writeObjects([item])
    return Int64(pb.changeCount)
}

/// Puts files on the clipboard (paths separated by newlines), as Finder does when copying them:
/// each a file URL, an image also as image data, so apps that take a pasted picture (chat boxes)
/// get the picture. Returns the pasteboard's change count.
@_cdecl("ar_write_clipboard_files")
public func ar_write_clipboard_files(_ cPaths: UnsafePointer<CChar>?) -> Int64 {
    autoreleasepool { writeClipboardFiles(cPaths) }
}

private func writeClipboardFiles(_ cPaths: UnsafePointer<CChar>?) -> Int64 {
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
private func displayNames() -> [CGDirectDisplayID: String] {
    var names: [CGDirectDisplayID: String] = [:]
    for screen in NSScreen.screens {
        if let n = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber {
            names[n.uint32Value] = screen.localizedName
        }
    }
    return names
}

@_cdecl("ar_list_displays_json")
public func ar_list_displays_json() -> UnsafeMutablePointer<CChar>? {
    var count: UInt32 = 0
    guard CGGetActiveDisplayList(0, nil, &count) == .success, count > 0 else { return allocCString("[]") }
    var ids = [CGDirectDisplayID](repeating: 0, count: Int(count))
    guard CGGetActiveDisplayList(count, &ids, &count) == .success else { return allocCString("[]") }
    let names = displayNames()
    let main = CGMainDisplayID()
    let shown = PhoneScreen.shared.shownNow
    // A display mirroring another shows the same picture, so only the one it mirrors is listed.
    let own = ids.prefix(Int(count)).filter { CGDisplayMirrorsDisplay($0) == kCGNullDirectDisplay }
    let out: [[String: Any]] = own.compactMap { listed in
        // The phone-shaped screen is how a display is shown, not a display of its own: in its
        // place, the display it stands for.
        let stands = shown.flatMap { $0.virtual == listed ? $0 : nil }
        if let stands, own.contains(stands.physical) { return nil }
        let id = stands?.physical ?? listed
        let b = stands?.bounds ?? CGDisplayBounds(id)
        return [
            "display_id": Int(id | displayStreamFlag),
            "name": stands?.name ?? names[id] ?? (CGDisplayIsBuiltin(id) != 0 ? "内建显示器" : "显示器"),
            "main": stands?.main ?? (id == main),
            "bounds": ["x": b.minX, "y": b.minY, "width": b.width, "height": b.height],
        ]
    }
    let data = (try? JSONSerialization.data(withJSONObject: out)) ?? Data("[]".utf8)
    return allocCString(String(decoding: data, as: UTF8.self))
}

// Go worker threads can outlive thousands of polls without draining an AppKit
// event-loop pool. Drain Cocoa temporaries per call. Only strdup/malloc buffers
// cross these list and preview boundaries, owned by the caller until ar_free_buffer.
@_cdecl("ar_list_windows_json")
public func ar_list_windows_json() -> UnsafeMutablePointer<CChar>? {
    autoreleasepool { listWindowsJSON() }
}

private func listWindowsJSON() -> UnsafeMutablePointer<CChar>? {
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
        // Hide SnowRemote's own client window from remote capture list to prevent mirror hall-of-mirrors!
        if pid_t(pid) == myPID {
            continue
        }
        let ownerName = (entry[kCGWindowOwnerName as String] as? String) ?? ""
        let ignoredOwners: Set<String> = [
            "SnowRemote", "snowremote", "AnyRemote", "anyremote",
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

    result += offscreenWindows(shown: Set(rawList.compactMap { $0[kCGWindowNumber as String] as? UInt32 }), apps: pidToApp)

    guard let jsonData = try? JSONEncoder().encode(result),
          let jsonStr = String(data: jsonData, encoding: .utf8) else {
        return allocCString("[]")
    }
    return allocCString(jsonStr)
}

/// The windows that are open but not on screen: minimized, of a hidden app, or on another of the
/// Mac's desktops (Spaces). The window server also keeps windows that were closed or never shown;
/// those are on no Space, or on the current one without being minimized or hidden.
private func offscreenWindows(shown: Set<UInt32>, apps: [pid_t: NSRunningApplication]) -> [NativeWindowInfo] {
    guard Spaces.available,
          let list = CGWindowListCopyWindowInfo([.optionAll, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] else { return [] }
    let current = Spaces.current()
    guard !current.isEmpty else { return [] }
    let elsewhereShown = Spaces.shownElsewhere()
    var minimized: [pid_t: Set<UInt32>] = [:]
    var out: [NativeWindowInfo] = []
    for entry in list {
        guard (entry[kCGWindowLayer as String] as? Int) == 0,
              ((entry[kCGWindowAlpha as String] as? Double) ?? 1) > 0.05,
              let wid = entry[kCGWindowNumber as String] as? UInt32, !shown.contains(wid),
              let pid = (entry[kCGWindowOwnerPID as String] as? Int).map({ pid_t($0) }), pid != getpid(),
              let app = apps[pid], app.activationPolicy == .regular,
              app.bundleIdentifier != "com.snowremote.app", app.bundleIdentifier != "dev.anyremote.app",
              let dict = entry[kCGWindowBounds as String] as? NSDictionary else { continue }
        var rect = CGRect.zero
        guard CGRectMakeWithDictionaryRepresentation(dict, &rect), rect.width >= 200, rect.height >= 150 else { continue }
        // No title: a helper window of the app's, not one to switch to.
        guard let title = entry[kCGWindowName as String] as? String, !title.isEmpty else { continue }
        let on = Spaces.of(wid)
        guard !on.isEmpty else { continue }
        // On another desktop and shown there; a closed window keeps its Space too, but isn't shown.
        let elsewhere = on.isDisjoint(with: current) && elsewhereShown.contains(wid)
        var isMinimized = false
        if !elsewhere {
            if minimized[pid] == nil { minimized[pid] = minimizedWindows(of: pid) }
            isMinimized = minimized[pid]!.contains(wid)
            guard isMinimized || app.isHidden else { continue }
        }
        out.append(NativeWindowInfo(
            window_id: wid, pid: Int(pid), app_id: "",
            app_name: (entry[kCGWindowOwnerName as String] as? String) ?? app.localizedName ?? "",
            bundle_id: app.bundleIdentifier, app_path: app.bundleURL?.path, title: title,
            bounds: NativeRect(x: Double(rect.minX), y: Double(rect.minY), width: Double(rect.width), height: Double(rect.height)),
            minimized: isMinimized, focused: false, is_popup: false, layer: 0, other_space: elsewhere ? true : nil
        ))
    }
    return out
}

/// An app's minimized windows, by window number. An app that doesn't answer has none.
private func minimizedWindows(of pid: pid_t) -> Set<UInt32> {
    let app = AXUIElementCreateApplication(pid)
    AXUIElementSetMessagingTimeout(app, 0.3)
    var val: CFTypeRef?
    guard AXUIElementCopyAttributeValue(app, kAXWindowsAttribute as CFString, &val) == .success, let wins = val as? [AXUIElement] else { return [] }
    var out = Set<UInt32>()
    for w in wins {
        AXUIElementSetMessagingTimeout(w, 0.3)
        var m: CFTypeRef?
        guard AXUIElementCopyAttributeValue(w, kAXMinimizedAttribute as CFString, &m) == .success, (m as? Bool) == true,
              let id = Spaces.windowID(of: w) else { continue }
        out.insert(id)
    }
    return out
}

/// The Mac's desktops (Spaces), read through SkyLight: macOS has no public way.
enum Spaces {
    private typealias ConnFn = @convention(c) () -> Int32
    private typealias OfWindowsFn = @convention(c) (Int32, Int32, CFArray) -> Unmanaged<CFArray>?
    private typealias DisplaysFn = @convention(c) (Int32) -> Unmanaged<CFArray>?
    private typealias ListFn = @convention(c) (Int32, UInt32, CFArray, UInt32, UnsafeMutablePointer<UInt64>, UnsafeMutablePointer<UInt64>) -> Unmanaged<CFArray>?
    private typealias AXWindowFn = @convention(c) (AXUIElement, UnsafeMutablePointer<UInt32>) -> AXError
    private typealias PSNFn = @convention(c) (pid_t, UnsafeMutablePointer<UInt64>) -> OSStatus
    private typealias FrontFn = @convention(c) (UnsafeMutablePointer<UInt64>, UInt32, UInt32) -> CGError

    private static let sky = dlopen("/System/Library/PrivateFrameworks/SkyLight.framework/SkyLight", RTLD_NOW)
    private static let services = dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", RTLD_NOW)
    private static func fn<T>(_ lib: UnsafeMutableRawPointer?, _ name: String, _: T.Type) -> T? {
        guard let lib, let p = dlsym(lib, name) else { return nil }
        return unsafeBitCast(p, to: T.self)
    }
    private static let conn: Int32? = fn(sky, "CGSMainConnectionID", ConnFn.self)?()
    private static let ofWindows = fn(sky, "CGSCopySpacesForWindows", OfWindowsFn.self)
    private static let displays = fn(sky, "CGSCopyManagedDisplaySpaces", DisplaysFn.self)
    private static let axWindow = fn(services, "_AXUIElementGetWindow", AXWindowFn.self)
    private static let psnOf = fn(services, "GetProcessForPID", PSNFn.self)
    private static let setFront = fn(sky, "_SLPSSetFrontProcessWithOptions", FrontFn.self)

    static var available: Bool { conn != nil && ofWindows != nil && displays != nil }

    /// The Spaces a window is on; none for a closed one.
    static func of(_ wid: UInt32) -> Set<UInt64> {
        guard let conn, let ofWindows, let ids = ofWindows(conn, 7, [NSNumber(value: wid)] as CFArray)?.takeRetainedValue() as? [NSNumber] else { return [] }
        return Set(ids.map(\.uint64Value))
    }

    /// Each display's Spaces in order, and the one it shows.
    static func perDisplay() -> [(all: [UInt64], current: UInt64)] {
        guard let conn, let displays, let list = displays(conn)?.takeRetainedValue() as? [[String: Any]] else { return [] }
        return list.compactMap { d in
            func id(_ s: [String: Any]) -> UInt64? { (s["id64"] as? NSNumber ?? s["ManagedSpaceID"] as? NSNumber)?.uint64Value }
            guard let cur = (d["Current Space"] as? [String: Any]).flatMap(id) else { return nil }
            return ((d["Spaces"] as? [[String: Any]] ?? []).compactMap(id), cur)
        }
    }

    /// The windows shown on the Spaces no display shows now: not the minimized and closed ones.
    static func shownElsewhere() -> Set<UInt32> {
        guard let conn, let list = fn(sky, "CGSCopyWindowsWithOptionsAndTags", ListFn.self) else { return [] }
        let per = perDisplay()
        let others = Set(per.flatMap(\.all)).subtracting(per.map(\.current))
        guard !others.isEmpty else { return [] }
        var set: UInt64 = 0, clear: UInt64 = 0
        let ids = list(conn, 0, others.map { NSNumber(value: $0) } as CFArray, 2, &set, &clear)?.takeRetainedValue() as? [NSNumber] ?? []
        return Set(ids.map(\.uint32Value))
    }

    static func current() -> Set<UInt64> { Set(perDisplay().map(\.current)) }

    static func windowID(of w: AXUIElement) -> UInt32? {
        var id: UInt32 = 0
        guard let axWindow, axWindow(w, &id) == .success, id != 0 else { return nil }
        return id
    }

    /// Whether a window is on a Space no display shows now.
    static func elsewhere(_ wid: UInt32) -> Bool {
        guard available else { return false }
        let on = of(wid), cur = current()
        return !on.isEmpty && !cur.isEmpty && on.isDisjoint(with: cur)
    }

    /// Brings one window's app to the front by that window, and the Mac to its Space.
    static func goTo(_ wid: UInt32, pid: pid_t) {
        var psn: UInt64 = 0
        if let psnOf, let setFront, psnOf(pid, &psn) == 0 { _ = setFront(&psn, wid, 0x200) } // as a click on the window would
        // macOS stays where it is when the app has a window here too: walk to the window's Space.
        for _ in 0..<15 { // each display holds at most 16 Spaces
            for _ in 0..<10 where elsewhere(wid) { usleep(20_000) }
            let on = of(wid)
            guard elsewhere(wid), let d = perDisplay().first(where: { !on.isDisjoint(with: $0.all) }),
                  let from = d.all.firstIndex(of: d.current), let to = d.all.firstIndex(where: on.contains) else { return }
            guard step(to < from ? -1 : 1) else { return }
        }
    }

    /// One desktop to the left or right with ⌃← and ⌃→, macOS's own shortcuts: the public way there
    /// is. False when nothing changed (the shortcut is off on this Mac).
    static func step(_ way: Int) -> Bool {
        // A real arrow key has the fn flag, which the shortcut wants.
        let flags: CGEventFlags = [.maskControl, .maskSecondaryFn, .maskNumericPad]
        let code: CGKeyCode = way < 0 ? 123 : 124
        let was = perDisplay().map(\.current)
        postKeyEvent(pid: 0, toPIDOnly: false, code: code, down: true, isRepeat: false, flags: flags)
        postKeyEvent(pid: 0, toPIDOnly: false, code: code, down: false, isRepeat: false, flags: flags)
        for _ in 0..<60 {
            usleep(20_000)
            if perDisplay().map(\.current) != was { return true }
        }
        return false
    }
}

// Two monitors with one Space apiece have no adjacent desktop.
@_cdecl("ar_space_count")
public func ar_space_count() -> Int32 {
    Int32(Spaces.perDisplay().map { $0.all.count }.max() ?? 1)
}

/// 1-based index of the active Space on the primary/largest-space-count display.
@_cdecl("ar_current_space")
public func ar_current_space() -> Int32 {
    let per = Spaces.perDisplay()
    guard let best = per.max(by: { $0.all.count < $1.all.count }),
          let idx = best.all.firstIndex(of: best.current) else { return 1 }
    return Int32(idx + 1)
}

/// Short per-Space summary (up to 2 frontmost app names on each Space), JSON string array.
@_cdecl("ar_space_names_json")
public func ar_space_names_json() -> UnsafeMutablePointer<CChar>? {
    autoreleasepool { spaceNamesJSON() }
}

private func spaceNamesJSON() -> UnsafeMutablePointer<CChar>? {
    let per = Spaces.perDisplay()
    guard let best = per.max(by: { $0.all.count < $1.all.count }), !best.all.isEmpty else {
        return allocCString("[]")
    }
    let spaceSet = Set(best.all)
    let elsewhereShown = Spaces.shownElsewhere()
    let apps = Dictionary(uniqueKeysWithValues: NSWorkspace.shared.runningApplications.map { ($0.processIdentifier, $0) })
    let list = CGWindowListCopyWindowInfo([.excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
    var bySpace: [UInt64: [String]] = [:]
    for entry in list {
        guard (entry[kCGWindowLayer as String] as? Int) == 0,
              ((entry[kCGWindowAlpha as String] as? Double) ?? 1) > 0.05,
              let wid = entry[kCGWindowNumber as String] as? UInt32,
              let pid = (entry[kCGWindowOwnerPID as String] as? Int).map({ pid_t($0) }), pid != getpid(),
              let app = apps[pid], app.activationPolicy == .regular,
              app.bundleIdentifier != "com.snowremote.app", app.bundleIdentifier != "dev.anyremote.app",
              let dict = entry[kCGWindowBounds as String] as? NSDictionary else { continue }
        var rect = CGRect.zero
        guard CGRectMakeWithDictionaryRepresentation(dict, &rect), rect.width >= 200, rect.height >= 150 else { continue }
        let on = Spaces.of(wid).intersection(spaceSet)
        guard !on.isEmpty else { continue }
        let isOnCurrent = on.contains(best.current)
        if !isOnCurrent && !elsewhereShown.contains(wid) { continue }
        let name = (entry[kCGWindowOwnerName as String] as? String) ?? app.localizedName ?? ""
        guard !name.isEmpty else { continue }
        for sid in on {
            var arr = bySpace[sid] ?? []
            if arr.count < 2 && !arr.contains(name) {
                arr.append(name)
                bySpace[sid] = arr
            }
        }
    }
    let out = best.all.map { (bySpace[$0] ?? []).joined(separator: "、") }
    let data = (try? JSONSerialization.data(withJSONObject: out)) ?? Data("[]".utf8)
    return allocCString(String(decoding: data, as: UTF8.self))
}

/// Jumps directly to a 1-based virtual desktop index.
/// 0 done, 1 out of range, -1 nothing changed (shortcut disabled).
@_cdecl("ar_switch_space_to")
public func ar_switch_space_to(_ target: Int32) -> Int32 {
    let targetIdx = Int(target) - 1
    guard targetIdx >= 0 else { return 1 }
    let per = Spaces.perDisplay()
    guard let best = per.max(by: { $0.all.count < $1.all.count }),
          best.all.indices.contains(targetIdx),
          let curIdx = best.all.firstIndex(of: best.current) else { return 1 }
    let delta = targetIdx - curIdx
    if delta == 0 { return 0 }
    let step = delta > 0 ? 1 : -1
    for _ in 0..<abs(delta) {
        if !Spaces.step(step) { return -1 }
    }
    return 0
}

/// Goes to the desktop on the left (-1) or right (1), or shows all windows (0, Mission Control).
/// 0 done, 1 there is no desktop that way, -1 nothing changed (the shortcut is off on this Mac).
@_cdecl("ar_switch_space")
public func ar_switch_space(_ way: Int32) -> Int32 {
    if way == 0 {
        let url = URL(fileURLWithPath: "/System/Applications/Mission Control.app")
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/open")
        p.arguments = [url.path]
        do { try p.run() } catch { return -1 }
        return 0
    }
    let before = Spaces.perDisplay()
    if !before.isEmpty, !before.contains(where: { d in
        guard let i = d.all.firstIndex(of: d.current) else { return true }
        return d.all.indices.contains(i + Int(way))
    }) { return 1 }
    return Spaces.step(Int(way)) ? 0 : -1
}

/// The apps installed on this Mac: [{bundle_id, name, path}].
@_cdecl("ar_list_apps_json")
public func ar_list_apps_json() -> UnsafeMutablePointer<CChar>? {
    autoreleasepool { listAppsJSON() }
}

private func listAppsJSON() -> UnsafeMutablePointer<CChar>? {
    let fm = FileManager.default
    var out: [[String: String]] = []
    var seen = Set<String>()
    func add(_ path: String) {
        guard let info = NSDictionary(contentsOfFile: path + "/Contents/Info.plist"),
              let id = info["CFBundleIdentifier"] as? String, !id.isEmpty,
              id.lowercased() != "com.snowremote.app", id.lowercased() != "dev.anyremote.app" else { return }
        func on(_ k: String) -> Bool { (info[k] as? NSNumber)?.boolValue ?? ((info[k] as? String).map { $0 == "1" || $0.lowercased() == "true" || $0 == "YES" } ?? false) }
        // Menu bar apps (LSUIElement), including Tailscale, can open ordinary
        // windows. Only background-only bundles are ineligible to present UI.
        guard !on("LSBackgroundOnly"), seen.insert(id.lowercased()).inserted else { return }
        var name = fm.displayName(atPath: path)
        if name.hasSuffix(".app") { name = String(name.dropLast(4)) }
        out.append(["bundle_id": id, "name": name, "path": path])
    }
    func scan(_ dir: String, deeper: Bool) {
        for f in (try? fm.contentsOfDirectory(atPath: dir)) ?? [] where !f.hasPrefix(".") {
            let p = dir + "/" + f
            if f.hasSuffix(".app") { add(p) } else if deeper {
                var isDir: ObjCBool = false
                if fm.fileExists(atPath: p, isDirectory: &isDir), isDir.boolValue { scan(p, deeper: false) }
            }
        }
    }
    add("/System/Library/CoreServices/Finder.app")
    for d in ["/Applications", NSHomeDirectory() + "/Applications", "/System/Applications"] { scan(d, deeper: true) }
    let data = (try? JSONSerialization.data(withJSONObject: out)) ?? Data("[]".utf8)
    return allocCString(String(decoding: data, as: UTF8.self))
}

@_cdecl("ar_focus_window")
public func ar_focus_window(_ windowID: UInt32) -> Int32 {
    guard let info = findWindowBoundsAndPID(windowID: windowID) else { return -1 }
    unminimizeAndFocusWindow(windowID: windowID, pid: info.pid, activate: true)
    return 0
}

/// Presses a window's own close button. Only the window with this very number: the one nearest its
/// bounds could be another, with someone's work in it.
@_cdecl("ar_close_window")
public func ar_close_window(_ windowID: UInt32) -> Int32 {
    guard displayIDOfStream(windowID) == nil, let info = findWindowBoundsAndPID(windowID: windowID), info.pid > 0 else { return -1 }
    let app = AXUIElementCreateApplication(info.pid)
    func find() -> AXUIElement? {
        var val: CFTypeRef?
        guard AXUIElementCopyAttributeValue(app, kAXWindowsAttribute as CFString, &val) == .success, let list = val as? [AXUIElement] else { return nil }
        return list.first { Spaces.windowID(of: $0) == windowID }
    }
    var win = find()
    if win == nil, Spaces.elsewhere(windowID) { // an app lists the windows of the desktop that shows
        unminimizeAndFocusWindow(windowID: windowID, pid: info.pid, activate: true)
        win = find()
    }
    guard let win else { return -2 }
    var button: CFTypeRef?
    guard AXUIElementCopyAttributeValue(win, kAXCloseButtonAttribute as CFString, &button) == .success,
          let button, CFGetTypeID(button) == AXUIElementGetTypeID() else { return -3 }
    return AXUIElementPerformAction(button as! AXUIElement, kAXPressAction as CFString) == .success ? 0 : -4
}

/// The windows sized or moved from a device, by number, to give them their size back on whatever
/// desktop they are by then: an app only lists the windows of the desktop that shows.
private let sizedWindowsLock = NSLock()
private var sizedWindows: [UInt32: AXUIElement] = [:]

/// The app's window with this number, for changing its size or place. Not the one nearest its bounds,
/// as long as the app's windows have numbers: with this one on another desktop, that is another
/// window of the app.
private func sizableWindow(_ windowID: UInt32, pid: pid_t, bounds: CGRect) -> AXUIElement? {
    let app = AXUIElementCreateApplication(pid)
    var val: CFTypeRef?
    let listed = AXUIElementCopyAttributeValue(app, kAXWindowsAttribute as CFString, &val) == .success ? val as? [AXUIElement] ?? [] : []
    let ids = listed.map { Spaces.windowID(of: $0) }
    sizedWindowsLock.lock()
    defer { sizedWindowsLock.unlock() }
    if let i = ids.firstIndex(of: windowID) {
        if sizedWindows.count > 200 { sizedWindows.removeAll() }
        sizedWindows[windowID] = listed[i]
        return listed[i]
    }
    if let known = sizedWindows[windowID] {
        if Spaces.windowID(of: known) == windowID { return known }
        sizedWindows[windowID] = nil // closed
    }
    return ids.contains { $0 != nil } ? nil : matchAXWindow(appElem: app, targetBounds: bounds)
}

@_cdecl("ar_resize_window")
public func ar_resize_window(_ windowID: UInt32, _ width: Double, _ height: Double) -> Int32 {
    guard let info = findWindowBoundsAndPID(windowID: windowID), info.pid > 0 else { return -1 }
    guard let axWin = sizableWindow(windowID, pid: info.pid, bounds: info.bounds) else { return -2 }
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
    // Nor past the top of the Dock: still short, it goes up by what is missing. Back down when that
    // doesn't help: the app itself won't have it taller.
    if let now = axFrame(axWin), newSize.height - now.height > 2, let disp = displayBounds(containing: now), now.minY > disp.minY {
        func move(_ y: CGFloat) {
            var pos = CGPoint(x: now.minX, y: y)
            if let p = AXValueCreate(.cgPoint, &pos) { AXUIElementSetAttributeValue(axWin, kAXPositionAttribute as CFString, p) }
        }
        move(max(disp.minY, now.minY - (newSize.height - now.height)))
        AXUIElementSetAttributeValue(axWin, kAXSizeAttribute as CFString, axVal)
        if let after = axFrame(axWin), after.height <= now.height + 2 { move(now.minY) }
    }
    return 0
}

/// Moves a window's top-left corner (global, top-left-origin coordinates) back where it was.
@_cdecl("ar_move_window")
public func ar_move_window(_ windowID: UInt32, _ x: Double, _ y: Double) -> Int32 {
    guard let info = findWindowBoundsAndPID(windowID: windowID), info.pid > 0 else { return -1 }
    guard let axWin = sizableWindow(windowID, pid: info.pid, bounds: info.bounds) else { return -2 }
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
    autoreleasepool { injectInputJSON(cJson) }
}

private func injectInputJSON(_ cJson: UnsafePointer<CChar>?) -> Int32 {
    guard let cJson = cJson else { return -1 }
    let str = String(cString: cJson)
    guard let data = str.data(using: .utf8),
          let ev = try? JSONDecoder().decode(NativeInputEvent.self, from: data) else {
        return -2
    }

    let needPID = ev.kind != "mouse_move" && ev.kind != "mouse_drag" && ev.kind != "mouse_up" && ev.kind != "mouse_scroll"
    guard let winInfo = findWindowBoundsAndPID(windowID: ev.window_id, needPID: needPID) else {
        return -3
    }

    LocalUse.injected()
    // Input always comes from another device: the host refuses a connection from itself. So
    // SnowRemote being the frontmost app here (just launched, say) must not change anything: the
    // target window is raised and the events go to the screen, or clicks would land on SnowRemote.
    let localSelfActive = false

    let rx = min(1.0, max(0.0, ev.rx ?? 0.5))
    let ry = min(1.0, max(0.0, ev.ry ?? 0.5))
    let pt = CGPoint(
        x: winInfo.bounds.origin.x + CGFloat(rx) * winInfo.bounds.size.width,
        y: winInfo.bounds.origin.y + CGFloat(ry) * winInfo.bounds.size.height
    )

    let src = sharedHIDEventSource ?? CGEventSource(stateID: .hidSystemState)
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
        if displayIDOfStream(ev.window_id) != nil, PhoneScreen.shared.slide(at: pt, dx: CGFloat(dx), dy: CGFloat(dy)) { return 0 }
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
            // A one-shot shortcut has no separate modifier release from the client.
            postKeyEvent(pid: winInfo.pid, toPIDOnly: localSelfActive, code: keyCode, down: false, isRepeat: false, flags: [])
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
        if fitW > 0 && fitH > 0 {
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

/// Call before the process ends: see PhoneScreen.settleNow.
@_cdecl("ar_settle_displays")
public func ar_settle_displays() { PhoneScreen.shared.settleNow() }

/// 1 when a stream of this whole display through a phone-shaped screen can start at once: the screen
/// is still there from before. Otherwise it is made first, which takes the Mac seconds.
/// 1 while the phone's screen is being made or its windows put in place.
/// Whether there is no such window any more; one that is minimized or on another desktop is there.
@_cdecl("ar_window_gone")
public func ar_window_gone(_ windowID: UInt32) -> Int32 {
    var id = UnsafeRawPointer(bitPattern: UInt(windowID))
    guard let ids = CFArrayCreate(nil, &id, 1, nil), let list = CGWindowListCreateDescriptionFromArray(ids) as? [[String: Any]] else { return 0 }
    return list.isEmpty ? 1 : 0
}

@_cdecl("ar_phone_screen_arranging")
public func ar_phone_screen_arranging() -> Int32 { PhoneScreen.shared.arranging ? 1 : 0 }

@_cdecl("ar_phone_screen_ready")
public func ar_phone_screen_ready(_ windowID: UInt32) -> Int32 {
    guard let d = displayIDOfStream(windowID) else { return 0 }
    return PhoneScreen.shared.shownNow?.physical == d ? 1 : 0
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

/// The network to the device has room for a much higher bitrate, or no longer does.
@_cdecl("ar_stream_set_boost")
public func ar_stream_set_boost(_ handle: UInt64, _ on: Int32) {
    sessionsLock.lock()
    let sess = sessions[handle]
    sessionsLock.unlock()
    sess?.setBoost(on != 0)
}

/// How often this Mac's fastest screen refreshes, for showing another computer's.
@_cdecl("ar_max_screen_hz")
public func ar_max_screen_hz() -> Int32 {
    var ids = [CGDirectDisplayID](repeating: 0, count: 16)
    var count: UInt32 = 0
    guard CGGetActiveDisplayList(16, &ids, &count) == .success else { return 60 }
    let hz = ids.prefix(Int(count)).compactMap { CGDisplayCopyDisplayMode($0)?.refreshRate }.max() ?? 0
    return hz > 0 ? Int32(hz.rounded()) : 60
}

/// How often a phone-shaped screen made or reshaped from now on should refresh.
@_cdecl("ar_phone_screen_hz")
public func ar_phone_screen_hz(_ hz: Int32) { PhoneScreen.shared.wantHz = hz > 60 ? 120 : 60 }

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
    stopCapture(handle, restoreNow: false, grace: 10)
}

@_cdecl("ar_stream_stop_now")
public func ar_stream_stop_now(_ handle: UInt64) {
    stopCapture(handle, restoreNow: true, grace: 0)
}

@_cdecl("ar_stream_stop_away")
public func ar_stream_stop_away(_ handle: UInt64) {
    stopCapture(handle, restoreNow: false, grace: 300)
}

private func stopCapture(_ handle: UInt64, restoreNow: Bool, grace: Double) {
    sessionsLock.lock()
    let sess = sessions.removeValue(forKey: handle)
    sessionsLock.unlock()
    sess?.stop(restoreNow: restoreNow, grace: grace)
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
private var axEnabledPIDs = [pid_t: CFAbsoluteTime]() // when each was asked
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

/// The text box the focused element f is, or is in.
private func textBox(around f: AXUIElement) -> AXUIElement? {
    var el = f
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
    return box
}

/// Whether typing into windowID (or a whole display: whatever is in front) goes into a text box
/// now: 1 yes, 0 no, 2 it's a password box, -1 can't tell.
@_cdecl("ar_typing_target")
public func ar_typing_target(_ windowID: UInt32) -> Int32 {
    autoreleasepool { typingTarget(windowID) }
}

private func typingTarget(_ windowID: UInt32) -> Int32 {
    guard AXIsProcessTrusted() else { return -1 }
    let pid: pid_t
    var bounds: CGRect?
    if displayIDOfStream(windowID) != nil {
        guard let front = NSWorkspace.shared.frontmostApplication else { return -1 }
        pid = front.processIdentifier
    } else {
        guard let info = findWindowBoundsAndPID(windowID: windowID), info.pid > 0 else { return -1 }
        pid = info.pid
        bounds = info.bounds
    }
    if isVSCodeFamily(pid) { return -1 }
    let app = AXUIElementCreateApplication(pid)
    AXUIElementSetMessagingTimeout(app, 0.3)
    enableAppAX(pid, app)
    let customCanvas = isCustomCanvasApp(pid) || isWebBrowserApp(pid)
    var focused: CFTypeRef?
    let err = AXUIElementCopyAttributeValue(app, kAXFocusedUIElementAttribute as CFString, &focused)
    if err == .cannotComplete || err == .apiDisabled || err == .notImplemented { return -1 }
    guard err == .success, let f = focused, CFGetTypeID(f) == AXUIElementGetTypeID() else {
        return customCanvas || axStillBuilding(pid) ? -1 : 0
    }
    let el = f as! AXUIElement
    if let bounds {
        // The app may be typing in another of its windows.
        guard let want = matchAXWindow(appElem: app, targetBounds: bounds) else { return -1 }
        var win: CFTypeRef?
        if AXUIElementCopyAttributeValue(el, kAXWindowAttribute as CFString, &win) == .success, let win, !CFEqual(win, want) { return 0 }
    }
    guard let box = textBox(around: el) else { return customCanvas ? -1 : 0 }
    return axString(box, kAXSubroleAttribute as String) == (kAXSecureTextFieldSubrole as String) ? 2 : 1
}

/// Whether the phone's click at (rx, ry) of windowID went into a text box: 1 yes, 0 no, -1 can't
/// tell (yet). The focused element must be a text box and the click inside it: many apps keep their
/// input box focused while you click elsewhere. Apps that don't show their text boxes go by the
/// pointer, which the click left there.
@_cdecl("ar_focused_text_input")
public func ar_focused_text_input(_ windowID: UInt32, _ rx: Double, _ ry: Double) -> Int32 {
    autoreleasepool { focusedTextInput(windowID, rx, ry) }
}

private func focusedTextInput(_ windowID: UInt32, _ rx: Double, _ ry: Double) -> Int32 {
    guard AXIsProcessTrusted(), let info = findWindowBoundsAndPID(windowID: windowID), info.pid > 0 else { return -1 }
    let app = AXUIElementCreateApplication(info.pid)
    AXUIElementSetMessagingTimeout(app, 0.3)
    if isVSCodeFamily(info.pid) { return pointerIsIBeam() ? 1 : 0 }
    enableAppAX(info.pid, app)
    let none: Int32 = (isCustomCanvasApp(info.pid) || isWebBrowserApp(info.pid)) && pointerIsIBeam() ? 1 : (axStillBuilding(info.pid) ? -1 : 0)
    var focused: CFTypeRef?
    guard AXUIElementCopyAttributeValue(app, kAXFocusedUIElementAttribute as CFString, &focused) == .success,
          let f = focused, CFGetTypeID(f) == AXUIElementGetTypeID() else { return none }
    let box = textBox(around: f as! AXUIElement)
    guard let box, let frame = axFrame(box) else { return none }
    let pt = CGPoint(x: info.bounds.minX + info.bounds.width * rx, y: info.bounds.minY + info.bounds.height * ry)
    return frame.insetBy(dx: -6, dy: -6).contains(pt) ? 1 : 0
}

/// Whether the pointer on the screen is the one shown over text. It is recognised by its size and
/// hot spot: the picture itself comes back drawn differently.
private func pointerIsIBeam() -> Bool {
    guard let now = NSCursor.currentSystem else { return false }
    let beam = NSCursor.iBeam
    return beam.image.size.width > 0 && now.image.size == beam.image.size && now.hotSpot == beam.hotSpot
}

/// The window server's count of pointer changes, or nil where the system no longer tells.
private let pointerSeed: (@convention(c) () -> Int32)? = {
    guard let all = dlopen(nil, RTLD_NOW),
          let f = dlsym(all, "CGSCurrentCursorSeed") ?? dlsym(all, "SLSCurrentCursorSeed") else { return nil }
    return unsafeBitCast(f, to: (@convention(c) () -> Int32).self)
}()

/// The mouse pointer's picture as PNG (free with ar_free_buffer), its size and hot spot in points.
/// Nil when there is none, or, with outSeed equal to last, when it is still the one of that call.
@_cdecl("ar_pointer_shape")
public func ar_pointer_shape(
    _ last: Int32,
    _ outSeed: UnsafeMutablePointer<Int32>?,
    _ outW: UnsafeMutablePointer<Double>?,
    _ outH: UnsafeMutablePointer<Double>?,
    _ outX: UnsafeMutablePointer<Double>?,
    _ outY: UnsafeMutablePointer<Double>?,
    _ outLen: UnsafeMutablePointer<Int32>?
) -> UnsafeMutableRawPointer? {
    autoreleasepool {
        let seed = pointerSeed?() ?? 0 // before the picture: a change in between is seen next time
        outSeed?.pointee = seed
        if seed != 0, seed == last { return nil }
        outSeed?.pointee = 0
        guard let now = NSCursor.currentSystem else { return nil }
        let size = now.image.size
        guard size.width >= 1, size.height >= 1, size.width <= 512, size.height <= 512 else { return nil }
        // Three pixels a point, as sharp as phones show; fewer for a pointer made huge.
        let scale = min(3, 256 / max(size.width, size.height))
        let w = Int((size.width * scale).rounded(.up)), h = Int((size.height * scale).rounded(.up))
        var rect = NSRect(x: 0, y: 0, width: w, height: h)
        guard let cg = now.image.cgImage(forProposedRect: &rect, context: nil, hints: nil),
              let ctx = CGContext(data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: 0,
                                  space: CGColorSpace(name: CGColorSpace.sRGB) ?? CGColorSpaceCreateDeviceRGB(),
                                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return nil }
        ctx.interpolationQuality = .high
        ctx.draw(cg, in: CGRect(x: 0, y: 0, width: w, height: h))
        let png = NSMutableData()
        guard let out = ctx.makeImage(),
              let dest = CGImageDestinationCreateWithData(png as CFMutableData, "public.png" as CFString, 1, nil) else { return nil }
        CGImageDestinationAddImage(dest, out, nil)
        guard CGImageDestinationFinalize(dest), png.length > 0, let buf = malloc(png.length) else { return nil }
        memcpy(buf, png.bytes, png.length)
        outSeed?.pointee = seed
        outW?.pointee = Double(size.width)
        outH?.pointee = Double(size.height)
        outX?.pointee = Double(now.hotSpot.x)
        outY?.pointee = Double(now.hotSpot.y)
        outLen?.pointee = Int32(png.length)
        return buf
    }
}

/// Whether pid was asked for its accessibility tree so lately that it may still be building it
/// (Antigravity took one to four seconds).
private func axStillBuilding(_ pid: pid_t) -> Bool {
    axEnabledLock.lock()
    defer { axEnabledLock.unlock() }
    guard let at = axEnabledPIDs[pid] else { return false }
    return CFAbsoluteTimeGetCurrent() - at < 5
}

/// Editors built on VS Code take an accessibility client for a screen reader: they offer (or switch
/// to) "Screen Reader Optimized" mode, which changes how the editor behaves. Leave them alone.
private func isVSCodeFamily(_ pid: pid_t) -> Bool {
    guard let running = NSRunningApplication(processIdentifier: pid), let id = running.bundleIdentifier?.lowercased() else { return false }
    // Antigravity was such an editor; since 2.0 the app of that name is an ordinary one.
    if id == "com.google.antigravity", let app = running.bundleURL {
        return FileManager.default.fileExists(atPath: app.appendingPathComponent("Contents/Resources/app/product.json").path)
    }
    let family = ["com.microsoft.vscode", "com.exafunction.windsurf", "com.todesktop.230313mzl4w4u92", "com.google.antigravity",
                  "com.trae.", "cn.trae.", "dev.kiro.", "qoder", "codebuddy", "com.vscodium"]
    return family.contains { id.hasPrefix($0) || id.contains($0) }
}

private func enableAppAX(_ pid: pid_t, _ app: AXUIElement) {
    if isVSCodeFamily(pid) { return }
    axEnabledLock.lock()
    let first = axEnabledPIDs[pid] == nil
    if first { axEnabledPIDs[pid] = CFAbsoluteTimeGetCurrent() }
    axEnabledLock.unlock()
    if first {
        AXUIElementSetAttributeValue(app, "AXManualAccessibility" as CFString, kCFBooleanTrue)
        usleep(120_000)
    }
}

/// Apps that render their entire interface on a GPU canvas (GPUI, Metal, or custom desktop shell)
/// without exposing standard Cocoa AXTextField/AXTextArea elements for their AI prompt box.
private func isCustomCanvasApp(_ pid: pid_t) -> Bool {
    guard let id = NSRunningApplication(processIdentifier: pid)?.bundleIdentifier?.lowercased() else { return false }
    let custom = ["com.openai.codex", "dev.zed.", "dev.warp."]
    return custom.contains { id.hasPrefix($0) || id.contains($0) }
}

private func isWebBrowserApp(_ pid: pid_t) -> Bool {
    guard let id = NSRunningApplication(processIdentifier: pid)?.bundleIdentifier?.lowercased() else { return false }
    let browsers = [
        "com.google.chrome", "org.chromium.chromium", "com.microsoft.edgemac",
        "com.brave.browser", "company.thebrowser.browser", "com.apple.safari",
        "org.mozilla.firefox", "com.operasoftware.opera", "com.vivaldi.vivaldi",
    ]
    return browsers.contains { id.hasPrefix($0) }
}

// What an AI app shows while it works, or while it waits for a yes/no. Labels are compared after
// dropping a shortcut hint such as "Stop (⌘⌫)" or "Cancel (Esc)".
private let aiWorkingLabels: Set<String> = ["stop", "stop generating", "stop response", "stop streaming", "stop agent",
                                            "stop run", "stop task", "stop execution", "cancel generation",
                                            "cancel request", "cancel run", "interrupt",
                                            "停止", "停止生成", "停止响应", "停止回答", "停止任务", "停止执行", "中断", "终止"]
private let aiApprovalLabels: Set<String> = ["allow", "allow once", "always allow", "allow for this chat", "allow tool",
                                             "deny", "approve", "approve once", "always approve", "reject", "run command",
                                             "允许", "允许一次", "始终允许", "允许运行", "拒绝", "批准", "确认执行"]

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
    // Host polling calls this repeatedly on Go threads. Drain both the
    // NSRunningApplication lookup and temporary objects from the AX tree.
    autoreleasepool { aiStatus(windowID) }
}

private func aiStatus(_ windowID: UInt32) -> Int32 {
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
    autoreleasepool { appIconPNG(path, size, outLen) }
}

private func appIconPNG(_ path: UnsafePointer<CChar>?, _ size: Int32, _ outLen: UnsafeMutablePointer<Int32>?) -> UnsafeMutableRawPointer? {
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

/// The main screen's desktop picture, scaled to at most maxWidth pixels wide, as JPEG: from the
/// picture's file, or, for wallpapers with no plain file (aerials, colors), a capture of the
/// desktop alone with no windows on it.
private func wallpaperJPEG(
    maxWidth: Int,
    _ outWidth: UnsafeMutablePointer<UInt32>?,
    _ outHeight: UnsafeMutablePointer<UInt32>?,
    _ outLen: UnsafeMutablePointer<Int32>?
) -> UnsafeMutableRawPointer? {
    var image: CGImage?
    // Not through the main queue: nothing runs it in snowremoted, and waiting on it would hang forever.
    if let screen = NSScreen.screens.first, let url = NSWorkspace.shared.desktopImageURL(for: screen),
       let src = CGImageSourceCreateWithURL(url as CFURL, nil) {
        image = CGImageSourceCreateThumbnailAtIndex(src, 0, [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceThumbnailMaxPixelSize: max(64, maxWidth),
            kCGImageSourceCreateThumbnailWithTransform: true,
        ] as CFDictionary)
    }
    if image == nil, #available(macOS 14.0, *) {
        // The desktop's own windows only (the wallpaper and its agent), on the main display.
        let sem = DispatchSemaphore(value: 0)
        var display: SCDisplay?
        var desk: [SCWindow] = []
        SCShareableContent.getExcludingDesktopWindows(false, onScreenWindowsOnly: true) { content, _ in
            display = content?.displays.first(where: { $0.displayID == CGMainDisplayID() })
            desk = content?.windows.filter {
                let b = $0.owningApplication?.bundleIdentifier ?? ""
                return b == "com.apple.wallpaper.agent" || (b == "com.apple.dock" && ($0.title ?? "").hasPrefix("Wallpaper"))
            } ?? []
            sem.signal()
        }
        if sem.wait(timeout: .now() + 3.0) == .timedOut { return nil }
        if let d = display, !desk.isEmpty {
            let cfg = SCStreamConfiguration()
            let scale = min(1.0, Double(max(64, maxWidth)) / Double(d.width * 2))
            cfg.width = max(32, Int(Double(d.width * 2) * scale))
            cfg.height = max(24, Int(Double(d.height * 2) * scale))
            cfg.showsCursor = false
            let shot = DispatchSemaphore(value: 0)
            SCScreenshotManager.captureImage(contentFilter: SCContentFilter(display: d, including: desk), configuration: cfg) { img, _ in
                image = img
                shot.signal()
            }
            if shot.wait(timeout: .now() + 3.0) == .timedOut { return nil }
        }
    }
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
    autoreleasepool { windowThumbnailJPEG(windowID, maxWidth, outWidth, outHeight, outLen) }
}

private func windowThumbnailJPEG(
    _ windowID: UInt32,
    _ maxWidth: Int32,
    _ outWidth: UnsafeMutablePointer<UInt32>?,
    _ outHeight: UnsafeMutablePointer<UInt32>?,
    _ outLen: UnsafeMutablePointer<Int32>?
) -> UnsafeMutableRawPointer? {
    if windowID == 0xFFFF_FFFF { // the main screen's desktop picture
        return wallpaperJPEG(maxWidth: Int(maxWidth), outWidth, outHeight, outLen)
    }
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

// MARK: - Power (电源)

/// Locks the screen at once, as Control-Command-Q does: 0 when done.
@_cdecl("ar_lock_screen")
public func ar_lock_screen() -> Int32 {
    guard let h = dlopen("/System/Library/PrivateFrameworks/login.framework/Versions/Current/login", RTLD_LAZY),
          let sym = dlsym(h, "SACLockScreenImmediate") else {
        setLastError("this macOS has no SACLockScreenImmediate")
        return -1
    }
    typealias Lock = @convention(c) () -> Int32
    return unsafeBitCast(sym, to: Lock.self)()
}

// MARK: - The computer's sound (远程声音)


/// Captures what the Mac plays (less SnowRemote's own sound) with ScreenCaptureKit and encodes it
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

// MARK: - Playing another computer's sound (远程声音, the Mac as the client)

/// Plays raw AAC-LC packets from the computer being controlled, decoded to PCM through a short
/// jitter buffer. Sound that falls behind is dropped rather than played late, so it stays with the
/// picture. The same as the iPhone app's AudioPlayer, without an audio session.
final class AudioPlayback: @unchecked Sendable {
    static let shared = AudioPlayback()
    private let queue = DispatchQueue(label: "anyremote.audio.play")
    private let engine = AVAudioEngine()
    private let node = AVAudioPlayerNode()
    private var converter: AVAudioConverter?
    private var aacFormat: AVAudioFormat?
    private var pcmFormat: AVAudioFormat?
    private var running = false
    private var queued = 0
    private var priming = true
    private var draining = false
    private(set) var decoded: Int64 = 0
    private let primeCount = 3
    private let maxQueued = 8
    private let drainTo = 4

    private var configObserver: NSObjectProtocol?

    init() {
        engine.attach(node)
        configObserver = NotificationCenter.default.addObserver(
            forName: .AVAudioEngineConfigurationChange,
            object: engine,
            queue: nil
        ) { [weak self] _ in
            guard let self else { return }
            self.queue.async {
                // Output device or sample rate changed (e.g. AirPods / Bluetooth / CoreAudio
                // driver): macOS stops the engine and invalidates the graph, so force a clean
                // re-setup on the next packet instead of getting stuck with queued buffers.
                self.node.stop()
                self.engine.stop()
                self.pcmFormat = nil
                self.aacFormat = nil
                self.converter = nil
                self.queued = 0
                self.priming = true
                self.draining = false
            }
        }
    }

    func start() {
        queue.async { [self] in
            guard !running else { return }
            running = true
            priming = true
            draining = false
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
            priming = true
            draining = false
        }
    }

    func stats() -> (Int64, Int32, Bool) {
        queue.sync { (decoded, Int32(queued), node.isPlaying) }
    }

    func push(sampleRate: Int, channels: Int, packet: Data) {
        queue.async { [self] in play(sampleRate: sampleRate, channels: channels, packet: packet) }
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
        draining = false
        return true
    }

    private func play(sampleRate: Int, channels: Int, packet: Data) {
        guard running, sampleRate > 0, channels > 0, !packet.isEmpty else { return }
        if pcmFormat?.sampleRate != Double(sampleRate) || pcmFormat?.channelCount != AVAudioChannelCount(channels) {
            guard setUp(sampleRate: Double(sampleRate), channels: AVAudioChannelCount(channels)) else { return }
        }
        guard let conv = converter, let aac = aacFormat, let pcm = pcmFormat else { return }
        if queued >= maxQueued { draining = true }
        if draining {
            if queued > drainTo {
                if !priming && !node.isPlaying { node.play() }
                return
            }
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
            do { try engine.start() } catch {
                NSLog("[audio] engine.start failed: %@", String(describing: error))
                return
            }
        }
        decoded += 1
        queued += 1
        node.scheduleBuffer(out, completionCallbackType: .dataPlayedBack) { [weak self] _ in
            guard let self else { return }
            self.queue.async {
                self.queued = max(0, self.queued - 1)
                if self.queued == 0, self.running {
                    self.node.pause() // ran dry: gather a few packets again before playing on
                    self.priming = true
                }
            }
        }
        if priming {
            if queued >= primeCount {
                priming = false
                node.play()
            }
        } else if !node.isPlaying {
            node.play()
        }
    }
}

@_cdecl("ar_audio_play_start")
public func ar_audio_play_start() { AudioPlayback.shared.start() }

@_cdecl("ar_audio_play_stop")
public func ar_audio_play_stop() { AudioPlayback.shared.stop() }

/// One AAC-LC packet of the other computer's sound; the bytes are copied.
@_cdecl("ar_audio_play_push")
public func ar_audio_play_push(_ sampleRate: Int32, _ channels: Int32, _ data: UnsafeRawPointer?, _ len: Int32) {
    guard let data, len > 0 else { return }
    AudioPlayback.shared.push(sampleRate: Int(sampleRate), channels: Int(channels), packet: Data(bytes: data, count: Int(len)))
}

/// Packets decoded so far, buffers waiting, and whether it is playing (1) or not (0).
@_cdecl("ar_audio_play_stats")
public func ar_audio_play_stats(_ outQueued: UnsafeMutablePointer<Int32>?, _ outPlaying: UnsafeMutablePointer<Int32>?) -> Int64 {
    let (d, q, p) = AudioPlayback.shared.stats()
    outQueued?.pointee = q
    outPlaying?.pointee = p ? 1 : 0
    return d
}

// MARK: - Video decoding (the Mac app showing another computer's HEVC/H.264 stream)

/// Decodes a window stream's pictures with VideoToolbox into NV12 (4:2:0, video range), which
/// the app's GPU shows without converting: far fewer bytes per picture than JPEG's, so the
/// stream keeps its frame rate on networks JPEG would choke.
private final class ARVideoDecoder {
    private var session: VTDecompressionSession?
    private var format: CMVideoFormatDescription?
    private var vps = Data(), sps = Data(), pps = Data()
    private var hevc = false
    private var bgra = false
    private(set) var hardware: Int32 = -1 // ar_vdec_hardware
    private var pendingImage: CVPixelBuffer?

    func reset() {
        if let s = session { VTDecompressionSessionInvalidate(s) }
        session = nil
        format = nil
        pendingImage = nil
    }

    private static func nalUnits(_ b: UnsafeBufferPointer<UInt8>) -> [Data] {
        var units: [Data] = []
        var i = 0, start = -1
        while i + 2 < b.count {
            if b[i] == 0, b[i + 1] == 0, b[i + 2] == 1 {
                if start >= 0 {
                    var end = i
                    if end > start, b[end - 1] == 0 { end -= 1 }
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
        let sets = (hevc ? [vps, sps, pps] : [sps, pps]).map { [UInt8]($0) }
        var keep: [UnsafeMutablePointer<UInt8>] = []
        var ptrs: [UnsafePointer<UInt8>] = []
        for d in sets {
            let m = UnsafeMutablePointer<UInt8>.allocate(capacity: max(d.count, 1))
            m.initialize(from: d, count: d.count)
            keep.append(m)
            ptrs.append(UnsafePointer(m))
        }
        defer { keep.forEach { $0.deallocate() } }
        let sizes = sets.map(\.count)
        let st: OSStatus
        if hevc {
            st = CMVideoFormatDescriptionCreateFromHEVCParameterSets(allocator: nil, parameterSetCount: ptrs.count,
                parameterSetPointers: ptrs, parameterSetSizes: sizes, nalUnitHeaderLength: 4, extensions: nil,
                formatDescriptionOut: &fmt)
        } else {
            st = CMVideoFormatDescriptionCreateFromH264ParameterSets(allocator: nil, parameterSetCount: ptrs.count,
                parameterSetPointers: ptrs, parameterSetSizes: sizes, nalUnitHeaderLength: 4, formatDescriptionOut: &fmt)
        }
        guard st == noErr, let fmt else { return false }
        let pixFmt = bgra ? kCVPixelFormatType_32BGRA : kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange
        let attrs = [kCVPixelBufferPixelFormatTypeKey: pixFmt] as CFDictionary
        var s: VTDecompressionSession?
        guard VTDecompressionSessionCreate(allocator: nil, formatDescription: fmt, decoderSpecification: nil,
                                           imageBufferAttributes: attrs, outputCallback: nil,
                                           decompressionSessionOut: &s) == noErr, let s else { return false }
        VTSessionSetProperty(s, key: kVTDecompressionPropertyKey_RealTime, value: kCFBooleanTrue)
        var hw: CFTypeRef?
        let told = VTSessionCopyProperty(s, key: kVTDecompressionPropertyKey_UsingHardwareAcceleratedVideoDecoder,
                                         allocator: nil, valueOut: &hw) == noErr
        hardware = told ? ((hw as? Bool) == true ? 1 : 0) : -1
        session = s
        format = fmt
        return true
    }

    private func decodeBuffer(_ b: UnsafeBufferPointer<UInt8>, hevc isHEVC: Bool, wantBGRA: Bool) -> (status: Int32, image: CVPixelBuffer?) {
        if b.isEmpty {
            if let img = pendingImage {
                pendingImage = nil
                return (1, img)
            }
            return (0, nil)
        }
        pendingImage = nil
        if isHEVC != hevc || wantBGRA != bgra {
            let modeOnly = isHEVC == hevc && wantBGRA != bgra
            hevc = isHEVC
            bgra = wantBGRA
            reset()
            if !modeOnly {
                vps = Data(); sps = Data(); pps = Data()
            } else if !sps.isEmpty && !pps.isEmpty && (!hevc || !vps.isEmpty) {
                guard makeSession() else { return (-1, nil) }
            }
        }
        var frame: [Data] = []
        var newVPS: Data?, newSPS: Data?, newPPS: Data?
        for n in Self.nalUnits(b) where !n.isEmpty {
            let h = n[n.startIndex]
            if hevc {
                switch (h >> 1) & 0x3f {
                case 32: newVPS = n
                case 33: newSPS = n
                case 34: newPPS = n
                case 0...31: frame.append(n)
                default: break
                }
            } else {
                switch h & 0x1f {
                case 7: newSPS = n
                case 8: newPPS = n
                case 1, 5: frame.append(n)
                default: break
                }
            }
        }
        if let newSPS, let newPPS, (!hevc || newVPS != nil),
           newSPS != sps || newPPS != pps || (newVPS ?? Data()) != vps || session == nil {
            sps = newSPS; pps = newPPS; vps = newVPS ?? Data()
            guard makeSession() else { return (-1, nil) }
        }
        guard let session, let format else { return (-1, nil) }
        if frame.isEmpty { return (0, nil) }
        var avcc = Data()
        for n in frame {
            var len = UInt32(n.count).bigEndian
            avcc.append(Data(bytes: &len, count: 4))
            avcc.append(n)
        }
        var block: CMBlockBuffer?
        guard CMBlockBufferCreateWithMemoryBlock(allocator: nil, memoryBlock: nil, blockLength: avcc.count,
                blockAllocator: nil, customBlockSource: nil, offsetToData: 0, dataLength: avcc.count, flags: 0,
                blockBufferOut: &block) == noErr, let block else { return (-1, nil) }
        guard avcc.withUnsafeBytes({ CMBlockBufferReplaceDataBytes(with: $0.baseAddress!, blockBuffer: block,
                offsetIntoDestination: 0, dataLength: avcc.count) }) == noErr else { return (-1, nil) }
        var sample: CMSampleBuffer?
        var size = avcc.count
        guard CMSampleBufferCreateReady(allocator: nil, dataBuffer: block, formatDescription: format, sampleCount: 1,
                sampleTimingEntryCount: 0, sampleTimingArray: nil, sampleSizeEntryCount: 1, sampleSizeArray: &size,
                sampleBufferOut: &sample) == noErr, let sample else { return (-1, nil) }
        var image: CVPixelBuffer?
        var failed = false
        let st = VTDecompressionSessionDecodeFrame(session, sampleBuffer: sample, flags: [], infoFlagsOut: nil) { status, _, buffer, _, _ in
            if status == noErr, let buffer { image = buffer } else { failed = true }
        }
        VTDecompressionSessionWaitForAsynchronousFrames(session)
        if st != noErr || failed {
            if st == kVTInvalidSessionErr { reset() }
            return (-1, nil)
        }
        guard let image else { return (0, nil) }
        return (1, image)
    }

    /// 1: a picture, copied into y/uv; 0: nothing to show; -1: failed (ask for a keyframe);
    /// -2: y/uv too small (info holds the size; call again with n=0 to copy the retained frame).
    func decode(_ b: UnsafeBufferPointer<UInt8>, hevc isHEVC: Bool, y: UnsafeMutablePointer<UInt8>, yCap: Int,
                uv: UnsafeMutablePointer<UInt8>, uvCap: Int, info: UnsafeMutablePointer<Int32>) -> Int32 {
        let (st, image) = decodeBuffer(b, hevc: isHEVC, wantBGRA: false)
        guard st == 1, let image else { return st }
        guard CVPixelBufferGetPlaneCount(image) >= 2 else { return 0 }
        let w = CVPixelBufferGetWidth(image), h = CVPixelBufferGetHeight(image)
        let cw = (w + 1) / 2, ch = (h + 1) / 2
        info[0] = Int32(w); info[1] = Int32(h); info[2] = Int32(w); info[3] = Int32(2 * cw)
        var matrix: Int32 = 1 // BT.709, as screen video is
        if let m = CVBufferCopyAttachment(image, kCVImageBufferYCbCrMatrixKey, nil) as? String,
           m == (kCVImageBufferYCbCrMatrix_ITU_R_601_4 as String) {
            matrix = 0
        }
        info[4] = 0
        info[5] = matrix
        if yCap < w * h || uvCap < 2 * cw * ch {
            pendingImage = image
            return -2
        }
        CVPixelBufferLockBaseAddress(image, .readOnly)
        defer { CVPixelBufferUnlockBaseAddress(image, .readOnly) }
        if let src = CVPixelBufferGetBaseAddressOfPlane(image, 0) {
            let stride = CVPixelBufferGetBytesPerRowOfPlane(image, 0)
            for r in 0..<h { memcpy(y + r * w, src + r * stride, w) }
        }
        if let src = CVPixelBufferGetBaseAddressOfPlane(image, 1) {
            let stride = CVPixelBufferGetBytesPerRowOfPlane(image, 1)
            for r in 0..<ch { memcpy(uv + r * 2 * cw, src + r * stride, 2 * cw) }
        }
        return 1
    }

    /// Full-chroma 4:4:4 RGBA decode path: preserves crisp colored Retina UI text and code syntax
    /// highlighting without 4:2:0 chroma subsampling blur.
    func decodeRGBA(_ b: UnsafeBufferPointer<UInt8>, hevc isHEVC: Bool,
                    rgba: UnsafeMutablePointer<UInt8>, rgbaCap: Int,
                    info: UnsafeMutablePointer<Int32>) -> Int32 {
        let (st, image) = decodeBuffer(b, hevc: isHEVC, wantBGRA: true)
        guard st == 1, let image else { return st }
        let w = CVPixelBufferGetWidth(image), h = CVPixelBufferGetHeight(image)
        info[0] = Int32(w)
        info[1] = Int32(h)
        if rgbaCap < w * h * 4 {
            pendingImage = image
            return -2
        }
        CVPixelBufferLockBaseAddress(image, .readOnly)
        defer { CVPixelBufferUnlockBaseAddress(image, .readOnly) }
        guard let base = CVPixelBufferGetBaseAddress(image) else { return -1 }
        var srcBuf = vImage_Buffer(
            data: base,
            height: vImagePixelCount(h),
            width: vImagePixelCount(w),
            rowBytes: CVPixelBufferGetBytesPerRow(image)
        )
        var dstBuf = vImage_Buffer(
            data: rgba,
            height: vImagePixelCount(h),
            width: vImagePixelCount(w),
            rowBytes: w * 4
        )
        let permuteBGRAtoRGBA: [UInt8] = [2, 1, 0, 3]
        guard vImagePermuteChannels_ARGB8888(&srcBuf, &dstBuf, permuteBGRAtoRGBA, vImage_Flags(kvImageNoFlags)) == kvImageNoError else {
            return -1
        }
        return 1
    }
}

/// The decoders by number, one for each window that shows a stream, made as they are first used.
private final class ARVideoDecoders {
    static let shared = ARVideoDecoders()
    private let lock = NSLock()
    private var all: [Int32: (ARVideoDecoder, NSLock)] = [:]

    /// Runs body with decoder id, which nothing else uses meanwhile; the others go on decoding.
    func with<T>(_ id: Int32, _ body: (ARVideoDecoder) -> T) -> T {
        lock.lock()
        let (decoder, own) = all[id] ?? (ARVideoDecoder(), NSLock())
        all[id] = (decoder, own)
        lock.unlock()
        own.lock()
        defer { own.unlock() }
        return body(decoder)
    }

    func free(_ id: Int32) {
        lock.lock()
        let gone = all.removeValue(forKey: id)
        lock.unlock()
        guard let (decoder, own) = gone else { return }
        own.lock()
        defer { own.unlock() }
        decoder.reset()
    }
}

@_cdecl("ar_vdec_decode")
public func ar_vdec_decode(_ id: Int32, _ data: UnsafePointer<UInt8>?, _ n: Int32, _ hevc: Int32,
                           _ y: UnsafeMutablePointer<UInt8>, _ yCap: Int32,
                           _ uv: UnsafeMutablePointer<UInt8>, _ uvCap: Int32,
                           _ info: UnsafeMutablePointer<Int32>) -> Int32 {
    let buf = (data != nil && n > 0) ? UnsafeBufferPointer(start: data, count: Int(n)) : UnsafeBufferPointer(start: nil, count: 0)
    return ARVideoDecoders.shared.with(id) {
        $0.decode(buf, hevc: hevc != 0, y: y, yCap: Int(yCap), uv: uv, uvCap: Int(uvCap), info: info)
    }
}

@_cdecl("ar_vdec_decode_rgba")
public func ar_vdec_decode_rgba(_ id: Int32, _ data: UnsafePointer<UInt8>?, _ n: Int32, _ hevc: Int32,
                                _ rgba: UnsafeMutablePointer<UInt8>, _ rgbaCap: Int32,
                                _ info: UnsafeMutablePointer<Int32>) -> Int32 {
    let buf = (data != nil && n > 0) ? UnsafeBufferPointer(start: data, count: Int(n)) : UnsafeBufferPointer(start: nil, count: 0)
    return ARVideoDecoders.shared.with(id) {
        $0.decodeRGBA(buf, hevc: hevc != 0, rgba: rgba, rgbaCap: Int(rgbaCap), info: info)
    }
}

/// 1: the last video was decoded by the chip; 0: in software; -1: none decoded yet.
@_cdecl("ar_vdec_hardware")
public func ar_vdec_hardware(_ id: Int32) -> Int32 {
    return ARVideoDecoders.shared.with(id) { $0.hardware }
}

@_cdecl("ar_vdec_reset")
public func ar_vdec_reset(_ id: Int32) {
    ARVideoDecoders.shared.with(id) { $0.reset() }
}

@_cdecl("ar_vdec_free")
public func ar_vdec_free(_ id: Int32) { ARVideoDecoders.shared.free(id) }

// MARK: - Skydive

// The floating composer belongs to a separate process. Work only with its
// named controls, even when the app underneath it has the keyboard focus.
private enum Skydive {
    static let chatID = "com.openai.codex"
    static let skyID = "com.openai.sky.dive"

    static func running(_ id: String) -> NSRunningApplication? {
        let apps = NSRunningApplication.runningApplications(withBundleIdentifier: id)
        return apps.count == 1 ? apps.first : nil
    }

    static func attr(_ element: AXUIElement, _ key: String) -> CFTypeRef? {
        var result: CFTypeRef?
        AXUIElementCopyAttributeValue(element, key as CFString, &result)
        return result
    }

    static func nodes(_ element: AXUIElement, _ key: String = "AXChildren") -> [AXUIElement] {
        attr(element, key) as? [AXUIElement] ?? []
    }

    static func find(_ roots: [AXUIElement], role: String, labels: Set<String>) -> AXUIElement? {
        var queue = roots, index = 0
        while index < min(queue.count, 1500) {
            let node = queue[index]
            index += 1
            if axString(node, "AXRole") == role {
                if ["AXDescription", "AXTitle"].contains(where: { labels.contains(axString(node, $0) ?? "") }) {
                    return node
                }
            } else {
                queue += nodes(node)
            }
        }
        return nil
    }

    static func press(_ item: AXUIElement) -> Bool {
        !isScreenLockedNow() && AXUIElementPerformAction(item, kAXPressAction as CFString) == .success
    }

    static func wait(_ seconds: Double, until ready: () -> Bool) -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + seconds
        repeat {
            if ready() { return true }
            usleep(80_000)
        } while ProcessInfo.processInfo.systemUptime < deadline
        return false
    }

    // ChatGPT starts Skydive with the signed-in account and workspace.
    static func launch() -> Bool {
        if running(chatID) == nil, let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: chatID) {
            NSWorkspace.shared.openApplication(at: url, configuration: .init(), completionHandler: nil)
        }
        guard wait(5, until: { running(chatID)?.isFinishedLaunching == true }),
              let chat = running(chatID) else { return false }
        let app = AXUIElementCreateApplication(chat.processIdentifier)
        AXUIElementSetMessagingTimeout(app, 0.35)
        enableAppAX(chat.processIdentifier, app)
        // Some ChatGPT builds expose the native window before the sidebar's
        // accessibility tree has loaded.
        AXUIElementSetAttributeValue(app, "AXEnhancedUserInterface" as CFString, kCFBooleanTrue)
        var button: AXUIElement?
        guard wait(10, until: {
            button = find(nodes(app, "AXWindows"), role: "AXButton",
                          labels: ["Open Skydive", "打开 Skydive", "開啟 Skydive"])
            return button != nil || running(skyID) != nil
        }) else { return false }
        if running(skyID) == nil {
            guard let button, press(button) else { return false }
        }
        return wait(6) { running(skyID)?.isFinishedLaunching == true }
    }

    static func menu(_ app: AXUIElement, _ labels: Set<String>) -> AXUIElement? {
        guard let bar = attr(app, "AXMenuBar"), CFGetTypeID(bar) == AXUIElementGetTypeID() else { return nil }
        for section in nodes(bar as! AXUIElement) {
            guard ["Session", "会话", "會話", "工作階段"].contains(axString(section, "AXTitle") ?? "") else { continue }
            for menu in nodes(section) {
                for item in nodes(menu) where labels.contains(axString(item, "AXTitle") ?? "") {
                    if attr(item, "AXEnabled") as? Bool == true { return item }
                }
            }
        }
        return nil
    }

    static func stopItem(_ app: AXUIElement) -> AXUIElement? {
        menu(app, ["Stop Skydive", "停止 Skydive"])
            ?? menu(app, ["Stop Skydive and Hide Composer", "停止 Skydive 并隐藏输入框"])
    }

    static func launcher(_ app: AXUIElement) -> [AXUIElement] {
        let windows = nodes(app, "AXWindows").filter { axString($0, "AXTitle") == "Skydive Launcher" }
        return windows.count == 1 ? windows : []
    }

    static func editor(_ app: AXUIElement) -> AXUIElement? {
        find(launcher(app), role: "AXTextArea", labels: ["Instructions", "指令", "说明", "說明"])
    }

    static func paused(_ app: AXUIElement) -> Bool {
        find(launcher(app), role: "AXButton", labels: ["Continue", "继续", "繼續"]) != nil
    }

    static func perform(_ action: String, _ text: String) -> String? {
        guard AXIsProcessTrusted() else { return "请在 Mac 的辅助功能中允许 SnowRemote" }
        guard !isScreenLockedNow() else { return "请先解锁 Mac" }
        if action == "open", running(skyID) == nil, !launch() {
            return "请在 ChatGPT 侧栏打开 Skydive，完成首次设置后再试"
        }
        guard let sky = running(skyID) else { return "未找到 Skydive，请先在 ChatGPT 中打开" }
        let pid = sky.processIdentifier
        let app = AXUIElementCreateApplication(pid)
        AXUIElementSetMessagingTimeout(app, 0.35)
        switch action {
        case "stop":
            // Working can appear almost a second before the Session menu
            // enables Stop. Wait for that item, but never press it twice.
            var stop: AXUIElement?
            guard wait(1.6, until: {
                stop = stopItem(app)
                return stop != nil
            }), let stop, press(stop) else {
                return "未找到可用的停止按钮，请查看桌面并手动停止"
            }
            guard wait(2, until: {
                sky.isTerminated || (stopItem(app) == nil &&
                    menu(app, ["Hide Composer", "Show Composer", "显示输入框", "隐藏输入框"]) != nil)
            }) else {
                return "已请求停止，请在桌面确认 Skydive 是否已停止"
            }
            return nil
        case "open":
            var showed = false, muted = false
            let ready = wait(4) {
                if stopItem(app) != nil { return true } // a task is already running
                if !showed, let show = menu(app, ["Show Composer", "显示输入框"]) {
                    showed = press(show)
                    return false
                }
                if let voice = menu(app, ["Stop Voice", "停止语音"]) {
                    if !muted { muted = press(voice) }
                    return false
                }
                return editor(app) != nil
            }
            if paused(app) { return "Skydive 已暂停，请在 Mac 上确认是否继续" }
            return ready ? nil : "请展开 Skydive，切换到打字模式并完成设置"
        case "send":
            if paused(app) { return "Skydive 已暂停，请在 Mac 上确认是否继续" }
            guard stopItem(app) == nil, menu(app, ["Stop Voice", "停止语音"]) == nil else {
                return "Skydive 正在运行或聆听，请先停止"
            }
            guard let field = editor(app) else { return "请在 Skydive 中展开文字输入框" }
            guard axString(field, "AXValue") == "" else { return "Skydive 有草稿或无法读取，请先检查输入框" }
            // Stop can leave focus on the launcher window. Restore its editor
            // locally, without activating Skydive over the Mac user's app.
            if attr(field, "AXFocused") as? Bool != true,
               let window = attr(field, "AXWindow"), let focus = attr(app, "AXFocusedUIElement"),
               CFEqual(window, focus) {
                AXUIElementSetAttributeValue(field, kAXFocusedAttribute as CFString, kCFBooleanTrue)
            }
            func focused(_ expected: String) -> Bool {
                guard !sky.isTerminated, !isScreenLockedNow(), let current = editor(app),
                      CFEqual(field, current), attr(current, "AXFocused") as? Bool == true,
                      let window = attr(current, "AXWindow"), let key = attr(app, "AXFocusedWindow"),
                      CFEqual(window, key) else { return false }
                return axString(current, "AXValue") == expected
            }
            guard wait(0.6, until: { focused("") }) else { return "请点一下 Skydive 的空白输入框再发送" }
            // A newly focused composer may show an AX edit without processing
            // it as keyboard input. Start it with a real, PID-only text event.
            guard let first = text.unicodeScalars.first else { return "指令为空" }
            let prefix = String(first)
            postUnicodeText(prefix, pid: pid, toPIDOnly: true)
            guard wait(0.8, until: { focused(prefix) }) else {
                return "Skydive 没有接收键盘输入，未发送，请检查输入框"
            }
            let rest = String(text.unicodeScalars.dropFirst())
            // Filling an empty composer can transiently enable Stop before
            // Return. Only the verified draft and focus tell us it is ready.
            guard rest.isEmpty || AXUIElementSetAttributeValue(field, kAXSelectedTextAttribute as CFString, rest as CFString) == .success,
                  wait(0.8, until: { focused(text) }), focused(text) else {
                return "未能核对 Skydive 草稿，没有按回车，请检查输入框"
            }
            for down in [true, false] {
                postKeyEvent(pid: pid, toPIDOnly: true, code: 36, down: down, isRepeat: false, flags: [])
            }
            guard wait(2, until: {
                if let current = editor(app) { return axString(current, "AXValue") == "" }
                return stopItem(app) != nil
            }) else {
                return "无法确认是否发出，请先查看桌面，避免重复发送"
            }
            if paused(app) { return "指令已提交，Skydive 暂停中，请在 Mac 上确认继续，勿重复发送" }
            return nil
        default: return "未知的 Skydive 操作"
        }
    }
}

@_cdecl("ar_skydive_available")
public func ar_skydive_available() -> Int32 {
    // HostInfo polls this on Go workers even when no windows are being streamed.
    autoreleasepool {
        guard #available(macOS 26, *),
              let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: Skydive.chatID) else { return 0 }
        return FileManager.default.fileExists(atPath: url.appendingPathComponent("Contents/Resources/Skydive.app").path) ? 1 : 0
    }
}

@_cdecl("ar_skydive")
public func ar_skydive(_ action: UnsafePointer<CChar>, _ text: UnsafePointer<CChar>) -> UnsafeMutablePointer<CChar>? {
    autoreleasepool {
        Skydive.perform(String(cString: action), String(cString: text)).flatMap(allocCString)
    }
}

// MARK: - Continuous phone microphone
// Bind the output AUHAL to the loopback UID explicitly. Never use the default
// output, including during setup, device removal or a routing change.
import CoreAudio
import AudioToolbox

private final class MicrophoneBuffer {
    private let lock = NSLock()
    private var samples: [Float]
    private var read = 0, count = 0
    private let prefill: Int
    private var priming = true
    private let step: Double
    private var position = 0.0
    private var previous: Float?

    init(source: Double, output: Double) {
        samples = Array(repeating: 0, count: Int(output * 0.24))
        prefill = Int(output * 0.05)
        step = source / output
    }

    // One producer. Resample across packet boundaries, preserving fractional phase.
    func push(_ bytes: UnsafeRawPointer, _ length: Int) {
        var frame = [Float]()
        frame.reserveCapacity(Int(Double(length / 2) / step) + 2)
        for i in stride(from: 0, to: length, by: 2) {
            let x = Float(Int16(littleEndian: bytes.loadUnaligned(fromByteOffset: i, as: Int16.self))) / 32768
            if let last = previous {
                while position < 1 {
                    frame.append(last + (x - last) * Float(position))
                    position += step
                }
                position -= 1
            }
            previous = x
        }
        lock.lock()
        defer { lock.unlock() }
        for sample in frame {
            if count == samples.count {
                read = (read + 1) % samples.count
                count -= 1
            }
            samples[(read + count) % samples.count] = sample
            count += 1
        }
    }

    // Real-time callback. Never wait for the network, allocate, or repeat stale audio.
    func render(_ output: UnsafeMutablePointer<Float>, frames: Int) {
        output.update(repeating: 0, count: 2 * frames)
        guard lock.try() else { return }
        defer { lock.unlock() }
        if priming && count < prefill { return }
        let n = min(count, frames)
        for i in 0..<n {
            let sample = samples[read]
            output[2 * i] = sample
            output[2 * i + 1] = sample
            read = (read + 1) % samples.count
        }
        count -= n
        priming = n < frames
    }
}

private final class VirtualMicrophone {
    let buffer: MicrophoneBuffer
    let unit: AudioUnit
    let device: AudioDeviceID
    let sampleRate: Double

    static func property<T>(_ id: AudioObjectID, _ key: AudioObjectPropertySelector, _ initial: T) -> T {
        var address = AudioObjectPropertyAddress(mSelector: key, mScope: kAudioObjectPropertyScopeGlobal,
                                                 mElement: kAudioObjectPropertyElementMain)
        var size = UInt32(MemoryLayout<T>.size), result = initial
        return withUnsafeMutablePointer(to: &result) { ptr -> Bool in
            AudioObjectGetPropertyData(id, &address, 0, nil, &size, ptr) == noErr
        } ? result : initial
    }

    static let uid = "dev.anyremote.mic.device"

    static func lookup(_ uid: String = VirtualMicrophone.uid) -> AudioDeviceID {
        var address = AudioObjectPropertyAddress(mSelector: kAudioHardwarePropertyTranslateUIDToDevice,
                                                 mScope: kAudioObjectPropertyScopeGlobal,
                                                 mElement: kAudioObjectPropertyElementMain)
        var uid = uid as CFString
        var id = AudioDeviceID(0), size = UInt32(MemoryLayout<AudioDeviceID>.size)
        let status = withUnsafePointer(to: &uid) {
            AudioObjectGetPropertyData(AudioObjectID(kAudioObjectSystemObject), &address,
                UInt32(MemoryLayout<CFString>.size), $0, &size, &id)
        }
        return status == noErr ? id : 0
    }

    struct Failure: Error { let message: String }
    init(rate: Int32) throws {
        var id = Self.lookup()
        guard id != 0 else { throw Failure(message: "请在 Mac 的 SnowRemote「设置 → 设备连接」里安装 AnyRemote Mic，然后重启 Mac") }
        let hz = Self.property(id, kAudioDevicePropertyNominalSampleRate, 0.0)
        guard (8000...192000).contains(hz), (8000...96000).contains(rate) else {
            throw Failure(message: "虚拟麦克风采样率不可用")
        }
        device = id
        sampleRate = hz
        buffer = MicrophoneBuffer(source: Double(rate), output: hz)
        var desc = AudioComponentDescription(componentType: kAudioUnitType_Output,
            componentSubType: kAudioUnitSubType_HALOutput, componentManufacturer: kAudioUnitManufacturer_Apple,
            componentFlags: 0, componentFlagsMask: 0)
        var instance: AudioUnit?
        guard let component = AudioComponentFindNext(nil, &desc),
              AudioComponentInstanceNew(component, &instance) == noErr, let au = instance else {
            throw Failure(message: "无法创建 Mac 音频输出")
        }
        unit = au
        func check(_ status: OSStatus) throws {
            if status != noErr { throw Failure(message: "AnyRemote Mic 启动失败（\(status)）") }
        }
        try check(AudioUnitSetProperty(au, kAudioOutputUnitProperty_CurrentDevice, kAudioUnitScope_Global,
                                       0, &id, UInt32(MemoryLayout.size(ofValue: id))))
        var fmt = AudioStreamBasicDescription(mSampleRate: hz, mFormatID: kAudioFormatLinearPCM,
            mFormatFlags: kAudioFormatFlagsNativeFloatPacked, mBytesPerPacket: 8, mFramesPerPacket: 1,
            mBytesPerFrame: 8, mChannelsPerFrame: 2, mBitsPerChannel: 32, mReserved: 0)
        try check(AudioUnitSetProperty(au, kAudioUnitProperty_StreamFormat, kAudioUnitScope_Input,
                                       0, &fmt, UInt32(MemoryLayout.size(ofValue: fmt))))
        var cb = AURenderCallbackStruct(inputProc: { ref, _, _, _, frames, list in
            guard let list, list.pointee.mNumberBuffers == 1,
                  list.pointee.mBuffers.mDataByteSize >= frames * 8,
                  let output = list.pointee.mBuffers.mData else { return kAudio_ParamError }
            Unmanaged<MicrophoneBuffer>.fromOpaque(ref).takeUnretainedValue()
                .render(output.assumingMemoryBound(to: Float.self), frames: Int(frames))
            return noErr
        }, inputProcRefCon: Unmanaged.passUnretained(buffer).toOpaque())
        try check(AudioUnitSetProperty(au, kAudioUnitProperty_SetRenderCallback, kAudioUnitScope_Input,
                                       0, &cb, UInt32(MemoryLayout.size(ofValue: cb))))
        try check(AudioUnitInitialize(au))
        try check(AudioOutputUnitStart(au))
    }

    var available: Bool {
        Self.property(device, kAudioDevicePropertyDeviceIsAlive, UInt32(0)) != 0 &&
        Self.property(device, kAudioDevicePropertyNominalSampleRate, 0.0) == sampleRate
    }

    deinit {
        AudioOutputUnitStop(unit)
        AudioUnitUninitialize(unit)
        AudioComponentInstanceDispose(unit)
    }
}

/// The Mac's own choice of microphone while the phone is it: apps that use that one, as most do, hear
/// the phone without being set to. The one before is kept outside the process, which may be killed.
enum DefaultMicrophone {
    static let key = "microphoneBeforePhone"

    /// The microphone to go back to, given the one in use now and the one kept; nil to leave it.
    static func back(now: String, kept: String?) -> String? {
        now == VirtualMicrophone.uid && kept != now ? kept : nil
    }

    static var current: String {
        let id = VirtualMicrophone.property(AudioObjectID(kAudioObjectSystemObject), kAudioHardwarePropertyDefaultInputDevice, AudioDeviceID(0))
        return VirtualMicrophone.property(id, kAudioDevicePropertyDeviceUID, "" as CFString) as String
    }

    static func take() {
        let now = current
        guard now != VirtualMicrophone.uid else { return } // chosen by the user: it stays afterwards
        if use(VirtualMicrophone.uid), !now.isEmpty { UserDefaults.standard.set(now, forKey: key) }
    }

    static func giveBack() {
        guard let kept = UserDefaults.standard.string(forKey: key) else { return }
        if let uid = back(now: current, kept: kept) { _ = use(uid) }
        UserDefaults.standard.removeObject(forKey: key)
    }

    private static func use(_ uid: String) -> Bool {
        var id = VirtualMicrophone.lookup(uid)
        guard id != 0 else { return false }
        var address = AudioObjectPropertyAddress(mSelector: kAudioHardwarePropertyDefaultInputDevice,
                                                 mScope: kAudioObjectPropertyScopeGlobal,
                                                 mElement: kAudioObjectPropertyElementMain)
        return AudioObjectSetPropertyData(AudioObjectID(kAudioObjectSystemObject), &address, 0, nil,
                                          UInt32(MemoryLayout<AudioDeviceID>.size), &id) == noErr
    }
}

// Access is serialized by the host's microphone lease.
private var phoneMic: VirtualMicrophone?

@_cdecl("ar_phone_mic_open")
public func ar_phone_mic_open(_ rate: Int32) -> UnsafeMutablePointer<CChar>? {
    guard phoneMic == nil else { return allocCString("虚拟麦克风正在使用中") }
    do {
        phoneMic = try VirtualMicrophone(rate: rate)
        DefaultMicrophone.take()
        return nil
    }
    catch let e as VirtualMicrophone.Failure { return allocCString(e.message) }
    catch { return allocCString(error.localizedDescription) }
}

@_cdecl("ar_phone_mic_write")
public func ar_phone_mic_write(_ bytes: UnsafeRawPointer, _ length: Int32) -> Int32 {
    guard let mic = phoneMic, mic.available, length > 0, length <= 32768, length % 2 == 0 else { return -1 }
    mic.buffer.push(bytes, Int(length))
    return 0
}

/// Also called as the host starts, and only by it: one that was killed while the phone spoke left the
/// Mac on it. Showing another computer loads this library too, maybe in a process of its own.
@_cdecl("ar_phone_mic_close")
public func ar_phone_mic_close() {
    DefaultMicrophone.giveBack()
    phoneMic = nil
}

/// Shows or hides the standard red/yellow/green traffic-light buttons of an NSWindow.
/// Used by windowed auto-hide top-bar mode so the buttons vanish with the bar and return on hover.
@_cdecl("ar_set_window_buttons_hidden")
public func ar_set_window_buttons_hidden(_ winPtr: UInt, _ hidden: Int32) {
    guard winPtr != 0, let raw = UnsafeRawPointer(bitPattern: winPtr) else { return }
    let win = Unmanaged<NSWindow>.fromOpaque(raw).takeUnretainedValue()
    let hide = hidden != 0
    let apply = {
        win.standardWindowButton(.closeButton)?.isHidden = hide
        win.standardWindowButton(.miniaturizeButton)?.isHidden = hide
        win.standardWindowButton(.zoomButton)?.isHidden = hide
    }
    if Thread.isMainThread {
        apply()
    } else {
        DispatchQueue.main.async(execute: apply)
    }
}

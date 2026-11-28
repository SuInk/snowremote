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

    init(windowID: UInt32, maxWidth: Int, quality: Int, showCursor: Bool) {
        self.windowID = windowID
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

    func start(maxFPS: Int) -> Bool {
        // Step 1: Query SCShareableContent and return IMMEDIATELY from its callback
        // so ScreenCaptureKit's internal XPC reply queue is never blocked!
        let contentSem = DispatchSemaphore(value: 0)
        var targetWindow: SCWindow?
        var contentError: Error?

        SCShareableContent.getExcludingDesktopWindows(true, onScreenWindowsOnly: false) { [weak self] content, err in
            contentError = err
            if let self = self, let content = content {
                targetWindow = content.windows.first(where: { $0.windowID == self.windowID })
            }
            contentSem.signal()
        }

        // Allow up to 15s in case macOS displays the native ScreenCaptureKit "Allow" prompt for the user to click!
        if contentSem.wait(timeout: .now() + 15.0) == .timedOut {
            setLastError("SCShareableContent timed out")
            return false
        }
        if let err = contentError {
            setLastError("SCShareableContent error: \(err.localizedDescription)")
            return false
        }
        markScreenCaptureVerified()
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

        self.lock.lock()
        self.targetWindowFrame = target.frame
        let cfg = self.buildConfig(frame: target.frame, fps: maxFPS, maxW: self.maxWidth, cursor: self.showCursor)
        self.lock.unlock()

        let filter = SCContentFilter(desktopIndependentWindow: target)

        // Seed instant Frame #1 via SCScreenshotManager so even a 100% static background window appears in <15ms!
        if #available(macOS 14.0, *) {
            SCScreenshotManager.captureImage(contentFilter: filter, configuration: cfg) { [weak self] cgImg, _ in
                if let self = self, let cgImg = cgImg {
                    self.encodeCGImageToJPEG(cgImg)
                }
            }
        }

        // Step 2: Start continuous 60FPS SCStream outside SCShareableContent's callback queue!
        let scStream = SCStream(filter: filter, configuration: cfg, delegate: self)
        do {
            let q = DispatchQueue(label: "anyremote.sck.window.\(self.windowID)", qos: .userInteractive)
            try scStream.addStreamOutput(self, type: .screen, sampleHandlerQueue: q)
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
        let s = self.stream
        // Refresh live window bounds if resized
        if let live = findWindowBoundsAndPID(windowID: self.windowID) {
            self.targetWindowFrame = live.bounds
        }
        let cfg = buildConfig(frame: self.targetWindowFrame, fps: maxFPS, maxW: self.maxWidth, cursor: self.showCursor)
        lock.unlock()

        s?.updateConfiguration(cfg, completionHandler: nil)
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
        lock.unlock()
        s?.stopCapture(completionHandler: nil)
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

private let sessionsLock = NSLock()
private var sessions: [UInt64: WindowStreamSession] = [:]
private var nextSessionHandle: UInt64 = 1

// MARK: - Window Lookup, Focus & Full Virtual Key Mapping

private func findWindowBoundsAndPID(windowID: UInt32) -> (bounds: CGRect, pid: pid_t)? {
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

private func unminimizeAndFocusWindow(windowID: UInt32, pid: pid_t, activate: Bool) {
    guard let info = findWindowBoundsAndPID(windowID: windowID) else { return }
    let targetPID = pid > 0 ? pid : info.pid
    if targetPID <= 0 { return }

    let appElem = AXUIElementCreateApplication(targetPID)
    if let axWin = matchAXWindow(appElem: appElem, targetBounds: info.bounds) {
        AXUIElementSetAttributeValue(axWin, kAXMinimizedAttribute as CFString, kCFBooleanFalse)
        if activate {
            AXUIElementPerformAction(axWin, kAXRaiseAction as CFString)
            AXUIElementSetAttributeValue(axWin, kAXMainAttribute as CFString, kCFBooleanTrue)
        }
    }
    if activate, let nsApp = NSRunningApplication(processIdentifier: targetPID) {
        if !nsApp.isActive {
            nsApp.activate(options: [.activateIgnoringOtherApps])
        }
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

    let src = CGEventSource(stateID: .privateState)
    // Tap Shift to ensure password prompt appears if previously dismissed via Esc
    postLockScreenTap(src: src, code: 56, flags: [.maskShift])
    usleep(120_000)

    // Clear any stale characters in the password box (Cmd+A then Backspace)
    postLockScreenTap(src: src, code: 0, flags: [.maskCommand])
    usleep(30_000)
    postLockScreenTap(src: src, code: 51, flags: [])
    usleep(60_000)

    for ch in password {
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
    postLockScreenTap(src: src, code: 36, flags: [])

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
    if let axVal = AXValueCreate(.cgSize, &newSize) {
        let res = AXUIElementSetAttributeValue(axWin, kAXSizeAttribute as CFString, axVal)
        return res == .success ? 0 : -3
    }
    return -4
}

@_cdecl("ar_inject_input_json")
public func ar_inject_input_json(_ cJson: UnsafePointer<CChar>?) -> Int32 {
    guard let cJson = cJson else { return -1 }
    let str = String(cString: cJson)
    guard let data = str.data(using: .utf8),
          let ev = try? JSONDecoder().decode(NativeInputEvent.self, from: data) else {
        return -2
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

@_cdecl("ar_stream_update")
public func ar_stream_update(_ handle: UInt64, _ maxFPS: Int32, _ maxWidth: Int32, _ quality: Int32, _ showCursor: Int32) {
    sessionsLock.lock()
    let sess = sessions[handle]
    sessionsLock.unlock()
    sess?.update(maxFPS: Int(maxFPS), maxWidth: Int(maxWidth), quality: Int(quality), showCursor: showCursor != 0)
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
    SCShareableContent.getExcludingDesktopWindows(true, onScreenWindowsOnly: false) { content, _ in
        target = content?.windows.first(where: { $0.windowID == windowID })
        contentSem.signal()
    }
    if contentSem.wait(timeout: .now() + 3.0) == .timedOut { return nil }
    guard let win = target, win.frame.width > 0, win.frame.height > 0 else { return nil }

    let cfg = SCStreamConfiguration()
    let natW = Double(win.frame.width) * 2.0
    let natH = Double(win.frame.height) * 2.0
    let scale = min(1.0, Double(max(64, maxWidth)) / natW)
    cfg.width = max(32, Int(natW * scale))
    cfg.height = max(24, Int(natH * scale))
    cfg.showsCursor = false
    cfg.scalesToFit = true

    let shotSem = DispatchSemaphore(value: 0)
    var image: CGImage?
    SCScreenshotManager.captureImage(contentFilter: SCContentFilter(desktopIndependentWindow: win), configuration: cfg) { img, _ in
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

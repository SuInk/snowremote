import Foundation
import ImageIO
import Mobilecore
import SwiftUI

/// How a landscape computer window fits a portrait phone.
enum PortraitMode: String, CaseIterable, Identifiable {
    case reflow     // the window itself is resized to a phone-shaped column
    case columns    // full height, swipe sideways across the window
    case handheld   // the picture on top, a trackpad below
    case rotate     // turned 90°, filling the screen

    var id: String { rawValue }

    var title: String {
        switch self {
        case .reflow: return "竖屏重排"
        case .columns: return "等高分栏"
        case .handheld: return "掌机半屏"
        case .rotate: return "90° 满屏"
        }
    }

    var symbol: String {
        switch self {
        case .reflow: return "rectangle.portrait"
        case .columns: return "rectangle.split.3x1"
        case .handheld: return "rectangle.bottomhalf.inset.filled"
        case .rotate: return "rotate.right"
        }
    }

    var detail: String {
        switch self {
        case .reflow: return "把电脑上的窗口调成手机比例，退出时自动还原"
        case .columns: return "铺满高度，左右滑动看窗口的不同部分"
        case .handheld: return "上面看画面，下面当触控板用"
        case .rotate: return "横过来铺满屏幕"
        }
    }
}

enum StreamQuality: String, CaseIterable, Identifiable {
    case auto, saver, hd

    var id: String { rawValue }

    var title: String {
        switch self {
        case .auto: return "自动"
        case .saver: return "省流量"
        case .hd: return "高清"
        }
    }

    /// fps, max width in pixels, JPEG quality, adaptive.
    var params: (Int, Int, Int, Bool) {
        switch self {
        case .auto: return (60, 2880, 84, true)
        case .saver: return (15, 1280, 52, false)
        case .hd: return (60, 3840, 90, false)
        }
    }
}

/// The window being shown full screen.
struct StreamTarget: Identifiable, Equatable {
    var app: AppEntry
    var window: WindowInfo

    var id: UInt32 { window.windowID }
}

/// Receives the Go core's pictures on its goroutine and decodes them off the main thread.
private final class FrameReceiver: NSObject, MobilecoreFrameSinkProtocol {
    private let queue = DispatchQueue(label: "dev.suink.anyremote.decode", qos: .userInteractive)
    private var busy = false
    private let lock = NSLock()
    var onImage: ((CGImage) -> Void)?

    func onFrame(_ codec: Int, width: Int, height: Int, seq: Int64, data: Data?) {
        guard codec == 1, let data else { return }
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
            let opts = [kCGImageSourceShouldCacheImmediately: true] as CFDictionary
            guard let src = CGImageSourceCreateWithData(data as CFData, nil),
                  let img = CGImageSourceCreateImageAtIndex(src, 0, opts) else { return }
            DispatchQueue.main.async { self?.onImage?(img) }
        }
    }
}

/// One window shown on the phone: its stream, how it fits the screen, and the input sent back.
@MainActor
final class StreamSession: ObservableObject {
    let target: StreamTarget
    @Published var mode: PortraitMode {
        didSet {
            guard mode != oldValue else { return }
            UserDefaults.standard.set(mode.rawValue, forKey: "portraitMode")
            applyMode(from: oldValue)
        }
    }
    @Published var quality: StreamQuality {
        didSet {
            UserDefaults.standard.set(quality.rawValue, forKey: "streamQuality")
            pushSettings(restart: false)
        }
    }
    @Published private(set) var hasPicture = false
    @Published private(set) var frameSize: CGSize = .zero
    /// The space the picture has on the phone (keyboard down), which reflow shapes the window like.
    var viewport: CGSize = .zero {
        didSet {
            guard mode == .reflow, running, viewport.width > 0 else { return }
            guard oldValue.width > 0 else { reflow(); return } // the first measure: reshape to it
            let before = oldValue.height / oldValue.width, after = viewport.height / viewport.width
            if abs(after - before) / before > 0.03 { reflow() } // e.g. the shortcut bar changed height
        }
    }
    /// The phone's keyboard is up for typing to the computer.
    @Published var keyboardUp = false
    /// The trackpad's cursor, relative to the window (handheld mode).
    @Published var cursor = CGPoint(x: 0.5, y: 0.5)

    private weak var model: AppModel?
    private let receiver = FrameReceiver()
    private var resized = false // this session resized the window (reflow): restore it on the way out
    private(set) var running = false
    var onImage: ((CGImage) -> Void)?

    init(target: StreamTarget, model: AppModel) {
        self.target = target
        self.model = model
        mode = PortraitMode(rawValue: UserDefaults.standard.string(forKey: "portraitMode") ?? "") ?? .columns
        quality = StreamQuality(rawValue: UserDefaults.standard.string(forKey: "streamQuality") ?? "") ?? .auto
        receiver.onImage = { [weak self] img in
            guard let self else { return }
            let size = CGSize(width: img.width, height: img.height)
            if size != self.frameSize { self.frameSize = size }
            if !self.hasPicture { self.hasPicture = true }
            self.onImage?(img)
        }
    }

    private var core: MobilecoreCore? { model?.core }
    private var windowID: Int64 { Int64(target.window.windowID) }

    /// The window as the computer last described it, for its size in points.
    var liveWindow: WindowInfo {
        model?.snapshot?.apps.lazy.flatMap(\.windows).first { $0.windowID == target.window.windowID } ?? target.window
    }

    func start() {
        running = true
        core?.setFrameSink(receiver)
        pushSettings(restart: true)
        // Reflow waits for the picture area's size when it isn't known yet (viewport's didSet).
        if mode == .reflow, viewport.width > 0 { reflow() }
    }

    func stop() {
        running = false
        core?.stopStream()
        core?.setFrameSink(nil)
        if resized { model?.restore(target.window) }
        resized = false
    }

    /// Starts the stream again after the connection comes back.
    func resume() {
        hasPicture = false
        start()
    }

    private func pushSettings(restart: Bool) {
        let (fps, w, q, adaptive) = quality.params
        if restart {
            core?.startStream(windowID, fps: fps, maxWidth: w, quality: q, adaptive: adaptive)
        } else {
            core?.updateStream(windowID, fps: fps, maxWidth: w, quality: q, adaptive: adaptive)
        }
    }

    private func applyMode(from old: PortraitMode) {
        if mode == .reflow {
            if viewport.width > 0 { reflow() }
        } else if old == .reflow, resized {
            model?.restore(target.window)
            resized = false
            followResize()
        }
        if mode == .handheld { cursor = CGPoint(x: 0.5, y: 0.5) }
    }

    /// The window's reflow size: 500 points wide (narrow enough for a phone-like column, wide
    /// enough for most apps' minimum), as tall as the phone's picture area is in proportion.
    private var reflowSize: (Double, Double) {
        guard viewport.width > 0, viewport.height > 0 else { return (500, 820) }
        let h = (500 * viewport.height / viewport.width).rounded()
        return (500, min(1200, max(600, h)))
    }

    private func reflow() {
        let (w, h) = reflowSize
        model?.resize(target.window, width: w, height: h)
        resized = true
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

    private func send(_ ev: [String: Any]) {
        var e = ev
        e["window_id"] = Int(target.window.windowID)
        guard let data = try? JSONSerialization.data(withJSONObject: e), let json = String(data: data, encoding: .utf8) else { return }
        core?.sendInput(json)
    }

    /// A click at p (relative to the window), counting quick repeats as double and triple clicks.
    func click(at p: CGPoint, button: Int = 0) {
        var count = 1
        if button == 0, let last = lastClick, Date().timeIntervalSince(last.at) < 0.35,
           hypot(last.point.x - p.x, last.point.y - p.y) < 0.03 {
            count = min(last.count + 1, 3)
        }
        lastClick = button == 0 ? (Date(), p, count) : nil
        send(["kind": "mouse_down", "rx": p.x, "ry": p.y, "button": button, "click_count": count])
        send(["kind": "mouse_up", "rx": p.x, "ry": p.y, "button": button, "click_count": count])
    }

    func doubleClick(at p: CGPoint) {
        for n in 1...2 {
            send(["kind": "mouse_down", "rx": p.x, "ry": p.y, "button": 0, "click_count": n])
            send(["kind": "mouse_up", "rx": p.x, "ry": p.y, "button": 0, "click_count": n])
        }
    }

    func mouseDown(at p: CGPoint) { send(["kind": "mouse_down", "rx": p.x, "ry": p.y, "button": 0, "click_count": 1]) }
    func mouseDrag(to p: CGPoint) { send(["kind": "mouse_drag", "rx": p.x, "ry": p.y, "button": 0]) }
    func mouseUp(at p: CGPoint) { send(["kind": "mouse_up", "rx": p.x, "ry": p.y, "button": 0, "click_count": 1]) }
    func mouseMove(to p: CGPoint) { send(["kind": "mouse_move", "rx": p.x, "ry": p.y]) }

    /// Scrolls at p by (dx, dy) points of the computer's window; positive dy shows what's above.
    func scroll(at p: CGPoint, dx: Double, dy: Double) {
        guard dx != 0 || dy != 0 else { return }
        send(["kind": "mouse_scroll", "rx": p.x, "ry": p.y, "delta_x": dx.rounded(), "delta_y": dy.rounded()])
    }

    func key(_ name: String, modifiers: [String] = []) {
        send(["kind": "key_shortcut", "key": name, "modifiers": modifiers])
    }

    func type(_ text: String, submit: Bool) {
        var text = text
        while text.hasSuffix("\n") { text.removeLast() } // Return is the submit, not part of the text
        guard !text.isEmpty || submit else { return }
        send(["kind": "ime_text", "text": text, "submit": submit ? "enter" : ""])
    }
}

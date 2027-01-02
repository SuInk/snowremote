import QuartzCore
import SwiftUI
import UIKit

/// Finger input mode on a remote screen: trackpad cursor, direct touch, or floating virtual joystick.
/// The Android app has the same modes and persistence keys (Joystick.kt).
enum ControlMode: String, CaseIterable, Identifiable, Equatable {
    case mouse, touch, joystick

    var id: String { rawValue }

    var title: String {
        switch self {
        case .mouse: return say("鼠标", "Mouse")
        case .touch: return say("触摸", "Touch")
        case .joystick: return say("摇杆", "Joystick")
        }
    }

    var symbol: String {
        switch self {
        case .mouse: return "cursorarrow"
        case .touch: return "hand.point.up.left"
        case .joystick: return "gamecontroller"
        }
    }

    func hint(action: JoystickAction) -> String {
        switch self {
        case .mouse:
            return say("单指滑动移动光标 · 轻点点击 · 双指滚动 · 长按拖动",
                       "1-finger move · Tap to click · 2-finger scroll · Hold to drag")
        case .touch:
            return say("直接点击目标位置 · 长按拖动 · 双指轻点触发右键",
                       "Tap target to click · Hold to drag · 2-finger tap for right-click")
        case .joystick:
            switch action {
            case .dual:
                return say("左摇杆控制移动 · 右摇杆移指针/滚轮/左右键 · 双手可同时推杆",
                           "Left stick moves · Right stick steers cursor, scroll & clicks · Simultaneous dual-thumb")
            case .mouse:
                return say("推杆移指针 · 按住左键拖拽/框选 · 右侧滑条滚轮",
                           "Push stick to move · Hold Left to drag · Slide right strip to scroll")
            case .wasd, .arrows:
                return say("左手自由轮盘移动 · 右手滑屏控鼠标/视角并点击",
                           "Left thumb moves on free wheel · Right thumb moves cursor & clicks")
            }
        }
    }

    static let desktopKey = "desktopControlMode"
    static let remoteDesktopKey = "remoteDesktopControlMode"

    static func loadDesktop(from d: UserDefaults = .standard) -> ControlMode {
        if let raw = d.string(forKey: desktopKey), let m = ControlMode(rawValue: raw) { return m }
        return (d.object(forKey: "desktopPointer") as? Bool ?? true) ? .mouse : .touch
    }

    func saveDesktop(to d: UserDefaults = .standard) {
        d.set(rawValue, forKey: Self.desktopKey)
        d.set(self == .mouse, forKey: "desktopPointer")
    }

    static func loadRemoteDesktop(from d: UserDefaults = .standard) -> ControlMode {
        if let raw = d.string(forKey: remoteDesktopKey), let m = ControlMode(rawValue: raw) { return m }
        return .touch
    }

    func saveRemoteDesktop(to d: UserDefaults = .standard) {
        d.set(rawValue, forKey: Self.remoteDesktopKey)
    }
}

/// Joystick layouts:
/// - `dual`: Standard dual-stick layout (left movement wheel + right pointer/buttons/wheel pad simultaneously).
/// - `mouse`: Right pointer pad only.
/// - `wasd` / `arrows`: Left movement wheel only, paired with right-hand trackpad screen.
enum JoystickAction: String, CaseIterable, Identifiable, Equatable {
    case dual, mouse, wasd, arrows

    var id: String { rawValue }
    static let key = "joystickLayout"
    static let leftKeysKey = "joystickLeftKeys"

    var title: String {
        switch self {
        case .dual: return say("双摇杆", "Dual")
        case .mouse: return say("指针盘", "Pointer")
        case .wasd: return "WASD"
        case .arrows: return say("方向键", "Arrows")
        }
    }

    var hasLeftStick: Bool { self == .dual || self == .wasd || self == .arrows }
    var hasRightStick: Bool { self == .dual || self == .mouse }

    /// Screen acts as relative trackpad for the right thumb when only the left movement wheel is shown.
    var usesTrackpadScreen: Bool { self == .wasd || self == .arrows }

    /// Labels shown at [up, left, down, right] on a wheel.
    var cardinalLabels: [String] {
        switch self {
        case .dual, .mouse: return ["▲", "◀", "▼", "▶"]
        case .wasd: return ["W", "A", "S", "D"]
        case .arrows: return ["↑", "←", "↓", "→"]
        }
    }

    /// Key names for [up, left, down, right].
    var cardinalKeys: [String] {
        switch self {
        case .dual, .mouse: return []
        case .wasd: return ["w", "a", "s", "d"]
        case .arrows: return ["up", "left", "down", "right"]
        }
    }
}

/// Which keys the left stick sends in Dual Stick mode.
enum LeftStickKeys: String, CaseIterable, Identifiable, Equatable {
    case wasd, arrows

    var id: String { rawValue }

    var title: String {
        switch self {
        case .wasd: return "WASD"
        case .arrows: return say("方向键", "Arrows")
        }
    }

    var next: LeftStickKeys { self == .wasd ? .arrows : .wasd }
    var asAction: JoystickAction { self == .wasd ? .wasd : .arrows }
}

/// Pointer sensitivity for the right virtual mouse stick.
enum JoystickSpeed: String, CaseIterable, Identifiable, Equatable {
    case slow, normal, fast

    var id: String { rawValue }
    static let key = "joystickSpeed"

    var title: String {
        switch self {
        case .slow: return say("慢", "Slow")
        case .normal: return say("标准", "Normal")
        case .fast: return say("快", "Fast")
        }
    }

    var multiplier: CGFloat {
        switch self {
        case .slow: return 0.6
        case .normal: return 1.0
        case .fast: return 1.6
        }
    }
}

/// Pure thumbstick geometry and cursor velocity curve, shared with Android (Joystick.kt).
enum JoystickMath {
    static let maxTravel: CGFloat = 32
    static let freeOriginShift: CGFloat = 15
    static let cursorDeadzone: CGFloat = 0.10
    static let tapMaxDuration: TimeInterval = 0.25
    static let tapMaxDeflection: CGFloat = 0.18

    static func deflection(dx: CGFloat, dy: CGFloat, maxTravel: CGFloat = Self.maxTravel) -> CGPoint {
        guard maxTravel > 0 else { return .zero }
        let dist = hypot(dx, dy)
        guard dist > 0 else { return .zero }
        let clamped = min(dist, maxTravel) / maxTravel
        return CGPoint(x: (dx / dist) * clamped, y: (dy / dist) * clamped)
    }

    static func clampOriginOffset(dx: CGFloat, dy: CGFloat, maxShift: CGFloat = Self.freeOriginShift) -> CGSize {
        let dist = hypot(dx, dy)
        guard dist > maxShift, dist > 0 else { return CGSize(width: dx, height: dy) }
        let k = maxShift / dist
        return CGSize(width: dx * k, height: dy * k)
    }

    static func stepCursor(
        _ cursor: CGPoint,
        deflection d: CGPoint,
        dt: CGFloat,
        aspect: CGFloat = 1,
        zoom: CGFloat = 1,
        speed: CGFloat = 1
    ) -> CGPoint {
        let m = hypot(d.x, d.y)
        guard m > cursorDeadzone, dt > 0 else { return cursor }
        let dtClamped = min(dt, 0.1)
        let u = (m - cursorDeadzone) / (1 - cursorDeadzone)
        let rate = (0.06 + 1.04 * u * u) * max(0.2, speed) / max(zoom, 1)
        let a = min(2.5, max(0.4, aspect.isFinite && aspect > 0 ? aspect : 1))
        let kx: CGFloat = a > 1 ? 1 / a : 1
        let ky: CGFloat = a < 1 ? a : 1
        let ux = d.x / m, uy = d.y / m
        return CGPoint(
            x: min(1, max(0, cursor.x + ux * rate * kx * dtClamped)),
            y: min(1, max(0, cursor.y + uy * rate * ky * dtClamped))
        )
    }

    static func clampedCenter(
        normalized: CGPoint, area: CGSize, widgetSize: CGSize = CGSize(width: 146, height: 174), margin: CGFloat = 10
    ) -> CGPoint {
        guard area.width > 0, area.height > 0 else { return CGPoint(x: area.width * 0.78, y: area.height * 0.72) }
        let minX = min(area.width / 2, widgetSize.width / 2 + margin)
        let maxX = max(minX, area.width - widgetSize.width / 2 - margin)
        let minY = min(area.height / 2, widgetSize.height / 2 + margin)
        let maxY = max(minY, area.height - widgetSize.height / 2 - margin)
        return CGPoint(
            x: min(maxX, max(minX, normalized.x * area.width)),
            y: min(maxY, max(minY, normalized.y * area.height))
        )
    }
}

/// 8-way directional key state machine with radial and angular hysteresis.
struct JoystickKeys: Equatable {
    static let engageRadius: CGFloat = 0.22
    static let releaseRadius: CGFloat = 0.16
    static let enterAxis: CGFloat = 0.42
    static let stayAxis: CGFloat = 0.33

    private(set) var held: [String] = []

    mutating func update(deflection d: CGPoint, action: JoystickAction) -> (down: [String], up: [String]) {
        let names = action.cardinalKeys
        guard names.count == 4 else {
            return ([], releaseAll())
        }
        let m = hypot(d.x, d.y)
        let active = held.isEmpty ? m >= Self.engageRadius : m >= Self.releaseRadius
        guard active, m > 0 else {
            return ([], releaseAll())
        }
        let ux = d.x / m, uy = d.y / m
        let upKey = names[0], leftKey = names[1], downKey = names[2], rightKey = names[3]

        let wasUp = held.contains(upKey), wasDown = held.contains(downKey)
        let wasLeft = held.contains(leftKey), wasRight = held.contains(rightKey)

        let goUp = uy <= -(wasUp ? Self.stayAxis : Self.enterAxis)
        let goDown = !goUp && uy >= (wasDown ? Self.stayAxis : Self.enterAxis)
        let goLeft = ux <= -(wasLeft ? Self.stayAxis : Self.enterAxis)
        let goRight = !goLeft && ux >= (wasRight ? Self.stayAxis : Self.enterAxis)

        var next: [String] = []
        if goUp { next.append(upKey) }
        if goLeft { next.append(leftKey) }
        if goDown { next.append(downKey) }
        if goRight { next.append(rightKey) }

        let old = held
        held = next
        let released = old.filter { !next.contains($0) }
        let pressed = next.filter { !old.contains($0) }
        return (pressed, released)
    }

    mutating func releaseAll() -> [String] {
        guard !held.isEmpty else { return [] }
        let old = held
        held = []
        return old
    }
}

/// Dedicated UIKit single-touch tracker view so Left Stick, Right Stick, Hold-Left button, and Scroll Strip
/// operate simultaneously with two thumbs without SwiftUI DragGesture cross-cancellation.
struct MultiTouchSurface: UIViewRepresentable {
    var onBegan: (CGPoint) -> Void
    var onMoved: (_ start: CGPoint, _ current: CGPoint, _ delta: CGPoint) -> Void
    var onEnded: (_ duration: TimeInterval, _ cancelled: Bool) -> Void

    func makeUIView(context: Context) -> TouchSurfaceUIView {
        let v = TouchSurfaceUIView()
        v.onBegan = onBegan
        v.onMoved = onMoved
        v.onEnded = onEnded
        return v
    }

    func updateUIView(_ v: TouchSurfaceUIView, context: Context) {
        v.onBegan = onBegan
        v.onMoved = onMoved
        v.onEnded = onEnded
    }
}

final class TouchSurfaceUIView: UIView {
    var onBegan: ((CGPoint) -> Void)?
    var onMoved: ((CGPoint, CGPoint, CGPoint) -> Void)?
    var onEnded: ((TimeInterval, Bool) -> Void)?

    private weak var activeTouch: UITouch?
    private var startPoint: CGPoint = .zero
    private var lastPoint: CGPoint = .zero
    private var beganTime: TimeInterval = 0

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = .clear
        isOpaque = false
        isMultipleTouchEnabled = false
        isExclusiveTouch = false
    }

    required init?(coder: NSCoder) { fatalError("unused") }

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
        guard activeTouch == nil, let t = touches.first else { return }
        activeTouch = t
        let p = t.location(in: self)
        startPoint = p
        lastPoint = p
        beganTime = CACurrentMediaTime()
        onBegan?(p)
    }

    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
        guard let active = activeTouch, touches.contains(active) else { return }
        let p = active.location(in: self)
        let delta = CGPoint(x: p.x - lastPoint.x, y: p.y - lastPoint.y)
        lastPoint = p
        onMoved?(startPoint, p, delta)
    }

    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
        guard let active = activeTouch, touches.contains(active) else { return }
        let elapsed = CACurrentMediaTime() - beganTime
        activeTouch = nil
        onEnded?(elapsed, false)
    }

    override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
        guard let active = activeTouch, touches.contains(active) else { return }
        let elapsed = CACurrentMediaTime() - beganTime
        activeTouch = nil
        onEnded?(elapsed, true)
    }
}

/// Dual positions are relative to each stick's own half of the picture. Single-stick
/// layouts keep their original full-screen positions.
struct DualStickSlot: DynamicProperty {
    @AppStorage var x: Double
    @AppStorage var y: Double
    @AppStorage var size: Double
    let defaultX: Double

    init(left: Bool, landscape: Bool, store: UserDefaults? = nil) {
        let key = "dualStick." + (landscape ? "landscape." : "portrait.") + (left ? "left." : "right.")
        defaultX = left ? 0.32 : 0.68
        _x = AppStorage(wrappedValue: defaultX, key + "x", store: store)
        _y = AppStorage(wrappedValue: 0.74, key + "y", store: store)
        _size = AppStorage(wrappedValue: 1.0, key + "size", store: store)
    }

    func reset() {
        x = defaultX
        y = 0.74
        size = 1
    }

    static func scale(_ requested: Double, in area: CGSize, widget: CGSize) -> CGFloat {
        max(0.1, min(requested, (area.width - 12) / widget.width, (area.height - 12) / widget.height))
    }
}

struct DualStickEditor: View {
    private var left: DualStickSlot
    private var right: DualStickSlot

    init(landscape: Bool) {
        left = DualStickSlot(left: true, landscape: landscape)
        right = DualStickSlot(left: false, landscape: landscape)
    }

    var body: some View {
        VStack(spacing: 6) {
            row(say("左摇杆", "Left stick"), left)
            row(say("右摇杆", "Right stick"), right)
            Text(say("拖动摇杆上方的标签调整位置，横竖屏分别保存。", "Drag each stick’s label to move it. Portrait and landscape are saved separately."))
                .font(.footnote).foregroundStyle(.secondary).frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func row(_ title: String, _ slot: DualStickSlot) -> some View {
        HStack {
            Text(title).font(.subheadline)
            Picker(title, selection: slot.$size) {
                Text(say("小", "S")).tag(0.8)
                Text(say("中", "M")).tag(1.0)
                Text(say("大", "L")).tag(1.2)
            }.pickerStyle(.segmented).labelsHidden()
            Button(say("复位", "Reset")) { slot.reset() }
                .buttonStyle(.bordered).accessibilityLabel(title + " " + say("复位", "Reset"))
        }
    }
}

/// Floating virtual joystick overlay supporting simultaneous Left Movement Stick + Right Pointer/Buttons Stick.
struct JoystickOverlay: View {
    @AppStorage(JoystickAction.key) private var actionRaw = JoystickAction.dual.rawValue
    @AppStorage(JoystickAction.leftKeysKey) private var leftKeysRaw = LeftStickKeys.wasd.rawValue
    @AppStorage(JoystickSpeed.key) private var speedRaw = JoystickSpeed.normal.rawValue
    @Environment(\.verticalSizeClass) private var height
    private var portraitLeft = DualStickSlot(left: true, landscape: false)
    private var portraitRight = DualStickSlot(left: false, landscape: false)
    private var landscapeLeft = DualStickSlot(left: true, landscape: true)
    private var landscapeRight = DualStickSlot(left: false, landscape: true)
    @AppStorage("joystickMousePosX") private var mousePosX = 0.80
    @AppStorage("joystickMousePosY") private var mousePosY = 0.72
    @AppStorage("joystickKeyPosX") private var keyPosX = 0.18
    @AppStorage("joystickKeyPosY") private var keyPosY = 0.74

    let turned: Bool
    let aspect: CGFloat
    let overrideAction: JoystickAction?
    let overrideLeftKeys: Binding<LeftStickKeys>?
    let overrideSpeed: JoystickSpeed?
    let cursor: () -> CGPoint
    let onCursorMove: (CGPoint, _ dragging: Bool) -> Void
    let onLeftClick: () -> Void
    let onRightClick: () -> Void
    let onDragBegin: (CGPoint) -> Void
    let onDragEnd: (CGPoint) -> Void
    let onScroll: (Double) -> Void
    let onKeyDown: (String, _ isRepeat: Bool) -> Void
    let onKeyUp: (String) -> Void

    init(
        turned: Bool, aspect: CGFloat,
        action: JoystickAction? = nil,
        leftKeys: Binding<LeftStickKeys>? = nil,
        speed: JoystickSpeed? = nil,
        cursor: @escaping () -> CGPoint,
        onCursorMove: @escaping (CGPoint, Bool) -> Void,
        onLeftClick: @escaping () -> Void, onRightClick: @escaping () -> Void,
        onDragBegin: @escaping (CGPoint) -> Void, onDragEnd: @escaping (CGPoint) -> Void,
        onScroll: @escaping (Double) -> Void,
        onKeyDown: @escaping (String, Bool) -> Void, onKeyUp: @escaping (String) -> Void
    ) {
        self.turned = turned
        self.aspect = aspect
        self.overrideAction = action
        self.overrideLeftKeys = leftKeys
        self.overrideSpeed = speed
        self.cursor = cursor
        self.onCursorMove = onCursorMove
        self.onLeftClick = onLeftClick
        self.onRightClick = onRightClick
        self.onDragBegin = onDragBegin
        self.onDragEnd = onDragEnd
        self.onScroll = onScroll
        self.onKeyDown = onKeyDown
        self.onKeyUp = onKeyUp
    }

    private var action: JoystickAction { overrideAction ?? JoystickAction(rawValue: actionRaw) ?? .dual }
    private var leftKeysMode: LeftStickKeys { overrideLeftKeys?.wrappedValue ?? LeftStickKeys(rawValue: leftKeysRaw) ?? .wasd }
    private var speed: JoystickSpeed { overrideSpeed ?? JoystickSpeed(rawValue: speedRaw) ?? .normal }

    private var effectiveLeftAction: JoystickAction {
        switch action {
        case .dual: return leftKeysMode.asAction
        case .wasd: return .wasd
        case .arrows: return .arrows
        case .mouse: return .wasd
        }
    }

    var body: some View {
        GeometryReader { geo in
            let landscape = height == .compact || geo.size.width > geo.size.height
            let dual = action == .dual
            let area = CGSize(width: geo.size.width / (dual ? 2 : 1), height: geo.size.height)
            let left = landscape ? landscapeLeft : portraitLeft
            let right = landscape ? landscapeRight : portraitRight
            HStack(spacing: 0) {
                if action.hasLeftStick {
                    LeftMovementStickUnit(
                        area: area,
                        turned: turned,
                        keyAction: effectiveLeftAction,
                        canToggleKeysOnHandle: action == .dual,
                        onToggleKeys: {
                            let next = leftKeysMode.next
                            if let overrideLeftKeys { overrideLeftKeys.wrappedValue = next } else { leftKeysRaw = next.rawValue }
                        },
                        sizeFactor: dual ? left.size : 1,
                        posX: dual ? left.$x : $keyPosX,
                        posY: dual ? left.$y : $keyPosY,
                        onKeyDown: onKeyDown,
                        onKeyUp: onKeyUp
                    )
                    .frame(width: area.width, height: area.height)
                }
                if action.hasRightStick {
                    RightPointerStickUnit(
                        area: area,
                        turned: turned,
                        aspect: aspect,
                        speed: speed.multiplier,
                        badgeTitle: action == .dual ? say("右摇杆", "Right") : action.title,
                        sizeFactor: dual ? right.size : 1,
                        posX: dual ? right.$x : $mousePosX,
                        posY: dual ? right.$y : $mousePosY,
                        cursor: cursor,
                        onCursorMove: onCursorMove,
                        onLeftClick: onLeftClick,
                        onRightClick: onRightClick,
                        onDragBegin: onDragBegin,
                        onDragEnd: onDragEnd,
                        onScroll: onScroll
                    )
                    .frame(width: area.width, height: area.height)
                }
            }
        }
    }
}

/// Independent Left Movement Stick (WASD / Arrows) with its own multi-touch tracker and key lifecycle.
private struct LeftMovementStickUnit: View {
    let area: CGSize
    let turned: Bool
    let keyAction: JoystickAction
    let canToggleKeysOnHandle: Bool
    let onToggleKeys: () -> Void
    let sizeFactor: Double
    @Binding var posX: Double
    @Binding var posY: Double
    let onKeyDown: (String, _ isRepeat: Bool) -> Void
    let onKeyUp: (String) -> Void

    @Environment(\.scenePhase) private var scenePhase
    @State private var deflection: CGPoint = .zero
    @State private var originShift: CGSize = .zero
    @State private var touching = false
    @State private var keys = JoystickKeys()
    @State private var dragStartCenter: CGPoint?

    private static let rawSize = CGSize(width: 124, height: 152)

    var body: some View {
        let widget = turned ? CGSize(width: Self.rawSize.height, height: Self.rawSize.width) : Self.rawSize
        let scale = DualStickSlot.scale(sizeFactor, in: area, widget: widget)
        let clampedSize = CGSize(width: widget.width * scale, height: widget.height * scale)
        let center = JoystickMath.clampedCenter(
            normalized: CGPoint(x: posX, y: posY), area: area, widgetSize: clampedSize
        )
        let active = touching || !keys.held.isEmpty || dragStartCenter != nil

        VStack(spacing: 6) {
            handlePill(currentCenter: center, clampedSize: clampedSize)
            wheelPad(size: 110, puckSize: 44)
        }
        .opacity(active ? 0.95 : 0.52)
        .animation(.easeOut(duration: 0.16), value: active)
        .quarterTurned(turned)
        .scaleEffect(scale)
        .position(center)
        .onChange(of: keyAction) { _, _ in stopActive() }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { stopActive() }
        }
        .onDisappear { stopActive() }
        .task(id: keys.held) {
            let current = keys.held
            guard !current.isEmpty else { return }
            do {
                try await Task.sleep(for: .milliseconds(320))
                while !Task.isCancelled {
                    for k in current { onKeyDown(k, true) }
                    try await Task.sleep(for: .milliseconds(65))
                }
            } catch {}
        }
    }

    private func handlePill(currentCenter: CGPoint, clampedSize: CGSize) -> some View {
        HStack(spacing: 4) {
            Image(systemName: "circle.grid.2x2.fill")
                .font(.system(size: 9, weight: .semibold))
                .foregroundStyle(Color.white.opacity(0.6))
                .padding(.leading, 4)
                .accessibilityHidden(true)

            if canToggleKeysOnHandle {
                Button {
                    UIImpactFeedbackGenerator(style: .light).impactOccurred()
                    stopActive()
                    onToggleKeys()
                } label: {
                    HStack(spacing: 3) {
                        Text(keyAction.title)
                            .font(.system(size: 11, weight: .semibold))
                        Image(systemName: "chevron.up.chevron.down")
                            .font(.system(size: 8, weight: .bold))
                            .opacity(0.7)
                    }
                    .foregroundStyle(.white)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 3)
                }
                .buttonStyle(.plain)
            } else {
                Text(keyAction.title)
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(.white)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 3)
            }
        }
        .padding(.horizontal, 4)
        .padding(.vertical, 2)
        .background(Color.black.opacity(0.78), in: Capsule())
        .overlay(Capsule().strokeBorder(Color.white.opacity(0.22), lineWidth: 0.5))
        .contentShape(Capsule())
        .gesture(
            DragGesture(minimumDistance: 3, coordinateSpace: .global)
                .onChanged { value in
                    guard area.width > 0, area.height > 0 else { return }
                    let start = dragStartCenter ?? currentCenter
                    if dragStartCenter == nil { dragStartCenter = start }
                    let raw = CGPoint(
                        x: (start.x + value.translation.width) / area.width,
                        y: (start.y + value.translation.height) / area.height
                    )
                    let clamped = JoystickMath.clampedCenter(normalized: raw, area: area, widgetSize: clampedSize)
                    posX = Double(clamped.x / area.width)
                    posY = Double(clamped.y / area.height)
                }
                .onEnded { _ in dragStartCenter = nil }
        )
    }

    private func wheelPad(size: CGFloat, puckSize: CGFloat) -> some View {
        let labels = keyAction.cardinalLabels
        let cardinalKeys = keyAction.cardinalKeys
        let travel = size * 0.30
        let ringR = size * 0.36
        let puckOffset = CGSize(
            width: originShift.width + deflection.x * travel,
            height: originShift.height + deflection.y * travel
        )
        return ZStack {
            Circle()
                .fill(Color.black.opacity(0.68))
                .frame(width: size, height: size)
                .overlay(Circle().strokeBorder(Color.white.opacity(0.22), lineWidth: 1))

            ForEach(0..<4, id: \.self) { idx in
                let lit = idx < cardinalKeys.count && keys.held.contains(cardinalKeys[idx])
                let angle = [-Double.pi / 2, Double.pi, Double.pi / 2, 0][idx]
                Text(labels[idx])
                    .font(.system(size: keyAction == .wasd ? 11 : 10, weight: .bold, design: .rounded))
                    .foregroundStyle(lit ? Color.accentColor : Color.white.opacity(0.45))
                    .offset(
                        x: originShift.width * 0.4 + CGFloat(cos(angle)) * ringR,
                        y: originShift.height * 0.4 + CGFloat(sin(angle)) * ringR
                    )
                    .allowsHitTesting(false)
            }

            Circle()
                .fill(
                    RadialGradient(
                        colors: [Color.white.opacity(0.96), Color.white.opacity(0.72)],
                        center: .topLeading, startRadius: 2, endRadius: puckSize
                    )
                )
                .frame(width: puckSize, height: puckSize)
                .shadow(color: .black.opacity(0.45), radius: 4, y: 2)
                .overlay(Circle().strokeBorder(Color.white, lineWidth: 0.5))
                .offset(puckOffset)
                .allowsHitTesting(false)

            MultiTouchSurface(
                onBegan: { p in
                    touching = true
                    let c = size / 2
                    originShift = JoystickMath.clampOriginOffset(
                        dx: p.x - c, dy: p.y - c, maxShift: size * 0.14
                    )
                },
                onMoved: { start, cur, _ in
                    let d = JoystickMath.deflection(dx: cur.x - start.x, dy: cur.y - start.y, maxTravel: travel)
                    deflection = d
                    let diff = keys.update(deflection: d, action: keyAction)
                    for k in diff.up { onKeyUp(k) }
                    if !diff.down.isEmpty {
                        UIImpactFeedbackGenerator(style: .soft).impactOccurred(intensity: 0.65)
                        for k in diff.down { onKeyDown(k, false) }
                    }
                },
                onEnded: { _, _ in
                    touching = false
                    withAnimation(.spring(response: 0.2, dampingFraction: 0.72)) {
                        deflection = .zero
                        originShift = .zero
                    }
                    releaseKeys()
                }
            )
            .clipShape(Circle())
        }
        .frame(width: size, height: size)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(say("左摇杆，", "Left joystick, ") + keyAction.title)
    }

    private func releaseKeys() {
        for k in keys.releaseAll() { onKeyUp(k) }
    }

    private func stopActive() {
        touching = false
        deflection = .zero
        originShift = .zero
        releaseKeys()
    }
}

/// Independent Right Pointer Stick + Scroll Strip + Holdable Left/Right Mouse Buttons.
private struct RightPointerStickUnit: View {
    let area: CGSize
    let turned: Bool
    let aspect: CGFloat
    let speed: CGFloat
    let badgeTitle: String
    let sizeFactor: Double
    @Binding var posX: Double
    @Binding var posY: Double
    let cursor: () -> CGPoint
    let onCursorMove: (CGPoint, _ dragging: Bool) -> Void
    let onLeftClick: () -> Void
    let onRightClick: () -> Void
    let onDragBegin: (CGPoint) -> Void
    let onDragEnd: (CGPoint) -> Void
    let onScroll: (Double) -> Void

    @Environment(\.scenePhase) private var scenePhase
    @State private var deflection: CGPoint = .zero
    @State private var originShift: CGSize = .zero
    @State private var touchingStick = false
    @State private var peakDeflection: CGFloat = 0
    @State private var leftButtonDown = false
    @State private var scrollingWheel = false
    @State private var wheelDetentCarry: CGFloat = 0
    @State private var dragStartCenter: CGPoint?

    private static let rawSize = CGSize(width: 144, height: 184)

    var body: some View {
        let widget = turned ? CGSize(width: Self.rawSize.height, height: Self.rawSize.width) : Self.rawSize
        let scale = DualStickSlot.scale(sizeFactor, in: area, widget: widget)
        let clampedSize = CGSize(width: widget.width * scale, height: widget.height * scale)
        let center = JoystickMath.clampedCenter(
            normalized: CGPoint(x: posX, y: posY), area: area, widgetSize: clampedSize
        )
        let active = touchingStick || leftButtonDown || scrollingWheel || dragStartCenter != nil

        VStack(spacing: 6) {
            handlePill(currentCenter: center, clampedSize: clampedSize)
            mousePadBody
        }
        .opacity(active ? 0.95 : 0.52)
        .animation(.easeOut(duration: 0.16), value: active)
        .quarterTurned(turned)
        .scaleEffect(scale)
        .position(center)
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { stopActive() }
        }
        .onDisappear { stopActive() }
        .task(id: abs(deflection.x) > 0.001 || abs(deflection.y) > 0.001) {
            guard hypot(deflection.x, deflection.y) > JoystickMath.cursorDeadzone else { return }
            var last = CACurrentMediaTime()
            while !Task.isCancelled {
                try? await Task.sleep(for: .milliseconds(16))
                guard !Task.isCancelled else { break }
                let now = CACurrentMediaTime()
                let dt = CGFloat(now - last)
                last = now
                let cur = cursor()
                let next = JoystickMath.stepCursor(
                    cur, deflection: deflection, dt: dt, aspect: aspect, speed: speed
                )
                if next != cur {
                    onCursorMove(next, leftButtonDown)
                }
            }
        }
    }

    private func handlePill(currentCenter: CGPoint, clampedSize: CGSize) -> some View {
        HStack(spacing: 4) {
            Image(systemName: "circle.grid.2x2.fill")
                .font(.system(size: 9, weight: .semibold))
                .foregroundStyle(Color.white.opacity(0.6))
                .padding(.leading, 4)
                .accessibilityHidden(true)
            Text(badgeTitle)
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(.white)
                .padding(.horizontal, 6)
                .padding(.vertical, 3)
        }
        .padding(.horizontal, 4)
        .padding(.vertical, 2)
        .background(Color.black.opacity(0.78), in: Capsule())
        .overlay(Capsule().strokeBorder(Color.white.opacity(0.22), lineWidth: 0.5))
        .contentShape(Capsule())
        .gesture(
            DragGesture(minimumDistance: 3, coordinateSpace: .global)
                .onChanged { value in
                    guard area.width > 0, area.height > 0 else { return }
                    let start = dragStartCenter ?? currentCenter
                    if dragStartCenter == nil { dragStartCenter = start }
                    let raw = CGPoint(
                        x: (start.x + value.translation.width) / area.width,
                        y: (start.y + value.translation.height) / area.height
                    )
                    let clamped = JoystickMath.clampedCenter(normalized: raw, area: area, widgetSize: clampedSize)
                    posX = Double(clamped.x / area.width)
                    posY = Double(clamped.y / area.height)
                }
                .onEnded { _ in dragStartCenter = nil }
        )
    }

    private var mousePadBody: some View {
        VStack(spacing: 6) {
            HStack(spacing: 6) {
                pointerWheel(size: 96, puckSize: 40)
                scrollWheelStrip(height: 96)
            }
            HStack(spacing: 6) {
                leftMouseButton
                rightMouseButton
            }
            .frame(width: 130, height: 34)
        }
        .padding(7)
        .background(Color.black.opacity(0.62), in: RoundedRectangle(cornerRadius: 22, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 22, style: .continuous)
                .strokeBorder(Color.white.opacity(0.18), lineWidth: 0.8)
        )
    }

    private func pointerWheel(size: CGFloat, puckSize: CGFloat) -> some View {
        let labels = ["▲", "◀", "▼", "▶"]
        let travel = size * 0.30
        let ringR = size * 0.36
        let puckOffset = CGSize(
            width: originShift.width + deflection.x * travel,
            height: originShift.height + deflection.y * travel
        )
        return ZStack {
            Circle()
                .fill(Color.black.opacity(0.68))
                .frame(width: size, height: size)
                .overlay(Circle().strokeBorder(Color.white.opacity(0.22), lineWidth: 1))

            ForEach(0..<4, id: \.self) { idx in
                let angle = [-Double.pi / 2, Double.pi, Double.pi / 2, 0][idx]
                Text(labels[idx])
                    .font(.system(size: 10, weight: .bold, design: .rounded))
                    .foregroundStyle(Color.white.opacity(0.42))
                    .offset(
                        x: originShift.width * 0.4 + CGFloat(cos(angle)) * ringR,
                        y: originShift.height * 0.4 + CGFloat(sin(angle)) * ringR
                    )
                    .allowsHitTesting(false)
            }

            Circle()
                .fill(
                    RadialGradient(
                        colors: [Color.white.opacity(0.96), Color.white.opacity(0.72)],
                        center: .topLeading, startRadius: 2, endRadius: puckSize
                    )
                )
                .frame(width: puckSize, height: puckSize)
                .shadow(color: .black.opacity(0.45), radius: 4, y: 2)
                .overlay(
                    Circle().strokeBorder(leftButtonDown ? Color.accentColor : Color.white, lineWidth: leftButtonDown ? 2 : 0.5)
                )
                .offset(puckOffset)
                .allowsHitTesting(false)

            MultiTouchSurface(
                onBegan: { p in
                    touchingStick = true
                    peakDeflection = 0
                    let c = size / 2
                    originShift = JoystickMath.clampOriginOffset(
                        dx: p.x - c, dy: p.y - c, maxShift: size * 0.14
                    )
                },
                onMoved: { start, cur, _ in
                    let d = JoystickMath.deflection(dx: cur.x - start.x, dy: cur.y - start.y, maxTravel: travel)
                    deflection = d
                    peakDeflection = max(peakDeflection, hypot(d.x, d.y))
                },
                onEnded: { duration, cancelled in
                    let wasTap = !cancelled
                        && duration <= JoystickMath.tapMaxDuration
                        && peakDeflection <= JoystickMath.tapMaxDeflection
                    touchingStick = false
                    withAnimation(.spring(response: 0.2, dampingFraction: 0.72)) {
                        deflection = .zero
                        originShift = .zero
                    }
                    if wasTap && !leftButtonDown {
                        UIImpactFeedbackGenerator(style: .light).impactOccurred()
                        onLeftClick()
                    }
                }
            )
            .clipShape(Circle())
        }
        .frame(width: size, height: size)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(say("右摇杆（指针控制）", "Right joystick (pointer)"))
    }

    private var leftMouseButton: some View {
        ZStack {
            Text(say("左键", "Left"))
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(leftButtonDown ? Color.black : .white)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(
                    leftButtonDown ? Color.white : Color.white.opacity(0.14),
                    in: RoundedRectangle(cornerRadius: 11, style: .continuous)
                )
                .allowsHitTesting(false)

            MultiTouchSurface(
                onBegan: { _ in
                    if !leftButtonDown {
                        leftButtonDown = true
                        UIImpactFeedbackGenerator(style: .light).impactOccurred()
                        onDragBegin(cursor())
                    }
                },
                onMoved: { _, _, _ in },
                onEnded: { _, _ in
                    releaseLeftButton()
                }
            )
            .clipShape(RoundedRectangle(cornerRadius: 11, style: .continuous))
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(say("鼠标左键（按住可拖拽）", "Left mouse button (hold to drag)"))
        .accessibilityAddTraits(.isButton)
    }

    private var rightMouseButton: some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            releaseLeftButton()
            onRightClick()
        } label: {
            Text(say("右键", "Right"))
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(.white)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Color.white.opacity(0.14), in: RoundedRectangle(cornerRadius: 11, style: .continuous))
                .contentShape(RoundedRectangle(cornerRadius: 11, style: .continuous))
        }
        .buttonStyle(.plain)
        .accessibilityLabel(say("鼠标右键", "Right mouse button"))
    }

    private func scrollWheelStrip(height: CGFloat) -> some View {
        ZStack {
            VStack(spacing: 5) {
                Image(systemName: "chevron.up").font(.system(size: 8, weight: .bold))
                ForEach(0..<4, id: \.self) { _ in
                    Capsule()
                        .fill(Color.white.opacity(scrollingWheel ? 0.85 : 0.38))
                        .frame(width: 12, height: 2)
                }
                Image(systemName: "chevron.down").font(.system(size: 8, weight: .bold))
            }
            .foregroundStyle(Color.white.opacity(scrollingWheel ? 0.95 : 0.55))
            .frame(width: 28, height: height)
            .background(
                Color.white.opacity(scrollingWheel ? 0.22 : 0.10),
                in: RoundedRectangle(cornerRadius: 14, style: .continuous)
            )
            .overlay(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(Color.white.opacity(0.18), lineWidth: 0.6)
            )
            .allowsHitTesting(false)

            MultiTouchSurface(
                onBegan: { _ in
                    scrollingWheel = true
                    wheelDetentCarry = 0
                },
                onMoved: { _, _, delta in
                    guard abs(delta.y) > 0.2 else { return }
                    onScroll(Double(-delta.y * 2.4))
                    wheelDetentCarry += abs(delta.y)
                    if wheelDetentCarry >= 18 {
                        wheelDetentCarry = 0
                        UIImpactFeedbackGenerator(style: .soft).impactOccurred(intensity: 0.45)
                    }
                },
                onEnded: { _, _ in
                    scrollingWheel = false
                    wheelDetentCarry = 0
                }
            )
            .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
        }
        .frame(width: 28, height: height)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(say("鼠标滚轮（上下滑动滚动）", "Scroll wheel strip"))
    }

    private func releaseLeftButton() {
        guard leftButtonDown else { return }
        leftButtonDown = false
        onDragEnd(cursor())
    }

    private func stopActive() {
        touchingStick = false
        scrollingWheel = false
        deflection = .zero
        originShift = .zero
        releaseLeftButton()
    }
}

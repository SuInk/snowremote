import SwiftUI

struct GameKey: Codable, Identifiable, Equatable {
    var id: String
    var x, y: Double
    var size = 50.0
    var opacity = 0.68
    var name = ""

    static let choices = ["m0", "m1", "m2", "shift", "space", "escape", "tab", "enter"]
        + "bcefghijklmnopqrtuvxyz1234567890".map(String.init)
    static func bindingTitle(_ id: String) -> String {
        let label = title(id)
        let binding = ["m0": "LMB", "m1": "RMB", "m2": "MMB"][id] ?? id.uppercased()
        return label == binding ? label : label + " · " + binding
    }

    static func title(_ key: String) -> String {
        switch key {
        case "m0": return say("攻击", "Attack")
        case "m1": return say("格挡", "Parry")
        case "m2": return say("锁定", "Lock")
        case "shift": return say("闪避", "Dodge")
        case "escape": return "Esc"
        default: return key.uppercased()
        }
    }

    static func code(_ keys: [GameKey]) -> String {
        guard let data = try? JSONEncoder().encode(keys) else { return "" }
        return "SR1-" + data.base64EncodedString()
    }

    static func decode(_ text: String) -> [GameKey]? {
        let code = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard code.hasPrefix("SR1-"), code.utf8.count <= 32768,
              let data = Data(base64Encoded: String(code.dropFirst(4))),
              let items = try? JSONDecoder().decode([GameKey].self, from: data),
              items.count <= choices.count, Set(items.map(\.id)).count == items.count,
              items.allSatisfy({ choices.contains($0.id) && (0...1).contains($0.x) && (0...1).contains($0.y)
                  && (40...90).contains($0.size) && (0.2...1).contains($0.opacity) && $0.name.utf8.count <= 192 })
        else { return nil }
        return items
    }

    static func preset(wide: Bool) -> [GameKey] {
        guard !wide else { return silver }
        let positions = [(0.84, 0.73), (0.60, 0.73), (0.85, 0.40), (0.72, 0.86),
                         (0.85, 0.56), (0.62, 0.56), (0.62, 0.40)]
        return zip(silver, positions).map { key, position in
            var result = key
            result.x = position.0
            result.y = position.1
            return result
        }
    }

    static let silver = [
        GameKey(id: "m0", x: 0.88, y: 0.72, size: 64),
        GameKey(id: "m1", x: 0.73, y: 0.72),
        GameKey(id: "m2", x: 0.90, y: 0.34),
        GameKey(id: "shift", x: 0.80, y: 0.91),
        GameKey(id: "e", x: 0.80, y: 0.53),
        GameKey(id: "q", x: 0.67, y: 0.52),
        GameKey(id: "f", x: 0.58, y: 0.72)
    ]
}

struct GamePad<Stick: View>: View {
    let session: StreamSession
    let pointerVisible: Bool
    @AppStorage("gameAutoMenu") private var autoMenu = false
    let stick: (Bool, Bool) -> Stick
    @AppStorage(JoystickAction.key) private var layout = JoystickAction.dual.rawValue
    @State private var enabled = false
    @Environment(\.scenePhase) private var phase

    var body: some View {
        if layout == JoystickAction.wasd.rawValue && session.supportsGameInput {
            ZStack(alignment: .top) {
                if enabled && autoMenu && pointerVisible {
                    Button(say("恢复游戏视角", "Resume camera")) { autoMenu = false }
                        .buttonStyle(.borderedProminent).controlSize(.small).padding(.top, 8)
                } else if enabled {
                    GeometryReader { g in
                        let wide = g.size.width > g.size.height
                        GameBoard(look: session.gameLook, press: session.gamePress,
                                  area: g.size, wide: wide, enabled: $enabled) { stick(false, true) }
                            .id(wide)
                            .onAppear { session.gameCamera = true }
                            .onDisappear { session.gameCamera = false }
                    }
                } else {
                    stick(false, false)
                    Button(say("游戏视角", "Game camera")) { enabled = true }
                        .buttonStyle(.borderedProminent).controlSize(.small).padding(.top, 8)
                }
            }
            .quarterTurned(session.pictureTurned)
            .onChange(of: phase) { _, p in if p != .active { enabled = false } }
        } else {
            stick(session.pictureTurned, false).onAppear { enabled = false }
        }
    }
}

struct GameBoard<Stick: View>: View {
    let look: (CGPoint) -> Void
    let press: (String, Bool) -> Void
    let area: CGSize
    let wide: Bool
    @Binding var enabled: Bool
    let stick: () -> Stick
    @State private var keys = GameKey.silver
    @State private var editing = false
    @State private var selected: GameKey?
    @State private var reset = false
    @State private var importing = false
    @State private var code = ""
    @AppStorage("gameAutoMenu") private var autoMenu = false
    @AppStorage("gameCameraSpeed") private var speed = 2.0
    @AppStorage("gameCameraY") private var vertical = 2.0
    @AppStorage("gameCameraRight") private var rightOnly = false
    @AppStorage("gameCameraHold") private var hold = ""
    @State private var tuning = false
    @State private var dragging = ""
    @State private var held: [String: Int] = [:]

    // Dragging and a floating mouse button can hold the same physical button.
    private func button(_ id: String, _ down: Bool) {
        let before = held[id, default: 0]
        let count = max(0, before + (down ? 1 : -1))
        held[id] = count
        if (before == 0) != (count == 0) { press(id, down) }
    }

    private func endDrag() {
        if !dragging.isEmpty { button(dragging, false); dragging = "" }
    }

    private func move(_ delta: CGPoint) {
        look(CGPoint(x: delta.x * speed, y: delta.y * vertical))
    }

    private var storage: String { wide ? "silver.wide" : "silver.tall" }

    var body: some View {
        ZStack(alignment: .top) {
            if editing {
                Color.black.opacity(0.32).contentShape(Rectangle()).onTapGesture {}
            } else {
                MultiTouchSurface(onBegan: { _ in }, onMoved: { start, _, delta in
                    guard !rightOnly || start.x >= area.width / 2 else { return }
                    if dragging.isEmpty && !hold.isEmpty {
                        dragging = hold
                        button(hold, true)
                    }
                    move(delta)
                }, onEnded: { _, _ in endDrag() })
                .onDisappear { endDrag() }
                stick()
            }
            ForEach($keys) { $key in
                let id = key.id
                GameButton(key: $key, area: area, editing: editing, select: { selected = key },
                           send: { button(id, $0) }, drag: { delta in
                               if ["m0", "m1", "m2"].contains(id) { move(delta) }
                           })
            }
            HStack(spacing: 12) {
                if editing {
                    Menu(say("添加", "Add")) {
                        ForEach(GameKey.choices.filter { id in !keys.contains { $0.id == id } }, id: \.self) { id in
                            Button(GameKey.bindingTitle(id)) {
                                keys.append(GameKey(id: id, x: 0.48, y: 0.4))
                            }
                        }
                    }
                    Menu(say("方案", "Layout")) {
                        Button(say("白银之城", "Silver Palace")) { reset = true }
                        Button(say("复制方案码", "Copy layout code")) {
                            UIPasteboard.general.string = GameKey.code(keys)
                        }
                        Button(say("导入方案码", "Import layout code")) { code = ""; importing = true }
                    }
                } else {
                    Button(say("退出视角", "Exit camera")) { enabled = false }
                    Button(say("视角设置", "Camera")) { tuning = true }
                }
                Button(editing ? say("完成", "Done") : say("编辑按键", "Edit keys")) { editing.toggle() }
            }
            .font(.callout.bold()).foregroundStyle(.white).padding(10)
            .background(.black.opacity(0.76), in: Capsule()).padding(.top, 6)
        }
        .frame(width: area.width, height: area.height)
        .coordinateSpace(name: "board")
        .onAppear {
            if let data = UserDefaults.standard.data(forKey: storage),
               let saved = try? JSONDecoder().decode([GameKey].self, from: data) { keys = saved }
            else { keys = GameKey.preset(wide: wide) }
        }
        .onChange(of: keys) { _, value in
            UserDefaults.standard.set(try? JSONEncoder().encode(value), forKey: storage)
        }
        .confirmationDialog(say("恢复白银之城默认布局？", "Restore Silver Palace layout?"), isPresented: $reset) {
            Button(say("恢复", "Reset"), role: .destructive) { keys = GameKey.preset(wide: wide) }
        }
        .alert(say("替换当前悬浮按键", "Replace current buttons"), isPresented: $importing) {
            TextField(say("粘贴方案码", "Paste layout code"), text: $code)
                .textInputAutocapitalization(.never).autocorrectionDisabled()
            Button(say("取消", "Cancel"), role: .cancel) {}
            Button(say("导入", "Import")) {
                if let imported = GameKey.decode(code) { keys = imported }
            }.disabled(GameKey.decode(code) == nil)
        }
        .sheet(isPresented: $tuning) {
            NavigationStack {
                Form {
                    Picker(say("滑动时", "On swipe"), selection: $hold) {
                        Text(say("仅移动鼠标", "Move only")).tag("")
                        Text(say("按住左键", "Hold left")).tag("m0")
                        Text(say("按住右键", "Hold right")).tag("m1")
                        Text(say("按住中键", "Hold middle")).tag("m2")
                    }
                    Toggle(say("仅右半屏转视角", "Right half only"), isOn: $rightOnly)
                    Toggle(say("显示鼠标时收起按键", "Hide keys when cursor appears"), isOn: $autoMenu)
                    Text(say("横向灵敏度", "Horizontal") + String(format: "  %.1f×", speed))
                    Slider(value: $speed, in: 0.5...4, step: 0.1)
                    Text(say("纵向灵敏度", "Vertical") + String(format: "  %.1f×", vertical))
                    Slider(value: $vertical, in: 0.5...4, step: 0.1)
                }
                .navigationTitle(say("视角设置", "Camera")).navigationBarTitleDisplayMode(.inline)
                .toolbar { Button(say("完成", "Done")) { tuning = false } }
            }
        }
        .sheet(item: $selected) { item in
            GameKeyEditor(draft: item) { result in
                selected = nil
                keys = keys.compactMap { $0.id == item.id ? result : $0 }
            }
        }
    }
}

private struct GameKeyEditor: View {
    @State var draft: GameKey
    let save: (GameKey?) -> Void

    var body: some View {
        NavigationStack {
            Form {
                TextField(GameKey.title(draft.id), text: $draft.name)
                    .onChange(of: draft.name) { old, new in if new.utf8.count > 192 { draft.name = old } }
                Text(say("大小", "Size"))
                Slider(value: $draft.size, in: 40...90)
                Text(say("不透明度", "Opacity"))
                Slider(value: $draft.opacity, in: 0.2...1)
                Button(say("移除", "Remove"), role: .destructive) { save(nil) }
            }
            .navigationTitle(GameKey.bindingTitle(draft.id)).navigationBarTitleDisplayMode(.inline)
            .toolbar { Button(say("完成", "Done")) { save(draft) } }
        }
    }
}

private struct GameButton: View {
    @Binding var key: GameKey
    let area: CGSize
    let editing: Bool
    let select: () -> Void
    let send: (Bool) -> Void
    let drag: (CGPoint) -> Void
    @State private var held = false
    @GestureState private var offset = CGSize.zero

    private func center(_ delta: CGSize) -> CGPoint {
        let r = key.size / 2
        return CGPoint(x: min(area.width - r, max(r, key.x * area.width + delta.width)),
                       y: min(area.height - r, max(58 + r, key.y * area.height + delta.height)))
    }

    var body: some View {
        ZStack {
            Circle().fill(held ? Color.blue : Color.black)
            Circle().strokeBorder(.white, lineWidth: editing ? 2 : 1)
            Text(key.name.isEmpty ? GameKey.title(key.id) : key.name)
                .font(.system(size: 13, weight: .bold)).lineLimit(1).minimumScaleFactor(0.5)
                .foregroundStyle(.white).padding(4)
            if editing {
                Color.clear.contentShape(Rectangle())
                    .gesture(DragGesture(minimumDistance: 3, coordinateSpace: .named("board"))
                        .updating($offset) { value, state, _ in state = value.translation }
                        .onEnded { value in
                            let p = center(value.translation)
                            key.x = p.x / area.width
                            key.y = p.y / area.height
                        })
                    .onTapGesture(perform: select)
            } else {
                MultiTouchSurface(onBegan: { _ in held = true; send(true) },
                                  onMoved: { _, _, delta in drag(delta) }, onEnded: { _, _ in release() })
                    .onDisappear { release() }
            }
        }
        .frame(width: key.size, height: key.size)
        .opacity(editing || held ? 1 : key.opacity)
        .position(center(offset))
    }

    private func release() {
        if held { held = false; send(false) }
    }
}

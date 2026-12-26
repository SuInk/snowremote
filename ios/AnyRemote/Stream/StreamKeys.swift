import Foundation

/// A key of 快捷键. The Android app has the same ones in the same order (StreamKeys.kt).
struct StreamKey: Equatable {
    let label: String
    let name: String
    var modifiers: [String] = []

    /// ⌘ by itself: pressed, it stays down for the next key.
    static let command = StreamKey(label: "⌘", name: "cmd")

    /// The keys a phone lacks, ⌘ third, and the shortcuts after them.
    static let all: [StreamKey] = [
        .init(label: "Esc", name: "escape"), .init(label: "Tab", name: "tab"), .command,
        .init(label: "⌫", name: "backspace"), .init(label: "↩\u{FE0E}", name: "enter"),
        .init(label: "←", name: "left"), .init(label: "↑", name: "up"),
        .init(label: "↓", name: "down"), .init(label: "→", name: "right"),
        .init(label: "⌘C", name: "c", modifiers: ["cmd"]), .init(label: "⌘V", name: "v", modifiers: ["cmd"]),
        .init(label: "⌘Z", name: "z", modifiers: ["cmd"]), .init(label: "⌘A", name: "a", modifiers: ["cmd"]),
        .init(label: "⌘K", name: "k", modifiers: ["cmd"]), .init(label: "⌘Tab", name: "tab", modifiers: ["cmd"]),
        .init(label: "⌘↩\u{FE0E}", name: "enter", modifiers: ["cmd"]), .init(label: "^C", name: "c", modifiers: ["ctrl"]),
    ]

    /// What a key is pressed with while ⌘ is held: a shortcut keeps its own.
    static func held(_ modifiers: [String]) -> [String] { modifiers.isEmpty ? ["cmd"] : modifiers }

    /// The key that text typed while ⌘ is held stands for; nil when it is no single key (a word, Chinese).
    static func typed(_ text: String) -> StreamKey? {
        guard text.count == 1, let c = text.first, let a = c.asciiValue, (0x20...0x7E).contains(a) else { return nil }
        if c == " " { return StreamKey(label: "⌘", name: "space", modifiers: ["cmd"]) }
        return StreamKey(label: "⌘", name: c.lowercased(), modifiers: c.isUppercase ? ["cmd", "shift"] : ["cmd"])
    }
}

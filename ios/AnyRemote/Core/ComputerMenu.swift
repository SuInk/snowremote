import Foundation

/// What a computer's ⋯ opens.
enum ComputerPlace { case desktop, windows, terminals, newTerminal, chat, browse, forwards }

/// What is in a computer's ⋯, in order. Connected or not it is the same list, so that a thing is always
/// found in its place: not connected, picking one connects first. The Android app's is the same
/// (ComputerMenu.kt).
enum ComputerMenuItem: Equatable {
    case reconnect, desktop, windows, terminals, chat, browse, forwards, power, wake, edit, group, disconnect, delete

    /// live: connected, or on the way. failed: the last try to connect. gui: it has a screen.
    static func sections(live: Bool, failed: Bool, gui: Bool, power: Bool, wakes: Bool, saved: Bool) -> [[ComputerMenuItem]] {
        var use: [ComputerMenuItem] = gui ? [.desktop, .windows, .terminals] : [.terminals]
        use += [.chat, .browse, .forwards]
        // One place for its power: what it can do while on, waking it while off.
        if live, power { use.append(.power) } else if !live, wakes { use.append(.wake) }
        return [failed && !live ? [.reconnect] : [], use, [.edit, .group],
                live ? [.disconnect] : saved ? [.delete] : []].filter { !$0.isEmpty }
    }
}

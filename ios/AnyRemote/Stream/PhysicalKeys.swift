import UIKit

/// Hardware keyboard key mapping shared by StreamSession and RemoteDesktopSession on iPad/iPhone.
enum PhysicalKeys {
    static func arrowName(for usage: UIKeyboardHIDUsage) -> String? {
        switch usage {
        case .keyboardLeftArrow: return "left"
        case .keyboardRightArrow: return "right"
        case .keyboardUpArrow: return "up"
        case .keyboardDownArrow: return "down"
        default: return nil
        }
    }

    /// Uses "meta" (not "cmd") so Windows/Linux hosts treat it as Win/Super while macOS treats it as Command.
    static func modifierName(for usage: UIKeyboardHIDUsage) -> String? {
        switch usage {
        case .keyboardLeftControl, .keyboardRightControl: return "ctrl"
        case .keyboardLeftShift, .keyboardRightShift: return "shift"
        case .keyboardLeftAlt, .keyboardRightAlt: return "alt"
        case .keyboardLeftGUI, .keyboardRightGUI: return "meta"
        default: return nil
        }
    }

    static func functionOrNavName(for usage: UIKeyboardHIDUsage) -> String? {
        switch usage {
        case .keyboardEscape: return "escape"
        case .keyboardTab: return "tab"
        case .keyboardDeleteForward: return "delete"
        case .keyboardHome: return "home"
        case .keyboardEnd: return "end"
        case .keyboardPageUp: return "pageup"
        case .keyboardPageDown: return "pagedown"
        case .keyboardF1: return "f1"
        case .keyboardF2: return "f2"
        case .keyboardF3: return "f3"
        case .keyboardF4: return "f4"
        case .keyboardF5: return "f5"
        case .keyboardF6: return "f6"
        case .keyboardF7: return "f7"
        case .keyboardF8: return "f8"
        case .keyboardF9: return "f9"
        case .keyboardF10: return "f10"
        case .keyboardF11: return "f11"
        case .keyboardF12: return "f12"
        default: return nil
        }
    }

    static func shortcutKeyName(for usage: UIKeyboardHIDUsage) -> String? {
        if let nav = functionOrNavName(for: usage) { return nav }
        if let arrow = arrowName(for: usage) { return arrow }
        switch usage {
        case .keyboardReturnOrEnter, .keypadEnter: return "enter"
        case .keyboardDeleteOrBackspace: return "backspace"
        case .keyboardSpacebar: return "space"
        case .keyboardA: return "a"
        case .keyboardB: return "b"
        case .keyboardC: return "c"
        case .keyboardD: return "d"
        case .keyboardE: return "e"
        case .keyboardF: return "f"
        case .keyboardG: return "g"
        case .keyboardH: return "h"
        case .keyboardI: return "i"
        case .keyboardJ: return "j"
        case .keyboardK: return "k"
        case .keyboardL: return "l"
        case .keyboardM: return "m"
        case .keyboardN: return "n"
        case .keyboardO: return "o"
        case .keyboardP: return "p"
        case .keyboardQ: return "q"
        case .keyboardR: return "r"
        case .keyboardS: return "s"
        case .keyboardT: return "t"
        case .keyboardU: return "u"
        case .keyboardV: return "v"
        case .keyboardW: return "w"
        case .keyboardX: return "x"
        case .keyboardY: return "y"
        case .keyboardZ: return "z"
        case .keyboard0: return "0"
        case .keyboard1: return "1"
        case .keyboard2: return "2"
        case .keyboard3: return "3"
        case .keyboard4: return "4"
        case .keyboard5: return "5"
        case .keyboard6: return "6"
        case .keyboard7: return "7"
        case .keyboard8: return "8"
        case .keyboard9: return "9"
        case .keyboardHyphen: return "minus"
        case .keyboardEqualSign: return "equal"
        case .keyboardOpenBracket: return "bracketleft"
        case .keyboardCloseBracket: return "bracketright"
        case .keyboardBackslash: return "backslash"
        case .keyboardSemicolon: return "semicolon"
        case .keyboardQuote: return "quote"
        case .keyboardComma: return "comma"
        case .keyboardPeriod: return "period"
        case .keyboardSlash: return "slash"
        case .keyboardGraveAccentAndTilde: return "backquote"
        default: return nil
        }
    }
}

/// Tracks held physical keyboard modifiers and routes hardware key presses without breaking IME text entry.
final class PhysicalKeyState {
    private(set) var activeModifiers: [String] = []

    var hasShortcutModifier: Bool {
        activeModifiers.contains { $0 != "shift" }
    }

    func releaseAll(onKeyHold: (String, Bool, Bool) -> Void) {
        guard !activeModifiers.isEmpty else { return }
        let toRelease = activeModifiers
        activeModifiers.removeAll()
        for mod in toRelease {
            onKeyHold(mod, false, false)
        }
    }

    func handle(
        usage: UIKeyboardHIDUsage,
        isDown: Bool,
        typing: Bool,
        hasComposingText: Bool,
        onKeyHold: (String, Bool, Bool) -> Void,
        onShortcut: (String, [String]) -> Void
    ) -> Bool {
        if let mod = PhysicalKeys.modifierName(for: usage) {
            if isDown {
                let isRepeat = activeModifiers.contains(mod)
                if !isRepeat { activeModifiers.append(mod) }
                onKeyHold(mod, true, isRepeat)
            } else if let idx = activeModifiers.firstIndex(of: mod) {
                activeModifiers.remove(at: idx)
                onKeyHold(mod, false, false)
            }
            return true
        }

        let name: String?
        if hasShortcutModifier {
            name = PhysicalKeys.shortcutKeyName(for: usage)
        } else if !typing {
            if let nav = PhysicalKeys.functionOrNavName(for: usage) ?? PhysicalKeys.arrowName(for: usage) {
                name = nav
            } else {
                switch usage {
                case .keyboardReturnOrEnter, .keypadEnter: name = "enter"
                case .keyboardDeleteOrBackspace: name = "backspace"
                case .keyboardSpacebar: name = "space"
                default: name = nil
                }
            }
        } else if !hasComposingText {
            name = PhysicalKeys.functionOrNavName(for: usage) ?? PhysicalKeys.arrowName(for: usage)
        } else {
            switch usage {
            case .keyboardDeleteForward, .keyboardHome, .keyboardEnd, .keyboardPageUp, .keyboardPageDown,
                 .keyboardF1, .keyboardF2, .keyboardF3, .keyboardF4, .keyboardF5, .keyboardF6,
                 .keyboardF7, .keyboardF8, .keyboardF9, .keyboardF10, .keyboardF11, .keyboardF12:
                name = PhysicalKeys.functionOrNavName(for: usage)
            default:
                name = nil
            }
        }

        guard let keyName = name else { return false }
        if isDown {
            onShortcut(keyName, activeModifiers)
        }
        return true
    }
}

import UIKit
import XCTest
@testable import AnyRemote

final class PhysicalKeysTests: XCTestCase {
    private struct HoldEvent: Equatable {
        let name: String
        let down: Bool
        let isRepeat: Bool
    }

    private struct ShortcutEvent: Equatable {
        let name: String
        let modifiers: [String]
    }

    func testModifierHoldRepeatAndReleaseAll() {
        let state = PhysicalKeyState()
        var holds: [HoldEvent] = []
        var shortcuts: [ShortcutEvent] = []

        XCTAssertTrue(state.handle(usage: .keyboardLeftControl, isDown: true, typing: false, hasComposingText: false,
                                   onKeyHold: { holds.append(HoldEvent(name: $0, down: $1, isRepeat: $2)) },
                                   onShortcut: { shortcuts.append(ShortcutEvent(name: $0, modifiers: $1)) }))
        XCTAssertTrue(state.handle(usage: .keyboardLeftControl, isDown: true, typing: false, hasComposingText: false,
                                   onKeyHold: { holds.append(HoldEvent(name: $0, down: $1, isRepeat: $2)) },
                                   onShortcut: { shortcuts.append(ShortcutEvent(name: $0, modifiers: $1)) }))
        XCTAssertTrue(state.handle(usage: .keyboardLeftGUI, isDown: true, typing: false, hasComposingText: false,
                                   onKeyHold: { holds.append(HoldEvent(name: $0, down: $1, isRepeat: $2)) },
                                   onShortcut: { shortcuts.append(ShortcutEvent(name: $0, modifiers: $1)) }))
        XCTAssertEqual(state.activeModifiers, ["ctrl", "meta"])

        state.releaseAll { holds.append(HoldEvent(name: $0, down: $1, isRepeat: $2)) }
        XCTAssertTrue(state.activeModifiers.isEmpty)
        XCTAssertEqual(holds, [
            HoldEvent(name: "ctrl", down: true, isRepeat: false),
            HoldEvent(name: "ctrl", down: true, isRepeat: true),
            HoldEvent(name: "meta", down: true, isRepeat: false),
            HoldEvent(name: "ctrl", down: false, isRepeat: false),
            HoldEvent(name: "meta", down: false, isRepeat: false),
        ])
        XCTAssertTrue(shortcuts.isEmpty)
    }

    func testCtrlShiftShortcutForwardsWhileTyping() {
        let state = PhysicalKeyState()
        var shortcuts: [ShortcutEvent] = []
        let onHold: (String, Bool, Bool) -> Void = { _, _, _ in }
        let onShort: (String, [String]) -> Void = { shortcuts.append(ShortcutEvent(name: $0, modifiers: $1)) }

        _ = state.handle(usage: .keyboardLeftControl, isDown: true, typing: true, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort)
        _ = state.handle(usage: .keyboardLeftShift, isDown: true, typing: true, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort)
        XCTAssertTrue(state.handle(usage: .keyboardZ, isDown: true, typing: true, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))
        XCTAssertTrue(state.handle(usage: .keyboardZ, isDown: false, typing: true, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))

        XCTAssertEqual(shortcuts, [ShortcutEvent(name: "z", modifiers: ["ctrl", "shift"])])
    }

    func testImeTypingPreservesLettersAndComposingNavigation() {
        let state = PhysicalKeyState()
        var shortcuts: [ShortcutEvent] = []
        let onHold: (String, Bool, Bool) -> Void = { _, _, _ in }
        let onShort: (String, [String]) -> Void = { shortcuts.append(ShortcutEvent(name: $0, modifiers: $1)) }

        XCTAssertFalse(state.handle(usage: .keyboardA, isDown: true, typing: true, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))
        XCTAssertFalse(state.handle(usage: .keyboardReturnOrEnter, isDown: true, typing: true, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))
        XCTAssertFalse(state.handle(usage: .keyboardDeleteOrBackspace, isDown: true, typing: true, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))

        XCTAssertTrue(state.handle(usage: .keyboardEscape, isDown: true, typing: true, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))
        XCTAssertTrue(state.handle(usage: .keyboardTab, isDown: true, typing: true, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))
        XCTAssertTrue(state.handle(usage: .keyboardRightArrow, isDown: true, typing: true, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))

        XCTAssertFalse(state.handle(usage: .keyboardEscape, isDown: true, typing: true, hasComposingText: true, onKeyHold: onHold, onShortcut: onShort))
        XCTAssertFalse(state.handle(usage: .keyboardRightArrow, isDown: true, typing: true, hasComposingText: true, onKeyHold: onHold, onShortcut: onShort))
        XCTAssertTrue(state.handle(usage: .keyboardF5, isDown: true, typing: true, hasComposingText: true, onKeyHold: onHold, onShortcut: onShort))

        XCTAssertEqual(shortcuts, [
            ShortcutEvent(name: "escape", modifiers: []),
            ShortcutEvent(name: "tab", modifiers: []),
            ShortcutEvent(name: "right", modifiers: []),
            ShortcutEvent(name: "f5", modifiers: []),
        ])
    }

    func testNotTypingForwardsNavEnterBackspaceSpace() {
        let state = PhysicalKeyState()
        var shortcuts: [ShortcutEvent] = []
        let onHold: (String, Bool, Bool) -> Void = { _, _, _ in }
        let onShort: (String, [String]) -> Void = { shortcuts.append(ShortcutEvent(name: $0, modifiers: $1)) }

        XCTAssertTrue(state.handle(usage: .keyboardSpacebar, isDown: true, typing: false, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))
        XCTAssertTrue(state.handle(usage: .keyboardReturnOrEnter, isDown: true, typing: false, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))
        XCTAssertTrue(state.handle(usage: .keyboardDeleteOrBackspace, isDown: true, typing: false, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))
        XCTAssertFalse(state.handle(usage: .keyboardA, isDown: true, typing: false, hasComposingText: false, onKeyHold: onHold, onShortcut: onShort))

        XCTAssertEqual(shortcuts, [
            ShortcutEvent(name: "space", modifiers: []),
            ShortcutEvent(name: "enter", modifiers: []),
            ShortcutEvent(name: "backspace", modifiers: []),
        ])
    }
}

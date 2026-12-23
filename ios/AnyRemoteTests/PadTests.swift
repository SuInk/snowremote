import SwiftTerm
import XCTest
@testable import AnyRemote

final class PadTests: XCTestCase {
    private let upright = CGSize(width: 834, height: 1100), onItsSide = CGSize(width: 1210, height: 740)

    func testAWindowOpensWholeOnAnIPad() {
        XCTAssertEqual(PortraitMode.standard(pad: true), .fitWidth)
        XCTAssertEqual(PortraitMode.standard(pad: false), .columns)
        for space in [upright, onItsSide] {
            for (w, h) in [(1440.0, 900.0), (600.0, 1000.0)] {
                let s = PortraitMode.fitWidth.scale(w: w, h: h, in: space, pad: true)
                XCTAssertLessThanOrEqual(w * s, space.width + 0.001)
                XCTAssertLessThanOrEqual(h * s, space.height + 0.001)
            }
        }
    }

    func testAPhoneStillFillsItsWidth() {
        let s = PortraitMode.fitWidth.scale(w: 600, h: 1000, in: onItsSide, pad: false)
        XCTAssertEqual(600 * s, onItsSide.width, accuracy: 0.001)
        XCTAssertEqual(PortraitMode.columns.scale(w: 1440, h: 900, in: upright, pad: false), upright.height / 900, accuracy: 0.001)
    }

    func testATerminalNotLaidOutYetIsNotTheComputersSize() {
        XCTAssertFalse(TerminalView.laidOut(cols: 2))
        XCTAssertTrue(TerminalView.laidOut(cols: 38))
        let size = TerminalView(frame: .zero, font: TerminalFont.medium.font).openingSize
        XCTAssertGreaterThanOrEqual(size.cols, 20)
    }
}

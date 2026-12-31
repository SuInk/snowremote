import AVKit
import CoreVideo
import XCTest
@testable import AnyRemote

/// 画中画 (StreamPip).
final class StreamPipTests: XCTestCase {
    @MainActor func testBackgroundPipRequiresAnExplicitChoiceAndKeepsIt() {
        let defaults = UserDefaults.standard
        let key = StreamPip.autoKey
        let previous = defaults.object(forKey: key)
        defer { defaults.set(previous, forKey: key) }
        defaults.removeObject(forKey: key)
        XCTAssertFalse(StreamPip().enabled)
        defaults.set(true, forKey: key)
        XCTAssertTrue(StreamPip().enabled)
        defaults.set(false, forKey: key)
        XCTAssertFalse(StreamPip().enabled)
    }

    func testBeforeItOpensOnlyAPictureNowAndThen() {
        var f = PipFeed()
        let size = CGSize(width: 1920, height: 1200)
        XCTAssertTrue(f.take(size: size, at: 10, on: false)) // the first
        XCTAssertFalse(f.take(size: size, at: 10.02, on: false))
        XCTAssertFalse(f.take(size: size, at: 10.9, on: false))
        XCTAssertTrue(f.take(size: size, at: 11, on: false))
        XCTAssertTrue(f.take(size: CGSize(width: 800, height: 1600), at: 11.02, on: false)) // another shape
    }

    func testOnceOpenItGetsEveryPicture() {
        var f = PipFeed()
        for i in 0..<5 { XCTAssertTrue(f.take(size: CGSize(width: 1920, height: 1200), at: 10 + Double(i) / 60, on: true)) }
    }

    /// 恢复 is tapped in the app, which is left before the window is gone: nobody watches after that.
    @MainActor func testLeavingWhileItClosesStopsThePicture() {
        let pip = StreamPip(enabled: true)
        var left = 0
        pip.left = { left += 1 }
        pip.opens()
        pip.returns()
        XCTAssertTrue(pip.goesOn()) // still up
        XCTAssertEqual(left, 0)
        pip.closed()
        XCTAssertEqual(left, 1)
    }

    /// Its own button brings the app back: the picture goes on, unless the app never gets there.
    @MainActor func testComingBackKeepsThePictureUnlessItNeverHappens() async throws {
        let pip = StreamPip(enabled: true)
        pip.patience = 0.2
        var left = 0
        pip.left = { left += 1 }
        for (back, stops) in [(true, 0), (false, 1)] {
            pip.opens()
            XCTAssertTrue(pip.goesOn())
            pip.returns()
            pip.closed()
            XCTAssertEqual(left, 0)
            if back { pip.cameBack() }
            try await Task.sleep(for: .seconds(1))
            XCTAssertEqual(left, stops)
        }
    }

    @MainActor func testDisabledPipIgnoresStartsAndBackgroundChanges() {
        let pip = StreamPip(enabled: false)
        pip.opens()
        pip.toggle()
        XCTAssertFalse(pip.on)
        XCTAssertFalse(pip.goesOn())
        XCTAssertFalse(pip.away)
        pip.cameBack()
        XCTAssertFalse(pip.goesOn())
    }

    @MainActor func testDisabledPipDoesNotRegisterFramesWithTheSystem() throws {
        let context = try XCTUnwrap(CGContext(data: nil, width: 160, height: 90, bitsPerComponent: 8,
                                              bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
                                              bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        let picture = Picture(try XCTUnwrap(context.makeImage()))
        let pip = StreamPip(enabled: false)
        pip.show(picture)
        XCTAssertNil(pip.controller)
        guard StreamPip.supported else { return }
        pip.setEnabled(true)
        pip.show(picture)
        let old = try XCTUnwrap(pip.controller)
        pip.setEnabled(false)
        XCTAssertNil(old.contentSource)
        XCTAssertNil(old.delegate)
        pip.show(picture)
        XCTAssertNil(pip.controller)
        pip.setEnabled(true)
        pip.show(picture)
        XCTAssertNotNil(pip.controller)
        XCTAssertFalse(pip.controller === old)
        pip.pictureInPictureControllerWillStartPictureInPicture(old)
        XCTAssertFalse(pip.on)
        pip.setEnabled(false)
    }

    @MainActor func testSwitchingOffStopsOpenWindowAndRejectsLateStart() {
        let pip = StreamPip(enabled: true)
        var left = 0
        pip.left = { left += 1 }
        pip.opens()
        XCTAssertTrue(pip.goesOn())
        pip.setEnabled(false)
        pip.opens()
        XCTAssertFalse(pip.on)
        XCTAssertFalse(pip.goesOn())
        XCTAssertEqual(left, 1)
        pip.setEnabled(true)
        pip.opens()
        XCTAssertTrue(pip.goesOn())
    }

    @MainActor func testSwitchingOffCancelsPendingRestore() async throws {
        let pip = StreamPip(enabled: true)
        var left = 0
        pip.left = { left += 1 }
        pip.patience = 0.05
        pip.opens()
        XCTAssertTrue(pip.goesOn())
        pip.returns()
        pip.closed()
        pip.setEnabled(false)
        XCTAssertFalse(pip.goesOn())
        try await Task.sleep(for: .milliseconds(150))
        XCTAssertEqual(left, 1)
    }

    /// An older computer's JPEG pictures go in as video frames, the right way up.
    func testAnImageBecomesAVideoFrame() throws {
        let c = try XCTUnwrap(CGContext(data: nil, width: 4, height: 2, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
                                        bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        c.setFillColor(CGColor(red: 1, green: 0, blue: 0, alpha: 1))
        c.fill(CGRect(x: 0, y: 1, width: 4, height: 1)) // the top row
        let b = try XCTUnwrap(Picture(try XCTUnwrap(c.makeImage())).pixels())
        XCTAssertEqual(CVPixelBufferGetWidth(b), 4)
        XCTAssertEqual(CVPixelBufferGetHeight(b), 2)
        XCTAssertNotNil(CVPixelBufferGetIOSurface(b))
        CVPixelBufferLockBaseAddress(b, .readOnly)
        defer { CVPixelBufferUnlockBaseAddress(b, .readOnly) }
        let p = try XCTUnwrap(CVPixelBufferGetBaseAddress(b)).assumingMemoryBound(to: UInt8.self)
        XCTAssertGreaterThan(p[2], 200) // red of the first row, BGRA
        XCTAssertEqual(p[CVPixelBufferGetBytesPerRow(b) + 2], 0)
    }
}

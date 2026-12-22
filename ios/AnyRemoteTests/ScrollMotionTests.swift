import XCTest
@testable import AnyRemote

// The same cases as the Android app's ScrollMotionTest.kt.
final class ScrollMotionTests: XCTestCase {
    func testASlowDragStillScrolls() {
        var rest = ScrollRest()
        var got = 0.0
        for _ in 0..<60 { got += rest.take(0, 0.25).1 }
        XCTAssertEqual(got, 15, accuracy: 0.5)
        for _ in 0..<60 { got += rest.take(0, -0.25).1 }
        XCTAssertEqual(got, 0, accuracy: 0.5)
    }

    func testAFlingSlowsDownAndStops() throws {
        var fling = try XCTUnwrap(ScrollFling(vx: 0, vy: -1500))
        var gone = 0.0, last = -Double.infinity, steps = 0
        while let (dx, dy) = fling.step(1.0 / 60) {
            XCTAssertEqual(dx, 0)
            XCTAssertGreaterThan(dy, last) // up the screen, less each time
            last = dy
            gone += dy
            steps += 1
            XCTAssertLessThan(steps, 200)
        }
        XCTAssertEqual(gone, -500, accuracy: 15)
    }

    func testTheSameDistanceAtAnyFrameRate() throws {
        func run(_ hz: Double) throws -> Double {
            var f = try XCTUnwrap(ScrollFling(vx: 1000, vy: 0)), sum = 0.0
            while let (dx, _) = f.step(1 / hz) { sum += dx }
            return sum
        }
        XCTAssertEqual(try run(60), try run(120), accuracy: 5)
    }

    func testLetGoAtRestStays() {
        XCTAssertNil(ScrollFling(vx: 0, vy: 0))
        XCTAssertNil(ScrollFling(vx: 100, vy: 50))
    }
}

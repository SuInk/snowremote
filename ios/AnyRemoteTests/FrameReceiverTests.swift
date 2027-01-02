@testable import AnyRemote
import XCTest

final class FrameReceiverTests: XCTestCase {
    private final class Decoder: StreamVideoDecoder {
        let hardware: Bool? = nil
        var decodeFrame: (Data) -> H264Decoder.Result = { _ in .failed }
        func decode(_ data: Data, hevc: Bool) -> H264Decoder.Result { decodeFrame(data) }
    }

    private static func send(_ receiver: FrameReceiver, _ seq: Int64, key: Bool = true) {
        receiver.onFrame(1, codec: 2, width: 64, height: 64, seq: seq,
                         data: Data([0, 0, 1, key ? 0x65 : 0x41, UInt8(seq)]))
    }

    func testNewKeyframeSurvivesOlderDecodeFailure() {
        let decoder = Decoder()
        let receiver = FrameReceiver(decoder: decoder)
        let decoded = expectation(description: "replacement and its delta")
        decoded.expectedFulfillmentCount = 2
        decoder.decodeFrame = { [weak receiver] data in
            if data.last == 1, let receiver {
                Self.send(receiver, 2, key: false)
                Self.send(receiver, 3)
                Self.send(receiver, 4, key: false)
                return .failed
            }
            XCTAssertTrue(data.last == 3 || data.last == 4)
            decoded.fulfill()
            return .nothing
        }
        receiver.onNeedKeyframe = { XCTFail("replacement already queued") }
        Self.send(receiver, 1)
        wait(for: [decoded], timeout: 2)
    }

    func testFailedReplacementRetriesEvenWhenScreenGoesStill() {
        let receiver = FrameReceiver(decoder: Decoder())
        let retried = expectation(description: "second request without further input")
        var first: TimeInterval?
        receiver.onNeedKeyframe = { [weak receiver] in
            let now = ProcessInfo.processInfo.systemUptime
            if let first {
                XCTAssertGreaterThanOrEqual(now - first, 0.30)
                retried.fulfill()
            } else if let receiver {
                first = now
                Self.send(receiver, 2)
            }
        }
        Self.send(receiver, 1)
        wait(for: [retried], timeout: 2)
    }

    func testArrivalCancelsDeferredRequest() {
        let decoder = Decoder()
        decoder.decodeFrame = { _ in .nothing }
        let receiver = FrameReceiver(decoder: decoder)
        let redundant = expectation(description: "no request after recovery")
        redundant.isInverted = true
        var requests = 0
        receiver.onNeedKeyframe = {
            requests += 1
            if requests > 1 { redundant.fulfill() }
        }
        Self.send(receiver, 1, key: false)
        Self.send(receiver, 2, key: false)
        Self.send(receiver, 3)
        wait(for: [redundant], timeout: 0.6)
        XCTAssertEqual(requests, 1)
    }

    @MainActor
    func testInputWithoutPicturesRequestsOneRefresh() async throws {
        let check = InputPictureCheck()
        var requests = 0
        for _ in 0..<5 {
            check.afterInput(delay: .milliseconds(20)) { requests += 1 }
        }
        try await Task.sleep(for: .milliseconds(150))
        XCTAssertEqual(requests, 1)
        check.afterInput(delay: .milliseconds(20)) { requests += 1 }
        check.cancel()
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(requests, 1)
    }
}

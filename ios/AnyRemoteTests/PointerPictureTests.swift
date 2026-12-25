import XCTest
@testable import AnyRemote

final class PointerPictureTests: XCTestCase {
    func testReadsTheComputersPointer() throws {
        let png = UIGraphicsImageRenderer(size: CGSize(width: 9, height: 18)).pngData { $0.fill(CGRect(x: 0, y: 0, width: 9, height: 18)) }
        let json = #"{"png":"\#(png.base64EncodedString())","width":9,"height":18,"hot_x":4,"hot_y":9.5}"#
        let p = try XCTUnwrap(PointerPicture(json: Data(json.utf8)))
        XCTAssertEqual(p.size, CGSize(width: 9, height: 18))
        XCTAssertEqual(p.hotSpot, CGPoint(x: 4, y: 9.5))
    }

    func testNoPictureLeavesTheArrow() {
        XCTAssertNil(PointerPicture(json: Data(#"{"width":0,"height":0,"hot_x":0,"hot_y":0}"#.utf8)))
        XCTAssertNil(PointerPicture(json: Data("nonsense".utf8)))
    }
}

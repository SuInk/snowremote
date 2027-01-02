import XCTest
@testable import AnyRemote

final class GamePadTests: XCTestCase {
    func testSilverPalaceKeysAndLayout() throws {
        let choices = Set(GameKey.choices)
        XCTAssertEqual(choices.count, GameKey.choices.count)
        XCTAssertTrue(choices.isDisjoint(with: ["w", "a", "s", "d"]))
        for wide in [false, true] {
            var keys = GameKey.preset(wide: wide)
            XCTAssertEqual(keys.map(\.id), ["m0", "m1", "m2", "shift", "e", "q", "f"])
            XCTAssertTrue(keys.allSatisfy { choices.contains($0.id) })
            for (i, a) in keys.enumerated() {
                for b in keys.dropFirst(i + 1) {
                    let dx = (a.x - b.x) * (wide ? 600 : 320)
                    let dy = (a.y - b.y) * (wide ? 320 : 520)
                    XCTAssertTrue(abs(dx) >= (a.size + b.size) / 2 || abs(dy) >= (a.size + b.size) / 2)
                }
            }
            keys[0].name = "普攻"
            keys[0].size = 74
            XCTAssertEqual(GameKey.decode(GameKey.code(keys)), keys)
            XCTAssertTrue(GameKey.decode(GameKey.code([keys[0], keys[0]])) == nil)
            XCTAssertTrue(GameKey.decode("SR1-???") == nil)
            let data = try JSONEncoder().encode(keys)
            XCTAssertEqual(try JSONDecoder().decode([GameKey].self, from: data), keys)
        }
    }
}

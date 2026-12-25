import XCTest
@testable import AnyRemote

final class FeedbackTests: XCTestCase {
    func testSignedOutItTakesAnEmail() {
        for (contact, ok) in [("", false), ("微信 abc", false), ("a@b", false), (" a@example.com ", true)] {
            XCTAssertEqual(FeedbackView.contactOK(contact, signedIn: false), ok, contact)
        }
        XCTAssertTrue(FeedbackView.contactOK("", signedIn: true))
    }
}

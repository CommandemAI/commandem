import XCTest
@testable import CommandemMenuBar

@MainActor
final class PinnedLinksRemovalTests: XCTestCase {
    func testExactByteRemovalPreservesCanonicalEquivalentOtherURI() {
        let composed = "https://fixture.invalid/caf\u{e9}", decomposed = "https://fixture.invalid/cafe\u{301}"
        XCTAssertEqual(composed, decomposed, "the before algorithm uses canonical String equality")
        let remaining = PinnedLinksPaneView.removing(composed, from: [composed, decomposed])
        XCTAssertEqual(remaining.count, 1)
        XCTAssertTrue(remaining.first?.utf8.elementsEqual(decomposed.utf8) == true)
    }

    func testOrdinaryRemovalStillKeepsOtherURLsInOriginalOrder() {
        let urls = ["https://fixture.invalid/a", "https://fixture.invalid/b", "https://fixture.invalid/c"]
        XCTAssertEqual(PinnedLinksPaneView.removing(urls[1], from: urls), [urls[0], urls[2]])
        XCTAssertEqual(PinnedLinksPaneView.removing("https://fixture.invalid/absent", from: urls), urls)
    }
}

import AppKit
import XCTest
@testable import CommandemMenuBar

final class PinnedLinksFindTests: XCTestCase {
    func testMatchingIsCaseInsensitiveAndClearRestoresOriginalPositions() {
        let links = ["https://beta.example/status", "https://alpha.example/docs", "https://alpha.example/issues"]
        let selected = PinnedLinksFind.matches(in: links, query: "ALPHA")
        XCTAssertEqual(selected.map(\.originalIndex), [1, 2])
        XCTAssertEqual(selected.map(\.url), Array(links.dropFirst()))
        XCTAssertTrue(PinnedLinksFind.matches(in: links, query: "absent").isEmpty)
        XCTAssertEqual(PinnedLinksFind.matches(in: links, query: "").map(\.url), links)
        XCTAssertTrue(PinnedLinksFind.matches(in: [], query: "").isEmpty)
    }

    func testCompleteURLRemainsSearchableBeyondTheDisplayFold() {
        let url = "https://example.invalid/" + String(repeating: "x", count: 1000) + "/rare-target"
        let matches = PinnedLinksFind.matches(in: [url], query: "RARE-TARGET")
        XCTAssertEqual(matches.count, 1)
        let page = PinnedLinksFind.page(matches, number: 0, busy: false)
        XCTAssertFalse(page.text.string.contains("rare-target"))
        XCTAssertEqual(PinnedLinksFind.resolve(PinnedLinksFind.actionURL(.open, for: url), in: [url]), .open(url))
    }

    func testFilteredAndReorderedActionsKeepOriginalURLIdentity() {
        let links = ["https://beta.example/", "https://alpha.example/one", "https://alpha.example/two"]
        let filtered = PinnedLinksFind.matches(in: links, query: "two")
        let action = PinnedLinksFind.actionURL(.remove, for: filtered[0].url)
        XCTAssertEqual(PinnedLinksFind.resolve(action, in: links), .remove(links[2]))
        XCTAssertEqual(PinnedLinksFind.resolve(action, in: Array(links.reversed())), .remove(links[2]))
        XCTAssertNil(PinnedLinksFind.resolve(action, in: Array(links.prefix(2))), "a stale token must not retarget a current filtered position")
        XCTAssertNil(PinnedLinksFind.resolve(action, in: ["https://alpha.example/TWO"]), "URL paths keep exact identity")
    }

    func testActionAdmissionRejectsForeignOrModifiedTokens() throws {
        let url = "https://example.invalid/a", action = PinnedLinksFind.actionURL(.open, for: url)
        let good = action.absoluteString
        let invalid = [good + "?query=x", good + "#fragment", good.replacingOccurrences(of: "commandem:", with: "https:"),
                       good.replacingOccurrences(of: "pinned-link", with: "foreign"), good.replacingOccurrences(of: "/open/", with: "/OPEN/"),
                       good.replacingOccurrences(of: "/open/", with: "/remove/extra/"), "commandem://pinned-link/open/not-a-digest"]
        for value in invalid { XCTAssertNil(PinnedLinksFind.resolve(try XCTUnwrap(URL(string: value)), in: [url])) }
        XCTAssertNil(PinnedLinksFind.resolve(action, in: []))
    }

    func testCanonicalEquivalentURLChangeCannotReuseAnActionToken() {
        let composed = "https://example.invalid/caf\u{e9}", decomposed = "https://example.invalid/cafe\u{301}"
        XCTAssertEqual(composed, decomposed, "control distinguishes String equality from byte identity")
        let token = PinnedLinksFind.actionURL(.remove, for: composed)
        XCTAssertNil(PinnedLinksFind.resolve(token, in: [decomposed]))
        let retained = PinnedLinksFind.removing(composed, from: [composed, decomposed])
        XCTAssertEqual(retained.count, 1)
        XCTAssertTrue(retained.first?.utf8.elementsEqual(decomposed.utf8) == true)
        let memo = PinnedLinksFind.Memo()
        _ = memo.matches(in: [composed], query: "")
        let result = memo.matches(in: [decomposed], query: "")
        XCTAssertTrue(result[0].url.utf8.elementsEqual(decomposed.utf8))
    }

    func testEveryMatchingURLIsReachableAcrossBoundedPages() {
        let urls = (0..<200).map { "https://fixture.invalid/\($0)/e" + String(repeating: "\u{301}", count: 2000) }
        let matching = PinnedLinksFind.matches(in: urls, query: "FIXTURE")
        let first = PinnedLinksFind.page(matching, number: 0, busy: false)
        var visited: [String] = []
        for number in 0..<first.count {
            let page = PinnedLinksFind.page(matching, number: number, busy: false)
            XCTAssertLessThanOrEqual(page.entries.count, PinnedLinksFind.pageSize)
            XCTAssertLessThanOrEqual(page.text.string.utf8.count, DisplaySlice.cap)
            visited += page.entries.map(\.url)
        }
        XCTAssertEqual(visited, urls)
        XCTAssertGreaterThan(first.count, 1)
        XCTAssertEqual(PinnedLinksFind.page(matching, number: 999, busy: false).number, first.count - 1)
        XCTAssertEqual(PinnedLinksFind.page(matching, number: -1, busy: false).number, 0)
    }

    func testDisplayedLabelsUseUTF16BoundWithoutCuttingSurrogates() {
        for url in ["x" + String(repeating: "🙂", count: 300), "e" + String(repeating: "\u{301}", count: 10000)] {
            let label = PinnedLinksFind.label(url)
            XCTAssertLessThanOrEqual(label.utf16.count, PinnedLinksFind.labelUTF16Cap + 1)
            XCTAssertLessThanOrEqual(label.utf8.count, (PinnedLinksFind.labelUTF16Cap + 1) * 3)
            XCTAssertFalse(label.contains("\u{fffd}"))
        }
    }

    func testBusyDocumentKeepsOpenButDisablesRemove() {
        let url = "https://fixture.invalid/docs"
        let page = PinnedLinksFind.page(PinnedLinksFind.matches(in: [url], query: ""), number: 0, busy: true)
        var actions: [URL] = []
        page.text.enumerateAttribute(.link, in: NSRange(location: 0, length: page.text.length)) { value, _, _ in
            if let url = value as? URL { actions.append(url) }
        }
        XCTAssertEqual(actions, [PinnedLinksFind.actionURL(.open, for: url)])
        XCTAssertTrue(page.text.string.contains("Remove"))
    }
}

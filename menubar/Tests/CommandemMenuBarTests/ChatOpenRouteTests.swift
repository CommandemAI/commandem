import AppKit
import XCTest
@testable import CommandemMenuBar

// commandem://chat/open?lane=<ref>: URL parsing, the resolver's JSON, and the
// clickable link in transcript prose. Pure; nothing here opens a window.
final class ChatOpenRouteTests: XCTestCase {

    private func links(_ s: NSAttributedString) -> [String] {
        var out: [String] = []
        s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, _, _ in
            if let u = v as? URL { out.append(u.absoluteString) }
        }
        return out
    }

    func testParsesNameKeyAndAddress() throws {
        let name = try XCTUnwrap(URL(string: "commandem://chat/open?lane=@commandem-claude-18"))
        XCTAssertEqual(ChatOpenRoute.laneRef(name), "@commandem-claude-18")
        let key = try XCTUnwrap(URL(string: "commandem://chat/open?lane=Commandem%01tab:7"))
        XCTAssertEqual(ChatOpenRoute.laneRef(key), "Commandem\u{01}tab:7")
        let addr = try XCTUnwrap(URL(string: "commandem://chat/open?lane=claude@0f8fad5b-d9cb-469f-a165-70867728950e"))
        XCTAssertEqual(ChatOpenRoute.laneRef(addr), "claude@0f8fad5b-d9cb-469f-a165-70867728950e")
    }

    func testRejectsOtherURLsAndEmptyLanes() throws {
        for raw in ["commandem://chat/open", "commandem://chat/open?lane=", "commandem://chat/open?lane=%20",
                    "commandem://chat/close?lane=@a", "commandem://open/chat", "https://chat/open?lane=@a"] {
            XCTAssertNil(ChatOpenRoute.laneRef(try XCTUnwrap(URL(string: raw))), raw)
        }
        XCTAssertTrue(ChatOpenRoute.isChatOpen(try XCTUnwrap(URL(string: "commandem://chat/open"))))
    }

    func testBuiltURLRoundTrips() throws {
        let ref = "Commandem\u{01}tab:7"
        let url = try XCTUnwrap(ChatOpenRoute.url(forLane: ref))
        XCTAssertEqual(ChatOpenRoute.laneRef(url), ref)
    }

    func testDecodesResolverJSON() {
        let ok = #"{"schema_version":1,"lane":{"kind":"name","project":"Commandem","preference_key":"Commandem\u0001tab:7"}}"#
        XCTAssertEqual(ChatOpenRoute.target(fromResolveJSON: Data(ok.utf8)),
                       ChatOpenRoute.Target(project: "Commandem", preferenceKey: "Commandem\u{01}tab:7"))
        XCTAssertNil(ChatOpenRoute.target(fromResolveJSON: Data("".utf8)))
        XCTAssertNil(ChatOpenRoute.target(fromResolveJSON: Data(#"{"lane":{"project":"","preference_key":"k"}}"#.utf8)))
    }

    func testNotFoundMessageNamesTheLane() {
        XCTAssertTrue(ChatOpenRoute.notFoundMessage("@gone").contains("@gone"))
        XCTAssertFalse(ChatOpenRoute.notFoundMessage("@gone").contains("\u{2014}"))
    }

    func testLinkifiesRawURLInProse() {
        let s = NSMutableAttributedString(string: "open commandem://chat/open?lane=@commandem-claude-18, then reply")
        ChatOpenRoute.linkify(s)
        XCTAssertEqual(links(s), ["commandem://chat/open?lane=@commandem-claude-18"],
                       "trailing punctuation stays outside the link")
    }

    func testLinkifyLeavesPlainTextAndExistingLinksAlone() {
        let plain = NSMutableAttributedString(string: "no link, just commandem://open/Commandem here")
        ChatOpenRoute.linkify(plain)
        XCTAssertTrue(links(plain).isEmpty)
        let empty = NSMutableAttributedString(string: "see commandem://chat/open?lane= now")
        ChatOpenRoute.linkify(empty)
        XCTAssertTrue(links(empty).isEmpty, "a URL naming no lane is not a link")
        let linked = NSMutableAttributedString(string: "commandem://chat/open?lane=@a")
        let mine = URL(string: "https://example.test/")!
        linked.addAttribute(.link, value: mine, range: NSRange(location: 0, length: linked.length))
        ChatOpenRoute.linkify(linked)
        XCTAssertEqual(links(linked), [mine.absoluteString])
    }
}

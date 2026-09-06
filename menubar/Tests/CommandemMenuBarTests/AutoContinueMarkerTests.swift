import XCTest
@testable import CommandemMenuBar

/// Two auto-continue custom-prompt bugs from the 2026-09-06 owner report,
/// pinned so neither returns silently.
final class AutoContinueMarkerTests: XCTestCase {

    /// "auto-continue sent the word custom instead of my customized prompt":
    /// the wire always carried the real text, but the transcript marker showed
    /// only the kind string -- literally "custom". The marker must show the
    /// text that was sent.
    func testCustomMarkerShowsTheSentTextNotTheWordCustom() {
        let l = CommandemChat.autoMarkerLabel(kind: "custom", remaining: 3,
                                              sentText: "finish the R4 writeup then run the tests")
        XCTAssertTrue(l.contains("finish the R4 writeup"), l)
        XCTAssertFalse(l.contains(": custom"), "kind label leaked instead of the text: \(l)")
    }

    func testComposedKindsKeepTheirLabel() {
        let l = CommandemChat.autoMarkerLabel(kind: "general", remaining: 5, sentText: "long boilerplate")
        XCTAssertTrue(l.contains("general"), l)
        XCTAssertFalse(l.contains("boilerplate"), "composed prompt should stay compact: \(l)")
    }

    func testLongCustomTextIsClipped() {
        let l = CommandemChat.autoMarkerLabel(kind: "custom", remaining: 1,
                                              sentText: String(repeating: "x", count: 400))
        XCTAssertLessThan(l.count, 160, "marker must stay compact: \(l.count) chars")
    }

    /// "why does it lose your text if you switch between the windows": the
    /// save semantics over per-scope drafts. A visited-and-edited scope writes;
    /// an emptied scope removes; an unvisited scope is untouched (absent).
    func testResolvedWritesCommitEveryTouchedScopeAndOnlyThose() {
        let w = ContinueTextEditor.resolvedWrites(drafts: [.chat: "per-project text", .all: "  "])
        XCTAssertEqual(w[.chat], "per-project text")
        XCTAssertEqual(w[.all], String??.some(nil), "blank draft must REMOVE the key")
        let partial = ContinueTextEditor.resolvedWrites(drafts: [.all: "global text"])
        XCTAssertNil(partial[.chat] as Any?, "unvisited scope must be untouched")
        XCTAssertEqual(partial[.all], "global text")
    }
}

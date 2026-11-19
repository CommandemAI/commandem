import AppKit
import XCTest
@testable import CommandemMenuBar

/// Contracts for the TextKit hunk-staging document (phase 146 detail:Diff
/// endgame): link routing, line caps, coloring, and the rebuild key.
final class DiffDocTests: XCTestCase {

    private func hunk(_ file: String, body: String) -> CommandemDiff.Hunk {
        CommandemDiff.Hunk(filePath: file,
                         fileHeader: "diff --git a/\(file) b/\(file)\n--- a/\(file)\n+++ b/\(file)",
                         header: "@@ -1,3 +1,3 @@",
                         body: body)
    }

    func testLinkRoundTrip() {
        let u = DiffDoc.linkURL(action: "stage", index: 7)
        let hit = DiffDoc.parseLink(u)
        XCTAssertEqual(hit?.action, "stage")
        XCTAssertEqual(hit?.index, 7)
        XCTAssertNil(DiffDoc.parseLink(URL(string: "https://example.com/x")!),
                     "foreign links must not route to staging actions")
    }

    func testBuildCarriesActionsAndColors() {
        let doc = DiffDoc.build(hunks: [hunk("a.go", body: "-old\n+new\n ctx")],
                                staged: false, linkable: 1)
        let s = doc.string
        XCTAssertTrue(s.contains("[Stage hunk]"))
        XCTAssertTrue(s.contains("[Discard]"))
        var links: [URL] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let u = v as? URL { links.append(u) }
        }
        XCTAssertEqual(links.count, 2, "one stage + one discard link per hunk")
        XCTAssertTrue(s.contains("+new"))
        XCTAssertTrue(s.contains("-old"))
    }

    func testStagedModeDropsDiscard() {
        let doc = DiffDoc.build(hunks: [hunk("a.go", body: "+x")], staged: true, linkable: 1)
        XCTAssertTrue(doc.string.contains("[Unstage hunk]"))
        XCTAssertFalse(doc.string.contains("[Discard]"),
                       "staged mode has no discard (parity with the card list)")
    }

    func testUnlinkableHunkGetsNoActions() {
        let doc = DiffDoc.build(hunks: [hunk("a.go", body: "+x")], staged: false, linkable: 0)
        XCTAssertFalse(doc.string.contains("[Stage hunk]"),
                       "a display hunk with no raw counterpart cannot be staged")
    }

    func testMonsterLineIsCapped() {
        let doc = DiffDoc.build(hunks: [hunk("a.go", body: "+" + String(repeating: "m", count: 9000))],
                                staged: false, linkable: 1)
        for line in doc.string.split(separator: "\n") {
            XCTAssertLessThanOrEqual(line.count, DiffText.maxLineChars + 2,
                                     "a minified line must not typeset past the cap")
        }
    }

    func testDocKeyTracksContent() {
        let a = [hunk("a.go", body: "+x")]
        XCTAssertEqual(DiffDoc.docKey(hunks: a, staged: false),
                       DiffDoc.docKey(hunks: a, staged: false))
        XCTAssertNotEqual(DiffDoc.docKey(hunks: a, staged: false),
                          DiffDoc.docKey(hunks: a, staged: true))
        let b = [hunk("a.go", body: "+x\n+y")]
        XCTAssertNotEqual(DiffDoc.docKey(hunks: a, staged: false),
                          DiffDoc.docKey(hunks: b, staged: false))
    }
}

/// Diff line comments: anchors on the right lines, inline markers, wire decode.
final class DiffLineCommentsTests: XCTestCase {
    private let hunk = DiffLineCommentsTests.makeHunk()
    private static func makeHunk() -> CommandemDiff.Hunk {
        CommandemDiff.Hunk(filePath: "a.go",
            fileHeader: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go",
            header: "@@ -10,3 +20,4 @@ func x()",
            body: " ctx\n-gone\n+added\n+added2")
    }

    private func anchors(_ doc: NSAttributedString) -> [(Int, String)] {
        var out: [(Int, String)] = []
        doc.enumerateAttribute(DiffDoc.commentAnchorAttribute, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let a = v as? DiffCommentAnchor { out.append((a.line, a.text)) }
        }
        return out
    }

    func testNewStartLine() {
        XCTAssertEqual(DiffDoc.newStartLine("@@ -10,3 +20,4 @@ f"), 20)
        XCTAssertEqual(DiffDoc.newStartLine("@@ -0,0 +1 @@"), 1)
        XCTAssertNil(DiffDoc.newStartLine("not a header"))
    }

    func testAnchorsUseNewSideNumbersAndSkipRemovedLines() {
        let doc = DiffDoc.build(hunks: [hunk], staged: false, linkable: 0, commentable: true)
        let got = anchors(doc)
        XCTAssertEqual(got.map(\.0), [20, 21, 22], "context, +added, +added2; the removed line has no anchor")
        XCTAssertEqual(got.map(\.1), ["ctx", "added", "added2"])
    }

    func testNotCommentableWithoutTheFlag() {
        XCTAssertTrue(anchors(DiffDoc.build(hunks: [hunk], staged: false, linkable: 0)).isEmpty)
    }

    func testInlineCommentsAppearUnderTheirLineAndOutdatedSaysSo() {
        let current = DiffLineComment(id: "1", file: "a.go", line: 21, quote: "added", text: "why", status: "current")
        let stale = DiffLineComment(id: "2", file: "a.go", line: 22, quote: "added2", text: "old note", status: "outdated")
        let other = DiffLineComment(id: "3", file: "b.go", line: 21, quote: "x", text: "elsewhere", status: "current")
        let s = DiffDoc.build(hunks: [hunk], staged: false, linkable: 0, commentable: true,
                              comments: [current, stale, other]).string
        XCTAssertTrue(s.contains("+added\n    \u{25B8} why\n+added2\n    \u{25B8} old note  [outdated]\n"), s)
        XCTAssertFalse(s.contains("elsewhere"), "a comment on another file never renders here")
    }

    func testWireDecodeAndTitles() {
        let json = #"{"project":"p","comments":[{"id":"c1","file":"a.go","line":3,"quote":"q","text":"t","status":"outdated","created_at":"2026-01-01T00:00:00Z"}]}"#
        let list = DiffLineCommentWire.decodeList(json)
        XCTAssertEqual(list?.count, 1)
        XCTAssertEqual(list?.first?.isOutdated, true)
        XCTAssertNil(DiffLineCommentWire.decodeList("nope"))
        XCTAssertEqual(DiffLineCommentStore.sendTitle(count: 1), "Send 1 comment")
        XCTAssertEqual(DiffLineCommentStore.sendTitle(count: 3), "Send 3 comments")
    }

    func testLastTurnIsReadOnlyHistoryButCommentable() {
        XCTAssertFalse(CommandemDiff.Mode.lastTurn.allowsHunkActions)
        XCTAssertTrue(CommandemDiff.Mode.lastTurn.allowsLineComments)
        XCTAssertTrue(CommandemDiff.Mode.worktree.allowsLineComments)
        XCTAssertFalse(CommandemDiff.Mode.staged.allowsLineComments,
                       "a staged diff's new side is the index, not the file a comment anchors to")
        XCTAssertEqual(CommandemDiff.Mode.lastTurn.rawValue, "Last turn")
    }
}

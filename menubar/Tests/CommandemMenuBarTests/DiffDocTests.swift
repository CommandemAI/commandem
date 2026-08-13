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

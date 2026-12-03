import XCTest
import SwiftUI
@testable import CommandemMenuBar

// The Log entry for an instruction or memory file change (Mission m-b2780a88).
// Swift only renders what Go sends: needs_review and trust_file decide whether
// Accept and Trust are offered, and the kind is calm unless a review is needed.
final class InstructionChangeFeedTests: XCTestCase {
    private func decode(_ json: String) throws -> CommandemActivity.Event {
        try JSONDecoder().decode(CommandemActivity.Event.self, from: Data(json.utf8))
    }

    func testInstructionChangeHasAChipSoItCanBeHiddenAndRestored() {
        XCTAssertTrue(ActivityFeedView.kindOrder.contains("instruction_change"))
        XCTAssertEqual(ActivityKind.label(for: "instruction_change"), "Instructions")
        XCTAssertEqual(ActivityKind.glyph(for: "instruction_change"), "doc.text.magnifyingglass")
    }

    func testDecodesReviewAndTrustFieldsAndTreatsAbsenceAsQuiet() throws {
        let loud = try decode(#"{"id":"i1","kind":"instruction_change","project":"p","ts":"2026-11-17T16:00:00Z","title":"t","needs_review":true,"trust_file":"CLAUDE.md"}"#)
        XCTAssertEqual(loud.needsReview, true)
        XCTAssertEqual(loud.trustFile, "CLAUDE.md")
        let quiet = try decode(#"{"id":"i2","kind":"instruction_change","project":"p","ts":"2026-11-17T16:00:00Z","title":"t"}"#)
        XCTAssertNil(quiet.needsReview)
        XCTAssertNil(quiet.trustFile)
        XCTAssertNil(quiet.significance, "an instruction change never carries a badge")
    }

    func testDiffDocumentColorsAddedAndRemovedLinesInOneDocument() {
        let doc = ActivityDetailView.diffDocument("+ new rule\n- old rule\nmanaged block unchanged")
        XCTAssertEqual(String(doc.characters), "+ new rule\n- old rule\nmanaged block unchanged")
        let runs = doc.runs.map { $0.foregroundColor }
        XCTAssertGreaterThanOrEqual(runs.count, 3)
        XCTAssertNotEqual(runs[0], runs[1], "added and removed lines must differ in color")
    }
}

// The Log's commit detail must say why it is empty (UI audit 2026-12-02).
final class ActivityCommitDetailTests: XCTestCase {
    func testAMissingFolderOrShaIsExplainedInsteadOfLeavingABlankSheet() {
        XCTAssertNotNil(ActivityCommitDetail.blocker(workingDir: nil, sha: "a1b2c3d"))
        XCTAssertNotNil(ActivityCommitDetail.blocker(workingDir: "", sha: "a1b2c3d"))
        XCTAssertNotNil(ActivityCommitDetail.blocker(workingDir: "/work/proj", sha: nil))
        XCTAssertNotNil(ActivityCommitDetail.blocker(workingDir: "/work/proj", sha: ""))
        XCTAssertNil(ActivityCommitDetail.blocker(workingDir: "/work/proj", sha: "a1b2c3d"),
                     "a readable commit has no blocker")
    }

    func testBlockerWordsNameTheCauseAndUseNoEmDash() throws {
        let noDir = try XCTUnwrap(ActivityCommitDetail.blocker(workingDir: nil, sha: "a1b2c3d"))
        XCTAssertTrue(noDir.contains("folder"), noDir)
        let noSha = try XCTUnwrap(ActivityCommitDetail.blocker(workingDir: "/w", sha: nil))
        XCTAssertTrue(noSha.contains("commit"), noSha)
        for s in [noDir, noSha, ActivityCommitDetail.patchUnreadable,
                  ActivityCommitDetail.unreadable(sha: "a", workingDir: "/w")] {
            XCTAssertFalse(s.contains("\u{2014}"), s)
        }
    }
}

// The patch is a scrolled region, so it renders as one document and not a
// stack of one Text per line (CLAUDE.md Swift rule).
final class ActivityPatchDocumentTests: XCTestCase {
    func testPatchIsOneDocumentWithPerLineColorsAndKeepsBlankLines() {
        let lines = ["diff --git a/x b/x", "--- a/x", "+++ b/x", "@@ -1 +1 @@", "-old", "+new", "", " ctx"]
        let (doc, truncated) = ActivityCommitDetail.patchDocument(lines: lines, cap: 600)
        XCTAssertFalse(truncated)
        XCTAssertEqual(String(doc.characters), lines.joined(separator: "\n"))
        func color(_ needle: String) -> Color? {
            doc.runs.first { String(doc[$0.range].characters).contains(needle) }?.foregroundColor
        }
        XCTAssertNotEqual(color("-old"), color("+new"), "removed and added differ")
        XCTAssertNotEqual(color("+new"), color(" ctx"))
        XCTAssertNotEqual(color("@@"), color("+new"))
        XCTAssertEqual(color("+++ b/x"), color("--- a/x"), "file headers are not add or remove lines")
        XCTAssertNotEqual(color("+++ b/x"), color("+new"))
    }

    func testPatchIsCappedByLinesAndReportsTruncation() {
        let lines = (0..<50).map { "+line \($0)" }
        let (doc, truncated) = ActivityCommitDetail.patchDocument(lines: lines, cap: 10)
        XCTAssertTrue(truncated)
        XCTAssertEqual(String(doc.characters).components(separatedBy: "\n").count, 10)
        XCTAssertFalse(String(doc.characters).contains("+line 10"))
    }
}

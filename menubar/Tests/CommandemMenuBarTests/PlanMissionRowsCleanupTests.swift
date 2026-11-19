import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner, 2026-11-19: the Plan > Missions Kanban page rows were (owner request): a
/// clipped badge, a "●···· ?" cluster and a full action strip on every row.
/// These pin the cleanup against the real `editorDoc`.
final class PlanMissionRowsCleanupTests: XCTestCase {
    private func mission(trust: String = "unknown", index: Int = 0, step: String = "shape",
                         stableID: String? = "m-1") -> RoadmapMission {
        RoadmapMission(stableID: stableID, title: "Explain a desk checkout", status: "now",
                       step: MissionStepJSON(step: step, step_index: index, trust: trust))
    }

    private func doc(_ m: RoadmapMission, selected: Int? = nil, counts: [String: Int] = [:]) -> NSAttributedString {
        RoadmapView.editorDoc(missions: [m], order: [0], selected: selected, localCommentCounts: counts)
    }

    func testUnknownGradeShowsTheStepWordAndNeverABareQuestionMark() {
        let s = doc(mission()).string
        XCTAssertTrue(s.contains("Shape"))
        XCTAssertFalse(s.contains("?"), "an ungraded Mission must not draw a bare ?")
        XCTAssertFalse(s.contains("\u{25CF}") || s.contains("\u{25E6}"), "the unexplained dot track is gone")
    }

    func testGradedMissionNamesItsEvidenceInWords() {
        XCTAssertTrue(doc(mission(trust: "unverified", index: 1, step: "build")).string.contains("Build \u{00B7} Unverified"))
        XCTAssertTrue(doc(mission(trust: "verified", index: 2, step: "verify")).string.contains("Verified"))
    }

    func testStatusWordsCarryAHoverExplanation() {
        let d = doc(mission())
        let r = (d.string as NSString).range(of: "Shape")
        let tip = d.attribute(.toolTip, at: r.location, effectiveRange: nil) as? String
        XCTAssertEqual(tip, "Step 1 of 5: Shape\nEvidence: not graded yet")
    }

    func testRowActionsAreHiddenUntilTheRowIsSelected() {
        let quiet = doc(mission()).string
        for word in ["Work in Chat", "Launch", "Tracker", "Delete", "\u{2191}", "\u{2193}"] {
            XCTAssertFalse(quiet.contains(word), "\(word) must not show on an unselected row")
        }
        XCTAssertTrue(quiet.contains("\u{2026}"), "one quiet reveal control stays on the row")
        let open = doc(mission(), selected: 0).string
        for word in ["Work in Chat", "Launch", "Tracker", "Delete", "\u{2191}", "\u{2193}"] {
            XCTAssertTrue(open.contains(word), "\(word) must show on the selected row")
        }
    }

    func testCommentsZeroIsHiddenAndANonzeroCountStaysVisible() {
        XCTAssertFalse(doc(mission(), counts: ["mission:m-1": 0]).string.contains("Comments"))
        XCTAssertTrue(doc(mission(), counts: ["mission:m-1": 2]).string.contains("Comments 2"))
        XCTAssertFalse(doc(mission(), selected: 0, counts: [:]).string.contains("Comments 0"))
    }

    func testTheBadgeSitsWellInsideTheCardEdge() {
        // The capsule reaches 5pt left of its text and the card strokes 2pt in
        // from the container; with the old 8pt indent the capsule landed 1pt
        // inside the border and read as clipped.
        let d = doc(mission())
        let ps = d.attribute(.paragraphStyle, at: 0, effectiveRange: nil) as? NSParagraphStyle
        let inside = (ps?.firstLineHeadIndent ?? 0) - 5 /* capsule bleed */ - 2 /* card inset */
        XCTAssertGreaterThanOrEqual(inside, 5, "the badge must clear the card's rounded corner and stripe")
    }
}

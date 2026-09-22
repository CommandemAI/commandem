import XCTest
import SwiftUI
@testable import CommandemMenuBar

/// Contracts for the OPEN-mission document path (mission 171), the second half of
/// the settled-vs-live split. `doneDocText` already rendered the finished tail
/// as one document; this extends the same treatment to the open missions, which
/// is where the measured wedge lived: 50 interactive rows cost 66401us per
/// scroll pass against 1518us for the same missions as one document
/// (`RoadmapDocProbeTests`, matched scroll distance), and the owner reproduced
/// it pane-to-pane on one build -- the roadmap froze while scrolling, the chat
/// pane (already a TextKit document) did not.
///
/// What these pin is everything the conversion could silently LOSE: the stored
/// mission number (CLI `--set N` addressing), the title cap, the per-task state
/// glyphs, the status colour, the tap target that mounts a live row, and --
/// the affordance a hoisted row would have broken -- the workflow ORDER.
final class RoadmapOpenDocTests: XCTestCase {

    private func mission(_ t: String, _ s: String,
                       note: String? = nil,
                       tasks: [RoadmapTask]? = nil) -> RoadmapMission {
        RoadmapMission(title: t, status: s, note: note, campaign: nil, tasks: tasks)
    }

    func testNumbersUseStoredIndicesSoCLIAddressingSurvives() {
        let missions = [mission("settled", "done"), mission("active", "now"),
                      mission("queued", "next")]
        let doc = RoadmapView.openDocText(missions, order: [1, 2])
        let s = String(doc.characters)
        XCTAssertTrue(s.contains("#2"), "the stored 1-based number is shown")
        XCTAssertTrue(s.contains("#3"))
        XCTAssertTrue(s.contains("active") && s.contains("queued"))
        XCTAssertFalse(s.contains("settled"), "done missions belong to the done doc")
    }

    func testSelectedMissionIsExcludedBecauseItsLiveRowRendersInstead() {
        let missions = [mission("alpha", "now"), mission("beta", "next")]
        let doc = RoadmapView.openDocText(missions, order: [0, 1], selected: 0)
        let s = String(doc.characters)
        XCTAssertFalse(s.contains("alpha"), "no double-render of the mounted row")
        XCTAssertTrue(s.contains("beta"))
    }

    func testFatTitleIsCappedVisibly() {
        let fat = String(repeating: "t", count: 3000)
        let doc = RoadmapView.openDocText([mission(fat, "now")], order: [0])
        let first = String(doc.characters).split(separator: "\n")[0]
        XCTAssertLessThan(first.count, 300,
                          "a read cap is not a render cap -- the 280-char slice bounds layout")
        XCTAssertTrue(first.contains("\u{2026}"), "truncation visible, never silent")
    }

    func testTasksRenderPerStateAndAreCapped() {
        let tasks = [RoadmapTask(title: "shipped", done: true),
                     RoadmapTask(title: "open"),
                     RoadmapTask(title: String(repeating: "x", count: 500), state: "skip")]
        let doc = RoadmapView.openDocText([mission("p", "now", tasks: tasks)], order: [0])
        let s = String(doc.characters)
        // The task NUMBER now sits between the checkbox and the title, so an
        // agent writing "1.2" and a person reading the pane name the same row
        // -- and it is the CLI's own addressing (`--set 1 --toggle-task 2`).
        // These assertions previously pinned glyph-then-title adjacency; they
        // pin the new order rather than being deleted.
        XCTAssertTrue(s.contains("\u{2611} 1.1 shipped"),
                      "done tasks keep a checked box, now followed by their number")
        XCTAssertTrue(s.contains("\u{2610} 1.2 open"),
                      "open tasks keep an empty box, now followed by their number")
        XCTAssertTrue(s.contains("\u{229F}"), "skip has its own glyph")
        XCTAssertFalse(s.contains(String(repeating: "x", count: 200)),
                       "a fat task title is clamped like a fat mission title")
    }

    func testStatusGlyphCarriesItsColorAndMissionNumberIsALink() {
        let doc = RoadmapView.openDocText([mission("p", "now")], order: [0])
        XCTAssertTrue(doc.runs.contains { $0.foregroundColor == .accentColor },
                      "the now glyph/number carry the accent as attribute runs")
        XCTAssertTrue(doc.runs.contains {
            $0.link == URL(string: "commandem://mission/0")
        }, "the mission number is the tap target that mounts the live row")
    }

    func testTheWHOLETitleLineIsTheTapTargetNotJustTheNumber() {
        // A link run is the only per-item targeting a SwiftUI Text has, so the
        // run's size IS the target's size -- and "#12" is three characters.
        let doc = RoadmapView.openDocText([mission("a findable title", "now")], order: [0])
        let target = URL(string: "commandem://mission/0")
        var linked = ""
        for run in doc.runs where run.link == target {
            linked += String(doc[run.range].characters)
        }
        XCTAssertTrue(linked.contains("a findable title"),
                      "clicking the title selects the mission, not only the number")
        XCTAssertTrue(linked.contains("#1"), "and the number still works")
    }

    func testWideningTheTargetDoesNotRecolourEveryTitle() {
        // SwiftUI tints link runs with the accent by default; an explicit
        // foregroundColor on the title keeps thirty mission lines from all
        // turning blue, which would read as noise rather than affordance.
        let doc = RoadmapView.openDocText([mission("a findable title", "now")], order: [0])
        let titled = doc.runs.first {
            String(doc[$0.range].characters).contains("a findable title")
        }
        XCTAssertEqual(titled?.foregroundColor, .primary,
                       "the title stays primary; only the number carries the accent")
    }

    func testEachTaskCheckboxIsItsOwnTarget() {
        // The affordance the conversion first cost -- toggling a task on a
        // mission you have NOT selected -- handed back without a second
        // interaction: one click on the box cycles it, exactly like the live
        // row's button.
        let tasks = [RoadmapTask(title: "first"), RoadmapTask(title: "second", done: true)]
        let doc = RoadmapView.openDocText([mission("p", "now", tasks: tasks)], order: [0])
        for t in 0..<2 {
            let want = URL(string: "commandem://task/0/\(t)")
            XCTAssertTrue(doc.runs.contains { $0.link == want },
                          "task \(t) carries its own cycle target")
        }
    }

    func testATaskTITLEIsNotClickableOnlyItsBox() {
        // A checkbox-sized target is right for something that mutates
        // polaris.toml; linking the whole line would toggle on a stray click.
        let doc = RoadmapView.openDocText(
            [mission("p", "now", tasks: [RoadmapTask(title: "findable task")])], order: [0])
        let titleRun = doc.runs.first {
            String(doc[$0.range].characters).contains("findable task")
        }
        XCTAssertNil(titleRun?.link)
    }

    func testTheNOTEIsNotPartOfTheTapTarget() {
        // Deliberate boundary: the note is prose you read and select, so a
        // click there must not reshuffle the pane under you.
        let doc = RoadmapView.openDocText([mission("t", "now", note: "readable prose")], order: [0])
        let noteRun = doc.runs.first {
            String(doc[$0.range].characters).contains("readable prose")
        }
        XCTAssertNil(noteRun?.link)
    }

    func testNoteIsPreviewedNotDropped() {
        let doc = RoadmapView.openDocText(
            [mission("p", "later", note: String(repeating: "n", count: 900))], order: [0])
        let s = String(doc.characters)
        XCTAssertTrue(s.contains("nnn"), "the note is still visible in the document")
        XCTAssertTrue(s.contains("\u{2026}"), "and bounded, with the cut shown")
    }

    // MARK: - the ordering contract

    func testSplitKeepsTheSelectedRowInPosition() {
        let seg = RoadmapView.openDocSplit([4, 7, 2, 9], selected: 2)
        XCTAssertEqual(seg.head, [4, 7])
        XCTAssertEqual(seg.selected, 2)
        XCTAssertEqual(seg.tail, [9],
                       "workflow order is information -- selecting must not reorder it")
    }

    func testSplitWithNoSelectionIsOneDocument() {
        let seg = RoadmapView.openDocSplit([4, 7, 2], selected: nil)
        XCTAssertEqual(seg.head, [4, 7, 2])
        XCTAssertNil(seg.selected)
        XCTAssertTrue(seg.tail.isEmpty)
    }

    func testSelectionOutsideTheShownSliceDegradesToAllDocument() {
        // The cap (or a "show all" collapse) can leave a stale selection that
        // is no longer painted. It must not drop a mission.
        let seg = RoadmapView.openDocSplit([4, 7], selected: 99)
        XCTAssertEqual(seg.head, [4, 7])
        XCTAssertNil(seg.selected)
        XCTAssertTrue(seg.tail.isEmpty)
    }

    func testDocModeIsOnByDefault() {
        // Default ON, deliberately: the owner is actively freezing on this
        // pane, so a flag they would have to discover is not relief. The env
        // opt-out stays an escape hatch, not the shipped path -- this pins the
        // default so a future edit cannot quietly demote it back to opt-in.
        // (The suite runs without COMMANDEM_ROADMAP_DOC set; asserting the
        // "0" branch would require mutating process env mid-suite, which the
        // ProcessInfo snapshot makes unreliable.)
        XCTAssertNil(ProcessInfo.processInfo.commandemEnv("ROADMAP_DOC"),
                     "the suite must run in the shipped configuration")
        XCTAssertTrue(RoadmapView.docModeEnabled)
    }
}

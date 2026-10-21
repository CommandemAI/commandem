import XCTest
@testable import CommandemMenuBar

final class NextActionWidgetTests: XCTestCase {
    func testDraftPreservesExistingComposerText() {
        XCTAssertEqual(ChatDraftPrefs.appendingDraft("Work on tracing", to: "  "), "Work on tracing")
        XCTAssertEqual(ChatDraftPrefs.appendingDraft("Work on tracing", to: "Existing draft"), "Existing draft\nWork on tracing")
    }

    func testDocumentAndDraft() {
        let rows = HomeFleetFixture().nextaction
        let doc = NextActionWidgetDocument.render(rows)
        let text = String(doc.characters)
        for row in rows {
            for key in [row.project, row.now!, "\(row.missions_done)/\(row.missions_total)"] {
                XCTAssertTrue(text.contains(key), key)
            }
            XCTAssertTrue(row.draft.contains(row.now!))
        }
        XCTAssertEqual(doc.runs.compactMap(\.link), [
            HomeWidgetLink.url("nextaction", 0, "work"), HomeWidgetLink.url("nextaction", 1, "work")
        ])
    }

    func testWireAllowsNoCurrentMission() throws {
        let data = Data(#"{"projects":[{"project":"Library","missions_done":2,"missions_total":3}]}"#.utf8)
        let rows = try XCTUnwrap(JSONDecoder().decode(NextActionWidgetEnvelope.self, from: data).projects)
        let doc = NextActionWidgetDocument.render(rows)
        XCTAssertTrue(String(doc.characters).contains("No current mission"))
        XCTAssertTrue(doc.runs.compactMap(\.link).isEmpty)
        XCTAssertFalse(NextActionWidgetDocument.render([]).characters.isEmpty)
    }

    // Mission m-fed79cd3: the "Work on it" draft was never anchored to its
    // Mission (no roadmap_ref the chat composer could extract), so the
    // turn landed unattributed in sessiongraph. now_ref comes from
    // roadmap.RollupRow.NowRef (internal/roadmap/roadmap.go) via
    // `commandem roadmap --json`'s "projects" rollup.
    func testNowRefDecodesFromWireAndAnchorsTheDraft() throws {
        let data = Data(#"""
        {"projects":[{"project":"Commandem","now":"Mission phase track","now_ref":"Commandem@m-fed79cd3","missions_done":2,"missions_total":5}]}
        """#.utf8)
        let rows = try XCTUnwrap(JSONDecoder().decode(NextActionWidgetEnvelope.self, from: data).projects)
        XCTAssertEqual(rows.first?.now_ref, "Commandem@m-fed79cd3")
        XCTAssertEqual(rows.first?.draft,
                       "Let's work on roadmap mission Commandem@m-fed79cd3: Mission phase track.")
        // The anchored draft round-trips through the same extractor the
        // composer uses at Send time.
        XCTAssertEqual(CommandemWeek.workRef(in: rows.first!.draft), "Commandem@m-fed79cd3")
    }

    // An older daemon (or a project whose current mission predates stable
    // ids) omits now_ref -- the draft must degrade to the pre-existing
    // unanchored text, never fabricate a ref.
    func testDraftDegradesToUnanchoredTextWhenNowRefAbsent() throws {
        let data = Data(#"""
        {"projects":[{"project":"Commandem","now":"Mission phase track","missions_done":2,"missions_total":5}]}
        """#.utf8)
        let rows = try XCTUnwrap(JSONDecoder().decode(NextActionWidgetEnvelope.self, from: data).projects)
        XCTAssertNil(rows.first?.now_ref)
        XCTAssertEqual(rows.first?.draft, "Work on the current roadmap mission: Mission phase track.")
        XCTAssertNil(CommandemWeek.workRef(in: rows.first!.draft))
    }
}

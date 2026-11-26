import XCTest
@testable import CommandemMenuBar

final class LoadoutAskNoteTests: XCTestCase {
    func testCapsMatchGoAndNameTheField() {
        XCTAssertEqual(AskNote.maxWhenChars, 200)
        XCTAssertEqual(AskNote.maxItems, 5)
        XCTAssertEqual(AskNote.maxItemChars, 120)
        XCTAssertNil(AskNote(when: "audits", askFor: ["a"], neverAsk: ["write code"]).validationError)
        XCTAssertTrue(AskNote(when: " ").validationError?.contains("when is required") == true)
        XCTAssertTrue(AskNote(when: String(repeating: "w", count: 201)).validationError?.contains("when exceeds 200") == true)
        XCTAssertTrue(AskNote(when: "a\nb").validationError?.contains("when must be a single line") == true)
        XCTAssertTrue(AskNote(when: "w", askFor: ["1", "2", "3", "4", "5", "6"]).validationError?.contains("ask_for has 6") == true)
        XCTAssertTrue(AskNote(when: "w", neverAsk: ["ok", String(repeating: "x", count: 121)]).validationError?.contains("never_ask[1] exceeds 120") == true)
        XCTAssertTrue(AskNote(when: "w", askFor: [" "]).validationError?.contains("ask_for[0] is empty") == true)
    }

    func testOldSavedLoadoutDecodesWithoutNoteAndEncodesWithoutKey() throws {
        let old = #"{"id":"x","name":"Old","agent":"codex"}"#.data(using: .utf8)!
        let mode = try JSONDecoder().decode(WorkMode.self, from: old)
        XCTAssertNil(mode.askNote)
        let out = String(data: try JSONEncoder().encode(mode), encoding: .utf8)!
        XCTAssertFalse(out.contains("askNote"), "an absent note must not be written")
    }

    func testNoteSurvivesSaveAndReload() throws {
        let note = AskNote(when: "second opinions", askFor: ["review a diff"], neverAsk: ["write code"])
        let mode = WorkMode(name: "N", askNote: note)
        let back = try JSONDecoder().decode(WorkMode.self, from: JSONEncoder().encode(mode))
        XCTAssertEqual(back.askNote, note)
    }

    func testExportIncludesAskAndOmitsItWhenAbsent() throws {
        let note = AskNote(when: "audits", askFor: ["a"], neverAsk: ["write code"])
        let data = try LoadoutExport.encode([WorkMode(id: "a", name: "A", askNote: note), WorkMode(id: "b", name: "B")])
        let doc = try JSONDecoder().decode(LoadoutExport.Document.self, from: data)
        XCTAssertEqual(doc.schemaVersion, 1)
        XCTAssertEqual(doc.loadouts[0].ask, note)
        XCTAssertNil(doc.loadouts[1].ask)
        let raw = try JSONSerialization.jsonObject(with: data) as! [String: Any]
        let rows = raw["loadouts"] as! [[String: Any]]
        let ask = rows[0]["ask"] as! [String: Any]
        XCTAssertEqual(ask["ask_for"] as? [String], ["a"])
        XCTAssertEqual(ask["never_ask"] as? [String], ["write code"])
        XCTAssertNil(rows[1]["ask"])
    }

    func testInvalidNoteIsNotExported() throws {
        let bad = AskNote(when: String(repeating: "w", count: 201))
        let rows = LoadoutExport.rows(from: [WorkMode(id: "a", name: "A", askNote: bad)])
        XCTAssertNil(rows[0].ask, "Go would drop it; the app never exports an over-cap note")
    }

    func testEveryTemplateRoleBuiltInCarriesAValidNote() {
        let ids = ["squad-leader", "builder-sonnet", "builder-codex", "reviewer-codex", "reviewer-gemini",
                   "checker-haiku", "business-analyst", "business-writer"]
        for id in ids {
            let m = WorkModeStore.builtIns.first { $0.id == id }
            XCTAssertNotNil(m?.askNote, id)
            XCTAssertNil(m?.askNote?.validationError, id)
            XCTAssertFalse(m?.askNote?.oneLine.contains("\u{2014}") ?? true, id)
        }
    }

    func testBuiltInNotesNameNoWrongProvider() {
        // A Gemini note must not label itself Antigravity and vice versa.
        let g = WorkModeStore.builtIns.first { $0.id == "reviewer-gemini" }?.askNote?.oneLine ?? ""
        XCTAssertFalse(g.localizedCaseInsensitiveContains("antigravity"))
    }

    func testOneLine() {
        XCTAssertEqual(AskNote(when: "audits", neverAsk: ["write code", "run experiments"]).oneLine,
                       "audits; never: write code, run experiments")
        XCTAssertEqual(AskNote(when: "x").oneLine, "x")
    }
}

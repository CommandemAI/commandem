import Foundation
import XCTest
@testable import CommandemMenuBar

/// Workbench lanes are `@<project>-wb-<slot>`; main-checkout lanes keep
/// `@<project>-<agent>`; retired names stay aliases (Go owns binding and
/// delivery, the app shows the current name only).
final class LaneNameVocabTests: XCTestCase {
    private func vocab() throws -> WireVocabTests.Vocab {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("contract/vocab.json")
        return try JSONDecoder().decode(WireVocabTests.Vocab.self, from: Data(contentsOf: url))
    }

    func testFormatMatchesContract() throws {
        let names = try vocab().lane_names
        XCTAssertEqual(LaneNameVocab.workbenchInfix, names.workbench_infix)
        XCTAssertEqual(LaneNameVocab.workbenchFormat, names.workbench_format)
        XCTAssertEqual(LaneNameVocab.mainCheckoutFormat, names.main_checkout_format)
    }

    func testWorkbenchLaneGetsWbName() throws {
        let format = try vocab().lane_names.workbench_format
        let handle = LaneNameVocab.handle(project: "Commandem", agent: "claude", workbenchSlot: "claude-4")
        XCTAssertEqual(handle, "commandem-wb-claude-4")
        XCTAssertEqual("@" + handle, format.replacingOccurrences(of: "{project}", with: "commandem")
            .replacingOccurrences(of: "{slot}", with: "claude-4"))
    }

    func testMainCheckoutLaneNameUnchanged() {
        XCTAssertEqual(LaneNameVocab.handle(project: "Commandem", agent: "claude", workbenchSlot: nil), "commandem-claude")
        XCTAssertEqual(LaneNameVocab.handle(project: "Harbor Desk", agent: "codex", workbenchSlot: ""), "harbor-desk-codex")
    }

    func testOldAliasStaysHiddenAndNewNameShows() async throws {
        let old = ["name": "commandem-claude-4-claude", "project": "Commandem-claude-4",
                   "preference_key": "Commandem-claude-4", "alias_for": "commandem-wb-claude-4"]
        let current = ["name": "commandem-wb-claude-4", "project": "Commandem-claude-4",
                       "preference_key": "Commandem-claude-4"]
        let data = try JSONSerialization.data(withJSONObject: ["schema_version": 1, "bindings": [old, current]])
        let reader = ChatTabNameReader(capture: { _, _, _ in
            ChatTabNameReader.CaptureResult(ok: true, output: String(decoding: data, as: UTF8.self))
        })
        let value = await reader.lookup(commandemPath: "/fixture", project: "Commandem-claude-4",
                                        preferenceKey: "Commandem-claude-4")
        XCTAssertEqual(value, .available(["commandem-wb-claude-4"]))
        XCTAssertEqual(value.detailText, "Name: @commandem-wb-claude-4")
    }
}

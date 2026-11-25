import Foundation
import XCTest
@testable import CommandemMenuBar

// Smart terminals wire vocabulary: contract/vocab.json is the source; the Go
// side asserts the same keys in internal/termshare/contract_test.go.
final class TerminalVocabTests: XCTestCase {
    private func contractURL(_ name: String) -> URL {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        return url.appendingPathComponent("contract/\(name)")
    }

    private func fixture() throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(
            with: Data(contentsOf: contractURL("vocab.json"))) as? [String: Any])
    }

    func testTerminalVocabMatchesContract() throws {
        let f = try fixture()
        let cases: [String: [String]] = [
            "terminal_origins": TerminalVocab.origins,
            "terminal_integration_states": TerminalVocab.integrationStates,
            "terminal_mark_kinds": TerminalVocab.markKinds,
            "terminal_request_kinds": TerminalVocab.requestKinds,
            "terminal_request_outcomes": TerminalVocab.requestOutcomes,
            "terminal_check_actions": TerminalVocab.checkActions,
            "terminal_access_kinds": TerminalVocab.accessKinds,
            "terminal_access_results": TerminalVocab.accessResults,
            "terminal_allow_reasons": TerminalVocab.allowReasons,
            "terminal_refusal_reasons": TerminalVocab.refusalReasons,
            "terminal_check_reasons": TerminalVocab.checkReasons,
        ]
        for (key, actual) in cases {
            let want = try XCTUnwrap(f[key] as? [String], "\(key) missing from contract/vocab.json")
            XCTAssertEqual(Set(actual), Set(want), key)
            XCTAssertEqual(actual.count, want.count, "\(key) has duplicates")
        }
    }

    func testOutcomeGoldenDecodes() throws {
        let data = try Data(contentsOf: contractURL("terminal-request-outcome-golden.json"))
        let o = try JSONDecoder().decode(TerminalRequestOutcome.self, from: data)
        XCTAssertEqual(o.schemaVersion, 1)
        XCTAssertTrue(o.id.hasPrefix("tr-"))
        XCTAssertEqual(o.source, "macos_app")
        XCTAssertTrue(TerminalVocab.requestOutcomes.contains(o.outcome))
        XCTAssertNotNil(o.tab?.range(of: "^[a-f0-9]{24}$", options: .regularExpression))
        XCTAssertTrue(TerminalVocab.allowReasons.contains(o.reason ?? ""))
    }

    func testBlockStoreStartsEmptyAndTracksLastBlocks() {
        let store = TerminalBlockStore()
        XCTAssertNil(store.lastBlock(project: "P"))
        XCTAssertNil(store.lastFailed(project: "P"))
        store.register(TerminalBlock(id: "b1", project: "P", tab: "t", command: "ls", exitCode: 0, startedAt: Date(), endedAt: Date()))
        store.register(TerminalBlock(id: "b2", project: "P", tab: "t", command: "false", exitCode: 1, startedAt: Date(), endedAt: Date()))
        store.register(TerminalBlock(id: "b3", project: "P", tab: "t", command: "true", exitCode: 0, startedAt: Date(), endedAt: Date()))
        XCTAssertEqual(store.lastBlock(project: "P")?.id, "b3")
        XCTAssertEqual(store.lastFailed(project: "P")?.id, "b2")
        XCTAssertNil(store.lastBlock(project: "Other"))
    }
}

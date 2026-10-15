import XCTest
import Foundation
@testable import CommandemMenuBar

/// These controls compile against the old Entry and cleanup APIs. Old Codable
/// drops additive keys, so the existing identity contract passes. Introducing
/// mutable metadata into synthesized equality must not change that contract.
/// No control performs a real birth lookup, process signal or owner-ledger read.
final class ChatLaneLedgerCleanupIdentityTests: XCTestCase {
    private typealias Entry = ChatProcessLedger.Entry
    private let pid: Int32 = 2_000_121_001
    private let ownerPID: Int32 = 2_000_121_002
    private let birth = "Thu Oct 15 10:00:00 2026"
    private let ownerBirth = "Thu Oct 15 09:00:00 2026"

    func testMetadataChangeDoesNotPreventConfirmedDeadReceiptPruning() throws {
        let selected = try entry(metadataChanged: false)
        let current = try entry(metadataChanged: true)
        let outcome = ChatProcessLedger.ReapOutcome(
            entry: selected, verifiedAliveBeforeSignal: true,
            signalSent: true, finalStatus: .dead)
        XCTAssertTrue(ChatProcessLedger.pruningConfirmedEntries([current], outcomes: [outcome]).isEmpty,
                      "mutable lane metadata must not turn the same confirmed-dead process receipt into a replacement")
    }

    func testMetadataChangeDoesNotPreventLaunchReceiptPruning() throws {
        let selected = try entry(metadataChanged: false)
        let current = try entry(metadataChanged: true)
        let outcome = ChatProcessLedger.OrphanReconciliationOutcome(
            entry: selected, disposition: .confirmedDead,
            verifiedAliveBeforeSignal: true, signalSent: true)
        XCTAssertTrue(ChatProcessLedger.pruningReconciledEntries([current], outcomes: [outcome]).isEmpty,
                      "lane metadata cannot suppress pruning after the same receipt is confirmed dead")
    }

    func testChangesToEachLegacyIdentityFieldStillPreserveReplacement() throws {
        let selected = try entry(metadataChanged: false)
        let dead = ChatProcessLedger.ReapOutcome(
            entry: selected, verifiedAliveBeforeSignal: true,
            signalSent: true, finalStatus: .dead)
        let reconciled = ChatProcessLedger.OrphanReconciliationOutcome(
            entry: selected, disposition: .confirmedDead,
            verifiedAliveBeforeSignal: true, signalSent: true)
        let changes: [(String, Any)] = [
            ("pid", pid + 1), ("lstart", "Thu Oct 15 10:00:01 2026"),
            ("project", "replacement-fixture"), ("agent", "claude"),
            ("ownerPid", ownerPID + 1), ("ownerLstart", "Thu Oct 15 09:00:01 2026"),
            ("preferenceKey", "replacement-pane")
        ]
        for (field, value) in changes {
            var json = fixtureJSON(metadataChanged: true)
            json[field] = value
            let replacement = try decode(json)
            XCTAssertEqual(ChatProcessLedger.pruningConfirmedEntries([replacement], outcomes: [dead]),
                           [replacement], field)
            XCTAssertEqual(ChatProcessLedger.pruningReconciledEntries([replacement], outcomes: [reconciled]),
                           [replacement], field)
        }
    }

    private func entry(metadataChanged: Bool) throws -> Entry {
        try decode(fixtureJSON(metadataChanged: metadataChanged))
    }

    private func decode(_ json: [String: Any]) throws -> Entry {
        try JSONDecoder().decode(Entry.self, from: JSONSerialization.data(withJSONObject: json))
    }

    private func fixtureJSON(metadataChanged: Bool) -> [String: Any] {
        [
            "pid": pid, "lstart": birth, "project": "cleanup-identity-fixture", "agent": "codex",
            "ownerPid": ownerPID, "ownerLstart": ownerBirth, "preferenceKey": "fixture-pane",
            "address": "codex@11111111-1111-4111-8111-111111111111",
            "session_id": metadataChanged ? "new-session" : "old-session",
            "state": metadataChanged ? "idle" : "busy",
            "last_turn_end": metadataChanged ? "2026-10-15T14:01:00Z" : "2026-10-15T14:00:00Z",
            "preview": metadataChanged ? "Turn ended" : "Turn in progress"
        ]
    }
}

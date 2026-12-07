import XCTest
@testable import CommandemMenuBar

final class NamedAnnounceWhyTests: XCTestCase {
    func testHealthyLaneHasNoBlock() {
        XCTAssertNil(NamedAcceptConditions().firstBlock)
    }

    func testEachConditionYieldsItsOwnReason() {
        let cases: [(WritableKeyPath<NamedAcceptConditions, Bool>, Bool, NamedAnnounceBlock)] = [
            (\.quotaHold, true, .quotaHold), (\.restoredQuotaBinding, true, .restoredQuotaBinding),
            (\.connected, false, .notConnected), (\.loading, true, .loading),
            (\.generationMatches, false, .generationMismatch), (\.processRunningWithStdin, false, .processNotRunning),
            (\.pendingConfirm, true, .pendingConfirmation), (\.pendingPlan, true, .pendingPlan),
            (\.privateChat, true, .privateChat), (\.tierRoutingPending, true, .tierRoutingPending),
            (\.demotionPending, true, .demotionPending), (\.matrixBridgeBlocked, true, .matrixBridgeArmed),
        ]
        var seen = Set<NamedAnnounceBlock>()
        for (path, value, expected) in cases {
            var c = NamedAcceptConditions()
            c[keyPath: path] = value
            XCTAssertEqual(c.firstBlock, expected)
            seen.insert(expected)
        }
        XCTAssertEqual(seen.count, cases.count)
    }

    func testFirstFailureWinsInGateOrder() {
        var c = NamedAcceptConditions()
        c.pendingPlan = true
        c.quotaHold = true
        XCTAssertEqual(c.firstBlock, .quotaHold)
    }

    func testRawValuesMatchTheSharedVocabulary() throws {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("contract/vocab.json")
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let shared = try XCTUnwrap(root["announce_not_accepted_reasons"] as? [String])
        XCTAssertEqual(Set(NamedAnnounceBlock.allCases.map(\.rawValue)), Set(shared))
    }
}

final class NamedAnnounceLaneBlockTests: XCTestCase {
    private func record(_ key: String) -> NamedAnnounceRecord? {
        NamedAnnounceRecord(schema_version: 1, id: "n1", name: "side", project: "P", preference_key: key,
                            message: "x", from: nil, from_project: nil, options: nil,
                            created_at: "2026-12-07T00:00:00Z", expires_at: "2026-12-14T00:00:00Z",
                            outcome: .stored, resolved_at: nil, recipient_address: nil)
    }
    private func lane(_ key: String, _ addr: String) -> NamedAnnounceWatch.LiveLane {
        .init(project: "P", preferenceKey: key, address: addr)
    }

    func testNoLaneAndAmbiguousLanesAreNamed() throws {
        let r = try XCTUnwrap(record("P\u{1}tab:1"))
        let a = "codex@11111111-1111-4111-8111-111111111111", b = "codex@22222222-2222-4222-8222-222222222222"
        XCTAssertEqual(NamedAnnounceWatch.laneBlock(r, live: [lane("P\u{1}tab:9", a)]), .noMatchingLane)
        XCTAssertEqual(NamedAnnounceWatch.laneBlock(r, live: [lane("P\u{1}tab:1", a), lane("P\u{1}tab:1", b)]), .ambiguousLanes)
        XCTAssertNil(NamedAnnounceWatch.laneBlock(r, live: [lane("P\u{1}tab:1", a)]))
    }

    func testWhyStoreWritesOnceAndOnlyContentFreeReason() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("why-\(UUID().uuidString)")
        NamedAnnounceWhyStore.dirOverride = dir
        NamedAnnounceWhyStore.resetCacheForTesting()
        defer { NamedAnnounceWhyStore.dirOverride = nil; try? FileManager.default.removeItem(at: dir) }
        NamedAnnounceWhyStore.record(id: "n1", reason: .pendingPlan)
        let file = dir.appendingPathComponent("n1.json")
        let first = try String(contentsOf: file, encoding: .utf8)
        XCTAssertEqual(first, "{\"id\":\"n1\",\"reason\":\"pending_plan\"}")
        try FileManager.default.removeItem(at: file)
        NamedAnnounceWhyStore.record(id: "n1", reason: .pendingPlan)   // unchanged: no rewrite
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
        NamedAnnounceWhyStore.record(id: "n1", reason: .quotaHold)     // changed: rewritten
        XCTAssertTrue(try String(contentsOf: file, encoding: .utf8).contains("quota_hold"))
    }
}

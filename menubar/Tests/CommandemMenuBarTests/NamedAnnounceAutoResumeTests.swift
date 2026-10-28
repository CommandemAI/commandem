import Foundation
import XCTest
@testable import CommandemMenuBar

final class NamedAnnounceAutoResumeTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)
    private let owner = "codex@11111111-1111-4111-8111-111111111111"
    private let replacement = "codex@22222222-2222-4222-8222-222222222222"
    private let key = "Fixture\u{1}secondary\u{1}tab:1"

    private func binding(agent: String = "codex", account: String = "default",
                         resetOffset: TimeInterval = 120) -> ChatLimitResumeSpec.Binding {
        .init(episode: "fixture-episode", ownerAddress: owner, sessionID: "fixture-session",
              agent: agent, account: account, rejectedAt: NamedAnnounceRecord.stamp(now),
              resetAt: NamedAnnounceRecord.stamp(now.addingTimeInterval(resetOffset)))
    }

    private func record(schema: Int = 2, includeBinding: Bool = true) -> NamedAnnounceRecord {
        NamedAnnounceRecord(schema_version: schema, id: "auto-09797db44227f644d964e28421c1c49b",
            name: "auto-fixture", project: "Fixture", preference_key: key,
            message: "Continue the bounded fixture task.", from: nil, from_project: nil,
            options: nil, created_at: NamedAnnounceRecord.stamp(now),
            expires_at: NamedAnnounceRecord.stamp(now.addingTimeInterval(7 * 24 * 3600)),
            outcome: .stored, resolved_at: nil, recipient_address: nil,
            auto_resume: includeBinding ? binding() : nil)
    }

    func testSchemaTwoRequiresBindingAndSchemaOneRejectsIt() throws {
        let automatic = record()
        XCTAssertTrue(automatic.valid())
        let data = try JSONEncoder().encode(automatic)
        XCTAssertEqual(try JSONDecoder().decode(NamedAnnounceRecord.self, from: data), automatic)
        XCTAssertFalse(record(schema: 1).valid(), "old readers must never accept automatic metadata")
        XCTAssertFalse(record(includeBinding: false).valid(), "schema 2 must carry its bound usage gate")
        XCTAssertTrue(record(schema: 1, includeBinding: false).valid(), "manual schema 1 stays compatible")
    }

    func testAutoBindingRejectsWrongProviderUnnormalizedAccountAndReverseReset() {
        var automatic = record()
        automatic.auto_resume = binding(agent: "claude")
        XCTAssertFalse(automatic.valid(), "captured provider must own the exact address")
        automatic.auto_resume = binding(account: "DEFAULT")
        XCTAssertFalse(automatic.valid(), "Go normalizes default account before persistence")
        automatic.auto_resume = binding(resetOffset: -1)
        XCTAssertFalse(automatic.valid())
        automatic.auto_resume = binding()
        XCTAssertTrue(automatic.valid())
    }

    func testAutomaticRecipientIsCapturedOwnerNotReplacementOrOtherLiveProvider() {
        let automatic = record()
        let lane = NamedAnnounceWatch.LiveLane(project: "Fixture", preferenceKey: key, address: owner)
        let other = NamedAnnounceWatch.LiveLane(project: "Fixture", preferenceKey: key, address: replacement)
        XCTAssertNil(NamedAnnounceWatch.recipient(automatic, live: [other], now: now))
        XCTAssertEqual(NamedAnnounceWatch.recipient(automatic, live: [lane, other], now: now), lane)
        let manual = record(schema: 1, includeBinding: false)
        XCTAssertEqual(NamedAnnounceWatch.recipient(manual, live: [other], now: now), other)
        XCTAssertNil(NamedAnnounceWatch.recipient(manual, live: [lane, other], now: now),
                     "manual ambiguity behavior remains unchanged")
    }

    func testCancelledRequiresAutomaticMetadataAndNoRecipientOrBody() {
        var automatic = record()
        automatic.outcome = .cancelled
        automatic.message = nil
        automatic.resolved_at = NamedAnnounceRecord.stamp(now.addingTimeInterval(1))
        XCTAssertTrue(automatic.valid())
        automatic.recipient_address = owner
        XCTAssertFalse(automatic.valid())
        automatic.recipient_address = nil
        automatic.message = "must have been cleared"
        XCTAssertFalse(automatic.valid())
        var manual = record(schema: 1, includeBinding: false)
        manual.outcome = .cancelled
        manual.message = nil
        manual.resolved_at = NamedAnnounceRecord.stamp(now.addingTimeInterval(1))
        XCTAssertFalse(manual.valid())
    }

    func testAttemptedAutomaticDeliveryRetainsExactOwnerBinding() {
        var automatic = record()
        automatic.message = nil
        automatic.resolved_at = NamedAnnounceRecord.stamp(now.addingTimeInterval(1))
        for outcome in [NamedAnnounceRecord.Outcome.uncertain, .delivered] {
            automatic.outcome = outcome
            automatic.recipient_address = replacement
            XCTAssertFalse(automatic.valid())
            automatic.recipient_address = owner
            XCTAssertTrue(automatic.valid())
        }
    }
}

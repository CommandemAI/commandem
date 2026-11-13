import Foundation
import XCTest
@testable import CommandemMenuBar

/// Current-API admission baseline only. No provider process or staging API.
@MainActor
final class ChatLimitRejectionAdmissionBaselineTests: XCTestCase {
    private func withPrivatePreferences(_ body: () throws -> Void) throws {
        let suite = "commandem-limit-rejection-baseline-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defaults.set(false, forKey: ChatAutoContinuePrefs.defaultOnKey)
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        try body()
    }

    private func normalizedEvent(status: String, reset: String) throws -> Data {
        let data = try JSONSerialization.data(withJSONObject: [
            "event": "ratelimit", "rate_status": status,
            "rate_type": "five_hour", "resets_at": reset, "overage": false,
        ])
        // Prove the fixture reaches the existing decoder's exact wire fields.
        let event = try JSONDecoder().decode(ChatEvent.self, from: data)
        XCTAssertEqual(event.event, "ratelimit", "INSTRUMENT_INVALID: event field")
        XCTAssertEqual(event.rateStatus, status, "INSTRUMENT_INVALID: rate_status field")
        XCTAssertEqual(event.rateType, "five_hour", "INSTRUMENT_INVALID: rate_type field")
        XCTAssertEqual(event.resetsAt, reset, "INSTRUMENT_INVALID: resets_at field")
        XCTAssertEqual(event.overage, false, "INSTRUMENT_INVALID: overage field")
        return data
    }

    func testCanonicalRejectedEventImmediatelyParksLiveTurn() throws {
        try withPrivatePreferences {
            let chat = CommandemChat()
            defer {
                // Public existing cancellation path cancels the wall-clock hold item.
                chat.releaseQuotaHold(dispatch: false)
                chat.autoContinue = false
                chat.stop()
            }
            let formatter = ISO8601DateFormatter()
            let reset = formatter.string(from: Date().addingTimeInterval(3600))
            let expectedReset = try XCTUnwrap(formatter.date(from: reset))
            XCTAssertGreaterThan(expectedReset, Date(), "INSTRUMENT_INVALID: future reset")
            chat.busy = true
            XCTAssertNil(chat.quotaHold, "INSTRUMENT_INVALID: fresh chat already held")
            let event = try normalizedEvent(status: "rejected", reset: reset)
            chat.handle(event)

            // The named current-source RED is quotaHold == nil after real handle().
            guard let hold = chat.quotaHold else {
                XCTFail("LIMIT_REJECTION_NOT_PARKED: canonical rejected event left quotaHold nil")
                return
            }
            XCTAssertEqual(hold.kind, .limit)
            XCTAssertEqual(hold.resetsAt, expectedReset)
            XCTAssertTrue(hold.midTurn, "the in-flight reply must remain attributable")
            XCTAssertFalse(chat.busy, "a rejected turn must stop looking runnable")
            XCTAssertNil(chat.pendingResend, "parking must not stage a direct continuation")
            XCTAssertNil(chat.autoContinueQuotaResetAt,
                         "parking must not arm the legacy timer-only continuation")
        }
    }

    func testAllowedAndAllowedWarningDoNotParkLiveTurn() throws {
        try withPrivatePreferences {
            for status in ["allowed", "allowed_warning"] {
                let chat = CommandemChat()
                defer {
                    chat.releaseQuotaHold(dispatch: false)
                    chat.autoContinue = false
                    chat.stop()
                }
                let formatter = ISO8601DateFormatter()
                let reset = formatter.string(from: Date().addingTimeInterval(3600))
                chat.busy = true
                let event = try normalizedEvent(status: status, reset: reset)
                chat.handle(event)
                XCTAssertEqual(chat.rateLimit?.status, status,
                               "INSTRUMENT_INVALID: normalized event did not reach handler")
                XCTAssertNil(chat.quotaHold, "healthy event must not park: \(status)")
                XCTAssertTrue(chat.busy, "healthy event must not interrupt live work: \(status)")
                XCTAssertNil(chat.pendingResend)
                XCTAssertNil(chat.autoContinueQuotaResetAt)
            }
        }
    }
}

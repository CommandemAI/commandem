import Foundation
import Observation
import XCTest
@testable import CommandemMenuBar

// Fake receiving/state controls only; no start/send/process/window/provider call.
// A supported fresh named preference suite is installed before constructing Chat.
@MainActor
final class ChatLegacyFullAutoPaneTests: XCTestCase {
    private var suite: String!
    private var defaults: UserDefaults!
    private var previousDefaults: UserDefaults?
    private let canonical = "Full autonomy auto-approved 68 commands."

    override func setUpWithError() throws {
        try super.setUpWithError()
        previousDefaults = TestPrefsOverride.active
        suite = "commandem-test-legacy-pane-notice-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        XCTAssertTrue(defaults.persistentDomain(forName: suite)?.isEmpty ?? true,
                      "INSTRUMENT_INVALID: fresh named suite is not empty")
        TestPrefsOverride.active = defaults
    }

    override func tearDownWithError() throws {
        TestPrefsOverride.active = previousDefaults
        if let suite, let defaults {
            defaults.removePersistentDomain(forName: suite)
            XCTAssertTrue(defaults.persistentDomain(forName: suite)?.isEmpty ?? true,
                          "INSTRUMENT_INVALID: owned named suite cleanup is not empty")
        }
        defaults = nil
        try super.tearDownWithError()
    }

    private func receive(_ chat: CommandemChat, _ json: [String: Any]) throws {
        let data = try JSONSerialization.data(withJSONObject: json)
        XCTAssertNotNil(try JSONDecoder().decode(ChatEvent.self, from: data).event,
                        "INSTRUMENT_INVALID: fake event did not decode")
        chat.handle(data)
    }

    private func hello(_ chat: CommandemChat, provider: String?) throws {
        var data: [String: Any] = ["event": "hello"]
        if let provider { data["provider"] = provider }
        try receive(chat, data)
        XCTAssertEqual(chat.capabilityProvider, provider, "PROVIDER_DELIVERY_ADMISSION")
    }

    private func notice(_ chat: CommandemChat, text: String? = nil) throws -> ChatNoticeOccurrence {
        let text = text ?? canonical
        try receive(chat, ["event": "notice", "text": text])
        let raw = try XCTUnwrap(chat.noticeOccurrence, "RAW_OCCURRENCE_ADMISSION")
        XCTAssertEqual(raw.text, text)
        return raw
    }

    func testCanonicalCodexPaneFilterKeepsRawOccurrenceAndExactID() throws {
        let chat = CommandemChat()
        try hello(chat, provider: "codex")
        let raw = try notice(chat)
        XCTAssertNil(chat.paneNoticeOccurrence, "LEGACY_COUNT_VISIBLE_IN_PANE")
        _ = chat.paneNoticeOccurrence
        XCTAssertEqual(chat.noticeOccurrence, raw)
        XCTAssertEqual(chat.notice, canonical)
        XCTAssertTrue(chat.dismissNotice(raw), "original exact-ID dismissal still works")
        XCTAssertNil(chat.noticeOccurrence)
    }

    func testSameTextReplacementKeepsNewUUIDAndRejectsOldDismiss() throws {
        let chat = CommandemChat()
        try hello(chat, provider: "codex")
        let first = try notice(chat)
        let replacement = try notice(chat)
        XCTAssertNotEqual(first.id, replacement.id)
        XCTAssertNil(chat.paneNoticeOccurrence)
        XCTAssertFalse(chat.dismissNotice(first))
        XCTAssertEqual(chat.noticeOccurrence, replacement)
        XCTAssertTrue(chat.dismissNotice(replacement))
    }

    func testUnknownProviderDoesNotInferFromRegistryAgent() throws {
        let chat = CommandemChat()
        chat.registryAgent = "codex"
        let raw = try notice(chat)
        XCTAssertNil(chat.capabilityProvider)
        XCTAssertEqual(chat.paneNoticeOccurrence, raw)
    }

    func testPrivateCurrentStartArgsSupplyOnlyAbsentConfirmedProvider() throws {
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting(agent: "codex")
        let raw = try notice(chat)
        XCTAssertNil(chat.capabilityProvider)
        XCTAssertNil(chat.paneNoticeOccurrence)
        XCTAssertEqual(chat.noticeOccurrence, raw)
        try hello(chat, provider: "claude")
        let replacement = try notice(chat)
        XCTAssertEqual(chat.paneNoticeOccurrence, replacement,
                       "confirmed non-Codex must override requested Codex")
    }

    func testConfirmedCodexWinsDifferentRequestedProviderButEmptyConfirmedIsUnknown() throws {
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting(agent: "claude")
        try hello(chat, provider: "codex")
        let raw = try notice(chat)
        XCTAssertNil(chat.paneNoticeOccurrence)
        XCTAssertEqual(chat.noticeOccurrence, raw)
        chat.setLastStartArgsForTesting(agent: "codex")
        try hello(chat, provider: "")
        let unknown = try notice(chat)
        XCTAssertEqual(chat.paneNoticeOccurrence, unknown)
    }

    func testUnrelatedDenyPrivacyAndPartialTextKeepExactVisibleOccurrence() throws {
        let chat = CommandemChat()
        try hello(chat, provider: "codex")
        for text in ["Request denied by policy.", "Privacy review is required.",
            "Full autonomy auto-approved 68 commands. The next request was denied.",
            "Diagnostic quotes Full autonomy auto-approved 68 commands.",
            "A different informational message"] {
            let raw = try notice(chat, text: text)
            XCTAssertEqual(chat.paneNoticeOccurrence, raw)
            XCTAssertEqual(chat.noticeOccurrence, raw)
        }
    }

    func testAccessorCannotMutateOperationalStateOrOtherError() throws {
        let chat = CommandemChat()
        try hello(chat, provider: "codex")
        let raw = try notice(chat)
        chat.busy = true
        chat.loading = true
        chat.connected = true
        chat.pendingPlan = "synthetic plan"
        chat.pendingDraft = "synthetic draft"
        chat.lastError = "synthetic denial error"
        chat.pendingConfirm = .init(id: "synthetic-confirm", tool: "synthetic-tool", preview: "synthetic-preview")
        let confirm = chat.pendingConfirm
        XCTAssertNil(chat.paneNoticeOccurrence)
        XCTAssertEqual(chat.noticeOccurrence, raw)
        XCTAssertTrue(chat.busy)
        XCTAssertTrue(chat.loading)
        XCTAssertTrue(chat.connected)
        XCTAssertEqual(chat.pendingPlan, "synthetic plan")
        XCTAssertEqual(chat.pendingDraft, "synthetic draft")
        XCTAssertEqual(chat.lastError, "synthetic denial error")
        XCTAssertEqual(chat.pendingConfirm, confirm)
    }

    func testTypedPrivacyIssueRemainsIndependentOfGenericCompatibility() throws {
        let chat = CommandemChat()
        try hello(chat, provider: "codex")
        let raw = try notice(chat)
        try receive(chat, ["event": "error", "message": "synthetic private refusal",
            "privacy": ["kind": "blocked", "phase": "startup", "audit_failed": false]])
        let issue = try XCTUnwrap(chat.privacyIssue, "TYPED_PRIVACY_ADMISSION")
        XCTAssertNil(chat.paneNoticeOccurrence)
        XCTAssertEqual(chat.privacyIssue, issue)
        XCTAssertEqual(chat.noticeOccurrence, raw)
    }

    func testTypedPrivacyOverrideRemainsIndependentOfGenericCompatibility() throws {
        let chat = CommandemChat()
        try hello(chat, provider: "codex")
        let raw = try notice(chat)
        try receive(chat, ["event": "notice", "text": canonical,
            "privacy_override": ["occurrence_id": String(repeating: "a", count: 64),
                "route": "ordinary_sensitive_review", "classification": "internal",
                "phase": "startup", "message_ids": [String]()]])
        let use = try XCTUnwrap(chat.privacyOverrideUse, "TYPED_OVERRIDE_ADMISSION")
        let transcript = chat.messages
        XCTAssertNil(chat.paneNoticeOccurrence)
        XCTAssertEqual(chat.privacyOverrideUse, use)
        XCTAssertEqual(chat.noticeOccurrence, raw, "typed override must never reach generic notice replacement")
        XCTAssertEqual(chat.messages, transcript)
    }
    func testRealChatEqualErrorPublicationRenewsAndNotifiesRevision() throws {
        let chat = CommandemChat()
        chat.lastError = "Synthetic repeated error"
        let first = try XCTUnwrap(chat.noticeOccurrenceRevisions.current(.lastError))
        final class Flag: @unchecked Sendable {
            private let lock = NSLock()
            private var changed = false
            func mark() { lock.lock(); changed = true; lock.unlock() }
            func value() -> Bool { lock.lock(); defer { lock.unlock() }; return changed }
        }
        let notification = Flag()
        withObservationTracking {
            _ = chat.noticeOccurrenceRevisions.current(.lastError)
        } onChange: { notification.mark() }
        chat.lastError = "Synthetic repeated error"
        let replacement = try XCTUnwrap(chat.noticeOccurrenceRevisions.current(.lastError))
        XCTAssertNotEqual(first, replacement, "EQUAL_PUBLICATION_REUSED_NOTICE_ID")
        XCTAssertTrue(notification.value(), "EQUAL_PUBLICATION_DID_NOT_INVALIDATE_PRESENTATION")
        chat.lastError = nil
        XCTAssertNil(chat.noticeOccurrenceRevisions.current(.lastError))
    }

    func testRealChatReconnectEnrichmentKeepsEpisodeAndNewEpisodeRenews() throws {
        let chat = CommandemChat()
        let status = CommandemChat.ReconnectStatus(reason: "Synthetic transport failure",
            attempt: 1, maxAttempts: 3, retryAt: .distantFuture)
        chat.reconnectStatus = status
        let first = try XCTUnwrap(chat.noticeOccurrenceRevisions.current(.reconnect))
        var enriched = status
        enriched.attempt = 2
        chat.reconnectStatus = enriched
        XCTAssertEqual(chat.noticeOccurrenceRevisions.current(.reconnect), first)
        chat.reconnectStatus = nil
        XCTAssertNil(chat.noticeOccurrenceRevisions.current(.reconnect))
        chat.reconnectStatus = status
        XCTAssertNotEqual(chat.noticeOccurrenceRevisions.current(.reconnect), first)
    }

}

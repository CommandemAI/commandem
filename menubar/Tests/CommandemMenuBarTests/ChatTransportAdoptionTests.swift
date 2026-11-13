import XCTest
import Foundation
@testable import CommandemMenuBar

/// Mission m-60289f3a (chat-survive-app-recovery), the Swift "Swift
/// follow-up" half: unit/probe coverage for the adoption decision table,
/// replay de-duplication, and pending-approval re-surface, per the
/// mission's own test plan. The Go kernel + CLI bridge are proven with real
/// processes in cmd/commandem/chat_transport_attach_test.go; these tests
/// cover the Swift-side consumer with fakes, the same split the Go side
/// itself uses (package fakes, then real processes).
final class ChatTransportAdoptionTests: XCTestCase {

    // MARK: - The adoption decision table (adopt vs reap reasons)

    func testFeatureDisabledNeverAttemptsAndNeverAdopts() {
        var attempted = false
        let disposition = ChatTransportAdoption.decide(transportDir: "/tmp/x", featureEnabled: false) {
            attempted = true
            return .adopted(generation: 1)
        }
        XCTAssertFalse(attempted, "an ineligible entry must never pay for a real dial attempt")
        XCTAssertEqual(disposition, .notEligible("transport feature disabled"))
    }

    func testNoTransportDirectoryRecordedIsNotEligible() {
        var attempted = false
        let disposition = ChatTransportAdoption.decide(transportDir: nil, featureEnabled: true) {
            attempted = true
            return .adopted(generation: 1)
        }
        XCTAssertFalse(attempted)
        XCTAssertEqual(disposition, .notEligible("no transport directory recorded for this entry"))
    }

    func testEmptyTransportDirectoryIsNotEligible() {
        let disposition = ChatTransportAdoption.decide(transportDir: "", featureEnabled: true) {
            .adopted(generation: 1)
        }
        XCTAssertEqual(disposition, .notEligible("no transport directory recorded for this entry"))
    }

    func testEligibleEntrySuccessfulAttemptAdopts() {
        let disposition = ChatTransportAdoption.decide(transportDir: "/tmp/x", featureEnabled: true) {
            .adopted(generation: 7)
        }
        XCTAssertEqual(disposition, .adopted(generation: 7))
    }

    func testEligibleEntryFailedAttemptNamesTheReason() {
        let disposition = ChatTransportAdoption.decide(transportDir: "/tmp/x", featureEnabled: true) {
            .failed(reason: "host unreachable")
        }
        XCTAssertEqual(disposition, .attemptFailed("host unreachable"))
    }

    // MARK: - ChatTransportPrefs.eligible (agent + privacy matrix)

    /// Isolates TestPrefsOverride.active for the duration of `body`, per
    /// its own doc comment's required pattern (an isolated suite, cleared
    /// afterward -- a leaked override would silently redirect later tests
    /// in the same worker process).
    private func withIsolatedPrefs(_ body: (UserDefaults) -> Void) {
        let suite = ScratchDefaults(suiteName: "chat-transport-adoption-test-\(UUID())")!
        TestPrefsOverride.active = suite
        defer { TestPrefsOverride.active = nil }
        body(suite)
    }

    func testEligibleRequiresStandardPrivacy() {
        withIsolatedPrefs { defaults in
            defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
            XCTAssertTrue(ChatTransportPrefs.eligible(agent: "claude", privacyMode: .standard))
            XCTAssertFalse(ChatTransportPrefs.eligible(agent: "claude", privacyMode: .incognito))
            XCTAssertFalse(ChatTransportPrefs.eligible(agent: "claude", privacyMode: .strict))
        }
    }

    func testEligibleRequiresTheFeatureFlag() {
        withIsolatedPrefs { defaults in
            defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
            XCTAssertFalse(ChatTransportPrefs.eligible(agent: "claude", privacyMode: .standard),
                           "default OFF: the feature must not be eligible until explicitly armed")
        }
    }

    func testEligibleAgentAllowlistMatchesTheGoSideRestriction() {
        withIsolatedPrefs { defaults in
            defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
            for agent in ["claude", "codex", "gemini", ""] {
                XCTAssertTrue(ChatTransportPrefs.eligible(agent: agent, privacyMode: .standard),
                              "\(agent) should be eligible (empty defaults to claude)")
            }
            for agent in ["local", "antigravity", "goose"] {
                XCTAssertFalse(ChatTransportPrefs.eligible(agent: agent, privacyMode: .standard),
                               "\(agent) is not one of the Go side's resolveChatTransportScope providers")
            }
        }
    }

    // MARK: - Replay de-duplication

    @MainActor
    private func handleLine(_ chat: CommandemChat, _ line: String) {
        if let data = line.data(using: .utf8) { chat.handle(data) }
    }

    @MainActor
    func testControlLinesAreNeverRenderedAsMessagesOrErrors() {
        let c = CommandemChat()
        handleLine(c, #"{"chat_transport_control":"attached","generation":1}"#)
        handleLine(c, #"{"event":"message","ts":"2026-10-20T00:00:00Z","role":"user","text":"hi"}"#)
        handleLine(c, #"{"chat_transport_control":"offset","generation":1,"offset":5}"#)
        handleLine(c, #"{"event":"message","ts":"2026-10-20T00:00:01Z","role":"assistant","text":"hello"}"#)
        XCTAssertEqual(c.messages.count, 2, "only the two real message events should have rendered")
        XCTAssertNil(c.lastError, "a control line must never be mistaken for malformed ChatEvent JSON")
        XCTAssertEqual(c.messages.map(\.text), ["hi", "hello"])
    }

    @MainActor
    func testReplayingTheSameBufferedEventsExactlyOnceProducesNoDuplicates() {
        // Simulates adoptTransportProcess's leftover-replay path: a batch of
        // lines (as the journal would deliver them to a freshly adopted,
        // always-empty chat -- see adoptTransportProcess's own doc comment
        // on why there is nothing on screen yet to deduplicate against) is
        // handed to handle() once each, exactly as the real line-splitting
        // loop does. No event may be double-counted.
        let c = CommandemChat()
        let lines = [
            #"{"chat_transport_control":"attached","generation":1}"#,
            #"{"event":"message","ts":"2026-10-20T00:00:00Z","role":"user","text":"turn one"}"#,
            #"{"event":"message","ts":"2026-10-20T00:00:01Z","role":"assistant","text":"reply one"}"#,
            #"{"event":"result","ts":"2026-10-20T00:00:02Z"}"#,
        ]
        for line in lines { handleLine(c, line) }
        XCTAssertEqual(c.messages.count, 2)
        XCTAssertEqual(c.messages.map(\.text), ["turn one", "reply one"])
        // Replaying the EXACT same lines a second time (what a buggy
        // double-wiring would do) must be visibly wrong under this
        // assertion -- proving the test can discriminate the failure it
        // guards against, not merely pass on the intended path.
        for line in lines { handleLine(c, line) }
        XCTAssertEqual(c.messages.count, 4, "a real second delivery DOES double the count; "
            + "this assertion exists to prove the count check above is meaningful, not to "
            + "endorse double delivery -- adoptTransportProcess must only ever hand each byte "
            + "range to handle() once, which is what the leftover/seedBuffer split is for")
    }

    // MARK: - Pending-approval re-surface

    @MainActor
    func testReplayedConfirmEventReSurfacesPendingApproval() throws {
        // Mirrors the Go side's TestChatTransportPendingApprovalSurvivesOwnerSwap:
        // a `confirm` event that was raised before this (freshly adopted)
        // instance ever existed must still re-surface as a pending approval
        // once replayed through the ordinary handle() pipeline -- the exact
        // same mechanism an ordinary resume already relies on (the confirm
        // event's own `historical` field, not anything transport-specific,
        // decides whether it re-arms; see handle()'s `case "confirm"`).
        let c = CommandemChat()
        handleLine(c, #"{"chat_transport_control":"attached","generation":2}"#)
        handleLine(c, """
        {"event":"confirm","ts":"2026-10-20T00:00:00Z","confirm_id":"replay-1",
         "tool":"Bash","tool_input":"rm -rf build/"}
        """)
        let pc = try XCTUnwrap(c.pendingConfirm, "a replayed, unresolved confirm must re-surface")
        XCTAssertEqual(pc.id, "replay-1")
        XCTAssertEqual(pc.tool, "Bash")
    }

    @MainActor
    func testReplayedAndAlreadyResolvedConfirmLeavesNothingPending() {
        // If the journal ALSO contains whatever resolved the approval before
        // the crash (chatperm.go's own "confirm_resolved"), replay must land
        // back at "nothing pending" -- not re-surface a decision that was
        // already made.
        let c = CommandemChat()
        handleLine(c, """
        {"event":"confirm","ts":"2026-10-20T00:00:00Z","confirm_id":"replay-2",
         "tool":"Bash","tool_input":"ls"}
        """)
        XCTAssertNotNil(c.pendingConfirm, "the confirm must surface first, or this test proves nothing")
        handleLine(c, #"{"event":"confirm_resolved","ts":"2026-10-20T00:00:01Z","confirm_id":"replay-2"}"#)
        XCTAssertNil(c.pendingConfirm, "a replayed resolution must end back at nothing pending")
    }

    // MARK: - ChatProcessLedger.replaceAdopted

    func testReplaceAdoptedRemovesOldAndRecordsTheNewTransportFields() {
        let old = ChatProcessLedger.Entry(pid: 999_001, lstart: "Fri May 23 10:00:00 2026",
                                          project: "P", agent: "claude", preferenceKey: "P")
        ChatProcessLedger.append(old)
        let newPID = getpid() // any real, currently-alive pid works for the identity lookup
        ChatProcessLedger.replaceAdopted(old: old, newPID: newPID,
                                         transportDir: "/tmp/fake-dir", generation: 3)
        guard case .available(let entries) = ChatProcessLedger.observedSnapshot() else {
            return XCTFail("expected a readable ledger")
        }
        XCTAssertFalse(entries.contains(old), "the stale pre-adoption entry must be removed")
        guard let replacement = entries.first(where: { $0.pid == newPID }) else {
            return XCTFail("expected a new entry for the adopted pid")
        }
        XCTAssertEqual(replacement.transportDir, "/tmp/fake-dir")
        XCTAssertEqual(replacement.transportGeneration, 3)
        XCTAssertEqual(replacement.project, "P")
        XCTAssertEqual(replacement.agent, "claude")
        XCTAssertEqual(replacement.preferenceKey, "P")
        XCTAssertEqual(replacement.ownerPid, getpid(), "the adopting instance becomes the new owner")
        ChatProcessLedger.remove(pid: newPID) // leave the per-test ledger file clean
    }

    // MARK: - reapOwnChatProxies excludes transport-capable owned entries

    func testReapOwnChatProxiesNeverSignalsATransportCapableEntry() {
        let fakeLstart = "Fri May 23 10:00:00 2026"
        let me = getpid()
        var entry = ChatProcessLedger.Entry(pid: 555_001, lstart: fakeLstart, project: "P", agent: "claude",
                                            ownerPid: me, ownerLstart: fakeLstart)
        entry.transportDir = "/tmp/some-dir"
        ChatProcessLedger.append(entry)
        var signalled: [Int32] = []
        let handled = ChatProcessLedger.reapOwnChatProxies(
            statusLookup: { pid, _ in
                if pid == me || pid == entry.pid { return .alive(fakeLstart) }
                return .dead
            },
            signal: { pid in signalled.append(pid); return true })
        XCTAssertTrue(handled.isEmpty, "a transport-capable entry must never be in the reaped set")
        XCTAssertTrue(signalled.isEmpty, "a transport-capable entry must never be signalled at all")
        guard case .available(let entries) = ChatProcessLedger.observedSnapshot() else {
            return XCTFail("expected a readable ledger")
        }
        XCTAssertTrue(entries.contains(where: { $0.pid == entry.pid }),
                      "the entry must be left in the ledger for detach-and-reattach, not pruned")
        ChatProcessLedger.remove(pid: entry.pid) // leave the per-test ledger file clean
    }

    func testReapOwnChatProxiesStillReapsAnOrdinaryNonTransportEntry() {
        // Control: proves the exclusion above is SPECIFIC to transportDir,
        // not an accidental "nothing gets reaped anymore" regression.
        let fakeLstart = "Fri May 23 10:00:00 2026"
        let me = getpid()
        let entry = ChatProcessLedger.Entry(pid: 555_002, lstart: fakeLstart, project: "P", agent: "claude",
                                            ownerPid: me, ownerLstart: fakeLstart)
        ChatProcessLedger.append(entry)
        var signalled: [Int32] = []
        let handled = ChatProcessLedger.reapOwnChatProxies(
            statusLookup: { pid, _ in
                if pid == me { return .alive(fakeLstart) }
                if pid == entry.pid { return signalled.isEmpty ? .alive(fakeLstart) : .dead }
                return .dead
            },
            signal: { pid in signalled.append(pid); return true })
        XCTAssertEqual(handled, [entry.pid])
        XCTAssertEqual(signalled, [entry.pid])
    }

    // MARK: - Naming helpers

    func testTabIdentityFallsBackToProjectWhenPreferenceKeyIsEmpty() {
        XCTAssertEqual(ChatTransportAdoption.tabIdentity(preferenceKey: "", project: "MyProject"), "MyProject")
        XCTAssertEqual(ChatTransportAdoption.tabIdentity(preferenceKey: "pane-1", project: "MyProject"), "pane-1")
    }

    func testFreshTransportDirectoryIsUniqueEachCall() {
        let base = URL(fileURLWithPath: "/tmp")
        let a = ChatTransportAdoption.freshTransportDirectory(baseDir: base)
        let b = ChatTransportAdoption.freshTransportDirectory(baseDir: base)
        XCTAssertNotEqual(a, b)
        XCTAssertTrue(a.path.hasPrefix(base.appendingPathComponent("chat_transport").path))
    }
}

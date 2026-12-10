import XCTest
@testable import CommandemMenuBar

// Tests for the data/state/prefs logic that lives alongside ChatPaneView
// in CommandemChatPane.swift: ChatDraftPrefs, ChatModePrefs, ChatModelPrefs,
// ChatEffortPrefs, ChatPickPrefs serialization, and SessionPick equality.
//
// WindowPrefsTests already covers some of these; this file fills the gaps
// (ChatModelPrefs, ChatEffortPrefs defaults + invalid, SessionPick
// equality semantics) and adds parseEventTS coverage (the timestamp
// parser shared between CommandemChat and the bubble renderer).
// ISOLATION: ChatModePrefs/ChatModelPrefs/ChatEffortPrefs/ChatPickPrefs
// have no injectable `defaults` parameter -- routed through
// TestPrefsOverride into a per-test isolated suite instead of racing
// other `swift test` processes on the real, shared UserDefaults.standard
// domain.
final class CommandemChatPaneTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-pane-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    @MainActor
    func testColdPaneUsesProjectAndExplicitTabAccountsBeforeAppearance() {
        let oldCatalog = Dictionary(uniqueKeysWithValues: AgentAccountProfiles.supportedProviders
            .filter { AgentAccountProfiles.isLoaded($0) }
            .map { ($0, AgentAccountProfiles.accounts(for: $0)) })
        AgentAccountProfiles.installForTesting(["claude": [
            .init(name: "default", managed: false),
            .init(name: "project-account", managed: true),
            .init(name: "tab-account", managed: true),
        ]])
        defer { AgentAccountProfiles.installForTesting(oldCatalog) }
        let project = "Synthetic startup project"
        let namespace = project + "\u{1}tab:0"
        let chat = CommandemChat()
        chat.registryPreferenceKey = namespace
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false)
        let pane = ChatPaneView(project: project, model: model, chat: chat,
            mode: .constant("default"), chatModel: .constant("default"), chatEffort: .constant("default"),
            chatAgent: .constant("claude"), chatWorkbench: .constant(false), pick: .constant(.auto),
            reloadNonce: .constant(0), findRequest: .constant(0))
        AgentAccountPrefs.set("project-account", agent: "claude", for: project)
        XCTAssertEqual(pane.activeSessionPreferenceKey,
                       AgentAccountPrefs.sessionPreferenceKey(namespace, agent: "claude", account: "project-account"))
        AgentAccountPrefs.set("tab-account", agent: "claude", for: project, preferenceKey: namespace)
        XCTAssertEqual(pane.activeSessionPreferenceKey,
                       AgentAccountPrefs.sessionPreferenceKey(namespace, agent: "claude", account: "tab-account"))
        AgentAccountPrefs.set("default", agent: "claude", for: project, preferenceKey: namespace)
        XCTAssertEqual(pane.activeSessionPreferenceKey, namespace, "an explicitly chosen default tab wins")
    }

    func testHeaderProfileValueStaysReadableAndBounded() {
        XCTAssertEqual(ChatPaneView.compactHeaderValue("default"), "default")
        let compact = ChatPaneView.compactHeaderValue("reg-at-example-corp")
        XCTAssertEqual(compact, "reg-at-example-co…")
        XCTAssertEqual(compact.count, 18)
    }

    func testProfileSwitchDefersOnlyWhileATurnIsBusy() {
        XCTAssertEqual(
            ChatPaneView.profileSwitchDecision(
                current: "first", requested: "second", busy: true, clearOverride: false),
            .deferUntilIdle)
        XCTAssertEqual(
            ChatPaneView.profileSwitchDecision(
                current: "first", requested: "second", busy: false, clearOverride: false),
            .applyNow)
    }

    func testChoosingCurrentProfileCancelsPendingSwitchUnlessClearingOverride() {
        XCTAssertEqual(
            ChatPaneView.profileSwitchDecision(
                current: "first", requested: "first", busy: true, clearOverride: false),
            .unchanged)
        XCTAssertEqual(
            ChatPaneView.profileSwitchDecision(
                current: "first", requested: "first", busy: true, clearOverride: true),
            .deferUntilIdle,
            "removing a pane override is a real preference change even when its resolved Profile matches")
    }

    func testPendingProfileLabelKeepsRunningAndQueuedIdentitiesVisible() {
        XCTAssertEqual(
            ChatPaneView.profileHeaderTitle(current: "default", pending: nil),
            "default", "no prefix -- the control's position already identifies it as Profile")
        XCTAssertEqual(
            ChatPaneView.profileHeaderTitle(
                current: "reg-at-first-example", pending: "reg-at-second-example"),
            "first-ex… → second-e…")
    }

    // MARK: - ChatDraftPrefs round-trip

    func testChatDraftPrefsSetGetClear() {
        let p = projName()
        defer { ChatDraftPrefs.setDraft("", for: p) }

        // Initially empty.
        XCTAssertEqual(ChatDraftPrefs.draft(for: p), "")

        // Set and read back.
        ChatDraftPrefs.setDraft("unsent message", for: p)
        XCTAssertEqual(ChatDraftPrefs.draft(for: p), "unsent message")

        // Clear (set empty) and confirm.
        ChatDraftPrefs.setDraft("", for: p)
        XCTAssertEqual(ChatDraftPrefs.draft(for: p), "")
    }

    func testChatDraftPrefsPerProjectIsolation() {
        let a = projName()
        let b = projName()
        defer {
            ChatDraftPrefs.setDraft("", for: a)
            ChatDraftPrefs.setDraft("", for: b)
        }
        ChatDraftPrefs.setDraft("alpha", for: a)
        ChatDraftPrefs.setDraft("beta", for: b)
        XCTAssertEqual(ChatDraftPrefs.draft(for: a), "alpha")
        XCTAssertEqual(ChatDraftPrefs.draft(for: b), "beta")
    }

    // MARK: - ChatModePrefs

    func testChatModePrefsRejectsInvalidStoredValue() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatMode.\(p)") }
        defaults.set("nonexistent_mode", forKey: "commandem.chatMode.\(p)")
        XCTAssertEqual(ChatModePrefs.mode(for: p, agent: "claude"), "bypassPermissions",
                       "invalid stored mode must fall back to the default (Guarded auto)")
    }

    func testChatModePrefsAllModesRoundTrip() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatMode.\(p).claude") }
        for m in ChatModePrefs.all {
            ChatModePrefs.setMode(m, for: p, agent: "claude")
            XCTAssertEqual(ChatModePrefs.mode(for: p, agent: "claude"), m,
                           "mode \(m) must survive a round-trip")
        }
    }

    // MARK: - ChatModelPrefs

    func testChatModelPrefsDefaultsToDefault() {
        let p = projName()
        XCTAssertEqual(ChatModelPrefs.model(for: p), "default",
                       "unset project must resolve to the global default")
    }

    func testChatModelPrefsRoundTripsValidModel() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatModel.\(p)") }
        ChatModelPrefs.setModel("opus", for: p)
        XCTAssertEqual(ChatModelPrefs.model(for: p), "opus")
    }

    func testChatModelPrefsPreservesCustomClaudeModelID() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatModel.\(p)") }
        defaults.set("claude-enterprise-custom", forKey: "commandem.chatModel.\(p)")
        XCTAssertEqual(ChatModelPrefs.model(for: p), "claude-enterprise-custom",
                       "custom provider IDs must survive even when discovery does not list them")
    }

    func testChatModelPrefsAllModelsRoundTrip() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatModel.\(p)") }
        for m in ChatModelPrefs.all {
            ChatModelPrefs.setModel(m, for: p)
            XCTAssertEqual(ChatModelPrefs.model(for: p), m)
        }
    }

    func testChatModelPrefsKeepPinnedFableSelectionVerbatim() {
        // Built-in aliases remain available before discovery. A preference
        // stored with the pinned full id must still round-trip and keep its label.
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatModel.\(p)") }
        ChatModelPrefs.setModel("claude-fable-5", for: p)
        XCTAssertEqual(ChatModelPrefs.model(for: p), "claude-fable-5")
        XCTAssertEqual(ChatModelPrefs.label("claude-fable-5"), "Fable 5 (pinned)")
    }

    @MainActor func testChatModelPrefsLabel() {
        let catalogue = ClaudeModelCatalog.shared, saved = ClaudeModelCatalog.shared.snapshotForTesting()
        catalogue.resetForTesting(directory: nil)
        defer { catalogue.restoreForTesting(saved) }
        // The picker shows a friendly name; the tag (passed to claude)
        // stays the raw value. Unobserved aliases cannot claim a version.
        XCTAssertEqual(ChatModelPrefs.label("claude-fable-5"), "Fable 5 (pinned)")
        XCTAssertEqual(ChatModelPrefs.label("fable"), "Fable (latest)")
        XCTAssertEqual(ChatModelPrefs.label("opus"), "Opus (latest)")
        // "default" (no --model flag) is shown spelled-out, never a bare "default".
        XCTAssertEqual(ChatModelPrefs.label("default"), "Claude's default")
        XCTAssertTrue(catalogue.accept(Data(#"{"alias_targets":{"fable":{"id":"owned-fable-current","name":"Owned Fable current"},"opus":{"id":"owned-opus-current","name":"Owned Opus current"}}}"#.utf8)))
        XCTAssertEqual(ChatModelPrefs.label("fable"), "Owned Fable current")
        XCTAssertEqual(ChatModelPrefs.label("opus"), "Owned Opus current")
        XCTAssertEqual(ChatModelPrefs.label("claude-fable-5"), "Fable 5 (pinned)")
        XCTAssertEqual(ChatModelPrefs.label("default"), "Claude's default")
    }

    // MARK: - ChatEffortPrefs

    func testChatEffortPrefsDefaultsToDefault() {
        let p = projName()
        XCTAssertEqual(ChatEffortPrefs.effort(for: p), "default",
                       "unset project must resolve to the global default")
    }

    func testChatEffortPrefsRoundTripsValidEffort() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatEffort.\(p)") }
        ChatEffortPrefs.setEffort("high", for: p)
        XCTAssertEqual(ChatEffortPrefs.effort(for: p), "high")
    }

    func testChatEffortPrefsRejectsInvalidStoredValue() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatEffort.\(p)") }
        defaults.set("turbo", forKey: "commandem.chatEffort.\(p)")
        XCTAssertEqual(ChatEffortPrefs.effort(for: p), "default",
                       "invalid stored effort must fall back to default")
    }

    func testChatEffortPrefsAllEffortsRoundTrip() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatEffort.\(p)") }
        for e in ChatEffortPrefs.all {
            ChatEffortPrefs.setEffort(e, for: p)
            XCTAssertEqual(ChatEffortPrefs.effort(for: p), e)
        }
    }

    // MARK: - SessionPick equality

    func testSessionPickAutoEquality() {
        XCTAssertEqual(SessionPick.auto, SessionPick.auto)
    }

    func testSessionPickFreshEquality() {
        XCTAssertEqual(SessionPick.fresh, SessionPick.fresh)
    }

    func testSessionPickResumeEquality() {
        let id = "984e7201-0cdc-4b87-abec-51366108a006"
        XCTAssertEqual(SessionPick.resume(id), SessionPick.resume(id))
    }

    func testSessionPickResumeDifferentIDsNotEqual() {
        XCTAssertNotEqual(SessionPick.resume("aaa"), SessionPick.resume("bbb"))
    }

    func testSessionPickDifferentCasesNotEqual() {
        XCTAssertNotEqual(SessionPick.auto, SessionPick.fresh)
    }

    // MARK: - ChatPickPrefs serialization round-trip

    func testChatPickPrefsAutoSerializesAsAbsent() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatPick.\(p)") }
        ChatPickPrefs.setPick(.auto, for: p)
        XCTAssertNil(defaults.string(forKey: "commandem.chatPick.\(p)"),
                     ".auto must remove the key (so global-default changes pick up)")
        XCTAssertEqual(ChatPickPrefs.pick(for: p), .auto)
    }

    func testChatPickPrefsFreshSerializesAsFresh() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatPick.\(p)") }
        ChatPickPrefs.setPick(.fresh, for: p)
        XCTAssertEqual(defaults.string(forKey: "commandem.chatPick.\(p)"), "fresh")
        XCTAssertEqual(ChatPickPrefs.pick(for: p), .fresh)
    }

    func testChatPickPrefsResumeSerializesWithPrefix() {
        let p = projName()
        let sid = "abc-123"
        defer { defaults.removeObject(forKey: "commandem.chatPick.\(p)") }
        ChatPickPrefs.setPick(.resume(sid), for: p)
        XCTAssertEqual(defaults.string(forKey: "commandem.chatPick.\(p)"),
                       "resume:abc-123")
        XCTAssertEqual(ChatPickPrefs.pick(for: p), .resume(sid))
    }

    func testChatPickPrefsGarbageDecodesAsAuto() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatPick.\(p)") }
        defaults.set("unknown_value", forKey: "commandem.chatPick.\(p)")
        XCTAssertEqual(ChatPickPrefs.pick(for: p), .auto,
                       "unrecognized serialized value must fall back to .auto")
    }

    // MARK: - parseEventTS (shared timestamp parser)

    func testParseEventTSValidRFC3339() {
        let d = parseEventTS("2026-05-21T12:00:00Z")
        let cal = Calendar(identifier: .gregorian)
        let comps = cal.dateComponents(in: TimeZone(identifier: "UTC")!, from: d)
        XCTAssertEqual(comps.year, 2026)
        XCTAssertEqual(comps.month, 5)
        XCTAssertEqual(comps.day, 21)
        XCTAssertEqual(comps.hour, 12)
    }

    func testParseEventTSStripsFractionalSeconds() {
        // Claude transcripts emit 9-digit nanos; ISO8601DateFormatter
        // chokes on them. parseEventTS strips the fractional part.
        let d = parseEventTS("2026-05-21T12:34:56.123456789Z")
        let cal = Calendar(identifier: .gregorian)
        let comps = cal.dateComponents(in: TimeZone(identifier: "UTC")!, from: d)
        XCTAssertEqual(comps.minute, 34)
        XCTAssertEqual(comps.second, 56)
    }

    func testParseEventTSNilReturnsCurrent() {
        let before = Date()
        let d = parseEventTS(nil)
        let after = Date()
        XCTAssertTrue(d >= before && d <= after,
                      "nil ts must fall back to approximately now")
    }

    func testParseEventTSEmptyReturnsCurrent() {
        let before = Date()
        let d = parseEventTS("")
        let after = Date()
        XCTAssertTrue(d >= before && d <= after,
                      "empty ts must fall back to approximately now")
    }

    func testParseEventTSWithNumericOffset() {
        // Some timestamps use +00:00 instead of Z.
        let d = parseEventTS("2026-05-21T12:00:00+00:00")
        let cal = Calendar(identifier: .gregorian)
        let comps = cal.dateComponents(in: TimeZone(identifier: "UTC")!, from: d)
        XCTAssertEqual(comps.hour, 12)
    }

    // MARK: - ChatAppearancePrefs.renderNanos

    func testRenderNanosInstantIsNonZeroFloor() {
        // "Instant" is a small NON-zero coalescing floor, not 0: a true 0
        // bypassed the render debounce and published on every stdout delta,
        // driving a re-render storm. It must be > 0 and the fastest setting.
        let instant = ChatAppearancePrefs.renderNanos("Instant")
        XCTAssertGreaterThan(instant, 0)
        XCTAssertLessThan(instant, ChatAppearancePrefs.renderNanos("Fast"))
    }

    func testRenderNanosFastIsSubNormal() {
        let fast = ChatAppearancePrefs.renderNanos("Fast")
        let normal = ChatAppearancePrefs.renderNanos("Normal")
        XCTAssertGreaterThan(fast, 0)
        XCTAssertLessThan(fast, normal)
    }

    func testRenderNanosSlowIsAboveNormal() {
        let slow = ChatAppearancePrefs.renderNanos("Slow")
        let normal = ChatAppearancePrefs.renderNanos("Normal")
        XCTAssertGreaterThan(slow, normal)
    }

    func testRenderNanosUnknownFallsBackToNormal() {
        XCTAssertEqual(ChatAppearancePrefs.renderNanos("bogus"),
                       ChatAppearancePrefs.renderNanos("Normal"))
        XCTAssertEqual(ChatAppearancePrefs.renderNanos(""),
                       ChatAppearancePrefs.renderNanos("Normal"))
    }

    // MARK: - helper

    private func projName() -> String {
        "CTPTest-\(UUID().uuidString.prefix(8))"
    }

    // MARK: pane restart classification (limit hold)

    @MainActor
    private func applyPaneRestart(_ chat: CommandemChat, oldKey: String, newKey: String) -> PaneRestartClassifier.Result {
        let r = PaneRestartClassifier.classify(oldKey: oldKey, newKey: newKey,
            isRunning: chat.isRunning, stagedResume: chat.hasStagedLimitResume)
        if r.decision == .restart { chat.stop() }
        return r
    }

    @MainActor
    func testPassiveRemountDuringLimitHoldKeepsStagedResume() {
        let chat = CommandemChat()
        chat.testSeedRelaunchQueueFacts(limitBlocked: true)
        XCTAssertTrue(chat.hasStagedLimitResume)
        let r = applyPaneRestart(chat, oldKey: "p|s|default|codex", newKey: "p|s|default|codex")
        XCTAssertEqual(r.decision, .keepStagedResume)
        XCTAssertEqual(r.reason, .viewIdentity)
        XCTAssertTrue(chat.hasStagedLimitResume, "a passive remount must not cancel the staged resume")
    }

    @MainActor
    func testRealBindingChangeStillCancelsStagedResume() {
        let chat = CommandemChat()
        chat.testSeedRelaunchQueueFacts(limitBlocked: true)
        let r = applyPaneRestart(chat, oldKey: "p|s|default|codex|account:a", newKey: "p|s|default|codex|account:b")
        XCTAssertEqual(r.decision, .restart)
        XCTAssertEqual(r.reason, .keyChange)
        XCTAssertFalse(chat.hasStagedLimitResume, "an account change is a real binding change and cancels")
    }

    func testRemountWithoutStagedResumeKeepsTodaysRestart() {
        let r = PaneRestartClassifier.classify(oldKey: "k", newKey: "k", isRunning: false, stagedResume: false)
        XCTAssertEqual(r.decision, .restart)
    }

    func testPaneRestartTraceLineNamesKeysAndReason() {
        let r = PaneRestartClassifier.classify(oldKey: "a", newKey: "b", isRunning: false, stagedResume: true)
        let line = PaneRestartClassifier.traceLine(r, oldKey: "a", newKey: "b", account: "acct", agent: "codex", mode: "default")
        XCTAssertTrue(line.hasPrefix("PANE-RESTART reason=key_change decision=restart"))
        XCTAssertTrue(line.contains("oldKey=a") && line.contains("newKey=b") && line.contains("account=acct"))
    }
}

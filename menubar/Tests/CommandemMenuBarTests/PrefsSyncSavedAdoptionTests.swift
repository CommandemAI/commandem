// Candidate controls; unchanged-source baseline evidence is retained separately.
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class PrefsSyncSavedAdoptionTests: XCTestCase {
    private final class RecordingDefaults: UserDefaults {
        var changes: [String] = []
        var beforeWrite: ((String) -> Void)?
        var ownedSuiteName = ""
        private var apiDepth = 0
        // Count top-level API calls, not Foundation's nested dispatch or physical writes.
        override func set(_ value: Any?, forKey key: String) {
            let topLevel = apiDepth == 0; apiDepth += 1
            defer { apiDepth -= 1 }
            if topLevel { beforeWrite?(key); changes.append(key) }
            super.set(value, forKey: key)
        }
        override func removeObject(forKey key: String) {
            let topLevel = apiDepth == 0; apiDepth += 1
            defer { apiDepth -= 1 }
            if topLevel { beforeWrite?(key); changes.append(key) }
            super.removeObject(forKey: key)
        }
    }
    private func withDefaults(_ body: (RecordingDefaults) throws -> Void) throws {
        let suite = "prefs-adoption-" + UUID().uuidString
        let d = try XCTUnwrap(RecordingDefaults(suiteName: suite))
        d.ownedSuiteName = suite
        let focus = PrefsSync.focusWindowSeconds, snooze = PrefsSync.snoozeDuration,
            directive = PrefsSync.directiveSyncMode
        defer {
            d.beforeWrite = nil; d.removePersistentDomain(forName: suite)
            PrefsSync.focusWindowSeconds = focus; PrefsSync.snoozeDuration = snooze
            PrefsSync.directiveSyncMode = directive
        }
        try body(d)
    }
    private func json(_ settings: [String: Any]) throws -> Data {
        try JSONSerialization.data(withJSONObject: ["settings": settings], options: [.sortedKeys])
    }
    // Read-only test instrumentation, not a new production/test API. The
    // callback sees bookkeeping at the instant each synchronous write begins.
    private func echo(_ sync: PrefsSync) throws -> String {
        try XCTUnwrap(Mirror(reflecting: sync).children.first { $0.label == "lastSeen" }?.value as? String)
    }
    private func revision(_ sync: PrefsSync) throws -> UInt64 {
        try XCTUnwrap(Mirror(reflecting: sync).children.first { $0.label == "savedSettingsRevision" }?.value as? UInt64)
    }

    func testChangedFieldsAdoptOnlyExistingMirrorsAndClosedReceipts() throws {
        try withDefaults { d in
            let sync = PrefsSync()
            let next: [String: Any] = ["default_mode": "plan", "focus_window": "1h30m",
                "home_widgets": "fleet:true:wide", "agent_name": "Synthetic",
                "agent": "codex", "snooze_duration": "2h", "directive_sync": "off",
                "autonomy": "guarded", "chat_allow_override": true, "power_mode": true]
            let receipt = try sync.adoptSavedSettingsJSON(json(next), previousJSON: json([:]), defaults: d)
            XCTAssertEqual(d.string(forKey: ChatModePrefs.defaultKey), "plan")
            XCTAssertEqual(d.string(forKey: AgentIdentityPrefs.key), "Synthetic")
            XCTAssertEqual(d.string(forKey: ChatAgentPrefs.defaultKey), "codex")
            XCTAssertEqual(d.string(forKey: HomeLayout.key), HomeLayout(encoded: "fleet:true:wide").normalized().encoded)
            XCTAssertEqual(d.string(forKey: "commandem.chatAutonomy"), "guarded")
            XCTAssertTrue(d.bool(forKey: "commandem.chatAllowOverride"))
            XCTAssertEqual(PrefsSync.focusWindowSeconds, 5400)
            XCTAssertEqual(PrefsSync.snoozeDuration, "2h"); XCTAssertEqual(PrefsSync.directiveSyncMode, "off")
            XCTAssertEqual(Set(d.changes), Set([ChatModePrefs.defaultKey, HomeLayout.key,
                AgentIdentityPrefs.key, ChatAgentPrefs.defaultKey, "commandem.chatAutonomy", "commandem.chatAllowOverride"]))
            XCTAssertEqual(receipt.statusMessage, "Saved: chat overrides armed; autonomy updated; power mode enabled for new sessions.")
        }
    }

    func testRemovedFieldsUseExistingDefaultsWithoutLaunchSeeding() throws {
        try withDefaults { d in
            let sync = PrefsSync()
            let removedKeys = [ChatModePrefs.defaultKey, HomeLayout.key, AgentIdentityPrefs.key,
                               ChatAgentPrefs.defaultKey, "commandem.chatAutonomy"]
            let initialEffectiveStrings = removedKeys.map { d.string(forKey: $0) }
            let initialEffectiveMode = d.string(forKey: ChatModePrefs.defaultKey) ?? ""
            let prior: [String: Any] = ["default_mode": "plan", "focus_window": "1h",
                "home_widgets": "fleet:false:wide", "agent_name": "Synthetic", "agent": "codex",
                "snooze_duration": "1h", "directive_sync": "off", "autonomy": "full",
                "chat_allow_override": true, "power_mode": true]
            _ = try sync.adoptSavedSettingsJSON(json(prior), previousJSON: json([:]), defaults: d)
            d.changes.removeAll()
            _ = try sync.adoptSavedSettingsJSON(json([:]), previousJSON: json(prior), defaults: d)
            for (key, initialEffective) in zip(removedKeys, initialEffectiveStrings) {
                XCTAssertNil(d.persistentDomain(forName: d.ownedSuiteName)?[key])
                XCTAssertEqual(d.string(forKey: key), initialEffective)
            }
            XCTAssertFalse(d.bool(forKey: "commandem.chatAllowOverride"))
            XCTAssertEqual(PrefsSync.focusWindowSeconds, 1800)
            XCTAssertEqual(PrefsSync.snoozeDuration, "24h"); XCTAssertEqual(PrefsSync.directiveSyncMode, "ask")
            XCTAssertEqual(try echo(sync), initialEffectiveMode)
            // This component has no CLI path parameter or seeding action.
        }
    }

    func testCommentOnlyEquivalentJSONPreservesDriftingMirrorsWithZeroWritesAndAdvancesRevision() throws {
        try withDefaults { d in
            let sync = PrefsSync()
            d.set("acceptEdits", forKey: ChatModePrefs.defaultKey)
            d.set("Drift", forKey: AgentIdentityPrefs.key)
            d.set("full", forKey: "commandem.chatAutonomy"); d.changes.removeAll()
            PrefsSync.focusWindowSeconds = 71
            let fields: [String: Any] = ["default_mode": "plan", "agent_name": "Configured", "focus_window": "1h"]
            let before = try revision(sync), lastSeen = try echo(sync)
            let receipt = try sync.adoptSavedSettingsJSON(json(fields), previousJSON: json(fields), defaults: d)
            XCTAssertTrue(d.changes.isEmpty)
            XCTAssertEqual(d.string(forKey: ChatModePrefs.defaultKey), "acceptEdits")
            XCTAssertEqual(d.string(forKey: AgentIdentityPrefs.key), "Drift")
            XCTAssertEqual(PrefsSync.focusWindowSeconds, 71)
            XCTAssertEqual(try echo(sync), lastSeen)
            XCTAssertEqual(try revision(sync), before &+ 1)
            XCTAssertEqual(receipt.statusMessage, "Saved.")
        }
    }

    func testMalformedNewTypedEnvelopeFailsBeforeEveryWriteAndRevisionAdvance() throws {
        try withDefaults { d in
            let sync = PrefsSync(), before = try revision(sync)
            let invalid = try json(["default_mode": "plan", "home_widgets": "fleet:true:wide", "chat_allow_override": "true"])
            let focus = PrefsSync.focusWindowSeconds
            XCTAssertThrowsError(try sync.adoptSavedSettingsJSON(invalid, previousJSON: json([:]), defaults: d))
            XCTAssertTrue(d.changes.isEmpty); XCTAssertEqual(try revision(sync), before)
            XCTAssertEqual(PrefsSync.focusWindowSeconds, focus)
        }
    }

    func testMalformedPreviousEnvelopeFailsBeforeEveryWriteAndRevisionAdvance() throws {
        try withDefaults { d in
            let sync = PrefsSync(), before = try revision(sync)
            XCTAssertThrowsError(try sync.adoptSavedSettingsJSON(json(["default_mode": "plan"]), previousJSON: Data("{not JSON}".utf8), defaults: d))
            XCTAssertTrue(d.changes.isEmpty); XCTAssertEqual(try revision(sync), before)
        }
    }

    func testUnsupportedFocusPreparationFailsBeforeOtherwiseValidMirrorWrites() throws {
        try withDefaults { d in
            let sync = PrefsSync(), before = try revision(sync)
            XCTAssertThrowsError(try sync.adoptSavedSettingsJSON(json(["default_mode": "plan", "focus_window": "nonsense"]), previousJSON: json([:]), defaults: d))
            XCTAssertTrue(d.changes.isEmpty); XCTAssertEqual(try revision(sync), before)
        }
    }

    func testAllPositiveGoDurationUnitsAndFractionalFormsAreApplied() throws {
        try withDefaults { d in
            let sync = PrefsSync()
            let pairs: [(String, Double)] = [("1ns", 1e-9), ("1us", 1e-6), ("1µs", 1e-6),
                ("1μs", 1e-6), ("1ms", 0.001), (".5ms", 0.0005), ("+1.5s", 1.5),
                ("1m", 60), ("1h30m", 5400), ("1.123456789s", 1.123456789)]
            for (raw, seconds) in pairs {
                _ = try sync.adoptSavedSettingsJSON(json(["focus_window": raw]), previousJSON: json([:]), defaults: d)
                XCTAssertEqual(PrefsSync.focusWindowSeconds, seconds, accuracy: max(1e-18, seconds * 1e-15), raw)
            }
            XCTAssertTrue(d.changes.isEmpty)
        }
    }

    func testInvalidOrNonpositiveFocusNeverPartiallyAdopts() throws {
        try withDefaults { d in
            let sync = PrefsSync()
            for raw in ["0s", "-1ns", "NaNh", "1e3s", "1", ".s", "+", "9223372036854775808ns"] {
                let before = try revision(sync), focus = PrefsSync.focusWindowSeconds
                XCTAssertThrowsError(try sync.adoptSavedSettingsJSON(json(["default_mode": "plan", "focus_window": raw]), previousJSON: json([:]), defaults: d), raw)
                XCTAssertTrue(d.changes.isEmpty); XCTAssertEqual(try revision(sync), before)
                XCTAssertEqual(PrefsSync.focusWindowSeconds, focus)
            }
        }
    }

    func testEchoBookkeepingPrecedesEveryMirrorWrite() throws {
        try withDefaults { d in
            let sync = PrefsSync()
            d.beforeWrite = { _ in XCTAssertEqual(try? self.echo(sync), "plan") }
            _ = try sync.adoptSavedSettingsJSON(json(["default_mode": "plan", "agent_name": "Synthetic", "chat_allow_override": true]), previousJSON: json([:]), defaults: d)
            XCTAssertEqual(d.changes.count, 3)
        }
    }

    func testRemovalUsesRegistrationFallbackForFinalEchoAndDoesNotTouchUnrelatedKeys() throws {
        try withDefaults { d in
            let sync = PrefsSync()
            let registrationKey = ChatModePrefs.defaultKey
            let priorRegistration = d.volatileDomain(forName: UserDefaults.registrationDomain)[registrationKey]
            defer {
                // Registration is process-shared. Preserve CURRENT unrelated values;
                // this synchronous replacement is conditional, not an atomic per-key CAS.
                var current = d.volatileDomain(forName: UserDefaults.registrationDomain)
                if (current[registrationKey] as? String) == "default" {
                    if let priorRegistration { current[registrationKey] = priorRegistration }
                    else { current.removeValue(forKey: registrationKey) }
                    d.setVolatileDomain(current, forName: UserDefaults.registrationDomain)
                }
            }
            d.register(defaults: [ChatModePrefs.defaultKey: "default"])
            d.set("plan", forKey: ChatModePrefs.defaultKey); d.set("untouched", forKey: "synthetic.unrelated")
            d.changes.removeAll()
            _ = try sync.adoptSavedSettingsJSON(json([:]), previousJSON: json(["default_mode": "plan"]), defaults: d)
            XCTAssertEqual(d.changes, [ChatModePrefs.defaultKey]); XCTAssertEqual(try echo(sync), "default")
            XCTAssertNil(d.persistentDomain(forName: d.ownedSuiteName)?[ChatModePrefs.defaultKey])
            XCTAssertEqual(d.string(forKey: ChatModePrefs.defaultKey), "default")
            XCTAssertEqual(d.string(forKey: "synthetic.unrelated"), "untouched")
        }
    }

    func testPowerOnlyNamesFutureSessionBehaviorWithoutInventingMirror() throws {
        try withDefaults { d in
            let receipt = try PrefsSync().adoptSavedSettingsJSON(json(["power_mode": true]), previousJSON: json([:]), defaults: d)
            XCTAssertTrue(d.changes.isEmpty)
            XCTAssertEqual(receipt.statusMessage, "Saved: power mode enabled for new sessions.")
        }
    }

    func testUnknownJSONFieldsDoNotBecomeDefaultsOrWarnings() throws {
        try withDefaults { d in
            let receipt = try PrefsSync().adoptSavedSettingsJSON(json(["future_flag": true]), previousJSON: json([:]), defaults: d)
            XCTAssertTrue(d.changes.isEmpty); XCTAssertEqual(receipt.statusMessage, "Saved.")
        }
    }

    func testChangedMirrorsRetainExistingValueLevelChatKeySemanticsOnly() throws {
        try withDefaults { d in
            let sync = PrefsSync()
            @MainActor func key(_ mode: String) -> String {
                CommandemChat.controlKey(project: "synthetic", resume: nil, mode: mode, agent: "claude",
                    autonomy: d.string(forKey: "commandem.chatAutonomy") ?? "standard",
                    allowOverride: d.bool(forKey: "commandem.chatAllowOverride"))
            }
            let bypass = key("bypassPermissions"), plan = key("plan"), ordinary = key("default")
            _ = try sync.adoptSavedSettingsJSON(json(["autonomy": "guarded"]), previousJSON: json([:]), defaults: d)
            XCTAssertNotEqual(key("bypassPermissions"), bypass); XCTAssertEqual(key("plan"), plan)
            XCTAssertEqual(key("default"), ordinary)
            _ = try sync.adoptSavedSettingsJSON(json(["autonomy": "guarded", "chat_allow_override": true]), previousJSON: json(["autonomy": "guarded"]), defaults: d)
            XCTAssertNotEqual(key("default"), ordinary); XCTAssertEqual(key("plan"), plan)
            // Value-level equality only: no pane/provider/session is mounted.
        }
    }
    func testPureReloadValidationAcceptsCompleteTypedEnvelopeWithoutAdoptingAnything() throws {
        try withDefaults { d in
            let sync = PrefsSync.shared
            let fields: [String: Any] = ["default_mode": "plan", "focus_window": "1ms",
                "home_widgets": "fleet:true:wide", "agent_name": "Synthetic", "agent": "codex",
                "snooze_duration": "2h", "directive_sync": "off", "autonomy": "full",
                "chat_allow_override": true, "power_mode": true, "future_flag": true]
            let before = try revision(sync), lastSeen = try echo(sync)
            let focus = PrefsSync.focusWindowSeconds, snooze = PrefsSync.snoozeDuration,
                directive = PrefsSync.directiveSyncMode
            try PrefsSync.validateSavedSettingsJSON(json(fields))
            XCTAssertTrue(d.changes.isEmpty)
            XCTAssertEqual(try revision(sync), before); XCTAssertEqual(try echo(sync), lastSeen)
            XCTAssertEqual(PrefsSync.focusWindowSeconds, focus)
            XCTAssertEqual(PrefsSync.snoozeDuration, snooze); XCTAssertEqual(PrefsSync.directiveSyncMode, directive)
            // The injected suite is not passed to the pure method. No standard
            // defaults-write runtime claim follows from this assertion alone;
            // zero-standard-write admission remains source-reviewed here.
        }
    }

    func testPureReloadValidationRejectsEveryKnownWrongFieldTypeWithoutPartialEffects() throws {
        try withDefaults { d in
            let sync = PrefsSync.shared
            let before = try revision(sync), lastSeen = try echo(sync)
            let focus = PrefsSync.focusWindowSeconds
            for key in ["default_mode", "focus_window", "home_widgets", "agent_name", "agent",
                        "snooze_duration", "directive_sync", "autonomy", "chat_allow_override", "power_mode"] {
                XCTAssertThrowsError(try PrefsSync.validateSavedSettingsJSON(json([key: ["not-the-known-field-type"]])), key)
            }
            let malformedObjects: [[String: Any]] = [[:], ["settings": NSNull()], ["settings": []], ["settings": "not-object"]]
            for object in malformedObjects {
                let data = try JSONSerialization.data(withJSONObject: object)
                XCTAssertThrowsError(try PrefsSync.validateSavedSettingsJSON(data))
            }
            XCTAssertThrowsError(try PrefsSync.validateSavedSettingsJSON(Data("{not JSON}".utf8)))
            XCTAssertThrowsError(try PrefsSync.validateSavedSettingsJSON(json(["default_mode": "plan", "focus_window": "invalid"])))
            XCTAssertTrue(d.changes.isEmpty); XCTAssertEqual(try revision(sync), before)
            XCTAssertEqual(try echo(sync), lastSeen); XCTAssertEqual(PrefsSync.focusWindowSeconds, focus)
        }
    }

    func testPureReloadAndAdopterShareFocusDomainRefusalEvenWhenFieldUnchanged() throws {
        try withDefaults { d in
            let sync = PrefsSync(), invalid = try json(["focus_window": "0s"])
            XCTAssertThrowsError(try PrefsSync.validateSavedSettingsJSON(invalid)) {
                guard let failure = $0 as? SavedSettingsAdoptionFailure,
                      case .unsupportedFocusDuration = failure else {
                    return XCTFail("expected closed focus-domain refusal")
                }
            }
            XCTAssertThrowsError(try sync.adoptSavedSettingsJSON(invalid, previousJSON: invalid, defaults: d)) {
                guard let failure = $0 as? SavedSettingsAdoptionFailure,
                      case .unsupportedFocusDuration = failure else {
                    return XCTFail("expected closed focus-domain refusal")
                }
            }
            XCTAssertTrue(d.changes.isEmpty); XCTAssertEqual(try revision(sync), 0)
        }
    }


    /// A saved `autonomy = "standard"` with nothing stored must actually be stored: an unset value
    /// launches as guarded, so treating "standard" as the unset fallback left the chat running a
    /// different posture than the file the owner saved.
    func testSavedStandardAutonomyIsWrittenWhenNothingIsStored() throws {
        try withDefaults { d in
            XCTAssertNil(d.string(forKey: "commandem.chatAutonomy"))
            _ = try PrefsSync().adoptSavedSettingsJSON(json(["autonomy": "standard"]), previousJSON: json([:]), defaults: d)
            XCTAssertEqual(d.string(forKey: "commandem.chatAutonomy"), "standard")
        }
    }

    func testSavedGuardedAutonomyIsWrittenOverTheFullDefault() throws {
        try withDefaults { d in
            _ = try PrefsSync().adoptSavedSettingsJSON(json(["autonomy": "guarded"]), previousJSON: json([:]), defaults: d)
            XCTAssertEqual(ChatAutonomyPrefs.effective(d), "guarded")
        }
    }
}

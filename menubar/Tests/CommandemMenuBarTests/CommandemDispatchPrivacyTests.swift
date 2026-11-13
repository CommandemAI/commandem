import Foundation
import XCTest
@testable import CommandemMenuBar

/// Pure helper and actual ChatTabStore move controls. These do not launch an
/// app, child, provider or native drag. Per-site child receiving controls are
/// separate; namespace assertions never claim native gesture coverage.
@MainActor
final class CommandemDispatchPrivacyTests: XCTestCase {
    private let modeKey = "COMMANDEM_PRIVACY_MODE"
    private let ephemeralKey = "COMMANDEM_CHAT_INCOGNITO"
    private let unrelated = ["DISPATCH_PRIVACY_SYNTHETIC": "keep", "PATH": "/usr/bin:/bin"]

    private func withDefaults(_ body: (UserDefaults) throws -> Void) throws {
        let suite = "commandem-dispatch-privacy-test-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        ChatTabStore.resetForTesting()
        defer {
            ChatTabStore.resetForTesting()
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        try body(defaults)
    }

    func testStandardCleanEnvironmentIsUnchangedHealthyOpposite() {
        XCTAssertEqual(CommandemDispatchPrivacy.environment(privacyMode: .standard, inherited: unrelated), unrelated)
    }

    func testStandardRemovesBothPoisonedPrivacyKeysAndPreservesUnrelatedEnvironment() {
        let inherited = unrelated.merging([modeKey: "strict", ephemeralKey: "1"]) { _, new in new }
        let result = CommandemDispatchPrivacy.environment(privacyMode: .standard, inherited: inherited)
        XCTAssertEqual(result, unrelated, "SEMANTIC_RED: a global Standard action must remove inherited privacy metadata")
        XCTAssertEqual(inherited[modeKey], "strict", "Building child environment must not mutate its input")
        XCTAssertEqual(inherited[ephemeralKey], "1")
    }

    func testIncognitoReplacesPoisonedPrivacyValuesWithoutChangingOtherEnvironment() {
        let inherited = unrelated.merging([modeKey: "strict", ephemeralKey: "0"]) { _, new in new }
        let expected = unrelated.merging([modeKey: "incognito", ephemeralKey: "1"]) { _, new in new }
        XCTAssertEqual(CommandemDispatchPrivacy.environment(privacyMode: .incognito, inherited: inherited), expected,
                       "SEMANTIC_RED: dispatch must export the captured Incognito mode and ephemeral flag")
    }

    func testStrictReplacesPoisonedPrivacyValuesWithoutDowngradingToIncognito() {
        let inherited = unrelated.merging([modeKey: "incognito", ephemeralKey: "0"]) { _, new in new }
        let expected = unrelated.merging([modeKey: "strict", ephemeralKey: "1"]) { _, new in new }
        XCTAssertEqual(CommandemDispatchPrivacy.environment(privacyMode: .strict, inherited: inherited), expected,
                       "SEMANTIC_RED: Strict keeps its exact mode while sharing ephemeral retention")
    }

    func testOriginFreeStandardDoesNotReadPrivateGlobalOrProjectPreferences() throws {
        try withDefaults { defaults in
            let project = "synthetic-global-action"
            defaults.set("strict", forKey: PrivacyModePrefs.globalKey)
            defaults.set("incognito", forKey: PrivacyModePrefs.projectKey(project))
            // This action has NO originating chat. Its explicit Standard mode
            // must remain Standard even while every preference is private.
            XCTAssertEqual(CommandemDispatchPrivacy.environment(privacyMode: .standard, inherited: unrelated), unrelated)
        }
    }

    func testCaptureUsesExactRegistryKeyWithExistingPreferencePrecedence() throws {
        try withDefaults { defaults in
            let project = "synthetic-origin-" + UUID().uuidString
            let first = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
            let second = ChatRegistry.chatTabKey(paneKey: project, tab: 2)
            defaults.set("strict", forKey: PrivacyModePrefs.globalKey)
            defaults.set("incognito", forKey: PrivacyModePrefs.projectKey(project))
            defaults.set("strict", forKey: PrivacyModePrefs.paneKey(first))
            defaults.set("standard", forKey: PrivacyModePrefs.paneKey(second))
            XCTAssertEqual(CommandemDispatchPrivacy.capture(project: project, registryPreferenceKey: first), .strict,
                           "SEMANTIC_RED: preserve the originating tab override")
            XCTAssertEqual(CommandemDispatchPrivacy.capture(project: project, registryPreferenceKey: second), .standard,
                           "A different Standard tab must not inherit its private neighbor")
            XCTAssertEqual(CommandemDispatchPrivacy.capture(project: project, registryPreferenceKey: "synthetic-unset-tab"), .incognito,
                           "Use the existing effective preference fallback; do not invent another policy")
        }
    }

    private func movedTabSnapshot(mode: PrivacyMode, destinationSecondary: Bool) throws {
        try withDefaults { defaults in
            let project = "synthetic-moved-origin-" + UUID().uuidString
            let source = ChatRegistry.storageKey(for: project, secondary: !destinationSecondary)
            let destination = ChatRegistry.storageKey(for: project, secondary: destinationSecondary)
            let sourceID = ChatTabStore.addTab(to: source).selected
            _ = ChatTabStore.addTab(to: destination) // Occupy the same local ID.
            let originalNamespace = ChatTabStore.resolvedNamespace(forLocalID: sourceID, inPane: source)
            defaults.set("standard", forKey: PrivacyModePrefs.globalKey)
            defaults.set("standard", forKey: PrivacyModePrefs.projectKey(project))
            defaults.set("standard", forKey: PrivacyModePrefs.paneKey(source))
            defaults.set("standard", forKey: PrivacyModePrefs.paneKey(destination))
            defaults.set(mode.rawValue, forKey: PrivacyModePrefs.paneKey(originalNamespace))

            XCTAssertTrue(ChatTabStore.move(sourceID, from: source, to: destination, before: nil),
                          "Control must deliver the actual store move")
            let arrived = ChatTabStore.state(for: destination)
            let movedID = try XCTUnwrap(arrived.ids.first {
                ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: destination) == originalNamespace
            })
            XCTAssertNotEqual(movedID, sourceID, "Occupied destination ID makes formulaic reconstruction wrong")
            XCTAssertEqual(arrived.selected, movedID)
            let resolved = ChatTabStore.resolvedNamespace(forLocalID: movedID, inPane: destination)
            let wrongLocalNamespace = ChatRegistry.chatTabKey(paneKey: destination, tab: movedID)
            XCTAssertEqual(resolved, originalNamespace)
            XCTAssertNotEqual(resolved, wrongLocalNamespace)
            defaults.set("standard", forKey: PrivacyModePrefs.paneKey(wrongLocalNamespace))
            XCTAssertEqual(PrivacyModePrefs.effective(project: project, paneKey: resolved), mode,
                           "Healthy input witness: moved tab still owns its private preference")

            let captured = CommandemDispatchPrivacy.capture(project: project, registryPreferenceKey: resolved)
            XCTAssertEqual(captured, mode, "SEMANTIC_RED: capture the moved tab's home namespace, not its destination local ID")
            // Simulate a review sheet/fanout delay: both the exact origin's
            // preference and the visible selection change AFTER capture.
            defaults.set("standard", forKey: PrivacyModePrefs.paneKey(originalNamespace))
            _ = ChatTabStore.select(0, in: destination)
            XCTAssertEqual(ChatTabStore.state(for: destination).selected, 0)
            XCTAssertEqual(PrivacyModePrefs.effective(project: project, paneKey: resolved), .standard)
            let child = CommandemDispatchPrivacy.environment(privacyMode: captured, inherited: unrelated)
            XCTAssertEqual(child[modeKey], mode.rawValue,
                           "A pending action must use its captured origin after selection/preferences change")
            XCTAssertEqual(child[ephemeralKey], "1")
            XCTAssertEqual(child["DISPATCH_PRIVACY_SYNTHETIC"], "keep")

            // A later global action on this very project has no chat origin.
            let global = CommandemDispatchPrivacy.environment(privacyMode: .standard, inherited: child)
            XCTAssertEqual(global, unrelated, "Global actions clear private metadata instead of inheriting it")
        }
    }

    func testMovedPrimaryToSecondaryIncognitoKeepsCapturedOriginAfterLaterChanges() throws {
        try movedTabSnapshot(mode: .incognito, destinationSecondary: true)
    }
    func testMovedSecondaryToPrimaryIncognitoKeepsCapturedOriginAfterLaterChanges() throws {
        try movedTabSnapshot(mode: .incognito, destinationSecondary: false)
    }
    func testMovedPrimaryToSecondaryStrictKeepsCapturedOriginAfterLaterChanges() throws {
        try movedTabSnapshot(mode: .strict, destinationSecondary: true)
    }
    func testMovedSecondaryToPrimaryStrictKeepsCapturedOriginAfterLaterChanges() throws {
        try movedTabSnapshot(mode: .strict, destinationSecondary: false)
    }
}

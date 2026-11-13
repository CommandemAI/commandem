import XCTest
import GestureContract
@testable import CommandemMenuBar

@MainActor
final class DesktopGestureProfileTests:XCTestCase {
    func testOptInAndCommandRegistryIdentityAreExplicit() {
        let profile=DesktopGestureProfile()
        XCTAssertFalse(profile.enabled)
        for action in DesktopGestureAction.allCases {
            XCTAssertEqual(KBCommandAction.all.filter { $0.id == action.rawValue }.count,1)
            guard case .candidate(let ref)=profile.resolution(action.defaultDirections,available:{ _ in true }) else {
                return XCTFail("registered action did not resolve")
            }
            XCTAssertEqual(ref.family,.keyboardCommand)
            XCTAssertEqual(ref.id,action.rawValue)
        }
    }
    func testConflictRefusalExplicitSwapAndInvalidStrokeDoNotSilentlyRetarget() {
        let profile=DesktopGestureProfile()
        XCTAssertFalse(profile.assign([.left],to:.nextTab))
        XCTAssertEqual(profile.revision,0)
        XCTAssertTrue(profile.assign([.left],to:.nextTab,swap:true))
        XCTAssertEqual(profile.bindings.first(where:{ $0.action == .previousTab })?.stroke.directions,[.right])
        XCTAssertFalse(profile.assign([.right,.right],to:.nextTab))
        XCTAssertFalse(profile.assign([.up,.left,.down,.right,.up],to:.nextTab))
        XCTAssertEqual(profile.revision,1)
    }
    func testActiveProfilePersistenceAndDisabledActionResolution() {
        let suite="gesture-profile-fixture-"+UUID().uuidString
        let defaults=ScratchDefaults(suiteName:suite)!
        defer { defaults.removePersistentDomain(forName:suite) }
        let profile=DesktopGestureProfile(defaults:defaults)
        XCTAssertTrue(profile.assign([.right,.down],to:.closeTab))
        profile.setActionEnabled(.closeTab,false);profile.setEnabled(false)
        let reloaded=DesktopGestureProfile(defaults:defaults)
        XCTAssertFalse(reloaded.enabled)
        XCTAssertEqual(reloaded.resolution([.right,.down],available:{ _ in true }),.unavailable(.disabledBinding))
        XCTAssertEqual(reloaded.resolution([.up,.right],available:{ _ in true }),.unbound)
        reloaded.reset();XCTAssertEqual(reloaded.bindings.count,6)
    }
    func testMalformedPersistedProfileCannotInstallDuplicateOrArbitraryActions() {
        let suite="gesture-profile-fixture-"+UUID().uuidString
        let defaults=ScratchDefaults(suiteName:suite)!
        defer { defaults.removePersistentDomain(forName:suite) }
        defaults.set(Data("{\"enabled\":true,\"bindings\":[{\"action\":\"sendPrompt\",\"stroke\":[\"right\"],\"enabled\":true}]}".utf8),forKey:"commandem.desktopGestures.v1")
        let profile=DesktopGestureProfile(defaults:defaults)
        XCTAssertEqual(profile.bindings.map(\.action),DesktopGestureAction.allCases)
    }
    func testShortcutHintReportsNoShortcutForAllSixActionsByDefault() {
        // None of the six navigation commands ship a defaultBinding
        // (KBCommandAction.navigation in KeyBindings.swift) -- this is the
        // Input settings "shortcut hint" telling the user a gesture does
        // not currently duplicate an existing key chord.
        // ISOLATION: KBCommandPrefs has no injectable `defaults` parameter
        // -- routed through TestPrefsOverride into an isolated suite
        // instead of racing other `swift test` processes on the real,
        // shared UserDefaults.standard domain.
        let suiteName = "commandem-desktop-gesture-shortcut-hint-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        for action in DesktopGestureAction.allCases {
            let key = KBCommandPrefs.storeKey(try! XCTUnwrap(KBCommandAction.all.first { $0.id == action.rawValue }))
            defaults.removeObject(forKey: key)
            XCTAssertEqual(action.shortcutHint, KBShortcutHint.unassigned, "\(action.rawValue) unexpectedly has a default shortcut")
        }
    }
    func testShortcutHintReflectsAnAssignedCommandBinding() {
        // ISOLATION: see testShortcutHintReportsNoShortcutForAllSixActionsByDefault.
        let suiteName = "commandem-desktop-gesture-shortcut-hint-assigned-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        let command = try! XCTUnwrap(KBCommandAction.all.first { $0.id == DesktopGestureAction.nextTab.rawValue })
        let binding = KeyBinding(key: "]", cmd: true, shift: true)
        KBCommandPrefs.set(binding, for: command)
        XCTAssertEqual(DesktopGestureAction.nextTab.shortcutHint, binding.display)
    }
}

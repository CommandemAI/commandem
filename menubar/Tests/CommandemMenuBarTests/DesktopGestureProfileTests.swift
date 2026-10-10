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
        let defaults=UserDefaults(suiteName:suite)!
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
        let defaults=UserDefaults(suiteName:suite)!
        defer { defaults.removePersistentDomain(forName:suite) }
        defaults.set(Data("{\"enabled\":true,\"bindings\":[{\"action\":\"sendPrompt\",\"stroke\":[\"right\"],\"enabled\":true}]}".utf8),forKey:"commandem.desktopGestures.v1")
        let profile=DesktopGestureProfile(defaults:defaults)
        XCTAssertEqual(profile.bindings.map(\.action),DesktopGestureAction.allCases)
    }
}

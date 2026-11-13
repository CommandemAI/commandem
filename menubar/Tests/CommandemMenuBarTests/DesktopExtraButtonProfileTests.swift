import XCTest
import GestureContract
@testable import CommandemMenuBar

@MainActor
final class DesktopExtraButtonProfileTests: XCTestCase {
    func testOptInDefaultsAndButtonNumberMapping() {
        let profile = DesktopExtraButtonProfile()
        XCTAssertFalse(profile.enabled, "extra mouse buttons must start off by default")
        XCTAssertEqual(profile.bindings.count, 2)
        XCTAssertEqual(profile.bindings.map(\.button).sorted { $0.rawValue < $1.rawValue }, [.back, .forward])
        XCTAssertTrue(profile.bindings.allSatisfy(\.enabled))
        XCTAssertEqual(profile.bindings.first { $0.button == .back }?.action, .previousTab)
        XCTAssertEqual(profile.bindings.first { $0.button == .forward }?.action, .nextTab)

        XCTAssertEqual(DesktopExtraButtonProfile.backButtonNumber, 3)
        XCTAssertEqual(DesktopExtraButtonProfile.forwardButtonNumber, 4)
        XCTAssertEqual(DesktopExtraButtonProfile.button(forButtonNumber: 3), .back)
        XCTAssertEqual(DesktopExtraButtonProfile.button(forButtonNumber: 4), .forward)
        for unmapped in [0, 1, 2, 5, 6, 99] {
            XCTAssertNil(DesktopExtraButtonProfile.button(forButtonNumber: unmapped),
                        "buttonNumber \(unmapped) must not be claimed (middle is intentionally excluded, and a 3rd side button has no verified mapping)")
        }
    }

    func testMiddleIsNeverInTheTableEvenThoughItIsAValidGestureButton() {
        // GestureContract.GestureButton has three cases (middle, back,
        // forward); this profile only ever binds two of them. Mission 744's
        // C3 already decided a bare middle click is a no-op -- this asserts
        // that decision is not silently re-opened here.
        let profile = DesktopExtraButtonProfile()
        profile.setEnabled(true)
        XCTAssertEqual(profile.resolution(.middle, available: { _ in true }), .unbound)
    }

    func testResolutionHonorsEnabledAvailabilityAndUnknownAction() {
        let profile = DesktopExtraButtonProfile()
        guard case .candidate(let ref) = profile.resolution(.back, available: { _ in true }) else {
            return XCTFail("default back binding did not resolve")
        }
        XCTAssertEqual(ref.family, .keyboardCommand)
        XCTAssertEqual(ref.id, DesktopGestureAction.previousTab.rawValue)

        XCTAssertEqual(profile.resolution(.back, available: { _ in false }), .unavailable(.actionUnavailable))

        profile.setButtonEnabled(.back, false)
        XCTAssertEqual(profile.resolution(.back, available: { _ in true }), .unavailable(.disabledBinding))
    }

    func testAssignChangesOnlyTheNamedButtonAndTwoButtonsMayShareOneAction() {
        let profile = DesktopExtraButtonProfile()
        XCTAssertTrue(profile.assign(.closeTab, to: .back))
        XCTAssertEqual(profile.bindings.first { $0.button == .back }?.action, .closeTab)
        XCTAssertEqual(profile.bindings.first { $0.button == .forward }?.action, .nextTab, "assigning back must not disturb forward")
        // Unlike stroke-to-action, two different buttons pointing at the
        // SAME action is not a conflict (no shared draw surface to collide
        // on) -- the resolver keys on input (button), never on action.
        XCTAssertTrue(profile.assign(.closeTab, to: .forward))
        guard case .candidate(let back) = profile.resolution(.back, available: { _ in true }),
              case .candidate(let forward) = profile.resolution(.forward, available: { _ in true }) else {
            return XCTFail("both bindings should resolve")
        }
        XCTAssertEqual(back.id, forward.id)
    }

    func testAssignRefusesAnUnknownButton() {
        let profile = DesktopExtraButtonProfile()
        XCTAssertFalse(profile.assign(.closeTab, to: .middle))
    }

    func testResetRestoresStandardBindings() {
        let profile = DesktopExtraButtonProfile()
        _ = profile.assign(.undoCloseTab, to: .back)
        profile.setEnabled(true); profile.setButtonEnabled(.forward, false)
        profile.reset()
        XCTAssertEqual(profile.bindings.first { $0.button == .back }?.action, .previousTab)
        XCTAssertEqual(profile.bindings.first { $0.button == .forward }?.action, .nextTab)
        XCTAssertTrue(profile.bindings.allSatisfy(\.enabled))
        XCTAssertFalse(profile.notice.isEmpty)
    }

    func testPersistenceRoundTripsEnabledAndBindings() {
        let suite = "extra-button-profile-fixture-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let profile = DesktopExtraButtonProfile(defaults: defaults)
        profile.setEnabled(true)
        _ = profile.assign(.closeTab, to: .back)
        profile.setButtonEnabled(.forward, false)

        let reloaded = DesktopExtraButtonProfile(defaults: defaults)
        XCTAssertTrue(reloaded.enabled)
        XCTAssertEqual(reloaded.bindings.first { $0.button == .back }?.action, .closeTab)
        XCTAssertFalse(reloaded.bindings.first { $0.button == .forward }?.enabled ?? true)
    }

    func testMalformedOrForeignPersistedDataFallsBackToStandardRatherThanInstallingIt() {
        let suite = "extra-button-profile-fixture-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        // Wrong button set (two `back` entries, no `forward`): must not load.
        defaults.set(Data(#"{"enabled":true,"bindings":[{"button":"back","action":"closeCurrentTab","enabled":true},{"button":"back","action":"nextChatTab","enabled":true}]}"#.utf8),
                    forKey: "commandem.desktopExtraButtons.v1")
        let profile = DesktopExtraButtonProfile(defaults: defaults)
        XCTAssertFalse(profile.enabled)
        XCTAssertEqual(profile.bindings.first { $0.button == .back }?.action, .previousTab)
        XCTAssertEqual(profile.bindings.first { $0.button == .forward }?.action, .nextTab)
    }

    func testOversizedPersistedBlobIsIgnored() {
        let suite = "extra-button-profile-fixture-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set(Data(repeating: 0x41, count: 5000), forKey: "commandem.desktopExtraButtons.v1")
        let profile = DesktopExtraButtonProfile(defaults: defaults)
        XCTAssertFalse(profile.enabled)
        XCTAssertEqual(profile.bindings.count, 2)
    }
}

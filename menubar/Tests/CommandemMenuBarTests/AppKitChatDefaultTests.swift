import XCTest
@testable import CommandemMenuBar

/// The AppKit document transcript is the default chat renderer (owner
/// decision 2026-11-27). Unset takes the default; an explicit stored choice
/// (including false) and the env override both win. Scratch defaults only.
final class AppKitChatDefaultTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!

    override func setUp() {
        suite = "appkit-default-" + UUID().uuidString
        defaults = ScratchDefaults(suiteName: suite)!
    }

    override func tearDown() {
        defaults?.removePersistentDomain(forName: suite)
    }

    func testUnsetPreferenceGivesAppKit() {
        XCTAssertNil(AppKitTranscriptView.storedPreference(defaults))
        XCTAssertTrue(AppKitTranscriptView.resolveEnabled(env: nil, defaults: defaults))
    }

    func testExplicitFalseStaysSwiftUI() {
        defaults.set(false, forKey: AppKitTranscriptView.defaultsKey)
        XCTAssertEqual(AppKitTranscriptView.storedPreference(defaults), false)
        XCTAssertFalse(AppKitTranscriptView.resolveEnabled(env: nil, defaults: defaults))
    }

    func testExplicitTrueGivesAppKit() {
        defaults.set(true, forKey: AppKitTranscriptView.defaultsKey)
        XCTAssertTrue(AppKitTranscriptView.resolveEnabled(env: nil, defaults: defaults))
    }

    func testEnvOverrideWinsBothWays() {
        XCTAssertFalse(AppKitTranscriptView.resolveEnabled(env: "0", defaults: defaults), "env 0 beats unset default")
        defaults.set(false, forKey: AppKitTranscriptView.defaultsKey)
        XCTAssertTrue(AppKitTranscriptView.resolveEnabled(env: "1", defaults: defaults), "env 1 beats stored false")
        defaults.set(true, forKey: AppKitTranscriptView.defaultsKey)
        XCTAssertFalse(AppKitTranscriptView.resolveEnabled(env: "0", defaults: defaults), "env 0 beats stored true")
    }
}

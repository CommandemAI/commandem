import XCTest
@testable import CommandemMenuBar

/// The show-thinking preference.
///
/// Ported from the perf branch by hand rather than cherry-picked: that commit
/// also carried a timestamp toggle this tree already had, so taking it whole
/// meant resolving five conflicts for half its value.
///
/// Default ON is the load-bearing part. The thinking block is what separates a
/// working turn from a dead-looking window, so a user who has never touched
/// this preference must still see it.
///
/// ISOLATION (2026-10-12): this pref is read/written via plain
/// `UserDefaults.standard`, never per-project, so there is no project-name
/// substring to key a test-unique key off like `WindowPrefsTests` does for
/// the per-project prefs. `UserDefaults.standard` inside ANY `swift test`
/// process resolves to the SAME on-disk domain regardless of which package
/// or workbench is running it -- confirmed empirically: `Bundle.main
/// .bundleIdentifier` is the fixed `com.apple.dt.xctest.tool`, backed by
/// `~/Library/Preferences/com.apple.dt.xctest.tool.plist`. That file already
/// held stray keys (`commandem.chatLastRead.*`, `commandem.chatLiveSession.`)
/// from unrelated past test sessions, proving the domain really is shared
/// machine-wide. A deliberate reproduction (a tight CFPreferences writer
/// toggling this exact key while this suite ran) flipped 23 of 28 runs from
/// pass to fail with the SAME assertions this file makes -- not a guess.
/// Two agents' pre-commit hooks running the suite at the same time race on
/// this one file. Fixed at the root the way every OTHER UserDefaults-backed
/// test in this target already does it (ActivityIndicatorSpacingTests,
/// ChatStylePresetTests, ContextualSettingsTests, ...): a unique
/// `UserDefaults(suiteName:)` per test, cleaned up via
/// `removePersistentDomain` in tearDown, read through the injectable
/// `ChatAppearancePrefs.showThinking(in:)` added alongside this fix.
final class ShowThinkingTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-show-thinking-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
    }
    override func tearDown() {
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    func testDefaultsToOnWhenNeverSet() {
        XCTAssertTrue(ChatAppearancePrefs.showThinking(in: defaults),
                      "an unset preference must show thinking -- silence during a turn reads "
                      + "as a hung app")
    }

    func testRespectsAnExplicitOptOut() {
        defaults.set(false, forKey: ChatAppearancePrefs.showThinkingKey)
        XCTAssertFalse(ChatAppearancePrefs.showThinking(in: defaults))
    }

    func testRespectsAnExplicitOptIn() {
        defaults.set(true, forKey: ChatAppearancePrefs.showThinkingKey)
        XCTAssertTrue(ChatAppearancePrefs.showThinking(in: defaults))
    }

    /// The three chat-appearance toggles are INDEPENDENT: turning thinking off
    /// must not disturb sender or timestamp, which have their own keys.
    func testTheToggleIsIndependentOfTheOthers() {
        defaults.set(false, forKey: ChatAppearancePrefs.showThinkingKey)
        XCTAssertNotEqual(ChatAppearancePrefs.showThinkingKey, ChatAppearancePrefs.senderKey)
        XCTAssertNotEqual(ChatAppearancePrefs.showThinkingKey, ChatAppearancePrefs.stampKey)
    }
}

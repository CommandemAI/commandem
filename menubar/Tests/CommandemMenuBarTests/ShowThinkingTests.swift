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
final class ShowThinkingTests: XCTestCase {

    override func setUp() {
        super.setUp()
        UserDefaults.standard.removeObject(forKey: ChatAppearancePrefs.showThinkingKey)
    }
    override func tearDown() {
        UserDefaults.standard.removeObject(forKey: ChatAppearancePrefs.showThinkingKey)
        super.tearDown()
    }

    func testDefaultsToOnWhenNeverSet() {
        XCTAssertTrue(ChatAppearancePrefs.showThinking,
                      "an unset preference must show thinking -- silence during a turn reads "
                      + "as a hung app")
    }

    func testRespectsAnExplicitOptOut() {
        UserDefaults.standard.set(false, forKey: ChatAppearancePrefs.showThinkingKey)
        XCTAssertFalse(ChatAppearancePrefs.showThinking)
    }

    func testRespectsAnExplicitOptIn() {
        UserDefaults.standard.set(true, forKey: ChatAppearancePrefs.showThinkingKey)
        XCTAssertTrue(ChatAppearancePrefs.showThinking)
    }

    /// The three chat-appearance toggles are INDEPENDENT: turning thinking off
    /// must not disturb sender or timestamp, which have their own keys.
    func testTheToggleIsIndependentOfTheOthers() {
        UserDefaults.standard.set(false, forKey: ChatAppearancePrefs.showThinkingKey)
        XCTAssertNotEqual(ChatAppearancePrefs.showThinkingKey, ChatAppearancePrefs.senderKey)
        XCTAssertNotEqual(ChatAppearancePrefs.showThinkingKey, ChatAppearancePrefs.stampKey)
    }
}

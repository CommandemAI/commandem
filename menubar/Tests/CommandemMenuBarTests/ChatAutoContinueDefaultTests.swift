import XCTest
@testable import CommandemMenuBar

// Phase: "auto-continue on by default in all chat sessions". The tri-state:
// an explicit per-project on/off wins; an untouched project follows the global
// default. Verifies shouldArmOnOpen so a default-on can't override an explicit
// disarm (the footgun).
final class ChatAutoContinueDefaultTests: XCTestCase {
    private let p = "__test_ac_default_proj__"
    override func tearDown() {
        UserDefaults.standard.removeObject(forKey: "commandem.chatAutoContinue.\(p)")
        UserDefaults.standard.removeObject(forKey: ChatAutoContinuePrefs.defaultOnKey)
        super.tearDown()
    }

    func testUntouchedProjectFollowsDefault() {
        UserDefaults.standard.removeObject(forKey: "commandem.chatAutoContinue.\(p)")
        ChatAutoContinuePrefs.setDefaultOn(true)
        XCTAssertTrue(ChatAutoContinuePrefs.shouldArmOnOpen(for: p), "untouched project should follow default-on")
        ChatAutoContinuePrefs.setDefaultOn(false)
        XCTAssertFalse(ChatAutoContinuePrefs.shouldArmOnOpen(for: p), "untouched project should follow default-off")
    }

    func testExplicitDisarmBeatsDefaultOn() {
        ChatAutoContinuePrefs.setDefaultOn(true)
        ChatAutoContinuePrefs.setArmed(false, for: p)   // explicit off
        XCTAssertTrue(ChatAutoContinuePrefs.hasExplicitSetting(for: p))
        XCTAssertFalse(ChatAutoContinuePrefs.shouldArmOnOpen(for: p),
                       "an explicit per-project disarm must beat the global default-on")
    }

    func testExplicitArmBeatsDefaultOff() {
        ChatAutoContinuePrefs.setDefaultOn(false)
        ChatAutoContinuePrefs.setArmed(true, for: p)
        XCTAssertTrue(ChatAutoContinuePrefs.shouldArmOnOpen(for: p))
    }

    func testDefaultsToOn() {
        // Never-set default reads as ON (the owner's requested posture).
        UserDefaults.standard.removeObject(forKey: ChatAutoContinuePrefs.defaultOnKey)
        XCTAssertTrue(ChatAutoContinuePrefs.defaultOn)
    }
}

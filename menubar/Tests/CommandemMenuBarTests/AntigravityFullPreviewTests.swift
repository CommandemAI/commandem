import XCTest
@testable import CommandemMenuBar

final class AntigravityFullPreviewTests: XCTestCase {
    func testFullIsLabeledPreview() {
        let preview = ChatModeDisplayLabel.antigravityFullAutoPreview.rawValue
        XCTAssertEqual(preview, "Custom auto (Preview)")
        XCTAssertEqual(ChatModePrefs.providerLabel("bypassPermissions", agent: "antigravity"), preview)
        XCTAssertEqual(ChatModePrefs.badgeLabel("bypassPermissions", agent: "antigravity"), preview)
    }
    func testDescriptionSaysWhatHolds() {
        let text = ChatModePrefs.providerDescription("bypassPermissions", agent: "antigravity")
        XCTAssertTrue(text.contains("Preview"))
        XCTAssertTrue(text.contains("OS sandbox"))
        XCTAssertFalse(text.contains("sandbox disabled"))
    }
    func testOtherAgentsDoNotGetPreviewLabel() {
        XCTAssertNotEqual(ChatModePrefs.providerLabel("bypassPermissions", agent: "codex"), ChatModeDisplayLabel.antigravityFullAutoPreview.rawValue)
        XCTAssertNotEqual(ChatModePrefs.badgeLabel("bypassPermissions", agent: "codex"), ChatModeDisplayLabel.antigravityFullAutoPreview.rawValue)
        XCTAssertEqual(ChatModePrefs.providerLabel("acceptEdits", agent: "antigravity"), "Accept edits")
    }
}

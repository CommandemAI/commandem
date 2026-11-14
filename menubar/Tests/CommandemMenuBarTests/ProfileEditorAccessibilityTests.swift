import XCTest
@testable import CommandemMenuBar

/// The profile editor's swatches and emoji choices are named controls.
final class ProfileEditorAccessibilityTests: XCTestCase {
    func testEverySwatchHasADistinctSpokenName() {
        let names = UserProfilePrefs.colors.map(UserProfilePrefs.colorName)
        XCTAssertEqual(Set(names).count, UserProfilePrefs.colors.count)
        for (hex, name) in zip(UserProfilePrefs.colors, names) {
            XCTAssertFalse(name.isEmpty)
            XCTAssertFalse(name.hasPrefix("#"), "\(hex) is announced as a hex code")
        }
    }

    func testEveryQuickEmojiHasADistinctSpokenName() {
        let names = UserProfilePrefs.quickEmoji.map(\.name)
        XCTAssertEqual(UserProfilePrefs.quickEmoji.count, 12)
        XCTAssertEqual(Set(names).count, names.count)
        XCTAssertEqual(Set(UserProfilePrefs.quickEmoji.map(\.emoji)).count, names.count)
        XCTAssertFalse(names.contains(""))
    }

    func testSwatchesAreButtonsNotTapGestures() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/UserProfile.swift"), encoding: .utf8)
        XCTAssertFalse(source.contains(".onTapGesture"), "a tap gesture is not focusable and has no VoiceOver label")
        XCTAssertTrue(source.contains("avatar color\")"))
        XCTAssertTrue(source.contains("avatar\")"))
        XCTAssertTrue(source.contains(".accessibilityLabel(\"Clear emoji\")"))
    }
}

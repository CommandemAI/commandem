import XCTest
@testable import CommandemMenuBar

/// The Admiral tooltips must show the global shortcut the owner has chosen now,
/// not the one baked in at build time.
final class AdmiralHotkeyHelpTests: XCTestCase {
    func testToolbarHelpFollowsTheChosenGlobalShortcut() {
        let space = AdmiralHotkeyHelp.toolbar(global: .optionSpace)
        let letter = AdmiralHotkeyHelp.toolbar(global: .optionA)
        XCTAssertTrue(space.contains("⌥Space"))
        XCTAssertTrue(letter.contains("⌥A"))
        XCTAssertFalse(letter.contains("⌥Space"), "a remapped shortcut must not keep the old label")
        XCTAssertNotEqual(space, letter)
    }

    func testHelpDropsTheGlobalHintWhenTheShortcutIsOff() {
        let off = AdmiralHotkeyHelp.toolbar(global: nil)
        XCTAssertFalse(off.contains("⌥"))
        XCTAssertFalse(off.contains("⌘Esc"))
        XCTAssertTrue(off.contains("Cmd-Shift-."), "the in-window toggle stays listed")
    }

    func testCloseHelpNamesOnlyTheInWindowToggle() {
        XCTAssertEqual(AdmiralHotkeyHelp.close, "Hide Admiral (Cmd-Shift-.)")
    }

    @MainActor func testReloadTabBumpsTheReloadNonce() {
        let state = ProjectViewState(project: "reload-test", prefKey: "reload-test.admiral")
        let before = state.chatReloadNonce
        AdmiralReload.request(state)
        XCTAssertEqual(state.chatReloadNonce, before &+ 1)
        XCTAssertTrue(AdmiralHotkeyHelp.reload.hasPrefix("Reload Tab"))
    }
}

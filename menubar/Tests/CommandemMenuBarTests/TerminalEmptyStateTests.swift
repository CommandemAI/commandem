import XCTest
@testable import CommandemMenuBar

/// UI audit 2026-12-02 (Mission m-10ee9e67): the empty Terminal pane disabled
/// "Start terminal" with no reason when the commandem command was not found.
final class TerminalEmptyStateTests: XCTestCase {
    func testTerminalSaysWhyStartIsDisabledWhenTheCommandIsMissing() {
        let hint = TerminalEmptyState.hint(commandemPath: nil)
        XCTAssertNotNil(hint)
        XCTAssertTrue(hint?.contains("commandem command") ?? false)
        XCTAssertFalse(hint?.contains("\u{2014}") ?? false, "no em-dash in a visible string")
    }

    func testTerminalHasNoHintWhenStartIsAvailable() {
        XCTAssertNil(TerminalEmptyState.hint(commandemPath: "/usr/local/bin/commandem"))
    }
}

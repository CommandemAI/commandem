import XCTest
@testable import CommandemMenuBar

/// The first-run card takes the window's initial focus on its own primary
/// action (with Full Keyboard Access on, AppKit otherwise picks the Bridge's
/// close button), falling back to Add a project while Continue is disabled.
final class FirstRunInitialFocusTests: XCTestCase {
    func testContinueWhenItCanAct() {
        XCTAssertEqual(FirstRunAgentSetupCard.initialFocus(primaryEnabled: true), .primary)
    }

    func testAddAProjectWhileContinueIsDisabled() {
        XCTAssertEqual(FirstRunAgentSetupCard.initialFocus(primaryEnabled: false), .addProject)
    }

    func testOnlyALiveFreshCardTakesFocus() {
        XCTAssertTrue(FirstRunAgentSetupCard.takesInitialFocus(phase: .fresh, preview: false))
        XCTAssertFalse(FirstRunAgentSetupCard.takesInitialFocus(phase: .fresh, preview: true))
        XCTAssertFalse(FirstRunAgentSetupCard.takesInitialFocus(phase: .checking, preview: false))
    }
}

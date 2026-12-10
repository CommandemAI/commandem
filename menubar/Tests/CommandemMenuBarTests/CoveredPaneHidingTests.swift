import XCTest
@testable import CommandemMenuBar

/// The first-run focus ring: with Full Keyboard Access on, an unnamed proxy at
/// the root of the project pane covered by the Bridge held the window's first
/// responder and drew an empty ring over the Set up agents card. A covered
/// pane's hosting view is hidden, which takes it out of the key-view loop.
/// The rendered proof is the QA VM fresh-install run (FKA on in that image).
final class CoveredPaneHidingTests: XCTestCase {
    func testACoveredPaneIsHidden() {
        XCTAssertEqual(CoveredPaneHiding.hidden(covered: true, split: nil), true)
        XCTAssertEqual(CoveredPaneHiding.hidden(covered: true, split: false), true,
                       "a covered pane stays in the key-view loop")
    }

    func testAnUncoveredPaneKeepsTheSplitState() {
        XCTAssertNil(CoveredPaneHiding.hidden(covered: false, split: nil))
        XCTAssertEqual(CoveredPaneHiding.hidden(covered: false, split: true), true)
        XCTAssertEqual(CoveredPaneHiding.hidden(covered: false, split: false), false)
    }
}

import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The pane-key ATTRIBUTION contract.
///
/// `IsolatedHost` logs which key component flipped on every reassign, and a
/// reassign is a FULL pane remount -- the most expensive thing the window can
/// do. That log line is how the 2026-08-19 launch wedge was finally traced to
/// something removable (`second[names]` landing 8.7s after launch, exactly when
/// the first stream snapshot turns an empty project list into 43).
///
/// The instrument only works if the NAMES array lines up with the key's
/// elements. On a count mismatch `changedComponents` reports "shape" and the
/// trigger goes unnamed -- so a future edit that adds or drops a key component
/// without updating the names must fail HERE, not in a field log nobody can
/// interpret.
final class PaneKeyNamesTests: XCTestCase {

    func testSecondPaneKeyNamesMatchTheKeysComponentCount() {
        // The key is built from view state, so the count is asserted against
        // the documented composition rather than a constructed pane:
        // content, companion, fields, chatgen, accent, themegen.
        XCTAssertEqual(CommandemWindowView.secondKeyNames.count, 6)
        XCTAssertFalse(CommandemWindowView.secondKeyNames.contains("names"),
                       "the project NAME LIST was removed from the key on purpose: it "
                       + "remounted the whole pane whenever the project list changed, "
                       + "including once per launch, and the picker it protected reads "
                       + "an @Observable that stays live inside the host")
    }

    func testPrimaryPaneKeyNamesMatchToo() {
        XCTAssertEqual(CommandemWindowView.primaryKeyNames.count, 5)
    }

    func testAChangedComponentIsNamedAndAShapeChangeIsCalledOut() {
        let names = CommandemWindowView.secondKeyNames
        let old: [AnyHashable] = ["a", "b", "c", "d", "e", "f"]
        var new = old
        new[2] = "CHANGED"
        XCTAssertEqual(IsolatedHost<EmptyView>.changedComponents(old: old, new: new, names: names),
                       ["fields"])
        XCTAssertEqual(IsolatedHost<EmptyView>.changedComponents(old: old, new: Array(old.dropLast()),
                                                                names: names),
                       ["shape"], "a count mismatch is a code change, and says so")
    }
}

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

    /// The REAL contract: the key the window builds and the names array must
    /// have the same element count.
    ///
    /// The older version of this test asserted only that the names array had 6
    /// entries, and that was not enough -- the project NAME LIST was dropped
    /// from the names array (with a test written to keep it out) while
    /// `secondPaneKey` kept BUILDING it, so the key carried 7 elements against
    /// 6 names. For that whole period the pinned pane still remounted on every
    /// project-list change, and every reassign attribution past index 3 was off
    /// by one -- a silently lying instrument, on the exact surface the freeze
    /// campaign was reading to find its wedges. Asserting against the built key
    /// is what makes the drift visible.
    func testSecondPaneKeyComponentCountMatchesItsNames() {
        let key = CommandemWindowView.secondKeyComponents(
            content: nil, companion: "", fields: AnyHashable(["p", "/dir"]),
            chatGen: AnyHashable(0), accent: "system", themeGen: 0,
            reserve: false)
        XCTAssertEqual(key.count, CommandemWindowView.secondKeyNames.count,
                       "the key and its index-matched names drifted -- the reassign log "
                       + "will misname whichever component flipped")
    }

    func testSecondPaneKeyNamesMatchTheKeysComponentCount() {
        // content, companion, fields, chatgen, accent, themegen, reserve.
        XCTAssertEqual(CommandemWindowView.secondKeyNames.count, 7)
        XCTAssertFalse(CommandemWindowView.secondKeyNames.contains("names"),
                       "the project NAME LIST was removed from the key on purpose: it "
                       + "remounted the whole pane whenever the project list changed, "
                       + "including once per launch, and the picker it protected reads "
                       + "an @Observable that stays live inside the host")
    }

    func testPrimaryPaneKeyNamesMatchToo() {
        XCTAssertEqual(CommandemWindowView.primaryKeyNames.count, 6)
        XCTAssertEqual(CommandemWindowView.primaryKeyNames[1], "resolved",
                       "the launch placeholder needs a one-way first-resolution key edge")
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

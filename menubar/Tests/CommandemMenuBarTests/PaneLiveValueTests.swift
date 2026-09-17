import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Contracts for the live-value bridge (the field-day wedge fix): the pane
/// gets the box's value only once it matches the pane's identity, and the
/// identity-only key really does ignore every volatile field.
final class PaneLiveValueTests: XCTestCase {

    private func project(_ name: String, checkOK: Bool = true) -> CommandemProject {
        let obj: [String: Any] = ["name": name, "working_dir": "/tmp/\(name)",
                                  "check_ok": checkOK, "bucket": "active"]
        let data = try! JSONSerialization.data(withJSONObject: obj)
        return try! JSONDecoder().decode(CommandemProject.self, from: data)
    }

    func testLiveValuePrefersBoxOnceIdentityMatches() {
        let initial = project("alpha")
        let fresher = project("alpha", checkOK: false)
        XCTAssertEqual(PaneRoot<Text>.liveValue(boxed: fresher, initial: initial).checkOK,
                       false, "a caught-up box delivers the live value")
    }

    func testLiveValueFallsBackAcrossAProjectSwitch() {
        let initial = project("beta")
        let stale = project("alpha")
        XCTAssertEqual(PaneRoot<Text>.liveValue(boxed: stale, initial: initial).name,
                       "beta", "a box still holding the PREVIOUS project must not leak into the new pane")
        let unseeded: CommandemProject? = nil
        XCTAssertEqual(PaneRoot<Text>.liveValue(boxed: unseeded, initial: initial).name,
                       "beta", "an unseeded box falls back to the captured initial")
    }
    // The write gate: the box updates exactly when the OLD volatile key would
    // have remounted -- and never on tick-only churn (the census regression
    // the first version of this fix shipped and caught).
    func testDisplayDeltaIgnoresTickChurn() {
        let a = project("alpha")
        var obj: [String: Any] = ["name": "alpha", "working_dir": "/tmp/alpha",
                                  "check_ok": true, "bucket": "active",
                                  "running_elapsed": "42s",
                                  "last_action_summary": "edited a file"]
        let data = try! JSONSerialization.data(withJSONObject: obj)
        let ticked = try! JSONDecoder().decode(CommandemProject.self, from: data)
        XCTAssertFalse(CommandemWindowView.paneDisplayDelta(a, ticked),
                       "elapsed/summary churn must not write the box")
        XCTAssertTrue(CommandemWindowView.paneDisplayDelta(a, project("alpha", checkOK: false)),
                      "a check flip must write the box (the pane displays it)")
        let none: CommandemProject? = nil
        XCTAssertTrue(CommandemWindowView.paneDisplayDelta(none, a))
        XCTAssertFalse(CommandemWindowView.paneDisplayDelta(none, none))
    }

    func testResolutionMemoRemountsOnlyOnFirstResolution() {
        let memo = PaneResolutionMemo()
        XCTAssertFalse(memo.component(project: "alpha", isResolved: false),
                       "a restored selection before the first snapshot starts unresolved")
        XCTAssertTrue(memo.component(project: "alpha", isResolved: true),
                      "the first project snapshot must replace the frozen placeholder")
        XCTAssertTrue(memo.component(project: "alpha", isResolved: false),
                      "a later transient omission must not remount or blank the pane")
        XCTAssertFalse(memo.component(project: "beta", isResolved: false),
                       "resolution state is scoped to the declared project")
        XCTAssertFalse(memo.component(project: nil, isResolved: true))
    }

    // ChatIdentityMemo: the creation-echo de-remount (field wedges 27+,
    // 2026-08-13). The key component must NOT change when the pane's first
    // visit creates the chat (nil -> instance) -- that flip remounted the
    // freshly populated pane seconds after every switch and drove the
    // freeze-restart loop -- while a genuine instance REPLACEMENT (the
    // 2026-08-09 blank-transcript backstop) must still change it, even
    // through an intervening eviction.

    private final class Dummy {}

    func testChatMemoCreationEchoDoesNotBump() {
        let memo = ChatIdentityMemo()
        let id1 = ObjectIdentifier(Dummy())
        let g0 = memo.component(project: "alpha", id: nil) // switch: no chat yet
        XCTAssertEqual(memo.component(project: "alpha", id: id1), g0, """
            the nil -> instance CREATION echo bumped the generation: the pane \
            would remount seconds after every first-visit switch (the \
            2026-08-13 freeze-restart loop)
            """)
        XCTAssertEqual(memo.component(project: "alpha", id: id1), g0,
                       "a stable instance must keep the generation stable")
    }

    func testChatMemoReplacementBumps() {
        let memo = ChatIdentityMemo()
        let a = Dummy(), b = Dummy()
        let g0 = memo.component(project: "alpha", id: ObjectIdentifier(a))
        let g1 = memo.component(project: "alpha", id: ObjectIdentifier(b))
        XCTAssertGreaterThan(g1, g0, """
            a live instance REPLACEMENT must bump: without it the hosted pane \
            observes a dead object forever (blank transcript under a \
            populated session badge, 2026-08-09)
            """)
    }

    func testChatMemoReplacementThroughEvictionBumps() {
        let memo = ChatIdentityMemo()
        let a = Dummy(), b = Dummy()
        let g0 = memo.component(project: "alpha", id: ObjectIdentifier(a))
        _ = memo.component(project: "alpha", id: nil) // eviction while selected
        let g1 = memo.component(project: "alpha", id: ObjectIdentifier(b))
        XCTAssertGreaterThan(g1, g0,
                             "eviction then recreation IS a replacement; it must remount")
    }

    func testChatMemoTenureRestartIsFresh() {
        let memo = ChatIdentityMemo()
        let a = Dummy(), b = Dummy()
        let g0 = memo.component(project: "alpha", id: ObjectIdentifier(a))
        _ = memo.component(project: "beta", id: nil)  // switch away
        // Back to alpha, whose chat was reaped meanwhile and re-created: the
        // selection component already flips the key for the switch itself; a
        // generation bump here would re-introduce the delayed double remount.
        _ = memo.component(project: "alpha", id: nil)
        XCTAssertEqual(memo.component(project: "alpha", id: ObjectIdentifier(b)), g0, """
            re-creation after switching away and back must read as a fresh \
            tenure (no bump): the switch already remounted
            """)
    }

}

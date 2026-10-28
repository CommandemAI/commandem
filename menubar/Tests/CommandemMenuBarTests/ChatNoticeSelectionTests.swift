import XCTest
@testable import CommandemMenuBar

final class ChatNoticeSelectionTests: XCTestCase {
    private func item(_ id: String, _ kind: ChatNoticeItem.Kind = .information,
                      action: String? = nil, enabled: Bool = true) -> ChatNoticeItem {
        ChatNoticeItem(id: id, kind: kind, title: "Synthetic notice",
                       primaryActionTitle: action, primaryActionEnabled: enabled)
    }
    func testCollapsedHasOnlyOneRow() {
        let p = ChatNoticeSelection.project([item("a"), item("b")], state: .init())
        XCTAssertEqual(p.visible.map(\.id), ["a"])
        XCTAssertEqual(p.remaining.map(\.id), ["b"])
    }
    func testActionablePrecedesHigherPriorityPassive() {
        let p = ChatNoticeSelection.project([item("passive", .privacyIssue),
            item("action", .interrupted, action: "Continue")], state: .init())
        XCTAssertEqual(p.primary?.id, "action")
    }
    func testDisabledRecoveryIsNotActionable() {
        let p = ChatNoticeSelection.project([item("disabled", .privacyIssue,
            action: "Start", enabled: false), item("action", .interrupted,
            action: "Continue")], state: .init())
        XCTAssertEqual(p.primary?.id, "action")
    }
    func testPriorityThenStableSourceOrder() {
        let p = ChatNoticeSelection.project([item("z", .information),
            item("a", .interrupted), item("b", .interrupted)], state: .init())
        XCTAssertEqual([p.primary!].map(\.id) + p.remaining.map(\.id), ["a", "b", "z"])
    }
    func testExpansionRevealsRemainingRows() {
        let items = [item("a"), item("b")]; var state = ChatNoticeSelection.State()
        ChatNoticeSelection.reduce(&state, event: .toggleExpanded, items: items)
        XCTAssertEqual(ChatNoticeSelection.project(items, state: state).visible.count, 2)
    }
    func testDismissAllHidesOnlyCurrentOccurrences() {
        let items = [item("a"), item("b")]; var state = ChatNoticeSelection.State()
        ChatNoticeSelection.reduce(&state, event: .dismissAll(Set(items.map(\.id))), items: items)
        XCTAssertNil(ChatNoticeSelection.project(items, state: state).primary)
        XCTAssertEqual(ChatNoticeSelection.project(items + [item("new")],
            state: state).primary?.id, "new")
    }
    func testOldDismissCannotHideSameTextNewOccurrence() {
        var state = ChatNoticeSelection.State()
        ChatNoticeSelection.reduce(&state, event: .dismiss("old"), items: [item("new")])
        XCTAssertEqual(ChatNoticeSelection.project([item("new")], state: state).primary?.id, "new")
    }
    func testOwnerChangeResetsPresentationState() {
        var state = ChatNoticeSelection.State(hidden: ["a"], expanded: true)
        ChatNoticeSelection.reduce(&state, event: .changeOwner, items: [item("a")])
        XCTAssertEqual(state, .init())
    }
    func testReconcileBoundsHiddenIDsToLiveOccurrences() {
        var state = ChatNoticeSelection.State(hidden: ["gone", "live"], expanded: true)
        ChatNoticeSelection.reduce(&state, event: .reconcile, items: [item("live")])
        XCTAssertEqual(state.hidden, ["live"]); XCTAssertFalse(state.expanded)
    }
    func testFirstChatSetupIsAnActionableCandidate() {
        let p = ChatNoticeSelection.project([item("info"),
            item("setup", .firstChatSetup, action: "Setup")], state: .init())
        XCTAssertEqual(p.primary?.id, "setup")
    }
    func testOldDismissAllSnapshotDoesNotHideArrivalBeforeClick() {
        let rendered = [item("a"), item("b")]
        let captured = ChatNoticeSelection.project(rendered, state: .init()).displayedIDs
        let current = rendered + [item("new")]
        var state = ChatNoticeSelection.State()
        ChatNoticeSelection.reduce(&state, event: .dismissAll(captured), items: current)
        let projected = ChatNoticeSelection.project(current, state: state)
        XCTAssertEqual(state.hidden, ["a", "b"], "DISMISS_SNAPSHOT_ONLY")
        XCTAssertEqual(projected.primary?.id, "new", "NEW_ARRIVAL_REMAINS_VISIBLE")
    }
    func testOldDismissAllIntersectsCurrentOccurrences() {
        var state = ChatNoticeSelection.State(hidden: ["already-gone"])
        ChatNoticeSelection.reduce(&state, event: .dismissAll(["old", "live"]),
                                   items: [item("live"), item("new")])
        XCTAssertEqual(state.hidden, ["live"])
        XCTAssertEqual(ChatNoticeSelection.project([item("live"), item("new")],
            state: state).primary?.id, "new")
    }
    func testHiddenLiveNoticesRemainRecoverableWithoutSourceMutation() {
        let items = [item("quota", .quotaHold, action: "Review"), item("info")]
        var state = ChatNoticeSelection.State()
        let captured = ChatNoticeSelection.project(items, state: state).displayedIDs
        ChatNoticeSelection.reduce(&state, event: .dismissAll(captured), items: items)
        let hidden = ChatNoticeSelection.project(items, state: state)
        XCTAssertNil(hidden.primary)
        XCTAssertEqual(hidden.hidden.map(\.id), ["quota", "info"], "HIDDEN_LIVE_RECOVERY")
        ChatNoticeSelection.reduce(&state, event: .showHidden, items: items)
        XCTAssertTrue(state.hidden.isEmpty)
        XCTAssertEqual(ChatNoticeSelection.project(items, state: state).primary?.id, "quota")
        XCTAssertEqual(items.count, 2)
        // This pure test proves recoverable metadata, not a native button or
        // zero real business callbacks. The actual host needs separate proof.
    }
    func testDisplayedSnapshotIncludesCollapsedRemainingButNotHidden() {
        let p = ChatNoticeSelection.project([item("a"), item("b"), item("hidden")],
            state: .init(hidden: ["hidden"]))
        XCTAssertEqual(p.displayedIDs, ["a", "b"])
        XCTAssertEqual(p.visible.map(\.id), ["a"])
        XCTAssertEqual(p.hidden.map(\.id), ["hidden"])
    }
    func testAvailableDetailActionIsActionableWithoutPrimaryButton() {
        let detailAction = ChatNoticeItem(id: "detail", kind: .chatError,
            title: "Synthetic notice", hasDetails: true, hasAvailableDetailAction: true)
        let p = ChatNoticeSelection.project([item("passive", .privacyIssue), detailAction], state: .init())
        XCTAssertEqual(p.primary?.id, "detail")
        let unavailable = ChatNoticeItem(id: "unavailable", kind: .privacyIssue,
            title: "Synthetic notice", hasDetails: false, hasAvailableDetailAction: true)
        XCTAssertFalse(unavailable.isActionable)
    }

}

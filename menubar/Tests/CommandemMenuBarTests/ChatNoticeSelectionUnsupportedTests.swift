import XCTest
@testable import CommandemMenuBar

/// Matching-only new-value controls. No UInt64 saturation, host or UI claim.
final class ChatNoticeSelectionUnsupportedTests: XCTestCase {
    private func unsupported(_ id: String = "unsupported") -> ChatNoticeItem {
        ChatNoticeItem(id: id, kind: .privacyIssue, title: "Synthetic unsupported notice",
            primaryActionEnabled: false, hasDetails: true, dismissible: false)
    }
    private func ordinary(_ id: String = "ordinary") -> ChatNoticeItem {
        ChatNoticeItem(id: id, kind: .information, title: "Synthetic ordinary notice")
    }

    func testOldHiddenStateCannotMaskUnsupportedIdentity() {
        let item = unsupported()
        let projected = ChatNoticeSelection.project([item], state: .init(hidden: [item.id]))
        XCTAssertEqual(projected.primary, item, "UNSUPPORTED_SOURCE_MUST_STAY_VISIBLE")
        XCTAssertTrue(projected.hidden.isEmpty)
        XCTAssertEqual(projected.displayedIDs, [item.id])
    }

    func testSingleDismissRefusesUnsupportedIdentity() {
        let item = unsupported()
        var state = ChatNoticeSelection.State()
        ChatNoticeSelection.reduce(&state, event: .dismiss(item.id), items: [item])
        XCTAssertTrue(state.hidden.isEmpty, "UNSUPPORTED_DISMISS_REFUSED")
        XCTAssertEqual(ChatNoticeSelection.project([item], state: state).primary, item)
    }

    func testDismissSnapshotHidesOnlyDismissibleLiveItemsAndKeepsArrival() {
        let stuck = unsupported(), regular = ordinary()
        let rendered = [stuck, regular]
        let captured = ChatNoticeSelection.project(rendered, state: .init()).displayedIDs
        let arrival = ChatNoticeItem(id: "arrival", kind: .interrupted, title: "Synthetic arrival",
            primaryActionTitle: "Continue")
        let current = rendered + [arrival]
        var state = ChatNoticeSelection.State(hidden: [stuck.id, "gone"])
        ChatNoticeSelection.reduce(&state, event: .dismissAll(captured), items: current)
        XCTAssertEqual(state.hidden, [regular.id], "UNSUPPORTED_SNAPSHOT_DISMISS_REFUSED")
        let projected = ChatNoticeSelection.project(current, state: state)
        XCTAssertEqual(projected.primary, arrival)
        XCTAssertTrue(projected.remaining.contains(stuck), "UNSUPPORTED_SOURCE_MUST_STAY_REACHABLE")
        XCTAssertEqual(projected.hidden, [regular])
        ChatNoticeSelection.reduce(&state, event: .reconcile, items: [stuck])
        XCTAssertTrue(state.hidden.isEmpty)
        XCTAssertEqual(ChatNoticeSelection.project([stuck], state: state).primary, stuck)
    }
}

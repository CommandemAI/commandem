import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Tests for the unified notification center (phase 138): the pure merge that
// folds every source into ONE ranked stream, and the Equatable row boundary
// (the same contract PaneRowBoundaryTests pins -- a row whose value data did
// not change compares equal, so the poll/stream churn can skip its body).
final class NotificationCenterTests: XCTestCase {

    // MARK: fixtures

    static func attn(_ name: String, urgency: Int, suggest: String) -> CommandemProject {
        var p = CommandemProject(
            name: name, workingDir: "/tmp/\(name)", isPeriodic: true,
            checkOK: false, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "attention",
            suggest: suggest, links: nil)
        p.urgency = urgency
        return p
    }

    static func inboxItem(kind: String, urgency: Int, project: String,
                          ref: String) -> CommandemInbox.Item {
        .init(kind: kind, urgency: urgency, project: project,
              title: "\(kind) in \(project)", detail: nil, ref: ref,
              action: "x", url: nil, age: nil, node: nil)
    }

    static func approval(_ id: String, project: String,
                         pattern: String? = "npm") -> ApprovalItem {
        ApprovalItem(id: id, project: project, tool: "Bash",
                     preview: "rm -rf build", pattern: pattern)
    }

    static func fleet(run: String, phase: String) -> FleetAttnItem {
        FleetAttnItem(run: run, node: "box", project: "demo", task: "ship it",
                      phase: phase, reason: phase, err: nil)
    }

    static func denial(_ command: String) -> NotificationCenterView.DenialRow {
        NotificationCenterView.DenialRow(id: command, project: "demo", tool: "Bash",
                                         command: command, ts: "2026-09-10T04:11:00Z")
    }

    // MARK: merge ranking

    func testUpdatePinnedTopThenUrgencyOrder() {
        let items = NotificationCenterView.merge(
            inbox: [Self.inboxItem(kind: "plan", urgency: 70, project: "p1", ref: "r1"),
                    Self.inboxItem(kind: "review", urgency: 60, project: "p2", ref: "42")],
            approvals: [Self.approval("a1", project: "berkeleybot")],
            attention: [Self.attn("landscape", urgency: 40, suggest: "monitor down")],
            fleet: [Self.fleet(run: "box:9", phase: "failed")],
            denials: [Self.denial("git push origin main")],
            updateAvailable: true)

        // Update first (urgency 130), then approval (100), then plan (70),
        // review (60), fleet-failed (50), attention (40), blocked (30).
        let kinds = items.map(\.kind)
        XCTAssertEqual(kinds, [.update, .approval, .plan, .review, .fleet, .attention, .blocked],
                       "the merged stream must rank most-urgent first, update pinned")
    }

    func testNoUpdateRowWhenNotAvailable() {
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [], attention: [], fleet: [], denials: [],
            updateAvailable: false)
        XCTAssertTrue(items.isEmpty, "nothing pending -> an empty stream (clear state)")
    }

    // A project already surfaced by a precise inbox/approval row must NOT also
    // appear as a duplicate generic attention row.
    func testAttentionDedupedByInboxAndApprovals() {
        let items = NotificationCenterView.merge(
            inbox: [Self.inboxItem(kind: "plan", urgency: 70, project: "covered-by-inbox", ref: "r1")],
            approvals: [Self.approval("a1", project: "covered-by-approval")],
            attention: [
                Self.attn("covered-by-inbox", urgency: 90, suggest: "x"),
                Self.attn("covered-by-approval", urgency: 90, suggest: "y"),
                Self.attn("only-attention", urgency: 40, suggest: "checks failing"),
            ],
            fleet: [], denials: [], updateAvailable: false)

        let attentionRows = items.filter { $0.kind == .attention }.map(\.project)
        XCTAssertEqual(attentionRows, ["only-attention"],
                       "an inbox/approval-covered project must not double as an attention row")
    }

    // Fleet awaiting-approval outranks a fleet failure (70 vs 50), mirroring the
    // local plan-vs-failed tiers.
    func testFleetAwaitingOutranksFailed() {
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [],
            attention: [],
            fleet: [Self.fleet(run: "box:1", phase: "failed"),
                    Self.fleet(run: "box:2", phase: "awaiting-approval")],
            denials: [], updateAvailable: false)
        XCTAssertEqual(items.first?.ref, "box:2",
                       "an awaiting-approval fleet run must sort above a failed one")
    }

    func testUnreadBoardMessagesJoinFeedAndReadMessagesStayCleared() {
        let unread = CommandemBoard.Message(
            id: "m1", from: "API Server", to: "Mobile App", kind: "handoff",
            body: "Retry contract is ready", at: "2026-09-21T18:00:00Z")
        var read = CommandemBoard.Message(
            id: "m2", from: "Mobile App", to: "all", kind: "status",
            body: "Verified", at: "2026-09-21T17:00:00Z")
        read.read = true
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [], attention: [], fleet: [], board: [unread, read],
            denials: [], updateAvailable: false)
        XCTAssertEqual(items.count, 1)
        XCTAssertEqual(items.first?.kind, .message)
        XCTAssertEqual(items.first?.project, "Mobile App")
        XCTAssertEqual(items.first?.ref, "m1")
    }

    @MainActor
    func testSharedStoreCountMatchesUnifiedFeedAndBadgeCapsAt99Plus() {
        let model = CommandemModel()
        model.notificationCenter.inboxItems = [
            Self.inboxItem(kind: "plan", urgency: 70, project: "demo", ref: "r1")
        ]
        model.notificationCenter.boardMessages = [
            CommandemBoard.Message(
                id: "m1", from: "API", to: "Mobile", kind: "handoff",
                body: "Ready", at: "2026-09-22T10:00:00Z")
        ]
        model.pendingApprovals = [Self.approval("a1", project: "another")]

        XCTAssertEqual(model.notificationCenter.count(model: model), 3,
                       "the badge must use the same merged rows as Notifications")
        model.notificationCenter.markBoardProjectRead("Mobile")
        XCTAssertEqual(model.notificationCenter.count(model: model), 2,
                       "opening a board must clear its unread badge immediately")
        XCTAssertEqual(NotificationBadgeIcon.label(for: 3), "3")
        XCTAssertEqual(NotificationBadgeIcon.label(for: 128), "99+")
    }

    @MainActor
    func testMenuBarNotificationDotStaysLegibleAcrossSupportedIconSizes() {
        XCTAssertEqual(MenuBarMascotIcon.dotDiameter(for: 14), 4.5)
        XCTAssertEqual(MenuBarMascotIcon.dotDiameter(for: 18), 5.04, accuracy: 0.001)
        XCTAssertEqual(MenuBarMascotIcon.dotDiameter(for: 22), 6)
    }

    // MARK: denial pattern derivation

    func testDenialPatternTakesTwoTokensForGitGh() {
        XCTAssertEqual(Self.denial("git push origin main").pattern, "git push")
        XCTAssertEqual(Self.denial("gh pr merge 5").pattern, "gh pr")
        XCTAssertEqual(Self.denial("curl https://x").pattern, "curl")
    }

    // MARK: row boundary (== excludes nothing here -- the row is display-only)

    func testNotifRowEquality() {
        let a = NotifItem(id: "x", kind: .plan, urgency: 70, project: "p",
                          title: "t", detail: "d", age: "", ref: "r",
                          url: nil, node: nil, pattern: nil)
        XCTAssertEqual(NotifRow(item: a, focused: false), NotifRow(item: a, focused: false))
        XCTAssertNotEqual(NotifRow(item: a, focused: false), NotifRow(item: a, focused: true),
                          "focusing a row must re-render it (the action bar appears)")
        let b = NotifItem(id: "x", kind: .plan, urgency: 70, project: "p",
                          title: "t2", detail: "d", age: "", ref: "r",
                          url: nil, node: nil, pattern: nil)
        XCTAssertNotEqual(NotifRow(item: a, focused: false), NotifRow(item: b, focused: false),
                          "a changed title must re-render the row")
    }

    func testNotificationReviewTargetExpandsTheMatchingPR() {
        let pr = CommandemReviews.PR(
            project: "demo", workingDir: "/tmp/demo", number: 42,
            title: "Fix retry", url: "https://example.com/42", author: "octocat",
            age: "2d", baseRefName: "main", headRefName: "fix/retry")
        XCTAssertEqual(ReviewsDialog.initialExpansion("demo#42", in: [pr]), "demo#42")
        XCTAssertNil(ReviewsDialog.initialExpansion("demo#41", in: [pr]))
        XCTAssertNil(ReviewsDialog.initialExpansion(nil, in: [pr]))
    }
}

extension NotificationCenterTests {
    // Phase 139: a dismissed denial clears from the merged feed (view state
    // only -- the audit log is append-only and untouched); undismissed
    // denials stay. The third action on a blocked row, so a denial is never
    // a lingering wall: Allow here / Allow everywhere / Dismiss.
    func testDismissedDenialClearsFromFeed() {
        let d1 = NotificationCenterView.DenialRow(
            id: "t1-git push", project: "demo", tool: "Bash", command: "git push", ts: "t1")
        let d2 = NotificationCenterView.DenialRow(
            id: "t2-curl x", project: "demo", tool: "Bash", command: "curl x", ts: "t2")
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [], attention: [], fleet: [],
            denials: [d1, d2], dismissedDenials: ["t1-git push"],
            updateAvailable: false)
        let blocked = items.filter { $0.kind == .blocked }
        XCTAssertEqual(blocked.count, 1, "\(blocked)")
        XCTAssertEqual(blocked.first?.title, "curl x")
    }

    func testHandledAttentionClearsImmediatelyAndChangedStateResurfaces() {
        let old = Self.attn("demo", urgency: 40, suggest: "checks failing")
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [], attention: [old], fleet: [], denials: [],
            dismissedAttention: ["demo"], updateAvailable: false)
        XCTAssertTrue(items.isEmpty, "the clicked attention row must leave immediately")

        let unchanged = NotificationCenterView.reconciledAttentionDismissals(
            ["demo": old], current: [old])
        XCTAssertEqual(unchanged["demo"], old,
                       "a delayed identical stream snapshot must not flash the row back")

        let changed = Self.attn("demo", urgency: 90, suggest: "new approval")
        XCTAssertTrue(NotificationCenterView.reconciledAttentionDismissals(
            ["demo": old], current: [changed]).isEmpty,
            "a new attention condition must resurface")
        XCTAssertTrue(NotificationCenterView.reconciledAttentionDismissals(
            ["demo": old], current: []).isEmpty,
            "leaving attention confirms the acknowledgement")
    }
}

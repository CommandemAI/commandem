import XCTest
import UserNotifications
@testable import CommandemMenuBar

/// Allow and Deny from a notification answer through the card's own path, an
/// expired card is a no-op, and "needs you" clears on a decision, not on open.
final class ApprovalNotificationActionTests: XCTestCase {
    private func info(reference: String = "tu-1") -> [AnyHashable: Any] {
        NotificationManager.content(
            title: "t", body: "b", destination: "approval", reference: reference,
            project: "demo", kind: .approval).userInfo
    }

    /// Fake answer sink: records decisions and replies with a canned outcome.
    private final class Sink {
        var outcome: ApprovalNotificationAnswer.Outcome
        var decisions: [ApprovalNotificationAnswer.Decision] = []
        var settled: [String] = []
        var followUps: [(String, String, String)] = []
        var rows: [InteractionEventRecord] = []
        var routed = 0, activations = 0, completions = 0
        init(_ outcome: ApprovalNotificationAnswer.Outcome) { self.outcome = outcome }
        var effects: NotificationManager.ResponseEffects {
            NotificationManager.ResponseEffects(
                privacyMode: { _ in .standard },
                record: { self.rows.append($0) },
                openApproval: { _, _ in self.routed += 1 },
                openRoute: { _ in self.routed += 1 },
                activate: { self.activations += 1 },
                answerApproval: { decision, done in
                    self.decisions.append(decision)
                    done(self.outcome)
                },
                settleApproval: { self.settled.append($0) },
                postFollowUp: { self.followUps.append(($0, $1, $2)) })
        }
    }

    func testAllowAndDenyMapToTheCardsAnswer() {
        for (action, allow) in [(ApprovalAttention.allowAction, true),
                                (ApprovalAttention.denyAction, false)] {
            let sink = Sink(.answered(allow: allow))
            NotificationManager.handleResponse(
                identifier: "n1", actionIdentifier: action, info: info(),
                effects: sink.effects, completion: { sink.completions += 1 })
            XCTAssertEqual(sink.decisions, [.init(id: "tu-1", allow: allow)])
            XCTAssertEqual(sink.settled, ["tu-1"], "an answered card leaves the live list")
            XCTAssertEqual(sink.rows.first?.action_class, allow ? "allow" : "deny")
            XCTAssertEqual(sink.completions, 1)
            XCTAssertEqual(sink.activations, 0, "an action answers in the background")
            XCTAssertEqual(sink.routed, 0)
        }
    }

    func testExpiredCardIsANoOpWithAnAlreadyHandledNotice() {
        let sink = Sink(.alreadyHandled)
        NotificationManager.handleResponse(
            identifier: "n1", actionIdentifier: ApprovalAttention.allowAction, info: info(),
            effects: sink.effects, completion: { sink.completions += 1 })
        XCTAssertTrue(sink.settled.isEmpty, "nothing was decided, so the list is untouched")
        XCTAssertEqual(sink.followUps.count, 1)
        XCTAssertEqual(sink.followUps.first?.1, "Already handled")
        XCTAssertEqual(sink.completions, 1)
    }

    func testFailedAnswerKeepsTheCardAndTellsTheOwner() {
        let sink = Sink(.failed("socket closed"))
        NotificationManager.handleResponse(
            identifier: "n1", actionIdentifier: ApprovalAttention.denyAction, info: info(),
            effects: sink.effects, completion: { sink.completions += 1 })
        XCTAssertTrue(sink.settled.isEmpty)
        XCTAssertEqual(sink.followUps.first?.1, "Approval not answered")
    }

    func testOtherActionsAndForeignPayloadsDoNotAnswer() {
        XCTAssertNil(ApprovalNotificationAnswer.decision(
            actionIdentifier: UNNotificationDefaultActionIdentifier, info: info()))
        XCTAssertNil(ApprovalNotificationAnswer.decision(
            actionIdentifier: ApprovalAttention.allowAction, info: info(reference: "")))
        let update = NotificationManager.content(title: "t", body: "b", reference: "x",
                                                 kind: .update).userInfo
        XCTAssertNil(ApprovalNotificationAnswer.decision(
            actionIdentifier: ApprovalAttention.allowAction, info: update),
                     "only an approval notification can be answered")
    }

    func testClassifyMatchesTheGoVerbsExpiredMessage() {
        XCTAssertEqual(ApprovalNotificationAnswer.classify(
            ok: false, text: "commandem: no pending approval \"x\" (already answered or expired).",
            allow: true), .alreadyHandled)
        XCTAssertEqual(ApprovalNotificationAnswer.classify(ok: true, text: "Allowed", allow: true),
                       .answered(allow: true))
        if case .failed = ApprovalNotificationAnswer.classify(ok: false, text: "boom", allow: true) {}
        else { XCTFail("other errors are failures") }
    }

    func testApprovalCategoryCarriesAllowAndDenyButNoAlwaysAllow() {
        let ids = NotificationManager.approvalActions().map(\.identifier)
        XCTAssertEqual(ids, [ApprovalAttention.allowAction, ApprovalAttention.denyAction])
        XCTAssertEqual(NotificationManager.content(
            title: "t", body: "b", kind: .approval,
            category: ApprovalAttention.capCategory).categoryIdentifier,
                       ApprovalAttention.capCategory)
    }

    // MARK: badge

    @MainActor
    func testBadgeSurvivesOpenAndClearAllThenClearsOnDecision() {
        let suite = "approval-action-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let store = NotificationCenterStore(defaults: defaults)
        let model = CommandemModel(notificationCenter: store)
        model.pendingApprovals = [NotificationCenterTests.approval("tu-1", project: "demo")]
        model.refreshNotificationCount()
        XCTAssertEqual(model.notificationCount, 1)

        // Opening the approval (tap on the notification) routes only.
        let sink = Sink(.answered(allow: true))
        NotificationManager.handleResponse(
            identifier: "n1", actionIdentifier: UNNotificationDefaultActionIdentifier,
            info: info(), effects: sink.effects, completion: {})
        model.refreshNotificationCount()
        XCTAssertEqual(model.notificationCount, 1, "open must not clear needs-you")

        XCTAssertEqual(model.clearAllNotifications(), 0, "Clear All leaves an undecided approval")
        XCTAssertEqual(model.notificationCount, 1)
        XCTAssertFalse(store.hasClearableItems(model: model))

        // The decision removes it.
        model.pendingApprovals.removeAll { $0.id == "tu-1" }
        model.refreshNotificationCount()
        XCTAssertEqual(model.notificationCount, 0)
    }
}

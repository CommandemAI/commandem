import XCTest
import UserNotifications
@testable import CommandemMenuBar

@MainActor
final class NotificationDestinationTests: XCTestCase {
    private func item(_ kind: NotifKind, project: String = "P", ref: String = "ref") -> NotifItem {
        NotifItem(id: "\(kind.rawValue):1", kind: kind, urgency: 50, project: project,
                  title: "t", detail: "d", age: "1m", ref: ref, url: nil, node: nil, pattern: nil)
    }

    func testFinishedRunOpensRunReportsFilteredToTheRunNotTheInbox() {
        XCTAssertEqual(NotificationDestination.finishedRunRoute(runID: "r-1"),
                       .debrief(runID: "r-1"))
        XCTAssertEqual(NotificationDestination.route(
            destination: NotificationDestination.run, reference: "r-1", project: "P"),
                       .debrief(runID: "r-1"))
        // No run id means no item, never a guess at the inbox.
        XCTAssertEqual(NotificationDestination.route(
            destination: NotificationDestination.run, reference: "", project: "P"), .none)
    }

    func testUnknownOrMissingDestinationIsNoneNotAGuess() {
        XCTAssertEqual(NotificationDestination.route(destination: nil, reference: nil, project: "P"), .none)
        XCTAssertEqual(NotificationDestination.route(destination: "bogus", reference: "x", project: "P"), .none)
        XCTAssertEqual(NotificationDestination.route(
            destination: NotificationDestination.project, reference: nil, project: ""), .none)
    }

    // The B1 table. Every kind is listed so a new NotifKind fails here until
    // someone decides where its click goes.
    func testEveryKindHasADeclaredDestination() {
        let expected: [NotifKind: String?] = [
            .approval: NotificationDestination.approval,
            .plan: NotificationDestination.inbox,
            .fleet: NotificationDestination.project,
            .attention: NotificationDestination.project,
            .reminder: NotificationDestination.project,
            .ownerStep: NotificationDestination.project,
            .review: NotificationDestination.reviews,
            .killed: NotificationDestination.projectDiff,
            .run: NotificationDestination.projectDiff,
            .message: NotificationDestination.projectBoard,
            .conflict: NotificationDestination.projectRoadmap,
            .update: NotificationDestination.notifications,
            .blocked: NotificationDestination.notifications,
            .directiveSync: NotificationDestination.notifications,
            .deployFailed: NotificationDestination.deployFailed,
            .system: nil,
        ]
        XCTAssertEqual(Set(expected.keys), Set(NotifKind.allCases))
        for kind in NotifKind.allCases {
            XCTAssertEqual(NotificationDestination.destination(for: item(kind))?.destination,
                           expected[kind]!, kind.rawValue)
        }
        // No project means no project item to open.
        XCTAssertNil(NotificationDestination.destination(for: item(.message, project: "")))
        XCTAssertNil(NotificationDestination.destination(for: item(.attention, project: "")))
    }

    func testFailedDeployOpensTheProjectThroughOneSeam() {
        XCTAssertEqual(NotificationDestination.failedDeployRoute(project: "api"), .project("api"))
        XCTAssertEqual(NotificationDestination.route(
            destination: NotificationDestination.deployFailed, reference: nil, project: "api"),
                       .project("api"))
        XCTAssertEqual(NotificationDestination.failedDeployRoute(project: ""), .none)
    }

    func testDeployFailedPayloadWordingAndIdentity() throws {
        let json = #"{"project":"api","version":"v3","environment":"production","forced":true,"receipt_ts":"2026-11-04T01:00:00Z"}"#
        let p = try JSONDecoder().decode(DeployFailedPayload.self, from: Data(json.utf8))
        let n = DeployFailedPayload.notification(for: p)
        XCTAssertEqual(n.body, "api deploy failed (v3), forced past the readiness gate")
        XCTAssertEqual(n.identifier, "commandem-deploy:api:production:2026-11-04T01:00:00Z")
        XCTAssertTrue(CommandemStream.handledEvents.contains("deploy_failed"))
    }

    func testApplierOpensTheDebriefThroughOpenDebrief() {
        let model = CommandemModel()
        NotificationRouteApplier.apply(.debrief(runID: "r-9"), model: model)
        XCTAssertEqual(model.pendingWindowCommand, "debrief")
        XCTAssertEqual(model.pendingDebriefRunID, "r-9")
        // an id that could parse as a flag is refused, nothing is queued
        let other = CommandemModel()
        NotificationRouteApplier.apply(.debrief(runID: "--help"), model: other)
        XCTAssertNil(other.pendingDebriefRunID)
    }

    func testApplierRoutesRunReportsThroughPendingWindowCommand() {
        let model = CommandemModel()
        NotificationRouteApplier.apply(.runReport(runID: "r-9"), model: model)
        XCTAssertEqual(model.pendingWindowCommand, "receipts")
        XCTAssertEqual(model.pendingReceiptsRunID, "r-9")
        NotificationRouteApplier.apply(.windowCommand("inbox"), model: model)
        XCTAssertEqual(model.pendingWindowCommand, "inbox")
    }

    // The delivery level is taken once at post time and carried in userInfo, so
    // a Settings change between stages cannot make one notification's rows
    // disagree. Approval defaults to "alert" now; the stored "passive" must win.
    func testClickRecordsTheLevelCarriedFromPostTime() throws {
        let info = NotificationManager.content(
            title: "t", body: "b", kind: .approval, passive: true,
            interruption: "passive").userInfo
        XCTAssertEqual(info["commandem_interruption"] as? String, "passive")
        var rows: [InteractionEventRecord] = []
        let effects = NotificationManager.ResponseEffects(
            privacyMode: { _ in .standard }, record: { rows.append($0) },
            openApproval: { _, _ in }, openRoute: { _ in }, activate: {})
        NotificationManager.handleResponse(
            identifier: "x", actionIdentifier: UNNotificationDefaultActionIdentifier,
            info: info, effects: effects, completion: {})
        XCTAssertEqual(try XCTUnwrap(rows.first).interruption, "passive")
    }

    func testStaleProjectIsNotNavigatedAndSaysSo() {
        let model = CommandemModel()
        NotificationRouteApplier.apply(.project("gone-project"), model: model)
        XCTAssertNil(model.pendingNavigation, "a stale project must not stay pending")
        NotificationRouteApplier.apply(.projectTab("gone-project", .diff), model: model)
        XCTAssertNil(model.pendingNavigation)
    }

    func testSettingsCopyNamesFailedDeploysAndAuthorizationState() {
        XCTAssertTrue(NotificationSettingsCopy.alertTypes.contains("failed deploys"))
        XCTAssertTrue(NotificationSettingsCopy.alertTypes.contains("applies to the next notification"))
        XCTAssertTrue(NotificationSettingsCopy.alertTypes.contains("next launch"),
                      "a CLI change must not be promised immediate in the app")
        XCTAssertNil(NotificationSettingsCopy.authorizationNote(authorized: true))
        XCTAssertNotNil(NotificationSettingsCopy.authorizationNote(authorized: false))
    }

    func testClickRoutesNonApprovalDestinationsAndStillActivates() {
        var routes: [NotificationDestination.Route] = []
        var approvals = 0
        var activations = 0
        let effects = NotificationManager.ResponseEffects(
            privacyMode: { _ in .standard }, record: { _ in },
            openApproval: { _, _ in approvals += 1 },
            openRoute: { routes.append($0) },
            activate: { activations += 1 })
        let info = NotificationManager.content(
            title: "t", body: "b", destination: NotificationDestination.run,
            reference: "r-7", project: "P", kind: .run).userInfo
        NotificationManager.handleResponse(
            identifier: "x", actionIdentifier: UNNotificationDefaultActionIdentifier,
            info: info, effects: effects, completion: {})
        XCTAssertEqual(routes, [.debrief(runID: "r-7")])
        XCTAssertEqual(approvals, 0)
        XCTAssertEqual(activations, 1)
    }

    func testReceiptsEmptyStateSaysNotWrittenYetForAFocusedRun() {
        let focused = ReceiptsView.emptyState(filter: "r-1", focusedRun: true, anyReceipts: true)
        XCTAssertEqual(focused.title, "No receipt for run r-1 yet.")
        XCTAssertTrue(focused.detail.contains("may still be arriving"))
        let plain = ReceiptsView.emptyState(filter: "zzz", focusedRun: false, anyReceipts: true)
        XCTAssertEqual(plain.title, "No run reports match \"zzz\".")
    }
}

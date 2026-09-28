import XCTest
@testable import Commandem

@MainActor
final class MobileReviewModelTests: XCTestCase {
    private final class Stub: MobileReviewServing {
        var approvalsResult: Result<[RemoteApproval], Error>
        var inboxResult: Result<[RemoteInboxItem], Error>

        init(approvals: Result<[RemoteApproval], Error>,
             inbox: Result<[RemoteInboxItem], Error>) {
            approvalsResult = approvals
            inboxResult = inbox
        }

        func approvals() async throws -> [RemoteApproval] { try approvalsResult.get() }
        func inbox() async throws -> [RemoteInboxItem] { try inboxResult.get() }
    }

    private var approval: RemoteApproval {
        RemoteApproval(id: "a1", project: "Commandem", tool: "Bash",
                       preview: "go test ./...", diff: nil, pattern: "go test",
                       kind: "ask", runID: nil, createdAt: Date())
    }

    private var plan: RemoteInboxItem {
        RemoteInboxItem(kind: "plan", urgency: 70, project: "Commandem",
                        title: "Review plan", detail: nil, ref: "r1", action: "approve",
                        url: nil, age: nil, created: nil, node: nil, risk: nil, riskWhy: nil)
    }

    func testRefreshPublishesApprovalsAtAppOwnedBoundary() async {
        let model = MobileReviewModel()
        let service = Stub(approvals: .success([approval]), inbox: .success([plan]))

        await model.refresh(service)

        XCTAssertEqual(model.approvals.map(\.id), ["a1"])
        XCTAssertEqual(model.visibleInbox.map(\.ref), ["r1"])
        XCTAssertEqual(model.pendingCount, 2)
        XCTAssertNotNil(model.lastRefresh)
        XCTAssertNil(model.errorMessage)
        XCTAssertTrue(model.statusMessage.contains("2 items waiting"))
    }

    func testPartialFailureKeepsApprovalVisibleAndExplainsStalePeerSource() async {
        let model = MobileReviewModel()
        let service = Stub(
            approvals: .success([approval]),
            inbox: .failure(APIError.message("inbox unavailable")))

        await model.refresh(service)

        XCTAssertEqual(model.approvals.map(\.id), ["a1"])
        XCTAssertEqual(model.pendingCount, 1)
        XCTAssertEqual(model.inboxError, "inbox unavailable")
        XCTAssertTrue(model.statusMessage.contains("Showing 1 saved"))
        XCTAssertTrue(model.statusMessage.contains("inbox unavailable"))
    }

    func testRefreshReconcilesResolvedItems() async {
        let model = MobileReviewModel()
        let service = Stub(approvals: .success([approval]), inbox: .success([]))
        await model.refresh(service)
        service.approvalsResult = .success([])

        await model.refresh(service)

        XCTAssertTrue(model.approvals.isEmpty)
        XCTAssertEqual(model.pendingCount, 0)
        XCTAssertTrue(model.statusMessage.contains("0 items waiting"))
    }

    func testResetPreventsRowsLeakingAcrossMacProfiles() async {
        let model = MobileReviewModel()
        let service = Stub(approvals: .success([approval]), inbox: .success([plan]))
        await model.refresh(service)

        model.reset()

        XCTAssertTrue(model.approvals.isEmpty)
        XCTAssertTrue(model.inbox.isEmpty)
        XCTAssertEqual(model.pendingCount, 0)
        XCTAssertTrue(model.loading)
        XCTAssertNil(model.lastRefresh)
    }
}

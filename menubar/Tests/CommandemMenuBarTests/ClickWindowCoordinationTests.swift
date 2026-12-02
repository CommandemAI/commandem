import XCTest
@testable import CommandemMenuBar

@MainActor
final class ClickWindowCoordinationTests: XCTestCase {
    // ClickWindowCapture.install() sets process-global fixture state (the Bridge clock
    // override and the capture inputs). Restore it, or every later fixture test sees a
    // real-clock "now" (ReviewDocTests' 48-hour window failed on it in the full run).
    private var savedNowOverride: Date?
    private var savedBridge: BridgeInput?
    private var savedReview: ReviewInput?

    override func setUp() {
        super.setUp()
        savedNowOverride = BridgeFixtures.nowOverride
        savedBridge = ClickWindowCapture.bridge
        savedReview = ClickWindowCapture.review
    }

    override func tearDown() {
        BridgeFixtures.nowOverride = savedNowOverride
        ClickWindowCapture.bridge = savedBridge
        ClickWindowCapture.review = savedReview
        super.tearDown()
    }

    func testHarborChatIncludesLaneNotesAndCommandemNotice() {
        let messages = ClickWindowCapture.conversation(agent: "claude", now: Date())
        let notes = messages.filter { $0.automaticReason == .operatorNote }.map(\.text)
        XCTAssertEqual(notes.count, 2)
        XCTAssertTrue(notes.contains { $0.contains("@codex-1") })
        XCTAssertTrue(notes.contains { $0.contains("@antigravity-1") })
        XCTAssertTrue(messages.contains { $0.role == "system" && $0.text.contains("Harbor launch readiness") })
    }

    func testHarborOverviewShowsTheAntigravityReviewAsVerified() throws {
        let unavailable = "Fixture"
        let empty = ProjectOverviewInputs(project: "Harbor Desk", dashboard: .unavailable(unavailable),
            receipts: .unavailable(unavailable), missionCounts: .unavailable(unavailable),
            tokens: .unavailable(unavailable), commitDates: .unavailable(unavailable),
            checks: .unavailable(unavailable))
        let overview = ProjectOverviewModel.make(ClickWindowCapture.overviewInputs(empty), now: Date())
        let review = try XCTUnwrap(overview.agents.value?.rows.first { $0.title == "Antigravity run" })
        XCTAssertEqual(review.stateLabel, "Done")
        XCTAssertEqual(review.result?.outcome, .verified)
    }

    func testHarborBridgeSquadronShowsItsMissionAndProcessStop() throws {
        ClickWindowCapture.install()
        let fixture = try XCTUnwrap(ClickWindowCapture.bridge?.squadrons?.first)
        let card = BridgePlan.squadronPlan(fixture, runs: [], stopWithoutAsking: false)
        XCTAssertEqual(card.missionRef, "m-f4e69ce5")
        XCTAssertEqual(card.stopAll?.label, "Stop whole squadron")
        XCTAssertEqual(fixture.members.filter { $0.stop_mode == "pid" }.count, 2)
    }
}

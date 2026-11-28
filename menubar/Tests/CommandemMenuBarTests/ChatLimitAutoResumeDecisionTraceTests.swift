import Foundation
import XCTest
@testable import CommandemMenuBar

// Mission m-e0113534: every automatic-resume decision leaves a line in
// chat_events.log naming its reason. The 2026-11-28 miss was invisible because
// the branch that skipped staging logged nothing. Synthetic chat only: no
// process, no provider, no real support directory (ChatTrace is off under
// XCTest; the sink observes the same lines).
@MainActor
final class ChatLimitAutoResumeDecisionTraceTests: XCTestCase {
    private var lines: [String] = []

    override func setUp() {
        super.setUp()
        lines = []
        ChatTrace.sinkForTesting = { [weak self] in self?.lines.append($0) }
    }

    override func tearDown() {
        ChatTrace.sinkForTesting = nil
        super.tearDown()
    }

    private func chat() -> CommandemChat {
        let chat = CommandemChat()
        chat.registryProject = "Fixture"
        chat.registryPreferenceKey = "Fixture\u{1}tab:trace"
        chat.setLastStartArgsForTesting(commandemPath: "/usr/bin/false", project: "Fixture", agent: "claude")
        chat.setSessionIDForTesting("trace-session-" + UUID().uuidString.lowercased())
        return chat
    }

    func testHoldThatIsNotMidTurnLogsItsEntryAndTheSkipReason() {
        let chat = chat()
        chat.rateLimit = .init(status: "rejected", type: "five_hour",
                               resetsAt: Date().addingTimeInterval(3600), overage: false)
        chat.enterQuotaHold(kind: .limit, raw: "Provider usage limit reached.", midTurn: false)
        XCTAssertTrue(lines.contains { $0.contains("QUOTA-HOLD enter kind=limit midTurn=false") && $0.contains("mayResume=false") },
                      "lines: \(lines)")
        XCTAssertTrue(lines.contains { $0.contains("LIMIT-RESUME stage-skip reason=not-mid-turn") },
                      "lines: \(lines)")
    }

    func testStagingGuardLogsTheFirstFailingReason() {
        let chat = chat()
        chat.setSessionIDForTesting(nil)
        chat.rateLimit = .init(status: "rejected", type: "five_hour",
                               resetsAt: Date().addingTimeInterval(3600), overage: false)
        chat.enterQuotaHold(kind: .limit, raw: "Provider usage limit reached.", midTurn: true)
        XCTAssertTrue(lines.contains { $0.contains("mayResume=true") }, "lines: \(lines)")
        XCTAssertTrue(lines.contains { $0.hasPrefix("LIMIT-RESUME stage-skip reason=") && !$0.contains("not-mid-turn") },
                      "a mid-turn hold that cannot stage must name the failing guard: \(lines)")
    }

    func testResetFireLogsItsPath() {
        let chat = chat()
        chat.enterQuotaHold(kind: .limit, raw: "Provider usage limit reached.", midTurn: false)
        lines = []
        chat.fireLimitResetForTesting()
        XCTAssertTrue(lines.contains { $0.hasPrefix("QUOTA-HOLD fire path=") && $0.contains("midTurn=false") && $0.contains("heldSends=0") },
                      "lines: \(lines)")
    }
}

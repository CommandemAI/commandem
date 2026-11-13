import XCTest
@testable import CommandemMenuBar

final class RelaunchWorkGuardTests: XCTestCase {
    private func chat(_ id: String = "opaque-runtime-1", agent: String = "codex", busy: Bool = false,
                      live: Bool = true, pid: Int32? = 41, detach: Bool = false,
                      label: String = "Fixture tab") -> RelaunchGuardChat {
        .init(id: id, label: label, agent: agent, busy: busy, live: live, pid: pid, willDetach: detach)
    }

    func testBusyStoppedChatIsRiskEvenWithKnownZeroDescendants() {
        let busy = chat(busy: true)
        XCTAssertEqual(RelaunchWorkGuard.risks(chats: [busy], descendants: [41: 0]), [busy])
    }

    func testIdleLiveClaudeWithKnownZeroDescendantsNeedsNoConfirmation() {
        let claude = chat(agent: "claude")
        XCTAssertEqual(RelaunchWorkGuard.risks(chats: [claude], descendants: [41: 0]), [])
        XCTAssertEqual(RelaunchWorkGuard.uncertain(chats: [claude], descendants: [41: 0]), [])
    }

    func testIdleLiveCodexWithKnownZeroDescendantsIsSafeOpposite() {
        XCTAssertEqual(RelaunchWorkGuard.risks(chats: [chat()], descendants: [41: 0]), [])
        XCTAssertEqual(RelaunchWorkGuard.uncertain(chats: [chat()], descendants: [41: 0]), [])
    }

    func testVerifiedPositiveDescendantsAskRegardlessOfIdleProvider() {
        for agent in ["claude", "codex", "gemini"] {
            let idle = chat(agent: agent)
            XCTAssertEqual(RelaunchWorkGuard.risks(chats: [idle], descendants: [41: 2]), [idle])
            XCTAssertEqual(RelaunchWorkGuard.uncertain(chats: [idle], descendants: [41: 2]), [])
        }
    }

    func testDetachExcludesBusyClaudeAndDescendants() {
        XCTAssertEqual(RelaunchWorkGuard.risks(chats: [chat(agent: "claude", busy: true, detach: true)],
                                             descendants: [41: 3]), [])
        XCTAssertEqual(RelaunchWorkGuard.risks(chats: [chat(busy: true, pid: nil, detach: true)],
                                             descendants: [:]), [])
    }

    func testIdleLiveUnknownCensusIsUncertainInsteadOfWorkOrKnownZero() {
        let pids: [Int32?] = [nil, 41, 0, -1]
        for agent in ["claude", "codex"] {
            for pid in pids {
                let unknown = chat(agent: agent, pid: pid)
                XCTAssertEqual(RelaunchWorkGuard.risks(chats: [unknown], descendants: [:]), [])
                XCTAssertEqual(RelaunchWorkGuard.uncertain(chats: [unknown], descendants: [:]), [unknown])
            }
            let negative = chat(agent: agent)
            XCTAssertEqual(RelaunchWorkGuard.risks(chats: [negative], descendants: [41: -1]), [])
            XCTAssertEqual(RelaunchWorkGuard.uncertain(chats: [negative], descendants: [41: -1]), [negative])
        }
    }

    func testBusyUnknownIsKnownWorkWithoutDoubleClassification() {
        for live in [false, true] {
            let busy = chat(busy: true, live: live, pid: nil)
            XCTAssertEqual(RelaunchWorkGuard.risks(chats: [busy], descendants: [:]), [busy])
            XCTAssertEqual(RelaunchWorkGuard.uncertain(chats: [busy], descendants: [:]), [])
        }
    }

    func testDetachExemptionAlsoExcludesUnknownIdleRows() {
        let detached = chat(agent: "claude", pid: nil, detach: true)
        XCTAssertEqual(RelaunchWorkGuard.risks(chats: [detached], descendants: [:]), [])
        XCTAssertEqual(RelaunchWorkGuard.uncertain(chats: [detached], descendants: [:]), [])
    }

    func testUncertainRowsPreserveExactInputOrderAndExcludeKnownWork() {
        let first = chat("first", agent: "claude", label: "Same caption")
        let knownZero = chat("safe", pid: 42)
        let second = chat("second", pid: 43, label: "Same caption")
        let busy = chat("busy", busy: true, pid: 44)
        let rows = [first, knownZero, second, busy]
        XCTAssertEqual(RelaunchWorkGuard.uncertain(chats: rows, descendants: [42: 0]), [first, second])
        XCTAssertEqual(RelaunchWorkGuard.risks(chats: rows, descendants: [42: 0]), [busy])
    }

    func testStoppedIdleChatWithoutPIDIsSafeOpposite() {
        let stopped = chat(agent: "claude", live: false, pid: nil)
        XCTAssertEqual(RelaunchWorkGuard.risks(chats: [stopped], descendants: [:]), [])
        XCTAssertEqual(RelaunchWorkGuard.uncertain(chats: [stopped], descendants: [:]), [])
    }

    func testRisksPreserveExactRowsAndInputOrder() {
        let first = chat("first", busy: true, label: "Same caption")
        let safe = chat("safe", pid: 42)
        let second = chat("second", agent: "claude", pid: 43, label: "Same caption")
        XCTAssertEqual(RelaunchWorkGuard.risks(chats: [first, safe, second],
                                             descendants: [41: 0, 42: 0, 43: 2]), [first, second])
        XCTAssertEqual(RelaunchWorkGuard.risks(chats: [], descendants: [:]), [])
    }

    func testLogOmitsCaptionAndRawIdentityCanaries() {
        let identity = "private-project\u{1}tab:7-canary-not-for-logs"
        let label = "TASK_CANARY /private/fixture/name approval text"
        let row = chat(identity, busy: true, label: label)
        let line = RelaunchWorkGuard.logLine(chat: row, descendants: [41: 2])
        XCTAssertFalse(line.contains(identity))
        XCTAssertFalse(line.contains("private-project"))
        XCTAssertFalse(line.contains(label))
        XCTAssertFalse(line.contains("TASK_CANARY"))
        XCTAssertTrue(line.contains("provider=codex kind=stop busy=1 live=1 descendants=2"))
        let renamed = chat(identity, busy: true, label: "Completely different caption")
        XCTAssertEqual(line, RelaunchWorkGuard.logLine(chat: renamed, descendants: [41: 2]))
    }

    func testLogPreservesUnknownAndBoundsUnrecognizedProvider() {
        let row = chat(agent: "PROVIDER_CANARY /private/fixture", pid: nil, detach: true)
        let line = RelaunchWorkGuard.logLine(chat: row, descendants: [:])
        XCTAssertTrue(line.contains("provider=unknown kind=detach busy=0 live=1 descendants=unknown"))
        XCTAssertFalse(line.contains("PROVIDER_CANARY"))
        XCTAssertEqual(line.split(separator: " ").count, 7)
    }
}

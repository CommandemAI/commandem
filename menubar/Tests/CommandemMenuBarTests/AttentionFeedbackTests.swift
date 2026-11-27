import XCTest
@testable import CommandemMenuBar

/// The owner's attention feedback: the pill action clears the flag at once and
/// hands the example to the Go recorder off the main thread; the turn action
/// records a missed ask and raises the flag locally. Pure value tests with an
/// injected runner, so no process is spawned.
@MainActor
final class AttentionFeedbackTests: XCTestCase {
    private let ask = "Which approach do you want me to take, A or B?"

    private func fixture() -> (markers: NeedsYouChatMarkers, all: [CommandemChat.ChatMessage], asking: CommandemChat.ChatMessage) {
        let asking = CommandemChat.ChatMessage(role: "assistant", text: "Two ways to fix it. \(ask)")
        let all = [CommandemChat.ChatMessage(role: "user", text: "fix it"), asking]
        let m = NeedsYouChatMarkers()
        m.requestBranch(project: "p", anchor: NeedsYouAnchor.lastAsk, excerpt: ask)
        return (m, all, asking)
    }

    private final class Receipt: @unchecked Sendable {
        let lock = NSLock()
        var args: [String] = [], stdin = "", path: String?, onMain: Bool? = nil
    }

    private func submit(_ req: AttentionFeedbackRequest, id: UUID, markers: NeedsYouChatMarkers) async -> Receipt {
        let receipt = Receipt()
        let done = expectation(description: "recorder ran")
        let feedback = AttentionFeedback()
        feedback.runner = { args, stdin, path in
            receipt.lock.withLock { receipt.args = args; receipt.stdin = stdin; receipt.path = path
                receipt.onMain = Thread.isMainThread }
            done.fulfill()
        }
        feedback.submit(req, messageID: id, commandemPath: "/bin/commandem", markers: markers)
        await fulfillment(of: [done], timeout: 5)
        return receipt
    }

    func testNotForMeClearsThePillAtOnceAndRecordsOffMain() async {
        let (markers, all, asking) = fixture()
        XCTAssertEqual(markers.visibleMessage(for: "p", in: all), asking.id, "precondition: the pill is on the asking turn")
        let req = AttentionFeedbackRequest(label: .falseFlag, turnID: asking.id.uuidString, agent: "claude",
                                           project: "p", privacy: "standard", text: asking.text)
        let receipt = Receipt()
        let gate = DispatchSemaphore(value: 0)
        let done = expectation(description: "recorder ran")
        let feedback = AttentionFeedback()
        feedback.runner = { args, stdin, path in
            gate.wait() // held until the main actor has been checked: proves the clear does not wait on Go
            receipt.lock.withLock { receipt.args = args; receipt.stdin = stdin; receipt.onMain = Thread.isMainThread }
            done.fulfill()
        }
        feedback.submit(req, messageID: asking.id, commandemPath: "/bin/commandem", markers: markers)
        XCTAssertNil(markers.visibleMessage(for: "p", in: all), "cleared locally while the recorder has not returned")
        gate.signal()
        await fulfillment(of: [done], timeout: 5)
        XCTAssertEqual(receipt.onMain, false, "the Go recorder must not run on the main thread")
        XCTAssertEqual(receipt.args.prefix(4), ["attention-feedback", "record", "--label", "false_flag"])
        XCTAssertTrue(receipt.args.contains("--text-stdin"))
        XCTAssertEqual(receipt.stdin, asking.text)
        XCTAssertFalse(receipt.args.contains(asking.text), "the text never goes on argv")
    }

    func testPrivateChatsSendNoText() async {
        let (markers, _, asking) = fixture()
        for mode in [PrivacyMode.incognito, .strict] {
            let req = AttentionFeedbackRequest(label: .falseFlag, turnID: "t", agent: "claude",
                                               project: "p", privacy: mode.rawValue, text: asking.text)
            let r = await submit(req, id: asking.id, markers: markers)
            XCTAssertEqual(r.stdin, "", "\(mode.rawValue) must not send message text")
            XCTAssertTrue(r.args.contains(mode.rawValue))
        }
    }

    func testShouldHaveFlaggedMeRaisesTheFlagAndRecordsAMissedAsk() async {
        let (markers, all, _) = fixture()
        let quiet = CommandemChat.ChatMessage(role: "assistant", text: "I can ship now or wait for review.")
        let msgs = all + [quiet]
        markers.acknowledge(turn: all[1].id)
        XCTAssertNil(markers.visibleMessage(for: "p", in: msgs))
        let req = AttentionFeedbackRequest(label: .missedAsk, turnID: quiet.id.uuidString, agent: "codex",
                                           project: "p", privacy: "standard", text: quiet.text)
        let r = await submit(req, id: quiet.id, markers: markers)
        XCTAssertEqual(markers.visibleMessage(for: "p", in: msgs), quiet.id)
        XCTAssertTrue(r.args.contains("missed_ask"))
        XCTAssertTrue(r.args.contains("codex"))
    }

    func testAcknowledgementIsPerTurnNotPerProject() {
        let (markers, all, asking) = fixture()
        markers.acknowledge(turn: UUID())
        XCTAssertEqual(markers.visibleMessage(for: "p", in: all), asking.id)
    }
}

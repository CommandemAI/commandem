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
        var item = NeedsYouItem(id: "asked:p", kind: .stalled, project: "p", reason: "Waiting on you")
        item.anchor = NeedsYouAnchor.lastAsk
        item.askExcerpt = ask
        item.reasonKind = "waiting_on_you"
        m.reconcile(items: [item])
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

    // MARK: Persistence across a relaunch

    func testTurnKeyIsStableWhenMessageUUIDsAreRegenerated() {
        let a = CommandemChat.ChatMessage(role: "assistant", text: "Two ways to fix it. \(ask)")
        let b = CommandemChat.ChatMessage(role: "assistant", text: "Two ways to fix it.   \(ask)")
        XCTAssertNotEqual(a.id, b.id)
        XCTAssertEqual(NeedsYouChatMarkers.turnKey(session: "s1", message: a),
                       NeedsYouChatMarkers.turnKey(session: "s1", message: b),
                       "a reloaded chat gives new UUIDs but the same turn")
        XCTAssertNotEqual(NeedsYouChatMarkers.turnKey(session: "s1", message: a),
                          NeedsYouChatMarkers.turnKey(session: "s2", message: a), "keyed by session too")
    }

    func testNotForMeSurvivesARelaunch() async {
        // Launch 1: the owner dismisses; the request carries the stable key.
        let (m1, all1, asking1) = fixture()
        let key = NeedsYouChatMarkers.turnKey(session: "sess", message: asking1)
        let req = AttentionFeedbackRequest(label: .falseFlag, turnID: key, agent: "claude",
                                           project: "p", privacy: "standard", text: asking1.text)
        let r = await submit(req, id: asking1.id, markers: m1)
        XCTAssertTrue(r.args.contains(key))
        XCTAssertNil(m1.visibleMessage(for: "p", session: "sess", in: all1))

        // Launch 2: fresh markers and regenerated message ids; the Go corpus replays the key.
        let (m2, all2, asking2) = fixture()
        XCTAssertNotEqual(asking1.id, asking2.id)
        XCTAssertEqual(m2.visibleMessage(for: "p", session: "sess", in: all2), asking2.id, "precondition: pill back before load")
        let json = "{\"acknowledged\":[\"\(key)\"]}"
        let feedback = AttentionFeedback()
        let loaded = expectation(description: "acks read")
        feedback.reader = { args, _ in
            XCTAssertEqual(args, ["attention-feedback", "acks", "--json"])
            return json
        }
        feedback.loadAcknowledged(commandemPath: "/bin/commandem", markers: m2)
        // The load hops to the main actor to publish; poll the main actor, never block it.
        for _ in 0..<100 where m2.persistedKeys.isEmpty { try? await Task.sleep(nanoseconds: 20_000_000) }
        loaded.fulfill(); await fulfillment(of: [loaded], timeout: 1)
        XCTAssertNil(m2.visibleMessage(for: "p", session: "sess", in: all2), "the dismissal survived the relaunch")
        XCTAssertEqual(m2.visibleMessage(for: "p", session: "other", in: all2), asking2.id, "another session's turn is unaffected")
    }

    func testParseAcknowledgedReadsKeysAndTreatsAnEmptyCorpusAsEmpty() throws {
        XCTAssertEqual(try AttentionFeedback.readAcknowledged("{\"acknowledged\":[\"a\",\"b\"]}").get(), ["a", "b"])
        XCTAssertEqual(try AttentionFeedback.readAcknowledged("{}").get(), [], "no key is a real, empty corpus")
        XCTAssertEqual(try AttentionFeedback.readAcknowledged("{\"acknowledged\":[]}").get(), [])
    }

    /// Audit 2026-12-03 (Mac source review item 4): a failed or garbled read used to
    /// parse to [], so every "Not for me" dismissal silently came back as a pill.
    func testAFailedReadIsAFailureNotAnEmptyList() {
        for bad in ["not json", "", "{\"acknowledged\":\"oops\"}"] {
            if case .success(let keys) = AttentionFeedback.readAcknowledged(bad) {
                XCTFail("\(bad.debugDescription) read as success with \(keys)")
            }
        }
    }

    func testAFailedReadKeepsTheLastGoodDismissalsAndSaysSo() async {
        let (m, all, asking) = fixture()
        let key = NeedsYouChatMarkers.turnKey(session: "sess", message: asking)
        m.loadPersisted([key])
        XCTAssertNil(m.visibleMessage(for: "p", session: "sess", in: all), "precondition: dismissed")
        let feedback = AttentionFeedback()
        feedback.reader = { _, _ in "commandem: attention-feedback: not available" }
        var told: [String] = []
        feedback.loadAcknowledged(commandemPath: "/bin/commandem", markers: m, onFailure: { told.append($0) })
        for _ in 0..<100 where m.persistedReadFailure == nil { try? await Task.sleep(nanoseconds: 20_000_000) }
        XCTAssertNotNil(m.persistedReadFailure, "the failure is recorded, not read as no dismissals")
        XCTAssertEqual(told.count, 1)
        XCTAssertFalse(told.first?.contains("\u{2014}") ?? true)
        XCTAssertNil(m.visibleMessage(for: "p", session: "sess", in: all), "last good dismissals stay in force")
        // A later good read clears the failure.
        feedback.reader = { _, _ in "{\"acknowledged\":[\"\(key)\"]}" }
        feedback.loadAcknowledged(commandemPath: "/bin/commandem", markers: m)
        for _ in 0..<100 where m.persistedReadFailure != nil { try? await Task.sleep(nanoseconds: 20_000_000) }
        XCTAssertNil(m.persistedReadFailure)
    }
}

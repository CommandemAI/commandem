import XCTest
@testable import CommandemMenuBar

/// Lookout wake delivery (Mission m-dba62cfd, slice S8): each wake once, never
/// while paused or switched off, one retry then undelivered, ack only after the
/// chat accepted, polling off the main thread.
@MainActor
final class AdmiralWakeDelivererTests: XCTestCase {
    /// A stand-in for the Go verbs over a tiny in-memory state.
    final class FakeVerbs: @unchecked Sendable {
        private let lock = NSLock()
        private var _on = true, _state = "watching", _delivered = 0, _wakes: [Int] = [], _calls: [[String]] = []
        private var _ackFails = false, _offMain = true
        var on: Bool { get { lock.withLock { _on } } set { lock.withLock { _on = newValue } } }
        var state: String { get { lock.withLock { _state } } set { lock.withLock { _state = newValue } } }
        var delivered: Int { lock.withLock { _delivered } }
        var calls: [[String]] { lock.withLock { _calls } }
        var ranOnMain: Bool { lock.withLock { !_offMain } }
        var ackFails: Bool { get { lock.withLock { _ackFails } } set { lock.withLock { _ackFails = newValue } } }
        func addWake(_ seq: Int) { lock.withLock { _wakes.append(seq) } }

        func run(_ args: [String]) -> CommandemExec.Result {
            lock.lock(); defer { lock.unlock() }
            if Thread.isMainThread { _offMain = false }
            _calls.append(args)
            func ok(_ s: String) -> CommandemExec.Result { .init(ok: true, output: s, stderr: "", exitCode: 0) }
            switch args.dropFirst().first {
            case "deliver" where args.last == "--json":
                return ok(#"{"admiral_deliver":{"on":\#(_on),"state":"\#(_state)","seq":\#(_wakes.max() ?? 0),"delivered_seq":\#(_delivered)}}"#)
            case "deliver":
                _on = args.last == "on"
                return ok("{}")
            case "wakes":
                let since = Int(args.last ?? "0") ?? 0
                let items = _wakes.filter { $0 > since }.sorted().map {
                    #"{"seq":\#($0),"escalations":[{"id":"e\#($0)","trigger":"T3","level":2,"project":"Pathem","subject":"Lane \#($0) stalled","evidence":"no beat","since":"x","source_ref":"squadron:s"}],"coalesced":1}"#
                }
                return ok(#"{"wakes":[\#(items.joined(separator: ","))]}"#)
            case "ack":
                if _ackFails { return .init(ok: false, output: "", stderr: "commandem: disk full", exitCode: 1) }
                _delivered = max(_delivered, Int(args.last ?? "0") ?? 0)
                return ok("{}")
            default:
                return .init(ok: false, output: "", stderr: "bad", exitCode: 2)
            }
        }
    }

    final class Sink: @unchecked Sendable {
        var texts: [String] = []
        var outcomes: [AdmiralSendOutcome] = []   // consumed in order; empty means accepted
        var opened = 0
    }

    private func make(_ verbs: FakeVerbs, _ sink: Sink) -> AdmiralWakeDeliverer {
        AdmiralWakeDeliverer(
            runner: { args in verbs.run(args) },
            send: { text, _ in
                sink.texts.append(text)
                return sink.outcomes.isEmpty ? .accepted : sink.outcomes.removeFirst()
            },
            openTab: { sink.opened += 1 },
            retryDelay: .milliseconds(1), pollInterval: .seconds(60))
    }

    func testDeliversEachNewWakeOnceAndAcks() async {
        let v = FakeVerbs(), s = Sink(), d = make(v, s)
        v.addWake(1); v.addWake(2)
        let n = await d.pollOnce()
        XCTAssertEqual(n, 2)
        XCTAssertEqual(s.texts.count, 2)
        XCTAssertTrue(s.texts[0].hasPrefix("@Admiral Lookout wake #1: 1 open escalation."))
        XCTAssertTrue(s.texts[1].contains("wake #2"))
        XCTAssertEqual(v.delivered, 2)
        let again = await d.pollOnce()
        XCTAssertEqual(again, 0)
        XCTAssertEqual(s.texts.count, 2, "a delivered wake is never sent twice")
        v.addWake(3)
        _ = await d.pollOnce()
        XCTAssertEqual(s.texts.count, 3)
    }

    func testRelaunchDoesNotRedeliver() async {
        let v = FakeVerbs(), s = Sink()
        v.addWake(1)
        _ = await make(v, s).pollOnce()
        let relaunched = make(v, Sink())  // a new process: only the Go cursor survives
        let sink2 = Sink()
        let d2 = make(v, sink2)
        _ = relaunched
        let r1 = await d2.pollOnce()
        XCTAssertEqual(r1, 0)
        XCTAssertTrue(sink2.texts.isEmpty)
    }

    func testPausedAndSwitchedOffDeliverNothing() async {
        let v = FakeVerbs(), s = Sink(), d = make(v, s)
        v.addWake(1)
        v.state = "paused"
        let r2 = await d.pollOnce()
        XCTAssertEqual(r2, 0)
        v.state = "watching"; v.on = false
        let r3 = await d.pollOnce()
        XCTAssertEqual(r3, 0)
        XCTAssertFalse(d.deliverOn)
        XCTAssertTrue(s.texts.isEmpty)
        XCTAssertEqual(v.delivered, 0)
        v.on = true
        let r4 = await d.pollOnce()
        XCTAssertEqual(r4, 1, "wakes kept waiting while off are delivered when it is on again")
    }

    func testFailureOpensTabRetriesOnceThenMarksUndelivered() async {
        let v = FakeVerbs(), s = Sink(), d = make(v, s)
        v.addWake(1)
        s.outcomes = [.failed("not running"), .failed("still not running")]
        let r5 = await d.pollOnce()
        XCTAssertEqual(r5, 0)
        XCTAssertEqual(s.texts.count, 2, "one send plus exactly one retry")
        XCTAssertEqual(s.opened, 1)
        XCTAssertEqual(d.undelivered, .init(seq: 1, reason: "still not running"))
        XCTAssertEqual(v.delivered, 0, "never acked without acceptance")
        XCTAssertFalse(v.calls.contains { $0.contains("ack") })
        // The next poll tries again and clears the mark on success.
        let r6 = await d.pollOnce()
        XCTAssertEqual(r6, 1)
        XCTAssertNil(d.undelivered)
        XCTAssertEqual(v.delivered, 1)
    }

    func testRetrySucceedsAfterOpeningTheTab() async {
        let v = FakeVerbs(), s = Sink(), d = make(v, s)
        v.addWake(1)
        s.outcomes = [.failed("not running")]
        let r7 = await d.pollOnce()
        XCTAssertEqual(r7, 1)
        XCTAssertEqual(s.opened, 1)
        XCTAssertNil(d.undelivered)
    }

    func testFailedAckDoesNotResendTheMessage() async {
        let v = FakeVerbs(), s = Sink(), d = make(v, s)
        v.addWake(1)
        v.ackFails = true
        let r8 = await d.pollOnce()
        XCTAssertEqual(r8, 0)
        XCTAssertNotNil(d.undelivered)
        v.ackFails = false
        let r9 = await d.pollOnce()
        XCTAssertEqual(r9, 1)
        XCTAssertEqual(s.texts.count, 1, "sent once; only the ack was retried")
        XCTAssertEqual(v.delivered, 1)
    }

    func testPollingRunsOffTheMainThread() async {
        let v = FakeVerbs(), s = Sink(), d = make(v, s)
        v.addWake(1)
        _ = await d.pollOnce()
        XCTAssertFalse(v.ranOnMain)
    }

    func testToggleGoesThroughTheVerb() async {
        let v = FakeVerbs(), d = make(v, Sink())
        await d.setDeliver(false)
        XCTAssertFalse(v.on)
        XCTAssertFalse(d.deliverOn)
        XCTAssertEqual(v.calls.last, ["admiral", "deliver", "off"])
    }

    func testToggleRefusalSnapsBackAndSaysWhy() async {
        let d = AdmiralWakeDeliverer(runner: { _ in .init(ok: false, output: "", stderr: "commandem: admiral deliver is refused inside an unattended agent run or a plugin\n", exitCode: 1) })
        await d.setDeliver(false)
        XCTAssertTrue(d.deliverOn)
        XCTAssertEqual(d.controlError, "commandem: admiral deliver is refused inside an unattended agent run or a plugin")
    }

    func testMessageFormat() {
        let w = AdmiralWake(seq: 12, escalations: [], coalesced: 0)
        XCTAssertTrue(AdmiralWakeMessage.text(for: w).hasPrefix("@Admiral Lookout wake #12"))
        let e = AdmiralEscalation(id: "i", trigger: "T1", level: 1, project: "P", subject: "s", evidence: "ev", since: "", sourceRef: "")
        let t = AdmiralWakeMessage.text(for: AdmiralWake(seq: 3, escalations: [e, e], coalesced: 2))
        XCTAssertTrue(t.hasPrefix("@Admiral Lookout wake #3: 2 open escalations. Propose an action"))
        XCTAssertTrue(t.contains("1. [T1 L1] P: s"))
        // The summon parse that routes it to the super binding.
        XCTAssertNotNil(CommanderSummon.parse(t, agentName: AdmiralBranding.name))
    }
}

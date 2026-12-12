import XCTest
@testable import CommandemMenuBar

/// Owner steps through the Admiral (Mission m-e35424b8): the app posts the
/// message Go returned, records it, never posts twice, and the card says
/// "Resolve with Admiral".
@MainActor
final class AdmiralStepsTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!
    private var oldDefaults: UserDefaults?

    override func setUp() async throws {
        suite = "admiral-steps-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        oldDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
    }

    override func tearDown() async throws {
        TestPrefsOverride.active = oldDefaults
        defaults.removePersistentDomain(forName: suite)
    }

    final class Verbs: @unchecked Sendable {
        private let lock = NSLock()
        private var _calls: [[String]] = []
        private var _askedFailures = 0
        private var _asked = false
        private var _registerFailures = 0
        var registerFailures: Int { get { lock.withLock { _registerFailures } } set { lock.withLock { _registerFailures = newValue } } }
        var calls: [[String]] { lock.withLock { _calls } }
        var askedFailures: Int { get { lock.withLock { _askedFailures } } set { lock.withLock { _askedFailures = newValue } } }

        func run(_ args: [String]) -> CommandemExec.Result {
            lock.lock(); defer { lock.unlock() }
            _calls.append(args)
            func ok(_ s: String) -> CommandemExec.Result { .init(ok: true, output: s, stderr: "", exitCode: 0) }
            switch args.dropFirst().first {
            case "steps":
                let status = _asked ? "asked" : "pending"
                let next = _asked ? "" : "alpha:m-1:t-1"
                return ok(#"{"admiral_steps":{"count":1,"awaiting":\#(_asked ? 1 : 0),"next_id":"\#(next)","steps":[{"id":"alpha:m-1:t-1","project":"alpha","task_id":"t-1","title":"Pick","kind":"decision","status":"\#(status)","age":"1h","options":["A","B"],"message":"@Admiral [commandem owner step t-1] Owner step from alpha: Pick"}]}}"#)
            case "asked":
                if _askedFailures > 0 { _askedFailures -= 1; return .init(ok: false, output: "", stderr: "not in the transcript yet", exitCode: 1) }
                _asked = true
                return ok(#"{"admiral_asked":{}}"#)
            case "register":
                if _registerFailures > 0 { _registerFailures -= 1; return .init(ok: false, output: "", stderr: "not in the ledger yet", exitCode: 1) }
                return ok("{}")
            case "owner-steps":
                return ok("{}")
            default:
                return .init(ok: false, output: "", stderr: "bad", exitCode: 2)
            }
        }
    }

    final class Sink: @unchecked Sendable { var texts: [String] = [] }

    private func make(_ v: Verbs, _ sink: Sink, address: String? = "claude@00000000-0000-4000-8000-000000000001",
                      idle: @escaping @MainActor () -> Bool = { true }) -> AdmiralStepsStore {
        AdmiralStepsStore(runner: { args in v.run(args) },
                          send: { text in sink.texts.append(text); return .accepted },
                          chatAddress: { address }, chatIdle: idle, recordRetries: 3, recordDelay: .milliseconds(1), pollInterval: .seconds(60))
    }

    func testPostsTheNextStepOnceRecordsItAndWaitsForTheAnswer() async {
        let v = Verbs(), sink = Sink()
        let s = make(v, sink)
        _ = await s.pollOnce()
        XCTAssertEqual(sink.texts, ["@Admiral [commandem owner step t-1] Owner step from alpha: Pick"])
        XCTAssertTrue(v.calls.contains(["admiral", "asked", "t-1", "--anchor", "latest", "--chat", "claude@00000000-0000-4000-8000-000000000001"]))
        _ = await s.pollOnce()
        XCTAssertEqual(sink.texts.count, 1, "an asked step is never posted again; the queue holds until it is answered")
        XCTAssertEqual(s.queue.rows.first?.status, "asked")
        XCTAssertEqual(v.calls.filter { $0.dropFirst().first == "register" }.count, 1, "the name is registered once per chat address")
    }

    /// 2026-11-27: a step posted while the Admiral ran a tool was embedded in a
    /// tool result, never recorded, and blocked the queue. A busy chat defers;
    /// the post goes out when the chat is idle.
    func testABusyAdmiralChatDefersThePostAndItGoesOutOnIdle() async {
        let v = Verbs(), sink = Sink()
        var idle = false
        let s = make(v, sink, idle: { idle })
        _ = await s.pollOnce()
        XCTAssertTrue(sink.texts.isEmpty, "nothing is posted while the Admiral is mid-turn")
        XCTAssertTrue(s.deferredForBusy)
        XCTAssertFalse(v.calls.contains { $0.dropFirst().first == "asked" })
        _ = await s.pollOnce()
        XCTAssertTrue(sink.texts.isEmpty, "still busy, still deferred")
        idle = true
        _ = await s.pollOnce()
        XCTAssertEqual(sink.texts.count, 1, "the post goes out once the chat is idle")
        XCTAssertFalse(s.deferredForBusy)
        XCTAssertEqual(s.queue.rows.first?.status, "asked")
    }

    func testARecordThatLagsIsRetriedWithoutRepostingTheStep() async {
        let v = Verbs(), sink = Sink()
        v.askedFailures = 3
        let s = make(v, sink)
        _ = await s.pollOnce()
        XCTAssertEqual(sink.texts.count, 1)
        XCTAssertNotNil(s.failure)
        _ = await s.pollOnce()
        XCTAssertEqual(sink.texts.count, 1, "the post is not repeated while only its record is missing")
        XCTAssertEqual(s.queue.rows.first?.status, "asked")
    }

    /// 2026-11-28: a post that could never be recorded held the queue in memory
    /// for the whole launch (and Go named it next again after a relaunch, so it
    /// was posted again). Past the give-up the store stops holding and never
    /// reposts it.
    func testAPostThatCannotBeRecordedStopsHoldingTheQueueAndIsNotReposted() async {
        let v = Verbs(), sink = Sink()
        v.askedFailures = 1000
        let s = make(v, sink)
        s.recordGiveUp = .zero
        _ = await s.pollOnce()
        XCTAssertEqual(sink.texts.count, 1)
        _ = await s.pollOnce()
        _ = await s.pollOnce()
        XCTAssertEqual(sink.texts.count, 1, "an abandoned post is never repeated")
        XCTAssertTrue(s.failure?.contains("could not be recorded") == true, "the skip is visible: \(s.failure ?? "nil")")
    }

    /// 2026-11-28 13:02: Ledger Sync t-22966361 was posted again after the relaunch
    /// because the "never repost" set lived only in memory. A new store (the
    /// relaunch) over the same preferences must not post a step that was posted.
    func testAPostedStepIsNotRepostedAfterARelaunch() async {
        let v = Verbs(), sink = Sink()
        v.askedFailures = 1000
        let first = make(v, sink)
        first.recordGiveUp = .zero
        _ = await first.pollOnce()
        XCTAssertEqual(sink.texts.count, 1)
        let relaunched = make(v, sink)
        _ = await relaunched.pollOnce()
        _ = await relaunched.pollOnce()
        XCTAssertEqual(sink.texts.count, 1, "a relaunch must not repost a step whose record never landed")
    }

    func testTheNeverRepostSetForgetsAStepOnceItLeavesTheQueue() async {
        defaults.set(["gone:m-9:t-9"], forKey: AdmiralStepsStore.neverRepostKey)
        let v = Verbs(), sink = Sink()
        let s = make(v, sink)
        _ = await s.pollOnce()
        XCTAssertEqual(defaults.stringArray(forKey: AdmiralStepsStore.neverRepostKey) ?? [], [] ,
                       "ids no longer in the queue are pruned")
    }

    /// The name is registered again when a try fails (the ledger row can trail
    /// the address right after a relaunch), a few times, then not every poll.
    func testAFailedNameRegistrationIsRetriedAFewTimesThenStops() async {
        let v = Verbs(), sink = Sink()
        v.registerFailures = 1
        let s = make(v, sink)
        _ = await s.pollOnce()
        _ = await s.pollOnce()
        XCTAssertEqual(v.calls.filter { $0.dropFirst().first == "register" }.count, 2, "retried once, then bound")
        _ = await s.pollOnce()
        XCTAssertEqual(v.calls.filter { $0.dropFirst().first == "register" }.count, 2, "no more tries once bound")
    }

    private let rawLedger = "commandem: the address must identify one unique tab with project and full preference key in the lane ledger; no name was changed."

    /// Red first: three failures used to leave the name unregistered for good.
    func testRegistrationKeepsRetryingWithBackoffAndNeverOncePerPollTwice() async {
        let v = Verbs()
        v.registerFailures = 100
        let s = make(v, Sink())
        for _ in 0..<30 { _ = await s.pollOnce() }
        let n = v.calls.filter { $0.dropFirst().first == "register" }.count
        XCTAssertGreaterThan(n, 3, "still retrying after three failures")
        XCTAssertLessThan(n, 15, "backoff, not every poll")
        v.registerFailures = 0
        for _ in 0..<10 { _ = await s.pollOnce() }
        XCTAssertNil(s.failure, "a later success clears the register failure")
        let after = v.calls.filter { $0.dropFirst().first == "register" }.count
        for _ in 0..<5 { _ = await s.pollOnce() }
        XCTAssertEqual(v.calls.filter { $0.dropFirst().first == "register" }.count, after, "registered: no more tries")
    }

    func testRegisterRefusalsShowPlainTextNeverTheRawCLILine() async {
        let s = AdmiralStepsStore(
            runner: { args in
                args.dropFirst().first == "register"
                    ? .init(ok: false, output: "", stderr: self.rawLedger, exitCode: 1)
                    : .init(ok: false, output: "", stderr: "bad", exitCode: 2) },
            chatAddress: { "claude@00000000-0000-4000-8000-000000000001" }, pollInterval: .seconds(60))
        _ = await s.pollOnce()
        let f = s.failure ?? ""
        XCTAssertFalse(f.contains("commandem:"), f)
        XCTAssertFalse(f.contains("ledger"), f)
        XCTAssertTrue(f.contains("not registered yet"), f)
        XCTAssertEqual(AdmiralStepsStore.registerFailureText("commandem: register @admiral: name held by tab:3"),
                       "The name @admiral is held by another tab. Free it there, then it registers here.")
        XCTAssertFalse(f.contains("\u{2014}"))
    }

    func testAStrandedRowSaysItWasSkipped() {
        let json = #"{"admiral_steps":{"count":1,"awaiting":0,"next_id":"","steps":[{"id":"a:m:t","project":"a","task_id":"t","title":"Pick","kind":"task","status":"pending","stranded":"posted 12m0s ago but never recorded as asked"}]}}"#
        let q = AdmiralStepsDecode.queue(.init(ok: true, output: json, stderr: "", exitCode: 0))
        XCTAssertEqual(q?.rows.first?.stranded.isEmpty, false)
        XCTAssertEqual(q.map { AdmiralStepsText.statusLine($0.rows[0]) }, "Posted, not recorded; skipped for now")
    }

    func testStaleAndIncompleteRowsShowTheirReasons() {
        let json = #"{"admiral_steps":{"count":2,"awaiting":0,"next_id":"","steps":[{"id":"a:m:t1","project":"a","task_id":"t1","title":"Old","kind":"task","status":"pending","stale":"stale, not auto-asked: filed 20 days ago (older than 14 days)"},{"id":"a:m:t2","project":"a","task_id":"t2","title":"Empty","kind":"decision","status":"pending","incomplete":"no options and no note; held back (returned 2 of 2 times)"}]}}"#
        let q = AdmiralStepsDecode.queue(.init(ok: true, output: json, stderr: "", exitCode: 0))
        XCTAssertEqual(q?.rows[0].stale, "stale, not auto-asked: filed 20 days ago (older than 14 days)")
        XCTAssertEqual(q.map { AdmiralStepsText.statusLine($0.rows[0]) }, "Stale, not auto-asked: filed 20 days ago (older than 14 days)")
        XCTAssertEqual(q.map { AdmiralStepsText.statusLine($0.rows[1]) }, "Held back: no options and no note; held back (returned 2 of 2 times)")
        let all = AdmiralStepsSnapshotFixture.reasonsQueue.rows.map { AdmiralStepsText.statusLine($0) }.joined()
        XCTAssertFalse(all.contains("\u{2014}"))
        XCTAssertTrue(all.contains("Stale") && all.contains("Held back"))
    }

    func testNothingIsPostedWithoutAnAdmiralChat() async {
        let v = Verbs(), sink = Sink()
        let s = make(v, sink, address: nil)
        _ = await s.pollOnce()
        XCTAssertTrue(sink.texts.isEmpty)
        XCTAssertEqual(s.queue.count, 1)
    }

    func testAnsweredTaskStepOffersOneTapConfirmation() async {
        let v = Verbs(), sink = Sink()
        let s = make(v, sink)
        let row = AdmiralStepRow(id: "alpha:m-1:t-9", project: "alpha", taskID: "t-9", title: "Sign in", kind: "task",
                                 status: "answered", age: "", options: [], message: "")
        let q = AdmiralStepQueue(count: 1, awaiting: 0, nextID: "", rows: [row])
        XCTAssertEqual(AdmiralStepsText.confirmable(q), [row])
        XCTAssertEqual(AdmiralStepsText.statusLine(row), "Answered, confirm done?")
        s.setQueueForPreview(q)
        await s.confirmDone(row)
        XCTAssertTrue(v.calls.contains(["owner-steps", "alpha", "--done", "t-9"]))
        // a decision is closed by the reply itself and offers nothing to confirm
        var d = row
        d = AdmiralStepRow(id: d.id, project: d.project, taskID: d.taskID, title: d.title, kind: "decision", status: "answered", age: "", options: [], message: "")
        XCTAssertTrue(AdmiralStepsText.confirmable(AdmiralStepQueue(count: 1, awaiting: 0, nextID: "", rows: [d])).isEmpty)
    }

    func testDecodeRejectsAnotherShapeAndKeepsOrder() {
        XCTAssertNil(AdmiralStepsDecode.queue(.init(ok: true, output: #"{"other":{}}"#, stderr: "", exitCode: 0)))
        XCTAssertNil(AdmiralStepsDecode.queue(.init(ok: false, output: "", stderr: "x", exitCode: 1)))
        let q = AdmiralStepsDecode.queue(Verbs().run(["commandem", "steps"]))
        XCTAssertEqual(q?.nextID, "alpha:m-1:t-1")
        XCTAssertEqual(q?.rows.first?.options, ["A", "B"])
    }

    func testCopyHasNoEmDashAndHeaderCounts() {
        let q = AdmiralStepsSnapshotFixture.queue
        XCTAssertEqual(AdmiralStepsText.header(q), "Your steps: 3 waiting")
        let all = String(AdmiralStepsText.document(q).characters) + AdmiralStepsText.header(q)
        XCTAssertFalse(all.contains("\u{2014}"))
        XCTAssertTrue(all.contains("Nimbus: Pick the storage backend"))
    }

    // MARK: - Resolve with Admiral posts the clicked step

    private static let twoRows = #"{"admiral_steps":{"count":3,"awaiting":0,"next_id":"alpha:m-1:t-1","steps":[{"id":"alpha:m-1:t-1","project":"alpha","task_id":"t-1","title":"Old","kind":"decision","status":"pending","message":"OLD POST"},{"id":"beta:m-2:t-2","project":"beta","task_id":"t-2","title":"Clicked","kind":"decision","status":"pending","message":"CLICKED POST"},{"id":"beta:m-2:t-3","project":"beta","task_id":"t-3","title":"Asked","kind":"decision","status":"asked","unpostable":"Step not postable: it was already asked in the Admiral chat. Reply there.","message":"X"}]}}"#

    private func resolveStore(_ sink: Sink, json: String, idle: Bool = true, address: String? = "claude@00000000-0000-4000-8000-000000000001") -> AdmiralStepsStore {
        AdmiralStepsStore(runner: { args in
            .init(ok: true, output: args.dropFirst().first == "steps" ? json : "{}", stderr: "", exitCode: 0)
        }, send: { text in sink.texts.append(text); return .accepted },
           chatAddress: { address }, chatIdle: { idle }, recordRetries: 1, recordDelay: .milliseconds(1), pollInterval: .seconds(60))
    }

    func testResolvePostsTheClickedStepNotTheOldest() async {
        let sink = Sink()
        let s = resolveStore(sink, json: Self.twoRows)
        let r = await s.resolve(project: "beta", taskID: "t-2")
        XCTAssertEqual(r, .posted)
        XCTAssertEqual(sink.texts, ["CLICKED POST"])
    }

    /// Rows carry Go's real message shape (marker with the step id, project,
    /// title). Clicking the second step must post text that names the second.
    private static let namedRows = #"{"admiral_steps":{"count":2,"awaiting":0,"next_id":"alpha:m-1:t-1","steps":[{"id":"alpha:m-1:t-1","project":"alpha","task_id":"t-1","title":"Pick the store","kind":"decision","status":"pending","message":"[commandem owner step t-1] Owner step from alpha: Pick the store"},{"id":"beta:m-2:t-2","project":"beta","task_id":"t-2","title":"Approve the release","kind":"decision","status":"pending","message":"[commandem owner step t-2] Owner step from beta: Approve the release"}]}}"#

    func testResolvePostedTextNamesTheClickedStep() async {
        let sink = Sink()
        let r = await resolveStore(sink, json: Self.namedRows).resolve(project: "beta", taskID: "t-2")
        XCTAssertEqual(r, .posted)
        XCTAssertEqual(sink.texts.count, 1)
        let text = sink.texts.first ?? ""
        for want in ["t-2", "beta", "Approve the release"] { XCTAssertTrue(text.contains(want), "post lacks \(want): \(text)") }
        for other in ["t-1", "alpha", "Pick the store"] { XCTAssertFalse(text.contains(other), "post names the other step (\(other)): \(text)") }
    }

    func testResolveSaysWhyItCannotPost() async {
        let sink = Sink()
        let asked = await resolveStore(sink, json: Self.twoRows).resolve(project: "beta", taskID: "t-3")
        XCTAssertEqual(asked, .refused("Step not postable: it was already asked in the Admiral chat. Reply there."))
        let gone = await resolveStore(sink, json: Self.twoRows).resolve(project: "beta", taskID: "t-9")
        XCTAssertEqual(gone, .refused("Nothing to post: that step is no longer waiting."))
        let none = await resolveStore(sink, json: #"{"admiral_steps":{"count":0,"awaiting":0,"next_id":"","steps":[]}}"#).resolve(project: "beta", taskID: "t-2")
        XCTAssertEqual(none, .refused("Nothing to post: no owner steps are waiting."))
        guard case .refused(let busy) = await resolveStore(sink, json: Self.twoRows, idle: false).resolve(project: "beta", taskID: "t-2") else {
            return XCTFail("a mid-turn Admiral must refuse")
        }
        XCTAssertTrue(busy.hasPrefix("Admiral busy"), busy)
        XCTAssertTrue(sink.texts.isEmpty, "nothing is posted on a refusal")
    }
}

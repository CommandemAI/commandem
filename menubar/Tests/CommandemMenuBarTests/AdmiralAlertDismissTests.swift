import XCTest
@testable import CommandemMenuBar

/// Dismiss must remove the Admiral alert card (owner 2026-12-08: "The card
/// never went away when I clicked"). Go took the dismiss, but the refresh after
/// it was dropped while the 20s poll was in flight, and that poll then
/// published its snapshot from before the dismiss.
@MainActor
final class AdmiralAlertDismissTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!
    private var oldDefaults: UserDefaults?

    override func setUp() async throws {
        suite = "admiral-alert-dismiss-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        oldDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
    }

    override func tearDown() async throws {
        TestPrefsOverride.active = oldDefaults
        defaults.removePersistentDomain(forName: suite)
    }

    /// Fake Go: `admiral steps --json` lists alert a:1 until a dismiss lands.
    /// With `holdNextSteps`, the next steps read is captured before the
    /// dismiss and held until `release()`, like a poll mid-await.
    final class FakeGo: @unchecked Sendable {
        private let lock = NSLock()
        private var dismissed = false
        private var held: CheckedContinuation<Void, Never>?
        private var holdNext = false
        private(set) var dismissOK = true
        var heldArrived: Bool { lock.withLock { held != nil } }

        init(holdNextSteps: Bool, dismissOK: Bool = true) {
            holdNext = holdNextSteps
            self.dismissOK = dismissOK
        }

        func release() {
            let c = lock.withLock { () -> CheckedContinuation<Void, Never>? in let c = held; held = nil; return c }
            c?.resume()
        }

        static func steps(alert: Bool) -> String {
            let alerts = alert ? #"[{"id":"a:1","title":"Lane stalled"}]"# : "[]"
            return #"{"admiral_steps":{"count":0,"awaiting":0,"next_id":"","steps":[],"alerts":\#(alerts)}}"#
        }

        func run(_ args: [String]) async -> CommandemExec.Result {
            if args == ["admiral", "steps", "--json"] {
                let (hold, snapshot) = lock.withLock { () -> (Bool, Bool) in
                    let h = holdNext; holdNext = false; return (h, !dismissed)
                }
                if hold { await withCheckedContinuation { c in lock.withLock { held = c } } }
                return .init(ok: true, output: Self.steps(alert: snapshot), stderr: "", exitCode: 0)
            }
            if args.starts(with: ["admiral", "alerts", "--dismiss"]) {
                guard dismissOK else { return .init(ok: false, output: "", stderr: "commandem: no such alert", exitCode: 1) }
                lock.withLock { dismissed = true }
                return .init(ok: true, output: "", stderr: "", exitCode: 0)
            }
            if args == AdmiralAlertHide.listHidden {
                let hidden = lock.withLock { dismissed }
                return .init(ok: true, output: hidden ? #"{"admiral_alerts":{"alerts":[{"id":"a:1","condition":"Lane stalled","state":"dismissed"}]}}"# : #"{"admiral_alerts":{"alerts":[]}}"#,
                             stderr: "", exitCode: 0)
            }
            return .init(ok: true, output: "", stderr: "", exitCode: 0)
        }
    }

    private func model(_ go: FakeGo) -> AdmiralStepsStore {
        AdmiralStepsStore(runner: { await go.run($0) })
    }

    private func spin(until predicate: () -> Bool) async throws {
        for _ in 0..<500 where !predicate() { try await Task.sleep(for: .milliseconds(2)) }
        XCTAssertTrue(predicate(), "INVALID_INSTRUMENT: the held poll never reached its steps read")
    }

    func testDismissRemovesTheCardWhenNoPollIsRunning() async {
        let go = FakeGo(holdNextSteps: false)
        let m = model(go)
        await m.pollOnce()
        XCTAssertEqual(m.queue.alerts.map(\.id), ["a:1"], "INVALID_INSTRUMENT: the alert must show first")
        await m.hide(.dismiss("a:1"))
        XCTAssertFalse(m.queue.alerts.contains { $0.id == "a:1" })
    }

    func testDismissRemovesTheCardWhileAPollIsInFlight() async throws {
        let go = FakeGo(holdNextSteps: false)
        let m = model(go)
        await m.pollOnce()
        XCTAssertEqual(m.queue.alerts.map(\.id), ["a:1"], "INVALID_INSTRUMENT: the alert must show first")

        // The loop's poll reads the queue before the dismiss and is held there.
        go.release()
        let held = FakeGo(holdNextSteps: true)
        let m2 = model(held)
        m2.setQueueForPreview(m.queue)
        let poll = Task { await m2.pollOnce() }
        try await spin { held.heldArrived }

        await m2.hide(.dismiss("a:1"))
        XCTAssertFalse(m2.queue.alerts.contains { $0.id == "a:1" }, "the card stays after Dismiss")
        XCTAssertTrue(m2.queue.hiddenAlerts.contains { $0.id == "a:1" }, "the dismissed alert is listed as hidden")

        // The held poll now publishes its snapshot from before the dismiss.
        held.release()
        _ = await poll.value
        XCTAssertFalse(m2.queue.alerts.contains { $0.id == "a:1" }, "a stale poll brought the card back")
    }

    func testAFailedDismissKeepsTheCardAndSaysWhy() async {
        let go = FakeGo(holdNextSteps: false, dismissOK: false)
        let m = model(go)
        await m.pollOnce()
        await m.hide(.dismiss("a:1"))
        XCTAssertEqual(m.queue.alerts.map(\.id), ["a:1"])
        XCTAssertNotNil(m.failure)
    }
}

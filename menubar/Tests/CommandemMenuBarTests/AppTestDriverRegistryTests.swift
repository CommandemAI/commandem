#if DEBUG
import Foundation
import XCTest
@testable import CommandemMenuBar

// Deterministic registry controls only. No NSApplication, windows, preferences,
// compiler fixtures, native sample or provider work is performed by these tests.
@MainActor
final class AppTestDriverRegistryTests: XCTestCase {
    private typealias Registry = AppTestDriverRegistry
    @MainActor
    private final class Clock: AppTestDriverScheduling {
        @MainActor final class Job {
            let action: @MainActor () -> Void
            var cancelled = false
            init(_ action: @escaping @MainActor () -> Void) { self.action = action }
        }
        var now: TimeInterval = 0
        var deadlines: [Job] = []
        var reads: [Job] = []
        var scheduledDelays: [TimeInterval] = []
        var onScheduled: (@MainActor () -> Void)?
        var synchronousDeadline = false
        var activeDeadlines: Int { deadlines.filter { !$0.cancelled }.count }
        var activeReads: Int { reads.filter { !$0.cancelled }.count }
        func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> AppTestDriverCancellation {
            let job = Job(action)
            deadlines.append(job)
            scheduledDelays.append(delay)
            onScheduled?()
            if synchronousDeadline { action() }
            return AppTestDriverCancellation { job.cancelled = true }
        }
        func deferRead(_ action: @escaping @MainActor () -> Void) -> AppTestDriverCancellation {
            let job = Job(action)
            reads.append(job)
            return AppTestDriverCancellation { job.cancelled = true }
        }
        func flushReads(includeCancelled: Bool = false) {
            let queued = reads; reads.removeAll()
            queued.filter { includeCancelled || !$0.cancelled }.forEach { $0.action() }
        }
        func fireDeadlines(includeCancelled: Bool = false) {
            let queued = deadlines; deadlines.removeAll()
            queued.filter { includeCancelled || !$0.cancelled }.forEach { $0.action() }
        }
    }
    @MainActor
    private final class Fixture {
        let owner = NSObject(), window = NSObject(), sheet = NSObject()
        let clock: Clock
        let registry: Registry
        var mount: Registry.Mount!
        var state: Registry.State? = AppTestDriverRegistryTests.state()
        var actions = 0
        var reads = 0
        var onAction: (@MainActor () throws -> Void)?
        var onRead: (@MainActor () -> Void)?
        init(allowedActions: Set<Registry.Action> = [.snippetsAdd], hasAction: Bool = true,
             synchronousDeadline: Bool = false) {
            clock = Clock(); clock.synchronousDeadline = synchronousDeadline
            registry = Registry(scheduler: clock)
            let snapshot: @MainActor () -> Registry.State? = { [weak self] in
                self?.reads += 1
                let callback = self?.onRead; self?.onRead = nil; callback?()
                return self?.state
            }
            let invoke: (@MainActor (Registry.Action) throws -> Void)?
            if hasAction {
                invoke = { [weak self] _ in
                    guard let self else { return }
                    self.actions += 1
                    try self.onAction?()
                }
            } else {
                invoke = nil
            }
            mount = registry.register(owner: owner, window: window, sheet: sheet,
                snapshot: snapshot, allowedActions: allowedActions, action: invoke)
        }
        func request(_ id: String = "request", action: Registry.Action? = .snippetsAdd,
                     expectation: Registry.Expectation = .saved(draftCount: 3, storedCount: 3,
                        minimumRevision: 1, minimumWriteAttempts: 1), timeout: TimeInterval = 5) async -> Registry.Result {
            await registry.request(scope: mount, expectedOwner: owner, expectedWindow: window,
                expectedSheet: sheet, requestID: id, action: action, expectation: expectation, timeout: timeout)
        }
    }
    private static func state(phase: Registry.Phase = .saved, revision: UInt64 = 0,
                              draft: Int = 2, stored: Int = 2, writes: Int = 0,
                              inFlight: Bool = false, mounted: Bool = true, visible: Bool = true,
                              attached: Bool = true) -> Registry.State {
        .init(phase: phase, revision: revision, draftCount: draft, storedCount: stored,
              writeAttempts: writes, isWriterInFlight: inFlight, isMounted: mounted,
              isVisible: visible, isSheetAttached: attached)
    }
    private var completed: Registry.State { Self.state(revision: 1, draft: 3, stored: 3, writes: 1) }
    private func begin(_ fixture: Fixture, id: String = "request", action: Registry.Action? = .snippetsAdd,
                       expectation: Registry.Expectation = .saved(draftCount: 3, storedCount: 3,
                            minimumRevision: 1, minimumWriteAttempts: 1)) async -> Task<Registry.Result, Never> {
        let started = self.expectation(description: "One request deadline installed")
        fixture.clock.onScheduled = { started.fulfill() }
        let task = Task { @MainActor in await fixture.request(id, action: action, expectation: expectation) }
        await fulfillment(of: [started], timeout: 2)
        fixture.clock.onScheduled = nil
        return task
    }
    private func assertResult(_ result: Registry.Result, _ status: Registry.Status,
                              _ reason: Registry.Reason? = nil, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(result.status, status, file: file, line: line)
        XCTAssertEqual(result.reason, reason, file: file, line: line)
    }

    func testReadyIsDeferredAndRequiresTypedSavedState() async {
        let f = Fixture()
        let task = await begin(f, action: nil, expectation: .ready(draftCount: 2, storedCount: 2))
        XCTAssertEqual(f.reads, 1); XCTAssertEqual(f.clock.activeReads, 1)
        XCTAssertEqual(f.clock.scheduledDelays, [5])
        f.clock.flushReads()
        let result = await task.value
        assertResult(result, .completed); XCTAssertEqual(result.state, f.state)
        XCTAssertEqual(f.actions, 0); XCTAssertEqual(f.clock.activeDeadlines, 0)
    }

    func testPreChangeReadCoalescesAndSynchronousMutationUsesFreshState() async {
        let f = Fixture()
        f.onAction = {
            // Actual publishers send before mutation. The callback must not read
            // this initial Saved revision or observe the detached copy below.
            f.registry.notifyWillChange(f.mount)
            f.registry.notifyWillChange(f.mount)
            XCTAssertEqual(f.reads, 1)
            f.state = self.completed
        }
        let task = await begin(f)
        XCTAssertEqual(f.clock.activeReads, 1); XCTAssertEqual(f.actions, 1)
        f.clock.flushReads()
        let result = await task.value
        assertResult(result, .completed); XCTAssertEqual(result.state, completed)
        XCTAssertEqual(f.reads, 2); XCTAssertEqual(f.clock.activeDeadlines, 0)
        XCTAssertEqual(f.clock.activeReads, 0)
    }

    func testUnchangedMountedOwnerCannotBeCertifiedByDetachedCopy() async {
        let f = Fixture()
        let detached = Fixture(); detached.state = completed
        let task = await begin(f)
        f.clock.flushReads()
        XCTAssertEqual(f.clock.activeDeadlines, 1)
        // A convincing detached owner's state does not enter this mount.
        detached.registry.notifyChanged(detached.mount)
        XCTAssertEqual(f.state?.draftCount, 2)
        f.clock.fireDeadlines()
        let result = await task.value
        assertResult(result, .failed, .timedOut); XCTAssertEqual(result.state, f.state)
        XCTAssertEqual(f.actions, 1)
    }

    func testDuplicateIDInvokesOnceAfterSuccessAndCancellation() async {
        let f = Fixture(); f.onAction = { f.state = self.completed }
        let task = await begin(f)
        f.clock.flushReads(); assertResult(await task.value, .completed)
        assertResult(await f.request(), .refused, .duplicateRequest)
        XCTAssertEqual(f.actions, 1)
        let g = Fixture(); let pending = await begin(g)
        g.registry.cancelActive(); assertResult(await pending.value, .failed, .cancelled)
        assertResult(await g.request(), .refused, .duplicateRequest)
        XCTAssertEqual(g.actions, 1)
    }

    func testWrongOwnerWindowAndSheetRefuseBeforeSnapshotOrAction() async {
        let f = Fixture(), other = NSObject()
        let triples: [(AnyObject, AnyObject, AnyObject, Registry.Reason)] = [
            (other, f.window, f.sheet, .wrongOwner), (f.owner, other, f.sheet, .wrongWindow),
            (f.owner, f.window, other, .wrongSheet)]
        for (owner, window, sheet, reason) in triples {
            let result = await f.registry.request(scope: f.mount, expectedOwner: owner,
                expectedWindow: window, expectedSheet: sheet, requestID: "wrong", action: .snippetsAdd,
                expectation: .saved(draftCount: 3, storedCount: 3, minimumRevision: 1, minimumWriteAttempts: 1), timeout: 5)
            assertResult(result, .refused, reason)
        }
        XCTAssertEqual(f.reads, 0); XCTAssertEqual(f.actions, 0); XCTAssertTrue(f.clock.deadlines.isEmpty)
    }

    func testUnknownMissingActionAndMissingStateRefuse() async {
        let f = Fixture()
        let unknown = await f.registry.request(scope: f.mount, expectedOwner: f.owner,
            expectedWindow: f.window, expectedSheet: f.sheet, requestID: "unknown", actionName: "snippets.delete",
            expectation: .ready(draftCount: 2, storedCount: 2), timeout: 5)
        assertResult(unknown, .refused, .unknownAction)
        XCTAssertEqual(f.reads, 0); XCTAssertEqual(f.actions, 0)
        let noAction = Fixture(hasAction: false)
        assertResult(await noAction.request(), .refused, .missingAction)
        let empty = Fixture(allowedActions: [])
        assertResult(await empty.request(action: nil, expectation: .ready(draftCount: 2, storedCount: 2)),
                     .refused, .missingAction)
        let absent = Fixture(); absent.state = nil
        assertResult(await absent.request(), .refused, .missingState)
        XCTAssertEqual(absent.actions, 0); XCTAssertTrue(absent.clock.deadlines.isEmpty)
    }

    func testActionRequiresSavedQuiescentInitialStateAndNewRevision() async {
        for state in [Self.state(phase: .editing), Self.state(phase: .saving, inFlight: true),
                      Self.state(inFlight: true)] {
            let f = Fixture(); f.state = state
            assertResult(await f.request(), .refused, .notReady)
            // Refused observations retain the ID as well; no later replay.
            f.state = Self.state()
            assertResult(await f.request(), .refused, .duplicateRequest)
            XCTAssertEqual(f.actions, 0)
        }
        let readyAction = Fixture()
        assertResult(await readyAction.request(expectation: .ready(draftCount: 2, storedCount: 2)),
                     .refused, .invalidExpectation)
        let oldRevision = Fixture()
        assertResult(await oldRevision.request(expectation: .saved(draftCount: 2, storedCount: 2,
            minimumRevision: 0, minimumWriteAttempts: 0)), .refused, .invalidExpectation)
        XCTAssertEqual(oldRevision.actions, 0)
    }

    func testInvalidObservationAndTimeoutsRefuseWithoutDispatch() async {
        let cases: [(Registry.State, Registry.Reason)] = [
            (Self.state(draft: -1), .invalidState), (Self.state(mounted: false), .detached),
            (Self.state(visible: false), .notVisible), (Self.state(attached: false), .sheetDetached)]
        for (state, reason) in cases {
            let f = Fixture(); f.state = state
            assertResult(await f.request(), .refused, reason); XCTAssertEqual(f.actions, 0)
        }
        for timeout in [Double.nan, Double.infinity, 0, -1, 60.01] {
            let f = Fixture()
            assertResult(await f.request(timeout: timeout), .refused, .invalidTimeout)
            XCTAssertEqual(f.reads, 0); XCTAssertEqual(f.actions, 0)
        }
        let f = Fixture()
        assertResult(await f.request(expectation: .ready(draftCount: -1, storedCount: 2)),
                     .refused, .invalidExpectation)
    }

    func testMissingStateAndFailedWriterAfterDispatchCannotComplete() async {
        let missing = Fixture(); let t = await begin(missing)
        missing.state = nil; missing.clock.flushReads()
        assertResult(await t.value, .failed, .missingState)
        let failed = Fixture()
        failed.onAction = { failed.state = Self.state(phase: .failed, revision: 1, draft: 3, stored: 2, writes: 1) }
        let task = await begin(failed); failed.clock.flushReads()
        let result = await task.value
        assertResult(result, .failed, .storeFailure)
        XCTAssertEqual(result.state?.draftCount, 3); XCTAssertEqual(result.state?.storedCount, 2)
        XCTAssertEqual(failed.actions, 1); XCTAssertEqual(failed.clock.activeDeadlines, 0)
    }

    func testActionErrorRetainsFailureAndCancelsQueuedWork() async {
        enum Failure: Error { case synthetic }
        let f = Fixture()
        f.onAction = { f.registry.notifyWillChange(f.mount); throw Failure.synthetic }
        let task = await begin(f)
        assertResult(await task.value, .failed, .actionFailed)
        XCTAssertEqual(f.clock.activeReads, 0); XCTAssertEqual(f.clock.activeDeadlines, 0)
        let reads = f.reads
        f.state = completed
        f.clock.flushReads(includeCancelled: true); f.clock.fireDeadlines(includeCancelled: true)
        XCTAssertEqual(f.reads, reads); XCTAssertEqual(f.actions, 1)
    }

    func testBusyRefusesSecondRequestAndOneDeadlineDoesNotPoll() async {
        let f = Fixture(); let task = await begin(f)
        assertResult(await f.request("other"), .refused, .busy)
        f.clock.flushReads()
        XCTAssertEqual(f.clock.scheduledDelays, [5]); XCTAssertEqual(f.reads, 2)
        // No read is scheduled until a real event arrives.
        XCTAssertEqual(f.clock.activeReads, 0)
        f.clock.fireDeadlines(); assertResult(await task.value, .failed, .timedOut)
        XCTAssertEqual(f.clock.activeDeadlines, 0); XCTAssertEqual(f.actions, 1)
    }

    func testCancellationJoinsWaiterAndCancelledCallbacksCannotTouchNextRequest() async {
        let f = Fixture(); let first = await begin(f)
        first.cancel()
        assertResult(await first.value, .failed, .cancelled)
        XCTAssertEqual(f.clock.activeReads, 0); XCTAssertEqual(f.clock.activeDeadlines, 0)
        // Deliver the stale callbacks during a new request on the SAME mount.
        let staleReads = f.clock.reads; let staleDeadlines = f.clock.deadlines
        f.clock.reads.removeAll(); f.clock.deadlines.removeAll()
        let second = await begin(f, id: "second")
        let reads = f.reads
        staleReads.forEach { $0.action() }; staleDeadlines.forEach { $0.action() }
        XCTAssertEqual(f.reads, reads); XCTAssertEqual(f.clock.activeDeadlines, 1)
        f.state = completed; f.clock.flushReads()
        assertResult(await second.value, .completed)
        XCTAssertEqual(f.actions, 2)
    }

    func testRetiredMountAndStaleEventsCannotAffectReplacementGeneration() async {
        let f = Fixture(); let oldMount = f.mount!
        let first = await begin(f)
        f.registry.unregister(oldMount)
        assertResult(await first.value, .failed, .retired)
        assertResult(await f.request(), .refused, .staleMount)
        f.mount = f.registry.register(owner: f.owner, window: f.window, sheet: f.sheet,
            snapshot: { f.state }, action: { _ in f.actions += 1 })
        XCTAssertGreaterThan(f.mount.generationID, oldMount.generationID)
        let second = await begin(f, id: "replacement")
        f.registry.unregister(oldMount); f.registry.notifyWillChange(oldMount)
        f.clock.flushReads(includeCancelled: true)
        XCTAssertEqual(f.clock.activeDeadlines, 1)
        f.state = completed; f.registry.notifyChanged(f.mount); f.clock.flushReads()
        assertResult(await second.value, .completed)
        f.registry.unregister(f.mount)
        XCTAssertEqual(f.clock.activeReads, 0); XCTAssertEqual(f.clock.activeDeadlines, 0)
    }

    func testPreChangeAndInFlightSnapshotsCannotCertifyCurrentSavedRevision() async {
        let f = Fixture(); let task = await begin(f)
        f.state = Self.state(revision: 0, draft: 3, stored: 3, writes: 1)
        f.clock.flushReads()
        XCTAssertEqual(f.clock.activeDeadlines, 1)
        f.state = Self.state(revision: 1, draft: 3, stored: 3, writes: 1, inFlight: true)
        f.registry.notifyWillChange(f.mount); f.clock.flushReads()
        XCTAssertEqual(f.clock.activeDeadlines, 1)
        f.state = completed; f.registry.notifyChanged(f.mount); f.clock.flushReads()
        assertResult(await task.value, .completed)
        XCTAssertEqual(f.actions, 1)
    }

    func testOwnershipDetachDuringRequestFailsAndReleasesWork() async {
        let cases: [(Registry.State, Registry.Reason)] = [
            (Self.state(mounted: false), .detached), (Self.state(visible: false), .notVisible),
            (Self.state(attached: false), .sheetDetached)]
        for (state, reason) in cases {
            let f = Fixture(); let task = await begin(f)
            f.state = state; f.registry.notifyChanged(f.mount); f.clock.flushReads()
            assertResult(await task.value, .failed, reason)
            XCTAssertEqual(f.clock.activeDeadlines, 0); XCTAssertEqual(f.clock.activeReads, 0)
        }
    }

    func testRegistrationDoesNotRetainOwnerOrAcceptReplacementIdentity() async {
        let clock = Clock()
        let registry = Registry(scheduler: clock)
        var owner: NSObject? = NSObject(); weak var weakOwner = owner
        let window = NSObject(), sheet = NSObject()
        let mount = registry.register(owner: owner!, window: window, sheet: sheet,
            snapshot: { Self.state() }, action: { _ in XCTFail("Released owner must not dispatch") })
        owner = nil
        XCTAssertNil(weakOwner)
        let result = await registry.request(scope: mount, expectedOwner: NSObject(), expectedWindow: window,
            expectedSheet: sheet, requestID: "replacement-owner", action: .snippetsAdd,
            expectation: .saved(draftCount: 3, storedCount: 3, minimumRevision: 1, minimumWriteAttempts: 1), timeout: 5)
        assertResult(result, .refused, .wrongOwner)
        XCTAssertTrue(clock.deadlines.isEmpty)
    }

    func testSnapshotRetirementRefusesBeforeOldActionDispatch() async {
        let f = Fixture()
        f.onRead = { f.registry.unregister(f.mount) }
        assertResult(await f.request(), .refused, .staleMount)
        XCTAssertEqual(f.actions, 0); XCTAssertTrue(f.clock.deadlines.isEmpty)
    }

    func testCancellationDuringDeadlineInstallationPreventsActionDispatch() async {
        let f = Fixture()
        let installed = expectation(description: "Deadline installation cancels request")
        var requestTask: Task<Registry.Result, Never>?
        f.clock.onScheduled = { requestTask?.cancel(); installed.fulfill() }
        let task = Task { @MainActor in await f.request() }
        requestTask = task
        await fulfillment(of: [installed], timeout: 2)
        assertResult(await task.value, .failed, .cancelled)
        XCTAssertEqual(f.actions, 0); XCTAssertEqual(f.clock.activeDeadlines, 0)
        XCTAssertEqual(f.clock.activeReads, 0)
    }

    func testSynchronousActionCancellationCannotBecomeFreshReadSuccess() async {
        let f = Fixture()
        let installed = expectation(description: "Action cancels its own request")
        var requestTask: Task<Registry.Result, Never>?
        f.onAction = { f.state = self.completed; requestTask?.cancel(); installed.fulfill() }
        let task = Task { @MainActor in await f.request() }
        requestTask = task
        await fulfillment(of: [installed], timeout: 2)
        assertResult(await task.value, .failed, .cancelled)
        XCTAssertEqual(f.actions, 1); XCTAssertEqual(f.clock.activeDeadlines, 0)
        XCTAssertEqual(f.clock.activeReads, 0)
    }

    func testSynchronousFreshSnapshotCannotExtendMonotonicDeadline() async {
        let f = Fixture(); let task = await begin(f)
        f.state = completed
        f.onRead = { f.clock.now = 6 }
        f.clock.flushReads()
        let result = await task.value
        assertResult(result, .failed, .timedOut)
        XCTAssertEqual(result.state, completed)
        XCTAssertEqual(f.actions, 1); XCTAssertEqual(f.clock.activeDeadlines, 0)
    }

    func testSynchronousActionCannotExtendMonotonicDeadline() async {
        let f = Fixture()
        f.onAction = { f.clock.now = 6; f.state = self.completed }
        let task = await begin(f)
        // Deliver the read first, deliberately before the overdue timer callback.
        f.clock.flushReads()
        assertResult(await task.value, .failed, .timedOut)
        XCTAssertEqual(f.actions, 1); XCTAssertEqual(f.clock.activeDeadlines, 0)
    }

    func testSynchronousInjectedDeadlinePreventsActionDispatch() async {
        let f = Fixture(synchronousDeadline: true)
        let task = await begin(f)
        assertResult(await task.value, .failed, .timedOut)
        XCTAssertEqual(f.actions, 0); XCTAssertEqual(f.clock.activeDeadlines, 0)
        XCTAssertEqual(f.clock.activeReads, 0)
    }

    func testBoundedRequestLedgerAndInvalidIDs() async {
        let f = Fixture()
        assertResult(await f.request(""), .refused, .invalidState)
        assertResult(await f.request(String(repeating: "a", count: 129)), .refused, .invalidState)
        f.state = nil
        // Missing-state requests are recorded without installing deadlines.
        for index in 0..<64 { assertResult(await f.request("id-\(index)"), .refused, .missingState) }
        assertResult(await f.request("overflow"), .refused, .requestLimit)
        XCTAssertEqual(f.actions, 0); XCTAssertTrue(f.clock.deadlines.isEmpty)
    }
}
#endif

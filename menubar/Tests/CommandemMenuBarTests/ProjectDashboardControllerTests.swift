// Ten deterministic synthetic-value tests; no processes, clocks, wire or UI.
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectDashboardControllerTests: XCTestCase {
    private typealias Controller = ProjectDashboardController<Int>

    @MainActor
    private final class Script {
        private(set) var calls: [Controller.Request] = []
        private var pending: [Int: CheckedContinuation<Controller.Completion, Never>] = [:]
        private var waiting: [Int: [CheckedContinuation<Controller.Request, Never>]] = [:]

        func run(_ request: Controller.Request) async -> Controller.Completion {
            let index = calls.count
            calls.append(request)
            return await withCheckedContinuation { continuation in
                pending[index] = continuation
                let listeners = waiting.removeValue(forKey: index) ?? []
                for listener in listeners { listener.resume(returning: request) }
            }
        }
        func call(_ index: Int) async -> Controller.Request {
            if calls.count > index { return calls[index] }
            return await withCheckedContinuation { waiting[index, default: []].append($0) }
        }
        func finish(_ index: Int, _ result: Controller.Completion) {
            guard let continuation = pending.removeValue(forKey: index) else {
                XCTFail("INSTRUMENT_INVALID: owned request continuation missing")
                return
            }
            continuation.resume(returning: result)
        }
        func closeAll() {
            let unfinished = Array(pending.values)
            pending.removeAll()
            unfinished.forEach { $0.resume(returning: .closed(.failure(.cancelled))) }
            // A waiting call not delivered is instrument-invalid, never a PASS.
            // Normally tests join every requested call before teardown.
            XCTAssertTrue(waiting.isEmpty, "INSTRUMENT_INVALID: undelivered call waiter")
        }
    }

    @MainActor
    private final class Fixture {
        let script: Script
        let subject: Controller
        init() {
            let script = Script()
            self.script = script
            subject = Controller(loader: { request in await script.run(request) })
        }
        func answer(_ index: Int, _ result: Controller.Completion) async {
            let work = subject.currentTask
            script.finish(index, result)
            await work?.value
        }
        func stop() async {
            let work = subject.currentTask
            subject.deactivate()
            script.closeAll()
            await work?.value
        }
    }

    private func fixture() -> Fixture {
        let value = Fixture()
        addTeardownBlock { await value.stop() }
        return value
    }
    private func context(_ project: String = "A", executable: String = "/synthetic/bin/commandem",
                         mount: UUID = UUID()) -> Controller.Context {
        .init(project: project, executable: executable, mountID: mount)
    }

    func testHiddenInvalidationStartsNothingAndVisibleMountStartsOne() async {
        let f = fixture(), a = context()
        f.subject.configure(a)
        f.subject.invalidate(); f.subject.refresh()
        XCTAssertTrue(f.script.calls.isEmpty)
        XCTAssertEqual(f.subject.counts.loaderCalls, 0)
        XCTAssertEqual(f.subject.counts.valuePublications, 0)
        f.subject.setVisible(true)
        let request = await f.script.call(0)
        XCTAssertEqual(request.context, a)
        await f.answer(0, .closed(.value(1)))
        XCTAssertEqual(f.script.calls.count, 1)
        XCTAssertEqual(f.subject.value, 1)
        XCTAssertEqual(f.subject.counts.valuePublications, 1)
        XCTAssertNil(f.subject.inFlightRequest)
    }

    func testConcurrentInvalidationsCoalesceOneInFlightAndOnePending() async {
        let f = fixture()
        f.subject.configure(context()); f.subject.setVisible(true)
        _ = await f.script.call(0)
        for _ in 0..<20 { f.subject.invalidate() }
        XCTAssertEqual(f.script.calls.count, 1)
        XCTAssertTrue(f.subject.hasPendingRefresh)
        XCTAssertEqual(f.subject.counts.loaderCalls, 1)
        await f.answer(0, .closed(.value(1)))
        _ = await f.script.call(1)
        XCTAssertEqual(f.script.calls.count, 2)
        XCTAssertFalse(f.subject.hasPendingRefresh)
        await f.answer(1, .closed(.value(2)))
        XCTAssertEqual(f.subject.value, 2)
        XCTAssertEqual(f.subject.counts.loaderCalls, 2)
        XCTAssertEqual(f.subject.counts.returnedLoads, 2)
        XCTAssertEqual(f.subject.counts.valuePublications, 2)
        XCTAssertNil(f.subject.currentTask)
    }

    func testProjectABARetiresGenerationAndRefusesOldSuccessAndFailure() async {
        for old in [Controller.Outcome.value(99), .failure(.loadFailed)] {
            let f = fixture(), a = context(), b = context("B")
            f.subject.configure(a); f.subject.setVisible(true)
            let first = await f.script.call(0)
            f.subject.configure(b); f.subject.configure(a)
            XCTAssertEqual(f.script.calls.count, 1)
            XCTAssertTrue(f.subject.currentTask?.isCancelled == true)
            await f.answer(0, .closed(old))
            let latest = await f.script.call(1)
            XCTAssertEqual(latest.context, a)
            XCTAssertNotEqual(latest.generation, first.generation)
            XCTAssertNil(f.subject.value)
            XCTAssertNil(f.subject.failure)
            XCTAssertEqual(f.subject.counts.staleCompletions, 1)
            await f.answer(1, .closed(.value(2)))
            XCTAssertEqual(f.subject.value, 2)
            XCTAssertNil(f.subject.failure)
            XCTAssertEqual(f.subject.counts.valuePublications, 1)
        }
    }

    func testHideCancelsAndRetainsSlotUntilInjectedClosure() async {
        let f = fixture()
        f.subject.configure(context()); f.subject.setVisible(true)
        let first = await f.script.call(0)
        f.subject.setVisible(false)
        XCTAssertTrue(f.subject.currentTask?.isCancelled == true)
        XCTAssertEqual(f.subject.inFlightRequest?.id, first.id)
        XCTAssertEqual(f.subject.phase, .waitingCleanup)
        f.subject.setVisible(true)
        XCTAssertEqual(f.script.calls.count, 1, "Cancellation is not slot release")
        await f.answer(0, .closed(.value(99)))
        _ = await f.script.call(1)
        XCTAssertNil(f.subject.value)
        XCTAssertEqual(f.subject.counts.staleCompletions, 1)
        await f.answer(1, .closed(.value(2)))
        XCTAssertEqual(f.subject.value, 2)
        XCTAssertEqual(f.subject.counts.valuePublications, 1)
        // closed is solely an injected result here, not physical process proof.
    }

    func testNonClosedCompletionCannotReleaseDemand() async {
        let f = fixture()
        f.subject.configure(context()); f.subject.setVisible(true)
        let first = await f.script.call(0)
        f.subject.invalidate()
        await f.answer(0, .unresolved)
        XCTAssertEqual(f.subject.phase, .waitingCleanup)
        XCTAssertEqual(f.subject.inFlightRequest?.id, first.id)
        XCTAssertNotNil(f.subject.currentTask, "Returned loader retains its held logical slot")
        f.subject.configure(context("B")); f.subject.refresh()
        f.subject.setVisible(false); f.subject.setVisible(true)
        XCTAssertEqual(f.script.calls.count, 1)
        XCTAssertEqual(f.subject.counts.loaderCalls, 1)
        XCTAssertEqual(f.subject.counts.returnedLoads, 1)
        XCTAssertNil(f.subject.value)
        XCTAssertEqual(f.subject.counts.valuePublications, 0)
    }

    func testMatchingCacheReuseDoesNotLaunchOrDuplicatePublication() async {
        let f = fixture()
        f.subject.configure(context()); f.subject.setVisible(true)
        _ = await f.script.call(0)
        await f.answer(0, .closed(.value(1)))
        f.subject.setVisible(false); f.subject.setVisible(true)
        XCTAssertEqual(f.script.calls.count, 1)
        XCTAssertEqual(f.subject.counts.cacheHits, 1)
        XCTAssertEqual(f.subject.counts.valuePublications, 1)
        f.subject.invalidate()
        _ = await f.script.call(1)
        await f.answer(1, .closed(.value(1)))
        XCTAssertEqual(f.subject.counts.cacheHits, 2)
        XCTAssertEqual(f.subject.counts.valuePublications, 1)
        XCTAssertEqual(f.subject.value, 1)
    }

    func testFailureRetainsOnlySameContextLastGood() async {
        let f = fixture()
        f.subject.configure(context()); f.subject.setVisible(true)
        _ = await f.script.call(0)
        await f.answer(0, .closed(.value(1)))
        f.subject.refresh()
        _ = await f.script.call(1)
        await f.answer(1, .closed(.failure(.loadFailed)))
        XCTAssertEqual(f.subject.value, 1)
        XCTAssertEqual(f.subject.failure, .loadFailed)
        XCTAssertEqual(f.script.calls.count, 2, "Failure must not auto-retry")
        f.subject.configure(context("B"))
        _ = await f.script.call(2)
        XCTAssertNil(f.subject.value)
        XCTAssertNil(f.subject.failure)
        await f.answer(2, .closed(.failure(.loadFailed)))
        XCTAssertNil(f.subject.value, "Unavailable cannot manufacture an empty successful value")
        f.subject.refresh()
        _ = await f.script.call(3)
        await f.answer(3, .closed(.value(3)))
        XCTAssertEqual(f.subject.value, 3)
        XCTAssertNil(f.subject.failure)
        XCTAssertEqual(f.subject.counts.valuePublications, 2)
    }

    func testExecutableOrMountChangeRetiresOldRequest() async {
        for changeExecutable in [true, false] {
            let f = fixture(), a = context()
            let changed = context(executable: changeExecutable ? "/synthetic/other/commandem" : a.executable,
                                  mount: changeExecutable ? a.mountID : UUID())
            f.subject.configure(a); f.subject.setVisible(true)
            let first = await f.script.call(0)
            f.subject.configure(changed)
            XCTAssertEqual(f.script.calls.count, 1)
            await f.answer(0, .closed(.value(99)))
            let next = await f.script.call(1)
            XCTAssertEqual(next.context, changed)
            XCTAssertNotEqual(next.generation, first.generation)
            XCTAssertNil(f.subject.value)
            await f.answer(1, .closed(.value(2)))
            XCTAssertEqual(f.subject.value, 2)
            XCTAssertEqual(f.subject.counts.valuePublications, 1)
        }
    }

    func testManualRefreshSharesTheCoalescedPipeline() async {
        let f = fixture()
        f.subject.configure(context()); f.subject.setVisible(true)
        _ = await f.script.call(0)
        f.subject.refresh(); f.subject.invalidate(); f.subject.refresh()
        XCTAssertEqual(f.script.calls.count, 1)
        XCTAssertTrue(f.subject.hasPendingRefresh)
        await f.answer(0, .closed(.value(1)))
        _ = await f.script.call(1)
        f.subject.setVisible(false); f.subject.refresh()
        await f.answer(1, .closed(.value(99)))
        XCTAssertEqual(f.script.calls.count, 2)
        XCTAssertFalse(f.subject.hasPendingRefresh)
        XCTAssertNil(f.subject.inFlightRequest)
        XCTAssertEqual(f.subject.value, 1)
        f.subject.setVisible(true)
        _ = await f.script.call(2)
        await f.answer(2, .closed(.value(3)))
        XCTAssertEqual(f.subject.value, 3)
        XCTAssertEqual(f.subject.counts.loaderCalls, 3)
        XCTAssertEqual(f.subject.counts.valuePublications, 2)
    }

    func testExactUTF8ProjectsDoNotShareCacheOrRequests() async {
        let f = fixture(), a = context("\u{00e9}")
        let b = context("e\u{0301}", mount: a.mountID)
        XCTAssertEqual(a.project, b.project, "Swift canonical equality is the opposed control")
        XCTAssertNotEqual(a, b, "Controller context uses exact UTF8 identity")
        f.subject.configure(a); f.subject.setVisible(true)
        _ = await f.script.call(0)
        f.subject.configure(b)
        await f.answer(0, .closed(.value(99)))
        let next = await f.script.call(1)
        XCTAssertTrue(next.context.project.utf8.elementsEqual(b.project.utf8))
        XCTAssertNil(f.subject.value)
        await f.answer(1, .closed(.value(2)))
        f.subject.setVisible(false); f.subject.setVisible(true)
        XCTAssertEqual(f.script.calls.count, 2)
        XCTAssertEqual(f.subject.counts.cacheHits, 1)
        XCTAssertEqual(f.subject.counts.valuePublications, 1)
    }
}

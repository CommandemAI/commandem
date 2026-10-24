import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SettingsPersistenceControllerTests: XCTestCase {
    @MainActor
    private final class ManualScheduler: SettingsAutosaveScheduling {
        @MainActor final class Job {
            let due: Int64
            let action: @MainActor () -> Void
            var cancelled = false
            init(due: Int64, action: @escaping @MainActor () -> Void) { self.due = due; self.action = action }
        }
        private var nanoseconds: Int64 = 0
        var now: TimeInterval { Double(nanoseconds) / 1_000_000_000 }
        var jobs: [Job] = []
        func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> SettingsAutosaveCancellation {
            let job = Job(due: nanoseconds + Int64((delay * 1_000_000_000).rounded()), action: action)
            jobs.append(job)
            return SettingsAutosaveCancellation { [weak job] in job?.cancelled = true }
        }
        // Simulate an action already queued when cancellation was requested.
        // The controller's revision guard, not perfect timer cancellation,
        // must reject this stale callback before it makes newer text ready.
        func deliverCancelledCallbacks() {
            let stale = jobs.filter { $0.cancelled }
            jobs.removeAll(where: { $0.cancelled })
            stale.forEach { $0.action() }
        }
        func advance(by delta: TimeInterval) {
            nanoseconds += Int64((delta * 1_000_000_000).rounded())
            while let index = jobs.firstIndex(where: { !$0.cancelled && $0.due <= nanoseconds }) {
                let job = jobs.remove(at: index)
                job.action()
            }
            jobs.removeAll(where: { $0.cancelled })
        }
    }
    private enum Failure: LocalizedError { case scripted; var errorDescription: String? { "Scripted store failure" } }
    @MainActor
    private final class WriterProbe {
        struct Pending { let continuation: CheckedContinuation<Void, Error> }
        var starts: [String] = []
        var stored: String? = "0"
        var hold = false
        var failNext = 0
        var active = 0
        var maximumActive = 0
        var pending: [Pending] = []
        var onStart: (() -> Void)?
        func write(_ value: String) async throws { try await perform(value, deleting: false) }
        func remove(_ value: String) async throws { try await perform(value, deleting: true) }
        private func perform(_ value: String, deleting: Bool) async throws {
            starts.append(deleting ? "remove:" + value : "write:" + value)
            active += 1; maximumActive = max(maximumActive, active)
            defer { active -= 1 }
            onStart?()
            if hold { try await withCheckedThrowingContinuation { pending.append(Pending(continuation: $0)) } }
            if failNext > 0 { failNext -= 1; throw Failure.scripted }
            stored = deleting ? nil : value
        }
        func releaseNext(_ result: Result<Void, Error> = .success(())) {
            guard !pending.isEmpty else { XCTFail("Controlled writer was not actually held"); return }
            pending.removeFirst().continuation.resume(with: result)
        }
    }
    private final class LifetimeWitness {
        let released: XCTestExpectation
        init(_ released: XCTestExpectation) { self.released = released }
        deinit { released.fulfill() }
    }
    private typealias Controller = SettingsAutosaveController<String>
    private func make(_ scheduler: ManualScheduler, _ probe: WriterProbe,
                      validate: @escaping @MainActor (String) throws -> Void = { _ in }) -> Controller {
        Controller(initialValue: "0", scheduler: scheduler, validate: validate, writer: { try await probe.write($0) })
    }
    private func waitStarts(_ probe: WriterProbe, _ count: Int) async {
        if probe.starts.count >= count { return }
        let arrived = expectation(description: "Controlled writer start \(count)")
        var fulfilled = false
        probe.onStart = {
            if probe.starts.count >= count && !fulfilled { fulfilled = true; arrived.fulfill() }
        }
        await fulfillment(of: [arrived], timeout: 5)
        probe.onStart = nil
    }
    private func waitPhase(_ controller: Controller, _ phase: SettingsAutosavePhase) async {
        if controller.phase == phase { return }
        let arrived = expectation(description: "Controlled controller phase \(phase)")
        var fulfilled = false
        let observation = controller.$phase.sink { value in
            if value == phase && !fulfilled { fulfilled = true; arrived.fulfill() }
        }
        await fulfillment(of: [arrived], timeout: 5)
        observation.cancel()
    }

    func testInitialHydrationNeverWritesAndCannotEraseEditedDraft() {
        let scheduler = ManualScheduler(), probe = WriterProbe()
        let c = make(scheduler, probe)
        XCTAssertTrue(c.hydrate("loaded")); XCTAssertEqual(c.draft, "loaded"); XCTAssertEqual(c.persisted, "loaded")
        scheduler.advance(by: 10)
        XCTAssertTrue(probe.starts.isEmpty); XCTAssertEqual(c.revision, 0); XCTAssertEqual(c.phase, .saved)
        c.edit("draft", kind: .text)
        XCTAssertFalse(c.hydrate("late load")); XCTAssertEqual(c.draft, "draft")
        c.reset("loaded") // Cancel the test's pending text without an unneeded write.
    }
    func testTextBurstUsesManual400msBoundary() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); let c = make(scheduler, probe)
        c.edit("A", kind: .text); scheduler.advance(by: 0.2)
        c.edit("AB", kind: .text); scheduler.advance(by: 0.2)
        c.edit("ABC", kind: .text); scheduler.advance(by: 0.399)
        XCTAssertTrue(probe.starts.isEmpty); XCTAssertEqual(c.draft, "ABC")
        scheduler.advance(by: 0.001)
        await waitStarts(probe, 1); await waitPhase(c, .saved)
        XCTAssertEqual(probe.starts, ["write:ABC"]); XCTAssertEqual(probe.stored, "ABC")
        XCTAssertFalse(c.hasUnsavedChanges)
    }
    func testAlreadyQueuedCancelledTimerCannotWriteNewerTextEarly() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); let c = make(scheduler, probe)
        c.edit("old text", kind: .text)
        scheduler.advance(by: 0.1)
        c.edit("latest text", kind: .text)
        scheduler.deliverCancelledCallbacks()
        XCTAssertEqual(c.phase, .editing)
        XCTAssertTrue(probe.starts.isEmpty)
        scheduler.advance(by: 0.399)
        XCTAssertEqual(c.phase, .editing)
        XCTAssertTrue(probe.starts.isEmpty)
        scheduler.advance(by: 0.001)
        await waitStarts(probe, 1); await waitPhase(c, .saved)
        XCTAssertEqual(probe.starts, ["write:latest text"])
    }
    func testDiscreteIsImmediateAndEqualSettledValueIsQuiet() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); let c = make(scheduler, probe)
        c.edit("0", kind: .discrete); XCTAssertTrue(probe.starts.isEmpty)
        c.edit("color", kind: .discrete)
        await waitStarts(probe, 1); await waitPhase(c, .saved)
        XCTAssertEqual(scheduler.now, 0); XCTAssertEqual(probe.starts, ["write:color"])
        c.edit("color", kind: .text); scheduler.advance(by: 2)
        XCTAssertEqual(probe.starts.count, 1)
    }
    func testHeldOldCompletionCannotSaveOrReplaceNewerDraft() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); probe.hold = true
        let c = make(scheduler, probe); c.edit("A", kind: .discrete); await waitStarts(probe, 1)
        c.edit("B", kind: .text); c.flush()
        XCTAssertEqual(probe.starts, ["write:A"]); XCTAssertEqual(c.draft, "B")
        probe.releaseNext(); await waitStarts(probe, 2)
        XCTAssertEqual(c.draft, "B"); XCTAssertNotEqual(c.phase, .saved); XCTAssertTrue(c.hasUnsavedChanges)
        XCTAssertEqual(probe.maximumActive, 1)
        probe.releaseNext(); await waitPhase(c, .saved)
        XCTAssertEqual(probe.stored, "B"); XCTAssertEqual(c.acknowledgedRevision, c.revision)
    }
    func testBackToPreWritePersistedValueStillWritesAfterHeldWrite() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); probe.hold = true
        let c = make(scheduler, probe); c.edit("A", kind: .discrete); await waitStarts(probe, 1)
        c.edit("0", kind: .text); c.flush()
        probe.releaseNext(); await waitStarts(probe, 2)
        XCTAssertEqual(probe.starts, ["write:A", "write:0"])
        probe.releaseNext(); await waitPhase(c, .saved)
        XCTAssertEqual(probe.stored, "0"); XCTAssertEqual(probe.maximumActive, 1)
    }
    func testResetInvalidatesScheduledTextWithoutResurrection() {
        let scheduler = ManualScheduler(), probe = WriterProbe(); let c = make(scheduler, probe)
        c.edit("old text", kind: .text); c.reset("0")
        scheduler.advance(by: 20)
        XCTAssertEqual(c.draft, "0"); XCTAssertTrue(probe.starts.isEmpty)
    }
    func testResetDeletionWaitsBehindOwnedWriteAndIsForcedWhenEqual() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); probe.hold = true
        let c = make(scheduler, probe); c.edit("A", kind: .discrete); await waitStarts(probe, 1)
        c.reset("0", writer: { try await probe.remove($0) })
        probe.releaseNext(); await waitStarts(probe, 2)
        XCTAssertEqual(probe.starts, ["write:A", "remove:0"])
        probe.releaseNext(); await waitPhase(c, .saved)
        XCTAssertNil(probe.stored); XCTAssertEqual(probe.maximumActive, 1)
        probe.hold = false
        c.reset("0", writer: { try await probe.remove($0) })
        await waitStarts(probe, 3); await waitPhase(c, .saved)
        XCTAssertEqual(probe.starts.last, "remove:0")
    }
    func testNewerTextSupersedesQueuedResetIntent() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); probe.hold = true
        let c = make(scheduler, probe); c.edit("A", kind: .discrete); await waitStarts(probe, 1)
        c.reset("0", writer: { try await probe.remove($0) }); c.edit("new text", kind: .text); c.flush()
        probe.releaseNext(); await waitStarts(probe, 2)
        XCTAssertEqual(probe.starts, ["write:A", "write:new text"])
        probe.releaseNext(); await waitPhase(c, .saved); XCTAssertEqual(probe.stored, "new text")
    }
    func testValidationFailureRetainsDraftAndRetry() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); var valid = false
        let c = make(scheduler, probe, validate: { _ in if !valid { throw Failure.scripted } })
        c.edit("invalid", kind: .discrete)
        await waitPhase(c, .failed)
        XCTAssertEqual(c.draft, "invalid"); XCTAssertTrue(probe.starts.isEmpty); XCTAssertNotNil(c.errorMessage)
        c.flush(); scheduler.advance(by: 20); XCTAssertTrue(probe.starts.isEmpty)
        valid = true; c.retry(); await waitStarts(probe, 1); await waitPhase(c, .saved)
        XCTAssertEqual(probe.stored, "invalid")
    }
    func testWriteFailureDoesNotAutomaticallyRetryOnFlush() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); probe.failNext = 1
        let c = make(scheduler, probe); c.edit("draft", kind: .discrete)
        await waitStarts(probe, 1); await waitPhase(c, .failed)
        XCTAssertEqual(c.draft, "draft"); XCTAssertNotNil(c.errorMessage)
        c.flush(); c.flush(); scheduler.advance(by: 20)
        XCTAssertEqual(probe.starts.count, 1)
        c.retry(); await waitStarts(probe, 2); await waitPhase(c, .saved)
        XCTAssertEqual(probe.stored, "draft")
    }
    func testFailedResetRetryKeepsDeletionOverride() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); probe.failNext = 1
        let c = make(scheduler, probe)
        c.reset("0", writer: { try await probe.remove($0) })
        await waitStarts(probe, 1); await waitPhase(c, .failed)
        XCTAssertEqual(c.draft, "0"); c.retry()
        await waitStarts(probe, 2); await waitPhase(c, .saved)
        XCTAssertEqual(probe.starts, ["remove:0", "remove:0"]); XCTAssertNil(probe.stored)
    }
    func testOldWriteFailureDoesNotPoisonNewerReadyIntent() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); probe.hold = true
        let c = make(scheduler, probe); c.edit("A", kind: .discrete); await waitStarts(probe, 1)
        c.edit("B", kind: .discrete)
        probe.releaseNext(.failure(Failure.scripted)); await waitStarts(probe, 2)
        XCTAssertEqual(c.draft, "B"); XCTAssertNil(c.errorMessage)
        probe.releaseNext(); await waitPhase(c, .saved)
        XCTAssertEqual(probe.stored, "B")
    }
    func testCloseFlushOwnsChainedLatestThenReleasesController() async {
        let scheduler = ManualScheduler(), probe = WriterProbe(); probe.hold = true
        let released = expectation(description: "Owned controller chain releases captured writer after terminal")
        var witness: LifetimeWitness? = LifetimeWitness(released)
        var c: Controller? = Controller(initialValue: "0", scheduler: scheduler, writer: { [witness = witness!] value in
            _ = witness
            try await probe.write(value)
        })
        witness = nil
        weak var weakController = c
        c?.edit("A", kind: .discrete); await waitStarts(probe, 1)
        c?.edit("B", kind: .text); c?.flush(); c = nil
        XCTAssertNotNil(weakController)
        probe.releaseNext(); await waitStarts(probe, 2)
        XCTAssertEqual(probe.starts, ["write:A", "write:B"])
        probe.releaseNext()
        await fulfillment(of: [released], timeout: 5)
        XCTAssertNil(weakController); XCTAssertEqual(probe.stored, "B")
    }
}

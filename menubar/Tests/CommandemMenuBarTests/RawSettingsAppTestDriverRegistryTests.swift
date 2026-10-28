#if DEBUG
import Foundation
import XCTest
@testable import CommandemMenuBar

// Pure typed registry controls. Native process proof belongs to the scenario.
@MainActor
final class RawSettingsAppTestDriverRegistryTests: XCTestCase {
    private typealias Registry = AppTestDriverRegistry
    @MainActor
    private final class Clock: AppTestDriverScheduling {
        final class Job {
            let action: @MainActor () -> Void
            var cancelled = false
            init(_ action: @escaping @MainActor () -> Void) { self.action = action }
        }
        var now: TimeInterval = 0
        var reads: [Job] = []
        var deadlines: [Job] = []
        var onScheduled: (() -> Void)?
        func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> AppTestDriverCancellation {
            let job = Job(action); deadlines.append(job); onScheduled?()
            return AppTestDriverCancellation { job.cancelled = true }
        }
        func deferRead(_ action: @escaping @MainActor () -> Void) -> AppTestDriverCancellation {
            let job = Job(action); reads.append(job)
            return AppTestDriverCancellation { job.cancelled = true }
        }
        func flush() {
            let jobs = reads; reads.removeAll()
            jobs.filter { !$0.cancelled }.forEach { $0.action() }
        }
        func expire() { deadlines.filter { !$0.cancelled }.forEach { $0.action() } }
        var active: Int { (reads + deadlines).filter { !$0.cancelled }.count }
    }
    private static func state(root: Bool = false, editing: Bool = false, terminal: Bool = false,
                              mounted: Bool? = nil, writes: Int? = nil,
                              adoption: Int? = nil, early: Bool = true,
                              cachedNative: Bool = false, presentationActive: Bool? = nil,
                              sessionCleared: Bool? = nil, physicallyDetached: Bool? = nil,
                              disappearances: Int? = nil, dismissals: Int? = nil) -> Registry.RawState {
        .init(phase: root ? .idle : editing ? .editing : .saved,
              revision: editing || terminal ? 1 : 0, draftGeneration: editing || terminal ? 1 : 0,
              acknowledgedRevision: terminal ? 1 : 0, writeAttempts: writes ?? (terminal ? 1 : 0),
              runtimeReadCount: terminal ? 3 : 2, adoptionCount: adoption ?? (terminal ? 1 : 0),
              draftIsSeed: !editing && !terminal, draftIsEdited: editing || terminal,
              diskIsSeed: !terminal, diskIsEdited: terminal, isWriterInFlight: false,
              isMounted: mounted ?? (cachedNative || !terminal), isVisible: !terminal,
              isSheetAttached: !root && !terminal, bindingIsPresented: !root && !terminal,
              leafMounted: !root && (cachedNative || !terminal), bindingFalseRequestCount: terminal ? 1 : 0,
              onDismissCount: dismissals ?? (terminal ? 1 : 0),
              leafDisappearCount: disappearances ?? (terminal ? 1 : 0),
              nativeUnmountCount: terminal && !cachedNative ? 1 : 0, ownerRetainedCount: terminal ? 0 : 1,
              earlySavingAdmitted: terminal && early, earlyDismissalRequested: terminal && early,
              savedStatusSeen: terminal, presentationActive: presentationActive ?? (!root && !terminal),
              editorSessionClearedAfterDisappear: sessionCleared ?? terminal,
              sheetIsPhysicallyDetached: physicallyDetached ?? terminal)
    }
    @MainActor
    private final class Fixture {
        let owner = NSObject(), window = NSObject(), sheet = NSObject()
        let clock = Clock()
        let registry: Registry
        var mount: Registry.Mount!
        var state: Registry.RawState?
        var actions = 0, reads = 0
        var onAction: (() -> Void)?
        init(root: Bool = false) {
            registry = Registry(scheduler: clock)
            state = RawSettingsAppTestDriverRegistryTests.state(root: root, editing: !root)
            mount = registry.registerRaw(owner: owner, window: window, sheet: sheet,
                snapshot: { [weak self] in self?.reads += 1; return self?.state },
                allowedActions: root ? [.rawOpen] : [.settingsDone],
                action: { [weak self] _ in self?.actions += 1; self?.onAction?() })
        }
        func request(id: String = "done", action: Registry.RawAction? = .settingsDone,
                     expectation: Registry.RawExpectation = .dismissed(exactRevision: 1, exactDraftGeneration: 1)) async -> Registry.RawResult {
            await registry.requestRaw(scope: mount, expectedOwner: Registry.RawIdentity(owner), expectedWindow: Registry.RawIdentity(window),
                expectedSheet: Registry.RawIdentity(sheet), requestID: id, action: action, expectation: expectation, timeout: 5)
        }
    }
    private func begin(_ f: Fixture, action: Registry.RawAction? = .settingsDone,
                       target: Registry.RawExpectation = .dismissed(exactRevision: 1, exactDraftGeneration: 1)) async -> Task<Registry.RawResult, Never> {
        let started = expectation(description: "Raw waiter armed before action")
        f.clock.onScheduled = { started.fulfill() }
        let task = Task { @MainActor in await f.request(action: action, expectation: target) }
        await fulfillment(of: [started], timeout: 2)
        f.clock.onScheduled = nil
        return task
    }
    func testRootOpenCompletesOnlyAfterObservedLeafAttachment() async {
        let f = Fixture(root: true)
        let task = await begin(f, action: .rawOpen, target: .opened)
        f.clock.flush()
        XCTAssertEqual(f.actions, 1)
        XCTAssertEqual(f.clock.deadlines.filter { !$0.cancelled }.count, 1)
        f.state = Self.state(); f.registry.notifyChanged(f.mount); f.clock.flush()
        let result = await task.value
        XCTAssertEqual(result.status, .completed); XCTAssertNil(result.reason)
        XCTAssertEqual(f.clock.active, 0)
    }
    func testReadyRequiresFreshSavedSeedStateAndDoesNotDispatch() async {
        let f = Fixture(); f.state = Self.state()
        let task = await begin(f, action: nil, target: .ready)
        XCTAssertEqual(f.reads, 1)
        f.clock.flush()
        let result = await task.value
        XCTAssertEqual(result.status, .completed); XCTAssertEqual(f.actions, 0)
        XCTAssertEqual(result.state, f.state); XCTAssertEqual(f.clock.active, 0)
    }
    func testExactSavedDoneCompletionAllowsExpectedDetachAndRetainsDuplicateLedger() async {
        let f = Fixture()
        f.onAction = { f.registry.notifyWillChange(f.mount); f.state = Self.state(terminal: true) }
        let task = await begin(f)
        f.clock.flush()
        let result = await task.value
        XCTAssertEqual(result.status, .completed); XCTAssertNil(result.reason)
        XCTAssertEqual(result.state, f.state); XCTAssertEqual(f.actions, 1)
        let duplicate = await f.request()
        XCTAssertEqual(duplicate.reason, .duplicateRequest)
        XCTAssertEqual(f.actions, 1); XCTAssertEqual(f.clock.active, 0)
    }
    func testCachedNativeAssociationCompletesAfterActualSemanticDisappearAndSessionClear() async {
        let f = Fixture(); let task = await begin(f)
        f.state = Self.state(terminal: true, cachedNative: true)
        f.registry.notifyChanged(f.mount); f.clock.flush()
        let result = await task.value
        XCTAssertEqual(result.status, .completed); XCTAssertNil(result.reason)
        XCTAssertEqual(result.state?.isMounted, true); XCTAssertEqual(result.state?.leafMounted, true)
        XCTAssertEqual(result.state?.nativeUnmountCount, 0)
        XCTAssertEqual(result.state?.presentationActive, false)
        XCTAssertEqual(result.state?.editorSessionClearedAfterDisappear, true)
        XCTAssertEqual(result.state?.sheetIsPhysicallyDetached, true)
        XCTAssertEqual(f.actions, 1); XCTAssertEqual(f.clock.deadlines.count, 1)
        XCTAssertEqual(f.clock.active, 0)
    }
    func testCachedNativeAssociationCannotReplaceDisappearCallbackOrSessionClear() async {
        let missing = [Self.state(terminal: true, cachedNative: true, presentationActive: true),
                       Self.state(terminal: true, cachedNative: true, sessionCleared: false),
                       Self.state(terminal: true, cachedNative: true, disappearances: 0),
                       Self.state(terminal: true, cachedNative: true, dismissals: 0)]
        for partial in missing {
            let f = Fixture(); let task = await begin(f)
            f.state = partial; f.registry.notifyChanged(f.mount); f.clock.flush()
            XCTAssertEqual(f.clock.deadlines.filter { !$0.cancelled }.count, 1)
            f.clock.expire()
            let result = await task.value
            XCTAssertEqual(result.status, .failed); XCTAssertEqual(result.reason, .timedOut)
            XCTAssertEqual(result.state, partial)
            XCTAssertEqual(f.actions, 1); XCTAssertEqual(f.clock.deadlines.count, 1)
            XCTAssertEqual(f.clock.active, 0)
        }
    }
    func testNonreciprocalNativeAssociationDoesNotProvePhysicalSheetDetach() async {
        let f = Fixture(); let task = await begin(f)
        // isSheetAttached=false can mean only one relation broke; the separate
        // both-nil witness must remain false while either relation survives.
        f.state = Self.state(terminal: true, cachedNative: true, physicallyDetached: false)
        f.registry.notifyChanged(f.mount); f.clock.flush()
        XCTAssertEqual(f.clock.deadlines.filter { !$0.cancelled }.count, 1)
        f.clock.expire()
        let result = await task.value
        XCTAssertEqual(result.status, .failed); XCTAssertEqual(result.reason, .timedOut)
        XCTAssertEqual(result.state?.isSheetAttached, false)
        XCTAssertEqual(result.state?.sheetIsPhysicallyDetached, false)
        XCTAssertEqual(f.actions, 1); XCTAssertEqual(f.clock.deadlines.count, 1)
        XCTAssertEqual(f.clock.active, 0)
    }
    func testInactivePresentationCannotDispatchThroughCachedNativeAssociation() async {
        let f = Fixture()
        f.state = Self.state(editing: true, cachedNative: true, presentationActive: false)
        let result = await f.request()
        XCTAssertEqual(result.status, .refused); XCTAssertEqual(result.reason, .detached)
        XCTAssertEqual(f.actions, 0); XCTAssertEqual(f.clock.active, 0)
    }

    func testPrematureDetachCannotPassRawCompletion() async {
        for state in [Self.state(editing: true, mounted: false), Self.state(terminal: true, early: false)] {
            let f = Fixture(); let task = await begin(f)
            f.state = state; f.registry.notifyChanged(f.mount); f.clock.flush()
            let result = await task.value
            XCTAssertEqual(result.status, .failed); XCTAssertEqual(result.reason, .detached)
            XCTAssertEqual(f.clock.active, 0)
        }
    }
    func testExpectedRawDetachWaitsForRemainingProofWithoutExtendingDeadline() async {
        for partial in [Self.state(terminal: true, writes: 0), Self.state(terminal: true, adoption: 0)] {
            let f = Fixture(); let task = await begin(f)
            f.state = partial; f.registry.notifyChanged(f.mount); f.clock.flush()
            XCTAssertEqual(f.clock.deadlines.filter { !$0.cancelled }.count, 1)
            // Incomplete terminal evidence cannot certify completion, and no
            // replacement deadline is installed by expected detach progress.
            XCTAssertEqual(f.clock.deadlines.count, 1)
            f.clock.expire()
            let result = await task.value
            XCTAssertEqual(result.reason, .timedOut); XCTAssertEqual(f.clock.active, 0)
        }
        let f = Fixture(); let task = await begin(f)
        f.state = Self.state(terminal: true, adoption: 0)
        f.registry.notifyChanged(f.mount); f.clock.flush()
        f.state = Self.state(terminal: true)
        f.registry.notifyChanged(f.mount); f.clock.flush()
        let result = await task.value
        XCTAssertEqual(result.status, .completed); XCTAssertEqual(f.clock.deadlines.count, 1)
    }
    func testCrossScenarioActionsRefuseEvenWithPermissiveRegistration() async {
        let f = Fixture()
        f.mount = f.registry.registerRaw(owner: f.owner, window: f.window, sheet: f.sheet,
            snapshot: { f.reads += 1; return f.state }, allowedActions: [.rawOpen, .settingsDone],
            action: { _ in f.actions += 1 })
        let wrongRaw = await f.request(action: .rawOpen)
        XCTAssertEqual(wrongRaw.reason, .missingAction)
        XCTAssertEqual(f.actions, 0); XCTAssertEqual(f.reads, 0)
        let state = Registry.State(phase: .saved, revision: 0, draftCount: 2, storedCount: 2,
            writeAttempts: 0, isWriterInFlight: false, isMounted: true, isVisible: true, isSheetAttached: true)
        let mount = f.registry.register(owner: f.owner, window: f.window, sheet: f.sheet,
            snapshot: { f.reads += 1; return state }, allowedActions: [.snippetsAdd],
            action: { _ in f.actions += 1 })
        let wrongS1 = await f.registry.requestRaw(scope: mount, expectedOwner: Registry.RawIdentity(f.owner), expectedWindow: Registry.RawIdentity(f.window),
            expectedSheet: Registry.RawIdentity(f.sheet), requestID: "wrong-s1", action: .settingsDone,
            expectation: .dismissed(exactRevision: 1, exactDraftGeneration: 1), timeout: 5)
        XCTAssertEqual(wrongS1.reason, .missingAction)
        XCTAssertEqual(f.actions, 0); XCTAssertEqual(f.reads, 0); XCTAssertEqual(f.clock.active, 0)
    }
    func testS1FacadeStillRejectsDetachEvenWhenRawCompletionExists() async {
        let f = Fixture()
        let s1 = Registry.State(phase: .saved, revision: 0, draftCount: 2, storedCount: 2,
            writeAttempts: 0, isWriterInFlight: false, isMounted: false, isVisible: false, isSheetAttached: false)
        let mount = f.registry.register(owner: f.owner, window: f.window, sheet: f.sheet,
            snapshot: { s1 }, action: { _ in XCTFail("Detached S1 must not dispatch") })
        let result = await f.registry.request(scope: mount, expectedOwner: f.owner, expectedWindow: f.window,
            expectedSheet: f.sheet, requestID: "s1", expectation: .ready(draftCount: 2, storedCount: 2), timeout: 5)
        XCTAssertEqual(result.status, .refused); XCTAssertEqual(result.reason, .detached)
        XCTAssertEqual(f.clock.active, 0)
    }
    func testRawWrongOwnerAndWrongExactRevisionRefuseBeforeAction() async {
        let f = Fixture()
        let wrongOwner = await f.registry.requestRaw(scope: f.mount, expectedOwner: Registry.RawIdentity(NSObject()), expectedWindow: Registry.RawIdentity(f.window),
            expectedSheet: Registry.RawIdentity(f.sheet), requestID: "wrong", action: .settingsDone,
            expectation: .dismissed(exactRevision: 1, exactDraftGeneration: 1), timeout: 5)
        XCTAssertEqual(wrongOwner.reason, .wrongOwner); XCTAssertEqual(f.reads, 0)
        let revision = await f.request(expectation: .dismissed(exactRevision: 2, exactDraftGeneration: 1))
        XCTAssertEqual(revision.reason, .invalidExpectation)
        XCTAssertEqual(f.actions, 0); XCTAssertEqual(f.clock.active, 0)
    }
    func testRawAsyncWaitDoesNotRetainExpectedOwnerWindowOrSheet() async {
        let clock = Clock(), registry = Registry(scheduler: clock)
        var owner: NSObject? = NSObject(), window: NSObject? = NSObject(), sheet: NSObject? = NSObject()
        weak var weakOwner = owner, weakWindow = window, weakSheet = sheet
        let ownerID = Registry.RawIdentity(owner!), windowID = Registry.RawIdentity(window!), sheetID = Registry.RawIdentity(sheet!)
        let mount = registry.registerRaw(owner: owner!, window: window!, sheet: sheet!,
            snapshot: { Self.state(editing: true) }, action: { _ in })
        let started = expectation(description: "Weak raw request admitted")
        clock.onScheduled = { started.fulfill() }
        let task = Task { @MainActor in
            await registry.requestRaw(scope: mount, expectedOwner: ownerID, expectedWindow: windowID,
                expectedSheet: sheetID, requestID: "weak", action: .settingsDone,
                expectation: .dismissed(exactRevision: 1, exactDraftGeneration: 1), timeout: 5)
        }
        await fulfillment(of: [started], timeout: 2)
        owner = nil; window = nil; sheet = nil
        XCTAssertNil(weakOwner); XCTAssertNil(weakWindow); XCTAssertNil(weakSheet)
        XCTAssertNil(ownerID.value); XCTAssertNil(windowID.value); XCTAssertNil(sheetID.value)
        task.cancel()
        let result = await task.value
        XCTAssertEqual(result.reason, .cancelled); XCTAssertEqual(clock.active, 0)
    }
    func testRawTimeoutCancellationAndRetirementUseExistingCleanupEngine() async {
        let timed = Fixture(); let t = await begin(timed)
        timed.clock.flush(); timed.clock.expire()
        let timeout = await t.value
        XCTAssertEqual(timeout.reason, .timedOut); XCTAssertEqual(timed.clock.active, 0)
        let cancelled = Fixture(); let c = await begin(cancelled)
        c.cancel()
        let cancellation = await c.value
        XCTAssertEqual(cancellation.reason, .cancelled); XCTAssertEqual(cancelled.clock.active, 0)
        let retired = Fixture(); let r = await begin(retired)
        retired.registry.unregister(retired.mount)
        let retirement = await r.value
        XCTAssertEqual(retirement.reason, .retired); XCTAssertEqual(retired.clock.active, 0)
    }
}
#endif

#if DEBUG
import Foundation

// The marker, registry and all fixture wiring are absent from Release.
enum AppTestDriver {
    static let registryMarker = "COMMANDEM_DEBUG_APP_TEST_DRIVER_V1"
}

@MainActor
final class AppTestDriverCancellation {
    private var action: (@MainActor () -> Void)?
    init(_ action: @escaping @MainActor () -> Void) { self.action = action }
    func cancel() {
        let captured = action
        action = nil
        captured?()
    }
}

@MainActor
protocol AppTestDriverScheduling {
    var now: TimeInterval { get }
    // Exactly one relative, monotonic deadline per admitted request.
    func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> AppTestDriverCancellation
    // Must enqueue after the current actor turn: objectWillChange is pre-mutation.
    func deferRead(_ action: @escaping @MainActor () -> Void) -> AppTestDriverCancellation
}

@MainActor
private final class AppTestDriverLiveScheduler: AppTestDriverScheduling {
    var now: TimeInterval { ProcessInfo.processInfo.systemUptime }
    func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> AppTestDriverCancellation {
        // request() admits only finite positive delays of at most 60 seconds.
        let clock = ContinuousClock()
        let deadline = clock.now.advanced(by: .nanoseconds(Int64((delay * 1_000_000_000).rounded(.up))))
        let task = Task { @MainActor in
            do { try await clock.sleep(until: deadline) } catch { return }
            guard !Task.isCancelled else { return }
            action()
        }
        return AppTestDriverCancellation { task.cancel() }
    }
    func deferRead(_ action: @escaping @MainActor () -> Void) -> AppTestDriverCancellation {
        let task = Task { @MainActor in
            guard !Task.isCancelled else { return }
            action()
        }
        return AppTestDriverCancellation { task.cancel() }
    }
}

// One mounted component, not an observable app-state mirror. The scenario
// subscribes to the actual owner's changes before exposing its mounted callback,
// forwards pre-change events here, and cancels that subscription on unmount.
// Registry callbacks and deferred work are retired together. Capture stays with
// the scenario; this registry neither owns windows nor reads preferences.
@MainActor
final class AppTestDriverRegistry {
    enum Action: String, Codable, Hashable, Sendable { case snippetsAdd = "snippets.add" }
    enum Phase: String, Codable, Sendable { case idle, editing, saving, saved, failed }
    struct State: Equatable, Codable, Sendable {
        let phase: Phase
        let revision: UInt64
        let draftCount: Int
        let storedCount: Int
        let writeAttempts: Int
        let isWriterInFlight: Bool
        let isMounted: Bool
        let isVisible: Bool
        let isSheetAttached: Bool
    }
    struct Mount: Equatable, Sendable {
        fileprivate let generation: UInt64
        var generationID: UInt64 { generation }
    }
    enum Expectation: Equatable, Sendable {
        case ready(draftCount: Int, storedCount: Int)
        case saved(draftCount: Int, storedCount: Int, minimumRevision: UInt64, minimumWriteAttempts: Int)
        fileprivate var isValid: Bool {
            switch self {
            case let .ready(draftCount, storedCount): return draftCount >= 0 && storedCount >= 0
            case let .saved(draftCount, storedCount, _, writes):
                return draftCount >= 0 && storedCount >= 0 && writes >= 0
            }
        }
        fileprivate func provesActionAfter(_ initial: State) -> Bool {
            guard case let .saved(_, _, revision, writes) = self else { return false }
            return revision > initial.revision && writes > initial.writeAttempts
        }
        fileprivate func matches(_ state: State) -> Bool {
            guard state.phase == .saved, !state.isWriterInFlight else { return false }
            switch self {
            case let .ready(draftCount, storedCount):
                return state.draftCount == draftCount && state.storedCount == storedCount
            case let .saved(draftCount, storedCount, revision, writes):
                return state.draftCount == draftCount && state.storedCount == storedCount
                    && state.revision >= revision && state.writeAttempts >= writes
            }
        }
    }
    enum Status: String, Codable, Sendable { case completed, failed, refused }
    enum Reason: String, Codable, Sendable {
        case staleMount = "stale_mount", wrongOwner = "wrong_owner", wrongWindow = "wrong_window"
        case wrongSheet = "wrong_sheet", duplicateRequest = "duplicate_request", requestLimit = "request_limit"
        case unknownAction = "unknown_action", missingAction = "missing_action", missingState = "missing_state"
        case busy, notReady = "not_ready", detached, notVisible = "not_visible", sheetDetached = "sheet_detached"
        case invalidState = "invalid_state", invalidTimeout = "invalid_timeout", invalidExpectation = "invalid_expectation"
        case actionFailed = "action_failed", storeFailure = "store_failure", timedOut = "timed_out", cancelled, retired
    }
    struct Result: Equatable, Codable, Sendable {
        let status: Status
        let reason: Reason?
        let state: State?
    }
    // Closed second slice. These are observations of the installed raw owner,
    // never a settings model or a writable app-state mirror.
    struct RawState: Equatable, Codable, Sendable {
        let phase: Phase
        let revision: UInt64
        let draftGeneration: UInt64
        let acknowledgedRevision: UInt64?
        let writeAttempts: Int
        let runtimeReadCount: Int
        let adoptionCount: Int
        let draftIsSeed: Bool
        let draftIsEdited: Bool
        let diskIsSeed: Bool
        let diskIsEdited: Bool
        let isWriterInFlight: Bool
        let isMounted: Bool
        let isVisible: Bool
        let isSheetAttached: Bool
        let bindingIsPresented: Bool
        let leafMounted: Bool
        let bindingFalseRequestCount: Int
        let onDismissCount: Int
        let leafDisappearCount: Int
        let nativeUnmountCount: Int
        let ownerRetainedCount: Int
        let earlySavingAdmitted: Bool
        let earlyDismissalRequested: Bool
        let savedStatusSeen: Bool
        // Presentation/lease semantics are independent of cached native view
        // association. Native isMounted/leafMounted/unmount facts stay intact.
        let presentationActive: Bool
        let editorSessionClearedAfterDisappear: Bool
        let sheetIsPhysicallyDetached: Bool
    }
    enum RawAction: String, Codable, Hashable, Sendable { case rawOpen = "raw.open", settingsDone = "raw.done" }
    enum RawExpectation: Equatable, Sendable {
        case opened
        case ready
        case dismissed(exactRevision: UInt64, exactDraftGeneration: UInt64)
        fileprivate var action: RawAction { self == .opened ? .rawOpen : .settingsDone }
        fileprivate func provesActionAfter(_ initial: RawState) -> Bool {
            switch self {
            case .opened: return initial.phase == .idle && !initial.bindingIsPresented && !initial.isSheetAttached
            case .ready: return false
            case let .dismissed(revision, generation):
                return initial.phase == .editing && initial.revision == revision
                    && initial.draftGeneration == generation && initial.acknowledgedRevision != revision
                    && initial.draftIsEdited && !initial.draftIsSeed && initial.diskIsSeed && !initial.diskIsEdited
                    && !initial.isWriterInFlight && initial.writeAttempts == 0
                    && initial.runtimeReadCount == 2 && initial.adoptionCount == 0
                    && initial.presentationActive && !initial.editorSessionClearedAfterDisappear
                    && !initial.sheetIsPhysicallyDetached
            }
        }
        fileprivate func acceptsDismissalProgress(_ state: RawState) -> Bool {
            guard case let .dismissed(revision, generation) = self else { return false }
            return (state.phase == .saving || state.phase == .saved)
                && state.revision == revision && state.draftGeneration == generation
                && state.draftIsEdited && !state.draftIsSeed
                && state.earlySavingAdmitted && state.earlyDismissalRequested
                && state.writeAttempts <= 1 && (2...3).contains(state.runtimeReadCount)
                && state.adoptionCount <= 1 && state.bindingFalseRequestCount <= 1
                && state.onDismissCount <= 1 && state.leafDisappearCount <= 1 && state.ownerRetainedCount <= 1
        }
        fileprivate func matches(_ state: RawState) -> Bool {
            switch self {
            case .opened:
                return state.bindingIsPresented && state.leafMounted && state.isSheetAttached
                    && state.presentationActive && !state.editorSessionClearedAfterDisappear
                    && !state.sheetIsPhysicallyDetached
            case .ready:
                return state.phase == .saved && state.acknowledgedRevision == state.revision
                    && !state.isWriterInFlight && state.draftIsSeed && !state.draftIsEdited
                    && state.diskIsSeed && !state.diskIsEdited && state.writeAttempts == 0
                    && state.runtimeReadCount == 2 && state.adoptionCount == 0
                    && state.bindingIsPresented && state.leafMounted
                    && state.presentationActive && !state.editorSessionClearedAfterDisappear
                    && !state.sheetIsPhysicallyDetached
            case let .dismissed(revision, generation):
                return state.phase == .saved && state.revision == revision && state.draftGeneration == generation
                    && state.acknowledgedRevision == revision && !state.isWriterInFlight
                    && state.draftIsEdited && !state.draftIsSeed && state.diskIsEdited && !state.diskIsSeed
                    && state.writeAttempts == 1 && state.runtimeReadCount == 3 && state.adoptionCount == 1
                    && !state.presentationActive && state.editorSessionClearedAfterDisappear
                    && state.sheetIsPhysicallyDetached && !state.isSheetAttached && !state.bindingIsPresented
                    && state.bindingFalseRequestCount == 1 && state.onDismissCount == 1
                    && state.leafDisappearCount == 1 && state.ownerRetainedCount == 0
                    && state.earlySavingAdmitted && state.earlyDismissalRequested && state.savedStatusSeen
            }
        }
    }
    struct RawResult: Equatable, Codable, Sendable {
        let status: Status
        let reason: Reason?
        let state: RawState?
    }
    // A closed sum keeps one admission/identity/deadline/cancellation engine.
    // The S1 facade above remains typed; raw terminal detach cannot enter it.
    private enum Snapshot {
        case snippets(State), raw(RawState)
        var snippets: State? { if case .snippets(let state) = self { return state }; return nil }
        var raw: RawState? { if case .raw(let state) = self { return state }; return nil }
        var failed: Bool {
            switch self { case .snippets(let state): return state.phase == .failed
            case .raw(let state): return state.phase == .failed }
        }
    }
    private enum DispatchAction: Hashable { case snippets(Action), raw(RawAction) }
    private enum Target {
        case snippets(Expectation), raw(RawExpectation)
        var isValid: Bool { if case .snippets(let expectation) = self { return expectation.isValid }; return true }
        var requiredAction: DispatchAction {
            switch self { case .snippets: return .snippets(.snippetsAdd); case .raw(let expectation): return .raw(expectation.action) }
        }
        func provesActionAfter(_ initial: Snapshot) -> Bool {
            switch (self, initial) {
            case let (.snippets(expectation), .snippets(state)):
                return state.phase == .saved && !state.isWriterInFlight && expectation.provesActionAfter(state)
            case let (.raw(expectation), .raw(state)): return expectation.provesActionAfter(state)
            default: return false
            }
        }
        func isReadyForAction(_ initial: Snapshot) -> Bool {
            switch (self, initial) {
            case let (.snippets(_), .snippets(state)): return state.phase == .saved && !state.isWriterInFlight
            case let (.raw(expectation), .raw(state)):
                switch expectation { case .opened: return state.phase == .idle
                case .ready: return false
                case .dismissed: return state.phase == .editing && !state.isWriterInFlight }
            default: return false
            }
        }
        func accepts(_ snapshot: Snapshot) -> Bool {
            switch (self, snapshot) { case (.snippets, .snippets), (.raw, .raw): return true; default: return false }
        }
        func matches(_ snapshot: Snapshot) -> Bool {
            switch (self, snapshot) {
            case let (.snippets(expectation), .snippets(state)): return expectation.matches(state)
            case let (.raw(expectation), .raw(state)): return expectation.matches(state)
            default: return false
            }
        }
    }
    private struct Completion {
        let status: Status
        let reason: Reason?
        let state: Snapshot?
    }
    final class RawIdentity {
        private(set) weak var value: AnyObject?
        init(_ value: AnyObject) { self.value = value }
    }
    private struct Entry {
        let mount: Mount
        let owner: RawIdentity
        let window: RawIdentity
        let sheet: RawIdentity
        let snapshot: @MainActor () -> Snapshot?
        let allowedActions: Set<DispatchAction>
        let action: (@MainActor (DispatchAction) throws -> Void)?
    }
    private struct Pending {
        let token: UInt64
        let mount: Mount
        let requestID: String
        let expectation: Target
        let action: DispatchAction?
        let expiresAt: TimeInterval
        var lastState: Snapshot
        let continuation: CheckedContinuation<Completion, Never>
        var deadline: AppTestDriverCancellation?
    }
    private struct DeferredRead {
        let token: UInt64
        var cancellation: AppTestDriverCancellation?
    }
    private let scheduler: any AppTestDriverScheduling
    private var generation: UInt64 = 0
    private var requestSequence: UInt64 = 0
    private var entry: Entry?
    private var pending: Pending?
    private var deferredRead: DeferredRead?
    private var seenRequestIDs = Set<String>()
    private let requestLimit = 64

    init(scheduler: (any AppTestDriverScheduling)? = nil) {
        self.scheduler = scheduler ?? AppTestDriverLiveScheduler()
    }

    @discardableResult
    func register(owner: AnyObject, window: AnyObject, sheet: AnyObject,
                  snapshot: @escaping @MainActor () -> State?,
                  allowedActions: Set<Action> = [.snippetsAdd],
                  action: (@MainActor (Action) throws -> Void)? = nil) -> Mount {
        registerShared(owner: owner, window: window, sheet: sheet,
            snapshot: { snapshot().map(Snapshot.snippets) },
            allowedActions: Set(allowedActions.map(DispatchAction.snippets)),
            action: action.map { invoke in { if case .snippets(let action) = $0 { try invoke(action) } } })
    }

    @discardableResult
    func registerRaw(owner: AnyObject, window: AnyObject, sheet: AnyObject,
                     snapshot: @escaping @MainActor () -> RawState?,
                     allowedActions: Set<RawAction> = [.settingsDone],
                     action: (@MainActor (RawAction) throws -> Void)? = nil) -> Mount {
        registerShared(owner: owner, window: window, sheet: sheet,
            snapshot: { snapshot().map(Snapshot.raw) },
            allowedActions: Set(allowedActions.map(DispatchAction.raw)),
            action: action.map { invoke in { if case .raw(let action) = $0 { try invoke(action) } } })
    }

    private func registerShared(owner: AnyObject, window: AnyObject, sheet: AnyObject,
                                snapshot: @escaping @MainActor () -> Snapshot?, allowedActions: Set<DispatchAction>,
                                action: (@MainActor (DispatchAction) throws -> Void)?) -> Mount {
        finish(status: .failed, reason: .retired, state: pending?.lastState)
        generation &+= 1
        let mount = Mount(generation: generation)
        entry = Entry(mount: mount, owner: RawIdentity(owner), window: RawIdentity(window), sheet: RawIdentity(sheet),
                      snapshot: snapshot, allowedActions: allowedActions, action: action)
        seenRequestIDs.removeAll(keepingCapacity: true)
        return mount
    }

    func unregister(_ mount: Mount) {
        guard entry?.mount == mount else { return }
        finish(status: .failed, reason: .retired, state: pending?.lastState)
        entry = nil
        seenRequestIDs.removeAll(keepingCapacity: true)
    }

    // A raw name can only resolve to the closed enum; no selector lookup or
    // fallback action exists. Unknown names invoke zero owner callbacks.
    func request(scope: Mount, expectedOwner: AnyObject, expectedWindow: AnyObject,
                 expectedSheet: AnyObject, requestID: String, actionName: String,
                 expectation: Expectation, timeout: TimeInterval) async -> Result {
        guard let action = Action(rawValue: actionName) else { return Result(status: .refused, reason: .unknownAction, state: nil) }
        return await request(scope: scope, expectedOwner: expectedOwner, expectedWindow: expectedWindow,
                             expectedSheet: expectedSheet, requestID: requestID, action: action,
                             expectation: expectation, timeout: timeout)
    }

    // Install the waiter before dispatch. One request ID is retained even after
    // failure/cancellation, so retrying it cannot repeat an action. The owner's
    // store write is not cancelled by a driver timeout or driver cancellation.
    func request(scope: Mount, expectedOwner: AnyObject, expectedWindow: AnyObject,
                 expectedSheet: AnyObject, requestID: String, action: Action? = nil,
                 expectation: Expectation, timeout: TimeInterval) async -> Result {
        let result = await requestShared(scope: scope, expectedOwner: RawIdentity(expectedOwner), expectedWindow: RawIdentity(expectedWindow),
            expectedSheet: RawIdentity(expectedSheet), requestID: requestID, action: action.map(DispatchAction.snippets),
            expectation: .snippets(expectation), timeout: timeout)
        return Result(status: result.status, reason: result.reason, state: result.state?.snippets)
    }

    func requestRaw(scope: Mount, expectedOwner: RawIdentity, expectedWindow: RawIdentity,
                    expectedSheet: RawIdentity, requestID: String, action: RawAction? = nil,
                    expectation: RawExpectation, timeout: TimeInterval) async -> RawResult {
        let result = await requestShared(scope: scope, expectedOwner: expectedOwner, expectedWindow: expectedWindow,
            expectedSheet: expectedSheet, requestID: requestID, action: action.map(DispatchAction.raw),
            expectation: .raw(expectation), timeout: timeout)
        return RawResult(status: result.status, reason: result.reason, state: result.state?.raw)
    }

    private func requestShared(scope: Mount, expectedOwner: RawIdentity, expectedWindow: RawIdentity,
                               expectedSheet: RawIdentity, requestID: String, action: DispatchAction?,
                               expectation: Target, timeout: TimeInterval) async -> Completion {
        if Task.isCancelled { return Completion(status: .failed, reason: .cancelled, state: nil) }
        guard let current = entry, current.mount == scope else { return refused(.staleMount) }
        guard expectedOwner.value != nil, current.owner.value === expectedOwner.value else { return refused(.wrongOwner) }
        guard expectedWindow.value != nil, current.window.value === expectedWindow.value else { return refused(.wrongWindow) }
        guard expectedSheet.value != nil, current.sheet.value === expectedSheet.value else { return refused(.wrongSheet) }
        guard timeout.isFinite, timeout > 0, timeout <= 60, scheduler.now.isFinite else { return refused(.invalidTimeout) }
        guard expectation.isValid else { return refused(.invalidExpectation) }
        guard !requestID.isEmpty, requestID.utf8.count <= 128 else { return refused(.invalidState) }
        guard !seenRequestIDs.contains(requestID) else { return refused(.duplicateRequest) }
        guard pending == nil else { return refused(.busy) }
        guard seenRequestIDs.count < requestLimit else { return refused(.requestLimit) }
        guard current.action != nil, current.allowedActions.contains(expectation.requiredAction),
              action.map({ $0 == expectation.requiredAction && current.allowedActions.contains($0) }) ?? true else { return refused(.missingAction) }
        seenRequestIDs.insert(requestID)
        guard let initial = current.snapshot() else { return refused(.missingState) }
        guard entry?.mount == scope else { return refused(.staleMount, state: initial) }
        guard expectation.accepts(initial) else { return refused(.invalidExpectation, state: initial) }
        if let refusal = invalidObservation(initial, target: expectation) { return refused(refusal, state: initial) }
        if initial.failed { return Completion(status: .failed, reason: .storeFailure, state: initial) }
        if action != nil {
            guard expectation.isReadyForAction(initial) else { return refused(.notReady, state: initial) }
            guard expectation.provesActionAfter(initial) else { return refused(.invalidExpectation, state: initial) }
        }
        requestSequence &+= 1
        let token = requestSequence
        let expiresAt = scheduler.now + timeout
        return await withTaskCancellationHandler(operation: {
            await withCheckedContinuation { continuation in
                // Cancellation may arrive between the first guard and this turn.
                guard !Task.isCancelled else {
                    continuation.resume(returning: Completion(status: .failed, reason: .cancelled, state: initial))
                    return
                }
                pending = Pending(token: token, mount: scope, requestID: requestID, expectation: expectation, action: action,
                                  expiresAt: expiresAt, lastState: initial, continuation: continuation, deadline: nil)
                let deadline = scheduler.schedule(after: timeout) { [weak self] in
                    guard let self, self.pending?.token == token else { return }
                    self.finish(status: .failed, reason: .timedOut, state: self.entry?.snapshot())
                }
                // Injected schedulers may deliver a deadline synchronously.
                guard pending?.token == token else { deadline.cancel(); return }
                pending?.deadline = deadline
                guard !Task.isCancelled else {
                    finish(status: .failed, reason: .cancelled, state: initial); return
                }
                do { if let action, let invoke = current.action { try invoke(action) } }
                catch {
                    if pending?.token == token { finish(status: .failed, reason: .actionFailed, state: entry?.snapshot()) }
                    return
                }
                if Task.isCancelled {
                    if pending?.token == token { finish(status: .failed, reason: .cancelled, state: entry?.snapshot()) }
                    return
                }
                scheduleRead(scope)
            }
        }, onCancel: { [weak self] in
            Task { @MainActor in
                guard let self, self.pending?.token == token else { return }
                self.cancelActive()
            }
        })
    }

    func notifyWillChange(_ mount: Mount) { scheduleRead(mount) }
    func notifyChanged(_ mount: Mount) { scheduleRead(mount) }
    func cancelActive() { finish(status: .failed, reason: .cancelled, state: entry?.snapshot()) }

    private func scheduleRead(_ mount: Mount) {
        guard entry?.mount == mount, let waiting = pending, waiting.mount == mount,
              deferredRead == nil else { return }
        let token = waiting.token
        deferredRead = DeferredRead(token: token, cancellation: nil)
        let cancellation = scheduler.deferRead { [weak self] in
            guard let self, self.deferredRead?.token == token else { return }
            self.deferredRead = nil
            self.readFresh(mount, token: token)
        }
        if deferredRead?.token == token { deferredRead?.cancellation = cancellation }
        else { cancellation.cancel() }
    }
    private func readFresh(_ mount: Mount, token: UInt64) {
        guard let current = entry, current.mount == mount, let waiting = pending,
              waiting.token == token else { return }
        // A busy owner action cannot extend the deadline by delaying timer delivery.
        if scheduler.now >= waiting.expiresAt {
            finish(status: .failed, reason: .timedOut, state: current.snapshot()); return
        }
        guard let state = current.snapshot() else { finish(status: .failed, reason: .missingState, state: nil); return }
        guard entry?.mount == mount, pending?.token == token else { return }
        pending?.lastState = state
        guard scheduler.now < waiting.expiresAt else {
            finish(status: .failed, reason: .timedOut, state: state); return
        }
        if let reason = invalidObservation(state, target: waiting.expectation, dispatchedAction: waiting.action) { finish(status: .failed, reason: reason, state: state) }
        else if state.failed { finish(status: .failed, reason: .storeFailure, state: state) }
        else if waiting.expectation.matches(state) { finish(status: .completed, reason: nil, state: state) }
    }
    private func invalidObservation(_ state: Snapshot, target: Target, dispatchedAction: DispatchAction? = nil) -> Reason? {
        switch state {
        case .snippets(let state): return invalidObservation(state)
        case .raw(let state):
            guard [state.writeAttempts, state.runtimeReadCount, state.adoptionCount, state.bindingFalseRequestCount,
                   state.onDismissCount, state.leafDisappearCount, state.nativeUnmountCount,
                   state.ownerRetainedCount].allSatisfy({ $0 >= 0 }) else { return .invalidState }
            // Done physically detaches before all publication/adoption callbacks
            // finish. Only this admitted raw action may await that exact draft's
            // dismissal progress; the unchanged deadline and full terminal
            // predicate still decide completion. S1 never enters this branch.
            if dispatchedAction == .raw(.settingsDone), case .raw(let expectation) = target,
               expectation.acceptsDismissalProgress(state) { return nil }
            guard state.isMounted else { return .detached }
            guard state.isVisible else { return .notVisible }
            if case .raw(.opened) = target { return nil }
            guard state.isSheetAttached else { return .sheetDetached }
            guard state.bindingIsPresented, state.leafMounted, state.presentationActive,
                  !state.editorSessionClearedAfterDisappear, !state.sheetIsPhysicallyDetached else { return .detached }
            return nil
        }
    }
    private func invalidObservation(_ state: State) -> Reason? {
        guard state.draftCount >= 0, state.storedCount >= 0, state.writeAttempts >= 0 else { return .invalidState }
        guard state.isMounted else { return .detached }
        guard state.isVisible else { return .notVisible }
        guard state.isSheetAttached else { return .sheetDetached }
        return nil
    }
    private func refused(_ reason: Reason, state: Snapshot? = nil) -> Completion {
        Completion(status: .refused, reason: reason, state: state)
    }
    private func finish(status: Status, reason: Reason?, state: Snapshot?) {
        guard let captured = pending else { return }
        pending = nil
        let read = deferredRead
        deferredRead = nil
        read?.cancellation?.cancel()
        captured.deadline?.cancel()
        captured.continuation.resume(returning: Completion(status: status, reason: reason, state: state))
    }
}
#endif

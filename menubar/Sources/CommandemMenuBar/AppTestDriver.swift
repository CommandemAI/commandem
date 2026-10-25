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
    private final class Identity {
        weak var value: AnyObject?
        init(_ value: AnyObject) { self.value = value }
    }
    private struct Entry {
        let mount: Mount
        let owner: Identity
        let window: Identity
        let sheet: Identity
        let snapshot: @MainActor () -> State?
        let allowedActions: Set<Action>
        let action: (@MainActor (Action) throws -> Void)?
    }
    private struct Pending {
        let token: UInt64
        let mount: Mount
        let requestID: String
        let expectation: Expectation
        let expiresAt: TimeInterval
        var lastState: State
        let continuation: CheckedContinuation<Result, Never>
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
        finish(status: .failed, reason: .retired, state: pending?.lastState)
        generation &+= 1
        let mount = Mount(generation: generation)
        entry = Entry(mount: mount, owner: Identity(owner), window: Identity(window), sheet: Identity(sheet),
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
        guard let action = Action(rawValue: actionName) else { return refused(.unknownAction) }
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
        if Task.isCancelled { return Result(status: .failed, reason: .cancelled, state: nil) }
        guard let current = entry, current.mount == scope else { return refused(.staleMount) }
        guard current.owner.value === expectedOwner else { return refused(.wrongOwner) }
        guard current.window.value === expectedWindow else { return refused(.wrongWindow) }
        guard current.sheet.value === expectedSheet else { return refused(.wrongSheet) }
        guard timeout.isFinite, timeout > 0, timeout <= 60, scheduler.now.isFinite else { return refused(.invalidTimeout) }
        guard expectation.isValid else { return refused(.invalidExpectation) }
        guard !requestID.isEmpty, requestID.utf8.count <= 128 else { return refused(.invalidState) }
        guard !seenRequestIDs.contains(requestID) else { return refused(.duplicateRequest) }
        guard pending == nil else { return refused(.busy) }
        guard seenRequestIDs.count < requestLimit else { return refused(.requestLimit) }
        guard current.action != nil, current.allowedActions.contains(.snippetsAdd),
              action.map({ current.allowedActions.contains($0) }) ?? true else { return refused(.missingAction) }
        seenRequestIDs.insert(requestID)
        guard let initial = current.snapshot() else { return refused(.missingState) }
        guard entry?.mount == scope else { return refused(.staleMount, state: initial) }
        if let refusal = invalidObservation(initial) { return refused(refusal, state: initial) }
        if initial.phase == .failed { return Result(status: .failed, reason: .storeFailure, state: initial) }
        if action != nil {
            guard initial.phase == .saved, !initial.isWriterInFlight else { return refused(.notReady, state: initial) }
            guard expectation.provesActionAfter(initial) else { return refused(.invalidExpectation, state: initial) }
        }
        requestSequence &+= 1
        let token = requestSequence
        let expiresAt = scheduler.now + timeout
        return await withTaskCancellationHandler(operation: {
            await withCheckedContinuation { continuation in
                // Cancellation may arrive between the first guard and this turn.
                guard !Task.isCancelled else {
                    continuation.resume(returning: Result(status: .failed, reason: .cancelled, state: initial))
                    return
                }
                pending = Pending(token: token, mount: scope, requestID: requestID, expectation: expectation,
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
        if let reason = invalidObservation(state) { finish(status: .failed, reason: reason, state: state) }
        else if state.phase == .failed { finish(status: .failed, reason: .storeFailure, state: state) }
        else if waiting.expectation.matches(state) { finish(status: .completed, reason: nil, state: state) }
    }
    private func invalidObservation(_ state: State) -> Reason? {
        guard state.draftCount >= 0, state.storedCount >= 0, state.writeAttempts >= 0 else { return .invalidState }
        guard state.isMounted else { return .detached }
        guard state.isVisible else { return .notVisible }
        guard state.isSheetAttached else { return .sheetDetached }
        return nil
    }
    private func refused(_ reason: Reason, state: State? = nil) -> Result {
        Result(status: .refused, reason: reason, state: state)
    }
    private func finish(status: Status, reason: Reason?, state: State?) {
        guard let captured = pending else { return }
        pending = nil
        let read = deferredRead
        deferredRead = nil
        read?.cancellation?.cancel()
        captured.deadline?.cancel()
        captured.continuation.resume(returning: Result(status: status, reason: reason, state: state))
    }
}
#endif

import Combine
import Foundation

// Store acceptance only: Saved does not certify an eventual disk/fsync result.
enum SettingsAutosavePhase: Equatable { case saved, editing, saving, failed }
enum SettingsAutosaveEditKind: Equatable { case text, discrete }

@MainActor
final class SettingsAutosaveCancellation {
    private var action: (@MainActor () -> Void)?
    init(_ action: @escaping @MainActor () -> Void) { self.action = action }
    func cancel() {
        let captured = action
        action = nil
        captured?()
    }
}

@MainActor
protocol SettingsAutosaveScheduling {
    func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> SettingsAutosaveCancellation
}

@MainActor
private final class LiveSettingsAutosaveScheduler: SettingsAutosaveScheduling {
    func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> SettingsAutosaveCancellation {
        let seconds = delay.isFinite ? max(0, delay) : 0.4
        let nanoseconds = UInt64(min(seconds * 1_000_000_000, Double(UInt64.max / 2)))
        let task = Task { @MainActor in
            do { try await Task.sleep(nanoseconds: nanoseconds) } catch { return }
            guard !Task.isCancelled else { return }
            action()
        }
        return SettingsAutosaveCancellation { task.cancel() }
    }
}

// One editor-owned state machine, independent of SwiftUI body/layout. All
// Value snapshots and callbacks stay on MainActor. Timer cancellation is best
// effort, so every callback also checks the latest revision before acting.
@MainActor
final class SettingsAutosaveController<Value: Equatable>: ObservableObject {
    typealias Writer = @MainActor (Value) async throws -> Void
    typealias Validator = @MainActor (Value) throws -> Void

    @Published private(set) var draft: Value
    @Published private(set) var persisted: Value
    @Published private(set) var phase: SettingsAutosavePhase = .saved
    @Published private(set) var errorMessage: String?
    private(set) var revision: UInt64 = 0
    private(set) var acknowledgedRevision: UInt64 = 0

    var isWriterInFlight: Bool { inFlight != nil }
    var hasUnsavedChanges: Bool {
        pending != nil || inFlight != nil || failed != nil || !persistedIsKnown || draft != persisted
    }

    private struct Intent {
        let revision: UInt64
        let value: Value
        let writer: Writer
        let forced: Bool
        var ready: Bool
    }
    private let debounce: TimeInterval
    private let scheduler: any SettingsAutosaveScheduling
    private let validate: Validator
    private let write: Writer
    private var debounceToken: SettingsAutosaveCancellation?
    private var pending: Intent?
    private var failed: Intent?
    private var inFlight: Intent?
    private var ownedTask: Task<Void, Never>?
    private var attempt: UInt64 = 0
    // A throwing writer may have partially changed its store. Do not use an
    // old accepted value to deduplicate a later explicit restoration attempt.
    private var persistedIsKnown = true

    init(initialValue: Value,
         debounce: TimeInterval = 0.4,
         scheduler: (any SettingsAutosaveScheduling)? = nil,
         validate: @escaping Validator = { _ in },
         writer: @escaping Writer) {
        draft = initialValue
        persisted = initialValue
        self.debounce = debounce.isFinite && debounce >= 0 ? debounce : 0.4
        self.scheduler = scheduler ?? LiveSettingsAutosaveScheduler()
        self.validate = validate
        write = writer
    }

    // Hydration is initial loading, never a persisted-value subscription that
    // can overwrite an edited/failed draft or acknowledge someone else's write.
    @discardableResult
    func hydrate(_ value: Value) -> Bool {
        guard revision == 0, pending == nil, inFlight == nil, failed == nil else { return false }
        draft = value
        persisted = value
        persistedIsKnown = true
        errorMessage = nil
        phase = .saved
        return true
    }

    // Explicit user Reload only, never an external-store subscription. A
    // running writer is not cancelled; acceptance requires quiescence and the
    // unchanged revision ticket captured before the fresh observation.
    @discardableResult
    func adoptObservedValue(_ value: Value, ifRevision expectedRevision: UInt64) -> Bool {
        guard revision == expectedRevision, inFlight == nil else { return false }
        cancelDebounce()
        revision &+= 1
        attempt &+= 1
        pending = nil
        failed = nil
        draft = value
        persisted = value
        persistedIsKnown = true
        acknowledgedRevision = revision
        errorMessage = nil
        updatePhase()
        return true
    }

    func edit(_ value: Value, kind: SettingsAutosaveEditKind) {
        guard value != draft else { return }
        submit(value, ready: kind == .discrete, writer: write, forced: false)
    }

    // Explicit reset operations share the serial writer lane. An override is
    // forced even when its logical value equals persisted: removeObject must
    // remain a removal, not be skipped or replaced by a defaults-value write.
    func reset(_ value: Value, writer resetWriter: Writer? = nil) {
        submit(value, ready: true, writer: resetWriter ?? write, forced: resetWriter != nil)
    }

    func flush() {
        guard var intent = pending else { return } // Failed intents need Retry.
        cancelDebounce()
        intent.ready = true
        pending = intent
        pump()
    }

    func retry() {
        guard var intent = failed, intent.revision == revision else { return }
        cancelDebounce()
        failed = nil
        errorMessage = nil
        intent.ready = true
        pending = intent
        pump()
    }

    private func cancelDebounce() {
        debounceToken?.cancel()
        debounceToken = nil
    }

    private func submit(_ value: Value, ready: Bool, writer: @escaping Writer, forced: Bool) {
        cancelDebounce()
        revision &+= 1
        draft = value
        failed = nil
        errorMessage = nil
        let intent = Intent(revision: revision, value: value, writer: writer, forced: forced, ready: ready)
        pending = intent
        // This is safe only when no older owned write can change the store.
        if inFlight == nil && persistedIsKnown && !forced && value == persisted {
            pending = nil
            updatePhase()
            return
        }
        if ready {
            pump()
        } else {
            let scheduledRevision = intent.revision
            debounceToken = scheduler.schedule(after: debounce) { [weak self] in
                guard let self, var current = self.pending,
                      current.revision == scheduledRevision,
                      self.revision == scheduledRevision, !current.ready else { return }
                self.debounceToken = nil
                current.ready = true
                self.pending = current
                self.pump()
            }
            updatePhase()
        }
    }

    private func pump() {
        guard inFlight == nil, let intent = pending, intent.ready else {
            updatePhase()
            return
        }
        if persistedIsKnown && !intent.forced && intent.value == persisted {
            pending = nil
            updatePhase()
            return
        }
        do {
            try validate(intent.value)
        } catch {
            guard pending?.revision == intent.revision, revision == intent.revision else {
                updatePhase()
                return
            }
            pending = nil
            failed = intent
            errorMessage = failureMessage(error)
            updatePhase()
            return
        }
        // A validator is injected code. If it changed the intent, never launch
        // the previously captured operation after validating a different draft.
        guard pending?.revision == intent.revision, revision == intent.revision else {
            updatePhase()
            return
        }
        pending = nil
        inFlight = intent
        attempt &+= 1
        let ownedAttempt = attempt
        updatePhase()
        // Strong ownership is deliberate until this operation and any queued
        // latest flush finish. finish clears the Task reference at terminal;
        // there is no self-retaining lifetime after a completed/failed chain.
        ownedTask = Task { @MainActor [self] in
            let result: Result<Void, Error>
            do {
                try await intent.writer(intent.value)
                result = .success(())
            } catch {
                result = .failure(error)
            }
            finish(intent, attempt: ownedAttempt, result: result)
        }
    }

    private func finish(_ intent: Intent, attempt ownedAttempt: UInt64, result: Result<Void, Error>) {
        guard attempt == ownedAttempt, inFlight?.revision == intent.revision else { return }
        inFlight = nil
        ownedTask = nil
        switch result {
        case .success:
            persisted = intent.value
            persistedIsKnown = true
            acknowledgedRevision = intent.revision
            if revision == intent.revision && pending == nil {
                failed = nil
                errorMessage = nil
            }
        case .failure(let error):
            persistedIsKnown = false
            if revision == intent.revision && pending == nil {
                failed = intent
                errorMessage = failureMessage(error)
            }
        }
        // No automatic retry of this failed intent. Only a distinct queued
        // user intent can continue; otherwise Retry must be explicit.
        pump()
    }

    private func failureMessage(_ error: Error) -> String {
        let message = error.localizedDescription
        return message.isEmpty ? "Could not save. Retry to try again." : message
    }

    private func updatePhase() {
        if failed?.revision == revision {
            phase = .failed
        } else if let pending, !pending.ready {
            phase = .editing
        } else if inFlight != nil || pending != nil {
            phase = .saving
        } else if persistedIsKnown && draft == persisted {
            phase = .saved
        } else {
            phase = .editing
        }
    }
}

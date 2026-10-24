#if DEBUG
import Foundation

/// An explicit fixture-only bridge into the actual .task-installed SwiftUI State.
/// This invokes the existing pipeline; it does not certify native button delivery.
@MainActor
final class GuidedCreationFixtureProbe {
    struct Snapshot {
        let creating: Bool
        let finished: Bool
        let canCreate: Bool
        let progress: [GuidedStepItem.State]
    }

    private var startAction: (() -> Task<Void, Never>?)?
    private var readAction: (() -> Snapshot)?
    private var ownedTask: Task<Void, Never>?
    private(set) var startCount = 0
    private(set) var completionCount = 0
    private(set) var terminalSnapshot: Snapshot?

    var isInstalled: Bool { startAction != nil && readAction != nil }
    var isRunning: Bool { ownedTask != nil }
    var snapshot: Snapshot? { readAction?() }

    func install(start: @escaping () -> Task<Void, Never>?, readSnapshot: @escaping () -> Snapshot) {
        guard !isInstalled, startCount == 0 else { return }
        startAction = start
        readAction = readSnapshot
    }

    /// Acceptance only queues the owned actual Task. Ledger and installed State
    /// provide the action/completion witness, never this return value alone.
    @discardableResult
    func startOnce() -> Bool {
        guard startCount == 0, ownedTask == nil, snapshot?.canCreate == true,
              let action = startAction, let task = action() else { return false }
        ownedTask = task
        startCount = 1
        return true
    }

    func complete() {
        guard startCount == 1, ownedTask != nil, completionCount == 0 else { return }
        terminalSnapshot = readAction?()
        completionCount = 1
        ownedTask = nil
    }

    /// Fixture teardown joins first, then breaks captured View/probe callbacks.
    @discardableResult
    func uninstall() -> Bool {
        guard ownedTask == nil else { return false }
        startAction = nil
        readAction = nil
        return true
    }
}
#endif

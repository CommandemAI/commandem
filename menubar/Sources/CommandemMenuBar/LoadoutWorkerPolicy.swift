import Foundation

/// Pure request policy. These values are requested Commandem workers, not
/// effective environment ceilings, global admission slots or provider children.
enum LoadoutWorkerPolicy {
    static let maximumCount = 16
    static let defaultCount = 3

    static func isValidCount(_ count: Int?) -> Bool {
        guard let count else { return true }
        return (1...maximumCount).contains(count)
    }

    /// Mutable structs can bypass decoding; application must check this
    /// before its first command or local preference write.
    static func validationError(workerCount: Int?) -> String? {
        isValidCount(workerCount) ? nil
            : "Loadout worker count must be an integer from 1 to 16."
    }

    /// The caller must pass only WorkModeStore.activeGlobalKey's value,
    /// never the pane/project precedence resolver. Unknown or ambiguous IDs
    /// do not silently pick another Loadout. Identity bytes are not normalized.
    static func globalLoadout(loadouts: [WorkMode],
                              activeGlobalID: String?) -> WorkMode? {
        guard let activeGlobalID, !activeGlobalID.isEmpty else { return nil }
        let identity = Data(activeGlobalID.utf8)
        let matches = loadouts.filter { Data($0.id.utf8) == identity }
        return matches.count == 1 ? matches[0] : nil
    }

    static func globalCount(loadouts: [WorkMode],
                            activeGlobalID: String?) -> Int? {
        guard let mode = globalLoadout(loadouts: loadouts,
                                       activeGlobalID: activeGlobalID),
              let count = mode.workerCount, isValidCount(count) else { return nil }
        return count
    }

    /// Invocation requests are bounded, without mutating stored Loadouts.
    /// An explicit override wins; invalid saved counts do not gain authority.
    static func resolvedCount(override: Int?, globalCount: Int?,
                              fallback: Int = defaultCount) -> Int {
        if let override { return boundedRequest(override) }
        if let globalCount, isValidCount(globalCount) { return globalCount }
        return boundedRequest(fallback)
    }

    private static func boundedRequest(_ count: Int) -> Int {
        min(maximumCount, max(1, count))
    }

    /// This is a value clone only: no save, activation, launch or defaults write.
    /// Existing routing, effort, accounts, fallbacks and all safety data remain
    /// value identical. Routing-only application is a separate boundary.
    static func cloneHighThroughput(_ selected: WorkMode,
                                    id: String = UUID().uuidString) -> WorkMode {
        var clone = selected
        clone.id = id
        clone.name = "High Throughput"
        clone.summary = "Bounded parallel capacity with the selected routing."
        clone.symbol = "bolt.fill"
        clone.builtIn = false
        clone.workerCount = maximumCount
        clone.applicationPolicy = .routingOnly
        return clone
    }
}

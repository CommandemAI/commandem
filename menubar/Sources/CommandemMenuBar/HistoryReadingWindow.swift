import Foundation

// EXTERNAL DRAFT ONLY. No application integration or execution acceptance.
// Identity and source order are supplied by the validated history adapter.
// This selector never reads content, correlates tools, or controls a live turn.
struct HistoryReadingWindow {
    struct Entry: Equatable {
        let id: UUID
        // Same row-cost policy as the default renderer. Compute once per
        // immutable display revision, outside a hot parent-view/token path.
        let cost: Int
    }

    struct Token: Equatable {
        let presentation: UUID
        let publication: UInt64
        let interaction: UInt64
    }

    struct Evidence {
        let token: Token
        let currentIDs: [UUID] // exact currently painted source-order window
        let anchorID: UUID
        let visibleIDs: Set<UUID>
        // Include the rows needed below the anchor to preserve a complete
        // viewport, selection/find targets, and stable neighboring coverage.
        let requiredCoverageIDs: Set<UUID>
        let protectedIDs: Set<UUID>
        let provenAboveViewport: Set<UUID>
        let provenBelowViewport: Set<UUID>
        // Native caller has measured every painted component and qualified
        // viewport coverage. A pure helper cannot manufacture this proof.
        let coverageComplete: Bool
        // Present only after the exact renderer installation is validated.
        // Legacy geometry evidence keeps strict source-order validation.
        var sourceProjection: TranscriptDoc.SourceProjection? = nil
    }

    enum Direction { case older, newer }
    enum Rejection: Error, Equatable {
        case staleEvidence, incompleteCoverage, invalidInventory, invalidCurrent
        case invalidEvidence, anchorMissing, protectedBudget, candidateLimit
        case noProgress
    }

    struct Selection: Equatable {
        let ids: [UUID]
        let anchorID: UUID
        let cost: Int
        let hasCachedBefore: Bool
        let hasCachedAfter: Bool
        let hasUnloadedBefore: Bool
        let hasUnloadedAfter: Bool
    }

    static let maximumPaintedRows = 60
    static let maximumPaintedCost = 12_000
    static let maximumCandidateRows = 120
    static let maximumInventoryRows = 700 // existing500 tail + separate200 cache
    static let step = 40

    // `ordered` is ONE continuous loaded run, oldest first. If the page store
    // has an unloaded newer gap, do not append the separated live tail to this
    // array. Gap markers belong to the caller's explicit presentation state.
    // The caller rechecks token at publication and at every anchor-restore pass.
    static func select(ordered: [Entry], direction: Direction,
                       evidence: Evidence, currentToken: Token,
                       hasUnloadedBefore: Bool, hasUnloadedAfter: Bool)
        -> Result<Selection, Rejection> {
        guard evidence.token == currentToken else { return .failure(.staleEvidence) }
        guard evidence.coverageComplete else { return .failure(.incompleteCoverage) }
        guard !ordered.isEmpty, ordered.count <= maximumInventoryRows,
              ordered.allSatisfy({ $0.cost >= 0 }),
              Set(ordered.map(\.id)).count == ordered.count else {
            return .failure(.invalidInventory)
        }
        let index = Dictionary(uniqueKeysWithValues: ordered.enumerated().map { ($0.element.id, $0.offset) })
        let current = evidence.currentIDs
        guard !current.isEmpty, current.count <= maximumPaintedRows,
              Set(current).count == current.count,
              let currentLow = current.first.flatMap({ index[$0] }),
              let currentHigh = current.last.flatMap({ index[$0] }),
              currentHigh >= currentLow,
              currentHigh - currentLow + 1 == current.count,
              Array(ordered[currentLow...currentHigh].map(\.id)) == current else {
            return .failure(.invalidCurrent)
        }
        let currentSet = Set(current)
        let geometryIndex: [UUID: Int]
        let visibleMembers: Set<UUID>
        if let projection = evidence.sourceProjection {
            let painted = projection.orderedPaintedRepresentativeIDs
            guard projection.allSourceIDs == current,
                  !painted.isEmpty, Set(painted).count == painted.count,
                  Set(painted).isSubset(of: currentSet),
                  evidence.visibleIDs.isSubset(of: Set(painted)) else {
                return .failure(.invalidEvidence)
            }
            let paintedIndex = Dictionary(uniqueKeysWithValues:
                painted.enumerated().map { ($0.element, $0.offset) })
            var mapped: [UUID: Int] = [:]
            var seen = Set<UUID>()
            for id in current {
                guard let representative = projection.representativeID(forSource: id),
                      let position = paintedIndex[representative] else {
                    return .failure(.invalidEvidence)
                }
                mapped[id] = position
                if evidence.visibleIDs.contains(representative) { seen.insert(id) }
            }
            geometryIndex = mapped
            visibleMembers = seen
        } else {
            geometryIndex = index
            visibleMembers = evidence.visibleIDs
        }
        guard evidence.visibleIDs.contains(evidence.anchorID),
              currentSet.contains(evidence.anchorID) else { return .failure(.anchorMissing) }
        let above = evidence.provenAboveViewport
        let below = evidence.provenBelowViewport
        let protected = evidence.visibleIDs.union(evidence.requiredCoverageIDs).union(evidence.protectedIDs)
        guard !evidence.visibleIDs.isEmpty,
              protected.isSubset(of: currentSet),
              above.isSubset(of: currentSet), below.isSubset(of: currentSet),
              above.isDisjoint(with: below),
              above.isDisjoint(with: evidence.visibleIDs),
              below.isDisjoint(with: evidence.visibleIDs) else { return .failure(.invalidEvidence) }
        let visibleIndices = evidence.visibleIDs.compactMap { geometryIndex[$0] }
        guard let firstVisible = visibleIndices.min(), let lastVisible = visibleIndices.max(),
              above.allSatisfy({ geometryIndex[$0]! < firstVisible }),
              below.allSatisfy({ geometryIndex[$0]! > lastVisible }) else { return .failure(.invalidEvidence) }

        // An unmeasured row is pinned, never classified as below by !visible.
        // Renderer-proven aliases of a visible block are measured too. During
        // directional navigation, measured trailing coverage may leave the
        // bounded window; the exact anchor and explicit selection/find pins
        // remain. Reverse navigation reloads the evicted side under the same
        // rules. Unknown rows never become evictable merely to make progress.
        let unknown = currentSet.subtracting(above.union(below).union(visibleMembers))
        let required = evidence.protectedIDs.union(unknown).union([evidence.anchorID])
        let requiredIndices = required.compactMap { index[$0] }
        guard var low = requiredIndices.min(), var high = requiredIndices.max() else {
            return .failure(.anchorMissing)
        }
        guard high - low + 1 <= maximumPaintedRows else { return .failure(.protectedBudget) }
        var cost = 0
        for entry in ordered[low...high] {
            guard entry.cost <= maximumPaintedCost,
                  cost <= maximumPaintedCost - entry.cost else { return .failure(.protectedBudget) }
            cost += entry.cost
        }

        let candidateLow: Int
        let candidateHigh: Int
        switch direction {
        case .older:
            candidateLow = max(0, currentLow - step)
            candidateHigh = currentHigh
        case .newer:
            candidateLow = currentLow
            candidateHigh = min(ordered.count - 1, currentHigh + step)
        }
        guard candidateHigh - candidateLow + 1 <= maximumCandidateRows else {
            return .failure(.candidateLimit)
        }
        func canAdd(_ i: Int) -> Bool {
            high - low + 1 < maximumPaintedRows
                && ordered[i].cost <= maximumPaintedCost
                && cost <= maximumPaintedCost - ordered[i].cost
        }
        switch direction {
        case .older:
            while low > candidateLow, canAdd(low - 1) { low -= 1; cost += ordered[low].cost }
            // Retain as much current lower coverage as the fixed budget allows.
            while high < currentHigh, canAdd(high + 1) { high += 1; cost += ordered[high].cost }
            guard low < currentLow else { return .failure(.noProgress) }
        case .newer:
            while high < candidateHigh, canAdd(high + 1) { high += 1; cost += ordered[high].cost }
            while low > currentLow, canAdd(low - 1) { low -= 1; cost += ordered[low].cost }
            guard high > currentHigh else { return .failure(.noProgress) }
        }
        let ids = ordered[low...high].map(\.id)
        // Self-contained invariant guard, not a substitute for native layout.
        guard required.isSubset(of: Set(ids)), ids.contains(evidence.anchorID),
              ids.count <= maximumPaintedRows, cost <= maximumPaintedCost else {
            return .failure(.protectedBudget)
        }
        return .success(Selection(ids: ids, anchorID: evidence.anchorID, cost: cost,
                                  hasCachedBefore: low > 0,
                                  hasCachedAfter: high < ordered.count - 1,
                                  hasUnloadedBefore: hasUnloadedBefore,
                                  hasUnloadedAfter: hasUnloadedAfter))
    }
}

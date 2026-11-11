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
        var activity: String? = nil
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
    static let maximumPaintedSourceRows = 800
    static let maximumCandidateRows = 120
    static let maximumInventoryRows = 1_300 // existing500 tail + separate800 cache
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
        guard !current.isEmpty, current.count <= maximumPaintedSourceRows,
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
        let measuredMembers: Set<UUID>
        if let projection = evidence.sourceProjection {
            let painted = projection.orderedPaintedRepresentativeIDs
            guard projection.allSourceIDs == current, projection.isBoundedReadingDocument,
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
                if evidence.visibleIDs.contains(representative)
                    || evidence.provenAboveViewport.contains(representative)
                    || evidence.provenBelowViewport.contains(representative) { seen.insert(id) }
            }
            geometryIndex = mapped
            measuredMembers = seen
        } else {
            guard current.count <= maximumPaintedRows else { return .failure(.invalidCurrent) }
            geometryIndex = index
            measuredMembers = evidence.visibleIDs.union(evidence.provenAboveViewport).union(evidence.provenBelowViewport)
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
        let unknown = currentSet.subtracting(measuredMembers)
        let required = evidence.protectedIDs.union(unknown).union([evidence.anchorID])
        let units = SavedHistoryReadingUnits.make(ordered)
        let unitForIndex = Dictionary(uniqueKeysWithValues: units.enumerated().flatMap { unit, value in
            value.range.map { ($0, unit) }
        })
        let requiredIndices = required.compactMap { index[$0].flatMap { unitForIndex[$0] } }
        guard var low = requiredIndices.min(), var high = requiredIndices.max(),
              let currentUnitLow = unitForIndex[currentLow], let currentUnitHigh = unitForIndex[currentHigh] else {
            return .failure(.anchorMissing)
        }
        func bounds(_ low: Int, _ high: Int) -> Range<Int> { units[low].range.lowerBound..<units[high].range.upperBound }
        func totalCost(_ low: Int, _ high: Int) -> Int? {
            guard high - low + 1 <= maximumPaintedRows, bounds(low, high).count <= maximumPaintedSourceRows else { return nil }
            var sum = 0
            for unit in units[low...high] {
                guard unit.cost >= 0, unit.cost <= maximumPaintedCost - sum else { return nil }
                sum += unit.cost
            }
            return sum
        }
        guard var cost = totalCost(low, high) else { return .failure(.protectedBudget) }
        let candidateLow: Int, candidateHigh: Int
        switch direction {
        case .older: candidateLow = max(0, currentUnitLow - step); candidateHigh = currentUnitHigh
        case .newer: candidateLow = currentUnitLow; candidateHigh = min(units.count - 1, currentUnitHigh + step)
        }
        guard candidateHigh - candidateLow + 1 <= maximumCandidateRows else { return .failure(.candidateLimit) }
        switch direction {
        case .older:
            while low > candidateLow, let nextCost = totalCost(low - 1, high) { low -= 1; cost = nextCost }
            // Restore current coverage before deciding whether this action
            // navigates to a cached predecessor. A shrink without an older
            // source unit can drop visible coverage and block the actual page
            // request at native publication. No predecessor means noProgress:
            // the controller then owns the bounded source fetch instead.
            while high < currentUnitHigh, let nextCost = totalCost(low, high + 1) { high += 1; cost = nextCost }
            guard low < currentUnitLow else { return .failure(.noProgress) }
        case .newer:
            while high < candidateHigh, let nextCost = totalCost(low, high + 1) { high += 1; cost = nextCost }
            while low > currentUnitLow, let nextCost = totalCost(low - 1, high) { low -= 1; cost = nextCost }
            guard high > currentUnitHigh else { return .failure(.noProgress) }
        }
        let ids = ordered[bounds(low, high)].map(\.id)
        guard required.isSubset(of: Set(ids)), ids.contains(evidence.anchorID),
              SavedHistoryReadingUnits.bounded(Array(ordered[bounds(low, high)])) else { return .failure(.protectedBudget) }
        return .success(Selection(ids: ids, anchorID: evidence.anchorID, cost: cost,
                                  hasCachedBefore: low > 0,
                                  hasCachedAfter: high < units.count - 1,
                                  hasUnloadedBefore: hasUnloadedBefore,
                                  hasUnloadedAfter: hasUnloadedAfter))
    }
}

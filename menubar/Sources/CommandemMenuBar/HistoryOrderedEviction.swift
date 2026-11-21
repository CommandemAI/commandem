import Foundation

// EXTERNAL R2 ONLY. Pure bounded source-order proof, no observer or geometry
// measurement. Native sequential placement and complete coverage are PREMISES.
enum HistoryOrderedEviction {
    enum Placement: Equatable { case unqualified, sequentialSourceBlocks }
    struct Entry: Equatable {
        var id: UUID
        var sourceID: String?
        var revision: String?
        var resident: Bool
    }
    struct Run: Equatable {
        var id: UUID
        var entries: [Entry] // ONE continuous run, oldest first
        var continuous: Bool
        var hasNewerGap: Bool
        var baselineIDs: Set<UUID>
        var baselineSources: Set<String>
    }
    struct Binding: Equatable {
        var installed: UUID
        var intentBinding: UUID
        var currentScope: HistoryPageStore.Scope
        var installedScope: HistoryPageStore.Scope
        var request: HistoryPageStore.Request
        var inFlight: HistoryPageStore.Request?
        var storeGeneration: UInt64
        var cursor: String?
        var representation: String
        var inputRepresentation: String
        var executable: String
        var inputExecutable: String
        var intentRun: UUID
        var intentToken: HistoryReadingWindow.Token
        var cancelled: Bool
    }
    struct Frame: Equatable {
        var token: HistoryReadingWindow.Token
        var currentIDs: [UUID]
        var anchorID: UUID
        var visibleIDs: Set<UUID>
        var requiredCoverageIDs: Set<UUID>
        var protectedIDs: Set<UUID>
        var provenAboveViewport: Set<UUID>
        var provenBelowViewport: Set<UUID>
        var coverageComplete: Bool
        var placement: Placement
        var sourceProjection: TranscriptDoc.SourceProjection?
        init(_ evidence: HistoryReadingWindow.Evidence, placement: Placement) {
            token = evidence.token; currentIDs = evidence.currentIDs; anchorID = evidence.anchorID
            visibleIDs = evidence.visibleIDs; requiredCoverageIDs = evidence.requiredCoverageIDs
            protectedIDs = evidence.protectedIDs; provenAboveViewport = evidence.provenAboveViewport
            provenBelowViewport = evidence.provenBelowViewport; coverageComplete = evidence.coverageComplete
            self.placement = placement
            sourceProjection = evidence.sourceProjection
        }
        static func == (lhs: Frame, rhs: Frame) -> Bool {
            lhs.token == rhs.token && lhs.currentIDs == rhs.currentIDs && lhs.anchorID == rhs.anchorID
                && lhs.visibleIDs == rhs.visibleIDs && lhs.requiredCoverageIDs == rhs.requiredCoverageIDs
                && lhs.protectedIDs == rhs.protectedIDs && lhs.provenAboveViewport == rhs.provenAboveViewport
                && lhs.provenBelowViewport == rhs.provenBelowViewport && lhs.coverageComplete == rhs.coverageComplete
                && lhs.placement == rhs.placement && lhs.sourceProjection === rhs.sourceProjection
        }
    }
    // SourceProjection is a sealed reference; equality requires the exact
    // installed projection, not equivalent-looking alias data.
    struct Snapshot: Equatable {
        var binding: Binding
        var run: Run
        var frame: Frame
        var nativeToken: HistoryReadingWindow.Token?
        var paintedIDs: [UUID]
        var paintedRevisions: [String: String] // immutable DISPLAYED versions
    }
    enum Rejection: Error, Equatable {
        case scope, binding, request, cursor, representation, run, gap, order
        case staleToken, coverage, placement, paintedRevision, staleWitness
    }
    struct Proof {
        fileprivate let snapshot: Snapshot
        let permitted: Set<UUID>
        fileprivate init(snapshot: Snapshot, permitted: Set<UUID>) {
            self.snapshot = snapshot; self.permitted = permitted
        }
    }

    static func make(_ s: Snapshot, incoming: [HistoryPageStore.SourceRow]) -> Result<Proof, Rejection> {
        let b = s.binding, f = s.frame, r = s.run
        guard b.currentScope == b.installedScope, b.currentScope == b.request.scope,
              ["codex", "claude"].contains(b.currentScope.provider) else { return .failure(.scope) }
        guard b.installed == b.intentBinding, !b.cancelled,
              b.executable == b.inputExecutable else { return .failure(.binding) }
        guard b.inFlight == b.request, b.storeGeneration == b.request.storeGeneration else { return .failure(.request) }
        guard b.cursor == b.request.before, !b.request.before.isEmpty else { return .failure(.cursor) }
        guard b.representation == b.inputRepresentation,
              HistoryPageWire.supports(provider: b.currentScope.provider, representation: b.representation) else { return .failure(.representation) }
        guard r.id == b.intentRun, r.continuous else { return .failure(.run) }
        guard f.token == b.intentToken, f.token == s.nativeToken else { return .failure(.staleToken) }
        guard f.coverageComplete else { return .failure(.coverage) }
        guard f.placement == .sequentialSourceBlocks else { return .failure(.placement) }
        guard !r.entries.isEmpty, r.entries.count <= HistoryReadingWindow.maximumInventoryRows,
              r.entries.filter({ $0.resident }).count <= 800, r.baselineIDs.count <= 500,
              Set(r.entries.map(\.id)).count == r.entries.count,
              Set(r.entries.compactMap(\.sourceID)).count == r.entries.compactMap(\.sourceID).count,
              r.entries.allSatisfy({ !$0.resident || ($0.sourceID?.isEmpty == false && $0.revision?.isEmpty == false) })
            else { return .failure(.order) }
        if r.hasNewerGap {
            guard r.entries.allSatisfy({ $0.resident && !r.baselineIDs.contains($0.id) }) else { return .failure(.gap) }
        } else {
            var reachedBaseline = false
            for entry in r.entries {
                if !entry.resident { reachedBaseline = true }
                if entry.resident && reachedBaseline { return .failure(.order) }
                if !entry.resident && !r.baselineIDs.contains(entry.id) { return .failure(.order) }
            }
        }
        let ids = f.currentIDs, painted = Set(ids)
        let positions = Dictionary(uniqueKeysWithValues: r.entries.enumerated().map { ($0.element.id, $0.offset) })
        guard ids == s.paintedIDs, !ids.isEmpty, ids.count <= HistoryReadingWindow.maximumPaintedSourceRows, painted.count == ids.count,
              let low = ids.first.flatMap({ positions[$0] }), let high = ids.last.flatMap({ positions[$0] }),
              high >= low, high - low + 1 == ids.count,
              Array(r.entries[low...high].map(\.id)) == ids else { return .failure(.order) }
        let geometry: [UUID: Int]
        if let projection = f.sourceProjection {
            guard projection.allSourceIDs == ids, projection.isBoundedReadingDocument else { return .failure(.coverage) }
            let representatives = projection.orderedPaintedRepresentativeIDs
            let index = Dictionary(uniqueKeysWithValues: representatives.enumerated().map { ($0.element, $0.offset) })
            var mapped: [UUID: Int] = [:]
            for id in ids {
                guard let representative = projection.representativeID(forSource: id), let position = index[representative] else {
                    return .failure(.coverage)
                }
                mapped[id] = position
            }
            geometry = mapped
        } else {
            // Raw legacy evidence does not gain the larger folded allowance.
            guard ids.count <= HistoryReadingWindow.maximumPaintedRows else { return .failure(.coverage) }
            geometry = positions
        }
        let protected = painted.union(f.visibleIDs).union(f.requiredCoverageIDs).union(f.protectedIDs).union([f.anchorID])
        guard !f.visibleIDs.isEmpty, f.visibleIDs.contains(f.anchorID),
              protected.isSubset(of: painted), f.provenAboveViewport.isSubset(of: painted),
              f.provenBelowViewport.isSubset(of: painted),
              f.provenAboveViewport.isDisjoint(with: f.provenBelowViewport),
              f.provenAboveViewport.isDisjoint(with: f.visibleIDs),
              f.provenBelowViewport.isDisjoint(with: f.visibleIDs),
              let firstVisible = f.visibleIDs.compactMap({ geometry[$0] }).min(),
              let lastVisible = f.visibleIDs.compactMap({ geometry[$0] }).max(),
              f.provenAboveViewport.allSatisfy({ geometry[$0]! < firstVisible }),
              f.provenBelowViewport.allSatisfy({ geometry[$0]! > lastVisible }) else { return .failure(.coverage) }
        let displayedSources = r.entries[low...high].compactMap(\.sourceID)
        guard r.entries[low...high].allSatisfy({ entry in
            guard let source = entry.sourceID else { return true }
            return s.paintedRevisions[source] != nil && s.paintedRevisions[source] == entry.revision
        }) else { return .failure(.paintedRevision) }
        for row in incoming {
            if displayedSources.contains(row.sourceID), s.paintedRevisions[row.sourceID] != row.revision {
                return .failure(.paintedRevision)
            }
        }
        // Only the far side of the full painted window can evict, even if more
        // resident entries are outside the visible clip.
        let offscreen: (Int) -> Bool = b.request.direction == .newer ? { $0 < low } : { $0 > high }
        let permitted = Set(r.entries.enumerated().compactMap { index, entry -> UUID? in
            offscreen(index) && entry.resident && !protected.contains(entry.id) ? entry.id : nil
        })
        return .success(Proof(snapshot: s, permitted: permitted))
    }

    static func revalidate(_ proof: Proof, current: Snapshot,
                           incoming: [HistoryPageStore.SourceRow]) -> Result<Set<UUID>, Rejection> {
        guard proof.snapshot == current else { return .failure(.staleWitness) }
        switch make(current, incoming: incoming) {
        case .failure(let reason): return .failure(reason)
        case .success(let fresh):
            guard fresh.permitted == proof.permitted else { return .failure(.staleWitness) }
            return .success(fresh.permitted)
        }
    }

    // The exact current opaque cursor supplies adjacency. Source order may not
    // be repaired by lexical IDs/text/timestamps or a fabricated cross-gap join.
    static func olderExtension(_ incoming: [HistoryPageStore.SourceRow], in run: Run) -> Bool {
        let sources = run.entries.compactMap(\.sourceID)
        guard Set(sources).count == sources.count else { return false }
        let known = Dictionary(uniqueKeysWithValues: run.entries.enumerated().compactMap { index, entry in
            entry.sourceID.map { ($0, index) }
        })
        guard Set(incoming.map(\.sourceID)).count == incoming.count else { return false }
        var lastKnown = -1, sawKnown = false
        for row in incoming {
            if let index = known[row.sourceID] {
                guard index > lastKnown else { return false }
                lastKnown = index; sawKnown = true
            } else {
                if run.hasNewerGap && run.baselineSources.contains(row.sourceID) { return false }
                guard !sawKnown else { return false }
            }
        }
        return true
    }

    static func transition(old: [HistoryPageStore.Row], new: [HistoryPageStore.Row],
                           incoming: [HistoryPageStore.SourceRow], adoption: HistoryPageStore.Adoption,
                           painted: Set<UUID>, direction: HistoryPageStore.Request.Direction = .older) -> Bool {
        let evicted = Set(adoption.evicted.map { $0.source.sourceID })
        let oldIDs = old.map { $0.source.sourceID }
        let retainedOld = oldIDs.filter { !evicted.contains($0) }
        let inserted = adoption.inserted.map { $0.source.sourceID }
        let newer = direction == .newer
        let expectedRetained = newer ? Array(oldIDs.suffix(retainedOld.count)) : Array(oldIDs.prefix(retainedOld.count))
        let expectedEvicted = newer ? Set(oldIDs.prefix(evicted.count)) : Set(oldIDs.suffix(evicted.count))
        let expectedOrder = newer ? retainedOld + inserted : inserted + retainedOld
        guard Set(oldIDs).count == old.count, Set(new.map { $0.source.sourceID }).count == new.count,
              Set(old.map(\.id)).count == old.count, Set(new.map(\.id)).count == new.count,
              Set(inserted).count == inserted.count, Set(inserted).isDisjoint(with: Set(oldIDs)),
              evicted.count <= old.count,
              expectedRetained == retainedOld, expectedEvicted == evicted,
              Set(adoption.evicted.map(\.id)).isDisjoint(with: painted),
              Set(inserted).isDisjoint(with: evicted),
              incoming.map(\.sourceID).filter({ Set(inserted).contains($0) }) == inserted,
              new.map({ $0.source.sourceID }) == expectedOrder else { return false }
        let expected = Dictionary(uniqueKeysWithValues: (old + adoption.inserted).map { ($0.source.sourceID, $0.id) })
        return new.allSatisfy { row in expected[row.source.sourceID] == row.id }
    }
}

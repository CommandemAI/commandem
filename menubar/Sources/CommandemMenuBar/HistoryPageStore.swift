import CryptoKit
import Foundation

// EXTERNAL REVIEW CANDIDATE ONLY. Not linked into the application.
// Pure value state machine: no file/process/UI/preferences/provider APIs.
// Wire decoding, cancellation delivery and real geometry are separate contracts.
struct HistoryPageStore {
    struct Scope: Equatable {
        let chatObject: UUID
        let commandemIdentity: String
        let project: String
        let workbench: Bool
        let provider: String
        let account: String
        let session: String
        let chatGeneration: Int
        let presentationGeneration: Int
    }

    struct Limits {
        let pages: Int
        let rows: Int
        let bytes: Int
        let latestIdentities: Int
        init(pages: Int = 5, rows: Int = 800, bytes: Int = 4 * 1024 * 1024,
             latestIdentities: Int = 500) {
            precondition(pages > 0 && rows > 0 && bytes > 0 && latestIdentities > 0)
            self.pages = pages
            self.rows = rows
            self.bytes = bytes
            self.latestIdentities = latestIdentities
        }
    }

    // Opaque normalized row bytes preserve structured activity fields; this
    // helper deliberately cannot infer tool correlation or parse provider data.
    // The wire adapter must independently cap decode allocation/part count.
    struct SourceRow: Equatable {
        let sourceID: String
        let revision: String
        let payload: Data
        let bodyTruncated: Bool
        var retainedBytes: Int {
            sourceID.utf8.count + revision.utf8.count + payload.count + 16 + 1
        }
    }

    struct Row: Equatable {
        let id: UUID
        let source: SourceRow
    }

    struct Metadata: Equatable {
        let hasMore: Bool
        let nextCursor: String?
        let limitation: String?
        let continuableLimit: Bool
        init(hasMore: Bool, nextCursor: String?, limitation: String?, continuableLimit: Bool = false) {
            self.hasMore = hasMore; self.nextCursor = nextCursor
            self.limitation = limitation; self.continuableLimit = continuableLimit
        }
    }

    struct Page: Equatable {
        let rows: [SourceRow] // canonical source order, oldest first
        let metadata: Metadata
    }

    struct Request: Equatable {
        enum Direction: Equatable { case older, newer }

        let id: UUID
        let scope: Scope
        let storeGeneration: UInt64
        let before: String
        var direction: Direction = .older
    }

    enum Availability: Equatable {
        case unavailable
        case ready
        case end
        case limited(String)
        case refreshRequired(String)
    }

    enum BindingError: Error, Equatable {
        case latestIdentityLimit
        case malformedLatest
        case invalidMetadata
    }

    enum FailureDisposition: Equatable {
        case retryable
        case refreshRequired
        case unavailable
        case invalidResponse
    }

    enum Rejection: Equatable {
        case malformedRows
        case invalidMetadata
        case unchangedCursor
        case anchorRequired
        case retentionLimit
    }

    struct Adoption: Equatable {
        let inserted: [Row]
        let replaced: [Row]
        // Caller applies these source-bound revisions to its existing tail.
        // This store never retains or trims the latest 500-row live/replay array.
        let latestReplacements: [Row]
        let evicted: [Row]
        let hasUnloadedNewerGap: Bool
    }

    enum Completion: Equatable {
        case stale
        case rejected(Rejection)
        case adopted(Adoption)
    }

    private struct ResidentPage {
        let sourceIDs: [String]
        let cursor: PageCursor
    }

    private struct PageCursor {
        let before: String
        let sourceOrder: SHA256.Digest

        static func sourceOrder(_ rows: [SourceRow]) -> SHA256.Digest {
            let encoded = rows.map { "\($0.sourceID.utf8.count):\($0.sourceID)" }.joined()
            return SHA256.hash(data: Data(encoded.utf8))
        }
    }

    let limits: Limits
    private(set) var scope: Scope?
    private(set) var storeGeneration: UInt64 = 0
    private(set) var availability: Availability = .unavailable
    private(set) var inFlight: Request?
    private(set) var lastFailure: String?
    private(set) var lastFailureDisposition: FailureDisposition?
    private var localLimitRetryAllowed = false
    // Only cursor/identity witnesses survive eviction. At the index cap, keep
    // the existing resident window until the reader moves back toward latest.
    private static let maximumEvictedPages = 256
    private var evictedNewer: [PageCursor] = []
    var hasUnloadedNewerGap: Bool { !evictedNewer.isEmpty }
    private(set) var nextCursor: String?
    private var pages: [ResidentPage] = [] // oldest first
    private var resident: [String: Row] = [:]
    private var latestIdentity: [String: (id: UUID, revision: String)] = [:]

    init(limits: Limits = Limits()) { self.limits = limits }

    var rows: [Row] {
        pages.flatMap { page in page.sourceIDs.compactMap { resident[$0] } }
    }
    var residentBytes: Int { resident.values.reduce(0) { $0 + $1.source.retainedBytes } }
    var residentPageCount: Int { pages.count }
    var identityCount: Int { Set(resident.keys).union(latestIdentity.keys).count }

    // Caller cancels the returned request's owned CLI child. Invalidation here
    // proves only stale-adoption safety, never actual process cancellation.
    @discardableResult
    mutating func bind(_ newScope: Scope, latest: [Row], metadata: Metadata?) throws -> Request? {
        // Reject transactionally: never silently truncate the caller's latest
        // identities or invalidate its active request on an invalid binding.
        guard latest.count <= limits.latestIdentities else {
            throw BindingError.latestIdentityLimit
        }
        guard latest.allSatisfy({ !$0.source.sourceID.isEmpty && !$0.source.revision.isEmpty }),
              Set(latest.map { $0.source.sourceID }).count == latest.count,
              Set(latest.map(\.id)).count == latest.count else {
            throw BindingError.malformedLatest
        }
        let normalized = metadata.map(Self.canonicalMetadata)
        if let normalized, Self.metadataRejection(normalized, previousCursor: nil) != nil {
            throw BindingError.invalidMetadata
        }
        let cancelled = inFlight
        storeGeneration &+= 1
        scope = newScope
        inFlight = nil
        lastFailure = nil
        lastFailureDisposition = nil
        localLimitRetryAllowed = false
        pages = []
        resident = [:]
        latestIdentity = [:]
        for row in latest {
            latestIdentity[row.source.sourceID] = (row.id, row.source.revision)
        }
        evictedNewer = []
        nextCursor = nil
        setMetadata(normalized)
        return cancelled
    }

    // Jump Latest first invalidates pending work and drops browsing-only data.
    // A subsequent fresh-tail transaction supplies new metadata via bind.
    @discardableResult
    mutating func jumpLatest() -> Request? {
        let cancelled = inFlight
        storeGeneration &+= 1
        inFlight = nil
        pages = []
        resident = [:]
        evictedNewer = []
        nextCursor = nil
        availability = .unavailable
        lastFailure = nil
        lastFailureDisposition = nil
        localLimitRetryAllowed = false
        return cancelled
    }

    // One admission per explicit user action. Empty pages do not recurse.
    mutating func begin(_ direction: Request.Direction = .older) -> Request? {
        guard inFlight == nil, let scope else { return nil }
        if direction == .older || lastFailureDisposition == .invalidResponse {
            guard availability == .ready else { return nil }
        }
        if direction == .newer {
            switch availability {
            case .unavailable, .refreshRequired: return nil
            case .ready, .end, .limited: break
            }
        }
        guard let before = cursor(for: direction), !before.isEmpty else { return nil }
        let request = Request(id: UUID(), scope: scope,
                              storeGeneration: storeGeneration, before: before, direction: direction)
        inFlight = request
        lastFailure = nil
        lastFailureDisposition = nil
        localLimitRetryAllowed = false
        return request
    }

    // Caller supplies the CURRENT installed/presented scope, not a captured copy.
    // A stale completion cannot clear the loading state of a newer request.
    func cursor(for direction: Request.Direction) -> String? {
        direction == .newer ? evictedNewer.last?.before : nextCursor
    }

    func isCurrent(_ request: Request, currentScope: Scope) -> Bool {
        inFlight == request && scope == request.scope && currentScope == request.scope
            && storeGeneration == request.storeGeneration && cursor(for: request.direction) == request.before
    }

    mutating func fail(_ request: Request, currentScope: Scope, reason: String,
                       disposition: FailureDisposition = .retryable) -> Bool {
        guard isCurrent(request, currentScope: currentScope) else { return false }
        inFlight = nil
        lastFailure = reason
        lastFailureDisposition = disposition
        localLimitRetryAllowed = false
        switch disposition {
        case .retryable: break // cursor remains available for one explicit retry
        case .refreshRequired: availability = .refreshRequired(reason)
        case .unavailable: availability = .unavailable
        case .invalidResponse: availability = .limited(reason)
        }
        return true // data/cursor preserved; refresh cannot retry the stale cursor
    }

    // Explicit manual retry after a presentation/budget refusal. No auto-loop.
    mutating func retryAfterLocalLimit() {
        guard inFlight == nil, localLimitRetryAllowed, nextCursor != nil else { return }
        if case .limited = availability {
            availability = .ready
            localLimitRetryAllowed = false
        }
    }

    mutating func complete(_ request: Request, currentScope: Scope, page: Page,
                           anchorID: UUID?,
                           protectedIDs: Set<UUID> = [],
                           provenBelowViewport: Set<UUID> = [],
                           provenAboveViewport: Set<UUID> = []) -> Completion {
        guard isCurrent(request, currentScope: currentScope) else { return .stale }
        // Every current response settles its own slot. Candidate data below is
        // assembled transactionally; rejection cannot partly rewrite resident rows.
        inFlight = nil

        guard page.rows.allSatisfy({ !$0.sourceID.isEmpty && !$0.revision.isEmpty }),
              Set(page.rows.map(\.sourceID)).count == page.rows.count else {
            lastFailure = "Malformed history source identity."
            return .rejected(.malformedRows)
        }
        let meta = Self.canonicalMetadata(page.metadata)
        if let rejection = Self.metadataRejection(meta, previousCursor: request.before) {
            lastFailure = rejection == .unchangedCursor
                ? "Older history cursor did not advance." : "Older history metadata is inconsistent."
            lastFailureDisposition = .invalidResponse
            localLimitRetryAllowed = false
            availability = .limited(lastFailure!)
            return .rejected(rejection)
        }

        let pageCursor = PageCursor(before: request.before, sourceOrder: PageCursor.sourceOrder(page.rows))
        let newer = request.direction == .newer
        let offscreen = newer ? provenAboveViewport : provenBelowViewport
        if newer {
            // The source may have appended after the original read, changing
            // the CLI's next cursor even though this page is the same.
            guard pageCursor.sourceOrder == evictedNewer.last?.sourceOrder else {
                lastFailure = "Saved history changed. Reload the latest history to continue."
                lastFailureDisposition = .refreshRequired
                availability = .refreshRequired(lastFailure!)
                return .rejected(.invalidMetadata)
            }
        }

        var candidate = resident
        var candidatePages = pages
        var inserted: [Row] = []
        var replaced: [Row] = []
        var latestReplacements: [Row] = []
        var newIDs: [String] = []
        for incoming in page.rows {
            if let old = candidate[incoming.sourceID] {
                if old.source.revision != incoming.revision {
                    let replacement = Row(id: old.id, source: incoming)
                    candidate[incoming.sourceID] = replacement
                    replaced.append(replacement)
                }
            } else if let old = latestIdentity[incoming.sourceID] {
                if old.revision != incoming.revision {
                    latestReplacements.append(Row(id: old.id, source: incoming))
                }
            } else {
                let row = Row(id: UUID(), source: incoming)
                candidate[incoming.sourceID] = row
                inserted.append(row)
                newIDs.append(incoming.sourceID)
            }
        }
        if !newIDs.isEmpty {
            let residentPage = ResidentPage(sourceIDs: newIDs, cursor: pageCursor)
            candidatePages.insert(residentPage, at: newer ? candidatePages.endIndex : 0)
        }
        let hasMutation = !inserted.isEmpty || !replaced.isEmpty || !latestReplacements.isEmpty
        // With no retained/latest rows there is no old reading anchor to
        // preserve. The caller still must qualify a first explicit publication.
        if hasMutation && anchorID == nil && (!resident.isEmpty || !latestIdentity.isEmpty) {
            lastFailure = "The current reading position is not measurable."
            return .rejected(.anchorRequired)
        }
        var protected = protectedIDs
        if let anchorID { protected.insert(anchorID) }
        var evicted: [Row] = []
        var dropped: [PageCursor] = []
        func exceeds() -> Bool {
            candidatePages.count > limits.pages || candidate.count > limits.rows
                || candidate.values.reduce(0) { $0 + $1.source.retainedBytes } > limits.bytes
        }
        while exceeds() {
            // Evict only from the opposite edge, with positive evidence the
            // page is offscreen and outside the retained native publication.
            guard let far = newer ? candidatePages.first : candidatePages.last,
                  far.sourceIDs != newIDs,
                  far.sourceIDs.allSatisfy({ source in
                      guard let row = candidate[source] else { return false }
                      return !protected.contains(row.id) && offscreen.contains(row.id)
                  }) else {
                let reason = "History window is full at the current reading position."
                lastFailure = reason
                if !newer {
                    availability = .limited(reason)
                    localLimitRetryAllowed = true
                }
                return .rejected(.retentionLimit)
            }
            candidatePages.remove(at: newer ? candidatePages.startIndex : candidatePages.index(before: candidatePages.endIndex))
            dropped.append(far.cursor)
            for source in far.sourceIDs {
                if let row = candidate.removeValue(forKey: source) { evicted.append(row) }
            }
        }
        if !newer, dropped.count > Self.maximumEvictedPages - evictedNewer.count {
            lastFailure = "History reached its limit at this reading position."
            lastFailureDisposition = .retryable
            return .rejected(.retentionLimit)
        }
        // Protect the anchor even if the caller supplied false eviction evidence.
        if let anchorID, resident.values.contains(where: { $0.id == anchorID }),
           !candidate.values.contains(where: { $0.id == anchorID }) {
            lastFailure = "The history request would remove the reading position."
            return .rejected(.retentionLimit)
        }
        resident = candidate
        pages = candidatePages
        for replacement in latestReplacements {
            latestIdentity[replacement.source.sourceID] = (replacement.id, replacement.source.revision)
        }
        if newer {
            evictedNewer.removeLast()
            // The last one removed borders the remaining cache. Its original
            // before cursor reopens that exact page on the next trip up.
            if let adjacentOlder = dropped.last {
                setMetadata(Metadata(hasMore: true, nextCursor: adjacentOlder.before, limitation: nil))
            }
        } else {
            evictedNewer.append(contentsOf: dropped)
            setMetadata(meta)
        }
        lastFailure = nil
        lastFailureDisposition = nil
        localLimitRetryAllowed = false
        return .adopted(Adoption(inserted: inserted, replaced: replaced,
                                 latestReplacements: latestReplacements,
                                 evicted: evicted,
                                 hasUnloadedNewerGap: hasUnloadedNewerGap))
    }

    private static func canonicalMetadata(_ metadata: Metadata) -> Metadata {
        Metadata(hasMore: metadata.hasMore,
                 nextCursor: metadata.nextCursor?.isEmpty == true ? nil : metadata.nextCursor,
                 limitation: metadata.limitation, continuableLimit: metadata.continuableLimit)
    }

    private static func metadataRejection(_ metadata: Metadata,
                                          previousCursor: String?) -> Rejection? {
        // Opaque direction is server-verified. The client rejects equality for
        // every reply, even an inconsistent EOF or read-limit reply.
        if let cursor = metadata.nextCursor, cursor == previousCursor {
            return .unchangedCursor
        }
        if !metadata.hasMore && metadata.nextCursor != nil { return .invalidMetadata }
        if metadata.hasMore && metadata.limitation == nil && metadata.nextCursor == nil {
            return .invalidMetadata
        }
        return nil
    }

    private mutating func setMetadata(_ metadata: Metadata?) {
        guard let metadata else { availability = .unavailable; return }
        if let limitation = metadata.limitation {
            // Limit status is separate from EOF and passive body truncation.
            nextCursor = metadata.nextCursor
            if metadata.continuableLimit && !metadata.hasMore {
                nextCursor = nil
                availability = .end // source EOF, with the omission still disclosed
            } else if metadata.continuableLimit, let cursor = metadata.nextCursor, !cursor.isEmpty {
                availability = .ready
            } else {
                availability = .limited(limitation)
            }
        } else if !metadata.hasMore {
            nextCursor = nil
            availability = .end
        } else if let cursor = metadata.nextCursor, !cursor.isEmpty {
            nextCursor = cursor
            availability = .ready
        } else {
            nextCursor = nil
            availability = .limited("Older history cursor is missing.")
        }
    }
}

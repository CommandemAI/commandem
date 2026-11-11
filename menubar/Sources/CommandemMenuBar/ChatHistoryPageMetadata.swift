import Foundation

/// Initial replay metadata only. Endpoint pages go through HistoryPageWire's
/// off-main bounded decoder. Metadata never inserts a second copy of replay rows.
struct ChatHistoryPageMetadata: Decodable {
    let schemaVersion: Int
    let provider: String
    let account: String
    let session: String
    let representation: String
    let sourceCurrent: Bool
    let rows: [HistoryPageWire.Row]
    let nextCursor: String?
    let hasMore: Bool
    let bodyPreviewLimited: Bool
    let limits: [HistoryPageWire.Limit]
    let accounting: HistoryPageWire.Accounting

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", provider, account, session, representation, rows
        case sourceCurrent = "source_current", nextCursor = "next_cursor"
        case hasMore = "has_more", bodyPreviewLimited = "body_preview_limited", limits, accounting
    }
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        schemaVersion = try c.decode(Int.self, forKey: .schemaVersion)
        provider = try c.decode(String.self, forKey: .provider)
        account = try c.decode(String.self, forKey: .account)
        session = try c.decode(String.self, forKey: .session)
        representation = try c.decode(String.self, forKey: .representation)
        sourceCurrent = try c.decode(Bool.self, forKey: .sourceCurrent)
        // No allocation for an untrusted array of repeated replay rows.
        let records = try c.nestedUnkeyedContainer(forKey: .rows)
        guard records.isAtEnd else { throw Invalid.repeatedRows }
        rows = []
        nextCursor = try c.decodeIfPresent(String.self, forKey: .nextCursor)
        hasMore = try c.decode(Bool.self, forKey: .hasMore)
        bodyPreviewLimited = try c.decode(Bool.self, forKey: .bodyPreviewLimited)
        var decodedLimits: [HistoryPageWire.Limit] = []
        if c.contains(.limits) {
            var values = try c.nestedUnkeyedContainer(forKey: .limits)
            while !values.isAtEnd {
                guard decodedLimits.count < 4100 else { throw Invalid.limits }
                decodedLimits.append(try values.decode(HistoryPageWire.Limit.self))
            }
        }
        limits = decodedLimits
        accounting = try c.decode(HistoryPageWire.Accounting.self, forKey: .accounting)
    }
    /// Only after the strict bounded endpoint decoder accepted the whole page.
    init(page: HistoryPageWire.Page, provider: String, account: String, session: String) {
        schemaVersion = 1; self.provider = provider; self.account = account; self.session = session
        representation = page.representation; sourceCurrent = true; rows = []
        nextCursor = page.storePage.metadata.nextCursor; hasMore = page.storePage.metadata.hasMore
        bodyPreviewLimited = page.bodyPreviewLimited; limits = page.limits; accounting = page.accounting
    }
    enum Invalid: Error { case repeatedRows, binding, schema, representation, cursor, limits, accounting }

    func validated(account expectedAccount: String, session expectedSession: String, provider expectedProvider: String = "codex") throws
        -> HistoryPageStore.Metadata {
        guard schemaVersion == 1, sourceCurrent else { throw Invalid.schema }
        guard provider == expectedProvider, ["codex", "claude"].contains(expectedProvider), !expectedAccount.isEmpty, !expectedSession.isEmpty,
              account == expectedAccount, session == expectedSession else { throw Invalid.binding }
        guard HistoryPageWire.supports(provider: provider, representation: representation) else { throw Invalid.representation }
        let cursor = nextCursor?.isEmpty == true ? nil : nextCursor
        guard (cursor?.utf8.count ?? 0) <= HistoryPageWire.cursorLimit,
              hasMore || cursor == nil else { throw Invalid.cursor }
        let a = accounting
        guard a.lookupMicroseconds >= 0, a.sourceBytes >= 0, a.metadataBytes >= 0,
              a.witnessBytes >= 0, a.discoveryBytes >= 0, (0...4096).contains(a.decodedRecords) else {
            throw Invalid.accounting
        }
        guard limits.allSatisfy({ !$0.code.isEmpty && $0.code.utf8.count <= 128 && $0.offset >= 0 }) else {
            throw Invalid.limits
        }
        let provenanceOnly: Set<String> = ["bounded_legacy_representation", "event_representation_excluded"]
        let restricted = limits.contains { !provenanceOnly.contains($0.code) }
        guard !hasMore || cursor != nil || restricted else { throw Invalid.cursor }
        return .init(hasMore: hasMore, nextCursor: cursor,
                     limitation: restricted ? "The source reported a history display limit." : nil,
                     continuableLimit: HistorySourceContinuationPolicy.permits(provider: provider, limits: limits))
    }
}

/// A malformed optional display envelope must not turn an otherwise live chat
/// into a global transport error. The paging controller reports unavailable
/// inline; it never interprets rejection as EOF or fabricates a new cursor.
struct ChatHistoryPageMetadataEnvelope: Decodable {
    let metadata: ChatHistoryPageMetadata?
    init(metadata: ChatHistoryPageMetadata) { self.metadata = metadata }
    init(from decoder: Decoder) throws {
        metadata = try? ChatHistoryPageMetadata(from: decoder)
    }
}

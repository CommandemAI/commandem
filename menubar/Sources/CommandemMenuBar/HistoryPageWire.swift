import Foundation

// EXTERNAL REVIEW PROPOSAL. Not linked, compiled or executed.
// Only the additive Go ChatHistoryPage contract is understood here.
enum HistoryPageWire {
    static let outputLimit = 8 * 1024 * 1024
    static let normalizedPayloadLimit = 4 * 1024 * 1024
    static let rowLimit = 400 // bounded raw source rows; conversation target is separate
    static let cursorLimit = 8192

    struct Expected: Sendable {
        let account: String
        let session: String
        let representation: String // pin from matching initial replay metadata
        let before: String
        let provider: String
        init(account: String, session: String, representation: String, before: String, provider: String = "codex") {
            self.account = account; self.session = session; self.representation = representation
            self.before = before; self.provider = provider
        }
    }
    static func supports(provider: String, representation: String) -> Bool {
        (provider == "codex" && ["response_item", "event_msg"].contains(representation))
            || (provider == "claude" && representation == "claude_jsonl")
    }

    enum Rejection: Error {
        case bytes, schema, envelope, exit, binding, representation, sourceChanged
        case rows, metadata, accounting, normalizedBytes
    }

    struct ServerError: Decodable, Sendable {
        let code: String
        let reason: String
    }

    struct Limit: Decodable, Sendable {
        let code: String
        let offset: Int64
    }

    struct Accounting: Decodable, Sendable {
        let lookupUnbounded: Bool
        let lookupMicroseconds: Int64
        let sourceBytes: Int64
        let metadataBytes: Int64
        let witnessBytes: Int64
        let discoveryBytes: Int64
        let decodedRecords: Int
        enum CodingKeys: String, CodingKey {
            case lookupUnbounded = "lookup_unbounded"
            case lookupMicroseconds = "lookup_microseconds"
            case sourceBytes = "source_bytes", metadataBytes = "metadata_bytes"
            case witnessBytes = "witness_bytes", discoveryBytes = "discovery_bytes"
            case decodedRecords = "decoded_records"
        }
    }

    // Complete supported normalized row. No text dedupe, nearest-message join,
    // legacy tool_result conversion, or inferred successful tool completion.
    struct Row: Codable, Sendable {
        let event: String
        let ts: String?
        let role: String?
        let text: String?
        let tool: String?
        let toolID: String?
        let toolInput: String?
        let toolError: Bool?
        let filePath: String?
        let historical: Bool
        let sourceID: String
        let recordRevision: String
        let messageBodyTruncated: Bool?
        let historyPartial: Bool?
        let historyActivityKind: String?
        let stepCount: Int?
        let earlierSteps: Int?
        enum CodingKeys: String, CodingKey {
            case event, ts, role, text, tool, historical
            case toolID = "tool_id", toolInput = "tool_input", toolError = "tool_error"
            case filePath = "file_path", sourceID = "source_id"
            case recordRevision = "record_revision"
            case messageBodyTruncated = "message_body_truncated"
            case historyPartial = "history_partial", historyActivityKind = "history_activity_kind"
            case stepCount, earlierSteps
        }
    }

    // These wrappers are immutable transfer values. The frozen value-store
    // types predate Sendable annotations and are not changed by this packet.
    struct Page: @unchecked Sendable {
        let storePage: HistoryPageStore.Page
        let representation: String
        let bodyPreviewLimited: Bool
        let limits: [Limit]
        let accounting: Accounting
        let typedRows: [Row]
    }

    enum Outcome: @unchecked Sendable {
        case page(Page)
        case serverError(ServerError)
    }

    private struct Envelope: Decodable {
        let page: PageObject?
        let error: ServerError?
        enum CodingKeys: String, CodingKey {
            case schema = "schema_version", page = "history_page", error = "history_page_error"
        }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            guard try c.decode(Int.self, forKey: .schema) == 1 else { throw Rejection.schema }
            // Presence, including explicit null, participates in exclusivity.
            guard c.contains(.page) != c.contains(.error) else { throw Rejection.envelope }
            if c.contains(.page) {
                page = try c.decode(PageObject.self, forKey: .page); error = nil
            } else {
                error = try c.decode(ServerError.self, forKey: .error); page = nil
            }
        }
    }

    private struct PageObject: Decodable {
        let schema: Int
        let provider: String
        let account: String
        let session: String
        let representation: String
        let sourceCurrent: Bool
        let rows: [Row]
        let nextCursor: String?
        let hasMore: Bool
        let bodyPreviewLimited: Bool
        let limits: [Limit]
        let accounting: Accounting
        enum CodingKeys: String, CodingKey {
            case schema = "schema_version", provider, account, session, representation, rows
            case sourceCurrent = "source_current", nextCursor = "next_cursor"
            case hasMore = "has_more", bodyPreviewLimited = "body_preview_limited", limits, accounting
        }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            schema = try c.decode(Int.self, forKey: .schema)
            provider = try c.decode(String.self, forKey: .provider)
            account = try c.decode(String.self, forKey: .account)
            session = try c.decode(String.self, forKey: .session)
            representation = try c.decode(String.self, forKey: .representation)
            sourceCurrent = try c.decode(Bool.self, forKey: .sourceCurrent)
            // Explicit page endpoint always emits an array, including [].
            // Initial replay uses the same rows:[] shape but a different event
            // wrapper; its metadata must not be adopted as another page.
            var values = try c.nestedUnkeyedContainer(forKey: .rows)
            var boundedRows: [Row] = []
            while !values.isAtEnd {
                guard boundedRows.count < HistoryPageWire.rowLimit else { throw Rejection.rows }
                boundedRows.append(try values.decode(Row.self))
            }
            rows = boundedRows
            nextCursor = try c.decodeIfPresent(String.self, forKey: .nextCursor)
            hasMore = try c.decode(Bool.self, forKey: .hasMore)
            bodyPreviewLimited = try c.decode(Bool.self, forKey: .bodyPreviewLimited)
            if c.contains(.limits) {
                var values = try c.nestedUnkeyedContainer(forKey: .limits)
                var bounded: [Limit] = []
                while !values.isAtEnd {
                    guard bounded.count < 4100 else { throw Rejection.metadata }
                    bounded.append(try values.decode(Limit.self))
                }
                limits = bounded
            } else { limits = [] }
            accounting = try c.decode(Accounting.self, forKey: .accounting)
        }
    }

    // Caller runs this on a detached utility task after bounded closed capture.
    // JSONDecoder rejects a second trailing JSON value; no NDJSON fallback.
    static func decode(_ output: Data, exitCode: Int32, expected: Expected,
                       decodedRow: (@Sendable (Int) -> Void)? = nil) throws -> Outcome {
        guard !output.isEmpty, output.count <= outputLimit else { throw Rejection.bytes }
        let envelope = try JSONDecoder().decode(Envelope.self, from: output)
        if let error = envelope.error {
            guard exitCode != 0 else { throw Rejection.exit }
            guard !error.code.isEmpty, error.code.utf8.count <= 128,
                  !error.reason.isEmpty, error.reason.utf8.count <= 8192 else { throw Rejection.envelope }
            return .serverError(error)
        }
        guard exitCode == 0, let page = envelope.page else { throw Rejection.exit }
        guard page.schema == 1 else { throw Rejection.schema }
        guard page.provider == expected.provider, ["codex", "claude"].contains(expected.provider), !expected.account.isEmpty, !expected.session.isEmpty,
              page.account == expected.account, page.session == expected.session else { throw Rejection.binding }
        guard supports(provider: expected.provider, representation: expected.representation),
              page.representation == expected.representation else { throw Rejection.representation }
        guard page.sourceCurrent else { throw Rejection.sourceChanged }
        let a = page.accounting
        guard a.lookupMicroseconds >= 0, a.sourceBytes >= 0, a.metadataBytes >= 0,
              a.witnessBytes >= 0, a.discoveryBytes >= 0,
              (0...4096).contains(a.decodedRecords) else { throw Rejection.accounting }
        guard page.limits.allSatisfy({ !$0.code.isEmpty && $0.code.utf8.count <= 128 && $0.offset >= 0 })
            else { throw Rejection.metadata }
        let cursor = page.nextCursor?.isEmpty == true ? nil : page.nextCursor
        guard (cursor?.utf8.count ?? 0) <= cursorLimit,
              cursor == nil || cursor != expected.before,
              page.hasMore || cursor == nil else { throw Rejection.metadata }
        let provenanceOnly: Set<String> = ["bounded_legacy_representation", "event_representation_excluded"]
        let restrictive = page.limits.filter { !provenanceOnly.contains($0.code) }
        // Unknown limits remain conservative. Body clipping is NOT a source
        // limit, and source partialness is NOT body clipping.
        let limitation: String? = restrictive.isEmpty ? nil : "The source reported a history display limit."
        guard !page.hasMore || cursor != nil || limitation != nil else { throw Rejection.metadata }
        var ids = Set<String>(), rows: [HistoryPageStore.SourceRow] = [], retained = 0
        let encoder = JSONEncoder(); encoder.outputFormatting = [.sortedKeys]
        for (index, row) in page.rows.enumerated() {
            // Private source-control seam inside real decode/normalization;
            // no process, preference, environment or provider behavior.
            decodedRow?(index)
            guard row.historical, !row.sourceID.isEmpty, row.sourceID.utf8.count <= 256,
                  !row.recordRevision.isEmpty, row.recordRevision.utf8.count <= 256,
                  ids.insert(row.sourceID).inserted else { throw Rejection.rows }
            switch row.event {
            case "message":
                guard ["user", "assistant"].contains(row.role ?? ""),
                      row.historyActivityKind == nil else { throw Rejection.rows }
            case "history_activity":
                guard row.role == "assistant", row.historyPartial == true,
                      ["thinking", "tool_call", "tool_output"].contains(row.historyActivityKind ?? "")
                    else { throw Rejection.rows }
            default: throw Rejection.rows // especially legacy tool_result
            }
            let payload = try encoder.encode(row)
            retained += payload.count
            guard retained <= normalizedPayloadLimit else { throw Rejection.normalizedBytes }
            rows.append(.init(sourceID: row.sourceID, revision: row.recordRevision,
                              payload: payload, bodyTruncated: row.messageBodyTruncated ?? false))
        }
        guard page.bodyPreviewLimited || !page.rows.contains(where: { $0.messageBodyTruncated == true })
            else { throw Rejection.metadata }
        return .page(Page(storePage: .init(rows: rows, metadata: .init(hasMore: page.hasMore,
            nextCursor: cursor, limitation: limitation,
            continuableLimit: HistorySourceContinuationPolicy.permits(provider: page.provider, limits: page.limits))), representation: page.representation,
            bodyPreviewLimited: page.bodyPreviewLimited, limits: page.limits,
            accounting: page.accounting, typedRows: page.rows))
    }
}

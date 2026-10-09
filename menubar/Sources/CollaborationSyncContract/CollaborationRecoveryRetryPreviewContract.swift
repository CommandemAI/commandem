import Foundation

public enum CollaborationRecoveryRetryPreviewError: Error {
    case unavailableSelection, oversized, invalidResponse
}

public struct CollaborationRecoveryRetrySelection: Codable, Equatable, Sendable {
    public let operationID, bindingID, localRevision, previewDigest, reviewDigest, payloadDigest: String
    enum CodingKeys: String, CodingKey {
        case operationID = "operation_id", bindingID = "binding_id", localRevision = "local_revision"
        case previewDigest = "preview_digest", reviewDigest = "review_digest", payloadDigest = "payload_digest"
    }

    init(_ entry: CollaborationRecoveryInboxEntry) throws {
        let proofs = ["preview_digest", "review_digest", "payload_digest"]
        var values: [String: String] = [:]
        for name in proofs {
            let matching = entry.evidence.filter { $0.name == name }
            guard matching.count == 1, Self.validProof(matching[0].value) else {
                throw CollaborationRecoveryRetryPreviewError.unavailableSelection
            }
            values[name] = matching[0].value
        }
        guard entry.state == "retry", [entry.id, entry.bindingID, entry.localRevision].allSatisfy(Self.validIdentity) else {
            throw CollaborationRecoveryRetryPreviewError.unavailableSelection
        }
        operationID = entry.id; bindingID = entry.bindingID; localRevision = entry.localRevision
        previewDigest = values["preview_digest"]!; reviewDigest = values["review_digest"]!; payloadDigest = values["payload_digest"]!
    }

    static func validIdentity(_ value: String) -> Bool {
        !value.isEmpty && value.utf8.count <= 512 && value.trimmingCharacters(in: .whitespacesAndNewlines) == value
            && !value.unicodeScalars.contains { CharacterSet.controlCharacters.contains($0) }
    }

    static func validProof(_ value: String) -> Bool {
        let raw = value.hasPrefix("sha256:") ? String(value.dropFirst(7)) : value
        return raw.utf8.count == 64 && raw.utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
    }
}

public struct CollaborationRecoveryRetryPreviewRequest: Encodable, Equatable, Sendable {
    public static let entryLimit = 20
    public let schemaVersion = 1
    public let selections: [CollaborationRecoveryRetrySelection]
    public let limit = entryLimit
    enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", selections, limit }

    public init(inbox: CollaborationRecoveryInbox) throws {
        selections = try inbox.retries.prefix(Self.entryLimit).map(CollaborationRecoveryRetrySelection.init)
        guard !selections.isEmpty, Set(selections.map(\.operationID)).count == selections.count else {
            throw CollaborationRecoveryRetryPreviewError.unavailableSelection
        }
    }

    /// One frozen entry for individual review, never a new prefix selection.
    public init(selection: CollaborationRecoveryRetrySelection) throws {
        guard [selection.operationID, selection.bindingID, selection.localRevision].allSatisfy(CollaborationRecoveryRetrySelection.validIdentity),
              [selection.previewDigest, selection.reviewDigest, selection.payloadDigest].allSatisfy(CollaborationRecoveryRetrySelection.validProof) else {
            throw CollaborationRecoveryRetryPreviewError.unavailableSelection
        }
        selections = [selection]
    }

    public func encoded() throws -> String {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return String(decoding: try encoder.encode(self), as: UTF8.self)
    }
}

public struct CollaborationRecoveryRetryPreviewEnvelope: Decodable, Sendable {
    public static let byteLimit = 2 * 1024 * 1024
    public let schemaVersion: Int
    public let preview: CollaborationRecoveryRetryPreview
    enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", preview = "recovery_retry_preview" }

    public static func decode(_ data: Data, expected: CollaborationRecoveryRetryPreviewRequest) throws -> Self {
        guard data.count <= byteLimit else { throw CollaborationRecoveryRetryPreviewError.oversized }
        let envelope = try JSONDecoder().decode(Self.self, from: data)
        let preview = envelope.preview
        guard envelope.schemaVersion == 1, preview.schemaVersion == 1,
              preview.selected == expected.selections.count, preview.inspected == expected.selections.count,
              preview.omitted == 0, preview.entries.count == expected.selections.count,
              validTime(preview.observedAt) else { throw CollaborationRecoveryRetryPreviewError.invalidResponse }
        for (entry, selection) in zip(preview.entries, expected.selections) {
            guard entry.selection == selection else { throw CollaborationRecoveryRetryPreviewError.invalidResponse }
            let mechanisms = [
                "not_found": "selected_operation_not_retained",
                "no_longer_pending": "selected_operation_not_in_retry_inbox",
                "stale_evidence": "selected_proof_disagrees_with_retained_operation",
                "review_unavailable": "existing_delivery_review_engine_refused",
                "review_available": "existing_delivery_review_reconstructed",
            ]
            guard mechanisms[entry.disposition] == entry.mechanism,
                  entry.attempts.map({ $0 >= 0 }) ?? (entry.disposition == "not_found") else {
                throw CollaborationRecoveryRetryPreviewError.invalidResponse
            }
            if entry.disposition == "review_available" {
                guard let deadline = entry.notBefore, validTime(deadline), ["waiting", "elapsed"].contains(entry.deadline) else {
                    throw CollaborationRecoveryRetryPreviewError.invalidResponse
                }
            } else {
                guard entry.notBefore == nil, entry.deadline == "unknown" else {
                    throw CollaborationRecoveryRetryPreviewError.invalidResponse
                }
            }
        }
        return envelope
    }

    private static func validTime(_ value: String) -> Bool {
        guard value.utf8.count <= 64, value.hasSuffix("Z") else { return false }
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if formatter.date(from: value) != nil { return true }
        formatter.formatOptions = [.withInternetDateTime]
        return formatter.date(from: value) != nil
    }
}

public struct CollaborationRecoveryRetryPreview: Decodable, Equatable, Sendable {
    public let schemaVersion: Int
    public let observedAt: String
    public let selected, inspected, omitted: Int
    public let entries: [CollaborationRecoveryRetryPreviewEntry]
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", observedAt = "observed_at", selected, inspected, omitted, entries
    }
}

public struct CollaborationRecoveryRetryPreviewEntry: Decodable, Equatable, Sendable {
    public let selection: CollaborationRecoveryRetrySelection
    public let disposition, mechanism, deadline: String
    public let attempts: Int?
    public let notBefore: String?
    enum CodingKeys: String, CodingKey { case selection, disposition, mechanism, deadline, attempts, notBefore = "not_before" }
}

import Foundation

public enum CollaborationRecoveryInboxError: Error {
    case oversized, unsupportedSchema, invalidEvidence
}

/// Deliberately decodes only the content-free inspection projection.
public struct CollaborationRecoveryInboxEnvelope: Decodable, Sendable {
    public static let byteLimit = 2 * 1024 * 1024
    public let schemaVersion: Int
    public let recoveryInbox: CollaborationRecoveryInbox
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", recoveryInbox = "recovery_inbox"
    }

    public static func decode(_ data: Data) throws -> Self {
        guard data.count <= byteLimit else { throw CollaborationRecoveryInboxError.oversized }
        let envelope = try JSONDecoder().decode(Self.self, from: data)
        guard envelope.schemaVersion == 1, envelope.recoveryInbox.schemaVersion == 1 else {
            throw CollaborationRecoveryInboxError.unsupportedSchema
        }
        let inbox = envelope.recoveryInbox
        for (entries, state) in [(inbox.retries, "retry"), (inbox.conflicts, "pending")] {
            var ids = Set<String>()
            for entry in entries {
                guard !entry.id.isEmpty, !entry.bindingID.isEmpty, ids.insert(entry.id).inserted,
                      entry.state == state, !entry.trigger.isEmpty, !entry.mechanism.isEmpty,
                      entry.attempts.map({ $0 >= 0 }) ?? true else {
                    throw CollaborationRecoveryInboxError.invalidEvidence
                }
            }
        }
        return envelope
    }
}

public struct CollaborationRecoveryInbox: Decodable, Equatable, Sendable {
    public let schemaVersion: Int
    public let retries: [CollaborationRecoveryInboxEntry]
    public let conflicts: [CollaborationRecoveryInboxEntry]
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", retries, conflicts
    }
}

public struct CollaborationRecoveryInboxEntry: Decodable, Equatable, Sendable {
    public let id, bindingID, sourceKind, sourceID: String
    public let inboxEventID: String?
    public let trigger, mechanism, state, at: String
    public let localRevision, baseRevision, remoteID, remoteRevision: String
    public let attempts: Int?
    public let nextAttemptAt, failureCode: String?
    public let evidence: [CollaborationRecoveryInboxEvidence]
    public let unknown: [String]
    enum CodingKeys: String, CodingKey {
        case id, bindingID = "binding_id", sourceKind = "source_kind", sourceID = "source_id"
        case inboxEventID = "inbox_event_id", trigger, mechanism, state, at
        case localRevision = "local_revision", baseRevision = "base_revision"
        case remoteID = "remote_id", remoteRevision = "remote_revision", attempts
        case nextAttemptAt = "next_attempt_at", failureCode = "failure_code", evidence, unknown
    }
}

public struct CollaborationRecoveryInboxEvidence: Decodable, Equatable, Sendable {
    public let name, value: String
}

import Foundation

/// Content-free projections only. Bodies, reviewed payloads and credentials are
/// intentionally not decoded even when an unrecognized producer supplies them.
public struct CollaborationSyncOperation: Decodable, Equatable, Identifiable, Sendable {
    public let id: String
    public let bindingID: String
    public let state: String
    public let attempts: Int
    public let failureCode: String?
    public let nextAttemptAt: String?
    public let updatedAt: String

    enum CodingKeys: String, CodingKey {
        case id, state, attempts
        case bindingID = "binding_id"
        case failureCode = "failure_code"
        case nextAttemptAt = "next_attempt_at"
        case updatedAt = "updated_at"
    }
}

public struct CollaborationSyncConflict: Decodable, Equatable, Identifiable, Sendable {
    public let id: String
    public let bindingID: String
    public let kind: String
    public let objectID: String
    public let baseRevision: String?
    public let localRevision: String
    public let remoteRevision: String
    public let state: String
    public let createdAt: String

    enum CodingKeys: String, CodingKey {
        case id, kind, state
        case bindingID = "binding_id"
        case objectID = "object_id"
        case baseRevision = "base_revision"
        case localRevision = "local_revision"
        case remoteRevision = "remote_revision"
        case createdAt = "created_at"
    }
}

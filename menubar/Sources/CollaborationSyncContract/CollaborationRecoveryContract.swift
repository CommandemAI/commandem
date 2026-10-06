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
    public let source: CollaborationSyncSource?
    public let action: String?
    public let previewDigest: String?
    public let reviewDigest: String?
    public let remoteID: String?
    public let remoteRevision: String?

    enum CodingKeys: String, CodingKey {
        case id, state, attempts, source, action
        case bindingID = "binding_id"
        case failureCode = "failure_code"
        case nextAttemptAt = "next_attempt_at"
        case updatedAt = "updated_at"
        case previewDigest = "preview_digest"
        case reviewDigest = "review_digest"
        case remoteID = "remote_id"
        case remoteRevision = "remote_revision"
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decode(String.self, forKey: .id)
        bindingID = try values.decode(String.self, forKey: .bindingID)
        state = try values.decode(String.self, forKey: .state)
        attempts = try values.decode(Int.self, forKey: .attempts)
        failureCode = try values.decodeIfPresent(String.self, forKey: .failureCode)
        nextAttemptAt = try values.decodeIfPresent(String.self, forKey: .nextAttemptAt)
        updatedAt = try values.decode(String.self, forKey: .updatedAt)
        // Additive inspection metadata may be absent or incompatible in an
        // older/newer producer. It never invalidates the established record.
        source = try? values.decode(CollaborationSyncSource.self, forKey: .source)
        action = try? values.decode(String.self, forKey: .action)
        previewDigest = try? values.decode(String.self, forKey: .previewDigest)
        reviewDigest = try? values.decode(String.self, forKey: .reviewDigest)
        remoteID = try? values.decode(String.self, forKey: .remoteID)
        remoteRevision = try? values.decode(String.self, forKey: .remoteRevision)
    }
}

/// Optional additive metadata: older catalogs remain readable. No body,
/// display path, endpoint, credential reference or reviewed payload is read.
public struct CollaborationSyncSource: Decodable, Equatable, Sendable {
    public let kind: String?
    public let id: String?
    public let revision: String?
    public let target: CollaborationSyncTarget?
    public let visibility: String?

    enum CodingKeys: String, CodingKey { case kind, id, revision, target, visibility }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        kind = try? values.decode(String.self, forKey: .kind)
        id = try? values.decode(String.self, forKey: .id)
        revision = try? values.decode(String.self, forKey: .revision)
        target = try? values.decode(CollaborationSyncTarget.self, forKey: .target)
        visibility = try? values.decode(String.self, forKey: .visibility)
    }
}

public struct CollaborationSyncTarget: Decodable, Equatable, Sendable {
    public let kind: String?
    public let projectID: String?
    public let objectID: String?

    enum CodingKeys: String, CodingKey {
        case kind
        case projectID = "project_id"
        case objectID = "object_id"
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        kind = try? values.decode(String.self, forKey: .kind)
        projectID = try? values.decode(String.self, forKey: .projectID)
        objectID = try? values.decode(String.self, forKey: .objectID)
    }
}

public struct CollaborationSyncBindingRecord: Decodable, Equatable, Sendable {
    public let binding: CollaborationSyncBindingIdentity?
    public let contractDigest: String?
    public let capabilityRevision: String?
    public let credentialConfigured: Bool?
    public let createdAt: String?
    public let updatedAt: String?

    enum CodingKeys: String, CodingKey {
        case binding
        case contractDigest = "contract_digest"
        case capabilityRevision = "capability_revision"
        case credentialConfigured = "credential_configured"
        case createdAt = "created_at"
        case updatedAt = "updated_at"
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        binding = try? values.decode(CollaborationSyncBindingIdentity.self, forKey: .binding)
        contractDigest = try? values.decode(String.self, forKey: .contractDigest)
        capabilityRevision = try? values.decode(String.self, forKey: .capabilityRevision)
        credentialConfigured = try? values.decode(Bool.self, forKey: .credentialConfigured)
        createdAt = try? values.decode(String.self, forKey: .createdAt)
        updatedAt = try? values.decode(String.self, forKey: .updatedAt)
    }
}

public struct CollaborationSyncBindingIdentity: Decodable, Equatable, Sendable {
    public let id: String?
    public let connection: CollaborationSyncConnection?
    public let localProjectID: String?
    public let remoteContainer: String?
    public let direction: String?
    public let authority: String?

    enum CodingKeys: String, CodingKey {
        case id, connection, direction, authority
        case localProjectID = "local_project_id"
        case remoteContainer = "remote_container"
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        // Preserve a readable ID even if another additive field is unknown.
        // Otherwise a partially incompatible duplicate could vanish during
        // the join and make an ambiguous destination look unique.
        id = try? values.decode(String.self, forKey: .id)
        connection = try? values.decode(CollaborationSyncConnection.self, forKey: .connection)
        localProjectID = try? values.decode(String.self, forKey: .localProjectID)
        remoteContainer = try? values.decode(String.self, forKey: .remoteContainer)
        direction = try? values.decode(String.self, forKey: .direction)
        authority = try? values.decode(String.self, forKey: .authority)
    }
}

public struct CollaborationSyncConnection: Decodable, Equatable, Sendable {
    public let provider: String?
    public let account: String?
    public let profile: String?

    enum CodingKeys: String, CodingKey { case provider, account, profile }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        provider = try? values.decode(String.self, forKey: .provider)
        account = try? values.decode(String.self, forKey: .account)
        profile = try? values.decode(String.self, forKey: .profile)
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

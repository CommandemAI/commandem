import Foundation

public enum CollaborationSyncContractError: Error, Equatable {
    case unsupportedSchema(Int)
    case invalidCapability(String)
    case invalidPrivacyPosture
    case missingPayload(String)
    case duplicateAvailability(CollaborationSyncAction)
    case incompleteAvailability([CollaborationSyncAction])
    case duplicateAdapter(String)
    case invalidAdapter(String)
    case invalidRecoveryEvidence
}

public enum CollaborationSyncAction: String, Codable, CaseIterable, Sendable {
    case contract
    case adapters
    case bindings
    case preview
    case apply
    case pull
    case health
    case conflicts
    case receipts
    case conformance

    public static let runtimeCases: [CollaborationSyncAction] = [
        .adapters, .bindings, .preview, .apply, .pull, .health, .conflicts, .receipts,
        .conformance,
    ]
}

public struct CollaborationSyncEnvelope: Decodable, Sendable {
    public let schemaVersion: Int
    public let action: CollaborationSyncAction
    public let collaborationSync: CollaborationSyncSnapshot?

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case action
        case collaborationSync = "collaboration_sync"
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        schemaVersion = try values.decode(Int.self, forKey: .schemaVersion)
        guard schemaVersion == 1 else {
            throw CollaborationSyncContractError.unsupportedSchema(schemaVersion)
        }
        action = try values.decode(CollaborationSyncAction.self, forKey: .action)
        collaborationSync = try values.decodeIfPresent(
            CollaborationSyncSnapshot.self, forKey: .collaborationSync)
        guard action == .contract, collaborationSync != nil else {
            throw CollaborationSyncContractError.missingPayload("collaboration_sync")
        }
    }

    public static func decode(_ data: Data) throws -> CollaborationSyncEnvelope {
        try JSONDecoder().decode(CollaborationSyncEnvelope.self, from: data)
    }
}

public struct CollaborationSyncSnapshot: Decodable, Equatable, Sendable {
    public let schemaVersion: Int
    public let capability: String
    public let availability: [CollaborationSyncAvailability]
    public let privacy: CollaborationPrivacyPosture
    public let adapters: [CollaborationAdapterRecord]
    public let bindingCount: Int
    public let bindings: [CollaborationSyncBindingRecord]
    public let operations: [CollaborationSyncOperation]
    public var operationCount: Int { operations.count }
    public let inboxCount: Int
    public let health: [CollaborationSyncHealth]
    public var healthCount: Int { health.count }
    public let conflicts: [CollaborationSyncConflict]
    public var conflictCount: Int { conflicts.count }
    public let receiptCount: Int
    public let tombstoneCount: Int
    public let open: [CollaborationSyncGap]

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case capability, availability, privacy, adapters, bindings, operations, inbox, health, conflicts
        case receipts, tombstones, open
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        schemaVersion = try values.decode(Int.self, forKey: .schemaVersion)
        guard schemaVersion == 1 else {
            throw CollaborationSyncContractError.unsupportedSchema(schemaVersion)
        }
        capability = try values.decode(String.self, forKey: .capability)
        guard capability == "collaboration" else {
            throw CollaborationSyncContractError.invalidCapability(capability)
        }
        availability = try values.decode([CollaborationSyncAvailability].self, forKey: .availability)
        privacy = try values.decode(CollaborationPrivacyPosture.self, forKey: .privacy)
        guard privacy.contentFree, privacy.localOnlyDefault,
              privacy.incognitoNoPersistNoSync, privacy.outboundReviewRequired
        else {
            throw CollaborationSyncContractError.invalidPrivacyPosture
        }
        adapters = try values.decode([CollaborationAdapterRecord].self, forKey: .adapters)
        bindings = try values.decode([CollaborationSyncBindingRecord].self, forKey: .bindings)
        bindingCount = bindings.count
        operations = try values.decode([CollaborationSyncOperation].self, forKey: .operations)
        inboxCount = try values.decode([IgnoredSurfaceRecord].self, forKey: .inbox).count
        health = try values.decode([CollaborationSyncHealth].self, forKey: .health)
        conflicts = try values.decode([CollaborationSyncConflict].self, forKey: .conflicts)
        receiptCount = try values.decode([IgnoredSurfaceRecord].self, forKey: .receipts).count
        tombstoneCount = try values.decode([IgnoredSurfaceRecord].self, forKey: .tombstones).count
        open = try values.decode([CollaborationSyncGap].self, forKey: .open)

        guard Set(operations.map(\.id)).count == operations.count,
              Set(conflicts.map(\.id)).count == conflicts.count,
              operations.allSatisfy({ !$0.id.isEmpty && !$0.bindingID.isEmpty && $0.attempts >= 0 }),
              conflicts.allSatisfy({ !$0.id.isEmpty && !$0.bindingID.isEmpty && !$0.objectID.isEmpty
                  && !$0.localRevision.isEmpty && !$0.remoteRevision.isEmpty }) else {
            throw CollaborationSyncContractError.invalidRecoveryEvidence
        }

        var seenActions = Set<CollaborationSyncAction>()
        for item in availability {
            guard seenActions.insert(item.action).inserted else {
                throw CollaborationSyncContractError.duplicateAvailability(item.action)
            }
        }
        let missing = CollaborationSyncAction.runtimeCases.filter { !seenActions.contains($0) }
        guard missing.isEmpty else {
            throw CollaborationSyncContractError.incompleteAvailability(missing)
        }

        var seenAdapters = Set<String>()
        for adapter in adapters {
            guard seenAdapters.insert(adapter.id).inserted else {
                throw CollaborationSyncContractError.duplicateAdapter(adapter.id)
            }
            guard !adapter.id.isEmpty,
                  !adapter.label.isEmpty,
                  !adapter.credential.isEmpty,
                  !adapter.conformance.isEmpty,
                  adapter.capabilities.schemaVersion == 1,
                  adapter.capabilities.provider == adapter.id,
                  !adapter.capabilities.evidenceRevision.isEmpty,
                  !adapter.capabilities.resources.isEmpty
            else {
                throw CollaborationSyncContractError.invalidAdapter(adapter.id)
            }
        }
    }

    /// Test fixtures are part of conformance evidence, never a product choice.
    public var productAdapters: [CollaborationAdapterRecord] {
        adapters.filter { !$0.testOnly && $0.status != .testOnly }
    }
}

public struct CollaborationSyncHealth: Codable, Equatable, Identifiable, Sendable {
    public var id: String { bindingID }
    public let bindingID: String
    public let state: String
    public let queued: Int
    public let retrying: Int
    public let failed: Int
    public let pendingInbox: Int
    public let pendingConflicts: Int
    public let rateLimitedUntil: String?
    public let updatedAt: String
    public let watcherState: String?
    public let watcherLastReconciliationAt: String?
    public let watcherFailureCode: String?

    enum CodingKeys: String, CodingKey {
        case state, queued, retrying, failed
        case bindingID = "binding_id"
        case pendingInbox = "pending_inbox"
        case pendingConflicts = "pending_conflicts"
        case rateLimitedUntil = "rate_limited_until"
        case updatedAt = "updated_at"
        case watcherState = "watcher_state"
        case watcherLastReconciliationAt = "watcher_last_reconciliation_at"
        case watcherFailureCode = "watcher_failure_code"
    }
}

private struct IgnoredSurfaceRecord: Decodable, Equatable, Sendable {
    init(from decoder: Decoder) throws {
        _ = try decoder.container(keyedBy: DynamicCodingKey.self)
    }
}

private struct DynamicCodingKey: CodingKey {
    let stringValue: String
    let intValue: Int?

    init?(stringValue: String) {
        self.stringValue = stringValue
        intValue = nil
    }

    init?(intValue: Int) {
        stringValue = String(intValue)
        self.intValue = intValue
    }
}

public struct CollaborationSyncAvailability: Codable, Equatable, Sendable {
    public let action: CollaborationSyncAction
    public let available: Bool
    public let reason: String?
}

public struct CollaborationPrivacyPosture: Codable, Equatable, Sendable {
    public let contentFree: Bool
    public let localOnlyDefault: Bool
    public let incognitoNoPersistNoSync: Bool
    public let outboundReviewRequired: Bool

    enum CodingKeys: String, CodingKey {
        case contentFree = "content_free"
        case localOnlyDefault = "local_only_default"
        case incognitoNoPersistNoSync = "incognito_no_persist_no_sync"
        case outboundReviewRequired = "outbound_review_required"
    }
}

public enum CollaborationAdapterStatus: String, Codable, Sendable {
    case reference
    case testOnly = "test_only"
}

public struct CollaborationAdapterRecord: Codable, Equatable, Identifiable, Sendable {
    public let id: String
    public let label: String
    public let status: CollaborationAdapterStatus
    public let network: Bool
    public let testOnly: Bool
    public let credential: String
    public let conformance: String
    public let capabilities: CollaborationCapabilities
    public let limitations: [String]

    enum CodingKeys: String, CodingKey {
        case id, label, status, network, credential, conformance, capabilities, limitations
        case testOnly = "test_only"
    }

    public var supportsNotes: Bool { capabilities.resources["note"] != nil }
    public var supportsComments: Bool { capabilities.resources["comment"] != nil }

    public var privateResourceSupport: CollaborationSupport? {
        let resources = capabilities.resources.values
        guard !resources.isEmpty else { return nil }
        let support = resources.compactMap { $0.features["private_resources"]?.support }
        guard support.count == resources.count else { return nil }
        if support.allSatisfy({ $0 == .supported }) { return .supported }
        if support.contains(.unsupported) { return .unsupported }
        return .partial
    }
}

public struct CollaborationCapabilities: Codable, Equatable, Sendable {
    public let schemaVersion: Int
    public let provider: String
    public let evidenceRevision: String
    public let resources: [String: CollaborationResourceCapability]

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case provider, resources
        case evidenceRevision = "evidence_revision"
    }
}

public struct CollaborationResourceCapability: Codable, Equatable, Sendable {
    public let remoteKinds: [String]
    public let operations: [String: CollaborationCapability]
    public let fields: [String: CollaborationFieldCapability]
    public let features: [String: CollaborationCapability]

    enum CodingKeys: String, CodingKey {
        case remoteKinds = "remote_kinds"
        case operations, fields, features
    }
}

public enum CollaborationSupport: String, Codable, Sendable {
    case supported
    case partial
    case readOnly = "read_only"
    case writeOnly = "write_only"
    case unsupported
}

public struct CollaborationCapability: Codable, Equatable, Sendable {
    public let support: CollaborationSupport
    public let reason: String?
}

public struct CollaborationFieldCapability: Codable, Equatable, Sendable {
    public let support: CollaborationSupport
    public let reason: String?
    public let allowedValues: [String]?

    enum CodingKeys: String, CodingKey {
        case support, reason
        case allowedValues = "allowed_values"
    }
}

public struct CollaborationSyncGap: Codable, Equatable, Identifiable, Sendable {
    public var id: String { name }
    public let name: String
    public let reason: String
}

import Foundation

public enum PlanningSyncContractError: Error, Equatable {
    case unsupportedSchema(Int)
    case invalidCapability(String)
    case missingPayload(String)
    case incompleteAvailability([PlanningSyncAction])
    case duplicateAvailability(PlanningSyncAction)
    case inconsistentAuthoredSource
}

public enum PlanningSyncAction: String, Codable, CaseIterable, Sendable {
    case contract
    case bindings
    case preview
    case apply
    case pull
    case health
    case conflicts
    case receipts

    public static let runtimeCases: [PlanningSyncAction] = [
        .bindings, .preview, .apply, .pull, .health, .conflicts, .receipts,
    ]
}

public struct PlanningSyncEnvelope: Decodable, Sendable {
    public let schemaVersion: Int
    public let action: PlanningSyncAction
    public let planningSync: PlanningSyncSnapshot?
    public let preview: PlanningSyncPreview?
    public let operation: PlanningSyncOperation?
    public let missionSource: PlanningSyncAuthoredSource?
    public let campaignSource: PlanningSyncAuthoredSource?

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case action
        case planningSync = "planning_sync"
        case preview
        case operation
        case missionSource = "mission_source"
        case campaignSource = "campaign_source"
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        schemaVersion = try values.decode(Int.self, forKey: .schemaVersion)
        guard schemaVersion == 1 else {
            throw PlanningSyncContractError.unsupportedSchema(schemaVersion)
        }
        action = try values.decode(PlanningSyncAction.self, forKey: .action)
        planningSync = try values.decodeIfPresent(PlanningSyncSnapshot.self, forKey: .planningSync)
        preview = try values.decodeIfPresent(PlanningSyncPreview.self, forKey: .preview)
        operation = try values.decodeIfPresent(PlanningSyncOperation.self, forKey: .operation)
        missionSource = try values.decodeIfPresent(PlanningSyncAuthoredSource.self, forKey: .missionSource)
        campaignSource = try values.decodeIfPresent(PlanningSyncAuthoredSource.self, forKey: .campaignSource)
        if missionSource != nil || campaignSource != nil {
            guard action == .preview, let preview,
                  !(missionSource != nil && campaignSource != nil),
                  let authored = missionSource ?? campaignSource,
                  authored.source.ref == preview.source,
                  authored.source.revision == preview.sourceRevision,
                  preview.source.kind == (missionSource != nil ? "mission" : "campaign") else {
                throw PlanningSyncContractError.inconsistentAuthoredSource
            }
        }

        switch action {
        case .contract:
            guard planningSync != nil else {
                throw PlanningSyncContractError.missingPayload("planning_sync")
            }
        case .preview:
            guard preview != nil else {
                throw PlanningSyncContractError.missingPayload("preview")
            }
        case .apply, .pull:
            guard operation != nil || planningSync != nil else {
                throw PlanningSyncContractError.missingPayload("operation")
            }
        case .bindings, .health, .conflicts, .receipts:
            guard planningSync != nil else {
                throw PlanningSyncContractError.missingPayload("planning_sync")
            }
        }
    }

    public static func decode(_ data: Data) throws -> PlanningSyncEnvelope {
        try JSONDecoder().decode(PlanningSyncEnvelope.self, from: data)
    }
}

public struct PlanningSyncSnapshot: Decodable, Equatable, Sendable {
    public let schemaVersion: Int
    public let capability: String
    public let availability: [PlanningSyncAvailability]
    public let bindings: [PlanningSyncBindingRecord]
    public let previews: [PlanningSyncPreview]
    public let operations: [PlanningSyncOperation]
    public let health: [PlanningSyncHealth]
    public let conflicts: [PlanningSyncConflict]
    public let receipts: [PlanningSyncReceipt]

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case capability, availability, bindings, previews, operations, health, conflicts, receipts
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        schemaVersion = try values.decode(Int.self, forKey: .schemaVersion)
        guard schemaVersion == 1 else {
            throw PlanningSyncContractError.unsupportedSchema(schemaVersion)
        }
        capability = try values.decode(String.self, forKey: .capability)
        guard capability == "planning_sync" else {
            throw PlanningSyncContractError.invalidCapability(capability)
        }
        availability = try values.decode([PlanningSyncAvailability].self, forKey: .availability)
        bindings = try values.decode([PlanningSyncBindingRecord].self, forKey: .bindings)
        previews = try values.decode([PlanningSyncPreview].self, forKey: .previews)
        operations = try values.decode([PlanningSyncOperation].self, forKey: .operations)
        health = try values.decode([PlanningSyncHealth].self, forKey: .health)
        conflicts = try values.decode([PlanningSyncConflict].self, forKey: .conflicts)
        receipts = try values.decode([PlanningSyncReceipt].self, forKey: .receipts)

        var seen = Set<PlanningSyncAction>()
        for item in availability {
            if !seen.insert(item.action).inserted {
                throw PlanningSyncContractError.duplicateAvailability(item.action)
            }
        }
        let missing = PlanningSyncAction.runtimeCases.filter { !seen.contains($0) }
        guard missing.isEmpty else {
            throw PlanningSyncContractError.incompleteAvailability(missing)
        }
    }
}

public struct PlanningSyncAvailability: Codable, Equatable, Sendable {
    public let action: PlanningSyncAction
    public let available: Bool
    public let reason: String?
}

public struct PlanningSyncConnection: Codable, Equatable, Sendable {
    public let provider: String
    public let account: String
    public let profile: String
    public let endpoint: String?
}

public struct PlanningSyncObjectRef: Codable, Equatable, Hashable, Sendable {
    public let project: String
    public let kind: String
    public let id: String
}

/// Optional source evidence accompanies authored preview envelopes, not runtime
/// snapshots. Decode only identity and content-free omissions; never invent an
/// empty omission list for a snapshot that did not supply source evidence.
public struct PlanningSyncAuthoredSource: Decodable, Equatable, Sendable {
    public struct Source: Decodable, Equatable, Sendable {
        public let ref: PlanningSyncObjectRef
        public let revision: String
    }
    public struct Omission: Decodable, Equatable, Sendable {
        public let kind: String
        public let count: Int
        public let reason: String
    }
    public let source: Source
    public let omissions: [Omission]
}

public struct PlanningSyncRemoteObject: Codable, Equatable, Sendable {
    public let source: PlanningSyncObjectRef
    public let remoteKind: String
    public let remoteID: String
    enum CodingKeys: String, CodingKey {
        case source
        case remoteKind = "remote_kind"
        case remoteID = "remote_id"
    }
}

public struct PlanningSyncPrivateResources: Codable, Equatable, Sendable {
    public let support: String
    public let reason: String?
}

public struct PlanningSyncMapping: Codable, Equatable, Sendable {
    public let version: String
}

public struct PlanningSyncBinding: Codable, Equatable, Sendable {
    public let id: String
    public let connection: PlanningSyncConnection
    public let localProject: String
    public let remoteContainer: String
    public let direction: String
    public let authority: String
    public let mapping: PlanningSyncMapping

    enum CodingKeys: String, CodingKey {
        case id, connection, direction, authority, mapping
        case localProject = "local_project"
        case remoteContainer = "remote_container"
    }
}

public struct PlanningSyncBindingRecord: Codable, Equatable, Identifiable, Sendable {
    public var id: String { binding.id }
    public let binding: PlanningSyncBinding
    public let enabled: Bool
    public let remoteID: String?
    public let remoteRevision: String?
    public let lastSyncAt: String?

    enum CodingKeys: String, CodingKey {
        case binding, enabled
        case remoteID = "remote_id"
        case remoteRevision = "remote_revision"
        case lastSyncAt = "last_sync_at"
    }
}

public struct PlanningSyncFieldWrite: Codable, Equatable, Sendable {
    public let localField: String
    public let remoteField: String
    public let value: String

    enum CodingKeys: String, CodingKey {
        case localField = "local_field"
        case remoteField = "remote_field"
        case value
    }
}

public struct PlanningSyncRelationWrite: Codable, Equatable, Sendable {
    public let localRelation: String
    public let remoteType: String
    public let target: PlanningSyncObjectRef

    enum CodingKeys: String, CodingKey {
        case localRelation = "local_relation"
        case remoteType = "remote_type"
        case target
    }
}

public struct PlanningSyncCoercion: Codable, Equatable, Sendable {
    public let field: String
    public let from: String
    public let to: String
    public let reason: String
}

public struct PlanningSyncLoss: Codable, Equatable, Sendable {
    public let field: String
    public let relation: String?
    public let target: PlanningSyncObjectRef?
    public let severity: String
    public let reason: String
}

public struct PlanningSyncPreview: Codable, Equatable, Sendable {
    public let bindingID: String
    public let connection: PlanningSyncConnection
    public let source: PlanningSyncObjectRef
    public let sourceRevision: String
    public let operation: String
    public let remoteKind: String
    public let remoteObject: PlanningSyncRemoteObject?
    public let projectionMode: String?
    public let container: PlanningSyncObjectRef?
    public let containerField: String?
    public let privateResources: PlanningSyncPrivateResources?
    public let remoteContainer: String
    public let direction: String
    public let authority: String
    public let mappingVersion: String
    public let capabilityEvidence: String
    public let writes: [PlanningSyncFieldWrite]
    public let relations: [PlanningSyncRelationWrite]
    public let coercions: [PlanningSyncCoercion]
    public let losses: [PlanningSyncLoss]
    public let blocked: Bool
    public let digest: String

    enum CodingKeys: String, CodingKey {
        case connection, source, operation, direction, authority, writes, relations, coercions, losses, blocked, digest
        case bindingID = "binding_id"
        case sourceRevision = "source_revision"
        case remoteKind = "remote_kind"
        case remoteObject = "remote_object"
        case projectionMode = "projection_mode"
        case container
        case containerField = "container_field"
        case privateResources = "private_resources"
        case remoteContainer = "remote_container"
        case mappingVersion = "mapping_version"
        case capabilityEvidence = "capability_evidence"
    }
}

public struct PlanningSyncOperation: Codable, Equatable, Identifiable, Sendable {
    public var id: String { "\(action.rawValue):\(bindingID):\(previewDigest ?? sourceRevision ?? "-")" }
    public let schemaVersion: Int
    public let action: PlanningSyncAction
    public let status: String
    public let bindingID: String
    public let connection: PlanningSyncConnection
    public let source: PlanningSyncObjectRef?
    public let sourceRevision: String?
    public let previewDigest: String?
    public let remoteContainer: String
    public let mappingVersion: String

    enum CodingKeys: String, CodingKey {
        case action, status, connection, source
        case schemaVersion = "schema_version"
        case bindingID = "binding_id"
        case sourceRevision = "source_revision"
        case previewDigest = "preview_digest"
        case remoteContainer = "remote_container"
        case mappingVersion = "mapping_version"
    }
}

public struct PlanningSyncHealth: Codable, Equatable, Identifiable, Sendable {
    public var id: String { bindingID }
    public let bindingID: String
    public let state: String
    public let checkedAt: String?
    public let detail: String?

    enum CodingKeys: String, CodingKey {
        case state, detail
        case bindingID = "binding_id"
        case checkedAt = "checked_at"
    }
}

public struct PlanningSyncConflict: Codable, Equatable, Identifiable, Sendable {
    public let id: String
    public let bindingID: String
    public let source: PlanningSyncObjectRef
    public let field: String?
    public let baseRevision: String
    public let localRevision: String
    public let remoteRevision: String
    public let state: String

    enum CodingKeys: String, CodingKey {
        case id, source, field, state
        case bindingID = "binding_id"
        case baseRevision = "base_revision"
        case localRevision = "local_revision"
        case remoteRevision = "remote_revision"
    }
}

public struct PlanningSyncReceipt: Codable, Equatable, Identifiable, Sendable {
    public let id: String
    public let bindingID: String
    public let action: PlanningSyncAction
    public let status: String
    public let source: PlanningSyncObjectRef?
    public let sourceRevision: String?
    public let previewDigest: String?
    public let remoteRevision: String?
    public let at: String

    enum CodingKeys: String, CodingKey {
        case id, action, status, source, at
        case bindingID = "binding_id"
        case sourceRevision = "source_revision"
        case previewDigest = "preview_digest"
        case remoteRevision = "remote_revision"
    }
}

public struct PlanningSyncSummary: Equatable, Sendable {
    public enum State: String, Sendable {
        case localOnly = "Local only"
        case connected = "Connected"
        case syncing = "Syncing"
        case attention = "Needs attention"
    }

    public let state: State
    public let bindingCount: Int
    public let previewCount: Int
    public let applyCount: Int
    public let pullCount: Int
    public let conflictCount: Int
    public let receiptCount: Int

    public init(snapshot: PlanningSyncSnapshot) {
        bindingCount = snapshot.bindings.count
        previewCount = snapshot.previews.count
        applyCount = snapshot.operations.filter { $0.action == .apply }.count
        pullCount = snapshot.operations.filter { $0.action == .pull }.count
        conflictCount = snapshot.conflicts.count
        receiptCount = snapshot.receipts.count
        if !snapshot.conflicts.isEmpty || snapshot.health.contains(where: { $0.state == "attention" }) {
            state = .attention
        } else if snapshot.operations.contains(where: { $0.status == "queued" || $0.status == "running" }) {
            state = .syncing
        } else if snapshot.bindings.isEmpty {
            state = .localOnly
        } else {
            state = .connected
        }
    }
}

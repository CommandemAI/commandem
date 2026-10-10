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
    /// Optional for older CLI contracts. These qualify saved records, not a
    /// live provider probe; presentation must not promote unknown vocabulary.
    public let evidenceScope: String?
    public let providerHealth: String?
    public let explanation: String?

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
        case evidenceScope = "evidence_scope"
        case providerHealth = "provider_health"
        case explanation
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

/// Static file compatibility within an adapter's transport. These declarations
/// do not establish a configured destination, current health, or authorization.
public struct CollaborationAdapterFileModeRecord: Codable, Equatable, Identifiable, Sendable {
    public let id: String
    public let label: String
    public let transport: String
    public let scope: String
    public let conformance: String
    public let limitations: [String]

    public init(
        id: String, label: String, transport: String, scope: String,
        conformance: String, limitations: [String]
    ) {
        self.id = id
        self.label = label
        self.transport = transport
        self.scope = scope
        self.conformance = conformance
        self.limitations = limitations
    }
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
    public let fileModes: [CollaborationAdapterFileModeRecord]
    /// A malformed additive catalog must not erase the adapter's core evidence
    /// or imply that an empty, authoritative file-mode catalog was received.
    public let fileModeCatalogUnavailable: Bool

    enum CodingKeys: String, CodingKey {
        case id, label, status, network, credential, conformance, capabilities, limitations
        case testOnly = "test_only"
        case fileModes = "file_modes"
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decode(String.self, forKey: .id)
        label = try values.decode(String.self, forKey: .label)
        status = try values.decode(CollaborationAdapterStatus.self, forKey: .status)
        network = try values.decode(Bool.self, forKey: .network)
        testOnly = try values.decode(Bool.self, forKey: .testOnly)
        credential = try values.decode(String.self, forKey: .credential)
        conformance = try values.decode(String.self, forKey: .conformance)
        capabilities = try values.decode(CollaborationCapabilities.self, forKey: .capabilities)
        limitations = try values.decode([String].self, forKey: .limitations)

        // This metadata is optional across CLI/app versions. Refuse the whole
        // list on drift rather than rendering a misleading partly valid one.
        let decodedModes: [CollaborationAdapterFileModeRecord]?
        do {
            decodedModes = try values.decodeIfPresent(
                [CollaborationAdapterFileModeRecord].self, forKey: .fileModes) ?? []
        } catch {
            decodedModes = nil
        }
        if let modes = decodedModes,
           Self.validFileModes(modes, transport: id, testOnly: testOnly, status: status) {
            fileModes = modes
            fileModeCatalogUnavailable = false
        } else {
            fileModes = []
            fileModeCatalogUnavailable = true
        }
    }

    public func encode(to encoder: Encoder) throws {
        // Invalid metadata is retained only as a read-only unavailable state.
        // Omitting it on write-back would launder that state into legacy absence.
        guard !fileModeCatalogUnavailable,
              Self.validFileModes(fileModes, transport: id, testOnly: testOnly, status: status)
        else {
            throw EncodingError.invalidValue(self, .init(
                codingPath: encoder.codingPath + [CodingKeys.fileModes],
                debugDescription: "Unavailable file-mode metadata cannot be encoded as an authoritative catalog"))
        }
        var values = encoder.container(keyedBy: CodingKeys.self)
        try values.encode(id, forKey: .id)
        try values.encode(label, forKey: .label)
        try values.encode(status, forKey: .status)
        try values.encode(network, forKey: .network)
        try values.encode(testOnly, forKey: .testOnly)
        try values.encode(credential, forKey: .credential)
        try values.encode(conformance, forKey: .conformance)
        try values.encode(capabilities, forKey: .capabilities)
        try values.encode(limitations, forKey: .limitations)
        if !fileModes.isEmpty {
            try values.encode(fileModes, forKey: .fileModes)
        }
    }

    private static func validFileModes(
        _ modes: [CollaborationAdapterFileModeRecord], transport: String,
        testOnly: Bool, status: CollaborationAdapterStatus
    ) -> Bool {
        // Mirror internal/collabsync/surface.go's validateAdapterFileModes wire
        // bounds. Unknown valid identities and additive fields remain allowed.
        guard modes.count <= 16,
              modes.isEmpty || (!testOnly && status != .testOnly)
        else { return false }
        var seen = Set<String>()
        for mode in modes {
            guard !mode.id.isEmpty, mode.id.utf8.count <= 64,
                  mode.id.utf8.allSatisfy({
                      (97...122).contains($0) || (48...57).contains($0) || $0 == 95
                  }),
                  seen.insert(mode.id).inserted, mode.transport == transport,
                  validFileModeText(mode.label, maxBytes: 256),
                  validFileModeText(mode.scope, maxBytes: 1024),
                  validFileModeText(mode.conformance, maxBytes: 512),
                  (1...16).contains(mode.limitations.count),
                  mode.limitations.allSatisfy({ validFileModeText($0, maxBytes: 1024) })
            else { return false }
        }
        return true
    }

    private static func validFileModeText(_ value: String, maxBytes: Int) -> Bool {
        !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && value.utf8.count <= maxBytes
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

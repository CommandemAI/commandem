import Combine
import CryptoKit
import Foundation

struct CollaborationDestinationRemovalRequest: Codable, Equatable {
    var schemaVersion = 1
    let bindingID: String
    let contractDigest: String
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", bindingID = "binding_id", contractDigest = "contract_digest"
    }
    var valid: Bool {
        schemaVersion == 1 && !bindingID.isEmpty && bindingID.utf8.count <= 4096 &&
            bindingID == bindingID.trimmingCharacters(in: .whitespacesAndNewlines) &&
            !bindingID.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains) &&
            removalDigestValid(contractDigest)
    }
    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.schemaVersion == rhs.schemaVersion && removalBytesEqual(lhs.bindingID, rhs.bindingID) &&
            removalBytesEqual(lhs.contractDigest, rhs.contractDigest)
    }
}

struct CollaborationDestinationRemovalPlan: Identifiable {
    struct Credential: Decodable {
        let profile: String
        let reference: String?
    }
    struct Binding: Decodable {
        let id: String
        let capability: String
        let provider: String
        let account: String
        let profile: String
        let localProject: String
        let remoteContainer: String
        let direction: String
        let authority: String
        let pushEnabled: Bool
        let pullEnabled: Bool
        let mappingVersion: String
        let capabilityRevision: String
        let credential: Credential
        let contract: CollaborationDestinationSetupPlan.Binding
        let contractDigest: String
        let createdAt: String
        let updatedAt: String
        enum CodingKeys: String, CodingKey {
            case id, capability, provider, account, profile, direction, authority, credential, contract
            case localProject = "local_project", remoteContainer = "remote_container"
            case pushEnabled = "push_enabled", pullEnabled = "pull_enabled", mappingVersion = "mapping_version"
            case capabilityRevision = "capability_revision", contractDigest = "contract_digest"
            case createdAt = "created_at", updatedAt = "updated_at"
        }
    }
    struct Checkpoint: Decodable {
        let bindingID: String
        let pullCursor: String?
        let pushCursor: String?
        let rateLimitedUntil: String
        let updatedAt: String
        enum CodingKeys: String, CodingKey {
            case bindingID = "binding_id", pullCursor = "pull_cursor", pushCursor = "push_cursor"
            case rateLimitedUntil = "rate_limited_until", updatedAt = "updated_at"
        }
    }
    struct Wire: Decodable {
        let schemaVersion: Int
        let request: CollaborationDestinationRemovalRequest
        let binding: Binding?
        let checkpoint: Checkpoint?
        let stateDigest: String
        let allowed: Bool
        let denials: [String]
        let disclosures: [String]
        let digest: String
        enum CodingKeys: String, CodingKey {
            case schemaVersion = "schema_version", stateDigest = "state_digest"
            case request, binding, checkpoint, allowed, denials, disclosures, digest
        }
    }
    let wire: Wire
    let rawJSON: String
    let submittedRequest: CollaborationDestinationRemovalRequest
    var id: String { wire.digest }

    init(response: String, submittedRequest: CollaborationDestinationRemovalRequest) throws {
        let document = try DestinationSetupJSON(response, payloadKey: "binding_removal_plan", action: "preview")
        let object = document.payload
        try DestinationSetupJSON.members(object, required: ["schema_version", "request", "state_digest", "allowed",
            "denials", "disclosures", "digest"], optional: ["binding", "checkpoint"])
        try DestinationSetupJSON.members(DestinationSetupJSON.object(object["request"]),
            required: ["schema_version", "binding_id", "contract_digest"])
        if let rawBinding = object["binding"] {
            let binding = try DestinationSetupJSON.object(rawBinding)
            try DestinationSetupJSON.members(binding, required: ["id", "capability", "provider", "account", "profile",
                "local_project", "remote_container", "direction", "authority", "push_enabled", "pull_enabled",
                "mapping_version", "capability_revision", "credential", "contract", "contract_digest", "created_at", "updated_at"])
            try DestinationSetupJSON.members(DestinationSetupJSON.object(binding["credential"]),
                required: ["profile"], optional: ["reference"])
            let contract = try DestinationSetupJSON.object(binding["contract"])
            try DestinationSetupJSON.members(contract, required: ["id", "connection", "local_project_id", "remote_container",
                "direction", "authority", "mapping"])
            try DestinationSetupJSON.members(DestinationSetupJSON.object(contract["connection"]),
                required: ["provider", "account", "profile"], optional: ["endpoint"])
            let mapping = try DestinationSetupJSON.object(contract["mapping"])
            try DestinationSetupJSON.members(mapping, required: ["version", "kinds"])
            for kind in try DestinationSetupJSON.object(mapping["kinds"]).values {
                try DestinationSetupJSON.members(DestinationSetupJSON.object(kind), required: ["remote_kind"],
                    optional: ["fields", "value_mappings", "required"])
            }
        }
        if let checkpoint = object["checkpoint"] {
            try DestinationSetupJSON.members(DestinationSetupJSON.object(checkpoint),
                required: ["binding_id", "rate_limited_until", "updated_at"], optional: ["pull_cursor", "push_cursor"])
        }
        let decoded = try JSONDecoder().decode(Wire.self, from: Data(document.rawPayload.utf8))
        guard submittedRequest.valid, decoded.schemaVersion == 1, decoded.request == submittedRequest,
              removalDigestValid(decoded.stateDigest), removalDigestValid(decoded.digest),
              decoded.allowed == decoded.denials.isEmpty,
              !decoded.disclosures.isEmpty, decoded.disclosures.count <= 24, decoded.denials.count <= 24,
              (decoded.disclosures + decoded.denials).allSatisfy({ !$0.isEmpty && $0.utf8.count <= 4096 }),
              (decoded.disclosures + decoded.denials).reduce(0, { $0 + $1.utf8.count }) <= 16000,
              decoded.binding != nil || (decoded.checkpoint == nil && !decoded.allowed),
              !decoded.allowed || (decoded.binding != nil && decoded.checkpoint != nil) else {
            throw DestinationSetupJSON.ContractError.invalid
        }
        if let binding = decoded.binding {
            let contract = binding.contract
            let rawBinding = try DestinationSetupJSON.object(object["binding"])
            guard binding.capability == "collaboration", removalBytesEqual(binding.id, submittedRequest.bindingID),
                  removalDigestValid(binding.contractDigest),
                  removalBytesEqual(binding.contractDigest, try removalDigest(rawBinding["contract"]!)),
                  !decoded.allowed || removalBytesEqual(binding.contractDigest, submittedRequest.contractDigest),
                  removalBytesEqual(binding.id, contract.id), removalBytesEqual(binding.provider, contract.connection.provider),
                  removalBytesEqual(binding.account, contract.connection.account), removalBytesEqual(binding.profile, contract.connection.profile),
                  removalBytesEqual(binding.localProject, contract.localProjectID), removalBytesEqual(binding.remoteContainer, contract.remoteContainer),
                  removalBytesEqual(binding.direction, contract.direction), removalBytesEqual(binding.authority, contract.authority),
                  removalBytesEqual(binding.mappingVersion, contract.mapping.version),
                  [binding.id, binding.provider, binding.account, binding.profile, binding.localProject, binding.remoteContainer,
                   binding.direction, binding.authority, binding.mappingVersion, binding.capabilityRevision,
                   binding.createdAt, binding.updatedAt].allSatisfy({ !$0.isEmpty && $0.utf8.count <= 4096 }) else {
                throw DestinationSetupJSON.ContractError.invalid
            }
        }
        if let checkpoint = decoded.checkpoint {
            guard removalBytesEqual(checkpoint.bindingID, "capability:collaboration:" + submittedRequest.bindingID),
                  [checkpoint.bindingID, checkpoint.rateLimitedUntil, checkpoint.updatedAt].allSatisfy({ !$0.isEmpty && $0.utf8.count <= 4096 }),
                  [checkpoint.pullCursor, checkpoint.pushCursor].compactMap({ $0 }).allSatisfy({ $0.utf8.count <= 4096 }) else {
                throw DestinationSetupJSON.ContractError.invalid
            }
        }
        var unsigned = object
        unsigned["digest"] = ""
        guard removalBytesEqual(decoded.digest, try removalDigest(unsigned)) else { throw DestinationSetupJSON.ContractError.invalid }
        wire = decoded
        rawJSON = document.rawPayload
        self.submittedRequest = submittedRequest
    }
}

struct CollaborationDestinationRemovalResult: Decodable {
    let schemaVersion: Int
    let bindingID: String
    let reviewDigest: String
    let removed: Bool
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", bindingID = "binding_id", reviewDigest = "review_digest", removed
    }
    init(response: String, plan: CollaborationDestinationRemovalPlan) throws {
        let document = try DestinationSetupJSON(response, payloadKey: "binding_removal", action: "apply")
        try DestinationSetupJSON.members(document.payload, required: ["schema_version", "binding_id", "review_digest", "removed"])
        self = try JSONDecoder().decode(Self.self, from: Data(document.rawPayload.utf8))
        guard schemaVersion == 1, removed, removalBytesEqual(bindingID, plan.submittedRequest.bindingID),
              removalBytesEqual(reviewDigest, plan.id) else { throw DestinationSetupJSON.ContractError.invalid }
    }
}

typealias CollaborationDestinationRemovalRunner = @Sendable ([String], String) async -> CommandemExec.Result

@MainActor
final class CollaborationDestinationRemovalModel: ObservableObject {
    @Published private(set) var plan: CollaborationDestinationRemovalPlan?
    @Published private(set) var result: CollaborationDestinationRemovalResult?
    @Published private(set) var working = false
    @Published private(set) var error: String?
    @Published private(set) var unconfirmed = false
    let commandemPath: String
    private let runner: CollaborationDestinationRemovalRunner
    private var generation: UInt64 = 0

    init(commandemPath: String, runner: CollaborationDestinationRemovalRunner? = nil) {
        self.commandemPath = commandemPath
        self.runner = runner ?? { args, input in
            await CommandemExec.capture(commandemPath: commandemPath, args, stdin: input)
        }
    }
    func invalidate() {
        generation &+= 1
        plan = nil; result = nil; error = nil; unconfirmed = false
    }
    func cancel() { invalidate() }

    func preview(request: CollaborationDestinationRemovalRequest) async {
        guard !working else { return }
        invalidate()
        guard !commandemPath.isEmpty, request.valid else {
            error = "A unique recorded binding, exact contract digest and connected CLI are required for removal review. Refresh the inventory."
            return
        }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        guard let input = try? encoder.encode(request) else { return }
        let token = generation
        working = true
        defer { working = false }
        let response = await runner(["sync", "collaboration", "--preview-binding-removal", "-", "--json"],
                                    String(decoding: input, as: UTF8.self))
        guard generation == token, !Task.isCancelled else { return }
        guard response.ok else {
            error = "Removal preview failed. No removal command was started. Refresh the inventory or update the CLI before reviewing again."
            return
        }
        do { plan = try CollaborationDestinationRemovalPlan(response: response.output, submittedRequest: request) }
        catch { self.error = "The removal review did not match this captured destination. No removal command was started." }
    }

    func apply(request: CollaborationDestinationRemovalRequest, acknowledged: Bool) async -> Bool {
        guard !working, let reviewed = plan else { return false }
        guard request == reviewed.submittedRequest else {
            invalidate()
            error = "The selected destination changed. Preview its exact configuration again before removal."
            return false
        }
        guard acknowledged, reviewed.wire.allowed, !commandemPath.isEmpty else {
            error = "Removal requires an allowed review and explicit acknowledgement. No removal command was started."
            return false
        }
        let token = generation
        working = true; error = nil; result = nil; unconfirmed = false
        defer { working = false }
        let response = await runner(["sync", "collaboration", "--apply-binding-removal", "-",
            "--approve-digest", reviewed.id, "--json"], reviewed.rawJSON)
        guard generation == token else { return false }
        plan = nil
        guard !Task.isCancelled else {
            unconfirmed = true
            error = "Configuration removal was interrupted and is unconfirmed. Close this review and refresh the destination inventory before trying again."
            return false
        }
        guard response.ok else {
            unconfirmed = true
            error = "Configuration removal was not confirmed. Close this review and refresh the destination inventory before trying again."
            return false
        }
        do {
            result = try CollaborationDestinationRemovalResult(response: response.output, plan: reviewed)
            return true
        } catch {
            unconfirmed = true
            self.error = "The receipt did not confirm this configuration removal. Close this review and refresh the destination inventory before trying again."
            return false
        }
    }
}

private func removalBytesEqual(_ lhs: String, _ rhs: String) -> Bool { lhs.utf8.elementsEqual(rhs.utf8) }
private func removalDigestValid(_ value: String) -> Bool {
    value.hasPrefix("sha256:") && value.utf8.count == 71 && value.dropFirst(7).allSatisfy { "0123456789abcdef".contains($0) }
}
private func removalDigest(_ value: Any) throws -> String {
    "sha256:" + SHA256.hash(data: try DestinationSetupJSON.canonical(value)).map { String(format: "%02x", $0) }.joined()
}

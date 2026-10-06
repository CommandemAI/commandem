import Combine
import CoreFoundation
import CryptoKit
import Foundation

/// A destination draft contains configuration references, never Note/Comment content.
struct CollaborationDestinationSetupDraft: Equatable {
    var bindingID: String
    var account: String
    var profile: String
    var projectID: String
    var directory: String
    var acknowledged: Bool

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.acknowledged == rhs.acknowledged &&
            zip([lhs.bindingID, lhs.account, lhs.profile, lhs.projectID, lhs.directory],
                [rhs.bindingID, rhs.account, rhs.profile, rhs.projectID, rhs.directory])
            .allSatisfy { setupBytesEqual($0, $1) }
    }

    func request(privacyMode: String) -> CollaborationDestinationSetupRequest {
        .init(schemaVersion: 1, bindingID: bindingID, account: account, profile: profile,
              projectID: projectID, directory: directory, privacyMode: privacyMode,
              acknowledged: acknowledged)
    }
}

struct CollaborationDestinationSetupRequest: Codable, Equatable {
    let schemaVersion: Int
    let bindingID: String
    let account: String
    let profile: String
    let projectID: String
    let directory: String
    let privacyMode: String
    let acknowledged: Bool

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", bindingID = "binding_id", projectID = "project_id"
        case privacyMode = "privacy_mode"
        case account, profile, directory, acknowledged
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.schemaVersion == rhs.schemaVersion && lhs.acknowledged == rhs.acknowledged &&
            zip([lhs.bindingID, lhs.account, lhs.profile, lhs.projectID, lhs.directory, lhs.privacyMode],
                [rhs.bindingID, rhs.account, rhs.profile, rhs.projectID, rhs.directory, rhs.privacyMode])
            .allSatisfy { setupBytesEqual($0, $1) }
    }

    fileprivate var valid: Bool {
        schemaVersion == 1 && ["standard", "strict", "incognito"].contains(privacyMode) &&
            directory.hasPrefix("/") &&
            [bindingID, account, profile, projectID, directory].allSatisfy {
                !$0.isEmpty && $0.utf8.count <= 4096 &&
                    $0 == $0.trimmingCharacters(in: .whitespacesAndNewlines) &&
                    !$0.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains)
            }
    }
}

struct CollaborationDestinationSetupPlan: Identifiable {
    struct Connection: Decodable {
        let provider: String
        let account: String
        let profile: String
        let endpoint: String?
    }
    struct KindMapping: Decodable {
        let remoteKind: String
        let fields: [String: String]?
        let valueMappings: [String: [String: String]]?
        let required: [String]?
        enum CodingKeys: String, CodingKey {
            case remoteKind = "remote_kind", valueMappings = "value_mappings", fields, required
        }
    }
    struct Mapping: Decodable {
        let version: String
        let kinds: [String: KindMapping]
    }
    struct Binding: Decodable {
        let id: String
        let connection: Connection
        let localProjectID: String
        let remoteContainer: String
        let direction: String
        let authority: String
        let mapping: Mapping
        enum CodingKeys: String, CodingKey {
            case id, connection, direction, authority, mapping
            case localProjectID = "local_project_id", remoteContainer = "remote_container"
        }
    }
    struct Credential: Decodable {
        let profile: String
        let reference: String?
    }
    struct Wire: Decodable {
        let schemaVersion: Int
        let request: CollaborationDestinationSetupRequest
        let binding: Binding
        let credential: Credential
        let capabilityEvidence: String
        let fileMode: String
        let retention: String
        let disclosures: [String]
        let allowed: Bool
        let denials: [String]
        let digest: String
        enum CodingKeys: String, CodingKey {
            case schemaVersion = "schema_version", capabilityEvidence = "capability_evidence", fileMode = "file_mode"
            case request, binding, credential, retention, disclosures, allowed, denials, digest
        }
    }

    let wire: Wire
    /// The exact original plan object. Apply never rebuilds it from editable inputs.
    let rawJSON: String
    let submittedRequest: CollaborationDestinationSetupRequest
    var id: String { wire.digest }

    init(response: String, submittedRequest: CollaborationDestinationSetupRequest,
         canonicalDirectory: String) throws {
        let document = try DestinationSetupJSON(response, payloadKey: "local_markdown_setup_plan", action: "preview")
        let object = document.payload
        try DestinationSetupJSON.members(object, required: ["schema_version", "request", "binding", "credential",
            "capability_evidence", "file_mode", "retention", "disclosures", "allowed", "denials", "digest"])
        let request = try DestinationSetupJSON.object(object["request"])
        try DestinationSetupJSON.members(request, required: ["schema_version", "binding_id", "account", "profile",
            "project_id", "directory", "privacy_mode", "acknowledged"])
        let binding = try DestinationSetupJSON.object(object["binding"])
        try DestinationSetupJSON.members(binding, required: ["id", "connection", "local_project_id", "remote_container",
            "direction", "authority", "mapping"])
        let connection = try DestinationSetupJSON.object(binding["connection"])
        try DestinationSetupJSON.members(connection, required: ["provider", "account", "profile"], optional: ["endpoint"])
        let credential = try DestinationSetupJSON.object(object["credential"])
        try DestinationSetupJSON.members(credential, required: ["profile"], optional: ["reference"])
        let mapping = try DestinationSetupJSON.object(binding["mapping"])
        try DestinationSetupJSON.members(mapping, required: ["version", "kinds"])
        for kind in try DestinationSetupJSON.object(mapping["kinds"]).values {
            try DestinationSetupJSON.members(DestinationSetupJSON.object(kind), required: ["remote_kind"],
                                             optional: ["fields", "value_mappings", "required"])
        }

        let decoded = try JSONDecoder().decode(Wire.self, from: Data(document.rawPayload.utf8))
        let expected = CollaborationDestinationSetupRequest(schemaVersion: submittedRequest.schemaVersion,
            bindingID: submittedRequest.bindingID, account: submittedRequest.account, profile: submittedRequest.profile,
            projectID: submittedRequest.projectID, directory: canonicalDirectory, privacyMode: submittedRequest.privacyMode,
            acknowledged: submittedRequest.acknowledged)
        guard submittedRequest.valid, expected.valid, decoded.schemaVersion == 1, decoded.request == expected,
              setupBytesEqual(decoded.binding.id, expected.bindingID),
              setupBytesEqual(decoded.binding.connection.account, expected.account),
              setupBytesEqual(decoded.binding.connection.profile, expected.profile),
              setupBytesEqual(decoded.binding.localProjectID, expected.projectID),
              setupBytesEqual(decoded.binding.remoteContainer, expected.directory),
              decoded.binding.connection.provider == "local_markdown", decoded.binding.connection.endpoint == nil,
              decoded.binding.direction == "push", decoded.binding.authority == "local_primary",
              setupBytesEqual(decoded.credential.profile, expected.profile), decoded.credential.reference == nil,
              decoded.fileMode == "directory", decoded.retention == "local_filesystem",
              !decoded.capabilityEvidence.isEmpty, decoded.capabilityEvidence.utf8.count <= 4096,
              setupBytesEqual(decoded.binding.mapping.version, decoded.capabilityEvidence),
              !decoded.binding.mapping.kinds.isEmpty,
              decoded.disclosures.count > 0, decoded.disclosures.count <= 24,
              decoded.disclosures.allSatisfy({ !$0.isEmpty && $0.utf8.count <= 4096 }),
              decoded.disclosures.reduce(0, { $0 + $1.utf8.count }) <= 16000,
              decoded.denials.count <= 24, decoded.denials.allSatisfy({ !$0.isEmpty && $0.utf8.count <= 4096 }),
              decoded.allowed == decoded.denials.isEmpty,
              !decoded.allowed || (expected.acknowledged && expected.privacyMode != "incognito"),
              Self.validDigest(decoded.digest) else { throw DestinationSetupJSON.ContractError.invalid }
        var unsigned = object
        unsigned["digest"] = ""
        let digest = "sha256:" + SHA256.hash(data: try DestinationSetupJSON.canonical(unsigned))
            .map { String(format: "%02x", $0) }.joined()
        guard setupBytesEqual(decoded.digest, digest) else { throw DestinationSetupJSON.ContractError.invalid }
        wire = decoded
        rawJSON = document.rawPayload
        self.submittedRequest = submittedRequest
    }

    private static func validDigest(_ value: String) -> Bool {
        value.hasPrefix("sha256:") && value.utf8.count == 71 &&
            value.dropFirst(7).allSatisfy { "0123456789abcdef".contains($0) }
    }
}

struct CollaborationDestinationSetupResult: Decodable {
    let schemaVersion: Int
    let bindingID: String
    let reviewDigest: String
    let created: Bool
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", bindingID = "binding_id", reviewDigest = "review_digest", created
    }

    fileprivate init(response: String, plan: CollaborationDestinationSetupPlan) throws {
        let document = try DestinationSetupJSON(response, payloadKey: "local_markdown_setup", action: "apply")
        try DestinationSetupJSON.members(document.payload, required: ["schema_version", "binding_id", "review_digest", "created"])
        self = try JSONDecoder().decode(Self.self, from: Data(document.rawPayload.utf8))
        guard schemaVersion == 1, setupBytesEqual(bindingID, plan.wire.binding.id),
              setupBytesEqual(reviewDigest, plan.id) else { throw DestinationSetupJSON.ContractError.invalid }
    }
}

typealias CollaborationDestinationSetupRunner = @Sendable ([String], String) async -> CommandemExec.Result

@MainActor
final class CollaborationDestinationSetupModel: ObservableObject {
    @Published private(set) var plan: CollaborationDestinationSetupPlan?
    @Published private(set) var working = false
    @Published private(set) var error: String?
    @Published private(set) var result: CollaborationDestinationSetupResult?
    let commandemPath: String
    private let runner: CollaborationDestinationSetupRunner
    private var generation: UInt64 = 0

    init(commandemPath: String, runner: CollaborationDestinationSetupRunner? = nil) {
        self.commandemPath = commandemPath
        self.runner = runner ?? { args, input in
            await CommandemExec.capture(commandemPath: commandemPath, args, stdin: input)
        }
    }

    /// Editing or closing retires approvals and all publications from older calls.
    /// An already-started save may have completed; cancellation is not rollback.
    func invalidate() {
        generation &+= 1
        plan = nil; result = nil; error = nil
    }
    func cancel() { invalidate() }

    func preview(draft: CollaborationDestinationSetupDraft, privacyMode: String) async {
        guard !working else { return }
        invalidate()
        let request = draft.request(privacyMode: privacyMode)
        guard !commandemPath.isEmpty, request.valid else {
            error = "Choose an existing absolute directory and enter exact binding, project, account and Profile references. A connected CLI and known privacy mode are required."
            return
        }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        guard let raw = try? encoder.encode(request) else { return }
        // Resolve only on this explicit action. Submit the original path so the
        // Go boundary still refuses symlink leaves and owns directory feasibility.
        let directory = URL(fileURLWithPath: request.directory).standardizedFileURL.resolvingSymlinksInPath().path
        let token = generation
        working = true
        defer { working = false }
        let response = await runner(["sync", "collaboration", "--preview-local-markdown-setup", "-", "--json"],
                                    String(decoding: raw, as: UTF8.self))
        guard generation == token, !Task.isCancelled else { return }
        guard response.ok else {
            error = "Destination preview failed. No setup was applied. Check the directory and references, or update the CLI."
            return
        }
        do {
            plan = try CollaborationDestinationSetupPlan(response: response.output, submittedRequest: request,
                                                         canonicalDirectory: directory)
        } catch {
            self.error = "The destination review did not match the captured configuration. No setup was applied."
        }
    }

    func apply(draft: CollaborationDestinationSetupDraft, privacyMode: String) async -> Bool {
        guard !working, let reviewed = plan else { return false }
        guard draft.request(privacyMode: privacyMode) == reviewed.submittedRequest else {
            invalidate()
            error = "The draft or privacy mode changed. Preview this destination again before saving."
            return false
        }
        guard reviewed.wire.allowed, reviewed.submittedRequest.acknowledged,
              reviewed.submittedRequest.privacyMode != "incognito", !commandemPath.isEmpty else {
            error = "Persistent setup is blocked. Review the acknowledgement and privacy mode before saving."
            return false
        }
        let token = generation
        working = true; error = nil; result = nil
        defer { working = false }
        let response = await runner(["sync", "collaboration", "--apply-local-markdown-setup", "-",
                                     "--approve-digest", reviewed.id, "--json"], reviewed.rawJSON)
        guard generation == token, !Task.isCancelled else { return false }
        guard response.ok else {
            error = "Destination save was not confirmed. Refresh the destination inventory before reviewing again."
            return false
        }
        do {
            result = try CollaborationDestinationSetupResult(response: response.output, plan: reviewed)
            plan = nil
            return true
        } catch {
            self.error = "The receipt did not confirm this destination save. Refresh the destination inventory before reviewing again."
            return false
        }
    }
}

private func setupBytesEqual(_ lhs: String, _ rhs: String) -> Bool { lhs.utf8.elementsEqual(rhs.utf8) }

/// A shared strict configuration envelope reader captures the original payload range and
/// refuses duplicate members before Foundation could collapse them. Its digest
/// canonicalization matches Go encoding/json (including HTML/line separators).
struct DestinationSetupJSON {
    enum ContractError: Error { case invalid }
    let payload: [String: Any]
    let rawPayload: String

    init(_ response: String, payloadKey: String, action: String) throws {
        let bytes = Array(response.utf8)
        guard bytes.count <= 2 * 1024 * 1024 else { throw ContractError.invalid }
        var scanner = Scanner(bytes: bytes, payloadKey: payloadKey)
        try scanner.value(depth: 0)
        scanner.whitespace()
        guard scanner.index == bytes.count, let range = scanner.payloadRange else { throw ContractError.invalid }
        let root = try Self.object(JSONSerialization.jsonObject(with: Data(bytes)))
        try Self.members(root, required: ["schema_version", "action", payloadKey], optional: ["collaboration_sync"])
        guard root["action"] as? String == action,
              try JSONDecoder().decode(Version.self, from: Data(bytes)).schemaVersion == 1,
              root["collaboration_sync"] == nil || root["collaboration_sync"] is NSNull else { throw ContractError.invalid }
        payload = try Self.object(root[payloadKey])
        rawPayload = String(decoding: bytes[range], as: UTF8.self)
    }
    private struct Version: Decodable {
        let schemaVersion: Int
        enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version" }
    }
    static func object(_ value: Any?) throws -> [String: Any] {
        guard let object = value as? [String: Any] else { throw ContractError.invalid }
        return object
    }
    static func members(_ object: [String: Any], required: Set<String>, optional: Set<String> = []) throws {
        let keys = Set(object.keys)
        guard required.isSubset(of: keys), keys.isSubset(of: required.union(optional)) else { throw ContractError.invalid }
    }

    static func canonical(_ value: Any) throws -> Data {
        func render(_ value: Any) throws -> String {
            if let object = value as? [String: Any] {
                return "{" + (try object.keys.sorted { $0.utf8.lexicographicallyPrecedes($1.utf8) }.map {
                    try quote($0) + ":" + render(object[$0]!)
                }).joined(separator: ",") + "}"
            }
            if let array = value as? [Any] { return "[" + (try array.map(render)).joined(separator: ",") + "]" }
            if let string = value as? String { return quote(string) }
            if let number = value as? NSNumber {
                if CFGetTypeID(number) == CFBooleanGetTypeID() { return number.boolValue ? "true" : "false" }
                guard number.doubleValue == 1 else { throw ContractError.invalid }
                return "1" // Only the three schema versions are numeric in this contract.
            }
            if value is NSNull { return "null" }
            throw ContractError.invalid
        }
        return Data(try render(value).utf8)
    }
    private static func quote(_ text: String) -> String {
        var output = "\""
        for scalar in text.unicodeScalars {
            switch scalar.value {
            case 0x22: output += "\\\""
            case 0x5c: output += "\\\\"
            case 0x08: output += "\\b"
            case 0x0c: output += "\\f"
            case 0x0a: output += "\\n"
            case 0x0d: output += "\\r"
            case 0x09: output += "\\t"
            case 0..<0x20, 0x3c, 0x3e, 0x26, 0x2028, 0x2029: output += String(format: "\\u%04x", scalar.value)
            default: output.unicodeScalars.append(scalar)
            }
        }
        return output + "\""
    }

    private struct Scanner {
        let bytes: [UInt8]
        let payloadKey: String
        var index = 0
        var payloadRange: Range<Int>?

        mutating func whitespace() { while index < bytes.count && [9, 10, 13, 32].contains(bytes[index]) { index += 1 } }
        mutating func value(depth: Int) throws {
            guard depth <= 64 else { throw ContractError.invalid }
            whitespace()
            guard index < bytes.count else { throw ContractError.invalid }
            switch bytes[index] {
            case 123, 91:
                let object = bytes[index] == 123
                let end: UInt8 = object ? 125 : 93
                index += 1; whitespace()
                var keys = Set<Data>()
                if index < bytes.count && bytes[index] == end { index += 1; return }
                while true {
                    var key: String?
                    if object {
                        key = try string()
                        guard keys.insert(Data(key!.utf8)).inserted else { throw ContractError.invalid }
                        whitespace()
                        guard index < bytes.count && bytes[index] == 58 else { throw ContractError.invalid }
                        index += 1; whitespace()
                    }
                    let start = index
                    try value(depth: depth + 1)
                    if depth == 0 && key == payloadKey { payloadRange = start..<index }
                    whitespace()
                    guard index < bytes.count else { throw ContractError.invalid }
                    if bytes[index] == end { index += 1; return }
                    guard bytes[index] == 44 else { throw ContractError.invalid }
                    index += 1; whitespace()
                }
            case 34: _ = try string()
            default:
                let start = index
                while index < bytes.count && ![9, 10, 13, 32, 44, 93, 125].contains(bytes[index]) { index += 1 }
                guard index > start else { throw ContractError.invalid }
            }
        }
        mutating func string() throws -> String {
            guard index < bytes.count && bytes[index] == 34 else { throw ContractError.invalid }
            let start = index
            index += 1
            while index < bytes.count {
                if bytes[index] == 34 {
                    index += 1
                    return try JSONDecoder().decode(String.self, from: Data(bytes[start..<index]))
                }
                if bytes[index] == 92 { index += 1 }
                index += 1
            }
            throw ContractError.invalid
        }
    }
}

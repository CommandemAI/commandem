import CryptoKit
import Foundation

// Inactive recovery values. Validation admits a local representation; it grants
// no transport, storage or dispatch authority. Strings retain their UTF-8 bytes.
struct ChatRecoveryScope: Encodable, Equatable, Sendable {
    let namespace: String
    let project: String
    let tab: String
    let provider: String
    let account: String
    let home: String
    let privacy: String

    func validate() throws {
        for value in [namespace, project, tab, provider, account, home, privacy] {
            guard value.utf8.count <= 256 else { throw ChatRecoveryValueError.oversized }
            guard !value.isEmpty, !value.unicodeScalars.allSatisfy(chatRecoveryIdentityGoSpace) else {
                throw ChatRecoveryValueError.invalid
            }
        }
    }

    static func decode(_ node: SavedDeliveryJSON.Node) throws -> Self {
        try chatRecoveryIdentityRead {
            try chatRecoveryIdentityMembers(node, ["namespace", "project", "tab", "provider", "account", "home", "privacy"])
            let result = Self(namespace: try node.string("namespace"), project: try node.string("project"),
                              tab: try node.string("tab"), provider: try node.string("provider"),
                              account: try node.string("account"), home: try node.string("home"), privacy: try node.string("privacy"))
            try result.validate()
            return result
        }
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        zip([lhs.namespace, lhs.project, lhs.tab, lhs.provider, lhs.account, lhs.home, lhs.privacy],
            [rhs.namespace, rhs.project, rhs.tab, rhs.provider, rhs.account, rhs.home, rhs.privacy])
            .allSatisfy { chatRecoveryIdentityBytesEqual($0.0, $0.1) }
    }

    private enum CodingKeys: String, CodingKey { case namespace, project, tab, provider, account, home, privacy }
    func encode(to encoder: Encoder) throws {
        try validate()
        var values = encoder.container(keyedBy: CodingKeys.self)
        try values.encode(namespace, forKey: .namespace); try values.encode(project, forKey: .project)
        try values.encode(tab, forKey: .tab); try values.encode(provider, forKey: .provider)
        try values.encode(account, forKey: .account); try values.encode(home, forKey: .home)
        try values.encode(privacy, forKey: .privacy)
    }
}

struct ChatRecoveryBinding: Encodable, Equatable, Sendable {
    let scope: ChatRecoveryScope
    let epoch: String

    func validate() throws {
        try scope.validate()
        try chatRecoveryIdentityEpoch(epoch)
    }
    static func decode(_ node: SavedDeliveryJSON.Node) throws -> Self {
        try chatRecoveryIdentityRead {
            try chatRecoveryIdentityMembers(node, ["scope", "epoch"])
            let result = Self(scope: try ChatRecoveryScope.decode(node.field("scope")), epoch: try node.string("epoch"))
            try result.validate()
            return result
        }
    }
    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.scope == rhs.scope && chatRecoveryIdentityBytesEqual(lhs.epoch, rhs.epoch)
    }
    private enum CodingKeys: String, CodingKey { case scope, epoch }
    func encode(to encoder: Encoder) throws {
        try validate()
        var values = encoder.container(keyedBy: CodingKeys.self)
        try values.encode(scope, forKey: .scope); try values.encode(epoch, forKey: .epoch)
    }
}

// Keep this exact tuple, including its original digest. A later same-offset
// local-state commit does not rewrite an acknowledgement or grant another ACK.
struct ChatRecoveryAcknowledgement: Encodable, Equatable, Sendable {
    let epoch: String
    let generation: UInt64
    let batchID: UInt64
    let offset: UInt64
    let checkpointDigest: String

    func validate() throws {
        try chatRecoveryIdentityEpoch(epoch)
        guard generation > 0, batchID > 0, chatRecoveryIdentityDigest(checkpointDigest) else {
            throw ChatRecoveryValueError.invalid
        }
    }
    static func decode(_ node: SavedDeliveryJSON.Node) throws -> Self {
        try chatRecoveryIdentityRead {
            try chatRecoveryIdentityMembers(node, ["epoch", "generation", "batch_id", "offset", "checkpoint_digest"])
            let result = Self(epoch: try node.string("epoch"), generation: try node.field("generation").uint64(),
                              batchID: try node.field("batch_id").uint64(), offset: try node.field("offset").uint64(),
                              checkpointDigest: try node.string("checkpoint_digest"))
            try result.validate()
            return result
        }
    }
    static func == (lhs: Self, rhs: Self) -> Bool {
        chatRecoveryIdentityBytesEqual(lhs.epoch, rhs.epoch) && lhs.generation == rhs.generation &&
            lhs.batchID == rhs.batchID && lhs.offset == rhs.offset &&
            chatRecoveryIdentityBytesEqual(lhs.checkpointDigest, rhs.checkpointDigest)
    }
    private enum CodingKeys: String, CodingKey {
        case epoch, generation, batchID = "batch_id", offset, checkpointDigest = "checkpoint_digest"
    }
    func encode(to encoder: Encoder) throws {
        try validate()
        var values = encoder.container(keyedBy: CodingKeys.self)
        try values.encode(epoch, forKey: .epoch); try values.encode(generation, forKey: .generation)
        try values.encode(batchID, forKey: .batchID); try values.encode(offset, forKey: .offset)
        try values.encode(checkpointDigest, forKey: .checkpointDigest)
    }
}

struct ChatRecoveryPreparedIntent: Encodable, Equatable, Sendable {
    // Classification of the six existing stdin producers, not a decoded command
    // or permission to perform that action. The payload remains opaque.
    enum Kind: String, Encodable, Sendable { case userInput = "user_input", setModel = "set_model", sidecar, decision, interrupt, retryNow = "retry_now" }
    enum Disposition: String, Encodable, Sendable { case new, reconcile }

    struct AdmissionReceipt: Encodable, Equatable, Sendable {
        let epoch: String
        let generation: UInt64
        let requestID: String
        let ordinal: UInt64
        let digest: String
        let duplicate: Bool

        func validate() throws {
            try chatRecoveryIdentityEpoch(epoch)
            try chatRecoveryIdentityRequestID(requestID)
            guard generation > 0, ordinal > 0, chatRecoveryIdentityDigest(digest) else { throw ChatRecoveryValueError.invalid }
        }
        static func decode(_ node: SavedDeliveryJSON.Node) throws -> Self {
            try chatRecoveryIdentityRead {
                try chatRecoveryIdentityMembers(node, ["epoch", "generation", "request_id", "ordinal", "digest", "duplicate"])
                let result = Self(epoch: try node.string("epoch"), generation: try node.field("generation").uint64(),
                                  requestID: try node.string("request_id"), ordinal: try node.field("ordinal").uint64(),
                                  digest: try node.string("digest"), duplicate: try node.bool("duplicate"))
                try result.validate()
                return result
            }
        }
        static func == (lhs: Self, rhs: Self) -> Bool {
            chatRecoveryIdentityBytesEqual(lhs.epoch, rhs.epoch) && lhs.generation == rhs.generation &&
                chatRecoveryIdentityBytesEqual(lhs.requestID, rhs.requestID) && lhs.ordinal == rhs.ordinal &&
                chatRecoveryIdentityBytesEqual(lhs.digest, rhs.digest) && lhs.duplicate == rhs.duplicate
        }
        private enum CodingKeys: String, CodingKey { case epoch, generation, requestID = "request_id", ordinal, digest, duplicate }
        func encode(to encoder: Encoder) throws {
            try validate()
            var values = encoder.container(keyedBy: CodingKeys.self)
            try values.encode(epoch, forKey: .epoch); try values.encode(generation, forKey: .generation)
            try values.encode(requestID, forKey: .requestID); try values.encode(ordinal, forKey: .ordinal)
            try values.encode(digest, forKey: .digest); try values.encode(duplicate, forKey: .duplicate)
        }
    }

    let payload: Data
    let encoding: String
    let digest: String
    let ordinal: UInt64
    let requestID: String
    let kind: Kind
    let disposition: Disposition
    // Historical preparation metadata, never current-generation/wire-fit proof.
    let preparationGeneration: UInt64
    let innerFrameBytes: UInt64
    let admissionReceipt: AdmissionReceipt?

    static let encodingID = "chattransport-submit-json-v1"
    static let maximumPayloadBytes = 32 << 20 // Existing kernel maximum CommandBytes.
    static let maximumInnerFrameBytes: UInt64 = 64 << 20 // Existing kernel maximum FrameBytes.

    func validate() throws {
        try chatRecoveryIdentityRequestID(requestID)
        guard payload.count <= Self.maximumPayloadBytes, innerFrameBytes <= Self.maximumInnerFrameBytes else {
            throw ChatRecoveryValueError.oversized
        }
        guard !payload.isEmpty, ordinal > 0, preparationGeneration > 0, innerFrameBytes > UInt64(payload.count),
              chatRecoveryIdentityBytesEqual(encoding, Self.encodingID), chatRecoveryIdentityDigest(digest),
              chatRecoveryIdentityBytesEqual(digest, Self.payloadDigest(payload)) else { throw ChatRecoveryValueError.invalid }
        if let receipt = admissionReceipt {
            try receipt.validate()
            guard receipt.ordinal == ordinal, chatRecoveryIdentityBytesEqual(receipt.requestID, requestID),
                  chatRecoveryIdentityBytesEqual(receipt.digest, digest), receipt.duplicate == (disposition == .reconcile) else {
                throw ChatRecoveryValueError.identityMismatch
            }
        }
        // No JSON rewrite, codec imitation or claimed Go fixed-point proof.
        // Future authenticated Go prepare/submit remains the wire authority.
    }

    static func payloadDigest(_ payload: Data) -> String {
        SHA256.hash(data: payload).map { String(format: "%02x", $0) }.joined()
    }

    static func decode(_ node: SavedDeliveryJSON.Node) throws -> Self {
        try chatRecoveryIdentityRead {
            try chatRecoveryIdentityMembers(node, ["payload_base64", "encoding", "digest", "ordinal", "request_id", "kind", "disposition", "preparation_generation", "inner_frame_bytes"], optional: ["admission_receipt"])
            let encoded = try node.string("payload_base64")
            guard encoded.utf8.count <= 4 * ((maximumPayloadBytes + 2) / 3) else { throw ChatRecoveryValueError.oversized }
            guard let payload = Data(base64Encoded: encoded), chatRecoveryIdentityBytesEqual(payload.base64EncodedString(), encoded) else {
                throw ChatRecoveryValueError.invalid
            }
            guard let kind = Kind(rawValue: try node.string("kind")), let disposition = Disposition(rawValue: try node.string("disposition")) else {
                throw ChatRecoveryValueError.invalid
            }
            let receipt = try node.optional("admission_receipt").map { try AdmissionReceipt.decode($0) }
            let result = Self(payload: payload, encoding: try node.string("encoding"), digest: try node.string("digest"),
                              ordinal: try node.field("ordinal").uint64(), requestID: try node.string("request_id"),
                              kind: kind, disposition: disposition,
                              preparationGeneration: try node.field("preparation_generation").uint64(),
                              innerFrameBytes: try node.field("inner_frame_bytes").uint64(), admissionReceipt: receipt)
            try result.validate()
            return result
        }
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.payload == rhs.payload && chatRecoveryIdentityBytesEqual(lhs.encoding, rhs.encoding) &&
            chatRecoveryIdentityBytesEqual(lhs.digest, rhs.digest) && lhs.ordinal == rhs.ordinal &&
            chatRecoveryIdentityBytesEqual(lhs.requestID, rhs.requestID) && lhs.kind == rhs.kind &&
            lhs.disposition == rhs.disposition && lhs.preparationGeneration == rhs.preparationGeneration &&
            lhs.innerFrameBytes == rhs.innerFrameBytes && lhs.admissionReceipt == rhs.admissionReceipt
    }
    private enum CodingKeys: String, CodingKey {
        case payloadBase64 = "payload_base64", encoding, digest, ordinal, requestID = "request_id", kind, disposition
        case preparationGeneration = "preparation_generation", innerFrameBytes = "inner_frame_bytes", admissionReceipt = "admission_receipt"
    }
    func encode(to encoder: Encoder) throws {
        try validate()
        var values = encoder.container(keyedBy: CodingKeys.self)
        try values.encode(payload.base64EncodedString(), forKey: .payloadBase64)
        try values.encode(encoding, forKey: .encoding); try values.encode(digest, forKey: .digest)
        try values.encode(ordinal, forKey: .ordinal); try values.encode(requestID, forKey: .requestID)
        try values.encode(kind, forKey: .kind); try values.encode(disposition, forKey: .disposition)
        try values.encode(preparationGeneration, forKey: .preparationGeneration)
        try values.encode(innerFrameBytes, forKey: .innerFrameBytes)
        try values.encodeIfPresent(admissionReceipt, forKey: .admissionReceipt)
    }
}

private func chatRecoveryIdentityRead<T>(_ body: () throws -> T) throws -> T {
    do { return try body() }
    catch let error as ChatRecoveryValueError { throw error }
    catch { throw ChatRecoveryValueError.invalid }
}
private func chatRecoveryIdentityBytesEqual(_ lhs: String, _ rhs: String) -> Bool { lhs.utf8.elementsEqual(rhs.utf8) }
private func chatRecoveryIdentityMembers(_ node: SavedDeliveryJSON.Node, _ required: [String], optional: [String] = []) throws {
    let fields = try node.object()
    guard Set(fields.map { Data($0.0.utf8) }).count == fields.count else { throw ChatRecoveryValueError.invalid }
    try node.members(required, optional: optional)
}
private func chatRecoveryIdentityEpoch(_ epoch: String) throws {
    guard epoch.utf8.count <= 256 else { throw ChatRecoveryValueError.oversized }
    guard !epoch.isEmpty else { throw ChatRecoveryValueError.invalid }
}
private func chatRecoveryIdentityRequestID(_ value: String) throws {
    guard value.utf8.count <= 128 else { throw ChatRecoveryValueError.oversized }
    guard !value.isEmpty, value.utf8.allSatisfy({ (32...126).contains($0) }) else { throw ChatRecoveryValueError.invalid }
}
private func chatRecoveryIdentityDigest(_ value: String) -> Bool {
    value.utf8.count == 64 && value.utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
}
private func chatRecoveryIdentityGoSpace(_ scalar: Unicode.Scalar) -> Bool {
    switch scalar.value {
    case 0x09...0x0D, 0x20, 0x85, 0xA0, 0x1680, 0x2000...0x200A, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000: return true
    default: return false
    }
}

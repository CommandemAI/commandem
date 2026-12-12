#if DEBUG
import Foundation

/// A declared value subset for the inactive codec. A future live capture mapper
/// must classify every CommandemChat field before using it. This type alone
/// cannot certify that an application object has no unsupported state.
struct ChatRecoveryValueSnapshot: Encodable, Equatable, Sendable {
    enum UnsupportedState: String, Sendable {
        case attachments, controller, tierRouting, historyCohort, suggestion
        case mention, feedback, evidence, namedClaim, incompleteCapture
    }

    struct TouchedFile: Encodable, Equatable, Sendable {
        let path: String
        let edited: Bool
        static func decode(_ node: SavedDeliveryJSON.Node) throws -> Self {
            try node.members(["path", "edited"])
            return Self(path: try node.string("path"), edited: try node.bool("edited"))
        }
        static func == (lhs: Self, rhs: Self) -> Bool {
            lhs.path.utf8.elementsEqual(rhs.path.utf8) && lhs.edited == rhs.edited
        }
    }

    struct OutboxEntry: Encodable, Equatable, Sendable {
        enum State: String, Encodable, Sendable { case held, prepared, uncertain, admitted, refused }
        let intent: ChatRecoveryPreparedIntent
        let state: State
        func validate() throws {
            try intent.validate()
            guard (state == .admitted) == (intent.admissionReceipt != nil) else {
                throw ChatRecoveryValueError.invalid
            }
        }
        static func decode(_ node: SavedDeliveryJSON.Node) throws -> Self {
            try node.members(["intent", "state"])
            guard let state = State(rawValue: try node.string("state")) else { throw ChatRecoveryValueError.invalid }
            let result = Self(intent: try ChatRecoveryPreparedIntent.decode(node.field("intent")), state: state)
            try result.validate()
            return result
        }
    }

    static let maximumRetainedBytes = 4 << 20
    static let maximumEncodedBytes = 32 << 20
    static let maximumMessages = 4096
    static let maximumIntents = 128

    let binding: ChatRecoveryBinding
    let revision: UInt64
    let offset: UInt64
    let messages: [ChatRecoveryMessage]
    let liveMessages: [ChatRecoveryMessage]
    let historyMessages: [ChatRecoveryMessage]
    let streaming: String
    let thinking: String
    let filesTouched: [TouchedFile]
    // Preserve the original scalar even when legacy clears left it unequal to
    // the list. The retained transcript need not contain an older touched file.
    let filesTouchedCount: UInt64
    let providerConnected: Bool
    let providerLoading: Bool
    let busy: Bool
    let sessionID: String
    let outbox: [OutboxEntry]
    // Original attested digests, not the digest of this newly encoded value.
    let pendingAcknowledgement: ChatRecoveryAcknowledgement?
    let lastAcknowledgement: ChatRecoveryAcknowledgement?
    // Explicit input refusals, never silently omitted from a successful value.
    // No production mapper is wired in this prerequisite.
    let unsupportedStates: [UnsupportedState]

    func validate() throws {
        if let state = unsupportedStates.first { throw ChatRecoveryValueError.unsupported(state.rawValue) }
        try binding.validate()
        guard revision > 0 else { throw ChatRecoveryValueError.invalid }
        var rows = try ChatRecoveryByteBudget(Self.maximumMessages)
        var bytes = try ChatRecoveryByteBudget(Self.maximumRetainedBytes)
        for text in [binding.scope.namespace, binding.scope.project, binding.scope.tab,
                     binding.scope.provider, binding.scope.account, binding.scope.home,
                     binding.scope.privacy, binding.epoch, streaming, thinking, sessionID] {
            try bytes.include(text)
        }
        for group in [messages, liveMessages, historyMessages] {
            try rows.include(group.count)
            for message in group {
                try message.validate()
                try bytes.include(message.retainedByteCount)
            }
        }
        guard filesTouched.count <= Self.maximumMessages, outbox.count <= Self.maximumIntents else {
            throw ChatRecoveryValueError.oversized
        }
        for file in filesTouched { try bytes.include(file.path) }
        var ordinals = Set<UInt64>(), requestIDs = Set<Data>()
        for item in outbox {
            try item.validate()
            guard ordinals.insert(item.intent.ordinal).inserted,
                  requestIDs.insert(Data(item.intent.requestID.utf8)).inserted else {
                throw ChatRecoveryValueError.invalid
            }
            try bytes.include(item.intent.payload.count)
            try bytes.include(item.intent.requestID)
            if let receipt = item.intent.admissionReceipt {
                guard receipt.epoch.utf8.elementsEqual(binding.epoch.utf8) else {
                    throw ChatRecoveryValueError.identityMismatch
                }
            }
        }
        for acknowledgement in [pendingAcknowledgement, lastAcknowledgement].compactMap({ $0 }) {
            try acknowledgement.validate()
            guard acknowledgement.epoch.utf8.elementsEqual(binding.epoch.utf8),
                  acknowledgement.offset <= offset else { throw ChatRecoveryValueError.identityMismatch }
        }
    }

    private static func admit(_ privacyMode: PrivacyMode, _ effectiveIncognito: Bool) throws {
        guard privacyMode == .standard, !effectiveIncognito else { throw ChatRecoveryValueError.retentionRefused }
    }

    func encoded(privacyMode: PrivacyMode, effectiveIncognito: Bool,
                 maximumBytes: Int = ChatRecoveryValueSnapshot.maximumEncodedBytes) throws -> Data {
        try Self.admit(privacyMode, effectiveIncognito)
        guard maximumBytes > 0, maximumBytes <= Self.maximumEncodedBytes else { throw ChatRecoveryValueError.invalid }
        try validate()
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        let data = try encoder.encode(self)
        guard data.count <= maximumBytes else { throw ChatRecoveryValueError.oversized }
        // Return only bytes admitted by the reader's existing numeric/depth/node domain.
        _ = try SavedDeliveryJSON(data: data, limit: maximumBytes, numberDomain: .unsignedUInt64)
        return data
    }

    static func decode(_ data: Data, expectedBinding: ChatRecoveryBinding,
                       privacyMode: PrivacyMode, effectiveIncognito: Bool,
                       maximumBytes: Int = ChatRecoveryValueSnapshot.maximumEncodedBytes) throws -> Self {
        try admit(privacyMode, effectiveIncognito)
        guard maximumBytes > 0, maximumBytes <= Self.maximumEncodedBytes else { throw ChatRecoveryValueError.invalid }
        guard data.count <= maximumBytes else { throw ChatRecoveryValueError.oversized }
        try expectedBinding.validate()
        let node = try SavedDeliveryJSON(data: data, limit: maximumBytes, numberDomain: .unsignedUInt64).root
        try node.members(CodingKeys.allCases.map(\.rawValue))
        guard try node.field("schema_version").uint64() == 1 else { throw ChatRecoveryValueError.invalid }
        let binding = try ChatRecoveryBinding.decode(node.field("binding"))
        guard binding == expectedBinding else { throw ChatRecoveryValueError.identityMismatch }
        func messages(_ key: String) throws -> [ChatRecoveryMessage] {
            try node.array(key).map(ChatRecoveryMessage.decode)
        }
        func acknowledgement(_ key: String) throws -> ChatRecoveryAcknowledgement? {
            let value = try node.field(key)
            if case .null = value.value { return nil }
            return try ChatRecoveryAcknowledgement.decode(value)
        }
        let result = Self(binding: binding, revision: try node.field("revision").uint64(),
            offset: try node.field("offset").uint64(), messages: try messages("messages"),
            liveMessages: try messages("live_messages"), historyMessages: try messages("history_messages"),
            streaming: try node.string("streaming"), thinking: try node.string("thinking"),
            filesTouched: try node.array("files_touched").map(TouchedFile.decode),
            filesTouchedCount: try node.field("files_touched_count").uint64(),
            providerConnected: try node.bool("provider_connected"), providerLoading: try node.bool("provider_loading"),
            busy: try node.bool("busy"), sessionID: try node.string("session_id"),
            outbox: try node.array("outbox").map(OutboxEntry.decode),
            pendingAcknowledgement: try acknowledgement("pending_acknowledgement"),
            lastAcknowledgement: try acknowledgement("last_acknowledgement"), unsupportedStates: [])
        try result.validate()
        return result
    }

    private enum CodingKeys: String, CodingKey, CaseIterable {
        case schemaVersion = "schema_version", binding, revision, offset, messages
        case liveMessages = "live_messages", historyMessages = "history_messages", streaming, thinking
        case filesTouched = "files_touched", filesTouchedCount = "files_touched_count"
        case providerConnected = "provider_connected", providerLoading = "provider_loading", busy
        case sessionID = "session_id", outbox
        case pendingAcknowledgement = "pending_acknowledgement", lastAcknowledgement = "last_acknowledgement"
    }
    func encode(to encoder: Encoder) throws {
        try validate()
        var values = encoder.container(keyedBy: CodingKeys.self)
        try values.encode(UInt64(1), forKey: .schemaVersion)
        try values.encode(binding, forKey: .binding); try values.encode(revision, forKey: .revision)
        try values.encode(offset, forKey: .offset); try values.encode(messages, forKey: .messages)
        try values.encode(liveMessages, forKey: .liveMessages); try values.encode(historyMessages, forKey: .historyMessages)
        try values.encode(streaming, forKey: .streaming); try values.encode(thinking, forKey: .thinking)
        try values.encode(filesTouched, forKey: .filesTouched); try values.encode(filesTouchedCount, forKey: .filesTouchedCount)
        try values.encode(providerConnected, forKey: .providerConnected); try values.encode(providerLoading, forKey: .providerLoading)
        try values.encode(busy, forKey: .busy); try values.encode(sessionID, forKey: .sessionID)
        try values.encode(outbox, forKey: .outbox)
        try values.encode(pendingAcknowledgement, forKey: .pendingAcknowledgement)
        try values.encode(lastAcknowledgement, forKey: .lastAcknowledgement)
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.binding == rhs.binding && lhs.revision == rhs.revision && lhs.offset == rhs.offset &&
        lhs.messages == rhs.messages && lhs.liveMessages == rhs.liveMessages && lhs.historyMessages == rhs.historyMessages &&
        lhs.streaming.utf8.elementsEqual(rhs.streaming.utf8) && lhs.thinking.utf8.elementsEqual(rhs.thinking.utf8) &&
        lhs.filesTouched == rhs.filesTouched && lhs.filesTouchedCount == rhs.filesTouchedCount &&
        lhs.providerConnected == rhs.providerConnected && lhs.providerLoading == rhs.providerLoading && lhs.busy == rhs.busy &&
        lhs.sessionID.utf8.elementsEqual(rhs.sessionID.utf8) && lhs.outbox == rhs.outbox &&
        lhs.pendingAcknowledgement == rhs.pendingAcknowledgement && lhs.lastAcknowledgement == rhs.lastAcknowledgement &&
        lhs.unsupportedStates == rhs.unsupportedStates
    }
}
#endif

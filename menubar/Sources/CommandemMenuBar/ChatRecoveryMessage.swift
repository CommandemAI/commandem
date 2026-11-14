import Foundation

/// Inactive message values only. No live reducer, publication or dispatch is
/// invoked. A transient image reference has no approved retention policy yet.
struct ChatRecoveryMessage: Encodable, Equatable, Sendable {
    let id: UUID
    let role: String
    let text: String
    let privacyOverrideUse: PrivacyOverride?
    let timestamp: ChatRecoveryDateValue
    let historical: Bool
    let sourceID: String
    let recordRevision: String
    let messageBodyTruncated: Bool
    let historyPartial: Bool
    let historyActivityKind: String
    let stepCount: Int
    let earlierSteps: Int
    let historyReportedError: Bool
    let queued: Bool
    let toolID: String
    let toolName: String
    let toolInput: String
    let filePath: String
    let toolResult: String?
    let toolError: Bool
    let failureKind: String
    let toolImages: [ChatImageReference]
    let isOrphanResult: Bool
    let steering: Bool
    let sidecarAgent: String
    let sidecarID: String
    let sidecarStarted: Bool
    let sidecarAnswer: String?
    let sidecarError: Bool
    let originalPlainText: String?
    let hadImages: Bool
    let automaticReason: String?

    struct PrivacyOverride: Encodable, Equatable, Sendable {
        let id: String
        let route: String
        let classification: String
        let phase: String
        let messageIDs: [String]

        func validate() throws {
            guard id.utf8.count == 64,
                  id.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }),
                  ["public", "internal", "confidential", "restricted"].contains(classification),
                  messageIDs.count <= 128,
                  messageIDs.allSatisfy({ value in
                      (1...128).contains(value.utf8.count) && value.utf8.allSatisfy { byte in
                          (48...57).contains(byte) || (65...90).contains(byte) || (97...122).contains(byte)
                              || [45, 95, 46, 58].contains(byte)
                      }
                  }), Set(messageIDs.map { Data($0.utf8) }).count == messageIDs.count else {
                throw ChatRecoveryValueError.invalid
            }
            switch route {
            case "ordinary_sensitive_review": break
            case "classified_posture" where classification == "confidential" || classification == "restricted": break
            default: throw ChatRecoveryValueError.invalid
            }
            switch phase {
            case "startup" where messageIDs.isEmpty: break
            case "turn" where !messageIDs.isEmpty: break
            case "steer" where messageIDs.count == 1: break
            default: throw ChatRecoveryValueError.invalid
            }
        }

        static func decode(_ node: SavedDeliveryJSON.Node) throws -> Self {
            try chatRecoveryMessageRead {
                try chatRecoveryMessageMembers(node, ["id", "route", "classification", "phase", "message_ids"])
                let value = Self(id: try node.string("id"), route: try node.string("route"),
                                 classification: try node.string("classification"), phase: try node.string("phase"),
                                 messageIDs: try node.array("message_ids").map { try $0.text() })
                try value.validate()
                return value
            }
        }

        var retainedByteCount: Int {
            ChatRecoveryMessage.sumRetainedByteCounts(
                [id, route, classification, phase].map { $0.utf8.count } + messageIDs.map { $0.utf8.count })
        }

        static func == (lhs: Self, rhs: Self) -> Bool {
            zip([lhs.id, lhs.route, lhs.classification, lhs.phase],
                [rhs.id, rhs.route, rhs.classification, rhs.phase]).allSatisfy(chatRecoveryMessagePairEqual)
                && lhs.messageIDs.count == rhs.messageIDs.count
                && zip(lhs.messageIDs, rhs.messageIDs).allSatisfy(chatRecoveryMessagePairEqual)
        }

        private enum CodingKeys: String, CodingKey { case id, route, classification, phase, messageIDs = "message_ids" }
        func encode(to encoder: Encoder) throws {
            try validate()
            var values = encoder.container(keyedBy: CodingKeys.self)
            try values.encode(id, forKey: .id); try values.encode(route, forKey: .route)
            try values.encode(classification, forKey: .classification); try values.encode(phase, forKey: .phase)
            try values.encode(messageIDs, forKey: .messageIDs)
        }
    }

    func validate() throws {
        guard MemoryLayout<Int>.size == 8, stepCount >= 1, earlierSteps >= 0 else {
            throw ChatRecoveryValueError.invalid
        }
        guard toolImages.isEmpty else { throw ChatRecoveryValueError.unsupported("message.tool_images") }
        _ = try ChatRecoveryDateValue(timestamp.date)
        if let automaticReason, ChatAutomaticReason(rawValue: automaticReason) == nil {
            throw ChatRecoveryValueError.invalid
        }
        try privacyOverrideUse?.validate()
    }

    // Raw retained values are budgeted before JSONEncoder allocation by the
    // parent. The fixed allowance covers UUID/date/flags; JSON output has its
    // own independent byte bound and this property never truncates a value.
    var retainedByteCount: Int {
        let strings = [role, text, sourceID, recordRevision, historyActivityKind, toolID,
                       toolName, toolInput, filePath, failureKind, sidecarAgent, sidecarID]
        let optionals = [toolResult, sidecarAnswer, originalPlainText, automaticReason]
        let images = toolImages.flatMap { [$0.id, $0.path, $0.mediaType] }
        return Self.sumRetainedByteCounts([128, 2 * MemoryLayout<Int>.size, privacyOverrideUse?.retainedByteCount ?? 0]
            + strings.map { $0.utf8.count } + optionals.compactMap { $0?.utf8.count }
            + images.map { $0.utf8.count })
    }

    static func sumRetainedByteCounts(_ counts: [Int]) -> Int {
        var total = 0
        for count in counts {
            guard count >= 0 else { return Int.max }
            let next = total.addingReportingOverflow(count)
            guard !next.overflow else { return Int.max }
            total = next.partialValue
        }
        return total
    }

    static func decode(_ node: SavedDeliveryJSON.Node) throws -> Self {
        try chatRecoveryMessageRead {
            let countKeys = ["stepCount", "earlierSteps"]
            try node.members(CodingKeys.allCases.map(\.rawValue).filter { !countKeys.contains($0) },
                             optional: countKeys)
            func count(_ key: String, default fallback: Int, minimum: Int) throws -> Int {
                guard let value = node.optional(key) else { return fallback }
                guard let result = Int(exactly: try value.uint64()), result >= minimum else {
                    throw ChatRecoveryValueError.invalid
                }
                return result
            }
            let rawID = try node.string("id")
            guard let id = UUID(uuidString: rawID), id.uuidString.utf8.elementsEqual(rawID.utf8) else {
                throw ChatRecoveryValueError.invalid
            }
            guard try node.array("tool_images").isEmpty else {
                throw ChatRecoveryValueError.unsupported("message.tool_images")
            }
            let privacyNode = try node.field("privacy_override_use")
            let privacy: PrivacyOverride?
            if case .null = privacyNode.value { privacy = nil }
            else { privacy = try PrivacyOverride.decode(privacyNode) }
            let result = Self(
                id: id,
                role: try node.string("role"),
                text: try node.string("text"),
                privacyOverrideUse: privacy,
                timestamp: try ChatRecoveryDateValue.decode(node.field("timestamp")),
                historical: try node.bool("historical"),
                sourceID: try node.string("source_id"),
                recordRevision: try node.string("record_revision"),
                messageBodyTruncated: try node.bool("message_body_truncated"),
                historyPartial: try node.bool("history_partial"),
                historyActivityKind: try node.string("history_activity_kind"),
                stepCount: try count("stepCount", default: 1, minimum: 1),
                earlierSteps: try count("earlierSteps", default: 0, minimum: 0),
                historyReportedError: try node.bool("history_reported_error"),
                queued: try node.bool("queued"),
                toolID: try node.string("tool_id"),
                toolName: try node.string("tool_name"),
                toolInput: try node.string("tool_input"),
                filePath: try node.string("file_path"),
                toolResult: try chatRecoveryMessageOptionalText(node.field("tool_result")),
                toolError: try node.bool("tool_error"),
                failureKind: try node.string("failure_kind"),
                toolImages: [],
                isOrphanResult: try node.bool("is_orphan_result"),
                steering: try node.bool("steering"),
                sidecarAgent: try node.string("sidecar_agent"),
                sidecarID: try node.string("sidecar_id"),
                sidecarStarted: try node.bool("sidecar_started"),
                sidecarAnswer: try chatRecoveryMessageOptionalText(node.field("sidecar_answer")),
                sidecarError: try node.bool("sidecar_error"),
                originalPlainText: try chatRecoveryMessageOptionalText(node.field("original_plain_text")),
                hadImages: try node.bool("had_images"),
                automaticReason: try chatRecoveryMessageOptionalText(node.field("automatic_reason")))
            try result.validate()
            return result
        }
    }

    private enum CodingKeys: String, CodingKey, CaseIterable {
        case id
        case role
        case text
        case privacyOverrideUse = "privacy_override_use"
        case timestamp
        case historical
        case sourceID = "source_id"
        case recordRevision = "record_revision"
        case messageBodyTruncated = "message_body_truncated"
        case historyPartial = "history_partial"
        case historyActivityKind = "history_activity_kind"
        case stepCount, earlierSteps
        case historyReportedError = "history_reported_error"
        case queued
        case toolID = "tool_id"
        case toolName = "tool_name"
        case toolInput = "tool_input"
        case filePath = "file_path"
        case toolResult = "tool_result"
        case toolError = "tool_error"
        case failureKind = "failure_kind"
        case toolImages = "tool_images"
        case isOrphanResult = "is_orphan_result"
        case steering
        case sidecarAgent = "sidecar_agent"
        case sidecarID = "sidecar_id"
        case sidecarStarted = "sidecar_started"
        case sidecarAnswer = "sidecar_answer"
        case sidecarError = "sidecar_error"
        case originalPlainText = "original_plain_text"
        case hadImages = "had_images"
        case automaticReason = "automatic_reason"
    }

    func encode(to encoder: Encoder) throws {
        try validate()
        var values = encoder.container(keyedBy: CodingKeys.self)
        try values.encode(id.uuidString, forKey: .id)
        try values.encode(role, forKey: .role)
        try values.encode(text, forKey: .text)
        if let privacyOverrideUse { try values.encode(privacyOverrideUse, forKey: .privacyOverrideUse) }
        else { try values.encodeNil(forKey: .privacyOverrideUse) }
        try values.encode(timestamp, forKey: .timestamp)
        try values.encode(historical, forKey: .historical)
        try values.encode(sourceID, forKey: .sourceID)
        try values.encode(recordRevision, forKey: .recordRevision)
        try values.encode(messageBodyTruncated, forKey: .messageBodyTruncated)
        try values.encode(historyPartial, forKey: .historyPartial)
        try values.encode(historyActivityKind, forKey: .historyActivityKind)
        if stepCount != 1 { try values.encode(stepCount, forKey: .stepCount) }
        if earlierSteps != 0 { try values.encode(earlierSteps, forKey: .earlierSteps) }
        try values.encode(historyReportedError, forKey: .historyReportedError)
        try values.encode(queued, forKey: .queued)
        try values.encode(toolID, forKey: .toolID)
        try values.encode(toolName, forKey: .toolName)
        try values.encode(toolInput, forKey: .toolInput)
        try values.encode(filePath, forKey: .filePath)
        if let toolResult { try values.encode(toolResult, forKey: .toolResult) }
        else { try values.encodeNil(forKey: .toolResult) }
        try values.encode(toolError, forKey: .toolError)
        try values.encode(failureKind, forKey: .failureKind)
        _ = values.nestedUnkeyedContainer(forKey: .toolImages) // Supported domain is exactly [].
        try values.encode(isOrphanResult, forKey: .isOrphanResult)
        try values.encode(steering, forKey: .steering)
        try values.encode(sidecarAgent, forKey: .sidecarAgent)
        try values.encode(sidecarID, forKey: .sidecarID)
        try values.encode(sidecarStarted, forKey: .sidecarStarted)
        if let sidecarAnswer { try values.encode(sidecarAnswer, forKey: .sidecarAnswer) }
        else { try values.encodeNil(forKey: .sidecarAnswer) }
        try values.encode(sidecarError, forKey: .sidecarError)
        if let originalPlainText { try values.encode(originalPlainText, forKey: .originalPlainText) }
        else { try values.encodeNil(forKey: .originalPlainText) }
        try values.encode(hadImages, forKey: .hadImages)
        if let automaticReason { try values.encode(automaticReason, forKey: .automaticReason) }
        else { try values.encodeNil(forKey: .automaticReason) }
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        let stringsEqual = zip(
            [lhs.role, lhs.text, lhs.sourceID, lhs.recordRevision, lhs.historyActivityKind, lhs.toolID,
             lhs.toolName, lhs.toolInput, lhs.filePath, lhs.failureKind, lhs.sidecarAgent, lhs.sidecarID],
            [rhs.role, rhs.text, rhs.sourceID, rhs.recordRevision, rhs.historyActivityKind, rhs.toolID,
             rhs.toolName, rhs.toolInput, rhs.filePath, rhs.failureKind, rhs.sidecarAgent, rhs.sidecarID]
        ).allSatisfy(chatRecoveryMessagePairEqual)
        let optionalStringsEqual = zip(
            [lhs.toolResult, lhs.sidecarAnswer, lhs.originalPlainText, lhs.automaticReason],
            [rhs.toolResult, rhs.sidecarAnswer, rhs.originalPlainText, rhs.automaticReason]
        ).allSatisfy { pair in
            switch pair {
            case let (left?, right?): return left.utf8.elementsEqual(right.utf8)
            case (nil, nil): return true
            default: return false
            }
        }
        let flagsEqual =
            [lhs.historical, lhs.messageBodyTruncated, lhs.historyPartial, lhs.historyReportedError, lhs.queued, lhs.toolError, lhs.isOrphanResult, lhs.steering, lhs.sidecarStarted, lhs.sidecarError, lhs.hadImages]
            == [rhs.historical, rhs.messageBodyTruncated, rhs.historyPartial, rhs.historyReportedError, rhs.queued, rhs.toolError, rhs.isOrphanResult, rhs.steering, rhs.sidecarStarted, rhs.sidecarError, rhs.hadImages]
        let imagesEqual = lhs.toolImages.count == rhs.toolImages.count && zip(lhs.toolImages, rhs.toolImages).allSatisfy { pair in
            pair.0.id.utf8.elementsEqual(pair.1.id.utf8) && pair.0.path.utf8.elementsEqual(pair.1.path.utf8)
                && pair.0.mediaType.utf8.elementsEqual(pair.1.mediaType.utf8) && pair.0.sizeBytes == pair.1.sizeBytes
        }
        return lhs.id == rhs.id && lhs.timestamp == rhs.timestamp && lhs.privacyOverrideUse == rhs.privacyOverrideUse
            && lhs.stepCount == rhs.stepCount && lhs.earlierSteps == rhs.earlierSteps
            && stringsEqual && optionalStringsEqual && flagsEqual && imagesEqual
    }
}

extension ChatRecoveryMessage {
    @MainActor
    init(message: CommandemChat.ChatMessage) throws {
        guard message.toolImages.isEmpty else { throw ChatRecoveryValueError.unsupported("message.tool_images") }
        guard message.privacyLabel == nil else { throw ChatRecoveryValueError.unsupported("message.privacy_label") }
        let privacy = message.privacyOverrideUse.map {
            PrivacyOverride(id: $0.id, route: $0.route, classification: $0.classification,
                            phase: $0.phase, messageIDs: $0.messageIDs)
        }
        self.init(
            id: message.id,
            role: message.role,
            text: message.text,
            privacyOverrideUse: privacy,
            timestamp: try ChatRecoveryDateValue(message.timestamp),
            historical: message.historical,
            sourceID: message.sourceID,
            recordRevision: message.recordRevision,
            messageBodyTruncated: message.messageBodyTruncated,
            historyPartial: message.historyPartial,
            historyActivityKind: message.historyActivityKind,
            stepCount: message.stepCount,
            earlierSteps: message.earlierSteps,
            historyReportedError: message.historyReportedError,
            queued: message.queued,
            toolID: message.toolID,
            toolName: message.toolName,
            toolInput: message.toolInput,
            filePath: message.filePath,
            toolResult: message.toolResult,
            toolError: message.toolError,
            failureKind: message.failureKind,
            toolImages: message.toolImages,
            isOrphanResult: message.isOrphanResult,
            steering: message.steering,
            sidecarAgent: message.sidecarAgent,
            sidecarID: message.sidecarID,
            sidecarStarted: message.sidecarStarted,
            sidecarAnswer: message.sidecarAnswer,
            sidecarError: message.sidecarError,
            originalPlainText: message.originalPlainText,
            hadImages: message.hadImages,
            automaticReason: message.automaticReason?.rawValue)
        try validate()
    }

    @MainActor
    func restoredMessage() throws -> CommandemChat.ChatMessage {
        try validate()
        let privacy = privacyOverrideUse.map {
            ChatPrivacyOverrideUse(id: $0.id, route: $0.route, classification: $0.classification,
                                   phase: $0.phase, messageIDs: $0.messageIDs)
        }
        return CommandemChat.ChatMessage(
            id: id,
            role: role,
            text: text,
            privacyOverrideUse: privacy,
            timestamp: timestamp.date,
            historical: historical,
            sourceID: sourceID,
            recordRevision: recordRevision,
            messageBodyTruncated: messageBodyTruncated,
            historyPartial: historyPartial,
            historyActivityKind: historyActivityKind,
            stepCount: stepCount,
            earlierSteps: earlierSteps,
            historyReportedError: historyReportedError,
            queued: queued,
            toolID: toolID,
            toolName: toolName,
            toolInput: toolInput,
            filePath: filePath,
            toolResult: toolResult,
            toolError: toolError,
            failureKind: failureKind,
            toolImages: toolImages,
            isOrphanResult: isOrphanResult,
            steering: steering,
            sidecarAgent: sidecarAgent,
            sidecarID: sidecarID,
            sidecarStarted: sidecarStarted,
            sidecarAnswer: sidecarAnswer,
            sidecarError: sidecarError,
            originalPlainText: originalPlainText,
            hadImages: hadImages,
            automaticReason: automaticReason.flatMap(ChatAutomaticReason.init(rawValue:)))
    }
}

private func chatRecoveryMessagePairEqual(_ pair: (String, String)) -> Bool {
    pair.0.utf8.elementsEqual(pair.1.utf8)
}

private func chatRecoveryMessageMembers(_ node: SavedDeliveryJSON.Node, _ keys: [String]) throws {
    guard try node.object().count == keys.count else { throw ChatRecoveryValueError.invalid }
    try node.members(keys)
}

private func chatRecoveryMessageOptionalText(_ node: SavedDeliveryJSON.Node) throws -> String? {
    if case .null = node.value { return nil }
    return try node.text()
}

private func chatRecoveryMessageRead<T>(_ body: () throws -> T) throws -> T {
    do { return try body() }
    catch let error as ChatRecoveryValueError { throw error }
    catch { throw ChatRecoveryValueError.invalid }
}

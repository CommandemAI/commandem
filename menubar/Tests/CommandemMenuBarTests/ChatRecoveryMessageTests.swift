import Foundation
import XCTest
@testable import CommandemMenuBar

/// Inactive value controls; no CommandemChat instance, provider, store or UI is created.
@MainActor
final class ChatRecoveryMessageTests: XCTestCase {
    private let messageID = UUID(uuidString: "01234567-89AB-CDEF-0123-456789ABCDEF")!
    private let eventDate = Date(timeIntervalSinceReferenceDate: 123456789.125)
    private let keys: Set<String> = [
        "id", "role", "text", "privacy_override_use", "timestamp", "historical", "source_id", "record_revision",
        "message_body_truncated", "history_partial", "history_activity_kind", "history_reported_error", "queued",
        "tool_id", "tool_name", "tool_input", "file_path", "tool_result", "tool_error", "failure_kind", "tool_images",
        "is_orphan_result", "steering", "sidecar_agent", "sidecar_id", "sidecar_started", "sidecar_answer",
        "sidecar_error", "original_plain_text", "had_images", "automatic_reason"
    ]

    private func message(text: String = "Synthetic text <>& \u{2028} é e\u{301}",
                         reason: ChatAutomaticReason? = .operatorNote,
                         original: String? = "Synthetic untrimmed manual draft \n",
                         privacy: ChatPrivacyOverrideUse? = nil) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(
            id: messageID, role: "tool", text: text, privacyOverrideUse: privacy,
            timestamp: eventDate, historical: true, sourceID: "source-distinct", recordRevision: "revision-distinct",
            messageBodyTruncated: true, historyPartial: true, historyActivityKind: "read", historyReportedError: true,
            queued: true, toolID: "tool-distinct", toolName: "synthetic-tool", toolInput: "synthetic input",
            filePath: "/synthetic/value-only-path", toolResult: "synthetic tool result", toolError: true,
            failureKind: "exit", toolImages: [], isOrphanResult: true, steering: true,
            sidecarAgent: "synthetic-sidecar", sidecarID: "sidecar-distinct", sidecarStarted: true,
            sidecarAnswer: "synthetic sidecar answer", sidecarError: true, originalPlainText: original,
            hadImages: true, automaticReason: reason)
    }

    private func privacy(route: String = "classified_posture", classification: String = "restricted",
                         phase: String = "turn", messageIDs: [String] = ["synthetic-owner:1"]) -> ChatPrivacyOverrideUse {
        ChatPrivacyOverrideUse(id: String(repeating: "a", count: 64), route: route,
                               classification: classification, phase: phase, messageIDs: messageIDs)
    }

    private func encoded(_ value: ChatRecoveryMessage) throws -> Data {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        return try encoder.encode(value)
    }

    private func decode(_ bytes: Data) throws -> ChatRecoveryMessage {
        try ChatRecoveryMessage.decode(SavedDeliveryJSON(data: bytes, limit: 1024 * 1024,
                                                         numberDomain: .unsignedUInt64).root)
    }

    private func object(_ value: ChatRecoveryMessage) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: encoded(value)) as? [String: Any])
    }

    private func decodeObject(_ value: [String: Any]) throws -> ChatRecoveryMessage {
        try decode(JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]))
    }

    func testRichAll31FieldsRoundtripPreservesOriginalIdentityAndDate() throws {
        let original = message(privacy: privacy())
        let stored = try ChatRecoveryMessage(message: original)
        let bytes = try encoded(stored)
        let restoredValue = try decode(bytes)
        let restored = try restoredValue.restoredMessage()
        XCTAssertEqual(keys.count, 31)
        //31 legacy fields +2 count fields; authorship is deliberately ephemeral,
        // and a nonnil privacyLabel now explicitly refuses capture (separate disposition controls).
        let fields = Set(Mirror(reflecting: original).children.compactMap(\.label))
        let reviewedFields: Set<String> = [
            "id", "role", "text", "privacyOverrideUse", "timestamp", "historical", "sourceID", "recordRevision",
            "messageBodyTruncated", "historyPartial", "historyActivityKind", "stepCount", "earlierSteps",
            "historyReportedError", "queued", "toolID", "toolName", "toolInput", "filePath", "toolResult",
            "toolError", "failureKind", "toolImages", "isOrphanResult", "steering", "sidecarAgent", "sidecarID",
            "sidecarStarted", "sidecarAnswer", "sidecarError", "originalPlainText", "hadImages", "automaticReason",
            "authorship", "privacyLabel", "notSent", "toolProgress"
        ]
        XCTAssertEqual(fields, reviewedFields,
                       "Every new stored source field requires an explicit projection disposition")
        // notSent (44163330f) is live-only: it marks a turn held for an unavailable model and pairs with
        // in-memory modelLimitRefusedID and sentTurns, so a stored projection could not honor it.
        // toolProgress (9587d2f24) describes a running Agent row and is discarded on recovery.
        let excluded: Set<String> = ["authorship", "privacyLabel", "notSent", "toolProgress"]
        XCTAssertEqual(fields.subtracting(excluded).count, 33,
                       "Only the proven ephemeral/unsupported fields are excluded from this schema")
        XCTAssertEqual(Set(try object(stored).keys), keys)
        XCTAssertEqual(restoredValue, stored)
        XCTAssertEqual(try encoded(restoredValue), bytes)
        XCTAssertEqual(restored, original)
        XCTAssertEqual(restored.id, messageID)
        XCTAssertEqual(restored.timestamp.timeIntervalSinceReferenceDate.bitPattern,
                       eventDate.timeIntervalSinceReferenceDate.bitPattern)
        XCTAssertTrue(restored.text.utf8.elementsEqual(original.text.utf8))
        XCTAssertTrue(try XCTUnwrap(restored.originalPlainText).utf8.elementsEqual(original.originalPlainText!.utf8))
        XCTAssertEqual(restored.privacyOverrideUse, original.privacyOverrideUse)
        XCTAssertTrue(restored.hadImages)
        XCTAssertTrue(restored.toolImages.isEmpty)

        var running = original
        running.toolName = "Agent"
        running.toolResult = nil
        running.toolProgress = "Reading files"
        let recoveredRunning = try ChatRecoveryMessage(message: running).restoredMessage()
        XCTAssertTrue(recoveredRunning.toolProgress.isEmpty, "live progress must not be replayed after recovery")
        XCTAssertEqual(recoveredRunning.toolID, running.toolID)
    }

    func testCountMetadataOptionalDefaultsKeepLegacy31KeyBytes() throws {
        let legacy = try ChatRecoveryMessage(message: message())
        let bytes = try encoded(legacy)
        let restored = try decode(bytes)
        XCTAssertEqual(restored.stepCount, 1)
        XCTAssertEqual(restored.earlierSteps, 0)
        XCTAssertEqual(Set(try object(restored).keys), keys)
        var explicit = try object(legacy)
        explicit["stepCount"] = 1
        explicit["earlierSteps"] = 0
        let normalized = try decodeObject(explicit)
        XCTAssertEqual(normalized, legacy)
        XCTAssertEqual(try encoded(normalized), bytes)
        XCTAssertEqual(try normalized.restoredMessage().stepCount, 1)
        XCTAssertEqual(try normalized.restoredMessage().earlierSteps, 0)
        explicit.removeValue(forKey: "stepCount")
        explicit["earlierSteps"] = 17
        XCTAssertEqual(try decodeObject(explicit).stepCount, 1)
        explicit = try object(legacy)
        explicit["stepCount"] = 120
        XCTAssertEqual(try decodeObject(explicit).earlierSteps, 0)
        explicit.removeValue(forKey: "text")
        XCTAssertThrowsError(try decodeObject(explicit), "New optional keys never replace old required members")
    }

    func testCountMetadataRoundtripChangesValueAndKeepsStableBytes() throws {
        var source = message()
        source.stepCount = 120
        source.earlierSteps = 17
        let captured = try ChatRecoveryMessage(message: source)
        let firstBytes = try encoded(captured)
        XCTAssertEqual(Set(try object(captured).keys), keys.union(["stepCount", "earlierSteps"]))
        var value = captured
        for _ in 0..<4 {
            let decoded = try decode(encoded(value))
            let restored = try decoded.restoredMessage()
            XCTAssertEqual(restored.stepCount, 120)
            XCTAssertEqual(restored.earlierSteps, 17)
            XCTAssertEqual(restored, source)
            XCTAssertEqual(try encoded(decoded), firstBytes)
            value = try ChatRecoveryMessage(message: restored)
            XCTAssertEqual(value, captured)
            XCTAssertEqual(try encoded(value), firstBytes)
        }
        source.stepCount = 121
        let countChanged = try ChatRecoveryMessage(message: source)
        XCTAssertNotEqual(countChanged, captured)
        XCTAssertNotEqual(try encoded(countChanged), firstBytes)
        source.stepCount = 120
        source.earlierSteps = 18
        let omissionChanged = try ChatRecoveryMessage(message: source)
        XCTAssertNotEqual(omissionChanged, captured)
        XCTAssertNotEqual(try encoded(omissionChanged), firstBytes)
        XCTAssertEqual(MemoryLayout<Int>.size, 8, "The fixed retained scalar allowance is two 64-bit Ints")
        XCTAssertEqual(captured.retainedByteCount, try ChatRecoveryMessage(message: message()).retainedByteCount,
                       "Count values consume the same fixed scalar allowance; JSON has its own byte cap")
    }

    func testCountMetadataRejectsWrongTypesRangesAndDuplicates() throws {
        let legacy = try ChatRecoveryMessage(message: message())
        let base = try XCTUnwrap(String(data: encoded(legacy), encoding: .utf8))
        for key in ["stepCount", "earlierSteps"] {
            for raw in ["null", "true", "false", "\"120\"", "1.5", "-1", "9223372036854775808", "18446744073709551615", "[]", "{}"] {
                let bytes = Data((String(base.dropLast()) + ",\"\(key)\":\(raw)}").utf8)
                XCTAssertThrowsError(try decode(bytes), "\(key): \(raw)") { error in
                    if raw == "1.5" || raw == "-1" {
                        guard case .invalidContract? = error as? SavedCommentDeliveryError else {
                            XCTFail("Unsigned JSON grammar must reject \(key): \(raw) before the value codec")
                            return
                        }
                    } else {
                        XCTAssertEqual(error as? ChatRecoveryValueError, .invalid)
                    }
                }
            }
            let duplicate = Data((String(base.dropLast()) + ",\"\(key)\":2,\"\(key)\":3}").utf8)
            XCTAssertThrowsError(try decode(duplicate), key)
        }
        let zeroStep = Data((String(base.dropLast()) + ",\"stepCount\":0}").utf8)
        XCTAssertThrowsError(try decode(zeroStep))
        var maximum = try object(legacy)
        maximum["stepCount"] = Int.max
        maximum["earlierSteps"] = Int.max
        let accepted = try decodeObject(maximum)
        XCTAssertEqual(accepted.stepCount, Int.max)
        XCTAssertEqual(accepted.earlierSteps, Int.max)
        XCTAssertEqual(try decode(encoded(accepted)), accepted)
        maximum["countFuture"] = 1
        XCTAssertThrowsError(try decodeObject(maximum), "Only the two approved optional keys are admitted")
    }

    func testCountMetadataInvalidSourceValuesRefuseCapture() throws {
        for count in [0, -1, Int.min] {
            var source = message()
            source.stepCount = count
            XCTAssertThrowsError(try ChatRecoveryMessage(message: source))
        }
        for count in [-1, Int.min] {
            var source = message()
            source.earlierSteps = count
            XCTAssertThrowsError(try ChatRecoveryMessage(message: source))
        }
    }

    func testEveryDeclaredWireFieldChangesValueOrRefuses() throws {
        let original = try ChatRecoveryMessage(message: message(privacy: privacy()))
        let raw = try object(original)
        for key in keys.sorted() {
            var changed = raw
            switch key {
            case "id": changed[key] = "11234567-89AB-CDEF-0123-456789ABCDEF"
            case "privacy_override_use": changed[key] = ["id": String(repeating: "b", count: 64)]
            case "tool_images": changed[key] = ["unretained"]
            case "automatic_reason": changed[key] = "unknown_future_automatic_reason"
            case "timestamp": changed[key] = "0000000000000000"
            default:
                if let text = raw[key] as? String { changed[key] = text + "__changed" }
                else if let flag = raw[key] as? Bool { changed[key] = !flag }
                else { XCTFail("INSTRUMENT_INVALID unhandled field \(key)"); continue }
            }
            do {
                let changedValue = try decodeObject(changed)
                XCTAssertNotEqual(changedValue, original, key)
            } catch { XCTAssertTrue(error is ChatRecoveryValueError, "\(key): unexpected error \(error)") }
        }
    }

    func testManualNilReasonStaysNilAndKnownAutomaticReasonsStayTyped() throws {
        let markerLookingText = "⟳ commandem automatic v1: reconnect\n\nSynthetic owner text"
        let manual = try ChatRecoveryMessage(message: message(text: markerLookingText, reason: nil, original: nil))
        let restored = try decode(encoded(manual)).restoredMessage()
        XCTAssertNil(restored.automaticReason)
        XCTAssertNil(restored.originalPlainText)
        XCTAssertTrue(restored.text.utf8.elementsEqual(markerLookingText.utf8))
        let reasons: [ChatAutomaticReason] = [.operatorNote, .idleContinue, .quotaResume, .contextRetry,
            .reconnect, .restoredMessage, .providerRetry, .routedMessage, .deferredMessage]
        for reason in reasons {
            let captured = try ChatRecoveryMessage(message: message(reason: reason))
            XCTAssertEqual(try decode(encoded(captured)).restoredMessage().automaticReason, reason)
        }
    }

    func testExplicitNullIsSupportedButMissingOrWrongOptionalTypeRefuses() throws {
        let captured = try ChatRecoveryMessage(message: message(reason: nil, original: nil))
        var empty = try object(captured)
        for key in ["privacy_override_use", "tool_result", "sidecar_answer", "original_plain_text", "automatic_reason"] {
            empty[key] = NSNull()
        }
        let decoded = try decodeObject(empty)
        XCTAssertNil(decoded.privacyOverrideUse)
        XCTAssertNil(decoded.toolResult)
        XCTAssertNil(decoded.sidecarAnswer)
        XCTAssertNil(decoded.originalPlainText)
        XCTAssertNil(decoded.automaticReason)
        let encodedNulls = try object(decoded)
        for key in ["privacy_override_use", "tool_result", "sidecar_answer", "original_plain_text", "automatic_reason"] {
            XCTAssertTrue(encodedNulls[key] is NSNull, key)
            var missing = empty; missing.removeValue(forKey: key)
            XCTAssertThrowsError(try decodeObject(missing), key)
            var wrong = empty; wrong[key] = false
            XCTAssertThrowsError(try decodeObject(wrong), key)
        }
    }

    func testClosedKeysTypesAndUnknownPrivacyNeverDowngradeToNil() throws {
        let captured = try ChatRecoveryMessage(message: message(privacy: privacy()))
        let good = try object(captured)
        var unknown = good; unknown["future_message_field"] = true
        XCTAssertThrowsError(try decodeObject(unknown))
        var wrong = good; wrong["historical"] = 1
        XCTAssertThrowsError(try decodeObject(wrong))
        wrong = good; wrong["text"] = true
        XCTAssertThrowsError(try decodeObject(wrong))
        wrong = good; wrong["id"] = "not-a-uuid"
        XCTAssertThrowsError(try decodeObject(wrong))
        let badPrivacy: [(String, Any)] = [
            ("future_privacy_field", "unknown"), ("route", "future_route"), ("classification", "future_classification"),
            ("phase", "future_phase"), ("id", "invalid-occurrence"), ("message_ids", ["same", "same"]),
            ("message_ids", ["not a permitted message id"]), ("message_ids", true)
        ]
        for (field, value) in badPrivacy {
            var outer = good
            var inner = try XCTUnwrap(good["privacy_override_use"] as? [String: Any])
            inner[field] = value; outer["privacy_override_use"] = inner
            XCTAssertThrowsError(try decodeObject(outer), field)
        }
        let raw = try XCTUnwrap(String(data: encoded(captured), encoding: .utf8))
        let duplicate = raw.replacingOccurrences(of: "\"phase\":\"turn\"",
            with: "\"phase\":\"turn\",\"ph\\u0061se\":\"turn\"")
        XCTAssertNotEqual(duplicate, raw, "INSTRUMENT_INVALID duplicate mutation not delivered")
        XCTAssertThrowsError(try decode(Data(duplicate.utf8)))
        XCTAssertThrowsError(try ChatRecoveryMessage(message: message(privacy: privacy(route: "future_route"))))
    }

    func testActualPrivacyValueShapesRoundtripWithoutReconstructingMetadata() throws {
        let values = [privacy(phase: "startup", messageIDs: []), privacy(phase: "turn", messageIDs: ["owner:1", "owner:2"]),
                      privacy(phase: "steer", messageIDs: ["owner:3"])]
            + ["public", "internal", "confidential", "restricted"].map {
                privacy(route: "ordinary_sensitive_review", classification: $0)
            }
        for value in values {
            let captured = try ChatRecoveryMessage(message: message(privacy: value))
            XCTAssertEqual(try decode(encoded(captured)).restoredMessage().privacyOverrideUse, value)
        }
        XCTAssertThrowsError(try ChatRecoveryMessage(message: message(
            privacy: privacy(route: "classified_posture", classification: "internal"))))
        XCTAssertThrowsError(try ChatRecoveryMessage(message: message(privacy: privacy(phase: "startup"))))
        XCTAssertThrowsError(try ChatRecoveryMessage(message: message(privacy: privacy(phase: "steer", messageIDs: []))))
    }

    func testTransientToolImagesRefuseWholeMessageButHadImagesSurvives() throws {
        var source = message()
        source.toolImages = [ChatImageReference(id: "synthetic-image", path: "/synthetic/not-read",
                                               mediaType: "image/png", sizeBytes: 7)]
        XCTAssertThrowsError(try ChatRecoveryMessage(message: source)) { error in
            XCTAssertEqual(error as? ChatRecoveryValueError, .unsupported("message.tool_images"))
        }
        let supported = try ChatRecoveryMessage(message: message())
        XCTAssertTrue(try decode(encoded(supported)).restoredMessage().hadImages)
        var object = try self.object(supported)
        object["tool_images"] = [["id": "synthetic-image", "path": "/synthetic/not-read",
                                  "media_type": "image/png", "size_bytes": 7]]
        XCTAssertThrowsError(try decodeObject(object)) { error in
            XCTAssertEqual(error as? ChatRecoveryValueError, .unsupported("message.tool_images"))
        }
    }

    func testUTF8ValueEqualityAndPreallocationByteBudgetNeverNormalize() throws {
        XCTAssertEqual("é", "e\u{301}", "Opposite demonstrates Swift canonical String equality")
        let composed = try ChatRecoveryMessage(message: message(text: "é"))
        let decomposed = try ChatRecoveryMessage(message: message(text: "e\u{301}"))
        XCTAssertNotEqual(composed, decomposed)
        XCTAssertEqual(decomposed.retainedByteCount, composed.retainedByteCount + 1)
        XCTAssertEqual(ChatRecoveryMessage.sumRetainedByteCounts([Int.max - 1, 1]), Int.max)
        XCTAssertEqual(ChatRecoveryMessage.sumRetainedByteCounts([Int.max, 1]), Int.max)
        XCTAssertEqual(ChatRecoveryMessage.sumRetainedByteCounts([-1]), Int.max)
        var second = message(); second.originalPlainText = "é"
        var third = second; third.originalPlainText = "e\u{301}"
        XCTAssertNotEqual(try ChatRecoveryMessage(message: second), try ChatRecoveryMessage(message: third))
    }

    func testRepeatedRestoreRecaptureKeepsSuppliedIdentityDateBitsAndBytes() throws {
        let fixtures: [(String, Double, String, ChatAutomaticReason?, String?)] = [
            ("01234567-89AB-CDEF-0123-456789ABCDEF", -123456.75, "é\0synthetic", nil, nil),
            ("11234567-89AB-CDEF-0123-456789ABCDEF", 123456789.125.nextUp,
             "e\u{301}\n<>&\u{2028}", .contextRetry, "  original e\u{301}  "),
            ("21234567-89AB-CDEF-0123-456789ABCDEF", 0,
             "⟳ commandem automatic v1: reconnect\n\nsynthetic owner body", nil, "")
        ]
        for (rawID, interval, text, reason, originalText) in fixtures {
            var supplied = message(text: text, reason: reason, original: originalText, privacy: privacy())
            supplied.id = try XCTUnwrap(UUID(uuidString: rawID))
            supplied.timestamp = Date(timeIntervalSinceReferenceDate: interval)
            let suppliedID = supplied.id
            let suppliedDateBits = supplied.timestamp.timeIntervalSinceReferenceDate.bitPattern
            let suppliedTextBytes = Array(supplied.text.utf8)
            let suppliedOriginalBytes = supplied.originalPlainText.map { Array($0.utf8) }
            var value = try ChatRecoveryMessage(message: supplied)
            let firstBytes = try encoded(value)
            for cycle in 0..<4 {
                let restored = try decode(encoded(value)).restoredMessage()
                XCTAssertEqual(restored.id, suppliedID, "cycle \(cycle)")
                XCTAssertEqual(restored.timestamp.timeIntervalSinceReferenceDate.bitPattern, suppliedDateBits)
                XCTAssertEqual(Array(restored.text.utf8), suppliedTextBytes)
                XCTAssertEqual(restored.originalPlainText.map { Array($0.utf8) }, suppliedOriginalBytes)
                XCTAssertEqual(restored.automaticReason, reason)
                let recaptured = try ChatRecoveryMessage(message: restored)
                XCTAssertEqual(recaptured, value)
                XCTAssertEqual(try encoded(recaptured), firstBytes)
                value = recaptured
            }
        }
    }
}

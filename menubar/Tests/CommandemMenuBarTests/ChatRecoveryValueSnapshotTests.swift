import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatRecoveryValueSnapshotTests: XCTestCase {
    private func binding(home: String = "/synthetic/project") -> ChatRecoveryBinding {
        ChatRecoveryBinding(scope: ChatRecoveryScope(namespace: "owned", project: "fixture", tab: "tab",
            provider: "fixture", account: "account", home: home, privacy: "standard"), epoch: "epoch")
    }

    private func intent(id: String = "request", ordinal: UInt64 = 1,
                        receiptEpoch: String? = nil) -> ChatRecoveryPreparedIntent {
        let payload = Data("{\"type\":\"prompt\",\"text\":\"synthetic\"}".utf8)
        let digest = ChatRecoveryPreparedIntent.payloadDigest(payload)
        let receipt = receiptEpoch.map {
            ChatRecoveryPreparedIntent.AdmissionReceipt(epoch: $0, generation: 7, requestID: id,
                ordinal: ordinal, digest: digest, duplicate: false)
        }
        return ChatRecoveryPreparedIntent(payload: payload, encoding: ChatRecoveryPreparedIntent.encodingID,
            digest: digest, ordinal: ordinal, requestID: id, kind: .userInput, disposition: .new,
            preparationGeneration: 6, innerFrameBytes: 203, admissionReceipt: receipt)
    }

    private func sample(offset: UInt64 = UInt64.max, ack: Bool = true,
                        entries: [ChatRecoveryValueSnapshot.OutboxEntry] = [],
                        unsupported: [ChatRecoveryValueSnapshot.UnsupportedState] = [],
                        stream: String = "buffer") throws -> ChatRecoveryValueSnapshot {
        let message = CommandemChat.ChatMessage(id: UUID(uuidString: "00000000-0000-0000-0000-000000000041")!,
            role: "assistant", text: "retained e\u{301}", timestamp: Date(timeIntervalSinceReferenceDate: 123.125))
        let value = try ChatRecoveryMessage(message: message)
        let acknowledgement = ack ? ChatRecoveryAcknowledgement(epoch: "epoch", generation: 3,
            batchID: 2, offset: offset, checkpointDigest: String(repeating: "a", count: 64)) : nil
        return ChatRecoveryValueSnapshot(binding: binding(), revision: UInt64.max, offset: offset,
            messages: [value], liveMessages: [], historyMessages: [], streaming: stream, thinking: "thought",
            filesTouched: [.init(path: "/synthetic/old-edited-file", edited: true),
                           .init(path: "/synthetic/second", edited: false)],
            filesTouchedCount: 0, providerConnected: false, providerLoading: true, busy: true,
            sessionID: "original-session", outbox: entries,
            pendingAcknowledgement: acknowledgement, lastAcknowledgement: nil, unsupportedStates: unsupported)
    }

    private func richSample() throws -> ChatRecoveryValueSnapshot {
        let original = try sample(entries: [.init(intent: intent(receiptEpoch: "epoch"), state: .admitted)])
        let live = CommandemChat.ChatMessage(id: UUID(uuidString: "00000000-0000-0000-0000-000000000042")!,
            role: "assistant", text: "live sentinel", timestamp: Date(timeIntervalSinceReferenceDate: 124.125))
        let history = CommandemChat.ChatMessage(id: UUID(uuidString: "00000000-0000-0000-0000-000000000043")!,
            role: "user", text: "history sentinel", timestamp: Date(timeIntervalSinceReferenceDate: 122.125),
            historical: true)
        let last = ChatRecoveryAcknowledgement(epoch: "epoch", generation: 2, batchID: 1,
            offset: 0, checkpointDigest: String(repeating: "b", count: 64))
        return ChatRecoveryValueSnapshot(binding: original.binding, revision: original.revision, offset: original.offset,
            messages: original.messages, liveMessages: [try ChatRecoveryMessage(message: live)],
            historyMessages: [try ChatRecoveryMessage(message: history)], streaming: original.streaming,
            thinking: original.thinking, filesTouched: original.filesTouched, filesTouchedCount: original.filesTouchedCount,
            providerConnected: original.providerConnected, providerLoading: original.providerLoading, busy: original.busy,
            sessionID: original.sessionID, outbox: original.outbox,
            pendingAcknowledgement: original.pendingAcknowledgement, lastAcknowledgement: last,
            unsupportedStates: original.unsupportedStates)
    }

    private func encoded(_ value: ChatRecoveryValueSnapshot) throws -> Data {
        try value.encoded(privacyMode: .standard, effectiveIncognito: false)
    }
    private func restored(_ data: Data, expected: ChatRecoveryBinding? = nil) throws -> ChatRecoveryValueSnapshot {
        try ChatRecoveryValueSnapshot.decode(data, expectedBinding: expected ?? binding(),
            privacyMode: .standard, effectiveIncognito: false)
    }
    private func changed(_ original: Data, _ old: String, _ new: String) throws -> Data {
        let source = try XCTUnwrap(String(data: original, encoding: .utf8))
        XCTAssertEqual(source.components(separatedBy: old).count, 2, "mutation must hit exactly one field")
        return Data(source.replacingOccurrences(of: old, with: new).utf8)
    }

    func testRichValueRoundtripKeepsOriginalFileListCountPhaseAndPreparedBytes() throws {
        let item = intent(receiptEpoch: "epoch")
        let value = try richSample()
        let bytes = try encoded(value)
        let result = try restored(bytes)
        XCTAssertEqual(result, value)
        XCTAssertEqual(try encoded(result), bytes)
        XCTAssertEqual(result.messages.map(\.id), [UUID(uuidString: "00000000-0000-0000-0000-000000000041")!])
        XCTAssertEqual(result.liveMessages.map(\.id), [UUID(uuidString: "00000000-0000-0000-0000-000000000042")!])
        XCTAssertEqual(result.historyMessages.map(\.id), [UUID(uuidString: "00000000-0000-0000-0000-000000000043")!])
        XCTAssertEqual(result.liveMessages.first?.text, "live sentinel")
        XCTAssertEqual(result.historyMessages.first?.text, "history sentinel")
        XCTAssertEqual(result.lastAcknowledgement?.offset, 0)
        XCTAssertEqual(result.lastAcknowledgement?.checkpointDigest, String(repeating: "b", count: 64))
        XCTAssertEqual(result.filesTouchedCount, 0)
        XCTAssertEqual(result.filesTouched.map(\.path), ["/synthetic/old-edited-file", "/synthetic/second"])
        XCTAssertTrue(result.filesTouched[0].edited)
        XCTAssertFalse(result.providerConnected)
        XCTAssertTrue(result.providerLoading)
        XCTAssertEqual(result.outbox[0].intent.payload, item.payload)
        XCTAssertEqual(result.outbox[0].intent.preparationGeneration, 6)
        XCTAssertEqual(result.outbox[0].intent.admissionReceipt?.generation, 7)
        XCTAssertTrue(String(decoding: bytes, as: UTF8.self).contains("18446744073709551615"))
    }

    func testEveryDeclaredTopFieldMutationChangesValueOrRefuses() throws {
        let original = try richSample()
        let bytes = try encoded(original)
        let document = try SavedDeliveryJSON(data: bytes, limit: ChatRecoveryValueSnapshot.maximumEncodedBytes,
            numberDomain: .unsignedUInt64)
        // All replacements are literal UTF-8 JSON. No Foundation NSNumber or
        // Double touches the original or adjacent UInt64 extreme.
        let mutations: [(String, String, ChatRecoveryValueError?)] = [
            ("schema_version", "2", .invalid),
            ("binding", "null", .invalid),
            ("revision", "18446744073709551614", nil),
            ("offset", "18446744073709551614", .identityMismatch),
            ("messages", "[]", nil),
            ("live_messages", "[]", nil),
            ("history_messages", "[]", nil),
            ("streaming", "\"alternate stream\"", nil),
            ("thinking", "\"alternate thought\"", nil),
            ("files_touched", "[]", nil),
            ("files_touched_count", "1", nil),
            ("provider_connected", "true", nil),
            ("provider_loading", "false", nil),
            ("busy", "false", nil),
            ("session_id", "\"alternate session\"", nil),
            ("outbox", "[]", nil),
            ("pending_acknowledgement", "null", nil),
            ("last_acknowledgement", "null", nil)
        ]
        let declared = Set(try document.root.object().map { Data($0.0.utf8) })
        XCTAssertEqual(Set(mutations.map { Data($0.0.utf8) }), declared)
        XCTAssertEqual(mutations.count, declared.count, "Each declared field needs exactly one mutation")
        for (key, literal, expectedError) in mutations {
            var changed = bytes
            let range = try document.root.field(key).range
            changed.replaceSubrange(range, with: literal.utf8)
            if let expectedError {
                XCTAssertThrowsError(try restored(changed), key) { error in
                    XCTAssertEqual(error as? ChatRecoveryValueError, expectedError, key)
                }
            } else {
                let result = try restored(changed)
                XCTAssertNotEqual(result, original, key)
                if key == "revision" { XCTAssertEqual(result.revision, UInt64.max - 1) }
            }
        }
    }

    func testZeroCheckpointAndLaterLocalDigestDoNotRewriteOriginalACK() throws {
        let original = try sample(offset: 0, entries: [.init(intent: intent(), state: .uncertain)])
        let bytes = try encoded(original)
        let envelope = try ChatReconnectCheckpoint.make(scope: String(repeating: "b", count: 64), epoch: "epoch",
            offset: 0, snapshot: bytes, maximumSnapshotBytes: ChatRecoveryValueSnapshot.maximumEncodedBytes)
        let result = try restored(bytes)
        XCTAssertEqual(result.offset, 0)
        XCTAssertEqual(result.pendingAcknowledgement, original.pendingAcknowledgement)
        XCTAssertNotEqual(result.pendingAcknowledgement?.checkpointDigest, envelope.digest)
        XCTAssertEqual(result.outbox[0].state, .uncertain)
        XCTAssertNil(result.outbox[0].intent.admissionReceipt)
    }

    func testReceiptEpochMustMatchBindingButHistoricalGenerationIsPreserved() throws {
        XCTAssertNoThrow(try encoded(sample(entries: [.init(intent: intent(receiptEpoch: "epoch"), state: .admitted)])))
        XCTAssertThrowsError(try encoded(sample(entries: [.init(intent: intent(receiptEpoch: "different"), state: .admitted)])))
        XCTAssertThrowsError(try encoded(sample(entries: [.init(intent: intent(), state: .admitted)])))
        XCTAssertThrowsError(try encoded(sample(entries: [.init(intent: intent(receiptEpoch: "epoch"), state: .uncertain)])))
    }

    func testDuplicateIntentIdentityAndEveryDeclaredUnsupportedStateRefuseWholeValue() throws {
        XCTAssertThrowsError(try encoded(sample(entries: [.init(intent: intent(id: "one"), state: .prepared),
                                                         .init(intent: intent(id: "two"), state: .held)])))
        let states: [ChatRecoveryValueSnapshot.UnsupportedState] = [.attachments, .controller, .tierRouting,
            .historyCohort, .suggestion, .mention, .feedback, .evidence, .namedClaim, .incompleteCapture]
        for state in states {
            XCTAssertThrowsError(try encoded(sample(unsupported: [state]))) { error in
                XCTAssertEqual(error as? ChatRecoveryValueError, .unsupported(state.rawValue))
            }
        }
    }

    func testClosedSchemaOpposesUnknownDuplicateTypeMissingAndTrailingMutations() throws {
        let original = try encoded(sample(ack: false))
        let cases = [
            try changed(original, "\"schema_version\":1", "\"schema_version\":2"),
            try changed(original, "\"binding\":{", "\"binding\":{\"unexpected\":0,"),
            try changed(original, "\"revision\":", "\"\\u0072evision\":1,\"revision\":"),
            try changed(original, "\"provider_loading\":true", "\"provider_loading\":0"),
            try changed(original, "\"streaming\":\"buffer\"", "\"streaming\":null"),
            try changed(original, "\"pending_acknowledgement\":null,", ""),
            original + Data(" {}".utf8)
        ]
        for bytes in cases { XCTAssertThrowsError(try restored(bytes)) }
        XCTAssertEqual(try restored(original).revision, UInt64.max)
    }

    func testPrivacyAdmissionPrecedesMalformedUTF8AndByteLimitsRefuseWithoutTruncation() throws {
        XCTAssertThrowsError(try ChatRecoveryValueSnapshot.decode(Data([0xff]), expectedBinding: binding(),
            privacyMode: .standard, effectiveIncognito: true)) { error in
            XCTAssertEqual(error as? ChatRecoveryValueError, .retentionRefused)
        }
        XCTAssertThrowsError(try restored(Data([0xff])))
        for mode in [PrivacyMode.incognito, .strict] {
            XCTAssertThrowsError(try ChatRecoveryValueSnapshot.decode(Data([0xff]), expectedBinding: binding(),
                privacyMode: mode, effectiveIncognito: false)) { error in
                XCTAssertEqual(error as? ChatRecoveryValueError, .retentionRefused)
            }
            XCTAssertThrowsError(try sample().encoded(privacyMode: mode, effectiveIncognito: false)) { error in
                XCTAssertEqual(error as? ChatRecoveryValueError, .retentionRefused)
            }
        }
        let value = try sample()
        let bytes = try encoded(value)
        XCTAssertNoThrow(try value.encoded(privacyMode: .standard, effectiveIncognito: false, maximumBytes: bytes.count))
        XCTAssertThrowsError(try value.encoded(privacyMode: .standard, effectiveIncognito: false, maximumBytes: bytes.count - 1))
        XCTAssertNoThrow(try ChatRecoveryValueSnapshot.decode(bytes, expectedBinding: binding(), privacyMode: .standard,
            effectiveIncognito: false, maximumBytes: bytes.count))
        XCTAssertThrowsError(try ChatRecoveryValueSnapshot.decode(bytes, expectedBinding: binding(), privacyMode: .standard,
            effectiveIncognito: false, maximumBytes: bytes.count - 1))
        XCTAssertThrowsError(try encoded(sample(stream: String(repeating: "x", count: ChatRecoveryValueSnapshot.maximumRetainedBytes))))
    }

    func testIdentityUsesExactDecodedUTF8AndPreservesEscapedSpellingEquivalence() throws {
        let bytes = try encoded(sample())
        let escaped = try changed(bytes, "\"home\":\"/synthetic/project\"", "\"home\":\"\\/synthetic\\/project\"")
        XCTAssertEqual(try restored(escaped), try restored(bytes))
        let composed = binding(home: "/synthetic/\u{e9}")
        let decomposed = binding(home: "/synthetic/e\u{301}")
        XCTAssertEqual(composed.scope.home, decomposed.scope.home)
        XCTAssertNotEqual(composed, decomposed)
        XCTAssertThrowsError(try restored(bytes, expected: composed))
    }

    func testFiniteBitAndReferenceDateValuesRoundtripWithoutDecimalOrClockFallback() throws {
        let patterns: [UInt64] = [0, 0x8000000000000000, 1, 0x3ff0000000000000, 0x3ff0000000000001, 0xbff0000000000001]
        for bits in patterns {
            let value = try ChatRecoveryFiniteDouble(Double(bitPattern: bits))
            let bytes = try JSONEncoder().encode(value)
            let node = try SavedDeliveryJSON(data: Data("{\"v\":".utf8) + bytes + Data("}".utf8),
                limit: 1024, numberDomain: .unsignedUInt64).root.field("v")
            XCTAssertEqual(try ChatRecoveryFiniteDouble.decode(node).bitPattern, bits)
        }
        let intervals: [Double] = [-123.125, 0, 123.125, 123.125.nextUp]
        for seconds in intervals {
            let value = try ChatRecoveryDateValue(Date(timeIntervalSinceReferenceDate: seconds))
            let bytes = try JSONEncoder().encode(value)
            let node = try SavedDeliveryJSON(data: Data("{\"v\":".utf8) + bytes + Data("}".utf8),
                limit: 1024, numberDomain: .unsignedUInt64).root.field("v")
            XCTAssertEqual(try ChatRecoveryDateValue.decode(node).date.timeIntervalSinceReferenceDate.bitPattern, seconds.bitPattern)
        }
        for invalid in [Double.nan, .infinity, -.infinity] { XCTAssertThrowsError(try ChatRecoveryFiniteDouble(invalid)) }
        for text in ["7ff8000000000000", "7ff0000000000000", "3FF0000000000000", "0", "ffffffffffffffff"] {
            let node = try SavedDeliveryJSON("{\"v\":\"\(text)\"}", limit: 1024).root.field("v")
            XCTAssertThrowsError(try ChatRecoveryFiniteDouble.decode(node))
        }
    }
    func testEncoderRefusesValuesThatExceedDecoderNodeBudget() throws {
        let privacyIDs = (0..<128).map { "n\($0)" }
        func value(messageCount: Int) throws -> ChatRecoveryValueSnapshot {
            let original = try sample(ack: false)
            let messages = try (0..<messageCount).map { index in
                let explicitID = "00000000-0000-0000-0000-" + String(format: "%012d", index + 1)
                let message = CommandemChat.ChatMessage(id: UUID(uuidString: explicitID)!, role: "assistant",
                    text: "synthetic node-budget value",
                    privacyOverrideUse: ChatPrivacyOverrideUse(id: String(repeating: "d", count: 64),
                        route: "ordinary_sensitive_review", classification: "internal", phase: "turn", messageIDs: privacyIDs),
                    timestamp: Date(timeIntervalSinceReferenceDate: 123.125))
                return try ChatRecoveryMessage(message: message)
            }
            return ChatRecoveryValueSnapshot(binding: original.binding, revision: original.revision, offset: original.offset,
                messages: messages, liveMessages: original.liveMessages, historyMessages: original.historyMessages,
                streaming: original.streaming, thinking: original.thinking, filesTouched: original.filesTouched,
                filesTouchedCount: original.filesTouchedCount, providerConnected: original.providerConnected,
                providerLoading: original.providerLoading, busy: original.busy, sessionID: original.sessionID,
                outbox: original.outbox, pendingAcknowledgement: original.pendingAcknowledgement,
                lastAcknowledgement: original.lastAcknowledgement, unsupportedStates: original.unsupportedStates)
        }

        let healthy = try value(messageCount: 128)
        let candidate = try value(messageCount: 2048)
        do {
            try healthy.validate()
            try candidate.validate()
        } catch {
            XCTFail("INSTRUMENT_INVALID_NODE_BUDGET: supported fixture rejected before node boundary: \(type(of: error))")
            return
        }
        let healthyBytes = try encoded(healthy)
        do {
            let result = try restored(healthyBytes)
            guard result == healthy, try encoded(result) == healthyBytes else {
                XCTFail("INSTRUMENT_INVALID_NODE_BUDGET: healthy smaller value did not roundtrip exactly")
                return
            }
        } catch {
            XCTFail("INSTRUMENT_INVALID_NODE_BUDGET: healthy smaller value refused: \(type(of: error))")
            return
        }
        let budgetedStrings = [candidate.binding.scope.namespace, candidate.binding.scope.project,
            candidate.binding.scope.tab, candidate.binding.scope.provider, candidate.binding.scope.account,
            candidate.binding.scope.home, candidate.binding.scope.privacy, candidate.binding.epoch,
            candidate.streaming, candidate.thinking, candidate.sessionID]
        let retainedBytes = ChatRecoveryMessage.sumRetainedByteCounts(budgetedStrings.map { $0.utf8.count }
            + candidate.messages.map(\.retainedByteCount) + candidate.liveMessages.map(\.retainedByteCount)
            + candidate.historyMessages.map(\.retainedByteCount) + candidate.filesTouched.map { $0.path.utf8.count })
        // Generic Encodable is used here only to expose the counterfactual
        // bytes. It supplies no privacy authority and performs no persistence.
        let raw = try JSONEncoder().encode(candidate)
        guard candidate.messages.count < ChatRecoveryValueSnapshot.maximumMessages,
              retainedBytes < ChatRecoveryValueSnapshot.maximumRetainedBytes, candidate.outbox.isEmpty,
              raw.count < ChatRecoveryValueSnapshot.maximumEncodedBytes else {
            XCTFail("INSTRUMENT_INVALID_NODE_BUDGET: fixture hit another row/output limit")
            return
        }
        var strictDecodeRefused = false
        do {
            _ = try SavedDeliveryJSON(data: raw, limit: ChatRecoveryValueSnapshot.maximumEncodedBytes,
                numberDomain: .unsignedUInt64)
        } catch SavedCommentDeliveryError.invalidContract {
            strictDecodeRefused = true
        } catch {
            XCTFail("INSTRUMENT_INVALID_NODE_BUDGET: unexpected strict decoder error: \(type(of: error))")
            return
        }
        guard strictDecodeRefused else {
            XCTFail("INSTRUMENT_INVALID_NODE_BUDGET: proposed node overflow was not delivered")
            return
        }
        var encodedRefused = false
        var returnedBytes: Data?
        do { returnedBytes = try encoded(candidate) }
        catch SavedCommentDeliveryError.invalidContract { encodedRefused = true }
        catch {
            XCTFail("INSTRUMENT_INVALID_NODE_BUDGET: unexpected retention encoder error: \(type(of: error))")
            return
        }
        var returnedDecodeRefused = false
        if let returnedBytes {
            do { _ = try restored(returnedBytes) }
            catch SavedCommentDeliveryError.invalidContract { returnedDecodeRefused = true }
            catch {
                XCTFail("INSTRUMENT_INVALID_NODE_BUDGET: returned bytes hit an unrelated decode error: \(type(of: error))")
                return
            }
            guard returnedDecodeRefused else {
                XCTFail("INSTRUMENT_INVALID_NODE_BUDGET: actual encoder output did not deliver decoder refusal")
                return
            }
        }
        print("CHAT_RECOVERY_NODE_BUDGET_FACTS healthy_rows=128 healthy_exact_roundtrip=true candidate_rows=2048 privacy_ids_per_message=128 validate_passed=true retained_bytes=\(retainedBytes) raw_encoded_bytes=\(raw.count) strict_decode_refused=\(strictDecodeRefused) retention_encoded_refused=\(encodedRefused) retention_encoded_bytes=\(returnedBytes?.count ?? 0) returned_decode_refused=\(returnedDecodeRefused)")
        XCTAssertTrue(encodedRefused, "ENCODER_NODE_BUDGET_MUST_REFUSE: retention-facing encoded() admitted bytes its strict decoder refuses")
    }

}

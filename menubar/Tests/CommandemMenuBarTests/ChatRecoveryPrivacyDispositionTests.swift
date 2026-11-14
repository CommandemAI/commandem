import Foundation
import XCTest
@testable import CommandemMenuBar

/// Inactive value controls only. No live reducer, permission, store, provider or UI.
@MainActor
final class ChatRecoveryPrivacyDispositionTests: XCTestCase {
    private let legacyKeys: Set<String> = [
        "id", "role", "text", "privacy_override_use", "timestamp", "historical", "source_id", "record_revision",
        "message_body_truncated", "history_partial", "history_activity_kind", "history_reported_error", "queued",
        "tool_id", "tool_name", "tool_input", "file_path", "tool_result", "tool_error", "failure_kind", "tool_images",
        "is_orphan_result", "steering", "sidecar_agent", "sidecar_id", "sidecar_started", "sidecar_answer",
        "sidecar_error", "original_plain_text", "had_images", "automatic_reason"
    ]
    private func message() -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "user", text: "Synthetic e\u{301} text\0 <>&\u{2028}")
        m.id = UUID(uuidString: "01234567-89AB-CDEF-0123-456789ABCDEF")!
        m.timestamp = Date(timeIntervalSinceReferenceDate: 123456789.125.nextUp)
        m.originalPlainText = "  synthetic untrimmed draft\n"; m.historical = true
        return m
    }
    private func encode(_ value: ChatRecoveryMessage) throws -> Data {
        let encoder = JSONEncoder(); encoder.outputFormatting = [.sortedKeys]
        return try encoder.encode(value)
    }
    private func decode(_ bytes: Data) throws -> ChatRecoveryMessage {
        try ChatRecoveryMessage.decode(SavedDeliveryJSON(data: bytes, limit: 1024 * 1024,
                                                         numberDomain: .unsignedUInt64).root)
    }
    private func object(_ value: ChatRecoveryMessage) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: encode(value)) as? [String: Any])
    }

    func testNonNilPrivacyLabelRefusesCaptureWithTheExactUnsupportedField() throws {
        for author in ChatPrivacyAuthorship.allCases {
            var source = message()
            source.privacyLabel = .init(kinds: ["email_address"], insertedContent: true,
                ruleID: .coveredValue, ruleSource: .projectSetting, authorship: author)
            // Constructor refusal precedes any encoder or retained-value creation.
            // A malformed/future retention policy cannot silently drop visible metadata.
            XCTAssertThrowsError(try ChatRecoveryMessage(message: source)) { error in
                XCTAssertEqual(error as? ChatRecoveryValueError, .unsupported("message.privacy_label"))
            }
        }
    }
    func testEveryOriginalAuthorshipRestoresUnknownWithoutChangingUnlabelledBytesOrIdentity() throws {
        let plain = message()
        let oldBytes = try encode(ChatRecoveryMessage(message: plain))
        for author in ChatPrivacyAuthorship.allCases {
            var source = plain; source.authorship = author
            let captured = try ChatRecoveryMessage(message: source)
            XCTAssertEqual(try encode(captured), oldBytes, "The declaration remains deliberately ephemeral")
            let restored = try decode(encode(captured)).restoredMessage()
            XCTAssertEqual(restored.authorship, .unknown, "Restored text is never freshly typed owner provenance")
            XCTAssertNil(restored.privacyLabel)
            XCTAssertEqual(restored, plain)
            XCTAssertEqual(restored.id, source.id)
            XCTAssertEqual(restored.timestamp.timeIntervalSinceReferenceDate.bitPattern,
                           source.timestamp.timeIntervalSinceReferenceDate.bitPattern)
            XCTAssertEqual(Array(restored.text.utf8), Array(source.text.utf8))
            XCTAssertEqual(restored.originalPlainText.map { Array($0.utf8) }, source.originalPlainText.map { Array($0.utf8) })
        }
    }
    func testNilPrivacyLabelPreservesLegacy31KeysBytesAndExistingCountMetadata() throws {
        let plain = message()
        let value = try ChatRecoveryMessage(message: plain), bytes = try encode(value)
        XCTAssertEqual(Set(try object(value).keys), legacyKeys)
        XCTAssertEqual(legacyKeys.count, 31)
        XCTAssertEqual(try encode(decode(bytes)), bytes)
        XCTAssertEqual(try decode(bytes).restoredMessage(), plain)
        XCTAssertNil(try object(value)["privacy_label"])
        XCTAssertNil(try object(value)["authorship"])
        var counted = plain; counted.stepCount = 120; counted.earlierSteps = 17
        let countedValue = try ChatRecoveryMessage(message: counted), countedBytes = try encode(countedValue)
        XCTAssertEqual(Set(try object(countedValue).keys), legacyKeys.union(["stepCount", "earlierSteps"]))
        XCTAssertEqual(try decode(countedBytes).restoredMessage(), counted)
        XCTAssertEqual(try encode(decode(countedBytes)), countedBytes)
        XCTAssertEqual(countedValue.retainedByteCount, value.retainedByteCount,
                       "The existing fixed count allowance is unchanged; no label retention was added")
    }
    func testLabelAndAuthorshipAreStillUnadmittedWireMembers() throws {
        let original = try ChatRecoveryMessage(message: message())
        let raw = try object(original)
        XCTAssertEqual(try decode(encode(original)), original, "Healthy old payload before malformed opposites")
        let unsupportedFields: [(String, Any)] = [
            ("privacy_label", ["kinds": ["email_address"], "inserted_content": true,
                "rule_id": "covered_value", "rule_source": "project_setting", "authorship": "owner_composed"]),
            ("privacy_label", NSNull()), ("authorship", "owner_composed")
        ]
        for (key, field) in unsupportedFields {
            var unsupported = raw; unsupported[key] = field
            let bytes = try JSONSerialization.data(withJSONObject: unsupported, options: [.sortedKeys])
            XCTAssertThrowsError(try decode(bytes), "The private wire schema was not extended: \(key)") {
                XCTAssertEqual($0 as? ChatRecoveryValueError, .invalid)
            }
        }
    }
}

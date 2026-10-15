import Foundation
import XCTest
@testable import CommandemMenuBar

/// Wire-only controls intentionally use no additive Swift member name. They
/// compile against the legacy Entry and fail semantically when synthesized
/// Codable discards the newly specified fields. The opposite legacy controls
/// must pass on the same source, so compilation is not the discriminator.
///
/// All fixture I/O stays below the explicit private control root. These tests
/// never call ledger record/append/remove, ThemeStore, a provider, process
/// inspection/signaling, defaults, or any native UI.
final class ChatLaneLedgerCodecTests: XCTestCase {
    private typealias Entry = ChatProcessLedger.Entry
    private let metadataKeys = ["address", "session_id", "state", "last_turn_end", "preview"]
    private let privateFixtureRoot = FileManager.default.temporaryDirectory
        .appendingPathComponent("commandem-chat-lane-codec-fixtures", isDirectory: true)

    private var legacy: [String: Any] {
        ["pid": 4242,
         "lstart": "Thu Oct 15 09:20:00 2026",
         "project": "fixture-project",
         "agent": "codex",
         "ownerPid": 8080,
         "ownerLstart": "Thu Oct 15 09:00:00 2026",
         "preferenceKey": "fixture-project\u{1}chat-tab:fixture"]
    }

    /// JSONDecoder -> the actual production Entry -> JSONEncoder -> named wire
    /// fields. Source fixture preservation is asserted as a separate boundary;
    /// this is not a hand-written mirror of the production Entry codec.
    private func roundTrip(_ row: [String: Any],
                           file: StaticString = #filePath,
                           line: UInt = #line) throws -> [String: Any] {
        let root = privateFixtureRoot.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let inputURL = root.appendingPathComponent("source.json")
        let outputURL = root.appendingPathComponent("roundtrip.json")
        let source = try JSONSerialization.data(withJSONObject: [row], options: [.sortedKeys])
        try source.write(to: inputURL, options: .atomic)
        let entries = try JSONDecoder().decode([Entry].self, from: Data(contentsOf: inputURL))
        XCTAssertEqual(entries.count, 1, file: file, line: line)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        try encoder.encode(entries).write(to: outputURL, options: .atomic)
        let output = try XCTUnwrap(
            JSONSerialization.jsonObject(with: Data(contentsOf: outputURL)) as? [[String: Any]],
            file: file, line: line)
        XCTAssertEqual(output.count, 1, file: file, line: line)
        XCTAssertEqual(try Data(contentsOf: inputURL), source,
                       "a wire-only round trip must leave the input fixture untouched",
                       file: file, line: line)
        return try XCTUnwrap(output.first, file: file, line: line)
    }

    private func assertLegacyIdentity(_ row: [String: Any],
                                      file: StaticString = #filePath,
                                      line: UInt = #line) {
        XCTAssertEqual((row["pid"] as? NSNumber)?.int32Value, 4242, file: file, line: line)
        XCTAssertEqual(row["lstart"] as? String, legacy["lstart"] as? String, file: file, line: line)
        XCTAssertEqual(row["project"] as? String, "fixture-project", file: file, line: line)
        XCTAssertEqual(row["agent"] as? String, "codex", file: file, line: line)
        XCTAssertEqual((row["ownerPid"] as? NSNumber)?.int32Value, 8080, file: file, line: line)
        XCTAssertEqual(row["ownerLstart"] as? String, legacy["ownerLstart"] as? String,
                       file: file, line: line)
        XCTAssertEqual(row["preferenceKey"] as? String, legacy["preferenceKey"] as? String,
                       file: file, line: line)
    }

    private func assertMetadataUnknown(_ row: [String: Any],
                                       file: StaticString = #filePath,
                                       line: UInt = #line) {
        for key in metadataKeys {
            XCTAssertTrue(row[key] == nil || row[key] is NSNull,
                          "legacy/explicit-null \(key) remains unknown",
                          file: file, line: line)
        }
    }

    private func assertAdditiveRoundTrip(state: String,
                                         file: StaticString = #filePath,
                                         line: UInt = #line) throws {
        var input = legacy
        input["address"] = "codex@00000000-0000-4000-8000-000000000001"
        input["session_id"] = "fixture-provider-session"
        input["state"] = state
        input["last_turn_end"] = "2026-10-15T13:20:00Z"
        input["preview"] = "Turn completed"
        let output = try roundTrip(input, file: file, line: line)
        assertLegacyIdentity(output, file: file, line: line)
        for key in ["address", "session_id", "state", "preview"] {
            XCTAssertEqual(output[key] as? String, input[key] as? String,
                           "Entry must retain the named additive wire field \(key)",
                           file: file, line: line)
        }
        let encodedDate = output["last_turn_end"] as? String
        XCTAssertNotNil(encodedDate, "last_turn_end must encode as an RFC3339 string",
                        file: file, line: line)
        if let encodedDate {
            let formatter = ISO8601DateFormatter()
            let actual = formatter.date(from: encodedDate)
            XCTAssertNotNil(actual, "last_turn_end must be a parseable RFC3339 instant",
                            file: file, line: line)
            XCTAssertEqual(actual, formatter.date(from: "2026-10-15T13:20:00Z"),
                           "last_turn_end must preserve the observed instant",
                           file: file, line: line)
        }
        XCTAssertNil(output["sessionID"], "Swift member names must not leak onto the wire",
                     file: file, line: line)
        XCTAssertNil(output["lastTurnEnd"], "Swift member names must not leak onto the wire",
                     file: file, line: line)
    }

    func testLegacyIdentityRoundTripOppositeControl() throws {
        let output = try roundTrip(legacy)
        assertLegacyIdentity(output)
        assertMetadataUnknown(output)
    }

    func testOldestShapeDecodesWithoutOptionalOwnerTabOrMetadata() throws {
        var input = legacy
        input.removeValue(forKey: "ownerPid")
        input.removeValue(forKey: "ownerLstart")
        input.removeValue(forKey: "preferenceKey")
        let output = try roundTrip(input)
        for key in ["pid", "lstart", "project", "agent"] {
            XCTAssertEqual(String(describing: try XCTUnwrap(output[key])),
                           String(describing: try XCTUnwrap(input[key])))
        }
        for key in ["ownerPid", "ownerLstart", "preferenceKey"] {
            XCTAssertTrue(output[key] == nil || output[key] is NSNull)
        }
        assertMetadataUnknown(output)
    }

    func testExplicitNullMetadataRemainsUnknown() throws {
        var input = legacy
        for key in metadataKeys { input[key] = NSNull() }
        let output = try roundTrip(input)
        assertLegacyIdentity(output)
        assertMetadataUnknown(output)
    }

    func testFutureUnknownKeysDoNotPreventLegacyDecode() throws {
        var input = legacy
        input["future_schema_flag"] = ["nested": ["opaque", "fixture"]]
        input["future_number"] = 17
        let output = try roundTrip(input)
        assertLegacyIdentity(output)
        assertMetadataUnknown(output)
        // Tolerance is the contract here. Codable is not required to preserve
        // fields owned by an unknown future writer.
    }

    func testBusyAdditiveMetadataRoundTrip() throws {
        try assertAdditiveRoundTrip(state: "busy")
    }

    func testIdleAdditiveMetadataRoundTrip() throws {
        try assertAdditiveRoundTrip(state: "idle")
    }

    func testAwaitingApprovalAdditiveMetadataRoundTrip() throws {
        try assertAdditiveRoundTrip(state: "awaiting-approval")
    }
}

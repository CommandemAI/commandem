import AppKit
import CollaborationSyncContract
import XCTest
@testable import CommandemMenuBar

final class CollaborationSavedDestinationsTests: XCTestCase {
    func testCompleteRecordDecodesMetadataWithoutSensitiveExtras() throws {
        var record = complete()
        record["credential_ref"] = "sensitive-marker"
        record["body"] = "sensitive-marker"
        let decoded = try records([record])
        XCTAssertEqual(decoded[0].capabilityRevision, "capability:2")
        XCTAssertEqual(decoded[0].credentialConfigured, true)
        XCTAssertEqual(decoded[0].createdAt, "2026-10-04T12:00:00Z")
        XCTAssertEqual(decoded[0].updatedAt, "2026-10-04T12:05:00Z")
        XCTAssertFalse(String(reflecting: decoded).contains("sensitive-marker"))
        let inventory = CollaborationSavedDestinations(bindings: decoded)
        XCTAssertTrue(inventory.text.string.hasPrefix("› b-1\n"))
        XCTAssertEqual(links(inventory).count, 1)
        let inspected = try inspectFirst(inventory)
        for expected in ["Current project: project-1", "Current provider: local_markdown",
                         "Current account: account-1", "Current Profile: profile-1",
                         "Current container: container-1", "Current direction: bidirectional",
                         "Current authority: local_primary", "Recorded capability revision: capability:2",
                         "Configured reference (credential availability and access are unverified)",
                         "Audience: Unknown", "Retention: Unknown"] {
            XCTAssertTrue(inspected.text.contains(expected), expected)
        }
        XCTAssertFalse(inspected.bounded)
    }

    func testLegacyIncompatibleAndPartlyReadableRecordsRemainVisible() throws {
        let decoded = try records([[:], ["binding": false, "credential_configured": "false"],
            ["binding": ["id": "partial", "connection": false],
             "created_at": "created:readable", "updated_at": 7, "capability_revision": false]])
        XCTAssertEqual(decoded.count, 3)
        XCTAssertEqual(decoded[2].binding?.id, "partial")
        XCTAssertEqual(decoded[2].createdAt, "created:readable")
        XCTAssertNil(decoded[2].updatedAt)
        let inventory = CollaborationSavedDestinations(bindings: decoded)
        XCTAssertEqual(inventory.recordedCount, 3)
        XCTAssertEqual(inventory.displayedCount, 3)
        XCTAssertTrue(inventory.text.string.contains("Unknown recorded ID"))
        for link in links(inventory) {
            let detail = try XCTUnwrap(inventory.inspect(link))
            XCTAssertTrue(detail.text.contains("Current account: \(CollaborationSavedDestinations.unknown)"))
        }
    }

    func testConfiguredReferenceDistinguishesFalseFromUnknown() throws {
        let cases: [(Any?, String)] = [
            (false, "No credential reference configured"), (true, "Configured reference"),
            (nil, CollaborationSavedDestinations.unknown), ("false", CollaborationSavedDestinations.unknown),
        ]
        for (value, expected) in cases {
            var record = complete()
            record["credential_configured"] = value
            let inventory = CollaborationSavedDestinations(bindings: try records([record]))
            XCTAssertTrue(try inspectFirst(inventory).text.contains("Credential reference: \(expected)"))
        }
    }

    func testEmptyAndDuplicateIDsNeverSelectConvenientAccountOrContainer() throws {
        for source in [
            [complete(id: "")], [complete(id: " \n")],
            [complete(), complete()],
            [complete(), ["binding": ["id": "b-1", "connection": false]]],
        ] {
            let inventory = CollaborationSavedDestinations(bindings: try records(source))
            let detail = try inspectFirst(inventory)
            XCTAssertTrue(detail.text.contains("Destination identity is unknown"))
            XCTAssertTrue(detail.text.contains("Current account: \(CollaborationSavedDestinations.unknown)"))
            XCTAssertTrue(detail.text.contains("Current container: \(CollaborationSavedDestinations.unknown)"))
            XCTAssertFalse(inventory.text.string.contains("Provider: local_markdown"))
        }
    }

    func testDuplicateBeyondDisplayLimitStillMakesVisibleIDUnknown() throws {
        var source = (0..<80).map { complete(id: "b-\($0)") }
        source.append(["binding": ["id": "b-0", "connection": false]])
        let inventory = CollaborationSavedDestinations(bindings: try records(source))
        XCTAssertEqual(inventory.displayedCount, 80)
        XCTAssertEqual(inventory.recordedCount, 81)
        XCTAssertTrue(inventory.bounded)
        XCTAssertTrue(try inspectFirst(inventory).text.contains("Ambiguous recorded ID"))
        XCTAssertFalse(try inspectFirst(inventory).text.contains("Current account: account-1"))
    }

    func testCapturedInspectionSurvivesRefreshAndStaleLinksAreRejected() throws {
        let first = CollaborationSavedDestinations(bindings: try records([complete()]))
        let link = try XCTUnwrap(links(first).first)
        let captured = try XCTUnwrap(first.inspect(link))
        var changed = complete()
        var binding = try XCTUnwrap(changed["binding"] as? [String: Any])
        binding["connection"] = ["provider": "local_markdown", "account": "account-new", "profile": "profile-new"]
        changed["binding"] = binding
        let refreshed = CollaborationSavedDestinations(bindings: try records([changed]))
        XCTAssertNil(refreshed.inspect(link))
        XCTAssertTrue(try inspectFirst(refreshed).text.contains("account-new"))
        XCTAssertTrue(captured.text.contains("Current account: account-1"))
        XCTAssertFalse(captured.text.contains("account-new"))
    }

    func testOnlyExactGeneratedLocalLinksResolve() throws {
        let inventory = CollaborationSavedDestinations(bindings: try records([complete(id: "id/with?query#fragment")]))
        let link = try XCTUnwrap(links(inventory).first)
        XCTAssertFalse(link.absoluteString.contains("id/with"))
        for raw in ["https://example.invalid/", "file:///fixture", "commandem-destination://inspect/0",
                    link.absoluteString + "?account=other", link.absoluteString + "#other",
                    link.absoluteString + "/", link.absoluteString.replacingOccurrences(of: "inspect", with: "other")] {
            XCTAssertNil(inventory.inspect(try XCTUnwrap(URL(string: raw))), raw)
        }
    }

    func testControlsAndUnicodeCannotForgeDisplayedFields() throws {
        for separator in ["\n", "\r", "\u{2028}", "\u{2029}", "\u{202e}", "\u{2066}"] {
            var record = complete()
            var binding = try XCTUnwrap(record["binding"] as? [String: Any])
            binding["remote_container"] = "container\(separator)Current account: forged"
            record["binding"] = binding
            let decoded = try records([record])
            XCTAssertEqual(decoded[0].binding?.remoteContainer, "container\(separator)Current account: forged")
            let detail = try inspectFirst(CollaborationSavedDestinations(bindings: decoded))
            XCTAssertFalse(detail.text.contains("\(separator)Current account: forged"))
            XCTAssertTrue(detail.text.contains("\nCurrent account: account-1"))
        }
    }

    func testPerFieldScalarSafeLimitAndDisclosure() throws {
        var record = complete()
        var binding = try XCTUnwrap(record["binding"] as? [String: Any])
        binding["remote_container"] = "a" + String(repeating: "\u{301}", count: 40000)
        record["binding"] = binding
        let detail = try inspectFirst(CollaborationSavedDestinations(bindings: try records([record])))
        let row = try XCTUnwrap(detail.text.split(separator: "\n").first { $0.hasPrefix("Current container: ") })
        XCTAssertLessThanOrEqual(row.dropFirst("Current container: ".count).utf8.count,
                                 CollaborationSavedDestinations.fieldByteLimit)
        XCTAssertTrue(detail.bounded)
        XCTAssertFalse(detail.text.contains("�"))
    }

    func testDocumentBudgetDiscriminatesFromPerFieldAndEntryLimits() throws {
        let long = String(repeating: "x", count: 1900)
        let source = (0..<20).map { index -> [String: Any] in
            ["binding": ["id": "b-\(index)", "local_project_id": long,
                         "connection": ["provider": long]]]
        }
        let inventory = CollaborationSavedDestinations(bindings: try records(source))
        XCTAssertLessThan(source.count, CollaborationSavedDestinations.maxEntries)
        XCTAssertLessThan(long.utf8.count, CollaborationSavedDestinations.fieldByteLimit)
        XCTAssertLessThan(inventory.displayedCount, source.count)
        XCTAssertTrue(inventory.bounded)
        XCTAssertLessThanOrEqual(inventory.text.string.utf8.count, CollaborationSavedDestinations.documentByteLimit)
        XCTAssertEqual(links(inventory).count, inventory.displayedCount)
    }

    private func links(_ inventory: CollaborationSavedDestinations) -> [URL] {
        var result: [URL] = []
        inventory.text.enumerateAttribute(.link, in: NSRange(location: 0, length: inventory.text.length)) { value, _, _ in
            if let url = value as? URL { result.append(url) }
        }
        return result
    }

    private func inspectFirst(_ inventory: CollaborationSavedDestinations) throws -> CollaborationSavedDestinations.Inspection {
        try XCTUnwrap(inventory.inspect(XCTUnwrap(links(inventory).first)))
    }

    private func records(_ values: [[String: Any]]) throws -> [CollaborationSyncBindingRecord] {
        try JSONDecoder().decode([CollaborationSyncBindingRecord].self,
            from: JSONSerialization.data(withJSONObject: values))
    }

    private func complete(id: String = "b-1") -> [String: Any] {
        ["binding": ["id": id, "connection": ["provider": "local_markdown", "account": "account-1", "profile": "profile-1"],
                     "local_project_id": "project-1", "remote_container": "container-1", "direction": "bidirectional",
                     "authority": "local_primary"],
         "capability_revision": "capability:2", "credential_configured": true,
         "created_at": "2026-10-04T12:00:00Z", "updated_at": "2026-10-04T12:05:00Z"]
    }
}

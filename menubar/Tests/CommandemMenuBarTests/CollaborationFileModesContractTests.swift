import CollaborationSyncContract
import Foundation
import XCTest

final class CollaborationFileModesContractTests: XCTestCase {
    func testAbsentNullAndEmptyModesPreserveLegacyEvidenceAndOmitEncoding() throws {
        let baseline = try decode(fixture())
        let catalogs: [Any?] = [nil, NSNull(), [] as [Any]]
        for metadata in catalogs {
            let snapshot = try decode(inject(metadata))
            try assertCoreEvidence(snapshot, equals: baseline)
            for adapter in snapshot.adapters {
                XCTAssertEqual(adapter.fileModes, [])
                XCTAssertFalse(adapter.fileModeCatalogUnavailable)
                let encoded = try encodedObject(adapter)
                XCTAssertNil(encoded["file_modes"])
                XCTAssertNil(encoded["fileModeCatalogUnavailable"])
            }
        }
    }

    func testGenericAndCurrentModesDecodeWithoutChangingCoreCatalog() throws {
        let baseline = try decode(fixture())
        for modes in [[mode()], currentModes()] {
            let snapshot = try decode(inject(modes))
            try assertCoreEvidence(snapshot, equals: baseline)
            let adapter = try local(snapshot)
            XCTAssertFalse(adapter.fileModeCatalogUnavailable)
            XCTAssertEqual(adapter.fileModes.count, modes.count)
            for (decoded, wire) in zip(adapter.fileModes, modes) {
                XCTAssertEqual(decoded.id, wire["id"] as? String)
                XCTAssertEqual(decoded.label, wire["label"] as? String)
                XCTAssertEqual(decoded.transport, "local_markdown")
                XCTAssertEqual(decoded.scope, wire["scope"] as? String)
                XCTAssertEqual(decoded.conformance, wire["conformance"] as? String)
                XCTAssertEqual(decoded.limitations, wire["limitations"] as? [String])
            }
        }
    }

    func testUnknownModeIDsAndAdditiveFieldsRemainForwardCompatible() throws {
        var future = mode(id: "future_mode_2")
        future["future_evidence"] = ["version": 7, "details": ["additive"]] as [String: Any]
        let adapter = try local(decode(inject([future], changes: ["future_adapter_field": true])))
        XCTAssertEqual(adapter.fileModes.map(\.id), ["future_mode_2"])
        XCTAssertFalse(adapter.fileModeCatalogUnavailable)
    }

    func testMalformedFileModeShapesMakeOnlyMetadataUnavailable() throws {
        let malformed: [Any] = [
            "catalog", 7, true, ["id": "mode"], [NSNull()], [7], ["mode"],
            [[] as [Any]], [[:] as [String: Any]],
        ]
        for metadata in malformed {
            try assertUnavailable(metadata)
        }
        for field in ["id", "label", "transport", "scope", "conformance", "limitations"] {
            var missing = mode()
            missing.removeValue(forKey: field)
            try assertUnavailable([mode(id: "valid_first"), missing])
            var null = mode()
            null[field] = NSNull()
            try assertUnavailable([mode(id: "valid_first"), null])
            var wrongType = mode()
            if field == "limitations" { wrongType[field] = "limit" }
            else { wrongType[field] = 7 }
            try assertUnavailable([mode(id: "valid_first"), wrongType])
        }
        let malformedLimitations: [Any] = [[NSNull()], [7], [true], [["limit": "scope"]]]
        for limitations in malformedLimitations {
            var malformedMode = mode()
            malformedMode["limitations"] = limitations
            try assertUnavailable([malformedMode])
        }
    }

    func testInvalidIdentitiesDuplicatesAndForeignTransportRefuseWholeList() throws {
        for id in ["", "Directory", "vault-files", "vault/files", "vault files", "café", "mode\n", String(repeating: "a", count: 65)] {
            try assertUnavailable([mode(id: "valid_first"), mode(id: id)])
        }
        try assertUnavailable([mode(), mode()])
        for transport in ["", "obsidian", "LOCAL_MARKDOWN", "local_markdown "] {
            var foreign = mode()
            foreign["transport"] = transport
            try assertUnavailable([mode(id: "valid_first"), foreign])
        }
        let adapter = try local(decode(inject([mode(id: String(repeating: "a", count: 64))])))
        XCTAssertEqual(adapter.fileModes.first?.id.utf8.count, 64)
        XCTAssertFalse(adapter.fileModeCatalogUnavailable)
    }

    func testModeAndLimitationCountsAcceptBoundsAndRefuseOverflow() throws {
        let sixteen = (0..<16).map { mode(id: "mode_\($0)") }
        let adapter = try local(decode(inject(sixteen)))
        XCTAssertEqual(adapter.fileModes.count, 16)
        XCTAssertFalse(adapter.fileModeCatalogUnavailable)
        try assertUnavailable(sixteen + [mode(id: "mode_16")])

        var bounded = mode()
        bounded["limitations"] = (0..<16).map { "Declared limit \($0)" }
        let limitsAdapter = try local(decode(inject([bounded])))
        XCTAssertEqual(limitsAdapter.fileModes.first?.limitations.count, 16)
        XCTAssertFalse(limitsAdapter.fileModeCatalogUnavailable)
        for limits in [[] as [String], (0..<17).map { "Declared limit \($0)" }] {
            var invalid = mode()
            invalid["limitations"] = limits
            try assertUnavailable([invalid])
        }
    }

    func testRequiredTextBoundsUseUTF8BytesAndRejectBlankFields() throws {
        for (field, bound) in [("label", 256), ("scope", 1024), ("conformance", 512), ("limitations", 1024)] {
            for exact in [String(repeating: "x", count: bound), String(repeating: "é", count: bound / 2)] {
                var valid = mode()
                if field == "limitations" { valid[field] = [exact] }
                else { valid[field] = exact }
                let adapter = try local(decode(inject([valid])))
                XCTAssertEqual(adapter.fileModes.count, 1, field)
                XCTAssertFalse(adapter.fileModeCatalogUnavailable, field)
            }
            for invalidText in [
                "", " \t\n\u{00A0}\u{2003}\u{2029}",
                String(repeating: "x", count: bound + 1),
                String(repeating: "é", count: bound / 2 + 1),
            ] {
                var invalid = mode()
                if field == "limitations" { invalid[field] = [invalidText] }
                else { invalid[field] = invalidText }
                try assertUnavailable([mode(id: "valid_first"), invalid])
            }
        }
    }

    func testWirePreservesBoundedUnicodeAndControlsForPresentationSanitizing() throws {
        var record = mode()
        let text = "Scoped\nline\twith\u{202E}direction\u{202C} and café"
        for field in ["label", "scope", "conformance"] { record[field] = text }
        record["limitations"] = [text]
        let adapter = try local(decode(inject([record])))
        let decoded = try XCTUnwrap(adapter.fileModes.first)
        XCTAssertEqual(decoded.label, text)
        XCTAssertEqual(decoded.scope, text)
        XCTAssertEqual(decoded.conformance, text)
        XCTAssertEqual(decoded.limitations, [text])
        XCTAssertFalse(adapter.fileModeCatalogUnavailable)
    }

    func testEitherTestOnlyMarkerRefusesNonemptyModesAndRemainsExcluded() throws {
        let markers: [[String: Any]] = [["test_only": true], ["status": "test_only"]]
        for changes in markers {
            let catalogs: [Any?] = [nil, NSNull(), [] as [Any]]
            for metadata in catalogs {
                let snapshot = try decode(inject(metadata, changes: changes))
                let adapter = try local(snapshot)
                XCTAssertEqual(adapter.fileModes, [])
                XCTAssertFalse(adapter.fileModeCatalogUnavailable)
                XCTAssertFalse(snapshot.productAdapters.contains { $0.id == adapter.id })
            }
            let snapshot = try decode(inject([mode()], changes: changes))
            let adapter = try local(snapshot)
            XCTAssertEqual(adapter.fileModes, [])
            XCTAssertTrue(adapter.fileModeCatalogUnavailable)
            XCTAssertFalse(snapshot.productAdapters.contains { $0.id == adapter.id })
        }
        var fakeMode = mode()
        fakeMode["transport"] = "adversarial_fake"
        let snapshot = try decode(inject([fakeMode], adapterID: "adversarial_fake"))
        let fake = try XCTUnwrap(snapshot.adapters.first { $0.id == "adversarial_fake" })
        XCTAssertEqual(fake.fileModes, [])
        XCTAssertTrue(fake.fileModeCatalogUnavailable)
        XCTAssertEqual(snapshot.productAdapters.map(\.id), ["local_markdown"])
    }

    func testValidAndLegacyAdapterEncodingRoundTripsAreStable() throws {
        let catalogs: [Any?] = [nil, NSNull(), [] as [Any], [mode()], currentModes()]
        for metadata in catalogs {
            let adapter = try local(decode(inject(metadata)))
            let encoded = try JSONEncoder().encode(adapter)
            let decoded = try JSONDecoder().decode(CollaborationAdapterRecord.self, from: encoded)
            XCTAssertEqual(decoded, adapter)
            let originalWire = try adapterObject(inject(metadata))
            var expectedWire = originalWire
            if adapter.fileModes.isEmpty { expectedWire.removeValue(forKey: "file_modes") }
            XCTAssertTrue(NSDictionary(dictionary: try encodedObject(adapter)).isEqual(to: expectedWire))
        }
    }

    func testUnavailableMetadataCannotBeEncodedAsLegacyAbsence() throws {
        let catalogs: [Any] = ["malformed", [mode(), mode()]]
        for metadata in catalogs {
            let adapter = try local(decode(inject(metadata)))
            XCTAssertTrue(adapter.fileModeCatalogUnavailable)
            XCTAssertThrowsError(try JSONEncoder().encode(adapter)) { error in
                guard case let EncodingError.invalidValue(_, context) = error else {
                    return XCTFail("Expected refusal to encode unavailable metadata, got \(error)")
                }
                XCTAssertEqual(context.codingPath.last?.stringValue, "file_modes")
                XCTAssertTrue(context.debugDescription.contains("Unavailable file-mode metadata"))
            }
        }
    }

    func testCoreValidationRemainsStrictWithMalformedOptionalMetadata() throws {
        var wire = try object(inject("malformed"))
        var snapshot = try XCTUnwrap(wire["collaboration_sync"] as? [String: Any])
        var adapters = try XCTUnwrap(snapshot["adapters"] as? [[String: Any]])
        let localIndex = try XCTUnwrap(adapters.firstIndex { $0["id"] as? String == "local_markdown" })
        var capabilities = try XCTUnwrap(adapters[localIndex]["capabilities"] as? [String: Any])
        capabilities["provider"] = "foreign_transport"
        adapters[localIndex]["capabilities"] = capabilities
        snapshot["adapters"] = adapters
        wire["collaboration_sync"] = snapshot
        XCTAssertThrowsError(try decode(data(wire))) { error in
            XCTAssertEqual(error as? CollaborationSyncContractError, .invalidAdapter("local_markdown"))
        }
        XCTAssertThrowsError(try decode(inject("malformed", changes: ["network": NSNull()])))
        XCTAssertThrowsError(try decode(inject("malformed", changes: ["limitations": NSNull()])))
    }

    private func mode(id: String = "generic_files") -> [String: Any] {
        [
            "id": id, "label": "Generic file namespace", "transport": "local_markdown",
            "scope": "selected content-free namespace only",
            "conformance": "deterministic file controls; live configuration unverified",
            "limitations": ["file compatibility only", "no live provider certification"],
        ]
    }

    private func currentModes() -> [[String: Any]] {
        [
            [
                "id": "directory", "label": "Markdown directory", "transport": "local_markdown",
                "scope": "selected directory: notes/ and comments/ only",
                "conformance": "Local Markdown file and shared-runtime controls; no editor or live provider certification",
                "limitations": [
                    "current Markdown and tombstones; no immutable remote revision history",
                    "filesystem-owner permissions only",
                    "attachment references are preserved; attachment files are not transferred",
                ],
            ],
            [
                "id": "obsidian_vault", "label": "Obsidian vault files", "transport": "local_markdown",
                "scope": "existing vault's Commandem/notes and Commandem/comments only; unrelated notes and vault settings are not imported or changed",
                "conformance": "deterministic file and shared-runtime controls; queued pull observations are synthetic, not an Obsidian application round trip",
                "limitations": [
                    "file compatibility only; no Obsidian plugin API or Obsidian Sync integration",
                    "vault cloud/file replication is outside Commandem and must be reviewed separately",
                    "attachment references are preserved; attachment files and wiki-link rewriting are not provided",
                    "Commandem frontmatter must stay intact; Obsidian Properties rewrites are not certified",
                    "current Markdown and stable identities; immutable remote history and collaborator ACLs are unavailable",
                ],
            ],
        ]
    }

    private func assertUnavailable(_ metadata: Any, file: StaticString = #filePath, line: UInt = #line) throws {
        let baseline = try decode(fixture())
        let snapshot = try decode(inject(metadata))
        try assertCoreEvidence(snapshot, equals: baseline, file: file, line: line)
        let adapter = try local(snapshot)
        XCTAssertEqual(adapter.fileModes, [], file: file, line: line)
        XCTAssertTrue(adapter.fileModeCatalogUnavailable, file: file, line: line)
        XCTAssertTrue(snapshot.adapters.filter { $0.id != adapter.id }.allSatisfy {
            !$0.fileModeCatalogUnavailable && $0.fileModes.isEmpty
        }, file: file, line: line)
    }

    private func assertCoreEvidence(
        _ actual: CollaborationSyncSnapshot, equals expected: CollaborationSyncSnapshot,
        file: StaticString = #filePath, line: UInt = #line
    ) throws {
        XCTAssertEqual(actual.schemaVersion, expected.schemaVersion, file: file, line: line)
        XCTAssertEqual(actual.capability, expected.capability, file: file, line: line)
        XCTAssertEqual(actual.availability, expected.availability, file: file, line: line)
        XCTAssertEqual(actual.privacy, expected.privacy, file: file, line: line)
        XCTAssertEqual(actual.bindings, expected.bindings, file: file, line: line)
        XCTAssertEqual(actual.bindingCount, expected.bindingCount, file: file, line: line)
        XCTAssertEqual(actual.operations, expected.operations, file: file, line: line)
        XCTAssertEqual(actual.inboxCount, expected.inboxCount, file: file, line: line)
        XCTAssertEqual(actual.health, expected.health, file: file, line: line)
        XCTAssertEqual(actual.conflicts, expected.conflicts, file: file, line: line)
        XCTAssertEqual(actual.receiptCount, expected.receiptCount, file: file, line: line)
        XCTAssertEqual(actual.tombstoneCount, expected.tombstoneCount, file: file, line: line)
        XCTAssertEqual(actual.open, expected.open, file: file, line: line)
        XCTAssertEqual(actual.adapters.map(\.id), expected.adapters.map(\.id), file: file, line: line)
        XCTAssertEqual(actual.productAdapters.map(\.id), expected.productAdapters.map(\.id), file: file, line: line)
        for (adapter, baseline) in zip(actual.adapters, expected.adapters) {
            XCTAssertEqual(adapter.label, baseline.label, file: file, line: line)
            XCTAssertEqual(adapter.status, baseline.status, file: file, line: line)
            XCTAssertEqual(adapter.network, baseline.network, file: file, line: line)
            XCTAssertEqual(adapter.testOnly, baseline.testOnly, file: file, line: line)
            XCTAssertEqual(adapter.credential, baseline.credential, file: file, line: line)
            XCTAssertEqual(adapter.conformance, baseline.conformance, file: file, line: line)
            XCTAssertEqual(adapter.capabilities, baseline.capabilities, file: file, line: line)
            XCTAssertEqual(adapter.limitations, baseline.limitations, file: file, line: line)
        }
    }

    private func local(_ snapshot: CollaborationSyncSnapshot) throws -> CollaborationAdapterRecord {
        try XCTUnwrap(snapshot.adapters.first { $0.id == "local_markdown" })
    }

    private func inject(
        _ metadata: Any?, adapterID: String = "local_markdown", changes: [String: Any] = [:]
    ) throws -> Data {
        var wire = try object(fixture())
        var snapshot = try XCTUnwrap(wire["collaboration_sync"] as? [String: Any])
        var adapters = try XCTUnwrap(snapshot["adapters"] as? [[String: Any]])
        let index = try XCTUnwrap(adapters.firstIndex { $0["id"] as? String == adapterID })
        if let metadata { adapters[index]["file_modes"] = metadata }
        else { adapters[index].removeValue(forKey: "file_modes") }
        for (key, value) in changes { adapters[index][key] = value }
        snapshot["adapters"] = adapters
        wire["collaboration_sync"] = snapshot
        return try data(wire)
    }

    private func adapterObject(_ fixtureData: Data) throws -> [String: Any] {
        let wire = try object(fixtureData)
        let snapshot = try XCTUnwrap(wire["collaboration_sync"] as? [String: Any])
        let adapters = try XCTUnwrap(snapshot["adapters"] as? [[String: Any]])
        return try XCTUnwrap(adapters.first { $0["id"] as? String == "local_markdown" })
    }

    private func encodedObject(_ adapter: CollaborationAdapterRecord) throws -> [String: Any] {
        try object(JSONEncoder().encode(adapter))
    }

    private func decode(_ fixtureData: Data) throws -> CollaborationSyncSnapshot {
        let envelope = try CollaborationSyncEnvelope.decode(fixtureData)
        return try XCTUnwrap(envelope.collaborationSync)
    }

    private func object(_ fixtureData: Data) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: fixtureData) as? [String: Any])
    }

    private func data(_ wire: [String: Any]) throws -> Data {
        try JSONSerialization.data(withJSONObject: wire, options: [.sortedKeys])
    }

    private func fixture() throws -> Data {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        return try Data(contentsOf: root.appendingPathComponent("testdata/collaboration-sync-surface-v1.json"))
    }
}

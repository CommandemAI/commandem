import AppKit
import CollaborationSyncContract
import XCTest
@testable import CommandemMenuBar

final class CollaborationCatalogBrowserTests: XCTestCase {
    func testMetadataSearchFindsProviderCapabilitiesAndLimitsWithoutFixtures() throws {
        let adapters = try snapshot().adapters
        for query in ["local markdown", "PRIVATE_RESOURCES", "immutable history", "watchers"] {
            XCTAssertEqual(filtered(adapters, query: query).map(\.id), ["local_markdown"], query)
        }
        XCTAssertTrue(filtered(adapters, query: "adversarial").isEmpty)
        XCTAssertTrue(filtered(adapters, query: "not a catalog match").isEmpty)
    }

    func testResourceAndLocationFiltersUseDeclaredContractNotProviderNames() throws {
        let local = try XCTUnwrap(snapshot().productAdapters.first)
        var json = try adapterObject(local)
        json["label"] = "Local sounding provider"
        json["network"] = true
        var capabilities = try XCTUnwrap(json["capabilities"] as? [String: Any])
        var resources = try XCTUnwrap(capabilities["resources"] as? [String: Any])
        resources.removeValue(forKey: "comment")
        capabilities["resources"] = resources
        json["capabilities"] = capabilities
        let network = try adapter(json)
        XCTAssertEqual(filtered([network], resource: .notes).count, 1)
        XCTAssertTrue(filtered([network], resource: .comments).isEmpty)
        XCTAssertTrue(filtered([network], localOnly: true).isEmpty)
        XCTAssertEqual(filtered([local], resource: .comments, localOnly: true).map(\.id), [local.id])
    }

    func testSelectionFallsBackWhenFilteringOrSnapshotRemovesSelectedAdapter() throws {
        let adapters = try snapshot().productAdapters
        XCTAssertEqual(CollaborationCatalogBrowserContent.selection("missing", in: adapters), "local_markdown")
        XCTAssertEqual(CollaborationCatalogBrowserContent.selection("local_markdown", in: adapters), "local_markdown")
        XCTAssertNil(CollaborationCatalogBrowserContent.selection("local_markdown", in: []))
    }

    func testInventoryLinksAreExactLocalSelectionAndBounded() throws {
        let adapter = try XCTUnwrap(snapshot().productAdapters.first)
        let records = Array(repeating: adapter, count: 100)
        let doc = CollaborationCatalogBrowserContent.inventory(records, selectedID: adapter.id)
        var links: [URL] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { value, _, _ in
            if let url = value as? URL { links.append(url) }
        }
        XCTAssertEqual(links.count, CollaborationCatalogBrowserContent.maxRows)
        XCTAssertEqual(CollaborationCatalogBrowserContent.index(for: links[2], count: 100), 2)
        for value in ["https://example.invalid/select/0", "commandem-adapter://other/0",
                      "commandem-adapter://select/-1", "commandem-adapter://select/80",
                      "commandem-adapter://select/0?apply=true", "commandem-adapter://select/0#other"] {
            XCTAssertNil(CollaborationCatalogBrowserContent.index(for: URL(string: value)!, count: 100), value)
        }
    }

    func testInventoryHeightDoesNotWasteDetailSpaceForOneProvider() {
        XCTAssertEqual(CollaborationCatalogBrowserContent.inventoryHeight(count: -1), 72)
        XCTAssertEqual(CollaborationCatalogBrowserContent.inventoryHeight(count: 0), 72)
        XCTAssertEqual(CollaborationCatalogBrowserContent.inventoryHeight(count: 1), 72)
        XCTAssertEqual(CollaborationCatalogBrowserContent.inventoryHeight(count: 2), 112)
        XCTAssertEqual(CollaborationCatalogBrowserContent.inventoryHeight(count: 3), 160)
        XCTAssertEqual(CollaborationCatalogBrowserContent.inventoryHeight(count: 4), 180)
        XCTAssertEqual(CollaborationCatalogBrowserContent.inventoryHeight(count: Int.max), 180)
    }

    func testDetailIncludesPrivateSupportUnsupportedReasonsAndReferenceCeiling() throws {
        let local = try XCTUnwrap(snapshot().productAdapters.first)
        let doc = CollaborationCatalogBrowserContent.detail(local).string
        XCTAssertTrue(doc.contains("Catalog status: Reference"))
        XCTAssertTrue(doc.contains("Catalog evidence alone does not authorize a live provider operation."))
        XCTAssertTrue(doc.contains("Private resources supported"))
        XCTAssertTrue(doc.contains("Operations"))
        XCTAssertTrue(doc.contains("Fields"))
        XCTAssertTrue(doc.contains("Features"))
        XCTAssertTrue(doc.contains("webhooks: unsupported"))
        XCTAssertTrue(doc.contains(local.capabilities.resources["note"]?.features["webhooks"]?.reason ?? "MISSING"))
        XCTAssertTrue(doc.contains("local-markdown/v1"))
    }

    func testUnknownPrivateSupportNeverBecomesSupported() throws {
        let local = try XCTUnwrap(snapshot().productAdapters.first)
        var json = try adapterObject(local)
        var capabilities = try XCTUnwrap(json["capabilities"] as? [String: Any])
        var resources = try XCTUnwrap(capabilities["resources"] as? [String: [String: Any]])
        for key in resources.keys {
            var resource = try XCTUnwrap(resources[key])
            var features = try XCTUnwrap(resource["features"] as? [String: Any])
            features.removeValue(forKey: "private_resources")
            resource["features"] = features
            resources[key] = resource
        }
        capabilities["resources"] = resources
        json["capabilities"] = capabilities
        let text = CollaborationCatalogBrowserContent.detail(try adapter(json)).string
        XCTAssertTrue(text.contains("Private-resource support unknown; no permission is inferred."))
        XCTAssertFalse(text.contains("Private resources supported"))
    }

    func testDetailBoundsHostileUnicodeMetadataAndDisclosesTruncation() throws {
        let local = try XCTUnwrap(snapshot().productAdapters.first)
        var json = try adapterObject(local)
        json["limitations"] = Array(repeating: String(repeating: "🧪", count: 5000), count: 500)
        let doc = CollaborationCatalogBrowserContent.detail(try adapter(json)).string
        XCTAssertLessThanOrEqual(doc.utf8.count, CollaborationCatalogBrowserContent.maxDetailBytes + 256)
        XCTAssertTrue(doc.contains("Display bounded."))
        XCTAssertFalse(doc.contains("�"))
    }

    func testRenderBoundsAreBytesEvenForOneHugeCombiningCharacter() throws {
        let hugeCharacter = "a" + String(repeating: "\u{0301}", count: 40000)
        XCTAssertEqual(hugeCharacter.count, 1)
        XCTAssertLessThanOrEqual(CollaborationCatalogBrowserContent.clip(hugeCharacter, limit: 80).utf8.count, 80)
        let local = try XCTUnwrap(snapshot().productAdapters.first)
        var json = try adapterObject(local)
        json["limitations"] = [hugeCharacter]
        let text = CollaborationCatalogBrowserContent.detail(try adapter(json)).string
        XCTAssertLessThanOrEqual(text.utf8.count, CollaborationCatalogBrowserContent.maxDetailBytes + 256)
        XCTAssertTrue(text.contains("Display bounded."))
        XCTAssertFalse(text.contains("�"))
    }

    func testEmptyCapabilityGroupSaysUnknownInsteadOfInferringSupport() throws {
        let local = try XCTUnwrap(snapshot().productAdapters.first)
        var json = try adapterObject(local)
        var capabilities = try XCTUnwrap(json["capabilities"] as? [String: Any])
        var resources = try XCTUnwrap(capabilities["resources"] as? [String: [String: Any]])
        resources["note"]?["operations"] = [:] as [String: Any]
        capabilities["resources"] = resources
        json["capabilities"] = capabilities
        XCTAssertTrue(CollaborationCatalogBrowserContent.detail(try adapter(json)).string.contains("No declarations; support is unknown."))
    }

    func testRemoteKindAndAllowedValueLimitsDiscloseTruncation() throws {
        let local = try XCTUnwrap(snapshot().productAdapters.first)
        for oversizedKinds in [true, false] {
            var json = try adapterObject(local)
            var capabilities = try XCTUnwrap(json["capabilities"] as? [String: Any])
            var resources = try XCTUnwrap(capabilities["resources"] as? [String: [String: Any]])
            if oversizedKinds {
                resources["note"]?["remote_kinds"] = (0..<31).map { "kind_\($0)" }
            } else {
                var fields = try XCTUnwrap(resources["note"]?["fields"] as? [String: [String: Any]])
                fields["visibility"]?["allowed_values"] = (0..<31).map { "value_\($0)" }
                resources["note"]?["fields"] = fields
            }
            capabilities["resources"] = resources
            json["capabilities"] = capabilities
            let text = CollaborationCatalogBrowserContent.detail(try adapter(json)).string
            XCTAssertTrue(text.contains("Display bounded."))
            XCTAssertFalse(text.contains(oversizedKinds ? "kind_30" : "value_30"))
        }
    }

    private func filtered(_ adapters: [CollaborationAdapterRecord], query: String = "",
                          resource: CollaborationCatalogBrowserContent.Resource = .all,
                          localOnly: Bool = false) -> [CollaborationAdapterRecord] {
        CollaborationCatalogBrowserContent.filtered(adapters, query: query, resource: resource, localOnly: localOnly)
    }

    private func snapshot() throws -> CollaborationSyncSnapshot {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try XCTUnwrap(CollaborationSyncEnvelope.decode(Data(contentsOf:
            root.appendingPathComponent("testdata/collaboration-sync-surface-v1.json"))).collaborationSync)
    }

    private func adapterObject(_ value: CollaborationAdapterRecord) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(value)) as? [String: Any])
    }

    private func adapter(_ object: [String: Any]) throws -> CollaborationAdapterRecord {
        try JSONDecoder().decode(CollaborationAdapterRecord.self,
            from: JSONSerialization.data(withJSONObject: object, options: .sortedKeys))
    }
}

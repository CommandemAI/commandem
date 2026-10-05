import AppKit
import CollaborationSyncContract
import XCTest
@testable import CommandemMenuBar

final class CollaborationFileModesBrowserTests: XCTestCase {
    func testAdditiveFileModeMetadataSearchFindsCurrentAndGenericModes() throws {
        let catalog = try snapshot(fileModes: modes())
        XCTAssertEqual(catalog.adapters.count, 2)
        XCTAssertEqual(catalog.productAdapters.map(\.id), ["local_markdown"])
        for query in ["Obsidian vault files", "Commandem/notes", "synthetic", "Properties",
                      "replication", "future_namespace", "Future file namespace", "namespaceonly",
                      "future review"] {
            XCTAssertEqual(filtered(catalog.adapters, query: query).map(\.id), ["local_markdown"], query)
        }
        XCTAssertTrue(filtered(try snapshot().adapters, query: "Obsidian").isEmpty,
                      "The metadata-absent control must fail the new discovery path.")
        XCTAssertTrue(filtered(catalog.adapters, query: "unknown mode").isEmpty)
        XCTAssertEqual(filtered(catalog.adapters, query: "Obsidian", resource: .notes, localOnly: true).count, 1)
        XCTAssertEqual(filtered(catalog.adapters, query: "Obsidian", resource: .comments, localOnly: true).count, 1)
    }

    func testSelectedDetailRendersEveryModeScopeConformanceAndLimitWithStaticQualifier() throws {
        let records = modes()
        let snapshot = try snapshot(fileModes: records)
        let local = try XCTUnwrap(snapshot.productAdapters.first)
        let doc = CollaborationCatalogBrowserContent.detail(local)
        XCTAssertTrue(doc.string.contains("Static file compatibility declarations"))
        XCTAssertTrue(doc.string.contains("Configured modes and live providers remain unverified."))
        XCTAssertTrue(doc.string.contains("Catalog metadata does not discover or configure a vault, grant authorization, or certify app, Properties, plugin, or Sync behavior."))
        for mode in records {
            for key in ["id", "label", "transport", "scope", "conformance"] {
                XCTAssertTrue(doc.string.contains(try XCTUnwrap(mode[key] as? String)), key)
            }
            for limitation in try XCTUnwrap(mode["limitations"] as? [String]) {
                XCTAssertTrue(doc.string.contains(limitation), limitation)
            }
        }
        XCTAssertTrue(doc.string.contains("Catalog status: Reference"))
        XCTAssertTrue(doc.string.contains("Evidence revision: local-markdown/v1"))
        XCTAssertTrue(doc.string.contains("Private resources supported"))
        XCTAssertTrue(doc.string.contains("webhooks: unsupported"))
        XCTAssertTrue(links(in: doc).isEmpty)
        let inventory = CollaborationCatalogBrowserContent.inventory(snapshot.productAdapters, selectedID: local.id)
        XCTAssertEqual(links(in: inventory), [CollaborationCatalogBrowserContent.link(index: 0)])
        XCTAssertFalse(inventory.string.contains("Obsidian"), "A file mode must not become another inventory provider.")
    }

    func testMissingNullAndEmptyMetadataPreserveLegacyDetailExactly() throws {
        let legacy = try snapshot()
        let local = try XCTUnwrap(legacy.productAdapters.first)
        let baseline = CollaborationCatalogBrowserContent.detail(local)
        XCTAssertFalse(baseline.string.contains("Static file compatibility declarations"))
        XCTAssertFalse(baseline.string.contains("File-mode metadata unavailable"))
        let variants: [Any] = [NSNull(), [] as [[String: Any]]]
        for value in variants {
            let additive = try snapshot(fileModes: value)
            XCTAssertEqual(additive, legacy)
            XCTAssertEqual(CollaborationCatalogBrowserContent.detail(try XCTUnwrap(additive.productAdapters.first)), baseline)
        }
    }

    func testInvalidOptionalMetadataWarnsWithoutBlankingAdapterCapabilities() throws {
        var broken = modes()
        broken[1]["transport"] = "unrelated_transport"
        let variants: [Any] = ["invalid optional metadata", broken]
        for value in variants {
            let snapshot = try snapshot(fileModes: value)
            let local = try XCTUnwrap(snapshot.productAdapters.first)
            let doc = CollaborationCatalogBrowserContent.detail(local)
            XCTAssertTrue(local.fileModeCatalogUnavailable)
            XCTAssertTrue(doc.string.contains("File-mode metadata unavailable because the optional catalog metadata was invalid."))
            XCTAssertTrue(doc.string.contains("The adapter's capability evidence remains available."))
            XCTAssertTrue(doc.string.contains("Configured modes and live providers remain unverified."))
            XCTAssertTrue(doc.string.contains("Evidence revision: local-markdown/v1"))
            XCTAssertTrue(doc.string.contains("Operations"))
            XCTAssertTrue(doc.string.contains("webhooks: unsupported"))
            XCTAssertFalse(doc.string.contains("Obsidian vault files"))
            XCTAssertTrue(filtered(snapshot.adapters, query: "Obsidian").isEmpty)
        }
    }

    func testBothTestOnlyMarkersExcludeModesEvenWhenDetailBypassesProductFiltering() throws {
        for useFlag in [true, false] {
            let snapshot = try snapshot(fileModes: modes(), testOnly: useFlag,
                                        status: useFlag ? "reference" : "test_only")
            let local = try XCTUnwrap(snapshot.adapters.first(where: { $0.id == "local_markdown" }))
            XCTAssertTrue(local.fileModeCatalogUnavailable,
                          "The direct detail must suppress even the unavailable warning for a test-only record.")
            XCTAssertFalse(snapshot.productAdapters.contains(where: { $0.id == local.id }))
            XCTAssertTrue(filtered([local], query: "").isEmpty)
            XCTAssertTrue(filtered([local], query: "Obsidian").isEmpty)
            let text = CollaborationCatalogBrowserContent.detail(local).string
            XCTAssertFalse(text.contains("Static file compatibility declarations"))
            XCTAssertFalse(text.contains("Obsidian vault files"))
            XCTAssertFalse(text.contains("File-mode metadata unavailable"))
        }
    }

    func testModeControlsAndUnicodeFormatCharactersCannotForgeDocumentLines() throws {
        var mode = try XCTUnwrap(modes().first)
        mode["label"] = "Mode label\nCatalog status: Live\u{202E}"
        mode["scope"] = "scope\r\nforged scope\u{2028}line\u{2029}paragraph\tindent\u{0000}nul\u{007F}del\u{0085}next"
        mode["conformance"] = "evidence\u{2066}isolated\u{2069}\u{200D}joined\u{FEFF}marked"
        mode["limitations"] = ["limit\n• forged permission\u{202D}"]
        let local = try XCTUnwrap(snapshot(fileModes: [mode]).productAdapters.first)
        let text = CollaborationCatalogBrowserContent.detail(local).string
        XCTAssertTrue(text.contains("Mode label\\u{000A}Catalog status: Live\\u{202E}"))
        XCTAssertTrue(text.contains("Scope: scope\\u{000D}\\u{000A}forged scope\\u{2028}line\\u{2029}paragraph\\u{0009}indent\\u{0000}nul\\u{007F}del\\u{0085}next"))
        XCTAssertTrue(text.contains("evidence\\u{2066}isolated\\u{2069}\\u{200D}joined\\u{FEFF}marked"))
        XCTAssertFalse(text.components(separatedBy: "\n").contains("Catalog status: Live"))
        XCTAssertFalse(text.components(separatedBy: "\n").contains("• forged permission"))
        XCTAssertTrue(text.unicodeScalars.allSatisfy { scalar in
            switch scalar.properties.generalCategory {
            case .control: return scalar == "\n"
            case .format, .lineSeparator, .paragraphSeparator: return false
            default: return true
            }
        })
        XCTAssertEqual(filtered([local], query: "forged scope").map(\.id), [local.id])
    }

    func testModeFieldsEscapeBeforeByteClippingAndDiscloseTruncation() throws {
        var mode = try XCTUnwrap(modes().first)
        // The label fits the wire's 256-byte limit, but escaping expands it.
        mode["label"] = String(repeating: "\u{202E}", count: 80)
        mode["scope"] = "a" + String(repeating: "\u{0301}", count: 400)
        mode["conformance"] = String(repeating: "c", count: 480) + "CONFORMANCE_TAIL"
        mode["limitations"] = [String(repeating: "🧪", count: 250) + "LIMIT_TAIL"]
        let local = try XCTUnwrap(snapshot(fileModes: [mode]).productAdapters.first)
        XCTAssertFalse(local.fileModeCatalogUnavailable)
        let text = CollaborationCatalogBrowserContent.detail(local).string
        XCTAssertTrue(text.contains("\n" + String(repeating: "\\u{202E}", count: 20) + "\n"))
        XCTAssertFalse(text.contains(String(repeating: "\\u{202E}", count: 21)))
        let scope = try XCTUnwrap(text.components(separatedBy: "\n").first(where: { $0.hasPrefix("Scope: ") }))
        XCTAssertLessThanOrEqual(scope.dropFirst("Scope: ".count).utf8.count, 400)
        let conformance = try XCTUnwrap(text.components(separatedBy: "\n").first(where: { $0.hasPrefix("Mode conformance: ") }))
        XCTAssertLessThanOrEqual(conformance.dropFirst("Mode conformance: ".count).utf8.count, 400)
        XCTAssertFalse(text.contains("CONFORMANCE_TAIL"))
        XCTAssertFalse(text.contains("LIMIT_TAIL"))
        XCTAssertTrue(text.contains("Display bounded."))
        XCTAssertFalse(text.contains("�"))
    }

    func testModeMetadataSearchIgnoresTextPastEachFieldByteLimit() throws {
        var mode = try XCTUnwrap(modes().first)
        mode["scope"] = "searchable_head " + String(repeating: "s", count: 500) + " needle_after_clip"
        let local = try XCTUnwrap(snapshot(fileModes: [mode]).productAdapters.first)
        XCTAssertEqual(filtered([local], query: "searchable_head").count, 1)
        XCTAssertTrue(filtered([local], query: "needle_after_clip").isEmpty)
        let text = CollaborationCatalogBrowserContent.detail(local).string
        XCTAssertFalse(text.contains("needle_after_clip"))
        XCTAssertTrue(text.contains("Display bounded."))
    }

    func testWholeModeDetailRetainsExistingByteBudgetAndTruncationDisclosure() throws {
        let records: [[String: Any]] = (0..<16).map { index in
            ["id": "mode_\(index)", "label": "Mode \(index)", "transport": "local_markdown",
             "scope": String(repeating: "s", count: 1024),
             "conformance": String(repeating: "c", count: 512),
             "limitations": Array(repeating: String(repeating: "🧪", count: 256), count: 16)]
        }
        let local = try XCTUnwrap(snapshot(fileModes: records).productAdapters.first)
        XCTAssertEqual(local.fileModes.count, CollaborationCatalogBrowserContent.maxFileModeRows)
        XCTAssertFalse(local.fileModeCatalogUnavailable)
        let text = CollaborationCatalogBrowserContent.detail(local).string
        XCTAssertLessThanOrEqual(text.utf8.count, CollaborationCatalogBrowserContent.maxDetailBytes + 256)
        XCTAssertTrue(text.contains("Display bounded."))
        XCTAssertFalse(text.contains("Mode identity: mode_15"))
        XCTAssertFalse(text.contains("�"))
    }

    func testMetadataURLsNeverBecomeExternalLinks() throws {
        var mode = try XCTUnwrap(modes().first)
        let url = "https://example.invalid/configure"
        mode["label"] = "[Mode label](\(url))"
        mode["scope"] = url
        mode["conformance"] = url
        mode["limitations"] = [url, "commandem-adapter://select/2"]
        let local = try XCTUnwrap(snapshot(fileModes: [mode]).productAdapters.first)
        let detail = CollaborationCatalogBrowserContent.detail(local)
        XCTAssertTrue(detail.string.contains(url))
        XCTAssertTrue(links(in: detail).isEmpty)
        let inventory = CollaborationCatalogBrowserContent.inventory([local], selectedID: local.id)
        XCTAssertEqual(links(in: inventory), [CollaborationCatalogBrowserContent.link(index: 0)])
    }

    private func filtered(_ adapters: [CollaborationAdapterRecord], query: String,
                          resource: CollaborationCatalogBrowserContent.Resource = .all,
                          localOnly: Bool = false) -> [CollaborationAdapterRecord] {
        CollaborationCatalogBrowserContent.filtered(adapters, query: query, resource: resource, localOnly: localOnly)
    }

    private func links(in document: NSAttributedString) -> [URL] {
        var links: [URL] = []
        document.enumerateAttribute(.link, in: NSRange(location: 0, length: document.length)) { value, _, _ in
            if let url = value as? URL { links.append(url) }
        }
        return links
    }

    private func snapshot(fileModes: Any? = nil, testOnly: Bool = false,
                          status: String = "reference") throws -> CollaborationSyncSnapshot {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let data = try Data(contentsOf: root.appendingPathComponent("testdata/collaboration-sync-surface-v1.json"))
        var envelope = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        var snapshot = try XCTUnwrap(envelope["collaboration_sync"] as? [String: Any])
        var adapters = try XCTUnwrap(snapshot["adapters"] as? [[String: Any]])
        let index = try XCTUnwrap(adapters.firstIndex(where: { $0["id"] as? String == "local_markdown" }))
        if let fileModes { adapters[index]["file_modes"] = fileModes }
        adapters[index]["test_only"] = testOnly
        adapters[index]["status"] = status
        snapshot["adapters"] = adapters
        envelope["collaboration_sync"] = snapshot
        return try XCTUnwrap(CollaborationSyncEnvelope.decode(JSONSerialization.data(withJSONObject: envelope)).collaborationSync)
    }

    private func modes() -> [[String: Any]] {
        [
            ["id": "directory", "label": "Markdown directory", "transport": "local_markdown",
             "scope": "selected directory: notes/ and comments/ only",
             "conformance": "Local Markdown file and shared-runtime controls; no editor or live provider certification",
             "limitations": ["current Markdown and tombstones; no immutable remote revision history",
                             "filesystem-owner permissions only",
                             "attachment references are preserved; attachment files are not transferred"]],
            ["id": "obsidian_vault", "label": "Obsidian vault files", "transport": "local_markdown",
             "scope": "existing vault's Commandem/notes and Commandem/comments only; unrelated notes and vault settings are not imported or changed",
             "conformance": "deterministic file and shared-runtime controls; queued pull observations are synthetic, not an Obsidian application round trip",
             "limitations": ["file compatibility only; no Obsidian plugin API or Obsidian Sync integration",
                             "vault cloud/file replication is outside Commandem and must be reviewed separately",
                             "attachment references are preserved; attachment files and wiki-link rewriting are not provided",
                             "Commandem frontmatter must stay intact; Obsidian Properties rewrites are not certified",
                             "current Markdown and stable identities; immutable remote history and collaborator ACLs are unavailable"]],
            ["id": "future_namespace", "label": "Future file namespace", "transport": "local_markdown",
             "scope": "bounded future_namespace/notes and future_namespace/comments only",
             "conformance": "prototype inventory evidence for namespaceonly",
             "limitations": ["requires explicit future review"]],
        ]
    }
}

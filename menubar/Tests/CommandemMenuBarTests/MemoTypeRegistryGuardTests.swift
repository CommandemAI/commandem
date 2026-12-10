import Foundation
import XCTest

/// CLASS GUARD, type level, for the "dead button" family (UX audit P0,
/// roadmap 802.4). DocMemoCallSiteGuardTests already forces every
/// `DocMemo.doc`/`DocMemo.pair` CALL SITE to be registered and to key on a
/// generation term. A NEW memo or cache TYPE escaped it entirely: the three
/// Plan memos, BridgeDocCache and the find memos all arrived after that guard
/// and nothing asked how each one is invalidated.
///
/// This test scans the real Sources tree for every type whose name ends in
/// `Memo` or `DocCache` and requires it to be registered below with the rule
/// that makes it rebuild. Adding, renaming or removing one fails here until
/// the registry is updated, which is the moment to answer "what bumps this
/// when the data, the selection or the appearance changes?"
final class MemoTypeRegistryGuardTests: XCTestCase {
    /// "File.swift:TypeName" -> what invalidates it. Keep each note to the
    /// actual key; a note that says "unknown" is a finding, not a pass.
    static let registry: [String: String] = [
        "DecoratedDoc.swift:DocMemo":
            "caller key with a generation term; DocMemoCallSiteGuardTests checks every call site",
        "BridgePane.swift:BridgeDocCache":
            "BridgeDocKey, the whole Bridge input value plus layout inputs",
        "PlanMissionsDocument.swift:PlanMissionsMemo":
            "PlanMissionsDoc.key: hash of every visible row, selection, done filter, counts and style",
        "PlanTableDoc.swift:PlanTableMemo":
            "PlanTableDoc.key: hash of every rendered card field, selection, columns, width and operation selection",
        "PlanDependenciesDoc.swift:PlanDependenciesMemo":
            "PlanDependenciesDoc.key: hash of every block's id, header and lines plus selection",
        "ProjectNewsRegion.swift:ProjectNewsDocumentMemo":
            "rows plus filterKey plus theme (see its doc comment)",
        "ChatTranscriptViews.swift:FindMemo":
            "query plus message count; an in-place message edit keeps the count (unconvicted, noted 2026-12-09)",
        "ChatHistoryPaging.swift:ReadingMemo":
            "value snapshot of the reading anchor, rebuilt on each call",
        "DiffPaneFind.swift:Memo":
            "per pane; parsed files compared field by field (path, staged, status, hunks)",
        "PaneTextDocument.swift:Memo":
            "text plus query; ranges recomputed when either changes",
        "PinnedLinksFind.swift:Memo":
            "links compared byte for byte plus query",
        "PaneLiveValue.swift:ChatIdentityMemo":
            "generation bumped when the pane's chat object identity changes",
        "PaneLiveValue.swift:PaneResolutionMemo":
            "project plus resolved flag; resets on a project switch",
        "PaneLiveValue.swift:CompanionResolutionMemo":
            "selection plus project list; never carries across projects",
    ]

    static func sourcesRoot() -> URL {
        URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
    }

    /// Every `enum|class|struct <Name>Memo|<Name>DocCache` declared outside a
    /// comment, as "File.swift:TypeName".
    static func discoverMemoTypes(in root: URL) throws -> Set<String> {
        let pattern = try NSRegularExpression(pattern: #"\b(?:enum|class|struct)\s+([A-Za-z0-9_]*(?:Memo|DocCache))\b"#)
        var found = Set<String>()
        let files = try FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }
        for file in files {
            let source = try String(contentsOf: file, encoding: .utf8)
            for line in source.components(separatedBy: "\n") {
                let trimmed = line.trimmingCharacters(in: .whitespaces)
                if trimmed.hasPrefix("//") || trimmed.hasPrefix("*") { continue }
                let range = NSRange(line.startIndex..., in: line)
                for match in pattern.matches(in: line, range: range) {
                    if let name = Range(match.range(at: 1), in: line) {
                        found.insert("\(file.lastPathComponent):\(line[name])")
                    }
                }
            }
        }
        return found
    }

    func testEveryMemoTypeIsRegisteredWithItsInvalidation() throws {
        let found = try Self.discoverMemoTypes(in: Self.sourcesRoot())
        let registered = Set(Self.registry.keys)
        let unregistered = found.subtracting(registered).sorted()
        let stale = registered.subtracting(found).sorted()
        XCTAssertTrue(unregistered.isEmpty,
            "new memo/cache type(s) \(unregistered): register each in MemoTypeRegistryGuardTests.registry "
            + "with what invalidates it, and add a key-changes-on-bump test if it keys on a generation")
        XCTAssertTrue(stale.isEmpty, "registered memo type(s) \(stale) no longer exist: remove them")
        for (key, note) in Self.registry {
            XCTAssertFalse(note.trimmingCharacters(in: .whitespaces).isEmpty, "\(key) has no invalidation note")
        }
    }

    /// The scanner must be able to fail: a planted type is found, a commented
    /// one is not.
    func testScannerFindsAPlantedTypeAndSkipsComments() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("memoguard-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        try """
        @MainActor enum PlantedMemo { }
        // final class CommentedMemo
        final class SomeDocCache { }
        struct NotACache { }
        """.write(to: dir.appendingPathComponent("Planted.swift"), atomically: true, encoding: .utf8)
        XCTAssertEqual(try Self.discoverMemoTypes(in: dir), ["Planted.swift:PlantedMemo", "Planted.swift:SomeDocCache"])
    }
}

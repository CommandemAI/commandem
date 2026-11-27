import AppKit
import XCTest
@testable import CommandemMenuBar

/// The Design tab: routing, per-project drafts on disk, the shared library.
/// Every store runs in a temp root; nothing here touches the real support dir.
@MainActor
final class DesignTabTests: XCTestCase {
    private var root: URL!

    override func setUp() {
        super.setUp()
        root = FileManager.default.temporaryDirectory.appendingPathComponent("design-tab-" + UUID().uuidString)
        try? FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    }

    override func tearDown() {
        try? FileManager.default.removeItem(at: root)
        super.tearDown()
    }

    private func source(_ name: String) throws -> String {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/\(name)")
        return try String(contentsOf: url, encoding: .utf8)
    }

    private func image(_ name: String = "ref.png", width: Int = 40, height: Int = 20, shade: CGFloat = 0.3) throws -> DesignImage {
        let context = try XCTUnwrap(CGContext(
            data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4,
            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        context.setFillColor(CGColor(colorSpace: CGColorSpaceCreateDeviceRGB(), components: [shade, 0.5, 0.9, 1])!)
        context.fill(CGRect(x: 0, y: 0, width: width, height: height))
        return DesignImage(name: name, thumbnail: try XCTUnwrap(context.makeImage()))
    }

    private func registry(allowed: @escaping (String) -> Bool = { _ in true }) -> DesignDraftRegistry {
        DesignDraftRegistry(root: root, mayPersist: allowed)
    }

    // MARK: Routing

    func testMenuAndCommandOpenTheCurrentProjectsDesignTab() throws {
        XCTAssertEqual(ProjectDetailView.Tab(rawValue: "Design"), .design)
        XCTAssertNil(WorkPane.forCommand(DesignTabRouting.command), "Design is a tab, no longer a window pane")
        XCTAssertFalse(WorkPane.allCases.map(\.rawValue).contains("design"))
        XCTAssertTrue(ProjectNavStrip.Section.code.entries.contains(.tab(.design)))
        XCTAssertEqual(ProjectNavStrip.section(of: .tab(.design)), .code)
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(w.contains("Button { openDesignTab() }"))
        XCTAssertTrue(w.contains("case DesignTabRouting.command: openDesignTab()"))
        let open = try XCTUnwrap(w.range(of: "private func openDesignTab()"))
        let body = String(w[open.lowerBound...].prefix(300))
        XCTAssertTrue(body.contains("guard let sel = selection"))
        XCTAssertTrue(body.contains("chatRegistry.viewState(for: sel).tab = DesignTabRouting.tab"))
        XCTAssertTrue(w.contains("case .design:\n                DesignTabHost(project: project.name"))
        XCTAssertFalse(w.contains("designDraft"), "the window no longer owns one shared draft")
    }

    // MARK: Per-project isolation and persistence

    func testProjectDraftsAreIsolatedInMemoryAndOnDisk() async throws {
        let reg = registry()
        let a = reg.draft(for: "Alpha"), b = reg.draft(for: "Beta")
        XCTAssertFalse(a === b)
        XCTAssertTrue(a === reg.draft(for: "Alpha"))
        a.setImage(try image(), for: .reference)
        a.note = "alpha only"
        await a.saveNow()
        XCTAssertEqual(b.note, "")
        XCTAssertNil(b.image(.reference))
        let fresh = registry()
        let b2 = fresh.draft(for: "Beta")
        await b2.loadSaved()
        XCTAssertEqual(b2.note, "")
        XCTAssertNil(b2.image(.reference))
        let a2 = fresh.draft(for: "Alpha")
        await a2.loadSaved()
        XCTAssertEqual(a2.note, "alpha only")
        XCTAssertNotNil(a2.image(.reference))
    }

    func testDraftRoundTripKeepsRegionsNotesImagesAndDiffBaseWithPrivatePermissions() async throws {
        let draft = registry().draft(for: "Alpha")
        let ref = try image("ref.png"), build = try image("build.png", shade: 0.8)
        draft.setImage(ref, for: .reference)
        draft.setImage(build, for: .evidence)
        draft.setImage(try image("build2.png", shade: 0.1), for: .evidence)   // build becomes previous
        draft.addAnnotation(slot: .evidence, rect: CGRect(x: 0.1, y: 0.2, width: 0.3, height: 0.4))
        draft.setNote("tighten spacing", for: try XCTUnwrap(draft.selectedAnnotation))
        draft.note = "overall"
        draft.diffBase = .previous
        draft.includeTokens = true
        await draft.saveNow()

        let again = registry().draft(for: "Alpha")
        await again.loadSaved()
        XCTAssertEqual(again.note, "overall")
        XCTAssertEqual(again.diffBase, .previous)
        XCTAssertTrue(again.includeTokens)
        XCTAssertEqual(again.annotations.count, 1)
        let region = try XCTUnwrap(again.annotations.first)
        XCTAssertEqual(region.note, "tighten spacing")
        XCTAssertEqual(region.slot, .evidence)
        XCTAssertEqual(region.rect.width, 0.3, accuracy: 0.0001)
        XCTAssertEqual(again.image(.reference)?.name, "ref.png")
        XCTAssertEqual(again.image(.evidence)?.name, "build2.png")
        XCTAssertEqual(again.previousCapture?.name, "build.png")
        XCTAssertEqual(again.image(.reference)?.fileID, draft.image(.reference)?.fileID)

        let store = DesignStorage.projectStore("Alpha", root: root)
        func mode(_ url: URL) throws -> Int {
            (try FileManager.default.attributesOfItem(atPath: url.path)[.posixPermissions] as? Int) ?? 0
        }
        XCTAssertEqual(try mode(store.dir), 0o700)
        XCTAssertEqual(try mode(store.indexURL), 0o600)
        for name in try FileManager.default.contentsOfDirectory(atPath: store.dir.path) where name.hasSuffix(".png") {
            XCTAssertEqual(try mode(store.dir.appendingPathComponent(name)), 0o600)
        }
    }

    func testReplacingAnImageDropsItsOldFileAndAnEmptyDraftRemovesTheFolder() async throws {
        let draft = registry().draft(for: "Alpha")
        draft.setImage(try image("one.png"), for: .reference)
        await draft.saveNow()
        let store = DesignStorage.projectStore("Alpha", root: root)
        func pngs() -> [String] { ((try? FileManager.default.contentsOfDirectory(atPath: store.dir.path)) ?? []).filter { $0.hasSuffix(".png") } }
        XCTAssertEqual(pngs().count, 1)
        draft.setImage(try image("two.png", shade: 0.9), for: .reference)
        await draft.saveNow()
        XCTAssertEqual(pngs().count, 1, "the replaced image's file is pruned")
        draft.setImage(nil, for: .reference)
        await draft.saveNow()
        XCTAssertFalse(FileManager.default.fileExists(atPath: store.dir.path))
    }

    func testPrivateModeNeverWritesOrReads() async throws {
        var allowed = false
        let reg = registry(allowed: { _ in allowed })
        let draft = reg.draft(for: "Secret")
        draft.setImage(try image(), for: .reference)
        draft.note = "private"
        await draft.saveNow()
        let store = DesignStorage.projectStore("Secret", root: root)
        XCTAssertFalse(FileManager.default.fileExists(atPath: store.dir.path), "nothing written while private")

        allowed = true
        await draft.saveNow()
        XCTAssertTrue(FileManager.default.fileExists(atPath: store.indexURL.path))
        allowed = false
        let reread = registry(allowed: { _ in allowed }).draft(for: "Secret")
        await reread.loadSaved()
        XCTAssertEqual(reread.note, "", "nothing is read back while private")
    }

    func testPrivacyModePolicyReadsTheProjectSetting() throws {
        let suite = "design-tab-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        XCTAssertTrue(DesignStorage.mayPersist(project: "P", defaults: defaults))
        PrivacyModePrefs.set(.incognito, project: "P", defaults: defaults)
        XCTAssertFalse(DesignStorage.mayPersist(project: "P", defaults: defaults))
        PrivacyModePrefs.set(.strict, project: "P", defaults: defaults)
        XCTAssertFalse(DesignStorage.mayPersist(project: "P", defaults: defaults))
        XCTAssertTrue(DesignStorage.mayPersist(project: "Other", defaults: defaults))
    }

    // MARK: Corrupt and newer indexes

    func testCorruptDraftIndexIsQuarantinedAndReadsEmpty() throws {
        let store = DesignStorage.projectStore("Alpha", root: root)
        try FileManager.default.createDirectory(at: store.dir, withIntermediateDirectories: true)
        try Data("{not json".utf8).write(to: store.indexURL)
        XCTAssertNil(store.load())
        XCTAssertFalse(FileManager.default.fileExists(atPath: store.indexURL.path))
        XCTAssertEqual(try String(contentsOf: store.indexURL.appendingPathExtension("corrupt"), encoding: .utf8), "{not json")
    }

    func testCorruptLibraryIndexIsQuarantinedAndReadsEmpty() throws {
        let lib = DesignStorage.library(root: root)
        try FileManager.default.createDirectory(at: lib.dir, withIntermediateDirectories: true)
        try Data("garbage".utf8).write(to: lib.indexURL)
        XCTAssertEqual(lib.index().items.count, 0)
        XCTAssertTrue(FileManager.default.fileExists(atPath: lib.indexURL.appendingPathExtension("corrupt").path))
        if case .failure = lib.add(try image()) { XCTFail("a quarantined index must not block new adds") }
        XCTAssertEqual(lib.index().items.count, 1)
    }

    func testIndexFromANewerBuildIsNeverRewritten() throws {
        let store = DesignStorage.projectStore("Alpha", root: root)
        try FileManager.default.createDirectory(at: store.dir, withIntermediateDirectories: true)
        let future = Data(#"{"v":99,"note":"from the future","extra":1}"#.utf8)
        try future.write(to: store.indexURL)
        XCTAssertEqual(store.load()?.snapshot.note, "from the future", "unknown keys are ignored")
        var snap = DesignDraftSnapshot(note: "mine", diffBase: .reference, includeTokens: false,
                                       annotations: [], reference: nil, evidence: nil, previous: nil)
        snap.note = "mine"
        XCTAssertFalse(store.save(snap))
        XCTAssertEqual(try Data(contentsOf: store.indexURL), future)
    }

    // MARK: Library

    func testLibraryAddRemoveAndFileCapPrunesOldestFirst() throws {
        var lib = DesignStorage.library(root: root)
        lib.caps = DesignCaps(maxFiles: 3, maxBytes: 10_000_000, maxImageBytes: 5_000_000)
        var ids: [String] = []
        for n in 0..<5 {
            let result = lib.add(try image("img\(n).png", shade: CGFloat(n) / 10), now: Date(timeIntervalSince1970: Double(1000 + n)))
            ids.append(try result.get().id)
        }
        let names = lib.index().items.map(\.name)
        XCTAssertEqual(Set(names), ["img2.png", "img3.png", "img4.png"], "the two oldest were pruned")
        let onDisk = try FileManager.default.contentsOfDirectory(atPath: lib.dir.path).filter { $0.hasSuffix(".png") }
        XCTAssertEqual(onDisk.count, 3, "pruned files are deleted, not just unlisted")
        XCTAssertTrue(lib.remove(id: ids[4]))
        XCTAssertEqual(lib.index().items.count, 2)
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: lib.dir.path).filter { $0.hasSuffix(".png") }.count, 2)
        XCTAssertFalse(lib.remove(id: "nope"))
    }

    func testLibraryByteCapPrunesOldestAndRefusesAnOversizeImage() throws {
        let probe = try XCTUnwrap(DesignFiles.pngData(try image().thumbnail)).count
        var lib = DesignStorage.library(root: root)
        lib.caps = DesignCaps(maxFiles: 50, maxBytes: probe * 2 + probe / 2, maxImageBytes: probe * 4)
        for n in 0..<3 { _ = lib.add(try image("b\(n).png"), now: Date(timeIntervalSince1970: Double(n))) }
        XCTAssertEqual(lib.index().items.map(\.name).sorted(), ["b1.png", "b2.png"])
        lib.caps.maxImageBytes = 10
        XCTAssertEqual(lib.add(try image("big.png")), .failure(.tooLarge))
    }

    func testTokensAreStoredShownAndCapped() throws {
        let lib = DesignStorage.library(root: root)
        XCTAssertTrue(lib.setTokens(name: "tokens.json", text: "{\"color\":{\"brand\":\"green\"}}"))
        XCTAssertEqual(lib.tokensText()?.name, "tokens.json")
        XCTAssertTrue(lib.setTokens(name: "tokens.css", text: ":root{--brand:#2a6}"))
        XCTAssertEqual(lib.tokensText()?.text, ":root{--brand:#2a6}")
        let files = try FileManager.default.contentsOfDirectory(atPath: lib.dir.path).filter { $0.hasPrefix("tokens-") }
        XCTAssertEqual(files.count, 1, "replacing tokens removes the old file")
        XCTAssertFalse(lib.setTokens(name: "huge.css", text: String(repeating: "a", count: DesignCaps.tokensBytes + 1)))
        lib.removeTokens()
        XCTAssertNil(lib.tokensText())
    }

    func testHandoffIncludesTokensOnlyWhenGiven() throws {
        let note = "Fix it"
        let with = try XCTUnwrap(DesignHandoff.brief(note: note, annotations: [], images: [:], diff: nil,
                                                     tokens: ("t.css", ":root{--a:1}")))
        XCTAssertTrue(with.text.contains("Design tokens from the library (t.css)"))
        XCTAssertTrue(with.text.contains("--a:1"))
        let without = try XCTUnwrap(DesignHandoff.brief(note: note, annotations: [], images: [:], diff: nil))
        XCTAssertFalse(without.text.contains("Design tokens"))
    }

    // MARK: No IO in render

    func testViewBodiesDoNoFileIO() throws {
        let forbidden = ["FileManager", "contentsOf", "CGImageSourceCreateWithURL", "projectStore(", "DesignFiles."]
        let pane = try source("DesignPane.swift")
        let paneViews = String(pane[try XCTUnwrap(pane.range(of: "struct DesignPaneView: View")).lowerBound...])
        let tab = try source("DesignPaneTab.swift")
        let tabViews = String(tab[try XCTUnwrap(tab.range(of: "struct DesignReferencePickerView")).lowerBound...])
        for (name, text) in [("DesignPaneView", paneViews), ("picker and host", tabViews)] {
            for token in forbidden { XCTAssertFalse(text.contains(token), "\(name) must not use \(token)") }
        }
        // Disk work is reached only through detached tasks or the .task modifier.
        XCTAssertTrue(paneViews.contains(".task {"))
        XCTAssertTrue(paneViews.contains("await draft.loadSaved()"))
    }
}

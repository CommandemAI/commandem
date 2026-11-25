import XCTest
@testable import CommandemMenuBar

@MainActor
final class StorageSettingsTests: XCTestCase {
    private var support: URL!
    private var layout: StorageInventory.Layout { .init(supportDir: support) }

    override func setUp() {
        super.setUp()
        support = FileManager.default.temporaryDirectory.appendingPathComponent("storage-" + UUID().uuidString)
        try? FileManager.default.createDirectory(at: support, withIntermediateDirectories: true)
    }

    override func tearDown() {
        try? FileManager.default.removeItem(at: support)
        super.tearDown()
    }

    private func write(_ bytes: Int, to url: URL) throws {
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data(count: bytes).write(to: url)
    }

    private func draftFolder(_ key: String, project: String, bytes: Int) throws -> URL {
        let dir = layout.draftsRoot.appendingPathComponent(key)
        try write(bytes, to: dir.appendingPathComponent("a.png"))
        try Data(#"{"v":1,"project":"\#(project)"}"#.utf8).write(to: dir.appendingPathComponent("draft.json"))
        return dir
    }

    func testReportTotalsComeFromTheFixtureFolders() throws {
        _ = try draftFolder("alpha-1", project: "Alpha", bytes: 1000)
        _ = try draftFolder("beta-2", project: "Beta", bytes: 3000)
        try write(5000, to: layout.libraryRoot.appendingPathComponent("x.png"))
        try write(700, to: layout.previewsRoot.appendingPathComponent("p.thumb.png"))
        try write(300, to: layout.previewsRoot.appendingPathComponent("p.orig.png"))
        let report = StorageInventory.report(layout)
        let drafts = try XCTUnwrap(report.categories.first { $0.kind == .designDrafts })
        XCTAssertEqual(drafts.children.map(\.title), ["Alpha", "Beta"])
        let jsonBytes = Data(#"{"v":1,"project":"Alpha"}"#.utf8).count
        XCTAssertEqual(drafts.children[0].bytes, 1000 + jsonBytes)
        XCTAssertEqual(drafts.bytes, 4000 + jsonBytes + Data(#"{"v":1,"project":"Beta"}"#.utf8).count)
        XCTAssertEqual(report.categories.first { $0.kind == .library }?.bytes, 5000)
        let previews = try XCTUnwrap(report.categories.first { $0.kind == .chatPreviews })
        XCTAssertEqual(previews.bytes, 1000)
        XCTAssertEqual(previews.files, 2)
        XCTAssertEqual(report.totalBytes, drafts.bytes + 5000 + 1000)
        XCTAssertTrue(drafts.limits.contains("3 images"))
        XCTAssertTrue(previews.limits.contains("600 files"))
    }

    func testClearingOneProjectRemovesOnlyThatProject() throws {
        let alpha = try draftFolder("alpha-1", project: "Alpha", bytes: 10)
        let beta = try draftFolder("beta-2", project: "Beta", bytes: 10)
        try write(10, to: layout.libraryRoot.appendingPathComponent("x.png"))
        XCTAssertTrue(StorageInventory.clear(.designProject(key: "alpha-1"), layout: layout))
        XCTAssertFalse(FileManager.default.fileExists(atPath: alpha.path))
        XCTAssertTrue(FileManager.default.fileExists(atPath: beta.path))
        XCTAssertTrue(FileManager.default.fileExists(atPath: layout.libraryRoot.appendingPathComponent("x.png").path))
    }

    func testCategoryClearEmptiesTheFolderButKeepsIt() throws {
        try write(10, to: layout.libraryRoot.appendingPathComponent("x.png"))
        try write(10, to: layout.previewsRoot.appendingPathComponent("p.png"))
        _ = try draftFolder("alpha-1", project: "Alpha", bytes: 10)
        XCTAssertTrue(StorageInventory.clear(.library, layout: layout))
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: layout.libraryRoot.path), [])
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: layout.previewsRoot.path).count, 1,
                       "another category is untouched")
        XCTAssertTrue(StorageInventory.clear(.allDesignDrafts, layout: layout))
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: layout.draftsRoot.path), [])
    }

    func testClearRefusesPathsOutsideAndNeverFollowsSymlinks() throws {
        let outside = support.deletingLastPathComponent().appendingPathComponent("outside-" + UUID().uuidString)
        try write(500, to: outside.appendingPathComponent("keep.txt"))
        defer { try? FileManager.default.removeItem(at: outside) }
        try FileManager.default.createDirectory(at: layout.draftsRoot, withIntermediateDirectories: true)
        let link = layout.draftsRoot.appendingPathComponent("evil")
        try FileManager.default.createSymbolicLink(at: link, withDestinationURL: outside)
        let keep = outside.appendingPathComponent("keep.txt")

        XCTAssertFalse(StorageInventory.clear(.designProject(key: "../../outside"), layout: layout))
        XCTAssertFalse(StorageInventory.clear(.designProject(key: ".."), layout: layout))
        XCTAssertFalse(StorageInventory.clear(.designProject(key: "a/b"), layout: layout))
        XCTAssertFalse(StorageInventory.clear(.designProject(key: "evil"), layout: layout), "a symlinked folder is refused")
        XCTAssertTrue(FileManager.default.fileExists(atPath: keep.path))

        // A symlink inside a cleared category is unlinked, its target left alone.
        XCTAssertTrue(StorageInventory.clear(.allDesignDrafts, layout: layout))
        XCTAssertFalse(FileManager.default.fileExists(atPath: link.path))
        XCTAssertTrue(FileManager.default.fileExists(atPath: keep.path), "the target outside was not followed")

        // Measuring does not count through a symlink either.
        try FileManager.default.createDirectory(at: layout.libraryRoot, withIntermediateDirectories: true)
        try FileManager.default.createSymbolicLink(at: layout.libraryRoot.appendingPathComponent("l"), withDestinationURL: outside)
        XCTAssertEqual(StorageInventory.report(layout).categories.first { $0.kind == .library }?.bytes, 0)
    }

    func testConfirmationNamesWhatWillBeDeletedAndItsSize() throws {
        _ = try draftFolder("alpha-1", project: "Alpha", bytes: 2048)
        let model = StorageModel(previewReport: StorageInventory.report(layout))
        model.confirm(.designProject(key: "alpha-1"))
        let request = try XCTUnwrap(model.pending)
        XCTAssertTrue(request.title.contains("Alpha"))
        XCTAssertTrue(request.detail.contains("2 files") || request.detail.contains("file"))
        XCTAssertTrue(request.detail.contains("KB"))
        model.confirm(.library)
        XCTAssertTrue(try XCTUnwrap(model.pending).title.contains("reference library"))
        XCTAssertFalse(try XCTUnwrap(model.pending).detail.contains("\u{2014}"))
    }

    func testStorageViewDoesNoFileIO() throws {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/StorageSettings.swift")
        let text = try String(contentsOf: url, encoding: .utf8)
        let view = String(text[try XCTUnwrap(text.range(of: "struct StorageSettingsSection")).lowerBound...])
        for token in ["FileManager", "contentsOf", "lstat", "StorageInventory.report", "StorageInventory.clear"] {
            XCTAssertFalse(view.contains(token), "the view must not use \(token)")
        }
        XCTAssertTrue(view.contains(".task { await model.refresh() }"))
        let model = String(text[try XCTUnwrap(text.range(of: "final class StorageModel")).lowerBound..<(try XCTUnwrap(text.range(of: "struct StorageSettingsSection")).lowerBound)])
        XCTAssertTrue(model.contains("Task.detached { StorageInventory.report(layout) }"))
        XCTAssertTrue(model.contains("Task.detached { StorageInventory.clear(target, layout: layout) }"))
    }
}

import XCTest
@testable import CommandemMenuBar

/// The sidebar file tree's New File / New Folder / Rename / Move to Trash.
/// Every fixture lives in a private temp directory; nothing touches the real
/// support directory or a real project, and trashing is injected.
@MainActor
final class FileTreeActionTests: XCTestCase {
    private var base: URL!
    private var root: URL!
    private var outside: URL!

    override func setUpWithError() throws {
        base = FileManager.default.temporaryDirectory
            .appendingPathComponent("filetree-tests-" + UUID().uuidString)
        root = base.appendingPathComponent("project")
        outside = base.appendingPathComponent("outside")
        try FileManager.default.createDirectory(at: root.appendingPathComponent("src"), withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: outside, withIntermediateDirectories: true)
        try "a".write(to: root.appendingPathComponent("a.txt"), atomically: true, encoding: .utf8)
        try "b".write(to: root.appendingPathComponent("b.txt"), atomically: true, encoding: .utf8)
        try "x".write(to: root.appendingPathComponent("src/x.swift"), atomically: true, encoding: .utf8)
        try "secret".write(to: outside.appendingPathComponent("secret.txt"), atomically: true, encoding: .utf8)
    }

    override func tearDownWithError() throws {
        try? FileManager.default.removeItem(at: base)
    }

    private func target(_ rel: String, dir: Bool = false) -> FileTreeTarget {
        FileTreeTarget(root: root.path, relativePath: rel, isDirectory: dir)
    }

    private func exists(_ rel: String) -> Bool {
        FileManager.default.fileExists(atPath: root.appendingPathComponent(rel).path)
    }

    // MARK: name validation

    func testNameValidationRefusesEmptyDotOnlySeparatorsAndControlCharacters() {
        for bad in ["", "   ", ".", "..", "...", "a/b", "/abs", "a\\b".replacingOccurrences(of: "\\", with: "/"),
                    "x\u{0}y", "tab\tname", "line\nbreak"] {
            XCTAssertNotNil(FileTreeOps.validateName(bad), "must refuse \(bad.debugDescription)")
        }
        for good in ["a.txt", ".env", ".gitignore", "My File.md", "..hidden", "v1.2"] {
            XCTAssertNil(FileTreeOps.validateName(good), "must accept \(good.debugDescription)")
        }
    }

    func testCreateRefusesInvalidAndExistingNamesWithoutTouchingDisk() throws {
        let dir = target("src", dir: true)
        XCTAssertThrowsError(try FileTreeOps.create(in: dir, name: "..", directory: false))
        XCTAssertThrowsError(try FileTreeOps.create(in: dir, name: "../escape.txt", directory: false))
        XCTAssertThrowsError(try FileTreeOps.create(in: dir, name: "x.swift", directory: false)) { error in
            XCTAssertEqual(error as? FileTreeOps.Failure, .exists("x.swift"))
        }
        XCTAssertEqual(try String(contentsOf: root.appendingPathComponent("src/x.swift")), "x",
                       "an existing file is never overwritten")
        XCTAssertThrowsError(try FileTreeOps.create(in: target("src", dir: true), name: "x.swift", directory: true),
                             "a folder cannot take an existing file's name")
        XCTAssertFalse(exists("escape.txt"))
    }

    func testCreateInFolderAndInParentOfFile() throws {
        let inFolder = try FileTreeOps.create(in: target("src", dir: true), name: "new.swift", directory: false)
        XCTAssertEqual(inFolder, "src/new.swift")
        XCTAssertTrue(exists("src/new.swift"))
        let besideFile = try FileTreeOps.create(in: target("src/x.swift"), name: "Sub", directory: true)
        XCTAssertEqual(besideFile, "src/Sub")
        var isDir: ObjCBool = false
        XCTAssertTrue(FileManager.default.fileExists(atPath: root.appendingPathComponent("src/Sub").path, isDirectory: &isDir))
        XCTAssertTrue(isDir.boolValue)
        let atRoot = try FileTreeOps.create(in: target("a.txt"), name: "c.txt", directory: false)
        XCTAssertEqual(atRoot, "c.txt", "a root-level file's parent is the project root")
        XCTAssertTrue(exists("c.txt"))
    }

    func testRenameRefusesExistingAndInvalidNamesAndMovesOnSuccess() throws {
        XCTAssertThrowsError(try FileTreeOps.rename(target("a.txt"), to: "b.txt"))
        XCTAssertThrowsError(try FileTreeOps.rename(target("a.txt"), to: "sub/a.txt"))
        XCTAssertThrowsError(try FileTreeOps.rename(target("a.txt"), to: ".."))
        XCTAssertThrowsError(try FileTreeOps.rename(target("a.txt"), to: "a.txt"))
        XCTAssertEqual(try String(contentsOf: root.appendingPathComponent("b.txt")), "b")
        let new = try FileTreeOps.rename(target("src/x.swift"), to: "y.swift")
        XCTAssertEqual(new, "src/y.swift")
        XCTAssertFalse(exists("src/x.swift"))
        XCTAssertTrue(exists("src/y.swift"))
    }

    // MARK: root escape

    func testRootEscapeIsRefusedForDotDotAbsoluteAndSymlinkedParents() throws {
        XCTAssertThrowsError(try FileTreeOps.create(in: target("../outside", dir: true), name: "n.txt", directory: false)) {
            XCTAssertEqual($0 as? FileTreeOps.Failure, .outsideRoot)
        }
        XCTAssertThrowsError(try FileTreeOps.rename(target("../outside/secret.txt"), to: "moved.txt"))
        XCTAssertThrowsError(try FileTreeOps.trash(target("../outside/secret.txt"), using: { _ in XCTFail("must not trash") }))

        try FileManager.default.createSymbolicLink(at: root.appendingPathComponent("link"),
                                                   withDestinationURL: outside)
        XCTAssertThrowsError(try FileTreeOps.create(in: target("link", dir: true), name: "n.txt", directory: false)) {
            XCTAssertEqual($0 as? FileTreeOps.Failure, .outsideRoot)
        }
        XCTAssertThrowsError(try FileTreeOps.rename(target("link/secret.txt"), to: "moved.txt")) {
            XCTAssertEqual($0 as? FileTreeOps.Failure, .outsideRoot)
        }
        XCTAssertThrowsError(try FileTreeOps.trash(target("link/secret.txt"), using: { _ in XCTFail("must not trash") }))
        XCTAssertTrue(FileManager.default.fileExists(atPath: outside.appendingPathComponent("secret.txt").path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: outside.appendingPathComponent("n.txt").path))
    }

    func testTrashingTheProjectRootItselfIsRefused() {
        XCTAssertThrowsError(try FileTreeOps.trash(target("", dir: true), using: { _ in XCTFail("must not trash") }))
        XCTAssertThrowsError(try FileTreeOps.rename(target("", dir: true), to: "other"))
    }

    func testRenamingASymlinkActs_OnTheLinkNotItsTarget() throws {
        try FileManager.default.createSymbolicLink(at: root.appendingPathComponent("ln"), withDestinationURL: outside)
        let new = try FileTreeOps.rename(target("ln"), to: "ln2")
        XCTAssertEqual(new, "ln2")
        XCTAssertTrue(FileManager.default.fileExists(atPath: outside.appendingPathComponent("secret.txt").path))
    }

    // MARK: captured target (the model)

    private func model(trashed: @escaping (URL) -> Void = { _ in }) -> (FileTreeActionModel, () -> [FileTreeActionModel.Outcome]) {
        let m = FileTreeActionModel()
        m.trasher = { trashed($0) }
        var outcomes: [FileTreeActionModel.Outcome] = []
        m.onOutcome = { outcomes.append($0) }
        return (m, { outcomes })
    }

    func testRenameActsOnTheCapturedTargetEvenIfSelectionMovesBeforeCommit() async throws {
        let (m, outcomes) = model()
        m.selection = "a.txt"
        m.begin(.rename, target: target("a.txt"))
        m.selection = "b.txt" // the owner clicks another row while the name field is open
        let result = await m.commit(name: "renamed.txt").value
        XCTAssertEqual(result, .renamed(old: "a.txt", new: "renamed.txt"))
        XCTAssertTrue(exists("renamed.txt"))
        XCTAssertTrue(exists("b.txt"), "the newly selected row is untouched")
        XCTAssertFalse(exists("a.txt"))
        XCTAssertEqual(outcomes(), [.renamed(old: "a.txt", new: "renamed.txt")])
    }

    func testRenameKeepsSelectionOnTheRenamedItem() async throws {
        let (m, _) = model()
        m.selection = "a.txt"
        m.begin(.rename, target: target("a.txt"))
        _ = await m.commit(name: "renamed.txt").value
        XCTAssertEqual(m.selection, "renamed.txt")
    }

    func testRenameLeavesAnUnrelatedSelectionAlone() async throws {
        let (m, _) = model()
        m.selection = "b.txt"
        m.begin(.rename, target: target("a.txt"))
        _ = await m.commit(name: "renamed.txt").value
        XCTAssertEqual(m.selection, "b.txt", "only a selection ON the renamed item follows it")
    }

    func testTrashActsOnlyOnTheCapturedPathEvenIfSelectionMovesBeforeConfirm() async throws {
        var trashed: [String] = []
        let (m, outcomes) = model(trashed: { trashed.append($0.lastPathComponent) })
        m.selection = "a.txt"
        m.begin(.trash, target: target("a.txt"))
        XCTAssertEqual(m.trashPrompt, root.path + "/a.txt", "the confirmation names the exact captured path")
        m.selection = "b.txt" // changes between the click and the confirmation
        XCTAssertEqual(m.trashPrompt, root.path + "/a.txt", "the prompt does not follow the selection")
        let result = await m.confirmTrash().value
        XCTAssertEqual(result, .trashed("a.txt"))
        XCTAssertEqual(trashed, ["a.txt"])
        XCTAssertEqual(outcomes(), [.trashed("a.txt")])
    }

    func testTrashNeverRemovesPermanentlyAndCancelDoesNothing() async throws {
        var trashed: [URL] = []
        let (m, _) = model(trashed: { trashed.append($0) })
        m.begin(.trash, target: target("a.txt"))
        m.cancel()
        let none = await m.confirmTrash().value
        XCTAssertNil(none, "confirm with nothing pending acts on nothing")
        XCTAssertTrue(trashed.isEmpty)
        XCTAssertTrue(exists("a.txt"))
        // The injected trasher is the only removal path: a no-op trasher leaves the file.
        m.begin(.trash, target: target("a.txt"))
        _ = await m.confirmTrash().value
        XCTAssertTrue(exists("a.txt"), "the operation never falls back to removeItem")
        XCTAssertEqual(trashed.count, 1)
    }

    func testCreateOutcomeReportsTheNewPathAndFailureKeepsTheFieldOpen() async throws {
        let (m, _) = model()
        m.begin(.newFile, target: target("src", dir: true))
        let bad = await m.commit(name: "x.swift").value
        XCTAssertNil(bad)
        XCTAssertNotNil(m.error)
        XCTAssertNotNil(m.pending, "a refused name keeps the field open so it can be corrected")
        let ok = await m.commit(name: "fresh.swift").value
        XCTAssertEqual(ok, .created("src/fresh.swift", isDirectory: false))
        XCTAssertNil(m.pending)
        XCTAssertNil(m.error)
    }

    func testTwoBeginsKeepOnlyTheLatestCapturedTarget() async throws {
        let (m, _) = model()
        m.begin(.rename, target: target("a.txt"))
        m.begin(.rename, target: target("b.txt"))
        _ = await m.commit(name: "z.txt").value
        XCTAssertTrue(exists("a.txt"))
        XCTAssertTrue(exists("z.txt"))
        XCTAssertFalse(exists("b.txt"))
    }

    // MARK: menu

    func testSidebarMenuGainsTheFourEditsAfterTheLegacyThreeAndFilesDoesNot() {
        func titles(_ s: FileContextMenu.Surface) -> [String] {
            FileContextMenu.entries(for: s) { _ in }.compactMap {
                if case .action(let a) = $0 { return a.title } else { return nil }
            }
        }
        XCTAssertEqual(titles(.sidebar), ["Open in VS Code", "Reveal in Finder", "Copy Path",
                                          "New File", "New Folder", "Rename", "Move to Trash"])
        XCTAssertEqual(titles(.files), ["Open in VS Code", "Reveal in Finder", "Copy Path"])
    }
}

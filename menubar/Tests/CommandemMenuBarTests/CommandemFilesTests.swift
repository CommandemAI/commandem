import XCTest
@testable import CommandemMenuBar

final class CommandemFilesTests: XCTestCase {

    func testBuildTreeSingleFile() {
        let tree = buildTree(name: "proj", files: ["README.md"], status: [:])
        XCTAssertEqual(tree.name, "proj")
        XCTAssertTrue(tree.isDirectory)
        XCTAssertEqual(tree.children?.count, 1)
        let child = tree.children!.first!
        XCTAssertEqual(child.name, "README.md")
        XCTAssertFalse(child.isDirectory)
        XCTAssertEqual(child.relativePath, "README.md")
    }

    func testBuildTreeNestedDirectories() {
        let files = ["src/main.go", "src/util/helpers.go", "README.md"]
        let tree = buildTree(name: "proj", files: files, status: [:])
        // Root children: README.md + src/ (directories sort before files)
        XCTAssertEqual(tree.children?.count, 2)
        let src = tree.children!.first!
        XCTAssertEqual(src.name, "src")
        XCTAssertTrue(src.isDirectory)
        XCTAssertEqual(src.children?.count, 2) // util/ + main.go
        let util = src.children!.first!
        XCTAssertEqual(util.name, "util")
        XCTAssertTrue(util.isDirectory)
        XCTAssertEqual(util.children?.count, 1)
        XCTAssertEqual(util.children!.first!.name, "helpers.go")
    }

    func testBuildTreeDirectoriesSortBeforeFiles() {
        let files = ["b.txt", "a/c.txt", "a.txt"]
        let tree = buildTree(name: "root", files: files, status: [:])
        let names = tree.children!.map(\.name)
        // Directory "a" sorts before files "a.txt" and "b.txt"
        XCTAssertEqual(names, ["a", "a.txt", "b.txt"])
    }

    func testBuildTreeCaseInsensitiveSort() {
        let files = ["Zebra.txt", "alpha.txt", "Beta.txt"]
        let tree = buildTree(name: "root", files: files, status: [:])
        let names = tree.children!.map(\.name)
        XCTAssertEqual(names, ["alpha.txt", "Beta.txt", "Zebra.txt"])
    }

    // MARK: - Size / date sorting (the Files-pane sort feature)

    func testSortBySizeOrdersFilesLargestFirst() {
        let files = ["a.txt", "b.txt", "c.txt"]
        let meta: [String: (size: Int, modified: Date?)] = [
            "a.txt": (10, nil), "b.txt": (300, nil), "c.txt": (50, nil)]
        let tree = buildTree(name: "p", files: files, status: [:], meta: meta, sort: .size)
        XCTAssertEqual(tree.children!.map(\.name), ["b.txt", "c.txt", "a.txt"],
                       "size sort lists largest first")
    }

    func testDirectorySizeSumsDescendants() {
        let files = ["src/a.txt", "src/b.txt", "top.txt"]
        let meta: [String: (size: Int, modified: Date?)] = [
            "src/a.txt": (100, nil), "src/b.txt": (25, nil), "top.txt": (5, nil)]
        let tree = buildTree(name: "p", files: files, status: [:], meta: meta, sort: .size)
        let src = tree.children!.first { $0.isDirectory && $0.name == "src" }
        XCTAssertEqual(src?.byteSize, 125, "a directory's size is the sum of its files")
        // Folders still precede files even under a size sort.
        XCTAssertEqual(tree.children!.map(\.name), ["src", "top.txt"])
    }

    func testNameSortSkipsMetadataAndStaysAlphabetical() {
        // The default (fast) path gathers no sizes: byteSize stays 0.
        let tree = buildTree(name: "p", files: ["b.txt", "a.txt"], status: [:])
        XCTAssertEqual(tree.children!.map(\.name), ["a.txt", "b.txt"])
        XCTAssertEqual(tree.children!.first!.byteSize, 0,
                       "name sort must not have paid for a stat pass")
        XCTAssertFalse(tree.hasGatheredSizes)
    }

    func testSortByModifiedOrdersNewestFirst() {
        let old = Date(timeIntervalSince1970: 1_000)
        let new = Date(timeIntervalSince1970: 2_000)
        let files = ["old.txt", "new.txt"]
        let meta: [String: (size: Int, modified: Date?)] = [
            "old.txt": (1, old), "new.txt": (1, new)]
        let tree = buildTree(name: "p", files: files, status: [:], meta: meta, sort: .modified)
        XCTAssertEqual(tree.children!.map(\.name), ["new.txt", "old.txt"],
                       "date sort lists newest first")
    }

    func testBuildTreeGitStatusPropagates() {
        let files = ["main.go", "util.go"]
        let status = ["main.go": "M", "util.go": "?"]
        let tree = buildTree(name: "proj", files: files, status: status)
        let main = tree.children!.first { $0.name == "main.go" }!
        let util = tree.children!.first { $0.name == "util.go" }!
        XCTAssertEqual(main.gitStatus, "M")
        XCTAssertEqual(util.gitStatus, "?")
    }

    func testBuildTreeEmptyFiles() {
        let tree = buildTree(name: "proj", files: [], status: [:])
        XCTAssertEqual(tree.name, "proj")
        XCTAssertTrue(tree.isDirectory)
        XCTAssertEqual(tree.children?.count, 0)
    }

    func testBuildTreeDedupDirectories() {
        let files = ["src/a.go", "src/b.go"]
        let tree = buildTree(name: "proj", files: files, status: [:])
        XCTAssertEqual(tree.children?.count, 1)
        let src = tree.children!.first!
        XCTAssertEqual(src.name, "src")
        XCTAssertEqual(src.children?.count, 2)
    }

    func testFileNodeIconExtensions() {
        let swift = FileNode(name: "app.swift", isDirectory: false,
                             relativePath: "app.swift")
        XCTAssertEqual(swift.icon, "swift")

        let go = FileNode(name: "main.go", isDirectory: false,
                          relativePath: "main.go")
        XCTAssertEqual(go.icon, "chevron.left.forwardslash.chevron.right")

        let dir = FileNode(name: "src", isDirectory: true,
                           relativePath: "src", children: [])
        XCTAssertEqual(dir.icon, "folder.fill")

        let unknown = FileNode(name: "data.bin", isDirectory: false,
                               relativePath: "data.bin")
        XCTAssertEqual(unknown.icon, "doc")
    }

    func testFileNodeStatusColors() {
        let modified = FileNode(name: "a.go", isDirectory: false,
                                relativePath: "a.go", gitStatus: "M")
        XCTAssertNotNil(modified.statusColor)

        let added = FileNode(name: "b.go", isDirectory: false,
                             relativePath: "b.go", gitStatus: "?")
        XCTAssertNotNil(added.statusColor)

        let clean = FileNode(name: "c.go", isDirectory: false,
                             relativePath: "c.go")
        XCTAssertNil(clean.statusColor)
    }
}

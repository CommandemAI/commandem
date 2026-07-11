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

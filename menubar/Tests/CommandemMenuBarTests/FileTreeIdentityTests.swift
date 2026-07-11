import XCTest
@testable import CommandemMenuBar

// Regression tests for the Files-tab tree collapsing during a live chat.
final class FileTreeIdentityTests: XCTestCase {

    private func allIds(_ node: FileNode) -> [String] {
        var out = [node.id]
        for c in node.children ?? [] { out += allIds(c) }
        return out
    }

    // FileNode.id must be STABLE across rebuilds (it is the relativePath, not a
    // per-build UUID). The tree rebuilds on every FSEvents change -- constant
    // during a chat as the agent touches files -- and a fresh UUID each rebuild
    // made expandedDirs (keyed on the id) stop matching, collapsing every dir.
    func testFileNodeIdStableAcrossRebuilds() {
        let files = ["a/b/c.txt", "a/d.txt", "x/b/y.txt"]
        let t1 = buildTree(name: "root", files: files, status: [:])
        let t2 = buildTree(name: "root", files: files, status: [:])
        XCTAssertEqual(allIds(t1), allIds(t2), "ids must be identical across two builds of the same tree")
    }

    // A directory's id is its FULL path, so two same-named dirs under different
    // parents ("a/b" and "x/b") don't collide and toggle together.
    func testSameNamedDirsDoNotCollide() {
        let t = buildTree(name: "root", files: ["a/b/c.txt", "x/b/y.txt"], status: [:])
        let ids = allIds(t)
        XCTAssertTrue(ids.contains("a/b"), "expected full-path dir id a/b, got \(ids)")
        XCTAssertTrue(ids.contains("x/b"), "expected full-path dir id x/b, got \(ids)")
        XCTAssertEqual(Set(ids).count, ids.count, "all node ids must be unique (no collisions): \(ids)")
    }
}

// Regression tests for the chat zoom percentage control.
final class ChatZoomPrefsTests: XCTestCase {

    func testPercentMapping() {
        XCTAssertEqual(ChatAppearancePrefs.percent("100"), 100)
        XCTAssertEqual(ChatAppearancePrefs.percent("150"), 150)
        XCTAssertEqual(ChatAppearancePrefs.percent("80"), 80)
        // Legacy qualitative values still resolve to sensible percentages.
        XCTAssertEqual(ChatAppearancePrefs.percent("Medium"), 100)
        XCTAssertEqual(ChatAppearancePrefs.percent("Small"), 90)
        XCTAssertEqual(ChatAppearancePrefs.percent("Large"), 120)
        // Unparseable -> 100% default.
        XCTAssertEqual(ChatAppearancePrefs.percent("garbage"), 100)
    }

    func testSizeDerivesFromPercent() {
        XCTAssertEqual(ChatAppearancePrefs.size("100"), 14, accuracy: 0.01) // base
        XCTAssertEqual(ChatAppearancePrefs.size("150"), 21, accuracy: 0.01)
        XCTAssertEqual(ChatAppearancePrefs.size("Medium"), 14, accuracy: 0.01)
    }
}

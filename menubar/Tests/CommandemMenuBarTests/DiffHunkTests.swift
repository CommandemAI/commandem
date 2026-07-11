import XCTest
@testable import CommandemMenuBar

@MainActor
final class DiffHunkTests: XCTestCase {
    private let sample = """
    diff --git a/foo.txt b/foo.txt
    index 1111111..2222222 100644
    --- a/foo.txt
    +++ b/foo.txt
    @@ -1,3 +1,4 @@
     line1
    +added
     line2
     line3
    @@ -10,2 +11,2 @@
    -old
    +new
    diff --git a/bar.go b/bar.go
    index 3333333..4444444 100644
    --- a/bar.go
    +++ b/bar.go
    @@ -5,1 +5,1 @@
    -x := 1
    +x := 2
    """

    func testParsesEveryHunk() {
        let d = CommandemDiff()
        let hunks = d.parseHunks(from: sample)
        XCTAssertEqual(hunks.count, 3, "two foo hunks + one bar hunk")
        XCTAssertEqual(hunks[0].filePath, "foo.txt")
        XCTAssertEqual(hunks[2].filePath, "bar.go")
    }

    func testEachHunkPatchIsSelfContainedAndIsolated() {
        let d = CommandemDiff()
        let hunks = d.parseHunks(from: sample)

        // Each hunk's patch carries its own file header + exactly its own hunk.
        let h0 = hunks[0].patch
        XCTAssertTrue(h0.contains("diff --git a/foo.txt b/foo.txt"))
        XCTAssertTrue(h0.contains("--- a/foo.txt"))
        XCTAssertTrue(h0.contains("@@ -1,3 +1,4 @@"))
        XCTAssertTrue(h0.contains("+added"))
        // ...but NOT the sibling hunk's content (isolation is the whole point).
        XCTAssertFalse(h0.contains("+new"))
        XCTAssertFalse(h0.contains("bar.go"))

        // The bar hunk carries the bar file header, not foo's.
        let h2 = hunks[2].patch
        XCTAssertTrue(h2.contains("diff --git a/bar.go b/bar.go"))
        XCTAssertTrue(h2.contains("+x := 2"))
        XCTAssertFalse(h2.contains("foo.txt"))
    }

    func testSummaryCountsAddsAndDeletes() {
        let d = CommandemDiff()
        let hunks = d.parseHunks(from: sample)
        XCTAssertEqual(hunks[0].summary, "+1 -0")  // one +added
        XCTAssertEqual(hunks[1].summary, "+1 -1")  // -old +new
    }

    func testBothModeYieldsNoHunks() {
        let d = CommandemDiff()
        d.mode = .both
        XCTAssertTrue(d.parseHunks(from: sample).isEmpty)
    }

    // Redacted and raw diffs parse to the same structure (index-aligned), which
    // is what lets the view show the masked hunk but stage the raw one.
    func testRedactionPreservesHunkStructure() {
        let d = CommandemDiff()
        let redacted = sample.replacingOccurrences(of: "x := 1", with: "[redacted:assignment]")
        let raw = d.parseHunks(from: sample)
        let disp = d.parseHunks(from: redacted)
        XCTAssertEqual(raw.count, disp.count)
        for (r, s) in zip(raw, disp) {
            XCTAssertEqual(r.header, s.header)
            XCTAssertEqual(r.filePath, s.filePath)
        }
    }
}

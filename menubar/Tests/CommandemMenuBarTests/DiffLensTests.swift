import XCTest
@testable import CommandemMenuBar

/// The intent-group lens: clicking a group filters the raw diff to its files.
/// The slicer is pure, so these pin the behavior a view cannot verify --
/// especially the honest-failure cases, since the file paths come from a MODEL
/// and can name something that is not in the diff.
final class DiffLensTests: XCTestCase {

    private let sample = """
    diff --git a/internal/agents/chat.go b/internal/agents/chat.go
    index 111..222 100644
    --- a/internal/agents/chat.go
    +++ b/internal/agents/chat.go
    @@ -1,3 +1,4 @@
     package agents
    +// added
    diff --git a/cmd/commandem/usage.go b/cmd/commandem/usage.go
    index 333..444 100644
    --- a/cmd/commandem/usage.go
    +++ b/cmd/commandem/usage.go
    @@ -10,2 +10,3 @@
     func usage() {}
    +// also added
    diff --git a/README.md b/README.md
    index 555..666 100644
    --- a/README.md
    +++ b/README.md
    @@ -1 +1,2 @@
     # Commandem
    +docs
    """

    func testSplitsIntoOneSectionPerFile() {
        let secs = DiffLens.sections(sample)
        XCTAssertEqual(secs.map(\.path),
                       ["internal/agents/chat.go", "cmd/commandem/usage.go", "README.md"])
        // Each section must remain a VALID standalone diff -- it is fed to the
        // same renderer as the whole thing.
        XCTAssertTrue(secs[0].text.hasPrefix("diff --git "))
        XCTAssertTrue(secs[0].text.contains("+// added"))
        XCTAssertFalse(secs[0].text.contains("usage.go"), "section bled into the next file")
    }

    func testSliceKeepsOnlyTheGroupsFiles() {
        let s = DiffLens.slice(sample, toFiles: ["internal/agents/chat.go", "README.md"])
        XCTAssertEqual(s.matchedFiles, ["internal/agents/chat.go", "README.md"])
        XCTAssertEqual(s.totalFiles, 3)
        XCTAssertTrue(s.unmatched.isEmpty)
        XCTAssertTrue(s.diff.contains("+// added"))
        XCTAssertTrue(s.diff.contains("+docs"))
        XCTAssertFalse(s.diff.contains("usage.go"), "kept a file outside the group")
    }

    /// A model does not reliably echo the full repo-relative path, so the
    /// matcher widens: exact, then a path-boundary suffix, then basename.
    func testMatchesTolerateShortenedPaths() {
        XCTAssertTrue(DiffLens.matches(diffPath: "internal/agents/chat.go",
                                       claimed: "internal/agents/chat.go"))
        XCTAssertTrue(DiffLens.matches(diffPath: "internal/agents/chat.go",
                                       claimed: "agents/chat.go"))
        XCTAssertTrue(DiffLens.matches(diffPath: "internal/agents/chat.go", claimed: "chat.go"))
        XCTAssertTrue(DiffLens.matches(diffPath: "internal/agents/chat.go",
                                       claimed: "`internal/agents/chat.go`"))
        // But a boundary-less suffix must NOT match, or "at.go" would pull in
        // chat.go and the lens would show files the group never named.
        XCTAssertFalse(DiffLens.matches(diffPath: "internal/agents/chat.go", claimed: "at.go"))
        XCTAssertFalse(DiffLens.matches(diffPath: "internal/agents/chat.go", claimed: "usage.go"))
        XCTAssertFalse(DiffLens.matches(diffPath: "internal/agents/chat.go", claimed: ""))
    }

    /// THE HONESTY CASE. The paths are model output, so a group can name a file
    /// that is not in the diff. The slice must SAY SO rather than quietly
    /// showing less than the group claimed.
    func testUnmatchedClaimsAreReportedNotSwallowed() {
        let s = DiffLens.slice(sample, toFiles: ["README.md", "does/not/exist.go"])
        XCTAssertEqual(s.matchedFiles, ["README.md"])
        XCTAssertEqual(s.unmatched, ["does/not/exist.go"])
        let banner = DiffLens.banner(intent: "Docs", slice: s)
        XCTAssertTrue(banner.contains("1 of 3 files"), banner)
        XCTAssertTrue(banner.contains("does/not/exist.go"),
                      "a claim that resolved to nothing must be surfaced: \(banner)")
    }

    /// A group whose files match NOTHING must not render as a blank pane with
    /// no explanation -- the banner still names the denominator and the misses.
    func testAGroupThatMatchesNothingStillExplainsItself() {
        let s = DiffLens.slice(sample, toFiles: ["ghost.swift"])
        XCTAssertTrue(s.diff.isEmpty)
        XCTAssertEqual(s.unmatched, ["ghost.swift"])
        XCTAssertTrue(DiffLens.banner(intent: "Ghost", slice: s).contains("0 of 3 files"))
    }

    /// Clearing the lens is the same call with no files -- one code path, not a
    /// branch the caller has to remember.
    func testEmptyFilesMeansNoLens() {
        let s = DiffLens.slice(sample, toFiles: [])
        XCTAssertEqual(s.diff, sample)
        XCTAssertEqual(s.totalFiles, 3)
        XCTAssertTrue(s.unmatched.isEmpty)
    }

    func testEmptyDiffDoesNotCrashOrInventFiles() {
        let s = DiffLens.slice("", toFiles: ["a.go"])
        XCTAssertEqual(s.totalFiles, 0)
        XCTAssertTrue(s.diff.isEmpty)
        XCTAssertEqual(s.unmatched, ["a.go"])
    }
}

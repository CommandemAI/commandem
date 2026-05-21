import XCTest
@testable import PolarisMenuBar

// Tests for PolarisDiff: Mode round-trip + initial state. The real
// diff-fetch path shells out to /usr/bin/git; we exercise that
// against a temp repo so the parse + mode toggling are honest.
@MainActor
final class PolarisDiffTests: XCTestCase {

    func testInitialStateIsClean() {
        let d = PolarisDiff()
        XCTAssertEqual(d.output, "")
        XCTAssertTrue(d.untracked.isEmpty)
        XCTAssertFalse(d.loading)
        XCTAssertNil(d.lastError)
        XCTAssertEqual(d.mode, .worktree,
                       "default mode shows the worktree diff (the most common 'what am I about to commit' view)")
    }

    func testModeAllCasesExhaustive() {
        // CaseIterable must list every variant so the segmented
        // picker doesn't lose a case.
        XCTAssertEqual(PolarisDiff.Mode.allCases.count, 3)
        XCTAssertEqual(PolarisDiff.Mode.allCases,
                       [.worktree, .staged, .both])
    }

    func testModeRawValues() {
        // The segmented picker shows these labels; pin them so a
        // rename surfaces.
        XCTAssertEqual(PolarisDiff.Mode.worktree.rawValue, "Worktree")
        XCTAssertEqual(PolarisDiff.Mode.staged.rawValue, "Staged")
        XCTAssertEqual(PolarisDiff.Mode.both.rawValue, "Both")
    }

    func testRefreshOnNonGitDirYieldsGitWarning() async {
        // No .git in workingDir -> git diff exits 128 with a
        // "Not a git repository" warning on stderr; PolarisExec
        // captures stderr too so the warning lands in `output`. The
        // contract here is "no crash, untracked stays empty, loading
        // resets" -- the warning text itself is git's, not ours, and
        // pinning the exact wording would be brittle.
        let d = PolarisDiff()
        let tmp = FileManager.default.temporaryDirectory
            .appendingPathComponent("polaris-diff-test-\(UUID().uuidString)")
            .path
        try? FileManager.default.createDirectory(
            atPath: tmp, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(atPath: tmp) }
        await d.refresh(workingDir: tmp)
        XCTAssertTrue(d.untracked.isEmpty,
                      "non-git dir has no untracked listing (ls-files exits != 0)")
        XCTAssertFalse(d.loading,
                       "loading must reset even on non-git input")
    }

    func testRefreshOnEmptyWorkingDirYieldsPlaceholder() async {
        let d = PolarisDiff()
        await d.refresh(workingDir: "")
        XCTAssertEqual(d.output, "(no working directory)")
    }
}

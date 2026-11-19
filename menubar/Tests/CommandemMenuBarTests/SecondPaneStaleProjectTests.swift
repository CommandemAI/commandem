import XCTest
@testable import CommandemMenuBar

/// Mission 800, t-3678bba0: "second pane sticks on the wrong project"
/// (reported 2026-08-12 and again 2026-10-11, the latter owner-fixed with a
/// presentation-only pin indicator, commit 0d6c88b05 -- "not live-reproduced
/// against the owner's actual stuck session").
///
/// Auditing `secondaryPane(_:)` against `primaryPane`'s equivalent switch
/// found the real gap: `primaryPane` falls back to `noProjectPlaceholder`
/// when `selection` names a project no longer in `model.projects`, but the
/// second pane's `.project` case had NO else branch at all -- a pinned or
/// followed pane whose project was removed from the registry rendered as a
/// silent EMPTY GAP in the split. Nothing on screen said the project was
/// gone, which is indistinguishable from "the pane is stuck": the one data
/// point in the owner's own report that could not be explained by the known
/// pin/follow logic (already covered by SecondPaneFollowTests,
/// SecondaryPaneRestoreDecisionTests and PaneKeyNamesTests, all of which
/// pass today).
///
/// `secondPaneMissingProjectName` is the pure detection half; the view wires
/// a visible placeholder (secondPaneMissingPlaceholder) to it. These tests
/// pin the detection so switching projects or (un)pinning can never again
/// leave the second pane silently bound to a project that no longer exists.
final class SecondPaneStaleProjectTests: XCTestCase {
    private func project(_ name: String) -> CommandemProject {
        let obj: [String: Any] = ["name": name, "working_dir": "/tmp/\(name)",
                                  "check_ok": true, "bucket": "active"]
        let data = try! JSONSerialization.data(withJSONObject: obj)
        return try! JSONDecoder().decode(CommandemProject.self, from: data)
    }

    // MARK: secondPaneMissingProjectName

    func testMissingWhenProjectIsGoneFromTheRoster() {
        let projects = [project("alpha"), project("beta")]
        XCTAssertEqual(CommandemWindowView.secondPaneMissingProjectName(
            content: .project("gamma"), projects: projects), "gamma",
            "a pinned project absent from the live roster must be reported, "
            + "not silently rendered as nothing")
    }

    func testNotMissingWhenProjectStillResolves() {
        let projects = [project("alpha"), project("beta")]
        XCTAssertNil(CommandemWindowView.secondPaneMissingProjectName(
            content: .project("alpha"), projects: projects),
            "a project that still exists must never show the removed placeholder")
    }

    func testNonProjectContentIsNeverMissing() {
        let projects = [project("alpha")]
        XCTAssertNil(CommandemWindowView.secondPaneMissingProjectName(
            content: .image(URL(fileURLWithPath: "/tmp/x.png")), projects: projects),
            "an image/file preview pane has no project binding to go stale")
        XCTAssertNil(CommandemWindowView.secondPaneMissingProjectName(
            content: .file("alpha", "x.swift"), projects: projects))
        XCTAssertNil(CommandemWindowView.secondPaneMissingProjectName(
            content: nil, projects: projects), "no second-pane content at all is not a stale binding")
    }

    /// The exact field scenario: a pane is pinned (or following) to a
    /// project, that project is REMOVED mid-session (the registry shrinks on
    /// the next snapshot), and the binding is never re-pointed by the user.
    /// Before the fix, this state was invisible; now it must be detected on
    /// every tick that re-evaluates the roster, with no special-casing for
    /// whether the pane was pinned or following when it happened.
    func testRemovalMidSessionIsDetectedRegardlessOfPinState() {
        var roster = [project("alpha"), project("demo-capstone")]
        // Pinned (explicit cross-project pin, as in the owner's 10/11 report).
        XCTAssertNil(CommandemWindowView.secondPaneMissingProjectName(
            content: .project("demo-capstone"), projects: roster))
        roster.removeAll { $0.name == "demo-capstone" }
        XCTAssertEqual(CommandemWindowView.secondPaneMissingProjectName(
            content: .project("demo-capstone"), projects: roster), "demo-capstone",
            "removing the pinned project mid-session must surface, not silently blank, the pane")
    }

    /// A rename (remove + re-add under a new name, the common on-disk-rename
    /// path per CLAUDE.md's "Renaming a project folder" directive) must also
    /// read as missing under the OLD name -- the binding names a project, not
    /// a working directory, so it cannot resolve to the renamed entry.
    func testRenameLeavesTheOldNameMissing() {
        let before = [project("old-name")]
        let after = [project("new-name")]
        XCTAssertNil(CommandemWindowView.secondPaneMissingProjectName(
            content: .project("old-name"), projects: before))
        XCTAssertEqual(CommandemWindowView.secondPaneMissingProjectName(
            content: .project("old-name"), projects: after), "old-name")
    }

    // MARK: composed with the existing pin/follow contract

    /// The follow decision and the missing-project detection are independent
    /// axes (one governs WHICH project the pane targets on a switch, the
    /// other whether that TARGET still resolves) -- so a followed pane that
    /// just re-pointed to a since-removed destination project must ALSO be
    /// caught, exactly as a pinned one is. Composes
    /// `CommandemWindowView.secondPaneShouldFollow` (SecondPaneFollowTests'
    /// subject) with the detection above to prove the two surfaces agree.
    func testFollowedPaneLandingOnARemovedDestinationIsDetected() {
        let shouldFollow = CommandemWindowView.secondPaneShouldFollow(
            follows: true, sel: "beta", lastProject: "alpha", pinned: "alpha")
        XCTAssertTrue(shouldFollow, "sanity: this is the documented follow case")
        // The companion followed from alpha to beta, but beta was removed in
        // the same tick (e.g. a fast remove-then-switch sequence).
        let rosterAfterBetaRemoved = [project("alpha")]
        XCTAssertEqual(CommandemWindowView.secondPaneMissingProjectName(
            content: .project("beta"), projects: rosterAfterBetaRemoved), "beta")
    }
}

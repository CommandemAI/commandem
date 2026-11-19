import XCTest
@testable import CommandemMenuBar

// The second pane's pin-vs-follow rule.
//
// A one-time "show me this over here" used to become permanent, invisible
// configuration: the pin persisted across relaunches and silently outranked
// `defaultSecondPane`, so the right pane sat on one project forever while the
// sidebar followed the selection. Nothing on screen said "pinned", and the
// only escape was hiding the pane. Reported as "the right pane stopped
// updating".
final class SecondPanePinTests: XCTestCase {

    // Encoding round-trip: the persisted form is what the restore reads, so a
    // silent decode failure would look like "my pane vanished".
    func testProjectPaneRoundTrips() throws {
        let enc = PaneContent.project("demo-capstone").encoded
        guard case .project(let n)? = PaneContent(encoded: enc) else {
            return XCTFail("project pane did not round-trip: \(enc)")
        }
        XCTAssertEqual(n, "demo-capstone")
    }

    // Transient panes must never become the permanent companion. This rule
    // already existed for files; the project pin is now held to the same
    // standard on a fresh launch.
    func testTransientPanesAreNotProjects() throws {
        let file = PaneContent.file("proj", "/tmp/x.swift")
        if case .project = file { XCTFail("a file pane must not decode as a project") }
        let image = PaneContent.image(URL(fileURLWithPath: "/tmp/x.png"))
        if case .project = image { XCTFail("an image pane must not decode as a project") }
    }

    // Garbage must not resurrect a pane -- an undecodable value means "no
    // pin", not a crash and not a stale project.
    func testUnparsablePersistedValueYieldsNoPane() {
        XCTAssertNil(PaneContent(encoded: ""))
        XCTAssertNil(PaneContent(encoded: "nonsense-without-separator"))
    }
}

// The companion-follow rule (owner report 2026-08-29: "it would show the same
// chat view twice for whichever project i switched to"). A FOLLOWING companion
// re-points to the new selection and lets that destination restore its own tab;
// an explicit cross-project PIN never does --
// otherwise the moment both panes coincide on a project, the right pane mirrors
// the left on every subsequent switch.
final class SecondPaneFollowTests: XCTestCase {
    typealias W = CommandemWindowView

    // A following companion pinned to the project you're leaving -> follows.
    func testCompanionFollowsWhenLeavingItsProject() {
        XCTAssertTrue(W.secondPaneShouldFollow(
            follows: true, sel: "B", lastProject: "A", pinned: "A"))
    }

    // An explicit cross-project pin (follows == false) never follows, even
    // when it happens to be pinned to the departed project.
    func testExplicitPinNeverFollows() {
        XCTAssertFalse(W.secondPaneShouldFollow(
            follows: false, sel: "B", lastProject: "A", pinned: "A"))
    }

    // A companion pinned to some THIRD project (right = C, left A -> B) is a
    // real cross-project split and must be left alone.
    func testDifferentProjectPinIsLeftAlone() {
        XCTAssertFalse(W.secondPaneShouldFollow(
            follows: true, sel: "B", lastProject: "A", pinned: "C"))
    }

    // No-op switches and missing state never follow.
    func testEdgeCases() {
        // Selecting the same project (no real switch).
        XCTAssertFalse(W.secondPaneShouldFollow(
            follows: true, sel: "A", lastProject: "A", pinned: "A"))
        // No prior project (first selection).
        XCTAssertFalse(W.secondPaneShouldFollow(
            follows: true, sel: "B", lastProject: nil, pinned: "A"))
        // Second pane not a project (companion/roadmap, nothing pinned).
        XCTAssertFalse(W.secondPaneShouldFollow(
            follows: true, sel: "B", lastProject: "A", pinned: nil))
    }
}

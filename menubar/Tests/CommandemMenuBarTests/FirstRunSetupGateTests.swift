import XCTest
@testable import CommandemMenuBar

/// The "Add a project" first-run screen must not flash at launch for an owner
/// who has projects: it shows only once an (empty) project list has loaded.
@MainActor
final class FirstRunSetupGateTests: XCTestCase {
    private func project(_ name: String) -> CommandemProject {
        CommandemProject(
            name: name, workingDir: "/tmp/\(name)", isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil,
            git: GitStatus(branch: "main", dirty: false, ahead: 0, behind: 0,
                           lastCommitTime: nil, lastCommitSubject: nil),
            gh: nil, agent: nil, claude: nil, vscodeOpen: nil, tags: nil, group: nil,
            bucket: "quiet", suggest: nil, links: nil)
    }

    func testNotLoadedYetDoesNotShowAddAProject() {
        let model = CommandemModel()
        XCTAssertTrue(model.projects.isEmpty)
        XCTAssertFalse(model.showsFirstRunSetup, "no snapshot yet: show loading, not setup")
    }

    func testLoadedEmptyShowsAddAProject() {
        let model = CommandemModel()
        model.acceptProjectSnapshot([], stale: false)
        XCTAssertTrue(model.showsFirstRunSetup)
    }

    func testLoadedNonEmptyDoesNotShowAddAProject() {
        let model = CommandemModel()
        model.acceptProjectSnapshot([project("alpha")], stale: false)
        XCTAssertFalse(model.showsFirstRunSetup)
    }
}

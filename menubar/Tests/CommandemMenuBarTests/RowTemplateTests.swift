import XCTest
@testable import CommandemMenuBar

// Probe for the starship-style sidebar row template (renderRowTemplate). A
// render path shipped without one; this closes the doctrine gap. Verifies token
// substitution, the {stall} token wired to the Go-computed stalled flag, unknown
// tokens passing through literally, and whitespace collapse.
final class RowTemplateTests: XCTestCase {
    private func proj(branch: String? = "main", ahead: Int? = 2, behind: Int? = 1,
                      dirty: Bool? = true, tags: [String]? = ["web"],
                      stalled: Bool? = false) -> CommandemProject {
        var p = CommandemProject(
            name: "demo", workingDir: "/tmp/demo", isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil,
            git: GitStatus(branch: branch, dirty: dirty, ahead: ahead, behind: behind,
                           lastCommitTime: nil, lastCommitSubject: nil),
            gh: nil, agent: nil, claude: nil, vscodeOpen: nil,
            tags: tags, group: nil, bucket: "quiet", suggest: nil, links: nil)
        p.stalled = stalled
        return p
    }

    func testGitTokens() {
        let out = renderRowTemplate("{branch} {ahead} {behind} {dirty}", proj(), active: false)
        XCTAssertEqual(out, "main 2↑ 1↓ ●")
    }

    func testCleanRepoDropsEmptyTokens() {
        // ahead=0/behind=0/clean -> those tokens render empty, whitespace collapses.
        let out = renderRowTemplate("{branch} {ahead} {dirty}",
                                    proj(ahead: 0, behind: 0, dirty: false), active: false)
        XCTAssertEqual(out, "main")
    }

    func testStallToken() {
        XCTAssertEqual(renderRowTemplate("{stall}", proj(stalled: true), active: false), "⏳stalled")
        XCTAssertEqual(renderRowTemplate("{stall}", proj(stalled: false), active: false), "")
        XCTAssertEqual(renderRowTemplate("{stall}", proj(stalled: nil), active: false), "")
    }

    func testTagsAndName() {
        XCTAssertEqual(renderRowTemplate("{name} [{tags}]", proj(), active: false), "demo [web]")
    }

    func testUnknownTokenPassesThrough() {
        // A typo'd token is visible (not silently dropped) so it's diagnosable.
        XCTAssertEqual(renderRowTemplate("{bogus}", proj(), active: false), "{bogus}")
    }
}

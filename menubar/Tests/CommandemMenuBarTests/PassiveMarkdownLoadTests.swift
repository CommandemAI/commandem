import XCTest
@testable import CommandemMenuBar

final class PassiveMarkdownLoadTests: XCTestCase {
    private let a = PassiveMarkdownRequest(project: "retained", path: "note.md", root: "/fixture/a")
    private let b = PassiveMarkdownRequest(project: "retained", path: "other.md", root: "/fixture/a")

    func testOnlyMatchingGenerationCanPublishAfterABA() {
        var state = PassiveMarkdownLoadState()
        let oldA = state.begin(a)
        _ = state.begin(b)
        let newA = state.begin(a)
        XCTAssertFalse(state.finish(a, ticket: oldA, current: a, cancelled: false))
        XCTAssertFalse(state.presents(a))
        XCTAssertTrue(state.finish(a, ticket: newA, current: a, cancelled: false))
        XCTAssertTrue(state.presents(a))
        XCTAssertFalse(state.presents(b))
    }

    func testCancellationMissingProjectAndRootRepointDoNotPublish() {
        var state = PassiveMarkdownLoadState()
        let token = state.begin(a)
        let missing = PassiveMarkdownRequest(project: a.project, path: a.path, root: nil)
        let repointed = PassiveMarkdownRequest(project: a.project, path: a.path, root: "/fixture/b")
        XCTAssertFalse(state.finish(a, ticket: token, current: missing, cancelled: false))
        XCTAssertFalse(state.finish(a, ticket: token, current: repointed, cancelled: false))
        XCTAssertFalse(state.finish(a, ticket: token, current: a, cancelled: true))
        XCTAssertFalse(state.presents(a))
    }

    func testCompletedOldDocumentHiddenBeforeReplacementTaskBegins() {
        var state = PassiveMarkdownLoadState()
        let token = state.begin(a)
        XCTAssertTrue(state.finish(a, ticket: token, current: a, cancelled: false))
        XCTAssertTrue(state.presents(a))
        XCTAssertFalse(state.presents(b))
        XCTAssertFalse(state.presents(PassiveMarkdownRequest(project: a.project, path: a.path, root: nil)))
    }

    func testExactUnicodeIdentityAndHashing() {
        let composed = PassiveMarkdownRequest(project: "é", path: "note.md", root: "/fixture")
        let decomposed = PassiveMarkdownRequest(project: "e\u{301}", path: "note.md", root: "/fixture")
        XCTAssertEqual(composed.project, decomposed.project, "calibrate Swift canonical equality")
        XCTAssertNotEqual(composed, decomposed)
        XCTAssertEqual(Set([composed, decomposed]).count, 2)
        XCTAssertTrue(PassiveMarkdownRequest.supports(path: "NOTE.MARKDOWN"))
        XCTAssertFalse(PassiveMarkdownRequest.supports(path: "note.html"))
        XCTAssertFalse(PassiveMarkdownRequest.supports(path: "note.md.txt"))
    }

    func testRootResolutionRequiresExactlyTheRetainedProject() {
        func project(_ name: String, _ root: String) -> CommandemProject {
            CommandemProject(name: name, workingDir: root, isPeriodic: true,
                checkOK: true, checkResults: nil, error: nil, runningPID: nil,
                lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
                vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
        }
        let retained = project("retained", "/retained")
        let visible = project("visible", "/visible")
        XCTAssertEqual(PassiveMarkdownRequest.resolveRoot(project: "retained", projects: [visible, retained]), "/retained")
        XCTAssertNil(PassiveMarkdownRequest.resolveRoot(project: "retained", projects: [visible]))
        XCTAssertNil(PassiveMarkdownRequest.resolveRoot(project: "retained", projects: [retained, retained]))
        XCTAssertNil(PassiveMarkdownRequest.resolveRoot(project: "retained", projects: [project("retained", "")]))
        XCTAssertNil(PassiveMarkdownRequest.resolveRoot(project: "é", projects: [project("e\u{301}", "/other")]))
    }
}

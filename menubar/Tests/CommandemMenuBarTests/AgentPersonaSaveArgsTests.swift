import XCTest
@testable import CommandemMenuBar

/// Guards the Agents-center save rules Codex's review convicted on
/// 2026-10-05: a blank model must clear an override, and an edit must send
/// only changed fields so an untouched body is never rewritten.
final class AgentPersonaSaveArgsTests: XCTestCase {
    private let original = AgentPersonaDraft(
        name: "reviewer", description: "Reviews diffs.", model: "opus",
        tools: ["Read", "Grep"], instructions: "Review carefully.\n")

    func testUnchangedEditSendsNothing() {
        XCTAssertNil(AgentPersonaSettingsModel.saveArgs(
            project: "p", original: original, draft: original))
    }

    func testClearingTheModelSendsAnExplicitEmptyValue() {
        var draft = original
        draft.model = ""
        XCTAssertEqual(AgentPersonaSettingsModel.saveArgs(project: "p", original: original, draft: draft),
                       ["agents", "p", "--edit", "reviewer", "--model", ""])
    }

    func testModelOnlyEditNeverResendsTheBody() {
        var draft = original
        draft.model = "sonnet"
        let args = AgentPersonaSettingsModel.saveArgs(project: "p", original: original, draft: draft) ?? []
        XCTAssertFalse(args.contains("--instructions"))
        XCTAssertFalse(args.contains("--description"))
        XCTAssertFalse(args.contains("--tools"))
    }

    func testClearingToolsSendsAnExplicitEmptyList() {
        var draft = original
        draft.tools = []
        XCTAssertEqual(AgentPersonaSettingsModel.saveArgs(project: "p", original: original, draft: draft),
                       ["agents", "p", "--edit", "reviewer", "--tools", ""])
    }

    func testCreateOmitsEmptyOptionalFields() {
        let draft = AgentPersonaDraft(name: "new", description: "d", model: "",
                                      tools: [], instructions: "")
        XCTAssertEqual(AgentPersonaSettingsModel.saveArgs(project: "p", original: nil, draft: draft),
                       ["agents", "p", "--create", "new", "--description", "d"])
    }

    func testFailureTextPrefersStderr() {
        let r = CommandemExec.Result(ok: false, output: "", stderr: "commandem: no such agent\n", exitCode: 1)
        XCTAssertEqual(AgentPersonaSettingsModel.failureText(r, fallback: "x"), "commandem: no such agent")
        let empty = CommandemExec.Result(ok: false, output: "", stderr: "", exitCode: 1)
        XCTAssertEqual(AgentPersonaSettingsModel.failureText(empty, fallback: "fallback"), "fallback")
    }
}

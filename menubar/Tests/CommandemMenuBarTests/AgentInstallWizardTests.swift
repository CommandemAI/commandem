import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class AgentInstallWizardTests: XCTestCase {
    private static let statusJSON = """
    {"schema_version":1,"agents":[
     {"id":"claude","label":"Claude Code","support":"full","support_note":"Works.","docs_url":"https://example.test/d","install_method":"npm","installed":true,"binary":"/x/claude","on_path":true,"version":"2.0.0","version_state":"ok","account_state":"ok","sign_in_command":"commandem model --agent claude --sign-in"},
     {"id":"muse","label":"Muse","support":"experimental","support_note":"Open only.","install_method":"script","installed":false,"on_path":false,"version_state":"missing","account_state":"not_applicable","expected_location":"~/.local/bin/muse"}]}
    """
    private static let planJSON = """
    {"schema_version":1,"agents":[],"install":{"agent":"muse","method":"script","source":"https://example.test/install.sh","sha256":"abc123","size_bytes":42,"command":["/bin/sh","<downloaded https://example.test/install.sh>"],"result":"planned","path_note":"Installs to ~/.local/bin/muse; no shell profile is edited."}}
    """
    private static let doneJSON = """
    {"schema_version":1,"agents":[],"install":{"agent":"muse","method":"script","source":"https://example.test/install.sh","sha256":"abc123","result":"installed","path_note":"Note: not on PATH."}}
    """

    private final class FakeCLI: @unchecked Sendable {
        private let lock = NSLock()
        private(set) var calls: [[String]] = []
        var planExit: Int32 = 0
        func run(_ args: [String]) -> CommandemExec.Result {
            lock.lock(); calls.append(args); lock.unlock()
            func ok(_ s: String, _ code: Int32 = 0) -> CommandemExec.Result {
                CommandemExec.Result(ok: code == 0, output: s, stderr: "", exitCode: code)
            }
            if args.contains("--plan") {
                return planExit == 0 ? ok(AgentInstallWizardTests.planJSON)
                    : CommandemExec.Result(ok: false, output: "", stderr: "commandem: muse is already installed", exitCode: 2)
            }
            if args.contains("--yes") { return ok(AgentInstallWizardTests.doneJSON) }
            if args.first == "model" { return ok("") }
            return ok(AgentInstallWizardTests.statusJSON)
        }
        var all: [[String]] { lock.lock(); defer { lock.unlock() }; return calls }
    }

    private func model(_ cli: FakeCLI) -> AgentInstallModel {
        AgentInstallModel(run: { args, _ in cli.run(args) })
    }

    // Clean first run: the card is built before the window resolves the CLI
    // path, so the first refresh gets "commandem path not resolved yet.".
    // That is a wait, not a failure.
    func testUnresolvedPathIsNotSurfacedAsAFailure() async {
        let m = AgentInstallModel(run: { _, _ in
            await CommandemExec.capture(commandemPath: nil, ["setup", "agents", "--json"])
        })
        await m.refresh()
        XCTAssertNil(m.lastError, "an unresolved path must not show the red banner")
        XCTAssertTrue(m.rows.isEmpty)
    }

    // Control: a real failure (CLI ran, output not JSON) still shows.
    func testRealFailureStillShowsBanner() async {
        let m = AgentInstallModel(run: { _, _ in
            CommandemExec.Result(ok: false, output: "", stderr: "commandem: boom", exitCode: 1)
        })
        await m.refresh()
        XCTAssertEqual(m.lastError, "commandem setup agents --json failed: commandem: boom")
    }

    func testFirstRunPendingPathSnapshot() throws {
        let renderer = ImageRenderer(content:
            FirstRunAgentSetupCard(commandemPath: nil, previewPhase: .fresh,
                                   previewWaitingForPath: true, addProject: {})
                .frame(width: 480, alignment: .leading))
        renderer.scale = 1
        let image = try XCTUnwrap(renderer.cgImage)
        XCTAssertEqual(image.width, 480)
        XCTAssertGreaterThan(image.height, 100)
    }

    func testDecodesStatusRows() async {
        let cli = FakeCLI(); let m = model(cli)
        await m.refresh()
        XCTAssertEqual(m.rows.map(\.id), ["claude", "muse"])
        XCTAssertEqual(m.rows[0].signInCommand, "commandem model --agent claude --sign-in")
        XCTAssertEqual(m.rows[0].versionState, "ok")
        XCTAssertFalse(m.rows[1].installed)
        XCTAssertEqual(m.rows[1].expectedLocation, "~/.local/bin/muse")
        XCTAssertEqual(AgentInstallRow.statusLine(m.rows[0]), "Installed 2.0.0, signed in.")
        XCTAssertEqual(AgentInstallRow.statusLine(m.rows[1]), "Not installed.")
    }

    func testMissingNPMOffersNodeBesideTheFailedAgentInstall() async {
        let wizard = AgentInstallModel(run: { _, _ in
            CommandemExec.Result(ok: false, output: "", stderr: "commandem: npm not found on PATH.", exitCode: 1)
        })
        await wizard.requestInstall("copilot")
        XCTAssertNil(wizard.plan)
        XCTAssertEqual(wizard.notices["copilot"], "This agent needs npm. Install Node.js, which includes npm, then try again.")
        XCTAssertEqual(wizard.nodeInstallers["copilot"]?.absoluteString, "https://nodejs.org/en/download/")
        XCTAssertNil(wizard.nodeInstallers["muse"])
        await wizard.recheck("copilot")
        XCTAssertNil(wizard.nodeInstallers["copilot"])
    }

    func testBadJSONSurfacesError() async {
        let m = AgentInstallModel(run: { _, _ in CommandemExec.Result(ok: false, output: "nope", stderr: "", exitCode: 1) })
        await m.refresh()
        XCTAssertTrue(m.rows.isEmpty)
        XCTAssertNotNil(m.lastError)
    }

    /// The plan is fetched without installing; --yes is never sent before confirm.
    func testPlanThenConfirmPinsSHAAndRefreshes() async {
        let cli = FakeCLI(); let m = model(cli)
        await m.refresh()
        await m.requestInstall("muse")
        XCTAssertEqual(m.plan?.agentID, "muse")
        XCTAssertEqual(m.plan?.install.sha256, "abc123")
        XCTAssertFalse(cli.all.contains { $0.contains("--yes") }, "installed before the owner confirmed")
        XCTAssertEqual(cli.all.last, ["setup", "agents", "--agent", "muse", "--install", "--plan", "--json"])
        await m.confirmInstall()
        XCTAssertNil(m.plan)
        let install = cli.all.first { $0.contains("--yes") }
        XCTAssertEqual(install, ["setup", "agents", "--agent", "muse", "--install", "--yes", "--json", "--sha256", "abc123"])
        XCTAssertEqual(m.notices["muse"], "Installed. Note: not on PATH.")
        XCTAssertEqual(cli.all.last, ["setup", "agents", "--json"], "status was not re-run after install")
    }

    func testCancelRunsNothing() async {
        let cli = FakeCLI(); let m = model(cli)
        await m.requestInstall("muse")
        m.cancelPlan()
        XCTAssertNil(m.plan)
        XCTAssertEqual(m.notices["muse"], "Cancelled. Nothing was installed.")
        XCTAssertFalse(cli.all.contains { $0.contains("--yes") })
    }

    func testAlreadyInstalledACPReportKeepsInstallSheetClosed() async {
        let report = #"{"schema_version":1,"agents":[{"id":"copilot","label":"Copilot","support":"experimental","support_note":"","docs_url":"https://example.test/","install_method":"npm","installed":true,"on_path":false,"version_state":"unknown","account_state":"not_applicable"}]}"#
        let m = AgentInstallModel(run: { _, _ in
            CommandemExec.Result(ok: true, output: report, stderr: "", exitCode: 0)
        })
        await m.requestInstall("copilot")
        XCTAssertNil(m.plan)
        XCTAssertEqual(m.notices["copilot"], "Already installed.")
        XCTAssertEqual(m.rows.first?.installed, true)
    }

    func testRefusedPlanShowsNoSheet() async {
        let cli = FakeCLI(); cli.planExit = 2; let m = model(cli)
        await m.requestInstall("muse")
        XCTAssertNil(m.plan)
        XCTAssertTrue(m.notices["muse"]?.contains("already installed") == true)
    }

    func testSignInThenRecheck() async {
        let cli = FakeCLI(); let m = model(cli)
        await m.signIn("claude")
        XCTAssertEqual(cli.all.first, ["model", "--agent", "claude", "--sign-in"])
        XCTAssertEqual(cli.all.last, ["setup", "agents", "--json"])
    }

    func testInstallShowsStructuredNPMFailureInsteadOfPlanNarration() async {
        let wizard = AgentInstallModel(run: { args, _ in
            if args.contains("--plan") {
                return CommandemExec.Result(ok: true, output: Self.planJSON, stderr: "", exitCode: 0)
            }
            if args.contains("--yes") {
                let failed = #"{"schema_version":1,"agents":[],"install":{"agent":"muse","method":"npm","source":"fixture","result":"failed","failure_detail":"npm error EACCES"}} "#
                return CommandemExec.Result(ok: false, output: failed, stderr: "Install Muse", exitCode: 1)
            }
            return CommandemExec.Result(ok: true, output: Self.statusJSON, stderr: "", exitCode: 0)
        })
        await wizard.requestInstall("muse")
        await wizard.confirmInstall()
        XCTAssertEqual(wizard.notices["muse"], "npm error EACCES")
    }

    func testPublisherWarningFlagged() {
        let i = AgentInstallWire.Install(agent: "x", method: "npm", source: "s", version: "1", sha256: nil, sizeBytes: nil,
            command: ["npm"], rollback: nil, publisherNote: "WARNING: registry reports publisher a", result: "planned",
            failureDetail: nil, pathNote: nil, receipt: nil, signInCommand: nil)
        XCTAssertTrue(AgentInstallPlan(agentID: "x", label: "X", install: i).publisherWarning)
    }

    /// Real subprocess path: a fake CLI script is the "commandem" binary.
    func testRealSubprocessAgainstFakeScript() async throws {
        let dir = NSTemporaryDirectory() + "agentwiz-\(UUID().uuidString)"
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        let path = dir + "/commandem"
        let script = "#!/bin/sh\ncat <<'EOF'\n\(Self.statusJSON)\nEOF\n"
        try script.write(toFile: path, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: path)
        defer { try? FileManager.default.removeItem(atPath: dir) }
        let m = AgentInstallModel(commandemPath: nil)
        await m.refresh()
        XCTAssertTrue(m.waitingForPath)
        XCTAssertNil(m.lastError)
        m.setPath(path)
        await m.refresh()
        XCTAssertFalse(m.waitingForPath)
        XCTAssertNil(m.lastError)
        XCTAssertEqual(m.rows.count, 2)
    }
}

import XCTest
@testable import CommandemMenuBar

/// The Control pane (raw tab value "Actions"). Section presence by manifest
/// shape, Run/Stop state, parsing of the existing verbs' JSON, and
/// source-level reachability of everything the redesign removed from the pane.
final class ControlPaneTests: XCTestCase {
    private func state(run: String = "", deploy: String = "", check: String = "",
                        scripts: [QuickScriptItem] = [], manifest: Bool = true) -> ControlPaneState {
        ControlPaneState(hasManifest: manifest,
                         manifest: ControlManifest(runCommand: run, deployCommand: deploy, checkCommand: check),
                         scripts: scripts)
    }
    private func script(_ id: String, kind: String = "declared") -> QuickScriptItem {
        QuickScriptItem(id: id, name: id, kind: kind, command: nil, description: nil, outward: false)
    }

    // MARK: sections by manifest shape

    func testBareProjectShowsOnlyCoreSections() {
        XCTAssertEqual(ControlLogic.sections(state(), customActionCount: 0),
                       [.process, .checks, .openIn, .agent])
    }
    func testDeploySectionOnlyWithDeployCommand() {
        XCTAssertFalse(ControlLogic.sections(state(deploy: ""), customActionCount: 0).contains(.deploy))
        XCTAssertFalse(ControlLogic.sections(state(deploy: "  "), customActionCount: 0).contains(.deploy))
        XCTAssertTrue(ControlLogic.sections(state(deploy: "./ship.sh"), customActionCount: 0).contains(.deploy))
    }
    func testProjectActionsAppearForScriptsOrCustomCommands() {
        XCTAssertFalse(ControlLogic.sections(state(), customActionCount: 0).contains(.projectActions))
        XCTAssertTrue(ControlLogic.sections(state(scripts: [script("lint")]), customActionCount: 0).contains(.projectActions))
        XCTAssertTrue(ControlLogic.sections(state(), customActionCount: 2).contains(.projectActions))
    }
    func testFullProjectOrderIsTopToBottom() {
        XCTAssertEqual(ControlLogic.sections(state(run: "x", deploy: "y", check: "z", scripts: [script("a")]), customActionCount: 0),
                       [.process, .checks, .deploy, .projectActions, .openIn, .agent])
    }

    // MARK: process

    func testProcessLine() {
        XCTAssertEqual(ControlLogic.processLine(runCommand: "go run .", runningPID: 42), .running)
        XCTAssertEqual(ControlLogic.processLine(runCommand: "", runningPID: 42), .running)
        XCTAssertEqual(ControlLogic.processLine(runCommand: "go run .", runningPID: nil), .stopped)
        XCTAssertEqual(ControlLogic.processLine(runCommand: "  ", runningPID: nil), .noRunCommand)
    }
    func testSetupTargetGoesToConfigWhenManifestExists() {
        XCTAssertEqual(ControlLogic.setupTarget(hasManifest: true), .config)
        XCTAssertEqual(ControlLogic.setupTarget(hasManifest: false), .scaffoldManifest)
    }

    // MARK: text + parsing

    func testAgeAndLines() {
        let now = Date(timeIntervalSince1970: 1_000_000)
        XCTAssertEqual(ControlLogic.age(now.addingTimeInterval(-30), now: now), "just now")
        XCTAssertEqual(ControlLogic.age(now.addingTimeInterval(-7200), now: now), "2h ago")
        XCTAssertEqual(ControlLogic.checkLine(nil), "No check run yet")
        XCTAssertEqual(ControlLogic.checkLine(.init(ok: true, failing: [], startedAt: now.addingTimeInterval(-120)), now: now), "Passing · 2m ago")
        XCTAssertEqual(ControlLogic.checkLine(.init(ok: false, failing: ["a", "b", "c"], startedAt: nil), now: now), "Failing: a, b +1")
        XCTAssertEqual(ControlLogic.deployLine(nil), "No deploys recorded")
        XCTAssertEqual(ControlLogic.deployLine(.init(at: now.addingTimeInterval(-86400 * 2), ok: true, version: "v1.2.0"), now: now), "v1.2.0 shipped · 2d ago")
        XCTAssertEqual(ControlLogic.gateLine(ready: true, items: []), "Ready to deploy")
        XCTAssertEqual(ControlLogic.gateLine(ready: false, items: [.init(name: "tests", status: "fail", detail: "2 failed", blocking: true)]),
                       "Not ready: tests (2 failed)")
    }
    func testParsers() throws {
        let man = Data(#"{"manifest":{"run_command":"go run .","deploy_command":"","check_command":"make test"}}"#.utf8)
        XCTAssertEqual(ControlLogic.parseManifest(man), ControlManifest(runCommand: "go run .", deployCommand: "", checkCommand: "make test"))
        XCTAssertNil(ControlLogic.parseManifest(Data("nope".utf8)))
        let chk = Data(#"{"report":{"results":[{"name":"a","ok":true},{"name":"b","ok":false}],"started_at":"2026-11-03T10:00:00Z"}}"#.utf8)
        let c = try XCTUnwrap(ControlLogic.parseCheck(chk))
        XCTAssertFalse(c.ok); XCTAssertEqual(c.failing, ["b"]); XCTAssertNotNil(c.startedAt)
        XCTAssertNil(ControlLogic.parseCheck(Data(#"{"report":{"results":[]}}"#.utf8)))
        let dep = Data(#"{"deploys":[{"ts":"2026-11-01T10:00:00Z","ok":true,"version":"v1"},{"ts":"2026-11-02T10:00:00Z","ok":false,"version":"v2"}]}"#.utf8)
        XCTAssertEqual(ControlLogic.parseDeploy(dep)?.version, "v2")
        XCTAssertNil(ControlLogic.parseDeploy(Data(#"{"deploys":null}"#.utf8)))
        let g = try XCTUnwrap(ControlLogic.parseGate(Data(#"{"ready":false,"gate":[{"name":"git","status":"fail","detail":"dirty","blocking":true}]}"#.utf8)))
        XCTAssertFalse(g.ready); XCTAssertEqual(g.items.count, 1)
    }
    func testBuiltInManifestScriptsAreFilteredOut() throws {
        let json = #"{"quick":{"project":"p","frequent":{"status":"empty","items":[]},"saved":{"status":"empty","items":[]},"scripts":{"status":"ok","items":[{"id":"check","name":"check","kind":"manifest"},{"id":"script:lint","name":"lint","kind":"declared"}]},"context":{"status":"empty","items":[]}}}"#
        XCTAssertEqual(ControlLogic.parseScripts(Data(json.utf8)).map(\.id), ["script:lint"])
    }

    // MARK: source-level reachability (the TopRightClusterReachability pattern)

    private func source(_ name: String) throws -> String {
        let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        return try String(contentsOf: dir.appendingPathComponent(name), encoding: .utf8)
    }

    func testRemovedItemsAreGoneFromControlAndStillReachableElsewhere() throws {
        let pane = try source("ControlPane.swift")
        let window = try source("CommandemWindow.swift")
        let app = try source("CommandemApp.swift")
        let chat = try source("ChatComposerClusters.swift")
        let panes = try source("CommandemPanes.swift")
        for gone in ["Pin to top", "Hide from list", "Remove from commandem", "\"Dismiss\"", "Snooze 24h",
                     "Edit manifest", "Re-register", "polaris.toml", "Quick Actions button",
                     "hiddenProjects", "pinnedProjects", "\"remove\""] {
            XCTAssertFalse(pane.contains(gone), "Control must no longer carry: \(gone)")
        }
        XCTAssertFalse(pane.contains("Open in \\(ChatAgentPrefs"), "Open in agent belongs to the Chat tab")
        // Pin / Hide / Remove: sidebar context menu.
        XCTAssertTrue(window.contains("private func setPinned("))
        XCTAssertTrue(window.contains("hiddenRaw = HiddenProjects.serialize(s)"))
        XCTAssertTrue(window.contains("model.runCaptured([\"remove\", t]"))
        // Dismiss / Snooze: window (sidebar/Overview), app menu, palette.
        XCTAssertTrue(window.contains("CommandemDispatch.ack(commandemPath: model.commandemPath, project: p.name)"))
        XCTAssertTrue(window.contains("CommandemDispatch.snooze(commandemPath: model.commandemPath, project: p.name"))
        XCTAssertTrue(try source("CommandPaletteDialog.swift").contains("CommandemDispatch.ack("))
        XCTAssertTrue(app.contains("Button(\"Dismiss\")"))
        // Open in agent: app menu + chat composer.
        XCTAssertTrue(app.contains("CommandemDispatch.open(commandemPath: $0, project: p.name)"))
        XCTAssertTrue(chat.contains("CommandemDispatch.open(commandemPath: cp, project: project"))
        // Manifest editing: Config tab, and Control links to it.
        XCTAssertTrue(panes.contains("CommandemManifestForm(project: project, model: model)"))
        XCTAssertTrue(window.contains("onOpenConfig: { state.tab = .config }"))
    }

    func testPlanAndApproveStillReachableInsideControl() throws {
        let pane = try source("ControlPane.swift")
        let window = try source("CommandemWindow.swift")
        for kept in ["Agent plan and review", "AgentPlanCard(", "onApprove:", "runApprove(", "runAsk()",
                     "Review diff", "Evaluate codebase", "runGemini("] {
            XCTAssertTrue(pane.contains(kept), "Control must keep: \(kept)")
        }
        XCTAssertTrue(try source("AgentPlanCard.swift").contains("Approve & Execute"), "the card owns the Approve button")
        XCTAssertTrue(window.contains("Button(\"Review in Control\") { state.tab = .actions }"))
        XCTAssertFalse(window.contains("Review in Actions"))
        XCTAssertTrue(window.contains("agent: project.agent, model: model"))
    }

    func testDeployArgvUsesGatedVerbNotQuickNorJson() throws {
        XCTAssertEqual(ControlLogic.deployArgv(project: "P", force: false), ["deploy", "P", "--yes"])
        XCTAssertEqual(ControlLogic.deployArgv(project: "P", force: true), ["deploy", "P", "--yes", "--force"])
        XCTAssertFalse(ControlLogic.deployArgv(project: "P", force: false).contains("--json"))
        XCTAssertGreaterThan(ControlLogic.deployTimeout, 600)
        let pane = try source("ControlPane.swift")
        XCTAssertFalse(pane.contains("\"--run\", \"deploy\""))
        XCTAssertFalse(pane.contains("runScript(id: \"deploy\""))
        XCTAssertTrue(pane.contains(".onChange(of: agent?.phase)"))
    }

    // MARK: review round 2 (failed reads, confirms, gate, cached scripts)

    func testFailedReadIsNotAbsent() throws {
        // `check --last` exit 1 with no stored report is a real "never run".
        XCTAssertEqual(ControlLogic.readCheck(ok: false, output: "commandem: no stored check report for p (run `commandem check p` first).\n"), .absent)
        // Any other failure (no binary, unresolved project, bad exit) is a failed read.
        XCTAssertEqual(ControlLogic.readCheck(ok: false, output: "commandem: no project matches 'p'\n"), .failed)
        XCTAssertEqual(ControlLogic.readCheck(ok: false, output: "commandem path not resolved yet."), .failed)
        XCTAssertEqual(ControlLogic.readCheck(ok: true, output: "not json"), .failed)
        XCTAssertEqual(ControlLogic.readCheck(ok: true, output: #"{"report":{"results":[]}}"#), .absent)
        XCTAssertEqual(ControlLogic.readDeploy(ok: false, output: ""), .failed)
        XCTAssertEqual(ControlLogic.readDeploy(ok: true, output: #"{"deploys":null}"#), .absent)
        XCTAssertEqual(ControlLogic.readDeploy(ok: true, output: "{"), .failed)
        XCTAssertEqual(ControlLogic.readManifest(ok: false, output: ""), .failed)
    }

    func testFailedReadKeepsPreviousValueAndIsNeverCached() {
        let good = ControlPaneState(hasManifest: true,
                                    manifest: ControlManifest(runCommand: "go run .", deployCommand: "./ship", checkCommand: "make"),
                                    check: ControlCheck(ok: true, failing: [], startedAt: nil),
                                    deploy: ControlDeploy(at: nil, ok: true, version: "v1"))
        XCTAssertTrue(ControlLogic.shouldCache(good))
        var fresh = ControlPaneState(hasManifest: true)   // everything failed: empty values
        fresh.failed = [.manifest, .check, .deploy, .scripts]
        let merged = ControlLogic.merge(previous: good, fresh: fresh)
        XCTAssertEqual(merged.manifest, good.manifest, "a failed manifest read must not blank the commands")
        XCTAssertEqual(merged.check, good.check)
        XCTAssertEqual(merged.deploy, good.deploy)
        XCTAssertEqual(merged.failed, [.manifest, .check, .deploy, .scripts], "failed rows are still flagged")
        XCTAssertFalse(ControlLogic.shouldCache(merged), "a state with a failed read is never cached")
        // A clean read replaces the old value, including an honest absence.
        var cleanAbsent = ControlPaneState(hasManifest: true); cleanAbsent.manifest = good.manifest
        XCTAssertNil(ControlLogic.merge(previous: good, fresh: cleanAbsent).check)
        // No previous state: failed fields stay empty and flagged.
        XCTAssertEqual(ControlLogic.merge(previous: nil, fresh: fresh).failed.count, 4)
    }

    func testFailedRowsTextSaysCouldntLoad() {
        XCTAssertEqual(ControlLogic.failedLine(last: "Passing · 2h ago"), "Couldn't load (last: Passing · 2h ago)")
        XCTAssertEqual(ControlLogic.failedLine(last: nil), "Couldn't load")
    }

    func testEveryDeclaredOrPluginScriptNeedsConfirmAndShowsItsCommand() {
        for kind in ["declared", "plugin"] {
            let it = QuickScriptItem(id: "x", name: "seed", kind: kind, command: "make seed", description: nil, outward: false)
            XCTAssertTrue(ControlLogic.scriptNeedsConfirm(it), kind)
            XCTAssertTrue(ControlLogic.scriptConfirmMessage(it).contains("make seed"))
        }
        let bare = QuickScriptItem(id: "p", name: "plug", kind: "plugin", command: nil, description: nil, outward: false)
        XCTAssertTrue(ControlLogic.scriptConfirmMessage(bare).contains("plug"))
    }

    func testCustomCommandsThatCanBypassTheGateNeedConfirm() {
        XCTAssertTrue(ControlLogic.customNeedsConfirm(args: ["deploy", "P", "--yes", "--force"]))
        XCTAssertTrue(ControlLogic.customNeedsConfirm(args: ["deploy", "P"]))
        XCTAssertTrue(ControlLogic.customNeedsConfirm(args: ["release", "P"]))
        XCTAssertTrue(ControlLogic.customNeedsConfirm(args: ["kill", "--all"]))
        XCTAssertTrue(ControlLogic.customNeedsConfirm(args: ["anything", "--force"]))
        XCTAssertTrue(ControlLogic.customNeedsConfirm(args: ["anything", "--yes"]))
        XCTAssertFalse(ControlLogic.customNeedsConfirm(args: ["status"]))
        XCTAssertFalse(ControlLogic.customNeedsConfirm(args: ["open", "P", "--code"]))
    }

    func testGateThatCouldNotRunHasNoForcePath() {
        XCTAssertEqual(ControlLogic.gateOutcome(output: ""), .couldntCheck)
        XCTAssertEqual(ControlLogic.gateOutcome(output: "commandem: declares environments (prod); --env <name> is required"), .couldntCheck)
        XCTAssertEqual(ControlLogic.deployStep(.couldntCheck), .retry)
        let ready = ControlLogic.gateOutcome(output: #"{"ready":true,"gate":[]}"#)
        XCTAssertEqual(ControlLogic.deployStep(ready), .confirm)
        let notReady = ControlLogic.gateOutcome(output: #"{"ready":false,"gate":[{"name":"tests","status":"fail","detail":"2 failed","blocking":true}]}"#)
        XCTAssertEqual(ControlLogic.deployStep(notReady), .confirmForce)
        XCTAssertEqual(ControlLogic.gateText(.couldntCheck), "Couldn't check readiness")
        XCTAssertEqual(ControlLogic.gateText(notReady), "Not ready: tests (2 failed)")
    }

    func testScriptsComeFromCachedQuickAndFallBackOnAMiss() throws {
        XCTAssertEqual(ControlLogic.quickArgv(project: "P", cached: true), ["quick", "P", "--cached", "--json"])
        XCTAssertEqual(ControlLogic.quickArgv(project: "P", cached: false), ["quick", "P", "--json"])
        let hit = #"{"quick":{"cache":"cached","scripts":{"status":"ok","items":[{"id":"script:lint","name":"lint","kind":"declared"},{"id":"check","name":"check","kind":"manifest"}]}}}"#
        guard case .value(let items) = ControlLogic.readScripts(hit) else { return XCTFail("cached hit not read") }
        XCTAssertEqual(items.map(\.id), ["script:lint"])
        // A miss is cache:"empty" with scripts unavailable and zero items: NOT "no scripts".
        let miss = #"{"quick":{"cache":"empty","scripts":{"status":"unavailable","reason":"no cache yet","items":[]}}}"#
        XCTAssertEqual(ControlLogic.readScripts(miss), .miss)
        // A live listing with no scripts is a real, empty answer.
        let none = #"{"quick":{"cache":"live","scripts":{"status":"empty","items":[]}}}"#
        XCTAssertEqual(ControlLogic.readScripts(none), .value([]))
        // A live listing whose scripts are unavailable cannot be shown as empty.
        let liveUnavailable = #"{"quick":{"cache":"live","scripts":{"status":"unavailable","items":[]}}}"#
        XCTAssertEqual(ControlLogic.readScripts(liveUnavailable), .miss)
        XCTAssertEqual(ControlLogic.readScripts("garbage"), .failed)
    }

    func testFailedScriptsStillShowTheActionsRow() {
        var s = ControlPaneState(hasManifest: true)
        s.failed = [.scripts]
        XCTAssertTrue(ControlLogic.sections(s, customActionCount: 0).contains(.projectActions))
    }

    func testSourceWiresTheReviewFixes() throws {
        let pane = try source("ControlPane.swift")
        XCTAssertFalse(pane.contains("Deploy anyway (--force)"))
        XCTAssertTrue(pane.contains("customNeedsConfirm"))
        XCTAssertTrue(pane.contains("scriptNeedsConfirm"))
        XCTAssertTrue(pane.contains("ControlLogic.quickArgv(project: p, cached: true)"))
        XCTAssertTrue(pane.contains("ControlLogic.merge("))
        XCTAssertTrue(pane.contains("shouldCache"))
        XCTAssertFalse(pane.contains("ForEach(custom, id: \\.name)"), "custom commands need a unique id")
    }

    func testEnvironmentOnlyProjectGetsAQuietCliNoteNotAMissingSection() {
        var s = ControlPaneState(hasManifest: true)
        s.environments = ["prod", "staging"]
        let sections = ControlLogic.sections(s, customActionCount: 0)
        XCTAssertTrue(sections.contains(.deployNote))
        XCTAssertFalse(sections.contains(.deploy))
        XCTAssertEqual(ControlLogic.envDeployNote(project: "P", envs: ["prod", "staging"]),
                       "Deploys by environment (prod, staging). Use the CLI: commandem deploy P --env <name>")
        s.manifest.deployCommand = "./ship"
        XCTAssertTrue(ControlLogic.sections(s, customActionCount: 0).contains(.deploy))
        XCTAssertFalse(ControlLogic.sections(s, customActionCount: 0).contains(.deployNote))
        XCTAssertEqual(ControlLogic.parseEnvironments(#"{"deploys":null,"environments":["prod"]}"#), ["prod"])
        XCTAssertEqual(ControlLogic.parseEnvironments(#"{"deploys":null}"#), [])
    }

    func testNoStoredReportMarkerMatchesTheGoString() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let go = try String(contentsOf: root.appendingPathComponent("cmd/commandem/verbs.go"), encoding: .utf8)
        XCTAssertTrue(go.contains("commandem: \(ControlLogic.noStoredReportMarker) for %s"),
                      "check --last's 'no stored report' text drifted; ControlLogic.readCheck would read it as a failure")
    }

    func testDisplayNameChangedButRawValueKept() {
        XCTAssertEqual(ProjectDetailView.Tab.actions.rawValue, "Actions")
        XCTAssertEqual(ProjectDetailView.Tab.actions.displayName, "Control")
        XCTAssertEqual(ProjectDetailView.Tab(rawValue: "Actions"), .actions)
    }

    func testNoBlockingWorkInBodyPath() throws {
        let pane = try source("ControlPane.swift")
        XCTAssertFalse(pane.contains("commandemManifestExists(inDir: workingDir)\n    }"), "no stat in a computed var")
        XCTAssertFalse(pane.contains("Process()"))
        XCTAssertFalse(pane.contains("contentsOfFile"))
    }
}

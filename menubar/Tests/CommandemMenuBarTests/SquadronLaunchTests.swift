import XCTest
@testable import CommandemMenuBar

/// The squadron launch sheet's logic with an injected CLI runner. Nothing here
/// dispatches work or reads the real support directory.

final class SquadronLaunchTests: XCTestCase {
    static let templateTOML = """
    name = "review-all"
    [params.target]
    required = true
    [params.loadout]
    default = ""
    [params.second_loadout]
    default = ""
    [routing]
    loadout = "{{loadout}}"
    [[worker]]
    project = "{{target}}"
    task = "Read the diff"
    [[worker]]
    project = "{{target}}"
    task = "Write the tests"
    loadout = '{{second_loadout}}'
    [[worker]]
    project = "{{target}}"
    task = "Fixed one"
    loadout = "Deep Research"
    """

    static let ls = #"{"templates":[{"name":"review-all","latest":{"version":3,"revision":"abc"}}]}"#
    static var show: String {
        let esc = templateTOML.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
            .replacingOccurrences(of: "\n", with: "\\n")
        return "{\"template\":{\"name\":\"review-all\",\"version\":3,\"content\":\"\(esc)\"}}"
    }
    static func plan(available: Bool = true, blockers: [String] = []) -> String {
        let b = blockers.isEmpty ? "" : ",\"loadout_blockers\":[" + blockers.map { "\"\($0)\"" }.joined(separator: ",") + "]"
        return #"{"swarm_plan":{"workers":[{"project":"Alpha","task":"Read the diff","routing":{"agent":"codex","model":"m1"},"loadout_applied":{"name":"Fast Coding","source":"routing","from_loadout":["agent","model"],"not_applied":["integrations"],"mode":"plan","mode_note":"plan runs as a read-only worker"}}],"execution_available":\#(available)\#(b),"execution_boundary":"requires --execute"}}"#
    }
    static let executed = #"{"swarm_execution":{"swarm_id":"sw-123","results":[{"project":"Alpha"}]}}"#

    final class Recorder: @unchecked Sendable {
        private let lock = NSLock()
        var calls: [[String]] = []
        var onMainThread = false
        func record(_ a: [String]) {
            lock.lock(); defer { lock.unlock() }
            calls.append(a)
            if Thread.isMainThread { onMainThread = true }
        }
        var execCalls: [[String]] { calls.filter { $0.contains("--execute") } }
    }

    nonisolated static func okResult(_ s: String) -> CommandemExec.Result { .init(ok: true, output: s, stderr: "", exitCode: 0) }

    @MainActor private func makeModel(plan: String = SquadronLaunchTests.plan(),
                           recorder: Recorder = Recorder()) async -> (SquadronLaunchModel, Recorder) {
        let m = SquadronLaunchModel { args in
            recorder.record(args)
            if args.starts(with: ["swarm", "template", "ls"]) { return Self.okResult(Self.ls) }
            if args.starts(with: ["swarm", "template", "show"]) { return Self.okResult(Self.show) }
            if args.contains("--execute") { return Self.okResult(Self.executed) }
            return Self.okResult(plan)
        }
        await m.loadTemplates()
        return (m, recorder)
    }

    @MainActor func testShapeBindsDeclaredParamsOnly() {
        let s = SquadronTemplateShape.parse(Self.templateTOML)
        XCTAssertEqual(s.routingLoadoutParam, "loadout")
        XCTAssertEqual(s.projectParam, "target")
        XCTAssertEqual(s.workers.count, 3)
        XCTAssertNil(s.workers[0].loadoutParam)
        XCTAssertEqual(s.workers[1].loadoutParam, "second_loadout")
        XCTAssertEqual(s.workers[2].fixedLoadout, "Deep Research")
        XCTAssertEqual(s.workers[1].taskHint, "Write the tests")
        XCTAssertNil(s.noPickerReason)
        let undeclared = SquadronTemplateShape.parse("[routing]\nloadout = \"{{x}}\"\n[[worker]]\nproject='A'\ntask='t'\n")
        XCTAssertNotNil(undeclared.noPickerReason, "an undeclared placeholder cannot be driven by --param")
    }

    @MainActor func testSelectionsBuildExactArgv() async {
        let (m, _) = await makeModel()
        m.selection.project = "Alpha"
        m.selection.loadouts.squadronWide = "Fast Coding"
        m.selection.loadouts.perWorker[2] = "Deep Research"
        let preview = SquadronLaunchArgv.build(m.selection, shape: m.shape, execute: false)
        XCTAssertEqual(preview.args, ["swarm", "run", "review-all", "--version", "3",
                                      "--param", "target=Alpha", "--param", "loadout=Fast Coding",
                                      "--param", "second_loadout=Deep Research", "--json"])
        XCTAssertNil(preview.problem)
        let launch = SquadronLaunchArgv.build(m.selection, shape: m.shape, execute: true)
        XCTAssertEqual(launch.args, preview.args + ["--execute", "--yes"])
    }

    @MainActor func testSharedParamWithDifferentValuesIsRefused() {
        let shape = SquadronTemplateShape.parse("""
        [params.l]
        default = ""
        [routing]
        loadout = "{{l}}"
        [[worker]]
        project = "A"
        task = "t"
        loadout = "{{l}}"
        """)
        var s = SquadronLaunchSelection(template: "t", version: 1)
        s.loadouts.squadronWide = "A"
        s.loadouts.perWorker[1] = "B"
        XCTAssertNotNil(SquadronLaunchArgv.build(s, shape: shape, execute: false).problem)
    }

    @MainActor func testLaunchDisabledUntilMatchingPreview() async {
        let (m, rec) = await makeModel()
        m.selection.project = "Alpha"
        XCTAssertFalse(m.canLaunch)
        await m.runLaunch()
        XCTAssertTrue(rec.execCalls.isEmpty, "Launch must not run without a preview")
        await m.runPreview()
        XCTAssertTrue(m.canLaunch)
        XCTAssertNil(m.launchBlockReason)
    }

    @MainActor func testChangingAnySelectionInvalidatesPreview() async {
        let changes: [(String, (SquadronLaunchModel) -> Void)] = [
            ("project", { $0.selection.project = "Beta" }),
            ("squadron-wide", { $0.selection.loadouts.squadronWide = "Fast Coding" }),
            ("per-worker", { $0.selection.loadouts.perWorker[2] = "Deep Research" }),
        ]
        for (name, change) in changes {
            let (m, rec) = await makeModel()
            m.selection.project = "Alpha"
            await m.runPreview()
            XCTAssertTrue(m.canLaunch, name)
            change(m)
            XCTAssertFalse(m.canLaunch, "\(name) change must void the preview")
            await m.runLaunch()
            XCTAssertTrue(rec.execCalls.isEmpty, name)
        }
    }

    @MainActor func testBlockersDisableLaunchWithReason() async {
        let (m, rec) = await makeModel(plan: Self.plan(available: false, blockers: ["worker 1: privacy strict is not supported"]))
        m.selection.project = "Alpha"
        await m.runPreview()
        XCTAssertFalse(m.canLaunch)
        XCTAssertTrue(m.launchBlockReason?.contains("privacy strict is not supported") == true, m.launchBlockReason ?? "nil")
        await m.runLaunch()
        XCTAssertTrue(rec.execCalls.isEmpty)
    }

    @MainActor func testExecutionUnavailableWithoutBlockersStillDisables() async {
        let (m, _) = await makeModel(plan: Self.plan(available: false))
        m.selection.project = "Alpha"
        await m.runPreview()
        XCTAssertEqual(m.launchBlockReason, "requires --execute")
    }

    @MainActor func testEffectsTextIsVerbatim() async {
        let (m, _) = await makeModel()
        m.selection.project = "Alpha"
        await m.runPreview()
        let lines = m.currentPreview?.effectLines ?? []
        XCTAssertTrue(lines.contains { $0.contains("plan runs as a read-only worker") })
        XCTAssertTrue(lines.contains { $0.hasSuffix("not applied: integrations") })
    }

    @MainActor func testLaunchReturnsSwarmIDAndCannotDoubleLaunch() async {
        let (m, rec) = await makeModel()
        m.selection.project = "Alpha"
        await m.runPreview()
        await m.runLaunch()
        XCTAssertEqual(m.launch, .done(SquadronLaunchResult(swarmID: "sw-123", lines: ["Worker 1 Alpha: dispatched"])))
        await m.runLaunch()
        XCTAssertEqual(rec.execCalls.count, 1)
    }

    @MainActor func testFailedPreviewKeepsLaunchDisabled() async {
        let m = SquadronLaunchModel { args in
            if args.starts(with: ["swarm", "template", "ls"]) { return Self.okResult(Self.ls) }
            if args.starts(with: ["swarm", "template", "show"]) { return Self.okResult(Self.show) }
            return .init(ok: false, output: "", stderr: "commandem: unknown Loadout \"nope\"", exitCode: 1)
        }
        await m.loadTemplates()
        m.selection.project = "Alpha"
        await m.runPreview()
        if case .failed(let why) = m.preview { XCTAssertTrue(why.contains("unknown Loadout")) } else { XCTFail("\(m.preview)") }
        XCTAssertFalse(m.canLaunch)
    }

    @MainActor func testNoCLIRunsOnTheMainThread() async {
        let (m, rec) = await makeModel()
        m.selection.project = "Alpha"
        await m.runPreview()
        await m.runLaunch()
        XCTAssertGreaterThanOrEqual(rec.calls.count, 4)
        XCTAssertFalse(rec.onMainThread, "every CLI call must run off the main thread")
    }
}

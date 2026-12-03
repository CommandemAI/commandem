import XCTest
@testable import CommandemMenuBar

/// Bots section: the template builder's edit model, its save and Apply requests,
/// and the launch sheet's prefill from a project default. The CLI is injected;
/// nothing here dispatches work or touches the real support directory.
final class BotsTemplateBuilderTests: XCTestCase {
    static let show = """
    {"template":{"name":"bug-squad","version":1,"revision":"abc","content":"x","definition":{
      "name":"bug-squad","description":"Leader, reproducer, fixer.",
      "params":{"repo":{"required":true,"description":"Registered project"},
                "leader_loadout":{"required":false,"default":"squad-leader"},
                "verify":{"required":true}},
      "caps":{"max_turns":30,"max_budget_usd":3,"fanout":5},
      "targets":{},"task":{},"routing":{},
      "workers":[
        {"project":"{{repo}}","task":"Lead the squad.\\nReport one summary.","role":"super","loadout":"{{leader_loadout}}","leader":true},
        {"project":"{{repo}}","task":"Fix it.","agent":"codex","model":"gpt-6","loadout":"Fast Coding","verify":"{{verify}}"}
      ]}}}
    """

    final class Recorder: @unchecked Sendable {
        private let lock = NSLock()
        private(set) var calls: [[String]] = []
        private(set) var onMain = false
        private(set) var written: [String] = []
        func record(_ a: [String]) {
            lock.lock(); defer { lock.unlock() }
            calls.append(a)
            if Thread.isMainThread { onMain = true }
        }
        func write(_ s: String) -> String? {
            lock.lock(); defer { lock.unlock() }
            written.append(s)
            return NSTemporaryDirectory() + "bots-test-\(written.count).toml"
        }
    }

    nonisolated static func ok(_ s: String) -> CommandemExec.Result { .init(ok: true, output: s, stderr: "", exitCode: 0) }
    nonisolated static func fail(_ s: String) -> CommandemExec.Result { .init(ok: false, output: "", stderr: s, exitCode: 1) }

    static let ls = #"{"templates":[{"name":"bug-squad","description":"Leader, reproducer, fixer.","latest":{"version":1,"revision":"abc"},"builtin":true},{"name":"mine","latest":{"version":2,"revision":"def"}}]}"#

    @MainActor private func make(_ handler: @escaping @Sendable ([String]) -> CommandemExec.Result,
                                 recorder: Recorder = Recorder()) -> (BotsModel, Recorder) {
        let m = BotsModel(run: { args in recorder.record(args); return handler(args) },
                          writeTemp: { recorder.write($0) })
        return (m, recorder)
    }

    // MARK: load and edit

    @MainActor func testOpenLoadsRolesFromTheVerbAndHistory() async {
        let (m, rec) = make { args in
            if args.starts(with: ["swarm", "template", "ls"]) { return Self.ok(Self.ls) }
            if args.starts(with: ["swarm", "template", "show"]) { return Self.ok(Self.show) }
            if args.starts(with: ["swarm", "template", "history"]) {
                return Self.ok(#"{"template_history":{"name":"bug-squad","versions":[{"name":"bug-squad","version":1,"revision":"abcdef123456","saved_at":"0001-01-01T00:00:00Z"}],"problems":[{"name":"bug-squad","version":2,"error":"bad toml"}]}}"#)
            }
            return Self.fail("unexpected")
        }
        await m.loadList()
        XCTAssertEqual(m.rows.map(\.name), ["bug-squad", "mine"])
        XCTAssertEqual(m.rows[0].sourceLabel, "Built-in")
        await m.open(m.rows[0])
        XCTAssertEqual(rec.calls[1], ["swarm", "template", "show", "bug-squad", "--version", "1", "--json"])
        let d = try! XCTUnwrap(m.draft)
        XCTAssertEqual(d.workers.count, 2)
        XCTAssertTrue(d.workers[0].leader)
        XCTAssertEqual(d.workers[1].agent, "codex")
        XCTAssertEqual(d.workers[1].loadout, "Fast Coding")
        XCTAssertEqual(d.workers[1].verify, "{{verify}}")
        XCTAssertEqual(d.caps.first { $0.key == "max_budget_usd" }?.value, .int(3))
        XCTAssertEqual(m.history.map(\.version), [2, 1])
        XCTAssertEqual(m.history[0].problem, "bad toml")
        XCTAssertEqual(m.openedFrom?.builtin, true)
        XCTAssertFalse(rec.onMain, "CLI work must not run on the main thread")
    }

    @MainActor func testLeaderMustBeExactlyOne() {
        var d = SquadronTemplateDraft.blank(name: "t")
        XCTAssertNil(d.leaderProblem)
        XCTAssertNil(d.saveBlockReason)
        let second = d.addWorker()
        XCTAssertNil(d.leaderProblem)
        d.workers[1].leader = true            // two marked
        XCTAssertNotNil(d.leaderProblem)
        XCTAssertNotNil(d.saveBlockReason)
        d.makeLeader(second)                  // moving the leader keeps it at one
        XCTAssertEqual(d.leaderCount, 1)
        XCTAssertTrue(d.workers[1].leader)
        XCTAssertFalse(d.workers[0].leader)
        d.removeWorker(second)                // removing the only leader leaves none
        XCTAssertEqual(d.leaderProblem, "Choose one squad leader.")
        d.workers.removeAll()
        XCTAssertEqual(d.leaderProblem, "Add at least one role.")
    }

    @MainActor func testBoundLoadoutEditsTheParameterDefaultAndKeepsTheBinding() throws {
        var d = try XCTUnwrap(SquadronTemplateDraft.decode(showOutput: Self.show))
        let leader = d.workers[0]
        XCTAssertEqual(d.loadoutParam(of: leader), "leader_loadout")
        XCTAssertEqual(d.effectiveLoadout(of: leader), "squad-leader")
        d.setLoadout("Strict Review", for: leader.id)
        XCTAssertEqual(d.workers[0].loadout, "{{leader_loadout}}")
        XCTAssertEqual(d.params.first { $0.name == "leader_loadout" }?.defaultValue, "Strict Review")
        let fixer = d.workers[1]
        XCTAssertNil(d.loadoutParam(of: fixer))
        d.setLoadout("Deep Research", for: fixer.id)
        XCTAssertEqual(d.workers[1].loadout, "Deep Research")
    }

    @MainActor func testTOMLKeepsRolesLeaderAndEscapes() throws {
        var d = try XCTUnwrap(SquadronTemplateDraft.decode(showOutput: Self.show))
        d.workers[1].verify = #"test "x" = 'y'"#
        let t = d.toml
        XCTAssertTrue(t.hasPrefix("name = \"bug-squad\"\n"))
        XCTAssertEqual(t.components(separatedBy: "[[worker]]").count - 1, 2)
        XCTAssertEqual(t.components(separatedBy: "leader = true").count - 1, 1)
        XCTAssertTrue(t.contains("[params.repo]\nrequired = true"))
        XCTAssertTrue(t.contains("[caps]\nmax_turns = 30\nmax_budget_usd = 3\nfanout = 5"))
        XCTAssertTrue(t.contains("task = '''\nLead the squad.\nReport one summary.'''"), "multi-line task stays readable")
        XCTAssertTrue(t.contains(#"verify = "test \"x\" = 'y'""#))
        XCTAssertEqual(TemplateTOML.string("a\u{1}b"), "\"a\\u0001b\"")
        XCTAssertEqual(TemplateTOML.string("\nlead"), "\"\\nlead\"", "a leading newline would be trimmed by a block string")
        // Written for the by-hand check that the real verb accepts it.
        try t.write(toFile: NSTemporaryDirectory() + "bots-emit-bug-squad.toml", atomically: true, encoding: .utf8)
        try SquadronTemplateDraft.blank(name: "blank-sample").toml
            .write(toFile: NSTemporaryDirectory() + "bots-emit-blank.toml", atomically: true, encoding: .utf8)
    }

    @MainActor func testTargetsTemplateIsReadOnly() throws {
        let json = #"{"template":{"definition":{"name":"t","targets":{"projects":["A"]},"task":{"text":"do it"}}}}"#
        let d = try XCTUnwrap(SquadronTemplateDraft.decode(showOutput: json))
        XCTAssertNotNil(d.unsupportedReason)
        XCTAssertNotNil(d.saveBlockReason)
    }

    @MainActor func testCopyNameAvoidsExistingNames() {
        XCTAssertEqual(BotsModel.copyName(of: "dev-team", existing: []), "dev-team-custom")
        XCTAssertEqual(BotsModel.copyName(of: "dev-team", existing: ["dev-team-custom"]), "dev-team-custom-2")
    }

    // MARK: save

    @MainActor func testSaveSendsTheExactRequestAndRefreshes() async {
        let (m, rec) = make { args in
            if args.starts(with: ["swarm", "template", "save"]) { return Self.ok(#"{"template_saved":{"name":"mine","version":3,"revision":"r"}}"#) }
            if args.starts(with: ["swarm", "template", "ls"]) { return Self.ok(Self.ls) }
            if args.starts(with: ["swarm", "template", "history"]) { return Self.ok(#"{"template_history":{"name":"mine","versions":[],"problems":[]}}"#) }
            return Self.fail("unexpected")
        }
        m.startBlank()
        m.draft?.name = "mine"
        XCTAssertTrue(m.canSave)
        await m.save()
        let save = try! XCTUnwrap(rec.calls.first)
        XCTAssertEqual(save, ["swarm", "template", "save", "mine", "--file", NSTemporaryDirectory() + "bots-test-1.toml", "--json"])
        XCTAssertEqual(rec.written, [m.draft!.toml])
        XCTAssertEqual(m.saveMessage, "Saved mine as version 3.")
        XCTAssertNil(m.saveError)
        XCTAssertTrue(rec.calls.contains(["swarm", "template", "ls", "--json"]), "the list refreshes after a save")
    }

    @MainActor func testVerbRefusalIsShownVerbatimAndNothingRefreshes() async {
        let msg = "commandem: unknown template key worker"
        let (m, rec) = make { _ in Self.fail(msg) }
        m.startBlank()
        m.draft?.name = "mine"
        await m.save()
        XCTAssertEqual(m.saveError, msg)
        XCTAssertNil(m.saveMessage)
        XCTAssertEqual(rec.calls.count, 1)
    }

    @MainActor func testSaveIsBlockedWithoutOneLeaderAndNeverCallsTheVerb() async {
        let (m, rec) = make { _ in Self.ok("{}") }
        m.startBlank()
        m.draft?.name = "mine"
        m.draft?.workers[0].leader = false
        XCTAssertFalse(m.canSave)
        await m.save()
        XCTAssertTrue(rec.calls.isEmpty)
    }

    // MARK: Apply to project

    @MainActor func testApplyAndClearUseTheDefaultVerb() async {
        let (m, rec) = make { args in
            if args.contains("--clear") { return Self.ok(#"{"template_default":{"project":"Alpha","template":""}}"#) }
            if args.count == 6 { return Self.ok(#"{"template_default":{"project":"Alpha","template":"dev-team"}}"#) }
            return Self.fail("commandem: template \"nope\" not found")
        }
        await m.applyToProject("Alpha", template: "dev-team")
        XCTAssertEqual(rec.calls[0], ["swarm", "template", "default", "Alpha", "dev-team", "--json"])
        XCTAssertEqual(m.defaultTemplate, "dev-team")
        XCTAssertEqual(m.defaultNote, "dev-team is now the default for Alpha.")
        await m.clearDefault(project: "Alpha")
        XCTAssertEqual(rec.calls[1], ["swarm", "template", "default", "Alpha", "--clear", "--json"])
        XCTAssertNil(m.defaultTemplate)
        await m.loadDefault(project: "Alpha")
        XCTAssertEqual(m.defaultError, "commandem: template \"nope\" not found", "a verb refusal is shown verbatim")
    }

    // MARK: launch sheet prefill

    @MainActor func testLaunchSheetOpensOnTheProjectDefault() async {
        let rec = Recorder()
        let m = SquadronLaunchModel { args in
            rec.record(args)
            if args.starts(with: ["swarm", "template", "ls"]) {
                return Self.ok(#"{"templates":[{"name":"alpha-first","latest":{"version":1}},{"name":"dev-team","latest":{"version":4}}]}"#)
            }
            if args.starts(with: ["swarm", "template", "default"]) { return Self.ok(#"{"template_default":{"project":"Harbor","template":"dev-team"}}"#) }
            if args.starts(with: ["swarm", "template", "show"]) {
                return Self.ok(#"{"template":{"content":"[params.repo]\nrequired = true\n[[worker]]\nproject = \"{{repo}}\"\ntask = \"t\"\n"}}"#)
            }
            return Self.fail("unexpected")
        }
        await m.loadTemplates(contextProject: "Harbor")
        XCTAssertEqual(m.selection.template, "dev-team")
        XCTAssertEqual(m.selection.version, 4)
        XCTAssertEqual(m.selection.project, "Harbor")
        XCTAssertEqual(m.prefillNote, "Opened with dev-team, the default template for Harbor.")
        XCTAssertTrue(rec.calls.contains(["swarm", "template", "default", "Harbor", "--json"]))
    }

    @MainActor func testLaunchSheetFallsBackWhenTheDefaultIsGoneOrUnset() async {
        func model(default name: String) -> SquadronLaunchModel {
            SquadronLaunchModel { args in
                if args.starts(with: ["swarm", "template", "ls"]) { return Self.ok(#"{"templates":[{"name":"alpha-first","latest":{"version":1}}]}"#) }
                if args.starts(with: ["swarm", "template", "default"]) { return Self.ok(#"{"template_default":{"project":"Harbor","template":"\#(name)"}}"#) }
                return Self.ok(#"{"template":{"content":""}}"#)
            }
        }
        let gone = model(default: "deleted-one")
        await gone.loadTemplates(contextProject: "Harbor")
        XCTAssertEqual(gone.selection.template, "alpha-first")
        XCTAssertNotNil(gone.prefillNote)
        let unset = model(default: "")
        await unset.loadTemplates(contextProject: "Harbor")
        XCTAssertEqual(unset.selection.template, "alpha-first")
        XCTAssertNil(unset.prefillNote)
        XCTAssertNil(unset.selection.project)
    }

    // MARK: a failed history read is not "no history" (UI audit 2026-12-03)

    @MainActor private func openWithHistory(_ history: @escaping @Sendable () -> CommandemExec.Result) async -> BotsModel {
        let (m, _) = make { args in
            if args.starts(with: ["swarm", "template", "ls"]) { return Self.ok(Self.ls) }
            if args.starts(with: ["swarm", "template", "show"]) { return Self.ok(Self.show) }
            if args.starts(with: ["swarm", "template", "history"]) { return history() }
            return Self.fail("unexpected")
        }
        await m.loadList()
        await m.open(m.rows[0])
        return m
    }

    @MainActor func testUndecodableHistoryShowsAReadFailureNotAnEmptyList() async {
        let m = await openWithHistory { Self.ok("not json") }
        XCTAssertNotNil(m.draft, "the template itself still opens")
        XCTAssertNotNil(m.historyError)
        XCTAssertTrue(m.history.isEmpty)
    }

    @MainActor func testFailedHistoryCommandShowsAReadFailure() async {
        let m = await openWithHistory { Self.fail("history exploded") }
        XCTAssertNotNil(m.historyError)
        XCTAssertTrue(m.historyError?.contains("history exploded") == true, m.historyError ?? "nil")
    }

    @MainActor func testReadableHistoryClearsAnEarlierFailureAndTrulyEmptyHistoryIsNotAnError() async {
        let m = await openWithHistory { Self.ok(#"{"template_history":{"name":"mine","versions":[],"problems":[]}}"#) }
        XCTAssertNil(m.historyError, "an empty but readable history is not a failure")
        XCTAssertTrue(m.history.isEmpty)
    }
}

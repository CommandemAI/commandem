import XCTest
import SwiftUI
@testable import CommandemMenuBar

final class DebriefTests: XCTestCase {
    private func plain(_ d: DebriefData) -> String { String(DebriefDoc.docText(d).characters) }

    func testFixturesDecode() {
        for json in [DebriefFixture.successWithGate, DebriefFixture.noGate, DebriefFixture.failed,
                     DebriefFixture.evidenceIncomplete, DebriefFixture.touchedRules] {
            XCTAssertNotNil(DebriefFixture.decoded(json))
        }
    }

    func testNoGateReadsUnverifiedNeverSuccess() throws {
        let t = plain(try XCTUnwrap(DebriefFixture.decoded(DebriefFixture.noGate)))
        XCTAssertTrue(t.contains("Unverified"))
        XCTAssertFalse(t.contains("Passed"))
        XCTAssertEqual(DebriefDoc.gateReading(nil).title, "Unverified")
        let none = try DebriefData.Gate(from: Self.decoder("{\"state\":\"none\"}"))
        XCTAssertEqual(DebriefDoc.gateReading(none).title, "Unverified")
    }

    func testVacuousSaysSo() throws {
        let t = plain(try XCTUnwrap(DebriefFixture.decoded(DebriefFixture.touchedRules)))
        XCTAssertTrue(t.contains("Unverified (vacuous)"))
        XCTAssertTrue(t.contains("Vacuous:"))
        XCTAssertTrue(t.contains("proves nothing"))
    }

    func testTouchedRulesFlaggedAndMissionWithoutGateWarned() throws {
        let t = plain(try XCTUnwrap(DebriefFixture.decoded(DebriefFixture.touchedRules)))
        XCTAssertTrue(t.contains("This run touched its own rules"))
        XCTAssertTrue(t.contains(".commandem/gates/sync-retry.json"))
        XCTAssertTrue(t.contains("No passing gate backs it"))
        let clean = plain(try XCTUnwrap(DebriefFixture.decoded(DebriefFixture.successWithGate)))
        XCTAssertFalse(clean.contains("touched its own rules"))
        XCTAssertTrue(clean.contains("backed by a passing gate"))
    }

    func testUnknownDiffIsNotAnEmptyRulesList() throws {
        let t = plain(try XCTUnwrap(DebriefFixture.decoded(DebriefFixture.evidenceIncomplete)))
        XCTAssertTrue(t.contains("What changed is unknown"))
        XCTAssertFalse(t.contains("touched its own rules"))
    }

    func testEvidenceIncompleteListsWhatIsMissing() throws {
        let t = plain(try XCTUnwrap(DebriefFixture.decoded(DebriefFixture.evidenceIncomplete)))
        XCTAssertTrue(t.contains("Incomplete"))
        XCTAssertTrue(t.contains("No receipt was written"))
    }

    func testFailedShowsSummaryAndCostNotReportedIsExplicit() throws {
        let t = plain(try XCTUnwrap(DebriefFixture.decoded(DebriefFixture.failed)))
        XCTAssertTrue(t.contains("WHY IT FAILED"))
        XCTAssertTrue(t.contains("1. The run used all 25 turns."))
        XCTAssertTrue(t.contains("the turn cap"))
        let nr = try DebriefData.Cost(from: Self.decoder("{\"state\":\"not_reported\"}"))
        XCTAssertEqual(DebriefDoc.costReading(nr), "Cost not reported")
        let est = try DebriefData.Cost(from: Self.decoder("{\"state\":\"not_reported\",\"est_usd\":3.0,\"est_state\":\"estimated\"}"))
        XCTAssertEqual(DebriefDoc.costReading(est), "Cost not reported (about $3.00 at list price (estimate))")
        let unk = try DebriefData.Cost(from: Self.decoder("{\"state\":\"not_reported\",\"est_state\":\"unknown_model\"}"))
        XCTAssertEqual(DebriefDoc.costReading(unk), "Cost not reported (no estimate (model price unknown))")
        let ns = try DebriefData.Cost(from: Self.decoder("{\"state\":\"not_reported\",\"est_state\":\"cache_split_unknown\"}"))
        XCTAssertEqual(DebriefDoc.costReading(ns), "Cost not reported (no estimate (cache split not recorded))")
    }

    func testUnknownEnumsShowAsUnknownNeverBlank() throws {
        let json = #"{"debrief":{"result":{"phase":"exploded","stopped_by":"cosmic_ray"},"gate":{"state":"holographic"},"changes":{"state":"quantum"},"cost":{"state":"free?"},"evidence":{"state":"weird"},"mission":{"changed_during_run":"maybe"},"mission_ref":"P@m-1"}}"#
        let d = try XCTUnwrap(DebriefFixture.decoded(json))
        let t = plain(d)
        XCTAssertTrue(t.contains("unknown (cosmic_ray)"))
        XCTAssertTrue(t.contains("unknown (holographic)"))
        XCTAssertTrue(t.contains("unknown (quantum)"))
        XCTAssertTrue(t.contains("unknown (free?)"))
        XCTAssertTrue(t.contains("unknown (weird)"))
        XCTAssertTrue(t.contains("unknown (maybe)"))
    }

    func testWrongTypedAndMissingFieldsDegrade() throws {
        let d = try XCTUnwrap(DebriefDoc.decode(Data(#"{"debrief":{"cost":{"usd":"lots"},"next":"nope","gate":7}}"#.utf8)))
        XCTAssertFalse(plain(d).isEmpty)
        XCTAssertNil(DebriefDoc.decode(Data("not json".utf8)))
    }

    func testContentCapsBoundLongText() throws {
        let long = String(repeating: "x", count: 50_000)
        let json = "{\"debrief\":{\"asked_for\":{\"task\":\"\(long)\"},\"failure_summary\":[\"\(long)\"]}}"
        let t = plain(try XCTUnwrap(DebriefFixture.decoded(json)))
        XCTAssertLessThan(t.count, DebriefDoc.docCap + 200)
        XCTAssertTrue(t.contains("more characters not shown"))
    }

    func testRoutesReuseExistingSurfaces() throws {
        let d = try XCTUnwrap(DebriefFixture.decoded(DebriefFixture.successWithGate))
        let byID = Dictionary(uniqueKeysWithValues: (d.next ?? []).map { ($0.id, $0) })
        XCTAssertEqual(DebriefDoc.route(for: byID["merge"]!, branch: "agent/x"), .branchReview)
        XCTAssertEqual(DebriefDoc.route(for: byID["discard"]!, branch: "agent/x"), .branchReview)
        XCTAssertEqual(DebriefDoc.route(for: byID["replay"]!, branch: nil), .replay)
        XCTAssertEqual(DebriefDoc.route(for: byID["retry"]!, branch: nil), .argv(["retry", "--run", "r-100"]))
        if case .unavailable(let why) = DebriefDoc.route(for: byID["park"]!, branch: nil) {
            XCTAssertEqual(why, "The Mission is already done.")
        } else { XCTFail("park should be unavailable") }
        // merge with no branch recorded is unavailable, not silently a no-op
        if case .unavailable = DebriefDoc.route(for: byID["merge"]!, branch: "") {} else { XCTFail() }
        // an argv that is not commandem is refused
        let bad = DebriefData.Choice(id: "x", argv: ["rm", "-rf", "/"])
        if case .unavailable = DebriefDoc.route(for: bad, branch: nil) {} else { XCTFail("must refuse non-commandem argv") }
    }

    func testMarkDoneSideEffectsDiscloseIssueClose() throws {
        let d = try XCTUnwrap(DebriefFixture.decoded(DebriefFixture.successWithGate))
        let m = try XCTUnwrap(d.next?.first { $0.id == "mark_done" })
        XCTAssertTrue((m.side_effects ?? "").contains("closes that issue"))
    }

    @MainActor func testViewRendersWithPreviewData() throws {
        let d = try XCTUnwrap(DebriefFixture.decoded(DebriefFixture.failed))
        let host = NSHostingView(rootView: DebriefView(model: CommandemModel(), runID: "r-100", previewData: d))
        host.frame = CGRect(x: 0, y: 0, width: 720, height: 660)
        host.layoutSubtreeIfNeeded()
        XCTAssertGreaterThan(host.fittingSize.width, 0)
    }

    @MainActor func testOpenDebriefIsTheSingleEntryPoint() {
        let m = CommandemModel()
        m.openDebrief(runID: "")
        XCTAssertNil(m.pendingDebriefRunID)
        m.openDebrief(runID: "r-9")
        XCTAssertEqual(m.pendingDebriefRunID, "r-9")
        XCTAssertEqual(m.pendingWindowCommand, "debrief")
    }

    /// Validates against Go's real sample once unit 6 provides it; skipped until then.
    func testRealSampleDecodesWhenPresent() throws {
        let path = NSString(string: "~/Library/Application Support/commandem/orchestration/evidence/claude-lanes-20261103/loop-design/debrief-sample.json").expandingTildeInPath
        guard let data = FileManager.default.contents(atPath: path) else { throw XCTSkip("debrief-sample.json not yet provided by unit 6") }
        let d = try XCTUnwrap(DebriefDoc.decode(data))
        XCTAssertEqual(d.run_id, "r-1")
        XCTAssertEqual(d.gate?.source, "outcome_gate")
        XCTAssertNotNil(d.mission?.note)
        XCTAssertTrue(d.next?.first { $0.id == "new_task" }?.needs_input?.hasPrefix("task") == true)
        XCTAssertEqual(d.next?.first { $0.id == "merge" }?.surface, "app")
        let t = plain(d)
        XCTAssertTrue(t.contains("touched its own rules"))
        XCTAssertTrue(t.contains("Checked by an outcome gate"))
        XCTAssertFalse(t.contains("unknown ("))
        for c in d.next ?? [] where c.available != false {
            if case .unavailable(let why) = DebriefDoc.route(for: c, branch: d.changes?.branch) { XCTFail("\(c.id): \(why)") }
        }
    }

    func testGateSourceNeverLetsVerifyCommandReadAsOutcomeGate() {
        XCTAssertTrue(DebriefDoc.gateSourceLabel("verify_command")!.contains("not an outcome gate"))
        XCTAssertEqual(DebriefDoc.gateSourceLabel("outcome_gate"), "Checked by an outcome gate")
        XCTAssertTrue(DebriefDoc.gateSourceLabel("grade")!.contains("does not check this work"))
        XCTAssertTrue(DebriefDoc.gateSourceLabel("telepathy")!.contains("unknown (telepathy)"))
        XCTAssertNil(DebriefDoc.gateSourceLabel("none"))
    }

    func testUnknownAndVacuousGateReadUnverified() throws {
        for st in ["unknown", "vacuous", "none"] {
            let g = try DebriefData.Gate(from: Self.decoder("{\"state\":\"\(st)\"}"))
            XCTAssertTrue(DebriefDoc.gateReading(g).title.hasPrefix("Unverified"), st)
        }
    }

    func testMissionNoteShown() throws {
        let json = #"{"debrief":{"mission_ref":"P@m-1","mission":{"status":"now","note":"status changes are not timestamped"}}}"#
        XCTAssertTrue(plain(try XCTUnwrap(DebriefFixture.decoded(json))).contains("status changes are not timestamped"))
    }

    func testNewTaskCollectsTextAndNeverRunsAsIs() throws {
        let c = DebriefData.Choice(id: "new_task", argv: ["commandem", "enqueue", "--mission", "Demo@m-1", "--", "Demo"],
                                   needs_input: "task text, appended as the last argument", runnable: false)
        XCTAssertEqual(DebriefDoc.route(for: c, branch: nil), .needsTask(["enqueue", "--mission", "Demo@m-1", "--", "Demo"]))
        let odd = DebriefData.Choice(id: "x", argv: ["commandem", "a"], needs_input: "photo")
        if case .unavailable = DebriefDoc.route(for: odd, branch: nil) {} else { XCTFail("unknown input must not run") }
        let notRunnable = DebriefData.Choice(id: "x", argv: ["commandem", "a"], runnable: false)
        if case .unavailable = DebriefDoc.route(for: notRunnable, branch: nil) {} else { XCTFail("runnable=false must not run") }
    }

    func testPassedOwnCheckIsNotBold() throws {
        let g = try DebriefData.Gate(from: Self.decoder(#"{"state":"passed","source":"verify_command"}"#))
        XCTAssertFalse(DebriefDoc.gateReading(g).bold)
        let og = try DebriefData.Gate(from: Self.decoder(#"{"state":"passed","source":"outcome_gate"}"#))
        XCTAssertTrue(DebriefDoc.gateReading(og).bold)
    }

    func testReceiptReasonsAreNeverPrintedRaw() {
        for raw in ["verified", "blocked", "done", "sentinel"] {
            XCTAssertNil(DebriefDoc.reasonText(raw, phase: "done"), raw)
        }
        XCTAssertEqual(DebriefDoc.reasonText("max-turns", phase: "failed"), "the turn cap was reached")
        // an unrecognised reason is shown only when the run failed
        XCTAssertNil(DebriefDoc.reasonText("weird_new_reason", phase: "done"))
        XCTAssertEqual(DebriefDoc.reasonText("weird_new_reason", phase: "failed"), "weird_new_reason")
    }

    func testLoadErrorTextIsPlain() {
        XCTAssertTrue(DebriefDoc.loadErrorText(stderr: "Subprocess exceeded its capture timeout.", exitCode: -1, runID: "r").contains("did not load"))
        XCTAssertTrue(DebriefDoc.loadErrorText(stderr: "commandem: run r-1 not found", exitCode: 1, runID: "r-1").contains("No Debrief exists for run r-1"))
        XCTAssertFalse(DebriefDoc.loadErrorText(stderr: "panic: boom\ngoroutine 1", exitCode: 2, runID: "r").contains("panic"))
    }

    func testUntilCommandAndVerifyPassWording() throws {
        XCTAssertTrue(DebriefDoc.gateSourceLabel("until_command")!.contains("--until"))
        let g = try DebriefData.Gate(from: Self.decoder(#"{"state":"passed","source":"verify_command"}"#))
        XCTAssertEqual(DebriefDoc.gateReading(g).detail, "The run's own check passed, not a task-specific gate.")
        let og = try DebriefData.Gate(from: Self.decoder(#"{"state":"passed","source":"outcome_gate","name":"g"}"#))
        XCTAssertEqual(DebriefDoc.gateReading(og).detail, "Gate g passed.")
    }

    func testVerifyURLSource() throws {
        XCTAssertEqual(DebriefDoc.gateSourceLabel("verify_url"), "Checked by the run's own URL check, not an outcome gate")
        let g = try DebriefData.Gate(from: Self.decoder(#"{"state":"passed","source":"verify_url"}"#))
        XCTAssertEqual(DebriefDoc.gateReading(g).detail, "The run's own check passed, not a task-specific gate.")
    }

    func testResultIsNotGreenJustBecauseDone() {
        let done = DebriefData.Result.make(phase: "done", stopped_by: "goal")
        XCTAssertEqual(DebriefDoc.resultReading(done).tone, .neutral)
        XCTAssertEqual(DebriefDoc.resultReading(.make(phase: "failed", stopped_by: "gate")).tone, .bad)
        // a missing or unknown stop reason says so plainly
        XCTAssertEqual(DebriefDoc.resultReading(.make(phase: "done", stopped_by: nil)).text, "Done. Stop reason not recorded.")
        XCTAssertEqual(DebriefDoc.resultReading(.make(phase: "done", stopped_by: "unknown")).text, "Done. Stop reason not recorded.")
        XCTAssertFalse(DebriefDoc.resultReading(.make(phase: "done", stopped_by: "goal")).text.contains("not recorded"))
    }

    func testOnlyAPassedOutcomeGateIsGreen() throws {
        let og = try DebriefData.Gate(from: Self.decoder(#"{"state":"passed","source":"outcome_gate"}"#))
        XCTAssertEqual(DebriefDoc.gateReading(og).tone, .good)
        for src in ["verify_command", "until_command", "verify_url", "grade", "unknown"] {
            let g = try DebriefData.Gate(from: Self.decoder("{\"state\":\"passed\",\"source\":\"\(src)\"}"))
            XCTAssertEqual(DebriefDoc.gateReading(g).tone, .neutral, src)
        }
    }

    func testMissionStatusWording() throws {
        func mission(_ json: String) throws -> DebriefData.Mission { try DebriefData.Mission(from: Self.decoder(json)) }
        for changed in ["no", "unknown"] {
            let r = DebriefDoc.missionReading(try mission("{\"status\":\"now\",\"changed_during_run\":\"\(changed)\"}"), ref: "P@m-1")
            XCTAssertTrue(r.text.hasPrefix("Mission status: now"), changed)
            XCTAssertFalse(r.text.contains("Status now"))
        }
        let yes = DebriefDoc.missionReading(try mission(#"{"status":"done","changed_during_run":"yes","changed_to":"done","backed_by_gate":"no"}"#), ref: "P@m-1")
        XCTAssertTrue(yes.text.hasPrefix("Mission status changed to done during this run"))
    }

    func testBaseNoteAndTruncatedRules() throws {
        let json = #"{"debrief":{"changes":{"state":"known","files":1,"base_note":"diff is against merge-base","touched_rules":["commandem.toml"],"touched_rules_truncated":true}}}"#
        let t = plain(try XCTUnwrap(DebriefFixture.decoded(json)))
        XCTAssertTrue(t.contains("diff is against merge-base"))
        XCTAssertTrue(t.contains("… and more"))
    }

    func testNewTaskRequiresDoubleDashSoTextCannotBecomeAFlag() {
        let c = DebriefData.Choice(id: "new_task", argv: ["commandem", "enqueue", "Demo"], needs_input: "task text")
        if case .unavailable = DebriefDoc.route(for: c, branch: nil) {} else { XCTFail("no -- must be unavailable") }
    }

    @MainActor func testRunIDValidation() {
        for ok in ["r-1", "node:abc_1.2", "A9"] { XCTAssertTrue(DebriefDoc.isValidRunID(ok), ok) }
        for bad in ["--help", "-x", "", "a b", "a/b", ".hidden", "a\nb"] { XCTAssertFalse(DebriefDoc.isValidRunID(bad), bad) }
        let m = CommandemModel()
        m.openDebrief(runID: "--help")
        XCTAssertNil(m.pendingDebriefRunID)
    }

    func testSchemaNewerAndRunMismatchNotes() throws {
        let d = try XCTUnwrap(DebriefDoc.decode(Data(#"{"debrief":{"schema_version":2,"run_id":"other"}}"#.utf8)))
        XCTAssertTrue(plain(d).contains("newer than this build"))
        XCTAssertNotNil(DebriefDoc.mismatch(d, requested: "r-1"))
        XCTAssertNil(DebriefDoc.mismatch(d, requested: "other"))
    }

    func testAppSurfaceChoicesWithEmptyArgvOpenBranchReview() {
        let m = DebriefData.Choice(id: "merge", argv: [], available: true, surface: "app")
        XCTAssertEqual(DebriefDoc.route(for: m, branch: "agent/x"), .branchReview)
    }

    /// Contract vocab: every entry in contract/vocab.json's debrief_* lists must read as a
    /// known value (never "unknown (raw)"). Falls back to the shipped lists when this
    /// branch's vocab.json predates unit 6.
    func testDebriefVocabEntriesAllRecognised() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let obj = (try? JSONSerialization.jsonObject(with: Data(contentsOf: url))) as? [String: Any] ?? [:]
        // After the rebase onto unit 6 the real lists exist: do not silently fall back.
        XCTAssertNotNil(obj["debrief_gate_states"], "contract/vocab.json lost its debrief_* lists")
        func list(_ k: String, _ fallback: [String]) -> [String] { (obj[k] as? [String]) ?? fallback }
        for g in list("debrief_gate_states", ["passed", "failed", "vacuous", "none", "unknown"]) {
            let gate = try DebriefData.Gate(from: Self.decoder("{\"state\":\"\(g)\"}"))
            XCTAssertFalse(DebriefDoc.gateReading(gate).title.contains("(unknown ("), g)
        }
        for g in list("debrief_gate_sources", ["outcome_gate", "verify_command", "until_command", "verify_url", "grade", "none", "unknown"]) {
            XCTAssertFalse((DebriefDoc.gateSourceLabel(g) ?? "").contains("unknown ("), g)
        }
        for g in list("debrief_stopped_by", ["goal", "gate", "turn_cap", "budget_cap", "kill", "error", "unknown"]) {
            XCTAssertFalse(DebriefDoc.stoppedBy(g).hasPrefix("unknown ("), g)
        }
        for g in list("debrief_change_states", ["known", "none", "unknown"]) {
            let c = try DebriefData.Changes(from: Self.decoder("{\"state\":\"\(g)\"}"))
            XCTAssertFalse(DebriefDoc.changesReading(c).contains("unknown ("), g)
        }
        for g in list("debrief_evidence_states", ["recorded", "incomplete", "unknown"]) {
            let json = "{\"debrief\":{\"evidence\":{\"state\":\"\(g)\"}}}"
            XCTAssertFalse(plain(try XCTUnwrap(DebriefFixture.decoded(json))).contains("unknown ("), g)
        }
        let known: Set<String> = ["merge", "discard", "replay", "mark_done", "retry", "new_task", "park"]
        for g in list("debrief_next_ids", Array(known)) { XCTAssertTrue(known.contains(g), "unhandled next id \(g)") }
    }

    static func decoder(_ json: String) throws -> Decoder {
        struct Box: Decodable { let d: Decoder; init(from decoder: Decoder) throws { d = decoder } }
        return try JSONDecoder().decode(Box.self, from: Data(json.utf8)).d
    }

    /// stopped_by "gate" on a failed run must not claim more than the recorded reason says.
    func testFailedGateStopLineKeysOnReason() throws {
        func line(_ reason: String) -> String {
            DebriefDoc.resultReading(DebriefData.Result.make(phase: "failed", stopped_by: "gate", reason: reason)).text
        }
        XCTAssertTrue(line("gate-rejected").contains("Its check failed."))
        XCTAssertTrue(line("gate-vacuous").contains("Its check ran but could not confirm the work."))
        XCTAssertTrue(line("gate-inconclusive").contains("Its check ran but could not confirm the work."))
        XCTAssertTrue(line("gate-tampered").contains("Its check was tampered with."))
        for reason in ["gate-rejected", "gate-vacuous", "gate-inconclusive", "gate-tampered"] {
            XCTAssertFalse(line(reason).contains("Stopped when its own check failed"), reason)
            XCTAssertFalse(line(reason).contains("Because gate-"), "raw receipt reason printed: \(reason)")
        }
        XCTAssertFalse(line("verify-failed").contains("tampered"))
    }

    func testNoCheckoutDirtyReading() {
        XCTAssertEqual(DebriefDoc.dirtyReading("no_checkout"), "No checkout of this branch remains.")
        XCTAssertEqual(DebriefDoc.dirtyReading("no"), "The working tree was left clean.")
        XCTAssertFalse((DebriefDoc.dirtyReading("no_checkout") ?? "").contains("clean"))
    }
}

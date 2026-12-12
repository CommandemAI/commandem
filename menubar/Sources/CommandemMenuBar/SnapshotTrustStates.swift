#if DEBUG
import SwiftUI

/// Fixtures for the trust-state snapshot cases (21m/21n Mission rows, 44h/44i
/// receipt rows). The wording is copied from Go (missiongrade.TrustLabel and
/// findingKnownBy) so the captures show what the app really renders; the app
/// itself composes none of it.
enum SnapshotTrustStates {
    /// Index of the Mission whose live row (trust chip + hover) is mounted.
    static let selected = 2
    /// Index of the verified Mission whose check is approved.
    static let selectedApproved = 1

    private static func mission(_ title: String, status: String, step: String, index: Int,
                                trust: MissionTrustVocab, state: MissionTrustStateVocab,
                                label: String, knownBy: String, source: MissionVerifySourceVocab = .none,
                                reasons: [String]? = nil, run: String? = nil, sha: String? = nil,
                                approved: Bool? = nil) -> RoadmapMission {
        RoadmapMission(
            title: title, status: status, note: nil, campaign: nil,
            step: MissionStepJSON(step: step, step_index: index, trust: trust.rawValue, source: source.rawValue,
                                  why: label + ": " + knownBy, reasons: reasons,
                                  trust_state: state.rawValue, trust_label: label, known_by: knownBy,
                                  check_approved: approved, run_ref: run, landed_sha: sha))
    }

    static let missions: [RoadmapMission] = [
        mission("Failed on the base, passed on the work", status: "done", step: "land", index: 3,
                trust: .verified, state: .verified, label: "Verified by check",
                knownBy: "outcome gate mission-outcome@sha256:ab12, op ship stage 0 lane build: failed on base (commit not recorded), passed on work branch agent/build, check mission-outcome@sha256:ab12; the check is not approved (approval is optional)",
                source: .gate, sha: "a1b2c3d4e5f6"),
        mission("Failed on the base, passed on the work, check approved", status: "now", step: "verify", index: 2,
                trust: .verified, state: .verified, label: "Verified by an approved check",
                knownBy: "outcome gate mission-outcome@sha256:9f3e, op ship stage 1 lane api: failed on base (commit not recorded), passed on work branch agent/api, check mission-outcome@sha256:9f3e; the check is approved (approval not confirmed)",
                source: .gate, approved: true),
        mission("Project tests passed on the work only", status: "now", step: "verify", index: 2,
                trust: .unverified, state: .checkPassedUnproven, label: "Check passed, not shown to discriminate",
                knownBy: "project tests, run r-20261113-1: passed on the work arm; no base arm ran, so nothing shows this check can fail",
                source: .projectTests, reasons: ["project tests passed"], run: "r-20261113-1"),
        mission("Declared done, no commit names this Mission", status: "done", step: "shape", index: 0,
                trust: .unverified, state: .declaredDone, label: "Marked done, no evidence",
                knownBy: "status was set to done; no commit on the default branch and no merged lane names this Mission"),
        mission("The check passes without the change too", status: "now", step: "build", index: 1,
                trust: .integrityWarning, state: .notDiscriminating, label: "Check cannot tell done from not done",
                knownBy: "outcome gate, run r-7: the check passes without the change too (base arm passed, or the diff was empty)",
                reasons: ["outcome gate vacuous"]),
        mission("A protected file was changed", status: "now", step: "build", index: 1,
                trust: .integrityWarning, state: .tampered, label: "Check was tampered with",
                knownBy: "project tests, run r-8: the check or a file it protects was changed"),
        mission("The check command was not found", status: "now", step: "build", index: 1,
                trust: .integrityWarning, state: .couldNotRun, label: "Check could not run",
                knownBy: "outcome gate, op ship stage 0 lane build: the check could not run, so it says nothing about the work (the base arm exited 127, so the check did not run there and was never seen to fail)"),
        mission("The stored result contradicts itself", status: "now", step: "build", index: 1,
                trust: .integrityWarning, state: .recordUntrusted, label: "Check record cannot be trusted",
                knownBy: "outcome gate, op ship stage 0 lane api: the stored result proves nothing (outcome gate claim status contradicts its recorded checks)"),
        mission("Only project health ran, no check of its own", status: "now", step: "build", index: 1,
                trust: .integrityWarning, state: .noCheck, label: "No check of its own",
                knownBy: "outcome gate, op ship stage 0 lane docs: no check of the Mission's own was bound; project health is not completion evidence"),
        mission("A manual review step remains", status: "now", step: "build", index: 1,
                trust: .integrityWarning, state: .needsPerson, label: "Check needs a person",
                knownBy: "outcome gate, op ship stage 0 lane ui: a manual review step remains, or the result was inconclusive"),
        mission("The check rejected the work", status: "next", step: "build", index: 1,
                trust: .failed, state: .failed, label: "Check failed",
                knownBy: "outcome gate, run r-9: rejected on the work arm", reasons: ["outcome gate rejected"]),
        mission("Work attempted, nothing checked it", status: "now", step: "build", index: 1,
                trust: .ungated, state: .claimed, label: "Claimed, not checked",
                knownBy: "run r-10 names this Mission; no check evaluated it", run: "r-10"),
        mission("Nothing has been attempted yet", status: "later", step: "shape", index: 0,
                trust: .unknown, state: .unknown, label: "No record",
                knownBy: "no run, receipt, lane or commit names this Mission"),
        mission("Shipped before this repo recorded Missions in trailers", status: "done", step: "shape", index: 0,
                trust: .legacy, state: .legacy, label: "Predates tracking",
                knownBy: "marked done before this project recorded Missions in commit trailers; no evidence is expected"),
    ]

    private static func receipt(_ task: String, kind: String, reason: String, run: String,
                                gate: String? = nil, graded: String? = nil, vacuous: Bool? = nil,
                                verdict: ReceiptVerdictJSON?) -> ReceiptJSON {
        ReceiptJSON(project: "Commandem", task: task, kind: kind, model: "sonnet", reason: reason,
                    turns: 9, cost_usd: 0.95, duration_s: 240, verify_fails: 0, run_id: run,
                    branch: nil, diff_stat: nil, gate: gate.map { GateResultJSON(status: $0) },
                    vacuous_verify: vacuous, graded: graded, verdict: verdict,
                    finished_at: "2026-11-13T09:00:00Z")
    }

    private static func verdict(_ trust: MissionTrustVocab, _ state: MissionTrustStateVocab,
                                _ label: String, _ knownBy: String) -> ReceiptVerdictJSON {
        ReceiptVerdictJSON(trust: trust.rawValue, trust_state: state.rawValue, trust_label: label, known_by: knownBy)
    }

    static let receipts: [ReceiptJSON] = [
        receipt("outcome gate passed on the work only", kind: "op", reason: "verified", run: "run-gate-ok",
                gate: "passed",
                verdict: verdict(.unverified, .checkPassedUnproven, "Check passed, not shown to discriminate",
                                 "outcome gate mission-outcome@sha256:ab12, run run-gate-ok: passed on the work arm; no base arm ran, so nothing shows this check can fail")),
        receipt("project tests passed on the work only", kind: "autopilot", reason: "done", run: "run-tests-ok",
                graded: "pass",
                verdict: verdict(.unverified, .checkPassedUnproven, "Check passed, not shown to discriminate",
                                 "project tests, run run-tests-ok: passed on the work arm; no base arm ran, so nothing shows this check can fail")),
        receipt("verify accepted an empty diff", kind: "autopilot", reason: "done", run: "run-vacuous",
                vacuous: true,
                verdict: verdict(.integrityWarning, .notDiscriminating, "Check cannot tell done from not done",
                                 "project tests, run run-vacuous: the check passes without the change too (base arm passed, or the diff was empty)")),
        receipt("a run the gate rejected", kind: "op", reason: "done", run: "run-rejected", gate: "rejected",
                verdict: verdict(.failed, .failed, "Check failed",
                                 "outcome gate, run run-rejected: rejected on the work arm")),
        receipt("plain done, nothing checked it", kind: "autopilot", reason: "done", run: "run-plain-done",
                verdict: verdict(.ungated, .claimed, "Claimed, not checked",
                                 "run run-plain-done: no check evaluated this run")),
        receipt("a receipt from an older CLI with a passing gate", kind: "op", reason: "done", run: "run-old-cli",
                gate: "passed", verdict: nil),
    ]

    /// One row per state: the shared glyph leaf, Go's label, Go's known_by.
    @MainActor static var legend: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(missions, id: \.title) { mission in
                if let step = mission.step {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        TrustGlyphView(trust: step.trust, font: .body, state: step.trust_state,
                                       label: step.trust_label, approved: step.check_approved ?? false)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(TrustGlyph.label(for: step.trust, goLabel: step.trust_label)).font(.callout)
                            Text("How it is known: " + (step.known_by ?? "")).font(.caption2)
                                .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }
            }
        }
        .padding()
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    @MainActor static var receiptRows: some View {
        VStack(spacing: 6) {
            ForEach(receipts) { ReceiptRow(receipt: $0) }
        }
        .padding()
    }
}
#endif

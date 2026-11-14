import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission m-fed79cd3 Slice 4/5: the trust-glyph vocabulary + the fix for
/// the done/verified collapse the design doc convicted at
/// `ReceiptsView.swift`'s `receiptReasonColor` (~415-418, pre-fix) and
/// `CommandemDialogs.swift`'s `agentPhaseColor` (~37, pre-fix). Both used to
/// map a plain "done" and an evidenced "verified" to the SAME
/// `StatusPalette.good` regardless of whether anything was ever actually
/// evaluated -- reading the pre-fix bodies confirms the collapse (this test
/// file is the red-first record: reverting either fix reproduces it).
final class MissionTrustGlyphTests: XCTestCase {

    private func receipt(_ json: String) -> ReceiptJSON {
        try! JSONDecoder().decode(ReceiptJSON.self, from: Data(json.utf8))
    }

    // A receipt as `queue --receipts --json` sends it since 2026-11-13: the
    // stored fields plus Go's `verdict` carrying the trust state. `extra` is
    // the receipt's own evidence fields (gate, graded, ...), which the app
    // must NOT read to decide trust.
    private func receipt(reason: String = "done", extra: String = "", trust: String,
                         state: MissionTrustStateVocab, label: String, knownBy: String) -> ReceiptJSON {
        receipt(#"""
        {"project":"P","task":"t","kind":"op","reason":"\#(reason)","finished_at":"2026-11-13T00:00:00Z"\#(extra),
         "verdict":{"outcome":"unverified","gate_state":"passed","gate_source":"outcome_gate",
                    "trust":"\#(trust)","trust_state":"\#(state.rawValue)",
                    "trust_label":"\#(label)","known_by":"\#(knownBy)"}}
        """#)
    }

    private let unprovenLabel = "Check passed, not shown to discriminate"
    private let unprovenKnownBy = "outcome gate mission-outcome@sha256:ab12, run r-1: passed on the work arm; no base arm ran, so nothing shows this check can fail"

    // THE audit finding (2026-11-13): a receipt whose gate or project test
    // passed with no base arm read "verified" because Swift re-derived the
    // word from the gate and grade fields. The row now shows Go's state.
    // The fixtures keep the passing gate AND grade on the receipt so the old
    // derivation, if it came back, would turn these red.
    func testPassedCheckWithNoBaseArmNeverReadsVerified() {
        for extra in [#","gate":{"status":"passed"}"#, #","graded":"pass""#] {
            let r = receipt(extra: extra, trust: MissionTrustVocab.unverified.rawValue,
                            state: .checkPassedUnproven, label: unprovenLabel, knownBy: unprovenKnownBy)
            let t = receiptTrust(r)
            XCTAssertEqual(MissionTrustStateVocab.from(t.state), .checkPassedUnproven)
            XCTAssertNotEqual(t.trust, MissionTrustVocab.verified.rawValue)
            XCTAssertEqual(receiptDisplayLabel(r), unprovenLabel)
            XCTAssertFalse(receiptDisplayLabel(r).lowercased().contains("verified"))
            XCTAssertNotEqual(receiptReasonColor(r), TrustGlyph.forTrust(MissionTrustVocab.verified.rawValue).color,
                "an unproven pass must not be painted the verified colour")
            let hover = receiptTrustHover(t)
            XCTAssertTrue(hover.contains("How it is known: " + unprovenKnownBy), hover)
            XCTAssertFalse(hover.contains("\u{2014}"), "no em-dash in user-facing strings")
        }
    }

    // The stop reason "verified" only means the in-loop verify command
    // passed. It is never shown as the word; the trust label is.
    func testVerifiedStopReasonIsNotShownAsTheWord() {
        let r = receipt(reason: "verified", trust: MissionTrustVocab.unverified.rawValue,
                        state: .checkPassedUnproven, label: unprovenLabel, knownBy: unprovenKnownBy)
        XCTAssertEqual(receiptDisplayLabel(r), unprovenLabel)
    }

    // No rule in Swift: a receipt from a CLI that sent no trust state says
    // so, even when its own gate passed. Guessing from the gate is exactly
    // the second copy of the rule this change removed.
    func testReceiptWithoutGoTrustStateIsNotGuessedFromItsGate() {
        let old = receipt(#"""
        {"project":"P","task":"t","kind":"op","reason":"done","finished_at":"2026-10-21T00:00:00Z",
         "gate":{"status":"passed"},"graded":"pass"}
        """#)
        let t = receiptTrust(old)
        XCTAssertNil(t.state)
        XCTAssertEqual(t.trust, MissionTrustVocab.unknown.rawValue)
        XCTAssertEqual(receiptDisplayLabel(old), ReceiptTrustFallback.label)
        XCTAssertFalse(receiptDisplayLabel(old).lowercased().contains("verified"))
        XCTAssertEqual(TrustGlyph.forState(t.state, trust: t.trust).shape, .questionMark)
        // A verdict object with no trust fields (a CLI between the two
        // changes) is the same case.
        let partial = receipt(#"""
        {"project":"P","task":"t","kind":"op","reason":"done","finished_at":"2026-10-21T00:00:00Z",
         "gate":{"status":"passed"},"verdict":{"outcome":"verified","gate_state":"passed","gate_source":"outcome_gate"}}
        """#)
        XCTAssertEqual(receiptDisplayLabel(partial), ReceiptTrustFallback.label)
    }

    // The done/verified collapse (Mission m-fed79cd3) stays closed: a run
    // nothing checked, a run whose check passed unproven, a hollow check and
    // a failed check all read differently, in label and in colour.
    func testReceiptStatesStayDistinct() {
        let claimed = receipt(trust: MissionTrustVocab.ungated.rawValue, state: .claimed,
                              label: "Claimed, not checked", knownBy: "run r-1: no check evaluated this run")
        let unproven = receipt(trust: MissionTrustVocab.unverified.rawValue, state: .checkPassedUnproven,
                               label: unprovenLabel, knownBy: unprovenKnownBy)
        let hollow = receipt(reason: "verified", trust: MissionTrustVocab.integrityWarning.rawValue,
                             state: .notDiscriminating, label: "Check cannot tell done from not done",
                             knownBy: "project tests, run r-1: the check passes without the change too")
        let failed = receipt(trust: MissionTrustVocab.failed.rawValue, state: .failed,
                             label: "Check failed", knownBy: "outcome gate, run r-1: rejected on the work arm")
        let all = [claimed, unproven, hollow, failed]
        XCTAssertEqual(Set(all.map(receiptDisplayLabel)).count, 4)
        XCTAssertEqual(receiptReasonColor(hollow), StatusPalette.warn)
        XCTAssertEqual(receiptReasonColor(failed), StatusPalette.bad)
        XCTAssertEqual(receiptReasonColor(unproven), StatusPalette.info)
        XCTAssertNotEqual(receiptReasonColor(claimed), receiptReasonColor(unproven))
    }

    // The glyph set (owner decision 2026-11-13): verified, verified with
    // an approved check (the same check and colour plus a small mark), and
    // the unproven pass, which is neither the hollow ring of declared_done
    // nor the verified check. Colours are palette tokens.
    func testVerifiedApprovedAndUnprovenGlyphsAreDistinct() {
        let unverified = MissionTrustVocab.unverified.rawValue
        let verifiedWord = MissionTrustVocab.verified.rawValue
        let declared = TrustGlyph.forState(MissionTrustStateVocab.declaredDone.rawValue, trust: unverified)
        let unproven = TrustGlyph.forState(MissionTrustStateVocab.checkPassedUnproven.rawValue, trust: unverified)
        let verified = TrustGlyph.forState(MissionTrustStateVocab.verified.rawValue, trust: verifiedWord)
        let approved = TrustGlyph.forState(MissionTrustStateVocab.verified.rawValue, trust: verifiedWord, approved: true)
        XCTAssertEqual(declared.shape, .hollowRing)
        XCTAssertEqual(verified.shape, .filledCheck)
        let shapes = [declared.shape, unproven.shape, verified.shape, approved.shape]
        XCTAssertEqual(Set(shapes).count, 4, "\(shapes)")
        XCTAssertEqual(Set(shapes.map(TrustGlyph.character(for:))).count, 4)
        // The seal is the one verified symbol. Approved is the same seal
        // plus a small extra mark; nothing else may draw the seal.
        XCTAssertEqual(TrustGlyph.systemImage(for: verified.shape), "checkmark.seal.fill")
        XCTAssertEqual(TrustGlyph.systemImage(for: approved.shape), TrustGlyph.systemImage(for: verified.shape))
        XCTAssertNil(TrustGlyph.extraMark(for: verified.shape))
        XCTAssertNotNil(TrustGlyph.extraMark(for: approved.shape))
        for state in MissionTrustStateVocab.allCases where state != .verified {
            for word in MissionTrustVocab.allCases where word != .verified {
                let g = TrustGlyph.forState(state.rawValue, trust: word.rawValue, approved: true)
                XCTAssertNotEqual(TrustGlyph.systemImage(for: g.shape), "checkmark.seal.fill",
                                  "\(state.rawValue)/\(word.rawValue) draws the verified seal")
                XCTAssertNil(TrustGlyph.extraMark(for: g.shape))
            }
        }
        XCTAssertNotEqual(TrustGlyph.systemImage(for: unproven.shape), TrustGlyph.systemImage(for: verified.shape))
        XCTAssertNotEqual(TrustGlyph.systemImage(for: unproven.shape), TrustGlyph.systemImage(for: declared.shape))
        XCTAssertEqual(unproven.color, StatusPalette.info)
        // Approval is a mark on verified, not another colour family.
        XCTAssertEqual(approved.color, verified.color)
        XCTAssertEqual(approved.color, StatusPalette.good)
        XCTAssertTrue(TrustGlyph.character(for: approved.shape).hasPrefix(TrustGlyph.character(for: verified.shape)))
        // Neither may collide with any coarse card-word shape.
        let coarse = Set(MissionTrustVocab.allCases.map { TrustGlyph.forTrust($0.rawValue).shape })
        XCTAssertFalse(coarse.contains(unproven.shape))
        XCTAssertFalse(coarse.contains(approved.shape))
        // The approved mark belongs to verified only: it cannot dress up
        // another state, whatever flag arrives with it.
        XCTAssertEqual(TrustGlyph.forState(MissionTrustStateVocab.checkPassedUnproven.rawValue,
                                           trust: unverified, approved: true).shape, unproven.shape)
        XCTAssertEqual(TrustGlyph.forState(MissionTrustStateVocab.claimed.rawValue,
                                           trust: MissionTrustVocab.ungated.rawValue, approved: true).shape, .dash)
        // An older CLI (no state) keeps the card-word glyph.
        XCTAssertEqual(TrustGlyph.forState(nil, trust: unverified).shape, .hollowRing)
        XCTAssertEqual(TrustGlyph.forState(nil, trust: verifiedWord).shape, .filledCheck)
    }

    // The snapshot legend (21p) and Mission list (21m/21n) cover every trust
    // state. Audit 2026-11-13: it covered 9 of 13.
    func testSnapshotLegendCoversEveryTrustState() {
        let shown = Set(SnapshotTrustStates.missions.compactMap { $0.step?.trust_state })
        XCTAssertEqual(shown, Set(MissionTrustStateVocab.allCases.map(\.rawValue)))
        XCTAssertTrue(SnapshotTrustStates.missions.contains { $0.step?.check_approved == true })
    }

    // The Mission row's document glyph follows the named state and the mark.
    func testMissionProgressRunUsesTheNamedState() {
        func run(_ trust: MissionTrustVocab, _ state: MissionTrustStateVocab?, approved: Bool? = nil) -> String {
            String(RoadmapView.missionProgressRun(MissionStepJSON(
                step: "verify", step_index: 2, trust: trust.rawValue,
                trust_state: state?.rawValue, check_approved: approved)).characters)
        }
        XCTAssertNotEqual(run(.unverified, nil), run(.unverified, .checkPassedUnproven))
        XCTAssertEqual(run(.unverified, nil), run(.unverified, .declaredDone))
        XCTAssertNotEqual(run(.verified, .verified), run(.verified, .verified, approved: true))
        XCTAssertEqual(run(.verified, .verified), run(.verified, .verified, approved: false))
    }

    // Decode contract for the three additive step fields: present, they
    // round-trip; absent (a CLI before 2026-11-13), the step still decodes.
    func testMissionStepDecodesTrustStateFields() throws {
        let data = Data(#"""
        {"step":"verify","step_index":2,"trust":"unverified","source":"project_tests","why":"w",
         "trust_state":"check_passed_unproven","trust_label":"Check passed, not shown to discriminate",
         "known_by":"project tests, run r-1: passed on the work arm; no base arm ran, so nothing shows this check can fail"}
        """#.utf8)
        let step = try JSONDecoder().decode(MissionStepJSON.self, from: data)
        XCTAssertEqual(MissionTrustStateVocab.from(step.trust_state), .checkPassedUnproven)
        XCTAssertEqual(step.trust_label, unprovenLabel)
        XCTAssertEqual(step.known_by?.hasPrefix("project tests, run r-1"), true)
        XCTAssertNil(step.check_approved)
        let approved = try JSONDecoder().decode(MissionStepJSON.self, from: Data(#"""
        {"step":"verify","step_index":2,"trust":"verified","source":"gate","why":"w",
         "trust_state":"verified","trust_label":"Verified by an approved check","known_by":"k","check_approved":true}
        """#.utf8))
        XCTAssertEqual(approved.check_approved, true)
        XCTAssertEqual(try JSONDecoder().decode(MissionStepJSON.self, from: JSONEncoder().encode(approved)), approved)
        let again = try JSONDecoder().decode(MissionStepJSON.self, from: JSONEncoder().encode(step))
        XCTAssertEqual(again, step)

        let old = try JSONDecoder().decode(MissionStepJSON.self, from: Data(#"""
        {"step":"land","step_index":3,"trust":"ungated","source":"none","why":"landed, nothing evaluated it"}
        """#.utf8))
        XCTAssertNil(old.trust_state)
        XCTAssertNil(old.trust_label)
        XCTAssertNil(old.known_by)
        XCTAssertNil(old.check_approved)
        XCTAssertEqual(old.trust, "ungated")
    }

    // "How it is known" text: Go's label and known_by when sent, the older
    // `why` otherwise. Used by the Mission chip, the document glyph's
    // tooltip, the Plan board step cell and the receipt row.
    func testHoverTextPrefersKnownBy() {
        let withKnown = TrustGlyph.hoverText(label: unprovenLabel, knownBy: "project tests, run r-1: passed",
                                             fallback: "older why", reasons: ["project tests passed"])
        XCTAssertEqual(withKnown,
            unprovenLabel + "\nHow it is known: project tests, run r-1: passed\nproject tests passed")
        XCTAssertEqual(TrustGlyph.hoverText(label: nil, knownBy: nil, fallback: "older why"), "older why")
        XCTAssertEqual(PlanBoardSteps.help(MissionStepJSON(step: "verify", step_index: 2, trust: "unverified",
                                                           why: "older why", trust_label: unprovenLabel,
                                                           known_by: "project tests, run r-1: passed")),
            unprovenLabel + "\nHow it is known: project tests, run r-1: passed")
        XCTAssertEqual(TrustGlyph.label(for: "unverified", goLabel: unprovenLabel), unprovenLabel)
        XCTAssertEqual(TrustGlyph.label(for: "unverified", goLabel: nil), "Unverified")
    }

    // Review shows the same label and, as its secondary line, how it is known.
    func testReviewRowCarriesKnownByLine() {
        let row = ReviewRow(id: "r-1", kind: .branch, project: "P", headline: "task",
                            verdict: unprovenLabel, knownBy: unprovenKnownBy)
        let text = String(ReviewDoc.rowText(row, now: Date()).characters)
        XCTAssertTrue(text.contains(unprovenLabel), text)
        XCTAssertTrue(text.contains("How it is known: outcome gate mission-outcome@sha256:ab12"), text)
        let bare = ReviewRow(id: "r-2", kind: .branch, project: "P", headline: "task", verdict: "Trust not reported")
        XCTAssertFalse(String(ReviewDoc.rowText(bare, now: Date()).characters).contains("How it is known"))
    }

    // Every trust state maps to a DISTINCT shape -- a collapse here would
    // silently make two different evidence states look identical again,
    // exactly the bug class this Mission exists to close.
    func testTrustGlyphShapesAreAllDistinct() {
        let shapes = MissionTrustVocab.allCases.map { TrustGlyph.forTrust($0.rawValue).shape }
        XCTAssertEqual(Set(shapes).count, shapes.count, "every mission_trust value must render a DISTINCT glyph shape")
    }

    // `legacy` (owner decision 2026-10-21, "sure add the glyphs to legacy
    // missions"): it DOES render, but strictly the lowest-weight color of
    // every trust state.
    func testLegacyRendersAGlyphAtTheLowestWeight() {
        let (shape, color) = TrustGlyph.forTrust(MissionTrustVocab.legacy.rawValue)
        XCTAssertEqual(shape, .archive)
        XCTAssertNotEqual(TrustGlyph.character(for: shape), "", "legacy must draw a character, not nothing")
        XCTAssertNotEqual(shape, TrustGlyph.forTrust(MissionTrustVocab.ungated.rawValue).shape,
            "legacy must not collapse onto ungated's shape")
        XCTAssertNotEqual(shape, TrustGlyph.forTrust(MissionTrustVocab.unverified.rawValue).shape,
            "legacy must not collapse onto unverified's shape")
        // Lowest weight: dimmer than the plain .secondary every other
        // neutral-toned state uses.
        XCTAssertEqual(color, Color.secondary.opacity(0.55))
    }

    // agentPhaseColor (Mission m-fed79cd3 fix): a bare `.done` phase with NO
    // trust evidence must not render the same confident green as one a
    // gate/test actually verified.
    func testAgentPhaseColorDoneWithoutTrustDiffersFromVerified() {
        let noEvidence = agentPhaseColor("done")
        let verified = agentPhaseColor("done", trust: MissionTrustVocab.verified.rawValue)
        XCTAssertNotEqual(noEvidence, verified)
        XCTAssertEqual(noEvidence, TrustGlyph.forTrust(MissionTrustVocab.ungated.rawValue).color)
        XCTAssertEqual(verified, StatusPalette.good)
    }

    // missionProgressRun (the Roadmap document glyph, Slice 5): nil step
    // draws nothing; every real step draws a track + a glyph character,
    // including legacy (post owner-decision reversal).
    func testMissionProgressRunDrawsNothingForNilStep() {
        XCTAssertEqual(String(RoadmapView.missionProgressRun(nil).characters), "")
    }

    func testMissionProgressRunDrawsADistinctGlyphPerTrust() {
        var seen = Set<String>()
        for t in MissionTrustVocab.allCases {
            let step = MissionStepJSON(step: "build", step_index: 1, trust: t.rawValue)
            let s = String(RoadmapView.missionProgressRun(step).characters)
            XCTAssertFalse(s.isEmpty, "\(t.rawValue) must draw something (the step-track dots at minimum)")
            seen.insert(s)
        }
        XCTAssertEqual(seen.count, MissionTrustVocab.allCases.count,
            "every trust value must render a visibly distinct document run")
    }

    // Decode contract: RoadmapMission's additive `step` key round-trips the
    // full Result shape (Mission m-fed79cd3 Slice 4), tolerant of an older
    // CLI that omits it entirely.
    func testRoadmapMissionDecodesStepField() throws {
        let data = Data(#"""
        {"title":"Ship it","status":"done",
         "step":{"step":"land","step_index":3,"trust":"ungated","source":"none",
                 "why":"landed, nothing evaluated it","landed_sha":"deadbeef"}}
        """#.utf8)
        let m = try JSONDecoder().decode(RoadmapMission.self, from: data)
        XCTAssertEqual(m.step?.step, "land")
        XCTAssertEqual(m.step?.step_index, 3)
        XCTAssertEqual(m.step?.trust, "ungated")
        XCTAssertEqual(m.step?.landed_sha, "deadbeef")
    }

    func testRoadmapMissionDecodesWithNoStepKey() throws {
        let data = Data(#"{"title":"Old CLI mission","status":"now"}"#.utf8)
        let m = try JSONDecoder().decode(RoadmapMission.self, from: data)
        XCTAssertNil(m.step, "an older CLI that omits `step` entirely must decode to nil, never an error")
    }

    // Coordinator review 2026-10-21: the unreached-step track dot ("◦",
    // U+25E6) must stay legible and must NOT collide with TrustGlyph's own
    // `unverified` shape ("○", U+25CB, a full-size open circle) -- two
    // visually identical hollow circles sitting next to each other on one
    // row would be exactly the kind of ambiguity this Mission removes
    // elsewhere. Also pins that the old barely-visible "·" (U+00B7) is gone.
    func testStepTrackDotsAreLegibleAndDistinctFromTheUnverifiedGlyph() {
        let track = RoadmapView.missionStepTrackString(1) // build: 2 filled, 3 open
        XCTAssertFalse(track.contains("\u{00B7}"), "the old thin middle dot must not reappear")
        XCTAssertTrue(track.contains("\u{25E6}"), "an unreached step draws the legible hollow bullet")
        XCTAssertEqual(track.filter { $0 == "\u{25CF}" }.count, 2, "step_index 1 fills exactly 2 of 5")
        let unverifiedGlyph = TrustGlyph.character(for: TrustGlyph.forTrust(MissionTrustVocab.unverified.rawValue).shape)
        XCTAssertFalse(track.contains(unverifiedGlyph),
            "the track's own 'not reached' mark must never equal the unverified trust glyph")
    }

    // Coordinator review 2026-10-21: a DONE row used to lead with a green
    // status checkmark, then -- right after it -- the trust glyph, which is
    // ALSO a filled checkmark for `verified`. Two check-like marks with
    // opposite meanings (stored "done" vs. real "verified") on one row was
    // exactly the done==verified confusion this Mission removes. The "Done
    // (N)" section header already states status; the trust glyph is now
    // the ONLY check-shaped mark on a done row.
    func testDoneDocHasNoLeadingStatusCheckmarkBesideTheTrustGlyph() {
        let m = RoadmapMission(title: "shipped", status: "done", note: nil, campaign: nil,
                                step: MissionStepJSON(step: "land", step_index: 3, trust: "verified", source: "gate"))
        let s = String(RoadmapView.doneDocText([m], order: [0]).text.characters)
        XCTAssertEqual(s.filter { $0 == "\u{2713}" }.count, 1,
            "exactly ONE checkmark on the row -- the trust glyph's, not a duplicated status glyph")
    }

    // Same rule applied to openDocText (kept in lockstep though confirmed
    // dead at runtime, see missionProgressRunNS's doc comment): a "done"
    // status mission skips its own checkmark-shaped status glyph so it
    // never doubles up with a `verified` trust glyph.
    func testOpenDocSkipsTheStatusCheckmarkForADoneMission() {
        let m = RoadmapMission(title: "shipped", status: "done", note: nil, campaign: nil,
                                step: MissionStepJSON(step: "land", step_index: 3, trust: "verified", source: "gate"))
        let s = String(RoadmapView.openDocText([m], order: [0]).characters)
        XCTAssertEqual(s.filter { $0 == "\u{2713}" }.count, 1)
    }

    func testReceiptDisplayLabelLeavesOtherStopReasonsUntouched() {
        let budget = receipt(#"""
        {"project":"P","task":"t","kind":"autopilot","reason":"budget","finished_at":"2026-10-21T00:00:00Z"}
        """#)
        XCTAssertEqual(receiptDisplayLabel(budget), budget.reasonLabel)
        XCTAssertEqual(receiptDisplayLabel(budget), "budget cap")
    }

    // MissionStatusPalette (the SCHEDULING-status axis, deliberately
    // distinct from trust): pins the ONE canonical mapping every view now
    // routes through, so a future per-view drift is caught here instead of
    // silently reintroducing the five-way inconsistency the audit found.
    func testMissionStatusPaletteCanonicalMapping() {
        XCTAssertEqual(MissionStatusPalette.color("now"), StatusPalette.info)
        XCTAssertEqual(MissionStatusPalette.color("next"), StatusPalette.warn)
        XCTAssertEqual(MissionStatusPalette.color("done"), StatusPalette.good)
        XCTAssertEqual(MissionStatusPalette.color("later"), Color.secondary)
        XCTAssertNotEqual(MissionStatusPalette.color("now"), MissionStatusPalette.color("next"),
            "now and next must stay visually distinct")
        XCTAssertNotEqual(MissionStatusPalette.color("next"), MissionStatusPalette.color("later"),
            "next and later must stay visually distinct (the bug WeekView's own comment names)")
    }
}

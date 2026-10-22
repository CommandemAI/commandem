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

    // THE literal gate the design doc's Slice 4 names: a `done` receipt with
    // NO gate must render differently from a `done` receipt a GATE actually
    // passed. Pre-fix, both were `reason`-colored identically (reason was
    // "done" either way, since `reason` only encodes why the RUN stopped,
    // not whether the WORK was evaluated).
    func testReceiptColorDoneWithoutGateDiffersFromDoneWithPassedGate() {
        let plain = receipt(#"""
        {"project":"P","task":"t","kind":"autopilot","reason":"done","finished_at":"2026-10-21T00:00:00Z"}
        """#)
        let gated = receipt(#"""
        {"project":"P","task":"t","kind":"op","reason":"done","finished_at":"2026-10-21T00:00:00Z",
         "gate":{"status":"passed"}}
        """#)
        XCTAssertNotEqual(receiptReasonColor(plain), receiptReasonColor(gated),
            "a plain `done` receipt must not render identically to a gate-verified `done` receipt")
        // And the richer check: the gated one is specifically the VERIFIED
        // trust color, not merely "some other color".
        XCTAssertEqual(receiptReasonColor(gated), TrustGlyph.forTrust(MissionTrustVocab.verified.rawValue).color)
        XCTAssertEqual(receiptReasonColor(plain), TrustGlyph.forTrust(MissionTrustVocab.ungated.rawValue).color)
    }

    // The `reason == "verified"` stop-reason alone (the OLD signal) must not
    // be trusted either: a receipt whose --verify gate accepted an empty
    // diff (VacuousVerify) still reads as an integrity problem, never the
    // confident green, even though its STOP reason says "verified".
    func testReceiptColorVerifiedReasonButVacuousStaysIntegrityWarning() {
        let vacuous = receipt(#"""
        {"project":"P","task":"t","kind":"autopilot","reason":"verified","finished_at":"2026-10-21T00:00:00Z",
         "vacuous_verify":true}
        """#)
        XCTAssertEqual(receiptTrust(vacuous).trust, MissionTrustVocab.integrityWarning.rawValue)
        XCTAssertEqual(receiptReasonColor(vacuous), StatusPalette.warn)
    }

    func testReceiptTrustSourceNamesTheEvidenceKind() {
        let byGate = receipt(#"""
        {"project":"P","task":"t","kind":"op","reason":"done","finished_at":"2026-10-21T00:00:00Z",
         "gate":{"status":"passed"}}
        """#)
        let byTests = receipt(#"""
        {"project":"P","task":"t","kind":"autopilot","reason":"done","finished_at":"2026-10-21T00:00:00Z",
         "graded":"pass"}
        """#)
        let gateResult = receiptTrust(byGate)
        let testsResult = receiptTrust(byTests)
        XCTAssertEqual(gateResult.trust, MissionTrustVocab.verified.rawValue)
        XCTAssertEqual(testsResult.trust, MissionTrustVocab.verified.rawValue)
        XCTAssertEqual(gateResult.source, MissionVerifySourceVocab.gate.rawValue)
        XCTAssertEqual(testsResult.source, MissionVerifySourceVocab.projectTests.rawValue)
        // Same glyph (owner decision 2: both render the SAME filled
        // verified glyph)...
        XCTAssertEqual(TrustGlyph.forTrust(gateResult.trust).shape, TrustGlyph.forTrust(testsResult.trust).shape)
        // ...but the hover label always names which.
        XCTAssertEqual(receiptTrustLabel(gateResult.trust, gateResult.source), "verified by outcome gate")
        XCTAssertEqual(receiptTrustLabel(testsResult.trust, testsResult.source), "verified by project tests")
        XCTAssertNotEqual(receiptTrustLabel(gateResult.trust, gateResult.source),
                          receiptTrustLabel(testsResult.trust, testsResult.source))
    }

    func testReceiptTrustRejectedGateIsFailedNotIntegrityWarning() {
        let rejected = receipt(#"""
        {"project":"P","task":"t","kind":"op","reason":"done","finished_at":"2026-10-21T00:00:00Z",
         "gate":{"status":"rejected"}}
        """#)
        XCTAssertEqual(receiptTrust(rejected).trust, MissionTrustVocab.failed.rawValue)
        XCTAssertEqual(receiptReasonColor(rejected), StatusPalette.bad)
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

    // receiptDisplayLabel (coordinator review 2026-10-21): the label text
    // must itself say what the row's color means -- a bare "done" rendered
    // red/orange/green with no explanation was the exact confusion this
    // Mission removes. Each of the 5 receipt-reachable trust states gets
    // its own short phrase; a non-done/verified stop reason (budget,
    // killed, ...) is untouched.
    func testReceiptDisplayLabelNamesWhatTheColorMeans() {
        let verifiedByGate = receipt(#"""
        {"project":"P","task":"t","kind":"op","reason":"done","finished_at":"2026-10-21T00:00:00Z",
         "gate":{"status":"passed"}}
        """#)
        let verifiedByTests = receipt(#"""
        {"project":"P","task":"t","kind":"autopilot","reason":"done","finished_at":"2026-10-21T00:00:00Z",
         "graded":"pass"}
        """#)
        let hollowCheck = receipt(#"""
        {"project":"P","task":"t","kind":"autopilot","reason":"done","finished_at":"2026-10-21T00:00:00Z",
         "vacuous_verify":true}
        """#)
        let gateFailed = receipt(#"""
        {"project":"P","task":"t","kind":"op","reason":"done","finished_at":"2026-10-21T00:00:00Z",
         "gate":{"status":"rejected"}}
        """#)
        let notVerified = receipt(#"""
        {"project":"P","task":"t","kind":"autopilot","reason":"done","finished_at":"2026-10-21T00:00:00Z"}
        """#)
        XCTAssertEqual(receiptDisplayLabel(verifiedByGate), "verified - outcome gate")
        XCTAssertEqual(receiptDisplayLabel(verifiedByTests), "verified - project tests")
        XCTAssertEqual(receiptDisplayLabel(hollowCheck), "done - hollow check")
        XCTAssertEqual(receiptDisplayLabel(gateFailed), "done - gate failed")
        XCTAssertEqual(receiptDisplayLabel(notVerified), "done - not verified")
        // Every label distinct -- no two different colors sharing one word.
        let labels = Set([verifiedByGate, verifiedByTests, hollowCheck, gateFailed, notVerified]
            .map(receiptDisplayLabel))
        XCTAssertEqual(labels.count, 5)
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

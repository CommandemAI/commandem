import AppKit
import XCTest
@testable import CommandemMenuBar

/// Mission 800, t-ffd10d9d: "Roadmap pane design contract: a snapshot test
/// that cards, pulse and comments render, so a perf fix cannot silently
/// strip the design again (happened twice)."
///
/// It happened exactly twice, both in the COMPANION GLANCE, both when a
/// launch-wedge fix pruned the glance from hundreds of composed SwiftUI
/// views down to ~10:
///   - m-f5cabd4c: the pulse read (in flight/queued/at risk/shipped) was
///     stripped with the views -- "no pulse read, no progress, flat gray
///     list" -- and restored as a DOCUMENT attribute, costing ~nothing.
///   - m-c17c2ddc: the CARDS were stripped the same way -- "cards are drawn,
///     not mounted" -- and restored via DocDecor.applyCard.
///
/// RoadmapGlanceDocTests already pins the pills/bars/links that existed
/// BEFORE those two incidents. Auditing it against glanceDoc's real source
/// found it never once asserts `DocDecor.cardAttr` is present, and never
/// asserts the pulse STAT LABELS ("in flight"/"queued"/"at risk"/"shipped")
/// are in the string -- the bar-FRACTION assertions it does have would stay
/// green even if the labels (what actually reads as "the ugly version") were
/// deleted again. This file closes exactly those two gaps, directly against
/// the production `glanceDoc` call (not a synthetic geometry fixture, which
/// is what CardOverlapTests already covers for the drawing math).
///
/// It also closes a THIRD, never-tested gap in the same family: the roadmap's
/// native per-item COMMENT thread ("Comments N", distinct from the immutable
/// manifest "History N" MissionDetailTests already covers). It renders only
/// when a mission/campaign has a `stableID` -- every existing editorDoc/
/// campaignsDoc test fixture leaves that nil, so the control has never once
/// been exercised by a real test. A perf pass could drop it today and every
/// green suite would stay green.
final class RoadmapDesignContractTests: XCTestCase {

    private func mission(_ title: String, _ status: String, stableID: String? = nil,
                       tasks: [RoadmapTask]? = nil) -> RoadmapMission {
        RoadmapMission(stableID: stableID, title: title, status: status, tasks: tasks)
    }

    private func campaign(_ title: String, status: String, stableID: String? = nil,
                        done: Int? = nil, total: Int? = nil) -> RoadmapCampaign {
        RoadmapCampaign(stableID: stableID, title: title, status: status,
                       missions_done: done, missions_total: total)
    }

    private func cardCount(_ doc: NSAttributedString) -> Int {
        var n = 0
        doc.enumerateAttribute(DocDecor.cardAttr, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if v is CardDecoration { n += 1 }
        }
        return n
    }

    // MARK: cards (m-c17c2ddc's regression class)

    /// One card per mission AND one per campaign -- the glance's whole "cards
    /// and hierarchy" look. Verified RED against the pre-cards shape: delete
    /// the two `DocDecor.applyCard` calls in `glanceDoc` (or revert to the
    /// composed-rows glance) and this fails with cards=0.
    func testGlanceDrawsACardPerMissionAndPerCampaign() {
        let missions = [mission("Ship it", "now"), mission("Write docs", "next")]
        let campaigns = [campaign("Ship publicly", status: "now", done: 1, total: 2)]
        let doc = RoadmapView.glanceDoc(missions: missions, campaigns: campaigns,
                                        order: [0, 1], hiddenOpen: 0, doneCount: 0)
        XCTAssertEqual(cardCount(doc), missions.count + campaigns.count,
                       "expected one card per mission plus one per campaign -- a mission or "
                       + "campaign with no card is the exact 'amateurish' regression (m-c17c2ddc)")
    }

    /// A glance with NO missions or campaigns draws no cards -- the count
    /// above must be driven by real content, not a fixed decoration the
    /// builder always emits regardless of data.
    func testEmptyGlanceDrawsNoCards() {
        let doc = RoadmapView.glanceDoc(missions: [], campaigns: [], order: [],
                                        hiddenOpen: 0, doneCount: 0)
        XCTAssertEqual(cardCount(doc), 0)
    }

    // MARK: pulse (m-f5cabd4c's regression class)

    /// The pulse LABELS, not just its bar fraction (RoadmapGlanceDocTests'
    /// `testCampaignsRenderPillsAndProgressBars` already proves a second bar
    /// exists; it does not prove that bar is readable AS a pulse). Verified
    /// RED by deleting the `stat(...)` calls in glanceDoc's pulse block (the
    /// exact shape of "no pulse read, flat gray list").
    func testGlanceNamesEveryPulseStat() {
        let missions = [mission("In progress", "now"), mission("Queued up", "next"),
                      mission("Shipped", "done")]
        let doc = RoadmapView.glanceDoc(missions: missions, campaigns: [], order: [0, 1],
                                        hiddenOpen: 0, doneCount: 1)
        for label in ["in flight", "queued", "at risk", "shipped"] {
            XCTAssertTrue(doc.string.contains(label),
                          "glance dropped the pulse stat \"\(label)\" -- this is the exact "
                          + "'no pulse read' regression (m-f5cabd4c)")
        }
    }

    // MARK: comments (never previously exercised)

    /// The native local-comment control on a mission row. `localCommentCounts`
    /// is keyed `"mission:<stableID>"` (see editorDoc's source); every prior
    /// editorDoc test left stableID nil, so this control has never once been
    /// asserted against a real call. Verified RED by passing `stableID: nil`
    /// instead (the guard clause this exercises).
    func testEditorDocRendersTheNativeCommentCountOnAMissionWithAStableID() {
        let doc = RoadmapView.editorDoc(
            missions: [mission("Ship it", "now", stableID: "mis-1")], order: [0], selected: nil,
            localCommentCounts: ["mission:mis-1": 3])
        XCTAssertTrue(doc.string.contains("Comments 3"),
                      "a mission's own comment thread must render its count, not just its "
                      + "immutable manifest History")
        var found = false
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let u = v as? URL, u.absoluteString.contains("localcommentmission") { found = true }
        }
        XCTAssertTrue(found, "the comment control must stay clickable (link run), not decorative text")
    }

    /// Same control, campaign side (campaignsDoc keys `"campaign:<stableID>"`,
    /// distinct from the campaign's own immutable "History N").
    func testCampaignsDocRendersTheNativeCommentCountOnACampaignWithAStableID() {
        let doc = RoadmapView.campaignsDoc(
            campaigns: [campaign("Ship publicly", status: "now", stableID: "camp-1",
                               done: 1, total: 2)],
            display: [0], missions: [], localCommentCounts: ["campaign:camp-1": 5])
        XCTAssertTrue(doc.string.contains("Comments 5"))
    }

    /// Without a stableID (a manifest entry that predates the local-comment
    /// feature, or a preview fixture) the control must not render at all --
    /// there is no key to address a thread by, so showing "Comments 0" would
    /// be a dead affordance, not a missing one.
    func testNoCommentControlWithoutAStableID() {
        let doc = RoadmapView.editorDoc(
            missions: [mission("No id yet", "now")], order: [0], selected: nil,
            localCommentCounts: ["mission:mis-1": 3])
        XCTAssertFalse(doc.string.contains("Comments"))
    }
}

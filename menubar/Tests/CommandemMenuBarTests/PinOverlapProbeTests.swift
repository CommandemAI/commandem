import XCTest
import AppKit
@testable import CommandemMenuBar

/// Coordinator review round 2 (2026-10-22, v2-21q): the Roadmap pane's "Done"
/// section was drawn ON TOP of the open Missions. Root-caused via
/// COMMANDEM_DEBUG_DOCHEIGHT=1 against a real `make snapshots` run (temporary
/// instrumentation, removed once the mechanism was named): the pin glyph's
/// NSTextAttachment (an inline SF Symbol) made editorDoc's measured height
/// collapse to ~0 on a SECOND sizeThatFits call at a different proposed width
/// -- specifically when ANOTHER attachment-bearing document (the Campaign
/// card's own pin mark) laid out nearby in the same pass -- and
/// DecoratedDocInlineView's per-width height cache then PERSISTED that wrong
/// answer. `DocHeightTests`' own formula (`fittedHeight`) was proven innocent
/// both by its existing suite and by a single-shot measurement of this exact
/// pinned-mission content; a synthetic two-document interleave in a unit test
/// did NOT reproduce the collapse either, consistent with a live-NSTextView /
/// real-window-hierarchy TextKit quirk the unit layer structurally cannot see
/// (no fake fixture reproduced it; only the real `make snapshots` render did).
///
/// The fix removed the attachment entirely (DecoratedDoc.swift's `symbolRun`
/// is gone) and returned to this file's own established, measured-safe
/// pattern: a plain Unicode glyph for a document-rendered mark, exactly like
/// `TrustGlyph.character`'s already-documented reason ("SF Symbols cannot
/// appear inside an AttributedString"). This suite is the PERMANENT guard
/// against reintroducing that risk: the pin mark's content must never carry
/// an `.attachment` key, in either document builder, regardless of future
/// edits to styling or color.
final class PinOverlapProbeTests: XCTestCase {
    private func pinnedFixtureMissions() -> [RoadmapMission] {
        var m = [
            RoadmapMission(title: "Editable per-project roadmaps", status: "now", note: nil, campaign: nil),
            RoadmapMission(title: "Roadmap campaigns in digest", status: "next", note: nil, campaign: nil),
            RoadmapMission(title: "Cross-project roadmap rollup", status: "later", note: nil, campaign: nil),
        ]
        m[0].priority = 2
        m[1].priority = 1
        m[1].pinned = true
        m[2].pinned = true
        return m
    }

    /// No run in editorDoc's output may carry `.attachment` -- the exact
    /// attribute key an NSTextAttachment adds. A regression here is the
    /// precise mechanism this suite exists to catch, before it ever reaches
    /// a screenshot.
    func testEditorDocNeverEmitsATextAttachmentForPinnedMissions() {
        let m = pinnedFixtureMissions()
        let order = RoadmapSortMenu.orderedIndices([0, 1, 2], keys: RoadmapView.missionSortKey(m), mode: .priority)
        let doc = RoadmapView.editorDoc(missions: m, order: order, selected: nil)
        var sawAttachment = false
        doc.enumerateAttribute(.attachment, in: NSRange(location: 0, length: doc.length)) { value, _, _ in
            if value != nil { sawAttachment = true }
        }
        XCTAssertFalse(sawAttachment,
            "editorDoc must never embed an NSTextAttachment -- convicted of corrupting this document's " +
            "measured height when a sibling attachment-bearing document laid out nearby (v2-21q)")
    }

    /// Same guard for the Campaign card's own pin mark.
    func testCampaignsDocNeverEmitsATextAttachmentForAPinnedCampaign() {
        var campaigns = [
            RoadmapCampaign(title: "Ship publicly", why: nil, status: "now", due: nil,
                            missions_done: 1, missions_total: 2),
            RoadmapCampaign(title: "Prove the model", why: nil, status: "next", due: nil,
                            missions_done: 1, missions_total: 2),
        ]
        campaigns[1].pinned = true
        let doc = RoadmapView.campaignsDoc(campaigns: campaigns, display: [0, 1], missions: [])
        var sawAttachment = false
        doc.enumerateAttribute(.attachment, in: NSRange(location: 0, length: doc.length)) { value, _, _ in
            if value != nil { sawAttachment = true }
        }
        XCTAssertFalse(sawAttachment,
            "campaignsDoc must never embed an NSTextAttachment -- same conviction as editorDoc")
    }

    /// Sanity: `fittedHeight` still correctly measures the pinned-mission
    /// document end to end (the formula itself was never the bug, but this
    /// keeps that fact asserted rather than merely claimed).
    func testFittedHeightMatchesGroundTruthForPinnedMissions() {
        let m = pinnedFixtureMissions()
        let order = RoadmapSortMenu.orderedIndices([0, 1, 2], keys: RoadmapView.missionSortKey(m), mode: .priority)
        let doc = RoadmapView.editorDoc(missions: m, order: order, selected: nil)

        let storage = NSTextStorage(attributedString: doc)
        let lm = DecoratedLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(lm)
        lm.addTextContainer(container)

        let inset = NSSize(width: 8, height: 6)
        let width: CGFloat = 536
        let reported = DecoratedDocInlineView.fittedHeight(lm, container, width: width, inset: inset)

        container.size = NSSize(width: width - inset.width * 2, height: CGFloat.greatestFiniteMagnitude)
        lm.ensureLayout(for: container)
        let groundTruth = ceil(lm.usedRect(for: container).height) + inset.height * 2

        XCTAssertEqual(reported, groundTruth, accuracy: 0.5)
        XCTAssertGreaterThan(reported, 50, "sanity: must reflect real content (3 cards), not an empty document")
    }
}

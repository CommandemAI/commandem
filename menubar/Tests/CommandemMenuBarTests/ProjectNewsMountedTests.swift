import AppKit
import XCTest
@testable import CommandemMenuBar

/// Local synthetic windows. Receiver delivery and document state are observed
/// separately: an attractive image is not evidence of continuity or cleanup.
@MainActor
final class ProjectNewsMountedTests: ProjectPaneFindFixture {
    private struct ReadingState: Equatable {
        let view: ObjectIdentifier
        let storage: ObjectIdentifier?
        let document: ObjectIdentifier?
        let memoKey: Int?
        let text: String
        let range: NSRange
        let origin: NSPoint?
    }

    private func state(_ text: NSTextView) -> ReadingState {
        let news = text.delegate as? ProjectNewsDocumentView.Coordinator
        let regular = text.delegate as? DecoratedDocView.Coordinator
        let inline = text.delegate as? DecoratedDocInlineView.Coordinator
        return ReadingState(view: ObjectIdentifier(text), storage: text.textStorage.map(ObjectIdentifier.init),
            document: news?.document.map(ObjectIdentifier.init), memoKey: regular?.key ?? inline?.key,
            text: text.string, range: text.selectedRange(), origin: text.enclosingScrollView?.contentView.bounds.origin)
    }

    /// Room-dependent by construction, honestly: the news card renders at
    /// most 5 single-line, tail-truncated rows (the reader's own protocol
    /// limit, `ProjectNewsReader.receive`'s `events.count <= limit` guard,
    /// combined with `rows.prefix(5)` and each title's
    /// `NSLineBreakByTruncatingTail` paragraph style -- confirmed empirically:
    /// padding a title's TEXT from ~140 to ~1400 chars changed its rendered
    /// height by exactly zero, because truncating-tail caps a paragraph to
    /// one line regardless of length, and embedded newlines are sanitized to
    /// spaces by `ProjectNewsText.slice` before they ever reach layout). So
    /// the document's natural height is a small, roughly FIXED quantity --
    /// once `ProjectNewsAllocation`'s now up-to-half-pane box (owner request
    /// 2026-10-21) exceeds it, which it commonly does for a `.companionFull`/
    /// `.companionGlance` placement's wider available region, there is
    /// nothing left to scroll, and that is a legitimate, intended outcome of
    /// a bigger news region (more content visible without scrolling), not a
    /// defect. A scroll-continuity probe over a region with no scroll to
    /// preserve would be vacuous, so this seeds a text SELECTION
    /// unconditionally (still real, still worth protecting across a
    /// refresh) and only exercises the scroll-offset assertions when the
    /// rendered document is actually taller than its clip.
    private func seedNewsSelection(_ text: NSTextView) throws {
        let scroll = try XCTUnwrap(text.enclosingScrollView)
        text.layoutManager?.ensureLayout(for: try XCTUnwrap(text.textContainer))
        let room = text.bounds.height - scroll.contentView.bounds.height
        if room > 5 {
            scroll.contentView.scroll(to: NSPoint(x: 0, y: min(14, room)))
            scroll.reflectScrolledClipView(scroll.contentView)
        }
        text.setSelectedRange(NSRange(location: 2, length: 7))
        if room > 5 {
            XCTAssertGreaterThan(scroll.contentView.bounds.origin.y, 0)
        }
    }

    private func seedMissionSelection(_ text: NSTextView) throws {
        let scroll = try XCTUnwrap(text.enclosingScrollView)
        let document = try XCTUnwrap(scroll.documentView)
        let room = document.bounds.height - scroll.contentView.bounds.height
        XCTAssertGreaterThan(room, 5, "Mission anchor admission requires a real scrollable viewport")
        let target = max(1, min(room - 1, room / 3))
        scroll.contentView.scroll(to: NSPoint(x: 0, y: target))
        scroll.reflectScrolledClipView(scroll.contentView)
        text.setSelectedRange(NSRange(location: 1, length: 5))
        XCTAssertGreaterThan(scroll.contentView.bounds.origin.y, 0)
        XCTAssertLessThan(scroll.contentView.bounds.origin.y, room)
        print("news_mission_anchor clipHeight=\(scroll.contentView.bounds.height) documentHeight=\(document.bounds.height) room=\(room) origin=\(NSStringFromPoint(scroll.contentView.bounds.origin))")
    }


    private func assertDelivery(_ call: ProjectNewsMountedFixture.Receiver.Call,
                                fixture: ProjectNewsMountedFixture, project: String? = nil) {
        XCTAssertEqual(call.executable, fixture.pipeline.executable)
        XCTAssertEqual(Array(call.project.utf8), Array((project ?? fixture.project).utf8))
        XCTAssertEqual(call.limit, 5)
    }

    // `continuity(_:)` (RETIRED, Mission: m-6719091c, Phase B) drove
    // `.primary`/`.companionFull` and asserted that extensive BACKGROUND
    // news receive/stage/apply activity never disturbed a SIMULTANEOUSLY
    // mounted mission document's text/selection/scroll -- a real invariant
    // under the OLD ResizableSections split, where both were always on
    // screen together. News and Missions/Campaigns are now mutually
    // exclusive tabs (one `if selectedTab == .news { newsPage } else { ...
    // missions/campaigns ... }` branch), so the two states are no longer
    // ever mounted at once: switching tabs tears down the inactive
    // branch's NSTextView/NSTextField instances entirely (SwiftUI's own
    // if/else mount semantics), which is MORE isolation than the test's own
    // premise required, not less -- the scenario it guarded against
    // (mission text/selection/scroll corrupted by a LIVE, co-mounted news
    // document) is now structurally impossible by construction. Its exact
    // assertions (same NSTextView object identity, the SAME first-responder
    // instance, a preserved live selection range on that instance) cannot
    // be ported to a tab round-trip either -- those are properties of one
    // continuously-mounted AppKit object, not of the `taskDrafts`-style
    // backing STATE that does survive a tab switch (a materially weaker,
    // different test, not a faithful adaptation). Retired rather than
    // force-adapted into something that would no longer test what it says
    // it tests. `testPrimaryNewsPreservesMissionAndNewsReadingUntilExplicitApply`
    // and `testFullCompanionNewsPreservesMissionAndNewsReadingUntilExplicitApply`
    // retired with it. The companion glance (`testGlanceNewsReceivesWithoutReplacingItsMissionDocument`
    // below) is UNCHANGED and keeps this exact invariant: RoadmapGlanceView
    // has no tabs and still shows its compact news strip plus mission
    // content simultaneously, unconditionally (RoadmapView.swift's
    // `RoadmapGlanceView.body`).

    func testGlanceNewsReceivesWithoutReplacingItsMissionDocument() async throws {
        let fixture = try ProjectNewsMountedFixture(placement: .companionGlance, width: 1200, height: 600,
            project: "synthetic-glance-" + UUID().uuidString)
        do {
            let first = try await fixture.call(number: 1)
            assertDelivery(first, fixture: fixture)
            // Same 5-row limit as continuity()'s shownTitles, same reason
            // (see its comment): the reader's own protocol validation caps
            // event count at `limit` (5), and per-row text length does not
            // change the rendered height at all (each title is one
            // truncating-tail line), so `seedNewsSelection` is written to
            // tolerate a region tall enough to show all 5 rows without
            // scrolling (now common since the news region claims up to half
            // the pane, owner request 2026-10-21).
            try await fixture.answer(first, snapshot: "shown",
                titles: (0..<5).map { "Recorded glance update \($0)" })
            try await fixture.settleUntil { (try? fixture.newsText().string.contains("Recorded glance")) == true }
            let news = try fixture.newsText()
            try seedNewsSelection(news)
            let mission = try XCTUnwrap(fixture.missionTexts.max(by: { $0.string.count < $1.string.count }))
            try seedMissionSelection(mission)
            settle(fixture.window)
            let missions = fixture.missionTexts.map(state)
            let beforeNews = state(try fixture.newsText())
            XCTAssertFalse(missions.isEmpty)
            let reader = try XCTUnwrap(fixture.readers.first)
            reader.refresh()
            let next = try await fixture.call(number: 2)
            try await fixture.fail(next, failure: .read)
            settle(fixture.window)
            XCTAssertEqual(fixture.missionTexts.map(state), missions)
            XCTAssertEqual(state(try fixture.newsText()), beforeNews)
            XCTAssertTrue(try fixture.newsText().string.contains("Recorded glance"))
            XCTAssertEqual(reader.unavailable, .unavailable)
            try await fixture.close()
        } catch { try await fixture.close(); throw error }
    }

    func testTwoMountedConsumersRetainOneReaderUntilTheLastUnmount() throws {
        let pipeline = ProjectNewsMountedFixture.Pipeline()
        let project = "synthetic-shared-" + UUID().uuidString
        let first = try ProjectNewsMountedFixture(placement: .primary, project: project, pipeline: pipeline)
        let second = try ProjectNewsMountedFixture(placement: .companionGlance, project: project, pipeline: pipeline)
        // Keep the XCTest entry point and its native window owner
        // synchronous (Mission: m-6719091c, Phase B follow-up; see
        // ProjectNewsMountedFixture.runSynchronously's own doc comment).
        try first.runSynchronously { [self] in
        // `first` is `.primary` -- News and Missions/Campaigns are mutually
        // exclusive tabs now (Mission: m-6719091c, Phase B), so select News
        // explicitly to mount ProjectNewsRegion there. `second` is the
        // glance companion, which has no tabs and always shows its compact
        // news strip -- no change needed. Selected from INSIDE the bridged
        // scenario so the tab switch's SwiftUI update propagates on the
        // same MainActor execution context the rest of the scenario runs in.
        first.selectTab(.news)
        do {
            let call = try await first.call(number: 1)
            assertDelivery(call, fixture: first)
            try await first.answer(call, snapshot: "shared", titles: ["Shared synthetic update"])
            try await second.settleUntil { second.sessions.visibleSubscriptionCount == 2 }
            XCTAssertEqual(second.readers.count, 1)
            XCTAssertEqual(second.script.calls.count, 1)
            try await first.close()
            XCTAssertEqual(second.sessions.visibleSubscriptionCount, 1)
            let reader = try XCTUnwrap(second.readers.first)
            XCTAssertTrue(reader.visible)
            reader.refresh()
            let next = try await second.call(number: 2)
            try await second.answer(next, snapshot: "next", titles: ["Surviving reader received this"])
            XCTAssertEqual(reader.staged?.response.snapshotId, "next")
            try await second.close()
            XCTAssertEqual(pipeline.sessions.visibleSubscriptionCount, 0)
            XCTAssertEqual(pipeline.sessions.storedSessionCount, 0)
        } catch { try await first.close(); try await second.close(); throw error }
        }
    }

    func testRealWindowOrderOutReleasesMountedReaderAndRestoreReacquires() throws {
        let fixture = try ProjectNewsMountedFixture(placement: .primary,
            project: "synthetic-visibility-" + UUID().uuidString, visibility: .orderedWindow)
        // Keep the XCTest entry point and its native window owner
        // synchronous (Mission: m-6719091c, Phase B follow-up; see
        // ProjectNewsMountedFixture.runSynchronously's own doc comment).
        try fixture.runSynchronously { [self] in
        // News and Missions/Campaigns are mutually exclusive tabs now
        // (Mission: m-6719091c, Phase B); mounting ProjectNewsRegion at all
        // requires selecting News. Harmless before the window is ordered
        // front -- acquisition is still gated by the `.orderedWindow`
        // visibility policy below, not by tab selection. Selected from
        // INSIDE the bridged scenario (see testTwoMountedConsumers... above).
        fixture.selectTab(.news)
        do {
            XCTAssertFalse(fixture.window.isVisible)
            XCTAssertTrue(fixture.script.calls.isEmpty)
            fixture.orderFront()
            let first = try await fixture.call(number: 1)
            assertDelivery(first, fixture: fixture)
            try await fixture.answer(first, snapshot: "visible", titles: ["Visible window update"])
            fixture.window.orderOut(nil)
            try await fixture.settleUntil { fixture.sessions.visibleSubscriptionCount == 0 }
            XCTAssertEqual(fixture.sessions.storedSessionCount, 0)
            fixture.orderFront()
            let restored = try await fixture.call(number: 2)
            try await fixture.answer(restored, snapshot: "restored", titles: ["Restored window update"])
            try await fixture.settleUntil { (try? fixture.newsText().string.contains("Restored window")) == true }
            try await fixture.close()
        } catch { try await fixture.close(); throw error }
        }
    }

    func testMountedProjectSwitchRejectsLateOldSuccessAndFailure() throws {
        for failOld in [false, true] {
            let a = "synthetic-A-" + UUID().uuidString, b = "synthetic-B-" + UUID().uuidString
            let fixture = try ProjectNewsMountedFixture(placement: .companionFull, project: a)
            // Keep the XCTest entry point and its native window owner
            // synchronous (Mission: m-6719091c, Phase B follow-up; see
            // ProjectNewsMountedFixture.runSynchronously's own doc comment).
            try fixture.runSynchronously { [self] in
            // News and Missions/Campaigns are mutually exclusive tabs now
            // (Mission: m-6719091c, Phase B); this test only ever reads
            // `fixture.newsText()`, so select News explicitly. Selected
            // from INSIDE the bridged scenario (see
            // testTwoMountedConsumersRetainOneReaderUntilTheLastUnmount above).
            fixture.selectTab(.news)
            do {
                let old = try await fixture.call(number: 1)
                assertDelivery(old, fixture: fixture, project: a)
                fixture.switchProject(b)
                let next = try await fixture.call(number: 2)
                assertDelivery(next, fixture: fixture, project: b)
                if failOld { try await fixture.fail(old, failure: .read) }
                else { try await fixture.answer(old, snapshot: "late-A", titles: ["Foreign old update"] ) }
                XCTAssertFalse((try? fixture.newsText().string.contains("Foreign old")) ?? false)
                let selected = try XCTUnwrap(fixture.readers.last)
                XCTAssertEqual(selected.project.map { Array($0.utf8) }, Array(b.utf8))
                XCTAssertNil(selected.unavailable, "Late A failure cannot mark B stale")
                try await fixture.answer(next, snapshot: "B", titles: ["Current selected project"])
                try await fixture.settleUntil { (try? fixture.newsText().string.contains("Current selected")) == true }
                XCTAssertNil(selected.unavailable)
                try await fixture.close()
            } catch { try await fixture.close(); throw error }
            }
        }
    }

    // `testNewsReceivePreservesTheLiveTaskDraftAndFirstResponder` (RETIRED,
    // Mission: m-6719091c, Phase B) opened the Missions tab's "Add task…"
    // field, started typing, then exercised a NEWS refresh/stage cycle and
    // asserted the SAME field/editor/first-responder/selection survived.
    // `.primary` now defaults to the Missions tab; mounting the task field
    // at all and mounting ProjectNewsRegion at all are mutually exclusive,
    // so a live news refresh can no longer run while that field is even
    // on screen -- the exact corruption class this test guarded against is
    // now unreachable by construction, for the same reason `continuity(_:)`
    // above was retired. See that comment for the full reasoning.
}

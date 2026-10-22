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

    private func hosts(in window: NSWindow) -> Set<ObjectIdentifier> {
        var pending = window.contentView.map { [$0] } ?? [], found = Set<ObjectIdentifier>()
        while let view = pending.popLast() {
            if String(describing: type(of: view)).contains("HostingView") { found.insert(ObjectIdentifier(view)) }
            pending.append(contentsOf: view.subviews)
        }
        return found
    }

    private func assertDelivery(_ call: ProjectNewsMountedFixture.Receiver.Call,
                                fixture: ProjectNewsMountedFixture, project: String? = nil) {
        XCTAssertEqual(call.executable, fixture.pipeline.executable)
        XCTAssertEqual(Array(call.project.utf8), Array((project ?? fixture.project).utf8))
        XCTAssertEqual(call.limit, 5)
    }

    private func continuity(_ placement: ProjectNewsMountedFixture.Placement) async throws {
        let fixture = try ProjectNewsMountedFixture(placement: placement, width: 1200, height: 800,
            project: "synthetic-news-" + UUID().uuidString)
        do {
            let first = try await fixture.call(number: 1)
            assertDelivery(first, fixture: fixture)
            // Stay at 5 rows (the reader's own protocol limit --
            // ProjectNewsReader.receive's `events.count <= limit` guard
            // rejects a scripted response with MORE events as
            // .incompatibleResponse, so `displayed` never gets set and the
            // news document never mounts at all; an earlier version of this
            // fixture raised row COUNT to 24 and silently hit exactly that).
            // Longer per-row TEXT does not help either and is not attempted
            // here: each title renders as one `NSLineBreakByTruncatingTail`
            // line regardless of length (confirmed empirically -- padding a
            // title 10x changed its rendered height by exactly zero), so 5
            // rows have a small, fixed natural height no matter the title
            // text. `seedNewsSelection` is written to expect that (see its
            // own doc comment) rather than this fixture fighting it.
            let shownTitles = (0..<5).map { "Recorded synthetic update \($0): long title to exercise clipping and scrolling" }
            try await fixture.answer(first, snapshot: "shown", titles: shownTitles)
            try await fixture.settleUntil { (try? fixture.newsText().string.contains("Recorded synthetic")) == true }
            let news = try fixture.newsText()
            try seedNewsSelection(news)
            let missions = fixture.missionTexts
            XCTAssertFalse(missions.isEmpty, "Actual mission documents must have mounted")
            let mission = try XCTUnwrap(missions.max(by: { $0.string.count < $1.string.count }))
            XCTAssertGreaterThan(mission.string.utf16.count, 8)
            try seedMissionSelection(mission)
            settle(fixture.window)
            let beforeNews = state(news), beforeMissions = missions.map(state)
            let host = hosts(in: fixture.window)
            XCTAssertGreaterThanOrEqual(host.count, 2, "Actual outer and isolated pane hosts must be witnessed")
            for index in 2...30 {
                let reader = try XCTUnwrap(fixture.readers.first)
                reader.refresh()
                let call = try await fixture.call(number: index)
                XCTAssertEqual(call.id, index)
                XCTAssertEqual(call.executable, first.executable)
                XCTAssertEqual(Array(call.project.utf8), Array(first.project.utf8))
                XCTAssertEqual(call.limit, 5)
                if index == 29 { try await fixture.fail(call, failure: .read) }
                else { try await fixture.answer(call, snapshot: index <= 26 ? "shown" : "staged-\(index)",
                    titles: index <= 26 ? shownTitles : (0..<5).map { "New synthetic update \($0)" }) }
                try await fixture.settleUntil { reader.currentTask == nil }
                settle(fixture.window)
                XCTAssertEqual(state(try fixture.newsText()), beforeNews, "Receive must not replace the installed news document")
                XCTAssertEqual(fixture.missionTexts.map(state), beforeMissions,
                    "News must not invalidate mission memo keys, selection or scroll")
                XCTAssertEqual(hosts(in: fixture.window), host)
                if index == 29 {
                    XCTAssertEqual(reader.unavailable, .unavailable)
                    XCTAssertEqual(reader.displayed?.response.snapshotId, "shown")
                    XCTAssertEqual(reader.staged?.response.snapshotId, "staged-28")
                }
            }
            let reader = try XCTUnwrap(fixture.readers.first)
            XCTAssertEqual(reader.displayed?.response.snapshotId, "shown")
            XCTAssertEqual(reader.staged?.response.snapshotId, "staged-30")
            XCTAssertNil(reader.unavailable)
            try press("project.news.apply", in: fixture.window)
            try await fixture.settleUntil { (try? fixture.newsText().string.contains("New synthetic")) == true }
            XCTAssertNotEqual(state(try fixture.newsText()).document, beforeNews.document)
            XCTAssertEqual(try fixture.newsText().selectedRange(), NSRange(location: 0, length: 0))
            XCTAssertEqual(try fixture.newsText().enclosingScrollView?.contentView.bounds.origin, NSPoint.zero)
            XCTAssertEqual(reader.displayed?.response.snapshotId, "staged-30")
            XCTAssertNil(reader.staged)
            XCTAssertEqual(fixture.missionTexts.map(state), beforeMissions)
            try await fixture.close()
        } catch {
            try await fixture.close()
            throw error
        }
    }

    func testPrimaryNewsPreservesMissionAndNewsReadingUntilExplicitApply() async throws {
        try await continuity(.primary)
    }
    func testFullCompanionNewsPreservesMissionAndNewsReadingUntilExplicitApply() async throws {
        try await continuity(.companionFull)
    }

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

    func testTwoMountedConsumersRetainOneReaderUntilTheLastUnmount() async throws {
        let pipeline = ProjectNewsMountedFixture.Pipeline()
        let project = "synthetic-shared-" + UUID().uuidString
        let first = try ProjectNewsMountedFixture(placement: .primary, project: project, pipeline: pipeline)
        let second = try ProjectNewsMountedFixture(placement: .companionGlance, project: project, pipeline: pipeline)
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

    func testRealWindowOrderOutReleasesMountedReaderAndRestoreReacquires() async throws {
        let fixture = try ProjectNewsMountedFixture(placement: .primary,
            project: "synthetic-visibility-" + UUID().uuidString, visibility: .orderedWindow)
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

    func testMountedProjectSwitchRejectsLateOldSuccessAndFailure() async throws {
        for failOld in [false, true] {
            let a = "synthetic-A-" + UUID().uuidString, b = "synthetic-B-" + UUID().uuidString
            let fixture = try ProjectNewsMountedFixture(placement: .companionFull, project: a)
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

    func testNewsReceivePreservesTheLiveTaskDraftAndFirstResponder() async throws {
        let fixture = try ProjectNewsMountedFixture(placement: .primary, width: 1200, height: 800,
            project: "synthetic-draft-" + UUID().uuidString)
        do {
            let first = try await fixture.call(number: 1)
            assertDelivery(first, fixture: fixture)
            try await fixture.answer(first, snapshot: "shown", titles: ["Initial synthetic update"])
            try await fixture.settleUntil { (try? fixture.newsText()) != nil }
            let captureDir = ProcessInfo.processInfo.environment["COMMANDEM_NEWS_FIELD_CAPTURE_DIR"]
                .map { URL(fileURLWithPath: $0, isDirectory: true) }
            // Owner-approved half-pane news can push the selected mission's
            // controls below the fold; scroll to reveal them the way a
            // real user would (see scrollMissionEditor's own doc comment).
            try fixture.scrollMissionEditor(toRevealMission: 1)
            let field = try await ProjectNewsTaskFieldOpener.open(fixture, opening: .initial, captureDir: captureDir)
            field.selectText(nil)
            let editor = try XCTUnwrap(fixture.window.fieldEditor(true, for: field) as? NSTextView)
            XCTAssertTrue(fixture.window.makeFirstResponder(editor))
            XCTAssertTrue(field.currentEditor() === editor)
            let draft = "Keep this synthetic draft unsent"
            editor.insertText(draft, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
            try await fixture.settleUntil { field.stringValue == draft }
            editor.setSelectedRange(NSRange(location: 5, length: 4))
            let selection = editor.selectedRange()
            let reader = try XCTUnwrap(fixture.readers.first)
            reader.refresh()
            let next = try await fixture.call(number: 2)
            try await fixture.answer(next, snapshot: "staged", titles: ["New synthetic update"])
            settle(fixture.window)
            XCTAssertTrue(try fixture.liveDraftField(placeholder: "Add task…") === field)
            XCTAssertTrue(fixture.window.firstResponder === editor)
            XCTAssertEqual(editor.string, draft)
            XCTAssertEqual(field.stringValue, draft)
            XCTAssertEqual(editor.selectedRange(), selection)
            XCTAssertEqual(reader.staged?.response.snapshotId, "staged")
            try await fixture.close()
        } catch { try await fixture.close(); throw error }
    }
}

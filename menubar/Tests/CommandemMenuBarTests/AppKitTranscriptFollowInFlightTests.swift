import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-03: with the default "Only when at bottom" mode the
/// transcript intermittently stops following although the reader sits at the
/// bottom.
///
/// MECHANISM UNDER TEST: `updateNSView` decides `wasAtBottom` from live
/// geometry. A follow is an async hop plus a 0.18s glide, so for that window
/// the document has already grown but the viewport has not caught up. A second
/// content update landing inside it (streaming flushes arrive far faster than
/// 0.18s) reads geometry as "scrolled up by the growth", answers
/// wasAtBottom=false, and also bumps followGeneration so the first follow is
/// cancelled: the transcript is stranded above the newest content.
@MainActor
final class AppKitTranscriptFollowInFlightTests: XCTestCase {
    private typealias Message = CommandemChat.ChatMessage

    private func messages(_ count: Int, start: Int = 0, repeatBody: Int = 8) -> [Message] {
        (start..<(start + count)).map { i in
            Message(role: i.isMultiple(of: 2) ? "user" : "assistant",
                    text: "MARKERID\(i)X " + String(repeating: "Ordinary follow fixture body text. ", count: repeatBody))
        }
    }

    private func view(_ messages: [Message]) -> AppKitTranscriptView {
        AppKitTranscriptView(messages: messages, presentationIdentity: nil,
                             fontSizeName: "100", fontDesignName: "System", newMarker: nil,
                             windowBase: 60)
    }

    private func mount(_ v: AppKitTranscriptView) throws -> (NSWindow, NSHostingView<AppKitTranscriptView>, NSScrollView) {
        let hosting = NSHostingView(rootView: v)
        hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 500)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        func find(_ root: NSView) -> NSScrollView? {
            if let s = root as? NSScrollView { return s }
            for sub in root.subviews { if let s = find(sub) { return s } }
            return nil
        }
        let scroll = try XCTUnwrap(find(hosting))
        pump(hosting, 0.6)
        return (window, hosting, scroll)
    }

    private func pump(_ hosting: NSView, _ seconds: TimeInterval) {
        let end = Date().addingTimeInterval(seconds)
        while Date() < end {
            RunLoop.current.run(until: Date().addingTimeInterval(0.02))
            hosting.layoutSubtreeIfNeeded()
        }
    }

    private func distance(_ scroll: NSScrollView) -> CGFloat {
        scroll.documentView!.bounds.height - scroll.contentView.bounds.maxY
    }

    private func withAtBottomOnly(_ body: () throws -> Void) rethrows {
        let previous = UserDefaults.standard.string(forKey: ChatAutoScrollPrefs.key)
        UserDefaults.standard.set(ChatAutoScrollMode.atBottomOnly.rawValue, forKey: ChatAutoScrollPrefs.key)
        TranscriptDoc.clearOptionChecks()
        defer {
            if let previous { UserDefaults.standard.set(previous, forKey: ChatAutoScrollPrefs.key) }
            else { UserDefaults.standard.removeObject(forKey: ChatAutoScrollPrefs.key) }
        }
        try body()
    }

    /// Two updates before the first follow's async hop has run.
    func testSecondUpdateBeforeFollowHopStillFollows() throws {
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            XCTAssertLessThan(abs(distance(scroll)), 24, "precondition: opened at latest")
            hosting.rootView = view(base + messages(2, start: 40, repeatBody: 30))
            hosting.layoutSubtreeIfNeeded()   // update #1 applied, hop not yet run
            hosting.rootView = view(base + messages(3, start: 40, repeatBody: 30))
            hosting.layoutSubtreeIfNeeded()   // update #2 inside the follow window
            pump(hosting, 1.5)
            XCTAssertLessThan(abs(distance(scroll)), 24,
                              "reader was at the bottom; two quick appends must not strand it (distance \(distance(scroll)))")
        }
    }

    /// Second update lands while the 0.18s glide is in flight.
    func testUpdateDuringGlideStillFollows() throws {
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            hosting.rootView = view(base + messages(2, start: 40, repeatBody: 30))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 0.06)               // hop has run, glide mid-flight
            hosting.rootView = view(base + messages(3, start: 40, repeatBody: 30))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 1.5)
            XCTAssertLessThan(abs(distance(scroll)), 24,
                              "an update during the glide must keep following (distance \(distance(scroll)))")
        }
    }

    /// Control: a reader who really scrolled up must NOT be pulled down.
    func testScrolledUpReaderIsStillHeld() throws {
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            UserScrollForTests.scroll(scroll, to: 600)
            pump(hosting, 0.3)
            hosting.rootView = view(base + messages(2, start: 40))
            hosting.layoutSubtreeIfNeeded()
            hosting.rootView = view(base + messages(3, start: 40))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 1.0)
            XCTAssertGreaterThan(distance(scroll), 200, "scrolled-up reader must not be yanked")
        }
    }

    /// The glide completion never fires: the flag must still expire, and a
    /// genuine scroll-up afterwards must stay put.
    func testFlagCannotStickWhenGlideCompletionNeverFires() throws {
        AppKitTranscriptView.suppressGlideCompletionForTests = true
        AppKitTranscriptView.followInFlightSlack = 0.05
        defer {
            AppKitTranscriptView.suppressGlideCompletionForTests = false
            AppKitTranscriptView.followInFlightSlack = 0.5
        }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            hosting.rootView = view(base + messages(2, start: 40))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 0.6)                // follow done, flag would be stuck; deadline passed
            XCTAssertLessThan(abs(distance(scroll)), 24)
            UserScrollForTests.scroll(scroll, to: 600)
            pump(hosting, 0.2)
            hosting.rootView = view(base + messages(3, start: 40))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 1.0)
            XCTAssertGreaterThan(distance(scroll), 200,
                                 "an expired in-flight flag must not pull a scrolled-up reader down")
        }
    }

    // MARK: - Explicit pinned-to-latest intent (coordinator design change)

    /// A user scroll through the REAL user-input path the transcript listens
    /// to: keyboard paging on the hit-tested text view (synchronous, unlike a
    /// synthetic wheel event, which AppKit applies unpredictably outside a
    /// live window). dy > 0 pages UP, dy < 0 pages DOWN, in units of ~a page.
    private func wheel(_ scroll: NSScrollView, _ hosting: NSView, dy: Int32) throws {
        let tv = try XCTUnwrap(scroll.documentView as? TranscriptTextView)
        let before = scroll.contentView.bounds.origin.y
        let pages = max(1, Int(abs(dy)) / 400)
        for _ in 0..<(dy > 0 ? min(pages, 3) : 40) {
            if dy > 0 { tv.scrollPageUp(nil) } else { tv.scrollPageDown(nil) }
            hosting.layoutSubtreeIfNeeded()
            if dy < 0 && distance(scroll) < 1 { break }
        }
        let after = scroll.contentView.bounds.origin.y
        XCTAssertNotEqual(before, after, "SETUP_INVALID: paging did not move the viewport")
        if dy > 0 { XCTAssertLessThan(after, before, "SETUP_INVALID: paging did not move up") }
    }

    /// A real wheel event delivered to the hit-tested view. AppKit applies a
    /// synthetic event unpredictably outside a live window, so skip (loudly)
    /// rather than assert if it does not move the viewport at all.
    func testWheelEventOnTheTextViewUnpins() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            let tv = try XCTUnwrap(scroll.documentView as? TranscriptTextView)
            let cg = try XCTUnwrap(CGEvent(scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 1,
                                           wheel1: 800, wheel2: 0, wheel3: 0))
            let before = scroll.contentView.bounds.origin.y
            tv.scrollWheel(with: try XCTUnwrap(NSEvent(cgEvent: cg)))
            pump(hosting, 0.3)
            guard scroll.contentView.bounds.origin.y < before - 10 else {
                throw XCTSkip("synthetic wheel event did not move the viewport in this environment")
            }
            var n = 0
            stream(hosting, base: base, n: &n, count: 4, gap: 0.1)
            XCTAssertGreaterThan(distance(scroll), 300, "a wheel scroll up must unpin (distance \(distance(scroll)))")
        }
    }

    private func stream(_ hosting: NSHostingView<AppKitTranscriptView>, base: [Message], n: inout Int,
                        count: Int, gap: TimeInterval, repeatBody: Int = 12) {
        for _ in 0..<count {
            n += 1
            hosting.rootView = view(base + messages(n, start: 40, repeatBody: repeatBody))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, gap)
        }
    }

    /// (a) The glide animation never commits at all. Not scrolled up, repeated
    /// appends: the follow itself must still END at the bottom.
    func testFollowEndsAtBottomEvenWhenTheGlideNeverCommits() throws {
        AppKitTranscriptView.simulateDeadGlideForTests = true
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer {
            AppKitTranscriptView.simulateDeadGlideForTests = false
            AppKitTranscriptView.treatWindowAsVisibleForTests = false
        }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            var n = 0
            for round in 1...4 {
                // Gap longer than the in-flight deadline so geometry alone
                // would read the stranded viewport as "scrolled up".
                stream(hosting, base: base, n: &n, count: 1, gap: 1.0)
                XCTAssertLessThan(abs(distance(scroll)), 24,
                                  "round \(round): a follow whose glide never committed must still end at the bottom (distance \(distance(scroll)))")
            }
        }
    }

    /// (b) Review finding: rapid streaming (faster than the glide), then the
    /// reader scrolls up with a real wheel event. They must stay put.
    func testReaderWhoScrollsUpDuringRapidStreamingIsReleased() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            var n = 2
            stream(hosting, base: base, n: &n, count: 12, gap: 0.05)
            XCTAssertLessThan(abs(distance(scroll)), 400, "precondition: reader followed the stream")
            try wheel(scroll, hosting, dy: 800)
            stream(hosting, base: base, n: &n, count: 12, gap: 0.05)
            pump(hosting, 0.5)
            XCTAssertGreaterThan(distance(scroll), 400,
                                 "a reader who scrolled up mid-stream must stay put (distance \(distance(scroll)))")
        }
    }

    /// (b2) The user scrolls up while a follow is queued/gliding; the pending
    /// hop and glide must not yank them back.
    func testScrollUpWhileFollowIsInFlightIsNotUndone() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            var n = 2
            stream(hosting, base: base, n: &n, count: 1, gap: 0)    // hop queued, not yet run
            try wheel(scroll, hosting, dy: 800)
            pump(hosting, 0.8)
            XCTAssertGreaterThan(distance(scroll), 400, "queued follow yanked a reader who just scrolled up")
            var m = n
            stream(hosting, base: base, n: &m, count: 1, gap: 0.05)
            try wheel(scroll, hosting, dy: 300)
            let y = scroll.contentView.bounds.origin.y
            pump(hosting, 0.6)                                      // glide of that append mid-flight
            XCTAssertEqual(scroll.contentView.bounds.origin.y, y, accuracy: 2,
                           "a glide in flight must not override the user's scroll")
        }
    }

    /// (c) Scrolling back to the bottom re-pins.
    func testReturningToTheBottomRePins() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            var n = 2
            try wheel(scroll, hosting, dy: 800)
            stream(hosting, base: base, n: &n, count: 3, gap: 0.1)
            XCTAssertGreaterThan(distance(scroll), 400, "precondition: held while scrolled up")
            try wheel(scroll, hosting, dy: -100_000)               // back to the very bottom
            XCTAssertLessThan(abs(distance(scroll)), 24, "precondition: wheel reached the bottom")
            stream(hosting, base: base, n: &n, count: 3, gap: 0.1)
            pump(hosting, 0.8)
            XCTAssertLessThan(abs(distance(scroll)), 24, "reaching the bottom again must re-pin (distance \(distance(scroll)))")
        }
    }

    /// (d) One append far larger than the old 24pt threshold still follows.
    func testSingleHugeAppendFollows() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            hosting.rootView = view(base + messages(60, start: 40, repeatBody: 40))
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 1.0)
            XCTAssertLessThan(abs(distance(scroll)), 24, "a huge single append must follow (distance \(distance(scroll)))")
        }
    }

    /// (e) Rebuilding the document in place (the "Show full message" fold
    /// toggle) does not change the pinned intent either way.
    func testFoldRebuildKeepsPinnedIntent() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            var base = messages(40)
            base.append(Message(role: "assistant", text: String(repeating: "Folded long body line. ", count: 700)))
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            let coordinator = try XCTUnwrap(scroll.documentView as? NSTextView).delegate as? AppKitTranscriptView.Coordinator
            let c = try XCTUnwrap(coordinator)
            // Pinned reader: expand the folded message, then more content arrives.
            c.expanded.insert(base.last!.id)
            c.rebuild?()
            hosting.layoutSubtreeIfNeeded()
            var n = 0
            @MainActor func grow() { n += 1; hosting.rootView = view(base + messages(n, start: 100, repeatBody: 12)); hosting.layoutSubtreeIfNeeded(); pump(hosting, 0.8) }
            grow()
            XCTAssertLessThan(abs(distance(scroll)), 24, "pinned reader must still follow after a fold rebuild (distance \(distance(scroll)))")
            // Scrolled-up reader: a fold rebuild must not pin them.
            try wheel(scroll, hosting, dy: 800)
            c.expanded.remove(base.last!.id)
            c.rebuild?()
            hosting.layoutSubtreeIfNeeded()
            grow()
            XCTAssertGreaterThan(distance(scroll), 400, "a fold rebuild must not re-pin a scrolled-up reader")
        }
    }

    /// (e2) Switching conversation (navigation) opens at latest and pinned.
    func testNavigationReopensAtLatestAndPinned() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            func identity(_ n: Int) -> ChatTranscriptPresentationIdentity {
                ChatTranscriptPresentationIdentity(project: "P", provider: "claude", selection: .auto, reloadNonce: n)
            }
            func v(_ m: [Message], _ n: Int) -> AppKitTranscriptView {
                AppKitTranscriptView(messages: m, presentationIdentity: identity(n), fontSizeName: "100",
                                     fontDesignName: "System", newMarker: nil, windowBase: 60)
            }
            let base = messages(40)
            let (window, hosting, scroll) = try mount(v(base, 0))
            defer { window.contentView = nil }
            try wheel(scroll, hosting, dy: 800)
            hosting.rootView = v(messages(50, start: 200), 1)       // tab switch
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 0.8)
            XCTAssertLessThan(abs(distance(scroll)), 24, "a new presentation opens at latest")
            hosting.rootView = v(messages(52, start: 200), 1)
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 0.8)
            XCTAssertLessThan(abs(distance(scroll)), 24, "and is pinned afterwards")
        }
    }

    // MARK: - Review of 943bee055: pin must not be cleared by jitter, snap-back or our own moves

    private func atBottomAppend(_ hosting: NSHostingView<AppKitTranscriptView>, _ base: [Message], _ n: inout Int, count: Int = 3, gap: TimeInterval = 0.3) {
        stream(hosting, base: base, n: &n, count: count, gap: gap)
    }

    /// 1-5 pt upward trackpad/mouse jitter at the bottom is inside the 24pt
    /// slack: following must continue.
    func testSmallUpwardJitterAtTheBottomKeepsFollowing() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        for jitter in [1.0, 3.0, 5.0] as [CGFloat] {
            try withAtBottomOnly {
                let base = messages(40)
                let (window, hosting, scroll) = try mount(view(base))
                defer { window.contentView = nil }
                XCTAssertLessThan(abs(distance(scroll)), 2, "precondition: at the bottom")
                UserScrollForTests.scroll(scroll, to: scroll.contentView.bounds.origin.y - jitter)
                pump(hosting, 0.1)
                var n = 0
                atBottomAppend(hosting, base, &n)
                pump(hosting, 0.6)
                XCTAssertLessThan(abs(distance(scroll)), 24,
                                  "\(jitter)pt upward jitter inside the bottom slack must not stop following (distance \(distance(scroll)))")
            }
        }
    }

    /// Elastic overscroll past the bottom snaps back: a negative delta that
    /// ends at the bottom is not a scroll up.
    func testOverscrollSnapBackKeepsFollowing() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            let rest = scroll.contentView.bounds.origin.y
            NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: scroll)
            scroll.contentView.setBoundsOrigin(NSPoint(x: 0, y: rest + 30))     // rubber-band past the end
            scroll.reflectScrolledClipView(scroll.contentView)
            scroll.contentView.setBoundsOrigin(NSPoint(x: 0, y: rest))          // snap back
            scroll.reflectScrolledClipView(scroll.contentView)
            NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: scroll)
            pump(hosting, 0.1)
            var n = 0
            atBottomAppend(hosting, base, &n)
            pump(hosting, 0.6)
            XCTAssertLessThan(abs(distance(scroll)), 24, "overscroll snap-back must not stop following (distance \(distance(scroll)))")
        }
    }

    /// Our own document rebuild / anchor restore while fingers are down
    /// (live scroll in progress, reader NOT scrolling up) is not user input.
    func testProgrammaticMoveDuringLiveScrollIsNotAUserScroll() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: scroll)
            var n = 0
            atBottomAppend(hosting, base, &n, count: 4, gap: 0.3)
            NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: scroll)
            pump(hosting, 0.6)
            XCTAssertLessThan(abs(distance(scroll)), 24,
                              "our own scrolls during a live gesture must not unpin (distance \(distance(scroll)))")
        }
    }

    /// Geometry heals toward pinned: an unpinned reader whose document shrank
    /// (or was resized) so they sit at the bottom follows again.
    func testShrinkingDocumentHealsAnUnpinnedReader() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            UserScrollForTests.scroll(scroll, to: 600)               // genuinely scrolled up: unpinned
            pump(hosting, 0.2)
            hosting.rootView = view(messages(2))                      // document shrinks: reader now at the bottom
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 0.5)
            hosting.rootView = view(messages(60, repeatBody: 12))     // grows again
            hosting.layoutSubtreeIfNeeded()
            pump(hosting, 1.0)
            XCTAssertLessThan(abs(distance(scroll)), 24, "a reader at the bottom must be following again (distance \(distance(scroll)))")
        }
    }

    /// Drag-selection autoscroll upward is user input (the reader is
    /// selecting older text) even though it arrives as scrollToVisible.
    func testDragSelectionAutoscrollUpUnpins() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            let tv = try XCTUnwrap(scroll.documentView as? TranscriptTextView)
            let start = scroll.contentView.bounds.origin.y
            let drag = try XCTUnwrap(NSEvent.mouseEvent(with: .leftMouseDragged, location: NSPoint(x: 100, y: 700),
                                                        modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber,
                                                        context: nil, eventNumber: 0, clickCount: 1, pressure: 1))
            for _ in 0..<60 where start - scroll.contentView.bounds.origin.y < 100 { tv.autoscroll(with: drag) }
            guard start - scroll.contentView.bounds.origin.y > 60 else {
                throw XCTSkip("synthetic drag autoscroll did not move the viewport in this environment")
            }
            var n = 0
            atBottomAppend(hosting, base, &n)
            pump(hosting, 0.6)
            XCTAssertGreaterThan(distance(scroll), 60, "autoscrolling up while selecting must not be pulled back (distance \(distance(scroll)))")
        }
    }
}

/// A user-initiated scroll as the scroll view reports it: bracketed by the
/// live-scroll notifications. (Plain `contentView.scroll(to:)` is a
/// PROGRAMMATIC move and, by design, never changes the pinned intent.)
@MainActor
enum UserScrollForTests {
    static func scroll(_ scroll: NSScrollView, to y: CGFloat) {
        NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: scroll)
        scroll.contentView.scroll(to: NSPoint(x: 0, y: y))
        scroll.reflectScrolledClipView(scroll.contentView)
        NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: scroll)
    }
}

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

    /// Wall-clock budget only. One TextKit layout turn under load consumes
    /// the whole budget and returns before the follow hop queued at the end
    /// of that turn has run, so a distance assertion reads the pre-follow
    /// viewport. Every pump runs at least two turns so that queued hop is
    /// serviced; a 0.06s pump still ends on the clock and does not wait the
    /// glide out. A pump of 0.5s or more means "let the follow finish", so
    /// it then keeps servicing the main queue until `followInFlight` and the
    /// glide range have been clear for three turns, or for 8s more.
    private func pump(_ hosting: NSView, _ seconds: TimeInterval) {
        let start = ProcessInfo.processInfo.systemUptime
        var turns = 0
        // A zero gap must not spin the run loop: callers use it to queue a
        // follow hop and then scroll before that hop runs.
        while ProcessInfo.processInfo.systemUptime < start + seconds || (seconds > 0 && turns < 2) {
            RunLoop.current.run(until: Date().addingTimeInterval(0.02))
            hosting.layoutSubtreeIfNeeded()
            turns += 1
        }
        guard seconds >= 0.5, let scroll = scrollView(in: hosting) else { return }
        let cap = ProcessInfo.processInfo.systemUptime + 8
        var idleTurns = 0
        while ProcessInfo.processInfo.systemUptime < cap && idleTurns < 3 {
            let c = (scroll.documentView as? NSTextView)?.delegate as? AppKitTranscriptView.Coordinator
            if c?.followInFlight == true || c?.glideRange != nil {
                idleTurns = 0
            } else {
                idleTurns += 1
            }
            if idleTurns >= 3 { break }
            RunLoop.current.run(until: Date().addingTimeInterval(0.02))
            hosting.layoutSubtreeIfNeeded()
        }
    }

    private func scrollView(in root: NSView) -> NSScrollView? {
        if let s = root as? NSScrollView { return s }
        for sub in root.subviews { if let s = scrollView(in: sub) { return s } }
        return nil
    }

    /// Scroll geometry for a failure message: the pin distance and the numbers
    /// it is made from, plus load. (UNCONVICTED: each assertion that uses this
    /// failed once under load and passed focused; the cause is not yet known.)
    private func geometry(_ scroll: NSScrollView) -> String {
        "distance \(distance(scroll)), document height \(scroll.documentView?.bounds.height ?? -1), visible maxY \(scroll.contentView.bounds.maxY), origin y \(scroll.contentView.bounds.origin.y); \(FlakeDiagnostics.load())"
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
            XCTAssertGreaterThan(distance(scroll), 200, "scrolled-up reader must not be yanked (\(geometry(scroll)))")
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
            XCTAssertLessThan(abs(distance(scroll)), 24, "reaching the bottom again must re-pin (\(geometry(scroll)))")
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

    /// The follow glide's own animator steps arrive as bounds changes that look
    /// like a move UP from the target (CoreAnimation reports the model value
    /// first, then the intermediate steps). While fingers are down on the
    /// trackpad (live scroll, no wheel input) those steps were classified as the
    /// reader scrolling away and unpinned (the 2026-11-04 flake: 9 of 30 runs of
    /// testProgrammaticMoveDuringLiveScrollIsNotAUserScroll). Deterministic: no
    /// real animation, the glide path and the step are set by hand. The control
    /// arm proves the same move OUTSIDE a glide path is still a user scroll.
    func testOwnGlideStepDuringLiveScrollDoesNotUnpin() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            let (window, hosting, scroll) = try mount(view(messages(40)))
            defer { window.contentView = nil }
            let c = try XCTUnwrap((scroll.documentView as? NSTextView)?.delegate as? AppKitTranscriptView.Coordinator)
            let y = scroll.contentView.bounds.origin.y
            XCTAssertLessThan(abs(distance(scroll)), 2, "precondition: at the bottom")
            XCTAssertTrue(c.pinnedToLatest, "precondition: pinned")
            func step(to origin: CGFloat) {
                scroll.contentView.setBoundsOrigin(NSPoint(x: 0, y: origin))
                scroll.reflectScrolledClipView(scroll.contentView)
            }
            // Control: a 100pt move up in a live gesture with NO glide is the reader.
            NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: scroll)
            c.glideRange = nil
            step(to: y - 100)
            pump(hosting, 0.1)
            XCTAssertFalse(c.pinnedToLatest, "control: the same move with no glide in flight must unpin")
            NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: scroll)
            // Re-pin at the bottom, then replay as a glide step.
            step(to: y)
            c.setPinned(true, "test-reset")
            NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: scroll)
            c.glideRange = (y - 131)...(y + 1)          // our glide from y-130 up to y
            step(to: y - 100)                            // an animator step along it
            pump(hosting, 0.1)
            XCTAssertTrue(c.pinnedToLatest, "an own glide step during a live gesture must not unpin")
            NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: scroll)
        }
    }

    /// The other side of the glide fix, through the real text view: a trackpad
    /// scroll event with motion, whose resulting move lands inside the glide
    /// path, must unpin. NSScrollView may apply the move outside the
    /// `userInput` bracket (the first version of the fix swallowed it), so the
    /// recent-motion signal, not the bracket, is what keeps it a user scroll.
    /// The clock is frozen so machine load cannot age the event out.
    func testPhasedTrackpadScrollUpInsideGlideRangeStillUnpins() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        // (scrollPhase, momentumPhase): began; momentum-changed (finger lifted, flick continues)
        for (name, phase, momentum) in [("began", 1, 0), ("momentum", 0, 2)] as [(String, Int64, Int64)] {
            try withAtBottomOnly {
                let (window, hosting, scroll) = try mount(view(messages(40)))
                defer { window.contentView = nil }
                let c = try XCTUnwrap((scroll.documentView as? NSTextView)?.delegate as? AppKitTranscriptView.Coordinator)
                let tv = try XCTUnwrap(scroll.documentView as? TranscriptTextView)
                c.clock = { 1000 }
                let y = scroll.contentView.bounds.origin.y
                NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: scroll)
                let path: ClosedRange<CGFloat> = (y - 400)...(y + 1)
                c.glideRange = path                            // a glide path covering the whole move
                let cg = try XCTUnwrap(CGEvent(scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 1,
                                               wheel1: 300, wheel2: 0, wheel3: 0))
                cg.setIntegerValueField(.scrollWheelEventScrollPhase, value: phase)
                cg.setIntegerValueField(.scrollWheelEventMomentumPhase, value: momentum)
                tv.scrollWheel(with: try XCTUnwrap(NSEvent(cgEvent: cg)))
                pump(hosting, 0.2)
                guard y - scroll.contentView.bounds.origin.y > 60 else {
                    throw XCTSkip("synthetic \(name) scroll event did not move the viewport in this environment")
                }
                XCTAssertTrue(path.contains(scroll.contentView.bounds.origin.y),
                              "setup: the move must land inside the glide range")
                XCTAssertFalse(c.pinnedToLatest, "a \(name)-phase trackpad scroll up inside the glide range must unpin")
                NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: scroll)
            }
        }
    }

    private func motionEvent() throws -> NSEvent {
        let cg = try XCTUnwrap(CGEvent(scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 1,
                                       wheel1: 100, wheel2: 0, wheel3: 0))
        let e = try XCTUnwrap(NSEvent(cgEvent: cg))
        try XCTSkipIf(e.scrollingDeltaY == 0 && e.scrollingDeltaX == 0, "synthetic scroll event carries no delta here")
        return e
    }

    /// Deterministic (no real scrolling, injected clock): userInput == 0,
    /// liveScrolling set, a scroll event WITH MOTION a moment ago, and a move
    /// inside the glide range. That is a reader scrolling: it must unpin.
    /// Red when the `!c.wheelGestureActive` condition is removed.
    func testRecentScrollMotionInsideGlideRangeIsTheReader() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        let event = try motionEvent()
        try withAtBottomOnly {
            let (window, hosting, scroll) = try mount(view(messages(40)))
            defer { window.contentView = nil }
            let c = try XCTUnwrap((scroll.documentView as? NSTextView)?.delegate as? AppKitTranscriptView.Coordinator)
            let y = scroll.contentView.bounds.origin.y
            var now: CFAbsoluteTime = 5000
            c.clock = { now }
            NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: scroll)
            c.glideRange = (y - 131)...(y + 1)
            c.noteWheelEvent(event)
            now += 0.03                                   // 30 ms later: still moving
            XCTAssertEqual(c.userInput, 0, "setup: no user-input bracket")
            scroll.contentView.setBoundsOrigin(NSPoint(x: 0, y: y - 100))
            scroll.reflectScrolledClipView(scroll.contentView)
            pump(hosting, 0.1)
            XCTAssertFalse(c.pinnedToLatest, "scrolling with recent motion must unpin even inside the glide range")
            NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: scroll)
        }
    }

    /// Resting fingers: the last scroll event was long ago (phase would still
    /// read "changed"), a chunk arrives and our glide steps along. That is the
    /// owner's bug case: it must NOT unpin. Red against a flag that stays set
    /// until the gesture ends.
    func testStaleScrollEventDoesNotMakeGlideStepsTheReader() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        let event = try motionEvent()
        try withAtBottomOnly {
            let (window, hosting, scroll) = try mount(view(messages(40)))
            defer { window.contentView = nil }
            let c = try XCTUnwrap((scroll.documentView as? NSTextView)?.delegate as? AppKitTranscriptView.Coordinator)
            let y = scroll.contentView.bounds.origin.y
            var now: CFAbsoluteTime = 5000
            c.clock = { now }
            NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: scroll)
            c.noteWheelEvent(event)
            now += 1.0                                    // fingers resting for a second
            c.glideRange = (y - 131)...(y + 1)
            scroll.contentView.setBoundsOrigin(NSPoint(x: 0, y: y - 100))
            scroll.reflectScrolledClipView(scroll.contentView)
            pump(hosting, 0.1)
            XCTAssertTrue(c.pinnedToLatest, "glide steps with resting fingers must not unpin")
            NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: scroll)
        }
    }

    /// A glide range from a superseded follow generation is never honoured.
    func testGlideRangeOfASupersededFollowIsIgnored() throws {
        try withAtBottomOnly {
            let (window, _, scroll) = try mount(view(messages(40)))
            defer { window.contentView = nil }
            let c = try XCTUnwrap((scroll.documentView as? NSTextView)?.delegate as? AppKitTranscriptView.Coordinator)
            c.glideRange = 0...100
            XCTAssertNotNil(c.glideRange)
            c.followGeneration &+= 1
            XCTAssertNil(c.glideRange, "a newer follow generation must invalidate the old range")
        }
    }

    /// A scroller-thumb drag has no scroll-wheel events (liveScrolling is its
    /// only signal), so a mouse drag must never be swallowed as a glide step.
    func testScrollerDragInsideGlideRangeStillUnpins() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        AppKitTranscriptView.currentEventTypeForTests = .leftMouseDragged
        defer {
            AppKitTranscriptView.treatWindowAsVisibleForTests = false
            AppKitTranscriptView.currentEventTypeForTests = nil
        }
        try withAtBottomOnly {
            let (window, hosting, scroll) = try mount(view(messages(40)))
            defer { window.contentView = nil }
            let c = try XCTUnwrap((scroll.documentView as? NSTextView)?.delegate as? AppKitTranscriptView.Coordinator)
            let y = scroll.contentView.bounds.origin.y
            NotificationCenter.default.post(name: NSScrollView.willStartLiveScrollNotification, object: scroll)
            c.glideRange = (y - 131)...(y + 1)
            scroll.contentView.setBoundsOrigin(NSPoint(x: 0, y: y - 100))
            scroll.reflectScrolledClipView(scroll.contentView)
            pump(hosting, 0.1)
            XCTAssertFalse(c.pinnedToLatest, "a scroller drag inside the glide range must unpin")
            NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: scroll)
        }
    }

    /// glideRange must not outlive the glide: cleared on completion and on
    /// cancel, so it cannot suppress a later genuine scroll.
    func testGlideRangeClearsOnCompletionAndOnCancel() throws {
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = false }
        try withAtBottomOnly {
            let base = messages(40)
            let (window, hosting, scroll) = try mount(view(base))
            defer { window.contentView = nil }
            let c = try XCTUnwrap((scroll.documentView as? NSTextView)?.delegate as? AppKitTranscriptView.Coordinator)
            func awaitGlide() -> Bool {
                let end = Date().addingTimeInterval(1.0)
                while Date() < end && c.glideRange == nil {
                    RunLoop.current.run(until: Date().addingTimeInterval(0.005))
                }
                return c.glideRange != nil
            }
            // Completion.
            hosting.rootView = view(base + messages(1, start: 40, repeatBody: 12))
            hosting.layoutSubtreeIfNeeded()
            guard awaitGlide() else { throw XCTSkip("no animated glide was issued in this environment") }
            pump(hosting, 0.8)
            XCTAssertNil(c.glideRange, "glide range must clear when the glide completes")
            // Cancel.
            hosting.rootView = view(base + messages(2, start: 40, repeatBody: 12))
            hosting.layoutSubtreeIfNeeded()
            guard awaitGlide() else { throw XCTSkip("no animated glide was issued in this environment") }
            c.cancelFollow(scroll)
            XCTAssertNil(c.glideRange, "glide range must clear when the follow is cancelled")
            pump(hosting, 0.5)
            // A later genuine scroll up (no glide) unpins.
            UserScrollForTests.scroll(scroll, to: scroll.contentView.bounds.origin.y - 200)
            pump(hosting, 0.1)
            XCTAssertFalse(c.pinnedToLatest, "a genuine scroll after the glide must unpin")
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

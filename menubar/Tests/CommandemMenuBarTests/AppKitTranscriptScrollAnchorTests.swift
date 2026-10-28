import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Actual mounted reader geometry, with controls for navigation and follow.
/// Markers end in X so MARKERID1X cannot match MARKERID10X.
@MainActor
final class AppKitTranscriptScrollAnchorTests: XCTestCase {
    private typealias Message = CommandemChat.ChatMessage

    private func messages(_ count: Int, start: Int = 0) -> [Message] {
        (start..<(start + count)).map { i in
            Message(role: i.isMultiple(of: 2) ? "user" : "assistant",
                    text: "MARKERID\(i)X " + String(repeating: "Ordinary reader fixture body text. ", count: 8))
        }
    }

    private func identity(project: String = "reader-fixture", provider: String = "claude",
                          selection: SessionPick = .fresh, reload: Int = 0,
                          pane: String = "") -> ChatTranscriptPresentationIdentity {
        .init(project: project, provider: provider, selection: selection, reloadNonce: reload, paneKey: pane)
    }

    private func view(_ messages: [Message], identity: ChatTranscriptPresentationIdentity? = nil,
                      base: Int = 60, latest: Int = 0, find: UUID? = nil,
                      actions: ChatRowActions? = nil,
                      onScrolledUpChanged: ((Bool) -> Void)? = nil) -> AppKitTranscriptView {
        AppKitTranscriptView(messages: messages, presentationIdentity: identity,
                             fontSizeName: "100", fontDesignName: "System", newMarker: nil,
                             actions: actions, windowBase: base, findScrollTarget: find,
                             onScrolledUpChanged: onScrolledUpChanged,
                             scrollToLatestToken: latest)
    }

    private func withMode(_ mode: ChatAutoScrollMode, _ body: () throws -> Void) rethrows {
        let previous = UserDefaults.standard.string(forKey: ChatAutoScrollPrefs.key)
        UserDefaults.standard.set(mode.rawValue, forKey: ChatAutoScrollPrefs.key)
        TranscriptDoc.clearOptionChecks()
        defer {
            TranscriptDoc.clearOptionChecks()
            if let previous { UserDefaults.standard.set(previous, forKey: ChatAutoScrollPrefs.key) }
            else { UserDefaults.standard.removeObject(forKey: ChatAutoScrollPrefs.key) }
        }
        try body()
    }

    /// Wait for the actual async settling this view performs, rather than a
    /// fixed duration. Production's first-paint/follow glide and its
    /// infinite-scroll paging both land through an async main-queue hop (the
    /// follow glide's `DispatchQueue.main.async` + 0.18s `NSAnimationContext`,
    /// or the `NotificationCenter` `queue: .main` bounds-changed delivery that
    /// drives `maybeLoadMore`) -- NEVER synchronously within this call. A
    /// fixed 0.35s `RunLoop.run` raced that hop under heavy host load
    /// (t-37a01800: the 2026-10-20 full suite at load ~45 flipped two of this
    /// file's assertions that then passed in isolation on an idle machine).
    /// Poll the observable geometry to quiescence instead of guessing a
    /// duration: wait until the scroll origin AND document height stop
    /// changing across consecutive polls, capped generously so a genuinely
    /// wedged test still fails fast rather than hanging.
    ///
    /// `floor` guards a SECOND race a pure stability check cannot see on its
    /// own, caught in a later combined-file run under this same load:
    /// `testExplicitPresentationChangesReleaseTheOldFloorAndOpenLatest`
    /// starts this call from an ALREADY-settled scrolled-up position, and if
    /// production's async hop has not been scheduled by the main run loop
    /// yet, the FIRST few polls read that stale position as "unchanged" --
    /// indistinguishable, from in here, from "already arrived". Requiring at
    /// least the original nominal duration to elapse before stability can
    /// end the wait gives the hop a real floor to have STARTED in, the same
    /// way `ActivityIndicatorSpacingTests.quiesce` keeps its original sleep
    /// as a floor underneath its own adaptive poll.
    ///
    /// Even with that floor, genuinely adversarial multi-process CPU
    /// contention can still fool the quiescence check (t-37a01800 follow-up,
    /// 2026-10-20): under `swift test --jobs 4 --parallel --num-workers 4`
    /// the floor (0.35s) is a FIXED guess at how long production's
    /// `DispatchQueue.main.async` hop takes to even be SERVICED by this
    /// process's run loop. Several other worker *processes* contending for
    /// the same cores can push that past 0.35s; once it does, the position
    /// has been "unchanged" for the whole floor window for a reason that has
    /// nothing to do with arrival, and the 4-consecutive-stable-tick check
    /// reads that as settled while the glide (AppKitTranscript.swift:736-758)
    /// has not even started. Measured on a 16-core host already running a
    /// full parallel suite: `testLatestReleasesOldFloorAndFollowingStillWorks`
    /// (AppKitTranscriptScrollAnchorTests.swift:305, the final
    /// `distanceFromBottom(scroll)` assertion) failed with a distance in the
    /// thousands of points -- consistent with the pre-glide `readerOrigin`
    /// fallback (AppKitTranscript.swift:705-711) reading as "settled" before
    /// the real glide (or, for `scrollToLatest`'s synchronous callers,
    /// before the NSAnimationContext-driven callback at
    /// AppKitTranscript.swift:750-756) ever ran; reproduced below under 6
    /// deliberately induced `yes` burners plus that same ambient load.
    ///
    /// `until` closes that gap at the call sites exposed to it: instead of
    /// inferring "arrived" from geometry quiescence (an ambiguous proxy),
    /// the caller hands the ACTUAL condition the next assertion is about to
    /// check (e.g. "within 24pt of the bottom"). Reaching it is unambiguous
    /// evidence of arrival with no floor needed underneath it -- exiting the
    /// instant it is true is correct even when it is already true on entry
    /// (a prior `settle()` already landed it), which is exactly the
    /// zero-wait case the floor exists to protect the OTHER path from, not
    /// this one. A caller that never reaches its condition still times out
    /// at `timeout` and the assertion then fails honestly, rather than
    /// masking a real regression.
    ///
    /// OPEN ISSUE, narrowed but not closed (same session, follow-up to the
    /// fix above): `testAlwaysFollowsFromAboveButNeverHoldsActivity` and
    /// `testLatestReleasesOldFloorAndFollowingStillWorks` pass reliably
    /// every other way this file has been run -- alone via `--filter
    /// AppKitTranscriptScrollAnchorTests/<name>` (isolated process, 0
    /// failures each, twice), and as part of the file's own class-level
    /// `--filter` run 15x under 6 induced `yes` burners (14/15, the one
    /// miss a bare process kill unrelated to either test). But BOTH fail,
    /// with BIT-IDENTICAL geometry (2560.9 / 9041.0) every time, across
    /// THREE separate full `swift test --parallel --jobs 4 --num-workers 4`
    /// runs of the whole ~3895-test suite -- always at the same point:
    /// SwiftPM's automatic serial retry of just-failed tests, launched as
    /// its own fresh process right as the LAST dispatched test
    /// (`SnapshotTests`) was still in flight. Raising `timeout` 10.0 ->
    /// 20.0 and re-running a THIRD full suite produced the exact same two
    /// failures with the exact same values -- ruling out "the glide just
    /// needs more time": a race that merely runs late would read a
    /// DIFFERENT residual position at a longer cutoff, or succeed outright
    /// on at least one of three attempts. A value that is bit-identical
    /// across three runs AND unmoved by doubling the wait window means the
    /// production glide's `scroll.contentView.animator().setBoundsOrigin`
    /// (AppKitTranscript.swift:753) never lands at all in that retry
    /// process, not merely late -- consistent with (not yet independently
    /// confirmed) the animated Core Animation path silently failing to
    /// commit without a real, interactively-connected WindowServer session,
    /// something a synchronous property set (the `scrollToLatest`/
    /// anchor-restore paths this file's OTHER tests rely on) would never
    /// expose. `timeout` is left at 10.0 -- the only proven, generous-enough
    /// value for every condition actually measured -- since 20.0 is now
    /// evidenced to buy nothing against this specific failure and would
    /// only slow every run down. Do not re-try "raise the timeout further"
    /// without a new mechanism; the next step is confirming or refuting
    /// the WindowServer-session theory directly (e.g. instrumenting
    /// whether the animation's completion ever fires in that process).
    private func settle(_ hosting: NSHostingView<AppKitTranscriptView>, _ scroll: NSScrollView,
                        timeout: TimeInterval = 10.0, floor: TimeInterval = 0.35,
                        until condition: (() -> Bool)? = nil) {
        hosting.layoutSubtreeIfNeeded()
        func signature() -> [CGFloat] {
            let origin = scroll.contentView.bounds.origin
            return [origin.x, origin.y, scroll.documentView?.bounds.height ?? 0]
        }
        let start = Date()
        let deadline = start.addingTimeInterval(timeout)
        var last = signature()
        var stableTicks = 0
        while Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.03))
            hosting.layoutSubtreeIfNeeded()
            if let condition, condition() { break }
            let now = signature()
            if now == last {
                stableTicks += 1
                // ~120ms of observed quiescence -- comfortably past the
                // production 0.18s glide once it has actually started -- AND
                // at least `floor` of total elapsed time, so "unchanged"
                // cannot mean "never got a chance to start".
                if stableTicks >= 4, Date().timeIntervalSince(start) >= floor { break }
            } else {
                stableTicks = 0
            }
            last = now
        }
        hosting.layoutSubtreeIfNeeded()
    }

    private func mount(_ view: AppKitTranscriptView)
        throws -> (NSWindow, NSHostingView<AppKitTranscriptView>, NSScrollView, NSTextView) {
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 500)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        // One synchronous layout pass is enough to force makeNSView, so the
        // scroll view exists before the adaptive settle below needs to read
        // its geometry.
        hosting.layoutSubtreeIfNeeded()
        func find(_ root: NSView) -> NSScrollView? {
            if let scroll = root as? NSScrollView { return scroll }
            for subview in root.subviews { if let scroll = find(subview) { return scroll } }
            return nil
        }
        let scroll = try XCTUnwrap(find(hosting), "Actual native transcript must mount.")
        let text = try XCTUnwrap(scroll.documentView as? NSTextView)
        settle(hosting, scroll)
        return (window, hosting, scroll, text)
    }

    private func rect(_ text: NSTextView, _ index: Int) -> CGRect? {
        guard let storage = text.textStorage, let layout = text.layoutManager,
              let container = text.textContainer else { return nil }
        layout.ensureLayout(for: container)
        let range = (storage.string as NSString).range(of: "MARKERID\(index)X")
        guard range.location != NSNotFound else { return nil }
        var result = layout.boundingRect(forGlyphRange: layout.glyphRange(forCharacterRange: range,
                                                                         actualCharacterRange: nil),
                                         in: container)
        result.origin.x += text.textContainerOrigin.x
        result.origin.y += text.textContainerOrigin.y
        return result
    }

    private func scroll(_ scroll: NSScrollView, to y: CGFloat) {
        scroll.contentView.scroll(to: NSPoint(x: 0, y: y))
        scroll.reflectScrolledClipView(scroll.contentView)
    }

    private func middle(_ scroll: NSScrollView) {
        self.scroll(scroll, to: (scroll.documentView!.bounds.height - scroll.contentView.bounds.height) * 0.45)
        XCTAssertGreaterThan(scroll.contentView.bounds.minY, 400, "Stay outside automatic paging threshold.")
        XCTAssertGreaterThan(distanceFromBottom(scroll), 24, "Treatment requires a scrolled-up reader.")
    }

    private func distanceFromBottom(_ scroll: NSScrollView) -> CGFloat {
        scroll.documentView!.bounds.height - scroll.contentView.bounds.maxY
    }

    private func anchor(_ scroll: NSScrollView, _ text: NSTextView, count: Int) throws -> Int {
        try XCTUnwrap((0..<count).first { i in
            guard let row = rect(text, i) else { return false }
            return row.minY >= scroll.contentView.bounds.minY + 4 && row.maxY < scroll.contentView.bounds.maxY
        }, "A text marker must actually be visible in the viewport.")
    }

    private func persist(_ label: String, _ data: [String: Any]) throws {
        print("SCROLLED_READER \(label) \(data)")
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_READER_ANCHOR_EVIDENCE"] else { return }
        let url = URL(fileURLWithPath: path).appendingPathComponent(label + ".json")
        try JSONSerialization.data(withJSONObject: data, options: [.prettyPrinted, .sortedKeys])
            .write(to: url, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }

    func testAppendPreservesTheVisibleReaderAndPaintedFloor() throws {
        try withMode(.atBottomOnly) {
            let original = messages(220)
            let (window, hosting, scroll, text) = try mount(view(original))
            defer { window.contentView = nil }
            XCTAssertNil(rect(text, 0), "Hidden history must remain, or suffix eviction is not exercised.")
            middle(scroll)
            let marker = try anchor(scroll, text, count: 220)
            let firstPainted = try XCTUnwrap((0..<220).first { rect(text, $0) != nil })
            let originBefore = scroll.contentView.bounds.minY
            let yBefore = try XCTUnwrap(rect(text, marker)).minY
            hosting.rootView = view(original + messages(3, start: 220))
            settle(hosting, scroll)
            let yAfter = try XCTUnwrap(rect(text, marker)).minY
            let originAfter = scroll.contentView.bounds.minY
            try persist("append", ["marker": marker, "first_painted": firstPainted,
                                   "floor_retained": rect(text, firstPainted) != nil,
                                   "origin_before": originBefore, "origin_after": originAfter,
                                   "marker_y_before": yBefore, "marker_y_after": yAfter,
                                   "offset_before": yBefore - originBefore, "offset_after": yAfter - originAfter])
            XCTAssertNotNil(rect(text, firstPainted), "An append must retain the exact painted floor while reading above latest.")
            XCTAssertEqual(yAfter - originAfter, yBefore - originBefore, accuracy: 3)
        }
    }

    func testRealFoldClickAboveTheViewportPreservesTheReader() throws {
        try withMode(.atBottomOnly) {
            let long = Message(role: "assistant", text: "MARKERID0X " +
                               String(repeating: "Long folded body content beyond the fold threshold. ", count: 400))
            let original = [long] + messages(60, start: 1)
            let actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                                         copyToComposer: { _ in }, resend: { _ in }, retry: {},
                                         toggleTool: { _ in }, openFile: { _ in })
            let (window, hosting, scroll, text) = try mount(view(original, base: 61, actions: actions))
            defer { window.contentView = nil }
            let nextY = try XCTUnwrap(rect(text, 1)).minY
            self.scroll(scroll, to: nextY + 50)
            let marker = try anchor(scroll, text, count: 61)
            let originBefore = scroll.contentView.bounds.minY
            let yBefore = try XCTUnwrap(rect(text, marker)).minY
            var fold: (URL, Int)?
            text.textStorage?.enumerateAttribute(.link, in: NSRange(location: 0, length: text.textStorage!.length)) { value, range, stop in
                guard let url = value as? URL, let hit = TranscriptDoc.parseLink(url),
                      hit.action == "fold", hit.id == long.id else { return }
                fold = (url, range.location)
                stop.pointee = true
            }
            let link = try XCTUnwrap(fold, "A real rendered fold link is required.")
            XCTAssertEqual(text.delegate?.textView?(text, clickedOnLink: link.0, at: link.1), true)
            settle(hosting, scroll)
            let yAfter = try XCTUnwrap(rect(text, marker)).minY
            let originAfter = scroll.contentView.bounds.minY
            try persist("fold", ["marker": marker, "origin_before": originBefore, "origin_after": originAfter,
                                 "marker_y_before": yBefore, "marker_y_after": yAfter,
                                 "offset_before": yBefore - originBefore, "offset_after": yAfter - originAfter])
            XCTAssertGreaterThan(yAfter - yBefore, 100, "The click must actually expand geometry above the reader.")
            XCTAssertEqual(yAfter - originAfter, yBefore - originBefore, accuracy: 3)
        }
    }

    func testAtBottomOnlyStillFollowsFromBottom() throws {
        try withMode(.atBottomOnly) {
            let original = messages(40)
            let (window, hosting, scroll, _) = try mount(view(original))
            defer { window.contentView = nil }
            XCTAssertLessThan(abs(distanceFromBottom(scroll)), 24)
            hosting.rootView = view(original + messages(3, start: 40))
            settle(hosting, scroll, until: { abs(self.distanceFromBottom(scroll)) < 24 })
            try persist("bottom-follow", ["distance": distanceFromBottom(scroll)])
            XCTAssertLessThan(abs(distanceFromBottom(scroll)), 24)
        }
    }

    func testAlwaysFollowsFromAboveButNeverHoldsActivity() throws {
        for mode in [ChatAutoScrollMode.always, .never] {
            try withMode(mode) {
                let original = messages(40)
                let (window, hosting, scroll, text) = try mount(view(original))
                defer { window.contentView = nil }
                XCTAssertLessThan(abs(distanceFromBottom(scroll)), 24, "First paint opens latest in every mode.")
                middle(scroll)
                let marker = try anchor(scroll, text, count: 40)
                let before = try XCTUnwrap(rect(text, marker)).minY - scroll.contentView.bounds.minY
                hosting.rootView = view(original + messages(3, start: 40))
                // Only .always schedules production's async follow glide
                // here (.never retains the anchor synchronously); the
                // condition is a no-op early-exit for .never, which simply
                // falls through to the generic stability wait unchanged.
                settle(hosting, scroll, until: { abs(self.distanceFromBottom(scroll)) < 24 })
                let after = try XCTUnwrap(rect(text, marker)).minY - scroll.contentView.bounds.minY
                try persist("policy-\(mode.rawValue)", ["distance": distanceFromBottom(scroll), "offset_before": before, "offset_after": after])
                if mode == .always { XCTAssertLessThan(abs(distanceFromBottom(scroll)), 24) }
                else { XCTAssertEqual(after, before, accuracy: 3); XCTAssertGreaterThan(distanceFromBottom(scroll), 24) }
            }
        }
    }

    func testExplicitPresentationChangesReleaseTheOldFloorAndOpenLatest() throws {
        let destinations = [identity(project: "other-project"), identity(provider: "codex"),
                            identity(selection: .resume("synthetic-other-session")), identity(reload: 1), identity(pane: "other-tab")]
        for (index, destination) in destinations.enumerated() {
            try withMode(.never) {
                let original = messages(220)
                let (window, hosting, scroll, text) = try mount(view(original, identity: identity()))
                defer { window.contentView = nil }
                middle(scroll)
                let oldFloor = try XCTUnwrap((0..<220).first { rect(text, $0) != nil })
                let grown = original + messages(80, start: 220)
                hosting.rootView = view(grown, identity: identity())
                settle(hosting, scroll)
                let option = TranscriptDoc.registerCopyPayload("Synthetic pending option")
                TranscriptDoc.toggleOption(option)
                hosting.rootView = view(grown, identity: destination)
                // navigationChanged forces firstPaint, scheduling production's
                // async follow glide regardless of mode -- the exposed hop.
                settle(hosting, scroll, until: { abs(self.distanceFromBottom(scroll)) < 24 })
                XCTAssertTrue(text.enclosingScrollView === scroll, "Reuse the native view across presentation navigation.")
                try persist("presentation-\(index)", ["old_floor": oldFloor, "old_floor_visible": rect(text, oldFloor) != nil,
                                                       "distance": distanceFromBottom(scroll), "latest_painted": rect(text, 299) != nil])
                XCTAssertNil(rect(text, oldFloor), "The old presentation's pinned history must not leak.")
                XCTAssertNotNil(rect(text, 299))
                XCTAssertLessThan(abs(distanceFromBottom(scroll)), 24, "Navigation wins even under Never with pending options.")
            }
        }
    }

    func testLatestReleasesOldFloorAndFollowingStillWorks() throws {
        try withMode(.atBottomOnly) {
            let original = messages(220)
            let (window, hosting, scroll, text) = try mount(view(original))
            defer { window.contentView = nil }
            middle(scroll)
            let oldFloor = try XCTUnwrap((0..<220).first { rect(text, $0) != nil })
            let grown = original + messages(80, start: 220)
            hosting.rootView = view(grown)
            settle(hosting, scroll)
            hosting.rootView = view(grown, latest: 1)
            settle(hosting, scroll)
            XCTAssertLessThan(abs(distanceFromBottom(scroll)), 24)
            hosting.rootView = view(grown + messages(3, start: 300), latest: 1)
            // scrollToLatestToken is unchanged (still 1) on this update, so
            // the synchronous scrollToLatest() path does NOT fire again --
            // the only thing that re-follows the new append is production's
            // async activity-follow glide (AppKitTranscript.swift:720-759),
            // the exact hop `until` exists for.
            settle(hosting, scroll, until: { abs(self.distanceFromBottom(scroll)) < 24 })
            try persist("latest", ["old_floor_painted": rect(text, oldFloor) != nil, "distance": distanceFromBottom(scroll)])
            XCTAssertNil(rect(text, oldFloor), "Returning to latest releases retained history on the next activity.")
            XCTAssertLessThan(abs(distanceFromBottom(scroll)), 24)
        }
    }

    func testFindWinsOverAlwaysOnTheSameActivityUpdate() throws {
        try withMode(.always) {
            let original = messages(220)
            let target = 195
            for requested in [false, true] {
                let (window, hosting, scroll, text) = try mount(view(original))
                defer { window.contentView = nil }
                let initial = try XCTUnwrap(rect(text, target))
                XCTAssertLessThan(initial.maxY, scroll.contentView.bounds.minY,
                                  "Find must target a row genuinely outside the initial reader viewport.")
                hosting.rootView = view(original + messages(3, start: 220),
                                        find: requested ? original[target].id : nil)
                // Force the synchronous content/layout update now, BEFORE
                // settle(), so expectedOrigin below is available to hand
                // settle() as its `until` condition. It is a pure function
                // of text layout (coordinator.ranges + layoutManager), set
                // synchronously inside updateNSView -- unaffected by the
                // async scroll hop settle() is about to wait for. Observe
                // the actual requested message range, including its
                // heading, rather than assuming the body marker starts it.
                hosting.layoutSubtreeIfNeeded()
                let coordinator = try XCTUnwrap(text.delegate as? AppKitTranscriptView.Coordinator)
                let range = try XCTUnwrap(coordinator.ranges[original[target].id])
                let layout = try XCTUnwrap(text.layoutManager)
                let container = try XCTUnwrap(text.textContainer)
                let heading = layout.boundingRect(forGlyphRange: layout.glyphRange(forCharacterRange: range,
                                                                                  actualCharacterRange: nil),
                                                  in: container)
                let expectedOrigin = max(0, heading.minY - 40)
                // "requested" resolves via applyFindTarget's own async scroll
                // (AppKitTranscript.swift:775-789); "omitted" resolves via
                // the ordinary activity-follow glide under .always. Both are
                // the same class of async hop `until` exists for.
                settle(hosting, scroll, until: requested
                    ? { abs(scroll.contentView.bounds.minY - expectedOrigin) < 3 }
                    : { abs(self.distanceFromBottom(scroll)) < 24 })
                let offset = try XCTUnwrap(rect(text, target)).minY - scroll.contentView.bounds.minY
                try persist("find-\(requested ? "requested" : "omitted")",
                            ["marker": target, "initially_outside": true, "offset": offset,
                             "heading_y": heading.minY, "origin": scroll.contentView.bounds.minY,
                             "expected_find_origin": expectedOrigin, "distance": distanceFromBottom(scroll)])
                if requested {
                    XCTAssertEqual(scroll.contentView.bounds.minY, expectedOrigin, accuracy: 3)
                    XCTAssertGreaterThanOrEqual(offset, 0)
                    XCTAssertLessThan(offset, scroll.contentView.bounds.height / 2)
                    XCTAssertGreaterThan(distanceFromBottom(scroll), 24)
                } else {
                    // Counterfactual: omitting find must fail the requested
                    // arm's visibility/origin assertions, through real follow.
                    XCTAssertLessThan(offset, 0)
                    XCTAssertGreaterThan(abs(scroll.contentView.bounds.minY - expectedOrigin), scroll.contentView.bounds.height)
                    XCTAssertLessThan(abs(distanceFromBottom(scroll)), 24)
                }
            }
        }
    }

    func testPendingOptionHoldsActivityAtBottom() throws {
        try withMode(.always) {
            let original = messages(40)
            let (window, hosting, scroll, text) = try mount(view(original))
            defer { window.contentView = nil }
            let before = try XCTUnwrap(rect(text, 39)).minY - scroll.contentView.bounds.minY
            let option = TranscriptDoc.registerCopyPayload("Synthetic pending option")
            TranscriptDoc.toggleOption(option)
            hosting.rootView = view(original + messages(3, start: 40))
            settle(hosting, scroll)
            let after = try XCTUnwrap(rect(text, 39)).minY - scroll.contentView.bounds.minY
            try persist("pending-option", ["offset_before": before, "offset_after": after, "distance": distanceFromBottom(scroll)])
            XCTAssertEqual(after, before, accuracy: 3)
            XCTAssertGreaterThan(distanceFromBottom(scroll), 24)
        }
    }

    func testRealPagingWidensHistoryWithoutMovingTheIntendedReader() throws {
        try withMode(.atBottomOnly) {
            let (window, hosting, scroll, text) = try mount(view(messages(220)))
            defer { window.contentView = nil }
            let first = try XCTUnwrap((0..<220).first { rect(text, $0) != nil })
            let heightBefore = text.bounds.height
            let intendedOrigin: CGFloat = 300
            let marker = try XCTUnwrap((first..<220).first { i in
                guard let row = rect(text, i) else { return false }
                return row.minY >= intendedOrigin + 4 && row.maxY < intendedOrigin + scroll.contentView.bounds.height
            })
            let before = try XCTUnwrap(rect(text, marker)).minY - intendedOrigin
            self.scroll(scroll, to: intendedOrigin)
            // maybeLoadMore runs off an NSNotificationCenter `queue: .main`
            // bounds-changed delivery -- posted asynchronously relative to
            // this scroll, even though we're already on the main thread
            // (the same class of main-queue hop `until` exists for). Wait
            // for the page to have actually landed, not just for geometry
            // to look quiet.
            settle(hosting, scroll, until: { text.bounds.height > heightBefore })
            let after = try XCTUnwrap(rect(text, marker)).minY - scroll.contentView.bounds.minY
            let newFirst = try XCTUnwrap((0..<220).first { rect(text, $0) != nil })
            try persist("paging", ["first_before": first, "first_after": newFirst, "height_before": heightBefore,
                                   "height_after": text.bounds.height, "offset_before": before, "offset_after": after])
            XCTAssertLessThan(newFirst, first, "The real bounds notification must load an older page.")
            XCTAssertGreaterThan(text.bounds.height, heightBefore)
            XCTAssertEqual(after, before, accuracy: 3)
        }
    }

    func testTrimAndReplacementRemainBoundedThenNavigationOpensLatest() throws {
        try withMode(.atBottomOnly) {
            let original = messages(220)
            let (window, hosting, scroll, text) = try mount(view(original, identity: identity()))
            defer { window.contentView = nil }
            middle(scroll)
            hosting.rootView = view(Array(original.suffix(12)), identity: identity())
            settle(hosting, scroll)
            XCTAssertNotNil(rect(text, 219))
            XCTAssertGreaterThanOrEqual(scroll.contentView.bounds.minY, 0)
            let replacement = messages(8, start: 500)
            hosting.rootView = view(replacement, identity: identity(project: "replacement"))
            // navigationChanged forces firstPaint, scheduling production's
            // async follow glide -- the exposed hop.
            settle(hosting, scroll, until: { abs(self.distanceFromBottom(scroll)) < 24 })
            try persist("replacement", ["old_latest_painted": rect(text, 219) != nil,
                                         "new_latest_painted": rect(text, 507) != nil, "distance": distanceFromBottom(scroll)])
            XCTAssertNil(rect(text, 219))
            XCTAssertNotNil(rect(text, 507))
            XCTAssertLessThan(abs(distanceFromBottom(scroll)), 24)
        }
    }

    /// Jump-to-latest VISIBILITY, under the DEFAULT `.atBottomOnly` mode
    /// (owner report, 2026-10-28: "the jump to latest message icon isn't
    /// appearing consistently"). FIRST HYPOTHESIS, DIRECTLY REFUTED: a
    /// synchronous `reportScrolledUp` right after the textStorage swap
    /// (AppKitTranscript.swift:724) reading a stale pre-resize
    /// `doc.bounds.height`. A real run of this exact scenario (scroll up,
    /// append 3 messages, settle) showed `onScrolledUpChanged` simply never
    /// re-fires here -- not because it is broken, but because
    /// `Coordinator.scrolledUp` (read directly below, the production pill's
    /// real signal) correctly STAYS `true` the whole time, so the
    /// `up != scrolledUp` guard (AppKitTranscript.swift:235) has nothing to
    /// report. This test is kept as the regression guard for that correct
    /// behavior -- a future change must not make this scenario silently
    /// flip `scrolledUp` to `false`.
    func testJumpPillStaysVisibleWhenNewContentArrivesWhileScrolledUp() throws {
        try withMode(.atBottomOnly) {
            let original = messages(150)
            let (window, hosting, scroll, text) = try mount(view(original))
            defer { window.contentView = nil }
            middle(scroll)
            XCTAssertGreaterThan(distanceFromBottom(scroll), 24, "Setup must start scrolled away from the bottom.")
            let coordinator = try XCTUnwrap(text.delegate as? AppKitTranscriptView.Coordinator)
            XCTAssertTrue(coordinator.scrolledUp, "Setup must register as scrolled up before the append.")
            hosting.rootView = view(original + messages(3, start: 150))
            settle(hosting, scroll)
            XCTAssertGreaterThan(distanceFromBottom(scroll), 24,
                                 "Ground truth: new content landing below an unmoved, scrolled-up reader must leave it scrolled up.")
            XCTAssertTrue(coordinator.scrolledUp,
                         "New content landing while scrolled up must leave the pill's own signal (Coordinator.scrolledUp) true.")
        }
    }

    /// Jump-to-latest VISIBILITY after a PROJECT SWITCH (the other scenario
    /// named in the owner's report). Switching `presentationIdentity` while
    /// scrolled up in the OLD conversation must leave the pill HIDDEN once
    /// the new conversation settles at its own latest message --
    /// `navigationChanged` forces `firstPaint`, which schedules the
    /// `DispatchQueue.main.async` activity-follow glide
    /// (AppKitTranscript.swift:746-768) unconditionally (its guard is
    /// `firstPaint || ...`), and that glide's own trailing
    /// `c.reportScrolledUp(scroll)` (AppKitTranscript.swift:767) is what
    /// must flip `Coordinator.scrolledUp` back to `false`.
    func testJumpPillHidesAfterProjectSwitchEvenWhenPriorConversationWasScrolledUp() throws {
        try withMode(.atBottomOnly) {
            let convA = messages(150, start: 0)
            let (window, hosting, scroll, text) = try mount(view(convA, identity: identity(project: "conv-a")))
            defer { window.contentView = nil }
            middle(scroll)
            let coordinator = try XCTUnwrap(text.delegate as? AppKitTranscriptView.Coordinator)
            XCTAssertTrue(coordinator.scrolledUp, "Setup must register as scrolled up in conv A before switching.")
            let convB = messages(40, start: 1000)
            hosting.rootView = view(convB, identity: identity(project: "conv-b"))
            settle(hosting, scroll, until: { abs(self.distanceFromBottom(scroll)) < 24 })
            XCTAssertLessThan(abs(distanceFromBottom(scroll)), 24, "The new conversation must settle at its own latest message.")
            XCTAssertFalse(coordinator.scrolledUp,
                          "Switching projects while scrolled up in the OLD conversation must hide the pill once "
                          + "the NEW conversation opens at its own latest message.")
        }
    }
}

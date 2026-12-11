import AppKit
import SwiftUI

/// DIAGNOSTIC: one stderr line per `commandem-chat://` link-click stage,
/// gated by `COMMANDEM_TRACE_LINKS=1` (off by default, cheap when off -- one
/// environment lookup). Added while chasing the owner's 2026-10-13 report
/// that "Use N selected" renders and checking a box works, but the composer
/// never receives the checked option's text. Names the exact stage a future
/// link-dispatch bug drops at, instead of re-deriving it from scratch.
func traceLinkEvent(_ message: @autoclosure () -> String) {
    guard ProcessInfo.processInfo.commandemEnv("TRACE_LINKS") == "1" else { return }
    FileHandle.standardError.write(Data("commandem-trace-links: \(message())\n".utf8))
}

// AppKitTranscriptView -- the DOCUMENT chat transcript. Behind
// COMMANDEM_APPKIT_CHAT=1 or the `commandem.appkitChat` preference (Settings >
// Chat > Chat rendering); default ON (explicit false is honored).
//
// STAGE 2 SHIPPED (2026-08-18): the objection to this renderer was always
// correct -- a document cannot hold an action bar, so 229x cost you every
// per-message control. It does not have to. Actions ride LINK RUNS, the
// DiffDoc precedent (per-hunk Stage/Discard): a link is an ATTRIBUTE on a
// range of text, so per-message targeting costs NO layout, and NSTextView
// hands back the click with its character index. Copy / Reply / Edit /
// Resend / Retry / tool expand / open-file / show-earlier /
// find-in-chat all work here now. A click rebuilds the text storage IN
// PLACE, so expanding a message never re-renders the pane (which holds ~69
// Pickers -- re-rendering it to open one disclosure would be the exact cost
// this renderer exists to avoid). Bubble colours, fonts and conversation
// styles are painted by the native document; the pane owns chat background.
//
// WHY. Field wedge distribution by pane: Chat 390 / Roadmap 231 / Diff 224 /
// Files 8. Files is the one pane whose scrollable CONTENT is a real AppKit
// text editor, and it is ~50x quieter than the rest. Chat is both the
// most-wedged and the most-used surface. Eleven view-level levers are refuted,
// the recursion is 164 levels of SwiftUI placement with ~0 app frames, and no
// tree edit has ever moved it -- so the remaining question is whether a pane
// whose scrollable content has NO SwiftUI layout wedges at all.
//
// THE DECISIVE PROPERTY, and the whole point of this stage: the SwiftUI side
// proposes ONE size to this representable and never sees the content. There is
// no ScrollView, no LazyVStack, no ForEach, no per-row placement and therefore
// no alignment-guide resolution inside the scrolled region. NSScrollView does
// its own scrolling; TextKit does its own layout. If the wedge survives that,
// the rewrite is pointless and stage 2 must not start.
//
// DELIBERATELY NO sizeThatFits. TranscriptDocView implements it (it is a leaf
// INSIDE a SwiftUI stack and must answer a height), and that answer is exactly
// the upward size propagation the pane's greedy frame exists to stop. This view
// fills whatever it is given instead, so content size can never propagate into
// the parent stack. Returning a content height here would re-create the thing
// being tested.
//
// RE-TESTING AN UNSAFE REFUTATION, stated plainly: "convert the live tail to
// TextKit" was measured and refuted earlier in this campaign -- but against the
// AX GATE, which has since been shown to reproduce a DIFFERENT phenomenon
// (detail:Diff under ~812 accessibility requests) than the field bug
// (detail:Chat under ~4). That refutation is not safe and this stage re-tests
// it against the scroll reproducer.
struct AppKitTranscriptView: NSViewRepresentable {
    @Environment(\.renderContext) private var renderContext
    @Environment(\.openChatAppearanceSettings) private var openChatAppearanceSettings
    @Environment(\.chatHistoryContextMenuRoutes) private var chatHistoryContextMenuRoutes
    @Environment(\.linkOpenRoute) private var linkOpenRoute
    @Environment(\.transcriptMediaRoot) private var mediaRoot
    @StateObject private var mediaEpoch = TranscriptMedia.EpochFollower()
    let messages: [CommandemChat.ChatMessage]
    var presentationIdentity: ChatTranscriptPresentationIdentity? = nil
    let fontSizeName: String
    let fontDesignName: String
    let newMarker: Date?
    /// Follow mode: scroll to the bottom when new content lands AND the user
    /// was already at the bottom. Computed from the scroll view's own geometry
    /// (documentVisibleRect vs documentView bounds) rather than from a sentinel
    /// view's realization, so it costs nothing and cannot oscillate -- the
    /// atBottom sentinel and its 0.25s debounce simply do not exist here.
    var followBottom: Bool = true
    @AppStorage(ChatAutoScrollPrefs.key) private var autoScrollMode = ChatAutoScrollPrefs.defaultMode
    /// STAGE 2: the per-message actions, carried as link runs. `nil` keeps the
    /// stage-1 read-only document (what the flag shipped with).
    var actions: ChatRowActions?
    var canRetry: Bool = false
    /// Threaded straight into TranscriptDoc.ActionPolicy.canRewind -- see its
    /// doc comment. Defaults true so existing callers (tests, previews) are
    /// unaffected; the live pane passes the real per-agent/privacy-mode
    /// capability check.
    var canRewind: Bool = true
    /// "Show N earlier messages" -- the escape hatch the clamp requires. nil
    /// when there is nothing hidden.
    /// The BUDGETED window size: how many of `messages` to paint before the
    /// reader asks for more. Growth beyond it is owned by the coordinator, not
    /// by SwiftUI -- see maybeLoadMore.
    var windowBase: Int = 0
    var onShowAllHistory: (() -> Void)?
    var onBrowseSavedHistory: (() -> Void)? = nil
    /// Bounded immutable painted saved source; never a live tool action.
    var onOpenSavedActivity: (([CommandemChat.ChatMessage], UUID) -> Void)? = nil
    /// Find-in-chat: scroll this message into view. A document has no per-row
    /// view to target, so the assembly hands back character ranges instead.
    var findScrollTarget: UUID?
    /// The message a Needs you item points at, marked until the item is done or
    /// snoozed (YourSteps.swift). Resolved by the pane; painted by the layout
    /// manager; never part of the document key.
    var needsYouMessage: UUID? = nil
    /// The bubble-color pref, so the document matches the old renderer's look.
    var bubbleColorName: String = "Blue"
    /// Jump-to-latest (regression fix after the 229x document conversion: the
    /// old SwiftUI transcript had a jump pill; follow-mode alone left no way
    /// BACK to the newest message once you scrolled up). Reports the
    /// scrolled-up state (flips only at the bottom boundary, not per tick) so a
    /// SwiftUI overlay can show the pill; a change in scrollToLatestToken scrolls
    /// to the bottom. Both stay OUT of the document rebuild (the key guard).
    var onScrolledUpChanged: ((Bool) -> Void)? = nil
    var scrollToLatestToken: Int = 0
    /// The sender label for assistant turns ("Claude", "Codex", ...). This
    /// view NEVER set it, so the document path -- the shipped renderer --
    /// showed the Style default "Assistant" no matter which agent was picked
    /// (owner report 2026-09-13); the chatAgentName environment only fed the
    /// pre-conversion SwiftUI transcript. Passed explicitly because an
    /// explicit argument cannot silently miss a representable the way an
    /// environment default can.
    var agentName: String = "Assistant"

    // A long-message-only Settings edit must invalidate this native leaf even
    // when its parent transcript's message/font/color inputs compare equal.
    @AppStorage(ChatAppearancePrefs.longUserStyleKey) private var longUserStyle = "block"

    @Environment(\.transcriptLook) private var look
    @Environment(\.transcriptPalette) private var providerPalette
    @Environment(\.colorScheme) private var colorScheme
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @ThemeGeneration private var themeGeneration

    private var style: TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: ChatAppearancePrefs.size(fontSizeName),
              designName: fontDesignName,
              bubbleName: bubbleColorName,
              showSender: ChatAppearancePrefs.showSender,
              showStamp: ChatAppearancePrefs.showTimestamp,
              showInfoDot: true,
              bubbleRadius: ChatAppearancePrefs.bubbleRadius,
              inlineActions: ChatAppearancePrefs.inlineActions,
              agentName: agentName,
              foldSteps: ChatAppearancePrefs.foldSteps,
              longUserStyle: LongUserBubbleStyle(rawValue: longUserStyle) ?? .block)
        s.apply(look: look)
        s.dark = colorScheme == .dark
        s.accentName = accentName
        s.mediaRoot = mediaRoot
        mediaEpoch.root = mediaRoot
        s.mediaEpoch = TranscriptMedia.epochMatters(messages, root: mediaRoot) ? TranscriptMedia.epoch(forRoot: mediaRoot) : 0
        s.providerSeeds = providerPalette?.providerSeeds ?? .production
        _ = themeGeneration
        return s
    }

    /// Hard bound on `followInFlight`: glide duration (0.18s) + slack, measured
    /// from scheduling. Test seams below let a test shorten it and simulate a
    /// glide whose completion never fires.
    static let glideDuration: CFAbsoluteTime = 0.18
    nonisolated(unsafe) static var followInFlightSlack: CFAbsoluteTime = 0.5
    nonisolated(unsafe) static var suppressGlideCompletionForTests = false
    /// Test seams: the animator never commits (no movement, no completion), and
    /// a never-ordered test window counts as visible.
    nonisolated(unsafe) static var simulateDeadGlideForTests = false
    nonisolated(unsafe) static var treatWindowAsVisibleForTests = false
    /// Test seam: the event type `liveGestureIsMouseDrag` should see.
    nonisolated(unsafe) static var currentEventTypeForTests: NSEvent.EventType?
    /// A scroller-thumb drag reaches the scroll view as mouse events, never as
    /// scroll-wheel events, so `liveScrolling` is its only signal. It must
    /// never be mistaken for our own glide. `NSApp.currentEvent` is merely the
    /// last dequeued event (a click can leave it stale), so only a DRAG event
    /// delivered within the last `dragRecency` seconds counts.
    static let dragRecency: TimeInterval = 0.25
    static func liveGestureIsMouseDrag() -> Bool {
        if let t = currentEventTypeForTests { return t == .leftMouseDragged }
        guard let e = NSApp?.currentEvent, e.type == .leftMouseDragged else { return false }
        return ProcessInfo.processInfo.systemUptime - e.timestamp < dragRecency
    }
    static var followInFlightDeadline: CFAbsoluteTime { glideDuration + followInFlightSlack }

    /// Animating into a window nobody can see (occluded/minimized/background
    /// Space) is where an animator group is most likely to drop its commit;
    /// jump there instead.
    static func windowIsVisible(_ scroll: NSScrollView) -> Bool {
        if treatWindowAsVisibleForTests { return true }
        guard let w = scroll.window else { return false }
        return w.isVisible && w.occlusionState.contains(.visible)
    }

    /// Constant-time probe: no layout, text copies, preferences, or disk I/O.
    static func emptyRenderCause(messageCount: Int, characters: Int?,
                                 document: NSRect?, viewport: NSRect) -> String? {
        guard messageCount > 0, viewport.width > 0, viewport.height > 0 else { return nil }
        guard let document, let characters else { return "missing-document" }
        if characters == 0 { return "empty-storage" }
        if document.height <= 0 { return "zero-document-height" }
        if !document.intersects(viewport) { return "viewport-outside-document" }
        return nil
    }

    /// Moves a viewport that sits past the document's end back onto its last
    /// screen. Returns true when it moved. Constant time: no layout or I/O.
    @discardableResult
    static func clampViewportIntoDocument(_ scroll: NSScrollView) -> Bool {
        guard let doc = scroll.documentView else { return false }
        let clip = scroll.contentView
        let maxY = max(0, doc.bounds.height - clip.bounds.height)
        guard clip.bounds.origin.y > maxY + 0.5 else { return false }
        clip.scroll(to: NSPoint(x: clip.bounds.origin.x, y: maxY))
        scroll.reflectScrolledClipView(clip)
        return true
    }

    final class Coordinator: NSObject, NSTextViewDelegate {
        private var lastEmptyRenderCause: String?
        var renderUpdateReason = "created"
        // Injectable sink keeps fixture checks off the owner's support directory.
        var renderHealthSink: (String) -> Void = { line in
            DispatchQueue.global(qos: .utility).async { ChatTrace.note(line) }
        }

        func checkRenderedDocument(_ scroll: NSScrollView, phase: String) {
            guard AppKitTranscriptView.windowIsVisible(scroll) else { return }
            let doc = scroll.documentView
            let characters = (doc as? NSTextView)?.textStorage?.length
            let viewport = scroll.contentView.bounds
            let cause = AppKitTranscriptView.emptyRenderCause(
                messageCount: messages.count, characters: characters,
                document: doc?.bounds, viewport: viewport)
            defer { lastEmptyRenderCause = cause }
            if cause == "viewport-outside-document", let doc,
               AppKitTranscriptView.clampViewportIntoDocument(scroll) {
                // Owner report 2026-11-19 (455 RENDER-EMPTY records in one
                // chat_events.log): under the message cap the window slides,
                // the document shrinks (12480 pt) and the viewport stays at the
                // old offset (y 15426), so the pane shows nothing. Heal at
                // once and keep the breadcrumb so the cause stays visible.
                renderHealthSink("RENDER-HEALED cause=\(cause) phase=\(phase) "
                    + "document=\(doc.bounds) viewport-was=\(viewport) "
                    + "viewport=\(scroll.contentView.bounds) pinned=\(pinnedToLatest)")
                lastEmptyRenderCause = nil
                return
            }
            guard let cause, cause != lastEmptyRenderCause else { return }
            renderHealthSink("RENDER-EMPTY cause=\(cause) phase=\(phase) "
                + "identity=\(String(describing: presentationIdentity)) coordinator=\(ObjectIdentifier(self)) "
                + "msgs=\(messages.count) chars=\(characters ?? -1) key=\(key) hasPainted=\(hasPainted) update=\(renderUpdateReason) "
                + "document=\(String(describing: doc?.bounds)) viewport=\(viewport) "
                + "ranges=\(ranges.count) windowBase=\(windowBase) paintedStart=\(String(describing: paintedStart)) "
                + "follow=\(followInFlight) generation=\(followGeneration) pinned=\(pinnedToLatest)")
        }

        var key: Int = 0
        var hasPainted = false
        var presentationIdentity: ChatTranscriptPresentationIdentity?
        var followGeneration = 0
        /// True from the moment an activity follow is scheduled until its glide
        /// lands (or is superseded/refused). The follow is an async hop plus a
        /// 0.18s glide, so for that window the document has ALREADY grown while
        /// the viewport has not caught up; geometry alone then reads a reader
        /// who is following as "scrolled up" and the next streaming update
        /// drops the follow (and its generation bump cancels the pending one).
        /// Counted as "at bottom" by the next update's decision.
        var followInFlight = false
        /// STICKY INTENT (replaces "was the reader at the bottom?" read from
        /// geometry at each update). True on open/latest; ONLY a user-input
        /// move up (wheel, scroller drag, keyboard paging), find, or explicit
        /// navigation away clears it; the reader reaching the bottom again, the
        /// jump-to-latest pill, or opening re-pins it. Geometry never clears
        /// it, so a glide that did not land, content growth, a slow frame or an
        /// occluded window cannot make following stop.
        var pinnedToLatest = true
        /// >0 while a user-input scroll (wheel / keyboard paging) is applied.
        var userInput = 0
        /// Between willStart/didEnd live-scroll (trackpad gesture, scroller drag).
        var liveScrolling = false
        var lastOriginY: CGFloat = 0
        /// >0 while OUR OWN code moves the viewport (rebuild, anchor restore,
        /// page load, settle). Those moves can arrive mid-gesture and carry
        /// negative deltas; they are never user input.
        var ownMove = 0
        /// Origin range (from...target) of OUR OWN follow glide, tagged with the
        /// follow generation that issued it. CoreAnimation reports the
        /// animator's model value (the target) first and then the intermediate
        /// steps, so the steps look like a move UP from the target. Without
        /// this, a live gesture (fingers resting on the trackpad) classified
        /// those steps as the reader scrolling away and unpinned. It is honoured
        /// only while its generation is still current, so a superseded,
        /// cancelled or dropped follow can never leave a stale range behind.
        var glide: (generation: Int, range: ClosedRange<CGFloat>)?
        var glideRange: ClosedRange<CGFloat>? {
            get { glide.flatMap { $0.generation == followGeneration ? $0.range : nil } }
            set { glide = newValue.map { (followGeneration, $0) } }
        }
        /// Injected so tests control "now".
        var clock: () -> CFAbsoluteTime = { CFAbsoluteTimeGetCurrent() }
        /// How recent a non-zero scroll-wheel/trackpad delta must be for the
        /// reader to count as ACTIVELY scrolling.
        static let wheelRecency: TimeInterval = 0.1
        var lastWheelMotionAt: CFAbsoluteTime?
        /// True only while scroll events with real motion are arriving (one
        /// within `wheelRecency`). A phase alone proves nothing: fingers resting
        /// mid-gesture leave the last phase at "changed" and send no motion, and
        /// that is exactly when a glide step must not be read as the reader.
        /// NSScrollView may apply a gesture's moves outside the `userInput`
        /// bracket, so motion itself is the signal.
        var wheelGestureActive: Bool {
            guard let t = lastWheelMotionAt else { return false }
            return clock() - t < Self.wheelRecency
        }

        func noteWheelEvent(_ e: NSEvent) {
            if e.scrollingDeltaX != 0 || e.scrollingDeltaY != 0 { lastWheelMotionAt = clock() }
        }

        /// Distance of the viewport's bottom edge above the document bottom.
        func distanceFromBottom(_ scroll: NSScrollView) -> CGFloat {
            guard let doc = scroll.documentView else { return 0 }
            return doc.bounds.height - scroll.documentVisibleRect.maxY
        }

        /// Geometry may only HEAL toward pinned, never unpin: when no gesture
        /// is in progress and the reader sits at the bottom, follow again
        /// (covers a shrunk or resized document, a missed re-pin).
        func healPin(_ scroll: NSScrollView, reason: String) {
            guard !pinnedToLatest, userInput == 0, !liveScrolling, ownMove == 0,
                  distanceFromBottom(scroll) <= 24 else { return }
            setPinned(true, reason)
        }
        var userScrollObservers: [NSObjectProtocol] = []

        func setPinned(_ value: Bool, _ reason: String) {
            guard value != pinnedToLatest else { return }
            pinnedToLatest = value
            AutoScrollTrace.pin(value, reason: reason)
        }

        /// Stop any in-flight glide and invalidate the queued follow hop. The
        /// invalidation is immediate (generation bump, so the pending hop and
        /// a glide completion do nothing); the animator is stopped on the next
        /// runloop turn, once the user's own scroll has finished applying,
        /// by pinning the animation to wherever the viewport now is.
        func cancelFollow(_ scroll: NSScrollView) {
            followGeneration &+= 1
            followInFlight = false
            glideRange = nil
            DispatchQueue.main.async { [weak scroll] in
                guard let scroll else { return }
                NSAnimationContext.runAnimationGroup { ctx in
                    ctx.duration = 0
                    ctx.allowsImplicitAnimation = false
                    scroll.contentView.animator().setBoundsOrigin(scroll.contentView.bounds.origin)
                }
            }
        }

        /// Bounds changed while user input is being applied. Moving UP unpins;
        /// landing within the bottom slack pins again. Programmatic moves
        /// (glide, anchor restore, growth) never reach here.
        func userScrolled(_ scroll: NSScrollView, delta: CGFloat) {
            let distance = distanceFromBottom(scroll)
            if delta < -0.5 && distance > 24 {
                // Only a move that ENDS outside the bottom slack is a scroll
                // away. Jitter inside the slack and elastic overscroll snapping
                // back to the end are not.
                if pinnedToLatest { cancelFollow(scroll) }
                setPinned(false, "user-scroll-up")
            } else if delta > 0 && distance <= 24 {
                setPinned(true, "user-reached-bottom")
            }
        }

        /// A follow must END at the bottom even if the animator never
        /// committed (dropped frames, occluded window, interrupted group).
        ///
        /// `animator().setBoundsOrigin` publishes the target on the model at
        /// once. When that commit never lands, AppKit restores the pre-glide
        /// origin, and a second animator call to the target is the same path
        /// (measured: bit-identical distances after a 10s and a 20s wait in
        /// the scroll-anchor suite). Pin the in-flight animation to wherever
        /// it is, then place the viewport with `scroll(to:)`, the synchronous
        /// call `scrollToLatest` already uses.
        func settle(_ scroll: NSScrollView, reason: String) {
            guard pinnedToLatest, let doc = scroll.documentView else { return }
            if let tv = doc as? NSTextView, let lm = tv.layoutManager, let tc = tv.textContainer {
                lm.ensureLayout(for: tc)
            }
            let clip = scroll.contentView
            NSAnimationContext.runAnimationGroup { ctx in
                ctx.duration = 0
                ctx.allowsImplicitAnimation = false
                clip.animator().setBoundsOrigin(clip.bounds.origin)
            }
            let target = max(0, doc.bounds.height - clip.bounds.height)
            guard target - clip.bounds.origin.y > 1 else { return }
            ownMove += 1
            clip.scroll(to: NSPoint(x: 0, y: target))
            scroll.reflectScrolledClipView(clip)
            ownMove -= 1
            AutoScrollTrace.note("settled short follow (\(reason)) -> y=\(Int(target))")
            reportScrolledUp(scroll)
        }
        /// When the in-flight follow was scheduled. The flag is bounded by
        /// `followInFlightDeadline` from this instant, so a glide whose
        /// completion never fires cannot make it stick.
        var followScheduledAt: CFAbsoluteTime = 0
        /// Expansion state lives HERE, not in SwiftUI @State: it is per text
        /// view, it must survive a content refresh, and routing it through a
        /// SwiftUI binding would re-render the pane on every disclosure.
        var expanded: Set<UUID> = []
        var expandedTools: Set<UUID> = []
        /// Collapsed tool-call runs the user opened (keyed by run head id).
        var expandedRuns: Set<UUID> = []
        var actions: ChatRowActions?
        /// The message the Needs you pill sits on (set each update).
        var flaggedMessage: UUID?
        var messages: [CommandemChat.ChatMessage] = []
        var onShowAllHistory: (() -> Void)?
        var onBrowseSavedHistory: (() -> Void)?
        var onOpenSavedActivity: (([CommandemChat.ChatMessage], UUID) -> Void)?
        var paintedSavedActivityCallback: (([CommandemChat.ChatMessage], UUID) -> Void)?
        var paintedMessages: [CommandemChat.ChatMessage] = []
        var paintedMarker: Date?
        var sourceHistoryRequested = false
        /// Tapped a roadmap reference in prose (mission / task / campaign).
        /// INFINITE SCROLL, owned HERE rather than in SwiftUI state.
        ///
        /// The first version raised a @State counter on the pane, which
        /// re-rendered the WHOLE chat pane on every page -- the pane holds
        /// dozens of Pickers and Menus, and this file's own click handling
        /// exists to avoid exactly that ("a disclosure never re-renders the
        /// pane"). Doing it while the user is mid-scroll meant a full pane
        /// re-render per page, which is how scrolling chat froze the app.
        /// Growth is a property of THIS text view, like expansion state, so
        /// it lives here and rebuilds the storage in place.
        var extraPages = 0
        var windowBase = 0
        var loadingMore = false
        var scrollObserver: NSObjectProtocol?
        /// Jump-to-latest state, owned HERE (like expansion + infinite scroll)
        /// so reporting it never re-renders the pane on a scroll tick -- only a
        /// bottom-boundary CROSSING calls back.
        var scrolledUp = false
        var onScrolledUpChanged: ((Bool) -> Void)?
        var lastScrollToLatestToken = 0
        /// The exact oldest painted message, rather than a floor recomputed
        /// from a growing live total. While reading above latest, appends may
        /// grow the document below the reader but must not evict its top.
        /// IDs also keep a shortened/replaced model from reusing a stale index.
        var paintedStart: UUID?
        var pinnedStart: UUID?
        /// Set by the representable so a click can rebuild the document with
        /// the new expansion state without waiting for a SwiftUI update.
        var rebuild: (() -> Void)?
        var ranges: [UUID: NSRange] = [:]
        var lastFindTarget: UUID?

        /// How close to the top counts as "wants more". Generous on purpose:
        /// a page has to be in flight BEFORE the reader hits the wall, or
        /// infinite scroll reads as a stutter rather than as continuity.
        static let loadMoreThreshold: CGFloat = 400

        /// Messages painted right now: the budgeted window plus whatever the
        /// reader has pulled in, clamped to what exists.
        func windowCount(_ total: Int) -> Int {
            min(total, windowBase + extraPages * ChatTranscriptView.historyPageSize)
        }

        /// Grow the window and rebuild the storage IN PLACE, pinning the
        /// reader's position.
        ///
        /// Nothing here touches SwiftUI: the pane is not re-rendered, no state
        /// is published, and the only work is rebuilding one attributed string.
        /// `loadingMore` also suppresses the re-entrancy that the offset
        /// restore would otherwise cause -- scrolling programmatically posts a
        /// bounds change, which would call straight back in here.
        func maybeLoadMore(_ scroll: NSScrollView) {
            guard !loadingMore, let doc = scroll.documentView, let tv = scroll.documentView as? NSTextView
            else { return }
            guard scroll.documentVisibleRect.minY < Self.loadMoreThreshold else { return }
            if windowCount(messages.count) >= messages.count {
                guard userInput > 0 || liveScrolling, !sourceHistoryRequested,
                      onBrowseSavedHistory != nil else { return }
                sourceHistoryRequested = true
                // Reading changes semantic pane state; deliver after the owned
                // AppKit notification/layout turn, never inside a view update.
                DispatchQueue.main.async { [weak self] in self?.onBrowseSavedHistory?() }
                return
            }
            guard doc.bounds.height > scroll.contentView.bounds.height else { return }

            loadingMore = true
            defer { loadingMore = false }

            ownMove += 1
            defer { ownMove -= 1 }
            let before = doc.bounds.height
            let y = scroll.contentView.bounds.origin.y
            extraPages += 1
            rebuild?()
            // The page landed ABOVE the reader, so the offset grows by exactly
            // what the document gained -- otherwise widening throws them
            // backwards through the conversation.
            if let lm = tv.layoutManager, let container = tv.textContainer {
                lm.ensureLayout(for: container)
            }
            let gained = doc.bounds.height - before
            if gained > 0 {
                scroll.contentView.scroll(to: NSPoint(x: 0, y: y + gained))
                scroll.reflectScrolledClipView(scroll.contentView)
            }
        }

        /// Report whether the reader has scrolled UP off the bottom. Same
        /// geometry read as followBottom's wasAtBottom (24pt slack), called from
        /// the scroll notification; fires the callback ONLY when the boundary is
        /// crossed, so the pane re-renders at most twice per scroll gesture.
        func reportScrolledUp(_ scroll: NSScrollView) {
            checkRenderedDocument(scroll, phase: "scroll")
            guard let doc = scroll.documentView else { return }
            let atBottom = scroll.documentVisibleRect.maxY >= doc.bounds.height - 24
            let up = !atBottom
            if up {
                if pinnedStart == nil { pinnedStart = paintedStart }
            } else {
                pinnedStart = nil
            }
            if up != scrolledUp {
                scrolledUp = up
                onScrolledUpChanged?(up)
            }
        }

        /// Jump to the newest message (the jump-to-latest pill's action).
        func scrollToLatest(_ scroll: NSScrollView) {
            guard let doc = scroll.documentView else { return }
            let y = max(0, doc.bounds.height - scroll.contentView.bounds.height)
            ownMove += 1
            scroll.contentView.scroll(to: NSPoint(x: 0, y: y))
            scroll.reflectScrolledClipView(scroll.contentView)
            ownMove -= 1
            reportScrolledUp(scroll)
        }

        /// Briefly show that a copy landed. Paint-only: it toggles a flag the
        /// representable reads, never touching the text storage.
        var copiedAt: Date?
        func flashCopiedPublic() { flashCopied() }
        private func flashCopied() {
            copiedAt = Date()
            onCopyFlash?()
        }
        var onCopyFlash: (() -> Void)?

        private func message(_ id: UUID) -> CommandemChat.ChatMessage? {
            messages.first { $0.id == id }
        }

        var canRetry = false

        /// ONE dispatch for both affordances. The hover bar and the (opt-in)
        /// inline link runs route through this same switch, so the two can
        /// never drift apart in behavior -- the reason the bar synthesizes
        /// the document's own action vocabulary instead of growing its own.
        func dispatch(_ action: String, id: UUID) -> Bool {
            // Phase 385: the wide-table chip. "table-N" opens the full table
            // in its own window (its own scroll view -- the browse path the
            // clipped pane render lacks); "tablecopy-N" copies regenerated
            // GFM markdown. Handled before the switches: needs the message
            // but not the actions struct (the window presenter is global,
            // the copy goes straight to the pasteboard + copied flash).
            for prefix in ["table-", "tablecopy-"] where action.hasPrefix(prefix) {
                guard let ordinal = Int(action.dropFirst(prefix.count)),
                      let m = message(id),
                      let tbl = TranscriptDoc.tableAt(m.text, ordinal: ordinal)
                else { return false }
                if prefix == "tablecopy-" {
                    let md = TranscriptDoc.tableMarkdown(tbl)
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(md, forType: .string)
                    flashCopiedPublic()
                } else {
                    FullTableWindow.show(table: tbl)
                }
                return true
            }
            switch action {
            case TranscriptDoc.privacyLabelAction:
                NotificationCenter.default.post(name: ChatPrivacyLabel.openSettingsNotification, object: nil)
                return true
            case "fold":
                if expanded.contains(id) { expanded.remove(id) } else { expanded.insert(id) }
                rebuild?()
                return true
            case "tool":
                if expandedTools.contains(id) { expandedTools.remove(id) }
                else { expandedTools.insert(id) }
                rebuild?()
                return true
            case "thinkall":
                // "N earlier steps" of an opened thinking timeline (the fold set, under the run's own key).
                let key = TranscriptDoc.allStepsKey(id)
                if expanded.contains(key) { expanded.remove(key) } else { expanded.insert(key) }
                rebuild?()
                return true
            case "toolrunwindow":
                // Harness variants: the bounded reader window for the FULL saved run.
                if let rows = TranscriptDoc.savedRunDetailsMessages(id, messages: paintedMessages, newMarker: paintedMarker) {
                    paintedSavedActivityCallback?(rows, id)
                }
                return true
            case "toolrun":
                if HarnessLookSwitch.think != .today {
                    // Inline expansion (harness): in-memory per-turn state, no preference write.
                    if expandedRuns.contains(id) { expandedRuns.remove(id) } else { expandedRuns.insert(id) }
                    rebuild?()
                    return true
                }
                if let rows = TranscriptDoc.savedRunDetailsMessages(id, messages: paintedMessages, newMarker: paintedMarker) {
                    paintedSavedActivityCallback?(rows, id)
                    return true // no inline saved expansion or external URL fallback
                }
                // Stale/non-head saved links cannot fall through to live expansion.
                guard let painted = paintedMessages.first(where: { $0.id == id }),
                      !TranscriptDoc.isSavedActivityGroupMember(painted) else { return true }
                if expandedRuns.contains(id) { expandedRuns.remove(id) }
                else { expandedRuns.insert(id) }
                rebuild?()
                return true
            default:
                break
            }
            guard let a = actions, let m = message(id) else { return false }
            switch action {
            case "copy":
                a.copy(OperatorNoteCard.readableCopy(m))
                flashCopied()
            case "share":
                guard let s = a.share else { return false }
                s(m.text)
            case "speak":
                guard let speak = a.readAloud else { return false }
                speak(m.text)
            case Self.notForMeAction:
                guard let feedback = a.attentionFeedback else { return false }
                feedback(.falseFlag, m)
            case Self.missedAskAction:
                guard let feedback = a.attentionFeedback else { return false }
                feedback(.missedAsk, m)
            case "reply": a.reply(m.text)
            case "notereply":
                // Operator-note card: prefill the composer (never auto-send).
                guard let card = OperatorNoteCard.card(for: m), card.replyCommand != nil
                else { return false }
                a.copyToComposer(card.replyDraft)
            case "notecopy":
                guard let card = OperatorNoteCard.card(for: m), let command = card.replyCommand else { return false }
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(command, forType: .string)
                flashCopiedPublic()
            case "notetab":
                // Resolved at click time: only a tab that is open right now.
                guard let tab = MainActor.assumeIsolated({ OperatorNoteSender.resolve(for: m)?.tab }),
                      let open = a.openSenderTab else { return false }
                open(tab)
            case "edit": a.editRewind(m)
            case "resend": a.resend(m.text)
            case "retry": a.retry()
            case "open": a.openFile(m.filePath)
            default: return false
            }
            return true
        }

        /// The hover bar's contents for one message: the same vocabulary as
        /// actionLine, as icons. nil (no actions wired) hides the bar.
        static let notForMeAction = ChatMessageMenu.notForMeActionID
        static let missedAskAction = ChatMessageMenu.missedAskActionID

        func barSpec(for id: UUID) -> HoverBarSpec? {
            guard actions != nil, let m = message(id) else { return nil }
            var items: [HoverBarSpec.Item] = [
                .init(symbol: "doc.on.doc", title: "Copy", action: "copy"),
                .init(symbol: "arrowshape.turn.up.left", title: "Reply", action: "reply"),
            ]
            if MessageInfo.supports(m) {
                items.append(.init(symbol: "info.circle", title: "Message details", action: MessageInfo.action))
            }
            // Share sits next to Copy because it answers the same question
            // ("get this content OUT of the app") one step further -- copy goes
            // to the clipboard, share goes to Messages/Mail/Notes/AirDrop.
            // Omitted entirely when unwired, so fixtures show no dead control.
            if actions?.share != nil {
                items.append(.init(symbol: "square.and.arrow.up", title: "Share", action: "share"))
            }
            if m.role == "assistant", actions?.readAloud != nil {
                items.append(.init(symbol: "speaker.wave.2", title: "Read Aloud", action: "speak"))
            }
            if m.role == "user" {
                items.append(.init(symbol: "pencil", title: "Edit and rewind", action: "edit"))
                items.append(.init(symbol: "arrow.up.circle", title: "Resend", action: "resend"))
            } else {
                if canRetry {
                    items.append(.init(symbol: "arrow.clockwise", title: "Retry", action: "retry"))
                }
                // Regenerate removed from the hover bar (owner, 2026-09-06).
                // THIS is the site that caused the harm: it sat two controls
                // from Copy, so a mis-click forked a 28k-line session into a
                // near-empty branch that rendered blank and read as data loss.
            }
            // Attention feedback: the owner's verdict on the flag, never policy.
            // Same item the message-view bar uses.
            if let item = ChatMessageMenu.attentionBarItem(role: m.role, flagged: flaggedMessage == id,
                                                           wired: actions?.attentionFeedback != nil) {
                items.append(item)
            }
            if ChatMessageRow.shouldFold(m.text) {
                items.append(.init(symbol: expanded.contains(id) ? "chevron.up" : "chevron.down",
                                   title: expanded.contains(id) ? "Fold" : "Show full message",
                                   action: "fold"))
            }
            // Hover-revealed timestamp: only when the always-on stamp is OFF, so
            // it complements (never duplicates) the header stamp (polish #2).
            let stamp = ChatAppearancePrefs.showTimestamp || m.timestamp == CommandemChat.ChatMessage.noTimestamp
                ? nil : ChatMessageRow.chatTimestamp(m.timestamp)
            return HoverBarSpec(id: id, items: items, stamp: stamp)
        }


        /// Link help names the modifier clicks and the Open With menu. Appended
        /// at display time so the document build carries no extra attributes.
        func textView(_ textView: NSTextView, willDisplayToolTip tooltip: String,
                      forCharacterAt characterIndex: Int) -> String? {
            if let info = (textView as? TranscriptTextView)?.messageInfoTooltip(at: characterIndex) { return info }
            guard let tv = textView as? TranscriptTextView,
                  let help = LinkOpen.tooltip(forLinkAt: characterIndex, in: tv, resolve: tv.linkTargetResolver)
            else { return tooltip }
            return tooltip.isEmpty ? help : tooltip + "\n" + help
        }

        func textView(_ textView: NSTextView, clickedOnLink link: Any,
                      at charIndex: Int) -> Bool {
            if (textView as? TranscriptTextView)?.openMessageInfoLink(link, at: charIndex) == true { return true }
            guard let url = LinkOpen.clickedURL(link) else {
                traceLinkEvent("clickedOnLink entry: link is not a URL (\(type(of: link)))")
                return true
            }
            traceLinkEvent("clickedOnLink entry: url=\(url.absoluteString) charIndex=\(charIndex) "
                + "actionsIsNil=\(actions == nil)")
            if url.scheme == "commandem-chat", url.host == "showall" {
                onShowAllHistory?()
                return true
            }
            // PER-BLOCK COPY: the fence's own control. Handled HERE rather
            // than routed to the pane, because copying is this view's business
            // and a pane round trip would re-render it (the same reasoning the
            // expansion toggles are handled locally).
            if url.scheme == "commandem-chat", url.host == "fileref",
               let i = Int(url.pathComponents.filter({ $0 != "/" }).first ?? ""),
               let ref = TranscriptDoc.copyPayload(i) {
                // A file reference in a note: resolved inside the project at click time.
                actions?.openFileRef?(ref) // the one opener that checks the project boundary
                return true
            }
            if url.scheme == "commandem-chat", url.host == "copyblock",
               let i = Int(url.pathComponents.filter({ $0 != "/" }).first ?? ""),
               let payload = TranscriptDoc.copyPayload(i) {
                NSPasteboard.general.clearContents()
                let ok = NSPasteboard.general.setString(payload, forType: .string)
                // Flip THIS block's control to a checkmark (or an error mark
                // on failure), matching the live-tail CodeBlockView. Keyed by
                // content hash so it survives the rebuild that paints the flip;
                // a deferred rebuild clears it once the window elapses.
                TranscriptDoc.noteCopyResult(hash: payload.hashValue, ok: ok)
                rebuild?()
                DispatchQueue.main.asyncAfter(deadline: .now() + 1.6) { [weak self] in
                    TranscriptDoc.clearCopyResult()
                    self?.rebuild?()
                }
                // Keep the transient toast on success too (belt and braces: a
                // copy with no feedback makes people click twice and paste
                // twice); the inline mark carries the error case.
                if ok { flashCopied() }
                return true
            }
            // MULTI-SELECT: toggle a checkbox, LIVE-MERGE this block's current
            // selection into the composer draft (owner, 2026-10-21: "i select
            // multiple options but they don't populate or stack in chat --
            // i usually need to copy and paste what i'm selecting"), then
            // rebuild so the box redraws. Handled locally (like the copy
            // control and the expansion toggles) because the checkbox itself
            // is this view's display state, not the pane's -- but the merge
            // closure (onOptionsSelectionChanged) is pane-owned, same as
            // copyToComposer.
            if url.scheme == "commandem-chat", url.host == "optiontoggle" {
                let comps = url.pathComponents.filter { $0 != "/" }
                if let i = Int(comps.first ?? "") {
                    TranscriptDoc.toggleOption(i)
                    if comps.count > 1 {
                        let selected = TranscriptDoc.checkedOptionTexts(blockSpec: comps[1])
                        traceLinkEvent("optiontoggle: i=\(i) selected=\(selected) "
                            + "actionsIsNil=\(actions == nil)")
                        actions?.onOptionsSelectionChanged?(selected)
                        // Return can send the merged draft without using the
                        // block's explicit Send button, so stage on each toggle.
                        if let pick = TranscriptDoc.decisionPick(blockSpec: comps[1]) {
                            actions?.onDecision?(pick)
                        } else if let block = TranscriptDoc.decisionPick(forOption: i, blockSpec: comps[1]) {
                            actions?.onDecision?(DecisionPick(options: block.options, chosen: [], multi: true))
                        }
                    }
                    rebuild?()
                    return true
                }
            }
            // MULTI-SELECT SEND: re-affirm the same merge (the draft should
            // already hold these lines from each toggle above -- this is not
            // a second write path) and focus the composer, then clear the
            // checked set so the next block starts fresh.
            // "," not "-": see optionChips()'s construction for why a hyphen
            // separator silently corrupts a negative id (a routine outcome of
            // Swift's per-process hash seed, so this bites hardest right
            // after a relaunch reseeds it).
            if url.scheme == "commandem-chat", url.host == "optionsend",
               let spec = url.pathComponents.filter({ $0 != "/" }).first {
                let picked = TranscriptDoc.checkedOptionTexts(blockSpec: spec)
                traceLinkEvent("optionsend: spec=\(spec) picked=\(picked) "
                    + "actionsIsNil=\(actions == nil)")
                if !picked.isEmpty {
                    if let pick = TranscriptDoc.decisionPick(blockSpec: spec) { actions?.onDecision?(pick) }
                    actions?.onOptionsSelectionChanged?(picked)
                    traceLinkEvent("optionsend: onOptionsSelectionChanged called with \(picked)")
                    TranscriptDoc.clearOptionChecks()
                    rebuild?()
                } else {
                    traceLinkEvent("optionsend: picked is EMPTY, onOptionsSelectionChanged NOT called")
                }
                return true
            }
            // OPTION CHIP: a ```options choice was tapped. Routed to the pane
            // (copyToComposer) rather than sent outright -- the directive is
            // "select OR EDIT in one tap", and silently sending a turn on a
            // single click is not a decision the user confirmed.
            // RUN IN TERMINAL on an owner-run card: prefill a terminal prompt, never execute.
            if url.scheme == "commandem-chat", url.host == "runterminal",
               let token = url.pathComponents.filter({ $0 != "/" }).first,
               let text = TranscriptDoc.runPayload(token: token) {
                if let run = actions?.runInTerminal { run(text) }
                else { actions?.flash?("This view cannot open a terminal.") }
                return true
            }
            if url.scheme == "commandem-chat", url.host == "option",
               let i = Int(url.pathComponents.filter({ $0 != "/" }).first ?? ""),
               let text = TranscriptDoc.copyPayload(i) {
                actions?.copyToComposer(text)
                let comps = url.pathComponents.filter({ $0 != "/" })
                if comps.count > 1, let pick = TranscriptDoc.decisionPick(forOption: i, blockSpec: comps[1]) {
                    actions?.onDecision?(pick)
                }
                return true
            }
            if TranscriptLinkRouter.routeSquadron(url, open: actions?.openSquadron, flash: actions?.flash) {
                return true
            }
            // COMMIT / BRANCH / LANE references: a click copies the name (the hover
            // card carries the facts). Mission and task ids keep their roadmap links.
            if url.scheme == "commandem-ref", let ref = ChatRefDetector.target(of: url) {
                MainActor.assumeIsolated { ChatRefHoverController.shared.hide() }
                NSPasteboard.general.clearContents()
                if NSPasteboard.general.setString(ref.value, forType: .string) {
                    actions?.flash?("Copied \(ref.kind == .commit ? String(ref.value.prefix(12)) : ref.value)")
                }
                return true
            }
            // ROADMAP REFERENCES: "mission 4", "#4.2", "C2" in prose. Routed to
            // the pane rather than handled here, because opening a tab and
            // selecting a row is the window's business, not the text view's.
            if let ref = TranscriptDoc.parseRoadmapRef(url) {
                actions?.openRoadmapRef?(ref)
                return true
            }
            // Local Markdown links belong to the pane's file-opening policy.
            // Returning false for a scheme-less /path sends it to macOS and
            // produces "The application can't be opened" instead of a preview.
            if let hit = TranscriptDoc.parseLink(url), dispatch(hit.action, id: hit.id) {
                return true
            }
            // Unhandled parsed actions need the same bounded refusal as any other unknown link.
            // The shared policy always consumes them, so AppKit never attempts an external open.
            let route = (textView as? TranscriptTextView)?.linkOpenRoute
            if let taken = TranscriptLinkRouter.relativeLink(url, openPath: actions?.openFile,
                                                             flash: actions?.flash ?? route?.flash,
                                                             projectRoots: route?.ownProjectRoots) { return taken }
            return TranscriptLinkRouter.activate(url, openPath: actions?.openFile,
                flash: actions?.flash ?? (textView as? TranscriptTextView)?.linkOpenRoute?.flash)
        }
    }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        // Explicit TextKit-1 stack, mirroring TranscriptDocView: deterministic
        // measurement, and touching .layoutManager would flip a default view
        // out of TextKit 2 anyway, so being explicit keeps the intent readable.
        let storage = NSTextStorage()
        let layout = BubbleLayoutManager()   // rounded bubbles as a DRAWING attribute
        let container = TranscriptBubbleTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)

        let tv = HoverTextView(frame: .zero, textContainer: container)
        tv.onOpenChatAppearanceSettings = openChatAppearanceSettings
        tv.chatHistoryContextMenuRoutes = chatHistoryContextMenuRoutes
        tv.isEditable = false
        tv.isSelectable = true          // native selection + copy, free
        tv.drawsBackground = false
        tv.textContainerInset = NSSize(width: 22, height: 10)  // breathing room for the bubble padding
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        // THE SCROLL FIX (owner report 2026-08-19: "how can we get scrollable
        // chat back?"): NSTextView clamps its growth to maxSize, and maxSize
        // DEFAULTS TO THE INITIAL FRAME -- which is .zero here. The view could
        // never grow to its content height, so the scroll view had nothing to
        // scroll. The classic NSTextView-in-NSScrollView setup, now explicit.
        tv.minSize = NSSize(width: 0, height: 0)
        tv.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude,
                            height: CGFloat.greatestFiniteMagnitude)
        tv.autoresizingMask = NSView.AutoresizingMask.width
        tv.delegate = context.coordinator
        // Action runs read as controls, not as web links: accent colour, no
        // underline, and the pointing hand on hover.
        // QUIET controls (the 2026-08-19 visual pass, against the rendered
        // snapshot): accent-blue link runs under every message read as a link
        // farm -- the single loudest thing the owner called "messed up".
        // Secondary gray + the pointing hand keeps them discoverable without
        // shouting; the role headers carry the color now.
        tv.linkTextAttributes = [
            .foregroundColor: NSColor.secondaryLabelColor,
            .cursor: NSCursor.pointingHand,
        ]
        // Selection in the app's accent rather than the system default -- the
        // themed-surface standard SwiftTerm and the source editor already hold.
        tv.selectedTextAttributes = [
            .backgroundColor: NSColor.controlAccentColor.withAlphaComponent(0.30),
        ]

        let scroll = TranscriptScrollView()
        scroll.documentView = tv
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = false
        scroll.drawsBackground = false
        scroll.autohidesScrollers = true

        // INFINITE SCROLL. The clip view posts bounds changes as the reader
        // scrolls; within loadMoreThreshold of the top we ask the pane for
        // another page. Reading geometry off the notification costs nothing
        // and needs no sentinel view -- the same reasoning that made
        // followBottom free here.
        scroll.contentView.postsBoundsChangedNotifications = true
        let c = context.coordinator
        c.scrollObserver = NotificationCenter.default.addObserver(
            forName: NSView.boundsDidChangeNotification,
            object: scroll.contentView, queue: .main) { [weak scroll, weak c] _ in
            guard let scroll, let c else { return }
            let y = scroll.contentView.bounds.origin.y
            let delta = y - c.lastOriginY
            c.lastOriginY = y
            if c.ownMove > 0 {
                // our own move: never user input
            } else if c.userInput > 0 {
                c.userScrolled(scroll, delta: delta)
            } else if c.liveScrolling {
                // A live gesture is only a signal that fingers are down. Moves
                // along our own glide path are the animator, not the reader.
                if let r = c.glideRange, r.contains(y), !c.wheelGestureActive, !Self.liveGestureIsMouseDrag() {
                    // own glide step
                } else {
                    c.userScrolled(scroll, delta: delta)
                }
            } else {
                c.healPin(scroll, reason: "heal-bounds-at-bottom")
            }
            c.maybeLoadMore(scroll)
            c.reportScrolledUp(scroll)
        }
        // USER-INPUT signals (never geometry): wheel (delivered to the hit-tested
        // text view) + keyboard paging are bracketed by userInput; trackpad gestures and scroller drags by the
        // live-scroll notifications.
        tv.wheelEventObserver = { [weak c] e in c?.noteWheelEvent(e) }
        scroll.wheelEventObserver = { [weak c] e in c?.noteWheelEvent(e) }
        tv.userScrollScope = { [weak c] body in
            c?.userInput += 1
            body()
            c?.userInput -= 1
        }
        c.userScrollObservers = [
            NotificationCenter.default.addObserver(
                forName: NSScrollView.willStartLiveScrollNotification, object: scroll, queue: .main) { [weak c] _ in
                c?.liveScrolling = true
            },
            NotificationCenter.default.addObserver(
                forName: NSScrollView.didLiveScrollNotification, object: scroll, queue: .main) { [weak c, weak scroll] _ in
                guard let c, let scroll else { return }
                c.maybeLoadMore(scroll)
            },
            NotificationCenter.default.addObserver(
                forName: NSScrollView.didEndLiveScrollNotification, object: scroll, queue: .main) { [weak c, weak scroll] _ in
                guard let c, let scroll else { return }
                c.liveScrolling = false
                c.lastWheelMotionAt = nil
                c.healPin(scroll, reason: "heal-gesture-ended-at-bottom")
            },
        ]
        return scroll
    }

    static func dismantleNSView(_ scroll: NSScrollView, coordinator: Coordinator) {
        (scroll.documentView as? TranscriptTextView)?.onOpenChatAppearanceSettings = nil
        (scroll.documentView as? TranscriptTextView)?.chatHistoryContextMenuRoutes = nil
        if let o = coordinator.scrollObserver {
            NotificationCenter.default.removeObserver(o)
            coordinator.scrollObserver = nil
        }
        coordinator.onBrowseSavedHistory = nil
        coordinator.onOpenSavedActivity = nil
        coordinator.paintedSavedActivityCallback = nil
        coordinator.paintedMessages = []; coordinator.paintedMarker = nil
        coordinator.userScrollObservers.forEach { NotificationCenter.default.removeObserver($0) }
        coordinator.userScrollObservers = []
        (scroll.documentView as? TranscriptTextView)?.userScrollScope = nil
        (scroll.documentView as? TranscriptTextView)?.wheelEventObserver = nil
        (scroll as? TranscriptScrollView)?.wheelEventObserver = nil
    }

    /// The document, built with whatever expansion state the coordinator holds.
    /// One place, so a click-driven rebuild and a content-driven rebuild cannot
    /// produce different documents.
    private func document(_ c: Coordinator) -> NSAttributedString {
        let out = NSMutableAttributedString()
        var offset = 0
        // The painted slice is decided HERE, from the coordinator's window, so
        // pulling in older messages never involves SwiftUI.
        c.windowBase = windowBase
        let naturalStart = max(0, messages.count - c.windowCount(messages.count))
        let start: Int
        if let pinned = c.pinnedStart, let index = messages.firstIndex(where: { $0.id == pinned }) {
            start = min(naturalStart, index) // paging can still widen the floor
        } else {
            start = naturalStart
            c.pinnedStart = nil // the old floor may have been removed
        }
        let painted = Array(messages.dropFirst(start))
        // Bind the callback to this actual document build, not a later view
        // update whose context may differ while a native swap is deferred.
        c.paintedSavedActivityCallback = c.onOpenSavedActivity
        c.paintedMessages = painted
        c.paintedMarker = newMarker
        c.paintedStart = painted.first?.id
        if c.pinnedStart != nil { c.pinnedStart = c.paintedStart }
        let hiddenHistory = start
        if hiddenHistory > 0 {
            out.append(NSAttributedString(
                string: "\u{2191} Show \(hiddenHistory) earlier message\(hiddenHistory == 1 ? "" : "s")\n\n",
                attributes: [
                    .font: NSFont.systemFont(ofSize: max(style.bodySize - 2, 9)),
                    .link: URL(string: "commandem-chat://showall")!,
                ]))
            offset = out.length
        }
        let policy = actions == nil ? nil : TranscriptDoc.ActionPolicy(
            canRetry: canRetry, canRewind: canRewind,
            expanded: c.expanded, expandedTools: c.expandedTools,
            expandedRuns: c.expandedRuns)
        let built = TranscriptDoc.buildWithRanges(painted, style: style,
                                                  newMarker: newMarker, policy: policy)
        out.append(built.text)
        // Shift by the banner, so a find target lands on the message and not
        // on whatever the banner pushed into its place.
        c.ranges = built.ranges.mapValues {
            NSRange(location: $0.location + offset, length: $0.length)
        }
        return out
    }

    /// Capture before document(_:) replaces ranges and storage; afterward
    /// those ranges describe the new layout and cannot identify the old read.
    private func captureAnchor(_ tv: NSTextView, scroll: NSScrollView,
                               c: Coordinator) -> TranscriptReaderOracle.Anchor? {
        ReadingAnchor.capture(rows: ReadingAnchor.docRows(tv: tv, ranges: c.ranges, document: tv),
                              scroll: scroll)
    }

    private func restoreAnchor(_ anchor: TranscriptReaderOracle.Anchor, tv: NSTextView,
                               scroll: NSScrollView, c: Coordinator) -> Bool {
        ReadingAnchor.restore(anchor, rows: ReadingAnchor.docRows(tv: tv, ranges: c.ranges, document: tv),
                              scroll: scroll)
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        let _ = RenderWatch.tick("AppKitTranscript", context: renderContext)
        let c = context.coordinator
        c.renderUpdateReason = "update-enter"
        defer { c.checkRenderedDocument(scroll, phase: "update-end") }
        guard let tv = scroll.documentView as? NSTextView else { return }
        // Navigation changes do not require a document rebuild.
        (tv as? TranscriptTextView)?.onOpenChatAppearanceSettings = openChatAppearanceSettings
        (tv as? TranscriptTextView)?.chatHistoryContextMenuRoutes = chatHistoryContextMenuRoutes
        // The pane carries its route on the row actions; only the SwiftUI transcript also sets the
        // environment. Reading the environment alone left the hover card with no project folder.
        let route = linkOpenRoute ?? actions?.linkRoute
        (tv as? TranscriptTextView)?.linkOpenRoute = route
        (tv as? TranscriptTextView)?.infoMessages = { [weak c] in
            guard let c else { return [] }
            return c.paintedMessages.isEmpty ? c.messages : c.paintedMessages
        }
        (tv as? TranscriptTextView)?.infoRecorded = actions?.recordedMessageInfo
        (tv as? TranscriptTextView)?.linkTargetResolver = { [weak c] url in
            guard let c, let route else { return nil }
            return LinkOpen.toolRowTarget(url, messages: c.messages, route: route)
        }
        let navigationChanged = c.presentationIdentity != presentationIdentity
        if navigationChanged {
            c.presentationIdentity = presentationIdentity
            c.hasPainted = false
            c.sourceHistoryRequested = false
            // A retained floor belongs to one explicit presentation. New
            // navigation still paints its ordinary tail and opens at latest.
            c.pinnedStart = nil
            c.paintedStart = nil
            c.followInFlight = false
            c.setPinned(true, "navigation")
        }
        // Jump-to-latest wiring, handled BEFORE the key guard so a pill tap
        // (token bump) or a callback change is honored even when the document
        // content is unchanged (the guard would otherwise early-return).
        c.onScrolledUpChanged = onScrolledUpChanged
        if scrollToLatestToken != c.lastScrollToLatestToken {
            c.lastScrollToLatestToken = scrollToLatestToken
            c.followGeneration &+= 1
            c.setPinned(true, "jump-to-latest")
            c.scrollToLatest(scroll)
        }
        let previousMessages = c.messages
        c.actions = actions
        c.onOpenSavedActivity = onOpenSavedActivity
        c.messages = messages
        c.canRetry = canRetry
        if let htv = tv as? HoverTextView {
            htv.barSpecProvider = { [weak c] id in c?.barSpec(for: id) }
            htv.onBarAction = { [weak c, weak htv] action, id in
                if action == MessageInfo.action { htv?.showMessageInfo(id) }
                else { _ = c?.dispatch(action, id: id) }
            }
            // ⌘C with no selection copies the newest message. Tool rows are
            // skipped -- "the latest message" means something you would quote,
            // not a Bash invocation.
            htv.latestMessageText = { [weak c] in
                c?.messages.last(where: { $0.role == "user" || $0.role == "assistant" })?.text
            }
            htv.onNeedsYouNotForMe = { [weak c] in
                guard let c, let id = c.flaggedMessage else { return }
                _ = c.dispatch(Coordinator.notForMeAction, id: id)
            }
            htv.onEmptyCopy = { [weak c] in c?.flashCopiedPublic() }
            // Double-click a tool image: open the original in the image pane.
            htv.onOpenImage = { [weak c] url in c?.actions?.openImage?(url) }
        }
        (tv.layoutManager as? BubbleLayoutManager)?.bubbleRadius = ChatAppearancePrefs.bubbleRadius
        (tv.layoutManager as? BubbleLayoutManager)?.bubbleVerticalPad = 5 * look.densityScale
        (tv.textContainer as? TranscriptBubbleTextContainer)?.lane = style.rowLook.lane
        c.onShowAllHistory = onShowAllHistory
        c.onBrowseSavedHistory = onBrowseSavedHistory
        c.windowBase = windowBase
        // A click toggles expansion and rebuilds IN PLACE -- no SwiftUI round
        // trip, so a disclosure never re-renders the pane (the pane holds ~69
        // Pickers; re-rendering it to expand one message would be the exact
        // cost this renderer exists to avoid).
        c.rebuild = { [weak tv] in
            guard let tv else { return }
            let y = scroll.contentView.bounds.origin.y
            let anchor = c.scrolledUp ? self.captureAnchor(tv, scroll: scroll, c: c) : nil
            c.ownMove += 1
            defer { c.ownMove -= 1 }
            tv.textStorage?.setAttributedString(self.document(c))
            if let lm = tv.layoutManager, let tc = tv.textContainer { lm.ensureLayout(for: tc) }
            if anchor.map({ self.restoreAnchor($0, tv: tv, scroll: scroll, c: c) }) != true {
                scroll.contentView.scroll(to: NSPoint(x: 0, y: y))
                scroll.reflectScrolledClipView(scroll.contentView)
            }
            c.reportScrolledUp(scroll)
        }
        var key = TranscriptDoc.docKey(messages, style: style, newMarker: newMarker)
        key ^= (windowBase &* 31) ^ (canRetry ? 1 : 0)
        key ^= (actions == nil ? 0 : 4)
        key ^= (ChatAppearancePrefs.showSender ? 8 : 0)
        key ^= (ChatAppearancePrefs.showTimestamp ? 16 : 0)
        key ^= (canRewind ? 32 : 0)
        let hasNewFindTarget = findScrollTarget != nil && findScrollTarget != c.lastFindTarget
        if hasNewFindTarget {
            c.followGeneration &+= 1
            c.setPinned(false, "find")
        }
        c.renderUpdateReason = navigationChanged ? "navigation" : (c.key == key ? "same-key" : "document-key")
        guard navigationChanged || c.key != key else {
            // Find is explicit navigation; unchanged text must not swallow it.
            applyFindTarget(scroll, tv: tv, c: c)
            applyNeedsYouMarker(tv: tv, c: c)
            return
        }
        c.key = key
        let activityChanged = previousMessages != messages

        // Was the user pinned to the bottom BEFORE this content landed? Read
        // from geometry, which is the authoritative answer and needs no state.
        let geometricallyAtBottom: Bool = {
            guard let doc = scroll.documentView else { return true }
            let visible = scroll.documentVisibleRect
            return visible.maxY >= doc.bounds.height - 24
        }()
        // A follow still in flight means the reader WAS at the bottom and the
        // viewport is only mid-catch-up; see Coordinator.followInFlight.
        if c.followInFlight,
           CFAbsoluteTimeGetCurrent() - c.followScheduledAt > Self.followInFlightDeadline {
            c.followInFlight = false
            AutoScrollTrace.note("followInFlight expired without glide completion")
        }
        c.healPin(scroll, reason: "heal-update-at-bottom")
        // The explicit pinned intent decides, NOT geometry (see Coordinator.pinnedToLatest).
        let wasAtBottom = c.pinnedToLatest
        AutoScrollTrace.decision(trigger: firstPaintTrigger(c: c, navigationChanged: navigationChanged,
                                                            previous: previousMessages),
                                 scroll: scroll, geometricallyAtBottom: geometricallyAtBottom,
                                 followInFlight: c.followInFlight, pinned: c.pinnedToLatest,
                                 mode: autoScrollMode)

        // A style/marker/permission rebuild is not new transcript activity.
        // Compare the cached message array so resizing or changing appearance
        // cannot pull a reader to the live edge under Always.
        let firstPaint = !c.hasPainted
        c.hasPainted = c.hasPainted || !messages.isEmpty
        c.followGeneration &+= 1
        let generation = c.followGeneration
        let readerOrigin = scroll.contentView.bounds.origin
        let readerAnchor = !firstPaint && !wasAtBottom ? captureAnchor(tv, scroll: scroll, c: c) : nil

        c.ownMove += 1
        tv.textStorage?.setAttributedString(document(c))
        if let lm = tv.layoutManager, let tc = tv.textContainer { lm.ensureLayout(for: tc) }
        if !firstPaint {
            if readerAnchor.map({ restoreAnchor($0, tv: tv, scroll: scroll, c: c) }) != true {
                // A removed anchor has no continuity claim; retain the bounded
                // raw-origin fallback rather than inventing another message.
                scroll.contentView.scroll(to: readerOrigin)
                scroll.reflectScrolledClipView(scroll.contentView)
            }
            // The capped window slides and the document can shrink below the
            // restored origin; never leave the viewport past the end.
            Self.clampViewportIntoDocument(scroll)
        }
        c.ownMove -= 1
        applyFindTarget(scroll, tv: tv, c: c)
        applyNeedsYouMarker(tv: tv, c: c)
        c.reportScrolledUp(scroll)

        // A pending (ticked, unsent) multi-select option blocks the
        // ACTIVITY-driven follow only -- firstPaint (opening/navigating to
        // the conversation) must still jump to latest unconditionally. See
        // TranscriptDoc.hasPendingOptionSelection for the mechanism.
        if !hasNewFindTarget, followBottom,
           firstPaint || (activityChanged && autoScrollMode.followsActivity(wasAtBottom: wasAtBottom)
                          && !TranscriptDoc.hasPendingOptionSelection) {
            // Opening starts at latest. Later activity follows the selected
            // policy; appearance, marker and action changes preserve origin.
            //
            // TWO FIXES from the owner's "scrolls awkwardly" report:
            // - ensureLayout BEFORE reading the height: the async hop runs a
            //   runloop later, but TextKit may still be mid-layout, so the
            //   old target could undershoot and leave the view a line short
            //   of the bottom until the next message shoved it again -- the
            //   stutter you feel as "awkward".
            // - a short GLIDE instead of a teleport: an instant jump per
            //   settled message reads as twitching. 0.18s is motion, not
            //   animation for its own sake, and Reduce Motion collapses it
            //   back to the jump.
            // Jump (no animation) when a glide is already running, the window
            // is not visible, or Reduce Motion is on: those are the cases an
            // animator group can fail to commit.
            let animate = !c.followInFlight && Self.windowIsVisible(scroll)
                && !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
            c.followInFlight = true
            c.followScheduledAt = CFAbsoluteTimeGetCurrent()
            DispatchQueue.main.async {
                guard generation == c.followGeneration,
                      firstPaint || (ChatAutoScrollPrefs.mode().followsActivity(wasAtBottom: c.pinnedToLatest)
                                    && !TranscriptDoc.hasPendingOptionSelection),
                      let doc = scroll.documentView else {
                    // Superseded by a newer update (which owns the flag now) or
                    // refused by policy; only a refusal releases it.
                    if generation == c.followGeneration { c.followInFlight = false }
                    AutoScrollTrace.follow(issued: false, scroll: scroll, note: "hop-dropped")
                    return
                }
                if let tv2 = doc as? NSTextView, let lm = tv2.layoutManager,
                   let tc = tv2.textContainer {
                    lm.ensureLayout(for: tc)
                }
                let target = NSPoint(x: 0, y: max(0, doc.bounds.height - scroll.contentView.bounds.height))
                if !animate {
                    c.glideRange = nil
                    scroll.contentView.scroll(to: target)
                    scroll.reflectScrolledClipView(scroll.contentView)
                    if generation == c.followGeneration { c.followInFlight = false }
                } else if Self.simulateDeadGlideForTests {
                    // glide that never commits: no movement, no completion
                } else {
                    let glideFrom = scroll.contentView.bounds.origin.y
                    c.glideRange = (min(glideFrom, target.y) - 1)...(max(glideFrom, target.y) + 1)
                    NSAnimationContext.runAnimationGroup { ctx in
                        ctx.duration = Self.glideDuration
                        ctx.allowsImplicitAnimation = true
                        scroll.contentView.animator().setBoundsOrigin(target)
                    } completionHandler: {
                        // Only the newest follow may release the flag.
                        if Self.suppressGlideCompletionForTests { return }
                        if generation == c.followGeneration {
                            c.followInFlight = false
                            c.glideRange = nil
                            c.settle(scroll, reason: "glide-completion")
                        }
                    }
                    scroll.reflectScrolledClipView(scroll.contentView)
                }
                AutoScrollTrace.follow(issued: true, scroll: scroll,
                                       note: "target=\(Int(target.y)) animate=\(animate)")
                c.reportScrolledUp(scroll) // new content landed at the bottom -> hide the pill
                // VERIFY: whatever the animator did, the follow ends at the bottom.
                DispatchQueue.main.asyncAfter(deadline: .now() + Self.glideDuration + 0.1) {
                    guard generation == c.followGeneration else { return }
                    c.followInFlight = false
                    c.glideRange = nil
                    c.settle(scroll, reason: "deadline")
                }
            }
        }
    }

    private func firstPaintTrigger(c: Coordinator, navigationChanged: Bool,
                                   previous: [CommandemChat.ChatMessage]) -> String {
        if navigationChanged || !c.hasPainted { return "open" }
        if previous.count != messages.count { return "append" }
        if previous != messages { return "stream-growth" }
        return "rebuild"
    }

    /// Paint the Needs you marker on the anchored message, or clear it. Only
    /// compares an in-memory range and invalidates display; no layout, no IO.
    private func applyNeedsYouMarker(tv: NSTextView, c: Coordinator) {
        guard let blm = tv.layoutManager as? BubbleLayoutManager else { return }
        c.flaggedMessage = needsYouMessage
        let range = needsYouMessage.flatMap { c.ranges[$0] }
        if range == nil { blm.needsYouActionRect = nil }
        guard blm.needsYouRange != range else { return }
        let old = blm.needsYouRange
        blm.needsYouRange = range
        if let old { blm.invalidateDisplay(forCharacterRange: old) }
        if let range { blm.invalidateDisplay(forCharacterRange: range) }
        // The pill is drawn ABOVE the message's own rect, so invalidating the message
        // alone left a ghost of a cleared pill (seen in the live dark window). The marker
        // changes rarely, so repainting the visible text view is cheap and exact.
        tv.setNeedsDisplay(tv.visibleRect)
    }

    /// Scroll a found message into view, once per target. Cheap and exact:
    /// the range is already known, so there is no search and no per-row view
    /// to hunt for.
    private func applyFindTarget(_ scroll: NSScrollView, tv: NSTextView, c: Coordinator) {
        guard let target = findScrollTarget, target != c.lastFindTarget else {
            c.lastFindTarget = findScrollTarget
            return
        }
        c.lastFindTarget = target
        guard let range = c.ranges[target], let lm = tv.layoutManager,
              let container = tv.textContainer else { return }
        let glyphs = lm.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
        let rect = lm.boundingRect(forGlyphRange: glyphs, in: container)
        DispatchQueue.main.async {
            c.ownMove += 1
            scroll.contentView.scroll(to: NSPoint(x: 0, y: max(0, rect.minY - 40)))
            scroll.reflectScrolledClipView(scroll.contentView)
            c.ownMove -= 1
            // Pulse the message you jumped to, then clear -- landing somewhere
            // in a wall of text with no confirmation is the thing find-in-chat
            // gets wrong everywhere. Paint-only; the storage is never touched.
            guard let blm = lm as? BubbleLayoutManager else { return }
            blm.flashRange = range
            blm.invalidateDisplay(forCharacterRange: range)
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.4) {
                guard blm.flashRange == range else { return }
                blm.flashRange = nil
                blm.invalidateDisplay(forCharacterRange: range)
            }
        }
    }

    /// Whether the AppKit chat transcript is armed.
    ///
    /// ON by default since 2026-11-27 (owner decision). Message views show the
    /// same Needs you pill and the same attention actions ("Not for me",
    /// "Should have flagged me"). The full turn hover bar stays on this
    /// document, so the default still gives everyone the cheaper renderer.
    /// The Settings > Chat > Chat rendering toggle stays so a user can switch
    /// back. An earlier default-on on 2026-08-19 was reverted the same night
    /// because nobody had read a render of this path; this flip is gated on
    /// default-chat snapshots (opened, light, midnight), live snapshots and a
    /// soak.
    ///
    /// Precedence: an explicit env var wins in BOTH directions (the
    /// per-invocation hatch a probe needs), then a STORED preference (true or
    /// false, so anyone who explicitly chose false keeps SwiftUI), then the
    /// default, on. Presence is read with `object(forKey:)`, never
    /// `bool(forKey:)`, which cannot tell unset from false.
    static let defaultsKey = "commandem.appkitChat"
    static let defaultEnabled = true

    static var enabled: Bool {
        resolveEnabled(env: ProcessInfo.processInfo.commandemEnv("APPKIT_CHAT"),
                       defaults: TestPrefsOverride.defaults)
    }

    /// Pure resolution, split out so tests can drive it with a scratch suite.
    static func resolveEnabled(env: String?, defaults: UserDefaults) -> Bool {
        switch env {
        case "1": return true
        case "0": return false
        default:
            return storedPreference(defaults) ?? defaultEnabled
        }
    }

    /// The explicit stored choice, or nil when the pref was never set.
    static func storedPreference(_ defaults: UserDefaults) -> Bool? {
        (defaults.object(forKey: defaultsKey) as? NSNumber)?.boolValue
    }

    #if DEBUG
    /// Knob validation for the arms: proves the AppKit path actually MOUNTED
    /// rather than silently falling through to the SwiftUI transcript. Two
    /// sweeps in this campaign died from reading outcomes off a knob that
    /// never engaged, so the arm asserts this before quoting any rate.
    nonisolated(unsafe) static var mountCountForTesting = 0
    #endif
}



/// Sees every scroll event that reaches the scroll view, including ones whose
/// cursor is over the overlay scroller or a floating control and so never pass
/// through the text view.
final class TranscriptScrollView: NSScrollView {
    var wheelEventObserver: ((NSEvent) -> Void)?
    override func scrollWheel(with event: NSEvent) {
        wheelEventObserver?(event)
        super.scrollWheel(with: event)
    }
}

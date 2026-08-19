import AppKit
import SwiftUI

// AppKitTranscriptView -- the DOCUMENT chat transcript. Behind
// COMMANDEM_APPKIT_CHAT=1 or the `commandem.appkitChat` preference (Settings >
// Chat > Chat rendering); default OFF.
//
// STAGE 2 SHIPPED (2026-08-18): the objection to this renderer was always
// correct -- a document cannot hold an action bar, so 229x cost you every
// per-message control. It does not have to. Actions ride LINK RUNS, the
// DiffDoc precedent (per-hunk Stage/Discard): a link is an ATTRIBUTE on a
// range of text, so per-message targeting costs NO layout, and NSTextView
// hands back the click with its character index. Copy / Reply / Edit /
// Resend / Retry / Regenerate / tool expand / open-file / show-earlier /
// find-in-chat all work here now. A click rebuilds the text storage IN
// PLACE, so expanding a message never re-renders the pane (which holds ~69
// Pickers -- re-rendering it to open one disclosure would be the exact cost
// this renderer exists to avoid). What is still absent, honestly: bubble
// colours and the chat background, because a document has no bubbles.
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
    let messages: [CommandemChat.ChatMessage]
    let fontSizeName: String
    let fontDesignName: String
    let newMarker: Date?
    /// Follow mode: scroll to the bottom when new content lands AND the user
    /// was already at the bottom. Computed from the scroll view's own geometry
    /// (documentVisibleRect vs documentView bounds) rather than from a sentinel
    /// view's realization, so it costs nothing and cannot oscillate -- the
    /// atBottom sentinel and its 0.25s debounce simply do not exist here.
    var followBottom: Bool = true
    /// STAGE 2: the per-message actions, carried as link runs. `nil` keeps the
    /// stage-1 read-only document (what the flag shipped with).
    var actions: ChatRowActions?
    var canRetry: Bool = false
    var canRegenerate: Bool = false
    /// "Show N earlier messages" -- the escape hatch the clamp requires. nil
    /// when there is nothing hidden.
    var hiddenHistory: Int = 0
    var onShowAllHistory: (() -> Void)?
    /// INFINITE SCROLL: called when the reader reaches the top of the document
    /// and older messages exist. The pane widens its window; the coordinator
    /// pins the scroll offset so the content the reader was looking at does
    /// not jump when the text above it grows.
    var onLoadMoreHistory: (() -> Void)?
    /// Find-in-chat: scroll this message into view. A document has no per-row
    /// view to target, so the assembly hands back character ranges instead.
    var findScrollTarget: UUID?
    /// The bubble-color pref, so the document matches the old renderer's look.
    var bubbleColorName: String = "Blue"

    private var style: TranscriptDoc.Style {
        .init(bodySize: ChatAppearancePrefs.size(fontSizeName),
              designName: fontDesignName,
              bubbleName: bubbleColorName,
              showSender: ChatAppearancePrefs.showSender,
              showStamp: ChatAppearancePrefs.showTimestamp)
    }

    final class Coordinator: NSObject, NSTextViewDelegate {
        var key: Int = 0
        /// Expansion state lives HERE, not in SwiftUI @State: it is per text
        /// view, it must survive a content refresh, and routing it through a
        /// SwiftUI binding would re-render the pane on every disclosure.
        var expanded: Set<UUID> = []
        var expandedTools: Set<UUID> = []
        var actions: ChatRowActions?
        var messages: [CommandemChat.ChatMessage] = []
        var onShowAllHistory: (() -> Void)?
        var onLoadMoreHistory: (() -> Void)?
        /// Infinite scroll bookkeeping. `loading` de-bounces the request (a
        /// scroll fires continuously, and one page per gesture is the point);
        /// `pinHeight` is the document height captured at request time, so the
        /// growth that lands one runloop later can be subtracted back out of
        /// the offset.
        var loadingMore = false
        var pinHeight: CGFloat?
        /// Mirrors the pane's hiddenHistory, so a request is never made when
        /// there is nothing above to load.
        var hasMoreHistory = false
        /// Guards the latch: if a request lands no new messages (the pane is
        /// already showing everything), the flag must clear or scrolling up
        /// dies permanently.
        var lastCount = 0
        var scrollObserver: NSObjectProtocol?
        /// Set by the representable so a click can rebuild the document with
        /// the new expansion state without waiting for a SwiftUI update.
        var rebuild: (() -> Void)?
        var ranges: [UUID: NSRange] = [:]
        var lastFindTarget: UUID?

        /// How close to the top counts as "wants more". Generous on purpose:
        /// a page has to be in flight BEFORE the reader hits the wall, or
        /// infinite scroll reads as a stutter rather than as continuity.
        static let loadMoreThreshold: CGFloat = 400

        /// Ask for another page when the reader nears the top. Guarded by
        /// `loadingMore` because a scroll gesture posts continuously and one
        /// page per gesture is the whole contract; the flag clears when the
        /// widened document lands (updateNSView).
        func maybeLoadMore(_ scroll: NSScrollView) {
            guard let onLoadMoreHistory, !loadingMore, hasMoreHistory,
                  let doc = scroll.documentView else { return }
            // Nothing above to load, or the document is shorter than the
            // viewport (nothing to scroll at all).
            guard doc.bounds.height > scroll.contentView.bounds.height else { return }
            guard scroll.documentVisibleRect.minY < Self.loadMoreThreshold else { return }
            loadingMore = true
            // Pin the CURRENT height; the new content lands above the reader,
            // so the offset must grow by exactly the height the document gained
            // or the view jumps backwards through the conversation.
            pinHeight = doc.bounds.height
            onLoadMoreHistory()
        }

        private func message(_ id: UUID) -> CommandemChat.ChatMessage? {
            messages.first { $0.id == id }
        }

        func textView(_ textView: NSTextView, clickedOnLink link: Any,
                      at charIndex: Int) -> Bool {
            guard let url = link as? URL else { return false }
            if url.scheme == "commandem-chat", url.host == "showall" {
                onShowAllHistory?()
                return true
            }
            guard let hit = TranscriptDoc.parseLink(url) else { return false }
            // Expansion is OURS to handle; everything else is the pane's.
            switch hit.action {
            case "fold":
                if expanded.contains(hit.id) { expanded.remove(hit.id) } else { expanded.insert(hit.id) }
                rebuild?()
                return true
            case "tool":
                if expandedTools.contains(hit.id) { expandedTools.remove(hit.id) }
                else { expandedTools.insert(hit.id) }
                rebuild?()
                return true
            default:
                break
            }
            guard let a = actions, let m = message(hit.id) else { return false }
            switch hit.action {
            case "copy": a.copy(m.text)
            case "reply": a.reply(m.text)
            case "edit": a.editRewind(m)
            case "resend": a.resend(m.text)
            case "retry": a.retry()
            case "regenerate": a.regenerate()
            case "open": a.openFile(m.filePath)
            default: return false
            }
            return true
        }
    }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        // Explicit TextKit-1 stack, mirroring TranscriptDocView: deterministic
        // measurement, and touching .layoutManager would flip a default view
        // out of TextKit 2 anyway, so being explicit keeps the intent readable.
        let storage = NSTextStorage()
        let layout = BubbleLayoutManager()   // rounded bubbles as a DRAWING attribute
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)

        let tv = HoverTextView(frame: .zero, textContainer: container)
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

        let scroll = NSScrollView()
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
            c.maybeLoadMore(scroll)
        }
        return scroll
    }

    static func dismantleNSView(_ scroll: NSScrollView, coordinator: Coordinator) {
        if let o = coordinator.scrollObserver {
            NotificationCenter.default.removeObserver(o)
            coordinator.scrollObserver = nil
        }
    }

    /// The document, built with whatever expansion state the coordinator holds.
    /// One place, so a click-driven rebuild and a content-driven rebuild cannot
    /// produce different documents.
    private func document(_ c: Coordinator) -> NSAttributedString {
        let out = NSMutableAttributedString()
        var offset = 0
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
            canRetry: canRetry, canRegenerate: canRegenerate,
            expanded: c.expanded, expandedTools: c.expandedTools)
        let built = TranscriptDoc.buildWithRanges(messages, style: style,
                                                  newMarker: newMarker, policy: policy)
        out.append(built.text)
        // Shift by the banner, so a find target lands on the message and not
        // on whatever the banner pushed into its place.
        c.ranges = built.ranges.mapValues {
            NSRange(location: $0.location + offset, length: $0.length)
        }
        return out
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        let _ = RenderWatch.tick("AppKitTranscript")
        guard let tv = scroll.documentView as? NSTextView else { return }
        let c = context.coordinator
        c.actions = actions
        c.messages = messages
        c.onShowAllHistory = onShowAllHistory
        c.onLoadMoreHistory = onLoadMoreHistory
        c.hasMoreHistory = hiddenHistory > 0
        // A request that widened nothing must not latch the flag: the pane is
        // already showing everything it has.
        if c.loadingMore, messages.count == c.lastCount {
            c.loadingMore = false
            c.pinHeight = nil
        }
        c.lastCount = messages.count
        // A click toggles expansion and rebuilds IN PLACE -- no SwiftUI round
        // trip, so a disclosure never re-renders the pane (the pane holds ~69
        // Pickers; re-rendering it to expand one message would be the exact
        // cost this renderer exists to avoid).
        c.rebuild = { [weak tv] in
            guard let tv else { return }
            let y = scroll.contentView.bounds.origin.y
            tv.textStorage?.setAttributedString(self.document(c))
            scroll.contentView.scroll(to: NSPoint(x: 0, y: y))
            scroll.reflectScrolledClipView(scroll.contentView)
        }
        var key = TranscriptDoc.docKey(messages, style: style, newMarker: newMarker)
        key ^= (hiddenHistory &* 31) ^ (canRetry ? 1 : 0) ^ (canRegenerate ? 2 : 0)
        key ^= (actions == nil ? 0 : 4)
        key ^= (ChatAppearancePrefs.showSender ? 8 : 0)
        key ^= (ChatAppearancePrefs.showTimestamp ? 16 : 0)
        guard c.key != key else { return }
        c.key = key

        // Was the user pinned to the bottom BEFORE this content landed? Read
        // from geometry, which is the authoritative answer and needs no state.
        let wasAtBottom: Bool = {
            guard let doc = scroll.documentView else { return true }
            let visible = scroll.documentVisibleRect
            return visible.maxY >= doc.bounds.height - 24
        }()

        tv.textStorage?.setAttributedString(document(c))

        // INFINITE SCROLL: restore the reader's place. The page that just
        // landed sits ABOVE them, so the offset has to grow by exactly the
        // height the document gained -- otherwise widening the window throws
        // them backwards through the conversation, which is the failure mode
        // that makes infinite scroll feel broken everywhere it is done badly.
        if let pin = c.pinHeight {
            c.pinHeight = nil
            c.loadingMore = false
            // Force layout so the new height is real before measuring it.
            if let lm = tv.layoutManager, let container = tv.textContainer {
                lm.ensureLayout(for: container)
            }
            if let doc = scroll.documentView {
                let gained = doc.bounds.height - pin
                if gained > 0 {
                    let y = scroll.contentView.bounds.origin.y + gained
                    scroll.contentView.scroll(to: NSPoint(x: 0, y: y))
                    scroll.reflectScrolledClipView(scroll.contentView)
                }
            }
        }

        applyFindTarget(scroll, tv: tv, c: c)

        if followBottom, wasAtBottom {
            // Follow behaviour preserved: auto-scroll on new content when the
            // user is at the bottom, and NOT when they have scrolled up. Same
            // contract as the SwiftUI path, without the sentinel.
            DispatchQueue.main.async {
                guard let doc = scroll.documentView else { return }
                scroll.contentView.scroll(to: NSPoint(x: 0, y: max(0, doc.bounds.height - scroll.contentView.bounds.height)))
                scroll.reflectScrolledClipView(scroll.contentView)
            }
        }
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
            scroll.contentView.scroll(to: NSPoint(x: 0, y: max(0, rect.minY - 40)))
            scroll.reflectScrolledClipView(scroll.contentView)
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
    /// Still OFF by default -- stage 2's affordances (per-message action bar,
    /// tool expanders, approval cards, find-in-chat, the show-earlier banner)
    /// are NOT in this path yet, so it is a deliberate trade, not a silent
    /// upgrade. But it is no longer env-only, and that mattered: the app is a
    /// GUI process that inherits launchd's environment, never your shell's, so
    /// an `export` was invisible to the running app and the only way to arm it
    /// was launching the binary by hand from a terminal. The same lesson the
    /// `model` pref learned.
    ///
    /// Precedence: an explicit env var still wins in BOTH directions (the
    /// per-invocation hatch a probe or an arm needs), then the persisted
    /// preference, then off.
    static let defaultsKey = "commandem.appkitChat"

    /// DEFAULTED ON for four hours on 2026-08-19 and REVERTED the same night,
    /// recorded so the reason survives: the owner's first look was "everything
    /// is messed up and looks terrible", and they were right to say so -- the
    /// flip shipped after a perf soak and a green suite but WITHOUT anyone
    /// reading a single render of the document path (the off-screen chat
    /// snapshots exercise the SwiftUI rows, not this branch). That violates
    /// this project's own verify-visually doctrine, and the perf number does
    /// not buy it back: a renderer earns default by looking right AND being
    /// fast. It returns to default only after a real visual pass with fixture
    /// snapshots of THIS branch, eyeballed. The controls (stage 2) and the
    /// 215x measurement stand; opt in via Settings > Chat or
    /// COMMANDEM_APPKIT_CHAT=1.
    static var enabled: Bool {
        switch ProcessInfo.processInfo.commandemEnv("APPKIT_CHAT") {
        case "1": return true
        case "0": return false
        default:
            return (UserDefaults.standard.object(forKey: defaultsKey) as? NSNumber)?.boolValue
                ?? false
        }
    }

    #if DEBUG
    /// Knob validation for the arms: proves the AppKit path actually MOUNTED
    /// rather than silently falling through to the SwiftUI transcript. Two
    /// sweeps in this campaign died from reading outcomes off a knob that
    /// never engaged, so the arm asserts this before quoting any rate.
    nonisolated(unsafe) static var mountCountForTesting = 0
    #endif
}

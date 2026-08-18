import AppKit
import SwiftUI

// AppKitTranscriptView -- STAGE 1 of the AppKit chat-pane spike (phase 171,
// owner decision 2026-08-17). Behind COMMANDEM_APPKIT_CHAT=1, default OFF.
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

    private var style: TranscriptDoc.Style {
        .init(bodySize: ChatAppearancePrefs.size(fontSizeName),
              designName: fontDesignName)
    }

    final class Coordinator {
        var key: Int = 0
    }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        // Explicit TextKit-1 stack, mirroring TranscriptDocView: deterministic
        // measurement, and touching .layoutManager would flip a default view
        // out of TextKit 2 anyway, so being explicit keeps the intent readable.
        let storage = NSTextStorage()
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)

        let tv = NSTextView(frame: .zero, textContainer: container)
        tv.isEditable = false
        tv.isSelectable = true          // native selection + copy, free
        tv.drawsBackground = false
        tv.textContainerInset = NSSize(width: 8, height: 8)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.autoresizingMask = NSView.AutoresizingMask.width

        let scroll = NSScrollView()
        scroll.documentView = tv
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = false
        scroll.drawsBackground = false
        scroll.autohidesScrollers = true
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        let _ = RenderWatch.tick("AppKitTranscript")
        guard let tv = scroll.documentView as? NSTextView else { return }
        let key = TranscriptDoc.docKey(messages, style: style, newMarker: newMarker)
        guard context.coordinator.key != key else { return }
        context.coordinator.key = key

        // Was the user pinned to the bottom BEFORE this content landed? Read
        // from geometry, which is the authoritative answer and needs no state.
        let wasAtBottom: Bool = {
            guard let doc = scroll.documentView else { return true }
            let visible = scroll.documentVisibleRect
            return visible.maxY >= doc.bounds.height - 24
        }()

        tv.textStorage?.setAttributedString(
            TranscriptDoc.build(messages, style: style, newMarker: newMarker))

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

    static var enabled: Bool {
        switch ProcessInfo.processInfo.commandemEnv("APPKIT_CHAT") {
        case "1": return true
        case "0": return false
        default: return UserDefaults.standard.bool(forKey: defaultsKey)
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

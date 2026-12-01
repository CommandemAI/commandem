import AppKit
import SwiftUI

// THE APPKIT CONTAINER SPIKE (phase 170) -- a measurement, not a rewrite.
//
// WHY THIS IS THE LAST STRUCTURAL HYPOTHESIS. Every wedge sample is dominated by
// StackLayout / explicitAlignment / sizeThatFits with ~ZERO accessibility CALL
// frames. So an attached accessibility client does not add tree-walking to our
// main thread -- it changes HOW SWIFTUI LAYS OUT, forcing exact geometry
// resolution that lazy layout would otherwise skip or estimate. That is the only
// hypothesis still standing after everything else was measured and refuted:
// content scale (29x dose, flat), AX exposure (unreachable -- our panes are
// already unexposed), pane shape, churn, wrapper depth, row counts, the second
// pane, and the remount transaction. Every one of those left SwiftUI's layout
// machinery itself in place, which is precisely what this replaces.
//
// WHY THE DIFF PANE IS THE CLEANEST POSSIBLE TEST. It owns the overwhelming
// majority of harness wedges (17 of 18 in the clean sweep), and its CONTENT is
// already a single NSTextView (`DiffDocView`). So if a pane whose content is
// ALREADY AppKit still wedges, and it stops when its CONTAINER is also AppKit,
// the container chain is convicted with almost no confound left to argue about.
//
// WHAT CHANGES, precisely. Today the pane is:
//
//     ScrollView { LazyVStack { ...banner?, DiffDocView, untracked? } }
//
// and `DiffDocView.sizeThatFits` reports the FULL document height per proposed
// width, so SwiftUI lays out a ScrollView around a child that can be tens of
// thousands of points tall, re-proposing sizes down the chain. Here the whole
// container becomes ONE NSScrollView whose documentView is the same NSTextView.
// AppKit scrolls and lays out the text internally; SwiftUI only hands the scroll
// view a frame. No SwiftUI ScrollView, no LazyVStack, no per-width height
// negotiation, no `sizeThatFits` participation at all.
//
// SPIKE DISCIPLINE: flag-gated (COMMANDEM_APPKIT_PANE=1), default OFF, so both
// arms build from ONE binary and the default path is byte-identical. It is not
// pretty, not complete, and not shippable -- the header/action chrome is
// deliberately omitted. It only has to be MEASURABLE. If it wins it is evidence
// for an engineering path, not the path itself.

enum AppKitPane {
    /// COMMANDEM_APPKIT_PANE=1. Read once; consulted from a render path.
    static let enabled: Bool =
        ProcessInfo.processInfo.commandemEnv("APPKIT_PANE") == "1"
}

/// The diff document hosted in an AppKit scroll view, bypassing SwiftUI's
/// scroll/stack/height chain entirely.
struct DiffDocScrollView: NSViewRepresentable {
    @Environment(\.renderContext) private var renderContext
    let hunks: [CommandemDiff.Hunk]
    let staged: Bool
    let linkable: Int
    let onStage: (Int) -> Void
    let onDiscard: (Int) -> Void

    final class Coordinator: NSObject, NSTextViewDelegate {
        var key: Int = 0
        var onStage: (Int) -> Void = { _ in }
        var onDiscard: (Int) -> Void = { _ in }

        func textView(_ textView: NSTextView, clickedOnLink link: Any,
                      at charIndex: Int) -> Bool {
            // A String-typed link is converted, and one that is no URL at all is
            // taken (true) so AppKit never opens it.
            guard let url = LinkOpen.clickedURL(link) else { return true }
            // Anything that is not a Stage/Discard action goes through
            // LinkOpen's one decision, never AppKit's default open. A link it
            // does not open says why.
            guard let hit = DiffDoc.parseLink(url) else { return LinkOpen.routeClickOrExplain(url) }
            switch hit.action {
            case "stage": onStage(hit.index)
            case "discard": onDiscard(hit.index)
            default: return LinkOpen.routeClickOrExplain(url)
            }
            return true
        }
    }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = false
        scroll.drawsBackground = false
        scroll.autohidesScrollers = true

        // Text stack identical to DiffDocView's, except the container tracks the
        // SCROLL VIEW's width via autoresizing rather than a SwiftUI proposal.
        let storage = NSTextStorage()
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)

        let tv = NSTextView(frame: .zero, textContainer: container)
        tv.isEditable = false
        tv.isSelectable = true
        tv.drawsBackground = false
        tv.textContainerInset = NSSize(width: 0, height: 0)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        // The autoresizing contract that lets AppKit own the geometry: the text
        // view tracks the clip view's width and grows vertically on its own.
        tv.autoresizingMask = NSView.AutoresizingMask.width
        tv.delegate = context.coordinator
        tv.linkTextAttributes = [
            .underlineStyle: NSUnderlineStyle.single.rawValue,
            .cursor: NSCursor.pointingHand,
        ]
        scroll.documentView = tv
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        let _ = RenderWatch.tick("DiffDocAppKit", context: renderContext)
        guard let tv = scroll.documentView as? NSTextView else { return }
        context.coordinator.onStage = onStage
        context.coordinator.onDiscard = onDiscard
        let key = DiffDoc.docKey(hunks: hunks, staged: staged)
        guard context.coordinator.key != key else { return }
        context.coordinator.key = key
        tv.textStorage?.setAttributedString(
            DiffDoc.build(hunks: hunks, staged: staged, linkable: linkable))
    }

    // NO sizeThatFits, deliberately -- that omission IS the experiment. SwiftUI
    // gives the scroll view whatever frame the pane has and stops there; the
    // document's height never enters SwiftUI's layout.
}

/// The RAW unified diff hosted in an AppKit scroll view.
///
/// The spike's second half. The census (top-12 views) could not distinguish
/// WHICH diff branch the gate mounts -- `HunkStagingView` and this plain
/// `ScrollView { VStack { DiffText } }` fallback both tick below the cutoff --
/// so rather than guess, BOTH are swapped under the flag. Guessing here would
/// have repeated this campaign's signature error: reading a flat result from a
/// knob that never moved the variable.
///
/// Reuses `DiffText.colorize`, so the CONTENT is byte-identical to the SwiftUI
/// arm and only the container differs. That is the whole point of the
/// experiment: same pixels, different layout machinery.
struct RawDiffScrollView: NSViewRepresentable {
    @Environment(\.renderContext) private var renderContext
    let raw: String

    final class Coordinator { var key: Int = 0 }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = false
        scroll.drawsBackground = false
        scroll.autohidesScrollers = true

        let storage = NSTextStorage()
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)

        let tv = NSTextView(frame: .zero, textContainer: container)
        tv.isEditable = false
        tv.isSelectable = true
        tv.drawsBackground = false
        tv.textContainerInset = NSSize(width: 0, height: 0)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.autoresizingMask = NSView.AutoresizingMask.width
        scroll.documentView = tv
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        let _ = RenderWatch.tick("RawDiffAppKit", context: renderContext)
        guard let tv = scroll.documentView as? NSTextView else { return }
        var h = Hasher()
        h.combine(raw)
        let key = h.finalize()
        guard context.coordinator.key != key else { return }
        context.coordinator.key = key
        // Same pure pieces the SwiftUI arm uses, so the CONTENT is identical
        // and only the container differs -- the whole point of the experiment.
        let d = DiffText.displayLines(raw)
        let colored = DiffText.colorize(d.lines)
        tv.textStorage?.setAttributedString(NSAttributedString(colored.text))
    }

    // NO sizeThatFits -- the omission IS the experiment.
}

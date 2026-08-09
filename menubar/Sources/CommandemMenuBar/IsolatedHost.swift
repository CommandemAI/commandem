import AppKit
import SwiftUI

/// Renders `content` inside its OWN `NSHostingView`, cutting SwiftUI's layout
/// graph in two at this point.
///
/// ## Why
///
/// Everything in the window currently renders in a single hosting view, so one
/// expensive subtree costs the whole window. Every freeze capture today ends
/// the same way: `NSHostingView.layout()` -> `GraphHost.flushTransactions` ->
/// one enormous pass covering sidebar, detail, composer and chrome together.
/// Fixing individual leaves made each pass cheaper and never changed that
/// shape — a deep hierarchy anywhere still forced a full re-layout everywhere.
///
/// A separate `NSHostingView` gets its own layout pass and its own
/// AttributeGraph subgraph. Work inside it does not propagate outward, so a
/// slow detail pane can no longer wedge the sidebar, and vice versa.
///
/// ## Cost, stated honestly
///
/// This is not free and should not be sprinkled around:
///
/// - **SwiftUI environment does not cross the boundary automatically.** Pass
///   anything the content needs explicitly; `@Environment` values set outside
///   will not arrive. (AppKit-side inheritance still works: the window's
///   NSAppearance reaches the host, so `colorScheme` inside stays correct.
///   `.tint` and other pure-SwiftUI environment values do not.)
/// - **Sizing is fill-only.** The host reports NO intrinsic size (see
///   `sizingOptions` below) and fills whatever frame the parent assigns. Use
///   it only where the parent already decided the geometry; content that must
///   size itself (an ideal-height row in a stack) cannot live behind it.
/// - **Animations do not coordinate across it.** A transition spanning the
///   boundary will not stay in step.
///
/// So it belongs at a small number of deliberate seams — the places where two
/// large, independent subtrees meet — and nowhere else.
///
/// ## The `key` (why updateNSView does NOT push a fresh rootView every tick)
///
/// The first version reassigned `host.rootView = content` on EVERY outer
/// update. That quietly rebuilt the isolation this type exists to provide:
/// the window body re-evaluates on each composer keystroke (chat state), so
/// every keystroke synchronously re-rendered EVERY hosted pane — including a
/// Roadmap pane holding ~30 rows of eagerly-built AppKit menus. The
/// 2026-08-09 hang capture (stall-detail:Roadmap) is that exact shape: 244
/// PlatformItemList.Item.update / 227 accessibilityEffectiveText / 100
/// SystemSymbolTextStorage samples, driven from typing.
///
/// So the boundary is now keyed: `key` names the pane's IDENTITY inputs
/// (which project, which pane composition, the theme accent — everything the
/// content closure captures BY VALUE). updateNSView reassigns rootView ONLY
/// when the key changed. Inner reactivity does not need the reassignment:
/// the hosted views observe @Observable models (CommandemModel, CommandemChat)
/// and their own @State directly, inside the host's own graph. What a stale
/// rootView WOULD freeze is exactly the by-value captures — so every value
/// the content reads from the outer view (a CommandemProject snapshot, the
/// PaneContent enum, the accent inputs) must be IN the key. Closures that
/// only WRITE outer @State stay correct stale (State storage is
/// reference-backed and bound to the window's identity, not the closure's
/// capture time).
struct IsolatedHost<Content: View>: NSViewRepresentable {
    let key: AnyHashable
    let content: Content

    init(key: some Hashable, @ViewBuilder content: () -> Content) {
        self.key = AnyHashable(key)
        self.content = content()
    }

    final class Coordinator {
        var lastKey: AnyHashable?
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSHostingView<Content> {
        context.coordinator.lastKey = key
        let host = NSHostingView(rootView: content)
        host.translatesAutoresizingMaskIntoConstraints = false
        // Report NO sizing to the outer layout. Without this the hosting view
        // publishes the content's intrinsic/min/max sizes, and computing those
        // MEASURES the inner tree — so every outer width proposal (StackLayout
        // measureEstimates, the hot class in the 1.66s stall captures) would
        // re-run the very layout this boundary exists to contain. Empty
        // options means the outer graph sees a fully flexible plain NSView:
        // it takes the frame the parent assigns and inner layout runs once
        // per real bounds change, never per estimate probe.
        host.sizingOptions = []
        // Fill the space the parent gives us rather than negotiating an ideal
        // size through the boundary — the parent already decided the geometry,
        // and re-deriving it here is what makes a hosted subtree size badly.
        host.setContentHuggingPriority(.defaultLow, for: .horizontal)
        host.setContentHuggingPriority(.defaultLow, for: .vertical)
        host.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        host.setContentCompressionResistancePriority(.defaultLow, for: .vertical)
        return host
    }

    func updateNSView(_ host: NSHostingView<Content>, context: Context) {
        // Reassign ONLY when the identity key changed. An unconditional
        // assignment here re-rendered every hosted pane on every outer body
        // eval — i.e. per composer KEYSTROKE — which is the 2026-08-09
        // Roadmap-pane freeze (see the type doc). Skipping is safe because
        // inner reactivity flows through @Observable/@State inside the
        // host's own graph; only by-value captures need the reassignment,
        // and those are what the key covers.
        guard context.coordinator.lastKey != key else {
            #if DEBUG
            IsolatedHostStats.skips += 1
            #endif
            return
        }
        context.coordinator.lastKey = key
        host.rootView = content
        #if DEBUG
        IsolatedHostStats.reassigns += 1
        #endif
    }
}

#if DEBUG
/// Debug-only counters proving the keyed-update contract (a static on the
/// generic struct would be per-specialization, so they live here). Read by
/// IsolatedHostKeyTests; never compiled into release.
enum IsolatedHostStats {
    static var reassigns = 0
    static var skips = 0
    static func reset() { reassigns = 0; skips = 0 }
}
#endif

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
struct IsolatedHost<Content: View>: NSViewRepresentable {
    let content: Content

    init(@ViewBuilder content: () -> Content) {
        self.content = content()
    }

    func makeNSView(context: Context) -> NSHostingView<Content> {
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
        // Assign every update: the root view is a value, and swapping it is
        // how state changes reach the isolated subtree at all.
        host.rootView = content
    }
}

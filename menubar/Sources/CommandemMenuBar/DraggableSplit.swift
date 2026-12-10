import AppKit
import SwiftUI

enum PaneSplitGeometry {
    static let defaultMinFraction: Double = 0.18

    // The assembled project panes expanded to these widths when given less.
    // The secondary project carries its own additional controls.
    static let projectMinimumWidths = (first: CGFloat(450), second: CGFloat(500))
}

private struct SplitPaneHiddenKey: EnvironmentKey {
    static let defaultValue: Bool? = nil
}

extension EnvironmentValues {
    var splitPaneHidden: Bool? {
        get { self[SplitPaneHiddenKey.self] }
        set { self[SplitPaneHiddenKey.self] = newValue }
    }
}

// DraggableSplit shows two panes split by a draggable divider with a PERSISTED
// fraction (defaults 50/50, remembers a drag). The axis chooses orientation:
//   .horizontal -> panes side by side, a VERTICAL divider, resize left/right
//   .vertical   -> panes stacked top/bottom, a HORIZONTAL divider, resize up/down
// SwiftUI's HSplitView/VSplitView won't reliably default to even and don't
// remember a resize, so we bind the divider to a caller-stored Double and lay
// the panes out by hand.
struct DraggableSplit<First: View, Second: View>: View {
    var axis: Axis = .horizontal
    @Binding var fraction: Double          // first pane fraction, 0...1
    var minFraction: Double = PaneSplitGeometry.defaultMinFraction
    // When collapsed, the first pane fills the whole area and the divider +
    // second pane shrink to zero -- but the view TREE stays identical (always
    // three framed children in the same H/VStack). That structural constancy is
    // load-bearing: the detail's primary pane holds the PERSISTENT ChatPaneView,
    // and previously toggling the second pane by SWAPPING the container shape
    // (a bare view <-> a child of a split) re-homed the primary pane in the view
    // tree and tore ChatPaneView down -- a one-frame blank flash on every project
    // switch that showed/hid the roadmap companion. Collapsing in place keeps the
    // primary pane at the same tree position, so no teardown, no flash.
    var collapsed: Bool = false
    var horizontalMinimums: (first: CGFloat, second: CGFloat)? = nil
    // Per-window maximize state (PaneMaximize.swift). Nil keeps the plain split.
    var layout: PaneLayoutModel? = nil
    @ViewBuilder var first: () -> First
    @ViewBuilder var second: () -> Second

    @State private var dragBase: Double?

    var body: some View {
        GeometryReader { geo in
            let total = axis == .horizontal ? geo.size.width : geo.size.height
            let minima = axis == .horizontal ? horizontalMinimums : nil
            let splitDivider: CGFloat = 9
            let hiddenForWidth = minima.map { total < $0.first + $0.second + splitDivider } ?? false
            let single = collapsed || hiddenForWidth
            let dividerThickness = single ? 0 : splitDivider
            let available = max(0, total - dividerThickness)
            let f = min(max(fraction, minFraction), 1 - minFraction)
            let maxSlot: PaneSlot? = single ? nil : layout?.state.maximized
            let foldedSlot = maxSlot?.other
            let firstSize: CGFloat = if let maxSlot {
                PaneSplitGeometry.maximizedFirstSize(available: available, maximized: maxSlot)
            } else if single {
                available
            } else if let minima {
                min(max(available * f, minima.first), available - minima.second)
            } else {
                available * f
            }
            let secondSize = max(0, available - firstSize)

            let divider = ZStack {
                Rectangle().fill(Color.clear).contentShape(Rectangle())
                Divider()
            }
            .onHover { inside in
                if inside {
                    (axis == .horizontal ? NSCursor.resizeLeftRight : NSCursor.resizeUpDown).push()
                } else {
                    NSCursor.pop()
                }
            }
            .onTapGesture(count: 2) { layout?.dividerDoubleClick() }
            .gesture(
                DragGesture(minimumDistance: 1)
                    .onChanged { v in
                        guard maxSlot == nil else { return }
                        if dragBase == nil { dragBase = available > 0 ? firstSize / available : f }
                        let move = axis == .horizontal ? v.translation.width : v.translation.height
                        let delta = Double(move) / Double(max(total, 1))
                        fraction = min(max((dragBase ?? f) + delta, minFraction), 1 - minFraction)
                    }
                    .onEnded { _ in dragBase = nil }
            )

            if axis == .horizontal {
                HStack(spacing: 0) {
                    // Structural beacon (wedge 43): this level is the
                    // documented amplifier shape -- a GeometryReader over an
                    // HStack whose children carry flexible frames, so the
                    // stack must resolve alignment guides across the whole
                    // pane subtree. Names `split:` when it is the level in
                    // flight.
                    Color.clear.frame(width: 0, height: 0)
                        .background(LayoutBeaconProbe(sub: .split))
                    first().modifier(PaneSlotChrome(slot: .first, layout: layout, single: single,
                                                    folded: foldedSlot == .first, vertical: false))
                        .frame(width: firstSize).frame(maxHeight: .infinity)
                    divider.frame(width: dividerThickness)
                    second()
                        .environment(\.splitPaneHidden, !collapsed && hiddenForWidth)
                        .accessibilityHidden(!collapsed && hiddenForWidth)
                        .modifier(PaneSlotChrome(slot: .second, layout: layout, single: single,
                                                 folded: foldedSlot == .second, vertical: false))
                        .frame(width: secondSize).frame(maxHeight: .infinity)
                }
#if DEBUG
                .background {
                    if DualPaneWidthProbe.enabled {
                        DualPaneWidthProbe.Proposal(available: total, left: firstSize, right: secondSize,
                                                    divider: dividerThickness)
                    }
                }
#endif
            } else {
                VStack(spacing: 0) {
                    first().modifier(PaneSlotChrome(slot: .first, layout: layout, single: single,
                                                    folded: foldedSlot == .first, vertical: true))
                        .frame(height: firstSize).frame(maxWidth: .infinity)
                    divider.frame(height: dividerThickness)
                    second().environment(\.splitPaneHidden, false)
                        .modifier(PaneSlotChrome(slot: .second, layout: layout, single: single,
                                                 folded: foldedSlot == .second, vertical: true))
                        .frame(height: secondSize).frame(maxWidth: .infinity)
                }
            }
        }
    }
}

/// Hides a pane's hosting view while a work pane (the Bridge on first run)
/// covers it, keeping any hidden state the split already set. A hidden
/// hosting view leaves the key-view loop, so nothing in the covered pane can
/// take the window's first focus. Trigger: the first-run focus ring over the
/// Set up agents card; with Full Keyboard Access on, an unnamed proxy at the
/// root of the covered project pane held the first responder (QA VM probe:
/// KeyViewProxy, frame 607,261,128,24, AXUnknown, parent the
/// PaneRoot<ProjectDetailView> hosting view).
struct CoveredPaneHiding: ViewModifier {
    let covered: Bool
    @Environment(\.splitPaneHidden) private var splitHidden

    /// Covered: hidden. Uncovered: the split's own state, or an explicit
    /// false when the split sets none. Never nil once this modifier applies:
    /// IsolatedHost only updates isHidden for a non-nil value, so returning
    /// nil after a work pane closed left the pane hidden for good (owner,
    /// 2026-12-10 07:38: a blank project pane after relaunch, reverted in
    /// cbb01ce29).
    static func hidden(covered: Bool, split: Bool?) -> Bool {
        covered ? true : (split ?? false)
    }

    func body(content: Content) -> some View {
        content.environment(\.splitPaneHidden, Self.hidden(covered: covered, split: splitHidden))
    }
}

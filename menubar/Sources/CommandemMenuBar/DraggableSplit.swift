import AppKit
import SwiftUI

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
    var minFraction: Double = 0.18
    @ViewBuilder var first: () -> First
    @ViewBuilder var second: () -> Second

    @State private var dragBase: Double?

    var body: some View {
        GeometryReader { geo in
            let total = axis == .horizontal ? geo.size.width : geo.size.height
            let dividerThickness: CGFloat = 9
            let f = min(max(fraction, minFraction), 1 - minFraction)
            let firstSize = max(0, (total - dividerThickness) * f)
            let secondSize = max(0, total - dividerThickness - firstSize)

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
            .gesture(
                DragGesture(minimumDistance: 1)
                    .onChanged { v in
                        if dragBase == nil { dragBase = f }
                        let move = axis == .horizontal ? v.translation.width : v.translation.height
                        let delta = Double(move) / Double(max(total, 1))
                        fraction = min(max((dragBase ?? f) + delta, minFraction), 1 - minFraction)
                    }
                    .onEnded { _ in dragBase = nil }
            )

            if axis == .horizontal {
                HStack(spacing: 0) {
                    first().frame(width: firstSize).frame(maxHeight: .infinity)
                    divider.frame(width: dividerThickness)
                    second().frame(width: secondSize).frame(maxHeight: .infinity)
                }
            } else {
                VStack(spacing: 0) {
                    first().frame(height: firstSize).frame(maxWidth: .infinity)
                    divider.frame(height: dividerThickness)
                    second().frame(height: secondSize).frame(maxWidth: .infinity)
                }
            }
        }
    }
}

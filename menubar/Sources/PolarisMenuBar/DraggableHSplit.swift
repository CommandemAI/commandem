import AppKit
import SwiftUI

// DraggableHSplit is a two-pane horizontal split with a PERSISTED divider
// fraction. SwiftUI's HSplitView won't reliably default to an even split (it
// hands the trailing pane more), and it doesn't remember a resize. This binds
// the divider to a Double the caller stores in @AppStorage, so the panes
// default to 50/50 AND remember where you drag them. The divider draws a hair
// line and shows the resize cursor on hover.
struct DraggableHSplit<Left: View, Right: View>: View {
    @Binding var fraction: Double          // left pane fraction, 0...1
    var minFraction: Double = 0.18
    @ViewBuilder var left: () -> Left
    @ViewBuilder var right: () -> Right

    @State private var dragBase: Double?

    var body: some View {
        GeometryReader { geo in
            let w = geo.size.width
            let dividerW: CGFloat = 9
            let f = min(max(fraction, minFraction), 1 - minFraction)
            let leftW = max(0, (w - dividerW) * f)
            HStack(spacing: 0) {
                left()
                    .frame(width: leftW)
                    .frame(maxHeight: .infinity)
                ZStack {
                    Rectangle().fill(Color.clear).contentShape(Rectangle())
                    Divider()
                }
                .frame(width: dividerW)
                .onHover { inside in
                    if inside { NSCursor.resizeLeftRight.push() } else { NSCursor.pop() }
                }
                .gesture(
                    DragGesture(minimumDistance: 1)
                        .onChanged { v in
                            if dragBase == nil { dragBase = f }
                            let delta = Double(v.translation.width) / Double(max(w, 1))
                            fraction = min(max((dragBase ?? f) + delta, minFraction), 1 - minFraction)
                        }
                        .onEnded { _ in dragBase = nil }
                )
                right()
                    .frame(width: max(0, w - dividerW - leftW))
                    .frame(maxHeight: .infinity)
            }
        }
    }
}

import AppKit
import SwiftUI

// DraggableVSplit stacks two panes top/bottom, split by a horizontal divider
// with a PERSISTED fraction: it defaults to 50/50 and remembers a drag. The
// divider draws a hairline and shows the up/down resize cursor on hover.
// Rationale: SwiftUI's VSplitView won't reliably default to even and doesn't
// remember a resize, so we bind the divider to a caller-stored Double.
struct DraggableVSplit<Top: View, Bottom: View>: View {
    @Binding var fraction: Double          // top pane fraction, 0...1
    var minFraction: Double = 0.18
    @ViewBuilder var top: () -> Top
    @ViewBuilder var bottom: () -> Bottom

    @State private var dragBase: Double?

    var body: some View {
        GeometryReader { geo in
            let h = geo.size.height
            let dividerH: CGFloat = 9
            let f = min(max(fraction, minFraction), 1 - minFraction)
            let topH = max(0, (h - dividerH) * f)
            VStack(spacing: 0) {
                top()
                    .frame(height: topH)
                    .frame(maxWidth: .infinity)
                ZStack {
                    Rectangle().fill(Color.clear).contentShape(Rectangle())
                    Divider()
                }
                .frame(height: dividerH)
                .onHover { inside in
                    if inside { NSCursor.resizeUpDown.push() } else { NSCursor.pop() }
                }
                .gesture(
                    DragGesture(minimumDistance: 1)
                        .onChanged { v in
                            if dragBase == nil { dragBase = f }
                            let delta = Double(v.translation.height) / Double(max(h, 1))
                            fraction = min(max((dragBase ?? f) + delta, minFraction), 1 - minFraction)
                        }
                        .onEnded { _ in dragBase = nil }
                )
                bottom()
                    .frame(height: max(0, h - dividerH - topH))
                    .frame(maxWidth: .infinity)
            }
        }
    }
}

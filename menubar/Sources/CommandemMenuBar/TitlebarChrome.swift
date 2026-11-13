import AppKit
import SwiftUI

// TitlebarChrome: makes the title-bar strip read as part of the pane below it.
//
// Trigger (owner report 2026-11-13, "the titlebar transition that runs across the sidebar to the
// main panes is kinda harsh ... i mean the backgrounds"). Evidence: /tmp/owner-shots/titlebar.png,
// sampled pixels: strip above the sidebar rgb(38,44,48), sidebar below it rgb(28,31,33), strip above
// the panes rgb(43,46,49), pane below it rgb(42,44,50). Mechanism: the window's own title bar paints
// a system toolbar material plus a separator line, a third tone that matches neither column, so the
// sidebar column starts with a hard horizontal edge. Change: a transparent title bar with no
// separator, so each column's own background (sidebar or pane) shows through the strip and the only
// edge left is the sidebar/pane boundary that already runs the full height. Confidence: the
// property change is asserted by test; the resulting look needs the real-window check.
enum TitlebarChrome {
    /// Idempotent; cheap to call from every layout pass of the accessory.
    static func unify(_ window: NSWindow) {
        if !window.titlebarAppearsTransparent { window.titlebarAppearsTransparent = true }
        if window.titlebarSeparatorStyle != .none { window.titlebarSeparatorStyle = .none }
    }
}

/// Snapshot host: the strip over a sidebar column and a pane, drawn the way the unified window
/// draws them (each column's own surface runs up through the strip), in either appearance.
struct TitlebarSeamPreview: View {
    let sidebarWidth: CGFloat
    var body: some View {
        HStack(spacing: 0) {
            VStack(spacing: 0) {
                HStack(spacing: 6) {
                    Circle().fill(.red).frame(width: 12, height: 12)
                    Circle().fill(.yellow).frame(width: 12, height: 12)
                    Circle().fill(.green).frame(width: 12, height: 12)
                    Spacer()
                }.padding(.horizontal, 10).frame(height: 28)
                Text("Sidebar").font(.caption).foregroundStyle(.secondary).frame(maxHeight: .infinity)
            }
            .frame(width: sidebarWidth)
            .background(Surface.sidebar.color.map { AnyShapeStyle($0) } ?? AnyShapeStyle(.bar))
            VStack(spacing: 0) {
                Spacer().frame(height: 28)
                Text("Pane").font(.caption).foregroundStyle(.secondary).frame(maxHeight: .infinity)
            }
            .frame(maxWidth: .infinity)
            .background(Color(nsColor: .windowBackgroundColor))
        }
    }
}

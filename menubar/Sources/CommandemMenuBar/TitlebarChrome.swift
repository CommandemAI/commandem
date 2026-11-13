import AppKit
import SwiftUI

// TitlebarChrome: makes the title-bar strip read as part of the column below it.
//
// Trigger (owner report 2026-11-13, "the titlebar transition that runs across the sidebar to the
// main panes is kinda harsh ... i mean the backgrounds"). Evidence: /tmp/owner-shots/titlebar.png,
// sampled pixels: strip above the sidebar rgb(38,44,48); the sidebar's header row below it
// rgb(28,31,33), darker; strip above the panes rgb(43,46,49) against pane rgb(42,44,50), matching.
// Mechanism (UNCONVICTED for the header row: a real titled window rendered offscreen draws that row's
// fill under the title bar already, so the seam could not be reproduced here; the owner's pixels
// suggest the row carries one more translucent layer than the strip in the live window). The system
// title bar paint and separator are the part with a direct control. Change: the header row's
// fill extends under the title bar (ChromeHeaderSurface), so strip and row are the same layers; the
// pane column covers the strip with its own surface (ChromeColumnSurface) so scrolled content never
// shows behind the traffic lights and toolbar; and the title bar itself is transparent with no
// separator (unify), re-applied on every accessory update because a toolbar reset undoes it.
// Content stays below the title bar: only fills extend, never content.
enum TitlebarChrome {
    /// Idempotent and cheap (two property reads when nothing changed).
    static func unify(_ window: NSWindow) {
        if !window.titlebarAppearsTransparent { window.titlebarAppearsTransparent = true }
        if window.titlebarSeparatorStyle != .none { window.titlebarSeparatorStyle = .none }
    }
}

/// An opaque cover over the title-bar band, in the column's own surface.
private struct ChromeStripCover: View {
    let color: Color
    var body: some View {
        // The reader sits inside the safe area and reports the title-bar inset; the fill is lifted
        // by exactly that inset so it covers the band and nothing below it.
        GeometryReader { p in
            color.frame(width: p.size.width, height: max(0, p.safeAreaInsets.top))
                .offset(y: -max(0, p.safeAreaInsets.top))
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

/// A column's own surface, from the window's top edge. `cover` hides content scrolled under the
/// transparent title bar; tests turn it off to prove it matters.
struct ChromeColumnSurface: ViewModifier {
    let role: Surface
    var cover: Bool = true
    func body(content: Content) -> some View {
        content
            .themedSurface(role, fallback: Color.clear)
            .overlay(alignment: .top) {
                if cover { ChromeStripCover(color: role.color ?? Color(nsColor: .windowBackgroundColor)) }
            }
    }
}

/// The sidebar header row's surface (plus the window drag area), extended up under the title bar so
/// the strip above the row has the same layers as the row.
struct ChromeHeaderSurface: ViewModifier {
    let role: Surface
    let fallback: AnyShapeStyle
    let drag: WindowDragArea
    func body(content: Content) -> some View {
        content.background(drag.themedSurface(role, fallback: fallback).ignoresSafeArea(.container, edges: .top))
    }
}

/// Sidebar column + pane column built from the real modifiers above. `columnFill` stands in for the
/// column material so pixels are deterministic. `emulatedBand` adds a title-bar-height top inset for
/// borderless snapshot windows; a real titled window already has one.
struct ChromeSeamHost: View {
    var cover = true
    var columnFill = AnyShapeStyle(Color.black.opacity(0.25))
    var emulatedBand: CGFloat? = nil
    var sidebarWidth: CGFloat = 258

    private var sidebar: some View {
        VStack(spacing: 0) {
            Text("Header row").font(.caption).frame(height: 38).frame(maxWidth: .infinity)
                .modifier(ChromeHeaderSurface(role: .sidebar, fallback: columnFill, drag: WindowDragArea()))
            Color.clear.frame(maxHeight: .infinity)
        }
        .frame(width: sidebarWidth)
        .frame(maxHeight: .infinity, alignment: .top)
        .background(columnFill)
    }

    private var pane: some View {
        ZStack {
            // Stands in for content scrolled under the title bar: bright, and allowed to extend there.
            Color.orange.ignoresSafeArea()
            Text("Pane").font(.caption)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .modifier(ChromeColumnSurface(role: .base, cover: cover))
    }

    var body: some View {
        HStack(spacing: 0) { sidebar; pane }.modifier(BandEmulation(height: emulatedBand))
    }

    private struct BandEmulation: ViewModifier {
        let height: CGFloat?
        func body(content: Content) -> some View {
            if let height { content.safeAreaInset(edge: .top, spacing: 0) { Color.clear.frame(height: height) } } else { content }
        }
    }
}

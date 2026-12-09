import SwiftUI

/// The detail column's share of the title-bar band, painted with the SAME
/// surface the sidebar paints under its half of the band, so the left
/// sidebar header and the top bar read as one continuous strip (Chrome's
/// tab strip and toolbar), with a single theme-aware hairline at the band's
/// bottom edge.
///
/// Why it exists (owner report 2026-12-09, capture measured the pixels): the
/// sidebar column painted `.sidebar` under the band, while the detail column
/// painted nothing there, so the native title-bar backing showed through as
/// a neutral gray step beside the sidebar's tinted fill, with the sidebar's
/// rounded top-trailing corner exposing it. The band height is the top safe
/// area inset (full-size content window), read here rather than hard-coded,
/// so it follows the toolbar style.
struct TitlebarBandFill: View {
    @Environment(\.displayScale) private var displayScale
    /// Fixtures only: an off-screen host has no safe area to read.
    var heightOverride: CGFloat?

    var body: some View {
        GeometryReader { geo in
            let height = heightOverride ?? geo.safeAreaInsets.top
            Color.clear
                .themedSurface(.sidebar, fallback: .bar)
                .frame(height: height)
                .overlay(alignment: .bottom) {
                    Rectangle()
                        .fill(Self.hairlineColor)
                        .frame(height: 1 / max(displayScale, 1))
                }
                .frame(maxHeight: .infinity, alignment: .top)
        }
        .ignoresSafeArea(edges: .top)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }

    /// Theme foreground at low alpha, so it is a hairline on dark and light
    /// themes alike; neutral primary when no theme is active.
    static var hairlineColor: Color {
        if let theme = ThemeStore.current { return Color(hex: theme.foreground).opacity(0.14) }
        return Color.primary.opacity(0.14)
    }
}

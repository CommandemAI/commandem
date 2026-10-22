import AppKit
import SwiftUI

/// The composer's glass card -- ONE floating glass surface matching the
/// owner-approved toolbar capsule (ToolbarChrome.swift's
/// `ToolbarGlassTrackView`/`NSGlassEffectView`), drawn once behind the whole
/// composer rather than the old flat bordered card.
///
/// Mission (composer redesign, owner 2026-10-20 -- see commandem.toml for
/// the full decision trail): "Combine: A's glass styling with C's two-tier
/// layout." The glass backing is REUSED, not reimplemented: `ComposerGlass
/// TrackRepresentable` wraps `ToolbarGlassTrackView` directly (the doc
/// comment on `ToolbarGlassTrackView.setCornerRadius` -- "Composer wrapper
/// uses this without assigning SwiftUI-owned frame/origin" -- anticipated
/// exactly this use before this mission existed), so it inherits the SAME
/// reduce-transparency opaque fallback, increase-contrast border, and
/// dark/light resolution the toolbar already has, instead of re-deriving
/// them. SwiftUI (not `layoutTrack`) owns the represented NSView's frame
/// here, which is why only `setCornerRadius` is called -- `layout()`
/// (inherited, unchanged) resizes the glass/legacy-effect subview to the
/// NSView's own `bounds` on every AppKit-driven resize, which is exactly
/// what happens as `ComposerField` grows 24...120pt per keystroke: no new
/// layout loop, the same resize path the toolbar's tab strip already
/// exercises every window resize.
struct ComposerChromeBackground: View {
    @Binding var focused: Bool
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @AppStorage(ThemeStore.generationKey) private var themeGeneration = 0

    private var isDark: Bool {
        _ = themeGeneration
        if let theme = ThemeStore.current { return theme.isDark }
        switch AppearanceMode(rawValue: appearanceMode) {
        case .dark: return true
        case .light: return false
        default: return colorScheme == .dark
        }
    }

    private var accent: Color {
        if let theme = ThemeStore.current, let color = NSColor(hex: theme.accent) { return Color(nsColor: color) }
        return AccentChoice(rawValue: accentName)?.color ?? Color(nsColor: .controlAccentColor)
    }

    var body: some View {
        let _ = themeGeneration
        let shape = RoundedRectangle(cornerRadius: Radius.lg)
        ComposerGlassTrackRepresentable(
            accent: NSColor(accent), dark: isDark, cornerRadius: Radius.lg,
            accessibility: ChromeAccessibility(reduceTransparency: reduceTransparency,
                                                increaseContrast: contrast == .increased))
            .clipShape(shape)
            .overlay(shape.strokeBorder(focused ? accent.opacity(0.65) : Color.primary.opacity(0.08), lineWidth: 1))
            .environment(\.colorScheme, isDark ? .dark : .light)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

/// Thin `NSViewRepresentable` wrapper around the shared `ToolbarGlassTrackView`
/// -- the composer's own instance, distinct from the chat-tab-strip's and the
/// project-tab-strip's (three tracks total once this mounts; see
/// `ToolbarComposerRedesignTests`). SwiftUI assigns this view's frame
/// directly (it is used as a plain `.background()`-style content, not
/// `layoutTrack`-driven), so `ToolbarGlassTrackView.layout()` -- which reads
/// its OWN `bounds`, already inherited unchanged -- fires on every resize
/// AppKit delivers, including the composer growing/shrinking per keystroke.
private struct ComposerGlassTrackRepresentable: NSViewRepresentable {
    let accent: NSColor
    let dark: Bool
    let cornerRadius: CGFloat
    let accessibility: ChromeAccessibility

    func makeNSView(context: Context) -> ToolbarGlassTrackView {
        let view = ToolbarGlassTrackView()
        view.setCornerRadius(cornerRadius)
        view.update(accent: accent, dark: dark, accessibility: accessibility)
        return view
    }

    func updateNSView(_ view: ToolbarGlassTrackView, context: Context) {
        view.setCornerRadius(cornerRadius)
        view.update(accent: accent, dark: dark, accessibility: accessibility)
    }
}

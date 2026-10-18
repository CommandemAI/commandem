import AppKit
import SwiftUI

private struct ComposerGlassBacking: NSViewRepresentable {
    let accent: NSColor
    let dark: Bool
    let accessibility: ChromeAccessibility

    func makeNSView(context: Context) -> ToolbarGlassTrackView {
        let track = ToolbarGlassTrackView()
        track.setCornerRadius(Radius.lg)
        track.update(accent: accent, dark: dark, accessibility: accessibility)
        return track
    }

    func updateNSView(_ track: ToolbarGlassTrackView, context: Context) {
        track.setCornerRadius(Radius.lg)
        track.update(accent: accent, dark: dark, accessibility: accessibility)
    }
}

/// Read focus through its live binding inside the isolated graph. This leaf
/// owns its theme subscriptions; streaming text does not animate the material.
struct ComposerChromeBackground: View {
    @Binding var focused: Bool
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @AppStorage(ThemeStore.generationKey) private var themeGeneration = 0
    @AppStorage(ThemePrefs.toolbarStyleKey) private var toolbarStyle = ""

    private var isDark: Bool {
        _ = themeGeneration
        if let theme = ThemeStore.current { return theme.isDark }
        switch AppearanceMode(rawValue: appearanceMode) {
        case .dark: return true
        case .light: return false
        default: return colorScheme == .dark
        }
    }

    private var accent: NSColor {
        _ = themeGeneration
        if let theme = ThemeStore.current, let color = NSColor(hex: theme.accent) { return color }
        if let color = AccentChoice(rawValue: accentName)?.color { return NSColor(color) }
        return .controlAccentColor
    }

    var body: some View {
        let flat = ToolbarChromeStyle.current(prefRaw: toolbarStyle) == .underline
        let resolvedAccent = accent
        ComposerGlassBacking(accent: resolvedAccent, dark: isDark,
            accessibility: ChromeAccessibility(reduceTransparency: reduceTransparency || flat,
                                              increaseContrast: contrast == .increased))
            .overlay {
                RoundedRectangle(cornerRadius: Radius.lg)
                    .strokeBorder(focused ? Color(nsColor: resolvedAccent) : .clear, lineWidth: 2)
            }
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

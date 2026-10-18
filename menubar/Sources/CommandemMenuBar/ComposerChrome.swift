import AppKit
import SwiftUI

/// The entire composer is a raised card, matching Roadmap's health card.
/// A solid base under the shared role prevents native glass from changing
/// the selected palette. Focus remains a live binding in this isolated leaf.
struct ComposerChromeBackground: View {
    @Binding var focused: Bool
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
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
        let foreground = ThemeStore.current.map { Color(hex: $0.foreground) } ?? .primary
        shape.fill(Surface.base.color ?? Color(nsColor: .windowBackgroundColor))
            .overlay(shape.fill(Surface.elevated.color ?? Color.secondary.opacity(0.06)))
            .overlay(shape.strokeBorder(foreground.opacity(contrast == .increased ? 0.70 : 0.18),
                                        lineWidth: contrast == .increased ? 1.5 : 1))
            .overlay(shape.strokeBorder(focused ? accent : .clear, lineWidth: 2))
            .environment(\.colorScheme, isDark ? .dark : .light)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

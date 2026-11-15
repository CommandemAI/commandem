import AppKit
import SwiftUI

/// Brand-only leaf. Project titles and plain prose never pass through it.
/// One attributed Text; caller font, size and line behavior remain inherited.
/// Package deliberate weight in the inherited Font; an outer bold modifier
/// overrides every attributed run, including the neutral Off suffix.
@MainActor
struct CommandemWordmark: View {
    var prefix: String = ""
    var colourLevel: ChatColourLevel? = nil
    @Environment(\.font) private var inheritedFont
    @Environment(\.colorScheme) private var scheme
    @Environment(\.transcriptPalette) private var inheritedPalette
    @AppStorage(TranscriptLookPrefs.colourKey) private var colourRaw = ChatColourLevel.chatDefault.rawValue
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @ThemeGeneration private var themeGeneration

    var body: some View {
        let _ = themeGeneration
        // Honor explicit Off without changing the chat migration parser.
        let level = colourLevel ?? ChatColourLevel(rawValue: colourRaw) ?? .chatDefault
        let palette = inheritedPalette ?? WordmarkInk.palette(dark: scheme == .dark, accentName: accentName)
        Text(Self.attributed(prefix: prefix, level: level, palette: palette, theme: ThemeStore.current, font: inheritedFont))
            .accessibilityLabel(prefix + "Commandem")
    }

    static func attributed(prefix: String = "", level: ChatColourLevel,
                           palette: TranscriptPalette, theme: LoadedTheme?, font: Font? = nil) -> AttributedString {
        let ink = WordmarkInk.inks(palette: palette, theme: theme)
        var value = AttributedString(prefix + "Commandem")
        value.foregroundColor = Color(nsColor: ink.primary)
        let start = value.characters.index(value.endIndex, offsetBy: -2)
        let suffix = start..<value.endIndex
        if level == .off {
            // Retain inherited family/size, including large already-bold headings.
            value[suffix].font = (font ?? .body).weight(.black)
            value[suffix].foregroundColor = Color(nsColor: ink.primary).opacity(ink.offOpacity)
        } else {
            value[suffix].foregroundColor = Color(nsColor: ink.accent)
        }
        return value
    }
}

@MainActor
private enum WordmarkInk {
    struct Inks { let primary: NSColor; let accent: NSColor; let offOpacity: Double }
    private static var inksByKey: [String: Inks] = [:]
    static func inks(palette: TranscriptPalette, theme: LoadedTheme?) -> Inks {
        // Explicit content fields prevent stale same-name imported themes.
        let key = palette.key + "|" + (theme?.foreground ?? "-") + "|" + (theme?.accent ?? "-")
        if let hit = inksByKey[key] { return hit }
        let primary = legible(theme.flatMap { NSColor(hex: $0.foreground) } ?? palette.color(.ink), on: palette.background)
        let accent = legible(theme.flatMap { NSColor(hex: $0.accent) } ?? palette.color(.heading), on: palette.background)
        // Dimming is never allowed to invalidate text contrast. On marginal
        // imported inks the inherited-size black suffix remains when opacity is 1.
        let opacity = [0.78, 0.84, 0.90, 0.96, 1.0].first {
            TranscriptContrast.ratio(TranscriptContrast.blend(primary, over: palette.background, alpha: CGFloat($0)), palette.background) >= 4.5
        } ?? 1.0
        let value = Inks(primary: primary, accent: accent, offOpacity: opacity)
        if inksByKey.count >= 16 { inksByKey.removeAll(keepingCapacity: true) }
        inksByKey[key] = value
        return value
    }
    private static var palettes: [String: TranscriptPalette] = [:]
    static func palette(dark: Bool, accentName: String) -> TranscriptPalette {
        let inputs = TranscriptPalette.Inputs(dark: dark,
            accent: TranscriptPalette.accent(named: accentName, dark: dark),
            status: .standard, theme: ThemeStore.current)
        let key = TranscriptPalette.makeKey(inputs)
        if let hit = palettes[key] { return hit }
        let value = TranscriptPalette(inputs)
        if palettes.count >= 16 { palettes.removeAll(keepingCapacity: true) }
        palettes[key] = value
        return value
    }
}

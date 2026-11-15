import AppKit

/// A finite, immutable ink lookup. Images remain cached independently of theme,
/// model and selection; native chips never read preferences to paint an icon.
@MainActor
final class AgentIconColours {
    private struct Key: Hashable {
        let palette: String
        let level: String
        let style: String
        let ground: [CGFloat]
        let accent: [CGFloat]
        let neutral: [CGFloat]
    }
    private static var cache: [Key: AgentIconColours] = [:]
    private let selected: [String: NSColor]
    private let unselected: [String: NSColor]

    private init(palette: TranscriptPalette, level: ChatColourLevel, style: ToolbarChromeStyle,
                 ground: NSColor, accent: NSColor, neutral: NSColor) {
        @MainActor func inks(selected: Bool) -> [String: NSColor] {
            let fill = ToolbarChromeChip.fill(selected: selected, style: style, accent: accent)
            let background = TranscriptContrast.blend(fill, over: ground, alpha: fill.alphaComponent)
            return Dictionary(uniqueKeysWithValues: AgentIconKind.allCases.map { kind in
                let seed = level == .calm || level == .off
                    ? TranscriptContrast.blend(neutral, over: background, alpha: neutral.alphaComponent)
                    : palette.color(palette.agent(named: kind.rawValue))
                return (kind.rawValue, legible(seed, on: background, min: 3))
            })
        }
        selected = inks(selected: true)
        unselected = inks(selected: false)
    }

    func ink(for kind: AgentIconKind, selected: Bool) -> NSColor {
        // Both maps contain exactly the finite enum; fallback preserves identity.
        (selected ? self.selected : unselected)[kind.rawValue] ?? .secondaryLabelColor
    }

    static func resolve(level: ChatColourLevel, style: ToolbarChromeStyle,
                        dark: Bool, accent: NSColor) -> AgentIconColours {
        let workspace = NSWorkspace.shared
        let paint = ChromePalette.resolve(theme: ThemeStore.current, dark: dark,
            accessibility: ChromeAccessibility(reduceTransparency: workspace.accessibilityDisplayShouldReduceTransparency,
                                              increaseContrast: workspace.accessibilityDisplayShouldIncreaseContrast))
        // This table consumes only agent tokens, which do not depend on the
        // status palette preference. Reuse their single builder with explicit
        // cached theme/accent inputs: no UserDefaults read in native apply.
        var neutral = NSColor.secondaryLabelColor
        var resolvedAccent = accent
        NSAppearance(named: paint.appearanceName)?.performAsCurrentDrawingAppearance {
            neutral = neutral.usingColorSpace(.sRGB) ?? neutral
            resolvedAccent = accent.usingColorSpace(.sRGB) ?? accent
        }
        let paletteInputs = TranscriptPalette.Inputs(dark: dark, accent: resolvedAccent,
            status: .standard, theme: ThemeStore.current)
        @MainActor func rgba(_ colour: NSColor) -> [CGFloat] {
            let rgb = TranscriptContrast.rgb(colour)
            return [rgb.r, rgb.g, rgb.b, colour.alphaComponent]
        }
        let key = Key(palette: TranscriptPalette.makeKey(paletteInputs), level: level.rawValue, style: style.rawValue,
                      ground: rgba(paint.ground), accent: rgba(resolvedAccent), neutral: rgba(neutral))
        if let hit = cache[key] { return hit }
        let value = AgentIconColours(palette: TranscriptPalette(paletteInputs), level: level, style: style,
                                     ground: paint.ground, accent: resolvedAccent, neutral: neutral)
        if cache.count >= 16 { cache.removeAll(keepingCapacity: true) }
        cache[key] = value
        return value
    }
}

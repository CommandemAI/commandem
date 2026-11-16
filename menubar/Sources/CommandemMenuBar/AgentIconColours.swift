import AppKit

/// A finite immutable paint lookup. Template masks remain theme independent;
/// two fitted Gemini images live in each bounded table. Native chips never read
/// preferences or allocate images to apply selection.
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
    private let selectedGradient: NSImage?
    private let unselectedGradient: NSImage?
    let providerSeeds: ProviderSeedContext

    private init(palette: TranscriptPalette, level: ChatColourLevel, style: ToolbarChromeStyle,
                 ground: NSColor, accent: NSColor, neutral: NSColor) {
        providerSeeds = palette.providerSeeds
        @MainActor func inks(selected: Bool) -> [String: NSColor] {
            let fill = ToolbarChromeChip.fill(selected: selected, style: style, accent: accent)
            let background = TranscriptContrast.blend(fill, over: ground, alpha: fill.alphaComponent)
            return Dictionary(uniqueKeysWithValues: AgentIconKind.allCases.map { kind in
                return (kind.rawValue, ProviderGlyphPaint.ink(for: kind, palette: palette,
                    level: level, background: background, neutral: neutral))
            })
        }
        selected = inks(selected: true)
        unselected = inks(selected: false)
        @MainActor func gradient(selected: Bool) -> NSImage? {
            guard level != .off, level != .calm else { return nil }
            let fill = ToolbarChromeChip.fill(selected: selected, style: style, accent: accent)
            let background = TranscriptContrast.blend(fill, over: ground, alpha: fill.alphaComponent)
            return ProviderGlyphPaint.image(for: .gemini, palette: palette,
                level: level, background: background, neutral: neutral)
        }
        selectedGradient = gradient(selected: true)
        unselectedGradient = gradient(selected: false)
    }

    func ink(for kind: AgentIconKind, selected: Bool) -> NSColor {
        // Both maps contain exactly the finite enum; fallback preserves identity.
        (selected ? self.selected : unselected)[kind.rawValue] ?? .secondaryLabelColor
    }

    func gradientImage(for kind: AgentIconKind, selected: Bool) -> NSImage? {
        guard kind == .gemini else { return nil }
        return selected ? selectedGradient : unselectedGradient
    }

    static func resolve(level: ChatColourLevel, style: ToolbarChromeStyle,
                        dark: Bool, accent: NSColor, providerSeeds: ProviderSeedContext = .production) -> AgentIconColours {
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
            status: .standard, theme: ThemeStore.current, providerSeeds: providerSeeds)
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

/// Prepared provider marks for native tabs, SwiftUI rows and note avatars.
/// All raw colour/gradient data comes from ProviderIdentityPalette. Cache keys
/// contain a finite glyph kind and immutable render inputs, never model names.
@MainActor
enum ProviderGlyphPaint {
    private struct Key: Hashable {
        let kind: AgentIconKind
        let palette: String
        let level: ChatColourLevel
        let background: [CGFloat]?
        let neutral: [CGFloat]
    }
    private static var cache: [Key: NSImage] = [:]
    #if DEBUG
    private(set) static var creationCountForTesting = 0
    static var cacheCountForTesting: Int { cache.count }
    #endif
    private static func rgba(_ color: NSColor) -> [CGFloat] {
        let rgb = TranscriptContrast.rgb(color)
        return [rgb.r, rgb.g, rgb.b, color.alphaComponent]
    }
    static func ink(for kind: AgentIconKind, palette: TranscriptPalette,
                    level: ChatColourLevel, background: NSColor, neutral: NSColor) -> NSColor {
        let seed = level == .calm || level == .off
            ? TranscriptContrast.blend(neutral, over: background, alpha: neutral.alphaComponent)
            : palette.color(palette.agent(named: kind.rawValue))
        return legible(seed, on: background, min: 3)
    }
    static func image(for kind: AgentIconKind, palette: TranscriptPalette,
                      level: ChatColourLevel, background: NSColor?,
                      neutral: NSColor = .secondaryLabelColor) -> NSImage {
        let key = Key(kind: kind, palette: palette.key, level: level,
                      background: background.map(rgba), neutral: rgba(neutral))
        if let hit = cache[key] { return hit }
        let image: NSImage
        if level != .calm, level != .off,
           let stops = ProviderIdentityPalette.glyphStops(for: ProviderIdentityPalette.identity(named: kind.rawValue)),
           let gradient = AgentIconImages.gradientImage(for: kind, stops: stops.map { seed in
               background.map { legible(seed, on: $0, min: 3) } ?? seed
           }, background: background) {
            image = gradient
        } else {
            let ink: NSColor
            if let background {
                ink = Self.ink(for: kind, palette: palette, level: level, background: background, neutral: neutral)
            } else {
                // Standard menus expose material/appearance, not a measured
                // pixel ground. Preserve raw identity instead of inventing a
                // chip-ground fit or a popup contrast claim.
                ink = level == .calm || level == .off ? neutral
                    : ProviderIdentityPalette.solidSeed(ProviderIdentityPalette.identity(named: kind.rawValue),
                        dark: palette.dark, context: palette.providerSeeds) ?? neutral
            }
            image = AgentIconImages.paintedImage(for: kind, ink: ink)
        }
        #if DEBUG
        creationCountForTesting += 1
        #endif
        if cache.count >= 64 { cache.removeAll(keepingCapacity: true) }
        cache[key] = image
        return image
    }
}

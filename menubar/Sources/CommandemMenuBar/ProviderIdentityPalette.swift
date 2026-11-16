import AppKit
import DesignTokens
import SwiftUI

/// Immutable render input. Preview choices never mutate generated tokens or
/// preferences, and never become a process-wide selected colour.
enum ProviderSeedContext: String, Hashable, Sendable {
    case production
    #if DEBUG
    case geminiBluePreview, geminiVioletPreview
    #endif
}

/// One finite provider join for solid text seeds, glyphs and filled shapes.
/// Status, role, rank and project colours are separate presentation policies.
enum ProviderIdentityPalette {
    enum Identity: String, CaseIterable { case claude, codex, gemini, antigravity, copilot, other }

    static func identity(named name: String) -> Identity {
        let n = name.lowercased()
        if n.contains("claude") { return .claude }
        if n.contains("codex") || n.contains("gpt") || n.contains("openai") { return .codex }
        if n.contains("gemini") { return .gemini }
        if n.contains("antigravity") { return .antigravity }
        if n.contains("copilot") { return .copilot }
        return .other
    }

    private struct Pair {
        let lightHex: String
        let darkHex: String
        let light: NSColor
        let dark: NSColor
        let lightColor: Color
        let darkColor: Color
        init(_ light: String, _ dark: String) {
            lightHex = light; darkHex = dark
            self.light = NSColor(hex: light) ?? .gray
            self.dark = NSColor(hex: dark) ?? .gray
            lightColor = Color(nsColor: self.light); darkColor = Color(nsColor: self.dark)
        }
    }
    private static let pairs: [Identity: Pair] = [
        .claude: Pair(DesignTokens.Provider.Claude.lightHex, DesignTokens.Provider.Claude.darkHex),
        .codex: Pair(DesignTokens.Provider.Codex.lightHex, DesignTokens.Provider.Codex.darkHex),
        .gemini: Pair(DesignTokens.Provider.Gemini.lightHex, DesignTokens.Provider.Gemini.darkHex),
        .antigravity: Pair(DesignTokens.Provider.Antigravity.lightHex, DesignTokens.Provider.Antigravity.darkHex),
        .copilot: Pair(DesignTokens.Provider.Copilot.lightHex, DesignTokens.Provider.Copilot.darkHex),
    ]
    #if DEBUG
    private static let bluePreview = Pair("4285F4", "4285F4")
    private static let violetPreview = Pair("9476C5", "9476C5")
    #endif
    private static let geminiStops = DesignTokens.ProviderGradient.Gemini.stopHexes.map { NSColor(hex: $0) ?? .gray }
    private static let geminiGradient = Gradient(colors: geminiStops.map { Color(nsColor: $0) })

    private static func pair(_ identity: Identity, context: ProviderSeedContext) -> Pair? {
        #if DEBUG
        if identity == .gemini {
            switch context {
            case .geminiBluePreview: return bluePreview
            case .geminiVioletPreview: return violetPreview
            case .production: break
            }
        }
        #endif
        return pairs[identity]
    }

    static func solidSeed(_ identity: Identity, dark: Bool,
                          context: ProviderSeedContext = .production) -> NSColor? {
        guard let pair = pair(identity, context: context) else { return nil }
        return dark ? pair.dark : pair.light
    }

    static func solidHex(_ identity: Identity, dark: Bool,
                         context: ProviderSeedContext = .production) -> String? {
        guard let pair = pair(identity, context: context) else { return nil }
        return dark ? pair.darkHex : pair.lightHex
    }

    static func color(_ name: String, dark: Bool, context: ProviderSeedContext = .production) -> Color {
        // Wire series are exact. Transcript aliases use identity(named:) above.
        guard let identity = Identity(rawValue: name), let pair = pair(identity, context: context) else { return .secondary }
        return dark ? pair.darkColor : pair.lightColor
    }

    enum Fill {
        case neutral
        case solid(Color)
        case gradient(Gradient)

        var style: AnyShapeStyle {
            switch self {
            case .neutral: return AnyShapeStyle(Color.secondary)
            case let .solid(colour): return AnyShapeStyle(colour)
            case let .gradient(value): return AnyShapeStyle(LinearGradient(gradient: value, startPoint: .leading, endPoint: .trailing))
            }
        }
        func shading(in rect: CGRect) -> GraphicsContext.Shading {
            switch self {
            case .neutral: return .color(.secondary)
            case let .solid(colour): return .color(colour)
            case let .gradient(value):
                return .linearGradient(value, startPoint: CGPoint(x: rect.minX, y: rect.midY),
                                       endPoint: CGPoint(x: rect.maxX, y: rect.midY))
            }
        }
    }

    static func fill(_ name: String, dark: Bool, level: ChatColourLevel,
                     context: ProviderSeedContext = .production, background: NSColor? = nil) -> Fill {
        guard level != .off, let identity = Identity(rawValue: name), identity != .other else { return .neutral }
        if identity == .gemini {
            guard let background else { return .gradient(geminiGradient) }
            let fitted = geminiStops.map { legible($0, on: background, min: 3) }
            return .gradient(Gradient(colors: fitted.map { Color(nsColor: $0) }))
        }
        guard let seed = solidSeed(identity, dark: dark, context: context) else { return .neutral }
        return .solid(Color(nsColor: background.map { legible(seed, on: $0, min: 3) } ?? seed))
    }

    /// Resolve the same opaque theme surface or semantic fallback the host paints.
    /// This is a body/configuration operation, never part of a Canvas bar loop.
    static func windowGround(dark: Bool) -> NSColor {
        if let base = ThemeStore.current?.surfaces?.base, let color = NSColor(hex: base) { return color }
        return resolved(.windowBackgroundColor, dark: dark)
    }
    static func elevatedGround(dark: Bool, fallbackOpacity: CGFloat) -> NSColor {
        if let surface = Surface.elevated.color { return resolved(NSColor(surface), dark: dark) }
        let semantic = resolved(NSColor(Color.secondary), dark: dark)
        return TranscriptContrast.blend(semantic, over: windowGround(dark: dark),
            alpha: semantic.alphaComponent * fallbackOpacity)
    }
    private static func resolved(_ color: NSColor, dark: Bool) -> NSColor {
        var value = color
        NSAppearance(named: dark ? .darkAqua : .aqua)?.performAsCurrentDrawingAppearance {
            value = color.usingColorSpace(.sRGB) ?? color
        }
        return value
    }

    static func glyphStops(for identity: Identity) -> [NSColor]? {
        identity == .gemini ? geminiStops : nil
    }

    static func look(level: ChatColourLevel) -> TranscriptLookPrefs.Values {
        var value = TranscriptLookPrefs.Values.neutral
        value.colour = level
        return value
    }
}

/// Read the existing colour preference once at a non-chat surface boundary.
/// Typed fixture leaves can still receive Off directly through transcriptLook.
private struct ProviderColourPreference: ViewModifier {
    @AppStorage(TranscriptLookPrefs.colourKey) private var raw = ""
    @Environment(\.transcriptLook) private var inherited
    func body(content: Content) -> some View {
        var look = inherited
        look.colour = ChatColourLevel(rawValue: raw) ?? .chatDefault
        return content.environment(\.transcriptLook, look)
    }
}
extension View {
    func providerColourPreference() -> some View { modifier(ProviderColourPreference()) }
}

/// Explicit known fill ground, separate from the transcript palette's pane ground.
/// Nil means the leaf falls back to its own inherited palette or window surface.
private struct ProviderFillGroundKey: EnvironmentKey {
    static let defaultValue: NSColor? = nil
}
extension EnvironmentValues {
    var providerFillGround: NSColor? {
        get { self[ProviderFillGroundKey.self] }
        set { self[ProviderFillGroundKey.self] = newValue }
    }
}
private struct ProviderElevatedFillGround: ViewModifier {
    let opacity: CGFloat
    @Environment(\.colorScheme) private var scheme
    @ThemeGeneration private var themeGeneration
    func body(content: Content) -> some View {
        let _ = themeGeneration
        let ground = ProviderIdentityPalette.elevatedGround(dark: scheme == .dark, fallbackOpacity: opacity)
        content.environment(\.providerFillGround, ground)
    }
}
extension View {
    func providerElevatedFillGround(fallbackOpacity: CGFloat) -> some View {
        modifier(ProviderElevatedFillGround(opacity: fallbackOpacity))
    }
}

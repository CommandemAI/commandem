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
            return .gradient(gradientPaint(on: background, minimum: 3).gradient)
        }
        guard let seed = solidSeed(identity, dark: dark, context: context) else { return .neutral }
        return .solid(Color(nsColor: background.map { legible(seed, on: $0, min: 3) } ?? seed))
    }

    /// Immutable sRGB paint, prepared once per exact ground/contrast role. All
    /// consumers use a continuous left-to-right ramp, including a narrow rail
    /// (its own bounds, not the first three points of a card-wide ramp).
    final class GradientPaint {
        let colors: [NSColor]
        let gradient: Gradient
        private let native: CGGradient?
        init(colors: [NSColor]) {
            self.colors = colors
            gradient = Gradient(colors: colors.map { Color(nsColor: $0) })
            native = CGGradient(colorsSpace: CGColorSpace(name: CGColorSpace.sRGB),
                                colors: colors.map(\.cgColor) as CFArray, locations: nil)
        }
        func draw(in path: NSBezierPath, alpha: CGFloat = 1) {
            guard let native, let context = NSGraphicsContext.current?.cgContext else { return }
            NSGraphicsContext.saveGraphicsState()
            path.addClip()
            context.setAlpha(alpha)
            let b = path.bounds
            context.drawLinearGradient(native, start: CGPoint(x: b.minX, y: b.midY),
                end: CGPoint(x: b.maxX, y: b.midY), options: [.drawsBeforeStartLocation, .drawsAfterEndLocation])
            NSGraphicsContext.restoreGraphicsState()
        }
    }
    private struct RampKey: Hashable {
        let ground: [CGFloat]
        let minimum: CGFloat
        let wash: CGFloat
    }
    private static let rampLock = NSLock()
    private static var ramps: [RampKey: GradientPaint] = [:]

    /// Sampling before fitting prevents a dark midpoint between independently
    /// lightened stops. One common black/white direction preserves hue order;
    /// the small safety margin covers 8-bit raster quantisation.
    static func gradientPaint(on background: NSColor, minimum: CGFloat,
                              fillOpacity: CGFloat = 0) -> GradientPaint {
        let rgb = TranscriptContrast.rgb(background)
        let key = RampKey(ground: [rgb.r, rgb.g, rgb.b], minimum: minimum, wash: fillOpacity)
        rampLock.lock()
        if let hit = ramps[key] { rampLock.unlock(); return hit }
        rampLock.unlock()
        let samples = (0...64).map { i -> NSColor in
            let t = CGFloat(i) * CGFloat(geminiStops.count - 1) / 64
            let index = min(geminiStops.count - 2, Int(t))
            return TranscriptContrast.blend(geminiStops[index + 1], over: geminiStops[index], alpha: t - CGFloat(index))
        }
        let basis = contrastBasis(on: background, fillOpacity: fillOpacity)
        let whiteWins = basis.whiteWins
        let extreme = basis.extreme
        let fittingGround = basis.ground
        // Never lower the requested minimum. If a custom ground cannot attain
        // it even with black/white, the strict receiver reports that failure.
        let target = max(minimum, min(minimum + 0.10, TranscriptContrast.ratio(extreme, fittingGround)))
        let groundLuminance = TranscriptContrast.luminance(fittingGround)
        func meetsTarget(_ color: NSColor) -> Bool {
            let luminance = TranscriptContrast.luminance(color)
            let sameSide = whiteWins ? luminance >= groundLuminance : luminance <= groundLuminance
            return sameSide && TranscriptContrast.ratio(color, fittingGround) >= target
        }
        let fitted = samples.map { seed -> NSColor in
            if meetsTarget(seed) { return seed }
            var low: CGFloat = 0, high: CGFloat = 1
            for _ in 0..<18 {
                let amount = (low + high) / 2
                let color = TranscriptContrast.blend(extreme, over: seed, alpha: amount)
                if meetsTarget(color) { high = amount } else { low = amount }
            }
            return TranscriptContrast.blend(extreme, over: seed, alpha: high)
        }
        let paint = GradientPaint(colors: fitted)
        rampLock.lock()
        if ramps.count >= 64 { ramps.removeAll(keepingCapacity: true) }
        ramps[key] = paint
        rampLock.unlock()
        return paint
    }

    /// Choose one common ink side by its WORST contrast over all actual
    /// backplate colours. A dark wash on a midtone pane can make white the
    /// right text choice even when the bare pane slightly favoured black.
    private static func contrastBasis(on background: NSColor, fillOpacity: CGFloat)
        -> (ground: NSColor, extreme: NSColor, whiteWins: Bool) {
        let grounds: [NSColor]
        if fillOpacity > 0 {
            grounds = gradientPaint(on: background, minimum: 3).colors.map {
                TranscriptContrast.blend($0, over: background, alpha: fillOpacity)
            }
        } else { grounds = [background] }
        func worst(_ extreme: NSColor) -> NSColor {
            grounds.min { TranscriptContrast.ratio(extreme, $0) < TranscriptContrast.ratio(extreme, $1) } ?? background
        }
        let whiteGround = worst(.white), blackGround = worst(.black)
        let whiteWins = TranscriptContrast.ratio(.white, whiteGround) > TranscriptContrast.ratio(.black, blackGround)
        return whiteWins ? (whiteGround, .white, true) : (blackGround, .black, false)
    }

    /// Document text remains one fitted blue ink; no per-run gradient views.
    static func contrastGround(on background: NSColor, fillOpacity: CGFloat) -> NSColor {
        contrastBasis(on: background, fillOpacity: fillOpacity).ground
    }

    private struct SingleInkKey: Hashable {
        let seed: [CGFloat]
        let ground: [CGFloat]
        let wash: CGFloat
        let overlay: [CGFloat]?
    }
    private static var singleInks: [SingleInkKey: NSColor] = [:]

    /// A document file link/button accepts one ink, but its background can be
    /// a whole provider ramp plus an inline fill. Fit once against every actual
    /// composite; never choose one convenient solid noteBase as its surrogate.
    static func singleInk(_ seed: NSColor, on background: NSColor, fillOpacity: CGFloat,
                          overlay: NSColor? = nil) -> NSColor {
        func channels(_ color: NSColor) -> [CGFloat] {
            let rgb = TranscriptContrast.rgb(color)
            return [rgb.r, rgb.g, rgb.b, color.alphaComponent]
        }
        let key = SingleInkKey(seed: channels(seed), ground: channels(background),
            wash: fillOpacity, overlay: overlay.map(channels))
        rampLock.lock()
        if let hit = singleInks[key] { rampLock.unlock(); return hit }
        rampLock.unlock()
        var grounds: [NSColor]
        if fillOpacity > 0 {
            let colors = gradientPaint(on: background, minimum: 3).colors
            var samples: [NSColor] = []
            for i in 0..<(colors.count - 1) {
                for step in 0..<4 {
                    samples.append(TranscriptContrast.blend(colors[i + 1], over: colors[i], alpha: CGFloat(step) / 4))
                }
            }
            samples.append(colors[colors.count - 1])
            grounds = samples.map { TranscriptContrast.blend($0, over: background, alpha: fillOpacity) }
        } else { grounds = [background] }
        if let overlay {
            grounds = grounds.map { TranscriptContrast.blend(overlay, over: $0, alpha: overlay.alphaComponent) }
        }
        func worst(_ extreme: NSColor) -> NSColor {
            grounds.min { TranscriptContrast.ratio(extreme, $0) < TranscriptContrast.ratio(extreme, $1) } ?? background
        }
        let whiteGround = worst(.white), blackGround = worst(.black)
        let whiteWins = TranscriptContrast.ratio(.white, whiteGround) > TranscriptContrast.ratio(.black, blackGround)
        let extreme: NSColor = whiteWins ? .white : .black
        let fittingGround = whiteWins ? whiteGround : blackGround
        let target = max(CGFloat(4.6), min(CGFloat(4.7), TranscriptContrast.ratio(extreme, fittingGround)))
        let luminance = TranscriptContrast.luminance(fittingGround)
        func meetsTarget(_ color: NSColor) -> Bool {
            let value = TranscriptContrast.luminance(color)
            return (whiteWins ? value >= luminance : value <= luminance)
                && TranscriptContrast.ratio(color, fittingGround) >= target
        }
        let rgb = TranscriptContrast.rgb(seed)
        let base = NSColor(srgbRed: rgb.r, green: rgb.g, blue: rgb.b, alpha: 1)
        let fitted: NSColor
        if meetsTarget(base) { fitted = base }
        else {
            var low: CGFloat = 0, high: CGFloat = 1
            for _ in 0..<18 {
                let amount = (low + high) / 2
                let color = TranscriptContrast.blend(extreme, over: base, alpha: amount)
                if meetsTarget(color) { high = amount } else { low = amount }
            }
            fitted = TranscriptContrast.blend(extreme, over: base, alpha: high)
        }
        rampLock.lock()
        if singleInks.count >= 64 { singleInks.removeAll(keepingCapacity: true) }
        singleInks[key] = fitted
        rampLock.unlock()
        return fitted
    }

    struct DecorationPaint {
        let wash: GradientPaint
        let rail: GradientPaint
        let paintsWash: Bool
    }
    static func decoration(_ name: String, level: ChatColourLevel, background: NSColor, paintsWash: Bool = true) -> DecorationPaint? {
        guard level != .off, identity(named: name) == .gemini else { return nil }
        return DecorationPaint(wash: gradientPaint(on: background, minimum: 3),
            rail: gradientPaint(on: background, minimum: 3,
                fillOpacity: max(TranscriptRowLook.stripeAlpha, TranscriptRowLook.softAgentAlpha)), paintsWash: paintsWash)
    }

    static func fittedGradientStops(on background: NSColor, minimum: CGFloat = 3) -> [NSColor] {
        gradientPaint(on: background, minimum: minimum).colors
    }

    /// Only Gemini changes normal label ink. Off and every other provider keep
    /// their existing semantic text. System/document single-ink leaves instead
    /// use the generated Google-blue seed through their ordinary ink fitter.
    static func textFill(_ name: String, dark: Bool, level: ChatColourLevel,
                         background: NSColor, fillOpacity: CGFloat = 0,
                         normal: Color = .primary) -> Fill {
        guard level != .off, identity(named: name) == .gemini else { return .solid(normal) }
        return .gradient(gradientPaint(on: background, minimum: 4.6, fillOpacity: fillOpacity).gradient)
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

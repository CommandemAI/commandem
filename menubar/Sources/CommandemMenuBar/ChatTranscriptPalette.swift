import AppKit
import DesignTokens
import SwiftUI

// The chat transcript's colour system (design review 14).
//
// TRIGGER: the owner called chat "super boring with its current mostly
// monochrome text". EVIDENCE: the document drew colour only in code cards,
// links and option chips; and the colours it did draw were wrong in three
// ways (hard-coded syntax palettes that ignored the active theme, light
// syntax colours under 4.5:1, timestamps at 1.9-2.3:1). MECHANISM: every
// colour was chosen at its draw site against nothing in particular. CHANGE:
// every chromatic token is resolved HERE, for one explicit (appearance,
// theme, status palette, accent), and passes through ONE function,
// `legible`, that walks lightness until the ratio against the background
// holds. Any accent, imported theme or colour-blind palette therefore stays
// readable without a hand table per theme.
//
// Static, not dynamic: a token is a plain NSColor for the palette's
// appearance. Nothing resolves at draw time, so a scroll costs nothing, and
// the palette's `key` rides the fragment cache key, so a light/dark, theme,
// accent or status-palette change rebuilds fragments instead of serving
// stale colours.

/// WCAG 2.x contrast maths on sRGB.
enum TranscriptContrast {
    static func rgb(_ c: NSColor) -> (r: CGFloat, g: CGFloat, b: CGFloat) {
        let s = c.usingColorSpace(.sRGB) ?? c.usingColorSpace(.deviceRGB) ?? .black
        return (s.redComponent, s.greenComponent, s.blueComponent)
    }

    static func luminance(_ c: NSColor) -> CGFloat {
        func lin(_ v: CGFloat) -> CGFloat {
            v <= 0.03928 ? v / 12.92 : pow((v + 0.055) / 1.055, 2.4)
        }
        let (r, g, b) = rgb(c)
        return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b)
    }

    static func ratio(_ a: NSColor, _ b: NSColor) -> CGFloat {
        let la = luminance(a), lb = luminance(b)
        return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
    }

    /// `fg` at `alpha` composited over an opaque `bg`.
    static func blend(_ fg: NSColor, over bg: NSColor, alpha: CGFloat) -> NSColor {
        let f = rgb(fg), b = rgb(bg)
        return NSColor(srgbRed: f.r * alpha + b.r * (1 - alpha),
                       green: f.g * alpha + b.g * (1 - alpha),
                       blue: f.b * alpha + b.b * (1 - alpha), alpha: 1)
    }

    fileprivate static func hsl(_ c: NSColor) -> (h: CGFloat, s: CGFloat, l: CGFloat) {
        let (r, g, b) = rgb(c)
        let mx = max(r, g, b), mn = min(r, g, b)
        let l = (mx + mn) / 2
        guard mx != mn else { return (0, 0, l) }
        let d = mx - mn
        let s = l > 0.5 ? d / (2 - mx - mn) : d / (mx + mn)
        var h: CGFloat
        if mx == r { h = (g - b) / d + (g < b ? 6 : 0) }
        else if mx == g { h = (b - r) / d + 2 }
        else { h = (r - g) / d + 4 }
        h /= 6
        return (h, s, l)
    }

    fileprivate static func fromHSL(_ h: CGFloat, _ s: CGFloat, _ l: CGFloat) -> NSColor {
        func f(_ n: CGFloat) -> CGFloat {
            let k = (n + h * 12).truncatingRemainder(dividingBy: 12)
            let a = s * min(l, 1 - l)
            return l - a * max(-1, min(k - 3, min(9 - k, 1)))
        }
        return NSColor(srgbRed: f(0), green: f(8), blue: f(4), alpha: 1)
    }
}

/// The one legibility function (review 14 section 1). Returns `c` unchanged
/// when it already reaches `min` against `bg`; otherwise walks HSL lightness
/// (hue and saturation kept) away from the background until the ratio holds.
/// Falls back to the opposite direction, then to pure black or white, so the
/// result ALWAYS reaches `min` whenever any colour can.
func legible(_ c: NSColor, on bg: NSColor, min: CGFloat = 4.6) -> NSColor {
    let opaque = TranscriptContrast.rgb(c)
    let base = NSColor(srgbRed: opaque.r, green: opaque.g, blue: opaque.b, alpha: 1)
    if TranscriptContrast.ratio(base, bg) >= min { return base }
    let (h, s, l) = TranscriptContrast.hsl(base)
    let bgIsLight = TranscriptContrast.luminance(bg) > 0.18
    for direction in [bgIsLight ? -1 : 1, bgIsLight ? 1 : -1] as [CGFloat] {
        var level = l
        while level > 0, level < 1 {
            level += direction * 0.005
            let clamped = Swift.min(Swift.max(level, 0), 1)
            let candidate = TranscriptContrast.fromHSL(h, s, clamped)
            if TranscriptContrast.ratio(candidate, bg) >= min { return candidate }
            if clamped == 0 || clamped == 1 { break }
        }
    }
    let black = NSColor.black, white = NSColor.white
    return TranscriptContrast.ratio(black, bg) >= TranscriptContrast.ratio(white, bg) ? black : white
}

/// How strongly the transcript is coloured (review 14 section 4). `off` is
/// the pre-colour look and is the value every non-chat surface (roadmap,
/// files) uses; a chat with no stored preference reads `calm`.
enum ChatColourLevel: String, CaseIterable, Equatable {
    case off, calm, balanced, vivid
    static let chatDefault: ChatColourLevel = .vivid

    /// The three user-selectable levels.
    static let selectable: [ChatColourLevel] = [.calm, .balanced, .vivid]
    var label: String { rawValue.capitalized }
    private var rank: Int { Self.allCases.firstIndex(of: self) ?? 0 }
    func atLeast(_ other: ChatColourLevel) -> Bool { rank >= other.rank }

    /// Raw stored string to level; unknown and absent give the chat default.
    static func parse(_ raw: String?) -> ChatColourLevel {
        guard let raw, let level = ChatColourLevel(rawValue: raw), level != .off else { return chatDefault }
        return level
    }
}

struct TranscriptPalette {
    enum Token: String, CaseIterable {
        case ink, meta, you, link
        case agentClaude, agentCodex, agentGemini, agentAntigravity, agentCopilot, agentOther
        case good, bad, warn, info, diffAdd, diffDel
        case synKeyword, synString, synNumber, synType, synComment
        case toolLook, toolChange, toolAct
        case heading
        /// Inline code at Vivid: ink mixed 35% toward the accent, never a new hue.
        case codeInk
    }

    let dark: Bool
    let providerSeeds: ProviderSeedContext
    /// The background tokens are solved against: the worse of the plausible
    /// pane backgrounds (the review solved dark against #323232 and light
    /// against Paper), or the active theme's own base surface.
    let background: NSColor
    /// The code card's approximate fill (label ink mixed into the pane).
    let cardBackground: NSColor
    let key: String
    private let tokens: [Token: NSColor]

    func color(_ t: Token) -> NSColor { tokens[t] ?? .labelColor }
    func swiftUI(_ t: Token) -> Color { Color(nsColor: color(t)) }

    /// How strongly the accent washes a code card: nothing at Calm, faint at Balanced and Vivid.
    static func codeCardWash(_ level: ChatColourLevel) -> CGFloat {
        level == .vivid ? 0.07 : (level == .balanced ? 0.05 : 0)
    }
    /// The code card's fill at a colour level (the neutral card, washed). Code inks are solved against THIS,
    /// so the wash can never take a token below the legibility floor.
    func codeCardFill(_ level: ChatColourLevel) -> NSColor {
        let wash = Self.codeCardWash(level)
        return wash > 0 ? TranscriptContrast.blend(color(.you), over: cardBackground, alpha: wash) : cardBackground
    }

    /// The tint for a sender: a fixed hue per ENGINE (review 14 section 1).
    func agent(named name: String) -> Token {
        switch ProviderIdentityPalette.identity(named: name) {
        case .claude: return .agentClaude
        case .codex: return .agentCodex
        case .gemini: return .agentGemini
        case .antigravity: return .agentAntigravity
        case .copilot: return .agentCopilot
        case .other: return .agentOther
        }
    }

    // MARK: Construction

    static let darkBackground = NSColor(srgbRed: 0x32 / 255, green: 0x32 / 255, blue: 0x32 / 255, alpha: 1)
    static let lightBackground = NSColor(srgbRed: 0xF7 / 255, green: 0xF5 / 255, blue: 0xEF / 255, alpha: 1)

    static func hex(_ s: String) -> NSColor { NSColor(hex: s) ?? .gray }

    /// Everything a palette depends on, as plain values. `current` fills it
    /// from the live app state; tests supply their own.
    struct Inputs {
        var dark: Bool
        var accent: NSColor
        var status: StatusPaletteStyle = .standard
        var theme: LoadedTheme? = nil
        var providerSeeds: ProviderSeedContext = .production
    }

    init(_ inputs: Inputs) {
        dark = inputs.dark
        providerSeeds = inputs.providerSeeds
        let themeBase = inputs.theme?.surfaces.map { Self.hex($0.base) }
        let bg = themeBase ?? (inputs.dark ? Self.darkBackground : Self.lightBackground)
        background = bg
        let isDarkBg = TranscriptContrast.luminance(bg) < 0.18
        let ink = isDarkBg ? NSColor.white : NSColor.black
        cardBackground = TranscriptContrast.blend(ink, over: bg, alpha: 0.10)
        let theme = inputs.theme
        let d = inputs.dark
        func pick(_ dk: String, _ lt: String) -> NSColor { Self.hex(d ? dk : lt) }
        func fit(_ c: NSColor, on b: NSColor? = nil) -> NSColor { legible(c, on: b ?? bg) }

        var t: [Token: NSColor] = [:]
        t[.ink] = TranscriptContrast.blend(ink, over: bg, alpha: 0.85)
        // meta: secondary label on dark; label at 0.62 on light (secondary
        // alone is 3.98:1 on white and fails AA).
        t[.meta] = fit(TranscriptContrast.blend(ink, over: bg, alpha: isDarkBg ? 0.55 : 0.62))
        t[.you] = fit(inputs.accent)
        t[.link] = t[.you]
        let providerTokens: [(Token, ProviderIdentityPalette.Identity)] = [
            (.agentClaude, .claude), (.agentCodex, .codex), (.agentGemini, .gemini),
            (.agentAntigravity, .antigravity), (.agentCopilot, .copilot), (.agentOther, .other),
        ]
        for (token, identity) in providerTokens {
            t[token] = ProviderIdentityPalette.solidSeed(identity, dark: d, context: inputs.providerSeeds).map { fit($0) } ?? t[.meta]
        }
        t[.heading] = t[.you]
        t[.codeInk] = fit(TranscriptContrast.blend(inputs.accent, over: ink, alpha: 0.35))

        // Status: the same palette the rest of the app uses (including the
        // theme's own status colours and the colour-blind Okabe-Ito set),
        // then forced legible against the pane.
        let st: (good: NSColor, bad: NSColor, warn: NSColor, info: NSColor)
        switch inputs.status {
        case .colorBlind:
            st = (Self.hex(DesignTokens.Status.ColorBlind.goodHex), Self.hex(DesignTokens.Status.ColorBlind.badHex),
                  Self.hex(DesignTokens.Status.ColorBlind.warnHex), Self.hex(DesignTokens.Status.ColorBlind.infoHex))
        case .stoplight:
            st = (Self.hex(DesignTokens.Status.Stoplight.goodHex), Self.hex(DesignTokens.Status.Stoplight.badHex),
                  Self.hex(DesignTokens.Status.Stoplight.warnHex), Self.hex(DesignTokens.Status.Stoplight.infoHex))
        case .standard:
            if let s = theme?.status {
                st = (Self.hex(s.good), Self.hex(s.bad), Self.hex(s.warn), Self.hex(s.info))
            } else {
                st = (pick(DesignTokens.Accent.greenHex, "34C759"), pick(DesignTokens.Accent.redHex, "FF3B30"),
                      pick(DesignTokens.Accent.orangeHex, "FF9500"), pick(DesignTokens.Accent.blueHex, "007AFF"))
            }
        }
        t[.good] = fit(st.good); t[.bad] = fit(st.bad)
        t[.warn] = fit(st.warn); t[.info] = fit(st.info)
        t[.diffAdd] = t[.good]; t[.diffDel] = t[.bad]

        // Syntax: the active theme's tokens, else the built-in sets; all
        // solved against the code card, which is the real background.
        let card = cardBackground
        if let s = theme?.syntax {
            t[.synKeyword] = fit(Self.hex(s.keyword), on: card)
            t[.synString] = fit(Self.hex(s.string), on: card)
            t[.synNumber] = fit(Self.hex(s.number), on: card)
            t[.synType] = fit(Self.hex(s.type), on: card)
            t[.synComment] = fit(Self.hex(s.comment), on: card)
        } else {
            t[.synKeyword] = fit(pick("C78FED", "8C33BF"), on: card)
            t[.synString] = fit(pick("8FD47D", "248424"), on: card)
            t[.synNumber] = fit(pick("D9A654", "AA6119"), on: card)
            t[.synType] = fit(pick("66C7C7", "198181"), on: card)
            t[.synComment] = fit(TranscriptContrast.blend(ink, over: card, alpha: 0.55), on: card)
        }

        // Tool families: three hues, from the theme's ANSI blue/yellow/magenta.
        let ansi = theme?.ansi ?? []
        func ansiColor(_ i: Int, _ fallbackDark: String, _ fallbackLight: String) -> NSColor {
            if ansi.count == 16 { return Self.hex(ansi[i]) }
            return pick(fallbackDark, fallbackLight)
        }
        t[.toolLook] = fit(ansiColor(4, "6EA8FE", "2F6FD6"))
        t[.toolChange] = fit(ansiColor(3, "E7C75F", "9A7400"))
        t[.toolAct] = fit(ansiColor(5, "D782FF", "9B3FC9"))
        tokens = t

        key = Self.makeKey(inputs)
    }

    private static func hexOf(_ c: NSColor) -> String {
        let (r, g, b) = TranscriptContrast.rgb(c)
        return String(format: "%02x%02x%02x", Int(r * 255), Int(g * 255), Int(b * 255))
    }

    /// Cheap identity of every input a palette depends on.
    static func makeKey(_ inputs: Inputs) -> String {
        let theme = inputs.theme
        return [inputs.dark ? "d" : "l",
                // A content hash, not just the name: re-importing a same-named theme with
                // different surfaces, status, syntax or ANSI colours must not serve stale tokens.
                theme.map { "\($0.name):\(String(describing: $0).hashValue)" } ?? "-",
                hexOf(inputs.accent), inputs.status.rawValue, inputs.providerSeeds.rawValue].joined(separator: "|")
    }

    // MARK: Live palette

    private static let lock = NSLock()
    nonisolated(unsafe) private static var cache: [String: TranscriptPalette] = [:]

    /// The system-blue accent used when no accent is chosen.
    static func defaultAccent(dark: Bool) -> NSColor { hex(dark ? DesignTokens.Accent.blueHex : "007AFF") }

    static func accent(named name: String, dark: Bool) -> NSColor {
        if let c = AccentChoice(rawValue: name)?.color { return NSColor(c) }
        if let t = ThemeStore.current?.accent, let c = NSColor(hex: t) { return c }
        return defaultAccent(dark: dark)
    }

    /// The live palette for an appearance. Cached by its key, so building a
    /// Style on every body evaluation costs a dictionary lookup.
    static func current(dark: Bool, accentName: String = "system", providerSeeds: ProviderSeedContext = .production) -> TranscriptPalette {
        let inputs = Inputs(dark: dark, accent: accent(named: accentName, dark: dark),
                            status: StatusPalette.style, theme: ThemeStore.current, providerSeeds: providerSeeds)
        let key = makeKey(inputs)
        lock.lock(); defer { lock.unlock() }
        if let hit = cache[key] { return hit }
        let built = TranscriptPalette(inputs)
        if cache.count > 16 { cache.removeAll() }
        cache[key] = built
        return built
    }
}

extension TranscriptPalette: Equatable {
    static func == (l: TranscriptPalette, r: TranscriptPalette) -> Bool { l.key == r.key }
}

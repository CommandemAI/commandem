import AppKit
import DesignTokens
import SwiftUI

// AppTheme is commandem's app-wide theming: an appearance mode (force
// light/dark or follow the system) + an accent color, both applied at the
// window root (.preferredColorScheme / .tint) so they reach every view.
// Theme PRESETS are one-click shortcuts that set the mode + accent + chat
// bubble color together; accessibility presets (high-contrast, color-blind-
// safe accents) live in their own catalog, surfaced in an Accessibility
// section rather than mixed with the aesthetic ones.

enum AppearanceMode: String, CaseIterable {
    case system, light, dark

    var colorScheme: ColorScheme? {
        switch self {
        case .system: return nil
        case .light: return .light
        case .dark: return .dark
        }
    }
    var label: String {
        switch self {
        case .system: return "Auto (System)"
        case .light: return "Light"
        case .dark: return "Dark"
        }
    }
}

// A named accent. "System" means "don't tint -- inherit the macOS accent";
// every other case is an explicit color. The color-blind-safe entries use
// the Okabe-Ito palette (distinguishable across the common CVD types).
enum AccentChoice: String, CaseIterable {
    case system, blue, indigo, purple, pink, red, orange, yellow, green, teal, graphite
    // Okabe-Ito color-blind-safe accents.
    case cbBlue, cbSky, cbGreen, cbVermilion, cbPurple

    var label: String {
        switch self {
        case .system: return "System"
        case .blue: return "Blue"
        case .indigo: return "Indigo"
        case .purple: return "Purple"
        case .pink: return "Pink"
        case .red: return "Red"
        case .orange: return "Orange"
        case .yellow: return "Yellow"
        case .green: return "Green"
        case .teal: return "Teal"
        case .graphite: return "Graphite"
        case .cbBlue: return "CB Blue"
        case .cbSky: return "CB Sky"
        case .cbGreen: return "CB Green"
        case .cbVermilion: return "CB Vermilion"
        case .cbPurple: return "CB Purple"
        }
    }

    // nil = inherit the system accent (no .tint). Every other case reads
    // the generated DesignTokens.Accent (contract/tokens.json, the shared
    // DesignTokens SwiftPM product) rather than a hand-copied hex literal
    // -- see Mission 817 (one shared design-token source for
    // Swift/CSS/Kotlin/C#). DesignTokens exports hex STRINGS only (it has
    // no dependencies, not even SwiftUI), so Color(hex:) is built here.
    // Values are unchanged.
    var color: Color? {
        switch self {
        case .system: return nil
        case .blue: return Color(hex: DesignTokens.Accent.blueHex)
        case .indigo: return Color(hex: DesignTokens.Accent.indigoHex)
        case .purple: return Color(hex: DesignTokens.Accent.purpleHex)
        case .pink: return Color(hex: DesignTokens.Accent.pinkHex)
        case .red: return Color(hex: DesignTokens.Accent.redHex)
        case .orange: return Color(hex: DesignTokens.Accent.orangeHex)
        case .yellow: return Color(hex: DesignTokens.Accent.yellowHex)
        case .green: return Color(hex: DesignTokens.Accent.greenHex)
        case .teal: return Color(hex: DesignTokens.Accent.tealHex)
        case .graphite: return Color(hex: DesignTokens.Accent.graphiteHex)
        case .cbBlue: return Color(hex: DesignTokens.Accent.cbBlueHex)
        case .cbSky: return Color(hex: DesignTokens.Accent.cbSkyHex)
        case .cbGreen: return Color(hex: DesignTokens.Accent.cbGreenHex)
        case .cbVermilion: return Color(hex: DesignTokens.Accent.cbVermilionHex)
        case .cbPurple: return Color(hex: DesignTokens.Accent.cbPurpleHex)
        }
    }
}

// A preset bundles an appearance mode + accent + chat bubble color under a
// name. Selecting one just writes those three prefs (they remain
// independently adjustable afterward).
struct ThemePreset: Identifiable, Hashable {
    let id: String
    let name: String
    let mode: AppearanceMode
    let accent: AccentChoice
    let bubble: String // a ChatAppearancePrefs.bubbleColors value
    let note: String
}

enum ThemeCatalog {
    static let aesthetic: [ThemePreset] = [
        ThemePreset(id: "system", name: "System Default", mode: .system, accent: .system, bubble: "Blue",
                    note: "Follows macOS appearance + the system accent."),
        ThemePreset(id: "midnight", name: "Midnight", mode: .dark, accent: .indigo, bubble: "Indigo",
                    note: "Dark, indigo accent."),
        ThemePreset(id: "forest", name: "Forest", mode: .dark, accent: .green, bubble: "Green",
                    note: "Dark, green accent."),
        ThemePreset(id: "sunset", name: "Sunset", mode: .dark, accent: .orange, bubble: "Orange",
                    note: "Dark, warm orange accent."),
        ThemePreset(id: "rose", name: "Rose", mode: .light, accent: .pink, bubble: "Pink",
                    note: "Light, pink accent."),
        ThemePreset(id: "graphite", name: "Graphite", mode: .system, accent: .graphite, bubble: "Gray",
                    note: "Neutral graphite accent."),
    ]
    // Accessibility presets: maximum-contrast + color-blind-safe accents.
    static let accessibility: [ThemePreset] = [
        ThemePreset(id: "hc-dark", name: "High Contrast (Dark)", mode: .dark, accent: .yellow, bubble: "Orange",
                    note: "Dark with a high-luminance yellow accent."),
        ThemePreset(id: "hc-light", name: "High Contrast (Light)", mode: .light, accent: .cbBlue, bubble: "Blue",
                    note: "Light with a strong blue accent."),
        ThemePreset(id: "cb-deuter", name: "Color-blind: Deuteranopia", mode: .system, accent: .cbBlue, bubble: "Blue",
                    note: "Okabe-Ito blue accent, safe for red-green (deuteranopia)."),
        ThemePreset(id: "cb-protan", name: "Color-blind: Protanopia", mode: .system, accent: .cbSky, bubble: "Teal",
                    note: "Okabe-Ito sky-blue accent, safe for red-green (protanopia)."),
        ThemePreset(id: "cb-tritan", name: "Color-blind: Tritanopia", mode: .system, accent: .cbVermilion, bubble: "Orange",
                    note: "Okabe-Ito vermilion accent, safe for blue-yellow (tritanopia)."),
    ]
    static let all = aesthetic + accessibility
    static func byID(_ id: String) -> ThemePreset? { all.first { $0.id == id } }
}

// ThemePrefs are the @AppStorage keys the whole app reads. The mode + accent
// are the independent knobs; presetID records which preset was last applied
// (for the Settings checkmark). High-contrast/CVD are functional toggles for
// the Accessibility section.
// StatusPalette is the semantic good/bad/warn status colors (check
// pass/fail, monitor up/down, agent done/failed). When the color-blind-safe
// toggle is on it swaps green/red -- which red-green CVD confuses -- for the
// Okabe-Ito blue/vermilion pair, which is distinguishable across CVD types
// (the pass/fail glyphs, checkmark vs xmark, already help too).
// StatusPaletteStyle is the app-wide status-color scheme the user picks in
// Preferences. `standard` is the system green/red/orange/blue; `stoplight` is a
// traffic-light green/yellow/red (some users read it faster); `colorBlind` is
// the Okabe-Ito CVD-safe set. Semantic hues (not backgrounds), so they compose
// with the light/dark AppTheme.
enum StatusPaletteStyle: String, CaseIterable, Identifiable {
    case standard, stoplight, colorBlind
    var id: String { rawValue }
    var label: String {
        switch self {
        case .standard: return "Standard"
        case .stoplight: return "Stoplight (green / yellow / red)"
        case .colorBlind: return "Color-blind safe"
        }
    }
}

enum StatusPalette {
    static let styleKey = "commandem.statusPaletteStyle"
    static let cbSafeKey = "commandem.colorBlindSafe" // legacy bool, migrated below

    // style is the source of truth. The new key wins; absent it, an older
    // install's colorBlindSafe=true maps to .colorBlind so nobody's setting is
    // silently reset.
    static var style: StatusPaletteStyle {
        resolveStyle(privateRequested: PrivateDemoLaunch.requestedInProcess,
                     readString: { TestPrefsOverride.defaults.string(forKey: styleKey) },
                     readBool: { TestPrefsOverride.defaults.bool(forKey: cbSafeKey) })
    }
    static func resolveStyle(privateRequested: Bool, readString: () -> String?, readBool: () -> Bool) -> StatusPaletteStyle {
        if privateRequested { return .colorBlind }
        if let raw = readString(),
           let s = StatusPaletteStyle(rawValue: raw) { return s }
        return readBool() ? .colorBlind : .standard
    }
    // cbSafe stays available for callers that gate CVD-specific behavior
    // (terminal ANSI, the sidebar's yellow) -- now derived from style.
    static var cbSafe: Bool { style == .colorBlind }

    // stoplight/colorBlind read the generated DesignTokens.Status
    // (contract/tokens.json) rather than a hand-copied hex literal --
    // Mission 817, one shared design-token source for Swift/CSS/Kotlin/C#.
    // standard keeps rendering the native system color on purpose (it
    // stays dynamic and Accessibility-responsive, e.g. Increase Contrast);
    // see contract/tokens.json's _notes["status.standard"].
    static var good: Color { color(.good, style: style, theme: ThemeStore.current) }
    static var bad: Color { color(.bad, style: style, theme: ThemeStore.current) }
    static var warn: Color { color(.warn, style: style, theme: ThemeStore.current) }
    static var info: Color { color(.info, style: style, theme: ThemeStore.current) }

    /// Explicit value inputs let native leaves resolve once without reading
    /// preferences per chip. Existing public properties keep their exact policy.
    static func color(_ role: State, style: StatusPaletteStyle, theme: LoadedTheme?) -> Color {
        switch role {
        case .good:
            if style == .standard, let v = theme?.status?.good { return Color(hex: v) }
            switch style {
            case .colorBlind: return Color(hex: DesignTokens.Status.ColorBlind.goodHex)
            case .stoplight: return Color(hex: DesignTokens.Status.Stoplight.goodHex)
            case .standard: return .green
            }
        case .bad:
            if style == .standard, let v = theme?.status?.bad { return Color(hex: v) }
            switch style {
            case .colorBlind: return Color(hex: DesignTokens.Status.ColorBlind.badHex)
            case .stoplight: return Color(hex: DesignTokens.Status.Stoplight.badHex)
            case .standard: return .red
            }
        case .warn:
            if style == .standard, let v = theme?.status?.warn { return Color(hex: v) }
            switch style {
            case .colorBlind: return Color(hex: DesignTokens.Status.ColorBlind.warnHex)
            case .stoplight: return Color(hex: DesignTokens.Status.Stoplight.warnHex)
            case .standard: return .orange
            }
        case .info:
            if style == .standard, let v = theme?.status?.info { return Color(hex: v) }
            switch style {
            case .colorBlind: return Color(hex: DesignTokens.Status.ColorBlind.infoHex)
            case .stoplight: return Color(hex: DesignTokens.Status.Stoplight.infoHex)
            case .standard: return .blue
            }
        case .neutral: return .secondary
        }
    }

    // stateColor maps a semantic status bucket to its palette color, so a
    // caller never re-derives semantics from a raw color (the old
    // `if color == .orange` anti-pattern that silently broke when the palette
    // swapped for color-blind-safe mode).
    enum State { case good, bad, warn, info, neutral }
    static func color(_ s: State) -> Color {
        color(s, style: style, theme: ThemeStore.current)
    }
}

// Motion gates every animation site on the system Reduce Motion accessibility
// setting: under Reduce Motion a site collapses to an instant state change
// (the animation is nil'd), never removed outright. Views could read
// \.accessibilityReduceMotion instead, but a single live query works from any
// context (button styles, onHover closures, scroll helpers) and keeps one
// idiom across the app -- `withAnimation(Motion.animation(.easeOut)) { ... }`
// and `.animation(Motion.animation(x), value:)`.
enum Motion {
    // CACHED (sweep #7): this is a live accessibility-preferences read
    // (CFPreferences under the hood) evaluated at ~27 call sites, several
    // per body eval and hundreds/s during a hover animation. Refreshed
    // from the system notification, so a mid-session toggle still lands.
    nonisolated(unsafe) private static var reducedCache =
        NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
    nonisolated(unsafe) private static var reducedObserver: NSObjectProtocol? = {
        NSWorkspace.shared.notificationCenter.addObserver(
            forName: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification,
            object: nil, queue: .main
        ) { _ in
            reducedCache = NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
        }
    }()

    static var reduced: Bool {
        _ = reducedObserver   // install once, lazily
        return reducedCache
    }
    static func animation(_ a: Animation?) -> Animation? { reduced ? nil : a }
}

// Space / Radius are the app's spacing + corner-radius scale. Views were
// hand-picking padding from ~12 distinct values and radii from ~10; new and
// touched code snaps to these tokens so the rhythm and roundings stay
// consistent. Values match the most common existing choices, so adopting them
// is a no-op visually where the view was already on-scale.
enum Space {
    static let xs: CGFloat = 4
    static let sm: CGFloat = 8
    static let md: CGFloat = 12
    static let lg: CGFloat = 16
    static let xl: CGFloat = 24
}

enum Radius {
    static let sm: CGFloat = 6    // inline chips / bars / small controls
    static let md: CGFloat = 8    // cards / list rows
    static let lg: CGFloat = 12   // sheets / large panels
    static let pill: CGFloat = 999
}

// Typography is the app's small SEMANTIC font scale -- the same rationale as
// Space/Radius: the project NAME label was being hand-picked inline as
// `.callout.weight(.semibold)` / `.callout.bold()` on ~10 row surfaces (fleet,
// git rollup, run monitor, receipts, monitor, activity, agents, health) and as
// `.caption.weight(.semibold)` on the denser home rows. That is one identity
// rendered a dozen slightly-different ways. `projectName` is the ONE token every
// surface that labels a project references, so a future restyle is one edit and
// the fleet reads consistently. `projectNameCompact` is the same identity at the
// caption scale for tight rows (home chat/flow/approval/branch lines) -- one
// family, two densities. Values match the dominant existing choice, so adopting
// them is visually a no-op where the surface was already on-scale.
enum Typography {
    static let projectName = Font.callout.weight(.semibold)
    static let projectNameCompact = Font.caption.weight(.semibold)
    // Compact quota values share one size across the window chips and weekly
    // meter; their labels and the expanded detail rows keep their own scale.
    static let compactQuotaValue = Font.system(size: 10, weight: .semibold).monospacedDigit()
    // The one caption-scale token for small, secondary meta text (hints,
    // field labels, inline status) -- coordinator critique on the Home
    // Command Center (Mission m-72cbcb8e, item 6): the dispatch bar mixed
    // `.caption` and `.caption2` ad hoc with no shared name, which read as
    // an accumulation of similar-but-not-identical styles rather than one
    // considered caption system. `.caption` was already the dominant choice
    // in that family, so this token names the existing choice rather than
    // changing it -- adopting it elsewhere is visually a no-op.
    static let meta = Font.caption
}

// ControlDensityPrefs is the global CONTROL DENSITY: one scale for buttons,
// chips, and click targets (glyph size + padded hit area), ORTHOGONAL to the
// chat text-size zoom (ChatAppearancePrefs) -- density sizes what you CLICK,
// zoom sizes what you READ; chat surfaces compose the two multiplicatively.
// It follows the chromeScale pattern (a bare factor read from UserDefaults,
// kept fresh because the surfaces that use it observe the key via
// @AppStorage), but lives here with Space/Radius because it scales geometry
// on non-chat surfaces too (roadmap chips, sidebar accessories, banners).
//
// "compact" reproduces the pre-pref sizes (within a point); "regular" is the
// comfortable NEW default (owner feedback 2026-08: "buttons are too small");
// "large" is comfort-first. Base dimensions in code are the REGULAR values;
// scaled() maps them to the active density.
enum ControlDensityPrefs {
    static let key = "commandem.controlDensity"
    static let all = ["compact", "regular", "large"]
    static let defaultName = "regular"

    static func label(_ n: String) -> String {
        n.prefix(1).uppercased() + n.dropFirst()
    }

    // Snapshot/test seam: an explicit override outranks the stored pref, so
    // the harness renders all three densities without writing the app's real
    // UserDefaults (which would leak a fixture value into the user's prefs).
    nonisolated(unsafe) static var override: String?

    /// effective validates a stored name (an @AppStorage read) and applies
    /// the harness override. Views that observe the key pass their stored
    /// value through this so the subscription and the override compose.
    static func effective(_ stored: String) -> String {
        if let override { return override }
        return all.contains(stored) ? stored : defaultName
    }

    static var current: String {
        resolveCurrent(privateRequested: PrivateDemoLaunch.requestedInProcess,
                       readStored: { TestPrefsOverride.defaults.string(forKey: key) })
    }
    static func resolveCurrent(privateRequested: Bool, readStored: () -> String?) -> String {
        if privateRequested { return defaultName }
        return effective(readStored() ?? defaultName)
    }

    static func factor(_ n: String) -> CGFloat {
        switch n {
        case "compact": return 0.85
        case "large": return 1.2
        default: return 1.0
        }
    }

    /// scaled maps a REGULAR-density base dimension to a density, rounded to
    /// whole points so hairline layouts stay crisp.
    static func scaled(_ base: CGFloat, for name: String) -> CGFloat {
        (base * factor(name)).rounded()
    }
    static func scaled(_ base: CGFloat) -> CGFloat { scaled(base, for: current) }

    /// controlSize maps density onto AppKit's bordered-control ladder, for
    /// surfaces built from standard bordered buttons (the update banner).
    static func controlSize(_ n: String) -> ControlSize {
        switch n {
        case "compact": return .small
        case "large": return .large
        default: return .regular
        }
    }
}

enum ThemePrefs {
    static let modeKey = "commandem.appearanceMode"
    static let accentKey = "commandem.accent"
    static let presetKey = "commandem.themePreset"
    // Toolbar chrome style override -- "" (the default) means "Follow
    // theme" (ToolbarChromeStyle.resolve falls through to the active
    // theme's own chrome.toolbar_style, then the built-in glass default);
    // "glass"/"underline" pin a style regardless of theme. Lives alongside
    // modeKey/accentKey since it is the same kind of theme-adjacent app
    // preference, resolved the same way (ToolbarChrome.swift).
    static let toolbarStyleKey = "commandem.toolbarStyle"

    static func apply(_ preset: ThemePreset) {
        let d = TestPrefsOverride.defaults
        d.set(preset.mode.rawValue, forKey: modeKey)
        d.set(preset.accent.rawValue, forKey: accentKey)
        d.set(preset.bubble, forKey: ChatAppearancePrefs.colorKey)
        d.set(preset.id, forKey: presetKey)
    }
}

// MissionStatusPalette: the ONE shared source for a Mission/Campaign's
// SCHEDULING status (`now`/`next`/`later`/`done` -- registry.Mission.
// Status) color + document glyph character. Mission m-fed79cd3's audit
// found this ad hoc and mutually inconsistent across five views --
// RoadmapView: now=accent/next=orange; RoadmapBoardView +
// HomeRoadmapSummary: now=warn/next=info; RoadmapLanes: now=info/
// next=warn (the SWAPPED pair); WeekView: now=good vs. secondary;
// SaturatePanel: now=info vs. secondary -- so a Mission's tone changed
// depending only on which pane happened to render it.
//
// Picked mapping (causal): RoadmapLanes' now=info/next=warn already read
// as the best fit for StatusPalette's own documented semantics --
// `info` is "active/live/running" (a Mission being worked on NOW),
// `warn` is "mixed/warning" (close enough to "coming up NEXT" to read as
// a mild, attention-adjacent nudge, and it is what makes `next`
// VISIBLY DISTINCT from the neutral `later` -- the exact bug WeekView's
// own comment names: "both were gray before, which is what made
// adjacent missions indistinguishable"). `done` is the unambiguous
// `good`. This is a SCHEDULING-intent axis, deliberately distinct from
// TrustGlyph below (derived, evidence-based progress) -- the two are
// expected to disagree sometimes and are never rendered as one glyph.
enum MissionStatusPalette {
    static func color(_ status: String) -> Color {
        switch status {
        case "done": return StatusPalette.good
        case "now": return StatusPalette.info
        case "next": return StatusPalette.warn
        default: return .secondary // "later" or an unrecognized value
        }
    }

    /// A one-character glyph for a document-rendered (AttributedString)
    /// Mission row -- SF Symbols cannot appear inside an AttributedString
    /// line, so this is the character equivalent RoadmapView's `openDocText`/
    /// `doneDocText` already drew before this unification (now routed
    /// through here, unchanged in appearance).
    static func glyph(_ status: String) -> String {
        switch status {
        case "done": return "\u{2713}"   // check
        case "now":  return "\u{25CF}"   // filled circle
        case "next": return "\u{25D0}"   // half circle
        default:     return "\u{25CB}"   // open circle (later)
        }
    }
}

// TrustGlyph: the ONE shared, quiet trust-glyph vocabulary for Mission
// m-fed79cd3's derived step/trust track (internal/missionstep.Result,
// docs/design-mission-phase-trust.md). This is DISPLAY-only and
// deliberately a DIFFERENT axis from MissionStatusPalette above: status
// is human scheduling intent, trust is evidence of how far the real work
// actually got (a run, a gate, a landed commit) -- a Mission can be
// `done` by status and still render the hollow "unverified" trust ring,
// which is the exact mismatch this design exists to surface, not hide.
//
// Shape carries the PRIMARY signal (filled = proven good, hollow = no
// proof either way, a ring = a process problem with the evidence itself,
// an X = a real evaluated failure, a dash = "something happened, nothing
// evaluated it", a small dim square = "predates evidence tracking
// entirely", a question mark = nothing is known at all) so it survives
// grayscale/color-blindness; color is the reinforcement, reusing
// StatusPalette's existing good/bad/warn/neutral mapping (and its
// color-blind-safe / stoplight swaps) unchanged.
//
// `legacy` DOES render a glyph -- owner decision 2026-10-21 ("sure add
// the glyphs to legacy missions"), reversing this design's earlier
// coordinator-proposed "no glyph at all" for a done Mission that
// predates this project's own Mission-trailer convention (see
// missionstep.TrustLegacy's doc comment). It gets its OWN shape (`.
// archive`, a small dimmed square, distinct from ungated's dash and
// unverified's open ring) at the LOWEST visual weight of every trust
// state -- it is informational, not a mismatch to flag, so it must never
// read with the same weight as `unverified`'s genuinely-recent mismatch.
enum TrustGlyph {
    enum Shape: Hashable {
        case filledCheck   // verified
        case hollowRing    // unverified (declared done, no evidence)
        // check_passed_unproven shares the card word `unverified` with
        // declared_done but DOES carry a passing check (2026-11-13): a
        // half-filled ring, between the hollow ring and the verified check.
        case halfFill      // check_passed_unproven: passed, no base arm ran
        // verified AND the check is approved: the same seal in the same
        // green with a small extra plus (TrustGlyph.extraMark). Approval
        // never changes the word.
        case approvedCheck
        case amberRing     // integrity_warning
        case xmark         // failed
        case dash          // ungated ("something happened, nothing evaluated it")
        case archive       // legacy ("predates evidence tracking entirely"); lowest weight
        case questionMark  // unknown
    }

    static func forTrust(_ trust: String) -> (shape: Shape, color: Color) {
        switch trust {
        case MissionTrustVocab.verified.rawValue:
            return (.filledCheck, StatusPalette.good)
        case MissionTrustVocab.unverified.rawValue:
            return (.hollowRing, .secondary)
        case MissionTrustVocab.integrityWarning.rawValue:
            return (.amberRing, StatusPalette.warn)
        case MissionTrustVocab.failed.rawValue:
            return (.xmark, StatusPalette.bad)
        case MissionTrustVocab.ungated.rawValue:
            return (.dash, .secondary)
        case MissionTrustVocab.legacy.rawValue:
            // Dimmer than every other case on purpose -- "lowest visual
            // weight of all" per the owner's decision.
            return (.archive, Color.secondary.opacity(0.55))
        default:
            return (.questionMark, .secondary) // unknown, or a future/unrecognized value
        }
    }

    /// The glyph for a step or receipt row: the named state picks the shape
    /// where it says more than the coarse card word does, otherwise the card
    /// word decides exactly as before. Trigger (2026-11-13 audit): a passed
    /// project test with no base arm drew the same filled check as verified,
    /// and after the Go fix it drew declared_done's hollow ring. Neither is
    /// what the evidence says. This is a lookup from Go's state to a mark;
    /// it never decides a state. `state` nil or unrecognised (an older CLI)
    /// falls through to `forTrust`.
    static func forState(_ state: String?, trust: String, approved: Bool = false) -> (shape: Shape, color: Color) {
        switch MissionTrustStateVocab.from(state) {
        case .checkPassedUnproven:
            return (.halfFill, StatusPalette.info)
        case .verified where approved:
            // Go's `check_approved` mark. Same colour family as verified.
            return (.approvedCheck, StatusPalette.good)
        default:
            return forTrust(trust)
        }
    }

    /// SF Symbol name for a plain, static `Image(systemName:)` leaf (the
    /// render-doctrine-approved form for a Roadmap/Receipts row that is a
    /// real SwiftUI view, never a new `.onHover`/`@State`).
    static func systemImage(for shape: Shape) -> String {
        switch shape {
        // The seal means exactly one thing in the app: verified by a check
        // (failed on the unchanged base, passed on the work). Week and
        // Overview used it for weaker evidence until 2026-11-13; they now
        // draw it only for this state.
        case .filledCheck: return "checkmark.seal.fill"
        case .hollowRing: return "circle"
        case .halfFill: return "circle.bottomhalf.filled"
        case .approvedCheck: return "checkmark.seal.fill" // plus extraMark
        case .amberRing: return "exclamationmark.circle"
        case .xmark: return "xmark.circle.fill"
        case .dash: return "minus.circle"
        case .archive: return "archivebox"
        case .questionMark: return "questionmark.circle"
        }
    }

    /// The small second symbol drawn beside the main one, or nil. Only the
    /// approved mark has one: verified and verified-with-an-approved-check
    /// share the seal, and the plus is the whole difference.
    static func extraMark(for shape: Shape) -> String? {
        shape == .approvedCheck ? "plus" : nil
    }

    /// A single Unicode character for a DOCUMENT-rendered row (an
    /// AttributedString run, exactly like RunTimelineDoc's existing
    /// check/xmark glyphs) -- SF Symbols cannot appear inside an
    /// AttributedString.
    static func character(for shape: Shape) -> String {
        switch shape {
        case .filledCheck: return "\u{2713}"   // check
        case .hollowRing: return "\u{25CB}"    // open circle
        case .halfFill: return "\u{25D0}"         // circle, left half filled
        case .approvedCheck: return "\u{2713}\u{207A}" // check with a small superscript plus
        case .amberRing: return "\u{26A0}"     // warning triangle-ish ring
        case .xmark: return "\u{2717}"         // x
        case .dash: return "\u{2012}"          // figure dash (quiet, distinct from a letter)
        case .archive: return "\u{25AB}"       // small white square (quiet, lowest weight)
        case .questionMark: return "\u{003F}"  // ?
        }
    }

    /// A short, plain-language word for the always-visible accessibility
    /// label / caption next to the glyph -- never the raw wire string.
    static func label(for trust: String) -> String {
        switch trust {
        case MissionTrustVocab.verified.rawValue: return "Verified"
        case MissionTrustVocab.unverified.rawValue: return "Unverified"
        case MissionTrustVocab.integrityWarning.rawValue: return "Integrity warning"
        case MissionTrustVocab.failed.rawValue: return "Failed"
        case MissionTrustVocab.ungated.rawValue: return "Ungated"
        case MissionTrustVocab.legacy.rawValue: return "Legacy (predates tracking)"
        default: return "Unknown"
        }
    }

    /// Render cap for a `known_by` line drawn as always-visible text. Go's
    /// text is one sentence today; a read cap is not a render cap.
    static let knownByDisplayCap = 400

    /// The words for a row: Go's `trust_label` as given when the CLI sent
    /// one, else the coarse card word's label. The app never composes its
    /// own name for a state.
    static func label(for trust: String, goLabel: String?) -> String {
        if let goLabel, !goLabel.isEmpty { return goLabel }
        return label(for: trust)
    }

    /// "How it is known" for a hover or secondary line: Go's label and
    /// `known_by` when present, else `fallback` (the older `why` text).
    /// Supporting reasons follow on their own line. Pure, so tests pin it.
    static func hoverText(label: String?, knownBy: String?, fallback: String, reasons: [String]? = nil) -> String {
        var lines: [String] = []
        if let knownBy, !knownBy.isEmpty {
            if let label, !label.isEmpty { lines.append(label) }
            lines.append("How it is known: " + knownBy)
        } else if !fallback.isEmpty {
            lines.append(fallback)
        } else if let label, !label.isEmpty {
            lines.append(label)
        }
        if let reasons, !reasons.isEmpty { lines.append(reasons.joined(separator: "; ")) }
        return lines.joined(separator: "\n")
    }
}

/// TrustGlyphView: the ONE static leaf every real-SwiftUI-row surface
/// (Receipts row, the Roadmap live mission row) renders a trust glyph
/// through -- a plain `Image(systemName:)` + color, no `.onHover`, no new
/// per-row `@State`, per the render-performance doctrine's "a plain,
/// static Image(systemName:) + color" rule for a row that is a real view
/// rather than a document. Every trust value (including `legacy`, per the
/// owner's 2026-10-21 decision) renders something. NEVER used inside a
/// document-rendered pane (Roadmap's open/done lists, Receipts if it is
/// ever converted) -- those draw `TrustGlyph.character(for:)` directly
/// into an `AttributedString` run.
struct TrustGlyphView: View, Equatable {
    let trust: String
    var font: Font = .caption
    /// Go's named state and label (step.trust_state / trust_label, or a
    /// receipt verdict's). Nil on an older CLI: the card word decides.
    var state: String? = nil
    var label: String? = nil
    /// Go's `check_approved`: the verified check was also approved.
    var approved: Bool = false

    static func == (l: TrustGlyphView, r: TrustGlyphView) -> Bool {
        l.trust == r.trust && l.state == r.state && l.label == r.label && l.approved == r.approved
    }

    var body: some View {
        let (shape, color) = TrustGlyph.forState(state, trust: trust, approved: approved)
        HStack(alignment: .top, spacing: 0) {
            Image(systemName: TrustGlyph.systemImage(for: shape)).font(font)
            if let extra = TrustGlyph.extraMark(for: shape) {
                Image(systemName: extra).font(font.weight(.bold)).scaleEffect(0.55, anchor: .topLeading)
            }
        }
        .foregroundStyle(color)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(TrustGlyph.label(for: trust, goLabel: label))
    }
}

extension Color {
    // 6-hex-digit ("RRGGBB") init. Invalid input falls back to gray rather
    // than crashing, so a bad pref can never take the app down.
    init(hex: String) {
        let s = hex.trimmingCharacters(in: CharacterSet(charactersIn: "#"))
        var v: UInt64 = 0
        guard s.count == 6, Scanner(string: s).scanHexInt64(&v) else {
            self = .gray
            return
        }
        self = Color(.sRGB,
                     red: Double((v >> 16) & 0xFF) / 255,
                     green: Double((v >> 8) & 0xFF) / 255,
                     blue: Double(v & 0xFF) / 255)
    }
}

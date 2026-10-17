import AppKit

/// Shared TOOLBAR CHROME style, resolved and drawn in exactly ONE place so
/// the chat-tab strip (ChatTabBarAppKit.swift) and the project toolbar
/// (ProjectTabBarAppKit.swift) can never visually diverge. Owner decision
/// 2026-10-15 (after docs/toolbar-style-mockups.html, mirrored at
/// `~/Library/Application Support/commandem/orchestration/
/// toolbar-style-mockups.html`): "Glass capsule default, underline as the
/// compact option."
///
///   - `.glass`     -- ONE translucent capsule behind the whole strip
///                     (macOS 26/27 "Liquid Glass"; NSGlassEffectView where
///                     available, NSVisualEffectView(.popover) otherwise),
///                     the active item a soft accent-tinted pill floating
///                     inside it. Never a blur/material per tab.
///   - `.underline`  -- flat items, a hairline under the row, a 2pt accent
///                     bar under the active item. Denser, "pro tool" --
///                     Carbon (internal/theme/builtins.go) is the one
///                     built-in theme that defaults to it.
///
/// Mirrors Go's `internal/theme.Chrome`/`ToolbarStyle*` constants
/// (internal/theme/theme.go) by RAW VALUE -- "glass"/"underline" are the
/// wire strings both sides use, so a theme JSON's `chrome.toolbar_style`
/// decodes straight into this enum via `ThemeChrome.toolbarStyle`.
enum ToolbarChromeStyle: String, CaseIterable {
    case glass, underline

    /// The built-in default when nothing else says otherwise -- matches
    /// Go's `ToolbarStyleGlass` / `Chrome.ResolvedToolbarStyle`'s fallback.
    static let defaultStyle: ToolbarChromeStyle = .glass

    /// The PURE resolution core (no UserDefaults/ThemeStore reads), so it's
    /// directly unit-testable: `prefRaw` is the user's override from
    /// `ThemePrefs.toolbarStyleKey` ("" = Follow theme, else a style name);
    /// `themeChromeStyle` is the active theme's own `chrome.toolbar_style`
    /// (nil when no theme is active, or an old/imported theme never set
    /// it). An unrecognized value at EITHER layer degrades to
    /// `.defaultStyle` -- this never errors or blocks a render path, the
    /// same "a hand-edited value degrades rather than hard-fails" doctrine
    /// `recall_scope`'s precedence chain uses.
    ///
    /// Precedence: explicit per-user override > the active theme's own
    /// style > the built-in default.
    static func resolve(prefRaw: String, themeChromeStyle: String?) -> ToolbarChromeStyle {
        if let pref = ToolbarChromeStyle(rawValue: prefRaw) { return pref }
        if let raw = themeChromeStyle, let fromTheme = ToolbarChromeStyle(rawValue: raw) { return fromTheme }
        return defaultStyle
    }

    /// Convenience over the live stores -- the one call every chip bar
    /// makes. Kept separate from `resolve` so a test can exercise the pure
    /// precedence logic without touching `ThemeStore`'s process-global state.
    static func current(prefRaw: String) -> ToolbarChromeStyle {
        resolve(prefRaw: prefRaw, themeChromeStyle: ThemeStore.current?.chrome?.toolbarStyle)
    }

    var label: String {
        switch self {
        case .glass: return "Glass capsule"
        case .underline: return "Underline (compact)"
        }
    }
}

/// The strip's own ground truth for "dark or light," computed explicitly
/// rather than read off an AppKit view's inherited `effectiveAppearance`
/// (see `ToolbarGlassTrackView.update`'s doc comment for why that
/// inheritance is NOT trustworthy here). Mirrors `TerminalPane.isDark`'s
/// precedence exactly -- the active imported theme wins when one is set,
/// else the AppearanceMode preference, else the real system appearance --
/// extended with the theme check so an imported/active full-palette theme's
/// OWN appearance (which AppearanceMode does not know about) still wins.
enum ToolbarChromeAppearance {
    static func isDark(appearanceModeRaw: String) -> Bool {
        if let theme = ThemeStore.current { return theme.isDark }
        switch AppearanceMode(rawValue: appearanceModeRaw) {
        case .dark: return true
        case .light: return false
        default: return NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        }
    }
}

/// The Settings picker's raw tag space is one wider than `ToolbarChromeStyle`
/// itself (it also needs "Follow theme" = ""), so the Picker binds directly
/// to the `@AppStorage(ThemePrefs.toolbarStyleKey)` raw string rather than
/// to this enum -- this type exists only to centralize the three labels/tags
/// the Settings row and any future picker should use, so they can't drift.
enum ToolbarStylePrefOption: String, CaseIterable, Identifiable {
    case followTheme = ""
    case glass, underline
    var id: String { rawValue }
    var label: String {
        switch self {
        case .followTheme: return "Follow theme"
        case .glass: return ToolbarChromeStyle.glass.label
        case .underline: return ToolbarChromeStyle.underline.label
        }
    }
}

/// Per-chip drawing decisions, shared by `ChatTabChipView` and
/// `ProjectGroupChipView` so the two chip types render identically for a
/// given style. Pure value math -- no view/layer mutation here -- so both
/// chip classes just assign the returned colors once (on build/rebuild,
/// never per frame).
enum ToolbarChromeChip {
    /// `.glass` tints ONLY the selected chip (an accent pill floating
    /// inside the shared capsule); `.underline` never paints a chip
    /// background -- flat items, selection reads via text weight/color and
    /// the bottom accent bar instead.
    static func fill(selected: Bool, style: ToolbarChromeStyle, accent: NSColor) -> NSColor {
        guard style == .glass else { return .clear }
        return selected ? accent.withAlphaComponent(0.20) : .clear
    }

    /// `.glass` rings the selected chip with a faint accent border (the
    /// mockup's `inset 0 0 0 1px` on the active pill); `.underline` has no
    /// per-chip border at all (the hairline + accent bar carry the style).
    static func border(selected: Bool, style: ToolbarChromeStyle, accent: NSColor) -> NSColor? {
        guard style == .glass, selected else { return nil }
        return accent.withAlphaComponent(0.35)
    }
}

/// The ONE translucent capsule behind an entire `.glass`-style strip --
/// never per-tab. Uses the real system glass effect (`NSGlassEffectView`,
/// macOS 26+) when available, falling back to `NSVisualEffectView(material:
/// .popover)` on earlier macOS so the strip still reads as "elevated chrome"
/// rather than losing the background entirely. Reconfigured on a STYLE or
/// BOUNDS change only (`layoutTrack`, called from the bar's own `layout()`,
/// mirroring the existing raw-frame-math drop-indicator views) -- never per
/// frame, per the render-performance doctrine.
final class ToolbarGlassTrackView: NSView {
    private var glassView: NSView?
    private var legacyEffectView: NSVisualEffectView?
    // The documented way to put reliably-colored content INSIDE the glass
    // effect (NSGlassEffectView.contentView: "the glass effect view ONLY
    // GUARANTEES the contentView will be placed inside the glass effect").
    // `tintColor` alone measured unreliable (see `update`'s doc comment) --
    // a plain layer-backed view here supplies theme-colored content to the
    // effect. Its composed appearance is qualified by the owned-window
    // rendering instrument; off-screen pixels alone cannot prove it.
    private var glassContentBacking: NSView?

    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        if #available(macOS 26, *) {
            let g = NSGlassEffectView()
            g.style = .regular
            g.translatesAutoresizingMaskIntoConstraints = true
            let backing = NSView()
            backing.wantsLayer = true
            backing.translatesAutoresizingMaskIntoConstraints = true
            g.contentView = backing
            glassContentBacking = backing
            addSubview(g)
            glassView = g
        } else {
            let v = NSVisualEffectView()
            v.material = .popover
            v.blendingMode = .withinWindow
            v.state = .active
            v.wantsLayer = true
            v.translatesAutoresizingMaskIntoConstraints = true
            addSubview(v)
            legacyEffectView = v
        }
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    /// Tints the glass toward the theme's own dark/light ground, THEN a
    /// faint accent wash on top -- mirrors the mockup's own
    /// `rgba(36,42,59,.55)` / `rgba(255,255,255,.55)` capsule fills
    /// (toolbar-style-mockups.html), which is why it reads correctly
    /// regardless of what the glass material's own default disposition
    /// would otherwise pick. This is DELIBERATE, not decorative: a real
    /// `NSGlassEffectView`/`NSVisualEffectView` material resolves against
    /// NSView.effectiveAppearance, which a SwiftUI-only
    /// `.preferredColorScheme` on an ancestor does NOT retarget (the same
    /// gap `IsolatedHost.swift`'s `colorScheme` bridge documents and
    /// exists to close) -- an off-screen or newly-materialized window can
    /// resolve a "regular" glass style light-biased even under a dark
    /// theme. Explicitly bridging the appearance closes that gap for the
    /// legacy NSVisualEffectView fallback; MEASURED FINDING (2026-10-15,
    /// off-screen snapshot harness): `NSGlassEffectView.tintColor` ALONE
    /// did not reliably darken the `.regular` style's base material even
    /// with the appearance bridged and a strong (0.55-alpha) tint -- the
    /// capsule still rendered light. The additional layer-backed content
    /// supplies theme-colored pixels inside the effect instead of relying
    /// only on tintColor. That historical negative does not establish the
    /// outcome of this backing change; composed-window sample pixels are
    /// required to qualify the resulting capsule and its bounds.
    /// `tintColor` is still set too (belt-and-suspenders -- it may yet
    /// contribute a highlight/specular shift the content backing doesn't).
    func update(accent: NSColor, dark: Bool) {
        appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        let ground = (dark ? NSColor.black : NSColor.white).withAlphaComponent(0.55)
        let tint = ground.blended(withFraction: 0.18, of: accent.withAlphaComponent(1)) ?? ground
        if #available(macOS 26, *), let g = glassView as? NSGlassEffectView {
            g.tintColor = tint
            glassContentBacking?.layer?.backgroundColor = tint.withAlphaComponent(0.6).cgColor
        } else if let v = legacyEffectView {
            v.appearance = appearance
            v.layer?.backgroundColor = tint.withAlphaComponent(0.4).cgColor
        }
    }

    /// Sizes the track to the bar's own bounds and re-derives the capsule
    /// corner radius from the bar's height -- called from the bar's
    /// `layout()` override, the same raw-frame-math discipline the drop
    /// indicators already use (no Auto Layout churn on every rebuild).
    func layoutTrack(in bounds: NSRect) {
        frame = bounds
        let inner = self.bounds
        if #available(macOS 26, *), let g = glassView as? NSGlassEffectView {
            g.frame = inner
            g.cornerRadius = inner.height / 2
            glassContentBacking?.frame = inner
        } else if let v = legacyEffectView {
            v.frame = inner
            v.layer?.cornerCurve = .continuous
            v.layer?.cornerRadius = inner.height / 2
            v.layer?.masksToBounds = true
        }
    }
}

/// The `.underline` style's single hairline under the WHOLE row (never
/// per-tab) -- a 1pt separator-colored line pinned to the bar's bottom edge.
/// Raw frame math from `layout()`, matching `ToolbarGlassTrackView`.
final class ToolbarHairlineView: NSView {
    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        layer?.backgroundColor = NSColor.separatorColor.withAlphaComponent(0.6).cgColor
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    func layoutHairline(in bounds: NSRect) {
        frame = NSRect(x: 0, y: 0, width: bounds.width, height: 1)
    }
}

/// The `.underline` style's 2pt accent bar under the ACTIVE chip only
/// (the mockup's `.it.on::after`). Owned by each chip (not the bar), since
/// it is per-tab by design -- the one piece of per-tab styling underline
/// has, unlike glass's shared capsule.
final class ToolbarUnderlineAccentBar: NSView {
    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        layer?.cornerRadius = 1
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    func update(accent: NSColor) {
        layer?.backgroundColor = accent.cgColor
    }
}

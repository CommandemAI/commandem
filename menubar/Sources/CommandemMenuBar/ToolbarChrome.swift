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
    /// Glass geometry: the selected pill must be CONCENTRIC with the capsule
    /// track. Equal inset on all four sides and corner radius = chip height / 2
    /// keep the gap uniform around the end caps (a small-radius rectangle in a
    /// capsule looked jammed against the round ends). Both strips take these
    /// from here so they cannot diverge.
    static let glassInset: CGFloat = 3

    static func edgeInsets(style: ToolbarChromeStyle) -> NSEdgeInsets {
        style == .glass
            ? NSEdgeInsets(top: glassInset, left: glassInset, bottom: glassInset, right: glassInset)
            : NSEdgeInsets(top: 0, left: 0, bottom: 0, right: 0)
    }

    /// Glass chips are full pills; underline chips keep the small radius.
    static func cornerRadius(style: ToolbarChromeStyle, height: CGFloat) -> CGFloat {
        style == .glass ? height / 2 : Radius.sm
    }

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

// One neutral palette for toolbars and the composer; accents belong to
// selection and focus. Native colors resolve under the explicit appearance.
struct ChromeAccessibility: Equatable {
    var reduceTransparency: Bool
    var increaseContrast: Bool

    func union(_ other: Self) -> Self {
        Self(reduceTransparency: reduceTransparency || other.reduceTransparency,
             increaseContrast: increaseContrast || other.increaseContrast)
    }
}

struct ChromePaint: Equatable {
    let appearanceName: NSAppearance.Name
    let ground: NSColor
    let border: NSColor
    let borderWidth: CGFloat
    let opaque: Bool
}

@MainActor
enum ChromePalette {
    // Theme is an explicit input so tests can qualify nil-theme/default and
    // authored surfaces without reading the owner's store or preferences.
    static func resolve(theme: LoadedTheme?, dark: Bool,
                        accessibility: ChromeAccessibility) -> ChromePaint {
        let name: NSAppearance.Name
        if accessibility.increaseContrast {
            name = dark ? .accessibilityHighContrastDarkAqua : .accessibilityHighContrastAqua
        } else {
            name = dark ? .darkAqua : .aqua
        }
        let resolvedAppearance = NSAppearance(named: name)!
        let themeGround = theme.flatMap { palette -> NSColor? in
            palette.surfaces.flatMap { NSColor(hex: $0.surface) }
                ?? NSColor(hex: palette.background)
        }
        let themeForeground = theme.flatMap { NSColor(hex: $0.foreground) }
        var ground = NSColor.clear
        var border = NSColor.clear
        resolvedAppearance.performAsCurrentDrawingAppearance {
            // Convert dynamic native colors while the intended appearance is
            // current. Stored layer colors must not depend on ambient Aqua.
            let nativeGround = themeGround ?? .controlBackgroundColor
            ground = nativeGround.usingColorSpace(.sRGB) ?? nativeGround
            let nativeBorder = themeForeground ?? NSColor.separatorColor
            let concreteBorder = nativeBorder.usingColorSpace(.sRGB) ?? nativeBorder
            border = concreteBorder.withAlphaComponent(
                accessibility.increaseContrast ? 0.70 : 0.22)
        }
        return ChromePaint(appearanceName: name, ground: ground, border: border,
                           borderWidth: accessibility.increaseContrast ? 1.5 : 1,
                           // Authored palettes own their ground; native material mixing would
                           // change the selected surface color. Default chrome keeps glass.
                           opaque: accessibility.reduceTransparency || themeGround != nil)
    }
}

final class ToolbarGlassTrackView: NSView {
    private var glassView: NSView?
    private var legacyEffectView: NSVisualEffectView?
    private var glassContentBacking: NSView?
    private var accessibilityObserver: NSObjectProtocol?
    private let accessibilityCenter: NotificationCenter
    private var systemAccessibility: ChromeAccessibility
    private var requestedAccessibility: ChromeAccessibility?
    private var lastDark = false
    private var hasInputs = false
    private var lastPaint: ChromePaint?
    private struct Inputs: Equatable {
        let theme: LoadedTheme?
        let dark: Bool
        let accessibility: ChromeAccessibility
    }
    private var lastInputs: Inputs?
    private var requestedCornerRadius: CGFloat?

    override init(frame: NSRect) {
        let workspace = NSWorkspace.shared
        accessibilityCenter = workspace.notificationCenter
        systemAccessibility = ChromeAccessibility(
            reduceTransparency: workspace.accessibilityDisplayShouldReduceTransparency,
            increaseContrast: workspace.accessibilityDisplayShouldIncreaseContrast)
        super.init(frame: frame)
        wantsLayer = true
        layer?.cornerCurve = .continuous
        if #available(macOS 26, *) {
            let glass = NSGlassEffectView()
            glass.style = .regular
            glass.translatesAutoresizingMaskIntoConstraints = true
            let backing = NSView()
            backing.wantsLayer = true
            backing.translatesAutoresizingMaskIntoConstraints = true
            glass.contentView = backing
            glassContentBacking = backing
            addSubview(glass)
            glassView = glass
        } else {
            let effect = NSVisualEffectView()
            effect.material = .popover
            effect.blendingMode = .withinWindow
            effect.state = .active
            effect.wantsLayer = true
            effect.translatesAutoresizingMaskIntoConstraints = true
            addSubview(effect)
            legacyEffectView = effect
        }
        accessibilityObserver = accessibilityCenter.addObserver(
            forName: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification,
            object: nil, queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.refreshAccessibility() }
        }
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    deinit {
        if let accessibilityObserver {
            accessibilityCenter.removeObserver(accessibilityObserver)
        }
    }

    // Decorative background only: preserve editor/tab hit-testing and focus.
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    func update(accent: NSColor, dark: Bool) {
        update(accent: accent, dark: dark, accessibility: nil)
    }

    func update(accent: NSColor, dark: Bool, accessibility: ChromeAccessibility?) {
        // Accent is kept for source/API compatibility; neutral track paint
        // intentionally does not derive any color from it.
        lastDark = dark
        requestedAccessibility = accessibility
        hasInputs = true
        applyResolvedPaint()
    }

    private func refreshAccessibility() {
        let workspace = NSWorkspace.shared
        systemAccessibility = ChromeAccessibility(
            reduceTransparency: workspace.accessibilityDisplayShouldReduceTransparency,
            increaseContrast: workspace.accessibilityDisplayShouldIncreaseContrast)
        if hasInputs { applyResolvedPaint() }
    }

    private func applyResolvedPaint() {
        let accessibility = systemAccessibility.union(requestedAccessibility
            ?? ChromeAccessibility(reduceTransparency: false, increaseContrast: false))
        let inputs = Inputs(theme: ThemeStore.current, dark: lastDark, accessibility: accessibility)
        guard inputs != lastInputs else { return }
        lastInputs = inputs
        let paint = ChromePalette.resolve(theme: inputs.theme, dark: lastDark,
                                          accessibility: accessibility)
        guard paint != lastPaint else { return }
        lastPaint = paint
        appearance = NSAppearance(named: paint.appearanceName)
        layer?.borderColor = paint.border.cgColor
        layer?.borderWidth = paint.borderWidth
        // A real opaque fallback: hide the material, paint the root itself.
        layer?.backgroundColor = (paint.opaque ? paint.ground : .clear).cgColor
        glassView?.isHidden = paint.opaque
        legacyEffectView?.isHidden = paint.opaque
        if #available(macOS 26, *), let glass = glassView as? NSGlassEffectView {
            glass.appearance = appearance
            glass.tintColor = paint.ground.withAlphaComponent(0.55)
            glassContentBacking?.layer?.backgroundColor =
                paint.ground.withAlphaComponent(0.60).cgColor
        } else if let effect = legacyEffectView {
            effect.appearance = appearance
            effect.layer?.backgroundColor = paint.ground.withAlphaComponent(0.40).cgColor
        }
    }

    // Composer wrapper uses this without assigning SwiftUI-owned frame/origin.
    func setCornerRadius(_ radius: CGFloat?) {
        guard requestedCornerRadius != radius else { return }
        requestedCornerRadius = radius
        needsLayout = true
    }

    // Existing external toolbar frame API. nil retains the original capsule.
    func layoutTrack(in bounds: NSRect, cornerRadius: CGFloat? = nil) {
        if frame != bounds {
            frame = bounds
            needsLayout = true
        }
        setCornerRadius(cornerRadius)
    }

    override func layout() {
        super.layout()
        let maximum = max(0, min(bounds.width, bounds.height) / 2)
        let radius = min(maximum, max(0, requestedCornerRadius ?? bounds.height / 2))
        layer?.cornerRadius = radius
        if #available(macOS 26, *), let glass = glassView as? NSGlassEffectView {
            glass.frame = bounds
            glass.cornerRadius = radius
            glassContentBacking?.frame = glass.bounds
        } else if let effect = legacyEffectView {
            effect.frame = bounds
            effect.layer?.cornerCurve = .continuous
            effect.layer?.cornerRadius = radius
            effect.layer?.masksToBounds = true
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
        applyColor()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    /// A layer color is a fixed CGColor: set once it keeps the shade of the appearance it was
    /// resolved under. Re-resolve against this view's own appearance whenever that changes.
    private func applyColor() {
        effectiveAppearance.performAsCurrentDrawingAppearance {
            layer?.backgroundColor = NSColor.separatorColor.withAlphaComponent(0.6).cgColor
        }
    }
    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        applyColor()
    }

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

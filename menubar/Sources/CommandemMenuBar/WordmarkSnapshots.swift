#if DEBUG
import AppKit
import SwiftUI

enum WordmarkSnapshotCatalog {
    static var names: [String] {
        var names: [String] = []
        for look in ["conversation", "page", "console"] {
            for theme in ["light", "dark"] {
                for level in ["vivid", "off"] { names.append("wordmark-\(look)-\(theme)-\(level).png") }
            }
        }
        for theme in ["light", "dark"] {
            for level in ["vivid", "off"] { names.append("wordmark-imported-\(theme)-\(level).png") }
            names.append("wordmark-imported-marginal-\(theme)-off.png")
        }
        return names
    }
}

extension Snapshot {
    /// Synthetic component typography only, never an assembled titlebar or About.
    static func renderWordmarkSamples(into dir: String) {
        let priorTheme = ThemeStore.verificationOverride, priorPrefs = TestPrefsOverride.active
        defer { ThemeStore.verificationOverride = priorTheme; TestPrefsOverride.active = priorPrefs }
        for preset in [ChatStylePreset.conversation, .page, .console] {
            for dark in [false, true] { for level in [ChatColourLevel.vivid, .off] {
                wordmarkShot("wordmark-\(preset.rawValue)-\(dark ? "dark" : "light")-\(level.rawValue)",
                    into: dir, preset: preset, level: level, dark: dark, imported: false, marginal: false)
            } }
        }
        for dark in [false, true] {
            for level in [ChatColourLevel.vivid, .off] {
                wordmarkShot("wordmark-imported-\(dark ? "dark" : "light")-\(level.rawValue)",
                    into: dir, preset: .conversation, level: level, dark: dark, imported: true, marginal: false)
            }
            wordmarkShot("wordmark-imported-marginal-\(dark ? "dark" : "light")-off", into: dir,
                preset: .conversation, level: .off, dark: dark, imported: true, marginal: true)
        }
    }
    private static func wordmarkShot(_ name: String, into dir: String, preset: ChatStylePreset,
                                     level: ChatColourLevel, dark: Bool, imported: Bool, marginal: Bool) {
        let suite = "wordmark-snapshot-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { return }
        let priorTheme = ThemeStore.verificationOverride, priorPrefs = TestPrefsOverride.active
        defer {
            ThemeStore.verificationOverride = priorTheme; TestPrefsOverride.active = priorPrefs
            defaults.removePersistentDomain(forName: suite)
        }
        preset.apply(to: defaults)
        defaults.set(level.rawValue, forKey: TranscriptLookPrefs.colourKey)
        defaults.set("system", forKey: ThemePrefs.accentKey)
        TestPrefsOverride.active = defaults
        let plain = TranscriptPalette(.init(dark: dark, accent: TranscriptPalette.defaultAccent(dark: dark), status: .standard, theme: nil))
        func hex(_ c: NSColor) -> String {
            let rgb = TranscriptContrast.rgb(c)
            return String(format: "#%02X%02X%02X", Int((rgb.r * 255).rounded()), Int((rgb.g * 255).rounded()), Int((rgb.b * 255).rounded()))
        }
        // Explicit owned theme override prevents a real imported theme from
        // entering this fixture. Default pairs derive from actual plain palette.
        let ground = imported ? (dark ? "#182029" : "#f4eee5") : hex(plain.background)
        let foreground = marginal ? "#777777" : imported ? (dark ? "#f1d5bf" : "#254b38") : hex(plain.color(.ink))
        let accent = imported ? (dark ? "#8edacf" : "#1b5965") : hex(plain.color(.heading))
        let syntax = SyntaxColors(comment: foreground, string: foreground, keyword: foreground,
            number: foreground, function: foreground, type: foreground, variable: foreground, constant: foreground)
        let theme = LoadedTheme(name: "Owned wordmark fixture", appearance: dark ? "dark" : "light",
            background: ground, foreground: foreground, accent: accent, editorBackground: ground,
            editorForeground: foreground, terminalBackground: ground, terminalForeground: foreground,
            ansi: Array(repeating: foreground, count: 16), status: nil, syntax: syntax,
            surfaces: ThemeSurfaces(base: ground, surface: ground, elevated: ground, sidebar: ground, inset: ground), chrome: nil)
        ThemeStore.verificationOverride = theme
        let palette = TranscriptPalette(.init(dark: dark, accent: .systemPink, status: .standard, theme: theme))
        shot(name, into: dir, size: CGSize(width: 720, height: 280)) {
            VStack(alignment: .leading, spacing: 14) {
                Text("Owned typography · \(preset.name) · \(level.rawValue.capitalized) · \(marginal ? "marginal imported primary" : imported ? "imported fixture" : "plain palette fixture")").font(.caption)
                CommandemWordmark().font(.headline)
                CommandemWordmark(prefix: "Welcome to ").font(.title2.weight(.bold))
                CommandemWordmark().font(.title.weight(.bold))
                if marginal {
                    // A custom family can lack distinct Black/Bold faces.
                    // Inspect this real inherited-font case; no universal claim.
                    CommandemWordmark().font(.custom("Menlo", size: 26).weight(.bold))
                }
            }
            .padding(24).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
            .fontDesign(preset == .console ? .monospaced : .default)
            .environment(\.transcriptLook, chatLook(for: preset, colour: level))
            .environment(\.transcriptPalette, palette)
            .defaultAppStorage(defaults)
            .foregroundColor(Color(nsColor: palette.color(.ink)))
            .background(Color(nsColor: palette.background))
            .preferredColorScheme(dark ? .dark : .light)
        }
    }
}
#endif

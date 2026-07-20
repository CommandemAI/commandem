import SwiftUI

// The active FULL-PALETTE theme, imported from a VS Code theme via
// `commandem theme import`. The Go side stores themes/<slug>.json + a .active
// marker under the support dir; this reads the active one directly (no
// subprocess, so no first-paint flash) and exposes its colors to the terminal,
// editor, accent, and syntax surfaces. Nil = no theme active -> the preset
// appearance/accent system applies unchanged.

struct LoadedTheme: Decodable, Equatable {
    let name: String
    let appearance: String        // "dark" | "light"
    let background: String
    let foreground: String
    let accent: String
    let editorBackground: String
    let editorForeground: String
    let terminalBackground: String
    let terminalForeground: String
    let ansi: [String]            // 16 hex colors, xterm order
    let syntax: SyntaxColors

    enum CodingKeys: String, CodingKey {
        case name, appearance, background, foreground, accent, ansi, syntax
        case editorBackground = "editor_background"
        case editorForeground = "editor_foreground"
        case terminalBackground = "terminal_background"
        case terminalForeground = "terminal_foreground"
    }

    var isDark: Bool { appearance != "light" }
}

struct SyntaxColors: Decodable, Equatable {
    let comment, string, keyword, number, function, type, variable, constant: String
}

enum ThemeStore {
    // Loaded once at launch (the CLI says "relaunch to apply"); a menu action
    // can call reload() to re-read without a full relaunch.
    private(set) static var active: LoadedTheme? = load()

    static var supportDir: URL {
        (FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSHomeDirectory() + "/Library/Application Support"))
            .appendingPathComponent("commandem")
    }

    @discardableResult
    static func reload() -> LoadedTheme? {
        active = load()
        return active
    }

    private static func load() -> LoadedTheme? {
        let themes = supportDir.appendingPathComponent("themes")
        guard let slug = try? String(contentsOf: themes.appendingPathComponent(".active"), encoding: .utf8)
            .trimmingCharacters(in: .whitespacesAndNewlines), !slug.isEmpty,
              let data = try? Data(contentsOf: themes.appendingPathComponent(slug + ".json")),
              let t = try? JSONDecoder().decode(LoadedTheme.self, from: data),
              t.ansi.count == 16
        else { return nil }
        return t
    }
}

extension NSColor {
    /// Parse a #rrggbb / #rgb / #rrggbbaa hex string into an sRGB NSColor.
    convenience init?(hex: String) {
        var s = hex.trimmingCharacters(in: .whitespaces)
        if s.hasPrefix("#") { s.removeFirst() }
        if s.count == 3 { s = s.map { "\($0)\($0)" }.joined() }
        guard s.count == 6 || s.count == 8, let v = UInt64(s.prefix(6), radix: 16) else { return nil }
        self.init(srgbRed: CGFloat((v >> 16) & 0xff) / 255,
                  green: CGFloat((v >> 8) & 0xff) / 255,
                  blue: CGFloat(v & 0xff) / 255, alpha: 1)
    }
}

import SwiftUI
import AppKit
import UniformTypeIdentifiers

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
    let status: ThemeStatusColors?
    let syntax: SyntaxColors
    let surfaces: ThemeSurfaces?  // optional: old theme files predate it

    enum CodingKeys: String, CodingKey {
        case name, appearance, background, foreground, accent, ansi, status, syntax, surfaces
        case editorBackground = "editor_background"
        case editorForeground = "editor_foreground"
        case terminalBackground = "terminal_background"
        case terminalForeground = "terminal_foreground"
    }

    var isDark: Bool { appearance != "light" }
}

struct ThemeStatusColors: Decodable, Equatable {
    let good, warn, bad, info: String
}

struct SyntaxColors: Decodable, Equatable {
    let comment, string, keyword, number, function, type, variable, constant: String
}

struct ThemeSurfaces: Decodable, Equatable {
    let base, surface, elevated, sidebar, inset: String
}

// Surface is the theme-aware chrome background role a call site renders through.
// `.color` is nil when no theme is active (or an old theme lacks surfaces), so
// the caller falls back to its original material/color -- the no-theme look is
// unchanged and each site migrates independently + safely.
enum Surface {
    case base, surface, elevated, sidebar, inset
    var color: Color? {
        guard let s = ThemeStore.current?.surfaces else { return nil }
        switch self {
        case .base:     return Color(hex: s.base)
        case .surface:  return Color(hex: s.surface)
        case .elevated: return Color(hex: s.elevated)
        case .sidebar:  return Color(hex: s.sidebar)
        case .inset:    return Color(hex: s.inset)
        }
    }
}

extension View {
    /// Theme surface background with a fallback to the site's original style
    /// (a Material or Color) when no theme is active. The safe migration seam.
    @ViewBuilder
    func themedSurface<F: ShapeStyle>(_ role: Surface, fallback: F) -> some View {
        if let c = role.color { background(c) } else { background(fallback) }
    }

    /// Shape variant, for sites that fill a RoundedRectangle/Capsule.
    @ViewBuilder
    func themedSurface<F: ShapeStyle, S: Shape>(_ role: Surface, fallback: F, in shape: S) -> some View {
        if let c = role.color { background(c, in: shape) } else { background(fallback, in: shape) }
    }

    /// Apply an imported theme's primary foreground at a rendering root. Child
    /// semantic styles such as .secondary still override it locally.
    @ViewBuilder
    func themedForeground() -> some View {
        if let theme = ThemeStore.current {
            foregroundStyle(Color(hex: theme.foreground))
        } else {
            self
        }
    }
}

enum ThemeStore {
    // Loaded at launch; the picker calls the mutators below to re-read + bump
    // the generation counter for a LIVE reload (no relaunch).
    private(set) static var active: LoadedTheme? = load()

    // Snapshot/test seam. Production always reads the on-disk active theme;
    // visual verification can inject a parsed palette without changing the
    // user's selection or support files.
    nonisolated(unsafe) static var verificationOverride: LoadedTheme?
    static var current: LoadedTheme? { verificationOverride ?? active }

    // Bumped on every theme change. Theme-dependent views read it via
    // @AppStorage so a change re-renders them (terminal/editor re-apply,
    // the app root re-derives accent + colorScheme).
    static let generationKey = "commandem.themeGeneration"

    static var supportDir: URL {
        // COMMANDEM_SUPPORT_DIR redirects ALL app-side support state. Exists
        // for the soak harness (LiveSoak): a soak instance runs BESIDE the
        // live app, and its verdict reads render_storms.log -- shared state
        // would let the live app's lines fail (or mask) a soak, and soak
        // writes would pollute real app state. Not a user-facing knob.
        if let o = ProcessInfo.processInfo.commandemEnv("SUPPORT_DIR"), !o.isEmpty {
            return URL(fileURLWithPath: (o as NSString).expandingTildeInPath, isDirectory: true)
        }
        return (FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSHomeDirectory() + "/Library/Application Support"))
            .appendingPathComponent("commandem")
    }

    @discardableResult
    static func reload() -> LoadedTheme? {
        active = load()
        return active
    }

    private static func bump() {
        let d = UserDefaults.standard
        d.set(d.integer(forKey: generationKey) + 1, forKey: generationKey)
    }

    // --- picker actions (shell the CLI, then reload + bump for live apply) ---

    struct Choice: Identifiable, Equatable {
        let id: String
        let name: String
        let appearance: String
        let accent: String
        let source: String
        var isBuiltin: Bool { source == "commandem:builtin" }
    }
    struct Installed {
        let names: [String]
        let choices: [Choice]
        let active: String
    }

    static func installed(commandemPath: String?) async -> Installed {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "ls", "--json"])
        guard r.ok, let d = r.output.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: d) as? [String: Any]
        else { return Installed(names: [], choices: [], active: "") }
        let names = (obj["themes"] as? [String]) ?? []
        let choices = ((obj["items"] as? [[String: Any]]) ?? []).compactMap { item -> Choice? in
            guard let id = item["id"] as? String, let name = item["name"] as? String else { return nil }
            return Choice(id: id, name: name,
                          appearance: item["appearance"] as? String ?? "dark",
                          accent: item["accent"] as? String ?? "#0a84ff",
                          source: item["source"] as? String ?? "")
        }
        return Installed(names: names, choices: choices,
                         active: (obj["active"] as? String) ?? "")
    }

    @discardableResult
    static func activate(_ name: String, commandemPath: String?) async -> Bool {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "use", name])
        reload(); bump()
        return r.ok
    }

    static func deactivate(commandemPath: String?) async {
        _ = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "use", "--none"])
        reload(); bump()
    }

    // importAllVSCode imports every installed VS Code theme; returns the count.
    @discardableResult
    static func importAllVSCode(commandemPath: String?) async -> Int {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "import", "--all", "--json"])
        reload(); bump()
        if r.ok, let d = r.output.data(using: .utf8),
           let obj = try? JSONSerialization.jsonObject(with: d) as? [String: Any],
           let n = obj["imported"] as? Int { return n }
        return 0
    }

    // importTheme imports a VS Code theme .json and activates it. Returns the
    // imported theme name (or nil + an error string on failure).
    static func importTheme(_ path: String, commandemPath: String?) async -> (name: String?, error: String?) {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "import", path, "--use", "--json"])
        guard r.ok, let d = r.output.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: d) as? [String: Any],
              let th = obj["theme"] as? [String: Any], let name = th["name"] as? String
        else {
            reload(); bump()
            return (nil, r.stderr.isEmpty ? "Not a valid VS Code theme JSON." : r.stderr)
        }
        reload(); bump()
        return (name, nil)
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

// ThemeSettingsSection: the GUI theme picker (Settings -> Appearance). Lists
// imported themes + a presets option, activates one live (no relaunch), and
// imports a VS Code .json via an open panel. A pure view over the `theme` CLI.
struct ThemeSettingsSection: View {
    let commandemPath: String?
    @State private var themes: [ThemeStore.Choice] = []
    @State private var active = ""
    @State private var status = ""
    @State private var busy = false

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text("Theme")
                if busy { ProgressView().controlSize(.mini) }
                Spacer()
                Picker("", selection: Binding(get: { active }, set: { pick($0) })) {
                    Text("Presets (appearance + accent)").tag("")
                    if !themes.isEmpty { Divider() }
                    if themes.contains(where: \.isBuiltin) {
                        Section("Included") {
                            ForEach(themes.filter(\.isBuiltin)) { themeRow($0) }
                        }
                    }
                    if themes.contains(where: { !$0.isBuiltin && $0.appearance == "dark" }) {
                        Section("Imported · Dark") {
                            ForEach(themes.filter { !$0.isBuiltin && $0.appearance == "dark" }) { themeRow($0) }
                        }
                    }
                    if themes.contains(where: { !$0.isBuiltin && $0.appearance == "light" }) {
                        Section("Imported · Light") {
                            ForEach(themes.filter { !$0.isBuiltin && $0.appearance == "light" }) { themeRow($0) }
                        }
                    }
                }
                .labelsHidden().fixedSize().disabled(busy)
            }
            // BUTTONS ON THEIR OWN ROW. They used to share the row with the
            // picker, which is .fixedSize() and therefore demands the full
            // width of "Presets (appearance + accent)" -- so both buttons were
            // squeezed and truncated to "Impo…" and "Impor…", two different
            // actions rendered as the same unreadable label (live-snapshot
            // 2026-09-08). Shortening the titles would only move the failure to
            // a narrower pane; giving them a row removes the competition.
            HStack {
                Spacer()
                Button("Import…") { importPanel() }.disabled(busy)
                Button("Import all from VS Code") { importAll() }.disabled(busy)
            }
            Text("Includes \(themes.filter(\.isBuiltin).count) full palettes. Import a VS Code color theme (.json), or pull in every theme installed in VS Code/Cursor. Drives app surfaces, status colors, terminal, editor, syntax, and accent. Applies live. \(status)")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .task { await reload() }
    }

    private func reload() async {
        let inst = await ThemeStore.installed(commandemPath: commandemPath)
        themes = inst.choices.isEmpty
            ? inst.names.map { ThemeStore.Choice(id: $0, name: $0, appearance: "dark", accent: "#0a84ff", source: "") }
            : inst.choices
        active = inst.active
    }

    @ViewBuilder
    private func themeRow(_ choice: ThemeStore.Choice) -> some View {
        HStack {
            Circle().fill(Color(hex: choice.accent)).frame(width: 8, height: 8)
            Text(choice.name)
            Spacer()
            Text(choice.appearance.capitalized).foregroundStyle(.secondary)
        }
        .tag(choice.id)
    }

    private func pick(_ name: String) {
        Task {
            busy = true
            if name.isEmpty {
                await ThemeStore.deactivate(commandemPath: commandemPath)
                status = "Reverted to presets."
            } else if await ThemeStore.activate(name, commandemPath: commandemPath) {
                status = "\(name) applied."
            }
            await reload()
            busy = false
        }
    }

    private func importAll() {
        Task {
            busy = true
            let r = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "import", "--all", "--json"])
            if r.ok, let d = r.output.data(using: .utf8),
               let obj = try? JSONSerialization.jsonObject(with: d) as? [String: Any],
               let n = obj["imported"] as? Int {
                status = "Imported \(n) themes from your editors — pick one above."
            } else {
                status = r.stderr.isEmpty ? "No VS Code themes found." : r.stderr
            }
            await reload()
            busy = false
        }
    }

    private func importPanel() {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = [.json]
        panel.allowsMultipleSelection = false
        panel.message = "Choose a VS Code color-theme .json"
        guard panel.runModal() == .OK, let url = panel.url else { return }
        Task {
            busy = true
            let r = await ThemeStore.importTheme(url.path, commandemPath: commandemPath)
            status = r.name.map { "Imported \($0) — applied." } ?? (r.error ?? "Import failed.")
            await reload()
            busy = false
        }
    }
}

// ThemedListBackground themes a List/scroll surface ONLY when a theme is
// active: it hides the default scroll background and paints the role color.
// With no theme it's the identity (the system material stays), so the sidebar
// look is unchanged. The safe seam for scroll-backed surfaces.
struct ThemedListBackground: ViewModifier {
    let role: Surface
    func body(content: Content) -> some View {
        if let c = role.color {
            content.scrollContentBackground(.hidden).background(c)
        } else {
            content
        }
    }
}

extension View {
    func themedListBackground(_ role: Surface) -> some View {
        modifier(ThemedListBackground(role: role))
    }
}

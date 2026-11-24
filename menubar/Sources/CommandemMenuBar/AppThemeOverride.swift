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
    let chrome: ThemeChrome?      // optional: window-chrome style (toolbar style)

    enum CodingKeys: String, CodingKey {
        case name, appearance, background, foreground, accent, ansi, status, syntax, surfaces, chrome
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

/// Mirrors Go's `internal/theme.Chrome` (additive; see internal/theme/theme.go):
/// `toolbarStyle` is "glass" or "underline", or nil/unrecognized for an old
/// theme file or a freshly-imported VS Code theme -- `ToolbarChromeStyle`
/// (ToolbarChrome.swift) is where the "absent/unknown degrades to glass"
/// resolution actually lives, matching the Go side's `ResolvedToolbarStyle`.
struct ThemeChrome: Decodable, Equatable {
    let toolbarStyle: String?
    enum CodingKeys: String, CodingKey { case toolbarStyle = "toolbar_style" }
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
    /// One stable modifier keeps the content identity while only the style
    /// value changes. Type erasure preserves the actual native Material (or
    /// caller-supplied Color) when no authored surface is available.
    func themedSurface<F: ShapeStyle>(_ role: Surface, fallback: F) -> some View {
        let style = role.color.map { AnyShapeStyle($0) } ?? AnyShapeStyle(fallback)
        return background(style)
    }

    /// Shape variant retains the same shape and the exact caller fallback.
    func themedSurface<F: ShapeStyle, S: Shape>(_ role: Surface, fallback: F, in shape: S) -> some View {
        let style = role.color.map { AnyShapeStyle($0) } ?? AnyShapeStyle(fallback)
        return background(style, in: shape)
    }

    /// Keep one modifier structure while passing the selected palette as an
    /// explicit value, so a same-host preview re-evaluation repaints it.
    func themedForeground() -> some View {
        modifier(ThemeForegroundOverride(palette: ThemeStore.current))
    }
}

/// Nil retains the inherited context inside the optional color setter. The
/// stable tree keeps stateful descendants alive during temporary previews.
/// See design-876 for the measured bounded inherited-gradient raster delta.
private struct ThemeForegroundOverride: ViewModifier {
    let palette: LoadedTheme?
    @Environment(\.self) private var inherited

    func body(content: Content) -> some View {
        content
            .transformEnvironment(\.self) { environment in
                if palette == nil { environment = inherited }
            }
            .foregroundColor(palette.map { Color(hex: $0.foreground) })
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
    // Optional tuple represents "no preview" separately from previewing nil
    // (the existing appearance/accent preset). Never use `preview?.theme ?? active`.
    private static var livePreview: (owner: UUID, theme: LoadedTheme?)?
    private static var previewSaving: UUID?
    private static var themeMutationPending = false
    static var current: LoadedTheme? {
        if let verificationOverride { return verificationOverride }
        if let livePreview { return livePreview.theme }
        return active
    }

    @MainActor static func acquirePreview() -> UUID {
        let owner = UUID()
        guard previewSaving == nil, !themeMutationPending else { return owner }
        livePreview = (owner, active)
        ThemePreviewRevision.shared.advance()
        return owner
    }
    static func ownsPreview(_ owner: UUID) -> Bool { livePreview?.owner == owner }
    @MainActor @discardableResult
    static func publishPreview(_ owner: UUID, theme: LoadedTheme?) -> Bool {
        guard ownsPreview(owner), previewSaving == nil else { return false }
        livePreview = (owner, theme)
        ThemePreviewRevision.shared.advance()
        return true
    }
    @MainActor static func releasePreview(_ owner: UUID) {
        guard ownsPreview(owner), previewSaving == nil else { return }
        livePreview = nil
        reload() // Reflect a newer independent CLI selection, if there was one.
        ThemePreviewRevision.shared.advance()
    }

    /// Normal menu/import actions invalidate an open picker. While its Keep is
    /// executing, deny a competing write instead of racing two subprocesses.
    @MainActor private static func prepareThemeMutation() -> Bool {
        guard previewSaving == nil, !themeMutationPending else { return false }
        themeMutationPending = true
        if livePreview != nil {
            livePreview = nil
            ThemePreviewRevision.shared.advance()
        }
        return true
    }

    @MainActor static func persistPreview(_ owner: UUID, id: String, commandemPath: String?) async throws {
        guard ownsPreview(owner), previewSaving == nil, !themeMutationPending else {
            throw ThemePreviewSession.Failure("The theme changed elsewhere. Reopen the picker before keeping a theme.")
        }
        previewSaving = owner
        defer { previewSaving = nil }
        let arguments = id.isEmpty ? ["theme", "use", "--none"] : ["theme", "use", id]
        let result = await CommandemExec.capture(commandemPath: commandemPath, arguments, timeout: 15)
        guard result.ok else {
            throw ThemePreviewSession.Failure(result.stderr.isEmpty ? "The theme could not be saved. Try again or cancel." : result.stderr)
        }
        guard ownsPreview(owner) else {
            throw ThemePreviewSession.Failure("The theme selection changed while it was saving. Reopen the picker.")
        }
        reload()
        livePreview = nil
        bump()
        ThemePreviewRevision.shared.advance()
    }

    @MainActor static func previewDependencies(commandemPath: String?) -> ThemePreviewSession.Dependencies {
        ThemePreviewSession.Dependencies(
            catalog: {
                let result = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "ls", "--json"], timeout: 8)
                struct Row: Decodable {
                    let id: String
                    let name: String
                    let appearance: String
                    let accent: String
                    let source: String?
                }
                struct Response: Decodable { let items: [Row]; let active: String }
                guard result.ok, let data = result.output.data(using: .utf8),
                      let response = try? JSONDecoder().decode(Response.self, from: data) else {
                    throw ThemePreviewSession.Failure("Themes could not be loaded. Check the commandem CLI and reopen the picker.")
                }
                return ThemePreviewSession.Catalog(
                    choices: response.items.map { Choice(id: $0.id, name: $0.name, appearance: $0.appearance, accent: $0.accent, source: $0.source ?? "") },
                    activeID: response.active)
            },
            palette: { id in
                let result = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "show", id, "--json"], timeout: 8)
                struct Response: Decodable { let theme: LoadedTheme }
                guard result.ok, let data = result.output.data(using: .utf8),
                      let response = try? JSONDecoder().decode(Response.self, from: data),
                      response.theme.ansi.count == 16 else {
                    throw ThemePreviewSession.Failure("This theme could not be previewed. Choose another theme or cancel.")
                }
                return response.theme
            },
            acquire: { acquirePreview() },
            owns: { ownsPreview($0) },
            preview: { publishPreview($0, theme: $1) },
            release: { releasePreview($0) },
            persist: { try await persistPreview($0, id: $1, commandemPath: commandemPath) })
    }

    // Bumped on every theme change. Theme-dependent views read it via
    // @AppStorage so a change re-renders them (terminal/editor re-apply,
    // the app root re-derives accent + colorScheme).
    static let generationKey = "commandem.themeGeneration"

    static var supportDir: URL { CommandemSupportDir.resolved }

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
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "ls", "--json"], timeout: 8)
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
    @MainActor static func activate(_ name: String, commandemPath: String?) async -> Bool {
        guard prepareThemeMutation() else { return false }
        defer { themeMutationPending = false }
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "use", name], timeout: 15)
        reload(); bump()
        return r.ok
    }

    @MainActor static func deactivate(commandemPath: String?) async {
        guard prepareThemeMutation() else { return }
        defer { themeMutationPending = false }
        _ = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "use", "--none"], timeout: 15)
        reload(); bump()
    }

    // importAllVSCode imports every installed VS Code theme; returns the count.
    @discardableResult
    @MainActor static func importAllVSCode(commandemPath: String?) async -> Int {
        guard prepareThemeMutation() else { return 0 }
        defer { themeMutationPending = false }
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "import", "--all", "--json"], timeout: 60)
        reload(); bump()
        if r.ok, let d = r.output.data(using: .utf8),
           let obj = try? JSONSerialization.jsonObject(with: d) as? [String: Any],
           let n = obj["imported"] as? Int { return n }
        return 0
    }

    // importTheme imports a VS Code theme .json and activates it. Returns the
    // imported theme name (or nil + an error string on failure).
    @MainActor static func importTheme(_ path: String, commandemPath: String?) async -> (name: String?, error: String?) {
        guard prepareThemeMutation() else { return (nil, "A theme is still saving. Try again when it finishes.") }
        defer { themeMutationPending = false }
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "import", path, "--use", "--json"], timeout: 30)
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
        let env = ProcessInfo.processInfo.environment
        let overridden = ["COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_HOME"]
            .contains { !(env[$0] ?? "").trimmingCharacters(in: .whitespaces).isEmpty }
        let underTests = NSClassFromString("XCTestCase") != nil || env["XCTestConfigurationFilePath"] != nil
        return load(from: supportDir, underTests: underTests, supportDirOverridden: overridden)
    }

    /// Reads the saved active theme. A test process must never read the real
    /// support directory: the owner's saved theme (for example Midnight) pins
    /// code colors and card surfaces, so appearance-flip and avatar tests fail
    /// on a machine that happens to have one. Tests that want a theme point
    /// COMMANDEM_SUPPORT_DIR (or COMMANDEM_HOME) at a temp directory.
    static func load(from supportDir: URL, underTests: Bool, supportDirOverridden: Bool) -> LoadedTheme? {
        if underTests && !supportDirOverridden { return nil }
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
    var onKept: () -> Void = {}
    @AppStorage(ThemeStore.generationKey) private var persistedGeneration = 0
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
            HStack {
                Spacer()
                Button("Preview themes…") {
                    ThemePickerController.shared.show(commandemPath: commandemPath, onKept: {
                        onKept()
                        Task { await reload() }
                    })
                }
                .help("Cycle through palettes in your workspace, then keep or cancel.")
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
        .onChange(of: persistedGeneration) { _, _ in Task { await reload() } }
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
            let r = await CommandemExec.capture(commandemPath: commandemPath, ["theme", "import", "--all", "--json"], timeout: 60)
            if r.ok, let d = r.output.data(using: .utf8),
               let obj = try? JSONSerialization.jsonObject(with: d) as? [String: Any],
               let n = obj["imported"] as? Int {
                status = "Imported \(n) themes from your editors. Pick one above."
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
            status = r.name.map { "Imported \($0) and applied it." } ?? (r.error ?? "Import failed.")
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

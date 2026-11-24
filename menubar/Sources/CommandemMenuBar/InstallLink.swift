import SwiftUI

// commandem://install?kind=plugin|recipe|skill|mcp&slug=<slug>[&project=<p>]
//
// A storefront page or README can point at one marketplace item. The contract:
// opening such a link NEVER installs. It opens Discover with that item's
// (owner request) pane, and only the owner's click on the pane's button runs
// the install verb. A malformed or unknown link is rejected with a message the
// owner sees. The Go side (`commandem <kind> link`, cmd/commandem/installlink.go)
// prints links in this grammar; keep the two in step.

struct InstallLink: Equatable {
    enum Kind: String, CaseIterable { case plugin, recipe, skill, mcp }
    let kind: Kind
    let slug: String
    let project: String?

    enum Failure: Error, Equatable {
        case notInstallLink
        case unexpectedPath
        case missing(String)
        case duplicate(String)
        case unknownParameter(String)
        case unknownKind(String)
        case badSlug(String)
        case badProject(String)

        /// What the owner reads. No em-dashes; says what was wrong and what is valid.
        var message: String {
            switch self {
            case .notInstallLink: return "That is not an install link."
            case .unexpectedPath: return "Install link rejected: it has a path; expected commandem://install?kind=...&slug=..."
            case .missing(let n): return "Install link rejected: it has no \(n)."
            case .duplicate(let n): return "Install link rejected: \(n) appears more than once."
            case .unknownParameter(let n): return "Install link rejected: unknown parameter \"\(Self.show(n))\"."
            case .unknownKind(let k): return "Install link rejected: unknown kind \"\(Self.show(k))\". Use plugin, recipe, skill or mcp."
            case .badSlug(let s): return "Install link rejected: \"\(Self.show(s))\" is not a valid name. Names use lowercase letters, digits, - and _ only."
            case .badProject(let p): return "Install link rejected: \"\(Self.show(p))\" is not a valid project name."
            }
        }

        private static func show(_ s: String) -> String {
            let flat = s.unicodeScalars.map { $0.value < 32 ? " " : String($0) }.joined()
            return flat.count > 40 ? String(flat.prefix(40)) + "..." : flat
        }
    }

    /// Lowercase letters, digits, - and _; starts alphanumeric; at most 64. No
    /// path characters, dots or spaces can pass.
    static func isValidSlug(_ s: String) -> Bool {
        guard !s.isEmpty, s.utf8.count <= 64 else { return false }
        for (i, u) in s.unicodeScalars.enumerated() {
            let lower = u.value >= 97 && u.value <= 122
            let digit = u.value >= 48 && u.value <= 57
            if lower || digit { continue }
            if i > 0 && (u == "-" || u == "_") { continue }
            return false
        }
        return true
    }

    /// Project names: letters, digits, . - _ ; starts alphanumeric; no "..".
    static func isValidProject(_ s: String) -> Bool {
        guard !s.isEmpty, s.utf8.count <= 64, !s.contains("..") else { return false }
        for (i, u) in s.unicodeScalars.enumerated() {
            let alnum = (u.value >= 97 && u.value <= 122) || (u.value >= 65 && u.value <= 90)
                || (u.value >= 48 && u.value <= 57)
            if alnum { continue }
            if i > 0 && (u == "." || u == "-" || u == "_") { continue }
            return false
        }
        return true
    }

    static func parse(_ url: URL) -> Result<InstallLink, Failure> {
        guard url.scheme?.lowercased() == "commandem", url.host?.lowercased() == "install",
              let comps = URLComponents(url: url, resolvingAgainstBaseURL: false)
        else { return .failure(.notInstallLink) }
        guard comps.path.isEmpty || comps.path == "/" else { return .failure(.unexpectedPath) }
        var values: [String: String] = [:]
        for item in comps.queryItems ?? [] {
            guard ["kind", "slug", "project"].contains(item.name) else {
                return .failure(.unknownParameter(item.name))
            }
            guard values[item.name] == nil else { return .failure(.duplicate(item.name)) }
            values[item.name] = item.value ?? ""
        }
        guard let rawKind = values["kind"] else { return .failure(.missing("kind")) }
        guard let kind = Kind(rawValue: rawKind) else { return .failure(.unknownKind(rawKind)) }
        guard let slug = values["slug"] else { return .failure(.missing("slug")) }
        guard isValidSlug(slug) else { return .failure(.badSlug(slug)) }
        var project: String?
        if let p = values["project"] {
            guard isValidProject(p) else { return .failure(.badProject(p)) }
            project = p
        }
        return .success(InstallLink(kind: kind, slug: slug, project: project))
    }
}

/// The only thing opening a link does: record the request and ask the window to
/// show Discover. No CLI call, no install. Discover resolves the item with
/// read-only lookups and shows the Will install pane.
enum InstallLinkRouter {
    static func isInstallURL(_ url: URL) -> Bool {
        url.scheme?.lowercased() == "commandem" && url.host?.lowercased() == "install"
    }

    @MainActor static func route(_ url: URL, model: CommandemModel) {
        switch InstallLink.parse(url) {
        case .success(let link):
            model.installLinkNotice = nil
            model.pendingInstallLink = link
        case .failure(let failure):
            model.pendingInstallLink = nil
            model.installLinkNotice = failure.message
            model.flash(failure.message)
        }
        model.pendingWindowCommand = "discover"
    }
}

/// The read-only CLI calls Discover makes to resolve a link. A test pins that
/// none of them installs or writes.
enum InstallLinkLookup {
    static func recipeArgs(slug: String, registry: String) -> [String] {
        ["recipe", "search", slug, "--json", "--registry", registry]
    }
    static func skillArgs(slug: String, registry: String) -> [String] {
        ["skills", "search", slug, "--json", "--registry", registry]
    }
    static func pluginArgs(slug: String, registry: String) -> [String] {
        ["plugins", "show", slug, "--json", "--registry", registry]
    }
    static let mcpArgs = ["mcp", "catalog", "--json"]
    static var all: [[String]] {
        [recipeArgs(slug: "x", registry: "r"), skillArgs(slug: "x", registry: "r"),
         pluginArgs(slug: "x", registry: "r"), mcpArgs]
    }
}

// MARK: - Will install

/// What an item adds to this machine, in the owner's words, built from data the
/// CLI already returned. The pane shows it before the only button that installs.
struct InstallPreview: Equatable {
    struct Section: Equatable, Identifiable {
        let title: String
        let body: String
        let monospaced: Bool
        var id: String { title }
    }
    let kindLabel: String
    let slug: String
    let summary: String?
    let installTitle: String
    let sections: [Section]

    private static func capped(_ s: String) -> String {
        let slice = DisplaySlice.head(s)
        guard slice.hidden > 0 else { return s }
        return String(slice.shown) + "\n\n(\(slice.hidden) more characters not shown here; `commandem recipe install` prints everything.)"
    }

    static func recipe(slug: String, description: String?, prompt: String) -> InstallPreview {
        InstallPreview(
            kindLabel: "Recipe", slug: slug, summary: description, installTitle: "Install recipe",
            sections: [
                Section(title: "Adds to your recipe library", body: "~/Library/Application Support/commandem/recipes/\(slug).md", monospaced: true),
                Section(title: "The prompt (it will drive your coding agent when you run it)", body: capped(prompt), monospaced: true),
            ])
    }

    static func skill(slug: String, description: String?, skillMD: String, eval: String?) -> InstallPreview {
        // The user-level skills installer writes to this provider's directory.
        let providerID = "claude"
        let providerName = ChatAgentPrefs.label(providerID)
        let directory = "~/.\(providerID)/skills"
        var files = ["SKILL.md"]
        if let e = eval, !e.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { files.append("eval.toml") }
        return InstallPreview(
            kindLabel: "Skill", slug: slug, summary: description, installTitle: "Install skill",
            sections: [
                Section(title: "Files", body: files.map { "\(directory)/\(slug)/\($0)" }.joined(separator: "\n"), monospaced: true),
                Section(title: "Where it applies", body: "Every \(providerName) session on this machine reads skills from this directory, across all projects.", monospaced: false),
                Section(title: "SKILL.md (the instructions your agent will load)", body: capped(skillMD), monospaced: true),
            ])
    }

    static func plugin(slug: String, version: String, sha256: String, description: String?,
                       capabilities: [String], official: Bool, mcpTool: Bool?) -> InstallPreview {
        var commandLines = ["commandem \(slug)  (runs only when you invoke it)"]
        if mcpTool != false && !official {
            commandLines.append("Also offered to agents as an MCP tool, unless its manifest opts out.")
        }
        let hooks = official
            ? "None are turned on by installing. Binding the hook to a project is a separate, owner-confirmed step."
            : "None declared. A plugin does nothing until you run it."
        return InstallPreview(
            kindLabel: official ? "Pinned third-party plugin" : "Plugin", slug: slug, summary: description,
            installTitle: "Install plugin",
            sections: [
                Section(title: "Version and checksum", body: "v\(version)\nsha256 \(sha256)", monospaced: true),
                Section(title: "Capabilities", body: capabilities.joined(separator: "\n"), monospaced: true),
                Section(title: "Commands", body: commandLines.joined(separator: "\n"), monospaced: false),
                Section(title: "Hooks", body: hooks, monospaced: false),
            ])
    }

    /// `command` as printed in the catalog: [runner, args...]. The version is the
    /// text after the last "@" of an npx package or after "==" of a uvx package.
    static func pinnedVersion(command: [String]) -> String? {
        guard let runner = command.first, runner == "npx" || runner == "uvx" else { return nil }
        guard let pkg = command.dropFirst().first(where: { !$0.hasPrefix("-") }) else { return nil }
        if runner == "uvx" {
            guard let r = pkg.range(of: "==") else { return nil }
            return String(pkg[r.upperBound...])
        }
        guard let at = pkg.lastIndex(of: "@"), at != pkg.startIndex else { return nil }
        return String(pkg[pkg.index(after: at)...])
    }

    static func mcp(slug: String, title: String, description: String?, remote: Bool, command: [String]?,
                    url: String?, envVars: [String], needsToken: Bool, project: String?) -> InstallPreview {
        var sections: [Section] = []
        let target = project.map { "\($0)/.mcp.json" } ?? "the .mcp.json of the project you pick"
        sections.append(Section(title: "Adds", body: "An entry named \"\(slug)\" in \(target)", monospaced: false))
        if remote {
            sections.append(Section(title: "Connects to", body: (url ?? "") + "\nA hosted server; no local code is installed, so there is no version to pin.", monospaced: true))
        } else {
            let cmd = (command ?? []).joined(separator: " ")
            let version = pinnedVersion(command: command ?? []) ?? "not pinned"
            sections.append(Section(title: "Exact command", body: cmd + "\nVersion: " + version, monospaced: true))
        }
        var needs: [String] = []
        if !envVars.isEmpty { needs.append("Environment variables (names only; values stay in your shell): " + envVars.joined(separator: ", ")) }
        if needsToken { needs.append("A token, asked for when you install.") }
        sections.append(Section(title: "Needs", body: needs.isEmpty ? "Nothing." : needs.joined(separator: "\n"), monospaced: false))
        return InstallPreview(kindLabel: "MCP server", slug: slug, summary: description ?? title,
                              installTitle: "Add MCP server", sections: sections)
    }
}

struct WillInstallSections: View {
    let preview: InstallPreview
    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            ForEach(preview.sections) { s in
                VStack(alignment: .leading, spacing: 4) {
                    Text(s.title).font(.caption.bold()).foregroundStyle(.secondary)
                    Text(s.body)
                        .font(s.monospaced ? .system(.caption, design: .monospaced) : .callout)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(Space.sm)
                        .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                                       in: RoundedRectangle(cornerRadius: Radius.sm))
                }
            }
        }
    }
}

/// The review screen every install passes through. `accessory` holds item-
/// specific inputs (an MCP project and token); `canInstall` gates the button.
struct WillInstallPane<Accessory: View>: View {
    let preview: InstallPreview
    var busy = false
    var canInstall = true
    let onInstall: () -> Void
    let onCancel: () -> Void
    @ViewBuilder var accessory: () -> Accessory

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Will install: \(preview.slug)", systemImage: "tray.and.arrow.down")
                    .font(.headline)
                Text(preview.kindLabel).font(.caption2).padding(.horizontal, 6).padding(.vertical, 1)
                    .background(Color.accentColor.opacity(0.18), in: Capsule())
                Spacer()
            }
            .padding()
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: Space.md) {
                    if let s = preview.summary, !s.isEmpty { Text(s).font(.callout) }
                    WillInstallSections(preview: preview)
                    accessory()
                }
                .padding()
            }
            Divider()
            HStack {
                Text("Nothing is installed until you press the button.")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
                if busy { ProgressView().controlSize(.small) }
                Button("Cancel", action: onCancel).keyboardShortcut(.cancelAction)
                Button(preview.installTitle, action: onInstall)
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
                    .disabled(busy || !canInstall)
            }
            .padding()
        }
        .frame(minWidth: 560, idealWidth: 640, minHeight: 420, idealHeight: 560)
    }
}

extension WillInstallPane where Accessory == EmptyView {
    init(preview: InstallPreview, busy: Bool = false, canInstall: Bool = true,
         onInstall: @escaping () -> Void, onCancel: @escaping () -> Void) {
        self.init(preview: preview, busy: busy, canInstall: canInstall,
                  onInstall: onInstall, onCancel: onCancel) { EmptyView() }
    }
}

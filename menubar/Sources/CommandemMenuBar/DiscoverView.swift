import AppKit
import SwiftUI

// DiscoverView is the community marketplace dashboard: browse + install
// recipes AND plugins from a registry (the self-hostable `commandem registry`
// service). The app owns no registry logic -- it shells the commandem CLI
// (`recipe search --json`, `plugins search --json`, ...) and the Go core is
// the source of truth. Recipes confirm with a dialog (a prompt that will
// drive your agent); plugins are EXECUTABLES, so install goes through a
// review sheet showing the capability box + the full source first -- the UI
// analog of the CLI's show-everything-then-confirm.
struct DiscoverView: View {
    @Environment(\.renderContext) private var renderContext
    let commandemPath: String?
    let model: CommandemModel
    /// Set when hosted as a main-window WorkPane (a stable reference, NOT a
    /// closure: see WorkPaneHost). The chrome owns title and close.
    var paneHost: WorkPaneHost? = nil
    private var inPane: Bool { paneHost != nil }
    @Environment(\.dismiss) private var dismiss
    @AppStorage("commandem.recipeRegistry") private var registry = ""
    /// The owner's registry, or the official one when none is set.
    private var effectiveRegistry: String { MarketplaceDefaults.effectiveRegistry(registry) }
    /// Snapshot/test seam: render a fixed Plugins listing with no CLI call.
    var previewPlugins: [DiscoverPlugin]? = nil

    // Library = the recipes you ALREADY HAVE locally (builtins incl. the
    // blueprints + anything you imported), browsable + runnable with NO
    // registry -- the gap the registry-only Discover left open. Recipes/Plugins
    // browse a remote `commandem registry`.
    enum Kind: String, CaseIterable { case library = "Library", recipes = "Recipes", plugins = "Plugins", skills = "Skills", mcp = "MCP" }
    @State private var paneGeneration: Int? = nil
    @State private var kind: Kind = .library
    @State private var query = ""
    @State private var results: [DiscoverRecipe] = []
    @State private var pluginResults: [DiscoverPlugin] = []
    @State private var libraryRecipes: [LocalRecipe] = []
    @State private var expanded: Set<String> = []
    @State private var loading = false
    @State private var status = ""
    @State private var installing: String?
    @State private var reviewPlugin: DiscoverPlugin?
    @State private var reviewSlug: ReviewSlug?
    struct ReviewSlug: Identifiable { let slug: String; var id: String { slug } }
    struct OfficialTarget: Identifiable { let slug: String; let project: String?; var id: String { slug + (project ?? "") } }
    @State private var skillResults: [DiscoverSkill] = []
    @State private var mcpResults: [DiscoverMCP] = []
    // Every install passes through the Will install pane: this is the one
    // request the pane shows, and the only thing its button acts on.
    @State private var willInstall: WillInstallRequest?
    @State private var mcpTokenInput = ""
    @State private var mcpProjectChoice = ""

    struct WillInstallRequest: Identifiable {
        enum Action {
            case recipe(DiscoverRecipe)
            case skill(DiscoverSkill)
            case mcp(DiscoverMCP, project: String?)
            case official(OfficialTarget)
        }
        let id = UUID()
        let action: Action
        let preview: InstallPreview
    }

    // LocalRecipe mirrors `commandem recipe ls --json` (builtin + your recipes).
    struct LocalRecipe: Decodable, Identifiable {
        let name: String
        let description: String?
        let category: String?
        let builtin: Bool?
        let tags: [String]?
        let stack: String?
        let level: String?
        let template: String
        var id: String { name }
    }
    private struct LibraryResult: Decodable { let recipes: [LocalRecipe] }

    // An MCP catalog server (from `commandem mcp catalog --json`).
    struct DiscoverMCP: Decodable, Identifiable {
        let name: String
        let title: String
        let description: String
        let category: String
        let remote: Bool
        let needsToken: Bool
        let tokenHint: String?
        let docsURL: String?
        let command: [String]?
        let url: String?
        let envVars: [String]?
        var id: String { name }
        enum CodingKeys: String, CodingKey {
            case name, title, description, category, remote, command, url
            case envVars = "env_vars"
            case needsToken = "needs_token"
            case tokenHint = "token_hint"
            case docsURL = "docs_url"
        }
    }
    private struct MCPCatalogResult: Decodable { let servers: [DiscoverMCP] }

    struct DiscoverRecipe: Decodable, Identifiable {
        let slug: String
        let recipe: Meta
        let downloads: Int
        let submitter: String?
        var id: String { slug }
        struct Meta: Decodable {
            let description: String?
            let tags: [String]?
            let category: String?
            let template: String?
        }
    }
    private struct SearchResult: Decodable { let recipes: [DiscoverRecipe]; let count: Int }

    struct DiscoverPlugin: Decodable, Identifiable {
        let slug: String
        let version: String
        let manifest: PluginManifest
        let downloads: Int
        let submitter: String?
        // Additive fields from `plugins search --json`.
        let featured: Bool?
        let official: Bool?
        let installed: Bool?
        var id: String { slug }
    }
    struct PluginManifest: Decodable {
        let description: String?
        let interpreter: String?
        let mcp_tool: Bool?
        let capabilities: PluginCaps?
    }
    struct PluginCaps: Decodable {
        let network: Bool?
        let read_project: Bool?
        let write_project: Bool?
        let read_support: Bool?
        let write_support: Bool?
        let read_home: Bool?
        let write_home: Bool?
        let exec: [String]?
        let env: [String]?
    }
    private struct PluginSearchResult: Decodable { let plugins: [DiscoverPlugin]; let count: Int; let registry_error: String? }

    // DiscoverSkill mirrors `commandem skills search --json` (SkillEntry). The
    // verdict is the storefront differentiator: a MEASURED per-model lift.
    struct DiscoverSkill: Decodable, Identifiable {
        let slug: String
        let description: String?
        let downloads: Int
        let submitter: String?
        let verdict: SkillVerdict?
        let skill_md: String?
        let eval: String?
        var id: String { slug }
        struct SkillVerdict: Decodable {
            let model: String?
            let delta_pts: Double?
            let verdict: String?
        }
    }
    private struct SkillSearchResult: Decodable { let skills: [DiscoverSkill]; let count: Int }

    var body: some View {
        let _ = RenderWatch.tick("DiscoverView", context: renderContext)
        VStack(spacing: 0) {
            HStack {
                if !inPane {
                    Label("Discover", systemImage: "square.grid.2x2")
                        .font(.title2).bold()
                }
                Picker("", selection: $kind) {
                    ForEach(Kind.allCases, id: \.self) { Text($0.rawValue).tag($0) }
                }
                .pickerStyle(.segmented).labelsHidden().frame(width: 360)
                Spacer()
                if !inPane { Button("Done") { dismiss() }.keyboardShortcut(.cancelAction) }
            }
            .padding()
            Divider()
            if let notice = model.installLinkNotice {
                HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                    Text(notice).font(.callout).fixedSize(horizontal: false, vertical: true)
                    Spacer()
                    Button("Dismiss") { model.installLinkNotice = nil }.controlSize(.small)
                }
                .padding(Space.sm)
                .background(Color.orange.opacity(0.12))
                Divider()
            }
            if kind == .library {
                libraryContent
            } else if kind == .mcp {
                mcpContent
            } else {
                content
            }
        }
        .frame(minWidth: inPane ? nil : 560, idealWidth: inPane ? nil : 660,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? nil : 460, idealHeight: inPane ? nil : 580,
               maxHeight: inPane ? .infinity : nil)
        .task {
            await loadForCurrentKind()
            await consumeInstallLink()
        }
        .onChange(of: model.pendingInstallLink) { _ in Task { await consumeInstallLink() } }
        .onAppear {
            if let preview = previewPlugins { kind = .plugins; pluginResults = preview }
            paneGeneration = paneHost?.claimMount()
            // Esc order is the helper's (WorkPaneHost.escape): the first Esc clears
            // a non-empty filter, later ones resign focus, then close.
            paneHost?.escapeConsumer = {
                if query.isEmpty { return false }
                query = ""
                return true
            }
        }
        .onDisappear { paneHost?.reset(generation: paneGeneration) }
        .onChange(of: kind) { _ in Task { await loadForCurrentKind() } }
        .sheet(item: $reviewPlugin) { p in
            PluginReviewSheet(commandemPath: commandemPath, model: model,
                              registry: effectiveRegistry, slug: p.slug) {
                Task { await search() } // refresh downloads after an install
            }
        }
        .sheet(item: $reviewSlug) { r in
            PluginReviewSheet(commandemPath: commandemPath, model: model,
                              registry: effectiveRegistry, slug: r.slug) {
                Task { await search() }
            }
        }
        .sheet(item: $willInstall) { req in willInstallSheet(req) }
    }

    private var content: some View {
        VStack(spacing: 0) {
            HStack(spacing: Space.sm) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Search community recipes", text: $query)
                    .textFieldStyle(.plain)
                    .onSubmit { Task { await search() } }
                if loading { ProgressView().controlSize(.small) }
                Button("Search") { Task { await search() } }
            }
            .padding(Space.md)
            Divider()
            if !status.isEmpty {
                Text(status).font(.caption).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Space.md).padding(.top, 6)
            }
            let empty = kind == .recipes ? results.isEmpty
                : (kind == .plugins ? pluginResults.isEmpty : skillResults.isEmpty)
            if empty && !loading {
                ContentUnavailableCompat(
                    title: status.isEmpty ? "Nothing here yet" : "No matches",
                    systemImage: "square.grid.2x2",
                    description: kind == .recipes
                        ? "Search the registry, or `commandem recipe publish` to contribute one."
                        : (kind == .plugins
                            ? "Search the registry, or `commandem plugins publish` to contribute one."
                            : "Search the registry, or `commandem skills publish <dir>` to contribute one."))
            } else {
                ScrollView {
                    LazyVStack(spacing: 8) {
                        if kind == .recipes {
                            ForEach(results) { r in row(r) }
                        } else if kind == .plugins {
                            pluginSections
                        } else {
                            ForEach(skillResults) { sk in skillRow(sk) }
                        }
                    }
                    .padding(Space.md)
                }
            }
        }
    }

    // Library: the recipes you already have, grouped Starters (build a project)
    // then Analysis (run against one), searchable, each runnable into a
    // project's chat -- no registry required.
    private var libraryFiltered: [LocalRecipe] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return libraryRecipes }
        return libraryRecipes.filter {
            $0.name.lowercased().contains(q)
                || ($0.description ?? "").lowercased().contains(q)
                || ($0.tags ?? []).contains { $0.lowercased().contains(q) }
        }
    }

    private var libraryContent: some View {
        VStack(spacing: 0) {
            HStack(spacing: Space.sm) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Filter your recipes", text: $query)
                    .textFieldStyle(.plain)
                if loading { ProgressView().controlSize(.small) }
            }
            .padding(Space.md)
            Divider()
            if libraryFiltered.isEmpty && !loading {
                ContentUnavailableCompat(
                    title: status.isEmpty ? "No recipes" : "No matches",
                    systemImage: "book.closed",
                    description: status.isEmpty
                        ? "Import one with `commandem recipe import <file>.md`, or browse the registry in the Recipes tab."
                        : status)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 8) {
                        let starters = libraryFiltered.filter { $0.category == "starter" }
                        let analysis = libraryFiltered.filter { $0.category != "starter" }
                        if !starters.isEmpty {
                            librarySection("Starters · Build a new project", starters)
                        }
                        if !analysis.isEmpty {
                            librarySection("Analysis · Run against a project", analysis)
                        }
                    }
                    .padding(Space.md)
                }
            }
        }
    }

    @ViewBuilder private func librarySection(_ title: String, _ items: [LocalRecipe]) -> some View {
        Text(title).font(.caption.bold()).foregroundStyle(.secondary)
            .padding(.top, 4)
        ForEach(items) { libraryRow($0) }
    }

    private func libraryRow(_ r: LocalRecipe) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .top, spacing: Space.md) {
                VStack(alignment: .leading, spacing: 4) {
                    HStack(spacing: 6) {
                        Text(r.name).font(.callout.bold())
                        Text(r.builtin == true ? "builtin" : "yours")
                            .font(.caption2).padding(.horizontal, 6).padding(.vertical, 1)
                            .background((r.builtin == true ? Color.secondary : Color.accentColor).opacity(0.18), in: Capsule())
                        if let s = r.stack, !s.isEmpty {
                            Text(s).font(.caption2).foregroundStyle(.tertiary)
                        }
                        if let l = r.level, !l.isEmpty {
                            Text("· \(l)").font(.caption2).foregroundStyle(.tertiary)
                        }
                    }
                    if let d = r.description, !d.isEmpty {
                        Text(d).font(.caption).foregroundStyle(.secondary)
                    }
                    if let tags = r.tags, !tags.isEmpty {
                        Text(tags.map { "#\($0)" }.joined(separator: " "))
                            .font(.caption2).foregroundStyle(.tertiary)
                    }
                }
                Spacer(minLength: 8)
                HStack(spacing: 6) {
                    Button {
                        if expanded.contains(r.name) { expanded.remove(r.name) } else { expanded.insert(r.name) }
                    } label: {
                        Image(systemName: expanded.contains(r.name) ? "chevron.up" : "chevron.down")
                    }
                    .buttonStyle(.borderless).controlSize(.small)
                    useMenu(r)
                }
            }
            if expanded.contains(r.name) {
                Text(r.template)
                    .font(.system(.caption2, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(Space.sm)
                    .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                                   in: RoundedRectangle(cornerRadius: Radius.sm))
            }
        }
        .padding(Space.sm)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    // useMenu: copy the prompt, or render it for a project and drop it into that
    // project's chat composer (the pendingDraft tee -- the user edits + sends).
    private func useMenu(_ r: LocalRecipe) -> some View {
        Menu("Use…") {
            Button("Copy prompt") { copyToClipboard(r.template) }
            if !model.projects.isEmpty {
                Divider()
                Text("Send to a project's chat")
                ForEach(model.projects.prefix(40), id: \.name) { p in
                    Button(p.name) { Task { await sendToChat(r, project: p.name) } }
                }
            }
        }
        .menuStyle(.borderlessButton).controlSize(.small).fixedSize()
    }

    private func copyToClipboard(_ s: String) {
        #if canImport(AppKit)
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(s, forType: .string)
        #endif
        model.flash("Copied the prompt to the clipboard.")
    }

    private func sendToChat(_ r: LocalRecipe, project: String) async {
        // Render server-side (fills {{project}}/{{cwd}} from the real project);
        // {{input}} stays empty for the user to fill in the composer.
        let res = await CommandemExec.capture(commandemPath: commandemPath,
                                            ["recipe", "run", r.name, project])
        let prompt = res.ok ? res.output.trimmingCharacters(in: .whitespacesAndNewlines) : r.template
        ChatRegistry.shared.chat(for: project).pendingDraft = prompt
        model.flash("Queued \(r.name) in \(project)'s chat composer.")
    }

    private func pluginRow(_ p: DiscoverPlugin) -> some View {
        HStack(alignment: .top, spacing: Space.md) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    Text(p.slug).font(.callout.bold())
                    Text("v\(p.version)").font(.caption2).foregroundStyle(.secondary)
                    if p.featured == true {
                        Text("Featured").font(.caption2).padding(.horizontal, 6).padding(.vertical, 1)
                            .background(Color.accentColor.opacity(0.2), in: Capsule())
                    }
                    if p.official == true {
                        Text("Third-party · Version pinned").font(.caption2).padding(.horizontal, 6).padding(.vertical, 1)
                            .background(Color.green.opacity(0.2), in: Capsule())
                    } else {
                        Text("executable").font(.caption2).padding(.horizontal, 6).padding(.vertical, 1)
                            .background(Color.orange.opacity(0.2), in: Capsule())
                        Text("\(p.downloads)↓").font(.caption2).foregroundStyle(.tertiary)
                    }
                }
                if let d = p.manifest.description, !d.isEmpty {
                    Text(d).font(.caption).foregroundStyle(.secondary)
                }
                if let c = p.manifest.capabilities {
                    Text(capsLine(c)).font(.caption2).foregroundStyle(.tertiary)
                }
                if let by = p.submitter, !by.isEmpty {
                    Text("by \(by)").font(.caption2).foregroundStyle(.tertiary)
                }
            }
            Spacer(minLength: 8)
            if p.official == true {
                officialAction(p)
            } else {
                // No one-click for registry executables: review the source first.
                Button("Review & install…") { reviewPlugin = p }
                    .controlSize(.small)
            }
        }
        .padding(Space.sm)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    /// Featured plugins first (curated order), then the rest.
    @ViewBuilder private var pluginSections: some View {
        let featured = pluginResults.filter { $0.featured == true }
        let rest = pluginResults.filter { $0.featured != true }
        if !featured.isEmpty {
            Text("Featured").font(.caption.bold()).foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .leading)
            ForEach(featured) { p in pluginRow(p) }
        }
        if !rest.isEmpty {
            if !featured.isEmpty {
                Text("All plugins").font(.caption.bold()).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading).padding(.top, 4)
            }
            ForEach(rest) { p in pluginRow(p) }
        }
    }

    /// An official plugin is one click: pick a project, confirm, and the bundle is
    /// installed, verified and bound in Check mode. "Install only" skips the bind.
    @ViewBuilder private func officialAction(_ p: DiscoverPlugin) -> some View {
        if installing == p.slug {
            ProgressView().controlSize(.small)
        } else {
            Menu(p.installed == true ? "Enable for…" : "Install & enable…") {
                if !model.projects.isEmpty {
                    ForEach(model.projects.prefix(40), id: \.name) { proj in
                        Button(proj.name) { Task { await presentOfficial(OfficialTarget(slug: p.slug, project: proj.name)) } }
                    }
                    Divider()
                }
                Button("Install only") { Task { await presentOfficial(OfficialTarget(slug: p.slug, project: nil)) } }
            }
            .menuStyle(.borderlessButton).controlSize(.small).fixedSize()
        }
    }

    private func installOfficial(_ t: OfficialTarget) async {
        installing = t.slug
        defer { installing = nil }
        var args = ["plugins", "install", t.slug]
        if let project = t.project { args.append(project) }
        // --app-confirmed: the Will install pane is this app's own confirmation.
        args += ["--yes", "--app-confirmed", "--registry", effectiveRegistry]
        let r = await CommandemExec.capture(commandemPath: commandemPath, args)
        if r.ok {
            model.flash(t.project.map { "Installed \(t.slug) and turned it on for \($0) in Check mode." } ?? "Installed \(t.slug).")
            await search()
        } else {
            model.flash("Install failed: \(firstLine(r.combined))")
        }
    }

    private func capsLine(_ c: PluginCaps) -> String {
        var parts: [String] = []
        parts.append(c.network == true ? "network: yes" : "network: denied (enforced)")
        if c.write_project == true || c.write_home == true { parts.append("writes files") }
        if let e = c.exec, !e.isEmpty { parts.append("execs: " + e.joined(separator: ",")) }
        return parts.joined(separator: " · ")
    }

    // The verdict badge is the measured-DB differentiator: green measured-
    // HELPS, red HURTS, honest gray INERT/UNDERPOWERED, secondary unmeasured.
    @ViewBuilder private func verdictBadge(_ v: DiscoverSkill.SkillVerdict?) -> some View {
        let label = v?.verdict ?? "unmeasured"
        let color: Color = switch label {
        case "HELPS": .green
        case "HURTS": .red
        default: .secondary
        }
        HStack(spacing: 3) {
            if label == "HELPS", let d = v?.delta_pts {
                Text("HELPS +\(Int(d))pt")
            } else {
                Text(label)
            }
            if let m = v?.model, !m.isEmpty {
                Text("· \(m)").foregroundStyle(.tertiary)
            }
        }
        .font(.caption2)
        .padding(.horizontal, 6).padding(.vertical, 1)
        .background(color.opacity(0.18), in: Capsule())
        .foregroundStyle(label == "HELPS" ? Color.green : (label == "HURTS" ? Color.red : Color.secondary))
    }

    private func skillRow(_ sk: DiscoverSkill) -> some View {
        HStack(alignment: .top, spacing: Space.md) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    Text(sk.slug).font(.callout.bold())
                    verdictBadge(sk.verdict)
                    Text("\(sk.downloads)↓").font(.caption2).foregroundStyle(.tertiary)
                }
                if let d = sk.description, !d.isEmpty {
                    Text(d).font(.caption).foregroundStyle(.secondary)
                }
                if let by = sk.submitter, !by.isEmpty {
                    Text("by \(by)").font(.caption2).foregroundStyle(.tertiary)
                }
            }
            Spacer(minLength: 8)
            if installing == sk.slug {
                ProgressView().controlSize(.small)
            } else {
                Button("Install") { presentSkill(sk) }
                    .controlSize(.small)
            }
        }
        .padding(Space.sm)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    private func installSkill(_ sk: DiscoverSkill) async {
        installing = sk.slug
        defer { installing = nil }
        // User-level install (~/.claude/skills): the storefront's grab-it-for-
        // yourself gesture. Fleet installs stay a CLI gesture (targets + confirm).
        let res = await CommandemExec.capture(commandemPath: commandemPath,
                                            ["skills", "install", sk.slug, "--registry", effectiveRegistry])
        if res.ok {
            model.flash("Installed skill \(sk.slug) to ~/.claude/skills (all sessions on this machine).")
            await search()
        } else {
            model.flash("Install failed: \(firstLine(res.combined))")
        }
    }

    private func row(_ r: DiscoverRecipe) -> some View {
        HStack(alignment: .top, spacing: Space.md) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    Text(r.slug).font(.callout.bold())
                    if let c = r.recipe.category {
                        Text(c).font(.caption2).padding(.horizontal, 6).padding(.vertical, 1)
                            .background(Color.secondary.opacity(0.15), in: Capsule())
                    }
                    Text("\(r.downloads)↓").font(.caption2).foregroundStyle(.tertiary)
                }
                if let d = r.recipe.description, !d.isEmpty {
                    Text(d).font(.caption).foregroundStyle(.secondary)
                }
                if let tags = r.recipe.tags, !tags.isEmpty {
                    Text(tags.map { "#\($0)" }.joined(separator: " "))
                        .font(.caption2).foregroundStyle(.tertiary)
                }
                if let by = r.submitter, !by.isEmpty {
                    Text("by \(by)").font(.caption2).foregroundStyle(.tertiary)
                }
            }
            Spacer(minLength: 8)
            if installing == r.slug {
                ProgressView().controlSize(.small)
            } else {
                Button("Install") { presentRecipe(r) }
                    .controlSize(.small)
            }
        }
        .padding(Space.sm)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    private func loadForCurrentKind() async {
        if previewPlugins != nil { return }
        if kind == .library {
            await loadLibrary()
        } else if kind == .mcp {
            await loadMCP()
        } else {
            await search()
        }
    }

    // MARK: - MCP catalog (route-never-rebuild: wire any provider's MCP server)

    private func loadMCP() async {
        loading = true
        status = ""
        defer { loading = false }
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["mcp", "catalog", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let res = try? JSONDecoder().decode(MCPCatalogResult.self, from: data) else {
            mcpResults = []
            status = r.combined.isEmpty ? "Couldn't load the MCP catalog." : firstLine(r.combined)
            return
        }
        mcpResults = res.servers
    }

    private var mcpContent: some View {
        Group {
            if mcpResults.isEmpty && !loading {
                ContentUnavailableCompat(title: "No MCP servers", systemImage: "puzzlepiece.extension",
                                         description: "The catalog is empty. `commandem mcp catalog` lists what's available.")
            } else {
                ScrollView {
                    LazyVStack(spacing: 8) {
                        Text("Add a provider's MCP server to a project. The agent you dispatch (\(ChatAgentPrefs.label(ChatAgentPrefs.globalAgent))) then uses it natively. Commandem wires it; it never reimplements it.")
                            .font(.caption).foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, alignment: .leading).padding(.bottom, 2)
                        ForEach(mcpResults) { mcpRow($0) }
                    }
                    .padding(Space.md)
                }
            }
        }
        .task(id: kind) { if kind == .mcp { await loadMCP() } }
    }

    private func mcpRow(_ s: DiscoverMCP) -> some View {
        HStack(alignment: .top, spacing: Space.md) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    Text(s.title).font(.callout.bold())
                    Text(s.category).font(.caption2).padding(.horizontal, 6).padding(.vertical, 1)
                        .background(Color.accentColor.opacity(0.18), in: Capsule())
                    Text(s.remote ? "remote" : "stdio").font(.caption2).foregroundStyle(.tertiary)
                    if s.needsToken {
                        Label("token", systemImage: "key.fill").font(.caption2).foregroundStyle(.orange)
                    }
                }
                Text(s.description).font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                if let d = s.docsURL, let u = URL(string: d) {
                    LinkOpenWebLink(url: u) { Text("docs") }.buttonStyle(.link).font(.caption2)
                }
            }
            Spacer(minLength: 8)
            if model.projects.isEmpty {
                Text("no projects").font(.caption2).foregroundStyle(.tertiary)
            } else {
                Menu("Add to…") {
                    ForEach(model.projects.prefix(40), id: \.name) { p in
                        Button(p.name) {
                            presentMCP(s, project: p.name)
                        }
                    }
                }
                .menuStyle(.borderlessButton).controlSize(.small).fixedSize()
            }
        }
        .padding(Space.sm)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    private func doAddMCP(_ s: DiscoverMCP, project: String, token: String) async {
        var args = ["mcp", "add", project, s.name]
        if !token.trimmingCharacters(in: .whitespaces).isEmpty {
            args += ["--bearer", token.trimmingCharacters(in: .whitespaces)]
        }
        let r = await CommandemExec.capture(commandemPath: commandemPath, args)
        model.flash(r.ok ? "Added \(s.title) to \(project)." : firstLine(r.combined))
    }

    // MARK: - Will install

    func presentRecipe(_ r: DiscoverRecipe) {
        let prompt = r.recipe.template ?? "(The registry did not return the prompt text. Cancel and use `commandem recipe install \(r.slug)` to read it first.)"
        willInstall = WillInstallRequest(
            action: .recipe(r),
            preview: .recipe(slug: r.slug, description: r.recipe.description, prompt: prompt))
    }

    func presentSkill(_ sk: DiscoverSkill) {
        willInstall = WillInstallRequest(
            action: .skill(sk),
            preview: .skill(slug: sk.slug, description: sk.description,
                            skillMD: sk.skill_md ?? "(The registry did not return SKILL.md.)", eval: sk.eval))
    }

    func presentMCP(_ s: DiscoverMCP, project: String?) {
        mcpTokenInput = ""
        mcpProjectChoice = project ?? ""
        willInstall = WillInstallRequest(
            action: .mcp(s, project: project),
            preview: .mcp(slug: s.name, title: s.title, description: s.description, remote: s.remote,
                          command: s.command, url: s.url, envVars: s.envVars ?? [],
                          needsToken: s.needsToken, project: project))
    }

    private struct OfficialShow: Decodable {
        let plugin: DiscoverPlugin
        let commit: String?
        let archive_sha256: String?
    }

    func presentOfficial(_ t: OfficialTarget) async {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                            InstallLinkLookup.pluginArgs(slug: t.slug, registry: effectiveRegistry))
        guard r.ok, let data = r.output.data(using: .utf8),
              let d = try? JSONDecoder().decode(OfficialShow.self, from: data),
              let sha = d.archive_sha256 else {
            model.flash("Couldn't load \(t.slug): \(firstLine(r.combined))")
            return
        }
        var caps = Self.capabilityLines(d.plugin.manifest.capabilities)
        if let project = t.project {
            caps.append("Turned on for \(project) in Check mode (reports findings, never edits files).")
        }
        willInstall = WillInstallRequest(
            action: .official(t),
            preview: .plugin(slug: t.slug, version: d.plugin.version,
                             sha256: "archive " + sha + (d.commit.map { "\nupstream commit " + $0 } ?? ""),
                             description: d.plugin.manifest.description, capabilities: caps,
                             official: true, mcpTool: nil))
    }

    /// One line per capability, labeled enforced or declared, as the CLI's box.
    static func capabilityLines(_ c: PluginCaps?) -> [String] {
        let declared = "(declared, not enforced)"
        return [
            "network: " + (c?.network == true ? "YES (allowed, not confined)" : "no (ENFORCED: runs network-denied)"),
            "read project: " + (c?.read_project == true ? "YES " : "no ") + declared,
            "write project: " + (c?.write_project == true ? "YES " : "no ") + declared,
            "read support: " + (c?.read_support == true ? "YES " : "no ") + declared,
            "write support: " + (c?.write_support == true ? "YES " : "no ") + declared,
            "read home: " + (c?.read_home == true ? "YES " : "no ") + declared,
            "write home: " + (c?.write_home == true ? "YES " : "no ") + declared,
            "exec: " + ((c?.exec ?? []).isEmpty ? "none " : (c?.exec ?? []).joined(separator: ", ") + " ") + declared,
            "env: " + ((c?.env ?? []).isEmpty ? "basics only" : (c?.env ?? []).joined(separator: ", ")) + " (ENFORCED allowlist)",
        ]
    }

    @ViewBuilder private func willInstallSheet(_ req: WillInstallRequest) -> some View {
        let mcp: (server: DiscoverMCP, project: String?)? = {
            if case .mcp(let s, let p) = req.action { return (s, p) }
            return nil
        }()
        let needsProject = mcp != nil && mcp?.project == nil
        let needsToken = mcp?.server.needsToken == true
        WillInstallPane(
            preview: req.preview,
            canInstall: (!needsProject || !mcpProjectChoice.isEmpty)
                && (!needsToken || !mcpTokenInput.trimmingCharacters(in: .whitespaces).isEmpty),
            onInstall: {
                willInstall = nil
                switch req.action {
                case .recipe(let r): Task { await install(r) }
                case .skill(let sk): Task { await installSkill(sk) }
                case .official(let t): Task { await installOfficial(t) }
                case .mcp(let srv, let project):
                    let proj = project ?? mcpProjectChoice, tok = mcpTokenInput
                    Task { await doAddMCP(srv, project: proj, token: tok) }
                }
            },
            onCancel: { willInstall = nil }
        ) {
            if let mcp {
                VStack(alignment: .leading, spacing: Space.sm) {
                    if needsProject {
                        Picker("Add to project", selection: $mcpProjectChoice) {
                            Text("Choose a project").tag("")
                            ForEach(model.projects.prefix(40), id: \.name) { Text($0.name).tag($0.name) }
                        }
                    }
                    if mcp.server.needsToken {
                        if let hint = mcp.server.tokenHint, !hint.isEmpty {
                            Text(hint).font(.caption2).foregroundStyle(.secondary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        SecureField("Token", text: $mcpTokenInput).textFieldStyle(.roundedBorder)
                    }
                }
            }
        }
    }

    // MARK: - Install links (commandem://install?...)

    /// Resolve a pending link with READ-ONLY lookups, then show the Will install
    /// pane. Nothing here installs; the pane's button does.
    private func consumeInstallLink() async {
        guard previewPlugins == nil, let link = model.pendingInstallLink else { return }
        model.pendingInstallLink = nil
        model.installLinkNotice = nil
        let missing = { (what: String) in
            model.installLinkNotice = "Install link: no \(what) named \"\(link.slug)\" was found in \(effectiveRegistry)."
        }
        switch link.kind {
        case .recipe:
            kind = .recipes
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                                                InstallLinkLookup.recipeArgs(slug: link.slug, registry: effectiveRegistry))
            guard r.ok, let data = r.output.data(using: .utf8),
                  let res = try? JSONDecoder().decode(SearchResult.self, from: data) else {
                model.installLinkNotice = "Install link: couldn't reach the registry. \(firstLine(r.combined))"
                return
            }
            if let hit = res.recipes.first(where: { $0.slug == link.slug }) { presentRecipe(hit) } else { missing("recipe") }
        case .skill:
            kind = .skills
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                                                InstallLinkLookup.skillArgs(slug: link.slug, registry: effectiveRegistry))
            guard r.ok, let data = r.output.data(using: .utf8),
                  let res = try? JSONDecoder().decode(SkillSearchResult.self, from: data) else {
                model.installLinkNotice = "Install link: couldn't reach the registry. \(firstLine(r.combined))"
                return
            }
            if let hit = res.skills.first(where: { $0.slug == link.slug }) { presentSkill(hit) } else { missing("skill") }
        case .mcp:
            kind = .mcp
            let r = await CommandemExec.capture(commandemPath: commandemPath, InstallLinkLookup.mcpArgs)
            guard r.ok, let data = r.output.data(using: .utf8),
                  let res = try? JSONDecoder().decode(MCPCatalogResult.self, from: data) else {
                model.installLinkNotice = "Install link: couldn't load the MCP catalog. \(firstLine(r.combined))"
                return
            }
            mcpResults = res.servers
            if let hit = res.servers.first(where: { $0.name == link.slug }) {
                let known = link.project.flatMap { p in model.projects.contains(where: { $0.name == p }) ? p : nil }
                if link.project != nil && known == nil {
                    model.installLinkNotice = "Install link: project \"\(link.project ?? "")\" is not registered here. Pick one in the pane."
                }
                presentMCP(hit, project: known)
            } else { missing("MCP preset") }
        case .plugin:
            kind = .plugins
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                                                InstallLinkLookup.pluginArgs(slug: link.slug, registry: effectiveRegistry))
            guard r.ok else {
                model.installLinkNotice = "Install link: couldn't load plugin \"\(link.slug)\". \(firstLine(r.combined))"
                return
            }
            if let data = r.output.data(using: .utf8),
               let shown = try? JSONDecoder().decode(OfficialShow.self, from: data), shown.archive_sha256 != nil {
                let known = link.project.flatMap { p in model.projects.contains(where: { $0.name == p }) ? p : nil }
                await presentOfficial(OfficialTarget(slug: link.slug, project: known))
            } else {
                reviewSlug = ReviewSlug(slug: link.slug)
            }
        }
    }

    private func loadLibrary() async {
        loading = true
        status = ""
        defer { loading = false }
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["recipe", "ls", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let res = try? JSONDecoder().decode(LibraryResult.self, from: data) else {
            libraryRecipes = []
            status = r.combined.isEmpty ? "Couldn't list local recipes." : firstLine(r.combined)
            return
        }
        libraryRecipes = res.recipes
    }

    private func search() async {
        loading = true
        status = ""
        defer { loading = false }
        let q = query.trimmingCharacters(in: .whitespaces)
        if kind == .recipes {
            var args = ["recipe", "search", "--json", "--registry", effectiveRegistry]
            if !q.isEmpty { args.insert(q, at: 2) }
            let r = await CommandemExec.capture(commandemPath: commandemPath, args)
            guard r.ok, let data = r.output.data(using: .utf8),
                  let res = try? JSONDecoder().decode(SearchResult.self, from: data) else {
                results = []
                status = r.combined.isEmpty ? "Couldn't reach the registry." : firstLine(r.combined)
                return
            }
            results = res.recipes
            if res.count == 0 { status = "No published recipes match." }
        } else if kind == .plugins {
            var args = ["plugins", "search", "--json", "--registry", effectiveRegistry]
            if !q.isEmpty { args.insert(q, at: 2) }
            let r = await CommandemExec.capture(commandemPath: commandemPath, args)
            guard r.ok, let data = r.output.data(using: .utf8),
                  let res = try? JSONDecoder().decode(PluginSearchResult.self, from: data) else {
                pluginResults = []
                status = r.combined.isEmpty ? "Couldn't reach the registry." : firstLine(r.combined)
                return
            }
            pluginResults = res.plugins
            if res.registry_error != nil {
                status = "The plugin registry is unreachable; showing pinned upstream plugins."
            } else if res.count == 0 { status = "No published plugins match." }
        } else {
            var args = ["skills", "search", "--json", "--registry", effectiveRegistry]
            if !q.isEmpty { args.insert(q, at: 2) }
            let r = await CommandemExec.capture(commandemPath: commandemPath, args)
            guard r.ok, let data = r.output.data(using: .utf8),
                  let res = try? JSONDecoder().decode(SkillSearchResult.self, from: data) else {
                skillResults = []
                status = r.combined.isEmpty ? "Couldn't reach the registry." : firstLine(r.combined)
                return
            }
            skillResults = res.skills
            if res.count == 0 { status = "No published skills match." }
        }
    }

    private func install(_ r: DiscoverRecipe) async {
        installing = r.slug
        defer { installing = nil }
        let res = await CommandemExec.capture(commandemPath: commandemPath,
                                            ["recipe", "install", r.slug, "--yes", "--registry", effectiveRegistry])
        if res.ok {
            model.flash("Installed recipe \(r.slug). Run it: commandem recipe run \(r.slug) <project>")
            await search() // refresh download counts
        } else {
            model.flash("Install failed: \(firstLine(res.combined))")
        }
    }

    private func firstLine(_ s: String) -> String {
        s.split(separator: "\n").first.map(String.init) ?? s
    }
}

// PluginReviewSheet is the app's analog of the CLI's show-everything-then-
// confirm for EXECUTABLES: it fetches the plugin detail (capabilities, lint,
// full source) via `plugins show --json` and only then offers Install. If the
// CLI refuses an update because capabilities EXPANDED, a distinct red action
// appears to re-run with --accept-capabilities -- the expansion can never be
// accepted implicitly.
struct PluginReviewSheet: View {
    let commandemPath: String?
    let model: CommandemModel
    let registry: String
    let slug: String
    var onInstalled: () -> Void
    @Environment(\.dismiss) private var dismiss

    @State private var detail: Detail?
    @State private var loading = true
    @State private var installing = false
    @State private var status = ""
    @State private var needsCapAccept = false
    @State private var capDelta: [String] = []
    @State private var showFullSource = false

    struct Detail: Decodable {
        let plugin: Inner
        struct Inner: Decodable {
            let slug: String
            let version: String
            let manifest: DiscoverView.PluginManifest
            let script: String
            let sha256: String
            let submitter: String?
            let lint: [Lint]?
        }
    }
    struct Lint: Decodable, Identifiable {
        let severity: String
        let line: Int
        let match: String
        let note: String
        var id: String { "\(line)-\(match)" }
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Review plugin: \(slug)", systemImage: "shippingbox")
                    .font(.headline)
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()
            if loading {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let d = detail?.plugin {
                ScrollView {
                    VStack(alignment: .leading, spacing: Space.md) {
                        HStack(spacing: 8) {
                            Text("v\(d.version)").font(.callout.bold())
                            if let by = d.submitter, !by.isEmpty {
                                Text("by \(by)").font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        if let desc = d.manifest.description { Text(desc).font(.callout) }
                        Text("Will install").font(.headline)
                        WillInstallSections(preview: .plugin(
                            slug: d.slug, version: d.version, sha256: d.sha256,
                            description: nil, capabilities: DiscoverView.capabilityLines(d.manifest.capabilities),
                            official: false, mcpTool: d.manifest.mcp_tool))

                        if let lint = d.lint, !lint.isEmpty {
                            Text("Lint findings").font(.headline)
                            ForEach(lint) { f in
                                Text("[\(f.severity.uppercased())] line \(f.line): \(f.match) · \(f.note)")
                                    .font(.caption)
                                    .foregroundStyle(StatusPalette.color(f.severity == "red" ? .bad : .warn))
                            }
                        }

                        Text("Full source (this is exactly what will run)").font(.headline)
                        // Audit #4: up to 512KB of plugin source as one Text.
                        // The review CONTRACT (see the full source before
                        // install) survives: the remainder expands in chunks.
                        let srcSlice = DisplaySlice.head(d.script,
                                                         cap: showFullSource ? .max : DisplaySlice.cap)
                        if srcSlice.hidden > 0 {
                            Button("Show remaining \(srcSlice.hidden) chars (layout may be slow)") {
                                showFullSource = true
                            }
                            .font(.caption)
                        }
                        Text(String(srcSlice.shown))
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(Space.sm)
                            .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                                           in: RoundedRectangle(cornerRadius: Radius.sm))
                    }
                    .padding()
                }
                Divider()
                HStack {
                    Text("Runs with your user account's permissions; network is denied by the runtime when declared off.")
                        .font(.caption2).foregroundStyle(.secondary)
                    Spacer()
                    if needsCapAccept && !capDelta.isEmpty {
                        VStack(alignment: .leading, spacing: 1) {
                            Text("Wants MORE than installed:").font(.caption2).foregroundStyle(.orange)
                            ForEach(capDelta, id: \.self) { Text($0).font(.caption2.monospaced()).foregroundStyle(.orange) }
                        }
                    } else if !status.isEmpty {
                        Text(status).font(.caption).foregroundStyle(.red)
                    }
                    if installing { ProgressView().controlSize(.small) }
                    if needsCapAccept {
                        Button("Accept expanded capabilities + install", role: .destructive) {
                            Task { await install(acceptCaps: true) }
                        }
                        .disabled(installing)
                    } else {
                        Button("Install") { Task { await install(acceptCaps: false) } }
                            .buttonStyle(.borderedProminent)
                            .disabled(installing)
                    }
                }
                .padding()
            } else {
                ContentUnavailableCompat(title: "Couldn't load the plugin",
                                         systemImage: "shippingbox",
                                         description: status)
            }
        }
        .frame(minWidth: 620, idealWidth: 700, minHeight: 480, idealHeight: 620)
        .task {
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                                              ["plugins", "show", slug, "--json", "--registry", registry])
            if r.ok, let data = r.output.data(using: .utf8),
               let d = try? JSONDecoder().decode(Detail.self, from: data) {
                detail = d
            } else {
                status = r.combined.split(separator: "\n").first.map(String.init) ?? "fetch failed"
            }
            loading = false
        }
    }

    private func install(acceptCaps: Bool) async {
        installing = true
        defer { installing = false }
        // Pin the exact version + sha we reviewed: if a newer version was
        // approved between review and install, the CLI refuses (re-review).
        var args = ["plugins", "install", slug, "--yes", "--registry", registry]
        if let d = detail?.plugin {
            args += ["--version", d.version, "--expect-sha", d.sha256]
        }
        if acceptCaps { args.append("--accept-capabilities") }
        let r = await CommandemExec.capture(commandemPath: commandemPath, args)
        if r.ok {
            model.flash("Installed plugin \(slug). Run it: commandem \(slug)")
            onInstalled()
            dismiss()
        } else if r.combined.contains("capability expansion") {
            needsCapAccept = true
            capDelta = r.combined.split(separator: "\n").map(String.init).filter { $0.trimmingCharacters(in: .whitespaces).hasPrefix("+ ") }
            status = "This update asks for MORE capabilities than the installed version."
        } else {
            status = r.combined.split(separator: "\n").first.map(String.init) ?? "install failed"
        }
    }
}

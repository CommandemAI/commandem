import SwiftUI

// DiscoverView is the community-recipe dashboard: browse + install recipes from
// a recipe registry (the self-hostable `polaris registry` service). The app owns
// no registry logic -- it shells `polaris recipe search --json` to browse and
// `polaris recipe install <slug> --yes` to install; the Go core is the source of
// truth. Install shows the recipe and confirms first (a recipe is a prompt that
// will drive your agent) -- the UI analog of the CLI's confirm-before-write.
struct DiscoverView: View {
    let polarisPath: String?
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss
    @AppStorage("polaris.recipeRegistry") private var registry = ""

    @State private var query = ""
    @State private var results: [DiscoverRecipe] = []
    @State private var loading = false
    @State private var status = ""
    @State private var installing: String?
    @State private var confirmInstall: DiscoverRecipe?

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
        }
    }
    private struct SearchResult: Decodable { let recipes: [DiscoverRecipe]; let count: Int }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Discover recipes", systemImage: "square.grid.2x2")
                    .font(.title2).bold()
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()
            if registry.isEmpty {
                needsRegistry
            } else {
                content
            }
        }
        .frame(minWidth: 560, idealWidth: 660, minHeight: 460, idealHeight: 580)
        .task { if !registry.isEmpty { await search() } }
        .confirmationDialog(
            confirmInstall.map { "Install \($0.slug)?" } ?? "",
            isPresented: Binding(get: { confirmInstall != nil },
                                 set: { if !$0 { confirmInstall = nil } }),
            titleVisibility: .visible) {
            Button("Install") { if let r = confirmInstall { Task { await install(r) } } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("A recipe is a prompt that will drive your coding agent when you run it. Install it into your library?")
        }
    }

    private var needsRegistry: some View {
        VStack(spacing: Space.md) {
            Image(systemName: "antenna.radiowaves.left.and.right")
                .font(.largeTitle).foregroundStyle(.secondary)
            Text("No recipe registry set").font(.headline)
            Text("Set a registry URL in Settings → Integrations, or run your own with `polaris registry serve`.")
                .font(.callout).foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
            TextField("https://recipes.example.com", text: $registry)
                .textFieldStyle(.roundedBorder).frame(maxWidth: 360)
                .onSubmit { Task { await search() } }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity).padding()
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
            if results.isEmpty && !loading {
                ContentUnavailableCompat(
                    title: status.isEmpty ? "No recipes yet" : "No matches",
                    systemImage: "square.grid.2x2",
                    description: "Search the registry, or `polaris recipe publish` to contribute one.")
            } else {
                ScrollView {
                    LazyVStack(spacing: 8) {
                        ForEach(results) { r in row(r) }
                    }
                    .padding(Space.md)
                }
            }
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
                Button("Install") { confirmInstall = r }
                    .controlSize(.small)
            }
        }
        .padding(Space.sm)
        .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    private func search() async {
        loading = true
        status = ""
        defer { loading = false }
        var args = ["recipe", "search", "--json", "--registry", registry]
        let q = query.trimmingCharacters(in: .whitespaces)
        if !q.isEmpty { args.insert(q, at: 2) }
        let r = await PolarisExec.capture(polarisPath: polarisPath, args)
        guard r.ok, let data = r.output.data(using: .utf8),
              let res = try? JSONDecoder().decode(SearchResult.self, from: data) else {
            results = []
            status = r.combined.isEmpty ? "Couldn't reach the registry." : firstLine(r.combined)
            return
        }
        results = res.recipes
        if res.count == 0 { status = "No published recipes match." }
    }

    private func install(_ r: DiscoverRecipe) async {
        installing = r.slug
        defer { installing = nil }
        let res = await PolarisExec.capture(polarisPath: polarisPath,
                                            ["recipe", "install", r.slug, "--yes", "--registry", registry])
        if res.ok {
            model.flash("Installed recipe \(r.slug). Run it: polaris recipe run \(r.slug) <project>")
            await search() // refresh download counts
        } else {
            model.flash("Install failed: \(firstLine(res.combined))")
        }
    }

    private func firstLine(_ s: String) -> String {
        s.split(separator: "\n").first.map(String.init) ?? s
    }
}

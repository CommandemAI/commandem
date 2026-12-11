import SwiftUI

// SessionGraphView visualizes a project's conversation graph -- the thing the
// CLI's `sessions --graph` produces, finally made navigable. It renders the
// branch lineage (fork/rewind) as an indented tree and the topical similarity
// edges as "related" sub-lines, and a click on any session resumes it in chat.
// This is what makes the Fork/Rewind work (and the dual-pane review split)
// visible instead of buried in a flat session picker.
//
// Pure renderer, like everything else in this shell: it shells
// `commandem sessions --graph <project> --json` and draws the result. The graph
// (lineage inference + semantic similarity) is computed Go-side.

struct SessionGraphNode: Decodable, Identifiable, Sendable {
    let id: String
    var session_id: String? = nil // provider-owned id when id is Matrix-scoped
    let title: String?
    let root: Bool
    let source: String?  // "claude" | "codex" | "gemini"
    var account: String? = nil // provider profile that owns this transcript
    var model: String? = nil   // historical provider model; nil means unknown
    var runtime: String? = nil // claude-code | codex-cli | gemini-cli
    let project: String? // owning repo (set in the combined --all graph)
    // Classic graph-algorithm insights (Go-side, deterministic). Decoded
    // tolerantly so an older graph JSON without them still renders.
    let degree: Int?     // undirected edge count (centrality)
    let hub: Bool?       // highest-degree node(s)
    let community: Int?  // weakly-connected component id (0-based)
    let roadmap_refs: [String]?
}

struct SessionResumeTarget: Equatable {
    let project: String
    let session: String
    let provider: String
    let account: String
}

extension SessionGraphNode {
    var resumeTarget: SessionResumeTarget? {
        guard let project, !project.isEmpty else { return nil }
        return SessionResumeTarget(project: project, session: session_id ?? id,
                                   provider: source ?? "claude", account: account ?? "default")
    }
}

struct SessionGraphEdge: Decodable, Sendable {
    let parent: String
    let child: String
    let kind: String?
    let weight: Double?
    var baseline_weight: Double? = nil
    var score_source: String? = nil
}

struct SessionEvidenceEdge: Decodable {
    let session: String
    let kind: String
    let id: String
    let label: String?
    let confidence: String
}

struct SessionGraphBuildStats: Decodable {
    let duration_ms: Int
    let generation_ms: Int?
    let embedding_cache_hits: Int
    let embedding_cache_misses: Int
    let feature_cache_hits: Int?
    let feature_cache_misses: Int?
    let index_state: String?
    let index_reason: String?
    let index_updated_at: String?
}

struct SessionGraphData: Decodable {
    let nodes: [SessionGraphNode]
    let edges: [SessionGraphEdge]
    var evidence_edges: [SessionEvidenceEdge]? = nil
    var build_stats: SessionGraphBuildStats? = nil
}

struct SessionGraphView: View {
    let project: String
    var commandemPath: String?
    var onOpenSession: (String, String, String) -> Void
    private let preview: SessionGraphData?
    private let pickerNamespace: String?
    private let onGoToHolder: (ChatResumeGuard.Refusal) -> Void

    @State private var data: SessionGraphData?
    @State private var loading = true
    @State private var loadError: String?

    init(project: String, commandemPath: String?,
         pickerNamespace: String? = nil,
         onGoToHolder: @escaping (ChatResumeGuard.Refusal) -> Void = { _ in },
         onOpenSession: @escaping (String, String, String) -> Void,
         preview: SessionGraphData? = nil) {
        self.project = project
        self.commandemPath = commandemPath
        self.onOpenSession = onOpenSession
        self.preview = preview
        self.pickerNamespace = pickerNamespace
        self.onGoToHolder = onGoToHolder
        _data = State(initialValue: preview)
        _loading = State(initialValue: preview == nil)
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label(ProductWorkspace.matrix.title, systemImage: ProductWorkspace.matrix.systemImage)
                    .font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button { Task { await load(force: true) } } label: { Image(systemName: "arrow.clockwise") }
                    .buttonStyle(.borderless).help("Reload the \(ProductWorkspace.matrix.title)")
                    .accessibilityLabel("Reload \(ProductWorkspace.matrix.title)")
            }
            .padding(.horizontal, Space.sm).padding(.vertical, Space.xs)
            .themedSurface(.surface, fallback: .bar)
            Divider()
            content
        }
        .providerColourPreference()
        .task(id: project) {
            if preview == nil { await load() }
        }
    }

    @ViewBuilder private var content: some View {
        if loading {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let loadError {
            VStack(spacing: 6) {
                Image(systemName: "exclamationmark.triangle").font(.title).foregroundStyle(.secondary)
                Text(loadError).font(.caption).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let data, !data.nodes.isEmpty {
            graph(data)
        } else {
            VStack(spacing: 6) {
                Image(systemName: "bubble.left.and.bubble.right").font(.largeTitle).foregroundStyle(.tertiary)
                Text("No conversations in the \(ProductWorkspace.matrix.title) yet").font(.callout).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func graph(_ data: SessionGraphData) -> some View {
        // Index helpers.
        let title = Self.titleIndex(data.nodes)
        let branch = data.edges.filter { $0.kind == "branch" || $0.kind == "handoff" }
        let similar = data.edges.filter { $0.kind == "similar" }
        let evidenceCount = Dictionary(grouping: data.evidence_edges ?? [], by: \.session).mapValues(\.count)
        // child -> parent (branch lineage)
        let parentOf = Dictionary(branch.map { ($0.child, $0.parent) }, uniquingKeysWith: { a, _ in a })
        let lineageKind = Dictionary(branch.map { ($0.child, $0.kind ?? "branch") },
                                     uniquingKeysWith: { a, _ in a })
        // node -> [(otherID, weight)] strongest first (similarity)
        var relatedOf: [String: [(String, Double)]] = [:]
        for e in similar {
            let w = e.weight ?? 0
            relatedOf[e.parent, default: []].append((e.child, w))
            relatedOf[e.child, default: []].append((e.parent, w))
        }
        for k in relatedOf.keys { relatedOf[k]?.sort { $0.1 > $1.1 } }

        let ownership = pickerNamespace.map { _ in SessionPickerOwnership.snapshot() }
        return ScrollView {
            LazyVStack(alignment: .leading, spacing: Space.sm) {
                ForEach(data.nodes) { node in
                    let session = node.session_id ?? node.id
                    let refusal = pickerNamespace.flatMap { ownership?.refusal(for: session, excluding: $0) }
                    SessionPickerChoice(refusal: refusal, select: {
                        onOpenSession(session, node.source ?? "claude", node.account ?? "default")
                    }, go: {
                        if let refusal { onGoToHolder(refusal) }
                    }) {
                        VStack(alignment: .leading, spacing: 2) {
                            HStack(spacing: 6) {
                                Image(systemName: node.root ? "circle.fill" : "arrow.triangle.branch")
                                    .font(.caption2)
                                    .foregroundStyle(node.root ? Color.secondary : Color.accentColor)
                                Text(title[node.id] ?? node.id.prefix(8).description)
                                    .font(.callout).lineLimit(1).foregroundStyle(.primary)
                                Spacer(minLength: 0)
                                sourceBadge(node.source, account: node.account)
                                Text(node.id.prefix(6))
                                    .font(.caption2.monospaced()).foregroundStyle(.tertiary)
                            }
                            Text(identityLine(node))
                                .font(.caption2).foregroundStyle(.tertiary).lineLimit(1)
                            if let count = evidenceCount[node.id], count > 0 {
                                Label("\(count) evidence link\(count == 1 ? "" : "s")", systemImage: "checkmark.seal")
                                    .font(.caption2).foregroundStyle(.secondary)
                            }
                            if let p = parentOf[node.id], let pt = title[p] {
                                Text(lineageKind[node.id] == "handoff"
                                     ? "↳ handed off from \(pt)"
                                     : "↳ forked from \(pt)")
                                    .font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                            }
                            if let rels = relatedOf[node.id], let top = rels.first, let rt = title[top.0] {
                                Text("~ related: \(rt) (\(String(format: "%.2f", top.1)))")
                                    .font(.caption2).foregroundStyle(.tertiary).lineLimit(1)
                            }
                            if let refs = node.roadmap_refs, !refs.isEmpty {
                                Label(refs.prefix(3).joined(separator: " · "), systemImage: "map")
                                    .font(.caption2.weight(.medium))
                                    .foregroundStyle(Color.accentColor)
                                    .lineLimit(1)
                            }
                        }
                        .padding(Space.sm)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                                       in: RoundedRectangle(cornerRadius: Radius.md))
                    }
                    .buttonStyle(.plain)
                    .help("Open this \(ChatAgentPrefs.label(node.source ?? "claude")) session in chat")
                }
            }
            .padding(Space.sm)
        }
    }

    // sourceBadge tags each node with the agent that produced it, so a
    // cross-agent graph (claude + codex + gemini) is legible at a glance.
    private func sourceBadge(_ source: String?, account: String?) -> some View {
        SessionGraphSourceBadge(source: source, account: account)
            .providerElevatedFillGround(fallbackOpacity: 0.06)
    }

    /// Node id -> display title. Decoded graph data may repeat an id, so the
    /// first node wins; this must never trap (a view body calls it).
    static func titleIndex(_ nodes: [SessionGraphNode]) -> [String: String] {
        Dictionary(nodes.map { ($0.id, displayTitle($0)) }, uniquingKeysWith: { first, _ in first })
    }

    private static func displayTitle(_ n: SessionGraphNode) -> String {
        let t = (n.title ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return t.isEmpty ? "(untitled)" : t
    }

    private func identityLine(_ n: SessionGraphNode) -> String {
        let runtime = n.runtime?.isEmpty == false ? n.runtime! : "runtime unknown"
        let model = n.model?.isEmpty == false ? n.model! : "model unknown"
        return "\(runtime) · \(model)"
    }

    private func load(force: Bool = false) async {
        loadError = nil
        // Serve the cached graph INSTANTLY (no spinner) on a repeat open; a
        // recent-enough entry skips the re-fetch entirely, otherwise we
        // stale-while-revalidate. `force` (the reload button) always refetches.
        if let hit = SessionGraphCache.cached(project) {
            data = hit.data
            loading = false
            if hit.fresh && !force { return }
        } else {
            loading = true
        }
        let res = await CommandemExec.capture(commandemPath: commandemPath,
                                            ["sessions", "--graph", project, "--json"])
        loading = false
        guard res.ok, let json = res.output.data(using: .utf8) else {
            if data == nil { // keep showing the cached graph if we have one
                loadError = res.combined.isEmpty ? "Couldn't load the \(ProductWorkspace.matrix.title)." :
                    res.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            return
        }
        do {
            let fresh = try JSONDecoder().decode(SessionGraphData.self, from: json)
            data = fresh
            SessionGraphCache.set(project, fresh)
        } catch {
            if data == nil {
                loadError = "Couldn't parse the \(ProductWorkspace.matrix.title): \(error.localizedDescription)"
            }
        }
    }
}

// SessionGraphCache is a process-wide, stale-while-revalidate cache of the
// decoded `sessions --graph` result, keyed by project (or "" for the
// cross-project graph). A repeat open renders instantly from cache; a
// fresh-window hit skips the subprocess entirely. Bounded by the project count
// (one entry each), so no eviction needed.
enum SessionGraphCache {
    private struct Entry { let data: SessionGraphData; let at: Date }
    private static var store: [String: Entry] = [:]
    private static let lock = NSLock()
    private static let freshWindow: TimeInterval = 20

    static func cached(_ key: String) -> (data: SessionGraphData, fresh: Bool)? {
        lock.lock(); defer { lock.unlock() }
        guard let e = store[key] else { return nil }
        return (e.data, Date().timeIntervalSince(e.at) < freshWindow)
    }

    static func set(_ key: String, _ data: SessionGraphData) {
        lock.lock(); defer { lock.unlock() }
        store[key] = Entry(data: data, at: Date())
    }
}

/// Small identity leaf; owning the appearance here avoids a root-window
/// subscription. Off is neutral; labels remain the non-colour identity channel.
struct SessionGraphSourceBadge: View {
    let source: String?
    let account: String?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.transcriptLook) private var look
    @Environment(\.transcriptPalette) private var providerPalette
    @Environment(\.providerFillGround) private var providerGround

    var body: some View {
        let palette = providerPalette ?? TranscriptPalette.current(dark: scheme == .dark)
        let ground = providerGround ?? providerPalette?.background ?? ProviderIdentityPalette.windowGround(dark: scheme == .dark)
        if let s = source, !s.isEmpty,
           s != "claude" || (account != nil && account != "default") {
            Text(account.flatMap { $0 == "default" ? nil : "\(s) · \($0)" } ?? s)
                .font(.caption2)
                .foregroundStyle(ProviderIdentityPalette.textFill(s, dark: scheme == .dark,
                    level: look.colour, background: ground, fillOpacity: 0.18, normal: .secondary).style)
                .padding(.horizontal, Space.xs).padding(.vertical, 1)
                .background { Capsule().fill(ProviderIdentityPalette.fill(s, dark: scheme == .dark,
                    level: look.colour, context: palette.providerSeeds,
                    background: ground).style).opacity(0.18) }
        }
    }
}

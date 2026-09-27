import SwiftUI

struct MatrixIndexStatusPresentation: Equatable {
    let title: String
    let systemImage: String
    let warning: Bool
    let help: String
}

// AllSessionsGraphView is the GLOBAL session graph: the combined map across
// every project AND every agent (claude/codex/gemini), from
// `commandem sessions --graph --all --json`. Its payoff is the cross-PROJECT
// connections -- the same topic worked on in different repos -- which a
// per-project graph can't show. Pure renderer (shells the CLI, draws the
// result); clicking a connection jumps the main window to that project.
struct AllSessionsGraphView: View {
    static let cachedLoadArguments = ["sessions", "--graph", "--all", "--cached", "--json"]
    static let refreshLoadArguments = ["sessions", "--graph", "--all", "--json"]
    static func loadArguments(force: Bool) -> [[String]] {
        force ? [refreshLoadArguments] : [cachedLoadArguments, refreshLoadArguments]
    }
    var commandemPath: String?
    var onSelectProject: (String) -> Void
    var onOpenSession: (SessionGraphNode) -> Void
    private let preview: SessionGraphData?

    @Environment(\.dismiss) private var dismiss
    @State private var data: SessionGraphData?
    // Derived graph model (source counts, project count, cross-project
    // connections) computed ONCE when data is set -- not in graph(_:), which
    // body calls on every eval (hover, toggle). Recomputing the dictionaries +
    // sorted edge list per eval was the render cost the perf audit flagged.
    @State private var derived: GraphDerived?
    @State private var loading = true
    @State private var loadError: String?
    @State private var analysis: String?
    @State private var analyzing = false
    @State private var showAnalysis = false
    @State private var learningMessage: String?
    @State private var labelingQueue: MatrixLabelQueueResponse?
    @State private var showLabelingQueue = false

    init(commandemPath: String?, preview: SessionGraphData? = nil,
         onSelectProject: @escaping (String) -> Void,
         onOpenSession: @escaping (SessionGraphNode) -> Void = { _ in }) {
        self.commandemPath = commandemPath
        self.onSelectProject = onSelectProject
        self.onOpenSession = onOpenSession
        self.preview = preview
        _data = State(initialValue: preview)
        _derived = State(initialValue: preview.map(Self.derive))
        _loading = State(initialValue: preview == nil)
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Label(showAnalysis ? "\(ProductWorkspace.matrix.title) analysis" : ProductWorkspace.matrix.title,
                          systemImage: showAnalysis ? "sparkles" : ProductWorkspace.matrix.systemImage)
                        .font(.headline)
                    if !showAnalysis {
                        Text(ProductWorkspace.matrix.explanation)
                            .font(.caption).foregroundStyle(.secondary)
                    }
                }
                Spacer()
                // Analyze <-> Graph toggle. In graph mode it runs the LLM
                // analysis (`sessions --graph --all --analyze`); in analysis
                // mode it flips back to the graph.
                Button {
                    if showAnalysis { showAnalysis = false } else { Task { await analyze() } }
                } label: {
                    Image(systemName: showAnalysis ? "point.3.connected.trianglepath.dotted" : "sparkles")
                }
                .buttonStyle(.borderless)
                .help(showAnalysis ? "Back to \(ProductWorkspace.matrix.title)" : "AI analysis of cross-project work")
                .accessibilityLabel(showAnalysis ? "Back to \(ProductWorkspace.matrix.title)" : "Analyze \(ProductWorkspace.matrix.title)")
                .disabled(analyzing || loading)
                Menu {
                    Button("Label training pairs…") {
                        Task { await openLabelingQueue() }
                    }
                    Button("Train from feedback") {
                        Task { await updateLearning(["--train-links"]) }
                    }
                    Button("Use deterministic scoring") {
                        Task { await updateLearning(["--rollback-learning"]) }
                    }
                } label: { Image(systemName: "brain.head.profile") }
                .menuStyle(.borderlessButton)
                .help("Train or roll back local Matrix relationship scoring")
                if !showAnalysis {
                    Button { Task { await load(force: true) } } label: { Image(systemName: "arrow.clockwise") }
                        .buttonStyle(.borderless).help("Reload").accessibilityLabel("Reload")
                }
                Button { dismiss() } label: { Image(systemName: "xmark.circle.fill").font(.title3) }
                    .buttonStyle(.borderless).help("Close").accessibilityLabel("Close")
                    .keyboardShortcut(.cancelAction)
            }
            .padding(Space.md)
            Divider()
            content
        }
        .frame(minWidth: 900, idealWidth: 1180, maxWidth: .infinity,
               minHeight: 640, idealHeight: 840, maxHeight: .infinity)
        .task {
            if preview == nil { await load() }
        }
        .sheet(isPresented: $showLabelingQueue) {
            if let labelingQueue {
                MatrixLabelingSheet(commandemPath: commandemPath, initial: labelingQueue)
            }
        }
    }

    @ViewBuilder private var content: some View {
        if showAnalysis {
            analysisView
        } else if loading {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let loadError {
            VStack(spacing: 6) {
                Image(systemName: "exclamationmark.triangle").font(.title).foregroundStyle(.secondary)
                Text(loadError).font(.caption).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let data, let derived {
            graph(data, derived)
        }
    }

    @ViewBuilder private var analysisView: some View {
        if analyzing {
            VStack(spacing: Space.sm) {
                ProgressView()
                Text("Analyzing cross-project work… (LLM, ~30s)")
                    .font(.caption).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let analysis {
            ScrollView {
                MarkdownText(text: analysis)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(Space.lg)
            }
        } else {
            Text("No analysis yet.").foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    // analyze runs the LLM over the combined cross-project graph (cached until
    // the graph is reloaded). Switches the view into analysis mode.
    private func analyze() async {
        showAnalysis = true
        if analysis != nil { return }
        analyzing = true
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["sessions", "--graph", "--all", "--analyze"])
        analysis = (r.ok && !r.output.isEmpty)
            ? r.output
            : "Analysis failed.\n\n" + (r.combined.isEmpty ? "(no output)" : r.combined)
        analyzing = false
    }

    private func graph(_ data: SessionGraphData, _ d: GraphDerived) -> some View {
        let bySource = d.bySource
        let projects = d.projectCount
        let conns = d.conns
        let canvas = SessionGraphCanvas(data: data, onSelect: onOpenSession)
        return VStack(spacing: 0) {
            HStack {
                Text("\(data.nodes.count) sessions across \(projects) projects "
                     + "(claude \(bySource["claude"] ?? 0), codex \(bySource["codex"] ?? 0), gemini \(bySource["gemini"] ?? 0))")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer()
                if let stats = data.build_stats {
                    Text(String(format: "%.2f s · %d reused", Double(stats.duration_ms) / 1000,
                                (stats.feature_cache_hits ?? 0) + stats.embedding_cache_hits))
                        .font(.caption2.monospacedDigit()).foregroundStyle(.tertiary)
                        .help("End-to-end Matrix build duration and reused local session features/embeddings")
                    if let state = stats.index_state, state != "fresh" {
                        let presentation = Self.indexStatusPresentation(stats)
                        Label(presentation.title, systemImage: presentation.systemImage)
                            .font(.caption2)
                            .foregroundStyle(presentation.warning ? .orange : .secondary)
                            .help(presentation.help)
                    }
                }
                if let learningMessage {
                    Text(learningMessage).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                }
            }
            .padding(.horizontal, Space.md).padding(.top, Space.sm).padding(.bottom, Space.xs)

            // The actual node-link map (force-directed): nodes are sessions
            // colored by project, edges are branch/similar links. Hover a node
            // for its title; click a node (or a legend chip) to jump to its
            // project.
            canvas
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .themedSurface(.inset,
                               fallback: Color(nsColor: .textBackgroundColor).opacity(0.5))

            if !canvas.legend.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: Space.md) {
                        // A tiny note for the classic-graph cues: the accent ring
                        // marks the hub (most-connected session).
                        HStack(spacing: Space.xs) {
                            Circle().strokeBorder(Color.accentColor, lineWidth: 1.5).frame(width: 9, height: 9)
                            Text("hub").font(.caption2).foregroundStyle(.secondary)
                        }
                        ForEach(canvas.legend, id: \.project) { item in
                            Button { onSelectProject(item.project) } label: {
                                HStack(spacing: Space.xs) {
                                    Circle().fill(item.color).frame(width: 8, height: 8)
                                    Text(item.project).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                                }
                            }
                            .buttonStyle(.plain).help("Jump to \(item.project)")
                        }
                    }
                    .padding(.horizontal, Space.md).padding(.vertical, 6)
                }
                Divider()
            }

            // The cross-project connections, kept as a readable detail list
            // beneath the map.
            if conns.isEmpty {
                Text("No cross-project connections found.")
                    .font(.caption).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("Related conversations across different projects")
                            .font(.caption).bold().foregroundStyle(.secondary)
                        ForEach(conns.prefix(60)) { c in
                            Button {
                                if let node = data.nodes.first(where: { $0.id == c.ida }) { onOpenSession(node) }
                                else { onSelectProject(c.pa) }
                            } label: {
                                HStack(spacing: 6) {
                                    tag(c.pa); Text(trunc(c.ta)).lineLimit(1)
                                    Image(systemName: "arrow.left.arrow.right").font(.caption2).foregroundStyle(.tertiary)
                                    tag(c.pb); Text(trunc(c.tb)).lineLimit(1)
                                    Spacer(minLength: 0)
                                    Text(String(format: "%.2f", c.w)).font(.caption2.monospacedDigit()).foregroundStyle(.tertiary)
                                }
                                .font(.callout)
                                .padding(.vertical, Space.xs).padding(.horizontal, 6)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                                               in: RoundedRectangle(cornerRadius: Radius.sm))
                            }
                            .buttonStyle(.plain)
                            .help("Jump to \(c.pa)")
                            .contextMenu {
                                Button("Mark related") {
                                    Task { await recordFeedback(c, related: true) }
                                }
                                Button("Mark unrelated") {
                                    Task { await recordFeedback(c, related: false) }
                                }
                            }
                        }
                    }
                    .padding(Space.md)
                }
                .frame(maxHeight: 170)  // bounded-scroller: <=60 cheap rows (conns.prefix(60)), own sheet host
            }
        }
    }

    private func tag(_ s: String) -> some View {
        Text(s).font(.caption2).foregroundStyle(.secondary)
            .padding(.horizontal, Space.xs).padding(.vertical, 1)
            .background(Color.accentColor.opacity(0.15), in: Capsule())
    }

    private func trunc(_ s: String) -> String {
        s.count > 44 ? String(s.prefix(43)) + "…" : s
    }

    private func recordFeedback(_ c: GraphConn, related: Bool) async {
        let result = await CommandemExec.capture(commandemPath: commandemPath,
            ["sessions", "--graph", "--label", related ? "related" : "unrelated",
             "--from", c.ida, "--to", c.idb, "--score", String(c.feedbackWeight)]
            + (c.sharedFile ? ["--shared-file"] : [])
            + (c.sharedMission ? ["--shared-mission"] : [])
            + (c.sameModel ? ["--same-model"] : [])
            + (c.crossProvider ? ["--cross-provider"] : []))
        learningMessage = result.ok ? result.output.trimmingCharacters(in: .whitespacesAndNewlines) : "Couldn't record feedback"
    }

    private func updateLearning(_ arguments: [String]) async {
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                  ["sessions", "--graph"] + arguments)
        learningMessage = (result.ok ? result.output : result.combined)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        if result.ok { await load(force: true) }
    }

    private func openLabelingQueue() async {
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                  ["sessions", "--graph", "--all", "--label-queue", "-n", "40", "--json"])
        guard result.ok, let data = result.output.data(using: .utf8),
              let response = try? JSONDecoder().decode(MatrixLabelQueueResponse.self, from: data) else {
            learningMessage = "Couldn't load the Matrix labeling queue"
            return
        }
        labelingQueue = response
        showLabelingQueue = true
    }

    // A cross-project "similar" connection, de-duped + strongest-first.
    struct GraphConn: Identifiable {
        // Stable content-derived id (a fresh UUID() would change every eval).
        var id: String { pa + "\u{1}" + ta + "\u{1}" + pb + "\u{1}" + tb }
        let ida, pa, ta, idb, pb, tb: String
        let w: Double
        let feedbackWeight: Double
        let sharedFile, sharedMission, sameModel, crossProvider: Bool
    }

    // Precomputed render model: everything graph(_:) used to derive per body eval.
    struct GraphDerived {
        let bySource: [String: Int]
        let projectCount: Int
        let conns: [GraphConn]
    }

    // Pure derivation, run once per data load (off the render path).
    static func derive(_ data: SessionGraphData) -> GraphDerived {
        let title = Dictionary(uniqueKeysWithValues: data.nodes.map { ($0.id, $0.title ?? "(untitled)") })
        let project = Dictionary(uniqueKeysWithValues: data.nodes.map { ($0.id, $0.project ?? "") })
        let node = Dictionary(uniqueKeysWithValues: data.nodes.map { ($0.id, $0) })
        var evidence: [String: Set<String>] = [:]
        for item in data.evidence_edges ?? [] where item.kind == "file" || item.kind == "mission" {
            evidence[item.session, default: []].insert(item.kind + "\u{0}" + item.id)
        }
        func shares(_ kind: String, _ a: String, _ b: String) -> Bool {
            let prefix = kind + "\u{0}"
            return (evidence[a] ?? []).contains { $0.hasPrefix(prefix) && (evidence[b] ?? []).contains($0) }
        }
        var bySource: [String: Int] = [:]
        var projects = Set<String>()
        for n in data.nodes {
            bySource[n.source ?? "claude", default: 0] += 1
            if let p = n.project, !p.isEmpty { projects.insert(p) }
        }
        // Cross-project similar edges, de-duped (a templated prompt repeated
        // across repos is not an insight), strongest first.
        var conns: [GraphConn] = []
        for e in data.edges where (e.kind ?? "") == "similar" {
            let pa = project[e.parent] ?? "", pb = project[e.child] ?? ""
            guard !pa.isEmpty, pa != pb else { continue }
            let ta = title[e.parent] ?? "", tb = title[e.child] ?? ""
            if ta.prefix(32).lowercased() == tb.prefix(32).lowercased() { continue }
            let a = node[e.parent], b = node[e.child]
            let shownWeight = e.weight ?? 0
            let feedbackWeight = e.score_source == nil
                ? shownWeight
                : (e.baseline_weight ?? shownWeight)
            conns.append(GraphConn(ida: e.parent, pa: pa, ta: ta,
                                   idb: e.child, pb: pb, tb: tb, w: shownWeight,
                                   feedbackWeight: feedbackWeight,
                                   sharedFile: shares("file", e.parent, e.child),
                                   sharedMission: shares("mission", e.parent, e.child),
                                   sameModel: a?.model?.isEmpty == false && a?.model == b?.model,
                                   crossProvider: a?.source?.isEmpty == false && a?.source != b?.source))
        }
        conns.sort { $0.w > $1.w }
        return GraphDerived(bySource: bySource, projectCount: projects.count, conns: conns)
    }

    private func load(force: Bool = false) async {
        loadError = nil
        // The global Matrix always crosses the CLI's exact registry/Profile
        // compatibility boundary. A process-only cache cannot prove that a
        // project or Profile was not removed since the last open.
        loading = data == nil
        let commands = Self.loadArguments(force: force)
        if commands.count > 1 {
            let cached = await CommandemExec.capture(commandemPath: commandemPath, commands[0])
            if cached.ok, let json = cached.output.data(using: .utf8),
               let restored = try? JSONDecoder().decode(SessionGraphData.self, from: json) {
                data = restored
                derived = Self.derive(restored)
                loading = false
            }
        }
        let res = await CommandemExec.capture(commandemPath: commandemPath, commands.last!)
        loading = false
        guard res.ok, let json = res.output.data(using: .utf8) else {
            if data == nil {
                loadError = res.combined.isEmpty ? "Couldn't load the \(ProductWorkspace.matrix.title)." :
                    res.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            return
        }
        if let fresh = try? JSONDecoder().decode(SessionGraphData.self, from: json) {
            data = fresh
            derived = Self.derive(fresh)
            analysis = nil   // re-fetched -> the LLM analysis may be stale
        } else if data == nil {
            loadError = "Couldn't parse the \(ProductWorkspace.matrix.title)."
        }
    }

    static func indexStatusHelp(_ stats: SessionGraphBuildStats) -> String {
        let reason = (stats.index_reason ?? "unknown").replacingOccurrences(of: "_", with: " ")
        if stats.index_state == "stale" {
            return "Showing the last valid Matrix because the latest refresh failed: \(reason)."
        }
        return "Showing the last valid Matrix while a provider inventory refresh is already running."
    }

    static func indexStatusPresentation(_ stats: SessionGraphBuildStats) -> MatrixIndexStatusPresentation {
        let stale = stats.index_state == "stale"
        return MatrixIndexStatusPresentation(
            title: stale ? "Stale" : "Updating",
            systemImage: stale ? "exclamationmark.triangle" : "arrow.triangle.2.circlepath",
            warning: stale,
            help: indexStatusHelp(stats))
    }
}

struct MatrixLearningCorpus: Decodable {
    var labels: Int
    let minimumLabels: Int
    var projects: Int
    let minimumProjects: Int
    var providers: Int
    let minimumProviders: Int
    var crossProviderLabels: Int
    let minimumCrossProviderLabels: Int
    var related: Int
    var unrelated: Int
    let evaluation: String
    var ready: Bool
    var blockedReason: String?

    enum CodingKeys: String, CodingKey {
        case labels, projects, providers, related, unrelated, evaluation, ready
        case minimumLabels = "minimum_labels"
        case minimumProjects = "minimum_projects"
        case minimumProviders = "minimum_providers"
        case crossProviderLabels = "cross_provider_labels"
        case minimumCrossProviderLabels = "minimum_cross_provider_labels"
        case blockedReason = "blocked_reason"
    }
}

struct MatrixLinkFeatures: Decodable {
    let similarity: Double
    let sharedFile: Bool
    let sharedMission: Bool
    let sameModel: Bool
    let crossProvider: Bool

    enum CodingKeys: String, CodingKey {
        case similarity
        case sharedFile = "shared_file"
        case sharedMission = "shared_mission"
        case sameModel = "same_model"
        case crossProvider = "cross_provider"
    }
}

struct MatrixLabelCandidate: Decodable, Identifiable {
    let from: String
    let to: String
    let fromProject: String
    let toProject: String
    let fromProvider: String
    let toProvider: String
    let fromTitle: String?
    let toTitle: String?
    let features: MatrixLinkFeatures
    let reasons: [String]

    var id: String { from + "\u{1}" + to }

    enum CodingKeys: String, CodingKey {
        case from, to, features, reasons
        case fromProject = "from_project"
        case toProject = "to_project"
        case fromProvider = "from_provider"
        case toProvider = "to_provider"
        case fromTitle = "from_title"
        case toTitle = "to_title"
    }
}

struct MatrixLabelQueueResponse: Decodable {
    var corpus: MatrixLearningCorpus
    var candidates: [MatrixLabelCandidate]
}

struct MatrixLabelRecordResponse: Decodable {
    let recorded: Bool
    let corpus: MatrixLearningCorpus
}

struct MatrixLabelingSheet: View {
    var commandemPath: String?
    @State private var corpus: MatrixLearningCorpus
    @State private var candidates: [MatrixLabelCandidate]
    @State private var saving = false
    @State private var message: String?
    @Environment(\.dismiss) private var dismiss

    init(commandemPath: String?, initial: MatrixLabelQueueResponse) {
        self.commandemPath = commandemPath
        _corpus = State(initialValue: initial.corpus)
        _candidates = State(initialValue: initial.candidates)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.lg) {
            HStack {
                VStack(alignment: .leading, spacing: 3) {
                    Text("Train Matrix relationships").font(.title3.bold())
                    Text("Project3 stays excluded for the unseen transfer test.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }

            progress

            if let candidate = candidates.first {
                candidateCard(candidate)
                if let message {
                    Text(message).font(.caption).foregroundStyle(.red)
                }
                HStack {
                    Button("Skip") { candidates.removeFirst(); message = nil }
                        .disabled(saving)
                    Spacer()
                    Button("Unrelated") { Task { await submit(candidate, related: false) } }
                        .buttonStyle(.bordered).disabled(saving)
                    Button("Related") { Task { await submit(candidate, related: true) } }
                        .buttonStyle(.bordered).disabled(saving)
                }
            } else {
                ContentUnavailableView("Queue reviewed", systemImage: "checkmark.circle",
                                       description: Text("Reopen this sheet to sample the next diverse batch."))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .padding(Space.lg)
        .frame(minWidth: 660, idealWidth: 720, minHeight: 440, idealHeight: 500)
    }

    private var progress: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            ProgressView(value: Double(corpus.labels), total: Double(corpus.minimumLabels))
            HStack(spacing: Space.lg) {
                metric("Labels", corpus.labels, corpus.minimumLabels)
                metric("Projects", corpus.projects, corpus.minimumProjects)
                metric("Providers", corpus.providers, corpus.minimumProviders)
                metric("Cross-provider", corpus.crossProviderLabels, corpus.minimumCrossProviderLabels)
                Spacer()
                Text("related \(corpus.related) · unrelated \(corpus.unrelated)")
                    .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
            }
        }
    }

    private func metric(_ name: String, _ value: Int, _ target: Int) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(name).font(.caption2).foregroundStyle(.secondary)
            Text("\(value)/\(target)").font(.caption.monospacedDigit().bold())
        }
    }

    private func candidateCard(_ candidate: MatrixLabelCandidate) -> some View {
        VStack(alignment: .leading, spacing: Space.md) {
            session(candidate.fromProject, candidate.fromProvider, candidate.fromTitle)
            HStack(spacing: Space.sm) {
                Rectangle().fill(.quaternary).frame(height: 1)
                Text(String(format: "baseline %.2f", candidate.features.similarity))
                    .font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
                Rectangle().fill(.quaternary).frame(height: 1)
            }
            session(candidate.toProject, candidate.toProvider, candidate.toTitle)
            HStack(spacing: Space.xs) {
                ForEach(candidate.reasons, id: \.self) { reason in
                    Text(reason).font(.caption2)
                        .padding(.horizontal, Space.sm).padding(.vertical, 3)
                        .background(Color.accentColor.opacity(0.12), in: Capsule())
                }
            }
            VStack(alignment: .leading, spacing: 2) {
                Text("Choose whether these conversations represent related work.")
                    .font(.callout).foregroundStyle(.secondary)
                Text("Related: the same task or a directly useful continuation. Unrelated: topical overlap or independent work.")
                    .font(.caption).foregroundStyle(.tertiary)
            }
        }
        .padding(Space.lg)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.md))
    }

    private func session(_ project: String, _ provider: String, _ title: String?) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text("\(project) · \(ChatAgentPrefs.label(provider))")
                .font(.caption.bold()).foregroundStyle(.secondary)
            Text(title?.isEmpty == false ? title! : "Untitled conversation")
                .font(.body).lineLimit(3)
        }
    }

    private func submit(_ candidate: MatrixLabelCandidate, related: Bool) async {
        saving = true
        message = nil
        var args = ["sessions", "--graph", "--label", related ? "related" : "unrelated",
                    "--from", candidate.from, "--to", candidate.to,
                    "--score", String(candidate.features.similarity), "--json"]
        if candidate.features.sharedFile { args.append("--shared-file") }
        if candidate.features.sharedMission { args.append("--shared-mission") }
        if candidate.features.sameModel { args.append("--same-model") }
        if candidate.features.crossProvider { args.append("--cross-provider") }
        let result = await CommandemExec.capture(commandemPath: commandemPath, args)
        saving = false
        guard result.ok, let data = result.output.data(using: .utf8),
              let response = try? JSONDecoder().decode(MatrixLabelRecordResponse.self, from: data),
              response.recorded else {
            message = result.combined.isEmpty ? "Couldn't save this judgment." :
                result.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            return
        }
        corpus = response.corpus
        candidates.removeAll { $0.id == candidate.id }
    }
}

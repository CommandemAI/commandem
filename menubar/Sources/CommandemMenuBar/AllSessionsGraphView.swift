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
    @Environment(\.renderContext) private var renderContext
    static let cachedLoadArguments = ["sessions", "--graph", "--all", "--cached", "--json"]
    static let refreshLoadArguments = ["sessions", "--graph", "--all", "--json"]
    static func loadArguments(force: Bool) -> [[String]] {
        force ? [refreshLoadArguments] : [cachedLoadArguments, refreshLoadArguments]
    }
    var commandemPath: String?
    /// Stable reference (NOT closures stored on the view): see MatrixPaneActions.
    let actions: MatrixPaneActions
    /// Set when hosted as a main-window WorkPane (a stable reference, NOT a
    /// closure: see WorkPaneHost). The chrome owns title and close.
    var paneHost: WorkPaneHost? = nil
    private var inPane: Bool { paneHost != nil }
    private let preview: SessionGraphData?
    /// Snapshot seam: render the read-failure state (a preview never shells).
    private let previewError: String?

    @Environment(\.dismiss) private var dismiss
    @State private var data: SessionGraphData?
    // Derived graph model (source counts, project count, cross-project
    // connections) computed ONCE when data is set -- not in graph(_:), which
    // body calls on every eval (hover, toggle). Recomputing the dictionaries +
    // sorted edge list per eval was the render cost the perf audit flagged.
    @State private var derived: GraphDerived?
    @State private var loading = true
    @State private var loadError: String?
    @State private var loadNotice: String?
    @State private var gate = LoadGate()
    @State private var analysis: String?
    @State private var analyzing = false
    @State private var showAnalysis = false
    @State private var learningMessage: String?
    @State private var labelingQueue: MatrixLabelQueueResponse?
    @State private var showLabelingQueue = false

    /// Pane form: the window owns one stable `actions` object.
    init(commandemPath: String?, preview: SessionGraphData? = nil,
         actions: MatrixPaneActions, paneHost: WorkPaneHost? = nil, previewError: String? = nil) {
        self.paneHost = paneHost
        self.previewError = previewError
        _loadError = State(initialValue: previewError)
        self.commandemPath = commandemPath
        self.actions = actions
        self.preview = preview
        _data = State(initialValue: preview)
        _derived = State(initialValue: preview.map(Self.derive))
        _loading = State(initialValue: preview == nil && previewError == nil)
    }

    /// Closure form for hosts that are not a pane (snapshots, tests). It wraps
    /// the closures in a fresh actions object, so it must not be used where the
    /// parent re-evaluates often.
    @MainActor
    init(commandemPath: String?, preview: SessionGraphData? = nil,
         onSelectProject: @escaping (String) -> Void,
         onOpenSession: @escaping (SessionGraphNode) -> Void = { _ in },
         paneHost: WorkPaneHost? = nil, previewError: String? = nil) {
        self.init(commandemPath: commandemPath, preview: preview,
                  actions: MatrixPaneActions(selectProject: onSelectProject, openSession: onOpenSession),
                  paneHost: paneHost, previewError: previewError)
    }

    var body: some View {
        let _ = RenderWatch.tick("AllSessionsGraphView", context: renderContext)
        VStack(spacing: 0) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    if !inPane || showAnalysis {
                        Label(showAnalysis ? "\(ProductWorkspace.matrix.title) analysis" : ProductWorkspace.matrix.title,
                              systemImage: showAnalysis ? "sparkles" : ProductWorkspace.matrix.systemImage)
                            .font(.headline)
                    }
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
                        Task { await openLabelingQueue(crossProviderOnly: true) }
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
                if !inPane {
                    Button { dismiss() } label: { Image(systemName: "xmark.circle.fill").font(.title3) }
                        .buttonStyle(.borderless).help("Close").accessibilityLabel("Close")
                        .keyboardShortcut(.cancelAction)
                }
            }
            .padding(Space.md)
            Divider()
            content
        }
        .frame(minWidth: inPane ? nil : 900, idealWidth: inPane ? nil : 1180, maxWidth: .infinity,
               minHeight: inPane ? nil : 640, idealHeight: inPane ? nil : 840, maxHeight: .infinity)
        .task {
            if preview == nil, previewError == nil { await load() }
        }
        .onDisappear { gate.invalidate() }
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
            VStack(spacing: Space.sm) {
                Image(systemName: "exclamationmark.triangle").font(.title).foregroundStyle(.secondary)
                Text(loadError).font(.caption).foregroundStyle(.secondary)
                    .multilineTextAlignment(.center).textSelection(.enabled)
                Button("Try again") { Task { await load(force: true) } }.controlSize(.small)
                    .accessibilityIdentifier("matrix.tryagain")
            }
            .padding(Space.md)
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
                    .linkOpenRouted()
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
        let ownership = actions.goToSessionOwner.map { _ in SessionPickerOwnership.snapshot() }
        let canvas = SessionGraphCanvas(data: data, onSelect: { actions.openSession($0) },
                                        ownership: ownership, goToOwner: actions.goToSessionOwner)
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
                if let loadNotice {
                    Text(loadNotice).font(.caption2).foregroundStyle(.secondary).lineLimit(2)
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
                            Button { actions.selectProject(item.project) } label: {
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
                                if let node = data.nodes.first(where: { $0.id == c.ida }) { actions.openSession(node) }
                                else { actions.selectProject(c.pa) }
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

    private func openLabelingQueue(crossProviderOnly: Bool) async {
        var arguments = ["sessions", "--graph", "--all", "--label-queue", "-n", "20", "--json"]
        if crossProviderOnly { arguments.append("--cross-provider") }
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                  arguments)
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
        let title = Dictionary(data.nodes.map { ($0.id, $0.title ?? "(untitled)") }, uniquingKeysWith: { first, _ in first })
        let project = Dictionary(data.nodes.map { ($0.id, $0.project ?? "") }, uniquingKeysWith: { first, _ in first })
        let node = Dictionary(data.nodes.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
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
        let ticket = gate.begin()
        loadError = nil
        loadNotice = nil
        // The global Matrix always crosses the CLI's exact registry/Profile
        // compatibility boundary. A process-only cache cannot prove that a
        // project or Profile was not removed since the last open.
        loading = data == nil
        let commands = Self.loadArguments(force: force)
        if commands.count > 1 {
            let cached = await CommandemExec.capture(commandemPath: commandemPath, commands[0], timeout: 20)
            guard gate.isCurrent(ticket) else { return }
            if cached.ok, let json = cached.output.data(using: .utf8),
               let restored = try? JSONDecoder().decode(SessionGraphData.self, from: json) {
                data = restored
                derived = Self.derive(restored)
                loading = false
            }
        }
        let res = await CommandemExec.capture(commandemPath: commandemPath, commands.last!, timeout: 90)
        // A newer load (or a closed pane) owns the state now: drop this result.
        guard gate.isCurrent(ticket) else { return }
        loading = false
        let outcome = MatrixLoadResolution.resolve(ok: res.ok, output: res.output, combined: res.combined,
                                                   hasData: data != nil, title: ProductWorkspace.matrix.title)
        if let fresh = outcome.graph {
            data = fresh
            derived = Self.derive(fresh)
            analysis = nil   // re-fetched -> the LLM analysis may be stale
        }
        loadError = outcome.error
        loadNotice = outcome.notice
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
    var candidateID: String? = nil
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
    var candidateSource: String? = nil

    var id: String { candidateID ?? (from + "\u{1}" + to) }

    enum CodingKeys: String, CodingKey {
        case from, to, features, reasons
        case candidateID = "candidate_id"
        case fromProject = "from_project"
        case toProject = "to_project"
        case fromProvider = "from_provider"
        case toProvider = "to_provider"
        case fromTitle = "from_title"
        case toTitle = "to_title"
        case candidateSource = "candidate_source"
    }
}

struct MatrixReviewPack: Codable, Equatable {
    let id: String
    let featureRevision: String
    let candidateCount: Int
    let crossProviderOnly: Bool

    enum CodingKeys: String, CodingKey {
        case id
        case featureRevision = "feature_revision"
        case candidateCount = "candidate_count"
        case crossProviderOnly = "cross_provider_only"
    }
}

struct MatrixLabelQueueResponse: Decodable {
    var corpus: MatrixLearningCorpus
    var candidates: [MatrixLabelCandidate]
    var crossProviderOnly: Bool? = nil
    var reviewPack: MatrixReviewPack? = nil

    enum CodingKeys: String, CodingKey {
        case corpus, candidates
        case crossProviderOnly = "cross_provider_only"
        case reviewPack = "review_pack"
    }
}

struct MatrixLabelRecordResponse: Decodable {
    let recorded: Bool
    let corpus: MatrixLearningCorpus
}

enum MatrixLabelDecision: String, Codable, CaseIterable {
    case related
    case unrelated
    case skip
}

struct MatrixBatchJudgment: Codable, Equatable {
    var candidateID: String? = nil
    let from: String
    let to: String
    let label: String

    enum CodingKeys: String, CodingKey {
        case candidateID = "candidate_id"
        case from, to, label
    }
}

struct MatrixReviewPackSubmission: Codable, Equatable {
    let packID: String
    let featureRevision: String
    let crossProviderOnly: Bool
    let candidateCount: Int
    let decisions: [MatrixBatchJudgment]

    enum CodingKeys: String, CodingKey {
        case packID = "pack_id"
        case featureRevision = "feature_revision"
        case crossProviderOnly = "cross_provider_only"
        case candidateCount = "candidate_count"
        case decisions
    }
}

enum MatrixLabelBatch {
    static let pageSize = 5
    static let packSize = 20

    static func visible(_ candidates: [MatrixLabelCandidate]) -> [MatrixLabelCandidate] {
        page(candidates, index: 0)
    }

    static func pack(_ candidates: [MatrixLabelCandidate]) -> [MatrixLabelCandidate] {
        Array(candidates.prefix(packSize))
    }

    static func page(_ candidates: [MatrixLabelCandidate], index: Int) -> [MatrixLabelCandidate] {
        let bounded = pack(candidates)
        let start = max(0, index) * pageSize
        guard start < bounded.count else { return [] }
        return Array(bounded[start..<min(start + pageSize, bounded.count)])
    }

    static func pageCount(_ candidates: [MatrixLabelCandidate]) -> Int {
        max(1, (pack(candidates).count + pageSize - 1) / pageSize)
    }

    static func isComplete(candidates: [MatrixLabelCandidate], decisions: [String: MatrixLabelDecision]) -> Bool {
        let candidates = pack(candidates)
        return !candidates.isEmpty && candidates.allSatisfy { decisions[$0.id] != nil }
    }

    static func judgments(candidates: [MatrixLabelCandidate], decisions: [String: MatrixLabelDecision]) -> [MatrixBatchJudgment]? {
        let candidates = pack(candidates)
        guard !candidates.isEmpty, candidates.allSatisfy({ decisions[$0.id] != nil }) else { return nil }
        return candidates.compactMap { candidate in
            guard let decision = decisions[candidate.id], decision != .skip else { return nil }
            return MatrixBatchJudgment(from: candidate.from, to: candidate.to, label: decision.rawValue)
        }
    }

    static func encoded(candidates: [MatrixLabelCandidate], decisions: [String: MatrixLabelDecision]) throws -> String? {
        guard let judgments = judgments(candidates: candidates, decisions: decisions), !judgments.isEmpty else { return nil }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        return String(decoding: try encoder.encode(judgments), as: UTF8.self)
    }

    static func encodedPack(pack: MatrixReviewPack, candidates: [MatrixLabelCandidate],
                            decisions: [String: MatrixLabelDecision]) throws -> String? {
        let candidates = self.pack(candidates)
        guard candidates.count == pack.candidateCount,
              candidates.allSatisfy({ decisions[$0.id] != nil && $0.candidateID != nil }) else { return nil }
        let rows = candidates.compactMap { candidate -> MatrixBatchJudgment? in
            guard let decision = decisions[candidate.id] else { return nil }
            return MatrixBatchJudgment(candidateID: candidate.candidateID, from: candidate.from,
                                       to: candidate.to, label: decision.rawValue)
        }
        let submission = MatrixReviewPackSubmission(
            packID: pack.id, featureRevision: pack.featureRevision,
            crossProviderOnly: pack.crossProviderOnly, candidateCount: pack.candidateCount,
            decisions: rows
        )
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        return String(decoding: try encoder.encode(submission), as: UTF8.self)
    }
}

enum MatrixLabelDraftStore {
    private static let key = "commandem.matrixLabelDraft.v1"

    private struct Draft: Codable {
        let packID: String
        let decisions: [String: MatrixLabelDecision]
    }

    static func load(packID: String, defaults: UserDefaults = .standard) -> [String: MatrixLabelDecision] {
        guard let data = defaults.data(forKey: key),
              let draft = try? JSONDecoder().decode(Draft.self, from: data),
              draft.packID == packID else { return [:] }
        return draft.decisions
    }

    static func save(packID: String, decisions: [String: MatrixLabelDecision], defaults: UserDefaults = .standard) {
        guard let data = try? JSONEncoder().encode(Draft(packID: packID, decisions: decisions)) else { return }
        defaults.set(data, forKey: key)
    }

    static func clear(packID: String, defaults: UserDefaults = .standard) {
        guard let data = defaults.data(forKey: key),
              let draft = try? JSONDecoder().decode(Draft.self, from: data),
              draft.packID == packID else { return }
        defaults.removeObject(forKey: key)
    }
}

struct MatrixLabelingSheet: View {
    var commandemPath: String?
    @State private var corpus: MatrixLearningCorpus
    @State private var candidates: [MatrixLabelCandidate]
    @State private var decisions: [String: MatrixLabelDecision] = [:]
    @State private var reviewPack: MatrixReviewPack?
    @State private var crossProviderOnly: Bool
    @State private var pageIndex = 0
    @State private var saving = false
    @State private var loadingQueue = false
    @State private var message: String?
    @Environment(\.dismiss) private var dismiss

    init(commandemPath: String?, initial: MatrixLabelQueueResponse) {
        self.commandemPath = commandemPath
        _corpus = State(initialValue: initial.corpus)
        _candidates = State(initialValue: initial.candidates)
        _reviewPack = State(initialValue: initial.reviewPack)
        _crossProviderOnly = State(initialValue: initial.crossProviderOnly ?? false)
        if let pack = initial.reviewPack {
            _decisions = State(initialValue: MatrixLabelDraftStore.load(packID: pack.id))
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.lg) {
            HStack {
                VStack(alignment: .leading, spacing: 3) {
                    Text("Train Matrix relationships").font(.title3.bold())
                    Text("Exampleapp stays excluded for the unseen transfer test.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }

            progress

            HStack {
                Picker("Queue", selection: $crossProviderOnly) {
                    Text("Cross-provider").tag(true)
                    Text("All pairs").tag(false)
                }
                .pickerStyle(.segmented)
                .frame(width: 260)
                .disabled(saving || loadingQueue)
                .onChange(of: crossProviderOnly) { _, newValue in
                    Task { await reloadQueue(crossProviderOnly: newValue) }
                }
                Spacer()
                Text("Review \(packCandidates.count) pairs in five-row pages, then save once")
                    .font(.caption).foregroundStyle(.secondary)
            }

            if !batchCandidates.isEmpty {
                ScrollView {
                    LazyVStack(spacing: Space.sm) {
                        ForEach(Array(batchCandidates.enumerated()), id: \.element.id) { index, candidate in
                            candidateRow(candidate, number: pageIndex * MatrixLabelBatch.pageSize + index + 1)
                        }
                    }
                }
                .frame(maxHeight: 470) // bounded-scroller: at most five fixed-choice rows
                if let message {
                    Text(message).font(.caption).foregroundStyle(.red)
                }
                HStack {
                    Button("Clear choices") {
                        decisions.removeAll()
                        if let pack = reviewPack { MatrixLabelDraftStore.save(packID: pack.id, decisions: [:]) }
                        message = nil
                    }
                        .disabled(saving || decisions.isEmpty)
                    Spacer()
                    Button("Previous") { pageIndex = max(0, pageIndex - 1) }
                        .disabled(saving || pageIndex == 0)
                    Text("Page \(pageIndex + 1) of \(pageCount)")
                        .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                    Button("Next") { pageIndex = min(pageCount - 1, pageIndex + 1) }
                        .disabled(saving || pageIndex >= pageCount - 1)
                    Spacer()
                    Button(saveTitle) { Task { await submitBatch() } }
                        .buttonStyle(.borderedProminent)
                        .disabled(saving || loadingQueue || !batchComplete)
                }
            } else {
                ContentUnavailableView(loadingQueue ? "Loading pairs" : "Queue reviewed",
                                       systemImage: loadingQueue ? "arrow.triangle.2.circlepath" : "checkmark.circle",
                                       description: Text(loadingQueue ? "Refreshing the measured review pool." : "Switch queues or reopen to sample another batch."))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .padding(Space.lg)
        .frame(minWidth: 760, idealWidth: 820, minHeight: 660, idealHeight: 720)
    }

    private var packCandidates: [MatrixLabelCandidate] { MatrixLabelBatch.pack(candidates) }
    private var batchCandidates: [MatrixLabelCandidate] { MatrixLabelBatch.page(candidates, index: pageIndex) }
    private var pageCount: Int { MatrixLabelBatch.pageCount(candidates) }
    private var batchComplete: Bool { MatrixLabelBatch.isComplete(candidates: candidates, decisions: decisions) }
    private var saveTitle: String {
        let count = packCandidates.reduce(into: 0) { total, candidate in
            if let decision = decisions[candidate.id], decision != .skip { total += 1 }
        }
        return saving ? "Saving…" : "Save \(count) label\(count == 1 ? "" : "s")"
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

    private func candidateRow(_ candidate: MatrixLabelCandidate, number: Int) -> some View {
        HStack(alignment: .top, spacing: Space.md) {
            Text("\(number)")
                .font(.caption.monospacedDigit().bold()).foregroundStyle(.secondary)
                .frame(width: 18, alignment: .trailing)
            VStack(alignment: .leading, spacing: 4) {
                compactSession(candidate.fromProject, candidate.fromProvider, candidate.fromTitle)
                compactSession(candidate.toProject, candidate.toProvider, candidate.toTitle)
                HStack(spacing: Space.sm) {
                    Text(candidateSource(candidate))
                        .font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
                    Text(candidate.reasons.joined(separator: " · "))
                        .font(.caption2).foregroundStyle(.secondary).lineLimit(2)
                }
                HStack(spacing: Space.xs) {
                    if candidate.features.sharedFile { feature("shared file") }
                    if candidate.features.sharedMission { feature("shared Mission") }
                    if candidate.features.sameModel { feature("same model") }
                    if candidate.features.crossProvider { feature("cross-provider") }
                }
            }
            Spacer(minLength: Space.sm)
            Picker("Decision", selection: decisionBinding(candidate)) {
                Text("Related").tag(Optional(MatrixLabelDecision.related))
                Text("Unrelated").tag(Optional(MatrixLabelDecision.unrelated))
                Text("Skip").tag(Optional(MatrixLabelDecision.skip))
            }
            .labelsHidden()
            .pickerStyle(.segmented)
            .frame(width: 255)
            .disabled(saving)
        }
        .padding(Space.md)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.md))
    }

    private func compactSession(_ project: String, _ provider: String, _ title: String?) -> some View {
        HStack(spacing: Space.xs) {
            Text("\(project) · \(ChatAgentPrefs.label(provider))")
                .font(.caption.bold()).foregroundStyle(.secondary).lineLimit(1)
            Text(title?.isEmpty == false ? title! : "Untitled conversation")
                .font(.caption).lineLimit(1)
        }
    }

    private func candidateSource(_ candidate: MatrixLabelCandidate) -> String {
        let prefix = candidate.candidateSource == "measured_below_threshold" ? "below edge threshold" : "graph edge"
        return String(format: "%@ · %.2f", prefix, candidate.features.similarity)
    }

    private func feature(_ title: String) -> some View {
        Text(title).font(.caption2.monospacedDigit())
            .padding(.horizontal, 5).padding(.vertical, 1)
            .background(Color.accentColor.opacity(0.12), in: Capsule())
    }

    private func decisionBinding(_ candidate: MatrixLabelCandidate) -> Binding<MatrixLabelDecision?> {
        Binding(get: { decisions[candidate.id] }, set: { value in
            decisions[candidate.id] = value
            if let pack = reviewPack {
                MatrixLabelDraftStore.save(packID: pack.id, decisions: decisions)
            }
        })
    }

    private func reloadQueue(crossProviderOnly: Bool) async {
        loadingQueue = true
        message = nil
        var args = ["sessions", "--graph", "--all", "--label-queue", "-n", "20", "--json"]
        if crossProviderOnly { args.append("--cross-provider") }
        let result = await CommandemExec.capture(commandemPath: commandemPath, args)
        loadingQueue = false
        guard result.ok, let data = result.output.data(using: .utf8),
              let response = try? JSONDecoder().decode(MatrixLabelQueueResponse.self, from: data) else {
            message = result.combined.isEmpty ? "Couldn't load this Matrix queue." :
                result.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            return
        }
        corpus = response.corpus
        candidates = response.candidates
        reviewPack = response.reviewPack
        decisions = response.reviewPack.map { MatrixLabelDraftStore.load(packID: $0.id) } ?? [:]
        pageIndex = 0
    }

    private func submitBatch() async {
        let visibleIDs = Set(packCandidates.map(\.id))
        guard batchComplete else { return }
        let payload: String?
        do {
            if let pack = reviewPack {
                payload = try MatrixLabelBatch.encodedPack(pack: pack, candidates: candidates, decisions: decisions)
            } else {
                payload = try MatrixLabelBatch.encoded(candidates: candidates, decisions: decisions)
            }
        } catch {
            message = "Couldn't encode this label batch."
            return
        }
        guard let payload else {
            candidates.removeAll { visibleIDs.contains($0.id) }
            decisions.removeAll()
            message = nil
            return
        }
        saving = true
        message = nil
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                  ["sessions", "--graph", "--all", "--label-batch", payload, "--json"])
        saving = false
        guard result.ok, let data = result.output.data(using: .utf8),
              let response = try? JSONDecoder().decode(MatrixLabelRecordResponse.self, from: data),
              response.recorded else {
            message = result.combined.isEmpty ? "Couldn't save this batch; no labels were recorded." :
                result.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            return
        }
        corpus = response.corpus
        if let pack = reviewPack { MatrixLabelDraftStore.clear(packID: pack.id) }
        candidates.removeAll { visibleIDs.contains($0.id) }
        decisions.removeAll()
        await reloadQueue(crossProviderOnly: crossProviderOnly)
    }
}

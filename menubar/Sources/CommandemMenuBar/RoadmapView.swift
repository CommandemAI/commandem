import SwiftUI

// RoadmapView is the per-project roadmap: an ordered, editable list of phases
// (the managed [[phase]] block in the project's polaris.toml), an engineering-
// health strip (the opinionated best-practices surface: tests / lint / pre-commit
// / trunk-based), and an on-demand AI "next steps" panel. It is a pure renderer:
// every mutation shells `commandem roadmap <proj> --add/--set/--move/--rm` and every
// read shells `commandem roadmap <proj> --json` / `commandem health <proj> --json`, so
// no roadmap logic lives Swift-side -- the Go core owns the manifest write
// (managed block; the rest of polaris.toml is preserved byte-for-byte).
//
// It is featured two ways: as a primary detail Tab, and as the default companion
// in the second pane when that pane is otherwise free (see CommandemWindow's
// roadmapCompanion wiring).
struct RoadmapView: View {
    let project: String
    @ObservedObject var model: CommandemModel
    // Optional close handler -- the second-pane companion passes one (its header
    // shows an ×); the full Tab does not.
    var onClose: (() -> Void)? = nil
    // Hermetic preview/snapshot seam: when set, the view renders this fixture
    // instead of shelling the CLI, so the UI-audit harness is deterministic.
    var preview: RoadmapPreview? = nil

    @State private var phases: [RoadmapPhase] = []
    @State private var loading = true
    @State private var noManifest = false
    @State private var loadError: String?
    @State private var newTitle = ""
    @State private var busy = false
    @State private var taskDrafts: [Int: String] = [:]   // per-phase "add task" drafts

    @State private var health: HealthSummary?
    @State private var suggestion: String?
    @State private var suggesting = false
    // The project's ROADMAP.md, surfaced read-only below the phases (the "bridge
    // both": a markdown roadmap edit shows here without touching the phases).
    @State private var doc: RoadmapDoc?
    @State private var docExpanded = false

    // Instant re-open: the roadmap payload paints from cache on remount, and the
    // HEAVY `health --json` audit is served from a longer-TTL cache so switching
    // to this tab doesn't re-run the full engineering audit every time. Mutations
    // (add/set/move/remove) still fetch live via reload() and refresh the cache.
    private static let roadmapCache = CommandemCache<RoadmapPayload>()
    private static let healthCache = CommandemCache<HealthSummary>(freshWindow: 120)

    private let statuses = ["now", "next", "later", "done"]

    var body: some View {
        let _ = RenderWatch.tick("RoadmapView")
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            content
        }
        .task(id: project) {
            if let preview {
                phases = preview.phases
                health = HealthSummary(passed: preview.passed, total: preview.total,
                                       failing: preview.failing)
                if let dc = preview.docContent { doc = RoadmapDoc(path: "ROADMAP.md", content: dc) }
                loading = false
                return
            }
            await reload(useCache: true)
        }
    }

    // MARK: header

    private var header: some View {
        HStack(spacing: Space.sm) {
            Label("Roadmap", systemImage: "map").font(.headline)
            Spacer()
            Button { Task { await suggest() } } label: {
                Label("Next steps", systemImage: "sparkles")
            }
            .buttonStyle(.borderless)
            .help("AI: prioritized next steps from the phases + engineering health")
            .disabled(suggesting || loading || noManifest)
            Button {
                Self.roadmapCache.invalidate(project); Self.healthCache.invalidate(project)
                Task { await reload() }
            } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Reload")
            if let onClose {
                Button { onClose() } label: { Image(systemName: "xmark.circle.fill") }
                    .buttonStyle(.borderless).help("Hide the roadmap pane")
            }
        }
        .padding(.horizontal, Space.md).padding(.vertical, 9)
    }

    @ViewBuilder private var content: some View {
        if loading {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if noManifest {
            noManifestView
        } else if let loadError {
            VStack(spacing: 6) {
                Image(systemName: "exclamationmark.triangle").font(.title2).foregroundStyle(.secondary)
                Text(loadError).font(.caption).foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity).padding()
        } else {
            ScrollView { body_ }
        }
    }

    private var noManifestView: some View {
        VStack(spacing: Space.sm) {
            Image(systemName: "map").font(.largeTitle).foregroundStyle(.secondary)
            Text("No commandem.toml yet").font(.headline)
            Text("A roadmap lives in the project's commandem.toml. Run `commandem init` in the project to start one.")
                .font(.caption).foregroundStyle(.secondary).multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity).padding(Space.xl)
    }

    private var body_: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            if let health { healthStrip(health) }
            suggestionPanel
            phaseList
            docCompanion
        }
        .padding(14)
    }

    // docCompanion renders the project's ROADMAP.md read-only, collapsed by
    // default so it never crowds the editable phases. This is the "bridge both":
    // editing the markdown roadmap (in the repo or by an agent) shows up here.
    @ViewBuilder private var docCompanion: some View {
        if let doc {
            DisclosureGroup(isExpanded: $docExpanded) {
                // Build the heavy MarkdownText (100+ nodes for a 10-18KB doc)
                // ONLY when expanded. A DisclosureGroup evaluates its content
                // builder even while collapsed, so this view is otherwise
                // reconstructed on every parent re-render -- and RoadmapView is
                // the DEFAULT second pane that re-renders on each stream tick.
                if docExpanded {
                    MarkdownText(text: doc.content)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.top, 6)
                }
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "doc.text")
                    Text(doc.path).font(.caption.bold())
                    Text("read-only").font(.caption2).foregroundStyle(.tertiary)
                    Spacer()
                }
            }
            .padding(10)
            .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.md))
        }
    }

    // MARK: engineering-health strip

    private func healthStrip(_ h: HealthSummary) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: Space.sm) {
                Text(h.grade).font(.title3.bold().monospaced())
                    .foregroundStyle(h.gradeColor)
                    .frame(width: 34, height: 28)
                    .background(h.gradeColor.opacity(0.14), in: RoundedRectangle(cornerRadius: Radius.sm))
                VStack(alignment: .leading, spacing: 1) {
                    Text("Engineering health").font(.caption.bold())
                    Text("\(h.passed)/\(h.total) checks passing").font(.caption2).foregroundStyle(.secondary)
                }
                Spacer()
            }
            if !h.failing.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(h.failing, id: \.name) { c in
                            Text(c.label)
                                .font(.caption2)
                                .padding(.horizontal, 6).padding(.vertical, 2)
                                .background(c.warn ? Color.orange.opacity(0.16) : Color.red.opacity(0.16),
                                            in: Capsule())
                                .foregroundStyle(c.warn ? .orange : .red)
                                .help(c.message)
                        }
                    }
                }
            }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.md))
    }

    // MARK: AI suggestion

    @ViewBuilder private var suggestionPanel: some View {
        if suggesting {
            HStack(spacing: 6) {
                ProgressView().controlSize(.small)
                Text("Thinking about next steps… (LLM)").font(.caption).foregroundStyle(.secondary)
            }
        } else if let suggestion {
            VStack(alignment: .leading, spacing: Space.xs) {
                HStack {
                    Label("Suggested next steps", systemImage: "sparkles")
                        .font(.caption.bold()).foregroundStyle(.secondary)
                    Spacer()
                    Button { self.suggestion = nil } label: { Image(systemName: "xmark") }
                        .buttonStyle(.borderless).controlSize(.small).help("Dismiss")
                }
                MarkdownText(text: suggestion).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(10)
            .background(Color.accentColor.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.md))
        }
    }

    // MARK: phases

    private var phaseList: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("Phases").font(.headline)
            if phases.isEmpty {
                Text("No phases yet — add the first one below.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            ForEach(displayOrder, id: \.self) { idx in
                phaseRow(idx)
            }
            HStack(spacing: 6) {
                TextField("Add a phase…", text: $newTitle)
                    .textFieldStyle(.roundedBorder)
                    .onSubmit { Task { await addPhase() } }
                Button("Add") { Task { await addPhase() } }
                    .disabled(busy || newTitle.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .padding(.top, 2)
        }
    }

    // displayOrder lists the phase indices in WORKFLOW order -- now, then next,
    // then later, then done -- so active work reads first and finished work last.
    // It returns the ORIGINAL stored indices (with the index as a stable
    // tiebreaker, since Swift's sort isn't guaranteed stable), so phaseRow still
    // edits the right phase: only the display order changes, never the mapping
    // the `--set N` / move / remove commands rely on.
    private var displayOrder: [Int] {
        phases.indices.sorted {
            let ra = statuses.firstIndex(of: phases[$0].status) ?? statuses.count
            let rb = statuses.firstIndex(of: phases[$1].status) ?? statuses.count
            return ra != rb ? ra < rb : $0 < $1
        }
    }

    private func phaseRow(_ idx: Int) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            phaseHeader(idx)
            taskList(idx)
        }
        .padding(Space.sm)
        .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    private func phaseHeader(_ idx: Int) -> some View {
        HStack(spacing: Space.sm) {
            Menu {
                ForEach(statuses, id: \.self) { s in
                    Button {
                        Task { await setStatus(idx, s) }
                    } label: {
                        if phases[idx].status == s { Label(s.capitalized, systemImage: "checkmark") }
                        else { Text(s.capitalized) }
                    }
                }
            } label: {
                statusBadge(phases[idx].status)
            }
            .menuStyle(.borderlessButton).fixedSize()

            VStack(alignment: .leading, spacing: 1) {
                TextField("Phase title", text: titleBinding(idx))
                    .textFieldStyle(.plain)
                    .font(.callout)
                    .onSubmit { Task { await commitTitle(idx) } }
                if let note = phases[idx].note, !note.isEmpty {
                    Text(note).font(.caption2).foregroundStyle(.secondary)
                }
            }
            Spacer(minLength: 4)

            Button { Task { await move(idx, idx - 1) } } label: { Image(systemName: "chevron.up") }
                .buttonStyle(.borderless).disabled(busy || idx == 0)
            Button { Task { await move(idx, idx + 1) } } label: { Image(systemName: "chevron.down") }
                .buttonStyle(.borderless).disabled(busy || idx == phases.count - 1)
            Button { Task { await remove(idx) } } label: {
                Image(systemName: "trash").foregroundStyle(.red)
            }
            .buttonStyle(.borderless).disabled(busy).help("Remove this phase")
        }
    }

    // taskList renders the phase's checklist: toggleable checkboxes + an add
    // field. Each edit shells `roadmap --set N --toggle-task/-add-task` and
    // reloads, so the polaris.toml stays the source of truth.
    @ViewBuilder private func taskList(_ idx: Int) -> some View {
        let tasks = phases[idx].tasks ?? []
        VStack(alignment: .leading, spacing: 3) {
            ForEach(tasks.indices, id: \.self) { t in
                HStack(spacing: 6) {
                    Button { Task { await toggleTask(idx, t) } } label: {
                        Image(systemName: (tasks[t].done ?? false) ? "checkmark.square.fill" : "square")
                            .foregroundStyle((tasks[t].done ?? false) ? StatusPalette.good : .secondary)
                    }
                    .buttonStyle(.borderless).disabled(busy)
                    Text(tasks[t].title).font(.caption)
                        .strikethrough(tasks[t].done ?? false)
                        .foregroundStyle((tasks[t].done ?? false) ? .secondary : .primary)
                    Spacer(minLength: 4)
                    Button { Task { await removeTask(idx, t) } } label: {
                        Image(systemName: "xmark").font(.caption2).foregroundStyle(.tertiary)
                    }
                    .buttonStyle(.borderless).disabled(busy)
                }
            }
            HStack(spacing: 6) {
                Image(systemName: "plus.circle").font(.caption2).foregroundStyle(.tertiary)
                TextField("Add task…", text: taskDraftBinding(idx))
                    .textFieldStyle(.plain).font(.caption)
                    .onSubmit { Task { await addTask(idx) } }
            }
        }
        .padding(.leading, Space.xl)
    }

    private func taskDraftBinding(_ idx: Int) -> Binding<String> {
        Binding(get: { taskDrafts[idx] ?? "" }, set: { taskDrafts[idx] = $0 })
    }

    private func toggleTask(_ idx: Int, _ t: Int) async {
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--toggle-task", "\(t + 1)"])
        busy = false
        await reload()
    }

    private func addTask(_ idx: Int) async {
        let t = (taskDrafts[idx] ?? "").trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty else { return }
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--add-task", t])
        taskDrafts[idx] = ""
        busy = false
        await reload()
    }

    private func removeTask(_ idx: Int, _ t: Int) async {
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--rm-task", "\(t + 1)"])
        busy = false
        await reload()
    }

    private func statusBadge(_ status: String) -> some View {
        let (text, color): (String, Color) = {
            switch status {
            case "done": return ("DONE", .green)
            case "now": return ("NOW", .accentColor)
            case "next": return ("NEXT", .secondary)
            default: return ("LATER", .secondary)
            }
        }()
        return Text(text)
            .font(.caption2.bold())
            .padding(.horizontal, 7).padding(.vertical, 3)
            .background(color.opacity(0.16), in: Capsule())
            .foregroundStyle(color)
    }

    // A binding that edits the local row title; the CLI write happens on submit
    // (commitTitle) so we don't shell out on every keystroke.
    private func titleBinding(_ idx: Int) -> Binding<String> {
        Binding(
            get: { idx < phases.count ? phases[idx].title : "" },
            set: { if idx < phases.count { phases[idx].title = $0 } }
        )
    }

    // MARK: CLI

    private func run(_ args: [String]) async -> CommandemExec.Result {
        await CommandemExec.capture(commandemPath: model.commandemPath, args)
    }

    private func reload(useCache: Bool = false) async {
        loadError = nil
        // Instant paint on remount: serve the cached roadmap (+ cached health)
        // and, if still fresh, skip the refetch entirely. Mutations pass
        // useCache: false so they always reflect the just-written change.
        if useCache, let hit = Self.roadmapCache.cached(project) {
            phases = hit.value.phases
            doc = hit.value.doc
            noManifest = false
            loading = false
            if let h = Self.healthCache.cached(project) { health = h.value }
            if hit.fresh { return }
        }
        let r = await run(["roadmap", project, "--json"])
        if !r.ok {
            // The verb errors when there's no manifest -- treat that as the
            // friendly empty state, not a hard error. Match both the canonical
            // commandem.toml and the legacy polaris.toml so this survives the
            // rename regardless of which name the CLI error mentions.
            if r.combined.localizedCaseInsensitiveContains("commandem.toml")
                || r.combined.localizedCaseInsensitiveContains("polaris.toml")
                || r.combined.localizedCaseInsensitiveContains("manifest") {
                noManifest = true
            } else {
                loadError = r.combined.isEmpty ? "Couldn't load the roadmap." :
                    r.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            loading = false
            return
        }
        noManifest = false
        if let data = r.output.data(using: .utf8),
           let decoded = try? JSONDecoder().decode(RoadmapPayload.self, from: data) {
            phases = decoded.phases
            doc = decoded.doc
            Self.roadmapCache.set(project, decoded)
        }
        loading = false
        await loadHealth()
    }

    private func loadHealth() async {
        // Health is the expensive audit; serve it from a longer-TTL cache so a
        // phase edit (or a tab re-open) doesn't re-run it every time. It
        // self-corrects within the fresh window; the header Reload forces it.
        if let hit = Self.healthCache.cached(project) {
            health = hit.value
            if hit.fresh { return }
        }
        let r = await run(["health", project, "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(HealthPayload.self, from: data),
              let p = decoded.projects.first else { return }
        let summary = HealthSummary(p)
        health = summary
        Self.healthCache.set(project, summary)
    }

    private func addPhase() async {
        let t = newTitle.trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty else { return }
        busy = true
        _ = await run(["roadmap", project, "--add", t, "--status", "next"])
        newTitle = ""
        busy = false
        await reload()
    }

    private func setStatus(_ idx: Int, _ s: String) async {
        guard idx < phases.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--status", s])
        busy = false
        await reload()
    }

    private func commitTitle(_ idx: Int) async {
        guard idx < phases.count else { return }
        let t = phases[idx].title.trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty else { await reload(); return }
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--title", t])
        busy = false
        await reload()
    }

    private func move(_ idx: Int, _ to: Int) async {
        guard idx < phases.count, to >= 0, to < phases.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--move", "\(idx + 1)", "--to", "\(to + 1)"])
        busy = false
        await reload()
    }

    private func remove(_ idx: Int) async {
        guard idx < phases.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--rm", "\(idx + 1)"])
        busy = false
        await reload()
    }

    private func suggest() async {
        suggesting = true
        let r = await run(["roadmap", project, "--suggest"])
        suggestion = (r.ok && !r.output.isEmpty)
            ? r.output.trimmingCharacters(in: .whitespacesAndNewlines)
            : "Couldn't generate suggestions.\n\n" + (r.output.isEmpty ? "(no output)" : r.output)
        suggesting = false
    }
}

// MARK: - decode shapes

// RoadmapPhase mirrors the Go registry.Phase JSON (title/status/note). title is
// var so the row TextField can edit it locally before the commit shells out.
struct RoadmapPhase: Codable, Hashable {
    var title: String
    var status: String
    var note: String?
    var tasks: [RoadmapTask]?
}

struct RoadmapTask: Codable, Hashable {
    var title: String
    var done: Bool?
}

private struct RoadmapPayload: Codable {
    let project: String
    let phases: [RoadmapPhase]
    let doc: RoadmapDoc?
}

// RoadmapDoc mirrors the Go roadmapDocInfo: the project's ROADMAP.md content.
struct RoadmapDoc: Codable, Hashable {
    let path: String
    let content: String
}

// RoadmapPreview is the hermetic fixture for the UI-audit harness: a set of
// phases plus a pre-computed health summary, so a snapshot renders deterministic
// content without a CLI subprocess.
struct RoadmapPreview {
    let phases: [RoadmapPhase]
    let passed: Int
    let total: Int
    let failing: [HealthSummary.Failing]
    var docContent: String? = nil
}

// The `commandem health <proj> --json` shape: {projects:[{name,passed,total,checks}]}.
struct HealthPayload: Codable {
    let projects: [HealthProject]
}

struct HealthProject: Codable {
    let name: String
    let passed: Int
    let total: Int
    let checks: [HealthCheck]
}

struct HealthCheck: Codable {
    let name: String
    let status: String   // pass | warn | fail
    let message: String
}

// HealthSummary is the view model for the strip: a letter grade + the failing/
// warning checks rendered as chips.
struct HealthSummary {
    let passed: Int
    let total: Int
    let failing: [Failing]

    struct Failing: Hashable {
        let name: String
        let label: String
        let message: String
        let warn: Bool
    }

    // Direct init for the preview/snapshot fixture.
    init(passed: Int, total: Int, failing: [Failing]) {
        self.passed = passed
        self.total = total
        self.failing = failing
    }

    init(_ p: HealthProject) {
        passed = p.passed
        total = p.total
        failing = p.checks
            .filter { $0.status == "fail" || $0.status == "warn" }
            .map { Failing(name: $0.name,
                           label: $0.name.replacingOccurrences(of: "_", with: " "),
                           message: $0.message,
                           warn: $0.status == "warn") }
    }

    // Letter grade from the pass ratio -- opinionated, mirrors the CLI's spirit.
    var grade: String {
        guard total > 0 else { return "—" }
        let r = Double(passed) / Double(total)
        switch r {
        case 1.0: return "A"
        case 0.9...: return "A-"
        case 0.8...: return "B"
        case 0.65...: return "C"
        case 0.5...: return "D"
        default: return "F"
        }
    }

    var gradeColor: Color {
        guard total > 0 else { return .secondary }
        let r = Double(passed) / Double(total)
        if r >= 0.9 { return .green }
        if r >= 0.65 { return .orange }
        return .red
    }
}

import SwiftUI

// DebriefView: the per-run Debrief page, reached from a Run Reports row (or
// CommandemModel.openDebrief(runID:)). RENDER SHAPE (stated, per doctrine):
//  - The facts are ONE Text over an AttributedString (DebriefDoc.docText) in
//    one ScrollView, because the task text and failure lines can grow. Content
//    caps are ported into the builder.
//  - The "Next" choices are at most ~7 fixed buttons under the document: the
//    short-and-shallow exception (cost is rows x depth x re-proposal, and
//    these are a handful of flat rows whose per-row actions ARE the point).
//  - The data is shelled off main (CommandemExec.capture) and never read in a
//    render path.
struct DebriefView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    let runID: String
    /// Snapshot/probe seam: a decoded fixture renders without shelling.
    var previewData: DebriefData? = nil
    @Environment(\.dismiss) private var dismiss

    @State private var data: DebriefData?
    @State private var document = AttributedString("Loading Debrief…")
    @State private var loadError: String?
    @State private var loading = false
    @State private var pending: PendingChoice?
    @State private var notice = ""
    @State private var showReview = false
    @State private var showReplay = false
    @State private var running = false
    @State private var checkingDone = false
    @State private var taskDraft: TaskDraft?

    struct TaskDraft: Identifiable {
        let choice: DebriefData.Choice
        let args: [String]
        var text = ""
        var id: String { choice.id }
    }

    struct PendingChoice: Identifiable, Equatable {
        let choice: DebriefData.Choice
        let args: [String]
        var id: String { choice.id }
    }

    private var validID: Bool { DebriefDoc.isValidRunID(runID) }

    init(model: CommandemModel, runID: String, previewData: DebriefData? = nil) {
        self.model = model; self.runID = runID; self.previewData = previewData
        _data = State(initialValue: previewData)
        _document = State(initialValue: previewData.map { DebriefDoc.docText($0) }
                          ?? AttributedString("Loading Debrief…"))
    }

    var body: some View {
        let _ = RenderWatch.tick("DebriefView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Debrief", systemImage: "flag.checkered").font(.title2).bold()
                Text(data?.project ?? "").font(.headline).foregroundStyle(.secondary)
                Spacer()
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                    .help("Reload this Debrief")
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Text("Run \(runID)").font(.caption.monospaced()).foregroundStyle(.secondary)
                .padding(.horizontal)
            Divider().padding(.top, Space.sm)

            // ONE scroller: the document, then the Next choices under it, so a
            // short window never hides the facts behind a tall button block.
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    Text(document)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding()
                        .accessibilityHidden(true)
                        .overlay {
                            NativeAccessibleText(identifier: "debrief.document",
                                                 label: String(document.characters))
                        }
                    Divider()
                    nextSection
                }
            }
        }
        .frame(minWidth: 620, idealWidth: 720, minHeight: 480, idealHeight: 640)
        .accessibilityIdentifier("debrief")
        .task { if previewData == nil { await load() } }
        .onAppear { if !validID { loadError = "\"\(DebriefDoc.cap(runID, 60))\" is not a valid run id." } }
        .sheet(isPresented: $showReview) { BranchReviewView(model: model) }
        .sheet(isPresented: $showReplay) { ReplayView(model: model, runID: runID) }

        .sheet(item: $taskDraft) { draft in
            VStack(alignment: .leading, spacing: Space.sm) {
                Text(draft.choice.label ?? "New task").font(.headline)
                Text("Write the new brief. The text below is what gets staged.")
                    .font(.caption).foregroundStyle(.secondary)
                TextEditor(text: Binding(get: { taskDraft?.text ?? "" }, set: { taskDraft?.text = $0 }))
                    .frame(minHeight: 120).border(Color.secondary.opacity(0.3))
                    .accessibilityIdentifier("debrief.newtask.text")
                Text(sideEffectsText(draft.choice)).font(.caption).foregroundStyle(.secondary)
                HStack {
                    Spacer()
                    Button("Cancel") { taskDraft = nil }.keyboardShortcut(.cancelAction)
                    Button("Continue") {
                        var args = draft.args
                        args.append((taskDraft?.text ?? "").trimmingCharacters(in: .whitespacesAndNewlines))
                        let c = draft.choice
                        taskDraft = nil
                        // A dialog presented while a sheet is closing can be dropped: defer a tick.
                        Task { @MainActor in
                            try? await Task.sleep(nanoseconds: 350_000_000)
                            pending = PendingChoice(choice: c, args: args)
                        }
                    }
                    .disabled((taskDraft?.text ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
            .padding().frame(width: 480)
        }
        .confirmationDialog(
pending.map { "Run: \($0.choice.label ?? $0.choice.id)?" } ?? "",
                            isPresented: Binding(get: { pending != nil }, set: { if !$0 { pending = nil } }),
                            titleVisibility: .visible, presenting: pending) { p in
            Button(p.choice.label ?? p.choice.id) { Task { await run(p) } }
            Button("Cancel", role: .cancel) { pending = nil }
        } message: { p in
            Text(sideEffectsText(p.choice) + "\n\ncommandem " + p.args.joined(separator: " "))
        }
    }

    // MARK: Next

    private func sideEffectsText(_ c: DebriefData.Choice) -> String {
        let s = (c.side_effects ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return s.isEmpty ? "Side effects were not stated by this build. Treat it as changing state." : DebriefDoc.cap(s, 600)
    }

    @ViewBuilder private var nextSection: some View {
        let choices = Array((data?.next ?? []).prefix(8))
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("NEXT").font(.caption.bold()).foregroundStyle(.secondary)
            if let loadError {
                Text(loadError).font(.caption).foregroundStyle(StatusPalette.bad)
                    .textSelection(.enabled)
                Button("Retry") { Task { await load() } }
                    .disabled(loading)
                    .accessibilityIdentifier("debrief.retry")
            } else if data == nil {
                Text(loading ? "Loading…" : "No Debrief loaded.").font(.caption).foregroundStyle(.secondary)
            } else if choices.isEmpty {
                Text("No next choices were offered for this run.").font(.caption).foregroundStyle(.secondary)
            }
            ForEach(choices) { c in choiceRow(c) }
            if !notice.isEmpty {
                Text(notice).font(.caption).foregroundStyle(StatusPalette.info).textSelection(.enabled)
            }
        }
        .padding()
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private func choiceRow(_ c: DebriefData.Choice) -> some View {
        let route = DebriefDoc.route(for: c, branch: data?.changes?.branch)
        let unavailableReason = Self.unavailableReason(route)
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline) {
                Button(c.label ?? c.id) { act(c, route) }
                    .disabled(unavailableReason != nil || running || checkingDone || loadError != nil || data == nil)
                    .accessibilityIdentifier("debrief.next.\(c.id)")
                if let why = unavailableReason {
                    Text(why).font(.caption).foregroundStyle(.secondary)
                }
            }
            if unavailableReason == nil {
                Text(sideEffectsText(c)).font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    static func unavailableReason(_ route: DebriefDoc.Route) -> String? {
        if case .unavailable(let why) = route { return why }
        return nil
    }

    private func act(_ c: DebriefData.Choice, _ route: DebriefDoc.Route) {
        switch route {
        case .unavailable: break
        case .replay: showReplay = true
        case .branchReview:
            if let b = data?.changes?.branch, let p = data?.project {
                model.pendingReviewBranch = p + "\t" + b
            }
            showReview = true
        case .argv(let args):
            if c.id == "mark_done" {
                guard !checkingDone else { return }
                checkingDone = true
                let project = data?.project ?? ""
                let ref = data?.mission_ref ?? ""
                let prefix = project + "@"
                let id = ref.hasPrefix(prefix) ? String(ref.dropFirst(prefix.count)) : nil
                Task { @MainActor in
                    defer { checkingDone = false }
                    if await MissionDoneEvidence.allow(commandemPath: model.commandemPath, project: project, missionID: id) {
                        await run(PendingChoice(choice: c, args: MissionDoneEvidence.guarded(args, missionID: id)))
                    }
                }
            } else {
                pending = PendingChoice(choice: c, args: args)
            }
        case .needsTask(let args): taskDraft = TaskDraft(choice: c, args: args)
        }
    }

    private func run(_ p: PendingChoice) async {
        pending = nil
        guard validID, !running else { return }
        running = true
        // `running` stays set through the reload so a second click cannot stage a second run.
        defer { running = false }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, p.args)
        let text = (r.ok ? r.output : r.combined).trimmingCharacters(in: .whitespacesAndNewlines)
        notice = (r.ok ? "Done: " : "Failed: ") + (p.choice.label ?? p.choice.id)
            + (text.isEmpty ? "" : "\n" + DebriefDoc.cap(text, 600))
        await load(keepNotice: true)
    }

    // MARK: Load

    /// LiveSnapshot-only seam: when set, a Debrief load is answered from a fixture
    /// instead of shelling the CLI, so the assembled-window harness can prove the
    /// real open path (palette/URL -> Run Reports -> nested Debrief sheet) without
    /// touching the owner's data. nil in production.
    @MainActor static var liveFixtureLoader: ((String) -> DebriefData?)?

    private func load(keepNotice: Bool = false) async {
        guard validID else { return }
        if let fixture = Self.liveFixtureLoader?(runID) {
            loadError = nil; data = fixture; document = DebriefDoc.docText(fixture); loading = false
            return
        }
        loading = true
        if !keepNotice { notice = "" }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["debrief", runID, "--json"], timeout: 20)
        loading = false
        if let decoded = DebriefDoc.decode(Data(r.output.utf8)) {
            if let why = DebriefDoc.mismatch(decoded, requested: runID) {
                loadError = why; data = nil
                document = AttributedString("The Debrief could not be loaded.")
                return
            }
            loadError = nil
            data = decoded
            document = DebriefDoc.docText(decoded)
        } else {
            loadError = DebriefDoc.loadErrorText(stderr: r.stderr.isEmpty ? r.output : r.stderr,
                                                 exitCode: r.exitCode, runID: runID)
            // Stale facts with live Next buttons would mislead: drop them.
            data = nil
            document = AttributedString("The Debrief could not be loaded.")
        }
    }
}

extension CommandemModel {
    /// THE single way to open a run's Debrief by run id (unit 2 points the
    /// finished-run notification here). Opens Run Reports on that run's
    /// Debrief page via the window's existing pendingWindowCommand seam.
    func openDebrief(runID: String) {
        guard DebriefDoc.isValidRunID(runID) else { return }
        pendingDebriefRunID = runID
        pendingWindowCommand = "debrief"
    }
}

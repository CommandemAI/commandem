import AppKit
import SwiftUI

// Shared formatters for PolarisDialogs views. Hoisted to file-level
// to avoid allocating new instances inside view bodies / computed
// properties that re-evaluate on every SwiftUI tick.

private let dialogsISOFmt: ISO8601DateFormatter = {
    let f = ISO8601DateFormatter()
    f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
    return f
}()

private let dialogsISOPlain: ISO8601DateFormatter = {
    ISO8601DateFormatter()
}()

private let dialogsShortTimeFmt: DateFormatter = {
    let f = DateFormatter()
    f.timeStyle = .short; f.dateStyle = .none
    return f
}()

private let dialogsMediumDateFmt: DateFormatter = {
    let f = DateFormatter()
    f.dateStyle = .medium; f.timeStyle = .none
    return f
}()

private let dialogsResetTimeFmt: DateFormatter = {
    let f = DateFormatter()
    f.dateFormat = "EEE h:mm a"
    return f
}()

/// Parse an ISO8601 timestamp (with or without fractional seconds)
/// using the file-level formatters.
private func dialogsParseISO(_ ts: String) -> Date? {
    dialogsISOFmt.date(from: ts) ?? dialogsISOPlain.date(from: ts)
}

private let dialogsDecimalFmt: NumberFormatter = {
    let f = NumberFormatter(); f.numberStyle = .decimal
    return f
}()

/// Format an integer with grouped decimal separators (e.g. 1,234).
private func dialogsGrouped(_ n: Int) -> String {
    dialogsDecimalFmt.string(from: NSNumber(value: n)) ?? "\(n)"
}

struct AddProjectView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss

    @State private var dir = ""
    @State private var manifestText = ""
    @State private var loaded = false      // true once manifest text is in buffer
    @State private var working = false     // a subprocess (init/add) is in flight
    @State private var lastError: String?

    private var manifestPath: String {
        dir.isEmpty ? "" : (dir as NSString).appendingPathComponent("polaris.toml")
    }

    private var manifestExists: Bool {
        !manifestPath.isEmpty &&
            FileManager.default.fileExists(atPath: manifestPath)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Add a project").font(.title2).bold()
            Text("Pick a code directory, edit the scaffolded polaris.toml in place, then Register. No drop-to-editor required.")
                .font(.callout).foregroundStyle(.secondary)

            HStack {
                TextField("Project directory", text: $dir)
                    .textFieldStyle(.roundedBorder)
                    .disabled(loaded || working)
                Button("Choose…") { chooseDir() }
                    .disabled(loaded || working)
            }

            if loaded {
                HStack(spacing: 6) {
                    Image(systemName: "doc.text").foregroundStyle(.secondary)
                    Text(manifestPath).font(.caption.monospaced())
                        .foregroundStyle(.secondary).textSelection(.enabled)
                        .lineLimit(1).truncationMode(.middle)
                    Spacer()
                }
                // CodeEditor: TOML-safe (no smart-quote substitution).
                CodeEditor(text: $manifestText)
                    .frame(minHeight: 240)
                    .overlay(RoundedRectangle(cornerRadius: 6)
                        .stroke(Color.secondary.opacity(0.3)))
            }

            if let err = lastError {
                Text(err).font(.caption).foregroundStyle(.red)
            }

            HStack {
                Spacer()
                Button("Cancel") { dismiss() }
                    .disabled(working)
                if loaded {
                    Button("Register") {
                        Task { await register() }
                    }
                    .keyboardShortcut(.defaultAction)
                    .disabled(working ||
                        manifestText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                } else {
                    Button(manifestExists ? "Edit & Register" : "Scaffold & Edit") {
                        Task { await loadOrScaffold() }
                    }
                    .keyboardShortcut(.defaultAction)
                    .disabled(working ||
                        dir.trimmingCharacters(in: .whitespaces).isEmpty)
                }
                if working { ProgressView().controlSize(.small) }
            }
        }
        .padding(20)
        .frame(width: 620)
    }

    private func chooseDir() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.prompt = "Choose"
        panel.message = "Choose the project's code directory"
        if panel.runModal() == .OK, let url = panel.url {
            dir = url.path
        }
    }

    // loadOrScaffold runs `polaris init` if the manifest is absent
    // (idempotent: polaris init errors if it already exists, which
    // we treat as "already there, proceed to load"). Then reads the
    // file into manifestText so the user can edit it inline.
    private func loadOrScaffold() async {
        lastError = nil
        working = true
        defer { working = false }
        if !manifestExists {
            let r = await PolarisExec.capture(polarisPath: model.polarisPath,
                                              ["init", dir])
            if !r.ok {
                lastError = "scaffold failed: \(r.output)"
                return
            }
        }
        do {
            manifestText = try String(contentsOfFile: manifestPath, encoding: .utf8)
        } catch {
            lastError = "read failed: \(error.localizedDescription)"
            return
        }
        loaded = true
    }

    private func register() async {
        lastError = nil
        working = true
        defer { working = false }
        // 1. Write the in-buffer edits to disk.
        do {
            try manifestText.write(toFile: manifestPath,
                                   atomically: true, encoding: .utf8)
        } catch {
            lastError = "write failed: \(error.localizedDescription)"
            return
        }
        // 2. Register the project (re-syncs the central registry from
        // the just-written manifest).
        let r = await PolarisExec.capture(polarisPath: model.polarisPath,
                                          ["add", dir])
        if !r.ok {
            lastError = "polaris add failed: \(r.output)"
            return
        }
        model.flash("Registered project at \(dir)")
        dismiss()
    }
}

// CommandPaletteView is the ⌘K quick-switcher - the defining
// "command center" interaction. Type to fuzzy-filter projects and
// verbs; Enter runs the top match, click runs any. macOS-13-friendly
// (no .onKeyPress): Enter = top result, click = that result, Esc =
// close. Pure dispatch + selection; no logic in Swift.
struct CommandPaletteView: View {
    @ObservedObject var model: PolarisModel
    @Binding var selection: String?
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var highlight = 0
    @FocusState private var focused: Bool

    private struct Item: Identifiable {
        let id = UUID()
        let title: String
        let run: () -> Void
    }

    private var items: [Item] {
        var out: [Item] = []
        for p in model.projects.sorted(by: { $0.name < $1.name }) {
            let n = p.name
            out.append(Item(title: "Go to \(n)") { selection = n })
            out.append(Item(title: "\(n) - Open in claude") {
                PolarisDispatch.open(polarisPath: model.polarisPath, project: n)
                model.flash("Opening \(n) in claude")
            })
            out.append(Item(title: "\(n) - Open in VS Code") {
                PolarisDispatch.openCode(polarisPath: model.polarisPath, project: n)
            })
            out.append(Item(title: "\(n) - Run") {
                PolarisDispatch.runJob(polarisPath: model.polarisPath, project: n)
                model.flash("Started \(n)")
            })
            out.append(Item(title: "\(n) - Stop") {
                PolarisDispatch.stopJob(polarisPath: model.polarisPath, project: n)
                model.flash("Stopping \(n)")
            })
            out.append(Item(title: "\(n) - Dismiss") {
                PolarisDispatch.ack(polarisPath: model.polarisPath, project: n)
                model.flash("Dismissed \(n)")
            })
            out.append(Item(title: "\(n) - Snooze 24h") {
                PolarisDispatch.snooze(polarisPath: model.polarisPath,
                                       project: n, duration: "24h")
                model.flash("Snoozed \(n) 24h")
            })
        }
        return out
    }

    private var filtered: [Item] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return Array(items.prefix(50)) }
        return items.filter { paletteMatch(title: $0.title, query: q) }
    }

    var body: some View {
        let list = filtered
        VStack(spacing: 0) {
            TextField("Jump to a project or run a verb…", text: $query)
                .textFieldStyle(.plain)
                .font(.title3)
                .padding(14)
                .focused($focused)
                .onSubmit {
                    let idx = min(highlight, list.count - 1)
                    if idx >= 0 { list[idx].run(); dismiss() }
                }
                .onChange(of: query) { _ in highlight = 0 }
            Divider()
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(spacing: 0) {
                        ForEach(Array(list.enumerated()), id: \.element.id) { i, it in
                            Button {
                                it.run(); dismiss()
                            } label: {
                                HStack {
                                    Text(it.title)
                                    Spacer()
                                }
                                .contentShape(Rectangle())
                                .padding(.horizontal, 14)
                                .padding(.vertical, 7)
                                .background(i == highlight
                                    ? Color.accentColor.opacity(0.15)
                                    : Color.clear)
                                .cornerRadius(4)
                            }
                            .buttonStyle(.plain)
                            .id(it.id)
                        }
                        if list.isEmpty {
                            Text("No matches")
                                .foregroundStyle(.secondary)
                                .padding(20)
                        }
                    }
                }
                .frame(maxHeight: 360)
                .onChange(of: highlight) { idx in
                    if idx < list.count {
                        withAnimation { proxy.scrollTo(list[idx].id) }
                    }
                }
            }
            Divider()
            HStack {
                Text("↑↓ navigate · ↩ run · esc close")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding(8)
        }
        .frame(width: 520)
        .onAppear { focused = true }
        .background(PaletteKeyHandler(
            onUp: { highlight = max(0, highlight - 1) },
            onDown: { highlight = min(list.count - 1, highlight + 1) }
        ))
    }
}

private struct PaletteKeyHandler: NSViewRepresentable {
    let onUp: () -> Void
    let onDown: () -> Void

    func makeNSView(context: Context) -> KeyView {
        let v = KeyView()
        v.onUp = onUp
        v.onDown = onDown
        return v
    }
    func updateNSView(_ v: KeyView, context: Context) {
        v.onUp = onUp
        v.onDown = onDown
    }

    final class KeyView: NSView {
        var onUp: (() -> Void)?
        var onDown: (() -> Void)?
        override var acceptsFirstResponder: Bool { true }
        override func keyDown(with event: NSEvent) {
            switch event.keyCode {
            case 126: onUp?()
            case 125: onDown?()
            default: super.keyDown(with: event)
            }
        }
    }
}

// AgentsView is the cross-project agent runtime surface (#3 of the
// "main goal" punch-list): one place to see every queued / in-flight
// / awaiting-approval / terminal AgentRun across all projects and
// act on them without dropping to `polaris queue` / `polaris approve
// --all` / `polaris kill --all` in the terminal. The Go CLI owns
// state; this is a pure renderer + action dispatcher.
//
// Polls `polaris queue --json` every 3s while the sheet is open
// (cheap; reads agents.json), so completed runs appear and approved
// ones transition without manual refresh.
struct AgentsView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss
    @State private var runs: [PolarisAgentRuns.Run] = []
    @State private var loading = true
    @State private var working = false   // a bulk action (approve --all / kill) is in flight
    @State private var lastError: String?

    private var awaiting: [PolarisAgentRuns.Run] {
        runs.filter { $0.isAwaitingApproval }
    }
    private var live: [PolarisAgentRuns.Run] {
        runs.filter { $0.isInFlight }
    }
    private var queued: [PolarisAgentRuns.Run] {
        runs.filter { AgentPhase(rawValue: $0.phase) == .queued }
    }
    private var terminal: [PolarisAgentRuns.Run] {
        runs.filter { $0.isTerminal }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Image(systemName: "brain").font(.title2)
                Text("Agent runs").font(.title2).bold()
                Spacer()
                if loading || working {
                    ProgressView().controlSize(.small)
                }
                Button {
                    Task { await refresh() }
                } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Refresh")
                .accessibilityLabel("Refresh agent runs")
                .keyboardShortcut("r", modifiers: .command)
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }

            // Summary row: counts per phase so the user has a one-line read.
            HStack(spacing: 14) {
                summaryChip("Awaiting", awaiting.count, .orange)
                summaryChip("Live", live.count, .blue)
                summaryChip("Queued", queued.count, .secondary)
                summaryChip("Terminal", terminal.count, .secondary)
            }
            .font(.caption)

            // Pipeline visualization: at-a-glance flow from queued to done.
            pipelineView

            // Bulk action bar.
            HStack {
                Button {
                    Task { await runVerb(["approve", "--all"], "Approving all awaiting-approval runs") }
                } label: {
                    Label("Approve all awaiting", systemImage: "checkmark.circle")
                }
                .disabled(awaiting.isEmpty || working)
                Button(role: .destructive) {
                    Task { await runVerb(["kill", "--all"], "Killing all runs + dropping stop sentinel") }
                } label: {
                    Label("Kill all", systemImage: "stop.fill")
                }
                .disabled(working)
                Button {
                    Task { await runVerb(["kill", "--clear"], "Cleared stop sentinel") }
                } label: {
                    Label("Clear sentinel", systemImage: "arrow.uturn.left")
                }
                .disabled(working)
                .help("Lifts a prior kill sentinel so the runner can drain again.")
                Spacer()
            }

            if let err = lastError {
                Text(err).font(.caption).foregroundStyle(.red)
            }

            // Live runs feed.
            if runs.isEmpty && !loading {
                ContentUnavailableCompat(
                    title: "No agent runs",
                    systemImage: "tray",
                    description: "Enqueue work with `polaris enqueue <project> \"<task>\"` to populate this view.")
                    .frame(maxHeight: .infinity)
            } else {
                List {
                    section("Awaiting your approval", awaiting)
                    section("In flight", live)
                    section("Queued", queued)
                    section("Recent (terminal)", terminal)
                }
                .frame(minHeight: 320)
            }
        }
        .padding(18)
        .frame(width: 760, height: 560)
        .task {
            await refresh()
            // Poll every 10s while the sheet is open. refresh() shells
            // `polaris queue --json` (a subprocess, not just an
            // agents.json read), so 3s was ~200 spawns per 10 min the
            // sheet sat open; 10s is plenty for a run-status view.
            // Cancels when the .task is torn down on sheet dismiss.
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 10_000_000_000)
                if Task.isCancelled { break }
                await refresh()
            }
        }
    }

    @ViewBuilder
    private func summaryChip(_ title: String, _ n: Int, _ color: Color) -> some View {
        HStack(spacing: 4) {
            Circle().fill(color).frame(width: 6, height: 6)
                .accessibilityHidden(true)
            Text("\(title): \(n)")
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(title): \(n)")
    }

    @ViewBuilder
    private func section(_ title: String,
                         _ items: [PolarisAgentRuns.Run]) -> some View {
        if !items.isEmpty {
            Section(title) {
                ForEach(items) { r in
                    runRow(r)
                }
            }
        }
    }

    @ViewBuilder
    private func runRow(_ r: PolarisAgentRuns.Run) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Text(r.project).font(.callout).bold()
                Text("·").foregroundStyle(.secondary)
                Text(r.phase).font(.caption.monospaced())
                    .padding(.horizontal, 6).padding(.vertical, 1)
                    .background(phaseColor(r.phase).opacity(0.18),
                                in: Capsule())
                    .foregroundStyle(phaseColor(r.phase))
                if let m = r.mode, !m.isEmpty {
                    Text("mode=\(m)").font(.caption2)
                        .foregroundStyle(.secondary)
                }
                if r.unattended == true {
                    Image(systemName: "bolt").font(.caption2)
                        .foregroundStyle(.secondary)
                        .help("Started by the runner (unattended).")
                        .accessibilityLabel("Unattended run")
                }
                Spacer()
                if r.isAwaitingApproval {
                    Button("Approve") {
                        Task { await runVerb(["approve", "--run", r.runID],
                            "Approved \(r.project) (\(r.runID.prefix(8)))") }
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    .disabled(working)
                }
                if r.isInFlight {
                    Button("Kill") {
                        Task { await runVerb(["kill", "--run", r.runID],
                            "Killed \(r.project) (\(r.runID.prefix(8)))") }
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(working)
                    .foregroundStyle(.red)
                }
            }
            Text(r.task).font(.callout).lineLimit(2).truncationMode(.tail)
                .foregroundStyle(.secondary)
            if let ts = r.enqueuedAt, !ts.isEmpty {
                Text(ts).font(.caption2).foregroundStyle(.tertiary)
            }
            if let err = r.err, !err.isEmpty {
                Text(err).font(.caption).foregroundStyle(.red)
                    .lineLimit(2).truncationMode(.tail)
            }
            if r.isAwaitingApproval, let plan = r.plan, !plan.isEmpty {
                DisclosureGroup("Plan preview") {
                    Text(plan)
                        .font(.system(.caption2, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(6)
                }
                .font(.caption)
            }
        }
        .padding(.vertical, 4)
    }

    private func phaseColor(_ phase: String) -> Color {
        agentPhaseColor(phase)
    }

    // Pipeline stages for the flow visualization.
    private var pipelineStages: [(label: String, count: Int, color: Color)] {
        let planning = runs.filter { AgentPhase(rawValue: $0.phase) == .planning }
        let awaitingApproval = runs.filter {
            AgentPhase.matches($0.phase, AgentPhase.needsApproval)
        }
        let executing = runs.filter {
            AgentPhase.matches($0.phase, [.executing, .running])
        }
        let done = runs.filter {
            AgentPhase.matches($0.phase, AgentPhase.terminal)
        }
        return [
            ("Queued", queued.count, phaseColor("queued")),
            ("Planning", planning.count, phaseColor("planning")),
            ("Awaiting", awaitingApproval.count, phaseColor("awaiting-approval")),
            ("Executing", executing.count, phaseColor("executing")),
            ("Done", done.count, phaseColor("done")),
        ]
    }

    @ViewBuilder
    private var pipelineView: some View {
        HStack(spacing: 0) {
            ForEach(Array(pipelineStages.enumerated()), id: \.offset) { idx, stage in
                if idx > 0 {
                    Image(systemName: "arrow.right")
                        .font(.caption2)
                        .foregroundStyle(.tertiary)
                        .padding(.horizontal, 4)
                        .accessibilityHidden(true)
                }
                HStack(spacing: 4) {
                    Circle()
                        .fill(stage.color)
                        .frame(width: 7, height: 7)
                        .accessibilityHidden(true)
                    Text(stage.label)
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                    Text("(\(stage.count))")
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(stage.count > 0 ? stage.color : .secondary)
                }
                .padding(.horizontal, 6).padding(.vertical, 4)
                .background(stage.count > 0 ? stage.color.opacity(0.08) : Color.clear,
                            in: RoundedRectangle(cornerRadius: 4))
                .accessibilityElement(children: .combine)
                .accessibilityLabel("\(stage.label): \(stage.count)")
            }
        }
        .padding(.vertical, 2)
    }

    private func refresh() async {
        loading = true
        runs = await PolarisAgentRuns.list(polarisPath: model.polarisPath)
        loading = false
    }

    // runVerb shells a polaris verb (approve / kill ...) and toasts
    // the outcome. Refreshes the list immediately so the UI reflects
    // the new state without waiting for the next poll tick.
    private func runVerb(_ args: [String], _ successMsg: String) async {
        working = true
        lastError = nil
        defer { working = false }
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, args)
        if !r.ok {
            lastError = "polaris \(args.joined(separator: " ")) failed: \(r.output)"
            return
        }
        model.flash(successMsg)
        await refresh()
    }
}

// RealUsageBars renders the GROUND-TRUTH subscription windows harvested by
// `polaris statusline` from Claude Code's statusLine rate_limits -- the same
// 5h / 7d / per-model numbers Claude's own /usage shows. Standalone so it
// stays off UsageView's already-large body.
private struct RealUsageBars: View {
    let real: PolarisUsage.Real
    var body: some View {
        let bars: [(String, Double)] = [
            ("5-hour", real.fiveHour?.usedPercentage),
            ("7-day", real.sevenDay?.usedPercentage),
            ("7-day Opus", real.sevenDayOpus?.usedPercentage),
            ("7-day Sonnet", real.sevenDaySonnet?.usedPercentage),
        ].compactMap { label, p in p.map { (label, $0) } }
        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 5) {
                Image(systemName: "checkmark.seal.fill").foregroundStyle(.green).font(.caption2)
                Text("Claude subscription — live (from /usage)")
                    .font(.caption).foregroundStyle(.secondary)
            }
            ForEach(bars, id: \.0) { label, pct in
                VStack(alignment: .leading, spacing: 2) {
                    HStack {
                        Text(label).font(.caption)
                        Spacer()
                        Text("\(Int(pct.rounded()))%")
                            .font(.caption.monospacedDigit())
                            .foregroundStyle(pct > 80 ? .orange : .secondary)
                    }
                    GeometryReader { geo in
                        ZStack(alignment: .leading) {
                            RoundedRectangle(cornerRadius: 4).fill(Color.secondary.opacity(0.15))
                            RoundedRectangle(cornerRadius: 4)
                                .fill(pct > 80 ? Color.orange : Color.green)
                                .frame(width: geo.size.width * CGFloat(min(pct, 100)) / 100)
                        }
                    }
                    .frame(height: 8)
                    .accessibilityLabel("\(label): \(Int(pct.rounded())) percent used")
                }
            }
        }
        .padding(10)
        .background(Color.green.opacity(0.06), in: RoundedRectangle(cornerRadius: 10))
    }
}

// UsageView shows `polaris usage` - Claude usage summed across all
// projects + a per-project breakdown. Reached from the toolbar; the
// honest "total usage" (consumption, not subscription headroom).
struct UsageView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss
    @State private var report: PolarisUsage.Report?
    @State private var loading = true
    @State private var seg = 0  // 0 = local (polaris), 1 = claude.ai live

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Claude usage").font(.title2).bold()
                Picker("", selection: $seg) {
                    Text("Local (polaris)").tag(0)
                    Text("claude.ai (live)").tag(1)
                }
                .pickerStyle(.segmented).labelsHidden().frame(width: 280)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
            .padding()
            Divider()
            if seg == 1 {
                ClaudeUsagePane()
            } else if loading {
                ProgressView().controlSize(.small).frame(maxWidth: .infinity).padding(40)
            } else if let r = report {
                ScrollView {
                    VStack(alignment: .leading, spacing: 14) {
                        if let w = r.window {
                            let win = w.type == "five_hour" ? "5-hour" : w.type
                            let reset: String = {
                                guard let d = dialogsISOPlain.date(from: w.resetsAt) else { return "" }
                                return dialogsResetTimeFmt.string(from: d)
                            }()
                            HStack(spacing: 6) {
                                Image(systemName: w.overage ? "bolt.fill"
                                      : (w.stale ? "clock.badge.exclamationmark" : "clock"))
                                Text(w.stale
                                     ? "Last \(win) window (rolled - run a chat to refresh)"
                                     : "Current \(win) window · resets \(reset)")
                                    .font(.headline)
                                if w.overage {
                                    Text("ON OVERAGE").font(.caption2).bold()
                                        .padding(.horizontal, 5).padding(.vertical, 1)
                                        .background(Color.orange.opacity(0.25),
                                                    in: Capsule())
                                }
                            }
                            .foregroundStyle(w.overage ? .orange : .primary)
                            VStack(alignment: .leading, spacing: 5) {
                                row("Your messages", dialogsGrouped(w.consumed.userMessages))
                                row("Agent messages", dialogsGrouped(w.consumed.assistantMessages))
                                row("Input tokens", dialogsGrouped(w.consumed.inputTokens))
                                row("Output tokens", dialogsGrouped(w.consumed.outputTokens))
                            }
                            if let e = w.estimate, let p = w.pctUsed {
                                let tone: Color = w.overage || p >= 100 ? .red
                                    : (p >= 80 ? .orange : .secondary)
                                HStack(spacing: 6) {
                                    Image(systemName: "gauge.medium")
                                    Text("est. headroom ≈ ≥\(p)% used")
                                        .bold()
                                    Text("· median limit-hit ~\(dialogsGrouped(e.medianOut)) out-tok over \(e.samples) window\(e.samples == 1 ? "" : "s") (range \(dialogsGrouped(e.minOut))–\(dialogsGrouped(e.maxOut)))")
                                        .foregroundStyle(.secondary)
                                }
                                .font(.caption)
                                .foregroundStyle(tone)
                            } else {
                                Text("est. headroom: unknown (no observed limit-hit yet)")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                            Text("Estimate is a polaris-observed proxy (upper-bound %), not ground truth - claude.ai / other CLI draws the same quota uncounted; that page is authoritative.")
                                .font(.caption2).foregroundStyle(.secondary)
                            Divider()
                        }
                        Text("Total · \(r.projects.count) projects")
                            .font(.headline)
                        VStack(alignment: .leading, spacing: 5) {
                            row("Sessions", dialogsGrouped(r.total.sessions))
                            row("Your messages", dialogsGrouped(r.total.userMessages))
                            row("Agent messages", dialogsGrouped(r.total.assistantMessages))
                            row("Input tokens", dialogsGrouped(r.total.inputTokens))
                            row("Output tokens", dialogsGrouped(r.total.outputTokens))
                        }
                        Text("Consumption across all registered projects. Anthropic exposes no subscription-quota/headroom API - this is what's used, not what's left.")
                            .font(.caption2).foregroundStyle(.secondary)
                        Divider()
                        Text("By project (busiest first)").font(.headline)
                        ForEach(r.projects) { p in
                            if p.sessions > 0 {
                                HStack {
                                    Text(p.name)
                                    Spacer()
                                    Text("\(dialogsGrouped(p.sessions)) sess · you \(dialogsGrouped(p.userMessages)) / agent \(dialogsGrouped(p.assistantMessages)) · \(dialogsGrouped(p.outputTokens)) out")
                                        .font(.caption.monospacedDigit())
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                    .padding()
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            } else {
                ContentUnavailableCompat(
                    title: "No usage data",
                    systemImage: "chart.bar",
                    description: "Couldn't read usage.")
            }
        }
        .frame(width: 780, height: 700)
        .task {
            report = await PolarisUsage.fetch(polarisPath: model.polarisPath)
            loading = false
        }
    }

    @ViewBuilder private func row(_ label: String, _ value: String) -> some View {
        HStack {
            Text(label).foregroundStyle(.secondary)
            Spacer()
            Text(value).font(.body.monospacedDigit())
        }
        .frame(maxWidth: 380)
    }
}

// OverviewView is the Docker-Desktop-style landing: a global
// at-a-glance dashboard (status, bucket counts, live chat streams,
// what needs you, recent activity, usage snapshot, quick actions)
// instead of a bare "select a project" placeholder. Shown when no
// project is selected or via the Home toolbar button.
struct OverviewView: View {
    @ObservedObject var model: PolarisModel
    @ObservedObject var chatRegistry: ChatRegistry
    let connection: String
    let onSelect: (String) -> Void
    let onAdd: () -> Void
    let onPalette: () -> Void
    let onUsage: () -> Void
    let onHealth: () -> Void
    let onMonitor: () -> Void

    @State private var activity: [PolarisHistory.Entry] = []
    @State private var usageReport: PolarisUsage.Report?
    private var usage: PolarisUsage.Totals? { usageReport?.total }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                HStack(spacing: 10) {
                    // The polar bear is the brand face; its sunglasses
                    // reflect live state (! attention, ? waiting, etc.).
                    PolarBearView(mood: bearMood(model), size: 44)
                        .background(Color.white)
                        .clipShape(RoundedRectangle(cornerRadius: 9))
                        .help(bearMood(model).label)
                    VStack(alignment: .leading, spacing: 0) {
                        Text("Polaris").font(.title).bold()
                        Text(bearMood(model).label)
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Circle()
                        .fill(model.streamConnected ? .green : .orange)
                        .frame(width: 8, height: 8)
                        .accessibilityLabel(model.streamConnected ? "Connected" : "Reconnecting")
                    Text(connection).font(.caption).foregroundStyle(.secondary)
                }

                HStack(spacing: 12) {
                    stat("Needs attention", model.attentionProjects.count, .orange) {
                        if let p = model.attentionProjects.first { onSelect(p.name) }
                    }
                    stat("Active", model.activeProjects.count, .blue) {
                        if let p = model.activeProjects.first { onSelect(p.name) }
                    }
                    stat("Idle", model.quietProjects.count, .secondary) {
                        if let p = model.quietProjects.first { onSelect(p.name) }
                    }
                    stat("Projects", model.projects.count, .primary) {}
                }

                let live = chatRegistry.activeChats
                if !live.isEmpty {
                    Text("Live sessions").font(.headline)
                    ForEach(live, id: \.project) { entry in
                        LiveChatCard(project: entry.project,
                                     chat: entry.chat,
                                     onSelect: { onSelect(entry.project) })
                    }
                }

                Text("Needs attention").font(.headline)
                if model.attentionProjects.isEmpty {
                    Text("Nothing needs you right now.")
                        .foregroundStyle(.secondary).font(.callout)
                } else {
                    ForEach(model.attentionProjects) { p in
                        Button { onSelect(p.name) } label: {
                            HStack {
                                Circle().fill(.orange).frame(width: 7, height: 7)
                                    .accessibilityHidden(true)
                                Text(p.name)
                                Spacer()
                                Text(summary(of: p)).font(.caption)
                                    .foregroundStyle(.secondary).lineLimit(1)
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("\(p.name), needs attention")
                        .accessibilityHint(summary(of: p))
                    }
                }

                // All projects, compact rows — a quick jump surface
                // when the sidebar is narrow or you want to scan
                // everything (not just attention).
                if !model.projects.isEmpty {
                    Divider()
                    Text("All projects").font(.headline)
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 200),
                                                 spacing: 10)],
                              spacing: 10) {
                        ForEach(model.projects) { p in
                            ProjectCard(project: p, onSelect: { onSelect(p.name) })
                        }
                    }
                }

                Divider()
                Text("Recent activity").font(.headline)
                if activity.isEmpty {
                    Text("No recent transitions.")
                        .foregroundStyle(.secondary).font(.callout)
                } else {
                    ForEach(activity.prefix(7)) { e in
                        let ok = e.detail?.ok
                        HStack(spacing: 8) {
                            Image(systemName: ok == false
                                  ? "xmark.octagon.fill" : "circle.fill")
                                .font(.caption2)
                                .foregroundStyle(ok == false ? Color.red
                                    : (ok == true ? .green : .secondary))
                                .accessibilityLabel(ok == false ? "Failed" : (ok == true ? "Passed" : "Event"))
                            Text(e.project).font(.callout)
                            Text(e.event.replacingOccurrences(of: "_", with: " "))
                                .font(.caption).foregroundStyle(.secondary)
                            Spacer()
                            Text(e.ts.prefix(16)).font(.caption2)
                                .foregroundStyle(.secondary)
                        }
                        .accessibilityElement(children: .combine)
                    }
                }

                if let u = usage {
                    Divider()
                    HStack {
                        Text("Usage").font(.headline)
                        Spacer()
                        Button("Details") { onUsage() }
                    }
                    Text("\(dialogsGrouped(u.sessions)) sessions · you \(dialogsGrouped(u.userMessages)) / agent \(dialogsGrouped(u.assistantMessages)) · \(dialogsGrouped(u.outputTokens)) output tokens")
                        .font(.callout).foregroundStyle(.secondary)

                    // REAL subscription usage (from `polaris statusline`), when
                    // available -- the same numbers Claude's own /usage shows.
                    if let r = usageReport?.real {
                        RealUsageBars(real: r)
                    }

                    if let w = usageReport?.window, let pct = w.pctUsed {
                        VStack(alignment: .leading, spacing: 4) {
                            HStack {
                                Text("Window: \(w.type.replacingOccurrences(of: "_", with: " "))")
                                    .font(.caption).foregroundStyle(.secondary)
                                Spacer()
                                let resetFmt: String = {
                                    guard let d = dialogsISOPlain.date(from: w.resetsAt) else {
                                        return w.resetsAt.prefix(16).description
                                    }
                                    return "resets \(dialogsShortTimeFmt.string(from: d))"
                                }()
                                Text(resetFmt)
                                    .font(.caption2).foregroundStyle(.secondary)
                            }
                            GeometryReader { geo in
                                ZStack(alignment: .leading) {
                                    RoundedRectangle(cornerRadius: 4)
                                        .fill(Color.secondary.opacity(0.15))
                                    RoundedRectangle(cornerRadius: 4)
                                        .fill(pct > 80 ? Color.orange : Color.blue)
                                        .frame(width: geo.size.width
                                               * CGFloat(min(pct, 100)) / 100)
                                }
                            }
                            .frame(height: 8)
                            .accessibilityLabel("Usage: approximately \(pct) percent of window used")
                            HStack {
                                Text("~\(pct)% of window used (polaris estimate)")
                                    .font(.caption2)
                                    .foregroundStyle(pct > 80 ? .orange : .secondary)
                                if w.overage {
                                    Text("(on overage)")
                                        .font(.caption2).foregroundStyle(.red)
                                }
                                Spacer()
                            }
                        }
                        .padding(10)
                        .background(Color.secondary.opacity(0.05),
                                    in: RoundedRectangle(cornerRadius: 8))
                    }
                }

                Divider()
                HStack(spacing: 10) {
                    Button { onAdd() } label: {
                        Label("Add Project", systemImage: "plus")
                    }
                    Button { onPalette() } label: {
                        Label("Command palette", systemImage: "command")
                    }
                    Button { onUsage() } label: {
                        Label("Usage", systemImage: "chart.bar")
                    }
                    Button { onHealth() } label: {
                        Label("Health", systemImage: "stethoscope")
                    }
                    Button { onMonitor() } label: {
                        Label("Monitor", systemImage: "antenna.radiowaves.left.and.right")
                    }
                    Spacer()
                }
            }
            .padding(20)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .task {
            activity = await PolarisHistory.recent(
                polarisPath: model.polarisPath, project: nil, limit: 40)
            usageReport = await PolarisUsage.fetch(
                polarisPath: model.polarisPath)
        }
    }

    @ViewBuilder
    private func stat(_ label: String, _ n: Int, _ color: Color,
                      _ tap: @escaping () -> Void) -> some View {
        Button(action: tap) {
            VStack(alignment: .leading, spacing: 4) {
                Text("\(n)").font(.system(size: 30, weight: .bold))
                    .foregroundStyle(color)
                Text(label).font(.caption).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(12)
            .background(Color.secondary.opacity(0.08),
                        in: RoundedRectangle(cornerRadius: 8))
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(label): \(n)")
        .accessibilityHint(n > 0 ? "Tap to view" : "")
    }
}

// Live chat card shown in the overview for a project with an active
// polaris chat session. Shows the last few lines of streaming output
// (or thinking, or the most recent assistant message) — a terminal-
// style preview so you can monitor agents without switching projects.
private struct LiveChatCard: View {
    let project: String
    @ObservedObject var chat: PolarisChat
    let onSelect: () -> Void

    private var previewText: String {
        if !chat.streaming.isEmpty { return chat.streaming }
        if !chat.thinking.isEmpty { return chat.thinking }
        if let last = chat.messages.last(where: { $0.role == "assistant" }) {
            return last.text
        }
        return chat.busy ? "Working…" : "Connected"
    }

    private var isThinking: Bool {
        chat.streaming.isEmpty && !chat.thinking.isEmpty
    }

    var body: some View {
        Button(action: onSelect) {
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 6) {
                    Circle()
                        .fill(chat.busy ? .green : .blue)
                        .frame(width: 7, height: 7)
                        .accessibilityLabel(chat.busy ? "Actively processing" : "Connected")
                    Text(project).font(.callout).bold()
                    if chat.busy {
                        ProgressView().controlSize(.small)
                            .accessibilityLabel("Processing")
                    }
                    Spacer()
                    if chat.costUSD > 0 {
                        Text(String(format: "$%.2f", chat.costUSD))
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                }
                Text(tailLines(previewText, count: 4))
                    .font(.system(.caption, design: .monospaced))
                    .foregroundStyle(isThinking ? .secondary : .primary)
                    .lineLimit(4)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(10)
            .background(Color.secondary.opacity(0.06),
                        in: RoundedRectangle(cornerRadius: 8))
            .overlay(
                RoundedRectangle(cornerRadius: 8)
                    .strokeBorder(chat.busy ? Color.green.opacity(0.3)
                                  : Color.secondary.opacity(0.15),
                                  lineWidth: 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func tailLines(_ text: String, count: Int) -> String {
        let lines = text.components(separatedBy: .newlines)
            .filter { !$0.isEmpty }
        let tail = lines.suffix(count)
        return tail.joined(separator: "\n")
    }
}

// Compact project card for the "All projects" grid in the overview.
// Shows name + one-line status + color dot matching the sidebar bucket.
private struct ProjectCard: View {
    let project: PolarisProject
    let onSelect: () -> Void

    private var dotColor: Color { projectDotColor(project) }

    private var statusLabel: String { projectStatusLabel(project) }

    var body: some View {
        Button(action: onSelect) {
            HStack(spacing: 8) {
                Circle().fill(dotColor).frame(width: 7, height: 7)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(project.name).font(.callout).lineLimit(1)
                    Text(summary(of: project))
                        .font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer()
            }
            .padding(8)
            .background(Color.secondary.opacity(0.05),
                        in: RoundedRectangle(cornerRadius: 6))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(project.name), \(statusLabel)")
    }
}

// ChatTabPicker isolates the chat observation from ProjectDetailView.
// The segmented picker needs a "Chat •" label when chat is active,
// but observing chat at the detail level meant every 120Hz flush
// re-evaluated the entire detail view (NavigationSplitView layout
// cascade). This tiny view contains the observation blast radius.
struct ChatTabPicker: View {
    @ObservedObject var chat: PolarisChat
    @Binding var tab: ProjectDetailView.Tab

    var body: some View {
        Picker("Project tab", selection: $tab) {
            ForEach(ProjectDetailView.Tab.allCases, id: \.self) { t in
                Text(label(t)).tag(t)
            }
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .background {
            ForEach(Array(ProjectDetailView.Tab.allCases.prefix(9)
                .enumerated()), id: \.offset) { i, t in
                Button("") { tab = t }
                    .keyboardShortcut(
                        KeyEquivalent(Character("\(i + 1)")),
                        modifiers: .command)
                    .hidden()
            }
        }
    }

    private func label(_ t: ProjectDetailView.Tab) -> String {
        if t == .chat,
           chat.busy || !chat.streaming.isEmpty || !chat.thinking.isEmpty {
            return t.rawValue + " •"
        }
        return t.rawValue
    }
}

// ContentUnavailableCompat backports a minimal ContentUnavailableView
// (macOS 14+) so the package keeps its macOS 13 deployment target.
struct ContentUnavailableCompat: View {
    let title: String
    let systemImage: String
    let description: String

    var body: some View {
        VStack(spacing: 10) {
            Image(systemName: systemImage)
                .font(.system(size: 36)).foregroundStyle(.secondary)
                .accessibilityHidden(true)
            Text(title).font(.title3)
            Text(description).font(.callout).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding()
        .accessibilityElement(children: .combine)
    }
}

// BriefEditorView edits the standing directives file that
// `polaris brief --apply` propagates into every project's CLAUDE.md.
struct BriefEditorView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss
    @State private var content = ""
    @State private var loaded = false
    @State private var saving = false
    @State private var dryRunOutput = ""
    @State private var lastError = ""

    private var directivesPath: String {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        return "\(home)/Library/Application Support/polaris/directives.md"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Standing Directives").font(.title2).bold()
                Spacer()
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

            Text("Edited here, propagated by `polaris brief --apply` into every project's CLAUDE.md.")
                .font(.caption).foregroundStyle(.secondary)
                .padding(.horizontal)

            Divider().padding(.top, 8)

            if !loaded {
                HStack { Spacer(); ProgressView().controlSize(.small); Spacer() }
                    .padding()
            } else {
                CodeEditor(text: $content)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }

            if !lastError.isEmpty {
                Text(lastError).font(.caption).foregroundStyle(.red)
                    .padding(.horizontal)
            }

            Divider()

            HStack(spacing: 12) {
                Button("Dry-run (polaris brief)") {
                    Task { await dryRun() }
                }
                .disabled(saving)
                Button("Save & Apply") {
                    Task { await saveAndApply() }
                }
                .disabled(saving)
                if saving {
                    ProgressView().controlSize(.small)
                }
                Spacer()
            }
            .padding()

            if !dryRunOutput.isEmpty {
                ScrollView {
                    Text(dryRunOutput)
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(8)
                }
                .frame(maxHeight: 200)
                .background(Color.secondary.opacity(0.08),
                            in: RoundedRectangle(cornerRadius: 6))
                .padding(.horizontal)
                .padding(.bottom)
            }
        }
        .frame(width: 700, height: 600)
        .task { loadDirectives() }
    }

    private func loadDirectives() {
        if let data = FileManager.default.contents(atPath: directivesPath),
           let str = String(data: data, encoding: .utf8) {
            content = str
        } else {
            content = "# Standing directives\n\n(Write your directives here. They will be propagated to every project's CLAUDE.md by `polaris brief --apply`.)\n"
        }
        loaded = true
    }

    private func dryRun() async {
        saving = true
        lastError = ""
        do {
            try content.write(toFile: directivesPath, atomically: true,
                              encoding: .utf8)
        } catch {
            lastError = "write failed: \(error.localizedDescription)"
            saving = false
            return
        }
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, ["brief"])
        dryRunOutput = r.output
        if !r.ok { lastError = "brief exited \(r.exitCode)" }
        saving = false
    }

    private func saveAndApply() async {
        saving = true
        lastError = ""
        do {
            try content.write(toFile: directivesPath, atomically: true,
                              encoding: .utf8)
        } catch {
            lastError = "write failed: \(error.localizedDescription)"
            saving = false
            return
        }
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, ["brief", "--apply"])
        dryRunOutput = r.output
        if r.ok {
            model.flash("Directives applied to all projects")
        } else {
            lastError = "brief --apply exited \(r.exitCode)"
        }
        saving = false
    }
}

// RunnerPanelView is the runner daemon control surface.
// Start/stop the runner, view its status, configure options.
struct RunnerPanelView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss
    @State private var status = ""
    @State private var loading = false
    @State private var autoExecute = false
    @State private var budgetRuns = "10"
    @State private var maxBudget = ""
    @State private var lastOutput = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Runner Control").font(.title2).bold()
                Spacer()
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

            Text("The runner drains the agent queue unattended. PLAN-ONLY by default; --auto-execute is opt-in.")
                .font(.caption).foregroundStyle(.secondary)
                .padding(.horizontal)

            Divider().padding(.top, 8)

            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Group {
                        Text("Status").font(.headline)
                        if loading {
                            ProgressView().controlSize(.small)
                        } else if status.isEmpty {
                            Text("No status loaded yet.")
                                .font(.callout).foregroundStyle(.secondary)
                        } else {
                            Text(status)
                                .font(.system(.callout, design: .monospaced))
                                .textSelection(.enabled)
                        }
                    }

                    Divider()

                    Group {
                        Text("Configuration").font(.headline)
                        Toggle("Auto-execute (write permission)", isOn: $autoExecute)
                            .toggleStyle(.checkbox)
                        HStack {
                            Text("Budget runs:")
                            TextField("runs", text: $budgetRuns)
                                .textFieldStyle(.roundedBorder)
                                .frame(width: 80)
                            Text("Max budget USD:")
                            TextField("e.g. 5.00", text: $maxBudget)
                                .textFieldStyle(.roundedBorder)
                                .frame(width: 80)
                        }
                    }

                    Divider()

                    Group {
                        Text("Actions").font(.headline)
                        HStack(spacing: 12) {
                            Button("Start Runner") {
                                Task { await startRunner() }
                            }
                            Button("Kill All") {
                                Task { await kill() }
                            }
                            Button("Approve All") {
                                Task { await approveAll() }
                            }
                            Button("Install launchd") {
                                Task { await install() }
                            }
                        }
                    }

                    if !lastOutput.isEmpty {
                        Divider()
                        Text("Output").font(.headline)
                        Text(lastOutput)
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(8)
                            .background(Color.secondary.opacity(0.08),
                                        in: RoundedRectangle(cornerRadius: 6))
                    }
                }
                .padding()
            }
        }
        .frame(width: 680, height: 520)
        .task { await loadStatus() }
    }

    private func loadStatus() async {
        loading = true
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, ["queue", "--json"])
        status = r.output
        loading = false
    }

    private func startRunner() async {
        loading = true
        var args = ["runner"]
        if autoExecute { args.append("--auto-execute") }
        if let n = Int(budgetRuns), n > 0 { args += ["--budget-runs", "\(n)"] }
        if !maxBudget.isEmpty { args += ["--max-budget-usd", maxBudget] }
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, args)
        lastOutput = r.output
        if r.ok { model.flash("Runner started") }
        loading = false
    }

    private func kill() async {
        loading = true
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, ["kill", "--all"])
        lastOutput = r.output
        if r.ok { model.flash("Kill signal sent") }
        loading = false
        await loadStatus()
    }

    private func approveAll() async {
        loading = true
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, ["approve", "--all"])
        lastOutput = r.output
        if r.ok { model.flash("All plans approved") }
        loading = false
        await loadStatus()
    }

    private func install() async {
        loading = true
        var args = ["runner", "--install"]
        if autoExecute { args.append("--auto-execute") }
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, args)
        lastOutput = r.output
        if r.ok { model.flash("Runner launchd agent installed") }
        loading = false
    }
}

// HealthView shows `polaris health --json` -- the cross-project
// engineering hygiene audit. Reached from the toolbar stethoscope
// icon; surfaces pre-commit hooks, test files, linter config,
// trunk-based dev, git cleanliness, CLAUDE.md brief, and gitignore
// coverage per project.
struct HealthView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss

    @State private var report: PolarisHealth.Report?
    @State private var loading = true
    @State private var lastError: String?
    @State private var expanded: Set<String> = []
    @State private var lastUpdated: Date?

    private var totalChecks: Int {
        (report?.projects ?? []).reduce(0) { $0 + $1.total }
    }
    private var totalPassed: Int {
        (report?.projects ?? []).reduce(0) { $0 + $1.passed }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Image(systemName: "stethoscope").font(.title2)
                Text("Health").font(.title2).bold()
                Spacer()
                if loading {
                    ProgressView().controlSize(.small)
                }
                if let d = lastUpdated {
                    Text("Updated \(formatTime(d))")
                        .font(.caption2).foregroundStyle(.secondary)
                }
                Button {
                    Task { await refresh() }
                } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Refresh health audit")
                .accessibilityLabel("Refresh health audit")
                .keyboardShortcut("r", modifiers: .command)
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

            if let r = report, !r.projects.isEmpty {
                HStack(spacing: 14) {
                    Text("\(r.projects.count) project(s)")
                    Text("\(totalChecks) checks")
                    Text("\(totalPassed) passed")
                        .foregroundStyle(totalPassed == totalChecks ? .green : .orange)
                }
                .font(.caption)
                .padding(.horizontal)
                .padding(.bottom, 8)
            }

            Divider()

            if let err = lastError {
                VStack(spacing: 8) {
                    Text(err).font(.caption).foregroundStyle(.red)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Button("Retry") { Task { await refresh() } }
                }
                .padding()
                Spacer()
            } else if loading && report == nil {
                ProgressView().controlSize(.small)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let r = report {
                if r.projects.isEmpty {
                    ContentUnavailableCompat(
                        title: "No projects",
                        systemImage: "stethoscope",
                        description: "No registered projects to audit.")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 0) {
                            ForEach(r.projects) { p in
                                projectSection(p)
                            }
                        }
                    }
                }
            } else {
                ContentUnavailableCompat(
                    title: "No health data",
                    systemImage: "stethoscope",
                    description: "Could not load health audit.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .frame(width: 720, height: 540)
        .task { await refresh() }
    }

    @ViewBuilder
    private func projectSection(_ p: PolarisHealth.ProjectHealth) -> some View {
        let isExpanded = expanded.contains(p.name)
        VStack(alignment: .leading, spacing: 0) {
            Button {
                withAnimation(.easeInOut(duration: 0.15)) {
                    if isExpanded { expanded.remove(p.name) }
                    else { expanded.insert(p.name) }
                }
            } label: {
                HStack(spacing: 8) {
                    Image(systemName: isExpanded
                          ? "chevron.down" : "chevron.right")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .frame(width: 10)
                        .accessibilityHidden(true)
                    Text(p.name).font(.callout).bold()
                    Spacer()
                    Text("\(p.passed)/\(p.total)")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(p.passed == p.total ? .green : .orange)
                }
                .contentShape(Rectangle())
                .padding(.horizontal, 14).padding(.vertical, 8)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("\(p.name): \(p.passed) of \(p.total) checks passed")

            if isExpanded {
                ForEach(p.checks) { c in
                    checkRow(c)
                }
            }

            Divider()
        }
    }

    @ViewBuilder
    private func checkRow(_ c: PolarisHealth.Check) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                Image(systemName: checkIcon(c.status))
                    .font(.caption)
                    .foregroundStyle(checkColor(c.status))
                    .accessibilityHidden(true)
                Text(checkLabel(c.name))
                    .font(.callout)
                Spacer()
                Text(c.message)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            if c.status == "fail", let hint = c.fixHint, !hint.isEmpty {
                Text(hint)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .padding(.leading, 22)
            }
        }
        .padding(.horizontal, 14).padding(.leading, 18).padding(.vertical, 4)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(checkLabel(c.name)): \(c.status), \(c.message)")
    }

    private func checkIcon(_ status: String) -> String {
        switch status {
        case "pass": return "checkmark.circle.fill"
        case "fail": return "xmark.circle.fill"
        case "skip": return "minus.circle"
        default:     return "questionmark.circle"
        }
    }

    private func checkColor(_ status: String) -> Color {
        switch status {
        case "pass": return .green
        case "fail": return .red
        case "skip": return .secondary
        default:     return .secondary
        }
    }

    private func checkLabel(_ name: String) -> String {
        let labels: [String: String] = [
            "pre_commit_hooks":  "Pre-commit hooks",
            "test_files":        "Test files",
            "linter_configured": "Linter configured",
            "trunk_based":       "Trunk-based",
            "git_clean":         "Git",
            "claudemd_brief":    "CLAUDE.md brief",
            "gitignore":         "Gitignore",
            "working_dir":       "Working directory",
        ]
        return labels[name] ?? name
    }

    private func formatTime(_ date: Date) -> String {
        dialogsShortTimeFmt.string(from: date)
    }

    private func refresh() async {
        loading = true
        lastError = nil
        let r = await PolarisHealth.fetch(polarisPath: model.polarisPath)
        if let r {
            report = r
            lastUpdated = Date()
            // Auto-expand projects with failures.
            for p in r.projects where p.passed < p.total {
                expanded.insert(p.name)
            }
        } else {
            lastError = "polaris health --json failed or returned no output."
        }
        loading = false
    }
}

// GlobalActivityView shows `polaris history --json --n 100` across all
// projects, grouped by day. Reached from the toolbar clock icon; the
// cross-project activity timeline that ActivityPaneView (per-project)
// doesn't cover.
struct GlobalActivityView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss

    @State private var entries: [PolarisHistory.Entry] = []
    @State private var loading = true

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Image(systemName: "clock.arrow.circlepath").font(.title2)
                Text("Activity timeline").font(.title2).bold()
                Spacer()
                if loading {
                    ProgressView().controlSize(.small)
                }
                Button {
                    Task { await load() }
                } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Refresh")
                .accessibilityLabel("Refresh activity")
                .keyboardShortcut("r", modifiers: .command)
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

            Divider()

            if !loading && entries.isEmpty {
                ContentUnavailableCompat(
                    title: "No activity",
                    systemImage: "clock.arrow.circlepath",
                    description: "No recorded state transitions across any project yet.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(groupedEntries, id: \.label) { group in
                            Text(group.label)
                                .font(.caption).bold()
                                .foregroundStyle(.secondary)
                                .padding(.horizontal, 12)
                                .padding(.top, 10).padding(.bottom, 4)
                            ForEach(group.entries) { e in
                                let (col, icon) = eventTone(e)
                                HStack(spacing: 10) {
                                    Image(systemName: icon)
                                        .foregroundStyle(col).font(.caption)
                                        .accessibilityHidden(true)
                                    VStack(alignment: .leading, spacing: 1) {
                                        HStack(spacing: 6) {
                                            Text(e.project).font(.callout).bold()
                                            Text(e.event.replacingOccurrences(
                                                of: "_", with: " "))
                                                .font(.callout)
                                        }
                                        Text(shortTime(e.ts)).font(.caption2)
                                            .foregroundStyle(.secondary)
                                    }
                                    Spacer()
                                }
                                .padding(.horizontal, 12).padding(.vertical, 6)
                                .accessibilityElement(children: .combine)
                                Divider()
                            }
                        }
                    }
                }
            }
        }
        .frame(width: 680, height: 520)
        .task { await load() }
    }

    private func eventTone(_ e: PolarisHistory.Entry) -> (Color, String) {
        activityEventTone(event: e.event, detailOK: e.detail?.ok)
    }

    private struct DayGroup {
        let label: String
        let entries: [PolarisHistory.Entry]
    }

    private var groupedEntries: [DayGroup] {
        let cal = Calendar.current
        var groups: [(String, [PolarisHistory.Entry])] = []
        var currentLabel = ""
        var currentBatch: [PolarisHistory.Entry] = []
        for e in entries {
            let date = dialogsParseISO(e.ts)
            let label: String
            if let d = date {
                if cal.isDateInToday(d) { label = "Today" }
                else if cal.isDateInYesterday(d) { label = "Yesterday" }
                else {
                    label = dialogsMediumDateFmt.string(from: d)
                }
            } else {
                label = String(e.ts.prefix(10))
            }
            if label != currentLabel {
                if !currentBatch.isEmpty {
                    groups.append((currentLabel, currentBatch))
                }
                currentLabel = label
                currentBatch = [e]
            } else {
                currentBatch.append(e)
            }
        }
        if !currentBatch.isEmpty {
            groups.append((currentLabel, currentBatch))
        }
        return groups.map { DayGroup(label: $0.0, entries: $0.1) }
    }

    private func shortTime(_ ts: String) -> String {
        guard let d = dialogsParseISO(ts) else {
            return String(ts.prefix(16))
        }
        return dialogsShortTimeFmt.string(from: d)
    }

    private func load() async {
        loading = true
        entries = await PolarisHistory.recent(
            polarisPath: model.polarisPath,
            project: nil,
            limit: 100)
        loading = false
    }
}

// MonitorView shows `polaris monitor --json` -- HTTP health check
// results for projects with a health_url configured. Reached from the
// toolbar antenna icon; surfaces up/down status, latency, and error
// details per endpoint.
struct MonitorView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss

    @State private var report: PolarisMonitor.Report?
    @State private var loading = true
    @State private var lastError: String?
    @State private var lastUpdated: Date?

    private var upCount: Int {
        (report?.results ?? []).filter { $0.status == "up" }.count
    }
    private var totalCount: Int {
        (report?.results ?? []).count
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Image(systemName: "antenna.radiowaves.left.and.right")
                    .font(.title2)
                Text("Monitor").font(.title2).bold()
                Spacer()
                if loading {
                    ProgressView().controlSize(.small)
                }
                if let d = lastUpdated {
                    Text("Checked \(formatMonitorTime(d))")
                        .font(.caption2).foregroundStyle(.secondary)
                }
                Button {
                    Task { await refresh() }
                } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Refresh health checks")
                .accessibilityLabel("Refresh health checks")
                .keyboardShortcut("r", modifiers: .command)
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

            if let r = report, !r.results.isEmpty {
                HStack(spacing: 14) {
                    Text("\(r.results.count) endpoint(s)")
                    Text("\(upCount)/\(totalCount) up")
                        .foregroundStyle(upCount == totalCount ? .green : .orange)
                }
                .font(.caption)
                .padding(.horizontal)
                .padding(.bottom, 8)
            }

            Divider()

            if let err = lastError {
                VStack(spacing: 8) {
                    Text(err).font(.caption).foregroundStyle(.red)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Button("Retry") { Task { await refresh() } }
                }
                .padding()
                Spacer()
            } else if loading && report == nil {
                ProgressView().controlSize(.small)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let r = report {
                if r.results.isEmpty {
                    ContentUnavailableCompat(
                        title: "No monitored endpoints",
                        systemImage: "antenna.radiowaves.left.and.right",
                        description: "Add health_url to a project's polaris.toml to monitor it here.")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 0) {
                            ForEach(r.results) { result in
                                monitorRow(result)
                                Divider()
                            }
                        }
                    }
                }
            } else {
                ContentUnavailableCompat(
                    title: "No monitor data",
                    systemImage: "antenna.radiowaves.left.and.right",
                    description: "Could not load health check results.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            linksSection
        }
        .frame(width: 720, height: 480)
        .task { await refresh() }
    }

    // Projects whose last link-check found broken links (cached from the
    // stream snapshot; not re-run here -- running the hooks is the job of
    // `polaris links` / its launchd schedule). Errored runs are excluded.
    private var brokenLinkProjects: [PolarisProject] {
        model.projects.filter { $0.links?.ok == false && $0.links?.errored != true }
    }

    @ViewBuilder
    private var linksSection: some View {
        let broken = brokenLinkProjects
        if !broken.isEmpty {
            Divider()
            HStack {
                Image(systemName: "link").foregroundStyle(.orange)
                Text("Broken links").font(.headline)
                Spacer()
                Text("\(broken.count) project(s)").font(.caption).foregroundStyle(.secondary)
            }
            .padding(.horizontal, 14).padding(.top, 10).padding(.bottom, 2)
            ForEach(broken) { p in
                HStack(spacing: 8) {
                    Circle().fill(Color.red).frame(width: 9, height: 9).accessibilityHidden(true)
                    Text(p.name).font(.callout).bold()
                    Spacer()
                    if let n = p.links?.brokenCount, n > 0 {
                        Text("\(n) broken").font(.caption.monospacedDigit()).foregroundStyle(.red)
                    }
                    Text("polaris links \(p.name)")
                        .font(.caption2.monospaced()).foregroundStyle(.tertiary)
                        .textSelection(.enabled)
                }
                .padding(.horizontal, 14).padding(.vertical, 6)
                .background(Color.red.opacity(0.06))
                .accessibilityElement(children: .combine)
                .accessibilityLabel("\(p.name): broken links")
            }
        }
    }

    @ViewBuilder
    private func monitorRow(_ r: PolarisMonitor.CheckResult) -> some View {
        let isDown = r.status == "down"
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                Circle()
                    .fill(monitorDotColor(r.status))
                    .frame(width: 9, height: 9)
                    .accessibilityHidden(true)
                Text(r.project).font(.callout).bold()
                Spacer()
                Text(r.status)
                    .font(.caption.monospaced())
                    .padding(.horizontal, 6).padding(.vertical, 1)
                    .background(monitorDotColor(r.status).opacity(0.18),
                                in: Capsule())
                    .foregroundStyle(monitorDotColor(r.status))
                if r.status == "up" {
                    Text("\(r.latencyMS)ms")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(.secondary)
                }
            }
            HStack(spacing: 6) {
                Text(r.url)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer()
                Text(monitorShortTime(r.checkedAt))
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
            }
            if isDown, let err = r.error, !err.isEmpty {
                Text(err)
                    .font(.caption)
                    .foregroundStyle(.red)
                    .lineLimit(2)
                    .truncationMode(.tail)
            }
            // Per-check breakdown for a multi-endpoint project (status /
            // body / SSL across each [[check]]), so it's clear which one
            // failed.
            if let checks = r.checks, checks.count > 1 {
                ForEach(checks) { sc in
                    HStack(spacing: 6) {
                        Circle()
                            .fill(monitorDotColor(sc.status))
                            .frame(width: 6, height: 6)
                            .accessibilityHidden(true)
                        Text(sc.name ?? sc.url)
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.middle)
                        Spacer()
                        if let e = sc.error, !e.isEmpty {
                            Text(e).font(.caption2).foregroundStyle(.red)
                                .lineLimit(1).truncationMode(.tail)
                        } else if let code = sc.statusCode {
                            Text("\(code)").font(.caption2.monospacedDigit())
                                .foregroundStyle(.tertiary)
                        }
                    }
                    .padding(.leading, 17)
                }
            }
        }
        .padding(.horizontal, 14).padding(.vertical, 8)
        .background(isDown ? Color.red.opacity(0.06) : Color.clear)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(r.project): \(r.status)")
    }

    private func monitorDotColor(_ status: String) -> Color {
        switch status {
        case "up":   return .green
        case "down": return .red
        default:     return .secondary
        }
    }

    private func formatMonitorTime(_ date: Date) -> String {
        dialogsShortTimeFmt.string(from: date)
    }

    private func refresh() async {
        loading = true
        lastError = nil
        let r = await PolarisMonitor.fetch(polarisPath: model.polarisPath)
        if let r {
            report = r
            lastUpdated = Date()
        } else {
            lastError = "polaris monitor --json failed or returned no output."
        }
        loading = false
    }
}

// MARK: - Extracted logic (testable without SwiftUI)

/// Palette AND-match: every whitespace-delimited token in `query`
/// (already lowercased) must appear somewhere in `title` (case-
/// insensitive). Returns true when `query` is empty.
func paletteMatch(title: String, query: String) -> Bool {
    guard !query.isEmpty else { return true }
    let toks = query.split(separator: " ").map(String.init)
    let t = title.lowercased()
    return toks.allSatisfy { t.contains($0) }
}

/// Map an agent-run phase string to its display color.
func agentPhaseColor(_ phase: String) -> Color {
    switch phase {
    case "queued": return .secondary
    case "planning", "executing", "running": return .blue
    case "awaiting-approval", "planned": return .orange
    case "done": return .green
    case "failed", "killed": return .red
    default: return .secondary
    }
}

/// Determine the status-dot color for a project card.
func projectDotColor(_ p: PolarisProject) -> Color {
    if p.checkOK == false || p.error != nil { return .orange }
    if p.runningPID != nil || p.vscodeOpen == true { return .blue }
    return .secondary
}

/// Human-readable status label derived from the dot color.
func projectStatusLabel(_ p: PolarisProject) -> String {
    let c = projectDotColor(p)
    if c == .orange { return "needs attention" }
    if c == .blue { return "active" }
    return "idle"
}

/// Event color-coding for the activity timeline: check_failed=red,
/// recovered/finished=green/orange, agent phases=blue, fallback=secondary.
func activityEventTone(event: String,
                       detailOK: Bool?) -> (Color, String) {
    if let ok = detailOK {
        return ok ? (.green, "checkmark.circle.fill")
                  : (.red, "xmark.octagon.fill")
    }
    let ev = event.lowercased()
    if ev.contains("check_failed") || ev.contains("fail") || ev.contains("error") {
        return (.red, "xmark.octagon.fill")
    }
    if ev.contains("recover") {
        return (.green, "checkmark.circle.fill")
    }
    if ev.contains("finish") || ev.contains("complete") {
        return (.orange, "flag.fill")
    }
    if ev.contains("planning") || ev.contains("executing")
        || ev.contains("agent") || ev.contains("enqueue") {
        return (.blue, "brain")
    }
    return (.secondary, "circle.fill")
}

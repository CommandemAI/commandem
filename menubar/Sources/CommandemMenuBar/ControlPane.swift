import SwiftUI
import AppKit

// The Control pane (raw tab value stays "Actions"; only the display name is
// "Control"). A short control panel, one line per fact: process, checks,
// deploy, the project's declared actions, "open in", and one collapsed
// disclosure that is the only home of the agent plan/approve and Gemini
// review flow. Owner trigger 2026-11-03: the old pane was "a pile of
// unrelated buttons".
//
// Doctrine (docs/render-performance.md render doctrine): every read runs off main through
// CommandemExec.capture, the last known state is shown first from a cache,
// and nothing in a body blocks (no stat, no subprocess). All data comes from
// existing verbs: `manifest --json`, `check --last --json`,
// `deploy --history --json`, `quick --json`. No business logic lives here;
// the pure helpers below only shape text and decide which sections show.

// MARK: - Pure model (unit-testable without a view or subprocess)

struct ControlManifest: Equatable {
    var runCommand = ""
    var deployCommand = ""
    var checkCommand = ""
}

struct ControlCheck: Equatable {
    var ok: Bool
    var failing: [String]
    var startedAt: Date?
    /// Number of checks that passed in the last run; nil when the source did not
    /// say (an older cached state). Additive: existing initializers still work.
    var passing: Int? = nil
    /// Which gate this came from ("check", "nightly", "pre-push", "slot-run"),
    /// from the additive `gates` key; nil from an older binary (the stored
    /// check report only).
    var source: String? = nil
    /// True when the newest gate is older than 7 days. A stale gate is never
    /// `ok`, and never lists failures: its age says nothing current.
    var stale: Bool = false

    /// Short name for tiles and the chat draft.
    static func sourceLabel(_ source: String) -> String {
        source == "slot-run" ? "test run" : source
    }
}

struct ControlDeploy: Equatable {
    var at: Date?
    var ok: Bool
    var version: String
}

/// One read result. `.absent` is an honest "nothing there" (never ran, no
/// receipts); `.failed` is "could not find out", which must never be shown as
/// absence and must never overwrite a good cached value.
enum ControlRead<T: Equatable>: Equatable {
    case value(T)
    case absent
    case failed
}

enum ControlField: String, Hashable {
    case manifest, check, deploy, scripts
}

struct ControlPaneState: Equatable {
    var hasManifest: Bool
    var manifest = ControlManifest()
    var check: ControlCheck?
    var deploy: ControlDeploy?
    /// Declared [[environment]] names (from `deploy --history --json`); empty on
    /// an older binary that does not report them.
    var environments: [String] = []
    /// Declared and plugin scripts only. The built-in check/run/deploy
    /// entries are covered by their own sections.
    var scripts: [QuickScriptItem] = []
    /// Rows whose last read failed. Their values above are the previous good
    /// ones (see `ControlLogic.merge`), not an empty default.
    var failed: Set<ControlField> = []
}

enum ControlScriptsRead: Equatable {
    case value([QuickScriptItem])
    /// Cached listing missing (cache "empty") or scripts unavailable: ask live.
    case miss
    case failed
}

enum ControlGateOutcome: Equatable {
    case ready
    case notReady([ControlGateItem])
    case couldntCheck
}

enum ControlDeployStep: Equatable {
    case confirm, confirmForce, retry
}

enum ControlSection: Equatable {
    case process, checks, deploy, deployNote, projectActions, openIn, agent
}

enum ControlProcessLine: Equatable {
    case running
    case stopped            // a run command exists, nothing is running
    case noRunCommand       // nothing to run; offer Set up
}

enum ControlSetupTarget: Equatable {
    case scaffoldManifest   // no manifest at all: `commandem init`
    case config             // manifest exists: edit it in the Config tab
}

enum ControlLogic {
    /// Which sections show, top to bottom, for a manifest shape.
    static func sections(_ s: ControlPaneState, customActionCount: Int) -> [ControlSection] {
        var out: [ControlSection] = [.process, .checks]
        // Deploy needs a top-level deploy_command. A project with only
        // [[environment]] blocks has none: `deploy` there demands --env, which
        // this pane does not offer, so the section stays hidden.
        if !s.manifest.deployCommand.trimmingCharacters(in: .whitespaces).isEmpty { out.append(.deploy) }
        else if !s.environments.isEmpty { out.append(.deployNote) }
        if !s.scripts.isEmpty || customActionCount > 0 || s.failed.contains(.scripts) { out.append(.projectActions) }
        out += [.openIn, .agent]
        return out
    }

    static func processLine(runCommand: String, runningPID: Int?) -> ControlProcessLine {
        if runningPID != nil { return .running }
        return runCommand.trimmingCharacters(in: .whitespaces).isEmpty ? .noRunCommand : .stopped
    }

    static func setupTarget(hasManifest: Bool) -> ControlSetupTarget {
        hasManifest ? .config : .scaffoldManifest
    }

    /// `commandem deploy` (readiness gate, receipt, post-deploy monitor).
    /// NOT `--json`: with --json and no --check the verb prints the gate and
    /// returns without deploying. NOT `quick --run deploy`: that runs the raw
    /// deploy_command, skipping the gate and receipt, under quick's 120s cap.
    static func deployArgv(project: String, force: Bool) -> [String] {
        ["deploy", project, "--yes"] + (force ? ["--force"] : [])
    }
    static let deployTimeout: TimeInterval = 1800

    // MARK: reads that can fail

    /// The exact Go text of `check --last` when nothing is stored, from
    /// cmd/commandem/verbs.go ("commandem: no stored check report for NAME ...").
    /// Brittle by nature: ControlPaneTests reads verbs.go and fails if it drifts.
    static let noStoredReportMarker = "no stored check report"

    static func parseEnvironments(_ output: String) -> [String] {
        struct Env: Decodable { var environments: [String]? }
        guard let data = output.data(using: .utf8), let e = try? JSONDecoder().decode(Env.self, from: data) else { return [] }
        return e.environments ?? []
    }

    static func envDeployNote(project: String, envs: [String]) -> String {
        "Deploys by environment (\(envs.joined(separator: ", "))). Use the CLI: commandem deploy \(project) --env <name>"
    }

    static func readCheck(ok: Bool, output: String) -> ControlRead<ControlCheck> {
        if !ok {
            // `check --last` exits 1 both for "never ran" and for real errors;
            // only its own message tells them apart.
            return output.contains(noStoredReportMarker) ? .absent : .failed
        }
        guard let data = output.data(using: .utf8) else { return .failed }
        // "report" is null when the check never ran but other gates did.
        struct Env: Decodable { var report: R?; var gates: [G]?; struct G: Decodable { var source: String }; struct R: Decodable { var results: [I]?; struct I: Decodable { var name: String; var ok: Bool } } }
        guard let e = try? JSONDecoder().decode(Env.self, from: data) else { return .failed }
        if (e.report?.results ?? []).isEmpty && (e.gates ?? []).isEmpty { return .absent }
        return parseCheck(data).map { .value($0) } ?? .failed
    }

    static func readDeploy(ok: Bool, output: String) -> ControlRead<ControlDeploy> {
        guard ok, let data = output.data(using: .utf8) else { return .failed }
        struct Env: Decodable { var deploys: [E]?; struct E: Decodable { var ts: String? } }
        guard let e = try? JSONDecoder().decode(Env.self, from: data) else { return .failed }
        if (e.deploys ?? []).isEmpty { return .absent }
        return parseDeploy(data).map { .value($0) } ?? .failed
    }

    static func readManifest(ok: Bool, output: String) -> ControlRead<ControlManifest> {
        guard ok, let data = output.data(using: .utf8), let m = parseManifest(data) else { return .failed }
        return .value(m)
    }

    static func quickArgv(project: String, cached: Bool) -> [String] {
        ["quick", project] + (cached ? ["--cached"] : []) + ["--json"]
    }

    /// Reads declared/plugin scripts from a `quick --json` payload. A cached
    /// miss answers cache:"empty" with scripts unavailable and zero items, which
    /// is NOT "this project has no scripts".
    static func readScripts(_ output: String) -> ControlScriptsRead {
        struct Env: Decodable {
            struct Q: Decodable {
                struct S: Decodable { var status: String?; var items: [QuickScriptItem]? }
                var cache: String?
                var scripts: S
            }
            var quick: Q
        }
        guard let data = output.data(using: .utf8), let e = try? JSONDecoder().decode(Env.self, from: data) else { return .failed }
        if e.quick.cache == "empty" || e.quick.scripts.status == "unavailable" { return .miss }
        return .value((e.quick.scripts.items ?? []).filter { $0.kind != "manifest" })
    }

    /// Keep the previous good value for every row whose read failed; flag it.
    static func merge(previous: ControlPaneState?, fresh: ControlPaneState) -> ControlPaneState {
        var out = fresh
        guard let previous else { return out }
        if fresh.failed.contains(.manifest) { out.manifest = previous.manifest }
        if fresh.failed.contains(.check) { out.check = previous.check }
        if fresh.failed.contains(.deploy) { out.deploy = previous.deploy; out.environments = previous.environments }
        if fresh.failed.contains(.scripts) { out.scripts = previous.scripts }
        return out
    }

    static func shouldCache(_ s: ControlPaneState) -> Bool { s.failed.isEmpty }

    static func failedLine(last: String?) -> String {
        guard let last, !last.isEmpty else { return "Couldn't load" }
        return "Couldn't load (last: \(last))"
    }

    // MARK: confirmations

    /// Every declared or plugin script runs arbitrary project code: confirm all.
    static func scriptNeedsConfirm(_ item: QuickScriptItem) -> Bool { true }

    static func scriptConfirmMessage(_ item: QuickScriptItem) -> String {
        if let c = item.command, !c.isEmpty { return "This runs: \(c)" }
        return "This runs the \(item.kind) script \"\(item.name)\"."
    }

    static let gatedVerbs: Set<String> = ["deploy", "release", "kill"]

    /// A saved custom command may name the very verbs this pane gates, or carry
    /// a flag that skips a prompt. Those need a confirm of their own.
    static func customNeedsConfirm(args: [String]) -> Bool {
        if let first = args.first, gatedVerbs.contains(first) { return true }
        return args.contains { $0 == "--force" || $0 == "--yes" || $0 == "-y" }
    }

    // MARK: deploy gate

    static func gateOutcome(output: String) -> ControlGateOutcome {
        guard let data = output.data(using: .utf8), let g = parseGate(data) else { return .couldntCheck }
        return g.ready ? .ready : .notReady(g.items)
    }

    static func deployStep(_ o: ControlGateOutcome) -> ControlDeployStep {
        switch o {
        case .ready: return .confirm
        case .notReady: return .confirmForce
        case .couldntCheck: return .retry
        }
    }

    static func gateText(_ o: ControlGateOutcome) -> String {
        switch o {
        case .ready: return gateLine(ready: true, items: [])
        case .notReady(let items): return gateLine(ready: false, items: items)
        case .couldntCheck: return "Couldn't check readiness"
        }
    }

    static func age(_ at: Date?, now: Date = Date()) -> String {
        guard let at else { return "" }
        let s = max(0, now.timeIntervalSince(at))
        if s < 60 { return "just now" }
        if s < 3600 { return "\(Int(s / 60))m ago" }
        if s < 86400 { return "\(Int(s / 3600))h ago" }
        return "\(Int(s / 86400))d ago"
    }

    static func checkLine(_ c: ControlCheck?, now: Date = Date()) -> String {
        guard let c else { return "No check run yet" }
        let when = age(c.startedAt, now: now)
        let suffix = when.isEmpty ? "" : " · \(when)"
        if c.stale { return "Stale\(suffix)" + (c.source.map { ", " + ControlCheck.sourceLabel($0) } ?? "") }
        if c.ok { return "Passing\(suffix)" + (c.source.map { ", " + ControlCheck.sourceLabel($0) } ?? "") }
        let names = c.failing.prefix(2).joined(separator: ", ")
        let more = c.failing.count > 2 ? " +\(c.failing.count - 2)" : ""
        return (names.isEmpty ? "Failing" : "Failing: \(names)\(more)") + suffix
    }

    static func deployLine(_ d: ControlDeploy?, now: Date = Date()) -> String {
        guard let d else { return "No deploys recorded" }
        let when = age(d.at, now: now)
        let v = d.version.isEmpty ? "Deploy" : d.version
        return "\(v) \(d.ok ? "shipped" : "failed")" + (when.isEmpty ? "" : " · \(when)")
    }

    static func gateLine(ready: Bool, items: [ControlGateItem]) -> String {
        if ready { return "Ready to deploy" }
        let blocker = items.first { $0.blocking && $0.status == "fail" }
        guard let b = blocker else { return "Not ready" }
        return b.detail.isEmpty ? "Not ready: \(b.name)" : "Not ready: \(b.name) (\(b.detail))"
    }

    // Decoders: tolerant, return nil on drift rather than blank the pane.
    static func parseManifest(_ data: Data) -> ControlManifest? {
        struct Env: Decodable {
            struct M: Decodable {
                var run_command: String?
                var deploy_command: String?
                var check_command: String?
            }
            var manifest: M
        }
        guard let e = try? JSONDecoder().decode(Env.self, from: data) else { return nil }
        return ControlManifest(runCommand: e.manifest.run_command ?? "",
                               deployCommand: e.manifest.deploy_command ?? "",
                               checkCommand: e.manifest.check_command ?? "")
    }

    static func parseCheck(_ data: Data) -> ControlCheck? {
        struct Env: Decodable {
            struct R: Decodable {
                struct Item: Decodable { var name: String; var ok: Bool }
                var results: [Item]?
                var started_at: String?
            }
            struct G: Decodable {
                var source: String
                var state: String
                var started_at: String?
                var passed: Int?
                var failed: Int?
            }
            var report: R?
            var gates: [G]?
        }
        guard let e = try? JSONDecoder().decode(Env.self, from: data) else { return nil }
        let items = e.report?.results ?? []
        guard !items.isEmpty || !(e.gates ?? []).isEmpty else { return nil }
        // The newest real gate across sources, when the binary reports gates.
        let dated = (e.gates ?? []).compactMap { g in
            g.started_at.flatMap(HomeWidgetTimestamp.date).map { (g, $0) }
        }
        if let (g, at) = dated.max(by: { $0.1 < $1.1 }) {
            let isCheck = g.source == "check"
            let ok = g.state == "passing"
            let stale = g.state == "stale"
            var failing: [String] = []
            if !ok && !stale {
                failing = isCheck ? items.filter { !$0.ok }.map(\.name) : [ControlCheck.sourceLabel(g.source)]
            }
            return ControlCheck(ok: ok, failing: failing, startedAt: at,
                                passing: g.passed ?? (isCheck ? items.filter(\.ok).count : nil),
                                source: g.source, stale: stale)
        }
        guard !items.isEmpty else { return nil }
        return ControlCheck(ok: items.allSatisfy(\.ok),
                            failing: items.filter { !$0.ok }.map(\.name),
                            startedAt: e.report?.started_at.flatMap(HomeWidgetTimestamp.date),
                            passing: items.filter(\.ok).count)
    }

    static func parseDeploy(_ data: Data) -> ControlDeploy? {
        struct Env: Decodable {
            struct D: Decodable { var ts: String?; var ok: Bool?; var version: String? }
            var deploys: [D]?
        }
        guard let e = try? JSONDecoder().decode(Env.self, from: data) else { return nil }
        let rows = (e.deploys ?? []).map {
            ControlDeploy(at: $0.ts.flatMap(HomeWidgetTimestamp.date), ok: $0.ok ?? false, version: $0.version ?? "")
        }
        return rows.max { ($0.at ?? .distantPast) < ($1.at ?? .distantPast) }
    }

    static func parseGate(_ data: Data) -> (ready: Bool, items: [ControlGateItem])? {
        struct Env: Decodable { var ready: Bool; var gate: [ControlGateItem]? }
        guard let e = try? JSONDecoder().decode(Env.self, from: data) else { return nil }
        return (e.ready, e.gate ?? [])
    }

    static func parseScripts(_ data: Data) -> [QuickScriptItem] {
        struct Env: Decodable { var quick: QuickActionsPayload }
        guard let e = try? JSONDecoder().decode(Env.self, from: data) else { return [] }
        return e.quick.scripts.items.filter { $0.kind != "manifest" }
    }
}

struct ControlGateItem: Decodable, Equatable {
    var name: String
    var status: String
    var detail: String
    var blocking: Bool
}

/// Last known state per project, so a revisit paints instantly while the
/// refresh runs. Main-actor only; values are small.
@MainActor
final class ControlPaneCache {
    static let shared = ControlPaneCache()
    private var items: [String: ControlPaneState] = [:]
    func get(_ project: String) -> ControlPaneState? { items[project] }
    func put(_ project: String, _ state: ControlPaneState) { items[project] = state }
}

// MARK: - View

struct ActionsPaneView: View {
    let project: String
    let workingDir: String
    let agent: AgentStatus?
    let model: CommandemModel
    /// From the stream snapshot; drives the Running/Stopped line.
    var runningPID: Int? = nil
    /// Jump to the Config tab (manifest editing lives there).
    var onOpenConfig: () -> Void = {}
    /// Snapshot/test fixture: skips every subprocess read.
    var preview: ControlPaneState? = nil
    var previewAgentOpen: Bool? = nil
    var previewGate: ControlGateOutcome? = nil
    var previewPlan: String? = nil
    var previewPlanRevision: String? = nil

    @State private var state: ControlPaneState?
    @State private var busy: Set<String> = []
    @State private var gate: ControlGateOutcome?
    @State private var scriptResult: (name: String, output: String, ok: Bool)?
    @State private var confirmDeploy = false
    @State private var confirmForce = false
    @State private var confirmCustom: (name: String, args: [String])?
    @State private var custom: [(name: String, args: [String])] = []
    @State private var confirmScript: QuickScriptItem?
    @State private var agentOpen = false
    @State private var agentOpenSeeded = false
    // Agent plan and review (moved unchanged from the old pane).
    @State private var agentTask = ""
    @State private var agentMode = "plan"
    @State private var agentModel = "default"
    @State private var agentEffort = "default"
    @State private var agentBusy = false
    @State private var agentOutput = ""
    @State private var canApproveInline = false
    @State private var storedPlanReadable = false
    @State private var storedPlanRevision: String?
    @State private var storedPlanGeneration = 0
    @State private var geminiRunning = false
    @State private var geminiOutput = ""

    // The user's cmd-K custom commands (commandem.customCommands): name +
    // commandem argv. Shared with the palette + chat / menu.
    private func customCommandsList() -> [(name: String, args: [String])] {
        (UserDefaults.standard.stringArray(forKey: "commandem.customCommands") ?? []).compactMap { entry in
            let p = entry.components(separatedBy: "\u{1}")
            guard p.count == 2, !p[0].isEmpty, !p[1].isEmpty else { return nil }
            return (p[0], p[1].split(separator: " ").map(String.init))
        }
    }

    var body: some View {
        // While nothing has loaded, show only the always-safe rows. Defaulting
        // to an empty manifest flashed "No run command / Set up".
        let loaded = state != nil
        let s = state ?? ControlPaneState(hasManifest: true)
        let sections = loaded ? ControlLogic.sections(s, customActionCount: custom.count)
                              : [ControlSection.openIn, .agent]
        ScrollView {
            VStack(alignment: .leading, spacing: Space.md) {
                // TOP SLOT: the toolbar lane's shared navigation strip
                // (Control | Config | Stats | ...) mounts above this VStack,
                // outside the pane. Keep nothing pinned to the top edge here.
                // Tiles first (spec: Process, Last check, Last deploy); the rows below are unchanged.
                ProjectTileGrid(tiles: ControlTiles.control(state, runningPID: runningPID))
                if loaded && !s.hasManifest { noManifestRow }
                if !loaded {
                    HStack(spacing: Space.sm) {
                        ProgressView().controlSize(.small)
                        Text("Loading").font(.caption).foregroundStyle(.secondary)
                    }
                }
                ForEach(Array(sections.enumerated()), id: \.offset) { _, sec in
                    switch sec {
                    case .process: processRow(s)
                    case .checks: checksRow(s)
                    case .deploy: deployRows(s)
                    case .deployNote:
                        HStack(spacing: Space.sm) {
                            rowLabel("Deploy")
                            Text(ControlLogic.envDeployNote(project: project, envs: s.environments))
                                .font(.caption).foregroundStyle(.secondary)
                            Spacer(minLength: 0)
                        }
                    case .projectActions: projectActions(s, custom: custom)
                    case .openIn: openInRow
                    case .agent: agentDisclosure
                    }
                }
            }
            .padding()
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .task(id: project) {
            custom = customCommandsList()
            if let preview { state = preview; gate = previewGate; return }
            if let cached = ControlPaneCache.shared.get(project) { state = cached }
            await reload()
        }
        .onAppear {
            if !agentOpenSeeded {
                agentOpenSeeded = true
                // Collapsed by default; a plan waiting for approval opens it so
                // "Review in Control" lands on the thing to review.
                agentOpen = previewAgentOpen ?? AgentPhase.matches(agent?.phase, AgentPhase.needsApproval)
            }
        }
        .onChange(of: agent?.phase) { _, phase in
            // A plan arriving while the pane is open expands the disclosure.
            if AgentPhase.matches(phase, AgentPhase.needsApproval) { agentOpen = true }
        }
        .confirmationDialog("Deploy anyway?", isPresented: $confirmForce) {
            Button("Deploy anyway", role: .destructive) {
                Task { await runDeploy(force: true) }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(gate.map { ControlLogic.gateText($0) } ?? "The readiness gate failed.")
                + Text(". This ships despite the failing gate.")
        }
        .confirmationDialog("Run \"\(confirmCustom?.name ?? "")\"?",
                            isPresented: Binding(get: { confirmCustom != nil },
                                                 set: { if !$0 { confirmCustom = nil } })) {
            Button("Run", role: .destructive) {
                if let c = confirmCustom { Task { await runCustom(name: c.name, args: c.args) } }
                confirmCustom = nil
            }
            Button("Cancel", role: .cancel) { confirmCustom = nil }
        } message: {
            Text("This runs: commandem \((confirmCustom?.args ?? []).joined(separator: " "))")
        }
        .confirmationDialog("Deploy \(project)?", isPresented: $confirmDeploy) {
            Button("Deploy", role: .destructive) {
                Task { await runDeploy(force: false) }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("The readiness gate passed. This runs the deploy command for real.")
        }
        .confirmationDialog("Run \"\(confirmScript?.name ?? "")\"?",
                            isPresented: Binding(get: { confirmScript != nil },
                                                 set: { if !$0 { confirmScript = nil } })) {
            Button("Run") {
                if let it = confirmScript { Task { await runScript(id: it.id, name: it.name) } }
                confirmScript = nil
            }
            Button("Cancel", role: .cancel) { confirmScript = nil }
        } message: {
            Text(confirmScript.map { ControlLogic.scriptConfirmMessage($0) } ?? "")
        }
    }

    // MARK: Rows

    private func rowLabel(_ title: String) -> some View {
        Text(title).font(.callout).foregroundStyle(.secondary).frame(width: 74, alignment: .leading)
    }

    private var noManifestRow: some View {
        HStack(spacing: Space.sm) {
            Text("No manifest. Commandem can watch this project but not run checks or commands.")
                .font(.caption).foregroundStyle(.secondary)
            Button("Set up") { setUp(hasManifest: false) }.buttonStyle(.link)
        }
    }

    private func processRow(_ s: ControlPaneState) -> some View {
        let line = ControlLogic.processLine(runCommand: s.manifest.runCommand, runningPID: runningPID)
        return HStack(spacing: Space.sm) {
            rowLabel("Process")
            if s.failed.contains(.manifest) && runningPID == nil {
                Text(ControlLogic.failedLine(last: nil)).font(.callout).foregroundStyle(StatusPalette.warn)
            } else {
            switch line {
            case .running:
                Label("Running", systemImage: "circle.fill").foregroundStyle(StatusPalette.good)
                Button("Stop") { Task { await runProcess("stop", done: "Stopped \(project)", failed: "Stop failed") } }
                    .disabled(busy.contains("proc"))
            case .stopped:
                Label("Stopped", systemImage: "circle").foregroundStyle(.secondary)
                Button("Run") { Task { await runProcess("run", done: "Started \(project)", failed: "Run failed") } }
                    .disabled(busy.contains("proc"))
            case .noRunCommand:
                Text("No run command").font(.callout).foregroundStyle(.secondary)
                if s.hasManifest { Button("Set up") { setUp(hasManifest: true) }.buttonStyle(.link) }
            }
            }
            Spacer(minLength: 0)
        }
    }

    private func checksRow(_ s: ControlPaneState) -> some View {
        HStack(spacing: Space.sm) {
            rowLabel("Checks")
            if s.failed.contains(.check) {
                Text(ControlLogic.failedLine(last: s.check.map { ControlLogic.checkLine($0) }))
                    .font(.callout).foregroundStyle(StatusPalette.warn).lineLimit(1).truncationMode(.tail)
                Button("Run check") { Task { await runCheck() } }.disabled(busy.contains("check"))
            } else if s.manifest.checkCommand.trimmingCharacters(in: .whitespaces).isEmpty && s.check == nil {
                Text("No check command").font(.callout).foregroundStyle(.secondary)
                if s.hasManifest { Button("Set up") { setUp(hasManifest: true) }.buttonStyle(.link) }
            } else {
                Text(ControlLogic.checkLine(s.check)).font(.callout)
                    .foregroundStyle(s.check.map { $0.ok ? StatusPalette.good : StatusPalette.bad } ?? Color.secondary)
                    .lineLimit(1).truncationMode(.tail)
                Button("Run check") { Task { await runCheck() } }
                    .disabled(busy.contains("check"))
                if busy.contains("check") { ProgressView().controlSize(.small) }
            }
            Spacer(minLength: 0)
        }
    }

    @ViewBuilder private func deployRows(_ s: ControlPaneState) -> some View {
        HStack(spacing: Space.sm) {
            rowLabel("Deploy")
            Text(s.failed.contains(.deploy)
                 ? ControlLogic.failedLine(last: s.deploy.map { ControlLogic.deployLine($0) })
                 : ControlLogic.deployLine(s.deploy)).font(.callout)
                .foregroundStyle(s.failed.contains(.deploy) ? StatusPalette.warn
                                 : (s.deploy.map { $0.ok ? Color.primary : StatusPalette.bad } ?? Color.secondary))
                .lineLimit(1).truncationMode(.tail)
            Spacer(minLength: 0)
        }
        HStack(spacing: Space.sm) {
            rowLabel("")
            Button("Check readiness") { Task { await runGate() } }
                .disabled(busy.contains("gate"))
            Button("Deploy…") { Task { await deployTapped() } }
                .disabled(busy.contains("deploy") || busy.contains("gate"))
            if busy.contains("gate") || busy.contains("deploy") { ProgressView().controlSize(.small) }
            if let g = gate {
                Text(ControlLogic.gateText(g)).font(.caption)
                    .foregroundStyle(g == .ready ? StatusPalette.good : StatusPalette.bad)
                    .lineLimit(1).truncationMode(.tail)
                if g == .couldntCheck {
                    Button("Retry") { Task { await runGate() } }.buttonStyle(.link)
                }
            }
            Spacer(minLength: 0)
        }
    }

    @ViewBuilder private func projectActions(_ s: ControlPaneState,
                                             custom: [(name: String, args: [String])]) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
            rowLabel("Actions")
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 72), spacing: 6)], alignment: .leading, spacing: 6) {
                ForEach(Array(custom.enumerated()), id: \.offset) { _, act in
                    Button(act.name) {
                        let a = act.args.map { $0 == "{project}" ? project : $0 }
                        if ControlLogic.customNeedsConfirm(args: a) { confirmCustom = (act.name, a) }
                        else { Task { await runCustom(name: act.name, args: a) } }
                    }
                    .disabled(busy.contains("custom:\(act.name)"))
                }
                if s.failed.contains(.scripts) {
                    Text(ControlLogic.failedLine(last: nil)).font(.caption).foregroundStyle(StatusPalette.warn)
                }
                ForEach(s.scripts) { item in
                    Button(item.name) {
                        if ControlLogic.scriptNeedsConfirm(item) { confirmScript = item }
                        else { Task { await runScript(id: item.id, name: item.name) } }
                    }
                    .help(item.description ?? item.command ?? "")
                    .disabled(busy.contains("script:\(item.id)"))
                }
            }
        }
        if let r = scriptResult {
            VStack(alignment: .leading, spacing: 2) {
                Text("\(r.name): \(r.ok ? "ok" : "failed")").font(.caption)
                    .foregroundStyle(r.ok ? StatusPalette.good : StatusPalette.bad)
                if !r.output.isEmpty {
                    ScrollView {
                        Text(String(DisplaySlice.tail(r.output, cap: 16 * 1024).shown))
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(Space.sm)
                    }
                    .frame(maxHeight: 160)  // bounded-scroller: single Text, 16KB display slice
                    .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                                   in: RoundedRectangle(cornerRadius: Radius.sm))
                }
            }
        }
    }

    private var openInRow: some View {
        HStack(spacing: Space.sm) {
            rowLabel("Open in")
            Button("VS Code") {
                CommandemDispatch.openCode(commandemPath: model.commandemPath, project: project)
            }
            Button(FileReveal.folderDestinationName) {
                if !workingDir.isEmpty { FileReveal.openFolder(URL(fileURLWithPath: workingDir, isDirectory: true)) }
            }
            .disabled(workingDir.isEmpty)
            Button("Terminal app") {
                CommandemDispatch.openTerminal(commandemPath: model.commandemPath, project: project)
            }
            Spacer(minLength: 0)
        }
    }

    // MARK: Agent plan and review (moved unchanged; the only home of this flow)

    private var agentDisclosure: some View {
        DisclosureGroup("Agent plan and review", isExpanded: $agentOpen) {
            agentBody.padding(.top, Space.sm)
        }
    }

    @ViewBuilder private var agentBody: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Text("Agent").font(.headline)
            if let a = agent, let phase = a.phase {
                if AgentPhase.matches(phase, AgentPhase.needsApproval) {
                    if let t = a.task, !t.isEmpty {
                        let generation = storedPlanGeneration
                        let result = model.agentPlanApprovalResult(runID: a.runID, project: project, expectedPlanRevision: storedPlanRevision)
                        let approvalUI = PlanApprovalUI(
                            canApprove: storedPlanReadable,
                            busy: agentBusy || model.isApprovingAgentRun(runID: a.runID, project: project),
                            completed: result?.accepted == true,
                            refusal: result.flatMap { $0.accepted ? nil : CommandemModel.approveFailureReason($0.output) })
                        AgentPlanCard(runID: a.runID ?? "", task: t,
                                      commandemPath: model.commandemPath, initialPlan: previewPlan, initialRevision: previewPlanRevision,
                                      project: project, onReadable: { ready, revision in
                                          guard generation == storedPlanGeneration else { return }
                                          storedPlanReadable = ready; storedPlanRevision = revision
                                      },
                                      onDiscarded: { model.refreshProjectsFromStatus() },
                                      approval: approvalUI,
                                      onApprove: { Task { await runApprove(runID: a.runID) } },
                                      onEdit: { draft in
                                          // Same hand-off as "Review in chat": an editable
                                          // draft in the project's composer, never auto-sent.
                                          ChatRegistry.shared.chat(for: project).pendingDraft = draft
                                          ChatRegistry.shared.viewState(for: project).tab = .chat
                                      })
                            .equatable()
                            .id((a.runID ?? project) + ":" + t + ":" + String(storedPlanGeneration))
                    }
                    Button("Reload stored plan") {
                        storedPlanReadable = false; storedPlanRevision = nil; storedPlanGeneration += 1
                    }
                    Text(a.runID?.isEmpty == false
                         ? "A runner plan is waiting. Approve executes this plan on an isolated branch for you to review and merge."
                         : "A dry-run plan is waiting. Approve executes it on an isolated branch for you to review and merge.")
                        .font(.caption2).foregroundStyle(.secondary)
                } else if AgentPhase(rawValue: phase) == .queued {
                    Label("Queued for the runner…", systemImage: "tray.and.arrow.down")
                        .font(.callout).foregroundStyle(.secondary)
                } else if AgentPhase.matches(phase, [.running, .planning, .executing]) {
                    Label("Agent \(phase)…", systemImage: "hourglass")
                        .font(.callout).foregroundStyle(.secondary)
                } else if AgentPhase(rawValue: phase) == .killed {
                    Label("Agent run killed - review the partial diff",
                          systemImage: "exclamationmark.octagon")
                        .font(.callout).foregroundStyle(StatusPalette.warn)
                } else if let t = a.task, !t.isEmpty {
                    Label("Last: \(t) (\(phase))", systemImage: "clock.arrow.circlepath")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            if let runID = agent?.runID, !runID.isEmpty {
                Button("Open run record") {
                    Task {
                        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
                            ["queue", "--run", runID, "--json"])
                        agentOutput = result.combined
                    }
                }
            }
            Divider().padding(.vertical, Space.sm)
            Text("Ask the agent a new request").font(.callout.weight(.semibold))
            Text("These settings apply to the new request below.").font(.caption).foregroundStyle(.secondary)
            HStack {
                TextField("Ask the agent to…", text: $agentTask)
                    .textFieldStyle(.roundedBorder)
                ModeMenu(mode: $agentMode)
                    .fixedSize()
                Picker("", selection: $agentModel) {
                    ForEach(ChatProviderModels.models(for: "claude", selected: agentModel), id: \.self) {
                        Text(ChatProviderModels.label($0, agent: "claude")).tag($0)
                    }
                }
                .pickerStyle(.menu).fixedSize().labelsHidden().help("claude --model")
                Picker("", selection: $agentEffort) {
                    ForEach(ChatEffortPrefs.all, id: \.self) { Text($0).tag($0) }
                }
                .pickerStyle(.menu).fixedSize().labelsHidden().help("claude --effort")
            }
            HStack(spacing: Space.sm) {
                Button(agentMode == "plan" ? "Plan (dry-run)" : "Run agent (\(agentMode))") {
                    Task { await runAsk() }
                }
                .disabled(agentBusy ||
                          agentTask.trimmingCharacters(in: .whitespaces).isEmpty)
                if canApproveInline && !agentBusy {
                    Text("Plan saved. Review the stored plan above before approving.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                if agentBusy {
                    ProgressView().controlSize(.small)
                    // ask/approve still use the Claude backend, independent of chat selection.
                    Text("working… (consumes \(ChatAgentPrefs.label("claude")) quota)")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            if !agentOutput.isEmpty {
                ScrollView {
                    Text(String(DisplaySlice.tail(agentOutput, cap: 16 * 1024).shown))  // audit #10
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(Space.sm)
                }
                .frame(maxHeight: 220)  // bounded-scroller: single Text, 16KB display slice
                .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                               in: RoundedRectangle(cornerRadius: Radius.sm))
            }

            Text("Gemini AI").font(.headline)
            HStack {
                Button("Review diff") {
                    Task { await runGemini("review") }
                }
                .disabled(geminiRunning)
                Button("Evaluate codebase") {
                    Task { await runGemini("eval-codebase") }
                }
                .disabled(geminiRunning)
            }
            if geminiRunning {
                HStack(spacing: 6) {
                    ProgressView().controlSize(.small)
                    Text("querying Gemini…").font(.caption).foregroundStyle(.secondary)
                }
            }
            if !geminiOutput.isEmpty {
                ScrollView {
                    Text(String(DisplaySlice.tail(geminiOutput, cap: 16 * 1024).shown))  // audit #10
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(Space.sm)
                }
                .frame(maxHeight: 280)  // bounded-scroller: single Text, 16KB display slice
                .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                               in: RoundedRectangle(cornerRadius: Radius.sm))
            }
            Text("Sends uncommitted diff (review) or codebase summary (evaluate) to Gemini for an independent assessment. Requires gemini CLI or GOOGLE_AI_STUDIO_API_KEY.")
                .font(.caption2).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    // MARK: Actions and reads (all off main via CommandemExec.capture)

    private func setUp(hasManifest: Bool) {
        switch ControlLogic.setupTarget(hasManifest: hasManifest) {
        case .config:
            onOpenConfig()
        case .scaffoldManifest:
            let path = model.commandemPath, dir = workingDir
            Task {
                _ = await CommandemExec.capture(commandemPath: path, ["init", dir])
                await reload()
                onOpenConfig()
            }
        }
    }

    @MainActor private func reload() async {
        guard preview == nil else { return }
        let path = model.commandemPath
        let p = project
        let dir = workingDir
        // The manifest-existence stat runs off main with the rest of the reads.
        async let hasManifest = Task.detached(priority: .utility) { commandemManifestExists(inDir: dir) }.value
        async let man = CommandemExec.capture(commandemPath: path, ["manifest", p, "--json"])
        async let chk = CommandemExec.capture(commandemPath: path, ["check", p, "--last", "--json"])
        async let dep = CommandemExec.capture(commandemPath: path, ["deploy", p, "--history", "--json"])
        async let qk = CommandemExec.capture(commandemPath: path, ControlLogic.quickArgv(project: p, cached: true))
        let (hm, m, c, d, q) = await (hasManifest, man, chk, dep, qk)
        guard !Task.isCancelled else { return }
        var next = ControlPaneState(hasManifest: hm)
        switch ControlLogic.readManifest(ok: m.ok, output: m.output) {
        case .value(let v): next.manifest = v
        case .absent: break
        case .failed: next.failed.insert(.manifest)
        }
        switch ControlLogic.readCheck(ok: c.ok, output: c.combined) {
        case .value(let v): next.check = v
        case .absent: break
        case .failed: next.failed.insert(.check)
        }
        if d.ok { next.environments = ControlLogic.parseEnvironments(d.output) }
        switch ControlLogic.readDeploy(ok: d.ok, output: d.output) {
        case .value(let v): next.deploy = v
        case .absent: break
        case .failed: next.failed.insert(.deploy)
        }
        // Scripts: the cached listing is instant; a miss falls back to one live
        // read (the slow step), and a live "unavailable" is a failure, not "none".
        var scripts = q.ok ? ControlLogic.readScripts(q.output) : .failed
        if scripts == .miss || scripts == .failed {
            let live = await CommandemExec.capture(commandemPath: path, ControlLogic.quickArgv(project: p, cached: false))
            guard !Task.isCancelled else { return }
            scripts = live.ok ? ControlLogic.readScripts(live.output) : .failed
            if scripts == .miss { scripts = .failed }
        }
        switch scripts {
        case .value(let v): next.scripts = v
        case .miss, .failed: next.failed.insert(.scripts)
        }
        let merged = ControlLogic.merge(previous: state ?? ControlPaneCache.shared.get(project), fresh: next)
        if merged != state { state = merged }
        if ControlLogic.shouldCache(merged) { ControlPaneCache.shared.put(project, merged) }
    }

    @MainActor private func runCheck() async {
        busy.insert("check")
        _ = await CommandemExec.capture(commandemPath: model.commandemPath, ["check", project])
        busy.remove("check")
        await reload()
    }

    @MainActor private func runGate() async {
        busy.insert("gate")
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["deploy", project, "--check", "--json"])
        busy.remove("gate")
        // --check exits 1 when not ready but still prints the JSON. Anything
        // that is not that JSON means the gate never ran: no raw stderr here.
        gate = ControlLogic.gateOutcome(output: r.output)
    }

    /// Runs the gate first so the right confirmation is shown. A gate that could
    /// not run offers Retry only: there is no force path without a failing gate.
    @MainActor private func deployTapped() async {
        await runGate()
        guard let g = gate else { return }
        switch ControlLogic.deployStep(g) {
        case .confirm: confirmDeploy = true
        case .confirmForce: confirmForce = true
        case .retry: break
        }
    }

    @MainActor private func runDeploy(force: Bool) async {
        busy.insert("deploy")
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ControlLogic.deployArgv(project: project, force: force),
                                            timeout: ControlLogic.deployTimeout)
        busy.remove("deploy")
        scriptResult = ("deploy", r.combined, r.ok)
        model.flash(r.ok ? "Deployed \(project)" : "Deploy failed")
        gate = nil   // the old readiness answer is stale after a deploy
        await reload()
    }

    @MainActor private func runProcess(_ verb: String, done: String, failed: String) async {
        busy.insert("proc")
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, [verb, project])
        busy.remove("proc")
        model.flash(r.ok ? done : failed)
    }

    @MainActor private func runCustom(name: String, args: [String]) async {
        busy.insert("custom:\(name)")
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        busy.remove("custom:\(name)")
        scriptResult = (name, r.combined, r.ok)
        model.flash(r.ok ? "Ran \(name)" : "\(name) failed")
    }

    @MainActor private func runScript(id: String, name: String) async {
        busy.insert("script:\(id)")
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["quick", project, "--run", id, "--yes", "--json"], timeout: 130)
        busy.remove("script:\(id)")
        struct Run: Decodable {
            struct Inner: Decodable { var output: String; var exit_code: Int; var error: String? }
            var result: Inner
        }
        if r.ok, let data = r.output.data(using: .utf8), let run = try? JSONDecoder().decode(Run.self, from: data) {
            scriptResult = (name, run.result.output, run.result.error == nil && run.result.exit_code == 0)
        } else {
            scriptResult = (name, "Could not run this script.", false)
        }
    }

    @MainActor private func runAsk() async {
        agentBusy = true
        storedPlanReadable = false; storedPlanRevision = nil; storedPlanGeneration += 1
        agentOutput = ""
        canApproveInline = false
        model.clearAgentPlanApprovalResult(runID: nil, project: project)
        var args = ["ask", "--mode", agentMode]
        if agentModel != "" && agentModel != "default" {
            args += ["--model", agentModel]
        }
        if ["low", "medium", "high"].contains(agentEffort) {
            args += ["--effort", agentEffort]
        }
        args.append(project)  // flags before the positional (flag quirk)
        args.append(agentTask.trimmingCharacters(in: .whitespacesAndNewlines))
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        agentOutput = r.combined
        canApproveInline = r.ok && agentMode == "plan"
        if r.ok { storedPlanGeneration += 1; model.refreshProjectsFromStatus() }
        agentBusy = false
    }

    @MainActor private func runApprove(runID: String? = nil) async {
        agentBusy = true
        let result = await model.approveAgentRun(runID: runID, project: project, expectedPlanRevision: storedPlanRevision)
        agentOutput = result.output
        if result.accepted { canApproveInline = false }
        agentBusy = false
    }

    @MainActor private func runGemini(_ verb: String) async {
        geminiRunning = true
        geminiOutput = ""
        let args: [String]
        if verb == "review" {
            args = ["review", "--execute", "--model", "gemini", project]
        } else {
            args = ["eval-codebase", "--execute", "--model", "gemini", project]
        }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        geminiOutput = r.combined
        geminiRunning = false
        if r.ok {
            model.flash("Gemini \(verb) complete")
        }
    }
}

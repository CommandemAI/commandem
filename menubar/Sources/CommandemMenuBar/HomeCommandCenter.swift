import SwiftUI

// The command-center pieces that turn the Overview landing into a true home
// where work gets DONE and the live fleet is visible -- embedded by OverviewView.
//
// HomeCommandBar is the inlet (the one place to act from home); HomeFleetFeed is
// the real-time agent-run + approval stream. Both are pure transport: the Go
// core owns chat sessions, decomposition, fan-out, guardrails, and attention
// policy; these views shell `commandem chat/conduct/exec/queue/approvals/kill` and
// render the results. Rows reuse the Equatable Mission* structs so a 3s poll or
// a keystroke re-renders only what changed (the render-storm lesson).

// MARK: - Dispatch (the Command Center's one place to start work)

struct HomeCommandBar: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    var dispatchPrivacyMode: PrivacyMode = .standard
    let onSelect: (String) -> Void
    // Injected fixture for the snapshot harness: skips CommandCenterRoleCaption's
    // async reload (see its own doc comment). Nil preserves production behavior.
    var previewRolePayload: RolesSettingsPayload? = nil
    // Embedded in the Home "Start work" card: no header, tint or border of its
    // own (the card supplies the chrome, and blue stops being a container
    // colour).
    var embedded = false

    // MOAT-FIRST order (review C3): the fleet rungs lead -- broadcast a goal
    // (conduct, the tailored decompose), run a command, queue a plan-only
    // task -- and the chat proxy is last. The default is the broadcast, not
    // the proxy CLAUDE.md says never to lead with.
    enum Mode: String, CaseIterable, Identifiable {
        case goal = "Broadcast goal"
        case command = "Run command"
        case queue = "Queue task"
        case announce = "Announce to chats"
        case message = "Message a project"
        var id: String { rawValue }
        var displayName: String {
            self == .message ? ConversationLanguage.workInChat : rawValue
        }
        // Stable, not user-facing: rawValue/displayName can be localized or
        // renamed, but a scripted demo (demo-capstone/deliverables/demos/)
        // needs a target that never changes under it. Keyed on the Swift
        // case itself, not the display string. Commandem roadmap 695.
        var accessibilityID: String {
            switch self {
            case .goal: return "commandcenter.inlet.mode.goal"
            case .command: return "commandcenter.inlet.mode.command"
            case .queue: return "commandcenter.inlet.mode.queue"
            case .announce: return "commandcenter.inlet.mode.announce"
            case .message: return "commandcenter.inlet.mode.message"
            }
        }
    }
    // ONE scope vocabulary, one order, everywhere (review C3: All|Group vs
    // Group|All projects vs a Tag that existed in one surface only).
    enum Scope: String, CaseIterable, Identifiable {
        case all = "All", group = "Group", tag = "Tag", pinned = "Pinned"
        var id: String { rawValue }
    }

    // The sidebar's pinned set (a menubar pref the CLI can't see) -- passed to
    // the fan-out verbs via --projects for the "Pinned" broadcast scope.
    @AppStorage("commandem.pinnedProjects") private var pinnedRaw = ""
    private var pinnedProjects: [String] {
        pinnedRaw.split(whereSeparator: { $0 == "\n" || $0 == "," })
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }
    }

    // Control density (Settings > Appearance): read ONCE at the pane level and
    // routed into the inlet's spacing/padding via dim(). Observed here so a
    // density change re-renders the inlet; dim() composes the harness override.
    @AppStorage(ControlDensityPrefs.key) private var densityRaw = ControlDensityPrefs.defaultName
    private func dim(_ base: CGFloat) -> CGFloat {
        ControlDensityPrefs.scaled(base, for: ControlDensityPrefs.effective(densityRaw))
    }

    // The user-input fields are @SceneStorage, NOT @State: the home command
    // center is an overlay gated on `homeActive`, so switching to a project /
    // tab / window tears it down and a plain @State draft died with it ("my
    // edits are gone before I could submit"). @SceneStorage lives with the
    // window scene, so an in-progress broadcast survives the pane being
    // destroyed and restored. (Mode/Scope are String-backed, so they persist
    // directly.) The transient result state below stays @State.
    @SceneStorage("commandem.inlet.mode") private var mode: Mode = .goal
    @SceneStorage("commandem.inlet.target") private var target = ""     // message mode: the project
    @SceneStorage("commandem.inlet.scope") private var scope: Scope = .all // broadcast modes
    @SceneStorage("commandem.inlet.scopeGroup") private var scopeGroup = ""
    @SceneStorage("commandem.inlet.scopeTag") private var scopeTag = ""
    // Goal-mode fan-out: max concurrent per-project workers. The Go core clamps
    // it to the bounded-orchestration ceiling (maxFanoutCeiling / COMMANDEM_MAX_FANOUT).
    @SceneStorage("commandem.inlet.fanout") private var fanout = 3
    @SceneStorage("commandem.inlet.fanoutOverride") private var fanoutOverride = false
    @AppStorage(WorkModeStore.activeGlobalKey) private var activeGlobalLoadoutID = ""
    @State private var workerLoadouts = WorkModeStore.all()
    @SceneStorage("commandem.inlet.text") private var text = ""
    @State private var busy = false
    @State private var error = ""
    @State private var plan: [ConductPlanItem] = []
    @State private var confirmDispatch = false
    @State private var dispatching = false
    @State private var execResults: [ExecResult] = []
    @State private var execSummary = ""
    @FocusState private var inletFocused: Bool

    private var groups: [String] {
        Array(Set(model.projects.compactMap { model.effectiveGroup($0) })).sorted()
    }
    // enqueue has no --all rung (plan-only staging is per group/tag), so the
    // queue mode requires a named scope.
    private var scopeReady: Bool {
        switch scope {
        case .all: return mode != .queue
        case .group: return !scopeGroup.trimmingCharacters(in: .whitespaces).isEmpty
        case .tag: return !scopeTag.trimmingCharacters(in: .whitespaces).isEmpty
        case .pinned: return !pinnedProjects.isEmpty
        }
    }
    private var ready: Bool {
        let hasText = !text.trimmingCharacters(in: .whitespaces).isEmpty
        switch mode {
        case .message: return hasText && !target.isEmpty
        case .goal, .command, .queue, .announce: return hasText && scopeReady
        }
    }

    var body: some View {
        let _ = RenderWatch.tick("HomeCommandBar", context: renderContext)
        VStack(alignment: .leading, spacing: dim(Space.sm)) {
            if !embedded { HStack(spacing: 6) {
                Image(systemName: "wave.3.forward").foregroundStyle(StatusPalette.info)
                // "Dispatch" (design-531 product vocabulary: "Starting or
                // routing work"). Was "Command inlet", a name that describes
                // nothing a first-time reader could act on (coordinator
                // critique); matched to the Fleet header's own weight below
                // so the panel's two section titles read as one family
                // instead of two different sizes.
                Text("Dispatch").font(.subheadline.weight(.semibold))
                Spacer()
            } }
            HomeInletModePicker(selection: $mode)

            // ONE compact, labeled row for "who this runs on and how many
            // at once" -- was a bare segmented control plus an unlabeled
            // "Workers: 3" stepper with no visual relationship between them
            // (coordinator critique #3). "Projects:" names what the
            // All/Group/Tag/Pinned control picks; a divider + "Workers"
            // label give the stepper the same treatment.
            HomeInletResponsiveRow(spacing: Space.sm) {
                if mode != .message {
                    Text("Projects:").font(Typography.meta).foregroundStyle(.secondary)
                }
                scopeSelector
                if mode == .goal {
                    Divider().frame(height: 14)
                    HStack(spacing: 4) {
                        Text("Workers").font(Typography.meta).foregroundStyle(.secondary)
                        Stepper("\(requestedWorkers)", value: Binding(
                            get: { requestedWorkers },
                            set: { fanout = $0; fanoutOverride = true }), in: 1...16)
                            .fixedSize()
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityLabel("Workers: \(requestedWorkers)")
                    .help("Runs up to \(requestedWorkers) projects at once. Your plan and how much work is ready may lower this.")
                    if fanoutOverride {
                        Button("Use Loadout") { fanoutOverride = false }.controlSize(.small)
                    }
                }
            }

            HStack(spacing: Space.sm) {
                Image(systemName: modeIcon).foregroundStyle(.secondary)
                TextField(placeholder, text: $text, axis: .vertical)
                    .textFieldStyle(.roundedBorder)
                    .lineLimit(1...4)
                    .font(mode == .command ? .system(.body, design: .monospaced) : .body)
                    .focused($inletFocused)
                    .onSubmit(submit)
                // The ONE visually primary commit action on the inlet.
                Button(sendLabel, action: submit)
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
                    .disabled(busy || !ready)
                if busy { ProgressView().controlSize(.small) }
            }

            if mode == .goal || mode == .queue {
                CommandCenterRoleCaption(commandemPath: model.commandemPath,
                                         previewPayload: previewRolePayload)
            }
            Text(hint).font(Typography.meta).foregroundStyle(.secondary)
            if !error.isEmpty {
                Text(error).font(Typography.meta).foregroundStyle(StatusPalette.bad)
            }
            if mode == .goal, !plan.isEmpty { planSection }
            if mode == .command, !execResults.isEmpty { execSection }
        }
        // A Broadcast entry point anywhere (palette, toolbar, app menu)
        // focuses THIS inlet in the requested mode -- the review-C3
        // consolidation replacing the separate Broadcast dialog.
        .onAppear { consumePendingInletMode() }
        .onChange(of: model.pendingInletMode) { _ in consumePendingInletMode() }
        .onReceive(NotificationCenter.default.publisher(for: .commandemWorkModeChanged)) { _ in refreshWorkerLoadouts() }
        .onReceive(NotificationCenter.default.publisher(for: UserDefaults.didChangeNotification, object: UserDefaults.standard)) { _ in refreshWorkerLoadouts() }
        .onChange(of: mode) { _ in
            // Queue mode has no --all/--pinned rung; clamp scope into the set
            // that mode actually offers so the segmented picker never holds a
            // selection it doesn't show.
            if !availableScopes.contains(scope) { scope = availableScopes.first ?? .group }
        }
        .padding(embedded ? 0 : dim(Space.md))
        .background(StatusPalette.info.opacity(embedded ? 0 : 0.06),
                    in: RoundedRectangle(cornerRadius: Radius.md))
        // The 6% fill nearly vanishes in light mode, leaving the pickers weakly
        // defined against the window. A tinted edge stroke restores the inlet's
        // boundary and the controls' contrast in both appearances.
        .overlay(RoundedRectangle(cornerRadius: Radius.md)
            .strokeBorder(StatusPalette.info.opacity(embedded ? 0 : 0.28), lineWidth: embedded ? 0 : 1))
        .confirmationDialog("Launch a squadron of \(plan.count)?",
                            isPresented: $confirmDispatch, titleVisibility: .visible) {
            Button("Launch squadron (\(plan.count))", role: .destructive) {
                Task { await dispatchFleet() }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            // This fleet dispatch omits --agent, whose autopilot default is Claude.
            Text("Each card becomes one UNATTENDED autopilot worker in its own isolated git worktree (no re-decomposition). Tools auto-approve under the egress denylist and \(ChatAgentPrefs.label("claude")) quota is spent. Changes land on a branch per repo to review. Stop anytime with commandem kill.")
        }
    }

    @ViewBuilder private var scopeSelector: some View {
        switch mode {
        case .message:
            ProjectTypeaheadPicker(projects: model.projects.map(\.name),
                                   selection: $target)
                .frame(maxWidth: 220)
        case .goal, .command, .queue, .announce:
            Picker("", selection: $scope) {
                ForEach(availableScopes) { Text($0.rawValue).tag($0) }
            }
            // fixedSize, NOT a fixed width: a 4-segment control (All/Group/Tag/
            // Pinned) forced into 170pt renders at its natural width and
            // OVERFLOWS the frame -- (owner request) bled past the card's border (owner
            // 2026-08-28). Sizing to its labels keeps it compact AND inside the
            // border; the trailing Spacer still left-aligns it.
            .pickerStyle(.segmented).labelsHidden().fixedSize()
            if scope == .group {
                if groups.isEmpty {
                    TextField("group", text: $scopeGroup)
                        .textFieldStyle(.roundedBorder).frame(maxWidth: 150)
                } else {
                    Picker("", selection: $scopeGroup) {
                        Text("group…").tag("")
                        ForEach(groups, id: \.self) { Text($0).tag($0) }
                    }
                    .labelsHidden().frame(maxWidth: 150)
                }
            } else if scope == .tag {
                TextField("tag", text: $scopeTag)
                    .textFieldStyle(.roundedBorder).frame(maxWidth: 150)
            }
        }
    }

    // queue (enqueue) stages per group/tag only -- no --all rung.
    private var availableScopes: [Scope] {
        mode == .queue ? [.group, .tag] : Scope.allCases
    }

    private func consumePendingInletMode() {
        guard let m = model.pendingInletMode else { return }
        model.pendingInletMode = nil
        switch m {
        case "goal": mode = .goal
        case "command": mode = .command
        case "queue": mode = .queue
        case "announce": mode = .announce
        case "message": mode = .message
        default: break
        }
        if mode == .queue, scope == .all { scope = .group }
        inletFocused = true
    }

    private var modeIcon: String {
        switch mode {
        case .message: return ConversationLanguage.workInChatIcon
        case .goal: return "flag.checkered"
        case .command: return "terminal"
        case .queue: return "tray.and.arrow.down"
        case .announce: return "megaphone"
        }
    }
    // Sentence case, phrased as the question the operator is actually
    // answering (design-531 voice: "lead with the operator's question, not
    // a metaphor") -- was lowercase dev-note shorthand ("goal for the
    // fleet, e.g. ...", coordinator critique #4).
    private var placeholder: String {
        switch mode {
        case .message: return "What should this project's chat do?"
        case .goal: return "What should the fleet do? e.g. add a CI badge and fix lint"
        case .command: return "Shell command, e.g. git status -s"
        case .queue: return "What should be queued? e.g. bump deps and run tests"
        case .announce: return "Note for live chats, e.g. pausing pushes, hold"
        }
    }
    private var sendLabel: String {
        switch mode {
        case .message: return "Send to Chat"
        case .goal: return "Plan squadron"
        case .command: return "Run"
        case .queue: return "Queue"
        case .announce: return "Announce"
        }
    }
    // Plain language, one sentence, says what happens when the user clicks
    // the send button -- never the CLI verb that happens to implement it
    // (coordinator critique #1: "plan: claude/opus@medium" and friends read
    // as a developer leak). The full mechanics (isolation, review-before-
    // merge) are in the dispatch confirmation dialog, which is the moment
    // they actually matter.
    private var hint: String {
        switch mode {
        case .message: return "Delivers straight to that project's chat (starting a session if needed) and opens it."
        case .goal: return "Splits the goal into a task per project and previews the plan before any agent runs."
        case .command: return "Runs in each selected project at the same time; output is secret-redacted."
        case .queue: return "Stages the same task for every selected project. Nothing runs until you start the runner."
        case .announce: return "Delivers a note into each selected project's live chat as its next turn. Projects without a live chat are skipped."
        }
    }

    // Dispatch preview + aggregated command output (goal / command modes).
    @ViewBuilder private var planSection: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                Text("Plan: \(plan.count) worker(s)").font(.subheadline.weight(.semibold))
                Spacer()
                if dispatching {
                    ProgressView().controlSize(.small)
                    Text("squadron under way").font(Typography.meta).foregroundStyle(StatusPalette.info)
                } else {
                    Button("Launch squadron (\(plan.count))") { confirmDispatch = true }
                        .buttonStyle(.borderedProminent)
                }
            }
            ForEach(plan) { p in
                VStack(alignment: .leading, spacing: 2) {
                    Text(p.project).font(Typography.projectNameCompact)
                    Text(p.task).font(Typography.meta).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(Space.sm)
                .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                               in: RoundedRectangle(cornerRadius: Radius.sm))
            }
        }
    }

    @ViewBuilder private var execSection: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("Output · \(execSummary)").font(.subheadline.weight(.semibold))
            ForEach(execResults) { r in
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Circle().fill(r.ok ? StatusPalette.good : StatusPalette.bad)
                            .frame(width: 7, height: 7)
                        Text(r.project).font(Typography.projectNameCompact)
                        Text(r.statusLabel).font(Typography.meta).foregroundStyle(.secondary)
                    }
                    let out = r.displayText
                    if !out.isEmpty {
                        Text(out).font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(6)
                            .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                                           in: RoundedRectangle(cornerRadius: Radius.sm))
                    }
                }
            }
        }
    }

    // MARK: actions

    private func submit() {
        guard ready, !busy else { return }
        switch mode {
        case .message: sendToProject()
        case .goal: Task { await planFleet() }
        case .command: Task { await runCommand() }
        case .queue: Task { await queueTask() }
        case .announce: Task { await announceToChats() }
        }
    }

    // announceToChats STAGES an operator note across the selected projects via
    // `commandem announce` (shell-the-CLI, no business logic here). The app's
    // AnnounceWatch then delivers it into each LIVE chat as the next turn and
    // tees non-live projects into a draft; the per-live-session turn cost is
    // disclosed in the inlet hint (the CLI's own confirm-once is the gate for
    // terminal use). --draft so a targeted-but-idle project isn't silently
    // dropped from the home broadcast.
    private func announceToChats() async {
        busy = true; error = ""
        defer { busy = false }
        let msg = text.trimmingCharacters(in: .whitespaces)
        guard !msg.isEmpty else { return }
        var a = ["announce"]
        a += scopeArgs()
        a.append(msg)
        // The owner typed this in the app: state it explicitly (the app has no tty).
        a += ["--draft", "--yes", "--json", "--as-owner"]
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, a)
        if r.ok {
            text = ""
            model.flash("Operator note staged; delivering to live chats.")
        } else {
            error = r.output.isEmpty ? "announce failed" : r.output
        }
    }

    // sendToProject delivers the message straight to the project's chat: if a
    // session is live, send now; otherwise stage it as pendingResend so the chat
    // pane fires it the instant it starts on navigation. Either way we jump to
    // the project so the user sees the conversation. (pendingResend survives the
    // pane's start/stop -- the same mechanism the plan-approval flow uses.)
    private func sendToProject() {
        let proj = target
        let msg = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !proj.isEmpty, !msg.isEmpty else { return }
        let chat = ChatRegistry.shared.chat(for: proj)
        ChatRegistry.shared.viewState(for: proj).tab = .chat
        if chat.isRunning {
            // Typed by the owner here, but this field is restored from scene
            // storage and is not the chat composer: the weaker owner claim.
            chat.send(msg, authorship: .ownerRelayed)
        } else {
            chat.pendingResend = msg
            chat.pendingResendAuthorship = .ownerRelayed
        }
        text = ""
        onSelect(proj)
        model.flash("Sent to \(proj)")
    }

    private func scopeArgs() -> [String] {
        switch scope {
        case .all: return ["--all"]
        case .group: return ["--group", scopeGroup.trimmingCharacters(in: .whitespaces)]
        case .tag: return ["--tag", scopeTag.trimmingCharacters(in: .whitespaces)]
        case .pinned: return ["--projects", pinnedProjects.joined(separator: ",")]
        }
    }
    private func conductArgs(execute: Bool, assigns: [ConductPlanItem] = []) -> [String] {
        Self.conductArguments(goal: text, scopeArguments: scopeArgs(), workers: requestedWorkers,
                              autoContinueFlags: AutoContinuePrefs.conductFlags(),
                              execute: execute, assignments: assigns)
    }

    static func requestedWorkerCount(override: Int?, loadouts: [WorkMode], activeGlobalID: String?,
                                     remembered: Int = 3) -> Int {
        LoadoutWorkerPolicy.resolvedCount(override: override,
            globalCount: LoadoutWorkerPolicy.globalCount(loadouts: loadouts, activeGlobalID: activeGlobalID),
            fallback: remembered)
    }

    private var requestedWorkers: Int {
        Self.requestedWorkerCount(override: fanoutOverride ? fanout : nil,
            loadouts: workerLoadouts, activeGlobalID: activeGlobalLoadoutID, remembered: fanout)
    }

    private func refreshWorkerLoadouts() {
        let next = WorkModeStore.all()
        if next != workerLoadouts { workerLoadouts = next }
    }

    static func conductArguments(goal: String, scopeArguments: [String], workers: Int,
                                 autoContinueFlags: [String], execute: Bool,
                                 assignments: [ConductPlanItem] = []) -> [String] {
        var a = ["conduct", goal.trimmingCharacters(in: .whitespaces)]
        a += scopeArguments
        a += ["--fanout", "\(LoadoutWorkerPolicy.resolvedCount(override: workers, globalCount: nil))"]
        // Honor the Settings > Agents > Auto-continue defaults (max-turns,
        // max-budget, model, effort, verify-guard) for the fleet launch.
        a += autoContinueFlags
        // --detach backgrounds the fleet in its own session so it survives this
        // app quitting/relaunching; watched via the fleet feed + `commandem queue`.
        if execute { a += ["--execute", "--yes", "--detach"] }
        a.append("--json")
        for p in assignments { a += ["--assign", "\(p.project)=\(p.task)"] }
        return a
    }
    private func execArgs() -> [String] {
        var a = ["exec"]
        a += scopeArgs()
        a.append(text.trimmingCharacters(in: .whitespaces))
        a += ["--yes", "--json"]
        return a
    }

    // queueTask stages a plan-only task per group/tag project (`commandem
    // enqueue`; nothing runs until the runner starts) -- absorbed from the
    // retired Broadcast dialog so the inlet is the one broadcast surface.
    static func queueTask(commandemPath: String?, arguments: [String],
                          privacyMode: PrivacyMode) async -> CommandemExec.Result {
        await CommandemExec.capture(commandemPath: commandemPath, arguments,
            environment: CommandemDispatchPrivacy.environment(privacyMode: privacyMode))
    }

    private func queueTask() async {
        busy = true; error = ""
        defer { busy = false }
        var a = ["enqueue"]
        a += scopeArgs()
        a.append(text.trimmingCharacters(in: .whitespaces))
        let r = await Self.queueTask(commandemPath: model.commandemPath, arguments: a,
                                     privacyMode: dispatchPrivacyMode)
        if r.ok {
            let where_ = scope == .group ? "group \(scopeGroup)" : "tag \(scopeTag)"
            model.flash("Queued plan-only task for \(where_) (review with commandem queue)")
            text = ""
        } else {
            error = r.combined.isEmpty ? "enqueue exited \(r.exitCode)" : firstLine(r.combined)
        }
    }

    private func planFleet() async {
        busy = true; error = ""; plan = []
        defer { busy = false }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, conductArgs(execute: false))
        guard let d = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(ConductPlanEnvelope.self, from: d) else {
            error = r.combined.isEmpty ? "conduct exited \(r.exitCode)" : firstLine(r.combined)
            return
        }
        plan = env.plan
        if plan.isEmpty { error = "the conductor produced no per-project tasks" }
    }

    private func dispatchFleet() async {
        dispatching = true
        model.flash("Dispatching \(plan.count) worker(s) in the background...")
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                          conductArgs(execute: true, assigns: plan))
        dispatching = false
        let data = r.output.data(using: .utf8) ?? Data()
        // Detached: the fleet backgrounded itself and outlives this app. Watch
        // it in the fleet feed; it survives an app relaunch.
        if let det = try? JSONDecoder().decode(DetachedResponse.self, from: data), det.detached {
            model.flash("Squadron launched in the background (pid \(det.pid)). Survives an app relaunch. Watch the Bridge.")
            plan = []
        } else if r.ok {
            model.flash("Squadron launched. Watch the Bridge; stop with commandem kill.")
            plan = []
        } else {
            error = r.combined.isEmpty ? "conduct exited \(r.exitCode)" : firstLine(r.combined)
        }
    }

    private func runCommand() async {
        busy = true; error = ""; execResults = []; execSummary = ""
        defer { busy = false }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, execArgs())
        guard let d = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(ExecEnvelope.self, from: d) else {
            error = r.combined.isEmpty ? "exec exited \(r.exitCode)" : firstLine(r.combined)
            return
        }
        execResults = env.results
        execSummary = "\(env.count - env.failed)/\(env.count) ok"
    }

    private func firstLine(_ s: String) -> String {
        s.split(separator: "\n").first.map(String.init) ?? s
    }
}

// Width alternatives share only parent bindings: resizing does not replace the
// inlet's SceneStorage, draft, dispatch actions or fetch tasks. The previous
// five-segment inlet expanded the whole Overview beyond a narrow viewport.
struct HomeInletModePicker: View {
    @Binding var selection: HomeCommandBar.Mode

    private var picker: some View {
        Picker("Action", selection: $selection) {
            ForEach(HomeCommandBar.Mode.allCases) {
                Text($0.displayName).tag($0)
                    .accessibilityIdentifier($0.accessibilityID)
            }
        }
        .accessibilityIdentifier("commandcenter.inlet.mode")
    }

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HomeInletSegmentFitLayout {
                picker.pickerStyle(.segmented).labelsHidden()
            }
            HStack(spacing: Space.sm) {
                Text("Action").font(.caption).foregroundStyle(.secondary)
                DeferredMenu(title: selection.displayName, symbolName: "chevron.up.chevron.down",
                             accessibilityLabel: "Action: \(selection.displayName)") {
                    HomeCommandBar.Mode.allCases.map { choice in
                        DeferredMenu.Item(title: choice.displayName, checked: choice == selection,
                                          action: { selection = choice })
                    }
                }
                .accessibilityIdentifier("commandcenter.inlet.mode")
                .composerChip()
                Spacer(minLength: 0)
            }
        }
    }
}

// ViewThatFits consults an ideal width. The native segmented control can
// compress below that ideal, so offer its measured minimum for that query;
// actual placement still receives the real available width. No breakpoint is
// inferred from one font, locale, scale or screenshot.
private struct HomeInletSegmentFitLayout: Layout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let child = subviews.first else { return .zero }
        if proposal.width == nil {
            return child.sizeThatFits(ProposedViewSize(width: 0, height: proposal.height))
        }
        return child.sizeThatFits(proposal)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, anchor: .topLeading,
                              proposal: ProposedViewSize(width: bounds.width, height: bounds.height))
    }
}

struct HomeInletResponsiveRow<Content: View>: View {
    let spacing: CGFloat
    private let content: Content

    init(spacing: CGFloat, @ViewBuilder content: () -> Content) {
        self.spacing = spacing
        self.content = content()
    }

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: spacing) {
                content
                Spacer(minLength: 0)
            }
            VStack(alignment: .leading, spacing: spacing) {
                content
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

// MARK: - Live fleet feed (agent runs + approvals)

// HomeFleetFeed streams the cross-project agent runtime into the home: workers
// in flight (the conductor stage) and pending tool approvals, each actionable
// inline. Polls the cheap file-backed feeds every 3s, change-detected so an
// unchanged tick is a render no-op; the poll dies with the view (home closed).
// HomeFleetFixture pre-seeds the feed for the snapshot harness (no polling).
struct HomeFleetFixture {
    var repos = ReposWidgetEnvelope(repos: [
        ReposWidgetRow(project: "API Server", dirty: 3, ahead: 2, behind: 0),
        ReposWidgetRow(project: "Mobile App", dirty: 0, ahead: 0, behind: 1)
    ], summary: ReposWidgetSummary(total: 8, git: 8, dirty: 1, ahead: 1, behind: 1, extra_branches: 4))
    var reminders = [
        RemindersWidgetRow(id: "focus", label: "Focus session", project: "API Server", fires_at: "2026-09-18T22:00:00Z", remaining: "12m"),
        RemindersWidgetRow(id: "snooze:Mobile App", label: "Snoozed", project: "Mobile App", fires_at: "2026-09-18T23:00:00Z", remaining: "1h 12m")
    ]
    var machine = MachineWidgetData(pressure: MachineWidgetPressure(load_per_core: 0.72, mem_used_pct: 68, saturated: false, top: [
        MachineWidgetProcess(pid: 101, cpu_pct: 82, rss_mb: 512, command: "swift-frontend", ours: true),
        MachineWidgetProcess(pid: 102, cpu_pct: 45, rss_mb: 320, command: "codex", ours: true),
        MachineWidgetProcess(pid: 103, cpu_pct: 12, rss_mb: 128, command: "WindowServer", ours: false)
    ]), clis: [
        MachineWidgetRow(name: "codex", installed: "1.2", latest: "1.3", behind: true, status: "behind"),
        MachineWidgetRow(name: "claude", installed: "2.1", latest: "2.1", behind: false, status: "degraded", note: "authentication required")
    ])
    var monitors = MonitorsWidgetData(checks: [
        MonitorsWidgetRow(project: "API Server", url: "https://api.example.test/health", status: "up", latency_ms: 42)
    ], deploys: [MonitorsWidgetDeploy(ts: "2026-09-18T21:00:00Z", project: "API Server", version: "v1.4", ok: true, duration_s: 12.5)])
    var spend = SpendWidgetEnvelope(by_model: [SpendWidgetRow(model: "sonnet", turns: 24, est_cost_usd: 1.25)],
        providers: [SpendProviderRow(identity: .init(provider: "codex", profile: "work"), runs: 3,
                                     cost: .init(evidence: "reported", usd: 0.42,
                                                 reportedRuns: 2, unknownRuns: 1, partial: true))],
        by_role: [SpendWidgetRow(role: "worker", turns: 18, est_cost_usd: 0.85)])
    var inbox: [InboxWidgetRow] = [
        InboxWidgetRow(kind: "approval", urgency: 100, project: "API Server", title: "Run focused tests",
            detail: "Tool approval needed", ref: "approval-1", action: "approve-tool approval-1", url: nil, age: nil, node: nil),
        InboxWidgetRow(kind: "plan", urgency: 90, project: "Mobile App", title: "Review navigation plan",
            detail: "Ready for approval", ref: "run-1", action: "approve --run run-1", url: nil, age: nil, node: nil)
    ]
    var nextaction: [NextActionWidgetRow] = [
        NextActionWidgetRow(project: "API Server", now: "Add request tracing", missions_done: 4, missions_total: 7),
        NextActionWidgetRow(project: "Mobile App", now: "Polish navigation", missions_done: 2, missions_total: 5)
    ]
    var stalled: [StalledWidgetRow] = [
        StalledWidgetRow(project: "API Server", owned: true, idle: "12m", model: "claude", suggestion: "Waiting for a nudge",
                         source: "claude", account: "default", sessionID: "fixture-claude"),
        StalledWidgetRow(project: "Mobile App", owned: false, idle: "25m", model: "codex", suggestion: "Adopt this external session",
                         source: "codex", account: "work", sessionID: "fixture-codex")
    ]
    var usage: [FleetUsageRow] = [
        FleetUsageRow(provider: "claude", account: "default", kind: "subscription", window: "5h", evidence: "reported", used_pct: 37, freshness: 60, source: "Fixture: live per-turn capture"),
        FleetUsageRow(provider: "codex", account: "team", kind: "subscription", window: "5h", evidence: "reported", used_pct: 54, freshness: 8, source: "Fixture: read-only account quota RPC"),
        FleetUsageRow(provider: "local", account: "default", kind: "capacity", window: "self-hosted", evidence: "not_applicable", source: "Fixture: no subscription quota"),
        FleetUsageRow(provider: "antigravity", account: "default", kind: "subscription", window: "plan", evidence: "unreported", source: "Fixture: quota feed not exposed")
    ]
    var runs: [AgentRunJSON] = []
    var approvals: [ApprovalEntryJSON] = []
    var receipts: [AgentReceipt] = []
    var git: ReposSummary? = nil
    // Live-flow rows for the off-screen harness (the home review found the
    // flow section appeared in no snapshot because no fixture could seed it).
    var flow: [LiveChatFlow.FlowEntry] = []
    var posture: PostureInfo? = nil
    // Remote-node attention chips (S4) for the harness -- the section is
    // otherwise invisible off-screen (it needs a live fleet + stream).
    var fleetNodes: [FleetAttnItem] = []
    var messages: [CommandemBoard.Message] = [
        CommandemBoard.Message(
            id: "board-1", from: "API Server", to: "Mobile App", kind: "handoff",
            body: "The retry contract is ready for the client.",
            at: "2026-09-18T21:20:00Z", read: false),
        CommandemBoard.Message(
            id: "board-2", from: "Mobile App", to: "all", kind: "status",
            body: "Navigation verification passed on device.",
            at: "2026-09-18T21:10:00Z", read: true),
    ]
    // Recent cross-project lessons for the harness (the memory section is
    // otherwise invisible off-screen -- it needs a populated memory store).
    var lessons: [RecentLesson] = []
    // Redesign fixtures: a roadmap due summary, and the sources whose read
    // should render as FAILED (queue, usage, repos, machine, ...). Empty / nil
    // for every pre-existing caller.
    var due: HomeDueSummary? = nil
    var failedSources: Set<String> = []
}

// The standing guardrail posture shown in the Fleet header: active persona,
// floor mode, lift count. Red the moment anything is lifted -- a lift is
// legal (the editable-floor doctrine) but must never be invisible.
struct PostureInfo: Equatable {
    let persona: String
    let floorMode: String
    let lifts: Int
}

struct PostureChip: View {
    let posture: PostureInfo

    private var lifted: Bool { posture.lifts > 0 || posture.floorMode == "disclosed" }
    private var text: String {
        var parts: [String] = []
        parts.append("Guardrails: " + (posture.persona.isEmpty ? "custom" : posture.persona.prefix(1).uppercased() + posture.persona.dropFirst()))
        parts.append(posture.floorMode == "disclosed" ? "floor disclosed" : "floor intact")
        parts.append(posture.lifts == 0 ? "no lifts"
                     : "\(posture.lifts) lift\(posture.lifts == 1 ? "" : "s")")
        return parts.joined(separator: " · ")
    }

    var body: some View {
        Text(text)
            .font(.caption2)
            .foregroundStyle(lifted ? StatusPalette.bad : .secondary)
            .padding(.horizontal, 6).padding(.vertical, 2)
            .background((lifted ? StatusPalette.bad : Color.secondary).opacity(0.10),
                        in: Capsule())
            .help("The standing agent guardrails: the Guardrails level, hard-floor mode, and unsafe_allow lifts. Edit with commandem persona / commandem policy.")
    }
}

// Minimal decodes for the posture fetch (`policy --json` / `persona --json`).
struct PolicyEnvelopeJSON: Decodable {
    struct Effective: Decodable {
        struct Rule: Decodable { let entry: String }
        var lifts: [Rule]? = nil
        var floor_mode: String? = nil
    }
    let effective: Effective
}
struct PersonaEnvelopeJSON: Decodable {
    let active: String?
    var activeOrEmpty: String { active ?? "" }
}

/// A two-column masonry layout for Home's small, bounded section set.
///
/// SwiftUI's grid equalizes every row to its tallest cell. Home sections vary
/// from one line to ten cards, so one tall Fleet cell beside a short Approvals
/// cell leaves an empty rectangle before either column can continue. This
/// layout measures the seven section views at their actual column width and
/// places each next section in the shorter column. Source order remains the
/// placement order, preserving the user's customized section priority and the
/// accessibility traversal. Below two minimum-width columns it becomes one
/// ordinary vertical stack.
struct HomeWidgetWideKey: LayoutValueKey {
    static let defaultValue = false
}

struct BalancedHomeColumns: Layout {
    let minimumColumnWidth: CGFloat
    let maximumColumnWidth: CGFloat
    let spacing: CGFloat

    struct Cache {
        var width: CGFloat = -1
        var sizes: [CGSize] = []
        var placements: [(column: Int, y: CGFloat)] = []
        var columns = 1
        var columnWidth: CGFloat = 0
        var height: CGFloat = 0
    }

    func makeCache(subviews: Subviews) -> Cache { Cache() }

    func updateCache(_ cache: inout Cache, subviews: Subviews) {
        cache.width = -1
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews,
                      cache: inout Cache) -> CGSize {
        let available = max(0, proposal.width ?? minimumColumnWidth)
        // Always refresh sizes here: rows appear, disappear and expand while
        // Home is open even when the child count and available width stay the
        // same. A width-only cache key would strand later sections at their old
        // y positions after that state change.
        measure(available: available, subviews: subviews, cache: &cache, force: true)
        let usedWidth = cache.columnWidth * CGFloat(cache.columns)
            + spacing * CGFloat(max(0, cache.columns - 1))
        return CGSize(width: proposal.width ?? usedWidth, height: cache.height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize,
                       subviews: Subviews, cache: inout Cache) {
        measure(available: bounds.width, subviews: subviews, cache: &cache)
        for (index, subview) in subviews.enumerated() {
            let point = cache.placements[index]
            let x = bounds.minX + CGFloat(point.column) * (cache.columnWidth + spacing)
            subview.place(at: CGPoint(x: x, y: bounds.minY + point.y), anchor: .topLeading,
                          proposal: ProposedViewSize(width: subview[HomeWidgetWideKey.self] ?
                            cache.columnWidth * CGFloat(cache.columns) + spacing * CGFloat(cache.columns - 1) : cache.columnWidth, height: nil))
        }
    }

    private func measure(available: CGFloat, subviews: Subviews, cache: inout Cache,
                         force: Bool = false) {
        guard force || cache.width != available || cache.sizes.count != subviews.count else { return }
        cache.width = available
        cache.columns = available >= minimumColumnWidth * 2 + spacing ? 2 : 1
        cache.columnWidth = min(maximumColumnWidth,
                                max(0, (available - spacing * CGFloat(cache.columns - 1))
                                    / CGFloat(cache.columns)))
        let fullWidth = cache.columnWidth * CGFloat(cache.columns) + spacing * CGFloat(cache.columns - 1)
        cache.sizes = subviews.map {
            $0.sizeThatFits(ProposedViewSize(width: $0[HomeWidgetWideKey.self] ? fullWidth : cache.columnWidth, height: nil))
        }
        let plan = Self.assignment(heights: cache.sizes.map(\.height),
                                   columns: cache.columns, spacing: spacing,
                                   wide: subviews.map { $0[HomeWidgetWideKey.self] })
        cache.placements = plan.placements
        cache.height = plan.heights.max() ?? 0
    }

    static func assignment(heights: [CGFloat], columns: Int, spacing: CGFloat, wide: [Bool] = [])
        -> (placements: [(column: Int, y: CGFloat)], heights: [CGFloat]) {
        let count = max(1, columns)
        var totals = Array(repeating: CGFloat.zero, count: count)
        var placements: [(column: Int, y: CGFloat)] = []
        placements.reserveCapacity(heights.count)
        for (index, height) in heights.enumerated() {
            let spans = wide.indices.contains(index) && wide[index]
            let column = spans ? 0 : (totals.indices.min { totals[$0] < totals[$1] } ?? 0)
            let top = spans ? (totals.max() ?? 0) : totals[column]
            let gap = height > 0 && top > 0 ? spacing : 0
            let y = top + gap
            placements.append((column, y))
            if height > 0 {
                if spans { totals = Array(repeating: y + height, count: count) }
                else { totals[column] = y + height }
            }
        }
        return (placements, totals)
    }
}

struct HomeFleetFeed: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    // Navigate to a project (threaded from OverviewDialog). nil in the snapshot
    // fixtures + hides the run-row "Open in chat" context-menu item.
    var onSelect: ((String) -> Void)? = nil

    @State private var runs: [AgentRunJSON] = []
    @State private var receipts: [AgentReceipt] = []
    @State private var inboxRows: [InboxWidgetRow]? = nil
    @State private var nextActionRows: [NextActionWidgetRow]? = nil
    @State private var nextActionSourceErrors: [String: String] = [:]
    @State private var reposRows: ReposWidgetEnvelope? = nil
    @State private var remindersRows: [RemindersWidgetRow]? = nil
    @State private var machineRows: MachineWidgetData? = nil
    @State private var monitorsRows: MonitorsWidgetData? = nil
    @State private var spendRows: SpendWidgetEnvelope? = nil
    @State private var stalledRows: [StalledWidgetRow]? = nil
    @State private var usageRows: [FleetUsageRow]? = nil
    // Sources whose LAST read failed (queue, usage, repos, machine, monitors,
    // reminders, board, receipts, due). A failed read must look different from
    // "nothing": the vitals line and chips read this set, and the widgets
    // already render a nil read as "unavailable". Assigned only on change.
    @State private var failed: Set<String> = []
    // Real roadmap due dates, summarised (nil until the first read lands).
    @State private var due: HomeDueSummary? = nil
    // Fleet-wide message board (recent notes flowing between projects). Refreshed
    // on open + on the slow tick (board changes rarely -- no per-tick spawn).
    @State private var boardMessages: [CommandemBoard.Message] = []
    @State private var clearingBoardMessages = false
    // Recent cross-project lessons (the memory moat, visible at home; phase 184
    // S4). Read-only via `recall --recent --json`; refreshed on open + the slow
    // tick (memory changes rarely -- no per-tick spawn).
    @State private var lessons: [RecentLesson] = []
    // The standing guardrail posture (persona + floor + lifts), fetched once
    // on open. Review C1 (thesis #5): the home acts on guardrails, so it must
    // STATE the rules in force -- "under which rules" is a third of the
    // positioning sentence.
    @State private var posture: PostureInfo? = nil
    // The approval card keyboard shortcuts act on (review S3: a pending
    // approval blocks an agent's turn and tops rules.Urgency, yet its
    // dispatch path was grab-mouse-hunt-click). Cleared when its id leaves
    // the pending set.
    @State private var focusedApprovalID: String? = nil
    @State private var loaded = false
    // Optimistically hidden after the user answers, until the stream drops it.
    @State private var answeredApprovals: Set<String> = []
    // Snapshot-harness override only (nil in the real app).
    @State private var fixtureApprovals: [ApprovalEntryJSON]? = nil

    var fixture: HomeFleetFixture? = nil

    // The all-projects Home composes this feed with siblings it does not own.
    // `tally` is the Needs you count (so the Waiting vital is the same number
    // the list shows); `startWork` is the collapsed dispatch line, placed
    // under the vitals; `onSummary` reports running/quota/due upward so the
    // header and the empty state share one source. All default to nothing, so
    // every other call site (snapshots, the website fixture) is unchanged.
    var tally: NeedsYouTally? = nil
    var startWork: AnyView? = nil
    var onSummary: ((HomeFeedSummary) -> Void)? = nil
    var onReviewQueue: () -> Void = {}
    var onUsage: () -> Void = {}

    private var summary: HomeFeedSummary {
        HomeFeedSummary(running: running.count, queued: queued.count, runsLoaded: loaded,
                        runsStale: failed.contains("queue"),
                        quota: HomeQuotaState.from(rows: usageRows, loaded: failed.contains("usage")),
                        due: due)
    }

    private var running: [AgentRunJSON] { runs.filter { $0.isInFlight } }
    private var queued: [AgentRunJSON] { runs.filter { $0.isPending } }

    // Approvals ride the STREAM (model.pendingApprovals), NOT a subprocess poll.
    // The app already receives approvals as a stream event app-wide, so shelling
    // `commandem approvals --json` here every 5s was pure redundancy -- measured
    // at ~9,000 spawns, nearly half the home's total subprocess churn, for data
    // already in hand. ApprovalItem is a superset of ApprovalEntryJSON.
    private func moveHomeSection(_ id: String, by delta: Int) {
        updateLayout { $0.move(id, by: delta) }
    }

    private var approvals: [ApprovalEntryJSON] {
        if let fixtureApprovals { return fixtureApprovals }
        return model.pendingApprovals
            .filter { !answeredApprovals.contains($0.id) }
            .map { ApprovalEntryJSON(id: $0.id, project: $0.project,
                                     tool: $0.tool, preview: $0.preview,
                                     pattern: $0.pattern, kind: $0.kind) }
    }

    // Latest receipt per (project, branch) -- the branches an agent run left to
    // review (the same dedup the Review & Merge cockpit uses).
    private var reviewRows: [AgentReceipt] {
        var seen = Set<String>(); var out: [AgentReceipt] = []
        for r in receipts.reversed() {
            guard let b = r.branch, !b.isEmpty else { continue }
            let key = r.project + "\t" + b
            if seen.contains(key) { continue }
            seen.insert(key); out.append(r)
        }
        return out
    }

    // The widget REGISTRY (HomeWidget.swift) owns the ids; the layout pref
    // "commandem.homeWidgets" (mirrored by the home_widgets setting) owns
    // order/visibility/size, migrated once from the legacy homeOrder +
    // homeHidden prefs. The vitals line is deliberately NOT a widget: an empty
    // command center reads as broken.
    static let sectionIDs = HomeWidgetRegistry.all.map(\.id)
    @AppStorage("commandem.homeWidgets") private var homeWidgetsRaw = ""
    // Versioned default-visibility catch-up (HomeWidget.swift's
    // `migratingDefaultVisibility`): tracks which such migrations this
    // installation's saved layout has already had applied, so a later
    // default-visibility change can reach an EXISTING layout once, without
    // ever re-overriding a hide the user makes afterward.
    @AppStorage(HomeLayout.migrationVersionKey) private var homeWidgetsMigrationVersion = 0
    @State private var editingLayout = false
    var fixtureEditLayout = false

    private var storedLayout: HomeLayout {
        if homeWidgetsRaw.isEmpty {
            return HomeLayout.migrate(
                legacyOrder: UserDefaults.standard.string(forKey: "commandem.homeOrder") ?? "",
                legacyHidden: UserDefaults.standard.string(forKey: "commandem.homeHidden") ?? "")
        }
        return HomeLayout(encoded: homeWidgetsRaw).normalized()
    }

    // A pure read: applies any default-visibility migration newer than what
    // has been PERSISTED yet, so a widget whose default just changed renders
    // correctly from the very first frame after an upgrade -- without this
    // getter itself writing anything (that stays a load-time effect, see
    // `applyPendingHomeWidgetMigrations` below, not a per-render computed
    // property).
    private var layout: HomeLayout {
        // An unsaved layout is a fresh install: it takes the registry defaults
        // as they are (everything opt-in) and is stamped current when it is
        // first persisted, so no historical migration can switch a widget on.
        if homeWidgetsRaw.isEmpty { return storedLayout }
        return storedLayout.migratingDefaultVisibility(fromStoredVersion: homeWidgetsMigrationVersion).layout
    }

    /// A polled source is read when its widget is mounted OR a default Home
    /// element needs it (the chips, hygiene line, quota vital and Waiting
    /// vital read repos, reminders, machine, monitors, board and usage).
    static let alwaysPolled: Set<String> = ["repos", "reminders", "machine", "monitors", "messages", "usage"]
    private func wants(_ id: String) -> Bool {
        Self.alwaysPolled.contains(id) || layout.mounted().contains(where: { $0.id == id })
    }

    private func markFailed(_ key: String, _ isFailed: Bool) {
        // No resolved binary yet (app start, snapshot fixtures) is "not read",
        // not "failed".
        guard model.commandemPath != nil else { return }
        if isFailed { if !failed.contains(key) { failed.insert(key) } }
        else if failed.contains(key) { failed.remove(key) }
    }

    private func updateLayout(_ edit: (inout HomeLayout) -> Void) {
        var next = layout
        edit(&next)
        if homeWidgetsRaw != next.encoded { homeWidgetsRaw = next.encoded }
    }

    /// Persists any pending default-visibility migration exactly once (the
    /// version guard makes every call after the first a no-op write-free
    /// check). Called from the mount-time `.task` below -- a load boundary,
    /// never a hot per-render path -- so an explicit hide the user makes
    /// after this version has run is recorded in `homeWidgetsRaw` and is
    /// never reconsidered by a later launch.
    private func applyPendingHomeWidgetMigrations() {
        guard homeWidgetsMigrationVersion < HomeLayout.currentMigrationVersion else { return }
        guard !homeWidgetsRaw.isEmpty else { return }
        let (migrated, version) = storedLayout.migratingDefaultVisibility(fromStoredVersion: homeWidgetsMigrationVersion)
        homeWidgetsRaw = migrated.encoded
        homeWidgetsMigrationVersion = version
    }

    private var layoutEditor: some View {
        List {
            ForEach(layout.items) { item in
                if let widget = HomeWidgetRegistry.all.first(where: { $0.id == item.id }) {
                    HStack {
                        Image(systemName: "line.3.horizontal").foregroundStyle(.secondary)
                            .accessibilityLabel("Drag to reorder \(widget.title)")
                        Text(widget.title)
                        Spacer()
                        Toggle("Visible", isOn: Binding(get: { item.visible },
                            set: { _ in updateLayout { $0.toggle(item.id) } }))
                        Picker("Size", selection: Binding(get: { item.size },
                            set: { size in updateLayout { $0.resize(item.id, to: size) } })) {
                            ForEach(widget.sizes, id: \.self) { size in
                                Text(size.rawValue.capitalized).tag(size)
                            }
                        }.pickerStyle(.segmented).labelsHidden().frame(width: 230)
                    }
                }
            }.onMove { offsets, destination in
                updateLayout { $0.move(from: offsets, to: destination) }
            }
        }
        .frame(height: CGFloat(layout.items.count) * 48 + 20)
    }

    // Control density (Settings > Appearance): read ONCE at the pane level and
    // handed DOWN into the rows (never @AppStorage in a row body -- that
    // subscribes to every defaults write). dim() routes a base dimension
    // through the pref + the harness override; effectiveDensity is the name
    // the rows compare in ==.
    @AppStorage(ControlDensityPrefs.key) private var densityRaw = ControlDensityPrefs.defaultName
    private var effectiveDensity: String { ControlDensityPrefs.effective(densityRaw) }
    private func dim(_ base: CGFloat) -> CGFloat {
        ControlDensityPrefs.scaled(base, for: effectiveDensity)
    }

    // The upper bound on the home content width (C5). Past this a wider window
    // adds margin, not card width -- readable cards over an edge-to-edge sprawl.
    static let homeContentMaxWidth: CGFloat = 1400

    // The section show/hide/reorder controls, shared by the right-click menu
    // and the visible "Customize" affordance (C5). One source so the two entry
    // points can never drift.
    @ViewBuilder private var homeCustomizeMenu: some View {
        Button(editingLayout ? "Done editing layout" : "Edit layout") { editingLayout.toggle() }
        Divider()
        ForEach(HomeWidgetRegistry.all) { widget in
            Menu(widget.title) {
                Button { updateLayout { $0.toggle(widget.id) } } label: {
                    menuCheck("Shown", selected: layout.mounted().contains { $0.id == widget.id })
                }
                Button("Move up") { moveHomeSection(widget.id, by: -1) }
                Button("Move down") { moveHomeSection(widget.id, by: 1) }
            }
        }
        Divider()
        Button("Show classic widgets") { homeWidgetsRaw = layout.showingClassicWidgets().encoded }
        Button("Hide all widgets (new default)") { homeWidgetsRaw = HomeLayout().normalized().encoded }
    }

    private func openWidgetChat(_ project: String) {
        ChatRegistry.shared.viewState(for: project).tab = .chat
        model.navigate(to: project)
    }

    private func adoptStalledSession(_ row: StalledWidgetRow) {
        let state = ChatRegistry.shared.viewState(for: row.project)
        if let sessionID = row.sessionID, !sessionID.isEmpty {
            state.selectSession(sessionID, agent: row.provider, account: row.profile)
        }
        state.tab = .chat
        model.navigate(to: row.project)
    }

    @ViewBuilder
    private func homeSection(_ id: String) -> some View {
        switch id {
        case "inbox": VStack(alignment: .leading, spacing: Space.xs) {
            if fixture == nil, let status = model.effectiveReviewProjection.statusText {
                Text(status).font(.caption).foregroundStyle(StatusPalette.warn).padding(.horizontal, 12)
            }
            InboxWidget(rows: fixture == nil ? model.effectiveReviewProjection.items : inboxRows,
            onOpen: { model.pendingWindowCommand = "inbox" },
            onAction: { arguments in
                if arguments.count == 3, arguments[0] == "approve", arguments[1] == "--run",
                   let row = (fixture == nil ? model.effectiveReviewProjection.items : (inboxRows ?? [])).first(where: { $0.ref == arguments[2] }) {
                    Task { _ = await model.approveAgentRun(runID: row.ref, project: row.project) }
                } else {
                    CommandemDispatch.homeWidgetAction(
                        commandemPath: model.commandemPath, arguments: arguments, privacyMode: .standard)
                }
            })
        }
        case "nextaction": NextActionWidget(rows: nextActionRows, sourceErrors: nextActionSourceErrors,
            onOpen: { model.pendingWindowCommand = "roadmapBoard" },
            onWork: { row in
                MissionChatDraft.stage(row.draft, project: row.project, commandemPath: model.commandemPath)
                openWidgetChat(row.project)
            })
        case "stalled": StalledWidget(rows: stalledRows,
            onOpen: { model.pendingWindowCommand = "runMonitor" },
            onAction: { row in
                if row.owned {
                    CommandemDispatch.homeWidgetAction(commandemPath: model.commandemPath, arguments: row.nudgeArguments, privacyMode: .standard)
                } else { adoptStalledSession(row) }
            })
        case "repos": ReposWidget(rows: reposRows,
            onOpen: { model.pendingWindowCommand = "gitRollup" }, onAction: { model.navigate(to: $0) })
        case "reminders": RemindersWidget(rows: remindersRows,
            onOpen: { Task { await refreshReminders() } },
            onAction: { CommandemDispatch.homeWidgetAction(commandemPath: model.commandemPath, arguments: $0, privacyMode: .standard) })
        case "machine": MachineWidget(rows: machineRows, onOpen: { Task { await refreshMachine() } })
        case "monitors": MonitorsWidget(rows: monitorsRows,
            onOpen: { model.pendingWindowCommand = "monitor" }, onAction: { model.navigate(to: $0) })
        case "spend": SpendWidget(rows: spendRows, onOpen: { model.pendingWindowCommand = "usage" })
        case "usage": UsageWidget(
            rows: usageRows,
            onOpen: { model.pendingWindowCommand = "usage" },
            onOpenReports: { model.pendingWindowCommand = "receipts" }
        )
        case "fleet": fleetSection
        case "committee": CommitteeAuditPanel(model: model)
        // "approvals" was a standalone widget case; removed 2026-10-28
        // (owner decision, Option C from the menu-redundancy audit --
        // see docs/design-needs-you-view.md). Its rich Allow/Deny/Always
        // card is still reachable (one tap further) via the "Inbox"
        // titlebar icon's Approvals tab (titled "Needs You" from
        // 2026-10-28 to 2026-10-29); the "inbox" widget's own document
        // rendering already shows approval rows with Allow/Deny.
        // The Cmd-Shift-A/Cmd-Return/Cmd-Delete keyboard flow below
        // (`approvalShortcuts`) is unaffected -- it acts on the live
        // model data, not on this now-removed card.
        case "chats": liveChatsSection
        case "messages": if !boardMessages.isEmpty { messagesSection }
        case "memory": if !lessons.isEmpty { memorySection }
        case "flow": LiveChatFlow(model: model, onOpen: { proj in
            model.navigate(to: proj)
            ChatRegistry.shared.viewState(for: proj).tab = .chat
        }, fixture: fixture == nil ? nil : fixture!.flow)
        case "branches": if !reviewRows.isEmpty || failed.contains("receipts") { branchesSection }
        // The pieces the redesign took off the default page, kept as opt-in
        // widgets (see HomeWidgetRegistry for where each one went).
        case "reviewqueue": PrivacyRecoveryReviewSummary(countLabel: model.effectiveReviewCountLabel,
            status: model.effectiveReviewProjection.statusText, onOpen: onReviewQueue)
        case "buckets": HomeBucketTiles(model: model, onSelect: onSelect ?? { model.navigate(to: $0) })
        case "usageblock": HomeUsageBlock(model: model, onUsage: onUsage)
        case "connectphone": HomeConnectPhoneButton(model: model)
        default: EmptyView()
        }
    }

    // Customize controls: the old "Edit layout" toggle and slider menu, now at
    // the end of the vitals line.
    private var layoutControls: some View {
        HStack(spacing: Space.sm) {
            Toggle("Edit layout", isOn: $editingLayout).toggleStyle(.button).controlSize(.small)
            // A VISIBLE customize entry point (C5): the show/hide/reorder was
            // reachable only by right-click, which no affordance advertised.
            Menu {
                homeCustomizeMenu
            } label: {
                Image(systemName: "slider.horizontal.3")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .help("Customize Bridge: show, hide, or reorder its sections")
            .accessibilityLabel("Customize Bridge layout")
        }
    }

    private func openFromHome(_ command: String) { model.queueWindowCommand(command, because: "home.command") }

    var body: some View {
        let _ = RenderWatch.tick("HomeFleetFeed", context: renderContext)
        VStack(alignment: .leading, spacing: dim(Space.md)) {
            // Remote-node attention (S4): failed / awaiting-approval runs on a
            // `commandem fleet` node, folded into the SAME home the local runtime
            // uses. Above everything so cross-surface attention leads; empty
            // (and free) in the common no-nodes case.
            let nodes = fixture?.fleetNodes ?? model.fleetAttention
            if !nodes.isEmpty {
                HomeFleetNodesSection(items: nodes, commandemPath: model.commandemPath,
                                      onFlash: { model.flash($0) })
            }
            // WORKING NOW: fleet runs and busy chats as one section, hidden
            // when nothing is working.
            HomeWorkingNowCard(model: model, running: running, queuedCount: queued.count,
                               onOpenProject: onSelect.map { sel in { openInChat($0, sel) } },
                               onKill: { r in Task { await kill(r) } },
                               onStopAll: { Task { await killAll() } })
            // VITALS: one calm line. Waiting, Running and Quota always; Queued
            // and Due soon only when nonzero. Replaces the four bucket tiles
            // and the second glance bar.
            HomeVitalsLine(vitals: HomeVitals.build(tally: tally, summary: summary),
                           onOpen: openFromHome, trailing: AnyView(layoutControls))
            // START WORK: collapsed dispatch line (the caller's slot).
            if let startWork { startWork }
            // CHIPS: only when something is abnormal or a source failed.
            HomeChipsRow(chips: HomeChips.build(
                machine: machineRows, monitors: monitorsRows,
                boardUnread: boardMessages.filter { !$0.read }.count,
                reminders: remindersRows, git: reposRows?.summary, failed: failed),
                onOpen: openFromHome)
            HomeHygieneLine(summary: reposRows?.summary, failed: failed.contains("repos"),
                            onOpen: { openFromHome("gitRollup") })
                .equatable()
            // OPT-IN WIDGETS (everything the redesign moved off the default
            // page). The masonry columns collapse to nothing when none are on.
            if editingLayout || fixtureEditLayout {
                layoutEditor
            } else if !layout.mounted().isEmpty {
                BalancedHomeColumns(minimumColumnWidth: 420, maximumColumnWidth: 700,
                                    spacing: dim(Space.md)) {
                    ForEach(layout.mounted()) { item in
                        // No min height: an EMPTY section must keep collapsing
                        // to zero so the masonry skips it. compact = small
                        // controls and tighter type; wide = spans both columns.
                        homeSection(item.id)
                            .controlSize(item.size == .compact ? .small : .regular)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .layoutValue(key: HomeWidgetWideKey.self, value: item.size == .wide)
                    }
                }
            }
        }
        // Fill the pane. Without this the whole feed sizes to its IDEAL width.
        .frame(maxWidth: .infinity, alignment: .leading)
        // Keyboard approvals (review S3): cmd-shift-A focuses the newest
        // pending card; cmd-return allows / cmd-delete denies the focused
        // (else newest) one. Hidden zero-frame buttons carry the shortcuts;
        // they exist only while approvals are pending.
        .background(approvalShortcuts)
        // Right-click anywhere on Home to customize it, like the tab strip.
        .contextMenu { homeCustomizeMenu }
        .frame(maxWidth: Self.homeContentMaxWidth, alignment: .leading)
        .onChange(of: summary, initial: true) { _, s in onSummary?(s) }
        .task(id: layout.mounted().map(\.id)) {
            if homeWidgetsRaw.isEmpty {
                homeWidgetsRaw = layout.encoded
                homeWidgetsMigrationVersion = HomeLayout.currentMigrationVersion
            }
            applyPendingHomeWidgetMigrations()
            if let f = fixture {
                runs = f.runs; fixtureApprovals = f.approvals; receipts = f.receipts
                posture = f.posture; lessons = f.lessons; usageRows = f.usage
                boardMessages = f.messages
                inboxRows = f.inbox; nextActionRows = f.nextaction; stalledRows = f.stalled
                reposRows = f.repos; remindersRows = f.reminders; machineRows = f.machine
                monitorsRows = f.monitors; spendRows = f.spend
                due = f.due; failed = f.failedSources
                // A failed source has no rows (a real failed read assigns nil).
                if failed.contains("usage") { usageRows = nil }
                if failed.contains("repos") { reposRows = nil }
                if failed.contains("machine") { machineRows = nil }
                if failed.contains("monitors") { monitorsRows = nil }
                loaded = true; return
            }
            // The queue read starts FIRST and runs beside the open-time reads
            // below, so the Running vital resolves in the first second instead
            // of waiting behind ~10 sequential spawns (a cold open showed
            // "Running ..." for the whole capture). The loop's own first
            // pollFast is one extra queue spawn, once.
            async let firstQueueRead: Void = pollFast()
            await refreshUsage()
            await refreshDue()
            await refreshNextAction()
            await refreshWaveTwoSlow(slowTick: 0) // includes `repos --json`, the one git read
            await refreshReceipts() // once on open; then only on the slow tick
            if layout.mounted().contains(where: { $0.id == "fleet" }) { await refreshPosture() }
            await refreshBoard() // cheap; on open + the slow tick
            await refreshLessons() // memory changes rarely; on open + the slow tick
            var tick = 0
            while !Task.isCancelled {
                await pollFast()
                await refreshInbox()
                tick += 1
                // ADAPTIVE cadence: a fast 5s poll only while the fleet is LIVE
                // (something running or queued). At rest -- the common case, no
                // agents in flight -- back off to 20s. Fleet work is the
                // exception, so this alone cuts the queue poll ~75% at idle. The
                // receipts (finished-run history) refresh on the slow multiple.
                let live = !running.isEmpty || !queued.isEmpty
                if tick % 4 == 0 { await refreshUsage(); await refreshDue(); await refreshNextAction(); await refreshStalled(); await refreshReceipts(); await refreshBoard(); await refreshLessons(); await refreshWaveTwoSlow(slowTick: tick / 4) }
                // PRESSURE-AWARE: when the machine is CPU-saturated (the "laggy
                // with multiple agents" case), a live poll every 5s just steals
                // cores from the agents AND each spawn is slow under load. Back
                // off to 12s while saturated -- the fleet view goes slightly
                // staler exactly when the user is watching agents work, which is
                // the right trade vs adding fork/exec pressure to a pegged CPU.
                let liveInterval: UInt64 = SystemLoad.saturated()
                    ? 12_000_000_000 : 5_000_000_000
                try? await Task.sleep(nanoseconds: live ? liveInterval : 20_000_000_000)
            }
        }
        .onChange(of: model.notificationCenter.readBoardMessageIDs) { _, ids in
            // Notification Center and Home keep differently sized board caches,
            // but read state has one app-lifetime owner. Apply its exact ids so
            // Clear All updates this widget immediately instead of waiting for
            // the next 20-second board poll.
            boardMessages = CommandemBoard.applyingReadIDs(ids, to: boardMessages)
        }
    }

    // MARK: sections

    /// Queued rows shown before the fold. Running rows are NEVER capped -- a
    /// live run is exactly what the command center exists to surface, and
    /// stopping one needs its row on screen. Queued runs are inert until the
    /// runner drains them, and they are what made Fleet the tallest section:
    /// LazyVGrid gives every row in the grid the height of its tallest cell,
    /// so five queued cards beside a two-row Chats section left a column of
    /// dead space (owner: (owner request)). Capping the inert tail
    /// shortens the whole grid row; the full queue stays one click away here
    /// and complete in `commandem queue` / the Agents pane.
    private static let fleetQueuedCap = 6 // 283 density pass: 3 hid most of a busy queue
    @State private var fleetShowAllQueued = false

    private var fleetSection: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                Image(systemName: "gauge.with.dots.needle.67percent").foregroundStyle(.secondary)
                Text("Fleet").font(.subheadline.weight(.semibold))
                // The "N running · M queued" caption was removed here (home
                // overhaul #284): the at-a-glance bar above already states it,
                // and one fact in two places is exactly the redundancy the
                // audit flagged. The posture chip stays -- it is unique to this
                // header.
                if let po = posture { PostureChip(posture: po) }
                Spacer()
                // Mission m-7aaf3a41 (Swarms workspace, S13): the Fleet
                // workspace's own entry point, same discoverability as
                // "Stop all" -- a standalone window (FleetWindow.show), so
                // this adds no modifier to CommandemWindow.body. Named
                // after what it opens (ProductWorkspace.fleet.title, the
                // same "Fleet…" label CommandemApp's own menu uses for the
                // identical action) -- was the content-free "Workspace…"
                // (coordinator critique #2).
                Button(ProductWorkspace.fleet.title + "…") { FleetWindow.show(model: model) }
                    .controlSize(.small)
                    .help("Open the \(ProductWorkspace.fleet.title) workspace: " + ProductWorkspace.fleet.explanation)
                if !running.isEmpty || !queued.isEmpty {
                    Button(RunBrake.stopAllTitle, role: .destructive) { Task { await killAll() } }
                        .controlSize(.small)
                        .tint(StatusPalette.bad)
                }
            }
            if running.isEmpty && queued.isEmpty {
                Text("No agents running. Broadcast a goal above to launch a squadron.")
                    .font(.callout).foregroundStyle(.secondary)
            } else {
                ForEach(running) { r in
                    MissionStageRow(run: r, live: true, onKill: { Task { await kill(r) } },
                                    onOpen: onSelect.map { sel in { openInChat(r.project, sel) } },
                                    density: effectiveDensity).equatable()
                }
                let visibleQueued = fleetShowAllQueued
                    ? queued : Array(queued.prefix(Self.fleetQueuedCap))
                ForEach(visibleQueued) { r in
                    MissionStageRow(run: r, live: false, onKill: { Task { await kill(r) } },
                                    onOpen: onSelect.map { sel in { openInChat(r.project, sel) } },
                                    density: effectiveDensity).equatable()
                }
                if queued.count > Self.fleetQueuedCap {
                    Button {
                        fleetShowAllQueued.toggle()
                    } label: {
                        Label(fleetShowAllQueued
                              ? "Show fewer"
                              : "Show \(queued.count - Self.fleetQueuedCap) more queued",
                              systemImage: fleetShowAllQueued ? "chevron.up" : "chevron.down")
                            .font(.caption)
                    }
                    .buttonStyle(.borderless)
                    .accessibilityLabel(fleetShowAllQueued
                                        ? "Show fewer queued runs"
                                        : "Show \(queued.count - Self.fleetQueuedCap) more queued runs")
                }
            }
        }
    }

    // The chats overview: every live/loaded session, its state, and the
    // override controls (open / stop / decide a pending approval) -- the
    // command center as the one place everything agents are doing is
    // visible AND overridable. Rows observe their own chat (@Observable
    // per-property), so a turn flip re-renders one row, not the pane.
    @ViewBuilder
    private var liveChatsSection: some View {
        let entries = ChatRegistry.shared.allChats()
        if !entries.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                Label("Chats", systemImage: "bubble.left.and.bubble.right")
                    .font(.headline)
                ForEach(entries, id: \.id) { e in
                    HomeChatRow(project: e.project, chat: e.chat, onOpen: {
                        model.navigate(to: e.project)
                        ChatRegistry.shared.viewState(for: e.project).tab = .chat
                    })
                }
            }
        }
    }

    @ViewBuilder private var approvalShortcuts: some View {
        if !approvals.isEmpty {
            Group {
                Button("") { focusedApprovalID = approvals.first?.id }
                    .keyboardShortcut("a", modifiers: [.command, .shift])
                Button("") { decideFocused(allow: true) }
                    .keyboardShortcut(.return, modifiers: .command)
                Button("") { decideFocused(allow: false) }
                    .keyboardShortcut(.delete, modifiers: .command)
            }
            .opacity(0).frame(width: 0, height: 0)
            .accessibilityHidden(true)
        }
    }

    // The keyboard decision path: acts on the focused card, else the newest
    // pending one (so cmd-return works without the focus step).
    private func decideFocused(allow: Bool) {
        let target = approvals.first(where: { $0.id == focusedApprovalID }) ?? approvals.first
        guard let a = target else { return }
        CommandemDispatch.approveTool(commandemPath: model.commandemPath, id: a.id, allow: allow,
                                      source: "home")
        answeredApprovals.insert(a.id)
        focusedApprovalID = nil
        model.flash("\(allow ? "Allowed" : "Denied") \(a.tool) in \(a.project)")
    }

    // approvalsSection (the standalone "Approvals" Home card: MissionApprovalRow
    // with Allow/Deny/Always + keyboard focus) was REMOVED 2026-10-28 (owner
    // decision, Option C from the menu-redundancy audit -- see
    // docs/design-needs-you-view.md's affordance ledger). It duplicated the
    // "inbox" widget's own approval-kind rows and the standalone Approvals
    // titlebar icon, both also removed/merged that day. Its rich row is
    // still one tap away via the "Inbox" icon's Approvals tab (titled
    // "Needs You" from 2026-10-28 to 2026-10-29)
    // (ApprovalsInboxView -> ApprovalCard), which keeps the Allow/Deny/
    // Always actions and the keyboard flow `decideFocused`/
    // `approvalShortcuts` above still drive (acting on live model data,
    // not on this removed card).

    // The fleet-wide message board: what's flowing BETWEEN projects (the
    // cross-view the positioning thesis is built on). A short flat list (prefix
    // 6) -- the render-doctrine short-list exception -- each row jumps to the
    // recipient's Board tab.
    private var messagesSection: some View {
        let unread = boardMessages.filter { !$0.read }.count
        return VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: 6) {
                Image(systemName: ConversationLanguage.boardMessageIcon)
                    .foregroundStyle(.secondary)
                Text(ConversationLanguage.boardMessages).font(.subheadline.weight(.semibold))
                if unread > 0 {
                    Text("\(unread) unread").font(.caption).foregroundStyle(Color.accentColor)
                } else {
                    Text("\(boardMessages.count)").font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                Button("Clear all") {
                    Task { await clearAllBoardMessages() }
                }
                .buttonStyle(.plain)
                .font(.caption)
                .foregroundStyle(Color.accentColor)
                .disabled(clearingBoardMessages)
                .help("Mark every unread board message in the active workspace as read")
            }
            ForEach(boardMessages.prefix(10)) { m in
                HomeBoardRow(message: m, onOpen: {
                    // Jump to the recipient's Board tab (a broadcast has no single
                    // recipient -> open the sender's).
                    let target = m.to.lowercased() == "all" ? m.sender : m.to
                    guard target != "you", !target.isEmpty else { return }
                    model.navigate(to: target)
                    ChatRegistry.shared.viewState(for: target).tab = .board
                }).equatable()
            }
            if boardMessages.count > 6 {
                Text("+\(boardMessages.count - 6) more on the board").font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
    }

    // Recent cross-project lessons: the memory MOAT made visible at home (a
    // single-repo agent can't know how you solved the same thing in a sibling
    // repo; commandem surfaces the newest lessons across every project). Read-
    // only (`recall --recent --json`); a short flat list (prefix 6, the render-
    // doctrine short-list exception), each row jumps to its source project.
    private var memorySection: some View {
        VStack(alignment: .leading, spacing: dim(Space.sm)) {
            HStack(spacing: 6) {
                Image(systemName: "brain").foregroundStyle(.secondary)
                Text("Recent lessons").font(.subheadline.weight(.semibold))
                Text("\(lessons.count)").font(.caption).foregroundStyle(.secondary)
                Spacer()
            }
            ForEach(lessons.prefix(10)) { l in
                MemoryLessonRow(lesson: l, density: effectiveDensity, onOpen: {
                    let proj = l.project
                    guard !proj.isEmpty,
                          model.projects.contains(where: { $0.name == proj }) else { return }
                    model.navigate(to: proj)
                }).equatable()
            }
        }
    }

    private var branchesSection: some View {
        VStack(alignment: .leading, spacing: dim(Space.sm)) {
            HStack(spacing: 6) {
                Image(systemName: "arrow.triangle.merge").foregroundStyle(.secondary)
                Text("Branches to review").font(.subheadline.weight(.semibold))
                Text("\(reviewRows.count)").font(.caption).foregroundStyle(.secondary)
                Spacer()
            }
            if failed.contains("receipts") {
                HomeFailureLine(source: "run receipts",
                                staleNote: reviewRows.isEmpty ? nil : "Showing the last read.")
            }
            // Rows are ACTIONS, not pixels (review C4: a row saying an agent
            // spent $0.42 producing a branch is the payoff moment -- it must
            // open the Review & Merge cockpit ON that branch). Card fill
            // matches the fleet/approval rows so the grammar holds: card =
            // a thing you can act on.
            ForEach(Array(reviewRows.prefix(8).enumerated()), id: \.offset) { _, r in
                Button {
                    model.pendingReviewBranch = r.project + "\t" + (r.branch ?? "")
                    model.pendingWindowCommand = "reviewMerge"
                } label: {
                    HStack(spacing: Space.sm) {
                        Text(r.project).font(Typography.projectNameCompact)
                            .frame(width: 150, alignment: .leading).lineLimit(1).truncationMode(.tail)
                        Text("\(r.branch ?? "")  \(r.diff_stat ?? "")")
                            .font(.system(.caption2, design: .monospaced)).foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.middle)
                        Spacer()
                        if let c = r.cost_usd, c > 0 {
                            Text(String(format: "~$%.2f", c)).font(.caption2).foregroundStyle(.secondary)
                        }
                        Text("Review")
                            .font(.caption2).foregroundStyle(Color.accentColor)
                    }
                    .contentShape(Rectangle())
                    .padding(Space.sm)
                    .themedSurface(.elevated, fallback: Color.secondary.opacity(0.08),
                                   in: RoundedRectangle(cornerRadius: Radius.sm))
                }
                .buttonStyle(.plain)
                .help("Open Review & Merge on \(r.branch ?? "this branch")")
            }
            if reviewRows.count > 5 {
                Button("+\(reviewRows.count - 5) more in Review & Merge") {
                    model.pendingWindowCommand = "reviewMerge"
                }
                .buttonStyle(.plain)
                .font(.caption).foregroundStyle(Color.accentColor)
            }
        }
    }


    // MARK: data

    private func pollFast() async {
        guard model.commandemPath != nil else { return }
        // Only the queue is polled now; approvals come from the stream.
        // `queue --json` is an OBJECT envelope ({"runs":[...]}) since 18b8049a;
        // decodeRuns tolerates that AND a bare array (the pre-envelope shape a
        // stale decode expected -- this call decoded the array directly and had
        // gone silently empty).
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["queue", "--json"])
        let nr = ProgressWatch.decodeRuns(r.output)
        // A failed read keeps the last runs but is MARKED (the vitals line says
        // "stale"), instead of presenting a pre-failure count as current.
        if let nr, nr != runs { runs = nr }
        markFailed("queue", nr == nil)
        // Prune optimistic-dismiss ids the stream has already dropped, so the
        // set can't grow unbounded.
        if !answeredApprovals.isEmpty {
            answeredApprovals.formIntersection(Set(model.pendingApprovals.map(\.id)))
        }
        // A focused card that was answered elsewhere loses focus.
        if let f = focusedApprovalID,
           !model.pendingApprovals.contains(where: { $0.id == f }) {
            focusedApprovalID = nil
        }
        loaded = true
    }
    // Receipts on the slow tick (see the poll loop): near-static data, so it
    // doesn't ride the fast queue/approvals cadence.
    private func refreshInbox() async {
        guard !editingLayout, layout.mounted().contains(where: { $0.id == "inbox" }) else { return }
        await model.refreshEffectiveInbox()
        guard !Task.isCancelled else { return }
        let next = model.effectiveReviewProjection.items
        if next != inboxRows { inboxRows = next }
    }
    private func refreshNextAction() async {
        guard !editingLayout, layout.mounted().contains(where: { $0.id == "nextaction" }) else { return }
        let result = await FleetRoadmapRead.capture(commandemPath: model.commandemPath, board: false)
        let env = result.ok ? result.output.data(using: .utf8).flatMap {
            try? JSONDecoder().decode(NextActionWidgetEnvelope.self, from: $0)
        } : nil
        let next = env.map { $0.projects ?? [] }
        guard !Task.isCancelled else { return }
        if next != nextActionRows { nextActionRows = next }
        let errors = env?.sourceErrors ?? [:]
        if errors != nextActionSourceErrors { nextActionSourceErrors = errors }
    }
    private func refreshStalled() async {
        guard !editingLayout, layout.mounted().contains(where: { $0.id == "stalled" }) else { return }
        let env = await fetch(["stalled", "--json"], as: StalledWidgetEnvelope.self, timeout: 10)
        let next = env.map { $0.stalled ?? [] }
        guard !Task.isCancelled else { return }
        if next != stalledRows { stalledRows = next }
    }
    private func refreshWaveTwoSlow(slowTick: Int) async {
        await refreshRepos()
        await refreshReminders()
        await refreshMachine()
        await refreshMonitors()
        if SpendWidgetDocument.shouldRefresh(slowTick: slowTick) { await refreshSpend() }
    }
    private func refreshRepos() async {
        guard !editingLayout, wants("repos") else { return }
        let next = await fetch(["repos", "--json"], as: ReposWidgetEnvelope.self)
        guard !Task.isCancelled else { return }
        markFailed("repos", next == nil)
        if next != reposRows { reposRows = next }
    }
    private func refreshReminders() async {
        guard !editingLayout, wants("reminders") else { return }
        let env = await fetch(["reminders", "--json"], as: RemindersWidgetEnvelope.self)
        let next = env.map { RemindersWidgetDocument.ordered($0.reminders ?? []) }
        guard !Task.isCancelled else { return }
        markFailed("reminders", next == nil)
        if next != remindersRows { remindersRows = next }
    }
    private func refreshMachine() async {
        guard !editingLayout, wants("machine") else { return }
        let pressure = await fetch(["pressure", "--json"], as: MachinePressureEnvelope.self)
        guard !Task.isCancelled else { return }
        let clis = await fetch(["clis", "--json"], as: MachineCLIsEnvelope.self)
        let next = MachineWidgetData(pressure: pressure?.pressure, clis: clis.map { $0.clis ?? [] })
        guard !Task.isCancelled else { return }
        markFailed("machine", pressure == nil && clis == nil)
        if next != machineRows { machineRows = next }
    }
    private func refreshMonitors() async {
        guard !editingLayout, wants("monitors") else { return }
        let checks = await fetch(["monitor", "--cached", "--json"], as: MonitorsWidgetEnvelope.self)
        guard !Task.isCancelled else { return }
        let projects = await fetch(["projects", "--json"], as: MonitorsProjectsEnvelope.self)
        var deploys: [MonitorsWidgetDeploy] = []
        var unavailable: [String] = []
        for project in projects?.deployProjects ?? [] {
            guard !Task.isCancelled else { return }
            if let history = await fetch(["deploy", project, "--history", "--json"], as: MonitorsDeployEnvelope.self) {
                if let latest = history.latest { deploys.append(latest) }
            } else { unavailable.append(project) }
        }
        let next = MonitorsWidgetData(checks: checks.map { $0.results ?? [] }, deploys: deploys,
            unavailableDeploys: unavailable, projectsUnavailable: projects == nil)
        guard !Task.isCancelled else { return }
        markFailed("monitors", checks == nil)
        if next != monitorsRows { monitorsRows = next }
    }
    private func refreshSpend() async {
        guard !editingLayout, layout.mounted().contains(where: { $0.id == "spend" }) else { return }
        var next = await fetch(["tokens", "--by-model", "--json", "--period", "7d"], as: SpendWidgetEnvelope.self)
        let fleet = await fetch(["usage", "--fleet", "--json"], as: SpendFleetEnvelope.self)
        if let fleet {
            if next == nil { next = SpendWidgetEnvelope() }
            next?.by_role = fleet.by_role?.map { SpendWidgetRow(role: $0.role, turns: -1, est_cost_usd: $0.cost_usd) }
            next?.delegated_edits = fleet.delegated_edits
            next?.demotions = fleet.demotions
            next?.escalations = fleet.escalations
        }
        guard !Task.isCancelled else { return }
        if next != spendRows { spendRows = next }
    }
    private func refreshUsage() async {
        guard !editingLayout, wants("usage") else { return }
        // The shared store owns the read (the footer menu reads the same rows).
        // Home only keeps the probing verb warm on its slow tick, as before.
        let store = AccountUsageStore.shared
        await store.warm(commandemPath: model.commandemPath)
        let next = store.rows
        guard !Task.isCancelled else { return }
        markFailed("usage", store.lastError != nil)
        if next != usageRows { usageRows = next }
    }
    private func refreshReceipts() async {
        // Receipts only feed the opt-in Branches widget now.
        guard !editingLayout, layout.mounted().contains(where: { $0.id == "branches" }) else { return }
        let nrec = await fetchReceipts()
        markFailed("receipts", nrec == nil)
        if let nrec, nrec != receipts { receipts = nrec }
    }
    // The roadmap's real due dates, summarised for the Due soon vital and the
    // quiet-day line. A failed read keeps the last summary and is marked.
    private func refreshDue() async {
        guard !editingLayout else { return }
        let snap = await CommandemRoadmapBoard.loadSnapshotIfAvailable(commandemPath: model.commandemPath)
        guard !Task.isCancelled else { return }
        markFailed("due", snap == nil)
        if let snap {
            let next = HomeDue.summarize(snap.missions)
            if next != due { due = next }
        }
    }
    private func refreshBoard() async {
        guard !editingLayout, wants("messages") else { return }
        let msgs = await CommandemBoard.fleet(commandemPath: model.commandemPath)
        markFailed("board", msgs == nil)
        if let msgs, msgs != boardMessages {
            boardMessages = msgs
        }
    }

    private func clearAllBoardMessages() async {
        guard !clearingBoardMessages else { return }
        clearingBoardMessages = true
        defer { clearingBoardMessages = false }
        guard let ids = await model.clearAllBoardMessages(surface: "home") else { return }
        boardMessages = CommandemBoard.applyingReadIDs(ids, to: boardMessages)
    }
    // Recent cross-project lessons via `recall --recent --json`. Assigns @State
    // only on change (an unchanged poll is a render no-op). Capped at 8 (the
    // section shows 6; the extra couple absorb a churny store without a re-fetch
    // widening the request).
    private func refreshLessons() async {
        guard !editingLayout, layout.mounted().contains(where: { $0.id == "memory" }) else { return }
        if let env = await fetch(["recall", "--recent", "-n", "8", "--json"],
                                 as: RecentLessonEnvelope.self),
           env.lessons != lessons {
            lessons = env.lessons
        }
    }
    // The standing posture: floor mode + lifts from `policy --json`, the
    // active persona from `persona --json`. One-shot (policy edits are rare;
    // reopening home refreshes).
    private func refreshPosture() async {
        let pol = await fetch(["policy", "--json"], as: PolicyEnvelopeJSON.self)
        let per = await fetch(["persona", "--json"], as: PersonaEnvelopeJSON.self)
        guard pol != nil || per != nil else { return }
        let next = PostureInfo(persona: per?.active ?? "",
                               floorMode: pol?.effective.floor_mode ?? "",
                               lifts: pol?.effective.lifts?.count ?? 0)
        if next != posture { posture = next }
    }
    private func fetch<T: Decodable>(_ args: [String], as: T.Type, timeout: TimeInterval? = nil) async -> T? {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args, timeout: timeout)
        guard r.ok, let d = r.output.data(using: .utf8) else { return nil }
        return try? JSONDecoder().decode(T.self, from: d)
    }
    private func fetchReceipts() async -> [AgentReceipt]? {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["queue", "--receipts", "--json"])
        guard let d = r.output.data(using: .utf8),
              let v = try? JSONDecoder().decode(ReceiptEnvelope.self, from: d) else { return nil }
        return v.receipts
    }
    private func kill(_ r: AgentRunJSON) async {
        _ = await CommandemExec.capture(commandemPath: model.commandemPath, ["kill", "--run", r.run_id])
        model.flash("Killed \(r.project) run"); await pollFast()
    }
    // Jump to a run's project with its Chat tab focused (context-menu target).
    private func openInChat(_ project: String, _ sel: @escaping (String) -> Void) {
        guard !project.isEmpty else { return }
        ChatRegistry.shared.viewState(for: project).tab = .chat
        sel(project)
    }
    private func killAll() async {
        _ = await RunBrake.stopAll(model: model)
        model.flash("Stopped all work (halt between turns)"); await pollFast()
    }
}

// MARK: - Committee audit

struct CommitteeAuditPanel: View {
    let model: CommandemModel

    static let judgeNames = ["claude", "codex", "gemini", "local", "apple"]
    @State private var project = ""
    @State private var selected: Set<String> = ["local"]
    @State private var question = ""
    @State private var output = "Select judges, then check availability and cost."
    @State private var running = false
    @State private var confirming = false

    private var projects: [String] { model.projects.map(\.name).sorted() }

    static func arguments(project: String, judges: Set<String>, question: String,
                          execute: Bool) -> [String] {
        var args = ["audit", project, "--judges", judges.sorted().joined(separator: ",")]
        let q = question.trimmingCharacters(in: .whitespacesAndNewlines)
        if !q.isEmpty { args += ["--question", q] }
        if execute { args.append("--execute") }
        return args
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                Label("Committee audit", systemImage: "person.3.sequence")
                    .font(.headline)
                Spacer()
                if running { ProgressView().controlSize(.small) }
            }
            if projects.isEmpty {
                Text("No projects available.").font(.callout).foregroundStyle(.secondary)
            } else {
                Picker("Project", selection: $project) {
                    ForEach(projects, id: \.self) { Text($0).tag($0) }
                }
                .labelsHidden()
                .frame(maxWidth: .infinity)

                HStack(spacing: Space.md) {
                    ForEach(Self.judgeNames, id: \.self) { judge in
                        Toggle(judge.capitalized, isOn: Binding(
                            get: { selected.contains(judge) },
                            set: { on in
                                if on { selected.insert(judge) } else { selected.remove(judge) }
                            }))
                            .toggleStyle(.checkbox)
                            .controlSize(.small)
                    }
                }
                .accessibilityElement(children: .contain)
                .accessibilityLabel("Committee judges")

                TextField("Question for the committee (optional)", text: $question)
                    .textFieldStyle(.roundedBorder)

                ScrollView {
                    Text(output)
                        .font(.caption.monospaced())
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(8)
                }
                .frame(minHeight: 74, maxHeight: 150) // bounded-scroller: committee output is a capped text report
                .themedSurface(.inset, fallback: Color.primary.opacity(0.035),
                               in: RoundedRectangle(cornerRadius: 7))

                HStack {
                    Button("Check seats") { Task { await run(execute: false) } }
                    Spacer()
                    Button("Run audit") { confirming = true }
                        .buttonStyle(.borderedProminent)
                }
                .controlSize(.small)
                .disabled(running || project.isEmpty || selected.isEmpty)
            }
        }
        .task { chooseProjectIfNeeded() }
        .onChange(of: projects) { _ in chooseProjectIfNeeded() }
        .confirmationDialog(
            "Run the selected committee?",
            isPresented: $confirming,
            titleVisibility: .visible
        ) {
            Button("Run audit") { Task { await run(execute: true) } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Cloud judges may spend provider tokens. Local and Apple judges are free. Check seats first to see availability and estimated cost.")
        }
    }

    private func chooseProjectIfNeeded() {
        if !projects.contains(project) { project = projects.first ?? "" }
    }

    private func run(execute: Bool) async {
        guard !project.isEmpty, !selected.isEmpty else { return }
        running = true
        output = execute ? "Running committee…" : "Checking seats…"
        let result = await CommandemExec.capture(
            commandemPath: model.commandemPath,
            Self.arguments(project: project, judges: selected, question: question, execute: execute))
        let text = result.combined.isEmpty
            ? (result.ok ? "Audit completed with no output." : "Audit failed with exit status \(result.exitCode).")
            : result.combined
        output = String(text.suffix(20_000))
        running = false
    }
}


// One chat's line in the command center: state chip + override controls.
// Reads ONLY turn-grade flags (busy/connected/pendingConfirm) -- never the
// token-rate streaming/thinking properties (render doctrine).
// HomeBoardRow is one fleet-wide message on the home Messages section: a compact
// "sender -> recipient: body" line, unread in accent, tap to jump to the Board.
// Equatable (closure excluded) so a poll that returns unchanged data skips it.
// One recent cross-project lesson (`recall --recent --json`): the embedding
// vector is dropped server-side, so this decodes the small display projection.
struct RecentLesson: Decodable, Identifiable, Equatable {
    let id: String
    let project: String
    let kind: String
    let text: String
    var tags: [String]? = nil
    var source: String? = nil
    let age: String
}

// Matches `recall --recent --json`: {"lessons":[...]} (object-not-array, the
// frozen-shapes rule). A missing key decodes to [] via the defaulted init.
struct RecentLessonEnvelope: Decodable {
    var lessons: [RecentLesson] = []
}

// One recent lesson in the home Memory section: the source project + a bounded
// snippet + its age. Equatable (closure excluded from ==) so an unchanged poll
// skips it; density is passed in from the pane. The snippet is CAPPED (a read
// cap is not a render cap -- a lesson can be a paragraph) and clamped to two
// lines so one long lesson can't grow the card.
struct MemoryLessonRow: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let lesson: RecentLesson
    var density: String = ControlDensityPrefs.defaultName
    let onOpen: () -> Void

    static var bodyEvalProbe: ((RecentLesson) -> Void)?

    static func == (a: MemoryLessonRow, b: MemoryLessonRow) -> Bool {
        a.lesson == b.lesson && a.density == b.density
    }

    // Display cap: bound the laid-out characters (SwiftUI can't virtualize
    // within a Text). 240 chars is ~two dense lines; the full lesson stays in
    // the store and in `commandem recall`.
    private static let displayCap = 240
    private var snippet: String {
        let t = lesson.text.replacingOccurrences(of: "\n", with: " ")
        return t.count > Self.displayCap ? String(t.prefix(Self.displayCap)) + "…" : t
    }

    var body: some View {
        let _ = RenderWatch.tick("MemoryLessonRow", context: renderContext)
        let _ = Self.bodyEvalProbe?(lesson)
        let pad = ControlDensityPrefs.scaled(Space.sm, for: density)
        return Button(action: onOpen) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(lesson.project).font(Typography.projectNameCompact)
                        .lineLimit(1).truncationMode(.tail)
                    Text(lesson.kind).font(.caption2).foregroundStyle(.secondary)
                    Spacer(minLength: 8)
                    Text(lesson.age).font(.caption2).foregroundStyle(.secondary)
                }
                Text(snippet)
                    .font(.caption).foregroundStyle(.primary)
                    .lineLimit(2).truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .contentShape(Rectangle())
            .padding(pad)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.08),
                           in: RoundedRectangle(cornerRadius: Radius.sm))
        }
        .buttonStyle(.plain)
        .help("Recorded in \(lesson.project). Open the project, or see all with commandem recall.")
    }
}

struct HomeBoardRow: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let message: CommandemBoard.Message
    let onOpen: () -> Void

    static func == (a: HomeBoardRow, b: HomeBoardRow) -> Bool { a.message == b.message }

    var body: some View {
        let _ = RenderWatch.tick("HomeBoardRow", context: renderContext)
        Button(action: onOpen) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Circle()
                    .fill(message.read ? Color.secondary.opacity(0.3) : Color.accentColor)
                    .frame(width: 6, height: 6)
                Text("\(message.sender) → \(message.to)")
                    .font(.caption).foregroundStyle(.secondary)
                    .lineLimit(1).layoutPriority(1)
                Text(message.body)
                    .font(.callout).lineLimit(1).truncationMode(.tail)
                Spacer(minLength: 8)
                if message.kind != "note" {
                    Text(message.kind).font(.caption2).foregroundStyle(.secondary)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.vertical, 2)
    }
}

struct HomeChatRow: View {
    @Environment(\.renderContext) private var renderContext
    let project: String
    var chat: CommandemChat
    let onOpen: () -> Void

    var body: some View {
        let _ = RenderWatch.tick("HomeChatRow", context: renderContext)
        HStack(spacing: 8) {
            Text(project).font(.system(.body, design: .monospaced))
            if let pc = chat.pendingConfirm {
                Label(pc.tool.isEmpty ? "awaiting approval" : pc.tool,
                      systemImage: "hand.raised")
                    .font(.caption).foregroundStyle(StatusPalette.warn)
                    .lineLimit(1)
                Spacer(minLength: 8)
                Button("Allow") { chat.decide(pc.id, allow: true) }
                    .controlSize(.small)
                Button("Deny", role: .destructive) { chat.decide(pc.id, allow: false) }
                    .controlSize(.small)
                    .tint(StatusPalette.bad)
            } else if chat.busy {
                Label("replying", systemImage: "ellipsis.bubble")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer(minLength: 8)
                Button("Stop") { chat.interrupt() }
                    .controlSize(.small)
            } else if chat.connected {
                Label("live", systemImage: "circle.fill")
                    .font(.caption).foregroundStyle(StatusPalette.good)
                Spacer(minLength: 8)
            } else {
                Label("idle", systemImage: "circle")
                    .font(.caption).foregroundStyle(.tertiary)
                Spacer(minLength: 8)
            }
            Button("Open") { onOpen() }.controlSize(.small)
        }
        .padding(.vertical, 2)
    }
}


// LiveChatFlow: the merged conversation stream across every ACTIVE project's
// chat -- the command center reading the fleet's dialogue in one timeline.
// Render doctrine, held hard (home is the historically wedge-prone pane):
//   - This leaf does the chat.messages reads, so a coalesced message flush
//     re-evaluates THIS view, never the whole command center body.
//   - It reads ONLY settled messages (turn-grade flushes) -- never
//     chat.streaming/chat.thinking (token-rate; the freeze class). An
//     in-flight reply shows as the overview row's "replying" chip until it
//     settles into the flow.
//   - Bounded everywhere: 8 recent messages per chat considered, 24 rows
//     rendered, one clipped line per row (no MarkdownText, no layout of
//     arbitrary content -- a plain single-line Text cannot wedge).
struct LiveChatFlow: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    let onOpen: (String) -> Void
    // Snapshot-harness rows: when set, the poll loop is skipped and these
    // render directly (the section is otherwise invisible to the harness --
    // it needs live ChatRegistry sessions).
    var fixture: [FlowEntry]? = nil

    struct FlowEntry: Identifiable, Equatable {
        let id: UUID
        let project: String
        let role: String
        let line: String
        let ts: Date
        // Identity, resolved Go-side (internal/identity) and carried in the
        // snapshot -- so the flow shows each project's avatar + its stable
        // color, exactly like the sidebar. Captured at poll time, never
        // looked up during layout.
        var emoji: String? = nil
        var imagePath: String? = nil
        var colorHex: String? = nil
        var monogram: String? = nil
    }

    private static let perChat = 8
    private static let maxRows = 24
    private static let lineClip = 160

    // POLLED, not observed (fix 2026-07-29): reading chat.messages in the
    // body subscribed this view to EVERY live chat's message array, so each
    // coalesced flush from any project re-ran the merge AND re-laid out the
    // rows -- on home, the historically wedge-prone pane, with several
    // chats streaming at once. That is the storm the render doctrine's
    // poll-loop rule exists to prevent ("poll loops live in .task, assign
    // @State only on change"). The flow now refreshes on a 2s tick into
    // @State; the body reads only that.
    @State private var rows: [FlowEntry] = []

    private func rebuild() {
        let next = computeEntries()
        if next != rows { rows = next }   // assign only on change
    }

    private func computeEntries() -> [FlowEntry] {
        var out: [FlowEntry] = []
        for (_, project, chat) in ChatRegistry.shared.allChats()
        where chat.connected || chat.busy {
            for m in chat.messages.suffix(Self.perChat)
            where m.role == "user" || m.role == "assistant" {
                var line = m.text.replacingOccurrences(of: "\n", with: "  ")
                if line.count > Self.lineClip {
                    line = String(line.prefix(Self.lineClip)) + "…"
                }
                if line.trimmingCharacters(in: .whitespaces).isEmpty { continue }
                let ident = model.projects.first(where: { $0.name == project })
                out.append(FlowEntry(id: m.id, project: project, role: m.role,
                                     line: line, ts: m.timestamp,
                                     emoji: ident?.iconEmoji, imagePath: ident?.iconImage,
                                     colorHex: ident?.iconColor, monogram: ident?.monogram))
            }
        }
        out.sort { $0.ts < $1.ts }
        return Array(out.suffix(Self.maxRows))
    }

    // The inbox state: which thread the composer targets. Row taps SELECT
    // (they never navigate -- the whole point is replying without leaving
    // Home); the per-row chevron is the explicit "open the full chat" out.
    @State private var target: String?
    @State private var draft = ""

    // Derived from the polled snapshot, so the chip row does not subscribe
    // to live chat state either.
    @State private var participants: [String] = []

    private var effectiveTarget: String? {
        if let t = target, participants.contains(t) { return t }
        return rows.last?.project ?? participants.first
    }

    private func send() {
        guard let t = effectiveTarget else { return }
        let msg = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !msg.isEmpty else { return }
        draft = ""
        let chat = ChatRegistry.shared.chat(for: t)
        if chat.isRunning {
            // Mid-turn is safe: claude queues a second stdin message as the
            // next turn. The sent message appears in the flow immediately.
            // Typed by the owner in the Home flow field, not the chat composer.
            chat.send(msg, authorship: .ownerRelayed)
        } else {
            // A cold thread needs the pane's start assembly once: park the
            // message (pendingResend survives start) and open the chat.
            chat.pendingResend = msg
            chat.pendingResendAuthorship = .ownerRelayed
            onOpen(t)
        }
    }

    var body: some View {
        let _ = RenderWatch.tick("LiveChatFlow", context: renderContext)
        pollTask
        if !rows.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                Label("Live flow", systemImage: "waveform")
                    .font(.headline)
                ForEach(rows) { e in
                    LiveChatFlowRow(entry: e,
                                    selected: e.project == effectiveTarget,
                                    onSelect: { target = $0 },
                                    onOpen: onOpen)
                        .equatable()
                }
                // Participant chips: pick the thread the composer targets.
                if participants.count > 1 {
                    HStack(spacing: 6) {
                        ForEach(participants, id: \.self) { p in
                            Button(p) { target = p }
                                .buttonStyle(.plain)
                                .font(.caption.weight(p == effectiveTarget ? .semibold : .regular))
                                .foregroundStyle(p == effectiveTarget ? Color.accentColor : .secondary)
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(.top, 2)
                }
                if let t = effectiveTarget {
                    LiveFlowComposer(target: t,
                                     chat: ChatRegistry.shared.chat(for: t),
                                     draft: $draft,
                                     onSend: send)
                }
            }
            .padding(Space.sm)
            // Appearance-aware flow tint (C5): the merged live conversation gets
            // a gentle accent wash that marks it as the active stream and reads
            // correctly in both light and dark -- accentColor + a plain opacity
            // resolve per appearance/theme, so no light/dark-specific value.
            .background(Color.accentColor.opacity(0.05),
                        in: RoundedRectangle(cornerRadius: Radius.md))
        }
    }

    // The 2s refresh. Cheap: a bounded merge over at most 8 messages per
    // live chat, assigned only when the result actually changed.
    private var pollTask: some View {
        Color.clear.frame(width: 0, height: 0).task {
            if let fixture {
                rows = fixture
                var seen: Set<String> = []
                participants = fixture.map(\.project).filter { seen.insert($0).inserted }
                return
            }
            while !Task.isCancelled {
                rebuild()
                // Change-guarded like rebuild() above (sweep #8): a bare
                // @State assign publishes even when identical, so this
                // re-rendered the flow every 2s forever.
                var seen: Set<String> = []
                let nextP = ChatRegistry.shared.allChats()
                    .filter { $0.chat.connected || $0.chat.busy }
                    .map(\.project)
                    .filter { seen.insert($0).inserted }
                if nextP != participants { participants = nextP }
                try? await Task.sleep(nanoseconds: 2_000_000_000)
            }
        }
    }
}

// The inbox composer, its own leaf so its busy-flag read re-renders only
// this bar (turn-grade flag; never streaming/thinking).
private struct LiveFlowComposer: View {
    @Environment(\.renderContext) private var renderContext
    let target: String
    var chat: CommandemChat
    @Binding var draft: String
    let onSend: () -> Void

    var body: some View {
        let _ = RenderWatch.tick("LiveFlowComposer", context: renderContext)
        HStack(spacing: 6) {
            TextField("What's next for \(target)?", text: $draft)
                .textFieldStyle(.roundedBorder)
                .controlSize(.small)
                .onSubmit(onSend)
            if chat.busy {
                Label("replying", systemImage: "ellipsis.bubble")
                    .font(.caption2).foregroundStyle(.secondary)
                    .labelStyle(.titleAndIcon)
            }
            Button("Send", action: onSend)
                .controlSize(.small)
                .disabled(draft.trimmingCharacters(in: .whitespaces).isEmpty)
        }
        .padding(.top, 2)
    }
}

private struct LiveChatFlowRow: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let entry: LiveChatFlow.FlowEntry
    let selected: Bool
    let onSelect: (String) -> Void
    let onOpen: (String) -> Void

    static func == (a: Self, b: Self) -> Bool { a.entry == b.entry && a.selected == b.selected }

    // Per-project tint: the Go-resolved identity color when the project has
    // one, else a deterministic hue from the name -- so every project reads
    // distinctly in a merged feed (owner ask 2026-07-29) and matches the
    // color the sidebar avatar already uses.
    private func projectTint(_ e: LiveChatFlow.FlowEntry) -> Color {
        if let hex = e.colorHex, !hex.isEmpty { return Color(hex: hex) }
        var h: UInt64 = 5381
        for b in e.project.utf8 { h = h &* 33 &+ UInt64(b) }
        return Color(hue: Double(h % 360) / 360.0, saturation: 0.55, brightness: 0.85)
    }

    var body: some View {
        let _ = RenderWatch.tick("LiveChatFlowRow", context: renderContext)
        Button {
            onSelect(entry.project)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                ProjectAvatar(emoji: entry.emoji, imagePath: entry.imagePath,
                              colorHex: entry.colorHex, monogram: entry.monogram,
                              size: 14)
                    .equatable()
                Text(entry.project)
                    .font(Typography.projectNameCompact)
                    .foregroundStyle(projectTint(entry))
                    .lineLimit(1)
                    .layoutPriority(1)
                Image(systemName: entry.role == "user"
                      ? "person.fill" : "sparkle")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                Text(entry.line)
                    .font(.caption)
                    .foregroundStyle(entry.role == "user" ? .primary : .secondary)
                    .lineLimit(1)
                Spacer(minLength: 0)
                Button {
                    onOpen(entry.project)
                } label: {
                    Image(systemName: "arrow.up.forward.square")
                        .font(.caption2).foregroundStyle(.tertiary)
                }
                .buttonStyle(.plain)
                .help("Open the full chat")
            }
            .contentShape(Rectangle())
            .background(selected ? Color.accentColor.opacity(0.08) : .clear,
                        in: RoundedRectangle(cornerRadius: 4))
        }
        .buttonStyle(.plain)
        .help("Reply to \(entry.project) from here")
    }
}

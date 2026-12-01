import SwiftUI

/// The LAUNCH CARD (work-loop unit 10, DESIGN.md section C): what a Mission
/// launch would be bound by, before anything starts.
///
/// It shows the contract's facts and nothing else: Goal, Done means, Can touch,
/// Cannot, Stops at, Who, and past runs labelled as past runs. It never shows a
/// predicted outcome, file set or cost, and it never treats a missing gate as a
/// default: with no gate the button says so and the Done means row says that
/// nothing will check the work.
///
/// Render doctrine: a short, shallow sheet (the documented exception to the
/// one-document rule). Every read of the CLI is off the main actor inside
/// `MissionLaunchModel`; this body does no IO and spawns nothing.
struct MissionLaunchSheet: View {
    @Environment(\.renderContext) private var renderContext
    @Bindable var model: MissionLaunchModel
    let missionTitle: String
    var onClose: () -> Void

    private static let labelWidth: CGFloat = 92

    var body: some View {
        let _ = RenderWatch.tick("MissionLaunchSheet", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: Space.md) {
                    if let n = model.notice { noticeBanner(n) }
                    if let p = model.preview, let why = p.launchBlock { blockedBanner(why) }
                    if let out = model.launchedOutput { launchedBanner(out) }
                    if let p = model.preview {
                        facts(p)
                    } else if let e = model.fetchError {
                        Text(e).font(.callout).foregroundStyle(.red)
                            .accessibilityIdentifier("mission-launch.error")
                    } else {
                        HStack(spacing: Space.sm) {
                            ProgressView().controlSize(.small)
                            Text("Reading the launch contract").foregroundStyle(.secondary)
                        }
                    }
                }
                .padding(Space.lg)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            Divider()
            footer
        }
        .frame(width: 640, height: 700)
        // Debounced refetch whenever WHO or a cap changes (and once on open).
        .task(id: model.inputs) {
            await model.resolveLoadout()
            if Task.isCancelled { return }
            if model.preview != nil { try? await Task.sleep(nanoseconds: 450_000_000) }
            if Task.isCancelled { return }
            await model.refresh()
        }
    }

    // MARK: header / footer

    private var header: some View {
        HStack(alignment: .firstTextBaseline) {
            VStack(alignment: .leading, spacing: 2) {
                Text("Launch Mission").font(.headline)
                Text(MissionLaunchText.capped(missionTitle, 160))
                    .font(.caption).foregroundStyle(.secondary).lineLimit(2)
            }
            Spacer()
            if model.loading {
                ProgressView().controlSize(.small)
                Text("Refreshing").font(.caption).foregroundStyle(.secondary)
            }
        }
        .padding(.horizontal, Space.lg).padding(.vertical, Space.md)
    }

    private var footer: some View {
        VStack(alignment: .trailing, spacing: 4) {
            if model.launchedOutput == nil, model.preview?.launchBlock == nil {
                Text(MissionLaunchText.queueStatement)
                    .font(.caption2).foregroundStyle(.secondary)
                    .accessibilityIdentifier("mission-launch.queue-statement")
            }
            footerButtons
        }
        .padding(.horizontal, Space.lg).padding(.vertical, Space.md)
    }

    private var footerButtons: some View {
        HStack(spacing: Space.sm) {
            if let why = model.launchBlockedReason, model.launchedOutput == nil {
                Text(why).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                    .accessibilityIdentifier("mission-launch.blocked-reason")
            }
            Spacer()
            Button(model.launchedOutput == nil ? "Cancel" : "Done", action: onClose)
                .keyboardShortcut(.cancelAction)
                .accessibilityIdentifier("mission-launch.cancel")
            // No Start button at all when commandem says this launch is blocked.
            if model.launchedOutput == nil, model.preview?.launchBlock == nil {
                Button(model.preview.map(MissionLaunchText.buttonTitle) ?? "Launch") {
                    Task { await model.launch() }
                }
                .disabled(!model.canLaunch)
                .accessibilityIdentifier("mission-launch.launch")
                .help(model.launchBlockedReason ?? "Launches exactly the card shown here")
            }
        }
    }

    // MARK: facts

    @ViewBuilder
    private func facts(_ p: MissionLaunchPreview) -> some View {
        section("Goal") {
            Text(MissionLaunchText.capped(p.goal.title.isEmpty ? missionTitle : p.goal.title, 400))
                .font(.callout.weight(.semibold))
            if !p.goal.note.isEmpty {
                Text(MissionLaunchText.capped(p.goal.note, MissionLaunchText.noteCap))
                    .font(.callout).foregroundStyle(.secondary)
            }
            ForEach(Array(p.goal.tasks.prefix(MissionLaunchText.taskCap).enumerated()), id: \.offset) { _, t in
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(Self.taskGlyph(t.status)).font(.caption).foregroundStyle(.secondary)
                    Text(MissionLaunchText.capped(t.title, 200)).font(.caption)
                    if !t.status.isEmpty { Text(t.status).font(.caption2).foregroundStyle(.tertiary) }
                }
            }
            let hidden = max(0, p.goal.tasks.count - MissionLaunchText.taskCap) + p.goal.tasksOmitted
            if hidden > 0 {
                Text("and \(hidden) more tasks not shown")
                    .font(.caption2).foregroundStyle(.tertiary)
            }
        }
        section("Done means") {
            let gated: Bool = { if case .gate = p.doneMeans.state { return true }; return false }()
            ForEach(Array(MissionLaunchText.doneMeans(p.doneMeans).enumerated()), id: \.offset) { i, line in
                Text(line).font(.callout)
                    .foregroundStyle(!gated && i == 0 ? Color.red : Color.primary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .accessibilityIdentifier("mission-launch.done-means")
        }
        ForEach(MissionLaunchText.Group.allCases, id: \.rawValue) { g in
            let rows = MissionLaunchText.limits(p, in: g)
            if g != .other || !rows.isEmpty {
                section(g.title) {
                    if rows.isEmpty {
                        Text("Not reported by commandem.").font(.callout).foregroundStyle(.secondary)
                    }
                    ForEach(Array(rows.enumerated()), id: \.offset) { _, l in limitRow(l) }
                }
            }
        }
        section("Who") {
            Text(MissionLaunchText.whoLine(p.who)).font(.callout)
            if !p.who.source.isEmpty {
                Text("Resolved from: \(p.who.source)").font(.caption).foregroundStyle(.secondary)
            }
            ForEach(Array(MissionLaunchText.failoverLines(p.who).enumerated()), id: \.offset) { _, l in
                Text(l).font(.caption).foregroundStyle(.orange)
            }
            if !p.who.fallbackAgents.isEmpty {
                Text("If the agent fails over: " + p.who.fallbackAgents.joined(separator: ", "))
                    .font(.caption).foregroundStyle(.orange)
            }
            ForEach(Array(MissionLaunchText.policyLines(p.policy).enumerated()), id: \.offset) { _, l in
                Text(l).font(.caption).foregroundStyle(.secondary)
            }
            if let name = model.loadoutName {
                Text("Active Loadout: \(name) (from app preferences, translated into the fields below)")
                    .font(.caption).foregroundStyle(.secondary)
                    .accessibilityIdentifier("mission-launch.loadout")
            }
            editors
        }
        if !p.notes.isEmpty {
            section("Notes") {
                ForEach(Array(p.notes.prefix(8).enumerated()), id: \.offset) { _, n in
                    Text("\u{2022} " + MissionLaunchText.capped(n, 600)).font(.callout)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .accessibilityIdentifier("mission-launch.notes")
        }
        section("History") {
            Text(p.history.label.isEmpty ? MissionLaunchText.historyLabelFallback : p.history.label)
                .font(.caption2.weight(.semibold)).foregroundStyle(.secondary)
                .textCase(.uppercase)
            Text(MissionLaunchText.history(p.history)).font(.callout)
        }
    }

    private func limitRow(_ l: MissionLaunchPreview.Limit) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                Text(MissionLaunchText.displayName(l.name)).font(.callout.weight(.medium))
                Text(l.value.isEmpty ? "value not reported" : MissionLaunchText.capped(l.value, 200))
                    .font(.callout)
                Spacer(minLength: Space.sm)
                Text(l.enforcement.plain)
                    .font(.caption.weight(.medium))
                    .foregroundStyle(Self.enforcementColor(l.enforcement))
                    .padding(.horizontal, 6).padding(.vertical, 1)
                    .background(Self.enforcementColor(l.enforcement).opacity(0.14), in: Capsule())
                    .accessibilityLabel("Enforced by: \(l.enforcement.plain)")
            }
            if l.enforcement == .runCap {
                Text(MissionLaunchText.runCapCaveat).font(.caption).foregroundStyle(.secondary)
            }
            if !l.note.isEmpty {
                Text(MissionLaunchText.capped(l.note, MissionLaunchText.limitNoteCap)).font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    private var editors: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: Space.sm) {
                field("Agent", $model.inputs.agent)
                field("Model", $model.inputs.model)
                field("Effort", $model.inputs.effort)
                field("Account", $model.inputs.account)
            }
            HStack(spacing: Space.sm) {
                field("Max budget USD", $model.inputs.maxBudgetUSD)
                Spacer()
            }
            Text("Changing any of these refreshes the card. Blank lets commandem decide. commandem refuses a budget cap for an agent whose cost it does not track. Turn caps are not available for a queued launch.")
                .font(.caption2).foregroundStyle(.tertiary)
        }
        .padding(.top, 4)
    }

    private func field(_ title: String, _ value: Binding<String>) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.caption2).foregroundStyle(.secondary)
            TextField("", text: value).textFieldStyle(.roundedBorder).font(.callout)
                .accessibilityLabel(title)
        }
    }

    // MARK: banners

    private func noticeBanner(_ n: MissionLaunchModel.Notice) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(n.headline).font(.callout.weight(.semibold))
            Text(n.detail).font(.caption).foregroundStyle(.secondary)
            ForEach(Array(n.changes.enumerated()), id: \.offset) { _, c in
                Text("\u{2022} " + c).font(.caption)
            }
            if model.outcomeUnknown {
                Button("I checked the queue") { model.confirmQueueChecked() }
                    .accessibilityIdentifier("mission-launch.confirm-queue-checked")
            } else {
                Text("The card above is refreshed. Read it, then launch again if you still want to.")
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.orange.opacity(0.14), in: RoundedRectangle(cornerRadius: Radius.md))
        .accessibilityIdentifier("mission-launch.notice")
    }

    private func blockedBanner(_ why: String) -> some View {
        Text(why).font(.callout.weight(.semibold))
            .padding(Space.sm)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.red.opacity(0.14), in: RoundedRectangle(cornerRadius: Radius.md))
            .accessibilityIdentifier("mission-launch.blocked")
    }

    private func launchedBanner(_ out: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("Queued. Nothing executes until you approve it, unless an auto-execute runner is on.").font(.callout.weight(.semibold))
            Text(MissionLaunchText.capped(out, 800)).font(.caption).foregroundStyle(.secondary)
            Text("Review and approve it from the queue.").font(.caption).foregroundStyle(.secondary)
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.green.opacity(0.14), in: RoundedRectangle(cornerRadius: Radius.md))
    }

    // MARK: pieces

    private func section<C: View>(_ title: String, @ViewBuilder _ content: () -> C) -> some View {
        HStack(alignment: .top, spacing: Space.md) {
            Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                .frame(width: Self.labelWidth, alignment: .leading)
            VStack(alignment: .leading, spacing: 4) { content() }
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    static func taskGlyph(_ status: String) -> String {
        switch status {
        case "done": return "\u{2611}"
        case "ask": return "?"
        case "skip": return "\u{2212}"
        default: return "\u{2610}"
        }
    }

    static func enforcementColor(_ e: LaunchEnforcement) -> Color {
        switch e {
        case .kernelSandbox, .runCap, .agentSandbox: return .secondary
        case .denyList, .unknown: return .orange
        case .none: return .red
        }
    }
}

/// Owns the model for one open sheet. `.sheet(item:)` re-evaluates its content
/// whenever the presenting view's body does; holding the model in @State here
/// keeps one card (and its in-flight preview) for the life of the sheet.
struct MissionLaunchHost: View {
    @State private var model: MissionLaunchModel
    let missionTitle: String
    let onClose: () -> Void

    init(project: String, missionID: String?, commandemPath: String?,
         missionTitle: String, onClose: @escaping () -> Void) {
        // No disk read here: the Loadout is resolved in the sheet's .task.
        _model = State(initialValue: MissionLaunchModel(
            project: project, missionID: missionID, commandemPath: commandemPath))
        self.missionTitle = missionTitle
        self.onClose = onClose
    }

    var body: some View {
        MissionLaunchSheet(model: model, missionTitle: missionTitle, onClose: onClose)
    }
}

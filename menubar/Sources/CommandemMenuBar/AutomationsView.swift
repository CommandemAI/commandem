import AppKit
import SwiftUI

enum AutomationsDoc {
    struct Index: Decodable {
        let schema_version: Int
        let revision: String
        let config_path: String
        let arming: String
        let automations: [Automation]
        let history: [History]
        // Rows that fail to decode are dropped, counted and shown (schema
        // drift): one bad row costs one row, never the whole pane, and never
        // silently (zero visible rows must not read as "none configured").
        let droppedAutomations: Int
        let droppedHistory: Int

        /// Plain-language notice for the view, nil when every row was read.
        var unreadableNotice: String? {
            let n = droppedAutomations + droppedHistory
            guard n > 0 else { return nil }
            return n == 1 ? "1 row could not be read" : "\(n) rows could not be read"
        }

        /// Non-nil when the document must be treated as a load error: rules
        /// existed in the payload but none could be read.
        var loadFailure: String? {
            guard automations.isEmpty, droppedAutomations > 0 else { return nil }
            return "\(droppedAutomations) automation row(s) could not be read; the app and CLI disagree on the contract. Update the app or the CLI."
        }

        private enum CodingKeys: String, CodingKey {
            case schema_version, revision, config_path, arming, automations, history
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            schema_version = try c.decode(Int.self, forKey: .schema_version)
            revision = try c.decode(String.self, forKey: .revision)
            config_path = try c.decode(String.self, forKey: .config_path)
            arming = try c.decode(String.self, forKey: .arming)
            var droppedRules = 0
            var droppedEvents = 0
            if c.contains(.automations), try !c.decodeNil(forKey: .automations) {
                var arr = try c.nestedUnkeyedContainer(forKey: .automations)
                let r = try decodeLossyArray(Automation.self, from: &arr)
                automations = r.items
                droppedRules = r.dropped
            } else {
                automations = []
            }
            if c.contains(.history), try !c.decodeNil(forKey: .history) {
                var arr = try c.nestedUnkeyedContainer(forKey: .history)
                let r = try decodeLossyArray(History.self, from: &arr)
                history = r.items
                droppedEvents = r.dropped
            } else {
                history = []
            }
            droppedAutomations = droppedRules
            droppedHistory = droppedEvents
            if droppedRules + droppedEvents > 0 {
                FileHandle.standardError.write(Data(
                    "commandem-menubar: automations dropped \(droppedRules + droppedEvents) malformed row(s) (schema drift?)\n".utf8))
            }
        }
    }

    struct Automation: Decodable, Identifiable {
        let id: String
        let name: String
        let revision: String
        let kind: String
        let trigger: String
        let condition: String
        let scope: String
        let owner: String
        let profile: String?
        let arming_state: String
        let next_evaluation: String?
        let effect: Effect
        let depends_on: [String]
        let fallback: String?
        let retry_policy: String?
        let warnings: [String]
        let quota: Quota

        private enum CodingKeys: String, CodingKey {
            case id, name, revision, kind, trigger, condition, scope, owner, profile
            case arming_state, next_evaluation, effect, depends_on, fallback
            case retry_policy, warnings, quota
        }

        // Go emits `depends_on` and `warnings` as null when the rule has none
        // (a nil slice marshals to null). Treat null or missing as empty.
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            id = try c.decode(String.self, forKey: .id)
            name = try c.decode(String.self, forKey: .name)
            revision = try c.decode(String.self, forKey: .revision)
            kind = try c.decode(String.self, forKey: .kind)
            trigger = try c.decode(String.self, forKey: .trigger)
            condition = try c.decode(String.self, forKey: .condition)
            scope = try c.decode(String.self, forKey: .scope)
            owner = try c.decode(String.self, forKey: .owner)
            profile = try c.decodeIfPresent(String.self, forKey: .profile)
            arming_state = try c.decode(String.self, forKey: .arming_state)
            next_evaluation = try c.decodeIfPresent(String.self, forKey: .next_evaluation)
            effect = try c.decode(Effect.self, forKey: .effect)
            depends_on = try c.decodeIfPresent([String].self, forKey: .depends_on) ?? []
            fallback = try c.decodeIfPresent(String.self, forKey: .fallback)
            retry_policy = try c.decodeIfPresent(String.self, forKey: .retry_policy)
            warnings = try c.decodeIfPresent([String].self, forKey: .warnings) ?? []
            quota = try c.decode(Quota.self, forKey: .quota)
        }
    }

    struct Effect: Decodable {
        let kind: String
        let authority: String
        let task: String?
    }

    struct Quota: Decodable {
        let relevant: Bool
        let paused: Bool
        let until: String?
        let reason: String?
    }

    struct History: Decodable, Identifiable {
        let id: String
        let automation_id: String
        let automation_name: String
        let revision: String
        let config_revision: String
        let evaluated_at: String
        let project: String?
        let status: String
        let reason: String
        let effect: String
        let authority: String
        let owner: String
        let profile: String?
        let permission: String
        let downstream_run: String?
        let open_replay: String?
        let error: String?
    }

    static func decode(_ data: Data) -> Index? {
        decodeJSON(Index.self, from: data, context: "automations")
    }

    /// What `AutomationsView.load` shows for one CLI output: the document, or
    /// the error text (including the all-rows-dropped case).
    static func outcome(forOutput output: String) -> Result<Index, LoadError> {
        guard let decoded = decode(Data(output.utf8)) else {
            return .failure(LoadError(text: output.isEmpty ? "The Automations contract could not be loaded." : output))
        }
        if let failure = decoded.loadFailure { return .failure(LoadError(text: failure)) }
        return .success(decoded)
    }

    struct LoadError: Error, Equatable { let text: String }
}

struct AutomationsView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    var fixture: AutomationsDoc.Index? = nil
    @Environment(\.dismiss) private var dismiss
    /// Non-nil when mounted as a main-window super-pane (WorkPane); the chrome owns title and close.
    var paneHost: WorkPaneHost? = nil
    private var inPane: Bool { paneHost != nil }
    @State private var index: AutomationsDoc.Index?
    @State private var selectedID: String?
    @State private var loading = true
    @State private var errorText: String?
    @State private var actionText: String?
    @State private var pendingApply: AutomationsDoc.Automation?
    @State private var pendingServiceAction: String?
    @State private var replayRunID: String?

    private var selected: AutomationsDoc.Automation? {
        guard let selectedID else { return nil }
        return index?.automations.first { $0.id == selectedID }
    }

    var body: some View {
        let _ = RenderWatch.tick("AutomationsView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            if loading && index == nil {
                ProgressView("Loading Automations…").frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let errorText, index == nil {
                ContentUnavailableCompat(title: "Automations unavailable", systemImage: "bolt.slash", description: errorText)
            } else if let index {
                paneBody(index)
            }
        }
        .frame(minWidth: inPane ? nil : 900, idealWidth: inPane ? nil : 1040,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? nil : 580, idealHeight: inPane ? nil : 700,
               maxHeight: inPane ? .infinity : nil)
        .task { if let fixture { index = fixture; selectedID = fixture.automations.first?.id; loading = false } else { await load() } }
        .confirmationDialog("Run \(pendingApply?.name ?? "automation") now?", isPresented: Binding(get: { pendingApply != nil }, set: { if !$0 { pendingApply = nil } }), titleVisibility: .visible) {
            if let pendingApply {
                Button("Run closed-set effect", role: .destructive) { Task { await run(pendingApply, apply: true) } }
            }
            Button("Cancel", role: .cancel) { pendingApply = nil }
        } message: {
            Text("This performs only the declared \(pendingApply?.effect.kind ?? "") effect. Plan staging remains plan-only and quota-gated.")
        }
        .confirmationDialog(pendingServiceAction == "arm" ? "Arm Automations across login?" : "Pause installed Automations?", isPresented: Binding(get: { pendingServiceAction != nil }, set: { if !$0 { pendingServiceAction = nil } }), titleVisibility: .visible) {
            if let pendingServiceAction {
                Button(pendingServiceAction == "arm" ? "Arm Automations" : "Pause Automations", role: pendingServiceAction == "arm" ? nil : .destructive) {
                    Task { await changeService(arm: pendingServiceAction == "arm") }
                }
            }
            Button("Cancel", role: .cancel) { pendingServiceAction = nil }
        } message: {
            Text("Arming persists the reviewed watcher across login. It retains the closed notify, Slack, and stage-plan-only authority shown here.")
        }
        .sheet(isPresented: Binding(get: { replayRunID != nil }, set: { if !$0 { replayRunID = nil } })) {
            if let replayRunID { ReplayView(model: model, runID: replayRunID) }
        }
    }

    /// List (250) + inspector. NOT wrapped in a horizontal scroller: the inspector
    /// already scrolls vertically, and nesting a horizontal ScrollView around it is
    /// an unmeasured nested scroll. Only the one-row toolbar scrolls sideways (see
    /// `header`); the body shrinks. Pane-width clipping is probed by the
    /// `44g-automations-pane-min` / `-narrow` snapshots.
    @ViewBuilder private func paneBody(_ index: AutomationsDoc.Index) -> some View {
        automationsRow(index)
    }

    private func automationsRow(_ index: AutomationsDoc.Index) -> some View {
        HStack(spacing: 0) {
            automationList(index)
            Divider()
            if let selected { inspector(selected, index: index) }
            else { ContentUnavailableCompat(title: "Select an automation", systemImage: "bolt.badge.clock", description: "Inspect its trigger, authority, quota posture, dependencies, and exact-revision history.") }
        }
    }

    private var header: some View {
        HStack {
            if !inPane {
                Label(ProductWorkspace.automations.title, systemImage: ProductWorkspace.automations.systemImage).font(.title2).bold()
            }
            Text(ProductWorkspace.automations.explanation).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            Spacer()
            if let index { Text(shortRevision(index.revision)).font(.caption.monospaced()).foregroundStyle(.secondary) }
            if let index {
                Button(index.arming == "service-armed" ? "Pause" : "Arm…") {
                    pendingServiceAction = index.arming == "service-armed" ? "pause" : "arm"
                }
            }
            Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }.help("Refresh Automations")
            if !inPane { Button("Done") { dismiss() }.keyboardShortcut(.cancelAction) }
        }
        .padding()
        .paneHorizontallyScrollable(minWidth: 520, enabled: inPane, showsIndicators: false)
    }

    private func automationList(_ index: AutomationsDoc.Index) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("AUTOMATIONS").font(.caption2.bold()).foregroundStyle(.secondary)
            if let notice = index.unreadableNotice {
                Label(notice, systemImage: "exclamationmark.triangle").font(.caption).foregroundStyle(StatusPalette.warn)
            }
            if index.automations.isEmpty { Text("No rules configured").foregroundStyle(.secondary) }
            ForEach(index.automations) { automation in
                Button { selectedID = automation.id } label: {
                    HStack(alignment: .top) {
                        Image(systemName: automation.kind == "schedule" ? "calendar.badge.clock" : "bolt")
                            .foregroundStyle(automation.warnings.isEmpty ? Color.accentColor : StatusPalette.warn)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(automation.name).fontWeight(.semibold).lineLimit(1)
                            Text("\(automation.trigger) → \(automation.effect.kind)").font(.caption).foregroundStyle(.secondary).lineLimit(1)
                        }
                        Spacer()
                    }.padding(7).background(selectedID == automation.id ? Color.accentColor.opacity(0.16) : Color.clear).clipShape(RoundedRectangle(cornerRadius: 7))
                }.buttonStyle(.plain)
            }
            Spacer()
            Text(index.arming.replacingOccurrences(of: "-", with: " ")).font(.caption).foregroundStyle(.secondary)
        }.padding().frame(width: inPane ? 200 : 250)
    }

    private func inspector(_ automation: AutomationsDoc.Automation, index: AutomationsDoc.Index) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                // In a pane the title and the three buttons stack (the buttons keep their
                // full labels); in a sheet they share one row as before.
                let titleBlock = VStack(alignment: .leading, spacing: 3) {
                    Text(automation.name).font(.title3.bold())
                    Text("\(automation.kind.uppercased()) · \(automation.arming_state.replacingOccurrences(of: "-", with: " ").uppercased()) · \(shortRevision(automation.revision))")
                        .font(.caption.monospaced()).foregroundStyle(.secondary)
                }
                let actionButtons = HStack {
                    Button("Edit Contract") { LinkOpen.open(URL(fileURLWithPath: index.config_path), flash: { model.flash($0) }) }
                    Button("Preview Run") { Task { await run(automation, apply: false) } }
                    Button("Run Now…") { pendingApply = automation }
                }.fixedSize()
                if inPane {
                    VStack(alignment: .leading, spacing: 8) { titleBlock; actionButtons }
                } else {
                    HStack { titleBlock; Spacer(); actionButtons }
                }
                if let actionText { Text(actionText).font(.caption).foregroundStyle(.secondary).textSelection(.enabled) }
                effectGraph(automation)
                metadata(automation)
                if !automation.warnings.isEmpty {
                    GroupBox("Preflight warnings") {
                        VStack(alignment: .leading) { ForEach(automation.warnings, id: \.self) { Label($0, systemImage: "exclamationmark.triangle.fill").foregroundStyle(StatusPalette.warn) } }
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                history(automation, index: index)
            }.padding()
        }.frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func effectGraph(_ automation: AutomationsDoc.Automation) -> some View {
        GroupBox("Effect graph") {
            HStack(spacing: 8) {
                graphNode(automation.kind.capitalized, automation.trigger, "bolt")
                Image(systemName: "arrow.right").foregroundStyle(.secondary)
                graphNode("Condition", automation.condition, "line.3.horizontal.decrease.circle")
                Image(systemName: "arrow.right").foregroundStyle(.secondary)
                graphNode(automation.effect.kind.capitalized, automation.effect.authority, "shield.lefthalf.filled")
                Image(systemName: "arrow.right").foregroundStyle(.secondary)
                graphNode("Result", automation.effect.authority == "stage-plan-only" ? "Queued for review" : "Recorded effect", "receipt")
            }.frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func graphNode(_ title: String, _ detail: String, _ icon: String) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Label(title, systemImage: icon).font(.caption.bold())
            Text(detail).font(.caption2).foregroundStyle(.secondary).lineLimit(2)
        }.padding(8).frame(maxWidth: .infinity, alignment: .leading).background(Color.secondary.opacity(0.08)).clipShape(RoundedRectangle(cornerRadius: 7))
    }

    private func metadata(_ automation: AutomationsDoc.Automation) -> some View {
        GroupBox("Contract") {
            Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 7) {
                row("Scope", automation.scope); row("Owner", automation.owner); row("Profile", automation.profile ?? "default")
                row("Permission", permission(automation.effect.kind)); row("Authority", automation.effect.authority)
                row("Next evaluation", automation.next_evaluation ?? "event-driven")
                row("Dependencies", automation.depends_on.isEmpty ? "none" : automation.depends_on.joined(separator: ", "))
                row("Fallback (not automatic)", automation.fallback ?? "none")
                row("Retry", automation.retry_policy ?? "none")
                if automation.quota.relevant { row("Quota", automation.quota.paused ? (automation.quota.reason ?? "paused") : "checked at effect boundary") }
                if let task = automation.effect.task { row("Staged task", task) }
            }.frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    @ViewBuilder private func row(_ label: String, _ value: String) -> some View {
        GridRow { Text(label).font(.caption.bold()).foregroundStyle(.secondary); Text(value).font(.caption).textSelection(.enabled) }
    }

    private func history(_ automation: AutomationsDoc.Automation, index: AutomationsDoc.Index) -> some View {
        let rows = index.history.filter { $0.automation_id == automation.id }
        return GroupBox("Exact-revision history") {
            VStack(alignment: .leading, spacing: 8) {
                if index.droppedHistory > 0 {
                    Label(index.droppedHistory == 1 ? "1 history row could not be read" : "\(index.droppedHistory) history rows could not be read",
                          systemImage: "exclamationmark.triangle").font(.caption).foregroundStyle(StatusPalette.warn)
                }
                if rows.isEmpty, index.droppedHistory == 0 { Text("No effects recorded yet.").font(.caption).foregroundStyle(.secondary) }
                ForEach(rows.prefix(40)) { event in
                    HStack(alignment: .top) {
                        Image(systemName: event.status == "succeeded" ? "checkmark.circle.fill" : "xmark.octagon.fill")
                            .foregroundStyle(event.status == "succeeded" ? StatusPalette.good : StatusPalette.bad)
                        VStack(alignment: .leading, spacing: 2) {
                            Text("\(event.project ?? "fleet") · \(event.status) · \(event.effect)").font(.caption.bold())
                            Text("\(event.evaluated_at) · \(shortRevision(event.revision)) · \(event.permission)").font(.caption2.monospaced()).foregroundStyle(.secondary)
                            if let error = event.error, !error.isEmpty { Text(error).font(.caption).foregroundStyle(StatusPalette.bad) }
                        }
                        Spacer()
                        if let run = event.downstream_run { Button(ProductWorkspace.replay.title) { replayRunID = run }.font(.caption) }
                    }
                }
            }.frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func permission(_ effect: String) -> String {
        switch effect { case "enqueue": "queue.plan"; case "slack": "network.slack"; default: "notification.local" }
    }

    private func shortRevision(_ value: String) -> String { value.count > 19 ? String(value.prefix(19)) + "…" : value }

    private func load() async {
        loading = true; errorText = nil
        let result = await CommandemExec.capture(commandemPath: model.commandemPath, ["automations", "--json", "--history", "100"])
        let decoded: AutomationsDoc.Index
        switch AutomationsDoc.outcome(forOutput: result.output) {
        case .success(let value): decoded = value
        case .failure(let failure): errorText = failure.text; loading = false; return
        }
        index = decoded
        if selectedID == nil || !decoded.automations.contains(where: { $0.id == selectedID }) { selectedID = decoded.automations.first?.id }
        loading = false
    }

    private func run(_ automation: AutomationsDoc.Automation, apply: Bool) async {
        pendingApply = nil
        var args = ["automations", "--run", automation.name, "--json"]
        if apply { args.append("--apply") }
        let result = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        actionText = result.output
        if apply { await load() }
    }

    private func changeService(arm: Bool) async {
        pendingServiceAction = nil
        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
                                                  ["triggers", arm ? "--install" : "--uninstall"])
        actionText = result.output
        await load()
    }
}

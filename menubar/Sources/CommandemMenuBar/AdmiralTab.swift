import SwiftUI

// The pinned Admiral tab (Mission m-92ecc379, design S8). It is an ordinary
// chat tab (a chat namespace in a host project's pane, so session, drafts and
// relaunch restore all work unchanged) that this file marks as THE Admiral
// tab: its namespace is remembered, it is captioned with the Admiral name,
// closing it only closes the strip entry (opening again creates a fresh one),
// and every turn typed in it is addressed to the super binding via the
// existing CommanderSummon route. No second Admiral is built.

@MainActor
enum AdmiralTab {
    nonisolated static let namespaceKey = "commandem.admiralTab.namespace"
    /// The window command the Bridge tile and any other entry point issue.
    static let windowCommand = "admiralTab"
    static let preferredHost = "Commandem"

    /// Which project's pane hosts the tab: the Commandem project when it is
    /// registered, else the first project. Nil when there are none.
    static func hostProject(in names: [String]) -> String? {
        names.first(where: { $0 == preferredHost }) ?? names.first
    }

    /// True once the app has created the Admiral chat's namespace (it does at
    /// launch). Safe to read from the composer's typing path: one defaults read.
    nonisolated static var chatExists: Bool {
        TestPrefsOverride.defaults.string(forKey: namespaceKey)?.isEmpty == false
    }

    static var storedNamespace: String? {
        let v = TestPrefsOverride.defaults.string(forKey: namespaceKey)
        return (v?.isEmpty == false) ? v : nil
    }

    static func isTab(namespace: String) -> Bool { storedNamespace == namespace }

    /// Env var the chat process reads (COMMANDEM_CHAT_CARRY_OVER_SESSION). Set
    /// only for the Admiral tab: after an account switch the Go side copies the
    /// Admiral's transcript from the sibling account instead of dropping it.
    static let carryOverEnvKey = "COMMANDEM_CHAT_CARRY_OVER_SESSION"

    /// Exports (or removes, so a stale inherited value never leaks) the
    /// carry-over flag for the chat in `namespace`.
    static func exportCarryOver(into env: inout [String: String], namespace: String) {
        env.removeValue(forKey: carryOverEnvKey)
        if isTab(namespace: namespace) { env[carryOverEnvKey] = "1" }
    }

    /// Env var the chat process reads for its operational lane role (values from
    /// `OperationalLaneRole`, contract/vocab.json `operational_lane_roles`).
    /// Go (`LaneRoleFromEnv`) prefers this over the carry-over marker and the
    /// tab Role, and skips recovered context for admiral and coordinator.
    static let laneRoleEnvKey = "COMMANDEM_CHAT_LANE_ROLE"

    /// Exports (or removes, so a stale inherited value never leaks) the lane
    /// role. The Admiral tab is the namespace the carry-over marker already
    /// detects, and exports `admiral`. Any other tab whose Role is orchestrator
    /// exports `coordinator`. Every other chat gets none.
    static func exportLaneRole(into env: inout [String: String], namespace: String) {
        env.removeValue(forKey: laneRoleEnvKey)
        // `namespace` is the resolved preference key, or the project when the
        // pane has none: the same string ChatTabRolePrefs stores under.
        if let role = laneRole(namespace: namespace,
                               personaRole: ChatTabRolePrefs.role(project: namespace, preferenceKey: "")) {
            env[laneRoleEnvKey] = role.rawValue
        }
    }

    /// The working role this app knows for a tab, the same decision
    /// `exportLaneRole` sends to the chat process: admiral for the Admiral
    /// tab, coordinator for an orchestrator persona, else none. A side lane,
    /// squadron lead, worker or test lane is not known to the app. Pure.
    static func laneRole(namespace: String, personaRole: String?) -> OperationalLaneRole? {
        if isTab(namespace: namespace) { return .admiral }
        return personaRole == "orchestrator" ? .coordinator : nil
    }

    /// The text to send for `text` typed in `namespace`: in the Admiral tab a
    /// turn that does not already name the agent is addressed to it.
    static func addressed(_ text: String, namespace: String) -> String {
        // A slash command goes to the provider bare, never addressed.
        guard !text.isEmpty, !text.hasPrefix("/"), isTab(namespace: namespace),
              CommanderSummon.parse(text, agentName: AdmiralBranding.name) == nil,
              !text.hasPrefix("@") else { return text }
        return "@\(AdmiralBranding.name) " + text
    }

    /// The Admiral's chat namespace. An install that already had the Admiral
    /// tab keeps that namespace (so history carries over); a fresh install
    /// gets a dedicated pane-style key under the host project that no strip
    /// ever lists. Written once, then stable.
    @discardableResult
    static func ensureNamespace(host: String) -> String {
        if let stored = storedNamespace { return stored }
        let ns = host + "\u{1}admiral"
        TestPrefsOverride.defaults.set(ns, forKey: namespaceKey)
        ChatTabCaptionPrefs.set(AdmiralBranding.name, for: ns)
        return ns
    }

    /// Existing installs have the Admiral as a tab in a pane strip. The panel
    /// owns that conversation now: take the tab out of the strip (a plain
    /// removal, no preference sweep, so its session, drafts and caption stay)
    /// in every pane that still lists it. Returns how many strips changed.
    @discardableResult
    static func removeFromStrips(paneKeys: [String]) -> Int {
        guard let stored = storedNamespace else { return 0 }
        var changed = 0
        for pane in paneKeys {
            let state = ChatTabStore.state(for: pane)
            for id in state.ids where id != 0
                && ChatTabStore.resolvedNamespace(forLocalID: id, inPane: pane) == stored {
                ChatTabStore.removeFromStripKeepingHistory(id, in: pane)
                changed += 1
            }
        }
        return changed
    }

    static let fleetPlaceholder = "Command the fleet..."

    /// The composer's placeholder: in the Admiral's own chat the owner commands
    /// the fleet; everywhere else the chat asks what is next for the project.
    static func composerPlaceholder(namespace: String, project: String) -> String {
        isTab(namespace: namespace) ? fleetPlaceholder : "What's next for \(project)?"
    }

    /// The task when `text` addresses the Admiral by name at its start, else
    /// nil. `@Admiral` and its `@commander` alias both address the same agent,
    /// so the project-chat handoff and the own-chat check share this one
    /// predicate.
    static func summonTask(_ text: String) -> String? {
        CommanderSummon.parse(text, agentName: AdmiralBranding.name)
            ?? CommanderSummon.parse(text, agentName: "Commander")
    }

    /// The text a turn typed in a project chat becomes when it addresses the
    /// Admiral by name: the same handle plus the project it came from, so the
    /// one Admiral chat knows the context. Nil when the turn is not an Admiral
    /// summon or was typed in the Admiral's own chat.
    static func handoff(_ text: String, fromProject project: String, namespace: String) -> String? {
        guard !isTab(namespace: namespace), let task = summonTask(text) else { return nil }
        return "@\(AdmiralBranding.name) [from project \(project)] " + task
    }
}

/// The strip above the Admiral tab's chat: who this is, the state, Check now.
struct AdmiralTabHeader: View {
    @ObservedObject var store: AdmiralStatusStore = .shared
    @ObservedObject var deliverer: AdmiralWakeDeliverer = .shared
    let commandemPath: String?
    let deliver: @MainActor (String) -> Void
    var now: Date = Date()

    /// True in the side panel: the controls stack under the title so a narrow
    /// column does not clip them.
    var compact = false
    /// The owner steps store the compact strip counts. Snapshot seam: a fixture.
    @ObservedObject var steps: AdmiralStepsStore = .shared
    /// Snapshot seam: the strip's problem detail already open.
    var startShowingProblems = false
    /// Snapshot seam: squadrons to list instead of the store's.
    var squadrons: [SquadronJSON]? = nil
    /// The app model, for the Guard row's click route; nil (snapshots) makes clicks inert.
    var model: CommandemModel? = nil

    var body: some View {
        VStack(spacing: 0) {
            headerBody
            AdmiralSquadronStrip(rows: SquadronStripRow.rows(squadrons ?? SquadronStore.shared.openSquadrons))
        }
    }

    private var headerBody: some View {
        Group {
            if compact {
                // The side panel: the title row, then ONE status strip carrying the
                // watch state, steps waiting, wake delivery and any problem badge.
                VStack(alignment: .leading, spacing: 0) {
                    titleBlock
                        .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
                    AdmiralStatusStrip(store: store, deliverer: deliverer, steps: steps,
                                       commandemPath: commandemPath, deliver: deliver,
                                       startShowingProblems: startShowingProblems,
                                       guardDuty: BridgeStaff.dutyLine(squadrons ?? SquadronStore.shared.openSquadrons),
                                       guardSquadrons: squadrons ?? SquadronStore.shared.openSquadrons, model: model)
                }
                .background(Color.accentColor.opacity(0.08))
            } else {
                HStack(spacing: Space.sm) {
                    titleBlock
                    Spacer(minLength: Space.sm)
                    deliverToggle
                    checkNowButton
                }
                .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            }
        }
        .accessibilityIdentifier("admiral.tabHeader")
    }

    private var titleBlock: some View {
        HStack(spacing: Space.sm) {
            AdmiralBadgeView(size: compact ? 28 : 24)
            VStack(alignment: .leading, spacing: 1) {
                Text(AdmiralBranding.name).font(.headline).foregroundStyle(compact ? Color.accentColor : .primary)
                if !compact { Text(subtitle).font(.caption).foregroundStyle(.secondary).lineLimit(1) }
                // The panel folds these into the strip's amber badge.
                if !compact, let u = deliverer.undelivered {
                    Text("Wake #\(u.seq) undelivered: \(u.reason)")
                        .font(.caption).foregroundStyle(.orange).lineLimit(2)
                        .accessibilityIdentifier("admiral.undelivered")
                } else if !compact, let err = deliverer.controlError {
                    Text(err).font(.caption).foregroundStyle(.orange).lineLimit(2)
                }
            }
        }
    }

    private var deliverToggle: some View {
        Toggle(isOn: Binding(
            get: { deliverer.deliverOn },
            set: { on in Task { await deliverer.setDeliver(on) } })) {
            Text("Deliver wakes automatically").lineLimit(1).fixedSize()
        }
            .toggleStyle(.switch).controlSize(.small)
            .accessibilityIdentifier("admiral.deliverToggle")
            .help("When on, each Lookout wake is sent to \(AdmiralBranding.name) once. Off keeps wakes waiting.")
    }

    private var checkNowButton: some View {
        Button {
            Task { await store.checkNow(commandemPath: commandemPath, delivery: AdmiralDraftDelivery(put: deliver)) }
        } label: { Label("Check now", systemImage: "arrow.clockwise") }
            .controlSize(.small)
            .accessibilityIdentifier("admiral.checkNow")
            .help("Reads the fleet status and drafts any open escalations in the chat for you to send")
    }

    private var subtitle: String {
        if let note = store.note, !note.isEmpty { return note }
        switch store.phase {
        case .idle: return "Messages here go to \(AdmiralBranding.name). Press Check now."
        case .loading: return "Checking..."
        case .unavailable(let why): return "\(AdmiralBranding.name) status unavailable: \(why)"
        case .loaded(let s):
            let open = s.escalations.count
            return AdmiralTile.stateTitle(s.state) + " · " + (open == 0 ? "no open escalations" : "\(open) open")
        }
    }
}

/// One line per open squadron under the Admiral header: title, members running
/// of total, how many need the owner. Click opens it on the Bridge. Reads rows
/// built from the model's existing refresh; nothing here shells out.
struct AdmiralSquadronStrip: View {
    let rows: [SquadronStripRow]
    /// In memory only: a toggle never writes a preference. Collapsed by default.
    @State var expanded = false

    var body: some View {
        if rows.contains(where: { !$0.standing }) {
            let list = SquadronStripRow.expanded(rows)
            VStack(alignment: .leading, spacing: 2) {
                Button { expanded.toggle() } label: {
                    HStack(spacing: Space.xs) {
                        Image(systemName: expanded ? "chevron.down" : "chevron.right")
                            .font(.caption2.weight(.bold)).foregroundStyle(.secondary).frame(width: 10)
                        Text(SquadronStripRow.summary(rows)).font(.caption.weight(.medium)).lineLimit(1)
                        Spacer(minLength: 0)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(expanded ? "Hide the squadrons that need you" : "Show the squadrons that need you")
                .accessibilityValue(expanded ? "expanded" : "collapsed")
                .accessibilityIdentifier("admiral.squadronStrip.summary")
                if expanded {
                    ForEach(list.shown) { row in
                        Button {
                            SquadronFocus.shared.request = row.id
                            AdmiralWakeWiring.openBridge()
                        } label: {
                            HStack(spacing: Space.sm) {
                                Image(systemName: "person.3.fill").font(.system(size: 10)).foregroundStyle(.secondary)
                                Text(row.title).font(.caption.weight(.medium)).lineLimit(1)
                                Spacer(minLength: Space.sm)
                                Text(row.line).font(.caption).foregroundStyle(Color.orange).lineLimit(1)
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .help("Open this squadron on the Bridge")
                        .accessibilityIdentifier("admiral.squadronStrip.row")
                    }
                    if list.shown.isEmpty {
                        Text("Nothing needs you").font(.caption).foregroundStyle(.secondary)
                    }
                    if list.more > 0 {
                        Text("\(list.more) more on the Bridge").font(.caption).foregroundStyle(.secondary)
                    }
                }
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityIdentifier("admiral.squadronStrip")
        }
    }
}

/// The tile's extra lines under the escalation summary.
struct AdmiralTileLines: View {
    let lines: [String]
    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                Text(line).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
        }
    }
}

/// App-level wiring for wake delivery: resolves the Admiral tab's chat and
/// hands wakes to it. Kept separate from the deliverer so that stays testable
/// with injected seams.
@MainActor
enum AdmiralWakeWiring {
    /// How long a send may wait for the chat's write receipt before it counts
    /// as failed. A receipt that arrives later is reported via `lateAccepted`.
    static let receiptTimeout: Duration = .seconds(45)

    static func install(model: CommandemModel) {
        let d = AdmiralWakeDeliverer.shared
        d.runner = { args in
            await CommandemExec.capture(commandemPath: await MainActor.run { model.commandemPath }, args, timeout: 15)
        }
        hostProjects = { model.projects.map(\.name) }
        openPanel = { model.pendingWindowCommand = AdmiralTab.windowCommand }
        openBridgeHook = { model.pendingWindowCommand = "home" }
        AdmiralStatusStore.shared.startPolling(commandemPath: { model.commandemPath })
        d.send = { text, seq in await sendToAdmiralChat(text, seq: seq, projects: model.projects.map(\.name)) }
        d.start()
        // Owner steps resolved through the Admiral: Go names the next step and
        // its message, the app posts it and records it.
        let steps = AdmiralStepsStore.shared
        steps.runner = d.runner
        steps.send = { text in await sendToAdmiralChat(text, seq: 0, projects: model.projects.map(\.name)) }
        steps.chatAddress = { chat(projects: model.projects.map(\.name))?.announceAddress }
        // Stream state, not a guess: busy is true from the turn's start to its end.
        steps.chatIdle = { chat(projects: model.projects.map(\.name)).map { !$0.busy } ?? false }
        steps.start()
    }

    @MainActor private final class ReceiptGate { var settled = false }

    static var hostProjects: @MainActor () -> [String] = { [] }
    static var openPanel: @MainActor () -> Void = {}
    /// Set by the app wiring; opens the Bridge (the "home" window command).
    static var openBridgeHook: @MainActor () -> Void = {}
    static func openBridge() { openBridgeHook() }

    static func chat(projects: [String]) -> CommandemChat? {
        guard let host = AdmiralTab.hostProject(in: projects) else { return nil }
        let ns = AdmiralTab.ensureNamespace(host: host)
        let reg = ChatRegistry.shared
        return reg.chat(project: host, key: ns, agent: reg.viewState(project: host, key: ns).chatAgent)
    }

    static func sendToAdmiralChat(_ text: String, seq: Int, projects: [String]) async -> AdmiralSendOutcome {
        guard let chat = chat(projects: projects) else { return .failed("the \(AdmiralBranding.name) chat is not available") }
        guard chat.canAcceptNamedAnnounce else { return .failed("the \(AdmiralBranding.name) chat is not running") }
        guard LiveChatRelaunchRecovery.active?.ownsAdmiralLaunchWake(for: chat) != true,
              !chat.admiralLaunchWakePending else { return .failed("the Admiral launch wake is pending") }
        // The Admiral chat runs as the Admiral persona (ChatTabPersonaPrefs
        // .admiralDefault), so the turn goes bare, never "use the admiral subagent".
        let wire = CommanderSummon.parse(text, agentName: AdmiralBranding.name) ?? text
        return await withCheckedContinuation { (cont: CheckedContinuation<AdmiralSendOutcome, Never>) in
            let gate = ReceiptGate()
            chat.sendNamedAnnounce(text, wire: wire) { accepted in
                if !gate.settled {
                    gate.settled = true
                    cont.resume(returning: accepted ? .accepted : .failed("the chat did not accept the message"))
                } else if accepted {
                    AdmiralWakeDeliverer.shared.lateAccepted(seq: seq)
                }
            }
            Task { @MainActor in
                try? await Task.sleep(for: receiptTimeout)
                if !gate.settled {
                    gate.settled = true
                    cont.resume(returning: .failed("the chat did not confirm the message in time"))
                }
            }
        }
    }
}

extension AdmiralWakeWiring {
    /// Sends a turn addressed from a project chat to the one Admiral chat.
    /// When the chat is not running yet the panel is opened (which mounts and
    /// starts it) and the send is retried for a short while. Never blocks.
    static func sendHandoff(_ text: String) async -> AdmiralSendOutcome {
        var outcome = await sendToAdmiralChat(text, seq: 0, projects: hostProjects())
        var tries = 0
        while case .failed = outcome, tries < 8 {
            if tries == 0 { openPanel() }
            try? await Task.sleep(for: .seconds(1))
            outcome = await sendToAdmiralChat(text, seq: 0, projects: hostProjects())
            tries += 1
        }
        return outcome
    }
}

/// In the Admiral's chat the composer strip leads with the Admiral badge and
/// then the ordinary agent and model pill, always: the model is never hidden
/// behind a toggle (owner decision 2026-11-29). Every other chat shows the
/// pill unchanged.
struct AdmiralComposerIdentity<Pill: View>: View {
    let isAdmiral: Bool
    @ViewBuilder let pill: () -> Pill

    var body: some View {
        if isAdmiral {
            HStack(spacing: 8) {
                AdmiralBadgeView(size: 14)
                    .fixedSize()
                    .composerChip()
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(AdmiralBranding.name)
                    .accessibilityIdentifier("admiral.composer.chip")
                    .help("The \(AdmiralBranding.name) commands the fleet.")
                pill()
            }
        } else {
            pill()
        }
    }
}

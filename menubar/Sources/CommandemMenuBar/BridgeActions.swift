import AppKit
import SwiftUI

// Actions for the hosted Bridge and Review documents (design-review 10, entry
// point slice). The documents emit `commandem-bridge://<verb>/<id>` link runs;
// this file maps each verb to ONE effect and runs it. The mapping is a pure
// function so the tests can assert every verb without a window. Nothing here
// merges, rejects or runs git: Merge, Reject and Diff hand off to the existing
// Review & Merge pane (spec 10 section 0.4: reuse it, do not rewrite it).

/// What a tapped link does.
enum BridgeEffect: Equatable {
    /// Run `commandem <args>` through the CLI, flash `success`, then reload.
    case cli([String], success: String)
    case selectProject(String)
    case openProjectChat(String)
    case debrief(String)
    case reviewPrivacyRecovery(String)
    case handoff(WorkPaneHandoff)
    case revealSquadronWorkbench(String)
    case openSquadronChat(project: String, member: SquadronMemberJSON)
    /// Focus the member's chat tab, reopening its recorded session when no tab is open.
    case focusGuardMember(project: String, member: SquadronMemberJSON)
    /// Stop a whole squadron: asks first unless the remembered answer says never ask.
    case stopSquadron(project: String, squadron: String, confirm: Bool)
    case flash(String)
}

/// The facts the mapping needs that a link id alone does not carry.
struct BridgeActionContext: Equatable {
    /// run id -> project, for actions whose CLI verb needs a project.
    var runProjects: [String: String] = [:]
    /// squadron id -> project.
    var squadronProjects: [String: String] = [:]
    var squadronMembers: [String: SquadronMemberJSON] = [:]
    var confirmSquadronMemberStops = false

    mutating func register(_ squadron: SquadronJSON) {
        squadronProjects[squadron.id] = squadron.project
        for member in squadron.members where member.dismissed != true {
            squadronMembers["\(squadron.id)/\(member.id)"] = member
        }
    }
    /// Pull request ids (`Project#12`): Diff on one of these opens Peer review.
    var pullRequestIDs: Set<String> = []
    var stopWithoutAsking = false
}

enum BridgeActionMap {
    static func effect(verb: BridgeAction.Verb, id: String, context: BridgeActionContext) -> BridgeEffect {
        switch verb {
        case .open, .nudge:
            return .selectProject(id)
        case .openChat:
            return .openProjectChat(id)
        case .debrief, .retryOtherAccount:
            // Choosing another account happens in the Debrief page, where the
            // reason the run failed is on screen.
            return .debrief(id)
        case .approve:
            return .cli(["approve", "--run", id], success: "Plan approved")
        case .taskOnly:
            return .cli(["approve", "--run", id, "--context", "task_only"], success: "Approved with the task only")
        case .reviewedMatrix:
            return .cli(["approve", "--run", id, "--context", "reviewed_matrix"], success: "Approved with the reviewed context")
        case .cancelContext:
            return .cli(["approve", "--run", id, "--context", "cancel"], success: "Run canceled")
        case .reviewPrivacyRecovery: return .reviewPrivacyRecovery(id)
        case .allow, .deny, .reviewApproval:
            // A tool decision needs the approval record the Inbox holds.
            return .handoff(.approvals)
        case .stop:
            return .cli(["kill", "--run", id], success: "Run stopped")
        case .retry:
            return .cli(["retry", "--run", id, "--json"], success: "Retry queued")
        case .runCheck, .checkNow, .showError, .goTo:
            return .handoff(.pane(.monitor))
        case .fix:
            // Not offered by the plan; if an old link arrives, show the signal.
            return .handoff(.pane(.monitor))
        case .diff, .merge, .reject:
            return .handoff(.pane(context.pullRequestIDs.contains(id) ? .reviews : .branchReview))
        case .stopMember:
            let parts = id.split(separator: "/", maxSplits: 1).map(String.init)
            guard parts.count == 2, let project = context.squadronProjects[parts[0]] else {
                return .flash("That squadron is no longer listed.")
            }
            return .cli(SquadronStopCommand.member(project: project, squadron: parts[0], member: parts[1]),
                        success: "Stop sent")
        case .openSquadronChat:
            let squadronID = String(id.prefix(while: { $0 != "/" }))
            guard let member = context.squadronMembers[id], let project = context.squadronProjects[squadronID],
                  [member.chat_address, member.session_id].contains(where: { $0?.isEmpty == false }) else {
                return .flash("This member has no recorded chat.")
            }
            return .openSquadronChat(project: project, member: member)
        case .focusGuardMember:
            // Every listed member reaches the host: it focuses a tab or shows the details sheet.
            let squadronID = String(id.prefix(while: { $0 != "/" }))
            guard let member = context.squadronMembers[id], let project = context.squadronProjects[squadronID] else {
                return .flash("That squadron is no longer listed.")
            }
            return .focusGuardMember(project: project, member: member)
        case .openSquadronWorkbench:
            guard let path = context.squadronMembers[id]?.workbench_dir, !path.isEmpty else {
                return .flash("This member has no recorded workbench.")
            }
            return .revealSquadronWorkbench(path)
        case .pauseSquadronQueue, .resumeSquadronQueue:
            guard context.squadronProjects[id] != nil else { return .flash("That squadron is no longer listed.") }
            let pause = verb == .pauseSquadronQueue
            return .cli(["squadron", "queue", id, pause ? "--pause" : "--resume"],
                        success: pause ? "Squadron queue paused" : "Squadron queue resumed")
        case .closeSquadron:
            guard let project = context.squadronProjects[id] else { return .flash("That squadron is no longer listed.") }
            return .cli(["squadron", "close", project, id], success: "Squadron closed")
        case .stopSquadron:
            guard let project = context.squadronProjects[id] else { return .flash("That squadron is no longer listed.") }
            return .stopSquadron(project: project, squadron: id,
                                 confirm: SquadronStopCommand.needsConfirmation(stopWithoutAsking: context.stopWithoutAsking))
        }
    }

    /// The label a confirmation names for a `confirm` action.
    static func confirmationTitle(for verb: BridgeAction.Verb) -> String {
        switch verb {
        case .approve: return "Approve this plan?"
        case .stop: return "Stop this run?"
        case .stopMember: return "Send this squadron member a stop request?"
        case .closeSquadron: return "Close this squadron?"
        case .allow: return "Allow this tool call?"
        case .taskOnly: return "Approve with the task only?"
        case .reviewedMatrix: return "Transfer the reviewed context?"
        case .merge: return "Merge this branch?"
        case .reject: return "Reject this branch?"
        case .fix: return "Start a fix?"
        case .nudge: return "Nudge this project?"
        default: return "Continue?"
        }
    }
}

/// A confirmation waiting on the owner.
struct BridgePendingAction: Identifiable {
    let id = UUID()
    let title: String
    let confirmLabel: String
    let destructive: Bool
    /// Squadron stop offers the remembered answer too.
    var offersAlways = false
    let run: () -> Void
    var runAlways: (() -> Void)? = nil
}

private struct BridgeActionPerformKey: EnvironmentKey {
    static let defaultValue: (BridgeAction.Verb, String) -> Void = { _, _ in }
}

extension EnvironmentValues {
    /// The host's one Bridge action route, for views that act without a URL
    /// (the Admiral's Guard card). Inert outside a bridgeActions host.
    var bridgeActionPerform: (BridgeAction.Verb, String) -> Void {
        get { self[BridgeActionPerformKey.self] }
        set { self[BridgeActionPerformKey.self] = newValue }
    }
}

/// Hosts the link handling, confirmations and the Debrief sheet for a document.
struct BridgeActionHost: ViewModifier {
    let model: CommandemModel
    let paneHost: WorkPaneHost?
    let context: BridgeActionContext
    /// Local links (expand a squadron, "N more") answer first; true = handled.
    var local: (URL) -> Bool = { _ in false }
    /// Called after a CLI action succeeded or failed, so the pane reloads.
    var onChanged: () -> Void = {}

    @State private var pending: BridgePendingAction?
    @State private var debriefRunID: String?
    @State private var stopReport: StopReport?
    @State private var guardDetails: GuardDetailsRequest?
    @State private var guardLog: String?

    private struct GuardDetailsRequest: Identifiable {
        let project: String
        let member: SquadronMemberJSON
        var id: String { project + "/" + member.id }
    }

    private struct StopReport: Identifiable {
        let id = UUID()
        let lines: [String]
    }

    func body(content: Content) -> some View {
        content
            .environment(\.bridgeActionPerform, { verb, id in perform(verb: verb, id: id) })
            .environment(\.squadronExpandedHost,
                         SquadronExpandedHost(commandemPath: model.commandemPath, flash: { model.flash($0) }))
            .environment(\.openURL, OpenURLAction { url in
                if local(url) { return .handled }
                guard let (verb, id) = BridgeDoc.action(from: url) else { return LinkOpen.openURLResult(url) }
                perform(verb: verb, id: id)
                return .handled
            })
            .confirmationDialog(pending?.title ?? "", isPresented: Binding(get: { pending != nil },
                                                                           set: { if !$0 { pending = nil } }),
                                presenting: pending) { p in
                Button(p.confirmLabel, role: p.destructive ? .destructive : nil) { p.run() }
                if p.offersAlways, let always = p.runAlways {
                    Button("Always stop without asking", role: .destructive) { always() }
                }
                Button("Cancel", role: .cancel) {}
            }
            .sheet(isPresented: Binding(get: { debriefRunID != nil }, set: { if !$0 { debriefRunID = nil } })) {
                if let debriefRunID { DebriefView(model: model, runID: debriefRunID) }
            }
            .sheet(item: $guardDetails) { req in
                let m = req.member
                let role = (m.role ?? "").isEmpty ? "Member" : m.role!
                let session = m.session_id ?? ""
                GuardMemberDetailsSheet(
                    title: "\(role) \(m.id)", lines: GuardNavigation.sheetLines(m, roleLabel: role),
                    canWake: !session.isEmpty && m.in_process != true,
                    canOpenWorkbench: !(m.workbench_dir ?? "").isEmpty,
                    canViewLog: GuardNavigation.logArguments(project: req.project, member: m) != nil,
                    log: guardLog,
                    wake: { guardDetails = nil; openSquadronChat(project: req.project, member: m) },
                    openWorkbench: { if let p = m.workbench_dir { FileReveal.reveal(path: p, isDirectory: true) } },
                    viewLog: {
                        guard let args = GuardNavigation.logArguments(project: req.project, member: m) else { return }
                        guardLog = "Loading..."
                        Task {
                            let r = await CommandemExec.capture(commandemPath: model.commandemPath, args, timeout: 30)
                            await MainActor.run {
                                guardLog = r.ok ? String(r.output.suffix(8000))
                                    : "commandem sessions failed: " + String(r.combined.prefix(300))
                            }
                        }
                    },
                    done: { guardDetails = nil })
            }
            .sheet(item: $stopReport) { report in
                VStack(alignment: .leading, spacing: Space.sm) {
                    HStack {
                        Text("Squadron stop results").font(.headline)
                        Spacer()
                        Button("Done") { stopReport = nil }
                    }
                    ScrollView {
                        Text(report.lines.isEmpty ? "No member results were returned." : report.lines.joined(separator: "\n"))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .padding(Space.md)
                .frame(width: 480, height: 220)
            }
    }

    private func perform(verb: BridgeAction.Verb, id: String) {
        let effect = BridgeActionMap.effect(verb: verb, id: id, context: context)
        let needsAsk = [BridgeAction.Verb.approve, .stop, .taskOnly, .reviewedMatrix, .closeSquadron].contains(verb)
            || (verb == .stopMember && context.confirmSquadronMemberStops)
        // Merge, Reject and Diff hand off to the pane that owns the confirmation.
        if needsAsk, case .cli = effect {
            pending = BridgePendingAction(title: BridgeActionMap.confirmationTitle(for: verb),
                                          confirmLabel: verb == .stop ? "Stop" : "Continue",
                                          destructive: verb == .stop) { run(effect) }
        } else {
            run(effect)
        }
    }

    private func run(_ effect: BridgeEffect) {
        switch effect {
        case .cli(let args, let success):
            Task { await runCLI(args, success: success) }
        case .selectProject(let name):
            model.navigate(to: name, reason: "opened from the Bridge")
        case .openProjectChat(let name):
            ChatRegistry.shared.viewState(for: name).tab = .chat
            model.navigate(to: name, reason: "opened from the Bridge")
        case .debrief(let id):
            debriefRunID = id
        case .reviewPrivacyRecovery(let id):
            model.openPrivacyRecovery(id)
        case .handoff(let h):
            if let paneHost { paneHost.handoff(h) }
        case .revealSquadronWorkbench(let path):
            FileReveal.reveal(path: path, isDirectory: true)
        case .openSquadronChat(let project, let member):
            openSquadronChat(project: project, member: member)
        case .focusGuardMember(let project, let member):
            // Focus its chat tab (running or idle, matched by address then session);
            // with none, show its details sheet. Never a dead click (owner report 2026-12-11).
            if !focusLiveChat(project: project, member: member) {
                guardLog = nil
                guardDetails = GuardDetailsRequest(project: project, member: member)
            }
        case .flash(let message):
            model.flash(message)
        case .stopSquadron(let project, let squadron, let confirm):
            if confirm {
                let hasProcess = context.squadronMembers.contains { key, member in
                    key.hasPrefix(squadron + "/") && member.isLive && member.stop_mode == "pid"
                }
                pending = BridgePendingAction(
                    title: hasProcess ? "Stop every member of this squadron?" : "Ask all members to stop?",
                    confirmLabel: hasProcess ? "Stop all members" : "Send stop requests",
                    destructive: true, offersAlways: !context.confirmSquadronMemberStops,
                    run: { Task { await runCLI(SquadronStopCommand.whole(project: project, squadron: squadron, confirmed: true),
                                               success: "Squadron stop sent") } },
                    runAlways: {
                        Task {
                            _ = await CommandemExec.capture(commandemPath: model.commandemPath, SquadronStopCommand.rememberArguments)
                            await runCLI(SquadronStopCommand.whole(project: project, squadron: squadron, confirmed: true),
                                         success: "Squadron stop sent")
                        }
                    })
            } else {
                Task { await runCLI(SquadronStopCommand.whole(project: project, squadron: squadron, confirmed: false),
                                    success: "Squadron stop sent") }
            }
        }
    }

    private func openSquadronChat(project: String, member: SquadronMemberJSON) {
        if focusLiveChat(project: project, member: member) { return }
        let registry = ChatRegistry.shared
        guard let session = member.session_id, !session.isEmpty,
              session != member.chat_address,
              session.range(of: #"^[a-z][a-z0-9:_-]*@[0-9a-f-]{36}$"#, options: .regularExpression) == nil else {
            model.flash("This squadron chat is no longer open.")
            return
        }
        registry.viewState(for: project).selectSession(session, agent: member.agent, account: member.account)
        model.navigate(to: project, reason: "opened from the squadron")
    }

    /// Selects the member's existing chat tab; false when it has none open.
    private func focusLiveChat(project: String, member: SquadronMemberJSON) -> Bool {
        let registry = ChatRegistry.shared
        guard case .tab(let namespace) = GuardNavigation.destination(
            chatAddress: member.chat_address, sessionID: member.session_id,
            inProcess: member.in_process == true, lanes: registry.guardLanes()) else { return false }
        if AdmiralTab.isTab(namespace: namespace) {
            model.pendingWindowCommand = AdmiralTab.windowCommand
            return true
        }
        let pane = ChatTabStore.currentOwner(of: namespace) ?? ChatRegistry.basePaneKey(namespace)
        let tabs = ChatTabStore.state(for: pane)
        guard let tab = tabs.ids.first(where: { ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: pane) == namespace }) else { return false }
        ChatTabStore.select(tab, in: pane)
        registry.viewState(project: project, key: namespace).tab = .chat
        model.navigate(to: project, reason: "opened from the squadron")
        return true
    }

    private func runCLI(_ args: [String], success: String) async {
        let squadronStop = args.prefix(2).elementsEqual(["squadron", "stop"])
        let command = squadronStop ? args + ["--json"] : args
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, command, timeout: 60)
        await MainActor.run {
            if r.ok, squadronStop {
                if let lines = SquadronStopReceipt.lines(r.output) {
                    stopReport = StopReport(lines: lines)
                } else {
                    model.flash("The stop request returned unreadable results.")
                }
            } else if r.ok {
                model.flash(success)
            } else {
                let why = r.combined.trimmingCharacters(in: .whitespacesAndNewlines)
                model.flash("commandem \(args.prefix(2).joined(separator: " ")) failed: \(String(why.prefix(160)))")
            }
            onChanged()
        }
    }
}

extension View {
    func bridgeActions(model: CommandemModel, paneHost: WorkPaneHost?, context: BridgeActionContext,
                       local: @escaping (URL) -> Bool = { _ in false },
                       onChanged: @escaping () -> Void = {}) -> some View {
        modifier(BridgeActionHost(model: model, paneHost: paneHost, context: context, local: local, onChanged: onChanged))
    }
}

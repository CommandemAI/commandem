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
    case debrief(String)
    case handoff(WorkPaneHandoff)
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
    /// Pull request ids (`Project#12`): Diff on one of these opens Peer review.
    var pullRequestIDs: Set<String> = []
    var stopWithoutAsking = false
}

enum BridgeActionMap {
    static let fixUnavailable = "Fix with an agent is not available yet. Open All signals to see the check."

    static func effect(verb: BridgeAction.Verb, id: String, context: BridgeActionContext) -> BridgeEffect {
        switch verb {
        case .open, .nudge:
            return .selectProject(id)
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
        case .allow, .deny:
            // A tool decision needs the approval record the Inbox holds.
            return .handoff(.approvals)
        case .stop:
            return .cli(["kill", "--run", id], success: "Run stopped")
        case .retry:
            return .cli(["retry", "--run", id, "--json"], success: "Retry queued")
        case .runCheck, .checkNow, .showError, .goTo:
            return .handoff(.pane(.monitor))
        case .fix:
            return .flash(fixUnavailable)
        case .diff, .merge, .reject:
            return .handoff(.pane(context.pullRequestIDs.contains(id) ? .reviews : .branchReview))
        case .stopMember:
            let parts = id.split(separator: "/", maxSplits: 1).map(String.init)
            guard parts.count == 2, let project = context.squadronProjects[parts[0]] else {
                return .flash("That squadron is no longer listed.")
            }
            return .cli(SquadronStopCommand.member(project: project, squadron: parts[0], member: parts[1]),
                        success: "Stop sent")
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

    func body(content: Content) -> some View {
        content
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
    }

    private func perform(verb: BridgeAction.Verb, id: String) {
        let effect = BridgeActionMap.effect(verb: verb, id: id, context: context)
        let needsAsk = [BridgeAction.Verb.approve, .stop, .taskOnly, .reviewedMatrix].contains(verb)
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
        case .debrief(let id):
            debriefRunID = id
        case .handoff(let h):
            if let paneHost { paneHost.handoff(h) }
        case .flash(let message):
            model.flash(message)
        case .stopSquadron(let project, let squadron, let confirm):
            if confirm {
                pending = BridgePendingAction(
                    title: "Stop every member of this squadron?", confirmLabel: "Stop all members",
                    destructive: true, offersAlways: true,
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

    private func runCLI(_ args: [String], success: String) async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args, timeout: 60)
        await MainActor.run {
            if r.ok {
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

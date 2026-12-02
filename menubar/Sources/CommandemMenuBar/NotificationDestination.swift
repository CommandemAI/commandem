import Foundation

/// Where clicking a native notification goes (loop work unit 2, B1).
///
/// Trigger: only `destination == "approval"` was ever carried in a native
/// notification's userInfo, so every other kind just activated the app. This
/// type is the one place that maps a notification kind to the item it is
/// about. It is pure (strings in, a `Route` out) so the table is unit-tested
/// and the app-side applier stays a thin switch.
///
/// A kind with no item to open says so (`Route.none`) instead of inventing a
/// destination: clicking still activates the app, nothing more.
enum NotificationDestination {
    // Wire values stored in the notification's userInfo["destination"].
    static let approval = "approval"
    static let run = "run"
    static let project = "project"
    static let projectDiff = "project-diff"
    static let projectBoard = "project-board"
    static let projectRoadmap = "project-roadmap"
    static let projectChat = "project-chat"
    static let inbox = "inbox"
    static let notifications = "notifications"
    static let reviews = "reviews"
    static let deployFailed = "deploy-failed"

    // MARK: - Finished-run seam

    /// THE SEAM for the finished-run destination. A finished run now opens its
    /// Debrief page (unit 7); `.runReport` (Run Reports filtered to the run) stays
    /// as a route for other callers.
    /// Run Reports, not the inbox, because a non-worktree run never appears in
    /// the inbox (`inbox.go` leaves it out on purpose).
    static func finishedRunRoute(runID: String) -> Route {
        runID.isEmpty ? .none : .debrief(runID: runID)
    }

    /// SEAM for a failed deploy's click target. Today: the project (its
    /// deploy history is reached from there). When the Control pane lands,
    /// return its route here and nothing else changes.
    static func failedDeployRoute(project: String) -> Route {
        project.isEmpty ? .none : .project(project)
    }

    // MARK: - Route

    enum Route: Equatable {
        case approval(reference: String, project: String)
        case runReport(runID: String)
        case debrief(runID: String)
        case project(String)
        case projectTab(String, Tab)
        case windowCommand(String)
        /// No item exists for this notification. Click only activates the app.
        case none

        enum Tab: String, Equatable { case diff, board, roadmap, chat }
    }

    /// Decode a click's userInfo values into a route. An unknown or malformed
    /// destination is `.none`, never a guess.
    static func route(destination: String?, reference: String?, project: String?) -> Route {
        let ref = reference ?? ""
        let proj = project ?? ""
        switch destination {
        case approval: return .approval(reference: ref, project: proj)
        case run: return finishedRunRoute(runID: ref)
        case self.project: return proj.isEmpty ? .none : .project(proj)
        case projectDiff: return proj.isEmpty ? .none : .projectTab(proj, .diff)
        case projectBoard: return proj.isEmpty ? .none : .projectTab(proj, .board)
        case projectRoadmap: return proj.isEmpty ? .none : .projectTab(proj, .roadmap)
        case projectChat: return proj.isEmpty ? .none : .projectTab(proj, .chat)
        case deployFailed: return failedDeployRoute(project: proj)
        case inbox: return .windowCommand("inbox")
        case notifications: return .windowCommand("notifications")
        case reviews: return .windowCommand("reviews")
        default: return .none
        }
    }

    /// What a feed-delivered notification (`NotificationCenterStore.
    /// deliverNewNativeItems`) should carry for its click. Mirrors what the
    /// same row's primary button does in the Notifications pane.
    static func destination(for item: NotifItem) -> (destination: String, reference: String?)? {
        let hasProject = !item.project.isEmpty
        if item.inboxBlock == .recovery { return (inbox, nil) }
        if item.inboxBlock == .run { return hasProject ? (project, nil) : nil }
        switch item.kind {
        case .approval: return (approval, item.ref)
        // A plan lives in the inbox tab (its row carries "Approve run"); the
        // inbox has no select-by-id, so this opens the tab, not the row.
        case .plan: return (inbox, nil)
        case .fleet, .reminder, .ownerStep: return hasProject ? (project, nil) : nil
        case .attention: return hasProject ? (project, nil) : nil
        case .review: return (reviews, nil)
        case .killed: return hasProject ? (projectDiff, nil) : nil
        // run items are delivered by ProgressWatch with their run id; an inbox
        // run row (worktree run) opens its change card like the pane does.
        case .run: return hasProject ? (projectDiff, nil) : nil
        case .message: return hasProject ? (projectBoard, nil) : nil
        case .conflict: return hasProject ? (projectRoadmap, nil) : (notifications, nil)
        // These rows carry their own action buttons (Relaunch, Allow here,
        // Sync now) in the Notifications pane; there is no project item.
        case .update, .directiveSync: return (notifications, nil)
        // A blocked command was refused in that project's chat; the click goes
        // there. The reference carries the allow pattern for the action button.
        case .blocked:
            return hasProject ? (projectChat, item.pattern) : (notifications, nil)
        case .deployFailed: return hasProject ? (deployFailed, nil) : nil
        case .system: return nil
        }
    }
}

/// Applies a route to the live model. Everything funnels through
/// `model.pendingWindowCommand` (the window's existing one-shot dispatch) or
/// `model.navigate`, so CommandemWindow.body gains no modifier.
@MainActor
enum NotificationRouteApplier {
    static func apply(_ route: NotificationDestination.Route, model: CommandemModel?) {
        guard let model else { return }
        switch route {
        case .debrief(let runID):
            // Invalid ids are refused inside openDebrief (an id reaches argv).
            model.openDebrief(runID: runID)
        case .runReport(let runID):
            model.pendingReceiptsRunID = runID
            model.pendingWindowCommand = "receipts"
        case .project(let name):
            guard model.projects.contains(where: { $0.name == name }) else {
                model.flash("That project is no longer registered.")
                return
            }
            model.navigate(to: name, reason: "opened from a notification")
        case .projectTab(let name, let tab):
            // A stale project must not stay pending (it would hijack a later
            // registration of the same name) nor grow a view state for nothing.
            guard model.projects.contains(where: { $0.name == name }) else {
                model.flash("That project is no longer registered.")
                return
            }
            let state = ChatRegistry.shared.viewState(for: name)
            switch tab {
            case .diff: state.tab = .diff
            case .board: state.tab = .board
            case .roadmap: state.tab = .roadmap
            case .chat: state.tab = .chat
            }
            model.navigate(to: name, reason: "opened from a notification")
        case .windowCommand(let command):
            model.queueWindowCommand(command, because: "notification")
        case .approval, .none:
            break // approvals use the rechecked path in CommandemApp
        }
    }
}

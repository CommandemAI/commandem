import Foundation

/// "Open in Terminal" hands a chat tab's session to the owner's terminal. The app's own chat
/// process would keep writing the same session, so the tab is paused first (its process stops)
/// and shows "Continuing in Terminal" until the owner chooses Resume, which restarts the
/// process resuming the same session id. Pure decisions live here; the shells only render.
enum ChatTerminalHandoff {
    static let title = "Continuing in Terminal"

    /// Project name to working folder, mirrored from the model's project list so the tab
    /// chip can resolve its folder without a subprocess or a pass through the view tree.
    nonisolated(unsafe) static var folders: [String: String] = [:]

    enum PauseDecision: Equatable {
        /// Stop the app's process and remember this session for Resume.
        case pause(session: String)
        /// Nothing of the app's is using the session: just open Terminal.
        case openOnly
        /// Do not open Terminal: it would fight the app's live process. The text says why.
        case refuse(String)
    }

    static func pauseDecision(agent: String, session: String?, running: Bool, busy: Bool,
                              ephemeral: Bool, alreadyPaused: Bool) -> PauseDecision {
        if alreadyPaused || !running { return .openOnly }
        if agent != "claude" {
            return .refuse("Only Claude tabs can continue in Terminal. Opening it would let two processes edit one session.")
        }
        if ephemeral {
            return .refuse("This tab does not keep its session, so it cannot continue in Terminal.")
        }
        guard let session, !session.isEmpty else {
            return .refuse("This tab has no session yet. Send a message first, then open it in Terminal.")
        }
        if busy {
            return .refuse("Wait for the current reply to finish, then open this tab in Terminal.")
        }
        return .pause(session: session)
    }

    /// The command that continues the session in a terminal.
    static func resumeCommand(session: String) -> String { "claude --resume \(session)" }

    static func message(session: String) -> String {
        "This tab is paused so the app and Terminal do not edit one session. In Terminal run "
            + "\(resumeCommand(session: session)). Resume here when you are done there."
    }
}

extension CommandemChat {
    /// Pauses this chat for a Terminal handoff. True when Terminal may open now.
    @MainActor @discardableResult
    func beginTerminalHandoff() -> Bool {
        let decision = ChatTerminalHandoff.pauseDecision(
            agent: lastStartedAgent ?? "claude", session: sessionID, running: isRunning, busy: busy,
            ephemeral: startArgsForRestart?.privacyMode.usesEphemeralRetention ?? false,
            alreadyPaused: terminalHandoffSession != nil)
        switch decision {
        case .refuse(let reason):
            notice = reason
            return false
        case .openOnly:
            return true
        case .pause(let session):
            terminalHandoffSession = session
            stop()
            return true
        }
    }

    /// Reattaches by restarting the process on the same settings, resuming the paused session.
    @MainActor
    func resumeFromTerminal() {
        guard let session = terminalHandoffSession, let args = startArgsForRestart else { return }
        terminalHandoffSession = nil
        start(commandemPath: args.commandemPath, project: args.project, mode: args.mode,
              resume: session, model: args.model, effort: args.effort, agent: args.agent,
              account: args.account, workbench: args.workbench,
              privacyMode: args.privacyMode)
    }
}

extension ChatTerminalHandoff {
    /// The tab menu's action: pause the tab's chat, then open Terminal at its folder.
    @MainActor
    static func openInTerminal(project: String, namespace: String, folder: URL) {
        if let chat = ChatRegistry.shared.existingChat(project: project, key: namespace),
           !chat.beginTerminalHandoff() { return }
        ChatTabContextMenu.openInTerminal(folder: folder)
    }
}

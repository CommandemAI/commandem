#if DEBUG
import Foundation

/// Chat-lane actions for the your-day hook (F5 history). Registered from
/// YourDayHook.registerBuiltins; inert unless the hook itself is enabled.
@MainActor
enum YourDayChatHook {
    static func register() {
        // reloadHistory {project, tab?, agent?, resume?}: stop the tab's chat and start it
        // again resuming the same session, the way reopening a saved chat does. `resume`
        // names the session when the chat has none yet (a seeded past session).
        YourDayHook.register("reloadHistory") { params, model in
            guard let p = params["project"] as? String else { return .fail("project required") }
            let agent = params["agent"] as? String ?? "claude"
            let tab = params["tab"] as? Int ?? 0
            let key = tab == 0 ? ChatRegistry.storageKey(for: p)
                : ChatRegistry.chatTabKey(paneKey: ChatRegistry.storageKey(for: p), tab: tab)
            let chat = ChatRegistry.shared.chat(project: p, key: key, agent: agent)
            let resume = (params["resume"] as? String) ?? chat.sessionID
            if chat.isRunning { chat.stop() }
            chat.start(commandemPath: model.commandemPath, project: p, mode: params["mode"] as? String ?? "default",
                       resume: resume, agent: agent)
            let deadline = Date().addingTimeInterval(30)
            while !(chat.isRunning && !chat.loading), Date() < deadline { try? await Task.sleep(nanoseconds: 100_000_000) }
            guard chat.isRunning, !chat.loading else { return .fail("chat did not finish loading: \(chat.lastError ?? "no error")") }
            return YourDayHook.Outcome(ok: true, detail: "reloaded", data: ["session": chat.sessionID ?? "", "messageCount": chat.messages.count])
        }
    }
}
#endif

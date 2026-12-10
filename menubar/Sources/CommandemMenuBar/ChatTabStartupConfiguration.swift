import Foundation

/// Shared requested settings and central guarded start for automatic tab starts.
@MainActor
struct ChatTabStartupConfiguration {
    let project: String
    let key: String
    let agent: String
    let path: String
    let mode: String
    let model: String
    let effort: String
    let account: String
    let resume: String?
    let workbench: Bool
    let privacy: PrivacyMode
    let autonomy: String
    let elevated: Bool
    let override: Bool
    let reload: Int
    let pick: [String]

    // A provider's accepted session can legitimately update live-session
    // preferences. Pin the owner's selection/settings, not that derived SID.
    var selectionSettings: [Data] {
        ([project, key, agent, path, mode, model, effort, account, privacy.rawValue,
          autonomy, String(workbench), String(elevated), String(override), String(reload)] + pick)
            .map { Data($0.utf8) }
    }
    var settings: [Data] { selectionSettings + [Data((resume ?? "").utf8)] }
    func start(_ chat: CommandemChat, exactResume: String? = nil, expectedGeneration: Int,
               permitImplicitLatest: Bool = true, resumeInterrupted: Bool = false) {
        let requested = exactResume ?? resume
        let session = !permitImplicitLatest && requested == "@latest" ? nil : requested
        chat.controlKey = controlKey(checkScopeID: chat.checkScopeID)
        chat.start(commandemPath: path, project: project, mode: mode, resume: session,
            model: model, effort: effort, agent: agent, account: account, workbench: workbench,
            privacyMode: privacy, expectedGeneration: expectedGeneration,
            allowResumeContinuation: resumeInterrupted, requireExactResume: true)
        if chat.generation == expectedGeneration &+ 1 {
            chat.controlKey = controlKey(checkScopeID: chat.checkScopeID)
        }
    }

    func controlKey(checkScopeID: String?) -> String {
        CommandemChat.paneControlKey(project: project, resume: checkScopeID == nil ? resume : nil,
            mode: mode, agent: agent, autonomy: autonomy, allowElevated: elevated,
            allowOverride: override, workbench: workbench, account: account,
            privacyMode: privacy, namespace: key, checkScopeID: checkScopeID, reloadNonce: reload)
    }

    /// `accountOverride` names the account a journaled conversation lives on when it differs from the current
    /// preference (relaunch recovery reattaches there); nil reads the preference as every start path does.
    static func read(_ tab: OpenChatTabMount, accountOverride: String? = nil) -> ChatTabStartupConfiguration? {
        guard let path = tab.commandemPath, !path.isEmpty,
              let state = ChatRegistry.shared.existingViewState(key: tab.preferenceKey),
              Data(state.project.utf8) == Data(tab.project.utf8),
              Data(state.prefKey.utf8) == Data(tab.preferenceKey.utf8),
              Data(state.chatAgent.utf8) == Data(tab.agent.utf8),
              ChatAgentPrefs.all.contains(tab.agent) else { return nil }
        let privacy = PrivacyModePrefs.effective(project: tab.project, paneKey: tab.preferenceKey)
        guard !privacy.usesEphemeralRetention else { return nil }
        let account = AgentAccountPrefs.supports(tab.agent)
            ? (accountOverride ?? AgentAccountPrefs.account(agent: tab.agent, for: tab.project, preferenceKey: tab.preferenceKey))
            : "default"
        // An unloaded catalog is unknown, not an invented missing profile.
        // Actual account/auth/quota refusal still prevents provider readiness.
        if AgentAccountProfiles.isLoaded(tab.agent),
           !AgentAccountProfiles.accounts(for: tab.agent).contains(where: { $0.name == account }) { return nil }
        let sessionKey = AgentAccountPrefs.sessionPreferenceKey(tab.preferenceKey,
            agent: tab.agent, account: account)
        let pick: [String]
        switch state.chatPick {
        case .auto: pick = ["auto"]
        case .fresh: pick = ["fresh"]
        case .resume(let id): pick = ["resume", id]
        case .providerResume(let owner, let id): pick = ["providerResume", owner, id]
        }
        return ChatTabStartupConfiguration(project: tab.project, key: tab.preferenceKey, agent: tab.agent,
            path: path, mode: state.chatMode, model: state.chatModel, effort: state.chatEffort,
            account: account, resume: CommandemChat.resumeID(agent: tab.agent, pick: state.chatPick,
                project: tab.project, preferenceKey: sessionKey), workbench: state.chatWorkbench,
            privacy: privacy,
            autonomy: ChatAutonomyPrefs.effective(agent: tab.agent, defaults: TestPrefsOverride.defaults),
            elevated: TestPrefsOverride.defaults.bool(forKey: "commandem.chatAllowElevated"),
            override: TestPrefsOverride.defaults.bool(forKey: "commandem.chatAllowOverride"),
            reload: state.chatReloadNonce, pick: pick)
    }
}

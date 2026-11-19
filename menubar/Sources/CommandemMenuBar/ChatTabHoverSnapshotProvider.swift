import Foundation

/// Imperative, hover-only capture. No View body observes these chat fields.
/// Quota reads use the existing coalesced readers after dwell, never a refresh
/// command/provider turn. No process or cache is consulted for nil-path fixtures.
@MainActor
enum ChatTabHoverSnapshotProvider {
    static let messageInspectionLimit = 2000

    /// Immutable admission context for asynchronous quota reads. A stable tab
    /// id alone does not identify the account/session still displayed there.
    struct RequestIdentity: Equatable {
        let project: String
        let namespace: String
        let agent: String
        let configuredModel: String
        let effort: String
        let account: String
        let sessionID: String?
        let chatIdentity: ObjectIdentifier?
        let requestedMode: String?
        private let projectBytes: Data
        private let namespaceBytes: Data
        private let commandemPathBytes: Data?

        init(project: String, namespace: String, agent: String, configuredModel: String,
             effort: String, account: String, sessionID: String?, chatIdentity: ObjectIdentifier?,
             requestedMode: String? = nil, commandemPath: String? = nil) {
            self.project = project
            self.namespace = namespace
            self.agent = agent
            self.configuredModel = configuredModel
            self.effort = effort
            self.account = account
            self.sessionID = sessionID
            self.chatIdentity = chatIdentity
            self.requestedMode = requestedMode
            self.projectBytes = Data(project.utf8)
            self.namespaceBytes = Data(namespace.utf8)
            self.commandemPathBytes = commandemPath.map { Data($0.utf8) }
        }
    }

    static func load(project: String, agent: String, configuredModel: String,
                     effort: String, account: String, chat: CommandemChat?,
                     commandemPath: String?, requestedMode: String? = nil,
                     namespace: String? = nil) async -> ChatTabHoverSnapshot? {
        async let names: ChatTabNameLookup = {
            guard let namespace else { return .unavailable }
            return await ChatTabNameReader.shared.lookup(commandemPath: commandemPath,
                project: project, preferenceKey: namespace)
        }()
        var usage: CommandemUsage.Report?
        var quota: CodexQuotaReport?
        if commandemPath != nil {
            if agent == "claude" {
                usage = await CommandemUsage.fetch(commandemPath: commandemPath, account: account)
            } else if agent == "codex" {
                quota = await CodexQuotaReader.shared.fetch(path: commandemPath, account: account)
            }
        }
        let permanentNames = await names
        guard !Task.isCancelled else { return nil }
        return capture(project: project, agent: agent, configuredModel: configuredModel,
                       effort: effort, account: account, chat: chat,
                       claudeUsage: usage, codexQuota: quota, requestedMode: requestedMode,
                       permanentNames: permanentNames)
    }

    static func capture(project: String, agent: String, configuredModel: String,
                        effort: String, account: String, chat: CommandemChat?,
                        claudeUsage: CommandemUsage.Report? = nil,
                        codexQuota: CodexQuotaReport? = nil, now: Date = Date(),
                        requestedMode: String? = nil,
                        permanentNames: ChatTabNameLookup? = nil) -> ChatTabHoverSnapshot {
        let reported = chat?.sessionModel.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let details = chat.map { ChatHeaderTelemetry.sessionDetails(for: $0) }
        let windows = agent == "claude"
            ? ClaudeQuotaPresentation.windows(usage: claudeUsage, rateLimit: chat?.rateLimit) : []
        let weekly = ComposerWeeklyQuotaPresentation.select(agent: agent, claudeWindows: windows,
            codexWindows: codexQuota?.presentationWindows(now: now) ?? [], hasCodexReport: codexQuota != nil)
        // Inspect only the loaded tail, once per admitted hover. Never imply
        // this is the provider's complete historical turn count.
        let tail = chat?.messages.suffix(messageInspectionLimit)
        let turns = tail.map { $0.lazy.filter { $0.role == "user" }.count }
        let limited = (chat?.messages.count ?? 0) > messageInspectionLimit
        let lastMessage = tail?.last?.timestamp
        let activity = [lastMessage, chat?.turnStartedAt].compactMap { $0 }.max()
        let approvals = chat.map { ($0.pendingConfirm == nil ? 0 : 1) + ($0.pendingPlan == nil ? 0 : 1) }
        return ChatTabHoverSnapshot(
            project: project, agentLabel: ChatAgentPrefs.label(agent),
            modelLabel: ChatTabStrip.modelCaption(agent: agent, configured: configuredModel, reported: reported),
            resolvedModelID: reported.isEmpty ? nil : reported,
            effortLabel: effort == "default" ? "Provider default effort" : ChatEffortPrefs.label(effort),
            account: account == "default" || account.isEmpty ? nil : account,
            stateLabel: details?.state ?? "Session not loaded",
            lastActivity: activity,
            contextDetail: details.flatMap { $0.meter.contextWindow > 0 ? $0.contextText : nil },
            turnCount: turns, turnCountIsLowerBound: limited,
            pendingApprovals: approvals, weeklyQuota: weekly, requestedMode: requestedMode,
            permanentNames: permanentNames,
            modelNote: agent == "local" ? localModelNote(configured: configuredModel, reported: reported) : nil)
    }

    private static func localModelNote(configured: String, reported: String) -> String? {
        let identity = LocalModelTabCache.shared.identity(configured: configured, reported: reported)
        guard identity.model != nil, !identity.confirmed else { return nil }
        return "Model: " + LocalModelTabIdentity.unconfirmedNote
    }
}

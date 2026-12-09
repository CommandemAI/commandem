import Darwin
import Foundation

/// The deep link carries a request ID only. Requests live in a private
/// support store outside the chat sandbox's writable stores.
@MainActor
enum CLIChatOpenRoute {
    private struct Request: Decodable {
        let project: String
        let agent: String
        let account: String
        let model: String
        let title: String
        let prompt: String
        let send: Bool
        let expires_at: Int64
    }

    static func requestID(_ url: URL) -> String? {
        guard let value = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems?.first?.value,
              value.range(of: #"^request-[0-9]{1,10}$"#, options: .regularExpression) != nil,
              url.absoluteString == "commandem://chat/new?request=" + value else { return nil }
        return value
    }

    static func handle(_ url: URL, model: CommandemModel) -> Bool {
        guard url.scheme == "commandem", url.host == "chat", url.path == "/new" else { return false }
        guard let id = requestID(url) else { return true }
        let store = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/Application Support/commandem/chat-open-requests")
        let dir = store.appendingPathComponent(id)
        let source = dir.appendingPathComponent("request.json")
        let claimed = dir.appendingPathComponent("claimed.json")
        let fm = FileManager.default
        guard privateItem(store, type: .typeDirectory, mode: 0o700),
              privateItem(dir, type: .typeDirectory, mode: 0o700),
              privateItem(source, type: .typeRegular, mode: 0o600),
              (try? fm.moveItem(at: source, to: claimed)) != nil else { return true }
        defer { try? fm.removeItem(at: claimed) }
        guard let file = try? FileHandle(forReadingFrom: claimed) else { return true }
        defer { try? file.close() }
        guard let data = try? file.read(upToCount: 400_001), data.count <= 400_000,
              let request = try? JSONDecoder().decode(Request.self, from: data),
              request.expires_at > Int64(Date().timeIntervalSince1970),
              request.expires_at <= Int64(Date().timeIntervalSince1970) + 20,
              model.projects.contains(where: { $0.name == request.project }),
              ChatAgentPrefs.all.contains(request.agent),
              AgentAccountProfiles.supports(request.agent), !request.account.isEmpty,
              !request.send || !request.prompt.isEmpty else {
            model.flash("Couldn't open the requested chat.")
            return true
        }

        let project = request.project
        let pane = ChatRegistry.shared.viewState(for: project).prefKey
        let tab = ChatTabStore.addTab(to: pane)
        let key = ChatTabStore.resolvedNamespace(forLocalID: tab.selected, inPane: pane)
        ChatAgentPrefs.setAgent(request.agent, for: key)
        AgentAccountProfiles.set(request.account, agent: request.agent, for: project, preferenceKey: key)
        if !request.model.isEmpty {
            ChatModelPrefs.setModel(request.model, for: project, agent: request.agent, preferenceKey: key)
        }
        if !request.title.isEmpty { ChatTabCaptionPrefs.set(request.title, for: key) }
        let privacy = PrivacyModePrefs.effective(project: project, paneKey: key)
        if !request.send, !privacy.usesEphemeralRetention {
            ChatDraftPrefs.setDraft(request.prompt, for: key)
        }
        let chat = ChatRegistry.shared.chat(project: project, key: key, agent: request.agent)
        chat.start(commandemPath: model.commandemPath, project: project,
                   mode: ChatModePrefs.mode(for: project, agent: request.agent, preferenceKey: key),
                   resume: nil, model: request.model, agent: request.agent, account: request.account,
                   privacyMode: privacy)
        chat.notice = "Opened from Terminal with account \(request.account)."
        if !request.send, privacy.usesEphemeralRetention, !request.prompt.isEmpty {
            chat.pendingDraft = request.prompt
        }
        ChatTabRouting.open(project: project, preferenceKey: key, model: model)
        try? Data(key.utf8).write(to: dir.appendingPathComponent("tab"), options: .atomic)
        if request.send {
            Task { @MainActor [weak chat] in
                while Int64(Date().timeIntervalSince1970) < request.expires_at, let chat {
                    if chat.connected && !chat.loading {
                        chat.notice = "Sending a Terminal operator note as the first turn on account \(request.account)."
                        chat.sendNamedAnnounce(request.prompt) { accepted in
                            if accepted {
                                chat.notice = "Terminal operator note sent on account \(request.account)."
                            } else {
                                chat.notice = "The Terminal operator note could not be sent."
                                chat.pendingDraft = request.prompt
                            }
                        }
                        return
                    }
                    try? await Task.sleep(nanoseconds: 100_000_000)
                }
                chat?.notice = "The Terminal operator note was not sent before the launch deadline."
                chat?.pendingDraft = request.prompt
            }
        }
        return true
    }

    private static func privateItem(_ url: URL, type: FileAttributeType, mode: Int) -> Bool {
        guard let attrs = try? FileManager.default.attributesOfItem(atPath: url.path) else { return false }
        return attrs[.type] as? FileAttributeType == type
            && attrs[.ownerAccountID] as? UInt32 == getuid()
            && attrs[.posixPermissions] as? Int == mode
    }
}

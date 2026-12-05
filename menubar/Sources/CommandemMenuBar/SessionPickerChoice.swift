import SwiftUI

@MainActor
enum SessionPickerOwnership {
    struct Snapshot {
        var owners: [ChatResumeGuard.Lane]
        var admiral: ChatResumeGuard.Lane? = nil

        @MainActor func refusal(for sessionID: String, excluding namespace: String) -> ChatResumeGuard.Refusal? {
            guard !sessionID.isEmpty, sessionID != "@latest", sessionID != "latest" else { return nil }
            if let admiral, admiral.namespace != namespace,
               admiral.sessionID == sessionID || owners.contains(where: {
                   $0.namespace == admiral.namespace && $0.sessionID == sessionID
               }) {
                return .init(sessionID: sessionID, namespace: admiral.namespace, project: admiral.project,
                             tabName: AdmiralBranding.name)
            }
            return ChatResumeGuard.refusal(for: .resume(sessionID), lanes: owners, excluding: namespace)
        }
    }

    static func snapshot(lanes: [ChatResumeGuard.Lane]? = nil) -> Snapshot {
        let owners = lanes ?? ChatRegistry.shared.liveLanes()
        guard let admiral = AdmiralTab.storedNamespace else { return Snapshot(owners: owners) }
        let project = String(admiral.prefix(while: { $0 != "\u{1}" }))
        let agent = ChatAgentPrefs.agent(for: project, preferenceKey: admiral)
        let account = AgentAccountPrefs.supports(agent)
            ? AgentAccountPrefs.account(agent: agent, for: project, preferenceKey: admiral) : "default"
        let key = AgentAccountPrefs.sessionPreferenceKey(admiral, agent: agent, account: account)
        let pick = ChatPickPrefs.initialPick(project: project, prefKey: admiral, sessionPref: key, agent: agent)
        let saved = CommandemChat.resumeID(agent: agent, pick: pick, project: project, preferenceKey: key)
        return Snapshot(owners: owners, admiral: .init(namespace: admiral, project: project, sessionID: saved))
    }

    static func refusal(for sessionID: String, excluding namespace: String,
                        lanes: [ChatResumeGuard.Lane]? = nil) -> ChatResumeGuard.Refusal? {
        snapshot(lanes: lanes).refusal(for: sessionID, excluding: namespace)
    }

    static func go(to refusal: ChatResumeGuard.Refusal, model: CommandemModel) {
        if AdmiralTab.isTab(namespace: refusal.namespace) {
            model.pendingWindowCommand = AdmiralTab.windowCommand
            return
        }
        guard let (pane, id) = ownerTab(for: refusal.namespace) else { return }
        let project = ChatRegistry.projectName(forPaneKey: pane)
        guard ChatTabSelection.select(id, inPane: pane, project: project,
                                      registry: .shared) != .refused else { return }
        ChatRegistry.shared.viewState(project: project, key: pane).tab = .chat
        model.navigate(to: project, reason: "opened the tab holding the conversation")
    }

    static func ownerTab(for namespace: String) -> (pane: String, id: Int)? {
        let pane = ChatTabStore.currentOwner(of: namespace) ?? ChatRegistry.basePaneKey(namespace)
        return ChatTabStore.state(for: pane).ids.first {
            ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: pane) == namespace
        }.map { (pane, $0) }
    }

    static func menuItems(title: String, sessionID: String, excluding namespace: String,
                          checked: Bool = false, go: @escaping (ChatResumeGuard.Refusal) -> Void,
                          select: @escaping () -> Void) -> [DeferredMenu.Item] {
        guard let match = refusal(for: sessionID, excluding: namespace) else {
            return [.init(title: title, checked: checked, action: select)]
        }
        return [
            .init(title: title + " · " + match.pickerReason, disabled: true) {},
            .init(title: "Go to that tab") { go(match) },
        ]
    }
}

extension ChatResumeGuard.Refusal {
    var pickerReason: String { "Open in \(tabName)" }
}

struct SessionPickerChoice<Label: View>: View {
    let refusal: ChatResumeGuard.Refusal?
    let select: () -> Void
    let go: () -> Void
    @ViewBuilder let label: () -> Label

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Button(action: select, label: label)
                .disabled(refusal != nil)
                .opacity(refusal == nil ? 1 : 0.55)
            if let refusal {
                HStack {
                    Text(refusal.pickerReason).foregroundStyle(.secondary)
                    Button("Go to that tab", action: go)
                        .accessibilityLabel("Go to \(refusal.tabName)")
                }
                .font(.caption)
            }
        }
    }
}

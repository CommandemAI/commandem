import Foundation

/// The window-level side of the tab search's "Other projects" section
/// (owner decision 2026-11-26). Everything here reads state the app already
/// holds in memory: the tab store, the chat registry's live chats, the saved
/// per-tab preferences and the persisted last-read times. It runs once when
/// the list opens, on the main thread, with no subprocess and no file read of
/// its own.
@MainActor
enum ChatTabSearchOthers {
    /// Every chat tab of every other project's primary pane. `lastActive` is
    /// the live chat's last stream event when its chat exists, else the
    /// persisted last-read time (ChatLastRead).
    static func candidates(excludingProject current: String, projects: [CommandemProject],
                           registry: ChatRegistry) -> [ChatTabSearch.OtherTab] {
        var out: [ChatTabSearch.OtherTab] = []
        for project in projects where project.name != current {
            let pane = ChatRegistry.storageKey(for: project.name)
            let tabs = ChatTabStore.state(for: pane)
            let ids = tabs.ids.filter { tabs.fileTab($0) == nil }
            guard !ids.isEmpty else { continue }
            func namespace(_ id: Int) -> String { ChatTabStore.resolvedNamespace(forLocalID: id, inPane: pane) }
            func chat(_ id: Int) -> CommandemChat? { registry.existingChat(project: project.name, key: namespace(id)) }
            func agent(_ id: Int) -> String { ChatAgentPrefs.agent(for: project.name, preferenceKey: namespace(id)) }
            let items = ChatTabStrip.items(ids: ids, agent: agent, busy: { chat($0)?.busy ?? false },
                modelLabel: { id in
                    let provider = agent(id)
                    let configured = ChatModelPrefs.model(for: project.name, agent: provider, preferenceKey: namespace(id))
                    let reported = chat(id)?.sessionModel ?? ""
                    return ChatTabStrip.modelCaption(agent: provider, configured: configured, reported: reported)
                },
                label: { id, _ in ChatAgentPrefs.label(agent(id)) },
                name: { ChatTabCaptionPrefs.name(for: namespace($0)) },
                needsYou: { id in
                    guard let c = chat(id) else { return false }
                    return c.pendingConfirm != nil || c.pendingPlan != nil
                },
                failed: { chat($0)?.lastError != nil },
                lastActive: { chat($0)?.lastStreamEventAt ?? ChatLastRead.get(namespace($0)) })
            let avatar = ProjectAvatar(project)
            for item in items {
                out.append(.init(project: project.name, paneKey: pane, tabID: item.id, item: item, avatar: avatar))
            }
        }
        return out
    }

    /// Choosing another project's tab. Same guard order as a click on a strip
    /// tab, applied to both panes involved, then the switch itself:
    /// 1. flush the departing pane's live composer (a refusal stops here, so a
    ///    conflicting draft is never overwritten or lost);
    /// 2. select the tab in its own pane through ChatTabSelection, the entry
    ///    the strip's click also uses (flushes that pane's selected composer
    ///    if it is mounted, creates the target chat, then selects);
    /// 3. switch the window's project and show Chat.
    /// Selecting before the switch means the target pane mounts already on
    /// the right tab, with its chat prepared, instead of flashing another tab.
    /// The steps are injected so tests can watch them without a window.
    static func open(_ row: ChatTabSearch.Row, departingPane: String?, registry: ChatRegistry?,
                     selectProject: (String) -> Void, showChat: (String) -> Void, refused: () -> Void) {
        guard let project = row.project, let pane = row.paneKey, let id = row.tabID else { return }
        if let departingPane, departingPane != pane {
            guard ComposerFlushRegistry.flushSelectedChatTab(inPane: departingPane) else { refused(); return }
        }
        guard ChatTabSelection.select(id, inPane: pane, project: project, registry: registry) != .refused else {
            refused(); return
        }
        selectProject(project)
        showChat(project)
    }
}

/// The one way a pane's tab selection changes from a click or a jump: flush
/// the pane's departing composer, create the target chat before the render
/// that shows it, then store the selection. ProjectDetailView.selectChatTab
/// delegates here, so the strip and the tab search cannot drift apart.
@MainActor
enum ChatTabSelection {
    enum Result: Equatable { case unchanged, selected, refused }

    @discardableResult
    static func select(_ tab: Int, inPane pane: String, project: String, registry: ChatRegistry?) -> Result {
        let tabs = ChatTabStore.state(for: pane)
        guard tabs.ids.contains(tab), tab != tabs.selected else { return .unchanged }
        guard ComposerFlushRegistry.flushSelectedChatTab(inPane: pane) else { return .refused }
        prepare(tab, inPane: pane, project: project, registry: registry)
        ChatTabStore.select(tab, in: pane)
        return .selected
    }

    /// Creates the target tab's chat BEFORE the render that shows it, so a
    /// tab switch keeps ChatPaneView mounted (see ChatTabHost.visibleChat).
    static func prepare(_ tab: Int, inPane pane: String, project: String, registry: ChatRegistry?) {
        guard let registry, ChatTabStore.state(for: pane).fileTab(tab) == nil else { return }
        let ns = ChatTabStore.resolvedNamespace(forLocalID: tab, inPane: pane)
        _ = registry.chat(project: project, key: ns,
                          agent: registry.viewState(project: project, key: ns).chatAgent)
    }
}

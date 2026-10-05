import Foundation
import SwiftUI

/// Configuration only: no prompt, transcript, credential or session identity.
struct SavedChatConfiguration: Codable, Equatable {
    var agent: String
    var account: String
    var model: String
    var effort: String
    var mode: String
    var workbench: Bool

    @MainActor init(state: ProjectViewState) {
        agent = state.chatAgent
        account = AgentAccountPrefs.supports(agent)
            ? AgentAccountPrefs.account(agent: agent, for: state.project,
                                       preferenceKey: state.prefKey) : "default"
        model = state.chatModel
        effort = state.chatEffort
        mode = state.chatMode
        workbench = state.chatWorkbench
    }

    init(agent: String, account: String, model: String, effort: String,
         mode: String, workbench: Bool = false) {
        self.agent = agent; self.account = account; self.model = model
        self.effort = effort; self.mode = mode; self.workbench = workbench
    }

    @MainActor func apply(to state: ProjectViewState) {
        // Account first: provider selection resolves its pane-owned session
        // against that account. Do not copy a source provider's session pick.
        if AgentAccountPrefs.supports(agent) {
            AgentAccountPrefs.set(account, agent: agent, for: state.project,
                                  preferenceKey: state.prefKey)
        }
        state.chatAgent = agent
        state.chatModel = model
        state.chatEffort = effort
        state.chatMode = mode
        state.chatWorkbench = workbench
    }
}

/// One tab after the pane's own chat (Mission 662): a chat tab's
/// configuration, or a file tab. Configuration only, like the pane's chat --
/// a restored chat tab is a fresh conversation with these settings; the old
/// conversation stays in History.
struct SavedChatTab: Codable, Equatable {
    var chat: SavedChatConfiguration?
    var fileProject: String?
    var filePath: String?

    static func chat(_ c: SavedChatConfiguration) -> SavedChatTab { .init(chat: c) }
    static func file(project: String, path: String) -> SavedChatTab {
        .init(chat: nil, fileProject: project, filePath: path)
    }
    var isFile: Bool { fileProject != nil }
}

struct SavedProjectPane: Codable, Equatable {
    var project: String
    var tab: String
    // nil only for migrated pre-Saved-Views compositions, clearly labeled.
    var chat: SavedChatConfiguration?
    /// The pane's tabs after its own chat, in order. nil = a view saved
    /// before chat tabs existed: applying it leaves the pane's tabs alone.
    var extraTabs: [SavedChatTab]? = nil
    /// Index of the selected tab: 0 is the pane's own chat, n is extraTabs[n-1].
    var selectedTab: Int? = nil

    static let maxExtraTabs = 20

    @MainActor init(state: ProjectViewState) {
        project = state.project; tab = state.tab.rawValue
        chat = SavedChatConfiguration(state: state)
        let captured = Self.captureTabs(project: state.project, paneKey: state.prefKey)
        extraTabs = captured.tabs
        selectedTab = captured.selected
    }
    init(project: String, tab: String, chat: SavedChatConfiguration? = nil,
         extraTabs: [SavedChatTab]? = nil, selectedTab: Int? = nil) {
        self.project = project; self.tab = tab; self.chat = chat
        self.extraTabs = extraTabs; self.selectedTab = selectedTab
    }

    var summary: String {
        guard let chat else { return "\(project) · \(tab) · legacy configuration" }
        let tabs = (extraTabs?.isEmpty == false) ? " · \(extraTabs!.count + 1) tabs" : ""
        return "\(project) · \(tab) · \(chat.agent) / \(chat.account) / \(chat.model)\(tabs)"
    }

    /// The pane's open tabs as configuration (never session identity).
    @MainActor static func captureTabs(project: String, paneKey: String)
        -> (tabs: [SavedChatTab], selected: Int) {
        let state = ChatTabStore.state(for: paneKey)
        let tabs: [SavedChatTab] = state.ids.dropFirst().map { id in
            if let f = state.fileTab(id) { return .file(project: f.project, path: f.path) }
            return .chat(SavedChatConfiguration(state: ChatRegistry.shared.viewState(
                project: project, key: ChatRegistry.chatTabKey(paneKey: paneKey, tab: id))))
        }
        return (tabs, state.ids.firstIndex(of: state.selected) ?? 0)
    }

    /// Restores this pane's saved tabs. A manual apply replaces the pane's
    /// tabs (busy chats were already refused by the caller); an AUTOMATIC
    /// project-default apply re-runs on every return to the project, so it
    /// only fills a pane that has just its own chat open and never closes a
    /// tab the user opened since.
    @MainActor func restoreTabs(paneKey: String, automatic: Bool) {
        guard let extraTabs else { return }
        let current = ChatTabStore.state(for: paneKey)
        if automatic && current.ids != [0] { return }
        for id in current.ids.dropFirst() {
            ChatTabStore.closeTab(id, in: paneKey)
            ChatRegistry.shared.closeChatTab(namespace: ChatRegistry.chatTabKey(paneKey: paneKey, tab: id))
        }
        var ids = [0]
        for tab in extraTabs.prefix(Self.maxExtraTabs) {
            if let fp = tab.fileProject, let path = tab.filePath {
                ids.append(ChatTabStore.openFile(project: fp, path: path, in: paneKey).selected)
            } else {
                let id = ChatTabStore.addTab(to: paneKey).selected
                ids.append(id)
                tab.chat?.apply(to: ChatRegistry.shared.viewState(
                    project: project, key: ChatRegistry.chatTabKey(paneKey: paneKey, tab: id)))
            }
        }
        let index = min(max(selectedTab ?? 0, 0), ids.count - 1)
        ChatTabStore.select(ids[index], in: paneKey)
    }
}

struct ProjectSavedView: Codable, Equatable, Identifiable {
    var id: UUID = UUID()
    var name: String
    var primary: SavedProjectPane
    var secondary: SavedProjectPane?
    var secondaryFile: String? // encoded PaneContent.file, never an image URL
    var vertical: Bool
    var fraction: Double
    var followsSelection: Bool

    /// Every agent the view would configure, including its chat tabs', so
    /// each one's accounts are verified before anything is applied.
    var configuredAgents: Set<String> {
        let panes = [primary, secondary].compactMap { $0 }
        return Set(panes.compactMap { $0.chat?.agent }
            + panes.flatMap { ($0.extraTabs ?? []).compactMap { $0.chat?.agent } })
    }

    var isLegacy: Bool {
        primary.chat == nil || (secondary != nil && secondary?.chat == nil)
    }

    /// Pure, fail-closed validation; account catalogs supplied by the caller.
    func validate(projects: Set<String>, agents: Set<String>,
                  accounts: [String: Set<String>], busyPanes: Set<String>) throws {
        guard !name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              name.count <= 80, fraction.isFinite,
              (PaneSplitGeometry.defaultMinFraction...(1 - PaneSplitGeometry.defaultMinFraction)).contains(fraction),
              secondary == nil || secondaryFile == nil else {
            throw SavedViewError.invalid("Invalid Saved View name or split geometry.")
        }
        for (pane, secondary) in [(primary, false)] + (self.secondary.map { [($0, true)] } ?? []) {
            guard projects.contains(pane.project) else {
                throw SavedViewError.invalid("Project \(pane.project) is no longer available.")
            }
            guard ProjectDetailView.Tab(rawValue: pane.tab) != nil else {
                throw SavedViewError.invalid("Unknown tab \(pane.tab); re-save this view.")
            }
            let key = ChatRegistry.storageKey(for: pane.project, secondary: secondary)
            guard !busyPanes.contains(key) else {
                throw SavedViewError.invalid("\(pane.project) has an active turn. Apply the view after it finishes.")
            }
            if let tabs = pane.extraTabs {
                guard tabs.count <= SavedProjectPane.maxExtraTabs,
                      (0...tabs.count).contains(pane.selectedTab ?? 0) else {
                    throw SavedViewError.invalid("Saved chat tabs are invalid; re-save this view.")
                }
                for tab in tabs {
                    if let fp = tab.fileProject {
                        guard projects.contains(fp), let path = tab.filePath, !path.isEmpty,
                              !path.hasPrefix("/"), !path.split(separator: "/").contains("..") else {
                            throw SavedViewError.invalid("A saved file tab is unavailable or invalid.")
                        }
                    } else if let chat = tab.chat {
                        try Self.validate(chat, agents: agents, accounts: accounts)
                    } else {
                        throw SavedViewError.invalid("A saved chat tab is empty; re-save this view.")
                    }
                }
            }
            if let chat = pane.chat {
                guard agents.contains(chat.agent), !chat.model.isEmpty,
                      ChatEffortPrefs.all(for: chat.agent).contains(chat.effort),
                      ChatModePrefs.modes(for: chat.agent).contains(chat.mode) else {
                    throw SavedViewError.invalid("Saved agent/model/mode is unavailable; re-save this view.")
                }
                if AgentAccountPrefs.supports(chat.agent) {
                    guard accounts[chat.agent]?.contains(chat.account) == true else {
                        throw SavedViewError.invalid("Account \(chat.account) for \(chat.agent) is unavailable. No fallback was used.")
                    }
                } else if chat.account != "default" {
                    throw SavedViewError.invalid("\(chat.agent) does not support named accounts.")
                }
            }
        }
        if let secondaryFile {
            guard case .file(let project, let path)? = PaneContent(encoded: secondaryFile),
                  projects.contains(project), !path.isEmpty,
                  !path.hasPrefix("/"), !path.split(separator: "/").contains("..") else {
                throw SavedViewError.invalid("Saved file companion is unavailable or invalid.")
            }
        }
    }
}

extension ProjectSavedView {
    /// The pane chat's rules, applied to a saved chat tab.
    static func validate(_ chat: SavedChatConfiguration, agents: Set<String>,
                         accounts: [String: Set<String>]) throws {
        guard agents.contains(chat.agent), !chat.model.isEmpty,
              ChatEffortPrefs.all(for: chat.agent).contains(chat.effort),
              ChatModePrefs.modes(for: chat.agent).contains(chat.mode) else {
            throw SavedViewError.invalid("Saved agent/model/mode is unavailable; re-save this view.")
        }
        if AgentAccountPrefs.supports(chat.agent) {
            guard accounts[chat.agent]?.contains(chat.account) == true else {
                throw SavedViewError.invalid("Account \(chat.account) for \(chat.agent) is unavailable. No fallback was used.")
            }
        } else if chat.account != "default" {
            throw SavedViewError.invalid("\(chat.agent) does not support named accounts.")
        }
    }
}

enum SavedViewError: LocalizedError {
    case invalid(String)
    var errorDescription: String? {
        switch self { case .invalid(let message): return message }
    }
}

@MainActor
final class ProjectSavedViewsStore: ObservableObject {
    static let shared = ProjectSavedViewsStore()
    static let key = "commandem.projectSavedViews.v1"
    static let legacyKey = "commandem.workspaces"
    struct Document: Codable, Equatable {
        var version = 1
        var views: [ProjectSavedView] = []
        var defaults: [String: UUID] = [:]
    }
    @Published private(set) var document: Document
    @Published private(set) var revision = 0
    let loadError: String?
    private let preferences: UserDefaults

    init(preferences: UserDefaults = .standard) {
        self.preferences = preferences
        if let data = preferences.data(forKey: Self.key) {
            if let decoded = try? JSONDecoder().decode(Document.self, from: data),
               decoded.version == 1, decoded.views.count <= 100,
               Set(decoded.views.map(\.id)).count == decoded.views.count {
                document = decoded; loadError = nil
            } else {
                document = Document()
                loadError = "Saved Views storage is unreadable or newer than this app. It has been preserved; saving is disabled."
            }
        } else if preferences.object(forKey: Self.key) != nil {
            document = Document(); loadError = "Saved Views storage has an unexpected format and was preserved."
        } else {
            document = Document(views: Self.migrateLegacy(
                preferences.dictionary(forKey: Self.legacyKey) as? [String: String] ?? [:]))
            loadError = nil
        }
    }

    func views(for project: String) -> [ProjectSavedView] {
        document.views.filter { $0.primary.project == project }.sorted { $0.name < $1.name }
    }
    func defaultView(for project: String) -> ProjectSavedView? {
        guard let id = document.defaults[project] else { return nil }
        return document.views.first { $0.id == id && $0.primary.project == project }
    }
    func save(_ view: ProjectSavedView) throws {
        var next = document
        var view = view
        view.name = view.name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !view.name.isEmpty, view.name.count <= 80 else {
            throw SavedViewError.invalid("Use a Saved View name of 1–80 characters.")
        }
        if let index = next.views.firstIndex(where: { $0.primary.project == view.primary.project && $0.name == view.name }) {
            view.id = next.views[index].id // preserve an assigned default
            next.views[index] = view
        } else {
            guard next.views.count < 100 else { throw SavedViewError.invalid("Saved Views limit reached (100). Delete an unused view first.") }
            next.views.append(view)
        }
        try persist(next)
    }
    func setDefault(_ view: ProjectSavedView?, for project: String) throws {
        var next = document
        if let view {
            guard view.primary.project == project, !view.isLegacy,
                  next.views.contains(where: { $0.id == view.id }) else {
                throw SavedViewError.invalid("Re-save the complete view before making it this project's default.")
            }
            next.defaults[project] = view.id
        } else { next.defaults.removeValue(forKey: project) }
        try persist(next)
    }
    func delete(_ id: UUID) throws {
        var next = document
        next.views.removeAll { $0.id == id }
        next.defaults = next.defaults.filter { $0.value != id }
        try persist(next)
    }
    private func persist(_ next: Document) throws {
        guard loadError == nil else { throw SavedViewError.invalid(loadError!) }
        let encoder = JSONEncoder(); encoder.outputFormatting = [.sortedKeys]
        preferences.set(try encoder.encode(next), forKey: Self.key)
        document = next
        revision &+= 1
    }

    /// The old secondary encoding itself contains the delimiter. Parse the
    /// LAST field as the axis and rejoin the middle, not parts[2]/parts[3].
    static func migrateLegacy(_ records: [String: String]) -> [ProjectSavedView] {
        records.keys.sorted().compactMap { name in
            let parts = records[name]!.components(separatedBy: "\u{1}")
            guard parts.count >= 4, !parts[0].isEmpty,
                  ProjectDetailView.Tab(rawValue: parts[1]) != nil,
                  let axis = parts.last, axis == "v" || axis == "h" else { return nil }
            let encoded = parts[2..<(parts.count - 1)].joined(separator: "\u{1}")
            let content = encoded.isEmpty ? nil : PaneContent(encoded: encoded)
            guard encoded.isEmpty || content != nil else { return nil }
            var view = ProjectSavedView(name: name,
                primary: .init(project: parts[0], tab: parts[1]),
                vertical: axis == "v", fraction: 0.5, followsSelection: false)
            switch content {
            case .project(let project): view.secondary = .init(project: project, tab: ProjectDetailView.Tab.roadmap.rawValue)
            case .file: view.secondaryFile = encoded
            default: break
            }
            return view
        }
    }
}

/// A bounded, dedicated surface rather than another submenu-only preference.
struct ProjectSavedViewsPanel: View {
    let project: String
    let views: [ProjectSavedView]
    let defaultID: UUID?
    let storageError: String?
    let onSave: () -> Void
    let onOpen: (ProjectSavedView) -> Void
    let onDefault: (ProjectSavedView?) -> Void
    let onDelete: (UUID) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Label("Saved Views", systemImage: "rectangle.split.2x1")
                    .font(.headline)
                Spacer()
                Button("Save current view…", action: onSave)
                    .disabled(storageError != nil)
            }
            Text("\(project) · both panes, chat tabs, agents, accounts and models")
                .font(.caption).foregroundStyle(.secondary)
            if let storageError { Text(storageError).foregroundStyle(.red).font(.caption) }
            if views.isEmpty {
                Text("Arrange your panes, then save the view here.")
                    .foregroundStyle(.secondary).padding(.vertical, 12)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 12) {
                        ForEach(views) { view in
                            VStack(alignment: .leading, spacing: 5) {
                                HStack {
                                    Text(view.name).font(.headline).lineLimit(2)
                                    if view.id == defaultID {
                                        Text("Project default").font(.caption).foregroundStyle(.secondary)
                                    }
                                }
                                Text(view.primary.summary).font(.caption).lineLimit(2)
                                if let secondary = view.secondary {
                                    Text(secondary.summary).font(.caption).lineLimit(2)
                                } else if view.secondaryFile != nil {
                                    Text("File companion").font(.caption)
                                }
                                Text(view.isLegacy ? "Legacy layout — re-save to capture configurations"
                                     : (view.secondary != nil || view.secondaryFile != nil)
                                        ? "\(view.vertical ? "Stacked" : "Side by side") · \(Int(view.fraction * 100))% divider"
                                        : "Single pane")
                                    .font(.caption).foregroundStyle(.secondary)
                                HStack {
                                    Button("Open") { onOpen(view) }
                                    Button("Set as project default") { onDefault(view) }
                                        .disabled(view.isLegacy || storageError != nil)
                                    Spacer()
                                    Button("Delete", role: .destructive) { onDelete(view.id) }
                                        .disabled(storageError != nil)
                                }
                            }
                            Divider()
                        }
                    }
                }.frame(maxHeight: 320)
            }
            if defaultID != nil {
                Button("Use ordinary default view") { onDefault(nil) }
                    .disabled(storageError != nil)
            }
        }
        .padding(16).frame(width: 500)
    }
}

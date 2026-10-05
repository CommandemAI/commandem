import Foundation

/// Mission 662: several chat tabs in one pane, modeled on TerminalRegistry's
/// multi-session shape (ordered ids, a selection, new/close/select). A tab is
/// a chat NAMESPACE, the same mechanism the secondary pane already uses to
/// give one project an independent agent, session pick, draft and view state:
/// tab 0 is the pane's own key, exactly as before, and tab N is
/// `<paneKey>\u{1}tab:<N>`. Every preference that already takes a pane key
/// (ProjectViewState, ChatPickPrefs, ChatLiveSessionPrefs, drafts, accounts)
/// therefore becomes per-tab with no per-key audit, and a new tab starts a
/// fresh conversation through ProjectViewState's existing "non-primary
/// namespace starts fresh" fallback.
/// A file opened as a tab beside a pane's chats (Mission 662 follow-up, the
/// owner's VS Code reference: one strip holds conversations and files).
struct ChatFileTab: Codable, Equatable {
    let id: Int
    let project: String
    /// Path relative to `project`'s working directory.
    let path: String
}

struct ChatTabState: Codable, Equatable {
    /// Open tabs in display order. Tab 0, the pane's own conversation, is
    /// always present and always first.
    var ids: [Int] = [0]
    var selected: Int = 0
    /// Ids are never reused, so a closed tab's swept preferences can never
    /// resurface in a later tab that happens to get the same number.
    var next: Int = 1
    /// Tabs that show a file instead of a chat. Optional so tab state written
    /// before file tabs existed still decodes.
    var fileTabs: [ChatFileTab]? = nil

    func fileTab(_ id: Int) -> ChatFileTab? {
        fileTabs?.first { $0.id == id }
    }

    /// Opens `path` as a tab and selects it; a file already open in this
    /// strip is selected instead of duplicated.
    func openingFile(project: String, path: String) -> (state: ChatTabState, id: Int) {
        if let open = fileTabs?.first(where: { $0.project == project && $0.path == path }) {
            return (selecting(open.id), open.id)
        }
        let added = adding()
        var s = added.state
        let id = added.id
        s.fileTabs = (s.fileTabs ?? []) + [ChatFileTab(id: id, project: project, path: path)]
        return (s, id)
    }

    /// Adds a tab after the existing ones and selects it.
    func adding() -> (state: ChatTabState, id: Int) {
        var s = self
        let id = s.next
        s.next += 1
        s.ids.append(id)
        s.selected = id
        return (s, id)
    }

    /// Closes `id`; tab 0 cannot be closed. Selection falls back to the
    /// neighbor that took the closed tab's place, else the new last tab,
    /// matching TerminalRegistry.close.
    func closing(_ id: Int) -> ChatTabState {
        guard id != 0, let idx = ids.firstIndex(of: id) else { return self }
        var s = self
        s.ids.remove(at: idx)
        s.fileTabs?.removeAll { $0.id == id }
        if s.fileTabs?.isEmpty == true { s.fileTabs = nil }
        if s.selected == id {
            s.selected = s.ids.indices.contains(idx) ? s.ids[idx] : (s.ids.last ?? 0)
        }
        return s
    }

    func selecting(_ id: Int) -> ChatTabState {
        guard ids.contains(id) else { return self }
        var s = self
        s.selected = id
        return s
    }

    /// Repairs a decoded value so the invariants above hold even if the
    /// stored JSON was hand-edited or written by a buggy build.
    var normalized: ChatTabState {
        var s = self
        var seen = Set<Int>()
        s.ids = s.ids.filter { $0 >= 0 && seen.insert($0).inserted }
        s.ids.removeAll { $0 == 0 }
        s.ids.insert(0, at: 0)
        if !s.ids.contains(s.selected) { s.selected = 0 }
        s.next = max(s.next, (s.ids.max() ?? 0) + 1)
        let open = Set(s.ids)
        s.fileTabs = s.fileTabs?.filter { open.contains($0.id) && $0.id != 0 }
        if s.fileTabs?.isEmpty == true { s.fileTabs = nil }
        return s
    }
}

/// The observable source of truth for open chat tabs. A view that reads a
/// pane's tabs in its body (through ChatTabStore.state) is invalidated when
/// they change -- including a change made in another window (two windows on
/// one project mirror the same registry-owned chats) or by the live harness
/// -- with no notification-and-revision plumbing to keep in sync.
@MainActor @Observable
final class ChatTabModel {
    static let shared = ChatTabModel()
    fileprivate(set) var states: [String: ChatTabState]
    private init() { states = ChatTabStore.load() }
}

/// Persistence for ChatTabState, one entry per base pane key. Written only on
/// user actions (new, close, select), never on a render or message path, per
/// the @AppStorage doctrine.
@MainActor
enum ChatTabStore {
    static let defaultsKey = "commandem.chatTabs"

    fileprivate static func load() -> [String: ChatTabState] {
        let raw = UserDefaults.standard.string(forKey: defaultsKey) ?? ""
        let decoded = (try? JSONDecoder().decode([String: ChatTabState].self,
                                                 from: Data(raw.utf8))) ?? [:]
        return decoded.mapValues(\.normalized)
    }

    private static func all() -> [String: ChatTabState] { ChatTabModel.shared.states }

    private static func save(_ map: [String: ChatTabState]) {
        // A pane with only its own tab needs no entry.
        let kept = map.filter { $0.value.ids != [0] }
        ChatTabModel.shared.states = kept
        guard let data = try? JSONEncoder().encode(kept),
              let raw = String(data: data, encoding: .utf8) else { return }
        UserDefaults.standard.set(raw, forKey: defaultsKey)
    }

    static func state(for paneKey: String) -> ChatTabState {
        all()[paneKey] ?? ChatTabState()
    }

    @discardableResult
    static func addTab(to paneKey: String) -> ChatTabState {
        var map = all()
        let next = (map[paneKey] ?? ChatTabState()).adding().state
        map[paneKey] = next
        save(map)
        return next
    }

    @discardableResult
    static func openFile(project: String, path: String, in paneKey: String) -> ChatTabState {
        var map = all()
        let next = (map[paneKey] ?? ChatTabState()).openingFile(project: project, path: path).state
        map[paneKey] = next
        save(map)
        return next
    }

    @discardableResult
    static func select(_ id: Int, in paneKey: String) -> ChatTabState {
        var map = all()
        let current = map[paneKey] ?? ChatTabState()
        let next = current.selecting(id)
        guard next != current else { return current }
        map[paneKey] = next
        save(map)
        return next
    }

    /// Closes the tab and sweeps every preference written under its namespace
    /// (session pick, live session id, draft, agent, model, account...), so
    /// nothing from a closed conversation can leak into the pane again. The
    /// conversation itself stays in the provider's history.
    @discardableResult
    static func closeTab(_ id: Int, in paneKey: String) -> ChatTabState {
        var map = all()
        let current = map[paneKey] ?? ChatTabState()
        let next = current.closing(id)
        guard next != current else { return current }
        map[paneKey] = next
        save(map)
        if current.fileTab(id) == nil {
            purgePreferences(namespace: ChatRegistry.chatTabKey(paneKey: paneKey, tab: id))
        }
        return next
    }

    /// Whether `namespace` is still an open chat tab. A pane's own key (tab
    /// 0) is always open. Lets late writers (a draft flushed as the selection
    /// moves off a tab being closed) skip a namespace that was just purged.
    static func isOpen(namespace: String) -> Bool {
        guard let (pane, id) = ChatRegistry.splitChatTabKey(namespace) else { return true }
        return state(for: pane).ids.contains(id)
    }

    static func purgePreferences(namespace: String) {
        let defaults = UserDefaults.standard
        for key in defaults.dictionaryRepresentation().keys
        where ChatTabStore.key(key, belongsTo: namespace) {
            defaults.removeObject(forKey: key)
        }
    }

    /// True when `key` contains `namespace` as a whole tab id, so purging tab
    /// 1 never touches tab 12 ("...tab:1" is a prefix of "...tab:12").
    nonisolated static func key(_ key: String, belongsTo namespace: String) -> Bool {
        var search = key.startIndex..<key.endIndex
        while let hit = key.range(of: namespace, range: search) {
            if hit.upperBound == key.endIndex || !key[hit.upperBound].isNumber { return true }
            search = hit.upperBound..<key.endIndex
        }
        return false
    }

#if DEBUG
    static func resetForTesting() {
        UserDefaults.standard.removeObject(forKey: defaultsKey)
        ChatTabModel.shared.states = [:]
    }
#endif
}

/// What ChatPaneView's state-migration handler watches: the conversation
/// under the persistent pane changes when either the project or the chat
/// namespace (tab) changes.
struct ChatPaneIdentity: Equatable {
    let project: String
    let namespace: String
}

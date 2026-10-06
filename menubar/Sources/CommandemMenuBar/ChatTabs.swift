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

/// Mission 667: a tab moved from another pane keeps its ORIGINAL (home)
/// namespace forever -- the chat's registry entry, provider process and
/// session are keyed off `ChatRegistry.chatTabKey(paneKey: pane, tab: id)`
/// and must never be renamed by a move (the design doc: "never implement
/// movement using close, reopen, rekey, stop, start, or preference
/// migration"). `externalRefs` is the indirection that makes this possible:
/// a destination pane allocates a fresh LOCAL display id for the moved tab,
/// but that id's namespace resolves through the ref to the true home
/// (pane, id), not through the normal `<thisPane>\u{1}tab:<id>` formula.
struct TabRef: Codable, Equatable {
    let pane: String
    let id: Int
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
    /// Local display ids in `ids` that are references to a tab MOVED here
    /// from another pane, keyed by the local id, valued by the true home
    /// (pane, id). Absent entries (including every tab before Mission 667)
    /// use the normal formulaic namespace -- `resolvedNamespace` is the one
    /// place that distinction is resolved, so every other call site stays
    /// unchanged.
    var externalRefs: [Int: TabRef]? = nil

    func fileTab(_ id: Int) -> ChatFileTab? {
        fileTabs?.first { $0.id == id }
    }

    /// The true home (pane, id) for a local display id in THIS pane -- the
    /// id itself when native, or the stored ref when it was moved here.
    func home(of id: Int, pane: String) -> TabRef {
        externalRefs?[id] ?? TabRef(pane: pane, id: id)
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
        s.externalRefs?.removeValue(forKey: id)
        if s.externalRefs?.isEmpty == true { s.externalRefs = nil }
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

    /// Moves `id` to a new position within this SAME pane (no namespace or
    /// ownership change at all -- a cross-pane move is a different
    /// operation, `ChatTabStore.move`). `beforeID` nil appends at the end.
    /// Tab 0 never moves (it is permanently first, per the design doc).
    func reordering(_ id: Int, before beforeID: Int?) -> ChatTabState {
        guard id != 0, let from = ids.firstIndex(of: id) else { return self }
        var s = self
        s.ids.remove(at: from)
        if let beforeID, let to = s.ids.firstIndex(of: beforeID) {
            s.ids.insert(id, at: to)
        } else {
            s.ids.append(id)
        }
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
        s.externalRefs = s.externalRefs?.filter { open.contains($0.key) && $0.key != 0 }
        if s.externalRefs?.isEmpty == true { s.externalRefs = nil }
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
    /// namespace (a tab's true home, formatted) -> the pane CURRENTLY
    /// showing it, present only once that differs from the namespace's own
    /// home pane (i.e. the tab has been moved at least once). Consulted by
    /// `ChatRegistry.basePaneKey` so pane-ownership resolution is correct
    /// for a moved tab everywhere it is already correct for a native one --
    /// the design doc's "resolve current pane ownership separately from the
    /// namespace's historical prefix." Deliberately NOT persisted: it is
    /// rebuilt from each pane's `externalRefs` on load (see `load()`), so
    /// there is exactly one source of truth on disk.
    fileprivate(set) var currentOwner: [String: String] = [:]
    private init() {
        states = ChatTabStore.load()
        currentOwner = ChatTabStore.rebuildOwnership(states)
    }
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

    /// Derives the ownership index from the one thing actually persisted
    /// (each pane's `externalRefs`), so there is never a second source of
    /// truth to drift out of sync -- rebuilt on load and after every
    /// mutation that can change a ref (`move`, `closeTab`).
    fileprivate static func rebuildOwnership(_ map: [String: ChatTabState]) -> [String: String] {
        var owner: [String: String] = [:]
        for (pane, state) in map {
            guard let refs = state.externalRefs else { continue }
            for (_, ref) in refs {
                owner[ChatRegistry.chatTabKey(paneKey: ref.pane, tab: ref.id)] = pane
            }
        }
        return owner
    }

    private static func all() -> [String: ChatTabState] { ChatTabModel.shared.states }

    private static func save(_ map: [String: ChatTabState]) {
        // A pane with only its own tab AND no allocation history needs no
        // entry. Mission 667: `next > 1` after every extra tab has closed or
        // MOVED AWAY still means ids were already handed out -- dropping the
        // entry here would forget that high-water mark (ChatTabState()'s
        // fresh `next` is 1) and the very next addTab/move-back could reissue
        // an id some OTHER pane's externalRefs still points at.
        let kept = map.filter { $0.value.ids != [0] || $0.value.next > 1 }
        ChatTabModel.shared.states = kept
        ChatTabModel.shared.currentOwner = rebuildOwnership(kept)
        guard let data = try? JSONEncoder().encode(kept),
              let raw = String(data: data, encoding: .utf8) else { return }
        UserDefaults.standard.set(raw, forKey: defaultsKey)
    }

    static func state(for paneKey: String) -> ChatTabState {
        all()[paneKey] ?? ChatTabState()
    }

    /// The TRUE (home-formatted) namespace for a local display id in
    /// `paneKey` -- the one thing every chat/session/registry lookup must
    /// use instead of reconstructing a namespace from (pane, id) directly,
    /// because a moved tab's local id no longer identifies its chat on its
    /// own. Native (never-moved) tabs resolve to exactly the same string the
    /// old formula gave, so this is a pure generalization, not a behavior
    /// change for the common case.
    static func resolvedNamespace(forLocalID id: Int, inPane paneKey: String) -> String {
        let home = state(for: paneKey).home(of: id, pane: paneKey)
        return ChatRegistry.chatTabKey(paneKey: home.pane, tab: home.id)
    }

    /// The pane CURRENTLY showing `namespace` (its true home, formatted) --
    /// the formulaic home pane for a never-moved tab, else whichever pane
    /// last adopted it. `ChatRegistry.basePaneKey` is the one place that
    /// needs this; everything else already resolves ownership through it.
    static func currentOwner(of namespace: String) -> String? {
        ChatTabModel.shared.currentOwner[namespace]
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

    /// Closes the tab and sweeps every preference written under its TRUE
    /// namespace (session pick, live session id, draft, agent, model,
    /// account...), so nothing from a closed conversation can leak into the
    /// pane again. The conversation itself stays in the provider's history.
    /// Resolves via `home(of:pane:)` BEFORE mutating -- for a tab moved here
    /// from elsewhere, the local (paneKey, id) pair is not its namespace, and
    /// purging the wrong (formulaic) namespace would both leave the real
    /// conversation's preferences behind AND wrongly purge whatever
    /// (unrelated) namespace that formula happens to name.
    @discardableResult
    static func closeTab(_ id: Int, in paneKey: String) -> ChatTabState {
        var map = all()
        let current = map[paneKey] ?? ChatTabState()
        let home = current.home(of: id, pane: paneKey)
        let next = current.closing(id)
        guard next != current else { return current }
        map[paneKey] = next
        save(map)
        if current.fileTab(id) == nil {
            purgePreferences(namespace: ChatRegistry.chatTabKey(paneKey: home.pane, tab: home.id))
        }
        return next
    }

    /// Reorders `id` within its OWN pane; a no-op if it is not native there
    /// in display position (cross-pane movement is `move`, below).
    @discardableResult
    static func reorder(_ id: Int, in paneKey: String, before beforeID: Int?) -> ChatTabState {
        var map = all()
        let current = map[paneKey] ?? ChatTabState()
        let next = current.reordering(id, before: beforeID)
        guard next != current else { return current }
        map[paneKey] = next
        save(map)
        return next
    }

    /// Moves the tab shown as `sourceID` in `sourcePane` into `destPane`,
    /// before `beforeID` (nil appends). The moved chat's namespace NEVER
    /// changes -- only which pane's strip currently lists it. Refuses (no
    /// state change, returns false) tab 0 (design doc task 4: moving the
    /// permanent first tab needs a replacement/cleanup policy not built in
    /// this slice), a same-pane "move" (that is `reorder`), a source id not
    /// actually open there, or landing the SAME file already open in the
    /// destination (refuses rather than silently duplicating or closing
    /// one, per the design doc).
    @discardableResult
    static func move(_ sourceID: Int, from sourcePane: String,
                     to destPane: String, before beforeID: Int?) -> Bool {
        guard sourceID != 0, sourcePane != destPane else { return false }
        var map = all()
        var source = map[sourcePane] ?? ChatTabState()
        guard let srcIdx = source.ids.firstIndex(of: sourceID) else { return false }
        var dest = map[destPane] ?? ChatTabState()

        let home = source.home(of: sourceID, pane: sourcePane)
        let movedFile = source.fileTab(sourceID)
        if let movedFile, dest.fileTabs?.contains(where: {
            $0.project == movedFile.project && $0.path == movedFile.path
        }) == true {
            return false
        }

        source.ids.remove(at: srcIdx)
        source.externalRefs?.removeValue(forKey: sourceID)
        if source.externalRefs?.isEmpty == true { source.externalRefs = nil }
        source.fileTabs?.removeAll { $0.id == sourceID }
        if source.fileTabs?.isEmpty == true { source.fileTabs = nil }
        if source.selected == sourceID {
            source.selected = source.ids.indices.contains(srcIdx) ? source.ids[srcIdx] : (source.ids.last ?? 0)
        }

        let newID = dest.next
        dest.next += 1
        var refs = dest.externalRefs ?? [:]
        refs[newID] = home
        dest.externalRefs = refs
        if let beforeID, let at = dest.ids.firstIndex(of: beforeID) {
            dest.ids.insert(newID, at: at)
        } else {
            dest.ids.append(newID)
        }
        dest.selected = newID
        if let movedFile {
            dest.fileTabs = (dest.fileTabs ?? []) + [ChatFileTab(id: newID, project: movedFile.project, path: movedFile.path)]
        }

        // Both panes land in ONE save -- the destination's displayed slot
        // and the source's fallback selection become visible together, never
        // as two separate renders with the chat briefly owned by neither
        // (the design doc: "Publish both pane states once on the main
        // actor, then reconcile displayed ownership synchronously").
        map[sourcePane] = source
        map[destPane] = dest
        save(map)
        return true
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
        ChatTabModel.shared.currentOwner = [:]
    }

    /// Simulates an app restart: reloads state from UserDefaults (as a
    /// fresh ChatTabModel.init would) and rebuilds the ownership index from
    /// it, rather than keeping the in-memory currentOwner computed live by
    /// every mutating call. Proves the index is actually reconstructible
    /// from what is persisted, not a second source of truth that happens to
    /// agree only because it was never reloaded.
    static func reloadForTesting() {
        let reloaded = load()
        ChatTabModel.shared.states = reloaded
        ChatTabModel.shared.currentOwner = rebuildOwnership(reloaded)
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

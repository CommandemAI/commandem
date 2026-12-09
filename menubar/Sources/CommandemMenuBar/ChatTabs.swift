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
    /// Open tabs in display order. The original tab keeps the pane namespace,
    /// but its identity does not constrain its display position.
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
    /// Mission 667 task 4: this pane's ORIGINAL tab 0 was moved to another
    /// pane. Tab 0's namespace IS the pane key (`chatTabKey(pane, 0) == pane`),
    /// so once it leaves, that namespace lives in the destination pane and this
    /// pane must NEVER re-synthesize an id-0 tab -- doing so would collide with
    /// the moved conversation's chat/session/drafts. `normalized` stops
    /// inserting id 0 while this is set. Optional so every pre-task-4 state
    /// decodes as `nil` (a normal pane), and a never-moved pane never grows the
    /// key (nil optionals are omitted by the synthesized encoder), keeping the
    /// persisted shape byte-identical for the common case.
    var rootMoved: Bool? = nil
    /// The original namespace was explicitly closed, not moved. Prevents
    /// legacy normalization from recreating it; undo clears this marker.
    var rootClosed: Bool? = nil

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

    /// Closes any open ID when a sibling remains. Selection falls back to
    /// the neighbor that took its place, then the new last tab. The same
    /// last-tab protection applies to native and moved conversations.
    func closing(_ id: Int) -> ChatTabState {
        guard ids.count > 1, let idx = ids.firstIndex(of: id) else { return self }
        var s = self
        s.ids.remove(at: idx)
        if id == 0 { s.rootClosed = true }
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

    /// Selects the tab `delta` places from the current one in display order,
    /// wrapping at both ends (the Cmd+Shift+[ / Cmd+Shift+] chat-tab cycle,
    /// owner request 2026-10-09). File tabs are stops too: they share the
    /// strip with conversations. A lone tab, or a selection no longer in
    /// `ids`, is returned unchanged.
    func cycling(by delta: Int) -> ChatTabState {
        guard ids.count > 1, let idx = ids.firstIndex(of: selected) else { return self }
        let n = ids.count
        return selecting(ids[((idx + delta) % n + n) % n])
    }

    /// Moves `id` to a new position within this SAME pane (no namespace or
    /// ownership change at all -- a cross-pane move is a different
    /// operation, `ChatTabStore.move`). `beforeID` nil appends at the end.
    /// Every open ID can move; its namespace remains unchanged.
    ///
    /// `beforeID == id` is a drop (or a boundary move-left/-right) that
    /// resolves to "insert this tab before itself" -- a real reachable case,
    /// not a theoretical one: `ChatTabStrip.dropInsertionPoint` redirects a
    /// drop onto the pinned tab 0 to "before whatever currently sits second,"
    /// which IS the dragged tab itself when that tab is the one immediately
    /// after tab 0. Before this guard, `ids.firstIndex(of: beforeID)` ran
    /// AFTER `id` was already removed, so the search always failed and fell
    /// through to `append` -- silently flinging the tab to the END of the
    /// strip on what should have been a no-op (tab reorder Mission, 2026-10-12:
    /// the owner-reported "dragging to reorder doesn't work" traced to this
    /// exact mechanism). Refusing it here, at the one place every caller --
    /// a drop, Move Left, Move Right -- funnels through, fixes all of them
    /// at once instead of chasing it at each call site.
    func reordering(_ id: Int, before beforeID: Int?) -> ChatTabState {
        guard beforeID != id, let from = ids.firstIndex(of: id) else { return self }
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
        if s.rootMoved == true || s.rootClosed == true {
            s.ids.removeAll { $0 == 0 }
            // The original tab was moved or explicitly closed. Re-inserting
            // it would revive a retired conversation. Keep a non-empty
            // strip of non-zero tabs instead, synthesizing a fresh first
            // conversation only if a corrupt decode left it empty.
            if s.ids.isEmpty {
                let fresh = max(s.next, 1)
                s.ids = [fresh]
                s.next = fresh + 1
                s.selected = fresh
            }
        } else if !s.ids.contains(0) {
            // Repair old damaged state without repinning an existing root.
            s.ids.insert(0, at: 0)
        }
        if !s.ids.contains(s.selected) { s.selected = s.ids.first ?? 0 }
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
    /// Pane keys whose root tab (0) left with NO sibling to promote, so the
    /// store synthesized a fresh, empty stand-in conversation (Mission 715).
    /// The reacting pane reads this to decide between "show the sibling the
    /// user already had" and "nothing real remains, switch to Roadmap" --
    /// a decision it cannot make from the persisted state alone, because
    /// after the move a promoted sibling and a fresh stand-in both look like
    /// "one tab, rootMoved". Transient by design: it describes one in-process
    /// move, not durable tab topology, and a relaunch never needs it.
    fileprivate(set) var rootBackfilled: Set<String> = []
    /// Mission 716: the latest fresh replacement allocated after a pane's
    /// LAST tab moved away. Unlike `rootMoved`, this changes on every such
    /// departure; unlike a tab count, it never mistakes sibling promotion
    /// for an empty-pane fallback. IDs are never reused within a pane.
    /// Transient: mounting/restoring a pane is not a new departure.
    fileprivate(set) var lastBackfillIDs: [String: Int] = [:]
    private init() {
        states = ChatTabStore.load()
        currentOwner = ChatTabStore.rebuildOwnership(states)
    }
}

/// Include the pane key when observing a transient backfill. A reused detail
/// view switching projects may see a different historical ID, not a new move.
struct ChatTabBackfillIdentity: Equatable {
    let paneKey: String
    let replacementID: Int?
}

/// Persistence for ChatTabState, one entry per base pane key. Written only on
/// user actions (new, close, select), never on a render or message path, per
/// the @AppStorage doctrine.
@MainActor
enum ChatTabStore {
    static let defaultsKey = "commandem.chatTabs"

    fileprivate static func load() -> [String: ChatTabState] {
        let raw = TestPrefsOverride.defaults.string(forKey: defaultsKey) ?? ""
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
        // A `rootMoved` pane is always kept even though `next > 1` already
        // implies it: its absence would be read back as a NORMAL empty pane
        // that re-synthesizes id 0, colliding with the moved root namespace.
        let kept = map.filter { $0.value.ids != [0] || $0.value.next > 1 || $0.value.rootMoved == true }
        ChatTabModel.shared.states = kept
        ChatTabModel.shared.currentOwner = rebuildOwnership(kept)
        guard let data = try? JSONEncoder().encode(kept),
              let raw = String(data: data, encoding: .utf8) else { return }
        TestPrefsOverride.defaults.set(raw, forKey: defaultsKey)
    }

    static func state(for paneKey: String) -> ChatTabState {
        all()[paneKey] ?? ChatTabState()
    }

    /// Whether `paneKey`'s most recent root move (this process) left it with
    /// a synthesized stand-in rather than a promoted sibling -- see
    /// ChatTabModel.rootBackfilled. False for a pane whose root never moved,
    /// or whose root left while other tabs remained.
    static func rootWasBackfilled(_ paneKey: String) -> Bool {
        ChatTabModel.shared.rootBackfilled.contains(paneKey)
    }

    static func lastBackfillID(for paneKey: String) -> Int? {
        ChatTabModel.shared.lastBackfillIDs[paneKey]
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
        // A project's default Loadout for new chats rides the new tab only.
        WorkModeStore.seedNewChatTab(
            namespace: ChatRegistry.chatTabKey(paneKey: paneKey, tab: next.selected),
            project: ChatRegistry.projectName(forPaneKey: paneKey))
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

    /// Moves the selection `delta` tabs along `paneKey`'s strip, wrapping.
    /// See ChatTabState.cycling(by:).
    @discardableResult
    static func cycle(by delta: Int, in paneKey: String) -> ChatTabState {
        let current = state(for: paneKey)
        return select(current.cycling(by: delta).selected, in: paneKey)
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
        // Best-effort undo capture: an oversized namespace (over 512 KiB of
        // preferences) must never block the close itself, only its own entry
        // in the undo stack.
        _ = retainClosure(id, state: current, pane: paneKey)
        map[paneKey] = next
        save(map)
        if current.fileTab(id) == nil {
            purgePreferences(namespace: ChatRegistry.chatTabKey(paneKey: home.pane, tab: home.id))
        }
        return next
    }

    /// Removes a tab from the strip WITHOUT sweeping its preferences or
    /// recording an undo entry: the conversation moved to another surface (the
    /// Admiral panel) and keeps its session, drafts and caption.
    static func removeFromStripKeepingHistory(_ id: Int, in paneKey: String) {
        guard id != 0 else { return }
        var map = all()
        let current = map[paneKey] ?? ChatTabState()
        let next = current.closing(id)
        guard next != current else { return }
        map[paneKey] = next
        save(map)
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
    /// state change, returns false) tab 0 (handled by `moveRoot`), a
    /// same-pane "move" (that is `reorder`), a source id not actually open
    /// there, or landing the SAME file already open in the destination
    /// (refuses rather than silently duplicating or closing one, per the
    /// design doc). An already-moved root conversation (a non-zero
    /// external-ref id) is re-moved through here with no special casing.
    @discardableResult
    static func move(_ sourceID: Int, from sourcePane: String,
                     to destPane: String, before beforeID: Int?) -> Bool {
        guard sourceID != 0 else { return false }
        return performMove(sourceID, from: sourcePane, to: destPane, before: beforeID)
    }

    /// Mission 667 task 4: moves a pane's ORIGINAL tab 0 -- whose namespace IS
    /// the pane key -- into `destPane`. The conversation's namespace still
    /// never changes (it travels exactly like a tab-N move, via an
    /// `externalRefs` entry in the destination), but the vacated source pane
    /// is marked `rootMoved` so it can never re-synthesize an id-0 tab that
    /// would collide with the moved namespace, and it is backfilled with a
    /// first tab: the existing next tab promoted into the first DISPLAY
    /// position (keeping its own namespace -- not a rekey into the root
    /// namespace), or a fresh new-namespace conversation if none remain. See
    /// the "Task 4" section of docs/design-pane-tab-transfer.md for the policy
    /// and why it loses no user state. Refuses a same-pane move and a pane
    /// that has no id 0 (already `rootMoved`; re-move its conversation with the
    /// plain `move` path). Wired through the same UI validation as other moves; the special
    /// store entry point retires the source namespace without rekeying it.
    @discardableResult
    static func moveRoot(from sourcePane: String, to destPane: String, before beforeID: Int?) -> Bool {
        performMove(0, from: sourcePane, to: destPane, before: beforeID)
    }

    /// The shared move core for `move` (sourceID > 0) and `moveRoot`
    /// (sourceID == 0). Everything but the vacated-source backfill is common.
    private static func performMove(_ sourceID: Int, from sourcePane: String,
                                    to destPane: String, before beforeID: Int?) -> Bool {
        guard sourcePane != destPane else { return false }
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

        if sourceID == 0 {
            // The original root tab left. Its namespace (== sourcePane) travels
            // with it, so this pane must never re-produce id 0; mark it and
            // backfill below without ever promoting anything INTO the root
            // namespace (that would be the forbidden rekey).
            source.rootMoved = true
        }
        if source.ids.isEmpty {
            // This also covers a promoted/fresh non-root tab leaving later.
            // Keeping this inside the root-only branch left the second hop
            // empty and silently fell selection back onto the moved id 0.
            let fresh = source.next
            source.next += 1
            source.ids = [fresh]
            source.selected = fresh
            ChatTabModel.shared.lastBackfillIDs[sourcePane] = fresh
            if sourceID == 0 { ChatTabModel.shared.rootBackfilled.insert(sourcePane) }
        } else if sourceID == 0 {
            // A sibling is promoted into the first display slot: the pane
            // still shows a conversation the user actually had. No backfill
            // event is emitted, so it stays on Chat.
            ChatTabModel.shared.rootBackfilled.remove(sourcePane)
            if source.selected == 0 || !source.ids.contains(source.selected) {
                source.selected = source.ids.indices.contains(srcIdx) ? source.ids[srcIdx] : (source.ids.last ?? 0)
            }
        } else if source.selected == sourceID {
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

    /// Whether the true home namespace is still represented by an open tab.
    /// A moved conversation lives in its current owner's strip; an absent
    /// legacy root must not accept a late draft flush after closure.
    static func isOpen(namespace: String) -> Bool {
        let home: TabRef
        if let split = ChatRegistry.splitChatTabKey(namespace) {
            home = TabRef(pane: split.pane, id: split.tab)
        } else {
            home = TabRef(pane: namespace, id: 0)
        }
        let pane = currentOwner(of: namespace) ?? home.pane
        let current = state(for: pane)
        return current.ids.contains { current.home(of: $0, pane: pane) == home }
    }

    /// Open in its strip AND a conversation, never a file tab. The same
    /// resolution as `isOpen`, so a moved tab is judged in its current owner.
    static func isOpenConversation(namespace: String) -> Bool {
        guard isOpen(namespace: namespace) else { return false }
        let home: TabRef
        if let split = ChatRegistry.splitChatTabKey(namespace) {
            home = TabRef(pane: split.pane, id: split.tab)
        } else {
            home = TabRef(pane: namespace, id: 0)
        }
        let pane = currentOwner(of: namespace) ?? home.pane
        let current = state(for: pane)
        guard let local = current.ids.first(where: { current.home(of: $0, pane: pane) == home }) else { return false }
        return current.fileTab(local) == nil
    }

    // Memory-only undo: ten entries per pane, 32 globally, 30 minutes. No
    // transcript/provider payload is retained. Namespace preferences are capped
    // at 512 KiB; refusing capture leaves the open tab untouched.
    private struct ClosedTab {
        let pane: String
        let id: Int
        let index: Int
        let home: TabRef
        let file: ChatFileTab?
        let preferences: [String: Any]
        let closedAt: Date
    }
    private static var closedTabs: [ClosedTab] = []
    private static func pruneClosures(now: Date = Date()) {
        closedTabs.removeAll { now.timeIntervalSince($0.closedAt) >= 1800 }
    }
    private static func namespacePreferences(_ namespace: String) -> [String: Any] {
        TestPrefsOverride.defaults.dictionaryRepresentation().filter { key($0.key, belongsTo: namespace) }
    }
    private static func retainClosure(_ id: Int, state: ChatTabState, pane: String) -> Bool {
        let home = state.home(of: id, pane: pane)
        let namespace = ChatRegistry.chatTabKey(paneKey: home.pane, tab: home.id)
        let preferences = state.fileTab(id) == nil ? namespacePreferences(namespace) : [:]
        guard let bytes = try? PropertyListSerialization.data(fromPropertyList: preferences, format: .binary, options: 0),
              bytes.count <= 524288, let index = state.ids.firstIndex(of: id) else { return false }
        pruneClosures()
        if closedTabs.filter({ $0.pane == pane }).count >= 10,
           let first = closedTabs.firstIndex(where: { $0.pane == pane }) { closedTabs.remove(at: first) }
        if closedTabs.count >= 32 { closedTabs.removeFirst() }
        closedTabs.append(ClosedTab(pane: pane, id: id, index: index, home: home,
            file: state.fileTab(id), preferences: preferences, closedAt: Date()))
        return true
    }
    private static func restorable(_ entry: ClosedTab) -> Bool {
        let current = state(for: entry.pane)
        guard !current.ids.contains(entry.id) else { return false }
        if let file = entry.file {
            return !(current.fileTabs ?? []).contains { $0.project == file.project && $0.path == file.path }
        }
        let namespace = ChatRegistry.chatTabKey(paneKey: entry.home.pane, tab: entry.home.id)
        let openElsewhere = all().contains { pane, tabs in
            tabs.ids.contains { tabs.home(of: $0, pane: pane) == entry.home }
        }
        let currentPreferences = namespacePreferences(namespace)
        let unchanged = currentPreferences.allSatisfy { key, value in
            guard let saved = entry.preferences[key] as? NSObject, let current = value as? NSObject else { return false }
            return saved.isEqual(current)
        }
        return !openElsewhere && unchanged
    }
    /// When the newest still-restorable closure in `pane` happened, else nil.
    static func lastClosureDate(in pane: String, now: Date = Date()) -> Date? {
        pruneClosures(now: now)
        guard let entry = closedTabs.last(where: { $0.pane == pane }), restorable(entry) else { return nil }
        return entry.closedAt
    }
    static func canUndoClose(in pane: String, now: Date = Date()) -> Bool {
        pruneClosures(now: now)
        guard let entry = closedTabs.last(where: { $0.pane == pane }) else { return false }
        return restorable(entry)
    }
    @discardableResult
    static func undoClose(in pane: String) -> ChatTabState? {
        pruneClosures()
        guard let index = closedTabs.lastIndex(where: { $0.pane == pane }), restorable(closedTabs[index]) else { return nil }
        let entry = closedTabs[index]
        var current = state(for: pane)
        current.ids.insert(entry.id, at: min(entry.index, current.ids.count))
        if entry.id == 0 { current.rootClosed = nil }
        current.next = max(current.next, entry.id + 1)
        current.selected = entry.id
        if let file = entry.file { current.fileTabs = (current.fileTabs ?? []) + [file] }
        if entry.home != TabRef(pane: pane, id: entry.id) {
            var refs = current.externalRefs ?? [:]; refs[entry.id] = entry.home; current.externalRefs = refs
        }
        // Admission above refuses namespace writes made since close. Restore
        // before mounting so account/model/session/draft loads see exact values.
        entry.preferences.forEach { TestPrefsOverride.defaults.set($0.value, forKey: $0.key) }
        var map = all(); map[pane] = current; save(map)
        closedTabs.remove(at: index)
        return current
    }
    static func purgePreferences(namespace: String) {
        LocalModelTabCache.shared.forget(namespace: namespace)
        let defaults = TestPrefsOverride.defaults
        for key in defaults.dictionaryRepresentation().keys
        where ChatTabStore.key(key, belongsTo: namespace) {
            defaults.removeObject(forKey: key)
        }
    }

    /// True when `key` contains `namespace` as a whole tab id, so purging tab
    /// 1 never touches tab 12 ("...tab:1" is a prefix of "...tab:12").
    nonisolated static func key(_ key: String, belongsTo namespace: String) -> Bool {
        if key == ChatTabCaptionPrefs.key(namespace) { return true }
        if ChatRegistry.splitChatTabKey(namespace) == nil {
            return rootConversationKey(key, belongsTo: namespace)
        }
        var search = key.startIndex..<key.endIndex
        while let hit = key.range(of: namespace, range: search) {
            if hit.upperBound == key.endIndex || !key[hit.upperBound].isNumber { return true }
            search = hit.upperBound..<key.endIndex
        }
        return false
    }

    /// A root namespace is also a project/pane configuration namespace.
    /// Capture and sweep only its conversation identity, never inherited
    /// model/account defaults, pane selection or another tab's preferences.
    private nonisolated static func rootConversationKey(_ key: String, belongsTo namespace: String) -> Bool {
        // Checked-conversation metadata shares the exact live-session slot's
        // retirement and undo lifetime, including the original root tab.
        for prefix in ["commandem.chatCheckScopes.", "commandem.chatCheckScopesRefused.", "commandem.chatCheckOrdinary."] where key.hasPrefix(prefix) {
            return rootConversationKey(String(key.dropFirst(prefix.count)), belongsTo: namespace)
        }
        let agents = ChatAgentPrefs.all
        func isSlot(_ slot: String) -> Bool {
            if slot == namespace { return true }
            for agent in AgentAccountProfiles.supportedProviders {
                let prefix = namespace + "#" + agent + "-account:"
                guard slot.hasPrefix(prefix) else { continue }
                let account = slot.dropFirst(prefix.count)
                return !account.isEmpty && !account.contains("\u{1}") && !account.contains("#")
            }
            return false
        }
        for prefix in ["commandem.chatDraft.", "commandem.chatPick.", "commandem.chatLiveSession."] {
            if key.hasPrefix(prefix), isSlot(String(key.dropFirst(prefix.count))) { return true }
        }
        for agent in agents {
            for family in ["commandem.chatPickByProvider.", "commandem.chatLiveSessionByPane.",
                           "commandem.chatLiveSessionByProvider."] {
                let prefix = family + agent + "."
                if key.hasPrefix(prefix), isSlot(String(key.dropFirst(prefix.count))) { return true }
            }
            let storage = namespace + "\u{1}agent:" + agent
            if key == "commandem.chatUnsent." + storage || key == "commandem.chatInterrupted." + storage {
                return true
            }
        }
        return false
    }

#if DEBUG
    static func resetForTesting() {
        closedTabs = []
        TestPrefsOverride.defaults.removeObject(forKey: defaultsKey)
        ChatTabModel.shared.states = [:]
        ChatTabModel.shared.currentOwner = [:]
        ChatTabModel.shared.rootBackfilled = []
        ChatTabModel.shared.lastBackfillIDs = [:]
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

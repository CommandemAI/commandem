import AppKit
import SwiftUI

// @ suggestions for the chat composer (owner request 2026-11-12, Mission
// m-c34c201d). Typing `@` lists (a) this project's open chat tabs by their
// CURRENT announce name (the names operator notes address), with the tab's
// provider icon and, when known, a role, and (b) the @ commands the composer
// already routes (@super, the Commander summon, the adapter addresses).
//
// Typing-path discipline (CLAUDE.md render doctrine):
//  - Names come from MentionDirectory, an in-memory cache refreshed OFF the
//    main thread through ChatTabNameReader's cached passive directory read.
//    Nothing on the keystroke path spawns a process or touches disk.
//  - Frequency counts mutate in memory on ACCEPT only and are persisted by one
//    coalesced background write; a keystroke never writes.
//  - The list is a plain short SwiftUI view in its own child panel, not part
//    of any pane body, so it adds no invalidation to the chat pane.

/// The fixed role set (docs: exactly seven ids). Values only; this file owns no
/// role source. The per-tab role setting (claude-1's "Role" tab menu, exported
/// as COMMANDEM_CHAT_ROLE) is wired via `MentionDirectory.roleProvider`.
enum MentionRole: String, CaseIterable, Equatable, Sendable {
    case orchestrator, developer, debugger, reviewer, planner, tester, researcher
    var displayName: String { rawValue.prefix(1).uppercased() + rawValue.dropFirst() }
}

struct MentionEntry: Equatable, Sendable, Identifiable {
    enum Kind: Sendable { case tab, command, lane }
    let handle: String          // without the leading "@"
    let kind: Kind
    var agent: String = ""      // provider id for the icon (tabs)
    var role: MentionRole? = nil
    var detail: String = ""
    var caption: String? = nil
    var preferenceKey: String? = nil
    /// Owning project of a cross-project lane row (nil for this project's rows).
    var project: String? = nil
    /// Commander and adapter addresses only route at the start of a message.
    var leadingOnly = false
    var id: String { handle.lowercased() }
    /// Text inserted on accept: '@' kept, trailing space so it parses/routes.
    var insertion: String { "@\(handle) " }
}

enum MentionCommands {
    /// The reserved name of the Admiral chat (`commandem admiral register`).
    static let admiralHandle = "admiral"

    /// ONE `@admiral` entry (Stage 6: Commander merged into the Admiral). It summons the Admiral, the
    /// same agent as the Admiral chat; `@commander` still works as a hidden alias and is never listed.
    /// It is hidden inside the Admiral chat (a self-mention). A name the owner chose for the agent is
    /// offered as well, since it summons the same agent.
    static func entries(commander: String, agents: [String], insideAdmiral: Bool = false) -> [MentionEntry] {
        var out: [MentionEntry] = []
        if !insideAdmiral {
            out.append(MentionEntry(handle: admiralHandle, kind: .command,
                                    detail: "Summon the Admiral here",
                                    caption: AdmiralBranding.name, leadingOnly: true))
            if !commander.isEmpty && !CommanderSummon.isOrchestratorName(commander) {
                out.append(MentionEntry(handle: commander, kind: .command,
                                        detail: "Summon the Admiral here (your name for it)",
                                        leadingOnly: true))
            }
        }
        out.append(MentionEntry(handle: "super", kind: .command, detail: "Run this turn on the super model"))
        for a in agents where a.lowercased() != commander.lowercased() && a.lowercased() != "super"
            && !CommanderSummon.isOrchestratorName(a) {
            out.append(MentionEntry(handle: a, kind: .command, agent: a,
                                    detail: "Send this message to \(ChatAgentPrefs.label(a))",
                                    leadingOnly: true))
        }
        return out
    }
}

enum MentionSuggestionRanker {
    /// Prefix-filter (case-insensitive), then most-used first, then alphabetical.
    /// `leading` is whether the token starts the message; leading-only commands
    /// are dropped mid-text. Duplicate handles keep the first (commands win).
    static func rank(_ entries: [MentionEntry], query: String, counts: [String: Int],
                     leading: Bool) -> [MentionEntry] {
        let q = query.lowercased()
        var seen = Set<String>()
        let kept = entries.filter { e in
            (leading || !e.leadingOnly)
                && (q.isEmpty || e.handle.lowercased().hasPrefix(q))
                && seen.insert(e.id).inserted
        }
        return kept.sorted { a, b in
            // Other projects' lanes follow this project's own rows.
            if (a.kind == .lane) != (b.kind == .lane) { return b.kind == .lane }
            let ca = counts[a.id] ?? 0, cb = counts[b.id] ?? 0
            if ca != cb { return ca > cb }
            return a.handle.localizedCaseInsensitiveCompare(b.handle) == .orderedAscending
        }
    }
}

/// Small local usage counts. Mutated in memory on accept; one coalesced write.
final class MentionFrequency: @unchecked Sendable {
    static let shared = MentionFrequency(persist: MentionFrequency.defaultPersist, initial: MentionFrequency.defaultLoad())
    private let lock = NSLock()
    private var counts: [String: Int]
    private var scheduled = false
    private let persist: (@Sendable ([String: Int]) -> Void)?
    private let delay: TimeInterval

    init(persist: (@Sendable ([String: Int]) -> Void)?, initial: [String: Int] = [:], delay: TimeInterval = 5) {
        self.persist = persist
        self.counts = initial
        self.delay = delay
    }

    var snapshot: [String: Int] { lock.lock(); defer { lock.unlock() }; return counts }

    func record(_ handle: String) {
        let key = handle.lowercased()
        lock.lock()
        counts[key, default: 0] += 1
        // Keep the file small: drop the rarest entries past a generous bound.
        if counts.count > 256, let drop = counts.min(by: { $0.value < $1.value })?.key { counts[drop] = nil }
        let needs = !scheduled && persist != nil
        if needs { scheduled = true }
        lock.unlock()
        guard needs else { return }
        DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + delay) { [weak self] in self?.flush() }
    }

    func flush() {
        lock.lock()
        scheduled = false
        let copy = counts
        lock.unlock()
        persist?(copy)
    }

    private static var isHermetic: Bool {
        let env = ProcessInfo.processInfo.environment
        return NSClassFromString("XCTestCase") != nil || env["XCTestConfigurationFilePath"] != nil
            || ["COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT", "COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT",
                "COMMANDEM_SOAK", "POLARIS_SOAK"].contains { env[$0] != nil }
    }
    private static var url: URL { CommandemSupportDir.resolved.appendingPathComponent("mention_counts.json") }
    static let defaultPersist: (@Sendable ([String: Int]) -> Void)? = {
        guard !isHermetic else { return nil }
        return { counts in
            guard let data = try? JSONEncoder().encode(counts) else { return }
            try? data.write(to: url, options: .atomic)
        }
    }()
    static func defaultLoad() -> [String: Int] {
        guard !isHermetic, let data = try? Data(contentsOf: url),
              let c = try? JSONDecoder().decode([String: Int].self, from: data) else { return [:] }
        return c
    }
}

/// In-memory current tab names per project. Reads are synchronous and cheap
/// (a lock around a dictionary); refresh runs off the main thread via the
/// names reader's cached directory.
final class MentionDirectory: @unchecked Sendable {
    /// The app-wide directory reads each tab's role from the per-tab Role
    /// setting (ChatTabRolePrefs, the same value exported to the tab's chat
    /// process as COMMANDEM_CHAT_ROLE). Fresh instances (tests) have none.
    static let shared: MentionDirectory = {
        let d = MentionDirectory(laneReader: .shared)
        d.roleProvider = { key in
            ChatTabRolePrefs.role(project: "", preferenceKey: key).flatMap(MentionRole.init(rawValue:))
        }
        d.captionProvider = { ChatTabCaptionPrefs.presentationCaption(project: $0, namespace: $1, agent: $2) }
        return d
    }()
    private let lock = NSLock()
    private var tabs: [String: [MentionEntry]] = [:]
    private var targets: [String: [OpenChatTabName]] = [:]
    private var lastRefresh: [String: Date] = [:]
    private var inFlight = Set<String>()
    private let reader: ChatTabNameReader?
    private let laneReader: CrossProjectLaneReader?
    private var lanes: [MentionLane] = []
    private var lanesInFlight = false
    /// Reads a tab's role, keyed by the tab's preferenceKey. `shared` wires it
    /// to the per-tab Role setting; nil means rows carry no role chip.
    var roleProvider: (@Sendable (_ preferenceKey: String) -> MentionRole?)?

    var captionProvider: (@Sendable (_ project: String, _ preferenceKey: String, _ agent: String) -> String?)?
    func refreshCaptions() {
        lock.lock(); defer { lock.unlock() }
        for project in Array(tabs.keys) {
            guard var entries = tabs[project] else { continue }
            for i in entries.indices { entries[i].caption = entries[i].preferenceKey.flatMap { captionProvider?(project, $0, entries[i].agent) } }
            tabs[project] = entries
        }
        lastRefresh.removeAll()
    }

    init(reader: ChatTabNameReader? = nil, laneReader: CrossProjectLaneReader? = nil) {
        self.reader = reader
        self.laneReader = laneReader
    }

    /// Other projects' live named lanes, from memory (render-path safe).
    func crossProjectEntries(currentProject: String, insideAdmiral: Bool = false) -> [MentionEntry] {
        lock.lock(); let l = lanes; lock.unlock()
        return CrossProjectMention.entries(lanes: l, currentProject: currentProject, includeCurrent: insideAdmiral)
    }

    /// Every candidate the composer ranks, in source order.
    func allEntries(project: String, commander: String, agents: [String], insideAdmiral: Bool) -> [MentionEntry] {
        MentionCommands.entries(commander: commander, agents: agents, insideAdmiral: insideAdmiral)
            + tabEntries(project: project)
            + crossProjectEntries(currentProject: project, insideAdmiral: insideAdmiral)
    }
    /// Every live lane in memory (render-path safe), for chat reference links.
    func allLanes() -> [MentionLane] { lock.lock(); defer { lock.unlock() }; return lanes }
    func setLanes(_ new: [MentionLane]) { lock.lock(); lanes = new; lock.unlock() }

    /// Off-main ledger read; a failed read drops stale rows rather than keep
    /// offering chats that may be gone.
    func refreshLanes(commandemPath: String) async {
        guard let laneReader else { return }
        lock.lock()
        let started = !lanesInFlight
        if started { lanesInFlight = true }
        lock.unlock()
        guard started else { return }
        let read = await laneReader.lanes(commandemPath: commandemPath)
        lock.lock(); lanes = read ?? []; lanesInFlight = false; lock.unlock()
    }

    func tabEntries(project: String) -> [MentionEntry] {
        lock.lock(); defer { lock.unlock() }
        return tabs[project] ?? []
    }
    func setTabEntries(_ entries: [MentionEntry], project: String) {
        lock.lock(); tabs[project] = entries; lock.unlock()
    }

    /// Pure join of the CURRENT names with this project's open tabs. A name for
    /// a tab that is not open (or another project) never appears; aliases are
    /// already excluded by the reader.
    static func build(names: [(name: String, preferenceKey: String)],
                      targets: [OpenChatTabName],
                      role: (String) -> MentionRole? = { _ in nil },
                      caption: (String) -> String? = { _ in nil }) -> [MentionEntry] {
        var out: [MentionEntry] = []
        var seen = Set<String>()
        for n in names {
            guard let t = targets.first(where: { Data($0.preferenceKey.utf8) == Data(n.preferenceKey.utf8) }),
                  seen.insert(n.name).inserted else { continue }
            out.append(MentionEntry(handle: n.name, kind: .tab, agent: t.agent, role: role(n.preferenceKey),
                                    detail: ChatAgentPrefs.label(t.agent) + " tab", caption: caption(n.preferenceKey), preferenceKey: n.preferenceKey))
        }
        return out
    }

    func refresh(targets newTargets: [OpenChatTabName], force: Bool = false) async {
        guard let first = newTargets.first else { return }
        let project = first.project
        await refreshLanes(commandemPath: first.commandemPath)
        lock.lock()
        targets[project] = newTargets
        let started = inFlight.insert(project).inserted
        lock.unlock()
        guard started else { return }
        defer { lock.lock(); inFlight.remove(project); lock.unlock() }
        let reader = self.reader ?? .shared
        guard let names = await reader.projectNames(commandemPath: first.commandemPath, project: project,
                                                    forceRefresh: force) else { return }
        var entries = Self.build(names: names, targets: newTargets,
                                 role: roleProvider ?? { _ in nil })
        lock.lock()
        // Publish captions under the same lock as explicit caption refresh,
        // so an in-flight directory fetch cannot restore an old display name.
        for i in entries.indices { entries[i].caption = entries[i].preferenceKey.flatMap { captionProvider?(project, $0, entries[i].agent) } }
        tabs[project] = entries; lastRefresh[project] = Date(); lock.unlock()
    }

    /// Called when an @ token opens: refresh in the background if stale.
    func refreshIfStale(project: String, maxAge: TimeInterval = 10) {
        lock.lock()
        let t = targets[project]
        let last = lastRefresh[project]
        lock.unlock()
        guard let t, !t.isEmpty else { return }
        if let last, Date().timeIntervalSince(last) < maxAge { return }
        Task.detached(priority: .utility) { await self.refresh(targets: t) }
    }
}

/// Pure selection model for the open list.
struct MentionListState: Equatable {
    var entries: [MentionEntry] = []
    var selected: Int? = nil
    var isOpen: Bool { !entries.isEmpty }

    mutating func moveDown() {
        guard !entries.isEmpty else { return }
        selected = selected.map { ($0 + 1) % entries.count } ?? 0
    }
    mutating func moveUp() {
        guard !entries.isEmpty else { return }
        selected = selected.map { ($0 - 1 + entries.count) % entries.count } ?? entries.count - 1
    }
}

struct MentionSuggestionList: View {
    let entries: [MentionEntry]
    let selected: Int?
    var onPick: (MentionEntry) -> Void = { _ in }

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            ForEach(Array(entries.enumerated()), id: \.element.id) { i, e in
                MentionSuggestionRow(entry: e, isSelected: i == selected)
                    .contentShape(Rectangle())
                    .onTapGesture { onPick(e) }
            }
        }
        .padding(4)
        .frame(width: 340)
        .background(Color(nsColor: .windowBackgroundColor))
        .overlay(RoundedRectangle(cornerRadius: 8).stroke(Color(nsColor: .separatorColor), lineWidth: 1))
        .clipShape(RoundedRectangle(cornerRadius: 8))
        .providerColourPreference()
    }
}

struct MentionSuggestionRow: View, Equatable {
    let entry: MentionEntry
    let isSelected: Bool

    var body: some View {
        HStack(spacing: 6) {
            Group {
                if entry.kind == .tab || !entry.agent.isEmpty {
                    AgentIcon(agentIdentifier: entry.agent, size: 14, background: .windowBackgroundColor)
                } else {
                    Image(systemName: "at").font(.system(size: 11, weight: .medium))
                }
            }
            .frame(width: 16)
            if let caption = entry.caption {
                Text(caption).font(.system(size: 12, weight: .medium)).lineLimit(1)
                Text("@" + entry.handle).font(.system(size: 11)).foregroundStyle(.secondary).lineLimit(1)
            } else {
                Text("@" + entry.handle).font(.system(size: 12, weight: .medium)).lineLimit(1)
            }
            if let role = entry.role {
                Text(role.displayName).font(.system(size: 10)).foregroundStyle(.secondary)
                    .padding(.horizontal, 5).padding(.vertical, 1)
                    .background(Capsule().fill(Color.secondary.opacity(0.15)))
            }
            Spacer(minLength: 4)
            Text(entry.detail).font(.system(size: 11)).foregroundStyle(.secondary).lineLimit(1)
        }
        .padding(.horizontal, 6).padding(.vertical, 3)
        .background(RoundedRectangle(cornerRadius: 5)
            .fill(isSelected ? Color.accentColor.opacity(0.22) : Color.clear))
    }
}

/// The child panel hosting the list. Never key/main, so the composer keeps
/// first responder and every key still reaches its text view.
final class MentionPopup {
    private var panel: NSPanel?
    private var host: NSHostingView<MentionSuggestionList>?

    var isShown: Bool { MainActor.assumeIsolated { panel?.isVisible == true } }

    func show(state: MentionListState, anchor: NSTextView, tokenRange: NSRange,
              onPick: @escaping (MentionEntry) -> Void) {
        MainActor.assumeIsolated { showOnMain(state: state, anchor: anchor, tokenRange: tokenRange, onPick: onPick) }
    }

    @MainActor
    private func showOnMain(state: MentionListState, anchor: NSTextView, tokenRange: NSRange,
                            onPick: @escaping (MentionEntry) -> Void) {
        let view = MentionSuggestionList(entries: state.entries, selected: state.selected, onPick: onPick)
        if panel == nil {
            let p = NSPanel(contentRect: NSRect(x: 0, y: 0, width: 340, height: 40),
                            styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
            p.isOpaque = false
            p.backgroundColor = .clear
            p.hasShadow = true
            p.hidesOnDeactivate = false
            p.becomesKeyOnlyIfNeeded = true
            let h = NSHostingView(rootView: view)
            p.contentView = h
            panel = p
            host = h
        } else {
            host?.rootView = view
        }
        guard let panel, let host, let window = anchor.window else { return }
        let size = host.fittingSize
        let caret = anchor.firstRect(forCharacterRange: tokenRange, actualRange: nil)
        var origin = NSPoint(x: caret.minX, y: caret.maxY + 4)      // above the caret line
        if let screen = window.screen ?? NSScreen.main {
            let vf = screen.visibleFrame
            origin.x = min(max(origin.x, vf.minX), vf.maxX - size.width)
            if origin.y + size.height > vf.maxY { origin.y = max(vf.minY, caret.minY - size.height - 4) }
        }
        panel.setFrame(NSRect(origin: origin, size: size), display: true)
        if panel.parent == nil { window.addChildWindow(panel, ordered: .above) }
        panel.requestFocus(.orderFront, because: "show-mention-suggestions")
    }

    func hide() {
        MainActor.assumeIsolated {
            guard let panel else { return }
            panel.parent?.removeChildWindow(panel)
            panel.orderOut(nil)
        }
    }
}

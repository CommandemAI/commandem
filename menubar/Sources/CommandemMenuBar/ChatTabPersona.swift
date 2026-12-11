import AppKit
import Foundation
import SwiftUI

// Per-tab Persona (Mission m-c34c201d). A Persona is an agent definition that
// carries `persona.role` (a project's .commandem/agents file, or a built-in
// template). Picking one for a chat tab:
//   - stores the slug with the tab's own identity prefs (same keying and
//     purge lifetime as ChatTabRolePrefs);
//   - sets the tab Role to the definition's role (robot on notes, and the
//     COMMANDEM_CHAT_ROLE export both follow);
//   - exports COMMANDEM_CHAT_PERSONA to the tab's chat process, where the Go
//     proxy turns it into --append-system-prompt / --tools (claude only).
// The effect starts on the NEXT turn: the registry queues the existing
// deferred restart (`pendingModelSwitch`), which resumes the SAME session id,
// so history is kept and nothing is spent until the user sends.
//
// Presentation/state only: the instructions themselves are read Go-side from
// the definition at process start, never copied into the app.

/// One pickable persona, decoded from `commandem agents` JSON.
struct ChatPersonaOption: Equatable, Identifiable {
    let slug: String
    let name: String
    let role: String
    /// "project" definitions shadow a built-in template of the same slug.
    let source: String
    /// The definition's optional persona.loadout (a Loadout id or name), "" none.
    var defaultLoadout: String = ""
    var id: String { slug }
    /// "Developer" or "My Dev · Developer" when the name differs from the role.
    var title: String {
        let roleTitle = OperatorNoteRoles.role(role)?.title ?? role
        return name.caseInsensitiveCompare(roleTitle) == .orderedSame ? name : name + " \u{00B7} " + roleTitle
    }
}

/// Per-tab Persona preference. Keyed like ChatTabRolePrefs so a closed tab's
/// identity prefs (including this) purge together. A direct UserDefaults read.
enum ChatTabPersonaPrefs {
    static let envKey = "COMMANDEM_CHAT_PERSONA"
    static let prefix = "commandem.chatTabPersona."

    static func key(project: String, preferenceKey: String) -> String {
        prefix + (preferenceKey.isEmpty ? project : preferenceKey)
    }

    /// Slugs are lowercase kebab ids; anything else (a hand-edited default) is
    /// treated as none so it can never reach the process environment.
    static func isValidSlug(_ s: String) -> Bool {
        !s.isEmpty && s.count <= 64 && s.allSatisfy { $0.isLowercase && $0.isASCII || $0.isNumber && $0.isASCII || $0 == "-" }
    }

    static func slug(project: String, preferenceKey: String) -> String? {
        guard let v = TestPrefsOverride.defaults.string(forKey: key(project: project, preferenceKey: preferenceKey)),
              isValidSlug(v) else { return nil }
        return v
    }

    static func setSlug(_ slug: String?, project: String, preferenceKey: String) {
        let k = key(project: project, preferenceKey: preferenceKey)
        if let slug, isValidSlug(slug) {
            TestPrefsOverride.defaults.set(slug, forKey: k)
        } else {
            TestPrefsOverride.defaults.removeObject(forKey: k)
        }
    }

    /// The chat process environment: the slug when set, else the variable is
    /// removed (a stale inherited value never leaks through).
    static func export(into env: inout [String: String], project: String, preferenceKey: String) {
        env.removeValue(forKey: envKey)
        env.removeValue(forKey: newConversationEnvKey)
        env.removeValue(forKey: promptOnlyEnvKey)
        let picked = slug(project: project, preferenceKey: preferenceKey)
        let admiral = picked == nil ? admiralDefault(project: project, preferenceKey: preferenceKey) : nil
        // The Admiral default carries the instructions only: the template's
        // tool limit has no sub-agent tool and would strip every MCP server.
        if admiral != nil { env[promptOnlyEnvKey] = "1" }
        if let s = picked ?? admiral {
            env[envKey] = s
            // The owner's explicit "start a new conversation" (Antigravity fixes
            // a persona at creation): one-shot, consumed by this start.
            if consumeNewConversation(project: project, preferenceKey: preferenceKey) { env[newConversationEnvKey] = "1" }
        }
    }

    /// The Admiral chat always runs as the Admiral persona, even with no pick
    /// stored: without this its process started as a plain claude session and
    /// the persona was only a sub-agent the session might spawn (owner
    /// 2026-12-11: third-person self-reference, missed persona rules).
    static func admiralDefault(project: String, preferenceKey: String) -> String? {
        let ns = preferenceKey.isEmpty ? project : preferenceKey
        guard let stored = TestPrefsOverride.defaults.string(forKey: AdmiralTab.namespaceKey),
              !stored.isEmpty, stored == ns else { return nil }
        // The built-in template's slug is the frozen key "commander" (the
        // Admiral's one definition); "admiral" resolves to nothing and the Go
        // side would refuse to start the chat.
        return "commander"
    }

    /// Go reads this (chatPersonaPromptOnlyEnv): deliver the persona's
    /// instructions and drop its tool and MCP limits.
    static let promptOnlyEnvKey = "COMMANDEM_CHAT_PERSONA_PROMPT_ONLY"

    // MARK: new-conversation choice (engines that fix a persona at creation)

    static let newConversationEnvKey = "COMMANDEM_CHAT_PERSONA_NEW_CONVERSATION"
    /// Under the persona prefix so the existing keep-on-reset class and the
    /// purge-with-the-tab sweep (the key contains the tab namespace) cover it.
    static func newConversationKey(project: String, preferenceKey: String) -> String {
        prefix + "newconv." + (preferenceKey.isEmpty ? project : preferenceKey)
    }
    static func setNewConversation(_ on: Bool, project: String, preferenceKey: String) {
        let k = newConversationKey(project: project, preferenceKey: preferenceKey)
        if on { TestPrefsOverride.defaults.set(true, forKey: k) } else { TestPrefsOverride.defaults.removeObject(forKey: k) }
    }
    static func consumeNewConversation(project: String, preferenceKey: String) -> Bool {
        let k = newConversationKey(project: project, preferenceKey: preferenceKey)
        let on = TestPrefsOverride.defaults.bool(forKey: k)
        if on { TestPrefsOverride.defaults.removeObject(forKey: k) }
        return on
    }

    /// Applies a pick: stores/clears the slug and, for a persona, sets the tab
    /// Role to the persona's role. Clearing the persona leaves the Role alone
    /// (the Role menu owns clearing it).
    static func apply(_ option: ChatPersonaOption?, project: String, preferenceKey: String) {
        setSlug(option?.slug, project: project, preferenceKey: preferenceKey)
        if let option, MascotPersona.roleIDs.contains(option.role) {
            ChatTabRolePrefs.setRole(option.role, project: project, preferenceKey: preferenceKey)
        }
    }
}

/// The catalog the menu reads. Cached because a context menu builds
/// synchronously (and must never block on a subprocess); refreshed off the main
/// path whenever a menu or the tab-name lookup runs.
@MainActor
final class ChatPersonaCatalog {
    static let shared = ChatPersonaCatalog()
    private(set) var options: [ChatPersonaOption] = []
    private var loadedAt: Date?
    private var inFlight = false

    /// Seeds the cache (tests and the snapshot harness: no CLI round trip).
    func seed(_ options: [ChatPersonaOption]) { self.options = options; loadedAt = Date() }

    func refreshIfStale(path: String?, project: String, maxAge: TimeInterval = 30) {
        guard let path, !inFlight else { return }
        if let loadedAt, Date().timeIntervalSince(loadedAt) < maxAge { return }
        inFlight = true
        Task { @MainActor in
            defer { inFlight = false }
            async let templates = CommandemExec.capture(commandemPath: path, ["agents", "--templates", "--json"])
            async let projectRows = CommandemExec.capture(commandemPath: path, ["agents", project, "--json"])
            let (t, p) = await (templates, projectRows)
            guard t.ok || p.ok else { return }
            options = Self.merge(templatesJSON: t.ok ? t.output : nil, projectJSON: p.ok ? p.output : nil)
            loadedAt = Date()
        }
    }

    /// Pure merge, unit-tested: only definitions that declare persona.role,
    /// project definitions shadowing templates, stable role-then-name order.
    nonisolated static func merge(templatesJSON: String?, projectJSON: String?) -> [ChatPersonaOption] {
        struct Template: Decodable { let slug: String; let name: String; let persona_role: String?; let persona_loadout: String? }
        struct TemplateList: Decodable { let templates: [Template] }
        struct Def: Decodable { let slug: String; let name: String; let persona_role: String?; let persona_loadout: String? }
        struct Entry: Decodable { let definitions: [Def]? }
        var bySlug: [String: ChatPersonaOption] = [:]
        if let data = templatesJSON?.data(using: .utf8),
           let list = try? JSONDecoder().decode(TemplateList.self, from: data) {
            for t in list.templates {
                guard let role = t.persona_role, !role.isEmpty else { continue }
                bySlug[t.slug] = ChatPersonaOption(slug: t.slug, name: t.name, role: role, source: "template",
                                                   defaultLoadout: t.persona_loadout ?? "")
            }
        }
        if let data = projectJSON?.data(using: .utf8),
           let entries = try? JSONDecoder().decode([Entry].self, from: data) {
            for d in entries.flatMap({ $0.definitions ?? [] }) {
                guard let role = d.persona_role, !role.isEmpty else { continue }
                bySlug[d.slug] = ChatPersonaOption(slug: d.slug, name: d.name, role: role, source: "project",
                                                   defaultLoadout: d.persona_loadout ?? "")
            }
        }
        let order = MascotPersona.roleIDs
        return bySlug.values.filter { ChatTabPersonaPrefs.isValidSlug($0.slug) }.sorted {
            let a = order.firstIndex(of: $0.role) ?? order.count, b = order.firstIndex(of: $1.role) ?? order.count
            return a != b ? a < b : $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending
        }
    }
}

/// The "Persona" submenu of the chat tab's context menu, next to Role. Pure
/// descriptors; the tab owner supplies `select`.
enum ChatTabPersonaMenu {
    struct ID: ContextMenuActionID, Hashable {
        let slug: String?
        var menuIdentifier: String { "chat.tab.context.persona." + (slug ?? "none") }
    }

    static func entry(current: String?, options: [ChatPersonaOption],
                      select: @escaping (ChatPersonaOption?) -> Void) -> ContextMenuEntry<ID> {
        var items: [ContextMenuEntry<ID>] = [
            .action(ContextMenuAction(id: ID(slug: nil), title: "None", checked: current == nil) { select(nil) }),
        ]
        if options.isEmpty {
            items.append(.action(ContextMenuAction(id: ID(slug: "loading"), title: "Loading personas\u{2026}",
                                                   disabledReason: "Personas load in the background; open this menu again.") {}))
        } else {
            items.append(.separator)
            for o in options {
                items.append(.action(ContextMenuAction(id: ID(slug: o.slug), title: o.title,
                                                       checked: current == o.slug) { select(o) }))
            }
        }
        return .submenu(title: "Persona", items: items)
    }

    /// Engines whose proxy delivers a persona (Go: PersonaDeliveryFor). A pick
    /// on any other engine changes the tab Role only. Restart-resume engines
    /// are queued through the same deferred restart as Claude.
    static let personaEngines: Set<String> = ["claude", "gemini", "codex", "antigravity"]

    static func restartsForPersona(engine: String) -> Bool { personaEngines.contains(engine) }

    /// Engines that apply a persona only when a conversation is CREATED. A pick on
    /// an open conversation there cannot apply, so the owner is offered an
    /// explicit new conversation (history not carried) or leaves it unchanged.
    static func fixesPersonaAtCreation(engine: String) -> Bool { engine == "antigravity" }

    /// Claude keeps the system prompt a session was created with and ignores a
    /// changed one on resume (live check 2026-11-12), so a swap on an open chat
    /// reaches it as a message. The owner is offered the clean alternative.
    static func swapsByMessage(engine: String) -> Bool { engine == "claude" }

    /// The plain swap notice for an open Claude chat. Never claims the old
    /// persona is gone: its instructions stay in the conversation history.
    static let swapNoticeClaude = "Applies on your next message; history is kept. Tool limits are enforced. "
        + "The new instructions are added to the conversation as a message; the earlier persona's instructions remain in history. "
        + "For a clean switch, start a new chat with this persona (history is not carried over)."

    static let newChatTitle = "Start a new chat with this persona?"
    static func newChatDetail(personaTitle: String) -> String {
        "Keeping this chat adds \(personaTitle)'s instructions to the conversation as a message, and tool limits are enforced, "
            + "but the earlier persona's instructions remain in the history and may still be followed. "
            + "A new chat with this persona applies it cleanly; this chat's history is not carried over."
    }
    static let newChatStart = "Start a new chat"
    static let newChatKeep = "Keep this chat"

    static let newConversationTitle = "Start a new conversation with this persona?"
    static func newConversationDetail(personaTitle: String, engine: String) -> String {
        ChatAgentPrefs.label(engine) + " fixes a persona when a conversation is created, so \(personaTitle) cannot be applied to this one. "
            + "Starting a new conversation applies it, but this conversation's history is not carried over. "
            + "Keeping this conversation leaves its current persona as it is."
    }
    static let newConversationStart = "Start new conversation"
    static let newConversationKeep = "Keep this conversation"
    /// What the user is told after a pick. The next-turn timing is the contract.
    /// `engine` is the tab's engine: where the proxy cannot deliver a persona the
    /// notice says the tab is Role-only instead of implying instructions apply.
    /// The exact enforcement grade is the engine's own, shown from its next
    /// hello (startNotice), never predicted here.
    static func feedback(_ option: ChatPersonaOption?, queued: Bool, loadout: String? = nil,
                         engine: String = "claude") -> String {
        guard let option else {
            if fixesPersonaAtCreation(engine: engine) {
                return "Persona cleared. " + ChatAgentPrefs.label(engine)
                    + " keeps the persona this conversation was created with; start a new conversation to drop it (history is not carried)."
            }
            return "Persona cleared. Applies on your next message."
        }
        if fixesPersonaAtCreation(engine: engine) {
            return "Persona: " + option.title + ". " + ChatAgentPrefs.label(engine)
                + " fixes a persona when a conversation is created. This conversation keeps what it has unless you start a new one (history is not carried)."
        }
        if !restartsForPersona(engine: engine) {
            return "Persona: " + option.title + ". " + ChatAgentPrefs.label(engine)
                + " receives the Role only; the persona's instructions and tool limits are not sent."
        }
        if queued && swapsByMessage(engine: engine) {
            return "Persona: " + option.title + ". " + swapNoticeClaude
                + (loadout.map { " Loadout: " + $0 + " (change it any time)." } ?? "")
        }
        return "Persona: " + option.title + ". "
            + (queued ? "Applies on your next message; history is kept."
                      : "Applies from this tab's next chat start.")
            + (loadout.map { " Loadout: " + $0 + " (change it any time)." } ?? "")
    }

    /// The notice shown when a chat process starts with a persona: the engine's
    /// own plain enforcement label (Go-computed, carried on the hello).
    static func startNotice(title: String, label: String) -> String {
        (title.isEmpty ? "" : title + ". ") + label
    }

    /// The tab chip tooltip lines for a persona (nil when the tab has none).
    static func chipDetail(title: String?, label: String?) -> String? {
        guard let title, !title.isEmpty else { return nil }
        guard let label, !label.isEmpty else { return "Persona: " + title + ". Applies when the chat starts." }
        return "Persona: " + title + "\n" + label
    }
}

/// A persona's optional default Loadout, applied to the TAB only when the owner
/// has not chosen one for it (Mission m-c34c201d). The Loadout stays separately
/// switchable: a later owner pick is never overridden, because a persona only
/// replaces a Loadout that a persona itself applied.
///
/// Flow: `request` (menu pick, no pane access) writes a pending marker and
/// posts `commandemWorkModeChanged`; the mounted pane consumes it (its existing
/// WorkMode handler, plus onAppear for an unmounted tab) and applies the mode
/// through its own pane-scope path, so the pane's live state stays the truth.
enum ChatTabPersonaLoadout {
    static let pendingPrefix = "commandem.chatTabPersonaLoadout."
    static let appliedPrefix = "commandem.chatTabPersonaLoadoutApplied."

    /// Pure rule. `paneActive` = the tab's current pane Loadout id (nil = none),
    /// `appliedByPersona` = the id a persona last applied here. Returns the
    /// Loadout id to apply, or nil.
    static func decide(personaDefault: String, paneActive: String?, appliedByPersona: String?,
                       resolve: (String) -> WorkMode?) -> String? {
        let want = personaDefault.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !want.isEmpty, let mode = resolve(want), mode.supportsPaneApplication else { return nil }
        if let active = paneActive, !active.isEmpty, active != appliedByPersona { return nil } // owner chose
        return mode.id
    }

    /// Resolves an id or (case-insensitive) name against known Loadouts.
    static func resolve(_ ref: String, in modes: [WorkMode]) -> WorkMode? {
        modes.first { $0.id == ref } ?? modes.first { $0.name.caseInsensitiveCompare(ref) == .orderedSame }
    }

    /// Menu side: queue a Loadout for the tab when the rule allows. Returns the
    /// Loadout's name when one was queued (for the user-facing notice).
    @discardableResult
    static func request(for option: ChatPersonaOption, project: String, preferenceKey: String,
                        defaults: UserDefaults = TestPrefsOverride.defaults,
                        modes: [WorkMode] = WorkModeStore.all()) -> String? {
        let ns = preferenceKey.isEmpty ? project : preferenceKey
        guard let id = decide(personaDefault: option.defaultLoadout,
                              paneActive: defaults.string(forKey: WorkModeStore.paneActiveKey(ns)),
                              appliedByPersona: defaults.string(forKey: appliedPrefix + ns),
                              resolve: { resolve($0, in: modes) }) else { return nil }
        defaults.set(id, forKey: pendingPrefix + ns)
        NotificationCenter.default.post(name: .commandemWorkModeChanged, object: nil)
        return modes.first { $0.id == id }?.name
    }

    /// Pane side: takes the pending Loadout for this tab (once) and remembers it
    /// as persona-applied so a later persona may replace it, but an owner pick
    /// (a different pane Loadout id) is respected.
    static func consume(namespace ns: String, defaults: UserDefaults = TestPrefsOverride.defaults,
                        modes: [WorkMode] = WorkModeStore.all()) -> WorkMode? {
        guard let id = defaults.string(forKey: pendingPrefix + ns) else { return nil }
        defaults.removeObject(forKey: pendingPrefix + ns)
        guard let mode = modes.first(where: { $0.id == id }), mode.supportsPaneApplication else { return nil }
        defaults.set(id, forKey: appliedPrefix + ns)
        return mode
    }
}

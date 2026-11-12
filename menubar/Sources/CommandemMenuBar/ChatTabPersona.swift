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
        if let s = slug(project: project, preferenceKey: preferenceKey) { env[envKey] = s }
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
        struct Template: Decodable { let slug: String; let name: String; let persona_role: String? }
        struct TemplateList: Decodable { let templates: [Template] }
        struct Def: Decodable { let slug: String; let name: String; let persona_role: String? }
        struct Entry: Decodable { let definitions: [Def]? }
        var bySlug: [String: ChatPersonaOption] = [:]
        if let data = templatesJSON?.data(using: .utf8),
           let list = try? JSONDecoder().decode(TemplateList.self, from: data) {
            for t in list.templates {
                guard let role = t.persona_role, !role.isEmpty else { continue }
                bySlug[t.slug] = ChatPersonaOption(slug: t.slug, name: t.name, role: role, source: "template")
            }
        }
        if let data = projectJSON?.data(using: .utf8),
           let entries = try? JSONDecoder().decode([Entry].self, from: data) {
            for d in entries.flatMap({ $0.definitions ?? [] }) {
                guard let role = d.persona_role, !role.isEmpty else { continue }
                bySlug[d.slug] = ChatPersonaOption(slug: d.slug, name: d.name, role: role, source: "project")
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

    /// What the user is told after a pick. The next-turn timing is the contract.
    static func feedback(_ option: ChatPersonaOption?, queued: Bool) -> String {
        guard let option else { return "Persona cleared. Applies on your next message." }
        return "Persona: " + option.title + ". "
            + (queued ? "Applies on your next message; history is kept."
                      : "Applies from this tab's next chat start.")
    }
}

import Foundation

/// The commandem CLI verb tree, loaded from the Go core (`commandem man --json`).
///
/// WHY THIS EXISTS. The composer's "/" menu carried NINE hand-picked dispatch
/// actions under "Commandem commands" (open/run/ack/snooze and friends). The
/// other ~127 verbs were unreachable from the app, and the hardcoded nine could
/// drift from the CLI with nothing to catch it (owner: "there are barely any of
/// the commandem cli commands -- I was expecting the whole tree").
///
/// So the tree is not restated Swift-side. The cobra command tree plus
/// verbGroupID are already the single source of truth for `commandem -h`, and
/// this reads exactly that. A verb added, renamed, or regrouped in Go shows up
/// here with no Swift change -- the same "shell owns no business logic"
/// contract the app has with `commandem stream`.
@MainActor
final class VerbCatalog {
    static let shared = VerbCatalog()

    struct Verb: Equatable {
        let name: String
        let short: String
        let group: String       // group id ("status", "dispatch", ...)
        let groupTitle: String  // human label
        let takesProject: Bool
    }

    /// Groups in the CLI's own display order, which is ordered by how often a
    /// user reaches for them -- preserved rather than re-sorted alphabetically
    /// so the menu and `commandem -h` scan the same way.
    static let groupOrder = ["status", "dispatch", "agent", "registry", "channels", "self"]

    private(set) var verbs: [Verb] = []
    private var loading = false

    /// Verbs bucketed by group, in `groupOrder`, each bucket name-sorted.
    /// Ungrouped verbs (cobra's "Additional Commands") land in a trailing
    /// "Other" bucket rather than being dropped -- a verb missing from
    /// verbGroupID is still a real verb.
    var grouped: [(title: String, verbs: [Verb])] { Self.group(verbs) }

    /// Pure, so the ordering rule is testable without mutating the singleton.
    static func group(_ verbs: [Verb]) -> [(title: String, verbs: [Verb])] {
        var out: [(String, [Verb])] = []
        for id in groupOrder {
            let inGroup = verbs.filter { $0.group == id }.sorted { $0.name < $1.name }
            if let title = inGroup.first?.groupTitle, !inGroup.isEmpty {
                out.append((title, inGroup))
            }
        }
        let rest = verbs.filter { $0.group.isEmpty }.sorted { $0.name < $1.name }
        if !rest.isEmpty { out.append(("Other", rest)) }
        return out
    }

    /// Load once per app run. The menu is built at click time on the main
    /// thread, so this must never be called from a render path -- callers fire
    /// it from .task/.onAppear and the menu renders whatever is cached (empty
    /// on the very first open, which simply omits the section).
    func loadIfNeeded(commandemPath: String?) {
        guard verbs.isEmpty, !loading else { return }
        loading = true
        Task { [weak self] in
            let r = await CommandemExec.capture(commandemPath: commandemPath, ["man", "--json"])
            let parsed = Self.parse(r.output)
            await MainActor.run {
                guard let self else { return }
                self.verbs = parsed
                self.loading = false
            }
        }
    }

    /// Pure decoder, split out so the wire contract is unit-testable. Decodes
    /// LOSSILY per the contract doctrine: an unknown key is ignored and a
    /// malformed entry drops one verb, never the whole menu.
    static func parse(_ json: String) -> [Verb] {
        guard let data = json.data(using: .utf8),
              let top = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let arr = top["verbs"] as? [[String: Any]] else { return [] }
        return arr.compactMap { v in
            guard let name = v["name"] as? String, !name.isEmpty else { return nil }
            return Verb(name: name,
                        short: v["short"] as? String ?? "",
                        group: v["group"] as? String ?? "",
                        groupTitle: v["group_title"] as? String ?? "",
                        takesProject: v["takes_project"] as? Bool ?? false)
        }
    }

    /// The command line a menu selection drafts.
    ///
    /// It is DRAFTED, never fired. The tree includes verbs that deploy, kill
    /// runs, serve a network surface, and start unattended agents; a menu that
    /// executed any of them on a single click would be a foot-gun, and most
    /// verbs need arguments a menu cannot guess anyway. Handing the user an
    /// editable line reuses the app's existing hand-off (chat.pendingDraft, the
    /// same path the roadmap and the review card use) and keeps the decision
    /// where it belongs.
    static func draft(for verb: Verb, project: String) -> String {
        verb.takesProject ? "commandem \(verb.name) \(project)" : "commandem \(verb.name)"
    }
}

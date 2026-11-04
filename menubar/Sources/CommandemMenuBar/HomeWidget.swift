import Foundation

struct HomeWidget: Identifiable, Equatable {
    /// compact = small controls; regular = natural; wide = spans both Home
    /// columns. None sets a minimum height: an empty section collapses so
    /// the masonry skips it.
    enum Size: String, CaseIterable { case compact, regular, wide }
    let id: String
    let title: String
    /// Retained for the layout tests' registry fixtures; not a layout floor.
    let minHeight: Double
    var sizes: [Size] = Size.allCases
    var defaultVisible: Bool = true
}

enum HomeWidgetRegistry {
    // ALL-PROJECTS HOME REDESIGN (Mission m-3e8cf49c, phase 1, 2026-11-04).
    // The default Home is now built from fixed, always-on elements (header,
    // Needs you, Working now, the vitals line, Start work, conditional chips,
    // and the collapsed Activity / Roadmap / hygiene lines). Every widget below
    // is therefore OPT-IN: `defaultVisible` is false for all of them, and each
    // stays reachable through Home's "Edit layout" / Customize menu and the
    // settings.toml `home_widgets` pref. Where each went:
    //   fleet, chats       -> merged into "Working now" (still opt-in as classic cards)
    //   inbox, stalled, branches, reminders
    //                      -> merged into "Needs you" / the reminders chip
    //   machine, monitors, messages, repos
    //                      -> now conditional chips + the hygiene line
    //   usage, spend       -> the Quota vital; Usage window; `commandem usage`
    //   committee, flow, memory
    //                      -> opt-in only (`commandem audit`, chat panes, `commandem recall`)
    //   nextaction         -> opt-in; the Roadmap section is collapsed on Home
    //   reviewqueue, buckets, usageblock, connectphone
    //                      -> the old Review tile, bucket tiles, bottom Usage
    //                         block and phone banner, kept as opt-in widgets
    static let all: [HomeWidget] = [
        HomeWidget(id: "fleet", title: "Fleet", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "committee", title: "Committee audit", minHeight: 120, defaultVisible: false),
        // "approvals" (a standalone widget duplicating the rich Allow/
        // Deny/Always approval rows already shown, Allow/Deny only, by
        // the "inbox" widget's own InboxWidgetDocument rendering) was
        // REMOVED 2026-10-28 (owner decision, Option C from the
        // menu-redundancy audit -- see docs/design-needs-you-view.md).
        // A saved layout naming "approvals" simply drops out via
        // HomeLayout.normalized()'s known-id filter; nothing crashes.
        HomeWidget(id: "chats", title: "Live chats", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "messages", title: "Messages", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "memory", title: "Recent lessons", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "flow", title: "Live flow", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "branches", title: "Branches", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "usage", title: "Usage", minHeight: 120, defaultVisible: false),
        // "inbox" is the classic "Inbox" card (its id is kept to preserve saved
        // layouts). The default Home's "Needs you" list supersedes it.
        HomeWidget(id: "inbox", title: "Inbox", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "nextaction", title: "Next action", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "stalled", title: "Stalled", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "repos", title: "Repositories", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "reminders", title: "Reminders", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "machine", title: "Machine and CLIs", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "monitors", title: "Monitors and deploys", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "spend", title: "Spend", minHeight: 120, defaultVisible: false),
        // Moved off the default page by the redesign; kept as opt-in widgets.
        HomeWidget(id: "reviewqueue", title: "Review queue", minHeight: 60, defaultVisible: false),
        HomeWidget(id: "buckets", title: "Project buckets", minHeight: 60, defaultVisible: false),
        HomeWidget(id: "usageblock", title: "Usage summary", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "connectphone", title: "Connect your phone", minHeight: 60, defaultVisible: false),
    ]
}

/// Order is array order. The same compact wire string is accepted by settings.toml.
struct HomeLayout: Equatable {
    static let key = "commandem.homeWidgets"
    struct Item: Identifiable, Equatable {
        let id: String
        var visible = true
        var size: HomeWidget.Size = .regular
    }
    var items: [Item]

    init(items: [Item] = []) { self.items = items }
    init(encoded: String) {
        items = encoded.split(separator: ",").compactMap { entry in
            let fields = entry.split(separator: ":", omittingEmptySubsequences: false)
            guard fields.count == 3, ["true", "false"].contains(fields[1]),
                  let size = HomeWidget.Size(rawValue: String(fields[2])) else { return nil }
            return Item(id: String(fields[0]), visible: fields[1] == "true", size: size)
        }
    }
    var encoded: String {
        items.map { "\($0.id):\($0.visible):\($0.size.rawValue)" }.joined(separator: ",")
    }
    func normalized(registry: [HomeWidget] = HomeWidgetRegistry.all) -> HomeLayout {
        var seen = Set<String>()
        let known = Set(registry.map(\.id))
        var result = items.filter { known.contains($0.id) && seen.insert($0.id).inserted }
        result += registry.filter { !seen.contains($0.id) }.map { Item(id: $0.id, visible: $0.defaultVisible) }
        return HomeLayout(items: result)
    }

    // MARK: - Versioned default-visibility migrations
    //
    // `normalized()` above only seeds a widget's `defaultVisible` the FIRST
    // time a layout ever sees it -- a widget already present (as `false`,
    // from an EARLIER default) is left alone, which is exactly why flipping
    // `HomeWidget.defaultVisible` alone does not reach an existing saved
    // layout (owner trigger, 2026-10-20: "show monitors, spend and machine
    // on Home by default"). This is the one-time catch-up for that case.
    //
    // The stored encoding carries only `id:visible:size` -- no "why is this
    // hidden" bit -- so an already-hidden widget is honestly
    // indistinguishable from a deliberate prior hide. Each migration is
    // therefore named to an EXACT, small id set rather than "restore every
    // default", and runs exactly once per installation (gated by the
    // persisted `migrationVersionKey`, bumped by the caller after applying);
    // a hide the user makes AFTER that version has run is never touched
    // again, because the version guard stops re-applying it.
    static let migrationVersionKey = "commandem.homeWidgetsMigrationVersion"
    static let currentMigrationVersion = 3
    /// version -> the widget ids that version turns on if still hidden.
    static let defaultVisibilityMigrations: [Int: Set<String>] = [
        1: ["monitors", "spend", "machine"], // owner decision 2026-10-20
    ]

    /// Migration 2 (all-projects Home redesign, 2026-11-04). The set of widgets
    /// that were visible by default before the redesign (after migration 1).
    /// A saved layout whose visible set is EXACTLY this has never been
    /// customised, so it adopts the new default (everything here hidden; the
    /// built-in Home elements replace them). A layout that differs in any way
    /// was shaped by the user and is left exactly as saved: order, sizes and
    /// visibility all survive. Either way the version is bumped once, so a
    /// widget the user turns on afterwards is never switched off again.
    /// Migration 3: the classic Inbox and Stalled cards duplicate the Needs you
    /// list, which is always on. Every saved layout hides them ONCE; a user who
    /// turns one back on afterwards has opted in explicitly and keeps it.
    static let coveredByNeedsYou: Set<String> = ["inbox", "stalled"]

    /// "Show classic widgets": the pre-redesign default set, minus the two
    /// that Needs you covers. Order and sizes are kept.
    func showingClassicWidgets() -> HomeLayout {
        var next = normalized()
        for i in next.items.indices {
            next.items[i].visible = Self.preRedesignDefaultVisible.contains(next.items[i].id)
                && !Self.coveredByNeedsYou.contains(next.items[i].id)
        }
        return next
    }

    static let preRedesignDefaultVisible: Set<String> = [
        "fleet", "committee", "chats", "messages", "memory", "flow", "branches",
        "usage", "inbox", "nextaction", "machine", "monitors", "spend",
    ]

    /// Pure: applies every migration strictly after `storedVersion` and up
    /// to `currentMigrationVersion`, turning on each named id that is
    /// PRESENT and currently hidden. A widget absent from `items` entirely
    /// is untouched here -- that is `normalized()`'s job, reading the
    /// registry's live `defaultVisible` for a widget this installation has
    /// never saved at all. Returns the possibly-updated layout and the
    /// version to persist; when nothing was pending, `layout` is `self` and
    /// `version` equals `storedVersion` (a no-op, so a caller can always
    /// write the returned version without a separate "did it change" check).
    func migratingDefaultVisibility(fromStoredVersion storedVersion: Int) -> (layout: HomeLayout, version: Int) {
        guard storedVersion < Self.currentMigrationVersion else { return (self, storedVersion) }
        var next = self
        for version in (storedVersion + 1)...Self.currentMigrationVersion {
            if version == 2 {
                let visible = Set(next.items.filter(\.visible).map(\.id))
                if visible == Self.preRedesignDefaultVisible {
                    for i in next.items.indices { next.items[i].visible = false }
                }
                continue
            }
            if version == 3 {
                for i in next.items.indices where Self.coveredByNeedsYou.contains(next.items[i].id) {
                    next.items[i].visible = false
                }
                continue
            }
            guard let ids = Self.defaultVisibilityMigrations[version] else { continue }
            for i in next.items.indices where ids.contains(next.items[i].id) && !next.items[i].visible {
                next.items[i].visible = true
            }
        }
        return (next, Self.currentMigrationVersion)
    }
    static func migrate(legacyOrder: String, legacyHidden: String = "",
                        registry: [HomeWidget] = HomeWidgetRegistry.all) -> HomeLayout {
        func list(_ raw: String) -> [String] {
            raw.split { $0 == "," || $0 == "\n" }.map { $0.trimmingCharacters(in: .whitespaces) }
        }
        let hidden = Set(list(legacyHidden))
        var layout = HomeLayout(items: (["inbox", "nextaction"] + list(legacyOrder)).map { Item(id: $0) }).normalized(registry: registry)
        for i in layout.items.indices where hidden.contains(layout.items[i].id) {
            layout.items[i].visible = false
        }
        return layout
    }
    func mounted(registry: [HomeWidget] = HomeWidgetRegistry.all) -> [Item] {
        normalized(registry: registry).items.filter(\.visible)
    }
    mutating func move(from offsets: IndexSet, to destination: Int) {
        guard destination >= 0, destination <= items.count,
              offsets.allSatisfy({ items.indices.contains($0) }) else { return }
        let moving = offsets.sorted().map { items[$0] }
        let target = destination - offsets.filter { $0 < destination }.count
        items = items.enumerated().filter { !offsets.contains($0.offset) }.map(\.element)
        items.insert(contentsOf: moving, at: target)
    }
    mutating func move(_ id: String, by delta: Int) {
        guard let index = items.firstIndex(where: { $0.id == id }),
              items.indices.contains(index + delta) else { return }
        let item = items.remove(at: index)
        items.insert(item, at: index + delta)
    }
    mutating func toggle(_ id: String) {
        guard let index = items.firstIndex(where: { $0.id == id }) else { return }
        items[index].visible.toggle()
    }
    mutating func resize(_ id: String, to size: HomeWidget.Size) {
        guard let index = items.firstIndex(where: { $0.id == id }) else { return }
        items[index].size = size
    }
}

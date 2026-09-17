import Foundation

/// Workbenches are HIDDEN from the sidebar; the parent project carries a
/// badge instead (owner, 2026-09-17: "the workbenches are complicating the
/// UI/UX" -- this SUPERSEDES the same-day subtree ask, which organized the
/// clutter instead of removing it; the subtree never landed).
///
/// A workbench (`commandem workbench new <agent> <project>`) is REGISTERED as
/// its own project on purpose -- that is how it gets its own agent-lock key,
/// the property that stops two agents colliding -- and the registry tags it
/// `agent-worktree`. Registration was designed; its VISIBILITY as a peer of
/// real projects in the sidebar was a side effect nobody decided on. This
/// keeps the registration (locks, dispatch, palette all still resolve it) and
/// changes only where the row is drawn.
///
/// Parent resolution is pure and deterministic: a workbench named
/// `<Base>-<agent>` belongs to the registered project `<Base>`; the LONGEST
/// registered name that is a strict dash-prefix wins, so `a-b-codex` nests
/// under `a-b` when both `a` and `a-b` exist. A workbench with no registered
/// base renders top-level as before (never dropped). Non-workbench projects
/// whose names happen to be dash-prefixed by another are never nested.
enum SidebarTree {
    static let workbenchTag = "agent-worktree"

    static func isWorkbench(_ p: CommandemProject) -> Bool {
        p.tags?.contains(workbenchTag) ?? false
    }

    /// The registered base project a workbench belongs under, or nil.
    static func parent(of p: CommandemProject, among all: [CommandemProject]) -> String? {
        guard isWorkbench(p) else { return nil }
        var best: String?
        for cand in all where cand.name != p.name && !isWorkbench(cand) {
            if p.name.hasPrefix(cand.name + "-"), (best.map { cand.name.count > $0.count } ?? true) {
                best = cand.name
            }
        }
        return best
    }

    /// Children keyed by parent name, in a stable name order.
    static func children(in all: [CommandemProject]) -> [String: [CommandemProject]] {
        var out: [String: [CommandemProject]] = [:]
        for p in all {
            if let parent = parent(of: p, among: all) { out[parent, default: []].append(p) }
        }
        for k in out.keys {
            out[k]!.sort { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
        }
        return out
    }

    /// Whether a project's SIDEBAR ROW is suppressed. Only a workbench whose
    /// parent is registered hides (an orphan keeps its row so it can never
    /// silently vanish), and an explicit search that matches the workbench's
    /// own name overrides the hide -- "type its name to find it" must keep
    /// working when the everyday list no longer shows it.
    static func rowHidden(_ p: CommandemProject, among all: [CommandemProject], search: String) -> Bool {
        guard parent(of: p, among: all) != nil else { return false }
        let q = search.trimmingCharacters(in: .whitespaces).lowercased()
        if !q.isEmpty && p.name.lowercased().contains(q) { return false }
        return true
    }

    /// The parent row's badge: how many workbenches it has, and whether any
    /// holds uncommitted work (the one state a hidden row must not hide).
    /// "To land" (committed but not on trunk) is not visible from the git
    /// snapshot (ahead/behind are vs origin, not trunk), so the badge is
    /// honest about what it can see: count + dirty.
    static func badge(for parent: CommandemProject, among all: [CommandemProject]) -> (count: Int, busy: Bool)? {
        let kids = children(in: all)[parent.name] ?? []
        guard !kids.isEmpty else { return nil }
        return (kids.count, kids.contains { $0.git?.dirty == true })
    }
}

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

    /// Research-harness projects (VAKRA spike arms, demo fixtures) register
    /// themselves so `commandem autopilot <name>` resolves, exactly like a
    /// workbench, and are just as much infrastructure rather than a project
    /// the user works on. Owner report 2026-09-24: vakra-spike-v2-* and
    /// p1-demo filled the sidebar mid-run and read as workbenches leaking.
    static let fixtureTag = "research-fixture"

    static func isFixture(_ p: CommandemProject) -> Bool {
        p.tags?.contains(fixtureTag) ?? false
    }

    /// Whether a project's SIDEBAR ROW is suppressed. A workbench whose parent
    /// is registered hides (an orphan keeps its row so it can never silently
    /// vanish); a research fixture always hides. An explicit search that
    /// matches the project's own name overrides both -- "type its name to find
    /// it" must keep working when the everyday list no longer shows it -- and
    /// `showInfra` (Settings > Sidebar, "Show workbenches and research
    /// fixtures") turns the hide off entirely.
    static func rowHidden(_ p: CommandemProject, among all: [CommandemProject],
                          search: String, showInfra: Bool = false) -> Bool {
        if showInfra { return false }
        guard isFixture(p) || parent(of: p, among: all) != nil else { return false }
        let q = search.trimmingCharacters(in: .whitespaces).lowercased()
        if !q.isEmpty && p.name.lowercased().contains(q) { return false }
        return true
    }

    // No parent BADGE: a workbench's everyday state is not the user's concern
    // (owner, 2026-09-17: "why do we need the badges to be visible?"). The one
    // state that IS -- a workbench with unlanded commits that needs the user
    // to land or resolve a conflict -- is surfaced Go-side through the normal
    // ATTENTION bucket on the base project (rules.workbenchNeedsLand), so it
    // rides the mechanism the user already scans and shows nothing when clean.
}

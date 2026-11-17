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
    // The branch `commandem workbench new` puts a lane on (workbench.
    // BranchFor / workbench.BranchPrefix, Go-side) -- unconditional, unlike
    // the tag, so it is the DEFENSIVE fallback signal: if a future Go
    // change ever stops tagging a lane (or a lane predates the tag), its
    // branch still names it. Checked via an OR with the tag, never a
    // replacement for it -- a lane that is somehow on a non-"agent/" branch
    // but still tagged must stay recognized too.
    static let workbenchBranchPrefix = "agent/"
    // Mirrors internal/workbench.isLaneProject's OWN path fallback
    // (Mission 800, 2026-10-14): a lane's working_dir is always a sibling
    // of its base repo under a `worktrees/` dir (DirFor, Go-side), so the
    // Go core treats "parent directory literally named worktrees" as
    // lane-equivalent to the tag even with no git info at all. Kept in
    // lockstep with the branch-prefix check (an OR, not a replacement) so
    // Swift never disagrees with Go about which rows are lanes.
    static let workbenchDirName = "worktrees"

    static func isWorkbench(_ p: CommandemProject) -> Bool {
        if p.tags?.contains(workbenchTag) ?? false { return true }
        if p.git?.branch?.hasPrefix(workbenchBranchPrefix) ?? false { return true }
        return isLaneDirPath(p.workingDir)
    }

    /// True when `dir`'s PARENT directory is named "worktrees", matching
    /// workbench.DirFor's layout exactly (a SIBLING of the base repo, never
    /// a subdirectory of it) -- the same `isLaneDirPath` check Go runs.
    private static func isLaneDirPath(_ dir: String) -> Bool {
        guard !dir.isEmpty else { return false }
        // Go's fallback is lexical filepath cleaning. Foundation URL
        // standardization can consult the filesystem, including from a body.
        var parts: [Substring] = []
        for part in dir.split(separator: "/") {
            if part == "." { continue }
            if part == ".." {
                if let last = parts.last, last != ".." { parts.removeLast() }
                else if !dir.hasPrefix("/") { parts.append(part) }
            } else { parts.append(part) }
        }
        return parts.count >= 2 && parts[parts.count - 2] == workbenchDirName
    }

    /// Prepare once on project publication; render paths only read this value.
    struct Projection: Equatable {
        let workbenchNames: Set<String>
        let fixtureNames: Set<String>
        let parentByName: [String: String]
        let counts: [String: Int]

        init(_ projects: [CommandemProject]) {
            let lanes = Set(projects.filter(SidebarTree.isWorkbench).map(\.name))
            workbenchNames = lanes
            fixtureNames = Set(projects.filter(SidebarTree.isFixture).map(\.name))
            let bases = projects.filter { !lanes.contains($0.name) }.map(\.name)
            var parents: [String: String] = [:]
            for lane in lanes {
                parents[lane] = bases.filter { lane.hasPrefix($0 + "-") }
                    .max { $0.count == $1.count ? $0 > $1 : $0.count < $1.count }
            }
            parentByName = parents
            if projects.contains(where: { $0.workbenchCount != nil }) {
                var wire: [String: Int] = [:]
                for project in projects {
                    if let count = project.workbenchCount, count > 0 { wire[project.name] = count }
                }
                counts = wire
            } else {
                counts = parents.values.reduce(into: [:]) { $0[$1, default: 0] += 1 }
            }
        }

        func rowHidden(_ project: CommandemProject, search: String, showInfra: Bool = false,
                       expandedParents: Set<String> = []) -> Bool {
            if showInfra { return false }
            let parent = parentByName[project.name]
            guard fixtureNames.contains(project.name) || parent != nil else { return false }
            let query = search.trimmingCharacters(in: .whitespaces).lowercased()
            if !query.isEmpty && project.name.lowercased().contains(query) { return false }
            if let parent, expandedParents.contains(parent) { return false }
            return true
        }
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
    /// fixtures") turns the hide off entirely. `expandedParents` is the LOCAL,
    /// per-project counterpart to that global toggle (the "N workbenches"
    /// affordance below): a workbench whose parent name is in the set shows,
    /// even with showInfra off and no matching search.
    static func rowHidden(_ p: CommandemProject, among all: [CommandemProject],
                          search: String, showInfra: Bool = false,
                          expandedParents: Set<String> = []) -> Bool {
        if showInfra { return false }
        guard isFixture(p) || parent(of: p, among: all) != nil else { return false }
        let q = search.trimmingCharacters(in: .whitespaces).lowercased()
        if !q.isEmpty && p.name.lowercased().contains(q) { return false }
        if let parentName = parent(of: p, among: all), expandedParents.contains(parentName) {
            return false
        }
        return true
    }

    // PARENT BADGE, revisited (2026-10-14): the 2026-09-17 "no badge" call
    // was specifically against showing a workbench's ongoing dynamic STATE
    // (ahead/behind/dirty) on the parent row -- that stays out, and still
    // rides the ATTENTION bucket (rules.workbenchNeedsLand) when it
    // actually needs you, per the comment this replaces. What's added now
    // is narrower: a STATIC count ("N workbenches") on a parent that has
    // any, purely a discoverability affordance for a lane the right-click
    // "Workbenches" menu (rowMenu, CommandemWindow.swift) already offers
    // but gives no visual cue exists. Tapping it expands that ONE parent's
    // children inline (expandedParents above) without touching the global
    // Settings toggle -- see ProjectRow.workbenchCount / CommandemWindow's
    // expandedWorkbenchParents.
}

/// SidebarWorkbenchCounts resolves the per-base-project lane count backing
/// the "N workbenches" chip -- GO-AUTHORITATIVE when available.
///
/// Mission 800 (2026-10-14) added `project.Project.WorkbenchCount`
/// (wire key `workbench_count`), computed Go-side by the SAME
/// mergeWorkbenchState pass that already walks every lane for the
/// UnlandedWorkbenches signal -- free, no second scan, and immune to any
/// future drift between Go's lane-identity rule and SidebarTree's mirror
/// of it. Prefer it; fall back to the client-side SidebarTree.children
/// tally ONLY when every project in the snapshot decodes workbenchCount as
/// nil, i.e. an older commandem binary that predates the field (the same
/// forward-compat posture every other additive wire field in this app
/// uses). A real, workbench-free registry and a stale binary both look
/// like "nothing reports a count" from the wire alone; the fallback computes
/// the honest zero-or-more answer client-side either way, so this can't
/// silently under- or over-count.
enum SidebarWorkbenchCounts {
    static func compute(_ projects: [CommandemProject]) -> [String: Int] {
        if projects.contains(where: { $0.workbenchCount != nil }) {
            var out: [String: Int] = [:]
            for p in projects {
                if let c = p.workbenchCount, c > 0 { out[p.name] = c }
            }
            return out
        }
        return SidebarTree.children(in: projects).mapValues(\.count)
    }
}

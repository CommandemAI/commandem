import Foundation

// Shared significance classification for an activity-shaped event: feature
// work and anything needing attention render at full weight; routine
// maintenance folds away. ONE heuristic lives here so the Home feed
// (CommandemActivity.Event, which carries the Go lane's additive
// `significance` field) and the project-news reader (the generated
// ProjectNewsEvent, which does not carry that field yet) classify a commit
// the same way instead of two copies that can silently drift.
//
// Trigger: audit 2026-10-20 found every commit treated as significant, so
// the feed and project news both filled up with docs/test bookkeeping
// commits, drowning the feature work they exist to surface.
enum ActivitySignificance: String, Equatable {
    case feature, maintenance, attention

    /// `significance` is the Go-reported value when present (nil on an
    /// older binary, or an unrecognized string -- both fall through to the
    /// heuristic below rather than erroring). `title`/`kind`/`ok` are
    /// always real fields on both event shapes, so the fallback works
    /// whether or not the wire carries the new field yet.
    static func classify(kind: String, title: String, ok: Bool?, significance: String?) -> ActivitySignificance {
        if let significance, let known = ActivitySignificance(rawValue: significance) { return known }
        if kind == "check" {
            if ok == false { return .attention }
            let t = title.lowercased()
            return (t.contains("recover") || t.contains("fail") || t.contains("error")) ? .attention : .maintenance
        }
        if ok == false { return .attention } // a failed run/deploy always needs a look
        if kind == "commit" { return fromConventionalCommit(title) }
        return .feature // run/deploy and anything unrecognized default to full weight
    }

    private static let maintenanceTypes: Set<String> = ["docs", "test", "chore", "style", "refactor"]
    private static let featureTypes: Set<String> = ["feat", "fix", "perf"]

    /// Parses a Conventional Commits header ("type(scope)!: subject") off
    /// the commit title. A non-conventional or unrecognized-type title
    /// defaults to `.feature` -- staying silent (full weight) is safer than
    /// guessing a real commit is routine noise.
    static func fromConventionalCommit(_ title: String) -> ActivitySignificance {
        guard let colon = title.firstIndex(of: ":") else { return .feature }
        var head = String(title[title.startIndex..<colon])
        if head.hasSuffix("!") { head.removeLast() } // breaking-change marker
        if let paren = head.firstIndex(of: "(") { head = String(head[..<paren]) }
        let t = head.trimmingCharacters(in: .whitespaces).lowercased()
        if maintenanceTypes.contains(t) { return .maintenance }
        if featureTypes.contains(t) { return .feature }
        return .feature
    }
}

extension CommandemActivity.Event {
    var classifiedSignificance: ActivitySignificance {
        ActivitySignificance.classify(kind: kind, title: title, ok: ok, significance: significance)
    }
}

/// The user-facing significance FILTER over the Home feed / project-news
/// region -- distinct from `ActivitySignificance` itself (which classifies
/// ONE event). Client-side only, by design: a parallel Go lane is adding
/// matching `--significance`/`--kind`/`--exclude-tag` CLI flags, but this
/// filter works entirely off events already decoded (or heuristically
/// classified) locally, so it never depends on that CLI surface shipping
/// or matching exactly.
enum ActivitySignificanceFilter: String, CaseIterable, Equatable {
    case all, features, attention

    var label: String {
        switch self {
        case .all: return "All"
        case .features: return "Features"
        case .attention: return "Needs attention"
        }
    }

    /// Whether this selection admits an event of the given classification.
    /// `showMaintenance` only has an effect under `.all` -- `.features`/
    /// `.attention` are each already a single classification, so maintenance
    /// is never reachable there regardless of the toggle.
    func admits(_ s: ActivitySignificance, showMaintenance: Bool) -> Bool {
        switch self {
        case .all: return s != .maintenance || showMaintenance
        case .features: return s == .feature
        case .attention: return s == .attention
        }
    }

    /// Filters a project-news row list by this selection -- shared by
    /// `ProjectNewsCard` so the Roadmap news region's compact filter uses
    /// the exact same admission rule as the Home feed. Reads the generated
    /// `ProjectNewsEvent.significance` field directly (Mission: m-6719091c;
    /// the field has carried Go's real classification since the committee
    /// audit shipped it -- this used to pass `nil` here, duplicating the
    /// title/kind/ok heuristic as a SECOND classifier that could silently
    /// drift from Go's own `internal/activity.ClassifySignificance`). The
    /// heuristic fallback inside `classify` still applies when `significance`
    /// is empty/unrecognized (an older CLI, or a kind the Go classifier left
    /// unclassified on purpose).
    func filterProjectNewsRows(_ rows: [ProjectNewsRow], showMaintenance: Bool) -> [ProjectNewsRow] {
        rows.filter { row in
            let c = ActivitySignificance.classify(kind: row.event.kind, title: row.event.title,
                                                  ok: row.event.ok, significance: row.event.significance)
            return admits(c, showMaintenance: showMaintenance)
        }
    }
}

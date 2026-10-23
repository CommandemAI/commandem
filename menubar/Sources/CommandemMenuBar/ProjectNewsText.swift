import Foundation

enum ProjectNewsAllocation {
    /// Below this, there is no room for a readable news strip at all.
    private static let hiddenFloor: CGFloat = 288
    /// Below this, show only the small fixed compact strip.
    private static let compactFloor: CGFloat = 420
    static let compactHeight: CGFloat = 48
    /// `ProjectNewsCard` reads `compact: height < 100` (ProjectNewsRegion.swift)
    /// to decide whether to render the real scrollable news document or a
    /// one-line summary strip with no document at all. ONE point above that
    /// threshold, named so the two call sites can't silently drift apart.
    private static let expandedFloor: CGFloat = 101

    /// The available region excludes the existing Roadmap header. These are
    /// proposal-driven allocations, never document fitting-size measurements.
    ///
    /// Owner request 2026-10-21: "the project news section is too small, it
    /// should be half the size." At and above `compactFloor`, news claims
    /// HALF of the available pane height, floored at `expandedFloor` so the
    /// half rule can never accidentally flip the card into compact mode.
    ///
    /// REVISED (coordinator review, same day): an earlier version of this
    /// also reserved a `minimumRoadmapHeight` floor for the Roadmap content
    /// below news, discovered necessary because a mounted-fixture OCR probe
    /// showed the "Add task..." field pushed below the fold at a smaller
    /// floor. That floor is DROPPED here: the Roadmap content below news is
    /// a normal scrolling document (`RoadmapView.body_`'s `ScrollView`), not
    /// a fixed-height region that can run out of room -- a control below the
    /// fold is reachable by scrolling, same as any other list content. A
    /// reserved floor that halves the box at typical window sizes
    /// contradicted the owner's actual ask ("too small, make it half"), so
    /// the simpler, truer-to-half rule stands: `available / 2`, floored only
    /// at `expandedFloor` to stay out of compact mode.
    enum Tier: Equatable { case hidden, compact, expanded }

    /// Shared with the native resizable host; this classification never reads
    /// document fitting size and does not overwrite saved expanded shares.
    static func tier(available: CGFloat) -> Tier {
        guard available.isFinite, available >= hiddenFloor else { return .hidden }
        return available < compactFloor ? .compact : .expanded
    }

    static func height(available: CGFloat) -> CGFloat {
        switch tier(available: available) {
        case .hidden: return 0
        case .compact: return compactHeight
        case .expanded: return max(expandedFloor, available / 2)
        }
    }
}

enum ProjectNewsText {
    struct Slice { let value: String; let truncated: Bool; let scalarVisits: Int }

    /// Bound physical text before TextKit sees it. Character-count prefixes can
    /// retain an enormous combining sequence even when their count is one.
    static func slice(_ input: String, bytes cap: Int) -> Slice {
        guard cap > 0 else { return Slice(value: "", truncated: !input.isEmpty, scalarVisits: 0) }
        func cost(_ scalar: Unicode.Scalar) -> Int {
            switch scalar.value { case 0...0x7f: return 1; case 0...0x7ff: return 2
            case 0...0xffff: return 3; default: return 4 }
        }
        var output = "", used = 0, visits = 0, truncated = false
        for original in input.unicodeScalars {
            visits += 1
            let scalar: Unicode.Scalar = original.properties.generalCategory == .control
                || CharacterSet.newlines.contains(original) ? " " : original
            let size = cost(scalar)
            if used + size > cap { truncated = true; break }
            output.unicodeScalars.append(scalar); used += size
        }
        if truncated, cap >= 3 {
            while used + 3 > cap, let removed = output.unicodeScalars.popLast() { used -= cost(removed) }
            output += "…"
        }
        return Slice(value: output, truncated: truncated, scalarVisits: visits)
    }

    static func sourceURL(_ raw: String?) -> URL? {
        guard let raw else { return nil }
        let bounded = slice(raw, bytes: 2048)
        guard !bounded.truncated, bounded.value == raw,
              let url = URL(string: raw), let scheme = url.scheme?.lowercased(),
              ["https", "http"].contains(scheme), !(url.host ?? "").isEmpty,
              url.user == nil, url.password == nil else { return nil }
        return url
    }
}

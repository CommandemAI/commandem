import Foundation

enum ProjectNewsAllocation {
    /// Below this, there is no room for a readable news strip at all.
    private static let hiddenFloor: CGFloat = 288
    /// Below this, show only the small fixed compact strip.
    private static let compactFloor: CGFloat = 420
    private static let compactHeight: CGFloat = 48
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
    static func height(available: CGFloat) -> CGFloat {
        guard available.isFinite else { return 0 }
        if available < hiddenFloor { return 0 }
        if available < compactFloor { return compactHeight }
        return max(expandedFloor, available / 2)
    }

    /// `height(available:)`, further bounded so the Roadmap content BELOW
    /// news (the mission editor's own ScrollView, or the glance list) keeps
    /// at least `minimumContentHeight` of its own room.
    ///
    /// Trigger (2026-10-22): the "no floor" decision recorded on
    /// `height(available:)` above assumed a control pushed below the fold
    /// stays "reachable by scrolling, same as any other list content" --
    /// but at a typical 1200x800 window (`available` ~700), half-pane news
    /// (~350) left the mission editor's own ScrollView only ~290-360pt of
    /// VERTICAL ROOM, and for a project with few retained news items the
    /// card forced that full half-pane height anyway (an unconditional
    /// `.frame(height:)` in ProjectNewsRegion.swift, independent of actual
    /// content), so the selected mission's own controls (its "Add task…"
    /// field) rendered entirely outside the visible window -- not merely
    /// "below a scroll fold" but OFF THE CAPTURED FRAME, confirmed by three
    /// regressed tests whose OCR-based opener
    /// (`ProjectNewsTaskFieldOpener`) found zero matches for "Add task…"
    /// (`ProjectNewsDraftContinuityTests.testPrimaryTaskDraft...`,
    /// `.testFullCompanionTaskDraft...`, `ProjectNewsMountedTests.
    /// testNewsReceivePreservesTheLiveTaskDraftAndFirstResponder`) and by a
    /// mounted-fixture screenshot showing the card's own background
    /// spanning ~330pt for a single retained row with ~220pt of empty
    /// space inside it.
    ///
    /// `minimumContentHeight` has no default -- every caller states its own
    /// reservation explicitly. RoadmapView.swift's two live call sites both
    /// pass 600, re-derived from (not merely copied off) the 480 an EARLIER
    /// revision of this file's own `height(available:)` once reserved,
    /// "discovered necessary via a mounted-fixture OCR probe" per that
    /// revision's own comment: re-running that same probe against THIS
    /// regression found 480 insufficient (the "Add task…" target was still
    /// cut off by one row at a typical 1200x800 window -- the chrome ABOVE
    /// the Missions list, pulse stats/Next banner/Engineering health/
    /// Campaigns, is real content this reservation must also cover, not
    /// just one mission row), while 600 cleared it. This lives as a
    /// SEPARATE, explicitly-named function rather than restoring the
    /// reservation inside `height(available:)` itself, so the "exactly half
    /// everywhere" contract `ProjectNewsTextTests` pins on the plain
    /// formula stays intact (the news card still computes/reports its full
    /// half-pane allocation; only the two live call sites that must also
    /// leave room for content below news take the capped value). This still
    /// keeps the owner's "too small, make it half" intent: news reaches
    /// true half on any window tall enough to spare both, and a
    /// content-sparse project no longer forces that half regardless of what
    /// it has to show (ProjectNewsCard's own `maxRows`/row-count-driven
    /// document still decides how much of the allocation is actually used).
    static func height(available: CGFloat, reservingContentHeight minimumContentHeight: CGFloat) -> CGFloat {
        let allocation = height(available: available)
        guard available.isFinite else { return allocation }
        // Only the EXPANDED (half-pane) allocation needs capping for room
        // below it -- hidden (0) and the fixed compact strip (48) are
        // already small on purpose and must never be pushed smaller (or
        // to zero) by this reservation; a short/compact window was never
        // the case this regression happened in. Floored at `expandedFloor`
        // for the same reason `height(available:)` itself floors there:
        // staying out of the dead zone between compact (48) and
        // `ProjectNewsCard`'s own `compact: height < 100` threshold.
        guard allocation > compactHeight else { return allocation }
        return min(allocation, max(expandedFloor, available - minimumContentHeight))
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

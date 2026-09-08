import Foundation

/// Slices a unified diff down to the files of ONE intent group -- the
/// "intent-groups-as-diff-lens" half of the change-review card.
///
/// WHY: the card already tells you a change set has (say) four intents, but
/// answering "show me just that one" meant scrolling the whole raw diff and
/// matching paths by eye. The grouping is only useful as a NAVIGATION
/// affordance if you can act on it.
///
/// Pure + string-in/string-out on purpose: the slice is unit-testable without
/// a view, and the result is still a unified diff, so it feeds the SAME
/// renderer (DiffText / RawDiffScrollView) with no second code path.
enum DiffLens {

    /// The outcome of a slice. `unmatched` is load-bearing: the file paths
    /// come from a MODEL, so they can name a file that is not in the diff at
    /// all (a hallucination, a rename, or a path spelled differently). A lens
    /// that silently showed less than it claimed would be worse than no lens,
    /// so the caller is told what it could not find and can say so.
    struct Slice: Equatable {
        var diff: String
        var matchedFiles: [String]    // b-side paths actually kept, in diff order
        var unmatched: [String]       // claimed paths that matched no section
        var totalFiles: Int           // sections in the input, for "N of M"
    }

    /// Split a unified diff into (bPath, sectionText) pairs.
    ///
    /// Sections start at `diff --git`. Anything before the first one (git
    /// rarely emits it, but a caller may prepend context) is dropped rather
    /// than misattributed to the first file.
    static func sections(_ diff: String) -> [(path: String, text: String)] {
        var out: [(String, String)] = []
        var path = ""
        var buf: [String] = []
        func flush() {
            if !buf.isEmpty && !path.isEmpty { out.append((path, buf.joined(separator: "\n"))) }
            buf = []
        }
        for line in diff.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
            if line.hasPrefix("diff --git ") {
                flush()
                // "diff --git a/x b/x" -- take the b-side. A path containing
                // " b/" itself would fool a first-match split, so scan from the
                // END, which is where the b-side always is.
                path = line.components(separatedBy: " b/").last ?? ""
                buf = [line]
            } else if !buf.isEmpty {
                buf.append(line)
            }
        }
        flush()
        return out
    }

    /// Does a diff's b-side path satisfy a claimed path?
    ///
    /// Tolerant BY DESIGN, in three widening rungs, because a model returns
    /// whatever spelling it saw in the diff header: exact, then suffix on a
    /// path boundary ("agents/chat.go" for "internal/agents/chat.go"), then
    /// bare basename. The basename rung CAN over-match when a repo holds two
    /// files of the same name -- accepted deliberately: for a lens, showing one
    /// extra file is a much smaller failure than showing an empty pane, and the
    /// banner always states how many of the total are on screen.
    static func matches(diffPath: String, claimed: String) -> Bool {
        let c = claimed.trimmingCharacters(in: .whitespaces)
            .trimmingCharacters(in: CharacterSet(charactersIn: "`\"'"))
        guard !c.isEmpty else { return false }
        if diffPath == c { return true }
        if diffPath.hasSuffix("/" + c) { return true }
        // Leading "./" or "a/"-style prefixes on the claimed path.
        let stripped = c.hasPrefix("./") ? String(c.dropFirst(2)) : c
        if diffPath == stripped || diffPath.hasSuffix("/" + stripped) { return true }
        return (diffPath as NSString).lastPathComponent == (stripped as NSString).lastPathComponent
    }

    /// Keep only the sections whose path satisfies one of `files`.
    ///
    /// An EMPTY `files` means "no lens" and returns the diff untouched -- the
    /// caller's clear-the-lens path, so it never needs a second branch.
    static func slice(_ diff: String, toFiles files: [String]) -> Slice {
        let secs = sections(diff)
        guard !files.isEmpty else {
            return Slice(diff: diff, matchedFiles: secs.map(\.path),
                         unmatched: [], totalFiles: secs.count)
        }
        var kept: [(path: String, text: String)] = []
        var used = Set<Int>()
        for s in secs where files.contains(where: { matches(diffPath: s.path, claimed: $0) }) {
            kept.append(s)
        }
        // Which CLAIMS found nothing (distinct from which sections were kept --
        // one claim can match several sections and several claims one section).
        for (i, f) in files.enumerated()
        where secs.contains(where: { matches(diffPath: $0.path, claimed: f) }) {
            used.insert(i)
        }
        let unmatched = files.enumerated().filter { !used.contains($0.offset) }.map(\.element)
        return Slice(diff: kept.map(\.text).joined(separator: "\n"),
                     matchedFiles: kept.map(\.path),
                     unmatched: unmatched,
                     totalFiles: secs.count)
    }

    /// The one-line banner shown above a lensed diff. Always states the
    /// denominator, and never hides a claim it could not resolve.
    static func banner(intent: String, slice: Slice) -> String {
        var s = "\(intent) \u{00B7} \(slice.matchedFiles.count) of \(slice.totalFiles) files"
        if !slice.unmatched.isEmpty {
            s += " \u{00B7} not in this diff: " + slice.unmatched.joined(separator: ", ")
        }
        return s
    }
}

import Foundation

// Fuzzy is a small fzf-style subsequence matcher for the app's file surfaces
// (@-file mentions, the file-tree filter). Previously these used a plain
// substring `contains`, so "userhel" wouldn't find "user_helpers.swift" and
// results weren't ranked. This scores a subsequence match with bonuses for
// consecutive runs, word/segment boundaries, and start-of-string, and a mild
// length penalty -- so the closest match ranks first, the Cursor Cmd-P reflex.
enum Fuzzy {
    // score returns a match score if every char of `query` appears in `text`
    // in order (case-insensitive), else nil.
    static func score(_ query: String, _ text: String) -> Int? {
        if query.isEmpty { return 0 }
        let q = Array(query.lowercased())
        let t = Array(text.lowercased())
        guard q.count <= t.count else { return nil }

        var qi = 0
        var total = 0
        var lastMatch = -2
        for (ti, ch) in t.enumerated() {
            guard qi < q.count, ch == q[qi] else { continue }
            var bonus = 1
            if ti == lastMatch + 1 { bonus += 3 }        // consecutive run
            if ti == 0 {
                bonus += 5                                // start of string
            } else {
                let prev = t[ti - 1]
                if prev == "/" || prev == "_" || prev == "-" || prev == "." || prev == " " {
                    bonus += 4                            // segment/word boundary
                }
            }
            total += bonus
            lastMatch = ti
            qi += 1
        }
        guard qi == q.count else { return nil }
        total -= t.count / 20                             // prefer shorter, less-noisy matches
        return total
    }

    // rank returns the candidates that fuzzy-match `query`, best first, capped
    // at `limit`. An empty query returns the head of the input unchanged.
    static func rank(_ query: String, _ candidates: [String], limit: Int = 50) -> [String] {
        let q = query.trimmingCharacters(in: .whitespaces)
        if q.isEmpty { return Array(candidates.prefix(limit)) }
        return candidates
            .compactMap { c in score(q, c).map { (c, $0) } }
            .sorted { $0.1 != $1.1 ? $0.1 > $1.1 : $0.0.count < $1.0.count }
            .prefix(limit)
            .map { $0.0 }
    }

    // matches reports whether `query` fuzzy-matches `text` (for filter
    // predicates that only need a yes/no, not a rank).
    static func matches(_ query: String, _ text: String) -> Bool {
        score(query, text) != nil
    }
}

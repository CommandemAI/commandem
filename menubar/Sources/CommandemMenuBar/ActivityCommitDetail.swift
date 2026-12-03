import SwiftUI

/// What the Log's commit detail says when it cannot show the commit, and how
/// the patch becomes one text document. Pure and synchronous: the view owns
/// the `git show` calls, this owns the words and the document.
enum ActivityCommitDetail {
    /// Why a commit's detail cannot even be tried, or nil when it can.
    static func blocker(workingDir: String?, sha: String?) -> String? {
        guard let dir = workingDir, !dir.isEmpty else {
            return "This project's folder is not known here, so the commit cannot be read."
        }
        guard let sha, !sha.isEmpty else {
            return "This entry does not name a commit to read."
        }
        return nil
    }

    /// Shown when `git show --stat` fails.
    static func unreadable(sha: String, workingDir: String) -> String {
        "Could not read commit \(sha) in \(workingDir)."
    }

    /// Shown when the header read but the patch did not.
    static let patchUnreadable = "The changed files are listed above, but the patch could not be read."

    /// The patch as ONE document, capped at `cap` lines (a read cap is not a
    /// render cap, so the cap lives here).
    static func patchDocument(lines: [String], cap: Int) -> (document: AttributedString, truncated: Bool) {
        let truncated = lines.count > cap
        let shown = truncated ? Array(lines.prefix(cap)) : lines
        var out = AttributedString()
        for (i, l) in shown.enumerated() {
            var a = AttributedString(l + (i < shown.count - 1 ? "\n" : ""))
            a.foregroundColor = lineColor(l)
            out += a
        }
        return (out, truncated)
    }

    static func lineColor(_ l: String) -> Color {
        if l.hasPrefix("+") && !l.hasPrefix("+++") { return StatusPalette.good }
        if l.hasPrefix("-") && !l.hasPrefix("---") { return StatusPalette.bad }
        if l.hasPrefix("@@") { return Color.accentColor }
        if l.hasPrefix("diff ") || l.hasPrefix("index ") { return .secondary }
        return .primary
    }
}

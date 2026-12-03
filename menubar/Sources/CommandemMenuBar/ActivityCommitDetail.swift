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
}

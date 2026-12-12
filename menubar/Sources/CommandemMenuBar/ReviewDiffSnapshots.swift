#if DEBUG
import SwiftUI

// Snapshot cases for the Review diff pane (review redesign lane C): populated
// at 1024 and 1440 in light and dark, plus empty, error, truncated and binary
// at 1024 dark. Fixture data only, rendered off-screen.
// COMMANDEM_SNAPSHOT_ONLY=review-diff renders just these.

enum ReviewDiffSnapshotCatalog {
    static let widths: [CGFloat] = [1024, 1440]
    static let states = ["empty", "error", "truncated", "binary"]

    static var names: [String] {
        var out: [String] = []
        for width in widths {
            for scheme in ["light", "dark"] { out.append("review-diff-populated-\(Int(width))-\(scheme).png") }
        }
        return out + states.map { "review-diff-\($0)-1024-dark.png" }
    }

    static let items: [ReviewDiffPaneItem] = [
        ReviewDiffPaneItem(id: "i1", project: "Harbor API", headline: "Fix retry race in the dispatcher",
                           age: "14m", stat: "3 files +52 -3", trustState: "verified",
                           trustLabel: "Verified by check",
                           knownBy: "Check failed on base (commit not recorded), passed on 4319a5c",
                           agentSays: "Retry now waits for the lock before dispatching.",
                           mission: "Harbor retry"),
        ReviewDiffPaneItem(id: "i2", project: "ReleaseDemo", headline: "Advance roadmap Mission",
                           age: "4m", stat: "1 file +1 -0", trustState: "verified",
                           trustLabel: "Verified", knownBy: "Known by a passing check on the work",
                           mission: "ReleaseDemo"),
        ReviewDiffPaneItem(id: "i3", project: "Kiosk Sketch", headline: "Rework the idle screen",
                           age: "1h", stat: "check failed", trustState: "failed",
                           trustLabel: "Not verified", knownBy: "The check failed on the work",
                           canMerge: false, missingHalf: "Missing: a passing check on the work."),
    ]

    static let patch = """
    @@ -40,7 +40,9 @@ func Check(ctx context.Context) error {
     	base := baseline()
     	if base == nil {
     		return errNoBase
     	}
    -	return run(ctx, base)
    +	out, err := run(ctx, base)
    +	if err != nil {
    +		return wrap(err, out)
    +	}
    +	return nil
     }
    @@ -88,4 +90,4 @@ func wrap(err error, out string) error {
    -	return fmt.Errorf("check: %v", err)
    +	return fmt.Errorf("check: %w: %s", err, out)
     }
    """

    static let diff = BranchDiff(
        project: "Harbor API", branch: "agent/fix-retry", stat: "3 files changed, 52 insertions(+), 3 deletions(-)",
        files: [BranchDiffFile(path: "internal/gate/gate.go", additions: 12, deletions: 3, patch: patch),
                BranchDiffFile(path: "internal/gate/gate_test.go", additions: 40, deletions: 0, patch: patch),
                BranchDiffFile(path: "docs/evidence.txt", additions: 1, deletions: 0, patch: patch)],
        total_files: 3)

    static var truncatedDiff: BranchDiff {
        let long = (1...2400).map { "+line \($0) of a very large generated file" }.joined(separator: "\n")
        return BranchDiff(project: "Harbor API", branch: "agent/fix-retry", files: [
            BranchDiffFile(path: "gen/table.go", additions: 2400, deletions: 0,
                           patch: "@@ -0,0 +1,2400 @@\n" + long, truncated: true)])
    }

    static var binaryDiff: BranchDiff {
        BranchDiff(project: "Harbor API", branch: "agent/fix-retry", files: [
            BranchDiffFile(path: "assets/logo.png", binary: true)])
    }
}

extension Snapshot {
    static func renderReviewDiffSamples(into dir: String) {
        typealias C = ReviewDiffSnapshotCatalog
        func shotCase(_ name: String, width: CGFloat, height: CGFloat, dark: Bool,
                      items: [ReviewDiffPaneItem] = C.items, content: ReviewDiffContent,
                      empty: String? = nil, file: Int = 0) {
            shot(name, into: dir, size: CGSize(width: width, height: height)) {
                ReviewDiffPane(items: items, content: content,
                               selection: .constant(ReviewSelection(item: items.first?.id, file: file)),
                               countLine: ReviewCountStrip.line(ReviewTileCounts(
                                   toDecide: 3, unreadable: 0, oldest: nil, verified: 2, passedUnproven: 0,
                                   notChecked: 0, failed: 1, pullRequests: nil,
                                   pullRequestError: "gh missing", merged: nil, rejected: nil)),
                               emptyLine: empty, forcedWidth: width)
                    .background(Color(nsColor: .windowBackgroundColor))
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
        for dark in [false, true] {
            withAppearancePref(dark: dark) {
                let scheme = dark ? "dark" : "light"
                for width in C.widths {
                    shotCase("review-diff-populated-\(Int(width))-\(scheme)", width: width,
                             height: width > 1200 ? 700 : 640, dark: dark, content: .ready(C.diff), file: 1)
                }
            }
        }
        withAppearancePref(dark: true) {
            shotCase("review-diff-empty-1024-dark", width: 1024, height: 640, dark: true, items: [],
                     content: .loading, empty: "Nothing to decide. Last decided: Commandem (merged).")
            shotCase("review-diff-error-1024-dark", width: 1024, height: 640, dark: true,
                     content: .error("fatal: bad revision 'agent/fix-retry'\nmore detail"))
            shotCase("review-diff-truncated-1024-dark", width: 1024, height: 640, dark: true,
                     content: .ready(C.truncatedDiff))
            shotCase("review-diff-binary-1024-dark", width: 1024, height: 640, dark: true,
                     content: .ready(C.binaryDiff))
        }
    }
}
#endif

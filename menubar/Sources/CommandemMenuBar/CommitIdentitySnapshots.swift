#if DEBUG
import AppKit
import SwiftUI

enum CommitIdentitySnapshotCatalog {
    static let cases = ["leave", "noreply-plan", "noreply-undetected", "custom-scan"]
    static var names: [String] {
        cases.flatMap { name in ["light", "dark"].map { "commit-identity-\(name)-\($0).png" } }
    }
}

extension Snapshot {
    /// Synthetic settings, plan and history rows only: nothing runs the CLI,
    /// git or gh, and no real address appears.
    /// `COMMANDEM_SNAPSHOT_ONLY=commit-identity` renders just these.
    static func renderCommitIdentitySamples(into dir: String) {
        let noreply = "4242+octo-owner@users.noreply.github.com"
        func state(_ mode: String, name: String? = nil, email: String? = nil, enforce: Bool = false,
                   noreply: String = "") -> CommitIdentityState {
            CommitIdentityState(
                settings: .init(mode: mode, name: name, email: email, githubLogin: nil, githubId: nil, enforce: enforce),
                fleetEmail: mode == "github-noreply" ? noreply : (email ?? ""), noreplyEmail: noreply,
                detectError: nil, changed: false, saved: false, dryRun: true, plan: nil, scan: nil)
        }
        func row(_ project: String, email: String = "none", name: String = "none", hook: String = "none",
                 shared: String? = nil, skipped: String? = nil) -> CommitIdentityState.PlanRow {
            .init(project: project, kind: shared == nil ? "project" : "workbench", mode: "github-noreply",
                  wantName: "Pen Name", wantEmail: noreply, nameAction: name, emailAction: email, hook: hook,
                  hookNote: nil, sharedWith: shared, skipped: skipped,
                  changes: email == "set" || name == "set" || hook == "install", applied: false, error: nil)
        }
        let plan = [
            row("Atlas", email: "set", name: "set", hook: "install"),
            row("Atlas-claude-1", shared: "Atlas"),
            row("Beacon", email: "ok", name: "ok", hook: "current"),
            row("Harbor", email: "set", name: "ok", hook: "foreign"),
            row("Notes", skipped: "not a git repository"),
        ]
        let scan: [CommitIdentityState.ScanRow] = [
            .init(project: "Atlas", commits: 412, authors: 3, otherCommits: 37, otherAuthors: 2, skipped: nil),
            .init(project: "Beacon", commits: 96, authors: 1, otherCommits: 0, otherAuthors: 0, skipped: nil),
            .init(project: "Harbor", commits: 1280, authors: 4, otherCommits: 5, otherAuthors: 1, skipped: nil),
            .init(project: "Notes", commits: 0, authors: 0, otherCommits: nil, otherAuthors: nil, skipped: "not a git repository"),
        ]
        let cases: [(String, CommitIdentitySection, CGFloat)] = [
            ("leave", CommitIdentitySection(fixtureState: state("leave", noreply: noreply)), 300),
            ("noreply-plan", CommitIdentitySection(
                fixtureState: state("github-noreply", name: "Pen Name", enforce: true, noreply: noreply), plan: plan), 560),
            ("noreply-undetected", CommitIdentitySection(fixtureState: state("github-noreply")), 480),
            ("custom-scan", CommitIdentitySection(
                fixtureState: state("custom", email: "work@example.com"), scan: scan), 520),
        ]
        for (name, section, height) in cases {
            for dark in [false, true] {
                shot("commit-identity-\(name)-\(dark ? "dark" : "light")", into: dir,
                     size: CGSize(width: 600, height: height)) {
                    Form {
                        Section("Commit identity") { section }
                    }
                    .formStyle(.grouped)
                    .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }
}
#endif

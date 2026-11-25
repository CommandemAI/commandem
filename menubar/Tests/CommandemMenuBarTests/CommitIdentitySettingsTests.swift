import XCTest
@testable import CommandemMenuBar

final class CommitIdentitySettingsTests: XCTestCase {
    // The shape `commandem identity --json` emits (test/e2e/identity_test.go
    // pins the same keys against the real binary).
    private let sample = """
    {"identity": {"schema_version": 1, "path": "/tmp/x/commit-identity.toml",
      "settings": {"schema_version": 1, "mode": "github-noreply", "name": "Pen Name",
                   "github_login": "octo-owner", "github_id": 4242, "enforce": true},
      "fleet_email": "4242+octo-owner@users.noreply.github.com",
      "noreply_email": "4242+octo-owner@users.noreply.github.com",
      "directive": {"owned": true, "hide_email": true, "pseudonym": "Pen Name"},
      "changed": true, "saved": false, "dry_run": true,
      "plan": [
        {"project": "alpha", "path": "/tmp/x/alpha", "kind": "project", "mode": "github-noreply", "source": "fleet",
         "want_name": "Pen Name", "want_email": "4242+octo-owner@users.noreply.github.com",
         "name_action": "set", "email_action": "set", "enforce": true, "hook": "install",
         "changes": true, "applied": false},
        {"project": "alpha-wb", "path": "/tmp/x/wb", "kind": "workbench", "mode": "github-noreply", "source": "fleet",
         "name_action": "none", "email_action": "none", "enforce": true, "hook": "none",
         "shared_with": "alpha", "changes": false, "applied": false},
        {"project": "beta", "path": "/tmp/x/beta", "kind": "project", "mode": "github-noreply", "source": "fleet",
         "want_email": "4242+octo-owner@users.noreply.github.com",
         "name_action": "ok", "email_action": "set", "enforce": true, "hook": "foreign",
         "hook_note": "a pre-commit hook that is not Commandem's is present; it is never overwritten",
         "changes": true, "applied": false}
      ]}}
    """

    func testDecodesTheCLIEnvelope() throws {
        let s = try XCTUnwrap(CommitIdentityState.decode(sample))
        XCTAssertEqual(s.settings.mode, "github-noreply")
        XCTAssertEqual(s.settings.name, "Pen Name")
        XCTAssertEqual(s.settings.githubId, 4242)
        XCTAssertTrue(s.settings.enforce)
        XCTAssertEqual(s.noreplyEmail, "4242+octo-owner@users.noreply.github.com")
        XCTAssertTrue(s.dryRun)
        XCTAssertEqual(s.plan?.count, 3)
        XCTAssertEqual(s.plan?[1].sharedWith, "alpha")
        XCTAssertEqual(s.plan?[2].hook, "foreign")
        XCTAssertNil(s.scan)
        XCTAssertNil(CommitIdentityState.decode("commandem: not json"))
    }

    func testDecodesAScanWithAndWithoutAnIdentity() throws {
        let json = """
        {"identity": {"settings": {"mode": "leave", "enforce": false}, "fleet_email": "", "noreply_email": "",
          "directive": {"owned": false, "hide_email": false, "pseudonym": ""},
          "changed": false, "saved": false, "dry_run": true,
          "scan": [{"project": "alpha", "path": "/x", "kind": "project", "branch": "main", "commits": 12, "authors": 2,
                    "other_commits": 3, "other_authors": 1},
                   {"project": "beta", "path": "/y", "kind": "project", "commits": 5, "authors": 1}]}}
        """
        let s = try XCTUnwrap(CommitIdentityState.decode(json))
        XCTAssertEqual(s.scan?[0].otherCommits, 3)
        XCTAssertNil(s.scan?[1].otherCommits)
        XCTAssertEqual(CommitIdentityDraft(s.settings).mode, .leave)
    }

    func testDraftArgumentsAreADryRunUntilApply() {
        var d = CommitIdentityDraft()
        d.mode = .githubNoreply; d.name = "  Pen Name "; d.enforce = true
        XCTAssertEqual(d.arguments(apply: false),
                       ["identity", "--mode", "github-noreply", "--name", "Pen Name", "--enforce", "on", "--json"])
        XCTAssertEqual(d.arguments(apply: true),
                       ["identity", "--mode", "github-noreply", "--name", "Pen Name", "--enforce", "on", "--apply", "--json"])
        XCTAssertFalse(d.arguments(apply: false).contains("--apply"))
        XCTAssertFalse(d.arguments(apply: true).contains("--global"), "the app never writes global git config")

        // Login and id are sent only as a pair.
        d.login = "octo-owner"
        XCTAssertFalse(d.arguments(apply: false).contains("--login"))
        d.accountID = "4242"
        XCTAssertTrue(d.arguments(apply: false).contains(["--login", "octo-owner", "--id", "4242"]))

        d.mode = .custom; d.email = " me@example.com "
        let custom = d.arguments(apply: false)
        XCTAssertTrue(custom.contains(["--mode", "custom"]))
        XCTAssertTrue(custom.contains(["--email", "me@example.com"]))
        XCTAssertFalse(custom.contains("--login"))

        // Leave never asks for enforcement, whatever the toggle last said.
        d.mode = .leave
        XCTAssertTrue(d.arguments(apply: false).contains(["--enforce", "off"]))
        XCTAssertFalse(d.arguments(apply: false).contains("--email"))
    }

    func testPlanTextIsOneCappedDocument() throws {
        let rows = try XCTUnwrap(CommitIdentityState.decode(sample)?.plan)
        let doc = CommitIdentityText.planDocument(rows, wrote: false)
        XCTAssertEqual(doc.split(separator: "\n").count, 3)
        XCTAssertTrue(doc.contains("alpha: set user.email 4242+octo-owner@users.noreply.github.com; set user.name \"Pen Name\"; install the commit check"))
        XCTAssertTrue(doc.contains("alpha-wb: shares git config and hooks with alpha"))
        XCTAssertTrue(doc.contains("beta: set user.email"))
        XCTAssertTrue(doc.contains("commit check not installed: this repository has its own pre-commit hook"))
        XCTAssertEqual(CommitIdentityText.pendingCount(rows), 2)
        XCTAssertEqual(CommitIdentityText.planSummary(rows, wrote: false),
                       "2 repositories would change. Nothing is written until you apply.")

        // A read cap is not a render cap: the document itself is bounded.
        let many = (0..<200).map { i -> CommitIdentityState.PlanRow in
            var r = rows[0]; r.project = "p\(i)"; return r
        }
        let capped = CommitIdentityText.planDocument(many, wrote: false).split(separator: "\n")
        XCTAssertEqual(capped.count, CommitIdentityText.rowCap + 1)
        XCTAssertEqual(capped.last, "and \(200 - CommitIdentityText.rowCap) more")

        var applied = rows
        applied[0].applied = true
        applied[2].error = "set user.email: exit status 1"
        XCTAssertTrue(CommitIdentityText.planLine(applied[0], wrote: true).contains("wrote user.email"))
        XCTAssertTrue(CommitIdentityText.planLine(applied[2], wrote: true).contains("failed: set user.email"))
        XCTAssertEqual(CommitIdentityText.planSummary(applied, wrote: true),
                       "Updated 1 repository. 1 could not be updated.")
        XCTAssertEqual(CommitIdentityText.planDocument([], wrote: false), "No registered projects.")
    }

    func testScanTextCountsOnly() {
        let rows: [CommitIdentityState.ScanRow] = [
            .init(project: "clean", commits: 9, authors: 1, otherCommits: 0, otherAuthors: 0, skipped: nil),
            .init(project: "mixed", commits: 40, authors: 3, otherCommits: 7, otherAuthors: 2, skipped: nil),
            .init(project: "one", commits: 1, authors: 1, otherCommits: 1, otherAuthors: 1, skipped: nil),
            .init(project: "gone", commits: 0, authors: 0, otherCommits: nil, otherAuthors: nil, skipped: "folder not found"),
        ]
        let lines = CommitIdentityText.scanDocument(rows).split(separator: "\n").map(String.init)
        XCTAssertEqual(lines.first, "mixed: 7 of 40 commits under another email")
        XCTAssertEqual(lines[1], "one: 1 of 1 commit under another email")
        XCTAssertTrue(lines.contains("clean: all 9 commits match"))
        XCTAssertTrue(lines.contains("gone: skipped, folder not found"))
        XCTAssertFalse(CommitIdentityText.scanDocument(rows).contains("@"), "the history check shows counts, never addresses")
        XCTAssertEqual(CommitIdentityText.scanSummary(rows),
                       "8 commits in 2 projects carry another author email. Nothing is rewritten.")

        let uncompared: [CommitIdentityState.ScanRow] = [
            .init(project: "a", commits: 3, authors: 2, otherCommits: nil, otherAuthors: nil, skipped: nil)]
        XCTAssertEqual(CommitIdentityText.scanSummary(uncompared), "Choose an identity to compare past commits against it.")
        XCTAssertEqual(CommitIdentityText.scanDocument(uncompared), "a: 3 commits, 2 author emails")
    }

    func testNoEmDashesInVisibleText() throws {
        let rows = try XCTUnwrap(CommitIdentityState.decode(sample)?.plan)
        let text = CommitIdentityText.planDocument(rows, wrote: false) + CommitIdentityText.planSummary(rows, wrote: true)
            + CommitIdentityMode.allCases.map(\.label).joined()
        XCTAssertFalse(text.contains("\u{2014}"))
    }

    func testSnapshotCatalogCoversLightAndDark() {
        #if DEBUG
        let names = CommitIdentitySnapshotCatalog.names
        XCTAssertEqual(names.count, CommitIdentitySnapshotCatalog.cases.count * 2)
        for c in CommitIdentitySnapshotCatalog.cases {
            XCTAssertTrue(names.contains("commit-identity-\(c)-light.png"))
            XCTAssertTrue(names.contains("commit-identity-\(c)-dark.png"))
        }
        #endif
    }
}

private extension Array where Element: Equatable {
    /// True when `run` appears as a contiguous run.
    func contains(_ run: [Element]) -> Bool {
        guard !run.isEmpty, count >= run.count else { return false }
        return (0...(count - run.count)).contains { Array(self[$0..<($0 + run.count)]) == run }
    }
}

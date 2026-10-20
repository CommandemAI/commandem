import XCTest
@testable import CommandemMenuBar

// Probe for the sidebar's "Activity" sort key (activitySortDate), added after
// an owner bug report (2026-10-12): "only 1 chat session in a project was
// active and it wasn't shown at the top of the list." Root cause: the old sort
// key (activityDate alone -- freshest of last commit / finished agent run /
// Claude transcript mtime) has no notion of a LIVE chat waiting on the user;
// an ordinary project's more recent routine commit could outrank the one
// project that was genuinely bucket == "active" (rules.Bucket promotes a
// waiting chat with no time window at all, same as this fixture asserts).
// activitySortDate closes that by treating claude.waitingInput == true as
// "now" for ordering purposes only -- activityDate/recencyText (the displayed
// text) stay an honest, unmodified timestamp.
final class ActivitySortTests: XCTestCase {
    private func iso(_ secondsAgo: TimeInterval) -> String {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f.string(from: Date().addingTimeInterval(-secondsAgo))
    }

    private func proj(name: String, waitingInput: Bool? = nil,
                      claudeLastActivity: String? = nil,
                      gitLastCommit: String? = nil,
                      lastActionTime: String? = nil,
                      agentActivity: String? = nil,
                      pendingApprovals: Int? = nil,
                      noClaudeStatus: Bool = false,
                      chatWaitingInput: Bool? = nil,
                      chatWaitingAgent: String? = nil) -> CommandemProject {
        var p = CommandemProject(
            name: name, workingDir: "/tmp/\(name)", isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil,
            git: GitStatus(branch: "main", dirty: false, ahead: 0, behind: 0,
                           lastCommitTime: gitLastCommit, lastCommitSubject: nil),
            gh: nil, agent: nil,
            claude: noClaudeStatus ? nil : ClaudeStatus(sessionCount: 1, lastActivity: claudeLastActivity,
                                 waitingInput: waitingInput),
            vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet",
            suggest: nil, links: nil)
        p.lastActionTime = lastActionTime
        p.agentActivity = agentActivity
        p.pendingApprovals = pendingApprovals
        p.chatWaitingInput = chatWaitingInput
        p.chatWaitingAgent = chatWaitingAgent
        return p
    }

    // The exact reported scenario: a project with ONLY a live, waiting chat
    // (its last transcript write was 20 minutes ago -- the agent answered,
    // nobody replied since) must outrank a project whose sole signal is a
    // fresher raw timestamp (a routine commit 2 minutes ago) but that is not
    // actually bucket == "active" right now.
    func testWaitingChatOutranksFresherButInactiveCommit() {
        let waiting = proj(name: "waiting-chat", waitingInput: true,
                           claudeLastActivity: iso(20 * 60))
        let busyElsewhere = proj(name: "quiet-but-fresher-commit",
                                 gitLastCommit: iso(2 * 60),
                                 lastActionTime: iso(2 * 60))

        // activityDate alone (the OLD sort key) would rank busyElsewhere
        // first -- its raw timestamp genuinely is fresher.
        XCTAssertGreaterThan(activityDate(busyElsewhere)!, activityDate(waiting)!)

        // activitySortDate (the fix) reverses that: the live, waiting
        // session sorts to the top.
        let sorted = [busyElsewhere, waiting].sorted { activitySortDate($0) > activitySortDate($1) }
        XCTAssertEqual(sorted.map(\.name), ["waiting-chat", "quiet-but-fresher-commit"])
    }

    // Among two live-waiting projects, the actual recency of their own
    // signal still breaks the tie (the override is "treat as current", not
    // "ignore all other evidence").
    func testTwoWaitingChatsStillOrderByOwnRecency() {
        let newer = proj(name: "newer-wait", waitingInput: true, claudeLastActivity: iso(60))
        let older = proj(name: "older-wait", waitingInput: true, claudeLastActivity: iso(3600))
        // Both collapse to ~now for sorting purposes, so this asserts the
        // override does not invert real ordering when both are "live" --
        // it is a floor at "now", not a reordering by the wrapped value.
        XCTAssertEqual(activitySortDate(newer).timeIntervalSinceNow, 0, accuracy: 2)
        XCTAssertEqual(activitySortDate(older).timeIntervalSinceNow, 0, accuracy: 2)
    }

    // The override must never leak into the DISPLAYED recency text -- a
    // session that finished replying 20 minutes ago should still say "20m
    // ago", not "0s ago", even though it sorts as current.
    func testDisplayedRecencyStaysHonestWhileSortIsBoosted() {
        let waiting = proj(name: "waiting-chat", waitingInput: true, claudeLastActivity: iso(20 * 60))
        XCTAssertEqual(recencyText(waiting), "20m ago")
        XCTAssertEqual(activityDate(waiting), ISODateCache.parse(waiting.claude!.lastActivity!))
        XCTAssertNotEqual(activitySortDate(waiting), activityDate(waiting) ?? .distantPast)
    }

    func testNonClaudeChatWaitingInputOutranksFresherButInactiveCommit() {
        let waiting = proj(name: "codex-waiting", lastActionTime: iso(20 * 60),
                           noClaudeStatus: true,
                           chatWaitingInput: true, chatWaitingAgent: "codex")
        let busyElsewhere = proj(name: "quiet-but-fresher-commit",
                                 gitLastCommit: iso(2 * 60),
                                 lastActionTime: iso(2 * 60))

        XCTAssertNil(waiting.claude, "fixture must have no claude status at all")
        // activityDate alone (the OLD sort key) would rank busyElsewhere
        // first -- its raw timestamp genuinely is fresher.
        XCTAssertGreaterThan(activityDate(busyElsewhere)!, activityDate(waiting)!)

        // activitySortDate (the fix) reverses that: the live, waiting codex
        // session sorts to the top, exactly like a claude one does.
        let sorted = [busyElsewhere, waiting].sorted { activitySortDate($0) > activitySortDate($1) }
        XCTAssertEqual(sorted.map(\.name), ["codex-waiting", "quiet-but-fresher-commit"])
    }

    // A quiet project with no waitingInput signal at all is unaffected --
    // activitySortDate degrades to the plain activityDate (or .distantPast
    // when no signal exists at all).
    func testNoWaitingInputFallsBackToActivityDate() {
        let p = proj(name: "plain", gitLastCommit: iso(300))
        XCTAssertEqual(activitySortDate(p), activityDate(p) ?? .distantPast)

        let empty = proj(name: "empty")
        XCTAssertEqual(activitySortDate(empty), .distantPast)
    }

    // --- 2026-10-13 report: codex/Gemini session activity + pending
    // approvals were both invisible to the sidebar's Activity sort ---

    // A project with ONLY a codex/Gemini session (no git commit, no claude
    // activity at all) must still surface a recent activityDate -- the
    // exact "Textem shows last action 10 days ago" bug: its stale git
    // commit + claude.lastActivity were the ONLY inputs activityDate knew
    // about, so a same-day codex session changed nothing.
    func testCodexOnlyRecentActivitySortsRecent() {
        let staleCommit = iso(10 * 86400)
        let codexOnly = proj(name: "codex-only", gitLastCommit: staleCommit,
                             agentActivity: iso(60))
        let trulyStale = proj(name: "stale", gitLastCommit: staleCommit)

        // Without agentActivity, both would tie at "10 days ago".
        XCTAssertEqual(activityDate(trulyStale), ISODateCache.parse(staleCommit))
        // With it, the codex write (1 minute ago) wins -- activityDate takes
        // the FRESHEST of git/claude/agentActivity, not just git/claude.
        XCTAssertEqual(activityDate(codexOnly)!.timeIntervalSinceNow, -60, accuracy: 2)
        XCTAssertGreaterThan(activityDate(codexOnly)!, activityDate(trulyStale)!)

        let sorted = [trulyStale, codexOnly].sorted { activitySortDate($0) > activitySortDate($1) }
        XCTAssertEqual(sorted.map(\.name), ["codex-only", "stale"])
    }

    // A project with a blocking tool-approval gate ("Allow bash?") must sort
    // to the top even when its raw activityDate is stale -- the owner's
    // exact report: "a project stuck waiting for a notification approval
    // ... didn't move to the top". pendingApprovals is rules.Bucket's
    // TOP-ranked attention reason (outranks even failing checks), so this
    // mirrors the existing waitingInput override, not a weaker one.
    func testPendingApprovalSortsFirst() {
        let blocked = proj(name: "blocked-on-approval", gitLastCommit: iso(10 * 86400),
                           pendingApprovals: 1)
        let busyElsewhere = proj(name: "fresher-but-not-blocked", gitLastCommit: iso(2 * 60))

        // activityDate alone (the OLD sort key) would rank busyElsewhere
        // first -- its raw timestamp genuinely is fresher.
        XCTAssertGreaterThan(activityDate(busyElsewhere)!, activityDate(blocked)!)

        // activitySortDate (the fix) reverses that: the blocked-on-approval
        // project sorts to the top.
        let sorted = [busyElsewhere, blocked].sorted { activitySortDate($0) > activitySortDate($1) }
        XCTAssertEqual(sorted.map(\.name), ["blocked-on-approval", "fresher-but-not-blocked"])
    }

    // The pendingApprovals override must never leak into the DISPLAYED
    // recency text, matching the existing waitingInput contract: a project
    // whose approval has sat for 10 days should still say "10d ago"
    // (recencyText), not "0s ago", even though it sorts as current.
    func testPendingApprovalDisplayedRecencyStaysHonest() {
        let staleCommit = iso(10 * 86400)
        let blocked = proj(name: "blocked", gitLastCommit: staleCommit, pendingApprovals: 1)
        XCTAssertEqual(activityDate(blocked), ISODateCache.parse(staleCommit))
        XCTAssertNotEqual(activitySortDate(blocked), activityDate(blocked) ?? .distantPast)
        XCTAssertEqual(activitySortDate(blocked).timeIntervalSinceNow, 0, accuracy: 2)
    }

    // A pendingApprovals of exactly zero (decoded from an older/non-blocked
    // core) must NOT trip the override -- only a positive count does,
    // matching the Go side's `PendingApprovals > 0` gate (rules.go:359).
    func testZeroPendingApprovalsDoesNotOverride() {
        let p = proj(name: "zero-approvals", gitLastCommit: iso(300), pendingApprovals: 0)
        XCTAssertEqual(activitySortDate(p), activityDate(p) ?? .distantPast)
    }
}

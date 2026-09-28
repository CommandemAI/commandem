import XCTest
@testable import CommandemMenuBar

// Tests for CommandemSessions.SessionInfo: JSON decoding + the
// displayTitle fallback that surfaces a useful label even when
// claude's own ai-title wasn't recorded.
final class CommandemSessionsTests: XCTestCase {
    func testSessionLabelNeverClaimsForeignProviderPick() {
        XCTAssertEqual(ChatPaneView.providerSafeSessionLabel(
            agent: "codex", pick: .resume("claude-thread"),
            effectiveResume: "codex-thread"), "Codex session codex-th")
        XCTAssertEqual(ChatPaneView.providerSafeSessionLabel(
            agent: "codex", pick: .providerResume("claude", "claude-thread"),
            effectiveResume: nil), "Most recent")
        XCTAssertEqual(ChatPaneView.providerSafeSessionLabel(
            agent: "codex", pick: .providerResume("codex", "codex-thread"),
            effectiveResume: "codex-thread"), "Codex session codex-th")
    }

    func testRefreshStartKeepsRowsForSameIdentity() {
        let current = [make(id: "codex-live", title: "Current")]
        XCTAssertEqual(CommandemSessions.visibleAtRefreshStart(
            current: current, currentKey: "codex/default",
            requestedKey: "codex/default", cachedForRequestedKey: nil), current)
    }

    func testRefreshStartNeverLeaksPreviousProviderRows() {
        let claude = [make(id: "claude-live", title: "Claude")]
        let codex = [make(id: "codex-live", title: "Codex")]
        XCTAssertEqual(CommandemSessions.visibleAtRefreshStart(
            current: claude, currentKey: "claude/default",
            requestedKey: "codex/default", cachedForRequestedKey: codex), codex)
        XCTAssertEqual(CommandemSessions.visibleAtRefreshStart(
            current: claude, currentKey: "claude/default",
            requestedKey: "codex/other", cachedForRequestedKey: nil), [])
    }

    func testRefreshFailureKeepsLastTruthButSuccessfulEmptyClearsIt() {
        let current = [make(id: "codex-live", title: "Current")]
        XCTAssertEqual(CommandemSessions.visibleAfterRefresh(current: current,
                                                              loaded: nil), current)
        XCTAssertEqual(CommandemSessions.visibleAfterRefresh(current: current,
                                                              loaded: []), [])
    }

    func testConflictingProviderRequiresPositiveForeignOwnership() {
        func row(_ id: String, _ provider: String) -> CommandemSessions.SessionInfo {
            CommandemSessions.SessionInfo(id: id, provider: provider, title: nil,
                                          lastActivity: "2026-09-14T00:00:00Z",
                                          messages: 1, path: "/tmp/" + id)
        }
        let inventories = [
            "gemini": [row("gemini-owned", "gemini")],
            "codex": [row("misfiled", "codex")],
            "local": [row("local-owned", "local")],
        ]
        XCTAssertEqual(CommandemSessions.conflictingProvider(
            for: "misfiled", currentProvider: "gemini", inventories: inventories), "codex")
        XCTAssertNil(CommandemSessions.conflictingProvider(
            for: "gemini-owned", currentProvider: "gemini", inventories: inventories))
        XCTAssertNil(CommandemSessions.conflictingProvider(
            for: "remote-or-new-format", currentProvider: "gemini", inventories: inventories),
            "Absence is not enough evidence to clear a provider's saved session")
    }


    func testDecodeSessionInfoWithAllFields() throws {
        let json = """
        {
          "id":"984e7201-0cdc-4b87-abec-51366108a006",
          "title":"investigate gh source caching",
          "last_activity":"2026-05-20T14:24:36Z",
          "messages":42,
          "path":"/Users/x/.claude/projects/-foo/984e7201.jsonl"
        }
        """.data(using: .utf8)!
        let s = try JSONDecoder().decode(
            CommandemSessions.SessionInfo.self, from: json)
        XCTAssertEqual(s.id, "984e7201-0cdc-4b87-abec-51366108a006")
        XCTAssertEqual(s.title, "investigate gh source caching")
        XCTAssertEqual(s.messages, 42)
        XCTAssertEqual(s.lastActivity, "2026-05-20T14:24:36Z")
    }

    func testDecodeSessionRetainsAccountOwner() throws {
        let json = #"{"id":"thread","provider":"codex","account":"work","title":"Work","last_activity":"2026-09-21T12:00:00Z","messages":2,"path":"/p"}"#.data(using: .utf8)!
        let s = try JSONDecoder().decode(CommandemSessions.SessionInfo.self, from: json)
        XCTAssertEqual(s.effectiveAccount, "work")

        let legacy = #"{"id":"old","provider":"codex","last_activity":"2026-09-21T12:00:00Z","messages":2,"path":"/p"}"#.data(using: .utf8)!
        XCTAssertEqual(try JSONDecoder().decode(CommandemSessions.SessionInfo.self,
                                                 from: legacy).effectiveAccount, "default")
    }

    func testDecodeSessionInfoTitleOmitempty() throws {
        // Go side emits `title,omitempty` -- absent for short or
        // never-titled sessions. Must decode to nil, not error.
        let json = """
        {"id":"abc","last_activity":"2026-05-21T00:00:00Z","messages":2,"path":"/p"}
        """.data(using: .utf8)!
        let s = try JSONDecoder().decode(
            CommandemSessions.SessionInfo.self, from: json)
        XCTAssertNil(s.title)
    }

    func testDisplayTitlePrefersTitle() {
        let s = make(id: "abcdef1234567890", title: "Custom Title")
        XCTAssertEqual(s.displayTitle, "Custom Title")
    }

    func testDisplayTitleFallsBackToIdPrefix() {
        let s = make(id: "abcdef1234567890", title: nil)
        XCTAssertEqual(s.displayTitle, "Session abcdef12",
                       "Empty/missing title must fall back to id's 8-char prefix")
    }

    func testDisplayTitleEmptyStringFallsBack() {
        // An ai-title field that's the empty string (rare but
        // possible) must NOT win the displayTitle race.
        let s = make(id: "abcdef1234567890", title: "")
        XCTAssertEqual(s.displayTitle, "Session abcdef12")
    }

    func testLocalSessionKeepsProviderOwnershipWhenResumed() throws {
        let json = """
        {"id":"local-thread","provider":"local","title":"Local work","last_activity":"2026-09-14T12:00:00Z","messages":2,"path":"/p"}
        """.data(using: .utf8)!
        let s = try JSONDecoder().decode(CommandemSessions.SessionInfo.self, from: json)
        XCTAssertEqual(s.resumePick, .providerResume("local", "local-thread"))
    }

    func testHistoryInventoryMergesAllProvidersAndPreservesProfiles() throws {
        func row(_ id: String, provider: String? = nil,
                 account: String? = nil, activity: String)
            -> CommandemSessions.SessionInfo {
            CommandemSessions.SessionInfo(id: id, provider: provider, account: account,
                                          title: nil, lastActivity: activity,
                                          messages: 2, path: "/p")
        }
        let inventory = CommandemSessions.mergeHistoryInventories([
            ("claude", [row("c", activity: "2026-09-27T10:00:00Z")]),
            ("codex", [row("x", provider: "codex", account: "work",
                            activity: "2026-09-27T12:00:00Z")]),
            ("gemini", [row("g", provider: "gemini", account: "personal",
                             activity: "2026-09-27T11:00:00Z")]),
            ("local", [row("l", provider: "local",
                            activity: "2026-09-27T09:00:00Z")]),
        ])
        XCTAssertEqual(inventory.sessions.map(\.id), ["x", "g", "c", "l"])
        XCTAssertEqual(inventory.sessions.map(\.effectiveProvider),
                       ["codex", "gemini", "claude", "local"])
        XCTAssertEqual(inventory.sessions.first?.effectiveAccount, "work")
        XCTAssertEqual(inventory.failedProviders, [])
    }

    func testHistoryInventoryKeepsProviderCollisionsAndReportsPartialFailure() throws {
        let codex = CommandemSessions.SessionInfo(
            id: "same", provider: "codex", account: "default", title: nil,
            lastActivity: "2026-09-27T12:00:00Z", messages: 1, path: "/c")
        let gemini = CommandemSessions.SessionInfo(
            id: "same", provider: "gemini", account: "default", title: nil,
            lastActivity: "2026-09-27T11:00:00Z", messages: 1, path: "/g")
        let inventory = CommandemSessions.mergeHistoryInventories([
            ("claude", nil), ("codex", [codex, codex]),
            ("gemini", [gemini]), ("local", nil),
        ])
        XCTAssertEqual(inventory.sessions.count, 2,
                       "provider-qualified identities must not collapse")
        XCTAssertEqual(inventory.failedProviders, ["claude", "local"])
    }

    func testHistoryDefaultsCanShowAllAndFilterByProviderOrProfile() {
        let claude = CommandemSessions.SessionInfo(
            id: "c", provider: "claude", account: "default", title: "Audit plan",
            lastActivity: "2026-09-27T12:00:00Z", messages: 1, path: "/c")
        let codex = CommandemSessions.SessionInfo(
            id: "x", provider: "codex", account: "work", title: "Ship patch",
            lastActivity: "2026-09-27T11:00:00Z", messages: 1, path: "/x")
        XCTAssertEqual(CommandemSessions.filterHistory(
            [claude, codex], provider: "all", query: "").map(\.id), ["c", "x"])
        XCTAssertEqual(CommandemSessions.filterHistory(
            [claude, codex], provider: "codex", query: "").map(\.id), ["x"])
        XCTAssertEqual(CommandemSessions.filterHistory(
            [claude, codex], provider: "all", query: "work").map(\.id), ["x"])
    }

    func testAllAccountsCacheKeyDoesNotDependOnSelectedProfile() {
        let first = CommandemSessions.cacheKey(
            commandemPath: "/cli", project: "p", agent: "codex",
            account: "default", allAccounts: true)
        let second = CommandemSessions.cacheKey(
            commandemPath: "/cli", project: "p", agent: "codex",
            account: "work", allAccounts: true)
        XCTAssertEqual(first, second,
                       "the all-Profile inventory must have one invalidatable cache identity")
    }

    private func make(id: String, title: String?) -> CommandemSessions.SessionInfo {
        var fields: [String] = [
            "\"id\":\"\(id)\"",
            "\"last_activity\":\"2026-05-21T00:00:00Z\"",
            "\"messages\":0",
            "\"path\":\"/p\""
        ]
        if let title { fields.append("\"title\":\"\(title)\"") }
        let json = "{" + fields.joined(separator: ",") + "}"
        return try! JSONDecoder().decode(
            CommandemSessions.SessionInfo.self,
            from: json.data(using: .utf8)!)
    }
}

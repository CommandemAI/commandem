import Foundation
import XCTest
@testable import CommandemMenuBar

// Usage-limit account switch (Mission m-a69a1f23). Fake rows, fake proxy,
// scratch defaults: no provider, usage or account call is ever made.

private enum Fx {
    static let iso: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter(); f.formatOptions = [.withInternetDateTime]; return f
    }()
    static let now = Date(timeIntervalSince1970: 1_800_000_000)

    static func row(_ provider: String, _ account: String?, pct: Double? = nil, state: String? = nil,
                    cache: String? = "fresh", evidence: String? = nil, resets: Date? = nil,
                    window: String = "5h") -> FleetUsageRow {
        FleetUsageRow(provider: provider, account: account, kind: "subscription", window: window,
                      evidence: evidence, used_pct: pct, resets_at: resets.map { iso.string(from: $0) },
                      source: "fixture", limit_state: state, cache_state: cache)
    }
    static func hold(kind: ChatCapacityError.Kind = .limit, agent: String = "claude", account: String = "default",
                     family: String? = nil, resetsAt: Date? = now.addingTimeInterval(3 * 3600)) -> CommandemChat.QuotaHold {
        var h = CommandemChat.QuotaHold(kind: kind, reason: "You've hit your session limit", resetsAt: resetsAt,
                                        hits: 1, startedAt: now, sendAtReset: true)
        h.agent = agent; h.account = account; h.family = family
        return h
    }
    static func offer(_ hold: CommandemChat.QuotaHold, rows: [FleetUsageRow]?, accounts: [String],
                      left: Set<String> = [], excluded: Set<String> = []) -> AccountSwitchOffer? {
        ChatQuotaHoldNotice.offer(hold: hold, agent: hold.agent, account: hold.account, rows: rows,
                                  accounts: accounts, left: left,
                                  isExcluded: { excluded.contains($0 + "/" + $1) }, now: now)
    }
}

final class AccountHeadroomRuleTests: XCTestCase {
    func testReportedRuleTable() {
        let ok = Fx.row("claude", "work", pct: 10, state: "ok")
        let near = Fx.row("claude", "work", pct: 85, state: "near", window: "7d")
        let at = Fx.row("claude", "work", pct: 100, state: "at", window: "7d")
        let staleOK = Fx.row("claude", "work", pct: 10, state: "ok", cache: "stale")
        let unknownState = Fx.row("claude", "work", state: "unknown")
        let level = { (rows: [FleetUsageRow]) in AccountHeadroom.level(rows: rows, provider: "claude", account: "work") }
        XCTAssertEqual(level([ok]), .has)
        XCTAssertEqual(level([near]), .has)
        XCTAssertEqual(level([ok, near]), .has)
        XCTAssertEqual(level([ok, at]), .none, "any row at its limit decides")
        XCTAssertEqual(level([near, at]), .none)
        XCTAssertEqual(level([]), .unknown)
        XCTAssertEqual(level([staleOK]), .unknown, "only stale rows is not proof")
        XCTAssertEqual(level([ok, staleOK]), .has, "one fresh row, every row ok")
        XCTAssertEqual(level([ok, unknownState]), .unknown, "an unknown row blocks the claim")
        XCTAssertEqual(level([Fx.row("claude", "work", state: "ok", cache: nil)]), .unknown, "no cache state is not fresh")
    }

    func testRowsAreMatchedByProviderAndAccountWithDefaultAsNilOrEmpty() {
        let rows = [Fx.row("claude", nil, pct: 1, state: "ok"), Fx.row("claude", "", pct: 1, state: "at"),
                    Fx.row("codex", "work", pct: 1, state: "ok")]
        XCTAssertEqual(AccountHeadroom.level(rows: rows, provider: "claude", account: "default"), .none)
        XCTAssertEqual(AccountHeadroom.level(rows: rows, provider: "claude", account: "work"), .unknown)
        XCTAssertEqual(AccountHeadroom.level(rows: rows, provider: "codex", account: "work"), .has)
    }

    func candidates(_ rows: [FleetUsageRow]?, provider: String = "claude", current: String = "default",
                    accounts: [String], left: Set<String> = [], excluded: Set<String> = []) -> [AccountHeadroom.Candidate] {
        AccountHeadroom.candidates(provider: provider, current: current, left: left, rows: rows, accounts: accounts,
                                   isExcluded: { excluded.contains($0 + "/" + $1) }, now: Fx.now)
    }

    func testCandidatesSkipCurrentLeftExcludedAndNonHeadroomAndRankBestFirst() {
        let rows = [
            Fx.row("claude", "default", pct: 100, state: "at"),
            Fx.row("claude", "b", pct: 50, state: "ok"),
            Fx.row("claude", "a", pct: 50, state: "ok"),
            Fx.row("claude", "c", pct: 5, state: "ok"),
            Fx.row("claude", "full", pct: 100, state: "at"),
            Fx.row("claude", "blank"),
            Fx.row("claude", "left", pct: 1, state: "ok"),
            Fx.row("claude", "skip", pct: 1, state: "ok"),
        ]
        let out = candidates(rows, accounts: ["default", "b", "a", "c", "full", "blank", "left", "skip", "ghost"],
                             left: ["left"], excluded: ["claude/skip"])
        XCTAssertEqual(out.map(\.account), ["c", "a", "b"], "lowest used first, then name; none/unknown/left/excluded dropped")
        XCTAssertTrue(out.allSatisfy(\.reportsUsage))
    }

    func testAccountsSharingTheCurrentSignInAreNeverCandidates() {
        let rows = [Fx.row("antigravity", "example-account"), Fx.row("antigravity", "other")]
        let accounts = ["default", "example-account", "other"]
        let run = { (same: [[String]]) in
            AccountHeadroom.candidates(provider: "antigravity", current: "default", left: [], rows: rows,
                                       accounts: accounts, isExcluded: { _, _ in false },
                                       sameSignIn: same, now: Fx.now).map(\.account)
        }
        XCTAssertEqual(run([]), ["other", "example-account"])
        XCTAssertEqual(run([["default", "example-account"]]), ["other"], "same sign-in shares the limit")
        XCTAssertEqual(run([["other", "example-account"]]), ["other", "example-account"], "a group without the current account is irrelevant")
    }

    func testNoticeNamesTheAccountTheProviderRefusedNotTheTabLabel() {
        let named = "Antigravity quota reached for example-account, resets in 109h20m49s"
        XCTAssertEqual(AccountLimitSwitchNotice.limitedAccount(reason: named, tabAccount: "default"), "example-account")
        XCTAssertEqual(AccountLimitSwitchNotice.limitedAccount(reason: "Individual quota reached.", tabAccount: "default"), "default")
        XCTAssertEqual(AccountLimitSwitchNotice.limitedAccount(reason: "Antigravity quota reached for x.", tabAccount: "default"), "x")
    }

    func testNoRowsAtAllOffersNothingForAReportingProvider() {
        XCTAssertEqual(candidates(nil, accounts: ["default", "work"]), [])
        XCTAssertEqual(candidates([], accounts: ["default", "work"]), [])
    }

    func testExclusionIsPerProviderAndAccount() {
        let rows = [Fx.row("claude", "work", pct: 1, state: "ok"), Fx.row("codex", "work", pct: 1, state: "ok")]
        XCTAssertEqual(candidates(rows, provider: "claude", accounts: ["default", "work"], excluded: ["claude/work"]), [])
        XCTAssertEqual(candidates(rows, provider: "codex", accounts: ["default", "work"], excluded: ["claude/work"]).map(\.account), ["work"])
    }

    // MARK: A provider that reports no usage percentage (Antigravity)

    func testUnreportedProviderIsAHardCodedSetInOnePlace() {
        XCTAssertEqual(AccountHeadroom.providersWithoutReportedUsage, ["antigravity", "gemini", "acp:copilot"])
        XCTAssertFalse(AccountHeadroom.reportsUsage("antigravity"))
        let copilot = candidates([], provider: "acp:copilot", accounts: ["default", "work"])
        XCTAssertEqual(copilot.map(\.account), ["work"])
        XCTAssertTrue(copilot.allSatisfy { !$0.reportsUsage })
        for p in ["claude", "codex"] { XCTAssertTrue(AccountHeadroom.reportsUsage(p), p) }
    }

    func testGeminiOffersOnlyAnAccountWithoutAnObservedLimit() {
        let rows = [
            Fx.row("gemini", "default", state: "at", evidence: "observed"),
            Fx.row("gemini", "also-limited", state: "at", evidence: "observed"),
            Fx.row("gemini", "backup", state: "unknown", evidence: "unreported"),
        ]
        let offers = candidates(rows, provider: "gemini", accounts: ["default", "also-limited", "backup"])
        XCTAssertEqual(offers.map(\.account), ["backup"])
        XCTAssertEqual(offers.first?.reportsUsage, false)
    }

    func testUnreportedProviderCandidateRules() {
        let future = Fx.now.addingTimeInterval(86_400), past = Fx.now.addingTimeInterval(-60)
        let rows = [
            Fx.row("antigravity", "current", state: "at", evidence: "reported", resets: future),
            Fx.row("antigravity", "active", state: "at", evidence: "reported", resets: future),
            Fx.row("antigravity", "expired", state: "at", evidence: "reported", resets: past),
            Fx.row("antigravity", "noreset", state: "at", evidence: "reported"),
            Fx.row("antigravity", "quiet", state: "unknown", cache: nil, evidence: "unreported"),
        ]
        let out = candidates(rows, provider: "antigravity", current: "current",
                             accounts: ["current", "active", "expired", "noreset", "quiet", "norows"])
        XCTAssertEqual(out.map(\.account), ["expired", "norows", "quiet"],
                       "an active record (or one with no reset) blocks; expired, quiet and no rows are tried")
        XCTAssertTrue(out.allSatisfy { !$0.reportsUsage })
        XCTAssertEqual(candidates(nil, provider: "antigravity", accounts: ["default", "x"]), [],
                       "no usage read at all is not evidence")
        XCTAssertEqual(candidates([], provider: "antigravity", accounts: ["default", "x"]).map(\.account), ["x"])
    }

    func testReportedHeadroomRanksAboveUnreportedInAMixedList() {
        let rows = [
            Fx.row("antigravity", "pctA", pct: 40, state: "ok"),
            Fx.row("antigravity", "pctB", pct: 10, state: "ok"),
        ]
        let out = candidates(rows, provider: "antigravity", accounts: ["default", "zzz", "aaa", "pctA", "pctB"])
        XCTAssertEqual(out.map(\.account), ["pctB", "pctA", "aaa", "default", "zzz"].filter { $0 != "default" },
                       "reported first (lowest used), then unreported by name")
        XCTAssertEqual(out.map(\.reportsUsage), [true, true, false, false])
    }
}

final class ChatQuotaHoldNoticeTests: XCTestCase {
    private let now = Fx.now

    func item(_ offer: AccountSwitchOffer?, hold: CommandemChat.QuotaHold = Fx.hold()) -> ChatNoticeItem {
        ChatQuotaHoldNotice.item(id: "n", providerLabel: "Claude", account: "default", hold: hold, offer: offer, now: now)
    }

    func testAnotherAccountWithHeadroomIsOfferedByName() throws {
        let rows = [Fx.row("claude", "default", pct: 100, state: "at"), Fx.row("claude", "work", pct: 20, state: "ok")]
        let offer = try XCTUnwrap(Fx.offer(Fx.hold(), rows: rows, accounts: ["default", "work"]))
        XCTAssertEqual(offer.account, "work")
        let notice = item(offer)
        XCTAssertEqual(notice.primaryActionTitle, "Switch to work (has quota)")
        XCTAssertEqual(notice.title, "Claude \u{00B7} default \u{00B7} usage limit", "the cause line is unchanged")
        XCTAssertEqual(notice.supportingText, ChatUsageLimitPresentation.resetHint(
            structuredReset: Fx.hold().resetsAt, reason: Fx.hold().reason, now: now))
        XCTAssertFalse(notice.primaryOpensDetails)
    }

    func testNearIsOfferedButUnknownStaleNoneAndAtAreNot() {
        let base = Fx.row("claude", "default", pct: 100, state: "at")
        XCTAssertEqual(Fx.offer(Fx.hold(), rows: [base, Fx.row("claude", "work", pct: 88, state: "near")],
                                accounts: ["default", "work"])?.account, "work")
        for other in [
            [Fx.row("claude", "work", state: "unknown")],
            [Fx.row("claude", "work", pct: 5, state: "ok", cache: "stale")],
            [Fx.row("claude", "work", pct: 100, state: "at")],
            [],
        ] {
            XCTAssertNil(Fx.offer(Fx.hold(), rows: [base] + other, accounts: ["default", "work"]), "\(other)")
        }
        XCTAssertNil(Fx.offer(Fx.hold(), rows: nil, accounts: ["default", "work"]))
    }

    func testNothingElseMeansTodaysNoticeExactly() {
        let rows = [Fx.row("claude", "default", pct: 100, state: "at")]
        XCTAssertNil(Fx.offer(Fx.hold(), rows: rows, accounts: ["default"]))
        let notice = item(nil)
        XCTAssertEqual(notice.primaryActionTitle, "Open Usage")
        XCTAssertEqual(notice.supportingText, ChatUsageLimitPresentation.resetHint(
            structuredReset: Fx.hold().resetsAt, reason: Fx.hold().reason, now: now))
        XCTAssertTrue(notice.hasDetails && notice.hasAvailableDetailAction)
    }

    func testExcludedLeftCreditsAndModelScopedHoldsOfferNothing() {
        let rows = [Fx.row("claude", "work", pct: 1, state: "ok")]
        XCTAssertNil(Fx.offer(Fx.hold(), rows: rows, accounts: ["default", "work"], excluded: ["claude/work"]))
        XCTAssertNil(Fx.offer(Fx.hold(), rows: rows, accounts: ["default", "work"], left: ["work"]))
        XCTAssertNil(Fx.offer(Fx.hold(kind: .credits), rows: rows, accounts: ["default", "work"]),
                     "credits keep today's behavior")
        XCTAssertNil(Fx.offer(Fx.hold(family: "fable"), rows: rows, accounts: ["default", "work"]),
                     "a per-model hold is the model banner's job")
    }

    func testAntigravityOffersTryNeverHasQuota() throws {
        let future = Fx.now.addingTimeInterval(86_400), past = Fx.now.addingTimeInterval(-5)
        let hold = Fx.hold(agent: "antigravity")
        let rows = [Fx.row("antigravity", "default", state: "at", evidence: "reported", resets: future),
                    Fx.row("antigravity", "busy", state: "at", evidence: "reported", resets: future),
                    Fx.row("antigravity", "old", state: "at", evidence: "reported", resets: past)]
        let offer = try XCTUnwrap(Fx.offer(hold, rows: rows, accounts: ["default", "busy", "old"]))
        XCTAssertEqual(offer.account, "old")
        XCTAssertFalse(offer.reportsUsage)
        XCTAssertEqual(item(offer, hold: hold).primaryActionTitle, "Try old")
        XCTAssertNil(Fx.offer(hold, rows: Array(rows.prefix(2)), accounts: ["default", "busy"]),
                     "second account with an active record: not offered")
        XCTAssertEqual(Fx.offer(hold, rows: Array(rows.prefix(1)), accounts: ["default", "fresh"])?.account, "fresh",
                       "no rows at all: offered")
        XCTAssertNil(Fx.offer(hold, rows: rows, accounts: ["default", "old"], excluded: ["antigravity/old"]))
    }

    func testSwitchLineWording() {
        let until = Fx.now.addingTimeInterval(5 * 86_400)
        let label = ChatUsageLimitPresentation.resetLabel(until)
        XCTAssertEqual(AccountLimitSwitchNotice.line(account: "work", reportsUsage: true, old: "default", until: until),
                       "Switched to work because default reached its limit until \(label)")
        XCTAssertEqual(AccountLimitSwitchNotice.line(account: "work", reportsUsage: true, old: "default", until: nil),
                       "Switched to work because default reached its limit")
        XCTAssertEqual(AccountLimitSwitchNotice.line(account: "agy2", reportsUsage: false, old: "agy1", until: until),
                       "Switched to agy2 (its usage is not reported) because agy1 reached its limit until \(label)")
        XCTAssertEqual(AccountLimitSwitchNotice.line(account: "agy2", reportsUsage: false, old: "agy1", until: nil),
                       "Switched to agy2 (its usage is not reported) because agy1 reached its limit")
        for s in [AccountLimitSwitchNotice.line(account: "a", reportsUsage: false, old: "b", until: until)] {
            XCTAssertFalse(s.contains("\u{2014}") || s.contains("\u{2013}"), "no dashes in user-facing text")
        }
    }
}

@MainActor
final class AccountSwitchPrefsTests: XCTestCase {
    private var defaults: UserDefaults!
    private var suite = ""
    private var prior: UserDefaults?

    override func setUpWithError() throws {
        suite = "commandem-account-switch-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
    }
    override func tearDown() {
        TestPrefsOverride.active = prior
        defaults.removePersistentDomain(forName: suite)
    }

    func testAutomaticSwitchDefaultsOnAndReadingNeverWrites() {
        XCTAssertEqual(ChatLifecyclePrefs.autoSwitchAccountOnLimitKey, "commandem.chatAutoSwitchAccountOnLimit")
        XCTAssertTrue(ChatLifecyclePrefs.autoSwitchAccountOnLimit)
        XCTAssertNil(defaults.object(forKey: ChatLifecyclePrefs.autoSwitchAccountOnLimitKey))
        defaults.set(false, forKey: ChatLifecyclePrefs.autoSwitchAccountOnLimitKey)
        XCTAssertFalse(ChatLifecyclePrefs.autoSwitchAccountOnLimit)
    }

    func testBothNewKeysAreClassifiedForResetAndSettingsHasTheRow() throws {
        let resettable = SettingsWindowView.resettableKeys
        XCTAssertTrue(resettable.contains(ChatLifecyclePrefs.autoSwitchAccountOnLimitKey))
        XCTAssertTrue(resettable.contains(AccountSwitchExclusion.key))
        XCTAssertFalse(SettingsWindowView.resetKeepKeys.contains(AccountSwitchExclusion.key))
        let src = try String(contentsOf: URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/SettingsWindow.swift"), encoding: .utf8)
        XCTAssertTrue(src.contains("\"Switch accounts automatically when one hits its limit\""))
    }

    func testExclusionPersistsPerProviderAndAccount() {
        XCTAssertFalse(AccountSwitchExclusion.isExcluded(provider: "claude", account: "work"))
        XCTAssertNil(defaults.object(forKey: AccountSwitchExclusion.key), "reading never writes")
        AccountSwitchExclusion.set(true, provider: "claude", account: "work")
        XCTAssertTrue(AccountSwitchExclusion.isExcluded(provider: "claude", account: "work"))
        XCTAssertFalse(AccountSwitchExclusion.isExcluded(provider: "codex", account: "work"), "per provider")
        XCTAssertFalse(AccountSwitchExclusion.isExcluded(provider: "claude", account: "other"), "per account")
        AccountSwitchExclusion.set(true, provider: "claude", account: "")
        XCTAssertTrue(AccountSwitchExclusion.isExcluded(provider: "claude", account: "default"), "empty means default")
        AccountSwitchExclusion.set(false, provider: "claude", account: "work")
        XCTAssertFalse(AccountSwitchExclusion.isExcluded(provider: "claude", account: "work"))
        XCTAssertTrue(AccountSwitchExclusion.isExcluded(provider: "claude", account: "default"))
    }

    func testAccountDialogOffersTheToggleWithItsExactLabel() throws {
        XCTAssertEqual(ProviderAccountView.excludeFromSwitchLabel, "Do not switch to this account automatically")
    }

    func testNoGoRunnerOrAutopilotPathConsultsTheSetting() throws {
        // The setting lives in app preferences only; unattended Go runs never read it.
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let fm = FileManager.default
        var scanned = 0
        for dir in ["cmd", "internal"] {
            guard let walker = fm.enumerator(at: root.appendingPathComponent(dir), includingPropertiesForKeys: nil) else { continue }
            for case let url as URL in walker where url.pathExtension == "go" {
                scanned += 1
                let text = (try? String(contentsOf: url, encoding: .utf8)) ?? ""
                XCTAssertFalse(text.contains("chatAutoSwitchAccountOnLimit") || text.contains("accountSwitchExcluded"),
                               url.path)
            }
        }
        XCTAssertGreaterThan(scanned, 100, "the Go scan walked too few files; the path walk broke")
    }
}

/// Chat-level behavior through the real code path against a recording fake
/// proxy. Accounts named in `limited` answer every turn with a rejected rate
/// limit that carries a reset time; the rest answer normally.
@MainActor
final class AccountLimitSwitchChatTests: XCTestCase {
    private var root: URL!
    private var script: URL!
    private var suite = ""
    private var defaults: UserDefaults!
    private var priorDefaults: UserDefaults?
    private var environment: [String: String?] = [:]
    private var chats: [CommandemChat] = []
    private let reset = Date().addingTimeInterval(5 * 86_400)

    override func setUpWithError() throws {
        try super.setUpWithError()
        root = FileManager.default.temporaryDirectory.appendingPathComponent("account-switch-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        script = root.appendingPathComponent("fake-commandem")
        let dir = root.path.replacingOccurrences(of: "'", with: "'\\''")
        let body = #"""
        #!/bin/sh
        umask 077
        [ "$1" = chat ] || { printf '%s\n' '{}'; exit 0; }
        root='\#(dir)'
        account=default; prev=""
        for a in "$@"; do [ "$prev" = "--account" ] && account="$a"; prev="$a"; done
        printf '%s\n' "$account" >> "$root/accounts.log"
        agent=claude; prev=""
        for a in "$@"; do [ "$prev" = "--agent" ] && agent="$a"; prev="$a"; done
        printf '{"event":"hello","provider":"%s","account":"%s","resumed":"","capabilities":[]}\n' "$agent" "$account"
        printf '%s\n' '{"event":"session","session_id":"synthetic-switch-session"}'
        printf '%s\n' '{"event":"ready"}'
        while IFS= read -r line; do
          printf '%s %s\n' "$account" "$line" >> "$root/frames-by-account.log"
          limited=$(cat "$root/limited")
          case "$limited" in
            *" $account "*)
              printf '{"event":"ratelimit","rate_status":"rejected","rate_type":"five_hour","resets_at":"%s"}\n' "$(cat "$root/resets")"
              continue ;;
          esac
          printf '{"event":"message","role":"assistant","text":"done on %s"}\n' "$account"
          printf '%s\n' '{"event":"result"}'
        done
        """#
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        let iso = ISO8601DateFormatter(); iso.formatOptions = [.withInternetDateTime]
        try iso.string(from: reset).write(to: root.appendingPathComponent("resets"), atomically: true, encoding: .utf8)
        suite = "commandem-account-switch-chat-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        environment = Dictionary(uniqueKeysWithValues: ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map {
            ($0, getenv($0).map { String(cString: $0) })
        })
        for key in environment.keys { setenv(key, root.path, 1) }
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        ChatAutoContinuePrefs.setDefaultOn(false)
        defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
    }

    override func tearDownWithError() throws {
        for chat in chats { chat.stop() }
        chats = []
        TestPrefsOverride.active = priorDefaults
        defaults.removePersistentDomain(forName: suite)
        for (key, value) in environment { if let value { setenv(key, value, 1) } else { unsetenv(key) } }
        try? FileManager.default.removeItem(at: root)
        try super.tearDownWithError()
    }

    private func waitFor(_ what: String, _ condition: () -> Bool) async throws {
        for _ in 0..<300 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTFail("did not settle: \(what)")
        throw NSError(domain: "AccountSwitchFixture", code: 2)
    }
    private func lines(_ name: String) -> [String] {
        ((try? String(contentsOf: root.appendingPathComponent(name), encoding: .utf8)) ?? "")
            .split(separator: "\n").map(String.init)
    }

    private final class Recorder { var refreshed: [String] = [] }

    private func start(agent: String = "claude", accounts: [String], current: String? = nil,
                       limited: [String], rows: [FleetUsageRow]?, auto: Bool = true,
                       excluded: Set<String> = [], draft: Bool = false) async throws -> (CommandemChat, Recorder) {
        try (" " + limited.joined(separator: " ") + " ").write(to: root.appendingPathComponent("limited"), atomically: true, encoding: .utf8)
        defaults.set(auto, forKey: ChatLifecyclePrefs.autoSwitchAccountOnLimitKey)
        let chat = CommandemChat()
        chats.append(chat)
        let recorder = Recorder()
        chat.accountHeadroomSource = { _ in .init(rows: rows, accounts: accounts) }
        chat.accountSwitchExclusion = { excluded.contains($0 + "/" + $1) }
        chat.accountCatalogRefresher = { agent, account, _ in recorder.refreshed.append(agent + "/" + account) }
        chat.composerHasDraft = draft
        chat.start(commandemPath: script.path, project: "synthetic-switch-project", mode: "default",
                   resume: nil, model: "default", agent: agent, account: current ?? accounts[0], privacyMode: .standard)
        try await waitFor("chat ready") { chat.isRunning && chat.connected && !chat.loading }
        return (chat, recorder)
    }

    private func atLimit(_ provider: String, _ account: String) -> FleetUsageRow {
        Fx.row(provider, account, pct: 100, state: "at", resets: reset)
    }
    private func fine(_ provider: String, _ account: String, pct: Double = 10) -> FleetUsageRow {
        Fx.row(provider, account, pct: pct, state: "ok")
    }
    private func userBubbles(_ chat: CommandemChat, _ text: String) -> Int {
        chat.messages.filter { $0.role == "user" && $0.text.hasPrefix(text) }.count
    }

    func testComposerMeterFollowsExplicitAccountSwitchAtProcessStart() async throws {
        let rows = [
            Fx.row("claude", "default", pct: 24, state: "ok", window: "7d"),
            Fx.row("claude", "share", pct: 79, state: "ok", window: "7d"),
        ]
        let (chat, _) = try await start(accounts: ["default", "share"], limited: [], rows: rows, auto: false)
        AgentAccountPrefs.setGlobal("share", agent: "claude")
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false)
        let pane = ChatPaneView(project: "synthetic-switch-project", model: model, chat: chat,
            mode: .constant("default"), chatModel: .constant("default"), chatEffort: .constant("default"),
            chatAgent: .constant("claude"), chatWorkbench: .constant(false), pick: .constant(.fresh),
            reloadNonce: .constant(0), findRequest: .constant(0))
        func percentage() -> Double? {
            ComposerMeterAccount.weeklyRow(rows: rows, provider: "claude", account: pane.meterAccount)?.used_pct
        }
        XCTAssertEqual(percentage(), 24)
        chat.handleAccountSwitchRequest(account: "share", reason: "fixture switch", force: false)
        try await waitFor("replacement process meter account") {
            chat.isRunning && percentage() == 79 && self.lines("accounts.log") == ["default", "share"]
        }
        XCTAssertEqual(lines("accounts.log"), ["default", "share"])
    }

    func testAutomaticSwitchMovesOnceResendsOnceAndSaysSo() async throws {
        let (chat, recorder) = try await start(accounts: ["default", "work"], limited: ["default"],
            rows: [atLimit("claude", "default"), fine("claude", "work")])
        chat.sendOwnerMessage("summarize the Missions")
        try await waitFor("answered on work") {
            self.lines("accounts.log") == ["default", "work"]
                && chat.messages.contains { $0.role == "assistant" && $0.text == "done on work" }
        }
        XCTAssertEqual(lines("frames-by-account.log").map { $0.split(separator: " ", maxSplits: 1)[0] }, ["default", "work"],
                       "the turn went to default once and was resent to work once")
        XCTAssertEqual(userBubbles(chat, "summarize the Missions"), 1, "one bubble, not two")
        let expected = "Switched to work because default reached its limit until "
            + ChatUsageLimitPresentation.resetLabel(Date(timeIntervalSince1970: floor(reset.timeIntervalSince1970)))
        XCTAssertEqual(chat.messages.filter { $0.role == "system" && $0.text.hasPrefix("Switched to") }.map(\.text), [expected])
        XCTAssertEqual(chat.startedAccount?.account, "work", "the new account is kept")
        XCTAssertEqual(chat.accountFallbackApplied?.account, "work", "the pane follows through the existing account path")
        XCTAssertEqual(recorder.refreshed, ["claude/work"], "the new account's model list is refreshed and reconciled once")
        XCTAssertNil(chat.quotaHold)
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(lines("frames-by-account.log").count, 2, "exactly one resend")
        XCTAssertEqual(lines("accounts.log"), ["default", "work"], "never switched back")
    }

    func testSettingOffShowsTheOfferAndDoesNotSwitch() async throws {
        let (chat, recorder) = try await start(accounts: ["default", "work"], limited: ["default"],
            rows: [atLimit("claude", "default"), fine("claude", "work")], auto: false)
        chat.sendOwnerMessage("hello")
        try await waitFor("hold") { chat.quotaHold != nil }
        try await Task.sleep(for: .milliseconds(700))
        XCTAssertEqual(lines("accounts.log"), ["default"])
        XCTAssertEqual(lines("frames-by-account.log").count, 1)
        XCTAssertNotNil(chat.quotaHold)
        XCTAssertEqual(chat.accountSwitchOffer()?.account, "work", "the banner offers it instead")
        XCTAssertTrue(recorder.refreshed.isEmpty)
        XCTAssertNil(chat.accountFallbackApplied)
    }

    func testOneTapSwitchReleasesTheHoldResendsOnceAndReconciles() async throws {
        let (chat, recorder) = try await start(accounts: ["default", "work"], limited: ["default"],
            rows: [atLimit("claude", "default"), fine("claude", "work")], auto: false)
        chat.sendOwnerMessage("hello")
        try await waitFor("hold") { chat.quotaHold != nil }
        XCTAssertTrue(chat.switchAccountAfterUsageLimit(to: "work", reportsUsage: true))
        try await waitFor("answered on work") {
            chat.messages.contains { $0.role == "assistant" && $0.text == "done on work" }
        }
        XCTAssertEqual(lines("frames-by-account.log").count, 2)
        XCTAssertEqual(userBubbles(chat, "hello"), 1)
        XCTAssertNil(chat.quotaHold)
        XCTAssertEqual(chat.accountFallbackApplied?.account, "work")
        XCTAssertEqual(recorder.refreshed, ["claude/work"])
        XCTAssertEqual(chat.messages.filter { $0.role == "system" && $0.text.hasPrefix("Switched to work because default") }.count, 1)
        XCTAssertEqual(chat.accountSwitchEpisode.automaticSwitches, 0, "a manual tap is not an automatic switch")
    }

    func testBothAccountsAtTheirLimitNeverSwitch() async throws {
        let (chat, _) = try await start(accounts: ["default", "work"], limited: ["default", "work"],
            rows: [atLimit("claude", "default"), atLimit("claude", "work")])
        chat.sendOwnerMessage("hello")
        try await waitFor("hold") { chat.quotaHold != nil }
        try await Task.sleep(for: .milliseconds(700))
        XCTAssertEqual(lines("accounts.log"), ["default"])
        XCTAssertNil(chat.accountSwitchOffer())
        XCTAssertNotNil(chat.quotaHold)
    }

    func testUnknownHeadroomAndExcludedAccountsAreSkipped() async throws {
        let (chat, _) = try await start(accounts: ["default", "work", "spare"], limited: ["default"],
            rows: [atLimit("claude", "default"), Fx.row("claude", "work", state: "unknown"), fine("claude", "spare")],
            excluded: ["claude/spare"])
        chat.sendOwnerMessage("hello")
        try await waitFor("hold") { chat.quotaHold != nil }
        try await Task.sleep(for: .milliseconds(700))
        XCTAssertEqual(lines("accounts.log"), ["default"], "unknown headroom skipped, excluded skipped")
    }

    func testExcludedAccountIsSkippedForTheNextBestOne() async throws {
        let (chat, _) = try await start(accounts: ["default", "work", "spare"], limited: ["default"],
            rows: [atLimit("claude", "default"), fine("claude", "work", pct: 1), fine("claude", "spare", pct: 50)],
            excluded: ["claude/work"])
        chat.sendOwnerMessage("hello")
        try await waitFor("on spare") { self.lines("accounts.log") == ["default", "spare"] }
    }

    func testSecondLimitOnTheNewAccountDoesNotBounceBack() async throws {
        // Stale rows still call default fine; the left set is what stops the loop.
        let (chat, _) = try await start(accounts: ["default", "work"], limited: ["default", "work"],
            rows: [fine("claude", "default"), fine("claude", "work")])
        chat.sendOwnerMessage("hello")
        try await waitFor("second hold") { self.lines("accounts.log") == ["default", "work"] && chat.quotaHold != nil }
        try await Task.sleep(for: .milliseconds(900))
        XCTAssertEqual(lines("accounts.log"), ["default", "work"], "no third spawn, no return to default")
        XCTAssertEqual(chat.accountSwitchEpisode.left, ["default"])
        XCTAssertEqual(chat.startedAccount?.account, "work")
        XCTAssertNil(chat.accountSwitchOffer(), "the banner does not offer the account it left")
    }

    func testHardCapOfThreeAutomaticSwitchesPerEpisode() async throws {
        let names = ["a0", "a1", "a2", "a3", "a4"]
        let (chat, _) = try await start(accounts: names, limited: ["a0", "a1", "a2", "a3"],
            rows: names.map { fine("claude", $0) })
        chat.sendOwnerMessage("hello")
        try await waitFor("cap reached") { self.lines("accounts.log").count == 4 && chat.quotaHold != nil }
        try await Task.sleep(for: .milliseconds(900))
        XCTAssertEqual(lines("accounts.log"), ["a0", "a1", "a2", "a3"], "a4 is free but the cap stops the fourth switch")
        XCTAssertEqual(chat.accountSwitchEpisode.automaticSwitches, 3)
    }

    func testFourAccountsStopAtThreeSwitches() async throws {
        let names = ["a0", "a1", "a2", "a3"]
        let (chat, _) = try await start(accounts: names, limited: names, rows: names.map { fine("claude", $0) })
        chat.sendOwnerMessage("hello")
        try await waitFor("exhausted") { self.lines("accounts.log").count == 4 && chat.quotaHold != nil }
        try await Task.sleep(for: .milliseconds(700))
        XCTAssertEqual(lines("accounts.log").count, 4)
        XCTAssertEqual(chat.accountSwitchEpisode.automaticSwitches, 3)
    }

    func testAMessageRemovedOrEditedBeforeTheResendIsNeverResent() async throws {
        for edit in [false, true] {
            try? FileManager.default.removeItem(at: root.appendingPathComponent("accounts.log"))
            try? FileManager.default.removeItem(at: root.appendingPathComponent("frames-by-account.log"))
            let (chat, _) = try await start(accounts: ["default", "work"], limited: ["default"],
                rows: [atLimit("claude", "default"), fine("claude", "work")])
            chat.sendOwnerMessage("original words")
            try await waitFor("hold") { chat.quotaHold != nil }
            let index = try XCTUnwrap(chat.messages.lastIndex { $0.role == "user" })
            if edit { chat.messages[index].text += " (edited)" } else { chat.messages.remove(at: index) }
            try await Task.sleep(for: .milliseconds(900))
            XCTAssertEqual(lines("accounts.log"), ["default"], "edit=\(edit): no switch")
            XCTAssertEqual(lines("frames-by-account.log").count, 1, "edit=\(edit): no resend")
            XCTAssertNotNil(chat.quotaHold)
            chat.stop()
        }
    }

    func testAnOwnerDraftInTheComposerBlocksTheAutomaticSwitch() async throws {
        let (chat, _) = try await start(accounts: ["default", "work"], limited: ["default"],
            rows: [atLimit("claude", "default"), fine("claude", "work")], draft: true)
        chat.sendOwnerMessage("hello")
        try await waitFor("hold") { chat.quotaHold != nil }
        try await Task.sleep(for: .milliseconds(700))
        XCTAssertEqual(lines("accounts.log"), ["default"])
        XCTAssertEqual(chat.accountSwitchOffer()?.account, "work", "the banner still offers it")
    }
    func testHoldWithNoResetTextTakesTheAccountUsageCacheReset() async throws {
        // Codex 2026-11-30: "You\u{2019}ve hit your usage limit ... try again later" names no
        // reset, so the hold had resetsAt nil and nothing was ever scheduled.
        let (chat, _) = try await start(agent: "codex", accounts: ["default", "work"], limited: [],
            rows: [atLimit("codex", "default"), fine("codex", "work")])
        chat.sendOwnerMessage("hello")
        try await waitFor("answered") { chat.messages.contains { $0.role == "assistant" } }
        chat.enterQuotaHold(kind: .limit, raw: "Codex turn failed: You\u{2019}ve hit your usage limit. Try again later.", midTurn: true)
        let at = try XCTUnwrap(chat.quotaHold?.resetsAt, "a hold with no reset time sits forever")
        XCTAssertEqual(at.timeIntervalSince1970, reset.timeIntervalSince1970, accuracy: 2)
        XCTAssertEqual(chat.quotaHold?.resumeSource, .usageCache)
    }
    @MainActor
    func testHoldWithNoResetAnywhereGetsABoundedRecheck() async throws {
        let (chat, _) = try await start(agent: "codex", accounts: ["default"], limited: [], rows: nil)
        chat.sendOwnerMessage("hello")
        try await waitFor("answered") { chat.messages.contains { $0.role == "assistant" } }
        let now = Date()
        chat.enterQuotaHold(kind: .limit, raw: "Codex turn failed: usage limit. Try again later.", midTurn: true, now: now)
        let at = try XCTUnwrap(chat.quotaHold?.resetsAt, "no reset and no recheck")
        XCTAssertGreaterThan(at.timeIntervalSince(now), 0)
        XCTAssertLessThanOrEqual(at.timeIntervalSince(now), 3600)
        XCTAssertEqual(chat.quotaHold?.resumeSource, .recheck)
        let hold = try XCTUnwrap(chat.quotaHold)
        // Shown as a recheck, never as a reset; a provider-stated hint still wins.
        let shown = try XCTUnwrap(ChatUsageLimitPresentation.resetHint(
            structuredReset: hold.resetsAt, reason: hold.reason, now: now, resumeSource: hold.resumeSource))
        XCTAssertTrue(shown.hasPrefix("Checking again at "), shown)
        XCTAssertFalse(shown.contains("Available after") || shown.lowercased().contains("reset"), shown)
        let withHint = try XCTUnwrap(ChatUsageLimitPresentation.resetHint(
            structuredReset: hold.resetsAt, reason: "Try again at Dec 25th, 2099 5:34 PM.", now: now,
            resumeSource: .recheck))
        XCTAssertTrue(withHint.contains("Dec 25") && withHint.hasPrefix("Available after"), withHint)
        XCTAssertNil(ChatUsageLimitPresentation.statedReset(hold))
    }
    @MainActor

    func testCreditsHoldNeverSwitches() async throws {
        let (chat, _) = try await start(accounts: ["default", "work"], limited: [],
            rows: [atLimit("claude", "default"), fine("claude", "work")])
        chat.sendOwnerMessage("hello")
        try await waitFor("answered") { chat.messages.contains { $0.role == "assistant" } }
        chat.enterQuotaHold(kind: .credits, raw: "Credit balance is too low", midTurn: true)
        try await Task.sleep(for: .milliseconds(700))
        XCTAssertEqual(lines("accounts.log"), ["default"])
        XCTAssertNil(chat.accountSwitchOffer())
    }

    func testAntigravityAutomaticSwitchSaysItsUsageIsNotReported() async throws {
        let (chat, recorder) = try await start(agent: "antigravity", accounts: ["agy1", "agy2"], limited: ["agy1"],
            rows: [Fx.row("antigravity", "agy1", state: "at", evidence: "reported", resets: reset)])
        chat.sendOwnerMessage("hello")
        try await waitFor("on agy2") { self.lines("accounts.log") == ["agy1", "agy2"] }
        let expected = "Switched to agy2 (its usage is not reported) because agy1 reached its limit until "
            + ChatUsageLimitPresentation.resetLabel(Date(timeIntervalSince1970: floor(reset.timeIntervalSince1970)))
        try await waitFor("system line") { chat.messages.contains { $0.role == "system" && $0.text == expected } }
        XCTAssertEqual(recorder.refreshed, ["antigravity/agy2"])
    }

    func testAntigravityChainOfUnreportedAccountsStopsAtThreeSwitches() async throws {
        let names = ["agy0", "agy1", "agy2", "agy3", "agy4"]
        let (chat, _) = try await start(agent: "antigravity", accounts: names, limited: ["agy0", "agy1", "agy2", "agy3"],
            rows: [Fx.row("antigravity", "agy0", state: "at", evidence: "reported", resets: reset)])
        chat.sendOwnerMessage("hello")
        try await waitFor("cap reached") { self.lines("accounts.log").count == 4 && chat.quotaHold != nil }
        try await Task.sleep(for: .milliseconds(900))
        XCTAssertEqual(lines("accounts.log"), ["agy0", "agy1", "agy2", "agy3"])
        XCTAssertEqual(chat.accountSwitchEpisode.automaticSwitches, 3)
    }

    func testACompletedTurnEndsTheEpisode() async throws {
        let (chat, _) = try await start(accounts: ["default", "work"], limited: ["default"],
            rows: [atLimit("claude", "default"), fine("claude", "work")])
        chat.sendOwnerMessage("hello")
        try await waitFor("answered on work") { chat.messages.contains { $0.role == "assistant" && $0.text == "done on work" } }
        try await waitFor("episode ended") { chat.accountSwitchEpisode == .init() }
    }
}

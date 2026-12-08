import XCTest
@testable import CommandemMenuBar

final class ProfileMenuBuilderTests: XCTestCase {
    private let utc = TimeZone(identifier: "UTC")!
    // Friday 2026-11-13 12:00 UTC.
    private let now = ISO8601DateFormatter().date(from: "2026-11-13T12:00:00Z")!

    private func row(_ provider: String, _ account: String, _ window: String, pct: Double?,
                     limit: String, cache: String? = "fresh", evidence: String = "reported",
                     resets: String? = nil, asOf: String? = nil) -> FleetUsageRow {
        FleetUsageRow(provider: provider, account: account, kind: "subscription", window: window,
                      evidence: evidence, used_pct: pct, resets_at: resets, as_of: asOf, freshness: cache == "fresh" ? 0 : nil, source: "s",
                      limit_state: limit, cache_state: cache)
    }
    private func value(_ rows: [FleetUsageRow]?, _ provider: String = "claude", _ account: String = "work") -> ProfileUsageText.Value {
        ProfileUsageText.value(rows: rows, provider: provider, account: account, now: now, timeZone: utc)
    }
    private func flatten(_ rows: [ProfileMenuRow]) -> [ProfileMenuRow] {
        rows.flatMap { [$0] + flatten($0.submenu) }
    }

    private func accountTitles(environment: [String: String]) -> [String] {
        var input = ProfileMenuInput(ownerName: "Alex", rows: [], now: now, timeZone: utc)
        input.accounts = ["claude": ["default"], "codex": ["default"], "gemini": ["default"], "antigravity": ["default"]]
        return ProfileMenuBuilder.rows(input, environment: environment).map(\.title).filter { $0.contains(" · ") }
    }

    func testCaptureHookHidesGeminiOnlyWhenSet() {
        let hidden = accountTitles(environment: ["COMMANDEM_CAPTURE_HIDE_PROVIDERS": "gemini"])
        XCTAssertFalse(hidden.contains { $0.hasPrefix("Gemini") }, "capture hook drops Gemini: \(hidden)")
        for other in ["Claude", "Codex", "Antigravity"] {
            XCTAssertTrue(hidden.contains { $0.hasPrefix(other) }, "\(other) stays: \(hidden)")
        }
    }

    func testWithoutCaptureHookGeminiIsListed() {
        let shown = accountTitles(environment: [:])
        XCTAssertTrue(shown.contains { $0.hasPrefix("Gemini") }, "normal run lists Gemini: \(shown)")
        XCTAssertEqual(shown.count, 4)
    }

    func testLoadingBeforeTheFirstRead() {
        XCTAssertEqual(value(nil).text, "checking…")
    }

    func testTwoWindowsWithSoonestReset() {
        let v = value([
            row("claude", "work", "5h", pct: 62, limit: "ok", resets: "2026-11-14T09:00:00Z"),
            row("claude", "work", "7d", pct: 81, limit: "ok", resets: "2026-11-18T09:00:00Z"),
        ])
        XCTAssertEqual(v.text, "5h 62% · week 81% · resets Sat 09:00")
        XCTAssertEqual(v.spoken, "Five hour window 62 percent. Weekly 81 percent. Resets Saturday 9 AM.")
        XCTAssertEqual(v.state, .ok)
    }

    func testAtAndNearLimitWordsComeFromGoNotFromThePercentage() {
        let at = value([row("codex", "default", "7d", pct: 97, limit: "at", resets: "2026-11-16T14:00:00Z")], "codex", "default")
        XCTAssertEqual(at.text, "At limit · week 97% · resets Mon 14:00")
        XCTAssertTrue(at.spoken.hasPrefix("At limit. "))
        XCTAssertEqual(value([row("claude", "work", "5h", pct: 92, limit: "near")]).text, "Near limit · 5h 92%")
        // Swift holds no threshold: 99 percent that Go calls ok carries no word.
        XCTAssertEqual(value([row("claude", "work", "5h", pct: 99, limit: "ok")]).text, "5h 99%")
    }

    func testStaleIsKeptAndLabelled() {
        let v = value([row("claude", "work", "7d", pct: 81, limit: "ok", cache: "stale", asOf: "2026-11-13T11:05:00Z")])
        XCTAssertEqual(v.text, "week 81% · stale · age 55m · as of 11:05")
        XCTAssertEqual(value([row("claude", "work", "7d", pct: 81, limit: "ok", cache: "stale")]).text,
                       "week 81% · stale · age unknown · not current")
    }

    func testNotReportedResetAndEmptyAreDistinct() {
        XCTAssertEqual(value([row("gemini", "default", "plan", pct: nil, limit: "unknown", cache: nil, evidence: "unreported")],
                             "gemini", "default").text, "usage not reported")
        XCTAssertEqual(value([], "antigravity", "default").text, "usage not reported")
        XCTAssertEqual(value([row("claude", "work", "5h", pct: nil, limit: "unknown", cache: "fresh", evidence: "unavailable")]).text,
                       "reset, awaiting first turn")
        XCTAssertEqual(value([row("claude", "work", "5h", pct: nil, limit: "unknown", cache: "empty", evidence: "unreported")]).text,
                       "not measured yet")
    }

    func testMenuShapeAndAccountSubmenu() {
        var input = ProfileMenuInput(ownerName: "Alex", rows: [
            row("claude", "work", "7d", pct: 81, limit: "ok"),
            row("claude", "default", "7d", pct: 12, limit: "ok"),
            row("codex", "default", "7d", pct: 97, limit: "at"),
        ], now: now, timeZone: utc)
        input.defaultAccounts = ["claude": "work"]
        input.accounts = ["claude": ["default", "work"], "codex": ["default"], "gemini": ["default"], "antigravity": ["default"]]
        let rows = ProfileMenuBuilder.rows(input)
        XCTAssertEqual(rows.map(\.title), ["Alex", "", "Accounts", "Claude · work", "Codex · default",
                                           "Antigravity · default", "Gemini · default", "Limited-chat count is unknown; coverage incomplete", "", "Usage…", "Edit profile…", "Settings…"])
        XCTAssertEqual(rows[0].kind, .header)
        let claude = rows[3]
        XCTAssertEqual(claude.detail, "week 81%")
        XCTAssertEqual(claude.submenu.map(\.title), ["default", "work", "", "Account & sign-in…", "Manage accounts…"])
        XCTAssertEqual(claude.submenu.map(\.checked), [false, true, false, false, false])
        XCTAssertEqual(claude.submenu[0].detail, "week 12%", "each account shows its own headroom before a switch")
        XCTAssertEqual(claude.submenu[0].action, .setDefaultAccount(provider: "claude", account: "default"))
        XCTAssertEqual(rows[4].accessibilityLabel, "At limit. Codex, account default. Weekly 97 percent.")
        XCTAssertTrue(rows[5].enabled, "named Antigravity profiles are switchable like the other providers")
        XCTAssertFalse(rows[5].submenu.isEmpty)
        XCTAssertEqual(rows.last?.keyEquivalent, ",")
    }

    func testErrorRowKeepsAccountsSwitchable() {
        var input = ProfileMenuInput(rows: nil, usageError: "boom", now: now, timeZone: utc)
        input.accounts = ["claude": ["default", "work"]]
        let rows = ProfileMenuBuilder.rows(input)
        XCTAssertEqual(rows[0].title, "Profile", "no name set")
        XCTAssertTrue(rows.contains { $0.title == "Usage could not be read. Open Usage for details." && !$0.enabled })
        XCTAssertEqual(rows[3].submenu.prefix(2).map(\.title), ["default", "work"])
        XCTAssertFalse(rows.contains { $0.title == "boom" }, "raw errors stay out of the menu")
    }

    func testMissingCliOmitsItsRowAndSavedSelectionIsNeverHidden() {
        var input = ProfileMenuInput(rows: [], now: now, timeZone: utc)
        input.installed = ["gemini": false]
        input.defaultAccounts = ["codex": "team"]
        input.accounts = ["codex": ["default"]]
        let rows = ProfileMenuBuilder.rows(input)
        XCTAssertFalse(rows.contains { $0.title.hasPrefix("Gemini") })
        let codex = rows.first { $0.title == "Codex · team" }
        XCTAssertEqual(codex?.submenu.prefix(2).map(\.title), ["default", "team"])
    }

    func testNoEmDashAnywhere() {
        var input = ProfileMenuInput(ownerName: "Alex", rows: [
            row("claude", "default", "7d", pct: 97, limit: "at", cache: "stale", asOf: "2026-11-13T10:00:00Z"),
        ], usageError: "x", now: now, timeZone: utc)
        input.accounts = ["claude": ["default"]]
        for state in [input, ProfileMenuInput(rows: nil, now: now, timeZone: utc)] {
            for r in flatten(ProfileMenuBuilder.rows(state)) {
                for text in [r.title, r.detail, r.accessibilityLabel] {
                    XCTAssertFalse(text.contains("\u{2014}"), text)
                    XCTAssertFalse(text.contains("\u{2013}"), text)
                }
            }
        }
    }

    func testFooterFigureOnlyFromEightyPercentAndOnlyForDefaultAccounts() {
        let rows = [
            row("claude", "work", "7d", pct: 79.4, limit: "ok"),
            row("claude", "spare", "7d", pct: 99, limit: "at"),
            row("codex", "default", "7d", pct: 60, limit: "ok"),
        ]
        var summary = ProfileFooterSummary.make(rows: rows, defaultAccounts: ["claude": "work"])
        XCTAssertNil(summary.figure, "quiet below 80; an unselected account never shows")
        XCTAssertEqual(summary.accessibilityLabel(name: "Alex"), "Profile and accounts, Alex.")

        summary = ProfileFooterSummary.make(rows: rows + [row("codex", "default", "5h", pct: 97, limit: "at")],
                                            defaultAccounts: ["claude": "work"])
        XCTAssertEqual(summary.figure, "97%")
        XCTAssertTrue(summary.isAtLimit)
        XCTAssertEqual(summary.accessibilityLabel(name: "Alex"),
                       "Profile and accounts, Alex. Highest usage 97 percent, Codex default.")

        summary = ProfileFooterSummary.make(rows: [row("claude", "default", "5h", pct: 84, limit: "ok")], defaultAccounts: [:])
        XCTAssertEqual(summary.figure, "84%")
        XCTAssertFalse(summary.isAtLimit)
        XCTAssertNil(ProfileFooterSummary.make(rows: nil, defaultAccounts: [:]).figure)
    }

    func testSwitchingTheDefaultPinsOpenChatsThatWereInheritingIt() {
        typealias Chat = ProfileDefaultAccountSwitch.OpenChat
        let open = [
            Chat(project: "Harbor", preferenceKey: "Harbor", agent: "claude", account: "default", hasOverride: false),
            Chat(project: "Harbor", preferenceKey: "Harbor", agent: "claude", account: "default", hasOverride: false),
            Chat(project: "Quay", preferenceKey: "Quay", agent: "claude", account: "spare", hasOverride: true),
            Chat(project: "Pier", preferenceKey: "Pier", agent: "codex", account: "default", hasOverride: false),
            Chat(project: "Mole", preferenceKey: "Mole", agent: "claude", account: "work", hasOverride: false),
        ]
        let pins = ProfileDefaultAccountSwitch.pins(open: open, provider: "claude", newDefault: "work")
        XCTAssertEqual(pins.map(\.preferenceKey), ["Harbor"], "one pin per inheriting open chat of that provider")
        XCTAssertEqual(pins.first?.account, "default", "it keeps the account it is on")
    }

    func testApplyChangesTheDefaultForNewChatsOnly() async {
        let suite = "profile-menu-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil; defaults.removePersistentDomain(forName: suite) }
        await MainActor.run {
            ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work")
            XCTAssertEqual(AgentAccountPrefs.global(agent: "claude"), "work")
            XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: "NewProject"), "work")
            XCTAssertEqual(ProfileMenuState.defaultAccounts()["claude"], "work")
        }
    }
}

/// The menu is built on a click. Nothing in its builder or presenter may run
/// a command, read a file or reach across XPC (render-performance doctrine;
/// `usage --fleet` measured 18.9 s).
final class ProfileMenuGuardTests: XCTestCase {
    func testMenuPathDoesNoSubprocessFileOrXPCWork() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        for file in ["ProfileMenuBuilder.swift", "ProfileMenuPresenter.swift"] {
            let source = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/" + file), encoding: .utf8)
            let code = source.split(separator: "\n").filter { !$0.trimmingCharacters(in: .whitespaces).hasPrefix("//") }.joined(separator: "\n")
            for banned in ["CommandemExec", "Process(", "contentsOf", "FileManager", "FileHandle", "SMAppService", "NSXPC", "await "] {
                XCTAssertFalse(code.contains(banned), "\(file) must not use \(banned)")
            }
        }
        // The click handler gathers its input from memory only.
        let footer = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/UserProfile.swift"), encoding: .utf8)
        let start = try XCTUnwrap(footer.range(of: "enum ProfileMenuState"))
        let end = try XCTUnwrap(footer.range(of: "enum ProfileDefaultAccountSwitch"))
        let state = String(footer[start.lowerBound..<end.lowerBound])
        for banned in ["CommandemExec", "Process(", "contentsOf", "FileManager", "await ", "refresh("] {
            XCTAssertFalse(state.contains(banned), "ProfileMenuState must not use \(banned)")
        }
        XCTAssertFalse(footer.contains("AccountUsageStore.shared.refresh("), "opening the menu never triggers a read")
    }

    func testPresenterBuildsANativeMenuWithLabelsAndSubmenus() async {
        await MainActor.run {
            var fired: [ProfileMenuAction] = []
            let rows: [ProfileMenuRow] = [
                .header("Alex"), .separator,
                ProfileMenuRow(title: "Claude · work", detail: "week 81%",
                               submenu: [ProfileMenuRow(title: "work", checked: true,
                                                        action: .setDefaultAccount(provider: "claude", account: "work"))],
                               accessibilityLabel: "Claude, account work. Weekly 81 percent."),
                ProfileMenuRow(title: "Antigravity", detail: "usage not reported", enabled: false),
                ProfileMenuRow(title: "Settings…", action: .openSettings, keyEquivalent: ","),
            ]
            let menu = ProfileMenuPresenter.menu(rows) { fired.append($0) }
            XCTAssertEqual(menu.items.count, 5)
            XCTAssertTrue(menu.items[1].isSeparatorItem)
            XCTAssertEqual(menu.items[2].accessibilityLabel(), "Claude, account work. Weekly 81 percent.")
            XCTAssertEqual(menu.items[2].submenu?.items.first?.state, .on)
            XCTAssertFalse(menu.items[3].isEnabled)
            XCTAssertEqual(menu.items[4].keyEquivalent, ",")
            let leaf = menu.items[4]
            _ = (leaf.target as? NSObject)?.perform(leaf.action!)
            XCTAssertEqual(fired, [.openSettings])
        }
    }
}

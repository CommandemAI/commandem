import Foundation

/// Harness-only inputs for the website's clickable-window captures
/// (`COMMANDEM_LIVE_SNAPSHOT_ONLY=clickwindow`). Every value is fictional Harbor
/// data. In the shipped app both inputs stay nil and the panes read live state.
enum ClickWindowCapture {
    nonisolated(unsafe) static var bridge: BridgeInput?
    nonisolated(unsafe) static var review: ReviewInput?

    static var active: Bool {
        ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "clickwindow"
            && LiveSnapshot.enabled
    }

    /// Builds the fixtures against the real clock so ages read as minutes.
    static func install() {
        seedMidnightTheme()
        BridgeFixtures.nowOverride = Date()
        typealias F = BridgeFixtures
        var input = BridgeInput(
            needsYou: [NeedsYouItem(id: "appr-h1", kind: .approval, project: "Harbor Desk",
                                    reason: "Run command: python3 -I checks.py", age: "2m", ref: "appr-h1")],
            signals: [F.signal(id: "quota:claude", kind: "capacity", state: "ok", severity: "healthy",
                               summary: "weekly window", provider: "claude", usedPct: 34)].compactMap { $0 },
            bridgeSchema: 1,
            finished: BridgeFinished(count: 3, failed: 0, withBranch: 2, since: "today", project: nil),
            stopInForce: false, runnerUp: true)
        input.runs = [
            F.run(id: "run-h1", project: "Harbor API", task: "Reject overbooked requests", phase: "executing",
                  live: "editing harbor.py", minutesAgo: 18),
            F.run(id: "run-h2", project: "Harbor Pocket", task: "Keep unsent notes ordered", phase: "executing",
                  live: "running checks.py", minutesAgo: 7),
            F.run(id: "run-h3", project: "Harbor Desk", task: "Show the return date on checkout", phase: "awaiting-approval",
                  minutesAgo: 3),
            F.run(id: "run-h4", project: "Harbor Guide", task: "List the case contents for a return", phase: "queued"),
        ].compactMap { $0 }
        input.squadrons = [F.squadron(
            id: "sq-harbor01", title: "Harbor launch readiness", project: "Harbor Ops", mission: nil,
            coordinator: "claude (main chat)",
            members: [
                F.squadronMember(id: "claude-1", task: "Reject overbooked requests", commit: "a1b2c3d"),
                F.squadronMember(id: "codex-1", agent: "codex", model: "gpt-5", task: "Keep unsent notes ordered"),
                F.squadronMember(id: "claude-2", task: "Document the expiry boundary", status: "done", commit: "0a9b8c7",
                                 commitMinutesAgo: 15, gradeState: "verified",
                                 gradeLabel: "Verified by check (failed on base 1a88, passed on work 0a9b)", failFirst: "seen"),
            ],
            summary: "{\"members\":3,\"live\":3,\"running\":2,\"done\":1}", minutesAgo: 40)].compactMap { $0 }
        bridge = input
        review = ReviewInput(
            receipts: [
                F.receipt(id: "run-h5", project: "Harbor API", task: "Compute available equipment", reason: "done",
                          branch: "agent/available-equipment", branchState: "open",
                          diffStat: "3 files changed, 84 insertions(+)", minutesAgo: 35),
                F.receipt(id: "run-h6", project: "Harbor Ops", task: "Document the expiry boundary", reason: "done",
                          branch: "agent/expiry-boundary", branchState: "open",
                          diffStat: "2 files changed, 41 insertions(+)", minutesAgo: 80),
            ].compactMap { $0 },
            pullRequests: [],
            decided: ReviewDecided(period: "7 days", count: 5, merged: 4, rejected: 1, estimatedCostUSD: nil))
    }

    /// A capture that forgets the active-theme marker renders the default
    /// palette, not Midnight (seen 2026-11-19). The marker is written here so a
    /// rerun cannot regress. Only an overridden (private) support dir is touched,
    /// and only when the Midnight theme file is already there.
    static func seedMidnightTheme() {
        let env = ProcessInfo.processInfo.environment
        guard !(env["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty else { return }
        let themes = ThemeStore.supportDir.appendingPathComponent("themes")
        guard FileManager.default.fileExists(atPath: themes.appendingPathComponent("commandem-midnight.json").path) else { return }
        try? "commandem-midnight\n".write(to: themes.appendingPathComponent(".active"), atomically: true, encoding: .utf8)
        ThemeStore.reload()
    }

    /// Harness-only: a busy, healthy Harbor Desk Overview (checks passing, agents
    /// running, known token totals, dated activity). Never runs in the shipped app.
    static func overviewInputs(_ base: ProjectOverviewInputs) -> ProjectOverviewInputs {
        typealias D = ProjectOverviewSnapshotData
        let now = Date()
        guard base.project == "Harbor Desk" else { return base }
        let tracker = "[" + [
            D.row(kind: "run", id: "run-h1", agent: "claude", state: "executing", live: true,
                  current: "Show the return date on checkout", run: "run-h1"),
            D.row(kind: "run", id: "run-h2", agent: "codex", state: "executing", live: true,
                  current: "Link the Pocket pickup", run: "run-h2"),
        ].joined(separator: ",") + "]"
        let missions = """
        [{"id":"m-h2","title":"Explain a desk checkout","status":"now","done":2,"total":3},
         {"id":"m-h7","title":"Link the Pocket pickup","status":"now","done":2,"total":3},
         {"id":"m-h3","title":"Add a reservation handoff","status":"next","done":1,"total":3},
         {"id":"m-h8","title":"Print return labels","status":"next","done":0,"total":3}]
        """
        func newsRow(_ i: Int, _ t: String, _ h: Double) -> String {
            "{\"id\":\"commit:H:\(i)\",\"kind\":\"commit\",\"project\":\"Harbor Desk\",\"ts\":\"\(D.iso(now.addingTimeInterval(-h * 3600)))\",\"title\":\"\(t)\",\"significance\":\"feature\"}"
        }
        let news = "[" + [newsRow(1, "feat(desk): show the return date at checkout", 1),
                          newsRow(2, "fix(desk): keep the case contents list ordered", 3)].joined(separator: ",") + "]"
        var json = D.dashboardJSON(name: "Harbor Desk", now: now, tracker: tracker, needs: "[]",
                                   missions: missions, news: news, workbenches: 2)
        json = json.replacingOccurrences(of: "\"dirty\":true", with: "\"dirty\":false")
            .replacingOccurrences(of: "\"ahead\":1", with: "\"ahead\":0")
        var out = base
        if let snap = try? ProjectDashboardSnapshot.decode(Data(json.utf8), expectedProject: "Harbor Desk") {
            out.dashboard = .ok(snap)
        }
        out.checks = .ok([OverviewCheck(name: "rules", ok: true), OverviewCheck(name: "lint", ok: true),
                          OverviewCheck(name: "types", ok: true)])
        func rc(_ i: Int, _ days: Double, _ title: String, _ outcome: String) -> String {
            let at = D.iso(now.addingTimeInterval(-days * 86400))
            let trust = outcome == "verified"
                ? ",\"trust_state\":\"verified\",\"trust_label\":\"Verified by check\",\"known_by\":\"check failed on base, passed on work\"" : ""
            return "{\"project\":\"Harbor Desk\",\"task\":\"\(title)\",\"reason\":\"done\",\"run_id\":\"hr\(i)\",\"finished_at\":\"\(at)\",\"agent\":\"\(i % 3 == 0 ? "codex" : "claude")\",\"kind\":\"autopilot\",\"diff_stat\":\"2 files changed, 40 insertions(+)\",\"title\":\"\(title)\",\"verdict\":{\"outcome\":\"\(outcome)\",\"gate_state\":\"passed\",\"gate_source\":\"verify_command\"\(trust)}}"
        }
        let plan: [(Double, String, String)] = [
            (0.2, "Show the return date", "verified"), (0.6, "Match Pocket terminology", "verified"),
            (1.1, "Avoid collecting borrower identity", "verified"), (1.7, "Add return-date labels", "verified"),
            (2.4, "Describe the equipment catalog", "verified"), (3.3, "Draft the notice wording", "unverified"),
            (4.2, "Keep borrower identity out", "verified"), (5.1, "Link the desk guide", "verified"),
            (6.0, "Review quiet hours", "unverified"),
        ]
        let rj = "[" + plan.enumerated().map { rc($0.offset, $0.element.0, $0.element.1, $0.element.2) }.joined(separator: ",") + "]"
        if let rs = try? JSONDecoder().decode([OverviewReceipt].self, from: Data(rj.utf8)) { out.receipts = .ok(rs) }
        out.commitDates = .ok(D.commitDates(now: now))
        let usage = UsageFixtures.report(now: now, days: 30)
        let activity = OverviewActivity.make(usage, now: now)
        out.agentActivity = activity
        if let days = activity.value?.days {
            let agents = UsageChart.agents(in: days).map { p in
                OverviewTokens.Agent(name: UsageFormat.agent(p), tokens: days.reduce(0) { $0 + ($1.perAgent[p] ?? 0) })
            }
            out.tokens = .ok(OverviewTokens(total: days.reduce(0) { $0 + $1.total }, perAgent: agents,
                                            cacheReadShare: "94%", claudeEstUSD: nil, notRead: [], coverageIncomplete: false))
        }
        return out
    }
}

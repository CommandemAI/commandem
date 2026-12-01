import Foundation

// Synthetic Overview states for the off-screen snapshot harness and tests. No
// real project data: every name, task and number below is invented. Real
// projects' Overview pages are captured by the live-snapshot harness instead,
// which drives the real window over the real registry.

enum ProjectOverviewSnapshotData {
    struct Sample { let name: String; let inputs: ProjectOverviewInputs }

    static func iso(_ d: Date) -> String { ISO8601DateFormatter().string(from: d) }

    static func dashboardJSON(name: String, now: Date, tracker: String, needs: String,
                                      missions: String, news: String, monitor: String = "null",
                                      workbenches: Int = 3, trackerStatus: String = "available",
                                      newsStatus: String = "available") -> String {
        """
        {"schema_version":1,"project":{"name":"\(name)","working_dir":"/tmp/\(name)"},
         "observed_at":"\(iso(now.addingTimeInterval(-300)))",
         "tracker":{"status":"\(trackerStatus)","reason":"Stored.","rows":\(tracker),"has_more":false},
         "account_slots":{"status":"unavailable","reason":"Not delivered.","used":null,"limit":null},
         "missions":{"status":"available","reason":"Saved.","rows":\(missions),"has_more":true},
         "news":{"status":"\(newsStatus)","reason":"Bounded.","rows":\(news),"has_more":false},
         "needs_you":{"status":"available","reason":"Saved.","rows":\(needs),"has_more":false},
         "health":{"status":"available","reason":"Saved.","project":{"git":{"branch":"main","dirty":true,"ahead":1,"behind":0,"fetched_at":"\(iso(now.addingTimeInterval(-900)))","dirty_file_count":4},"monitor":\(monitor),"last_action":"","last_action_time":null,"workbench_count":\(workbenches)}},
         "usage":{"status":"unavailable","reason":"None.","rows":[],"has_more":false},
         "limits":[],"sources":{}}
        """
    }

    static let hint = #"{"available":false,"reason":"r"}"#
    static func row(kind: String, id: String, agent: String, state: String, live: Bool = false,
                            current: String? = nil, recorded: String? = nil, run: String? = nil) -> String {
        func q(_ s: String?) -> String { s.map { "\"\($0)\"" } ?? "null" }
        return """
        {"kind":"\(kind)","id":"\(id)","agent":"\(agent)","model":null,"account":null,"state":"\(state)",
         "live_verified":\(live),"current_task":\(q(current)),"recorded_task":\(q(recorded)),"run_id":\(q(run)),
         "session_id":null,"last_completed":null,"actions":{"open":\(hint),"steer":\(hint),"stop":\(hint)}}
        """
    }

    private static func receipt(_ i: Int, daysAgo: Double, now: Date, reason: String, outcome: String,
                                note: String?, title: String?) -> String {
        let at = iso(now.addingTimeInterval(-daysAgo * 86400))
        func q(_ s: String?) -> String { s.map { "\"\($0)\"" } ?? "null" }
        // "work_only" is the frozen outcome "verified" for a gate that passed
        // on the work with no base run: Go's trust state says unproven, so
        // the Overview must NOT count it as Verified. A plain "verified" row
        // here is one Go's rule calls verified.
        let frozen = outcome == "work_only" ? "verified" : outcome
        let trust: String
        switch outcome {
        case "verified":
            trust = ",\"trust_state\":\"verified\",\"trust_label\":\"Verified by check\",\"known_by\":\"outcome gate g, run r\(i): failed on base 1a2b3c4, passed on work branch agent/r\(i), check g\""
        case "work_only":
            trust = ",\"trust_state\":\"check_passed_unproven\",\"trust_label\":\"Check passed, not shown to discriminate\",\"known_by\":\"outcome gate g, run r\(i): passed on the work arm; no base arm ran, so nothing shows this check can fail\""
        default:
            trust = ""
        }
        let verdict = outcome.isEmpty ? "null"
            : "{\"outcome\":\"\(frozen)\",\"gate_state\":\"passed\",\"gate_source\":\"verify_command\",\"note\":\(q(note))\(trust)}"
        let titleField = title.map { ",\"title\":\"\($0)\"" } ?? ""
        return "{\"project\":\"Sample\",\"task\":\"ENVIRONMENT (read first): synthetic\",\"reason\":\"\(reason)\",\"run_id\":\"r\(i)\",\"finished_at\":\"\(at)\",\"agent\":\"codex\",\"kind\":\"autopilot\",\"diff_stat\":\"2 files changed, 40 insertions(+)\",\"verdict\":\(verdict)\(titleField)}"
    }

    private static func receipts(now: Date, titled: Bool, verdicts: Bool) -> [OverviewReceipt] {
        var rows: [String] = []
        let plan: [(Double, String, String, String?)] = [
            (0.3, "done", "work_only", nil), (0.4, "error", "failed", nil), (1.2, "verified", "unverified", "Verify command passed (not an outcome gate)"),
            (1.3, "verified", "unverified", "Verify command passed (not an outcome gate)"), (2.1, "done", "verified", nil),
            (2.2, "done", "work_only", nil), (2.3, "blocked", "failed", nil), (4.0, "sentinel", "unverified", nil),
            (4.1, "verified", "unverified", "Verify command passed (not an outcome gate)"), (6.0, "done", "verified", nil),
            (9.0, "verified", "unverified", "Verify command passed (not an outcome gate)"), (9.1, "error", "failed", nil),
            (14.0, "done", "work_only", nil), (21.0, "sentinel", "unverified", nil), (21.2, "done", "verified", nil),
        ]
        for (i, p) in plan.enumerated() {
            rows.append(receipt(i, daysAgo: p.0, now: now, reason: p.1, outcome: verdicts ? p.2 : "",
                                note: p.3, title: titled ? "Synthetic run title \(i)" : nil))
        }
        let json = "[" + rows.joined(separator: ",") + "]"
        return try! JSONDecoder().decode([OverviewReceipt].self, from: Data(json.utf8))
    }

    static func commitDates(now: Date) -> [Date] {
        let counts = [4, 9, 2, 0, 6, 12, 3, 0, 0, 7, 5, 1, 8, 2, 0, 3, 10, 4, 0, 1, 6, 2, 9, 3, 0, 5, 7, 1, 4, 2]
        var out: [Date] = []
        for (i, n) in counts.enumerated() {
            for k in 0..<n { out.append(now.addingTimeInterval(-Double(counts.count - 1 - i) * 86400 - Double(k) * 600 - 3600)) }
        }
        return out
    }

    private static let missionRows = """
    [{"id":"m-aaaaaaa1","title":"Ship the first public release","status":"now","done":8,"total":11},
     {"id":"m-aaaaaaa2","title":"Voice and Shortcuts surface","status":"now","done":5,"total":6},
     {"id":"m-aaaaaaa3","title":"A Mission with no tasks yet","status":"now","done":0,"total":0},
     {"id":"m-aaaaaaa4","title":"Verify the usage admin API against real traffic","status":"next","done":0,"total":7},
     {"id":"m-aaaaaaa5","title":"Prototype a Windows shell","status":"next","done":1,"total":9}]
    """

    private static func newsRows(now: Date) -> String {
        func n(_ i: Int, _ title: String, _ sig: String, _ hours: Double) -> String {
            "{\"id\":\"commit:S:\(i)\",\"kind\":\"commit\",\"project\":\"Sample\",\"ts\":\"\(iso(now.addingTimeInterval(-hours * 3600)))\",\"title\":\"\(title)\",\"significance\":\"\(sig)\"}"
        }
        return "[" + [n(1, "feat(ui): add the usage details link", "feature", 1), n(2, "fix(cli): keep typed review comments", "feature", 2),
                      n(3, "chore: bump the handbook stamp", "maintenance", 3), n(4, "docs: describe the work panes", "maintenance", 4)].joined(separator: ",") + "]"
    }

    static func samples(now: Date) -> [Sample] {
        let missions = OverviewMissionCounts(done: 120, now: 5, next: 9, later: 4)
        let busyTracker = "[" + [
            row(kind: "run", id: "w1", agent: "codex", state: "executing", live: true, current: "Rebase the Overview onto main", run: "w1"),
            row(kind: "run", id: "w2", agent: "claude", state: "executing", live: false, current: "Write the probe", run: "w2"),
            row(kind: "run", id: "w3", agent: "codex", state: "awaiting-approval", recorded: "Plan: split the loader", run: "w3"),
            row(kind: "lane", id: "l1", agent: "claude", state: "idle"), row(kind: "lane", id: "l2", agent: "claude", state: "idle"),
            row(kind: "lane", id: "l3", agent: "claude", state: "idle"),
            row(kind: "run", id: "r0", agent: "codex", state: "done", recorded: "Recent task", run: "r0"),
        ].joined(separator: ",")
            + "," + (0..<7).map { row(kind: "run", id: "old\($0)", agent: "codex", state: "killed", recorded: "Old task \($0)", run: "old\($0)") }.joined(separator: ",") + "]"
        let needs = """
        [{"kind":"approval","title":"Bash: git push origin main","detail":"","ref":"ap-1","created":"\(iso(now))"},
         {"kind":"plan","title":"Plan: split the loader","detail":"plan awaiting your approval","ref":"w3","created":"\(iso(now))"},
         {"kind":"blocked","title":"Add the export flag","detail":"blocked: sandbox denied loopback listeners","ref":"r9","created":"\(iso(now))"}]
        """
        let monitorUp = #"{"url":"https://example.test","status":"up","latency_ms":120,"last_checked":null,"consecutive_down":0}"#

        let usageReport = UsageFixtures.report(now: now, days: 30)
        let activity = OverviewActivity.make(usageReport, now: now)
        let activityDays = activity.value!.days
        let tokenAgents = UsageChart.agents(in: activityDays).map { provider in
            OverviewTokens.Agent(name: UsageFormat.agent(provider),
                tokens: activityDays.reduce(0) { $0 + ($1.perAgent[provider] ?? 0) })
        }
        let sampleTokens: OverviewSource<OverviewTokens> = .ok(OverviewTokens(
            total: activityDays.reduce(0) { $0 + $1.total }, perAgent: tokenAgents,
            cacheReadShare: "96%", claudeEstUSD: 4582,
            notRead: Array(Set((usageReport.allAgents?.coverage ?? []).filter { $0.evidence == "not_read" }
                .map { OverviewTokensParse.agentName($0.provider) })).sorted(), coverageIncomplete: true))

        func inputs(_ name: String, dash: String, receipts: OverviewSource<[OverviewReceipt]>,
                    commits: OverviewSource<[Date]>, checks: OverviewSource<[OverviewCheck]>,
                    counts: OverviewSource<OverviewMissionCounts>, unread: Int? = 2,
                    tokens: OverviewSource<OverviewTokens>? = nil) -> ProjectOverviewInputs {
            let snap = try! ProjectDashboardSnapshot.decode(Data(dash.utf8), expectedProject: name)
            return ProjectOverviewInputs(project: name, dashboard: .ok(snap), receipts: receipts,
                                         missionCounts: counts, tokens: tokens ?? sampleTokens,
                                         commitDates: commits, checks: checks, newsUnread: unread, agentActivity: activity)
        }
        let busy = inputs("Sample", dash: dashboardJSON(name: "Sample", now: now, tracker: busyTracker, needs: needs,
                              missions: missionRows, news: newsRows(now: now), monitor: monitorUp),
                          receipts: .ok(receipts(now: now, titled: true, verdicts: true)),
                          commits: .ok(commitDates(now: now)),
                          checks: .ok([OverviewCheck(name: "go_test", ok: false), OverviewCheck(name: "go_vet", ok: true), OverviewCheck(name: "lint", ok: nil)]),
                          counts: .ok(missions))
        let trackerSlots = (1...8).map { WorkbenchSlotJSON(agent: "claude-\($0)", branch: "agent/claude-\($0)", dir: "/w/claude-\($0)") }
        func m(_ i: Int, _ status: String, _ stale: String, _ task: String?, commit: String? = nil, model: String = "sonnet") -> String {
            let t = task.map { "\"\($0)\"" } ?? "null"
            let c = commit.map { #","last_commit":{"sha":"abc","subject":"\#($0)","at":"\#(iso(now.addingTimeInterval(-10800)))"},"grade":{"state":"v","label":"Verified"}"# } ?? ""
            return #"{"id":"claude-\#(i)","agent":"claude","model":"\#(model)","task":\#(t),"status":"\#(status)","staleness":"\#(stale)","silent_seconds":1800,"workbench_dir":"/w/claude-\#(i)","heartbeat_at":"\#(iso(now))"\#(c)}"#
        }
        let trackerMembers = [m(1, "running", "fresh", "Add the agent tracker card", commit: "fix(overview): tile row"),
                              m(2, "running", "fresh", "Write the Checks tiles"),
                              m(3, "waiting_build_slot", "fresh", "Release build for the type-check ceiling"),
                              m(4, "waiting_owner", "fresh", "Approve the migration plan"),
                              m(5, "running", "stale", "Soak run on a quiet machine", model: "opus"),
                              m(6, "done", "fresh", "Landed the News badge", commit: "feat(nav): News badge")].joined(separator: ",")
        let trackerSquadrons = try! JSONDecoder().decode(SquadronListJSON.self,
            from: Data(#"{"squadrons":[{"id":"sq-1","project":"Sample","open":true,"members":[\#(trackerMembers)]}]}"#.utf8)).squadrons
        var busySeeded = busy
        busySeeded.workbenches = .ok(trackerSlots); busySeeded.squadrons = .ok(trackerSquadrons)
        let seededCampaigns: [OverviewCampaignRow] = [
            OverviewCampaignRow(id: "c1", title: "Ship v1.0 (public open-source release)", status: "now", done: 66, total: 72, due: "2026-12-01"),
            OverviewCampaignRow(id: "c2", title: "Project dashboards and first run", status: "now", done: 3, total: 11, due: nil),
            OverviewCampaignRow(id: "c3", title: "Design as a project tab", status: "next", done: 0, total: 6, due: "2027-01-15"),
            OverviewCampaignRow(id: "c4", title: "Fourth active Campaign (hidden by the cap)", status: "now", done: 1, total: 5, due: nil),
            OverviewCampaignRow(id: "c5", title: "Finished Campaign (never shown)", status: "done", done: 9, total: 9, due: nil)]
        busySeeded.campaigns = .ok(seededCampaigns)
        let busyFinal = busySeeded
        var calm = inputs("Sample", dash: dashboardJSON(name: "Sample", now: now, tracker: busyTracker, needs: "[]",
                              missions: missionRows, news: newsRows(now: now)),
                          receipts: .ok(receipts(now: now, titled: false, verdicts: true)),
                          commits: .ok(commitDates(now: now)), checks: .ok([OverviewCheck(name: "go_test", ok: true)]),
                          counts: .ok(missions))
        calm.campaigns = .ok([OverviewCampaignRow(id: "d1", title: "Finished Campaign", status: "done", done: 4, total: 4, due: nil)])
        // Older receipts: no title, no verdict (an older binary).
        let oldReceipts = inputs("Sample", dash: dashboardJSON(name: "Sample", now: now, tracker: "[" + row(kind: "lane", id: "l1", agent: "claude", state: "idle") + "]",
                                     needs: "[]", missions: missionRows, news: newsRows(now: now)),
                                 receipts: .ok(receipts(now: now, titled: false, verdicts: false)),
                                 commits: .ok(commitDates(now: now)), checks: .ok([]), counts: .ok(missions))
        var failed = busy
        failed.dashboard = .ok(try! ProjectDashboardSnapshot.decode(Data(dashboardJSON(name: "Sample", now: now, tracker: "[]", needs: needs,
                              missions: missionRows, news: "[]", trackerStatus: "unavailable", newsStatus: "invalid").utf8), expectedProject: "Sample"))
        failed.receipts = .unavailable("queue --receipts exited with an error")
        failed.commitDates = .unavailable("git history could not be read")
        failed.checks = .unavailable("check results were not saved")
        failed.agentActivity = .unavailable("The cached agent activity could not be read")
        var empty = inputs("Sample", dash: dashboardJSON(name: "Sample", now: now, tracker: "[]", needs: "[]", missions: "[]", news: "[]", workbenches: 0),
                           receipts: .ok([]), commits: .ok([]), checks: .ok([]),
                           counts: .ok(OverviewMissionCounts(done: 0, now: 0, next: 0, later: 0)), unread: 0)
        empty.campaigns = .ok([])
        let emptyUsage = UsageFixtures.empty()
        empty.tokens = OverviewTokensParse.fromReport(emptyUsage)
        empty.agentActivity = OverviewActivity.make(emptyUsage, now: now)
        let pendingUsage = UsageTokens.decode(#"{"all_agents":{"total":{"tokens":0},"by_agent":[],"daily":[],"coverage":[{"provider":"antigravity","evidence":"not_read"}],"cache":{"files_pending":3}}}"#)!
        var pendingActivity = busy
        pendingActivity.tokens = OverviewTokensParse.fromReport(pendingUsage)
        pendingActivity.agentActivity = OverviewActivity.make(pendingUsage, now: now)
        let unknownUsage = UsageTokens.decode(#"{"all_agents":{"total":{"tokens":42},"by_agent":[{"provider":"codex","tokens":42}],"daily":[{"day":"2026-11-05","tokens":"unknown","cache_read_tokens":0}],"coverage":[],"cache":{"files_pending":0}}}"#)!
        var unknownActivity = busy
        unknownActivity.tokens = OverviewTokensParse.fromReport(unknownUsage)
        unknownActivity.agentActivity = OverviewActivity.make(unknownUsage, now: now)
        var staleJobs = busy
        staleJobs.receipts = .ok((0..<46).map { index in
            let json = receipt(index, daysAgo: Double(23 + index % 3), now: now,
                               reason: "verified", outcome: "unverified",
                               note: "Verify command passed (not an outcome gate)", title: "Synthetic old job")
            return try! JSONDecoder().decode(OverviewReceipt.self, from: Data(json.utf8))
        })
        // The three model states of a tracker row: not started (no lane on the
        // slot), started but the model is unknown, and a reported model.
        var modelStates = calm
        modelStates.workbenches = .ok((1...3).map { WorkbenchSlotJSON(agent: "claude-\($0)", branch: "agent/claude-\($0)", dir: "/w/claude-\($0)") })
        func started(_ i: Int, model: String) -> String {
            #"{"id":"claude-\#(i)","agent":"claude","model":\#(model),"task":"Check the model line","status":"running","staleness":"fresh","silent_seconds":60,"workbench_dir":"/w/claude-\#(i)","chat_address":"claude@s\#(i)","session_id":"sess-\#(i)","heartbeat_at":"\#(iso(now))"}"#
        }
        modelStates.squadrons = .ok(try! JSONDecoder().decode(SquadronListJSON.self,
            from: Data(#"{"squadrons":[{"id":"sq-1","project":"Sample","open":true,"members":[\#(started(1, model: "null")),\#(started(2, model: "\"claude-sonnet-5-5\""))]}]}"#.utf8)).squadrons)
        return [Sample(name: "tracker-model-states", inputs: modelStates),
                Sample(name: "pending-activity", inputs: pendingActivity), Sample(name: "unknown-activity", inputs: unknownActivity),
                Sample(name: "stale-jobs", inputs: staleJobs), Sample(name: "busy", inputs: busyFinal), Sample(name: "calm", inputs: calm),
                Sample(name: "old-receipts", inputs: oldReceipts), Sample(name: "failed-sources", inputs: failed),
                Sample(name: "empty", inputs: empty)]
    }
}

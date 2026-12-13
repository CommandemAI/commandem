import AppKit
import Foundation

/// Harness-only inputs for the website's clickable-window captures
/// (`COMMANDEM_LIVE_SNAPSHOT_ONLY=clickwindow`). Every value is fictional Harbor
/// data. In the shipped app both inputs stay nil and the panes read live state.
enum ClickWindowCapture {
    nonisolated(unsafe) static var bridge: BridgeInput?
    nonisolated(unsafe) static var review: ReviewInput?
    /// Live-scene seams (ONLY=review): the diff the Review pane shows and the per-project branch review
    /// rows, so the assembled window renders without shelling `commandem` or git.
    nonisolated(unsafe) static var reviewDiff: ReviewDiffContent?
    nonisolated(unsafe) static var branchRows: [BranchReviewView.BranchRow]?
    nonisolated(unsafe) static var branchDiffs: [String: String]?

    /// Content size in points; the capture reports the pixel size it actually got.
    /// Start at the top so the activity tiles and their values are in frame.
    static var overviewScroll: CGFloat {
        CGFloat(Double(ProcessInfo.processInfo.environment["COMMANDEM_CW_OVERVIEW_SCROLL"] ?? "") ?? 0)
    }
    /// The narrower Overview keeps the same top anchor in dual-pane captures.
    static var dualOverviewScroll: CGFloat {
        CGFloat(Double(ProcessInfo.processInfo.environment["COMMANDEM_CW_DUAL_SCROLL"] ?? "") ?? 0)
    }
    /// COMMANDEM_CW_STATES=1 also captures the clickable states (menus, filters, tabs).
    /// COMMANDEM_CW_BRIDGE_CANDIDATES=1 also captures the single-pane Bridge at a range of scroll offsets.
    static var bridgeScrollCandidates: Bool { ProcessInfo.processInfo.environment["COMMANDEM_CW_BRIDGE_CANDIDATES"] == "1" }
    static var captureStates: Bool { ProcessInfo.processInfo.environment["COMMANDEM_CW_STATES"] == "1" }
    static var onlyStates: Bool { ProcessInfo.processInfo.environment["COMMANDEM_CW_ONLY_STATES"] == "1" }
    static var onlyCoordination: Bool {
        ProcessInfo.processInfo.environment["COMMANDEM_CW_ONLY_COORDINATION"] == "1"
    }

    static var expandSquadron: Bool {
        ProcessInfo.processInfo.environment["COMMANDEM_CW_EXPAND_SQUADRON"] == "1"
    }

    static let windowSize = CGSize(width: 1440, height: 900)

    static var active: Bool {
        ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "clickwindow"
            && LiveSnapshot.enabled
    }

    /// Owner profile and Codex quota, decoded from the files scripts/demo_fleet.py
    /// writes under COMMANDEM_SUPPORT_DIR/demo_fleet. The real footer, composer
    /// meter and reader decoders render them; nothing here is typed into a view.
    static func installOwnerProfile() {
        let env = ProcessInfo.processInfo.environment
        guard let support = env["COMMANDEM_SUPPORT_DIR"], !support.isEmpty else { return }
        let dir = URL(fileURLWithPath: support).appendingPathComponent("demo_fleet")
        if let data = try? Data(contentsOf: dir.appendingPathComponent("profile.json")),
           let obj = try? JSONSerialization.jsonObject(with: data) as? [String: String], let name = obj["name"] {
            HarnessPrefs.store.set(name, forKey: UserProfilePrefs.nameKey)
            HarnessPrefs.store.set("", forKey: UserProfilePrefs.emojiKey)
            OwnerMacProfile.nameOverride = name
        }
        OwnerMacProfile.setForTesting(NSImage(contentsOf: dir.appendingPathComponent("profile.png")))
        if let data = try? Data(contentsOf: dir.appendingPathComponent("codex_quota.json")),
           let report = try? JSONDecoder().decode(CodexQuotaReport.self, from: data) {
            CodexQuotaReader.fixture = { _ in report }
        }
    }

    /// Fictional per-agent conversations about the Harbor lending desk.
    static func conversation(agent: String, now: Date) -> [CommandemChat.ChatMessage] {
        func m(_ role: String, _ text: String, _ secondsAgo: Double) -> CommandemChat.ChatMessage {
            .init(role: role, text: text, timestamp: now.addingTimeInterval(-secondsAgo))
        }
        func tool(_ name: String, _ input: String, _ result: String, _ id: String) -> CommandemChat.ChatMessage {
            var t = CommandemChat.ChatMessage(role: "tool", text: "", toolID: id, toolName: name)
            t.toolInput = input
            t.toolResult = result
            return t
        }
        switch agent {
        case "codex":
            return [
                m("user", "Draft the pickup-window rule for Harbor API so Pocket can show it.", 2400),
                m("assistant", "Drafted `pickup_window(opens, closes, now)`. It returns the remaining minutes, or 0 once the window has closed. The edge case is a window that closes exactly at `now`, which counts as closed.", 2300),
                tool("Bash", "python3 -I checks.py", "ok: 2 tests", "cx-1"),
                m("assistant", "Both offline checks pass. Pocket can call it without knowing about time zones.", 2280),
            ]
        case "side":
            return [
                m("user", "Draft a one-line notice for borrowers when equipment is overdue.", 900),
                m("assistant", "Here is a short one, with no names and no penalty wording:\n\n> Your loan is past its return date. Please bring it back to the desk, or ask us for more time.\n\nI kept it to one sentence so it fits the Pocket reminder.", 840),
                m("user", "Good. Keep that wording for the guide too.", 300),
                m("assistant", "Done. I will reuse the same sentence in the late-return page, so the two never drift apart.", 240),
            ]
        case "antigravity":
            return [
                m("user", "Is the return-note wording clear to someone picking up a tripod for the first time?", 5200),
                m("assistant", "Mostly. \"Check the case, accessories, and return-date label\" is clear, but \"accessories\" is vague for a tripod. I would name the usual parts: legs, quick-release plate and bag.\n\nSuggested wording:\n\n> Check the bag, the legs and the quick-release plate, then the return-date label.", 5100),
            ]
        default:
            return [
                m("user", "Show the return date on the desk checkout screen.", 3300),
                tool("Read", "harbor.py", "reviewed", "cl-1"),
                m("assistant", "Done. The checkout note now ends with the return-date label:\n\n```python\nRETURN_NOTE = \"Check the case, accessories, and return-date label.\"\n```\n\nI ran the offline rule checks: `python3 -I checks.py` passed, 2 tests.", 3200),
                m("user", "Does an overdue borrower still get a loan?", 1500),
                m("assistant", "No. `can_checkout` returns false when the borrower is overdue, and the second check covers that case. I did not change the rule, only the note.", 1440),
                m("user", "What happens if the API reports zero available units?", 1100),
                tool("Bash", "python3 -I -c \"from harbor import can_checkout; print(can_checkout(0, False))\"", "False", "cl-2"),
                m("assistant", "The desk refuses the checkout and keeps the item on the shelf list. Three things matter here:\n\n- **Zero units:** `can_checkout(0, False)` is `False`, so no loan is created.\n- **Overdue:** `can_checkout(2, True)` is also `False`.\n- **Neither:** the borrower gets the return-date label, which is the new text.", 1050),
                m("user", "Have Codex draft the pickup window and ask Antigravity to review the wording.", 400),
                m("system", "Commandem: Opened Harbor launch readiness and linked the pickup and wording lanes.", 390),
                note("@codex-1", lane: "codex@3f1b5000-0000-4000-8000-000000000001", "The pickup window closes at the stated minute. Both boundary checks passed.", 340, now),
                note("@antigravity-1", lane: "antigravity@3f1b5000-0000-4000-8000-000000000002", "Use ‘Ready until 4:30 PM’ on the pickup screen. It tells borrowers when to arrive.", 270, now),
                m("assistant", "I added the pickup rule and the reviewed wording to the Harbor Desk handoff.", 210),
            ]
        }
    }

    private static func note(_ sender: String, lane: String, _ text: String, _ secondsAgo: Double, _ now: Date)
        -> CommandemChat.ChatMessage {
        let hint = "\n\n(To reply to \(sender) only: commandem announce --to \(sender) --yes -- Commandem \"<your reply>\"; its current lane address is \(lane))"
        return .init(role: "user", text: ChatAutomaticReason.operatorNote.wirePrefix
                        + "[operator from \(sender)] " + text + hint,
              timestamp: now.addingTimeInterval(-secondsAgo), automaticReason: .operatorNote)
    }

    @MainActor static func linkHarborChat(address: String) {
        guard active, var input = bridge, var squadron = input.squadrons?.first,
              let owner = squadron.members.firstIndex(where: { $0.id == squadron.effectiveCoordinator }) else { return }
        squadron.members[owner].chat_address = address
        input.squadrons = [squadron]
        bridge = input
        SquadronStore.shared.installClickWindowSquadron(squadron)
    }

    /// Builds the fixtures against the real clock so ages read as minutes.
#if DEBUG
    static func install() {
        seedMidnightTheme()
        BridgeFixtures.nowOverride = Date()
        typealias F = BridgeFixtures
        // Consistent with the fixture fleet (scripts/demo_fleet.py): the same
        // approval, stalled session and failing check the status pipeline reports.
        var input = BridgeInput(
            needsYou: [
                NeedsYouItem(id: "appr-h1", kind: .approval, project: "Harbor Desk",
                             reason: "Run command: python3 -I checks.py", age: "2m", ref: "appr-h1"),
                NeedsYouItem(id: "pickup-hold", kind: .plan, project: "Harbor Desk",
                             reason: "Choose how long Pocket holds a reserved item", age: "5m", ref: "m-35cb982b"),
                NeedsYouItem(id: "stall-t1", kind: .stalled, project: "Tideline Auth",
                             reason: "Session went quiet 48m after your last message", age: "48m", ref: "stall-t1"),
                NeedsYouItem(id: "check-l1", kind: .check, project: "Lighthouse Metrics",
                             reason: "Check failing: test_healthy", age: "11m", ref: "check-l1"),
            ],
            signals: [
                F.signal(id: "quota:claude", kind: "capacity", state: "ok", severity: "healthy",
                         summary: "weekly window", provider: "claude", usedPct: 41),
                F.signal(id: "quota:codex", kind: "capacity", state: "ok", severity: "healthy",
                         summary: "weekly window", provider: "codex", usedPct: 27),
                F.signal(id: "service:harbor-api", kind: "service", state: "up", severity: "healthy",
                         summary: "Harbor API staging is up", project: "Harbor API"),
            ].compactMap { $0 },
            bridgeSchema: 1,
            finished: BridgeFinished(count: 5, failed: 1, withBranch: 4, since: "today", project: nil,
                                     failedLastDay: 1, failedLastDayByProject: ["Harbor Desk": 1]),
            stopInForce: false, runnerUp: true)
        input.runs = [
            F.run(id: "run-h1", project: "Harbor Desk", task: "Show the return date on checkout", phase: "executing",
                  live: "editing harbor.py", minutesAgo: 18, agent: "claude", model: "sonnet"),
            F.run(id: "run-h2", project: "Harbor Desk", task: "Link the Pocket pickup", phase: "executing",
                  live: "running checks.py", minutesAgo: 9, agent: "codex", model: "gpt-5"),
            F.run(id: "run-h5", project: "Harbor Guide", task: "Update the late-return page", phase: "executing",
                  live: "editing the return checklist", minutesAgo: 4, agent: "antigravity", model: "default"),
            F.run(id: "run-h4", project: "Kiosk Sketch", task: "Try a large-text kiosk screen", phase: "queued", agent: "claude", model: "sonnet"),
        ].compactMap { $0 }
        // demo_workspace.py gives "Explain a desk checkout" this id.
        var squadron = F.squadron(
            id: "sq-6a4b0a01", title: "Harbor launch readiness", project: "Harbor Desk", mission: "m-f4e69ce5",
            coordinator: "claude-1",
            members: [
                F.squadronMember(id: "claude-1", role: "coordinator", task: "Show the return date on checkout", runID: "run-h1", commit: "a1b2c3d"),
                F.squadronMember(id: "codex-1", agent: "codex", model: "gpt-5", task: "Link the Pocket pickup", runID: "run-h2"),
                F.squadronMember(id: "antigravity-1", role: "reviewer", agent: "antigravity", model: "default",
                                 task: "Review the pickup wording", status: "done", commit: "0a9b8c7",
                                 commitMinutesAgo: 15, gradeState: "verified",
                                 gradeLabel: "Verified by check (failed on base 1a88, passed on work 0a9b)", failFirst: "seen"),
            ],
            summary: "{\"members\":3,\"live\":3,\"running\":2,\"done\":1}", minutesAgo: 40)
        if var fixture = squadron {
            // Snapshot the CLI's recorded-process projection. No provider
            // child is started or given a real PID by the capture harness.
            for i in fixture.members.indices where fixture.members[i].statusVocab == .running {
                fixture.members[i].stop_mode = "pid"
            }
            squadron = fixture
        }
        input.squadrons = squadron.map { [$0] } ?? []
        // The fixture never reads the fleet view, so without this the Bridge says "Loading lanes,
        // Campaigns, Missions and updates" forever (not a race; there is nothing to wait for).
        // Fictional Harbor lanes, one Campaign, one Mission and two updates, all sources available.
        let iso = ISO8601DateFormatter()
        let at = { (minutes: Double) in iso.string(from: Date().addingTimeInterval(-minutes * 60)) }
        // Built as typed values, not one JSON literal, so agent names stay single-token identifiers
        // (AgentCopyGuardTests allows those) and display names come from the app's own sources.
        func lane(_ id: String, _ kind: String, _ name: String, _ project: String, _ agent: String,
                  _ model: String, _ task: String, result: String, minutes: Double) -> [String: Any] {
            ["id": id, "kind": kind, "name": name, "project": project, "agent": agent, "model": model,
             "status": "running", "current_task": task, "last_result": result,
             "last_update": at(minutes), "age_seconds": Int(minutes * 60)]
        }
        let available: [String: Any] = ["status": "available"]
        let view: [String: Any] = [
            "lanes": [
                lane("lane-h1", "squadron_member", "claude-1", "Harbor Desk", "claude", "sonnet",
                     "Show the return date on checkout", result: "Checkout rule passed two checks", minutes: 2),
                lane("lane-h2", "squadron_member", "codex-1", "Harbor Desk", "codex", "gpt-5",
                     "Link the Pocket pickup", result: "Pickup window verified", minutes: 5),
                lane("lane-h5", "chat_lane", "antigravity-2", "Harbor Guide", "antigravity", "default",
                     "Update the late-return page", result: "Pickup wording reviewed", minutes: 4),
            ],
            "campaigns": [["id": "c-6262d76b", "title": "A clear lending counter", "project": "Harbor Desk",
                           "done": 1, "total": 5]],
            "missions": [["id": "m-35cb982b", "title": "Link the Pocket pickup", "project": "Harbor Desk",
                          "done": 1, "total": 4, "last_update": at(5)]],
            "updates": [
                ["at": at(15), "kind": "landing", "project": "Harbor Desk", "ref": "0a9b8c7",
                 "summary": "Review the pickup wording, verified"],
                ["at": at(40), "kind": "mission_comment", "project": "Harbor Desk", "ref": "m-35cb982b",
                 "summary": "Pickup window rule drafted"],
            ],
            "busy": 3, "waiting_on_you": 2,
            "sources": ["chat_lanes": available, "squadrons": available, "workbenches": available,
                        "approvals": available, "runs": available],
        ]
        let payload: [String: Any] = ["schema_version": 1, "bridge_view": view]
        let fleetView = (try? JSONSerialization.data(withJSONObject: payload))
            .flatMap { String(data: $0, encoding: .utf8) } ?? "{}"
        input.command = BridgeCommandSource.decode(ok: true, output: fleetView)
        let receipts = [
            F.receipt(id: "rc-h5", project: "Harbor API", task: "Compute available equipment", reason: "done",
                      branch: "agent/available-equipment", branchState: "open",
                      diffStat: "1 file changed, 2 insertions(+), 1 deletion(-)", minutesAgo: 35,
                      agent: "codex", trust: "verified", trustState: "verified", trustLabel: "Verified by check",
                      knownBy: "Capacity check failed on base 1a88c32 and passed on work 0a9b8c7."),
            F.receipt(id: "rc-h6", project: "Harbor Ops", task: "Document the expiry boundary", reason: "done",
                      branch: "agent/expiry-boundary", branchState: "open",
                      diffStat: "2 files changed, 41 insertions(+)", minutesAgo: 80),
            F.receipt(id: "rc-h7", project: "Tideline Auth", task: "Cap the lockout at fifteen minutes", reason: "done",
                      branch: "agent/lockout-cap", branchState: "open",
                      diffStat: "2 files changed, 27 insertions(+)", minutesAgo: 190),
            F.receipt(id: "rc-h8", project: "Lighthouse Metrics", task: "Add a checkout-time percentile", reason: "done",
                      branch: "agent/checkout-percentile", branchState: "open",
                      diffStat: "3 files changed, 52 insertions(+)", minutesAgo: 75),
        ].compactMap { $0 }
        let failed = [
            F.receipt(id: "rc-h9", project: "Harbor Desk", task: "Check the midnight pickup boundary",
                      reason: "verify-failed", minutesAgo: 53, agent: "claude",
                      trust: "failed", trustState: "failed", trustLabel: "Pickup boundary check failed"),
        ].compactMap { $0 }
        input.failedRecent = failed
        input.recent = (receipts + failed).sorted { $0.finished_at > $1.finished_at }
        input.fleetLatestReceipts = Dictionary(uniqueKeysWithValues: (receipts + failed).map { ($0.project, $0) })
        bridge = input
        review = ReviewInput(
            receipts: receipts,
            pullRequests: [],
            decided: ReviewDecided(period: "7 days", count: 11, merged: 9, rejected: 2, estimatedCostUSD: nil))
    }
    /// The same fictional capacity change as the first Review receipt.
    static let harborReviewDiff = BranchDiff(
        project: "Harbor API", branch: "agent/available-equipment",
        stat: "1 file changed, 2 insertions(+), 1 deletion(-)",
        files: [BranchDiffFile(path: "harbor.py", status: "modified", additions: 2, deletions: 1, patch: """
        @@ -40,7 +40,8 @@ def available_equipment(total, reserved, maintenance):
             if total < 0:
                 raise ValueError("total must be positive")
             if reserved < 0:
                 raise ValueError("reservations must be positive")
        -    return total - reserved
        +    unavailable = reserved + maintenance
        +    return max(0, total - unavailable)

         def can_reserve(available, requested):
        """)], total_files: 1)
#else
    static func install() {}
#endif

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
#if DEBUG
    static func overviewInputs(_ base: ProjectOverviewInputs) -> ProjectOverviewInputs {
        typealias D = ProjectOverviewSnapshotData
        let now = Date()
        guard base.project == "Harbor Desk" else { return base }
        let tracker = "[" + [
            D.row(kind: "run", id: "run-h1", agent: "claude", state: "executing", live: true,
                  current: "Show the return date on checkout", run: "run-h1"),
            D.row(kind: "run", id: "run-h2", agent: "codex", state: "executing", live: true,
                  current: "Link the Pocket pickup", run: "run-h2"),
            D.row(kind: "run", id: "run-h6", agent: "antigravity", state: "done",
                  recorded: "Review the pickup wording", run: "run-h6"),
        ].joined(separator: ",") + "]"
        let missions = """
        [{"id":"m-f4e69ce5","title":"Explain a desk checkout","status":"now","done":2,"total":3},
         {"id":"m-35cb982b","title":"Link the Pocket pickup","status":"now","done":1,"total":4},
         {"id":"m-761f51b0","title":"Add a reservation handoff","status":"next","done":1,"total":3}]
        """
        func newsRow(_ i: Int, _ t: String, _ h: Double) -> String {
            "{\"id\":\"commit:H:\(i)\",\"kind\":\"commit\",\"project\":\"Harbor Desk\",\"ts\":\"\(D.iso(now.addingTimeInterval(-h * 3600)))\",\"title\":\"\(t)\",\"significance\":\"feature\"}"
        }
        let news = "[" + [newsRow(1, "feat(desk): show the return date at checkout", 1),
                          newsRow(2, "fix(desk): keep the case contents list ordered", 3)].joined(separator: ",") + "]"
        let needs = """
        [{"kind":"approval","title":"Tool approval","detail":"Run command: python3 -I checks.py","ref":"appr-h1"},
         {"kind":"plan","title":"Pickup hold","detail":"Choose how long Pocket holds a reserved item","ref":"m-35cb982b"}]
        """
        var json = D.dashboardJSON(name: "Harbor Desk", now: now, tracker: tracker, needs: needs,
                                   missions: missions, news: news, workbenches: 2)
        json = json.replacingOccurrences(of: "\"dirty\":true", with: "\"dirty\":false")
            .replacingOccurrences(of: "\"ahead\":1", with: "\"ahead\":0")
            .replacingOccurrences(of: "\"branch\":\"main\"", with: "\"branch\":\"feature/return-date\"")
            .replacingOccurrences(
                of: #""account_slots":{"status":"unavailable","reason":"Not delivered.","used":null,"limit":null}"#,
                with: #""account_slots":{"status":"available","reason":"Seeded.","used":2,"limit":4}"#)
        var out = base
        if let snap = try? ProjectDashboardSnapshot.decode(Data(json.utf8), expectedProject: "Harbor Desk") {
            out.dashboard = .ok(snap)
        }
        out.checks = .ok([OverviewCheck(name: "rules", ok: true), OverviewCheck(name: "lint", ok: true),
                          OverviewCheck(name: "types", ok: true)])
        func rc(_ run: String, _ days: Double, _ title: String, _ outcome: String, agent: String) -> String {
            let at = D.iso(now.addingTimeInterval(-days * 86400))
            let trust = outcome == "verified"
                ? ",\"trust_state\":\"verified\",\"trust_label\":\"Verified by check\",\"known_by\":\"check failed on base, passed on work\"" : ""
            return "{\"project\":\"Harbor Desk\",\"task\":\"\(title)\",\"reason\":\"done\",\"run_id\":\"\(run)\",\"finished_at\":\"\(at)\",\"agent\":\"\(agent)\",\"kind\":\"autopilot\",\"diff_stat\":\"2 files changed, 40 insertions(+)\",\"title\":\"\(title)\",\"verdict\":{\"outcome\":\"\(outcome)\",\"gate_state\":\"passed\",\"gate_source\":\"verify_command\"\(trust)}}"
        }
        let plan: [(Double, String, String)] = [
            (0.2, "Show the return date", "verified"), (0.6, "Match Pocket terminology", "verified"),
            (1.1, "Avoid collecting borrower identity", "verified"), (1.7, "Add return-date labels", "verified"),
            (2.4, "Describe the equipment catalog", "verified"), (3.3, "Draft the notice wording", "unverified"),
            (4.2, "Keep borrower identity out", "verified"), (5.1, "Link the desk guide", "verified"),
        ]
        let otherReceipts = plan.enumerated().map { index, job in
            rc("hr\(index)", job.0, job.1, job.2, agent: index % 3 == 0 ? "codex" : "claude")
        }
        let reviewReceipt = rc("run-h6", 0.003, "Review the pickup wording", "verified", agent: "antigravity")
        let rj = "[" + ([reviewReceipt] + otherReceipts).joined(separator: ",") + "]"
        if let rs = try? JSONDecoder().decode([OverviewReceipt].self, from: Data(rj.utf8)) { out.receipts = .ok(rs) }
        out.commitDates = .ok(D.commitDates(now: now))
        let usage = UsageFixtures.report(now: now, days: 30, scale: 0.0055, weekendDip: true, includeGemini: false)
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
#else
    static func overviewInputs(_ base: ProjectOverviewInputs) -> ProjectOverviewInputs { base }
#endif
}

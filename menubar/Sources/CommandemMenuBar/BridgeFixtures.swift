#if DEBUG
import SwiftUI

// Fixture inputs for the Bridge and Review documents (build order 18, B2).
// Every value here is invented for snapshots, probes and tests; none is read
// from the owner's data. Signals, runs and receipts are decoded from JSON, so
// the fixtures exercise the same decode path as the real CLI output.
enum BridgeFixtures {
    /// Fixed clock so snapshot ages are stable.
    static let nowString = "2026-11-12T20:00:00Z"
    /// Harness-only: the website capture sets the real clock so ages read as minutes, not days.
    nonisolated(unsafe) static var nowOverride: Date?
    static var now: Date { nowOverride ?? ISODateCache.parse(nowString) ?? Date(timeIntervalSince1970: 1_794_000_000) }

    private static func decode<T: Decodable>(_ type: T.Type, _ json: String) -> T? {
        try? JSONDecoder().decode(T.self, from: Data(json.utf8))
    }

    static func ago(_ minutes: Int) -> String {
        let date = now.addingTimeInterval(TimeInterval(-minutes * 60))
        return ISO8601DateFormatter().string(from: date)
    }

    // MARK: signals

    static func signal(id: String, kind: String, state: String, severity: String, summary: String,
                       evidence: String = "", project: String? = nil, provider: String? = nil,
                       tier: Int? = 3, fixState: String? = nil, fixRun: String? = nil,
                       usedPct: Double? = nil, minutesAgo: Int = 5, account: String? = nil) -> CommandemMonitor.Signal? {
        func q(_ s: String?) -> String { s.map { "\"\($0)\"" } ?? "null" }
        let fix = fixState.map { "{\"state\":\"\($0)\",\"run_id\":\(q(fixRun))}" } ?? "null"
        let json = """
        {"id":"\(id)","source":"fixture","kind":"\(kind)","state":"\(state)","severity":"\(severity)",
         "summary":"\(summary)","evidence":"\(evidence)","observed_at":"\(ago(minutesAgo))",
         "fresh_until":"\(ago(-60))","project":\(q(project)),"provider":\(q(provider)),"account":\(q(account)),
         "references":[],"actions":[],"tier":\(tier.map(String.init) ?? "null"),
         "fix":\(fix),"used_pct":\(usedPct.map { String($0) } ?? "null")}
        """
        return decode(CommandemMonitor.Signal.self, json)
    }

    static func run(id: String, project: String, task: String, phase: String, node: String? = nil,
                    origin: String? = nil, live: String? = nil, minutesAgo: Int = 12,
                    agent: String? = nil, model: String? = nil, account: String? = nil) -> AgentRunJSON? {
        func q(_ s: String?) -> String { s.map { "\"\($0)\"" } ?? "null" }
        let json = """
        {"run_id":"\(id)","project":"\(project)","task":"\(task)","phase":"\(phase)","model":\(q(model)),
         "agent":\(q(agent)),"account":\(q(account)),
         "out_tokens":null,"started_at":"\(ago(minutesAgo))","live":\(q(live)),
         "node":\(q(node)),"origin_signal":\(q(origin))}
        """
        return decode(AgentRunJSON.self, json)
    }

    static func receipt(id: String, project: String, task: String, reason: String, branch: String? = nil,
                        branchState: String? = nil, diffStat: String? = nil, minutesAgo: Int = 90,
                        origin: String? = nil, agent: String? = nil, model: String? = nil,
                        trust: String? = nil, trustState: String? = nil, trustLabel: String? = nil,
                        knownBy: String? = nil) -> ReceiptJSON? {
        func q(_ s: String?) -> String { s.map { "\"\($0)\"" } ?? "null" }
        let verdict = trustState.map {
            "{\"trust\":\(q(trust)),\"trust_state\":\"\($0)\",\"trust_label\":\(q(trustLabel)),\"known_by\":\(q(knownBy))}"
        } ?? "null"
        let json = """
        {"project":"\(project)","task":"\(task)","kind":"autopilot","model":\(q(model)),"agent":\(q(agent)),
         "verdict":\(verdict),"reason":"\(reason)",
         "turns":6,"cost_usd":null,"duration_s":420,"verify_fails":0,"run_id":"\(id)",
         "branch":\(q(branch)),"diff_stat":\(q(diffStat)),"branch_state":\(q(branchState)),
         "origin_signal":\(q(origin)),"finished_at":"\(ago(minutesAgo))"}
        """
        return decode(ReceiptJSON.self, json)
    }

    // MARK: bridge inputs

    private static var quiet: [CommandemMonitor.Signal] {
        [signal(id: "service:docs", kind: "service", state: "up", severity: "healthy", summary: "docs site is up",
                project: "Docs Site"),
         signal(id: "quota:claude", kind: "capacity", state: "ok", severity: "healthy", summary: "weekly window",
                provider: "claude", usedPct: 37),
         signal(id: "health:Nimbus", kind: "project-health", state: "fail", severity: "warning",
                summary: "Nimbus has hygiene findings", project: "Nimbus"),
         signal(id: "health:Commandem", kind: "project-health", state: "fail", severity: "warning",
                summary: "Commandem has hygiene findings", project: "Commandem")].compactMap { $0 }
    }

    static var idle: BridgeInput {
        BridgeInput(signals: quiet, bridgeSchema: 1,
                    finished: BridgeFinished(count: 4, failed: 1, withBranch: 2, since: "yesterday", project: nil),
                    stopInForce: false, runnerUp: false)
    }

    private static var waitingItems: [NeedsYouItem] {
        [NeedsYouItem(id: "plan-1", kind: .plan, project: "Nimbus", reason: "Plan ready to approve", age: "12m", ref: "run-plan-1"),
         NeedsYouItem(id: "fail-1", kind: .failedRun, project: "Commandem", reason: "Run failed: max-turns", age: "3h", ref: "run-fail-1"),
         NeedsYouItem(id: "tool-1", kind: .approval, project: "Docs Site", reason: "Bash: git push origin main", age: "1m", ref: "appr-1")]
    }

    static var busy: BridgeInput {
        var input = idle
        input.needsYou = waitingItems
        input.runs = [
            run(id: "run-plan-1", project: "Nimbus", task: "Tighten the retry path and add its test", phase: "awaiting-approval", minutesAgo: 12),
            run(id: "run-r1", project: "Commandem", task: "Port the receipts pane to one document", phase: "executing", live: "editing ReceiptsView.swift", minutesAgo: 41),
            run(id: "run-r2", project: "Docs Site", task: "Fix broken anchors", phase: "planning", node: "studio", minutesAgo: 6),
            run(id: "run-q1", project: "Nimbus", task: "Bump dependencies", phase: "queued"),
            run(id: "run-q2", project: "Data Pipeline", task: "Add a schema test", phase: "queued"),
            run(id: "run-q3", project: "Commandem", task: "Write the release notes", phase: "queued"),
        ].compactMap { $0 }
        input.squadrons = [squadronBeta]
        input.outposts = [BridgeOutpost(name: "studio", reachable: true, stale: false),
                          BridgeOutpost(name: "cloud-agents", reachable: false, stale: true)]
        input.runnerUp = true
        return input
    }

    static var trouble: BridgeInput {
        var input = busy
        let extra = [
            signal(id: "service:api", kind: "service", state: "down", severity: "critical",
                   summary: "api.example.com is down", evidence: "HTTP 503 for 3 checks in a row",
                   project: "Data Pipeline", tier: 1, minutesAgo: 22),
            signal(id: "check:Nimbus", kind: "attention", state: "failing", severity: "critical",
                   summary: "Nimbus: go test failing", evidence: "FAIL TestRetry (0.02s)",
                   project: "Nimbus", tier: 1, fixState: "staged", fixRun: "run-plan-1", minutesAgo: 35),
            signal(id: "quota:codex", kind: "capacity", state: "limited", severity: "warning",
                   summary: "weekly window is limited", provider: "codex", tier: 1, usedPct: 91),
            signal(id: "node:cloud", kind: "node", state: "offline", severity: "critical",
                   summary: "Outpost cloud-agents is not reachable", tier: 1, minutesAgo: 50),
        ].compactMap { $0 }
        input.signals = extra + (input.signals ?? [])
        return input
    }

    /// A CLI that predates tiers: signals present, no bridge_schema.
    static var staleCLI: BridgeInput {
        var input = busy
        input.bridgeSchema = nil
        input.signals = (input.signals ?? []).map { var s = $0; s.tier = nil; s.fix = nil; return s }
        return input
    }

    // MARK: dashboard inputs (Mission m-92ecc379)

    /// Finished runs for the Recently finished timeline: two failures inside 24 hours.
    static var recentReceipts: [ReceiptJSON] {
        [receipt(id: "run-d1", project: "Commandem", task: "Port the receipts pane to one document", reason: "done",
                 branch: "agent/receipts-doc", branchState: "open", minutesAgo: 25, agent: "claude", model: "sonnet",
                 trust: "unverified", trustState: "check_passed_unproven", trustLabel: "Check passed, not shown to discriminate"),
         receipt(id: "run-d2", project: "Nimbus", task: "Retry the flaky upload test", reason: "error", minutesAgo: 70,
                 agent: "codex", model: "gpt-5"),
         receipt(id: "run-d3", project: "Docs Site", task: "Fix broken anchors in the guide", reason: "done", minutesAgo: 140,
                 agent: "gemini", model: "gemini-3-pro", trust: "unverified", trustState: "no_check", trustLabel: "No check ran"),
         receipt(id: "run-d4", project: "Data Pipeline", task: "Add a schema test", reason: "stopped", minutesAgo: 300,
                 agent: "claude", model: "opus"),
         receipt(id: "run-d5", project: "Commandem", task: "Rename the log tab", reason: "done", branch: "agent/rename",
                 branchState: "merged", minutesAgo: 600, agent: "claude", model: "sonnet",
                 trust: "unverified", trustState: "declared_done", trustLabel: "Done, not checked"),
         receipt(id: "run-d6", project: "Nimbus", task: "Bump dependencies", reason: "max-turns", minutesAgo: 2000,
                 agent: "codex", model: "gpt-5"),
        ].compactMap { $0 }
    }

    static var usageSignals: [CommandemMonitor.Signal] {
        [signal(id: "quota:claude:personal", kind: "capacity", state: "ok", severity: "healthy", summary: "weekly window",
                provider: "claude", usedPct: 41, account: "personal"),
         signal(id: "quota:codex:work", kind: "capacity", state: "limited", severity: "warning", summary: "weekly window",
                provider: "codex", usedPct: 88, account: "work"),
         signal(id: "quota:gemini", kind: "capacity", state: "ok", severity: "healthy", summary: "daily window",
                provider: "gemini", usedPct: 12)].compactMap { $0 }
    }

    static var dashboardEmpty: BridgeInput {
        var input = idle
        input.signals = (input.signals ?? []) + usageSignals.prefix(1)
        input.signals?.removeAll { $0.id == "quota:claude" }
        input.squadrons = []
        input.recent = []
        input.failedRecent = []
        input.fleet = []
        input.finished?.failedLastDay = 0
        input.runnerUp = true
        return input
    }

    static var dashboardBusy: BridgeInput {
        var input = busy
        input.needsYou = input.needsYou.map {
            var i = $0
            if i.kind == .approval { i.preview = "git push origin main" }
            return i
        }
        input.runs = [
            run(id: "run-plan-1", project: "Nimbus", task: "Tighten the retry path and add its test", phase: "awaiting-approval",
                minutesAgo: 12, agent: "claude", model: "opus"),
            run(id: "run-r1", project: "Commandem", task: "Port the receipts pane to one document", phase: "executing",
                live: "editing ReceiptsView.swift", minutesAgo: 41, agent: "claude", model: "sonnet", account: "personal"),
            run(id: "run-r2", project: "Docs Site", task: "Fix broken anchors", phase: "planning", node: "studio",
                live: "reading guide/index.md", minutesAgo: 6, agent: "codex", model: "gpt-5", account: "work"),
            run(id: "run-r3", project: "Data Pipeline", task: "Backfill the schema test fixtures", phase: "executing",
                live: "running go test ./schema/...", minutesAgo: 18, agent: "gemini", model: "gemini-3-pro"),
            run(id: "run-q1", project: "Nimbus", task: "Bump dependencies", phase: "queued", agent: "codex", model: "gpt-5"),
            run(id: "run-q2", project: "Data Pipeline", task: "Add a schema test", phase: "queued", agent: "claude", model: "sonnet"),
            run(id: "run-q3", project: "Commandem", task: "Write the release notes", phase: "queued", agent: "claude", model: "haiku"),
        ].compactMap { $0 }
        input.signals = (input.signals ?? []).filter { $0.id != "quota:claude" } + usageSignals
        input.squadrons = [squadronBeta, squadronWebsite]
        input.recent = recentReceipts
        input.failedRecent = recentReceipts.filter { ReviewPlan.isFailure($0.reason) && $0.run_id != "run-d6" }
        input.fleet = fleet
        input.finished = BridgeFinished(count: 5, failed: 2, withBranch: 2, since: "2 days ago", project: nil,
                                        failedLastDay: 2, failedLastDayByProject: ["Nimbus": 1, "Data Pipeline": 1])
        return input
    }

    /// Far more items than the caps: every section must stay bounded.
    static var dashboardMany: BridgeInput {
        var input = dashboardBusy
        let projects = ["Commandem", "Nimbus", "Docs Site", "Data Pipeline"]
        input.needsYou = (0..<30).map { i in
            NeedsYouItem(id: "tool-\(i)", kind: .approval, project: projects[i % 4],
                         reason: "Bash: make deploy target \(i + 1)", age: "\(i + 1)m", ref: "appr-\(i)")
        }
        input.runs = (0..<60).compactMap { i in
            run(id: "many-\(i)", project: projects[i % 4], task: "fixture task \(i + 1): tighten the retry path and its test",
                phase: i % 3 == 0 ? "executing" : "queued", live: i % 3 == 0 ? "editing file_\(i).swift" : nil,
                minutesAgo: i % 90, agent: i % 2 == 0 ? "claude" : "codex", model: i % 2 == 0 ? "sonnet" : "gpt-5")
        }
        return input
    }

    /// Running work, a project waiting on the owner, a check, and one quiet project.
    static var fleet: [BridgeFleetProject] {
        [BridgeFleetProject(name: "Commandem", colorHex: "#7c9cff", monogram: "C",
                            lastActivity: ago(3), lastSummary: "Port the receipts pane to one document",
                            mission: BridgeMissionProgress(title: "Bridge absorbs Home", deadline: .atRisk),
                            aheadOfUpstream: 3, uncommitted: true),
         BridgeFleetProject(name: "Nimbus", colorHex: "#4dd5a7", monogram: "P",
                            lastActivity: ago(12), checksFailing: 1,
                            mission: BridgeMissionProgress(title: "Retry the upload path", deadline: .late)),
         BridgeFleetProject(name: "Docs Site", colorHex: "#ff8a5c", monogram: "D", lastActivity: ago(6)),
         BridgeFleetProject(name: "Data Pipeline", colorHex: "#c792ea", monogram: "D", lastActivity: ago(300)),
         BridgeFleetProject(name: "Quiet Example", monogram: "Q", lastActivity: ago(8 * 24 * 60))]
    }

    static var dashboardFleetCards: BridgeInput {
        let recent = [
            receipt(id: "fleet-failed", project: "Harbor Desk", task: "Check the build",
                    reason: "verify-failed", minutesAgo: 20),
            receipt(id: "fleet-verified", project: "Lake Kit", task: "Check the migration",
                    reason: "done", branch: "work/migration", branchState: "open", minutesAgo: 120,
                    trust: "verified", trustState: "verified", trustLabel: "Verified")
        ].compactMap { $0 }
        return BridgeInput(
            failedRecent: recent.filter { ReviewPlan.isFailure($0.reason) },
            fleet: [
                BridgeFleetProject(name: "Harbor Desk", monogram: "H"),
                BridgeFleetProject(name: "Northstar", monogram: "N", waitingChat: true),
                BridgeFleetProject(name: "Lake Kit", monogram: "L",
                                   mission: BridgeMissionProgress(title: "Land migration", deadline: .late)),
                BridgeFleetProject(name: "Pine Studio", monogram: "P", activeChatAgents: ["claude"],
                                   aheadOfUpstream: 3, uncommitted: true),
                BridgeFleetProject(name: "Field Notes", monogram: "F", lastActivity: ago(8 * 24 * 60)),
            ],
            signals: [], bridgeSchema: 1,
            finished: BridgeLive.finished(from: recent, now: now),
            recent: recent)
    }

    /// Fifty projects, past the default card cap.
    static var crowdedFleet: [BridgeFleetProject] {
        let colors = ["#7c9cff", "#4dd5a7", "#ff8a5c", "#c792ea", "#5ed3d3"]
        return (0..<50).map { i in
            BridgeFleetProject(name: "Project \(i + 1)", colorHex: colors[i % 5],
                               monogram: "P", lastActivity: ago(i * 7), lastSummary: "fixture change \(i + 1)",
                               checksFailing: i % 6 == 0 ? 1 : nil)
        }
    }

    static var dashboardCrowded: BridgeInput {
        var input = dashboardMany
        input.fleet = crowdedFleet
        input.squadrons = [squadronBeta, squadronWebsite, squadronStale, squadronConflict, squadronBeta]
            .enumerated().map { i, s in
                guard i == 4 else { return s }
                return squadron(id: "sq-extra", title: "Fifth squadron", members: [squadronMember(id: "claude-9", task: "Extra")],
                                summary: "{\"members\":1,\"live\":1,\"running\":1}")!
            }
        return input
    }

    /// Every count source failed: the tiles must read Unknown, never zero.
    static var dashboardFailedActions: BridgeInput {
        var input = dashboardEmpty
        input.finished = BridgeFinished(count: 2, failed: 2, withBranch: 1, since: "yesterday", project: nil,
                                        failedLastDay: 2, failedLastDayByProject: ["Nimbus": 2])
        input.failedRuns = [
            BridgeFinishedRun(id: "run-f1", project: "Nimbus", task: "Migrate the store", outcome: "Failed",
                              failed: true, finishedAt: "2026-12-06T10:00:00Z", who: "", runID: "run-f1", branch: "agent/store"),
            BridgeFinishedRun(id: "run-f2", project: "Nimbus", task: "Tidy the readme", outcome: "Stopped",
                              failed: true, finishedAt: "2026-12-06T08:30:00Z", who: "", runID: "run-f2", branch: nil)]
        return input
    }

    static var dashboardRunnerUnknown: BridgeInput {
        var input = dashboardEmpty
        input.runnerUp = nil
        return input
    }

    static var dashboardFailedSources: BridgeInput {
        var input = dashboardBusy
        input.runs = []
        input.runsState = .failed("commandem queue --json: exit status 1")
        input.needsYouPhase = .failed
        input.finished = nil
        input.recent = nil
        input.failedRecent = nil
        input.signals = (input.signals ?? []).filter { $0.kind != "capacity" }
        return input
    }

    /// Sidebar identities for the dashboard snapshots (invented colors and emoji).
    static var avatars: [String: ProjectAvatar] {
        ["Commandem": ProjectAvatar(emoji: nil, colorHex: "#7c9cff", monogram: "C", size: 22),
         "Nimbus": ProjectAvatar(emoji: nil, colorHex: "#4dd5a7", monogram: "P", size: 22),
         "Docs Site": ProjectAvatar(emoji: nil, colorHex: "#ff8a5b", monogram: "D", size: 22),
         "Data Pipeline": ProjectAvatar(emoji: nil, colorHex: "#c792ea", monogram: "D", size: 22)]
    }

    // MARK: squadrons (decoded from JSON, the same path as `squadron ls --json`)

    /// One member as `squadron ls --json` writes it. Every field is optional but id.
    static func squadronMember(id: String, role: String = "builder", agent: String = "claude", model: String = "sonnet",
                               task: String, status: String = "running", staleness: String = "fresh", why: String = "",
                               runID: String? = nil, inProcess: Bool = false, waitPosition: Int = 0, waitOf: Int = 0,
                               commit: String? = nil, commitMinutesAgo: Int = 4, gradeState: String? = nil,
                               gradeLabel: String? = nil, failFirst: String = "none", blockedReason: String? = nil) -> String {
        func q(_ s: String?) -> String { s.map { "\"\($0)\"" } ?? "null" }
        let commitJSON = commit.map { "{\"sha\":\"\($0)\",\"at\":\"\(ago(commitMinutesAgo))\"}" } ?? "null"
        let gradeJSON = gradeState.map { "{\"state\":\"\($0)\",\"label\":\"\(gradeLabel ?? $0)\"}" } ?? "null"
        return """
        {"id":"\(id)","role":"\(role)","agent":"\(agent)","model":"\(model)","task":"\(task)","status":"\(status)",
         "staleness":"\(staleness)","why":"\(why)","run_id":\(q(runID)),"in_process":\(inProcess),
         "wait_position":\(waitPosition),"wait_of":\(waitOf),"last_commit":\(commitJSON),"grade":\(gradeJSON),
         "fail_first":"\(failFirst)","blocked_reason":\(q(blockedReason)),"left_at":null,"dismissed":false}
        """
    }

    static func squadron(id: String, title: String, project: String = "Commandem", mission: String? = "m-4a1c",
                         coordinator: String = "claude (main chat)", members: [String], overlaps: [String] = [],
                         summary: String, coordinatorSilent: String = "", minutesAgo: Int = 95) -> SquadronJSON? {
        func q(_ s: String?) -> String { s.map { "\"\($0)\"" } ?? "null" }
        let json = """
        {"id":"\(id)","title":"\(title)","project":"\(project)","mission_ref":\(q(mission)),"coordinator":"\(coordinator)",
         "created_at":"\(ago(minutesAgo))","open":true,"members":[\(members.joined(separator: ","))],
         "overlaps":[\(overlaps.joined(separator: ","))],"summary":\(summary),"coordinator_silent":"\(coordinatorSilent)"}
        """
        return decode(SquadronJSON.self, json)
    }

    private static let verifiedGrade = (state: "verified", label: "Verified by check (failed on base 1a88, passed on work 0a9b)")

    /// The main case: running, waiting slot, blocked, done two ways, one stale, one overlap.
    static var squadronBeta: SquadronJSON {
        squadron(id: "sq-1a2b3c4d", title: "Beta signing + notarize",
                 members: [
                    squadronMember(id: "claude-1", task: "Sparkle feed signing step", runID: "run-r1", commit: "a1b2c3d"),
                    squadronMember(id: "claude-2", task: "Notarize the package", status: "waiting_build_slot", waitPosition: 2, waitOf: 3),
                    squadronMember(id: "sub-sign", model: "sonnet", task: "Sign helper binaries", inProcess: true),
                    squadronMember(id: "sub-audit", role: "auditor", model: "opus", task: "Check the notary profile name", status: "blocked",
                                   inProcess: true, blockedReason: "needs the notary profile name from the owner"),
                    squadronMember(id: "codex-1", agent: "codex", model: "gpt-5", task: "Entitlements plist cleanup", status: "done",
                                   commit: "d4e5f6a", commitMinutesAgo: 9, gradeState: "claimed", gradeLabel: "done (claimed)", failFirst: "claimed"),
                    squadronMember(id: "claude-3", task: "Hardened runtime flags", status: "done", commit: "0a9b8c7", commitMinutesAgo: 15,
                                   gradeState: verifiedGrade.state, gradeLabel: verifiedGrade.label, failFirst: "seen"),
                    squadronMember(id: "sub-docs", role: "research", model: "haiku", task: "Reading Sparkle docs", staleness: "stale",
                                   why: "silent 24m, last: Reading Sparkle docs", inProcess: true),
                 ],
                 overlaps: ["{\"members\":[\"claude-1\",\"sub-sign\"],\"paths\":[\"menubar/build.sh\",\"scripts/sign.sh\"],\"claims\":[\"signing\"]}"],
                 summary: "{\"members\":7,\"live\":7,\"running\":2,\"waiting_build_slot\":1,\"blocked\":1,\"done\":2,\"stale\":1,\"overlaps\":1}")!
    }

    /// No Mission, a plain two-lane group: the quiet contrast to the beta case.
    static var squadronWebsite: SquadronJSON {
        squadron(id: "sq-5e6f7a8b", title: "Website refresh", project: "Docs Site", mission: nil, coordinator: "codex-1",
                 members: [squadronMember(id: "codex-1", role: "coordinator", agent: "codex", model: "gpt-5", task: "Split the pages by owner"),
                           squadronMember(id: "claude-4", task: "Fix broken anchors")],
                 summary: "{\"members\":2,\"live\":2,\"running\":2}", minutesAgo: 20)!
    }

    /// Stale and dead members, no overlap: the stale case.
    static var squadronStale: SquadronJSON {
        squadron(id: "sq-9c0d1e2f", title: "Receipts cleanup",
                 members: [squadronMember(id: "claude-5", task: "Port receipts to one document", commit: "77aa881"),
                           squadronMember(id: "sub-docs", role: "research", model: "haiku", task: "Reading Sparkle docs", staleness: "stale",
                                          why: "silent 24m, last: Reading Sparkle docs", inProcess: true),
                           squadronMember(id: "claude-4", task: "Rebuild the app bundle", status: "stopped", staleness: "dead",
                                          why: "process ended, did not leave (last beat 3m ago), last: Rebuild the app bundle")],
                 summary: "{\"members\":3,\"live\":3,\"running\":1,\"stale\":1,\"dead\":1,\"stopped\":1}",
                 coordinatorSilent: "coordinator silent since 2026-11-12T19:30:00Z")!
    }

    /// Two members claiming one unit and touching one file, nobody stale: the conflict case.
    static var squadronConflict: SquadronJSON {
        squadron(id: "sq-3a4b5c6d", title: "Signing split",
                 members: [squadronMember(id: "claude-1", task: "Sign the app bundle", commit: "c0ffee1"),
                           squadronMember(id: "claude-2", task: "Sign helper binaries")],
                 overlaps: ["{\"members\":[\"claude-1\",\"claude-2\"],\"paths\":[\"menubar/build.sh\"],\"reserved\":[\"cmd/commandem/runner.go\"],\"claims\":[\"signing\"]}"],
                 summary: "{\"members\":2,\"live\":2,\"running\":2,\"overlaps\":1}")!
    }

    static var squadronsEmpty: BridgeInput {
        var input = idle
        input.squadrons = []
        return input
    }

    static func withSquadrons(_ squadrons: [SquadronJSON]) -> BridgeInput {
        var input = busy
        input.squadrons = squadrons
        return input
    }

    // MARK: review inputs

    static var review: ReviewInput {
        ReviewInput(
            receipts: [
                receipt(id: "run-b1", project: "Commandem", task: "Move the roadmap done tail to one document", reason: "done",
                        branch: "agent/roadmap-doc", branchState: "open", diffStat: "6 files changed, 310 insertions(+)", minutesAgo: 90),
                receipt(id: "run-b2", project: "Nimbus", task: "Retry the flaky upload test", reason: "done",
                        branch: "agent/upload-retry", branchState: nil, diffStat: "2 files changed, 41 insertions(+)", minutesAgo: 200,
                        origin: "check:Nimbus"),
                receipt(id: "run-f1", project: "Docs Site", task: "Rebuild the sitemap", reason: "error", minutesAgo: 300),
                receipt(id: "run-m1", project: "Commandem", task: "Rename the log tab", reason: "done",
                        branch: "agent/rename", branchState: "merged", minutesAgo: 400),
            ].compactMap { $0 },
            pullRequests: [],
            decided: ReviewDecided(period: "7 days", count: 9, merged: 6, rejected: 2, estimatedCostUSD: 12.4))
    }

    static var reviewEmpty: ReviewInput {
        ReviewInput(receipts: [], pullRequests: [],
                    decided: ReviewDecided(period: "7 days", count: 9, merged: 6, rejected: 2, estimatedCostUSD: nil))
    }

    // MARK: review dashboard inputs (Mission m-fd46e6ce)

    /// Open branches in every trust tier, one blocked with the agent's note.
    static var reviewDashboard: ReviewInput {
        let receipts: [ReceiptJSON] = [
            receipt(id: "rv-1", project: "Commandem", task: "Fix British spelling in four docs", reason: "sentinel",
                    branch: "agent/spelling", branchState: "open", diffStat: "5 files changed, 8 insertions(+), 8 deletions(-)",
                    minutesAgo: 180, agent: "claude", model: "sonnet", trust: "unverified", trustState: "declared_done",
                    trustLabel: "Claimed, not checked", knownBy: "the agent reported done; no check ran on this receipt"),
            receipt(id: "rv-2", project: "Nimbus", task: "Retry the flaky upload test", reason: "done",
                    branch: "agent/upload-retry", branchState: "open", diffStat: "2 files changed, 41 insertions(+)",
                    minutesAgo: 60, agent: "codex", model: "gpt-5", trust: "unverified", trustState: "check_passed_unproven",
                    trustLabel: "Check passed, not shown to discriminate",
                    knownBy: "go test ./upload passed on the work; it was not run on the unchanged base"),
            receipt(id: "rv-3", project: "Docs Site", task: "Rebuild the sitemap generator", reason: "blocked",
                    branch: "agent/sitemap", branchState: "open", diffStat: "1 file changed, 3 insertions(+)",
                    minutesAgo: 30, agent: "gemini", model: "gemini-3-pro", trust: "unverified", trustState: "declared_done",
                    trustLabel: "Claimed, not checked", knownBy: "no check ran"),
            receipt(id: "rv-f1", project: "Data Pipeline", task: "Add a schema test", reason: "gate-rejected", minutesAgo: 90,
                    agent: "claude", model: "opus"),
            receipt(id: "rv-m1", project: "Commandem", task: "Rename the log tab", reason: "done", branch: "agent/rename",
                    branchState: "merged", minutesAgo: 400),
        ].compactMap { $0 }
        return ReviewInput(receipts: receipts.map {
            guard $0.run_id == "rv-3" else { return $0 }
            var r = $0; r.blocked_note = "the signing secret is not configured here, so the check cannot run"; return r
        }, pullRequests: [], decided: ReviewDecided(period: "7 days", count: 8, merged: 6, rejected: 2, estimatedCostUSD: nil))
    }

    static var reviewDashboardEmpty: ReviewInput {
        ReviewInput(receipts: [receipt(id: "rv-m1", project: "Commandem", task: "Rename the log tab", reason: "done",
                                       branch: "agent/rename", branchState: "merged", minutesAgo: 400)].compactMap { $0 },
                    pullRequests: [], decided: ReviewDecided(period: "7 days", count: 1, merged: 1, rejected: 0, estimatedCostUSD: nil))
    }

    /// Forty open branches: six cards, the rest in the one document.
    static var reviewDashboardCrowded: ReviewInput {
        var input = scaledReview(receipts: 40)
        input.decided = ReviewDecided(period: "7 days", count: 12, merged: 9, rejected: 3, estimatedCostUSD: nil)
        return input
    }

    /// Branches whose state Go could not read: listed without Merge, never as cards.
    static var reviewUnknownBranches: ReviewInput {
        var input = reviewDashboard
        input.receipts += [
            receipt(id: "rv-u1", project: "Nimbus", task: "Split the upload worker", reason: "done", branch: "agent/split",
                    branchState: nil, diffStat: "4 files changed, 120 insertions(+)", minutesAgo: 240),
            receipt(id: "rv-u2", project: "Docs Site", task: "Move the guide index", reason: "done", branch: "agent/guide",
                    branchState: nil, minutesAgo: 500),
        ].compactMap { $0 }
        return input
    }

    static var reviewPRFailed: ReviewInput {
        var input = reviewDashboard
        input.pullRequests = nil
        input.pullRequestError = "gh: authentication required for github.com"
        return input
    }

    // MARK: scale (probes)

    static func scaled(runs n: Int) -> BridgeInput {
        var input = trouble
        input.runs = (0..<n).compactMap { i in
            run(id: "scale-\(i)", project: ["Commandem", "Nimbus", "Docs Site", "Data Pipeline"][i % 4],
                task: "fixture task \(i + 1): tighten the retry path and its test",
                phase: i % 3 == 0 ? "executing" : "queued", minutesAgo: i % 90)
        }
        return input
    }

    static func scaledReview(receipts n: Int) -> ReviewInput {
        ReviewInput(receipts: (0..<n).compactMap { i in
            receipt(id: "rv-\(i)", project: ["Commandem", "Nimbus", "Docs Site", "Data Pipeline"][i % 4],
                    task: "fixture task \(i + 1): tighten the retry path and its test", reason: "done",
                    branch: "agent/fixture-\(i + 1)", branchState: "open",
                    diffStat: "\(i + 2) files changed, \(40 + i * 7) insertions(+)", minutesAgo: i % 200)
        }, pullRequests: [], decided: nil)
    }
}

/// Snapshot-only host: one Text over the document. The real screen hosts the same
/// attributed string in an NSTextView (slice B3); this preview exists so the
/// off-screen harness can render the documents before any entry point exists.
struct BridgeDocPreview: View {
    let text: AttributedString
    var body: some View {
        ScrollView {
            Text(text).frame(maxWidth: .infinity, alignment: .leading).padding(Space.md)
        }
    }
}
#endif

import Foundation

// DemoData is the App Review / try-it-out fixture set: realistic-looking
// payloads served by CommandemAPI when demo mode is on, so the whole app is
// explorable with NO server. This is display data only -- no business logic
// enters the shell; the fixtures just mimic what the Go core would emit.
// Demo mode exists because commandem iOS is a self-hosted-server client (like
// the Home Assistant or Plex apps), and App Review needs to see the app work
// without standing up a Mac.
enum DemoData {
    static let planningSyncJSON = #"{"schema_version":1,"action":"contract","planning_sync":{"schema_version":1,"capability":"planning_sync","availability":[{"action":"bindings","available":true},{"action":"preview","available":true},{"action":"apply","available":true},{"action":"pull","available":true},{"action":"health","available":true},{"action":"conflicts","available":true},{"action":"receipts","available":true}],"bindings":[],"previews":[],"operations":[],"health":[],"conflicts":[],"receipts":[]}}"#
    static let themes = MobileThemesResponse(
        active: "commandem-midnight",
        themes: [
            MobileTheme(
                id: "commandem-midnight", name: "Commandem Midnight", appearance: "dark",
                background: "#0b1020", foreground: "#dbe7ff", accent: "#7c9cff",
                status: MobileThemeStatus(good: "#63d48a", warn: "#e7c75f", bad: "#ff6b6b", info: "#5ed3d3"),
                surfaces: MobileThemeSurfaces(base: "#0b1020", surface: "#171c2d", elevated: "#272c3b", sidebar: "#121727", inset: "#0a0f1e"),
                source: "commandem:builtin"),
            MobileTheme(
                id: "commandem-paper", name: "Commandem Paper", appearance: "light",
                background: "#f7f5ef", foreground: "#272822", accent: "#356ae6",
                status: MobileThemeStatus(good: "#137333", warn: "#7a5d00", bad: "#b3261e", info: "#00796b"),
                surfaces: MobileThemeSurfaces(base: "#f7f5ef", surface: "#eae8e2", elevated: "#deddd8", sidebar: "#efede7", inset: "#e8e7e1"),
                source: "commandem:builtin"),
        ])

    static let status = StatusResponse(
        attention: [
            Project(name: "commandem", workingDir: "~/Code/commandem", bucket: "attention",
                    summary: "PR #42 awaiting review · checks green",
                    tags: "git:+2 · claude:active", suggest: "review the PR, then `commandem next commandem`",
                    gitBranch: "main", gitDirty: false, gitAhead: 2, gitBehind: 0),
            Project(name: "beacon", workingDir: "~/Code/beacon", bucket: "attention",
                    summary: "nightly check failing: test_alerts.py",
                    tags: "checks:1 failing", suggest: "investigate the failing check",
                    gitBranch: "main", gitDirty: false, gitAhead: 0, gitBehind: 1),
        ],
        active: [
            Project(name: "gamesim", workingDir: "~/Code/gamesim", bucket: "active",
                    summary: "simulation run in progress (2h 14m)",
                    tags: "long-run", suggest: nil,
                    gitBranch: "sim-tuning", gitDirty: true, gitAhead: 0, gitBehind: 0),
        ],
        idle: [
            Project(name: "landscape-site", workingDir: "~/Code/landscape", bucket: "idle",
                    summary: "clean · last commit 3d ago", tags: nil, suggest: nil,
                    gitBranch: "main", gitDirty: false, gitAhead: 0, gitBehind: 0),
            Project(name: "research-notes", workingDir: "~/Code/research", bucket: "idle",
                    summary: "clean · last commit 6d ago", tags: nil, suggest: nil,
                    gitBranch: "main", gitDirty: false, gitAhead: 0, gitBehind: 0),
        ],
        ts: nil, refreshMs: 5000)

    // A Bridge read for demo mode: the same shape the Go handler writes.
    static let bridge: BridgeResponse = try! JSONDecoder().decode(BridgeResponse.self, from: Data(#"""
    {"generated_at":"2026-01-01T00:00:00Z","tiles":[
     {"id":"waiting","label":"Decisions","state":"ok","value":2,"detail":"2 decisions","help":"Approvals, plans, blocked runs and failed runs that are waiting on you."},
     {"id":"running","label":"Running","state":"ok","value":1,"detail":"Planning or executing","help":"Agent runs planning or executing now."},
     {"id":"queued","label":"Queued","state":"ok","value":0,"detail":"Queue is empty","help":"Runs waiting in the queue for the runner."},
     {"id":"failed","label":"Failed, last 24h","state":"ok","value":0,"detail":"None failed","help":"Runs that ended failed or stopped in the last 24 hours."}],
     "cards":[{"project":"commandem","waiting":1,"running":1,"queued":0,"failed":0,"rows":[
       {"kind":"waiting","item_kind":"approval","title":"waiting on your approval: Bash","age":"5m"},
       {"kind":"running","title":"tidy the roadmap","detail":"executing","run_id":"demo-run"}],"rows_total":2}],
     "cards_total":1,"card_cap":6,"row_cap":3,"sources":{"waiting":{"status":"ok"},"runs":{"status":"ok"},"receipts":{"status":"ok"}}}
    """#.utf8))

    // A Bots read for demo mode: the same shape the Go handler writes.
    static let bots: BotsResponse = try! JSONDecoder().decode(BotsResponse.self, from: Data(#"""
    {"templates":[
     {"name":"review-pair","description":"Two reviewers read the same change.","version":1,"builtin":true},
     {"name":"nightly-sweep","description":"Tidy the roadmap and report.","version":3,"builtin":false},
     {"name":"audit","version":2,"builtin":false,"shadows_builtin":true}],
     "loadouts":[{"id":"careful","name":"Careful","agent":"claude"},{"id":"fast","name":"Fast","built_in":true}]}
    """#.utf8))

    static let queue = QueueResponse(
        runs: [
            WebRun(runID: "demo-1", project: "commandem", task: "Add unit tests for the attention rules package",
                   phase: "executing", kind: "conduct", err: nil, outTokens: 12400,
                   startedAt: nil, live: "editing internal/rules/rules_test.go"),
            WebRun(runID: "demo-2", project: "beacon", task: "Fix the flaky nightly alert test",
                   phase: "queued", kind: nil, err: nil, outTokens: nil, startedAt: nil, live: nil),
        ],
        receipts: [
            Receipt(project: "gamesim", task: "Refactor the config parser for speed", kind: "conduct",
                    model: nil, reason: "completed (sentinel)", turns: 9, costUSD: 0.84, durationS: 412,
                    verifyFails: 0, branch: "conduct-gamesim-a1b2", diffStat: "+214 -96",
                    finishedAt: nil),
            Receipt(project: "commandem", task: "Tighten web-surface validation", kind: "autopilot",
                    model: nil, reason: "verified (go test ./...)", turns: 6, costUSD: 0.52, durationS: 287,
                    verifyFails: 1, branch: "auto-commandem-c3d4", diffStat: "+88 -12",
                    finishedAt: nil),
        ])

    static func runDiff(project: String, branch: String) -> RunDiffResponse {
        RunDiffResponse(
            project: project, branch: branch, stat: "2 files changed, 18 insertions(+), 4 deletions(-)",
            diff: """
            diff --git a/internal/example.go b/internal/example.go
            index 1ab2c3d..4ef5a6b 100644
            --- a/internal/example.go
            +++ b/internal/example.go
            @@ -12,3 +12,7 @@ func review() error {
            +    if err := verify(); err != nil {
            +        return err
            +    }
                 return nil
             }
            """, truncated: false)
    }

    static let groups: [GroupInfo] = [
        GroupInfo(name: "Personal", emoji: "⭐", projects: 3),
        GroupInfo(name: "Research", emoji: "🔬", projects: 2),
    ]

    static func projectDetail(name: String) -> ProjectDetail {
        let project = (status.attention + status.active + status.idle)
            .first(where: { $0.name == name }) ?? status.attention[0]
        return ProjectDetail(
            name: project.name, workingDir: project.workingDir,
            bucket: project.bucket, summary: project.summary,
            suggest: project.suggest, gitBranch: project.gitBranch,
            gitDirty: project.gitDirty ?? false, gitAhead: project.gitAhead ?? 0,
            gitBehind: project.gitBehind ?? 0,
            checks: [
                ProjectCheck(name: "unit tests", ok: true),
                ProjectCheck(name: "working tree", ok: !(project.gitDirty ?? false)),
            ])
    }

    static let roadmap = RoadmapResponse(
        projects: [
            RoadmapProject(project: "commandem", now: "Make pair-once mobile control dependable", missionsDone: 31, missionsTotal: 40),
            RoadmapProject(project: "beacon", now: "Repair flaky nightly alerts", missionsDone: 8, missionsTotal: 11),
            RoadmapProject(project: "gamesim", now: nil, missionsDone: 14, missionsTotal: 16),
        ],
        active: 2, missionsDone: 53, missionsTotal: 67,
        missions: [
            RoadmapMission(project: "commandem", durableID: "m-43443443", index: 434,
                        title: "Mobile usefulness hardening", status: "now",
                        note: "Make pair-once remote control dependable and give phone decisions enough evidence.",
                        issue: nil, tasksDone: 3, tasksTotal: 5, due: nil,
                        lastComment: "Approval inbox and Fleet diff review are live.", lastCommentAt: nil),
            RoadmapMission(project: "beacon", durableID: "m-12121212", index: 12,
                        title: "Repair flaky nightly alerts", status: "now",
                        note: "Pin the failing schedule and prove the retry path.",
                        issue: 42, tasksDone: 1, tasksTotal: 3, due: "2026-09-18",
                        lastComment: nil, lastCommentAt: nil),
            RoadmapMission(project: "commandem", durableID: "m-13613613", index: 136,
                        title: "CapBroker app-enforced floors", status: "next",
                        note: nil, issue: nil, tasksDone: nil, tasksTotal: nil,
                        due: nil, lastComment: nil, lastCommentAt: nil),
        ],
        campaigns: [
            RoadmapCampaign(project: "commandem", durableID: "c-43443443", index: 1,
                            title: "Dependable mobile control", status: "now",
                            why: "Carry useful project context away from the Mac.", due: nil,
                            missionsDone: 3, missionsTotal: 5),
        ])

    static func localComments(kind: String, projectID: String, objectID: String) -> LocalCommentsResponse {
        let target = LocalCommentTarget(kind: kind, projectID: projectID, objectID: objectID,
                                        displayPath: "\(projectID) / Demo")
        return LocalCommentsResponse(
            conversationKind: "local_comment", source: "local_store",
            localComments: LocalCommentThreadView(
                exists: true,
                thread: LocalCommentThread(id: "thread-demo", target: target, visibility: "project"),
                comments: [
                    LocalCommentEntry(id: "comment-demo", threadID: "thread-demo", parentID: nil,
                                      revision: "revision-demo", body: "Local planning context stays with this target.",
                                      author: LocalCommentAuthor(kind: "human", id: "demo-owner", displayName: "Paired device"),
                                      createdAt: "2026-09-29T12:00:00Z", editedAt: nil, tombstone: nil,
                                      provenance: LocalCommentProvenance(origin: "local", provider: nil)),
                ]), posted: nil, total: 1, truncated: false)
    }

    static func conductPlan(goal: String) -> [ConductAssign] {
        [
            ConductAssign(project: "commandem", task: "Apply \"\(goal)\" to the Go core: update the affected packages and extend the unit tests."),
            ConductAssign(project: "beacon", task: "Apply \"\(goal)\" to the alerting daemon and refresh its pytest fixtures."),
        ]
    }
}

// --- mobile-parity chat fixtures (demo mode) ---
extension DemoData {
    static var sessions: [ChatSession] {
        [
            ChatSession(id: "a1b2c3d4", provider: "claude", title: "fix the flaky ETL test", lastActivity: Date().addingTimeInterval(-1800), messages: 24),
            ChatSession(id: "e5f6a7b8", provider: "codex", title: "add dark mode to the settings pane", lastActivity: Date().addingTimeInterval(-7200), messages: 12),
            ChatSession(id: "c9d0e1f2", provider: "gemini", title: "investigate the p99 latency spike", lastActivity: Date().addingTimeInterval(-86400), messages: 41),
        ]
    }

    static var transcript: [ChatMessage] {
        #if DEBUG
        if let caseID = ProcessInfo.processInfo.environment["COMMANDEM_IOS_ACTIVITY_CORPUS_CASE"] {
            do { return try MobileActivityFixture.messages(caseID: caseID) }
            catch {
                // A broken visual instrument must not paint the old demo and
                // falsely appear to have delivered the requested treatment.
                return [ChatMessage(role: "assistant", text: "Synthetic activity fixture unavailable.",
                                    ts: nil, provider: "codex", localID: "synthetic-activity-unavailable")]
            }
        }
        #endif
        return [
            ChatMessage(role: "user", text: "The ETL test fails intermittently in CI. Can you find the race?", ts: Date().addingTimeInterval(-1900)),
            ChatMessage(
                role: "assistant",
                text: "Found the race in **`loadBatch`**. The worker now owns its buffer:\n```go\nbuf := make([]byte, batchSize)\nprocess(buf)\n```\nThe regression test passes.",
                ts: Date().addingTimeInterval(-1880), provider: "codex",
                details: [
                    MobileChatDetail(kind: .thinking, correlationID: nil,
                                     title: "Thinking", text: "Compared the shared writes with the worker lifecycle.",
                                     output: nil, filePath: nil, failed: false),
                    MobileChatDetail(kind: .tool, correlationID: "demo-read",
                                     title: "Read", text: "internal/etl/batch.go",
                                     output: "84 lines", filePath: "/code/demo/internal/etl/batch.go", failed: false),
                ],
                usage: MobileChatUsage(inputTokens: 1842, outputTokens: 216,
                                       contextWindow: 200_000, costUSD: 0.012, reported: true)),
            ChatMessage(role: "user", text: "ship it, but add a regression test", ts: Date().addingTimeInterval(-1850)),
        ]
    }

    static var approvals: [RemoteApproval] {
        [RemoteApproval(
            id: "demo-approval", project: "commandem", tool: "Bash",
            preview: "go test ./...", diff: nil, pattern: "go test", kind: "ask", runID: nil,
            createdAt: Date().addingTimeInterval(-45))]
    }

    static var inbox: [RemoteInboxItem] {
        [
            RemoteInboxItem(
                kind: "approval", urgency: 100, project: "commandem",
                title: "Bash: go test ./...", detail: nil, ref: "demo-approval",
                action: "approve-tool demo-approval", url: nil, age: "45s",
                created: Date().addingTimeInterval(-45), node: nil, risk: nil, riskWhy: nil),
            RemoteInboxItem(
                kind: "plan", urgency: 70, project: "fable",
                title: "Add deterministic export receipts",
                detail: "Implement the reviewed plan on an isolated branch and run the release gate.",
                ref: "demo-plan", action: "approve --run demo-plan", url: nil,
                age: "3m", created: Date().addingTimeInterval(-180), node: nil,
                risk: nil, riskWhy: nil),
            RemoteInboxItem(
                kind: "review", urgency: 60, project: "gamesim",
                title: "PR #42: Bound replay memory", detail: "Checks passed",
                ref: "42", action: "review", url: "https://example.com/pull/42",
                age: "12m", created: Date().addingTimeInterval(-720), node: nil,
                risk: nil, riskWhy: nil),
        ]
    }

    static func chatTurn(message: String) -> [ChatEvent] {
        [
            ChatEvent(event: "delta", text: "Looking at ", sessionId: nil, message: nil),
            ChatEvent(event: "delta", text: "the code now… ", sessionId: nil, message: nil),
            ChatEvent(event: "confirm", text: nil, sessionId: nil, message: nil,
                      tool: "Bash", toolInput: "git status", confirmId: "demo-confirm",
                      pattern: "git status"),
            ChatEvent(event: "assistant", text: "Done. I've applied the change on a review branch. (demo)", sessionId: nil, message: nil),
            ChatEvent(event: "result", text: nil, sessionId: "demo-session-\(abs(message.hashValue) % 10000)", message: nil),
        ]
    }
}

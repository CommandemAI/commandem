import Foundation

// DemoData is the App Review / try-it-out fixture set: realistic-looking
// payloads served by CommandemAPI when demo mode is on, so the whole app is
// explorable with NO server. This is display data only -- no business logic
// enters the shell; the fixtures just mimic what the Go core would emit.
// Demo mode exists because commandem iOS is a self-hosted-server client (like
// the Home Assistant or Plex apps), and App Review needs to see the app work
// without standing up a Mac.
enum DemoData {
    static let status = StatusResponse(
        attention: [
            Project(name: "commandem", workingDir: "~/Code/commandem", bucket: "attention",
                    summary: "PR #42 awaiting review · checks green",
                    tags: "git:+2 · claude:active", suggest: "review the PR, then `commandem next commandem`",
                    gitBranch: "master", gitDirty: true, gitAhead: 2, gitBehind: 0),
            Project(name: "beacon", workingDir: "~/Code/beacon", bucket: "attention",
                    summary: "nightly check failing: test_alerts.py",
                    tags: "checks:1 failing", suggest: "investigate the failing check",
                    gitBranch: "master", gitDirty: false, gitAhead: 0, gitBehind: 1),
        ],
        active: [
            Project(name: "hearthsim", workingDir: "~/Code/hearthsim", bucket: "active",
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

    static let queue = QueueResponse(
        runs: [
            WebRun(runID: "demo-1", project: "commandem", task: "Add unit tests for the attention rules package",
                   phase: "executing", kind: "conduct", err: nil, outTokens: 12400,
                   startedAt: nil, live: "editing internal/rules/rules_test.go"),
            WebRun(runID: "demo-2", project: "beacon", task: "Fix the flaky nightly alert test",
                   phase: "queued", kind: nil, err: nil, outTokens: nil, startedAt: nil, live: nil),
        ],
        receipts: [
            Receipt(project: "hearthsim", task: "Refactor the deck parser for speed", kind: "conduct",
                    model: nil, reason: "completed (sentinel)", turns: 9, costUSD: 0.84, durationS: 412,
                    verifyFails: 0, branch: "conduct-hearthsim-a1b2", diffStat: "+214 -96",
                    finishedAt: nil),
            Receipt(project: "commandem", task: "Tighten web-surface validation", kind: "autopilot",
                    model: nil, reason: "verified (go test ./...)", turns: 6, costUSD: 0.52, durationS: 287,
                    verifyFails: 1, branch: "auto-commandem-c3d4", diffStat: "+88 -12",
                    finishedAt: nil),
        ])

    static let groups: [GroupInfo] = [
        GroupInfo(name: "Personal", emoji: "⭐", projects: 3),
        GroupInfo(name: "Research", emoji: "🔬", projects: 2),
    ]

    static func conductPlan(goal: String) -> [ConductAssign] {
        [
            ConductAssign(project: "commandem", task: "Apply \"\(goal)\" to the Go core: update the affected packages and extend the unit tests."),
            ConductAssign(project: "beacon", task: "Apply \"\(goal)\" to the alerting daemon and refresh its pytest fixtures."),
        ]
    }
}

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
}

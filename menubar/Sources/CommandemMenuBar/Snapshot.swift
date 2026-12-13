import AppKit
import Carbon
import CollaborationSyncContract
import CoreText
import Darwin
import GestureContract
import PDFKit
import PlanningSyncContract
import SwiftUI

// Snapshot is a development UI-audit harness. Set POLARIS_SNAPSHOT to
// an output directory and launch the app: it renders every major
// view (with a deterministic fixture model — no subprocesses, no
// network, reproducible) to PNGs via ImageRenderer, then exits. No
// UI-scripting / accessibility flakiness. Not in any normal path —
// the delegate is a no-op unless the env var is set.
//
//   POLARIS_SNAPSHOT=~/Pictures/commandem-snapshots \
//     ./menubar/.build/release/CommandemMenuBar
//
// (menubar/snapshots.sh wraps build + run + reveal.)
final class SnapshotDelegate: NSObject, NSApplicationDelegate {

    // Single-instance lock via flock. macOS does NOT enforce one
    // Commandem per user automatically (bundle-id dedup only applies
    // to Launch Services double-clicks; binary-launched copies,
    // `open -n`, debug builds from .build/arm64/.../debug vs
    // .build/x86_64/.../debug vs release all coexist freely).
    // NSWorkspace exe-URL comparison fails here because each build
    // config has a different path. A shared lock file in the
    // support directory is the only reliable cross-binary guard.
    // Inert under POLARIS_SNAPSHOT (harness runs + exits).
    private var lockFD: Int32 = -1

    // Closing the window keeps the app alive by DEFAULT -- Commandem is a
    // persistent menubar/fleet coordinator (the status stream, attention
    // notifications, and warm chat sessions all outlive a closed window), so it
    // deliberately does not quit on last-window-close the way a document app
    // would. The opt-in `commandem.quitOnWindowClose` pref (Settings -> System)
    // flips it to quit-on-close for anyone who wants that; OFF by default so the
    // standard behavior is unchanged. NEVER quits under the snapshot/soak
    // harnesses -- they open and close the window programmatically.
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
#if DEBUG
        if WindowReuseNativeProbe.requested { return false }
#endif
        let env = ProcessInfo.processInfo
        if env.commandemEnv("SNAPSHOT") != nil || env.commandemEnv("LIVE_SNAPSHOT") != nil
            || env.commandemEnv("SOAK") != nil {
            return false
        }
        return UserDefaults.standard.bool(forKey: "commandem.quitOnWindowClose")
    }

    /// A Dock click on the running app. SwiftUI's default does nothing useful
    /// when the main window is hidden, minimized, on another Space or off-screen
    /// (and the window group claims every external event), so the click is
    /// routed to the same summon path as the global hotkey: it restores or
    /// recreates the main window and brings it to the front. Returning false
    /// stops the default from also opening a second window.
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        let env = ProcessInfo.processInfo
        let harness = env.commandemEnv("SNAPSHOT") != nil || env.commandemEnv("LIVE_SNAPSHOT") != nil
            || env.commandemEnv("SOAK") != nil
        guard DockReopen.takesOverReopen(isSnapshotHarness: harness,
                                         launchOpenerReady: CommandemApp.didOpenAtLaunch) else { return true }
        WindowFocusEvidence.withRoute(.named("dock-reopen"), senderPID: WindowFocusEvidence.senderPID(for: .reopen)) {
            NotificationCenter.default.post(name: .commandemSummon, object: nil)
        }
        return false
    }

    func applicationWillFinishLaunching(_ note: Notification) {
#if DEBUG
        if WindowReuseNativeProbe.requested {
            MainActor.assumeIsolated { WindowReuseNativeProbe.requireReady() }
            NSApp.setActivationPolicy(.accessory)
            return
        }
#endif
        if ProcessInfo.processInfo.commandemEnv("SNAPSHOT") != nil {
            // Render OFF-SCREEN without ever becoming a foreground app. The
            // snapshot process is the FULL @main app, so without this it would
            // activate (NSApp.activate in LaunchWindowOpener) and flash its
            // window -- and `commandem_check.sh` runs `swift test` -> SnapshotTests
            // -> this process every ~15 min, which WAS the "Commandem steals focus
            // on its own" bug. .accessory means no Dock icon and no activation;
            // off-screen NSWindow rendering still works.
            NSApp.setActivationPolicy(.accessory)
            return
        }
        // LIVE_SNAPSHOT drives the REAL on-screen window (LiveSnapshot.swift) and
        // must run ALONGSIDE a live Commandem.app, so it skips the ui.lock
        // singleton -- but unlike SNAPSHOT it does NOT go .accessory: the window
        // has to actually render for cacheDisplay to capture it. The SOAK
        // harness (LiveSoak.swift) needs the identical carve-out for the
        // identical reason (its exit code IS the verdict, so being told to
        // quit here silently passed as exit 0 on its first run).
        if ProcessInfo.processInfo.commandemEnv("LIVE_SNAPSHOT") != nil
            || ProcessInfo.processInfo.commandemEnv("SOAK") != nil {
            // No-activate live snapshots stay a background (accessory) app:
            // windows still order on screen, but the app can never become
            // frontmost on the owner's desktop.
            if LiveSnapshot.noActivate { NSApp.setActivationPolicy(.accessory) }
            return
        }
        // Shares InstanceGuard.supportDir (CommandemApp.swift) rather than its
        // own copy of the lookup, so a COMMANDEM_HOME override is honored here
        // too -- this ui.lock check runs in applicationWillFinishLaunching,
        // EARLIER than InstanceGuard.quitIfDuplicate(), so a second, truly
        // isolated instance (different COMMANDEM_HOME) must pass THIS gate
        // first or it never reaches the later one.
        let support = InstanceGuard.supportDir.path
        try? FileManager.default.createDirectory(
            atPath: support, withIntermediateDirectories: true)
        let lockPath = support + "/ui.lock"
        let fd = open(lockPath, O_CREAT | O_RDWR, 0o644)
        guard fd >= 0 else { return }
        if flock(fd, LOCK_EX | LOCK_NB) != 0 {
            close(fd)
            FileHandle.standardError.write(Data(
                "commandem: another instance already running; exiting.\n".utf8))
            // Try to activate the existing instance via NSWorkspace.
            let myBundle = Bundle.main.bundleIdentifier ?? ""
            if !myBundle.isEmpty,
               let existing = NSWorkspace.shared.runningApplications
                .first(where: { $0.bundleIdentifier == myBundle && $0.processIdentifier != ProcessInfo.processInfo.processIdentifier }) {
                existing.requestActivation(because: "duplicate-launch")
            }
            exit(0)
        }
        lockFD = fd
    }

    func applicationDidFinishLaunching(_ note: Notification) {
#if DEBUG
        if WindowReuseNativeProbe.requested {
            MainActor.assumeIsolated { WindowReuseNativeProbe.requireReady() }
            return
        }
#endif
        guard let out = ProcessInfo.processInfo
            .commandemEnv("SNAPSHOT"), !out.isEmpty else {
            // Users of the old chat presets keep their look (see ChatLookMigration).
            ChatLookMigration.migrateIfNeeded(TestPrefsOverride.defaults)
            AppResponsivenessEvidence.didFinishLaunching()
            if let done = RelaunchReceipt.completeIfPending(
                supportDir: ThemeStore.supportDir, pid: ProcessInfo.processInfo.processIdentifier,
                startedAt: RelaunchReceipt.currentProcessStart() ?? Date()) {
                ChatTrace.note("RELAUNCH-STEP receipt-completed old=\(done.oldPid) new=\(done.newPid ?? 0) requester=\(done.requester)")
            }
            if let done = RelaunchJournal.completeIfAdmitted() {
                ChatTrace.note("RELAUNCH-STEP journal-completed request=\(done.requestId) new=\(done.newPid ?? 0)")
            }
            MouseHitLogger.install()
            PasteKeyLogger.install()
            closeCommandemTerminalWindows()
            MainActor.assumeIsolated { DeviceLinkWatcher.start() }
            // Off by default: a holder left by a crash or an earlier build is
            // closed here, before any pane can offer to restore it.
            if !SeededDemoWorkspace.active {
                TerminalPersistence.applyHistoryPrivacyAtLaunch()
                TerminalPersistence.sweepUnlessKept(
                    runner: TerminalPersistence.processRunner(commandemPath: ChatTransportAdoption.resolveCommandemPathForLaunch()))
            }
            return
        }
        let dir = (out as NSString).expandingTildeInPath
        try? FileManager.default.createDirectory(
            atPath: dir, withIntermediateDirectories: true)
#if DEBUG
        MainActor.assumeIsolated {
            // The chat-look choice set is its own route: it touches no real
            // preference and renders only the long-exchange fixture.
            if ProcessInfo.processInfo.environment["COMMANDEM_CHATLOOK"] == "1" {
                Snapshot.renderChatLooks(into: dir)
            } else if let cohort = ProcessInfo.processInfo.environment["COMMANDEM_NOTELOOK"],
                      cohort == "cohort" || cohort == "tail-vs-document" {
                Snapshot.renderChatLookCohort(into: dir, tailComparisonOnly: cohort == "tail-vs-document")
            } else if let kind = ProcessInfo.processInfo.environment["COMMANDEM_NOTELOOK"], !kind.isEmpty {
                Snapshot.renderNoteLooks(into: dir, kind: kind)
            } else if ProcessInfo.processInfo.environment["COMMANDEM_DEMO_SCREENSHOTS"] == "1" {
                Snapshot.renderDemoScreenshots(into: dir)
            } else {
                Snapshot.renderAll(into: dir)
            }
        }
        FileHandle.standardError.write(
            Data("commandem: wrote UI snapshots to \(dir)\n".utf8))
#else
        // The snapshot fixtures are compiled out of release builds so no
        // sample data ships in the app; `make snapshots` builds debug.
        FileHandle.standardError.write(
            Data("commandem: UI snapshots are not available in a release build\n".utf8))
#endif
        NSApp.terminate(nil)
    }

    // Async, preference-driven quit (mission m-1066c30f): a busy chat gets
    // its bounded/drain/never grace period BEFORE the process actually
    // dies, instead of the unconditional immediate kill applicationWillTerminate
    // below still performs as a fast, always-safe net. AppKit's sanctioned
    // mechanism for "let me finish something before you terminate me" is
    // .terminateLater + a deferred NSApp.reply -- never blocking this
    // thread, which would just wedge the quit instead of gracing it. By the
    // time the reply fires, ChatRegistry's dict is already empty, so
    // applicationWillTerminate's stopAll() runs against nothing and is a
    // harmless no-op.
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
#if DEBUG
        if WindowReuseNativeProbe.requested { return .terminateNow }
#endif
        let env = ProcessInfo.processInfo
        ChatTrace.note("RELAUNCH-STEP should-terminate-entered")
        if env.commandemEnv("SNAPSHOT") != nil || env.commandemEnv("LIVE_SNAPSHOT") != nil
            || env.commandemEnv("SOAK") != nil {
            QuitTrace.note(.decision, detail: "terminateNow reason=harness-env")
            return .terminateNow
        }
        AppResponsivenessEvidence.terminationRequested()
        QuitTrace.note(.decision, detail: "terminateLater reason=stop-chats-and-terminals-first")
        MainActor.assumeIsolated {
            ChatLastRead.flushAll()
            ChatRegistry.shared.stopAllForQuit {
                // Deferred a tick so a reply for an entirely-idle registry
                // (the common case, completion fires synchronously above)
                // never lands inside THIS call frame -- AppKit expects a
                // .terminateLater reply asynchronously, after the delegate
                // method has actually returned .terminateLater below.
                DispatchQueue.main.async {
                    TerminalRegistry.shared.sweepHoldersForQuit()
                    TerminalRegistry.shared.stopAll()
                    WebServerSupervisor.shared.stopAll()
                    CommandemStream.active?.stop()
                    CommandemStream.active = nil
                    closeCommandemTerminalWindows()
                    QuitTrace.note(.reply, detail: "reply=true")
                    NSApp.reply(toApplicationShouldTerminate: true)
                }
            }
        }
        return .terminateLater
    }

    // Quit / Cmd-Q: SwiftUI does not guarantee the Window scene's
    // .onDisappear fires on terminate, so stop every live chat here —
    // otherwise a quit with the window open orphans the `commandem
    // chat` (and its claude + quota lock) until pipe EOF eventually
    // reaps it. This is the deterministic teardown -- applicationShouldTerminate
    // above is now the PRIMARY, preference-aware path; this stays as a fast
    // fallback for any termination route that skips shouldTerminate.
    func applicationWillTerminate(_ note: Notification) {
#if DEBUG
        if WindowReuseNativeProbe.requested { return }
#endif
        MainActor.assumeIsolated { Self.cleanupForTermination() }
    }

    @MainActor
    static func cleanupForTermination() {
        QuitTrace.note(.willTerminate)
        defer { QuitTrace.note(.lastLine, detail: "cleanup-done") }
        AppResponsivenessEvidence.willTerminate()
        // Coalesced read bookmarks reach disk here (see ChatLastRead).
        ChatLastRead.flushAll()
        ChatRegistry.shared.stopAll(preserveForRelaunch: true)
        TerminalRegistry.shared.sweepHoldersForQuit()
        TerminalRegistry.shared.stopAll()
        WebServerSupervisor.shared.stopAll()
        CommandemStream.active?.stop()
        CommandemStream.active = nil
        closeCommandemTerminalWindows()
    }
}

// Close Terminal windows that Commandem created or that are stale
// build artifacts. Matches: custom title starting with "commandem: "
// (from `commandem open`), or containing "CommandemMenuBar" (debug
// binary runs from swift test), or exactly "; exit" (dead shells).
// Called at launch (clean up restored windows from a prior session)
// and at quit (clean up windows from this session).
// Lifecycle cleanup is opportunistic. Only explicit Terminal actions may
// prompt for Automation consent.
func closeCommandemTerminalWindows(
    environment: [String: String] = ProcessInfo.processInfo.environment,
    canAutomateTerminal: () -> Bool = hasTerminalAutomationPermission,
    launch: (Process) throws -> Void = { try $0.run() }
) {
    guard !SeededDemoWorkspace.requested(environment: environment) else { return }
#if DEBUG
    guard !OperationLiveFixture.active else { return }
#endif
    // Capture and soak harnesses own only their own windows. A present
    // marker, including an empty value, must never clean up the user's Terminal.
    guard environment["COMMANDEM_SNAPSHOT"] == nil,
          environment["POLARIS_SNAPSHOT"] == nil,
          environment["COMMANDEM_LIVE_SNAPSHOT"] == nil,
          environment["POLARIS_LIVE_SNAPSHOT"] == nil,
          environment["COMMANDEM_SOAK"] == nil,
          environment["POLARIS_SOAK"] == nil,
          canAutomateTerminal() else { return }
    let script = """
    tell application "Terminal"
        set toClose to {}
        repeat with w in windows
            repeat with t in tabs of w
                set tt to custom title of t
                if tt starts with "commandem: " or tt contains "CommandemMenuBar" or tt is "; exit" then
                    set end of toClose to w
                    exit repeat
                end if
            end repeat
        end repeat
        repeat with w in toClose
            close w
        end repeat
    end tell
    """
    let p = Process()
    p.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
    p.arguments = ["-e", script]
    p.standardOutput = FileHandle.nullDevice
    p.standardError = FileHandle.nullDevice
    p.terminationHandler = { _ in }
    try? launch(p)
}


private func hasTerminalAutomationPermission() -> Bool {
    let bundleID = "com.apple.Terminal"
    guard let terminal = NSRunningApplication.runningApplications(withBundleIdentifier: bundleID).first else {
        return false
    }
    let target = NSAppleEventDescriptor(processIdentifier: terminal.processIdentifier)
    return AEDeterminePermissionToAutomateTarget(
        target.aeDesc, AEEventClass(typeWildCard), AEEventID(typeWildCard), false
    ) == noErr
}

#if DEBUG
// Everything from here to the end of the file is snapshot sample data. It is
// compiled out of release builds so no fixture ships in the app.
@MainActor
enum Snapshot {
    // Snapshot counts use the production stream decoder; approval items use
    // their production decoder and notification reducer. All inputs are synthetic.
    static func reviewQueueFixtureModel(count: Int?) -> CommandemModel {
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: ReviewQueueFixtureDefaults()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        let stream = CommandemStream(model: model, diagnosticsSink: { _ in })
        var event: [String: Any] = [
            "event": "snapshot",
            "projects": [
                // "suggest" + "pending_approvals" match the 3 synthetic
                // approvals seeded below verbatim (internal/rules.Suggest's
                // own approvals wording, rules.go: "%d tool %s waiting for
                // your answer. Open the chat or the Approvals inbox.") --
                // coordinator critique #5/#7: this fixture used to leave
                // both fields unset, so the published screenshot showed
                // "alpha - Idle" in Needs Attention directly above "3
                // approvals" in the stats strip, an owner-eye render-
                // sentinel (a count disagreeing with the list beside it)
                // that was a FIXTURE gap, not a real product bug -- in the
                // real app, project.PendingApprovals feeds both numbers
                // from the same source. "monogram" gives the row a real
                // avatar instead of the "?" fallback this published asset
                // also showed.
                ["name": "alpha", "working_dir": "/synthetic/alpha", "bucket": "attention",
                 "monogram": "AL", "pending_approvals": 3,
                 "suggest": "3 tool approvals waiting for your answer. Open the chat or the Approvals inbox."],
                ["name": "beta", "working_dir": "/synthetic/beta", "bucket": "quiet"]
            ]
        ]
        if let count { event["review_total"] = count }
        stream.handle(line: try! JSONSerialization.data(withJSONObject: event))
        // This fixture never spawns the real `CommandemStream` subprocess (it
        // calls `handle(line:)` directly against a synthetic event), so
        // `model.streamConnected` -- set true only on a real successful
        // process.run() (CommandemStream.swift) -- stayed at its `false`
        // default. Every render of this fixture therefore showed
        // "reconnecting..." (OverviewDialog's header dot + ConnectionStatusBar
        // text), which is exactly what the published 01-command-center-
        // current.png regression showed (Mission 697): a healthy-dashboard
        // marketing fixture that never actually marked itself connected.
        model.streamConnected = true
        model.lastUpdated = Date(timeIntervalSince1970: 1_747_400_000)
        let approvals: [[String: Any]] = (1...3).map {
            ["id": "synthetic-\($0)", "project": "alpha", "tool": "Read", "preview": "Synthetic request \($0)"]
        }
        // Sending a live approvals event would also request native banners.
        // Decode the same domain items and use the normal model reduction only.
        model.pendingApprovals = try! JSONDecoder().decode(
            [ApprovalItem].self, from: JSONSerialization.data(withJSONObject: approvals))
        model.refreshNotificationCount()
        return model
    }

    // Deterministic fixture: projects across every bucket + an agent
    // "planned" task, so the audit shows real layout with real-ish
    // strings (long names, failing/finished/running states).
    // Mission m-4af0507b: dedicated website examples, separate from the small
    // correctness fixtures. Every identity, task and observation is synthetic.
    struct WebsiteShowcaseFixture {
        let model: CommandemModel
        let fleet: HomeFleetFixture
        let cards: [CommandemRoadmapBoard.Mission]
        let tasks: [String: [RoadmapTask]]
    }

    static func websiteShowcaseFixture(captureAsOf: Date = Date()) -> WebsiteShowcaseFixture {
        let names = [
            "Cedar API", "Willow Desktop", "Flint Site", "Slate CLI", "Pocket Reader",
            "Acorn Search", "Marble Data", "Pine Export", "Harbor Auth", "Copper Metrics",
            "Bridge Queue", "Lantern Tests", "Meadow Sync", "Aspen Tasks", "Ember Storage",
            "Grove Site", "Trail Mobile", "Kite Render", "Bloom Assets", "Delta Parser",
            "Stone Release", "Spruce Docs", "Cloud Ledger", "Lake Cache", "Reed Forms",
            "Summit Build", "Orchard Notes", "Moss Index", "Birch Relay", "Echo Sandbox",
        ]
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: ReviewQueueFixtureDefaults()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let suggestions = [
            "2 tool approvals waiting for your answer. Open the chat or the Approvals inbox.",
            "1 tool approval and a plan are ready for your decision.",
            "A plan and 2 completed branches are ready for review.",
        ]
        let colors = ["#5b9dd4", "#9b83d9", "#d79453", "#5eae95", "#c67ea0"]
        let projects: [[String: Any]] = names.enumerated().map { index, name in
            let slug = name.lowercased().replacingOccurrences(of: " ", with: "-")
            var row: [String: Any] = [
                "name": name, "working_dir": "/synthetic/" + slug,
                "bucket": index < 3 ? "attention" : (index < 9 ? "active" : "quiet"),
                "is_periodic": false, "icon_color": colors[index % colors.count],
                "monogram": name.split(separator: " ").prefix(2).map { String($0.prefix(1)) }.joined(),
                "git": ["branch": "main", "dirty": index < 8,
                        "ahead": index < 5 ? 1 : 0, "behind": 0],
            ]
            if index < suggestions.count { row["suggest"] = suggestions[index] }
            if index < 2 { row["pending_approvals"] = index == 0 ? 2 : 1 }
            return row
        }
        let stream = CommandemStream(model: model, diagnosticsSink: { _ in })
        let snapshot: [String: Any] = [
            "event": "snapshot", "projects": projects, "review_total": 7,
        ]
        stream.handle(line: try! JSONSerialization.data(withJSONObject: snapshot))
        model.streamConnected = true
        model.lastUpdated = captureAsOf
        model.pendingApprovals = [
            .init(id: "showcase-tool-1", project: names[0], tool: "Read", preview: "Inspect the validation fixtures"),
            .init(id: "showcase-tool-2", project: names[0], tool: "Bash", preview: "Run the focused request tests"),
            .init(id: "showcase-tool-3", project: names[1], tool: "Bash", preview: "Run the keyboard navigation tests"),
        ]
        model.refreshNotificationCount()

        let runTitles = [
            "Tighten command argument handling", "Preserve reading position", "Improve result ranking",
            "Verify schema migration", "Add export format tests", "Review token expiry paths",
            "Add request timing summary", "Test cancellation ordering", "Isolate temporary directories",
            "Verify conflict resolution", "Review keyboard navigation plan", "Review publishing plan",
        ]
        let runProjects = Array(names[3...12]) + [names[1], names[2]]
        let phases = Array(repeating: "executing", count: 5) + ["planning"]
            + Array(repeating: "queued", count: 4) + Array(repeating: "awaiting_approval", count: 2)
        let runs = runProjects.enumerated().map { index, project in
            AgentRunJSON(run_id: "showcase-run-\(index + 1)", project: project,
                task: runTitles[index], phase: phases[index], model: index.isMultiple(of: 2) ? "codex" : "claude",
                out_tokens: index < 6 ? 480 + index * 210 : nil, started_at: nil,
                live: index < 5 ? "Checking the focused fixtures" : nil)
        }
        let receipts = [
            AgentReceipt(project: names[2], task: "Clarify navigation labels", kind: "autopilot", reason: "done",
                turns: 4, cost_usd: nil, duration_s: 164, branch: "showcase/navigation-labels",
                diff_stat: "3 files changed, 28 insertions(+), 11 deletions(-)", finished_at: nil),
            AgentReceipt(project: names[2], task: "Check asset references", kind: "autopilot", reason: "done",
                turns: 3, cost_usd: nil, duration_s: 92, branch: "showcase/asset-references",
                diff_stat: "2 files changed, 17 insertions(+), 6 deletions(-)", finished_at: nil),
            AgentReceipt(project: names[13], task: "Verify task ordering", kind: "autopilot", reason: "done",
                turns: 3, cost_usd: nil, duration_s: 87, branch: nil, diff_stat: nil, finished_at: nil),
            AgentReceipt(project: names[14], task: "Check storage cleanup", kind: "autopilot", reason: "done",
                turns: 2, cost_usd: nil, duration_s: 63, branch: nil, diff_stat: nil, finished_at: nil),
        ]
        var inbox: [InboxWidgetRow] = model.pendingApprovals.map { approval in
            .init(kind: "approval", urgency: 100, project: approval.project,
                title: approval.preview, detail: "Tool approval needed", ref: approval.id,
                action: "approve-tool " + approval.id, url: nil, age: "2 min ago", node: nil)
        }
        inbox += [
            .init(kind: "plan", urgency: 70, project: names[1], title: "Review keyboard navigation plan",
                detail: "Keep the existing shortcuts and add focus controls", ref: "showcase-run-11",
                action: "approve --run showcase-run-11", url: nil, age: "4 min ago", node: nil),
            .init(kind: "plan", urgency: 70, project: names[2], title: "Review publishing plan",
                detail: "Preview the proposed document changes", ref: "showcase-run-12",
                action: "approve --run showcase-run-12", url: nil, age: "6 min ago", node: nil),
            .init(kind: "run", urgency: 60, project: names[2], title: "Review navigation labels",
                detail: "Completed branch with focused checks", ref: "showcase/navigation-labels",
                action: "queue --receipts", url: nil, age: "12 min ago", node: nil),
            .init(kind: "run", urgency: 60, project: names[2], title: "Review asset references",
                detail: "Completed branch with focused checks", ref: "showcase/asset-references",
                action: "queue --receipts", url: nil, age: "18 min ago", node: nil),
        ]
        var fleet = HomeFleetFixture()
        fleet.runs = runs
        fleet.approvals = model.pendingApprovals.map {
            ApprovalEntryJSON(id: $0.id, project: $0.project, tool: $0.tool, preview: $0.preview)
        }
        fleet.receipts = receipts
        fleet.git = ReposSummary(total: 30, git: 30, dirty: 8, ahead: 5, behind: 0, extra_branches: 2)
        fleet.inbox = inbox
        fleet.nextaction = []
        fleet.flow = []
        fleet.fleetNodes = []
        fleet.usage = []
        fleet.messages = []
        fleet.lessons = []
        fleet.posture = nil

        let primaryTitles = [
            "Review request validation", "Finish keyboard navigation", "Check publishing plan",
            "Harden argument parsing", "Preserve reading position", "Improve result ranking",
            "Verify schema migration", "Add export format tests", "Review token expiry",
            "Add timing summary", "Test cancellation order", "Isolate test directories",
            "Verify conflict handling", "Improve task ordering", "Check storage cleanup",
            "Improve navigation labels", "Review offline state", "Simplify empty state",
            "Document asset names", "Add malformed-input corpus", "Draft release checklist",
            "Improve setup examples", "Verify rounding rules", "Measure cache eviction",
            "Improve validation copy", "Audit reproducibility", "Improve Markdown shortcuts",
            "Verify index rebuild", "Bound reconnect attempts", "Record healthy smoke check",
        ]
        var cards: [CommandemRoadmapBoard.Mission] = []
        var tasks: [String: [RoadmapTask]] = [:]
        var missionCounts: [Int: Int] = [:]
        func appendCard(projectIndex: Int, secondary: Bool, status: String, title: String) {
            let ordinal = (missionCounts[projectIndex] ?? 0) + 1
            missionCounts[projectIndex] = ordinal
            let id = String(format: "m-%08x", 0x60000000 + projectIndex * 16 + ordinal - 1)
            let checklist = [
                RoadmapTask(title: "Review the current behavior", done: true),
                RoadmapTask(title: "Add the focused controls", done: true),
                RoadmapTask(title: "Check the candidate change", done: status == "done"),
                RoadmapTask(title: "Record the result", done: status == "done"),
            ]
            var card = CommandemRoadmapBoard.Mission(project: names[projectIndex],
                workingDir: "/synthetic/" + names[projectIndex].lowercased().replacingOccurrences(of: " ", with: "-"),
                missionID: id, index: ordinal, title: title, status: status,
                note: "Synthetic workspace example", issue: nil,
                tasksDone: status == "done" ? 4 : 2, tasksTotal: 4, due: nil,
                priority: status == "now" ? 1 : 2, estimate: projectIndex.isMultiple(of: 3) ? "M" : "S")
            if projectIndex == 2 && !secondary { card.dependsOn = ["Cedar API@m-60000000"] }
            // Derived Mission step (A1): varied steps/trust, and every 5th
            // card has none, to show the absent-step "—" rendering.
            let stepNames = ["shape", "build", "verify", "land", "done"]
            let trusts = ["verified", "ungated", "legacy", "unknown"]
            if (projectIndex + ordinal) % 5 != 0 {
                let si = status == "done" ? 4 : (projectIndex + ordinal) % 4
                card.step = MissionStepJSON(step: stepNames[si], step_index: si,
                    trust: trusts[(projectIndex + ordinal) % trusts.count], why: "Synthetic step evidence")
            }
            tasks[card.id] = checklist
            cards.append(card)
        }
        for index in names.indices {
            let status = index < 9 ? "now" : index < 19 ? "next" : index < 27 ? "later" : "done"
            appendCard(projectIndex: index, secondary: false, status: status, title: primaryTitles[index])
        }
        // Secondary missions keep the proposed distribution at 10/18/12/8.
        appendCard(projectIndex: 3, secondary: true, status: "now", title: "Document command examples")
        for index in 0..<8 {
            appendCard(projectIndex: index, secondary: true, status: "next", title: "Expand focused regression coverage")
        }
        for index in 8..<12 {
            appendCard(projectIndex: index, secondary: true, status: "later", title: "Document recovery behavior")
        }
        for index in 12..<17 {
            appendCard(projectIndex: index, secondary: true, status: "done", title: "Record the healthy baseline")
        }
        return WebsiteShowcaseFixture(model: model, fleet: fleet, cards: cards, tasks: tasks)
    }

    /// Dedicated bounded route. Run only in a fresh capture process whose HOME,
    /// CFFIXED_USER_HOME, support and TMP roots were isolated before startup.
    /// These are actual components with synthetic inputs, not an installed-app
    /// interaction claim. The canonical unisolated renderAll route is unchanged.
    /// Focused public captures, with the same app rendering path as ordinary snapshots.
    static func renderDemoScreenshots(into dir: String) {
        let priorTheme = ThemeStore.verificationOverride
        let priorAppearance = NSApp.appearance
        defer {
            ThemeStore.verificationOverride = priorTheme
            NSApp.appearance = priorAppearance
        }
        ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: true)
        NSApp.appearance = NSAppearance(named: .darkAqua)
        renderWebsiteShowcaseSamples(into: dir)
        renderAll(into: dir)
    }

    static func renderWebsiteShowcaseSamples(into dir: String) {
        let suiteName = "snapshot-website-showcase-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suiteName) else { return }
        let priorDefaults = TestPrefsOverride.active
        let priorTheme = ThemeStore.verificationOverride
        let priorJournal = InteractionEventJournal.pathOverride
        let priorProjectNames = TranscriptDoc.knownProjectNames
        let privateRoot = FileManager.default.temporaryDirectory
            .appendingPathComponent("snapshot-website-showcase-" + UUID().uuidString, isDirectory: true)
        guard (try? FileManager.default.createDirectory(at: privateRoot, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])) != nil else { return }
        let supportKeys = ["COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]
        let oldEnvironment = ProcessInfo.processInfo.environment
        for key in supportKeys { setenv(key, privateRoot.path, 1) }
        TestPrefsOverride.active = defaults
        ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: true)
        _ = ThemeStore.reload()
        InteractionEventJournal.pathOverride = privateRoot.appendingPathComponent("interaction_events.jsonl")
        InteractionEventJournal.resetForTesting()
        let existingWindows = Set(NSApp.windows.map(ObjectIdentifier.init))
        defer {
            for window in NSApp.windows where !existingWindows.contains(ObjectIdentifier(window)) {
                window.isReleasedWhenClosed = false
                window.close()
            }
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            InteractionEventJournal.resetForTesting()
            TranscriptDoc.knownProjectNames = priorProjectNames
            for key in supportKeys {
                if let value = oldEnvironment[key] { setenv(key, value, 1) }
                else { unsetenv(key) }
            }
            _ = ThemeStore.reload()
            ThemeStore.verificationOverride = priorTheme
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: privateRoot)
        }
        if let midnight = ThemeCatalog.byID("midnight") { ThemePrefs.apply(midnight) }
        defaults.set("board", forKey: "commandem.roadmapPhaseView")
        defaults.set("regular", forKey: ControlDensityPrefs.key)
        let visible = Set(["fleet", "inbox", "branches"])
        let orderedIDs = ["fleet", "inbox", "branches"]
            + HomeWidgetRegistry.all.map(\.id).filter { !visible.contains($0) }
        let layout = HomeLayout(items: orderedIDs.map { .init(id: $0, visible: visible.contains($0)) })
        defaults.set(layout.encoded, forKey: HomeLayout.key)
        defaults.set(HomeLayout.currentMigrationVersion, forKey: HomeLayout.migrationVersionKey)
        let captureAsOf = Date()
        let fixture = websiteShowcaseFixture(captureAsOf: captureAsOf)
        print("website_showcase_capture_as_of=\(ISO8601DateFormatter().string(from: captureAsOf))")
        shot("demo-overview", into: dir, size: CGSize(width: 1120, height: 1000)) {
            WebsiteShowcaseHome(model: fixture.model, fleet: fixture.fleet)
                .defaultAppStorage(defaults)
                .preferredColorScheme(.dark)
        }
        shot("demo-plan", into: dir, size: CGSize(width: 1440, height: 880)) {
            RoadmapBoardView(model: fixture.model, previewCards: fixture.cards,
                previewNoSelection: true, previewCapacity: [], previewTasks: fixture.tasks, previewGateEntries: [:])
                .defaultAppStorage(defaults)
                .preferredColorScheme(.dark)
        }
    }

    static func fixtureModel() -> CommandemModel {
        let json = """
        [
          {"name":"Data Pipeline","working_dir":"/Users/dev/data-pipeline",
           "is_periodic":false,"last_completion":"etl_daily_2026-05-15.log",
           "bucket":"attention","icon_emoji":"🛰️","smart_groups":["dirty"],
           "token_budget":{"limit":2000000,"used":1700000,"percent":85,
             "window":"7d","scope":"claude transcripts + token-reporting agent runs",
             "partial":true,"unreported_runs":2,"measured_at":"2026-09-26T12:00:00Z"},
           "git":{"branch":"main","dirty":true,"ahead":0,"behind":0}},
          {"name":"API Server","working_dir":"/Users/dev/api-server",
           "is_periodic":true,"check_ok":false,"bucket":"attention",
           "icon_color":"#4f9fd6","monogram":"AS","smart_groups":["dirty","needs-me"],
           "token_budget":{"limit":2000000,"used":1700000,"percent":85,
             "window":"7d","scope":"claude transcripts + token-reporting agent runs",
             "partial":true,"unreported_runs":2,"measured_at":"2026-09-26T12:00:00Z"},
           "check_results":[{"name":"go_test","ok":false},{"name":"go_vet","ok":true}],
           "git":{"branch":"main","dirty":true,"ahead":2,"behind":0}},
          {"name":"Mobile App","working_dir":"/Users/dev/mobile-app",
           "is_periodic":false,"running_pid":4321,"running_elapsed":"12m",
           "bucket":"active","icon_color":"#9a6fd6","monogram":"MA",
           "progress_done":7,"progress_total":20},
          {"name":"Design System","working_dir":"/Users/dev/design-system",
           "is_periodic":true,"check_ok":true,"bucket":"attention",
           "icon_emoji":"🎨",
           "check_results":[{"name":"lint","ok":true},{"name":"test","ok":true},{"name":"build","ok":true}],
           "git":{"branch":"master","dirty":false,"ahead":0,"behind":0},
           "agent":{"task":"add a usage section to the README","phase":"planned"},
           "claude":{"session_count":3,"last_activity":"2026-05-16T11:00:00Z"}},
          {"name":"Auth Service","working_dir":"/Users/dev/auth-service",
           "is_periodic":true,"check_ok":true,"bucket":"quiet",
           "icon_color":"#3fae9c","monogram":"AS",
           "git":{"branch":"main","dirty":false,"ahead":0,"behind":0,
             "last_commit_time":"2026-05-16T09:00:00Z",
             "last_commit_subject":"fix(auth): rotate the session signing key"}},
          {"name":"Marketing Site","working_dir":"/Users/dev/marketing-site",
           "is_periodic":true,"check_ok":true,"bucket":"quiet",
           "icon_color":"#e08a3c","monogram":"MS",
           "git":{"branch":"main","dirty":true,"ahead":1,"behind":0,
             "last_commit_time":"2026-05-16T08:00:00Z",
             "last_commit_subject":"feat: add the pricing page hero section"}}
        ]
        """
        let m = CommandemModel()
        if let data = json.data(using: .utf8),
           let ps = try? JSONDecoder().decode([CommandemProject].self, from: data) {
            m.projects = ps
        }
        m.streamConnected = true
        m.lastUpdated = Date(timeIntervalSince1970: 1_747_400_000)
        m.commandemPath = nil  // dispatch inert; panes show their static layout
        return m
    }

    /// TWO-LAYER tray strip at every real menu-bar size, in BOTH appearances.
    ///
    /// The tint decision (does the face still need a full-body colour once the
    /// bulb carries state?) is a legibility judgement at 14/18/22pt, so it has
    /// to be looked at rather than reasoned about. This composites exactly what
    /// MenuBarLabel does -- template face recoloured like the menu bar, then the
    /// original-colour bulb on top -- with the tinted variant beside it for
    /// comparison.
    static func renderTrayLayers(into dir: String) {
        let exprs: [MascotExpr] = [.resting, .commanding, .alert, .curious, .worried, .sleepy, .proud]
        let sizes: [CGFloat] = [14, 18, 22]
        for (name, barWhite, inkWhite) in [("dark", CGFloat(0.16), CGFloat(1.0)),
                                           ("light", CGFloat(0.92), CGFloat(0.0))] {
            let gap: CGFloat = 16, pad: CGFloat = 12, rowH: CGFloat = 30
            let w = pad * 2 + CGFloat(exprs.count) * 22 + CGFloat(exprs.count - 1) * gap
            let h = pad * 2 + rowH * CGFloat(sizes.count * 2)
            let img = NSImage(size: NSSize(width: w, height: h))
            img.lockFocus()
            NSColor(white: barWhite, alpha: 1).setFill()
            NSRect(x: 0, y: 0, width: w, height: h).fill()
            var y = h - pad - rowH
            for pt in sizes {
                for tinted in [false, true] {
                    var x = pad
                    for e in exprs {
                        let mono = MascotFace.image(e, form: .tray, px: pt)
                        let bulb = MascotFace.image(e, form: .trayBulb, px: pt)
                        let box = NSRect(x: x, y: y + (rowH - pt) / 2, width: pt, height: pt)
                        // Template layer, recoloured the way the menu bar does.
                        let tint: NSColor = tinted
                            ? NSColor.systemRed
                            : NSColor(white: inkWhite, alpha: 1)
                        let tinted0 = NSImage(size: mono.size)
                        tinted0.lockFocus()
                        tint.set()
                        NSRect(origin: .zero, size: mono.size).fill()
                        mono.draw(in: NSRect(origin: .zero, size: mono.size),
                                  from: .zero, operation: .destinationIn, fraction: 1)
                        tinted0.unlockFocus()
                        tinted0.draw(in: box, from: .zero, operation: .sourceOver, fraction: 1)
                        // Bulb on top, original colour (what .renderingMode(.original) preserves).
                        bulb.draw(in: box, from: .zero, operation: .sourceOver, fraction: 1)
                        x += 22 + gap
                    }
                    y -= rowH
                }
            }
            img.unlockFocus()
            if let tiff = img.tiffRepresentation, let rep = NSBitmapImageRep(data: tiff),
               let png = rep.representation(using: .png, properties: [:]) {
                try? png.write(to: URL(fileURLWithPath: "\(dir)/00-tray-layers-\(name).png"))
            }
        }
    }

    static func renderTrayStrip(into dir: String) {
        let exprs: [MascotExpr] = [.resting, .commanding, .alert, .curious, .worried, .sleepy, .proud]
        let pt: CGFloat = 18, gap: CGFloat = 14, pad: CGFloat = 10
        let w = pad * 2 + CGFloat(exprs.count) * pt + CGFloat(exprs.count - 1) * gap
        let h: CGFloat = 24 + pad * 2 // a 24pt menu bar
        let img = NSImage(size: NSSize(width: w, height: h))
        img.lockFocus()
        NSColor(white: 0.16, alpha: 1).setFill()
        NSRect(x: 0, y: 0, width: w, height: h).fill()
        var x = pad
        for e in exprs {
            let face = MascotFace.image(e, form: .tray, px: pt)
            // template -> draw as white (menu bar recolors; approximate here)
            let y = (h - pt) / 2
            face.draw(in: NSRect(x: x, y: y, width: pt, height: pt),
                      from: .zero, operation: .sourceOver, fraction: 1,
                      respectFlipped: true, hints: nil)
            x += pt + gap
        }
        img.unlockFocus()
        if let tiff = img.tiffRepresentation, let rep = NSBitmapImageRep(data: tiff),
           let png = rep.representation(using: .png, properties: [:]) {
            try? png.write(to: URL(fileURLWithPath: "\(dir)/00-tray-strip.png"))
        }
    }

    /// The Edit workspace sheet: pre-checked members and the current name.
    /// Normal split, first pane maximized, second pane maximized: each folds the
    /// other to the thin restore strip (light and dark).
    static func renderPaneMaximizeSamples(into dir: String) {
        // Each pane has a header row; the maximize button is a regular control
        // at its trailing end (PaneMaximizeButton), never an overlay on the body.
        func pane(_ title: String, _ color: Color) -> some View {
            VStack(spacing: 0) {
                HStack(spacing: Space.sm) {
                    Text(title).font(.headline)
                    Spacer()
                    PaneMaximizeButton()
                }
                .padding(.horizontal, Space.md).frame(height: 32)
                Divider()
                ZStack { color.opacity(0.25); Text(title).font(.title3) }
            }
        }
        for (suffix, dark) in [("light", false), ("dark", true)] {
            withAppearancePref(dark: dark) {
                for (name, state) in [("normal", PaneLayoutState()),
                                      ("first", PaneLayoutState(maximized: .first)),
                                      ("second", PaneLayoutState(maximized: .second))] {
                    let defaults = ScratchDefaults(suiteName: "pane-max-shot-" + UUID().uuidString)!
                    defaults.set(state.raw, forKey: PaneLayoutPersistence.defaultsKey)
                    let layout = PaneLayoutModel(defaults: defaults, observeQuit: false)
                    shot("pane-maximize-\(name)-\(suffix)", into: dir, size: CGSize(width: 640, height: 280)) {
                        DraggableSplit(fraction: .constant(0.5), layout: layout) {
                            pane("Chat", .blue)
                                .environment(\.paneMaximize, PaneMaximizeContext(slot: .first, layout: layout))
                        } second: {
                            pane("Roadmap", .green)
                                .environment(\.paneMaximize, PaneMaximizeContext(slot: .second, layout: layout))
                        }
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
    }

    static func renderEditWorkspaceSheet(into dir: String) {
        let ws = WorkspaceInfo(name: "client-x", projects: ["alpha-api", "mobile-app", "site"], smartgroup: nil)
        shot("00z-edit-workspace-sheet", into: dir, size: CGSize(width: 380, height: 360)) {
            EditWorkspaceForm(original: ws,
                              allProjects: ["alpha-api", "billing", "docs", "mobile-app", "site", "tools"],
                              onApply: { _, _ in }, onCancel: {})
        }
    }

    static func renderSavedViewPanel(_ saved: ProjectSavedView, into dir: String) {
        shot("00i-project-saved-views", into: dir, size: CGSize(width: 540, height: 310)) {
            ProjectSavedViewsPanel(project: saved.primary.project, views: [saved], defaultID: saved.id,
                storageError: nil, onSave: {}, onOpen: { _ in }, onDefault: { _ in }, onDelete: { _ in })
        }
    }

    /// Two synthetic recovery samples, separately callable without rendering
    /// the full gallery or starting a provider. The caller reviews these before
    /// treating the recovered settings and role presentation as observed UI.
    static func renderLocalModelRecoverySamples(into dir: String) {
        let savedCatalog = ChatProviderModels.localCatalog
        let savedOverlay = UserDefaults.standard.object(forKey: AgentModelPreferences.key)
        let modelKey = ChatModelPrefs.defaultKey + ".local"
        let savedModel = UserDefaults.standard.object(forKey: modelKey)
        defer {
            if let savedModel { HarnessPrefs.store.set(savedModel, forKey: modelKey) }
            else { HarnessPrefs.store.removeObject(forKey: modelKey) }
            ChatProviderModels.installLocalCatalogFixture(savedCatalog)
            if let savedOverlay { HarnessPrefs.store.set(savedOverlay, forKey: AgentModelPreferences.key) }
            else { HarnessPrefs.store.removeObject(forKey: AgentModelPreferences.key) }
        }
        HarnessPrefs.store.set(AgentModelPreferences.encode(.init()), forKey: AgentModelPreferences.key)
        ChatModelPrefs.setGlobalModel("fixture:7b-q4_K_M", for: "local")
        ChatProviderModels.installLocalCatalogFixture(.init(
            server: "https://configured-server.invalid/v1", state: "ready",
            models: ["fixture:32b-q4_K_M", "fixture:7b-q4_K_M"],
            evidence: [
                .init(model: "fixture:32b-q4_K_M", tier: "high", tierSource: "measured",
                      gradeClass: "tool-grade", gradeScore: 13, gradeTotal: 13,
                      conformance: "safe", use: "tools", paramB: 32, quant: "q4_k_m",
                      ramFit: "exceeds", estWeightsGB: 20.7),
                .init(model: "fixture:7b-q4_K_M", tier: "medium", tierSource: "inferred",
                      conformance: "unmeasured", use: "unmeasured", paramB: 7, quant: "q4_k_m"),
            ]))
        shot("local-model-actions", into: dir, size: CGSize(width: 1000, height: 1000)) {
            AgentModelSettingsView(projects: ["Fixture"], commandemPath: nil, initialAgent: "local")
        }
        let roles = RolesSettingsPayload(
            roles: [.init(role: "worker", agent: "local", model: "fixture:32b-q4_K_M", source: "global")],
            tasks: [.init(kind: "implement", role: "worker", source: "default")])
        shot("settings-terminal-persistence", into: dir, size: CGSize(width: 640, height: 150)) {
            Form { TerminalPersistenceSettingsRow() }.formStyle(.grouped)
        }
        shot("local-role-binding", into: dir, size: CGSize(width: 900, height: 700)) {
            AgentModelSettingsView(projects: ["Fixture"], commandemPath: nil,
                                   initialAgent: "roles", rolesFixture: roles)
        }
    }

    /// Composer redesign (Mission: composer glass-dock + two-tier strip,
    /// owner 2026-10-20): the glass card + two-tier strip across the states
    /// the Mission's verification explicitly calls for -- idle, a long
    /// multi-line draft, running (the merged Stop button), reply chips, a
    /// narrow secondary-pane width (the strip's compact-label collapse),
    /// and both themes. A SEPARATE function block (not inlined into the
    /// already-enormous `renderAll`) so a future merge touching either side
    /// stays clean, per this Mission's own instructions.
    /// The input row's icon-only controls (attach, quick actions, "/", loadout)
    /// side by side at two densities in both schemes: the loadout icon was
    /// reported smaller than its neighbours.
    static func renderComposerRowIconSamples(into dir: String) {
        let m = fixtureModel()
        for density in ["regular", "compact"] {
            ControlDensityPrefs.override = density
            defer { ControlDensityPrefs.override = nil }
            for (suffix, dark) in [("light", false), ("dark", true)] {
                let name = "composer-row-icons-\(density)-\(suffix)"
                FileHandle.standardError.write(Data("commandem-snapshot: rendering \(name)\n".utf8))
                withAppearancePref(dark: dark) {
                    shot(name, into: dir, size: CGSize(width: 820, height: 220)) {
                        ChatPaneView(
                            project: "Composer redesign fixture", model: m, chat: CommandemChat(),
                            mode: .constant("default"), chatModel: .constant("opus"),
                            chatEffort: .constant("high"), chatAgent: .constant("claude"),
                            chatWorkbench: .constant(false), pick: .constant(.auto),
                            reloadNonce: .constant(0), findRequest: .constant(0))
                            .composerBox
                            .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
    }

    static func renderComposerRedesignSamples(into dir: String) {
        let trace = { (name: String) in
            FileHandle.standardError.write(
                Data("commandem-snapshot: rendering \(name)\n".utf8))
        }
        let m = fixtureModel()
        // Coordinator review round 2 (2026-10-20): the codex fixture showed
        // "Codex · opus · High" -- opus is a Claude model, not one Codex
        // actually runs, so the snapshot's copy was never true. `model`
        // now defaults per agent, matching the SAME realistic codex model
        // id ("gpt-5.6-sol") the project's other codex fixtures already use
        // (e.g. "21i-chat-context-header" below).
        func pane(chat: CommandemChat, agent: String = "claude",
                  model modelID: String? = nil, effort: String = "high") -> ChatPaneView {
            let resolvedModel = modelID ?? (agent == "codex" ? "gpt-5.6-sol" : "opus")
            return ChatPaneView(
                project: "Composer redesign fixture", model: m, chat: chat,
                mode: .constant("default"), chatModel: .constant(resolvedModel),
                chatEffort: .constant(effort), chatAgent: .constant(agent),
                chatWorkbench: .constant(false), pick: .constant(.auto),
                reloadNonce: .constant(0), findRequest: .constant(0))
        }

        for (suffix, dark) in [("light", false), ("dark", true)] {
            trace("composer-00a-idle-\(suffix)")
            withAppearancePref(dark: dark) {
                shot("composer-00a-idle-\(suffix)", into: dir, size: CGSize(width: 820, height: 220)) {
                    pane(chat: CommandemChat())
                        .composerBox
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }

        trace("composer-00b-long-draft")
        shot("composer-00b-long-draft", into: dir, size: CGSize(width: 820, height: 260)) {
            let chat = CommandemChat()
            let view = pane(chat: chat)
            // @State's setter is nonmutating; setting it BEFORE evaluating
            // `composerBox` (rather than via onAppear after the fact) means
            // the view tree this builds is bound to the already-seeded
            // value from the start -- no dependency on a re-render this
            // off-screen harness never schedules.
            view.draft = "Rebase agent/workbench-prune onto trunk, run go test ./..., "
                + "then land it. Also check whether the idle-workbench sweep "
                + "needs its own flag for --older-than, and report back before "
                + "landing anything else."
            return view.composerBox
        }

        trace("composer-00c-running-stop")
        shot("composer-00c-running-stop", into: dir, size: CGSize(width: 820, height: 220)) {
            let chat = CommandemChat()
            chat.connected = true
            chat.busy = true
            return pane(chat: chat).composerBox
        }

        trace("composer-00d-reply-chips")
        shot("composer-00d-reply-chips", into: dir, size: CGSize(width: 820, height: 260)) {
            let chat = CommandemChat()
            chat.smartReplies = [
                ChatReply(text: "Looks good, continue", insert: nil),
                ChatReply(text: "Pause and show me the diff", insert: nil),
            ]
            return pane(chat: chat).composerBox
        }

        trace("composer-00e-narrow-strip-compact")
        shot("composer-00e-narrow-strip-compact", into: dir, size: CGSize(width: 360, height: 220)) {
            pane(chat: CommandemChat()).composerBox
        }

        trace("composer-00f-codex-agent")
        shot("composer-00f-codex-agent", into: dir, size: CGSize(width: 820, height: 220)) {
            pane(chat: CommandemChat(), agent: "codex").composerBox
        }

        // Coordinator review round 4 (2026-10-21): every fixture above
        // picks an explicit non-default model/effort, so none of them ever
        // exercised the real, mostly-default state the owner's actual app
        // is in most of the time -- exactly the gap that let the
        // "Claude · Claude's default · Provi…" truncation reach a live
        // capture unnoticed through three rounds of off-screen review.
        // This fixture uses the real defaults (model "default", effort
        // "default") so the chip-collapse fix has permanent coverage.
        trace("composer-00g-default-values")
        shot("composer-00g-default-values", into: dir, size: CGSize(width: 820, height: 220)) {
            pane(chat: CommandemChat(), model: "default", effort: "default").composerBox
        }
    }

    /// Composer v2: production computed subtrees only, no ChatPane lifecycle.
    /// Synthetic quota/version data never contacts a provider. Named cases
    /// are registered in SnapshotTests; host review must inspect the PNGs.
    /// Intentionally different measures: the first hover line must explain the
    /// visible number, not substitute the 3% session quota for 80% context/weekly.
    static func renderComposerMetricClaritySamples(into dir: String) {
        let suite = "snapshot-composer-metrics-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { return }
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let wire: [String: Any] = ["total": [:], "projects": [], "claude": [
            "captured_at": "2099-01-01T00:00:00Z",
            "five_hour": ["used_percentage": 3], "seven_day": ["used_percentage": 80],
        ]]
        guard let bytes = try? JSONSerialization.data(withJSONObject: wire),
              let report = try? JSONDecoder().decode(CommandemUsage.Report.self, from: bytes) else { return }
        let chat = CommandemChat()
        chat.connected = true // Presentation only: no start/session event.
        chat.contextWindow = 200_000
        chat.promptTokens = 160_000
        chat.tokenUsageReported = true
        for (name, width) in [("composer-usage-clarity-wide", CGFloat(820)),
                              ("composer-usage-clarity-360", CGFloat(360)),
                              ("composer-usage-over-context-385", CGFloat(385)),
                              ("composer-usage-over-context-385-light", CGFloat(385))] {
            let scheme: ColorScheme = name.hasSuffix("-light") ? .light : .dark
            shot(name, into: dir, size: CGSize(width: width, height: 240)) {
                ChatPaneView(project: "Synthetic metrics", model: model, chat: chat,
                    mode: .constant("default"), chatModel: .constant("opus"),
                    chatEffort: .constant("high"), chatAgent: .constant("claude"),
                    chatWorkbench: .constant(false), pick: .constant(.fresh),
                    reloadNonce: .constant(0), findRequest: .constant(0), usageLocal: report)
                    .composerBox
                    .defaultAppStorage(defaults)
                    .preferredColorScheme(scheme)
            }
        }
        // Trigger 2026-11-30: two panes on different logins showed Weekly 11% and
        // 4% and were read as one account. The chip now names the account, and a
        // reading past the freshness bound says "stale" (captured 2020 = old).
        shot("composer-usage-weekly-accounts", into: dir, size: CGSize(width: 400, height: 190)) {
            VStack(alignment: .leading, spacing: 16) {
                Text("Weekly usage names its account").font(.headline)
                compactWeeklyAccountRow("Default profile", account: "default", weekly: 4,
                                        capturedAt: "2099-01-01T00:00:00Z")
                compactWeeklyAccountRow("Named account", account: "share-acme-com", weekly: 11,
                                        capturedAt: "2099-01-01T00:00:00Z")
                compactWeeklyAccountRow("Stale reading", account: "default", weekly: 100,
                                        capturedAt: "2020-01-01T00:00:00Z")
            }.padding(16).preferredColorScheme(.dark)
        }
        // The composer displays the current process account's usage before
        // and after an account switch. Separate synthetic reports make the
        // mistaken global-default reading visible in this comparison.
        for (name, scheme) in [("composer-meter-live-account-switch", ColorScheme.dark),
                               ("composer-meter-live-account-switch-light", ColorScheme.light)] {
            shot(name, into: dir, size: CGSize(width: 340, height: 122)) {
                VStack(alignment: .leading, spacing: 12) {
                    Text("Composer weekly usage").font(.headline)
                    compactWeeklyAccountRow("Before switch · Default account", account: "default", weekly: 24,
                                            capturedAt: "2099-01-01T00:00:00Z")
                    compactWeeklyAccountRow("After switch · Share account", account: "share", weekly: 79,
                                            capturedAt: "2099-01-01T00:00:00Z")
                }.padding(16).preferredColorScheme(scheme)
            }
        }
        shot("composer-usage-weekly-extremes", into: dir, size: CGSize(width: 360, height: 190)) {
            VStack(alignment: .leading, spacing: 16) {
                Text("Weekly usage, synthetic values").font(.headline)
                compactWeeklyExtremeRow("Unknown", weekly: nil)
                compactWeeklyExtremeRow("Above reporting cap", weekly: 1000)
            }.padding(16).preferredColorScheme(.dark)
        }
    }

    private static func compactWeeklyAccountRow(_ title: String, account: String, weekly: Double,
                                                capturedAt: String) -> some View {
        let exact: [String: Any] = ["captured_at": capturedAt, "seven_day": ["used_percentage": weekly]]
        let wire: [String: Any] = ["total": [:], "projects": [], "claude": exact]
        let report = try! JSONDecoder().decode(CommandemUsage.Report.self,
            from: JSONSerialization.data(withJSONObject: wire))
        return HStack(spacing: 14) {
            Text(title).font(.caption).frame(width: 170, alignment: .leading)
            ComposerWeeklyQuotaMeter(chat: CommandemChat(), agent: "claude",
                                     claudeUsage: report, codexQuota: nil, account: account)
                .overlay(Rectangle().stroke(Color.secondary.opacity(0.4), lineWidth: 1))
        }
    }

    private static func compactWeeklyExtremeRow(_ title: String, weekly: Double?) -> some View {
        var exact: [String: Any] = ["captured_at": "2099-01-01T00:00:00Z",
                                    "five_hour": ["used_percentage": 3]]
        if let weekly { exact["seven_day"] = ["used_percentage": weekly] }
        let wire: [String: Any] = ["total": [:], "projects": [], "claude": exact]
        let report = try! JSONDecoder().decode(CommandemUsage.Report.self,
            from: JSONSerialization.data(withJSONObject: wire))
        return HStack(spacing: 14) {
            Text(title).font(.caption).frame(width: 140, alignment: .leading)
            ComposerWeeklyQuotaMeter(chat: CommandemChat(), agent: "claude",
                                     claudeUsage: report, codexQuota: nil)
                .overlay(Rectangle().stroke(Color.secondary.opacity(0.4), lineWidth: 1))
        }
    }

    /// The composer's Access badge and Loadout name chip, wide (chip shows its
    /// name) and narrow (chip collapses to its icon), light and dark.
    static func renderComposerAccessSamples(into dir: String) {
        let suite = "snapshot-composer-access-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { return }
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let m = fixtureModel()
        m.commandemPath = nil
        let chat = CommandemChat()
        chat.connected = true
        func pane() -> ChatPaneView {
            ChatPaneView(project: "Synthetic workspace", model: m, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"),
                chatEffort: .constant("high"), chatAgent: .constant("claude"),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0))
        }
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("composer-access-wide-\(suffix)", into: dir, size: CGSize(width: 820, height: 220)) {
                pane().composerBox.preferredColorScheme(dark ? .dark : .light)
            }
            shot("composer-access-narrow-\(suffix)", into: dir, size: CGSize(width: 360, height: 220)) {
                pane().composerBox.preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    static func renderGeminiAccessMenuSample(into dir: String) {
        let rows = ComposerProviderPill.accessMenuItems(agent: "gemini", mode: .constant("default"), chat: nil)
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("gemini-access-menu-\(suffix)", into: dir, size: CGSize(width: 352, height: 360)) {
                VStack(alignment: .leading, spacing: 5) {
                    ForEach(rows.indices, id: \.self) { index in
                        let row = rows[index]
                        if row.customView != nil {
                            GeminiAccessCaption(text: row.title)
                        } else {
                            Text(row.title)
                                .font(row.isHeader ? .headline : .body)
                                .foregroundStyle(row.disabled ? Color.secondary : Color.primary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }
                .frame(width: 320, alignment: .leading)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// The YOLO row in a Claude Custom auto chat's Access menu, on (m-9f0d252a).
    /// The Access menu of a chat still set to a removed mode (Don't ask): the
    /// header says Legacy and no current mode is ticked.
    static func renderLegacyAccessMenuSample(into dir: String) {
        let rows = ComposerProviderPill.accessMenuItems(agent: "claude", mode: .constant("dontAsk"), chat: nil)
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("legacy-access-menu-\(suffix)", into: dir, size: CGSize(width: 352, height: 260)) {
                VStack(alignment: .leading, spacing: 5) {
                    ForEach(rows.indices, id: \.self) { index in
                        let row = rows[index]
                        Text((row.checked ? "\u{2713} " : "   ") + row.title)
                            .font(row.isHeader ? .headline : .body)
                            .foregroundStyle(row.disabled ? Color.secondary : Color.primary)
                    }
                }
                .frame(width: 320, alignment: .leading)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// The Claude Access menu while the contract keeps Auto unverified: the
    /// Auto row is disabled and the reason is shown under it.
    static func renderUnverifiedAutoAccessMenuSample(into dir: String) {
        let rows = ComposerProviderPill.accessMenuItems(agent: "claude", mode: .constant("default"), chat: nil)
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("unverified-auto-access-menu-\(suffix)", into: dir, size: CGSize(width: 452, height: 280)) {
                VStack(alignment: .leading, spacing: 5) {
                    ForEach(rows.indices, id: \.self) { index in
                        let row = rows[index]
                        Text((row.checked ? "\u{2713} " : "   ") + row.title)
                            .font(row.isHeader ? .headline : .body)
                            .foregroundStyle(row.disabled ? Color.secondary : Color.primary)
                    }
                }
                .frame(width: 420, alignment: .leading)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    static func renderClaudeYOLOAccessMenuSample(into dir: String) {
        let chat = CommandemChat()
        chat.yoloActive = true
        let rows = ComposerProviderPill.accessMenuItems(agent: "claude", mode: .constant("bypassPermissions"), chat: chat)
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("claude-yolo-access-menu-\(suffix)", into: dir, size: CGSize(width: 352, height: 300)) {
                VStack(alignment: .leading, spacing: 5) {
                    ForEach(rows.indices, id: \.self) { index in
                        let row = rows[index]
                        Text((row.checked ? "\u{2713} " : "   ") + row.title)
                            .font(row.isHeader ? .headline : .body)
                            .foregroundStyle(row.disabled ? Color.secondary : Color.primary)
                    }
                }
                .frame(width: 320, alignment: .leading)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    static func renderComposerV2Samples(into dir: String) {
        // The real session-event seam persists picks. Keep those fixture-only
        // writes in an explicitly private suite, never the owner's defaults.
        let suite = "snapshot-composer-v2-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { return }
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let m = fixtureModel()
        m.commandemPath = nil
        let now = Date()
        let quota = CodexQuotaReport(
            rateLimits: .init(limitId: "codex", limitName: nil,
                primary: .init(usedPercent: 74, windowDurationMins: 10080,
                               resetsAt: now.addingTimeInterval(86400).timeIntervalSince1970),
                secondary: nil), rateLimitsByLimitId: nil,
            checkedAt: ISO8601DateFormatter().string(from: now), account: "default")
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"session","session_id":"synthetic-composer-session"}"#.utf8))
        chat.sessionModel = "gpt-5.1-codex"
        chat.contextWindow = 200000
        chat.promptTokens = 64000
        chat.costUSD = 0.1234
        chat.connected = true

        func pane() -> ChatPaneView {
            // Memberwise wrapped-state initialization uses State(initialValue:),
            // rather than mutating an unmounted view's State afterward.
            ChatPaneView(project: "Synthetic workspace", model: m, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"),
                chatEffort: .constant("high"), chatAgent: .constant("codex"),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0), codexQuotaReading: (account: "default", report: quota))
        }
        shot("composer-v2-wide", into: dir, size: CGSize(width: 820, height: 220)) {
            pane().composerBox
        }
        shot("composer-v2-360", into: dir, size: CGSize(width: 360, height: 220)) {
            pane().composerBox
        }
        shot("composer-v2-session-info", into: dir, size: CGSize(width: 360, height: 260)) {
            ChatHeaderTelemetry(chat: chat, expandedSession: true, copySessionID: { _ in })
                .padding(12)
        }
        // Friendly model captions: Opus 5.5 / Codex (default model) / local id prettified.
        for (suffix, scheme) in [("light", ColorScheme.light), ("midnight", ColorScheme.dark)] {
            shot("composer-v2-model-tabs-\(suffix)", into: dir, size: CGSize(width: 680, height: 70)) {
                let agents = ["claude", "codex", "local"]
                let models = ["claude-opus-5-5", "default", "qwen3-coder:30b"]
                ChatTabStrip(items: ChatTabStrip.items(ids: [0, 1, 2],
                    agent: { agents[$0] }, busy: { _ in false },
                    modelLabel: { models[$0] },
                    localIdentity: { $0 == 2 ? LocalModelTabIdentity(model: models[2], server: nil, tier: nil) : nil },
                    name: { _ in .automatic }),
                    selected: 0, onSelect: { _ in }, onClose: { _ in }, onAdd: {})
                    .padding(12)
                    .preferredColorScheme(scheme)
            }
        }
        // Friendly tab labels (owner 2026-12-10): a Guard coordinator, a Guard
        // builder and a plain tab; no "@" in any title.
        shot("tab-friendly-labels", into: dir, size: CGSize(width: 680, height: 70)) {
            let guardLabels: [String?] = ["Coordinator", "Builder: lane-18", nil]
            let handles: [String?] = ["commandem-coord", "lane-18", nil]
            ChatTabStrip(items: ChatTabStrip.items(ids: [0, 1, 2],
                agent: { _ in "claude" }, busy: { _ in false },
                modelLabel: { _ in "claude-opus-5-5" },
                name: { _ in .automatic }, handle: { handles[$0] },
                guardLabel: { guardLabels[$0] }),
                selected: 0, onSelect: { _ in }, onClose: { _ in }, onAdd: {})
                .padding(12)
        }
        let hover = ChatTabHoverSnapshotProvider.capture(project: "Synthetic workspace", agent: "codex",
            configuredModel: "default", effort: "high", account: "fixture-profile",
            chat: chat, codexQuota: quota, now: now)
        shot("composer-v2-tab-hover", into: dir, size: CGSize(width: 380, height: 380)) {
            ChatTabHoverCard(snapshot: hover).padding(20)
        }
        // An NSMenu is built/tested through DeferredMenu.Coordinator in hosted
        // tests. This case is session content, not a fabricated open-menu shot.
    }

    /// Mission m-cbf4e861, host acceptance of the graceful in-app privacy
    /// refusal UI (ChatPrivacyIssue/ChatPrivacyIssueBanner): drives a real
    /// CommandemChat through its existing public `handle(_:)` JSON seam --
    /// the SAME mechanism ChatPrivacyIssueTests.swift uses -- then renders
    /// the full ChatPaneView body (banner + composer together) in one
    /// frame. No provider process, no network: `handle` only parses a
    /// synthetic ChatEvent payload.
    ///
    /// KNOWN HARNESS LIMITATION (found during host acceptance, pre-existing
    /// and not specific to this case): `view.draft = chat.pendingDraft`
    /// below seeds the real @State value before `.body` evaluates (the
    /// composer-00b-long-draft pattern above), but the rendered PNG still
    /// shows ComposerField's empty placeholder rather than the seeded text.
    /// ComposerField is NSViewRepresentable-backed (ComposerField.swift);
    /// composer-00b-long-draft -- an already-landed case using the
    /// identical technique -- exhibits the same symptom, so this is a
    /// structural gap in how this offscreen harness syncs an
    /// NSViewRepresentable's initial text, not a defect in the privacy
    /// banner or the draft-retention logic itself (which 21/21
    /// ChatPrivacyIssueTests, including explicit draft-restoration
    /// assertions, verify independently of rendering). Left seeded anyway
    /// since it is strictly more correct than leaving `draft` unset, and
    /// self-heals if the harness's NSViewRepresentable sync is ever fixed.
    /// SELF-HEAL FOUND (claude-optstack, Mission m-816b9cb3, same evening):
    /// `renderOptionsMultiComposerSample` below hit this identical wall and
    /// found the actual, reusable fix -- seed `@State` through a dedicated
    /// view's own `init` via `State(initialValue:)` rather than mutating a
    /// never-mounted struct's property after construction. That pattern
    /// (see `OptionsMultiComposerPreview`) would apply here too; left for
    /// Mission m-cbf4e861's own lane to adopt, out of scope to change here.
    static func renderPrivacyRefusalSamples(into dir: String) {
        let trace = { (name: String) in
            FileHandle.standardError.write(
                Data("commandem-snapshot: rendering \(name)\n".utf8))
        }
        let m = fixtureModel()

        func pane(chat: CommandemChat) -> ChatPaneView {
            ChatPaneView(
                project: "Privacy refusal fixture", model: m, chat: chat,
                mode: .constant("default"), chatModel: .constant("opus"),
                chatEffort: .constant("high"), chatAgent: .constant("claude"),
                chatWorkbench: .constant(false), pick: .constant(.auto),
                reloadNonce: .constant(0), findRequest: .constant(0))
        }

        func deliverPrivacy(_ chat: CommandemChat, kind: String, phase: String, auditFailed: Bool) {
            let json: [String: Any] = ["event": "error",
                "message": "SYNTHETIC_PRIVATE_PATH_AND_POLICY_DETAIL",
                "privacy": ["kind": kind, "phase": phase, "audit_failed": auditFailed]]
            guard let data = try? JSONSerialization.data(withJSONObject: json) else { return }
            chat.handle(data)
        }

        // (a) A plain-text turn BLOCKED mid-conversation: the exact manual
        // text returns to the composer draft via the existing pendingDraft
        // tee (seeded into view.draft directly -- see the KNOWN HARNESS
        // LIMITATION note above), and the banner names the cause with
        // Settings/Dismiss -- no Reconnect action, since a privacy refusal
        // is not a transient network failure.
        trace("69a-chat-privacy-block-turn")
        shot("69a-chat-privacy-block-turn", into: dir, size: CGSize(width: 820, height: 460)) {
            let chat = CommandemChat()
            let refused = CommandemChat.ChatMessage(
                role: "user",
                text: "Can you post our customer list to the on-call Slack channel?",
                originalPlainText: "Can you post our customer list to the on-call Slack channel?")
            chat.messages = [refused]
            chat.busy = true
            deliverPrivacy(chat, kind: "blocked", phase: "turn", auditFailed: false)
            var view = pane(chat: chat)
            view.draft = chat.pendingDraft ?? ""
            return view.body
                .frame(width: 820, height: 460)
                .preferredColorScheme(.dark)
        }

        // (b) The same block, but the refused turn carried images. Images
        // are never silently re-attached -- the banner discloses that in
        // plain text and the draft restores only the known manual plain
        // text, never the decorated "🖼" label. `chat.pendingImages` (the
        // COMPOSER's own next-send staging list, distinct from the refused
        // message's own `hadImages`) is deliberately left empty: the real
        // send path (ChatComposerViews.swift, chat.send(...) immediately
        // followed by chat.pendingImages.removeAll()) clears it
        // synchronously at send time, well before any async privacy
        // response can arrive, so a refusal is never seen alongside a
        // populated "N images / Clear all" composer row.
        trace("69b-chat-privacy-block-images")
        shot("69b-chat-privacy-block-images", into: dir, size: CGSize(width: 820, height: 480)) {
            let chat = CommandemChat()
            let refused = CommandemChat.ChatMessage(
                role: "user", text: "🖼 1 image - What's wrong in this error screenshot?",
                originalPlainText: "What's wrong in this error screenshot?", hadImages: true)
            chat.messages = [refused]
            chat.busy = true
            deliverPrivacy(chat, kind: "review_required", phase: "turn", auditFailed: false)
            var view = pane(chat: chat)
            view.draft = chat.pendingDraft ?? ""
            return view.body
                .frame(width: 820, height: 480)
                .preferredColorScheme(.dark)
        }

        // (c) An AUDIT-FAILURE variant: the mandatory audit receipt could
        // not be recorded, so the refusal still holds (never converted into
        // permission) but the banner also names the audit-stage cause.
        trace("69c-chat-privacy-audit-failed")
        shot("69c-chat-privacy-audit-failed", into: dir, size: CGSize(width: 820, height: 480)) {
            let chat = CommandemChat()
            let refused = CommandemChat.ChatMessage(
                role: "user", text: "Summarize the incident report for the status page.",
                originalPlainText: "Summarize the incident report for the status page.")
            chat.messages = [refused]
            chat.busy = true
            deliverPrivacy(chat, kind: "check_failed", phase: "turn", auditFailed: true)
            var view = pane(chat: chat)
            view.draft = chat.pendingDraft ?? ""
            return view.body
                .frame(width: 820, height: 480)
                .preferredColorScheme(.dark)
        }

        // (d) The STARTUP privacy error: refused before a provider process
        // ever launches, so there is no busy turn and no draft to restore
        // (privacyDraftSource returns nil for .startup) -- only the banner,
        // with context text naming the startup phase explicitly.
        trace("69d-chat-privacy-startup-error")
        shot("69d-chat-privacy-startup-error", into: dir, size: CGSize(width: 820, height: 380)) {
            let chat = CommandemChat()
            deliverPrivacy(chat, kind: "blocked", phase: "startup", auditFailed: false)
            return pane(chat: chat).body
                .frame(width: 820, height: 380)
                .preferredColorScheme(.dark)
        }
    }

    /// The Mission LAUNCH CARD (work-loop unit 10): a gate, no gate, and mixed
    /// enforcement, each in light and dark. Rendered from contract-shaped
    /// fixtures through the production sheet; nothing is fetched or launched.
    static func renderLaunchCardSamples(into dir: String) {
        let trace = { (name: String) in
            FileHandle.standardError.write(Data("commandem-snapshot: rendering \(name)\n".utf8))
        }
        let samples: [(String, String, MissionLaunchPreview, String?, MissionLaunchModel.Notice?)] = [
            ("gate", "Make the fleet board sort by Mission step",
             MissionLaunchFixtures.preview(MissionLaunchFixtures.gate), nil, nil),
            ("capped", "Ship the thing",
             MissionLaunchFixtures.preview(MissionLaunchFixtures.unitNineCappedSample), nil, nil),
            ("no-gate", "Make the fleet board sort by Mission step",
             MissionLaunchFixtures.preview(MissionLaunchFixtures.noGate), nil, nil),
            ("blocked", "Make the fleet board sort by Mission step",
             MissionLaunchFixtures.preview(MissionLaunchFixtures.blocked), "Codex deep work", nil),
            ("mixed-enforcement", "Make the fleet board sort by Mission step",
             MissionLaunchFixtures.preview(MissionLaunchFixtures.mixed), "Codex deep work",
             MissionLaunchModel.Notice(
                headline: "Nothing was queued. This launch changed after the card was built.",
                detail: "commandem: the launch changed since the preview you reviewed: limits differ(s). Nothing was started.",
                changes: ["Turns changed: 25 (run cap) is now 40 (run cap)."])),
        ]
        for (name, title, preview, loadout, notice) in samples {
            for (suffix, dark) in [("light", false), ("dark", true)] {
                let shotName = "launch-card-\(name)-\(suffix)"
                trace(shotName)
                shot(shotName, into: dir, size: CGSize(width: 640, height: 700)) {
                    MissionLaunchSheet(
                        model: MissionLaunchModel(
                            project: "Commandem", missionID: "m-1a2b3c4d", fixture: preview,
                            inputs: MissionLaunchInputs(agent: preview.who.agent, model: preview.who.model,
                                                        effort: preview.who.effort, account: preview.who.account,
                                                        maxBudgetUSD: name == "capped" ? "1" : ""),
                            loadoutName: loadout, notice: notice),
                        missionTitle: title, onClose: {})
                    .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }

    /// A minimal, directly-seeded composer mock for
    /// `renderOptionsMultiComposerSample` below. `ChatPaneView.draft` is a
    /// private `@State` with no init parameter and no external Binding
    /// injection point, so this fixture cannot hand it a starting value
    /// through `.composerBox`. The seemingly obvious workaround --
    /// `var pane = ChatPaneView(...); pane.draft = text` before reading
    /// `pane.composerBox` -- is CONFIRMED BROKEN in this toolchain: a direct
    /// debug trace showed `pane.draft` reading back as `""` immediately
    /// after that assignment, on a View struct that has never been mounted
    /// by SwiftUI. (The same technique `composer-00b-long-draft` above
    /// relies on, and its own comment's claim that it works was never
    /// actually verified by eyeball -- it renders the empty-draft
    /// placeholder too, confirmed the same way.) Routing through
    /// `chat.pendingDraft` (consumed by `ChatPaneView.onAppear`) does not
    /// help either, because `.onAppear` is attached to `ChatPaneView.body`,
    /// which this fixture (like composer-00b) never renders -- only
    /// `.composerBox`, a separate computed property, deliberately so no
    /// provider process or transcript task starts (see the
    /// "21p-chat-composer-surface" fixture's own comment on the same
    /// doctrine). The only SwiftUI-correct way to seed `@State` for a view
    /// that is never mounted before being captured is through the view's
    /// OWN init, via `State(initialValue:)` -- the standard pattern for
    /// previews/tests, verified working here by eyeballing the PNG.
    private struct OptionsMultiComposerPreview: View {
        @State private var draft: String
        let project: String
        init(initialDraft: String, project: String) {
            self._draft = State(initialValue: initialDraft)
            self.project = project
        }
        var body: some View {
            ComposerField(text: $draft, placeholder: "What's next for \(project)?",
                         isEnabled: true, onSend: {})
                .frame(height: 70)
                .padding(8)
                .overlay(RoundedRectangle(cornerRadius: 10)
                    .stroke(Color(nsColor: .separatorColor)))
        }
    }

    /// Mission m-816b9cb3 (owner, 2026-10-21: owner decision + the follow-up asking the send
    /// action be unmistakable). One illustrative capture: two of three boxes
    /// checked in a real `options-multi` block, directly above a composer
    /// showing the SAME merged selection text (`OptionDraftMerge.blockText`,
    /// the exact text live-population writes), light and dark. The real
    /// click-driven path is exercised end to end by
    /// `OptionDraftMergeTests`/`SettledDocOptionChipClickTests`; this is the
    /// visual read -- is the filled "Send N selected" pill actually
    /// prominent, and does the stacked draft actually read as populated.
    /// The composer mock below is `OptionsMultiComposerPreview`, not the
    /// full production `.composerBox` chrome (see its doc comment for why).
    /// Renderer parity: a SHORT chat (all rows on the SwiftUI path) whose
    /// assistant messages carry ```options and ```options-multi fences. Must
    /// show tappable choices, not a code card titled OPTIONS.
    /// Output tab with no log set, and a real read error (kept distinct).
    static func renderLogOutcomeSamples(into dir: String) {
        shot("log-no-log-set", into: dir, size: CGSize(width: 560, height: 320)) {
            LogOutcomeStateView(outcome: .noLogSet, onOpenConfig: {})
        }
        shot("log-read-failed", into: dir, size: CGSize(width: 560, height: 320)) {
            LogOutcomeStateView(outcome: .readFailed(reason: "tail failed: permission denied"))
        }
    }

    /// Mission m-a169a43c: a plain bash block (Copy only), an owner-run block (Run in Terminal + Copy) and a
    /// rejected multi-command owner-run block (Run disabled), on the short-chat row path.
    static func renderOwnerRunSample(into dir: String) {
        var actions = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        actions.runInTerminal = { _ in }
        let msgs = [
            CommandemChat.ChatMessage(role: "assistant", text: "Example only, no button:\n\n```bash\nmake test\n```\n"),
            CommandemChat.ChatMessage(role: "assistant",
                text: "Run this outside the sandbox:\n\n```owner-run\nsudo launchctl kickstart -k system/com.commandem.helper\n```\n"),
            CommandemChat.ChatMessage(role: "assistant",
                text: "Two commands, so Copy only:\n\n```owner-run\nmake install-native\nmake relaunch\n```\n"),
        ]
        shot("chat-owner-run-block", into: dir, size: CGSize(width: 560, height: 420)) {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(msgs) { m in
                    ChatMessageRow(message: m, bubbleColorName: "Blue",
                                   fontDesignName: "System", fontSizeName: "100",
                                   densityName: "regular", busy: false, toolExpanded: false,
                                   userIndex: nil, contextTurn: nil, actions: actions)
                }
                Spacer()
            }.padding(12)
        }
    }

    static func renderShortChatOptionsSample(into dir: String) {
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let msgs = [
            CommandemChat.ChatMessage(role: "user", text: "What should we do next?"),
            CommandemChat.ChatMessage(role: "assistant",
                text: "Two paths:\n\n```options\nFix the flaky test\nUpdate the roadmap\n```\n"),
            CommandemChat.ChatMessage(role: "assistant",
                text: "Then any of these:\n\n```options-multi\nWrite release notes\nBump the version\n```\n"),
        ]
        TranscriptDoc.resetCopyPayloads()
        TranscriptDoc.clearOptionChecks()
        TranscriptDoc.toggleOption("Bump the version".hashValue)
        shot("short-chat-options", into: dir, size: CGSize(width: 560, height: 420)) {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(msgs) { m in
                    ChatMessageRow(message: m, bubbleColorName: "Blue",
                                   fontDesignName: "System", fontSizeName: "100",
                                   densityName: "regular", busy: false, toolExpanded: false,
                                   userIndex: nil, contextTurn: nil, actions: noop)
                }
                Spacer()
            }.padding(12)
        }
    }

    /// Owner report (owner request): a
    /// Local tab with a configured model but no loaded catalog names the model,
    /// and its hover card carries the unconfirmed qualifier with no empty "· ·".
    @MainActor static func renderLocalModelLabelSample(into dir: String) {
        let previous = ChatProviderModels.localCatalog
        ChatProviderModels.installLocalCatalogFixture(
            .init(server: nil, state: "unreachable", models: [], evidence: []))
        defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        let hover = ChatTabHoverSnapshotProvider.capture(project: "Synthetic workspace", agent: "local",
            configuredModel: "qwen3:8b", effort: "default", account: "default", chat: nil)
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("local-model-label-\(suffix)", into: dir, size: CGSize(width: 520, height: 330)) {
                VStack(alignment: .leading, spacing: 8) {
                    ChatTabStrip(items: ChatTabStrip.items(ids: [0], agent: { _ in "local" }, busy: { _ in false },
                        modelLabel: { _ in "qwen3:8b" }, label: { _, _ in "Local" }),
                        selected: 0, onSelect: { _ in }, onClose: { _ in }, onAdd: {})
                    ChatTabHoverCard(snapshot: hover)
                }
                .padding(12)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// Uniform chat formatting: a Codex-style message ending in a bare bullet
    /// list (no fence) shows the SAME chips as a Claude message with an
    /// ```options fence, in the settled-document renderer, light and dark.
    static func renderInferredOptionChipsSample(into dir: String) {
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let msgs = [
            CommandemChat.ChatMessage(role: "assistant",
                text: "Claude style. Which of these matches what you see?\n\n```options\nPhone Wi-Fi is off; Mac pane is open\nI can't do that right now\nThe pane disappeared\n```\n"),
            CommandemChat.ChatMessage(role: "assistant",
                text: "Codex style. Which of these matches what you see?\n\n\u{2022} Phone Wi-Fi is off; Mac pane is open\n\u{2022} I can't do that right now\n\u{2022} The pane disappeared"),
            CommandemChat.ChatMessage(role: "assistant",
                text: "Status summary, not a choice:\n\n\u{2022} Tests pass\n\u{2022} Roadmap updated"),
        ]
        for (suffix, dark) in [("light", false), ("dark", true)] {
            TranscriptDoc.resetCopyPayloads()
            TranscriptDoc.clearOptionChecks()
            shot("inferred-chips-\(suffix)", into: dir, size: CGSize(width: 560, height: 520)) {
                AppKitTranscriptView(messages: msgs, fontSizeName: "100", fontDesignName: "System",
                                     newMarker: nil, actions: noop, canRetry: false,
                                     windowBase: msgs.count, onShowAllHistory: {})
                    .frame(height: 500)
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// Chat tables reflow with the pane (owner report: a narrowed Admiral tab gave (owner request) half the width and cut
    /// every row). The same 3-column table at 700 and 400 pt, light and dark, through the real transcript view.
    static func renderChatTableReflowSample(into dir: String) {
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let msgs = [CommandemChat.ChatMessage(role: "assistant", text: """
            Proposed fixes:

            | # | What | Proposed action |
            |---|---|---|
            | 1 | Stale install after a relaunch | Compare the running app's start time with the installed bundle before debugging again, then relaunch to update |
            | 2 | Flaky table layout | Recompute column widths from the live width on every layout pass and wrap the long cells |
            | 3 | Short | ok |

            Next paragraph sits one block gap under the table.
            """)]
        for (suffix, dark) in [("light", false), ("dark", true)] {
            for width in [700, 400] {
                TranscriptDoc.resetCopyPayloads()
                // The narrow pane wraps the long cells onto many lines, so it needs a taller frame to show
                // the last row, the table controls and the paragraph under the table (330 clipped them).
                let frameHeight: CGFloat = width < 500 ? 470 : 330
                shot("chat-table-reflow-\(width)-\(suffix)", into: dir, size: CGSize(width: CGFloat(width), height: frameHeight)) {
                    AppKitTranscriptView(messages: msgs, fontSizeName: "100", fontDesignName: "System",
                                         newMarker: nil, actions: noop, canRetry: false,
                                         windowBase: msgs.count, onShowAllHistory: {})
                        .frame(height: frameHeight - 20)
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }

    /// Uniform chat formatting: a message whose sections are bold-only lines
    /// gets the same heading as Claude's "##" sections; plain "Title:" lines,
    /// key: value lines and a lone "Next:" stay prose. Light and dark.
    static func renderInferredSectionTitlesSample(into dir: String) {
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let msgs = [
            CommandemChat.ChatMessage(role: "assistant",
                text: "## Summary\n\nClaude style: the parser moved into its own package.\n\n## Verification\n\n- Ran the focused tests"),
            CommandemChat.ChatMessage(role: "assistant",
                text: "**Summary**\n\nBold style: the parser moved into its own package.\n\n**Verification**\n\n- Ran the focused tests"),
            CommandemChat.ChatMessage(role: "assistant",
                text: "Summary:\n\nPlain colon lines are lead-ins, so they stay prose.\n\nStatus: passed\nBranch: main\n\nNext:\n\nA lone label stays prose too."),
        ]
        for (suffix, dark) in [("light", false), ("dark", true)] {
            TranscriptDoc.resetCopyPayloads()
            shot("inferred-titles-\(suffix)", into: dir, size: CGSize(width: 560, height: 700)) {
                AppKitTranscriptView(messages: msgs, fontSizeName: "100", fontDesignName: "System",
                                     newMarker: nil, actions: noop, canRetry: false,
                                     windowBase: msgs.count, onShowAllHistory: {})
                    .frame(height: 680)
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    static func renderOptionsMultiComposerSample(into dir: String) {
        let trace = { (name: String) in
            FileHandle.standardError.write(
                Data("commandem-snapshot: rendering \(name)\n".utf8))
        }
        let body = "Which should we tackle first?\n\n```options-multi\n"
            + "Fix the flaky test\nUpdate the roadmap\nWrite the release notes\n```\n"
        let message = CommandemChat.ChatMessage(role: "assistant", text: body)
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })

        for (suffix, dark) in [("light", false), ("dark", true)] {
            TranscriptDoc.resetCopyPayloads()
            TranscriptDoc.clearOptionChecks()
            // Pre-check two of the three boxes. registerCopyPayload's id IS
            // the option text's own content hash (see its doc comment), so
            // this keys identically to whatever AppKitTranscriptView's own
            // render of `message` below registers.
            TranscriptDoc.toggleOption("Fix the flaky test".hashValue)
            TranscriptDoc.toggleOption("Write the release notes".hashValue)
            let draftText = OptionDraftMerge.blockText(
                for: ["Fix the flaky test", "Write the release notes"])

            trace("options-multi-composer-\(suffix)")
            shot("options-multi-composer-\(suffix)", into: dir,
                 size: CGSize(width: 560, height: 480)) {
                VStack(alignment: .leading, spacing: 8) {
                    AppKitTranscriptView(messages: [message],
                                         fontSizeName: "100", fontDesignName: "System",
                                         newMarker: nil, actions: noop,
                                         canRetry: false,
                                         // windowBase defaults to 0 (show
                                         // nothing until paged), which every
                                         // real caller overrides with the
                                         // full message count -- an omission
                                         // here silently rendered the fixture
                                         // as "Show 1 earlier message" with
                                         // the actual options-multi block
                                         // never painted (found while
                                         // eyeballing this exact PNG).
                                         windowBase: 1,
                                         onShowAllHistory: {})
                        .frame(height: 320)
                    OptionsMultiComposerPreview(initialDraft: draftText,
                                                project: "Options-multi fixture")
                }
                .preferredColorScheme(dark ? .dark : .light)
            }
            TranscriptDoc.clearOptionChecks()
            TranscriptDoc.resetCopyPayloads()
        }
    }

    /// Mission m-c34c201d: the composer's @ suggestion list (this project's
    /// tab names with provider icon + role, then commands), light and dark.
    /// The panel itself is a child window the off-screen harness cannot host,
    /// so this renders its exact SwiftUI content above a composer-shaped field.
    static func renderMentionSuggestionSamples(into dir: String) {
        let entries: [MentionEntry] = [
            MentionEntry(handle: "harbor-build", kind: .tab, agent: "codex", role: .developer, detail: ChatAgentPrefs.label("codex") + " tab"),
            MentionEntry(handle: "reviewer", kind: .tab, agent: "claude", role: .reviewer, detail: ChatAgentPrefs.label("claude") + " tab"),
            MentionEntry(handle: "scout", kind: .tab, agent: "gemini", detail: ChatAgentPrefs.label("gemini") + " tab"),
            MentionEntry(handle: "super", kind: .command, detail: "Run this turn on the super model"),
            MentionEntry(handle: "admiral", kind: .command, detail: "Summon the Admiral here", leadingOnly: true),
            MentionEntry(handle: "codex", kind: .command, agent: "codex", detail: "Send this message to " + ChatAgentPrefs.label("codex"), leadingOnly: true),
        ]
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("mention-suggestions-\(suffix)", into: dir, size: CGSize(width: 380, height: 270)) {
                VStack(alignment: .leading, spacing: 6) {
                    MentionSuggestionList(entries: entries, selected: 0)
                    Text("@")
                        .font(.system(size: 13))
                        .padding(8)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .overlay(RoundedRectangle(cornerRadius: 10).stroke(Color(nsColor: .separatorColor)))
                }
                .padding(12)
                .background(Color(nsColor: .underPageBackgroundColor))
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// Owner screenshot (user-bubble-code-overflow): a long USER message with
    /// fenced shell blocks, inline code and a long path. Code cards must stay
    /// inside the bubble and read left-aligned.
    /// Role persona mascots: 7 roles + unknown at 20/32/64 px, light and dark.
    /// Per-tab Persona (Mission m-c34c201d). (1) The tab context menu with the
    /// REAL Role + Persona descriptors, Persona expanded, one persona checked.
    /// (2) A tab after a persona switch: the tab chip, the system notice that
    /// states the next-turn contract, and operator notes through the real
    /// transcript pipeline showing the role robot BEFORE (developer) and AFTER
    /// (reviewer) the switch.
    static func renderChatTabPersonaSamples(into dir: String) {
        let options = [
            ChatPersonaOption(slug: "orchestrator", name: "Orchestrator", role: "orchestrator", source: "template"),
            ChatPersonaOption(slug: "developer", name: "Developer", role: "developer", source: "template"),
            ChatPersonaOption(slug: "debugger", name: "Debugger", role: "debugger", source: "template"),
            ChatPersonaOption(slug: "strict-reviewer", name: "Strict Reviewer", role: "reviewer", source: "project"),
            ChatPersonaOption(slug: "planner", name: "Planner", role: "planner", source: "template"),
            ChatPersonaOption(slug: "researcher", name: "Researcher", role: "researcher", source: "template"),
        ]
        func rows<ID: ContextMenuActionID>(_ entries: [ContextMenuEntry<ID>]) -> [(String, Bool, Bool)] {
            entries.compactMap { e in
                if case .action(let a) = e { return (a.title, a.checked == true, a.isEnabled) }
                return nil
            }
        }
        func menuColumn(_ title: String, _ items: [(String, Bool, Bool)], dark: Bool) -> some View {
            VStack(alignment: .leading, spacing: 0) {
                Text(title).font(.system(size: 11, weight: .semibold)).foregroundStyle(.secondary)
                    .padding(.horizontal, 12).padding(.vertical, 6)
                ForEach(Array(items.enumerated()), id: \.offset) { _, item in
                    HStack(spacing: 6) {
                        Text(item.1 ? "\u{2713}" : " ").frame(width: 12)
                        Text(item.0).foregroundStyle(item.2 ? Color.primary : Color.secondary)
                        Spacer(minLength: 0)
                    }
                    .font(.system(size: 13)).padding(.horizontal, 10).padding(.vertical, 3)
                }
            }
            .frame(width: 250, alignment: .leading).padding(.vertical, 6)
            .background(RoundedRectangle(cornerRadius: 8).fill(dark ? Color(white: 0.2) : Color.white)
                .shadow(radius: 4, y: 2))
        }
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("chat-tab-persona-menu-\(suffix)", into: dir, size: CGSize(width: 800, height: 330)) {
                var roleItems: [(String, Bool, Bool)] = []
                if case .submenu(_, let items) = ChatTabRoleMenu.entry(current: "reviewer", select: { _ in }) {
                    roleItems = rows(items)
                }
                var personaItems: [(String, Bool, Bool)] = []
                if case .submenu(_, let items) = ChatTabPersonaMenu.entry(
                    current: "strict-reviewer", options: options, select: { _ in }) {
                    personaItems = rows(items)
                }
                return HStack(alignment: .top, spacing: 16) {
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(["Rename Tab\u{2026}", "Copy Name", "Close Tab"], id: \.self) {
                            Text($0).font(.system(size: 13)).padding(.horizontal, 10).padding(.vertical, 3)
                        }
                        Divider().padding(.vertical, 4)
                        Text("Role  \u{25B8}").font(.system(size: 13)).padding(.horizontal, 10).padding(.vertical, 3)
                        Text("Persona  \u{25B8}").font(.system(size: 13, weight: .semibold))
                            .padding(.horizontal, 10).padding(.vertical, 3)
                            .background(RoundedRectangle(cornerRadius: 4).fill(Color.accentColor.opacity(0.25)))
                    }
                    .frame(width: 170, alignment: .leading).padding(.vertical, 6)
                    .background(RoundedRectangle(cornerRadius: 8).fill(dark ? Color(white: 0.2) : Color.white)
                        .shadow(radius: 4, y: 2))
                    menuColumn("Persona", personaItems, dark: dark)
                    menuColumn("Role (set by the persona)", roleItems, dark: dark)
                }
                .padding(18)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                .background(dark ? Color(white: 0.11) : Color(white: 0.96))
                .environment(\.colorScheme, dark ? .dark : .light)
            }
        }

        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let wire = ChatAutomaticReason.operatorNote.wirePrefix
        let now = Date()
        func note(_ header: String, _ body: String, _ minutes: Double) -> CommandemChat.ChatMessage {
            CommandemChat.ChatMessage(role: "user", text: wire + "[operator from " + header + "] " + body
                + "\n\n(To reply to @side-lane only: commandem announce --to @side-lane --yes -- Commandem \"<your reply>\"; its current lane address is codex@8a60477f-1111-2222-3333-444455556666)",
                timestamp: now.addingTimeInterval(-minutes * 60), automaticReason: .operatorNote)
        }
        let system = CommandemChat.ChatMessage(role: "system",
            text: ChatTabPersonaMenu.feedback(options[3], queued: true), timestamp: now.addingTimeInterval(-300))
        let messages: [CommandemChat.ChatMessage] = [
            note("@side-lane as developer", "Implemented the parser change. Tests pass.", 20),
            system,
            note("@side-lane as reviewer", "Reviewing the parser diff now. Two findings, both with repros.", 2),
        ]
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("chat-tab-persona-switched-\(suffix)", into: dir, size: CGSize(width: 640, height: 520)) {
                VStack(spacing: 0) {
                    HStack(spacing: 8) {
                        AgentIcon(agentIdentifier: "claude", size: 14)
                        Text("side-lane").font(.system(size: 12, weight: .medium))
                        Image(nsImage: MascotPersona.image(roleID: "reviewer", px: 18, dark: dark))
                        Text("Strict Reviewer \u{00B7} Reviewer").font(.system(size: 11)).foregroundStyle(.secondary)
                        Spacer()
                    }
                    .padding(.horizontal, 12).padding(.vertical, 8)
                    .background(dark ? Color(white: 0.16) : Color(white: 0.92))
                    AppKitTranscriptView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                                         newMarker: nil, actions: noop, canRetry: false,
                                         windowBase: messages.count, onShowAllHistory: {})
                }
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// A per-model limit ("You've reached your Fable limit"): the manual
    /// recovery banner and the transcript notice an automatic fallback leaves,
    /// each in light and dark.
    /// The refusal line for resuming a conversation another tab holds.
    static func renderSessionPickerChoiceSamples(into dir: String) {
        let admiral = ChatResumeGuard.Refusal(sessionID: "fixture-admiral", namespace: "Fixture Admiral",
                                               project: "Fixture", tabName: "Admiral")
        let other = ChatResumeGuard.Refusal(sessionID: "fixture-live", namespace: "Fixture Release",
                                             project: "Fixture", tabName: "Release lane")
        let previousTheme = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = previousTheme }
        for (suffix, dark) in [("light", false), ("midnight", true)] {
            ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: dark)
            shot("chat-session-picker-ownership-\(suffix)", into: dir, size: CGSize(width: 420, height: 180)) {
                VStack(alignment: .leading, spacing: Space.sm) {
                    SessionPickerChoice(refusal: admiral, select: {}, go: {}) { Text("Admiral coordination") }
                    SessionPickerChoice(refusal: other, select: {}, go: {}) { Text("Release checks") }
                    SessionPickerChoice(refusal: nil, select: {}, go: {}) { Text("Earlier conversation") }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
                .padding(Space.md)
                .themedSurface(.surface, fallback: .background)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    static func renderResumeRefusalSamples(into dir: String) {
        let refusal = ChatResumeGuard.Refusal(
            sessionID: "76ca6384", namespace: "Commandem\u{1}tab:12", project: "Commandem",
            tabName: "Commandem tab 12")
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("chat-resume-refusal-\(suffix)", into: dir, size: CGSize(width: 760, height: 48)) {
                ChatResumeRefusalBanner(refusal: refusal, onGo: {}, onDismiss: {})
                    .padding(8)
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    static func renderModelLimitSamples(into dir: String) {
        let limit = CommandemChat.ModelLimitState(
            model: "Fable",
            detail: "You've reached your Fable limit. Switch to another model, or manage usage credits to continue.",
            current: "fable", primary: "opus", others: ["sonnet", "haiku"], autoFailed: false)
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let now = Date()
        let messages: [CommandemChat.ChatMessage] = [
            CommandemChat.ChatMessage(role: "user", text: "Summarize the open Missions and what blocks each one.",
                                      timestamp: now.addingTimeInterval(-120)),
            CommandemChat.ChatMessage(role: "system",
                text: "Fable limit reached. Continued this turn on \(CommandemChat.modelNoticeName("opus", account: "default")). \(CommandemChat.modelNoticeName("opus", account: "default")) stays selected for your next messages; switch back from the model menu.",
                timestamp: now.addingTimeInterval(-110)),
            CommandemChat.ChatMessage(role: "assistant", text: "Three Missions are open. Two wait on review; one waits on a failing check.",
                                      timestamp: now.addingTimeInterval(-90)),
        ]
        let unsentMessage = CommandemChat.ChatMessage(
            role: "user",
            text: "Run the release checklist and verify the menubar bundle.",
            timestamp: now.addingTimeInterval(-30),
            notSent: true)
        let notSentTranscript: [CommandemChat.ChatMessage] = [
            CommandemChat.ChatMessage(role: "user", text: "Summarize the open Missions and what blocks each one.",
                                      timestamp: now.addingTimeInterval(-120)),
            CommandemChat.ChatMessage(role: "assistant", text: "Three Missions are open. Two wait on review; one waits on a failing check.",
                                      timestamp: now.addingTimeInterval(-90)),
            unsentMessage,
        ]
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("chat-model-limit-banner-\(suffix)", into: dir, size: CGSize(width: 760, height: 62)) {
                ChatModelLimitBanner(limit: limit, agent: "claude", onRetry: { _ in }, onUsage: {})
                    .padding(8)
                    .preferredColorScheme(dark ? .dark : .light)
            }
            shot("chat-model-invalid-banner-\(suffix)", into: dir, size: CGSize(width: 900, height: 92)) {
                ChatModelLimitBanner(
                    limit: CommandemChat.ModelLimitState(
                        model: "gemini-4-argon-medium",
                        detail: "invalid model selection: model is not recognized",
                        current: "gemini-4-argon-medium", primary: nil,
                        others: ["gemini-3-8-flash-high", "gemini-3-8-flash-low", "gpt-oss-120b-medium", "gemini-3-8-pro"],
                        autoFailed: false, named: true, account: "default", requested: "gemini-4-argon-medium",
                        closestModel: "gemini-3-8-flash-high"),
                    agent: "antigravity", onRetry: { _ in }, onUsage: {})
                    .padding(8)
                    .preferredColorScheme(dark ? .dark : .light)
            }
            shot("chat-model-switch-account-banner-\(suffix)", into: dir, size: CGSize(width: 900, height: 92)) {
                ChatModelLimitBanner(
                    limit: CommandemChat.ModelLimitState(
                        model: "gemini-4-argon-medium",
                        detail: "invalid model selection: model is not recognized",
                        current: "gemini-4-argon-medium", primary: nil,
                        others: ["gemini-3-8-flash-high", "gemini-3-8-flash-low", "gpt-oss-120b-medium"],
                        autoFailed: false, named: true, account: "default", requested: "gemini-4-argon-medium",
                        availableOnAccount: "spare", closestModel: "gemini-3-8-flash-high"),
                    agent: "antigravity", onRetry: { _ in }, onUsage: {}, onSwitchAccount: { _ in })
                    .padding(8)
                    .preferredColorScheme(dark ? .dark : .light)
            }
            shot("chat-model-not-sent-bubble-\(suffix)", into: dir, size: CGSize(width: 640, height: 220)) {
                VStack(alignment: .leading, spacing: 8) {
                    AppKitTranscriptView(messages: notSentTranscript, fontSizeName: "100", fontDesignName: "System",
                                         newMarker: nil, actions: noop, canRetry: false,
                                         windowBase: notSentTranscript.count, onShowAllHistory: {}, agentName: "Antigravity")
                        .frame(height: 120)
                    ChatMessageRow(message: unsentMessage, bubbleColorName: "Accent",
                                   fontDesignName: "System", fontSizeName: "100",
                                   busy: false, toolExpanded: false, userIndex: 2,
                                   showSenderHeader: true, actions: noop)
                        .padding(.horizontal, 12)
                }
                .preferredColorScheme(dark ? .dark : .light)
            }
            shot("chat-model-limit-notice-\(suffix)", into: dir, size: CGSize(width: 640, height: 200)) {
                AppKitTranscriptView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                                     newMarker: nil, actions: noop, canRetry: false,
                                     windowBase: messages.count, onShowAllHistory: {}, agentName: "Claude")
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// The Claude persona swap on an open chat: the plain notice (the new
    /// instructions are a message; the earlier ones remain in history) and the
    /// two-choice prompt, as the tab context menu presents them.
    static func renderChatTabPersonaSwapByMessageSamples(into dir: String) {
        let title = "Strict Reviewer \u{00B7} Reviewer"
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("chat-tab-persona-swap-by-message-\(suffix)", into: dir, size: CGSize(width: 520, height: 330)) {
                VStack(alignment: .leading, spacing: 12) {
                    Text(ChatTabPersonaMenu.newChatTitle).font(.system(size: 14, weight: .semibold))
                    Text(ChatTabPersonaMenu.newChatDetail(personaTitle: title))
                        .font(.system(size: 12)).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                    HStack {
                        Text(ChatTabPersonaMenu.newChatStart)
                            .padding(.horizontal, 12).padding(.vertical, 5)
                            .background(RoundedRectangle(cornerRadius: 6).fill(Color.accentColor))
                            .foregroundStyle(.white)
                        Text(ChatTabPersonaMenu.newChatKeep)
                            .padding(.horizontal, 12).padding(.vertical, 5)
                            .background(RoundedRectangle(cornerRadius: 6).stroke(Color.secondary))
                    }
                    Divider()
                    Text("Notice after choosing \u{201C}\(ChatTabPersonaMenu.newChatKeep)\u{201D}")
                        .font(.system(size: 10)).foregroundStyle(.secondary)
                    Text(ChatTabPersonaMenu.feedback(ChatPersonaOption(slug: "strict-reviewer", name: "Strict Reviewer", role: "reviewer", source: "project"), queued: true))
                        .font(.system(size: 12)).fixedSize(horizontal: false, vertical: true)
                }
                .padding(20)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// A Gemini tab with a Persona and the enforcement label its hello
    /// carries (Go: PersonaDeliveryFor), as the tab tooltip and the start notice
    /// show it. The label strings are the Go engine's own sentences.
    static func renderChatTabPersonaGeminiSamples(into dir: String) {
        let enforced = "Persona: enforced. Gemini removes the tools the persona does not allow (whole tools only; commands inside an allowed tool and Gemini's other built-in tools are not limited), and the instructions can still be ignored by the model."
        let oauth = "Persona: Role only. Gemini applies a persona only on the API-key route (set GEMINI_API_KEY); the Google sign-in route was rejected with Commandem's overlay, so the instructions and tool limits are not sent."
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let now = Date()
        var tab = ChatTabStrip.Item(id: 1, title: "Gemini", agent: "gemini", busy: false)
        tab.personaDetail = ChatTabPersonaMenu.chipDetail(title: "Strict Reviewer \u{00B7} Reviewer", label: enforced)
        let messages: [CommandemChat.ChatMessage] = [
            CommandemChat.ChatMessage(role: "system",
                text: ChatTabPersonaMenu.startNotice(title: "Strict Reviewer \u{00B7} Reviewer", label: enforced),
                timestamp: now.addingTimeInterval(-120)),
            CommandemChat.ChatMessage(role: "system",
                text: "Second tab, signed in with Google: " + oauth, timestamp: now.addingTimeInterval(-60)),
        ]
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("chat-tab-persona-gemini-\(suffix)", into: dir, size: CGSize(width: 640, height: 470)) {
                VStack(spacing: 0) {
                    HStack(spacing: 8) {
                        AgentIcon(agentIdentifier: "gemini", size: 14)
                        Text("Gemini").font(.system(size: 12, weight: .medium))
                        Image(nsImage: MascotPersona.image(roleID: "reviewer", px: 18, dark: dark))
                        Text("Strict Reviewer \u{00B7} Reviewer").font(.system(size: 11)).foregroundStyle(.secondary)
                        Spacer()
                    }
                    .padding(.horizontal, 12).padding(.vertical, 8)
                    .background(dark ? Color(white: 0.16) : Color(white: 0.92))
                    // The tab chip tooltip, drawn as the system tooltip shows it.
                    Text(tab.helpText).font(.system(size: 11)).padding(8)
                        .frame(maxWidth: 420, alignment: .leading)
                        .background(RoundedRectangle(cornerRadius: 6).fill(dark ? Color(white: 0.24) : Color.white).shadow(radius: 3, y: 1))
                        .padding(12).frame(maxWidth: .infinity, alignment: .leading)
                    AppKitTranscriptView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                                         newMarker: nil, actions: noop, canRetry: false,
                                         windowBase: messages.count, onShowAllHistory: {})
                }
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// The restart divider: what the transcript shows when a chat restarts with a brief instead of
    /// compacting again (the disclosure line, then the automatic brief turn).
    /// The earlier conversation stays above a slim "New session from here" divider, and the injected restart
    /// brief folds to one line (expand in place). One document, same as every transcript.
    static func restartHistoryFixture(now: Date = Date()) -> [CommandemChat.ChatMessage] {
        [
            CommandemChat.ChatMessage(role: "user", text: "Land the review fixes, then update the roadmap.",
                                      timestamp: now.addingTimeInterval(-300)),
            CommandemChat.ChatMessage(role: "assistant", text: "Landed. The roadmap now names the restart executor as current work.",
                                      timestamp: now.addingTimeInterval(-240)),
            CommandemChat.ChatMessage(role: "user", text: "Good. Now check the open Missions for stale tasks.",
                                      timestamp: now.addingTimeInterval(-200)),
            CommandemChat.ChatMessage(role: "assistant", text: "Two tasks are stale; I closed one and left one for review.",
                                      timestamp: now.addingTimeInterval(-160)),
            CommandemChat.ChatMessage(role: "system", text: ChatRestartRequest.dividerLine(tokens: 430_000),
                                      timestamp: now.addingTimeInterval(-120)),
            CommandemChat.ChatMessage(role: "user",
                text: "RESTART BRIEF (built by Commandem, no model involved). This chat was restarted instead of compacted a second time. Continue from this state.\n\n"
                    + (1...12).map { "Open item \($0): carried state line." }.joined(separator: "\n"),
                timestamp: now.addingTimeInterval(-110), automaticReason: .restartBrief),
            CommandemChat.ChatMessage(role: "assistant", text: "Picked up from the brief. Continuing with the stale-task review.",
                                      timestamp: now.addingTimeInterval(-100)),
        ]
    }

    static func renderChatRestartDividerSamples(into dir: String) {
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let messages = restartHistoryFixture()
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("chat-restart-history-\(suffix)", into: dir, size: CGSize(width: 640, height: 420)) {
                AppKitTranscriptView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                                     newMarker: nil, actions: noop, canRetry: false,
                                     windowBase: messages.count, onShowAllHistory: {})
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    static func renderMascotPersonaSamples(into dir: String) {
        let roles = MascotPersona.roleIDs + ["unknown"]
        for dark in [false, true] {
            shot("mascot-personas-\(dark ? "dark" : "light")", into: dir,
                 size: CGSize(width: 760, height: 330)) {
                VStack(alignment: .leading, spacing: 14) {
                    ForEach([20, 32, 64], id: \.self) { px in
                        HStack(spacing: 18) {
                            ForEach(roles, id: \.self) { r in
                                VStack(spacing: 4) {
                                    Image(nsImage: MascotFace.personaImage(
                                        roleID: r, px: CGFloat(px), dark: dark))
                                    Text(r.prefix(6)).font(.system(size: 8))
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                }
                .padding(18)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                .background(dark ? Color(white: 0.11) : Color(white: 0.96))
                .environment(\.colorScheme, dark ? .dark : .light)
            }
        }
    }

    static func renderUserBubbleCodeSample(into dir: String) {
        let body = """
        Verify the output. After writing a `.docx`, render it and look at it:

        ```bash
        zip -d output.docx '*/' >/dev/null || true   # drop the ZIP's folder entries: Word has refused a file that has them when opened through a cloud co-editing service
        python scripts/office/soffice.py --headless --convert-to pdf output.docx
        pdftoppm -jpeg -r 100 output.pdf page
        ls page-*.jpg   # then Read the images
        ```

        `pdftoppm` zero-pads page numbers to the width of the page count (`page-01.jpg`... `page-12.jpg`). Legacy .doc files must be converted first: `python scripts/office/soffice.py --headless --convert-to docx file.doc`. See scripts/office/helpers/merge_runs_and_validate_documents/validate.py for details.
        """
        let message = CommandemChat.ChatMessage(role: "user", text: body)
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        TranscriptDoc.resetCopyPayloads()
        // Pin the owner-default (owner request) long-user style in a throwaway suite so
        // the capture never depends on (or writes) the real defaults domain.
        let suiteName = "commandem.snapshot.bubble-code"
        let suite = ScratchDefaults(suiteName: suiteName)!
        suite.removePersistentDomain(forName: suiteName)
        suite.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
        let priorOverride = TestPrefsOverride.active
        TestPrefsOverride.active = suite
        defer {
            TestPrefsOverride.active = priorOverride
            suite.removePersistentDomain(forName: suiteName)
        }
        shot("bubble-code-user", into: dir, size: CGSize(width: 640, height: 560)) {
            AppKitTranscriptView(messages: [message],
                                 fontSizeName: "100", fontDesignName: "System",
                                 newMarker: nil, actions: noop, canRetry: false,
                                 windowBase: 1, onShowAllHistory: {})
                .defaultAppStorage(suite)
                .preferredColorScheme(.dark)
        }
        TranscriptDoc.resetCopyPayloads()
    }

    /// Sender identity on operator-note cards: role robot + ring + provider
    /// badge (developer, reviewer, orchestrator), no role (provider icon),
    /// each light and dark, through the real transcript pipeline.
    static func renderOperatorNoteIdentity(into dir: String, noop: ChatRowActions) {
        let wire = ChatAutomaticReason.operatorNote.wirePrefix
        func hint(_ name: String, _ addr: String) -> String {
            "\n\n(To reply to @\(name) only: commandem announce --to @\(name) --yes -- Commandem \"<your reply>\"; its current lane address is \(addr))"
        }
        let now = Date()
        func note(_ header: String, _ body: String, _ minutes: Double, _ tail: String = "") -> CommandemChat.ChatMessage {
            CommandemChat.ChatMessage(role: "user", text: wire + "[operator from " + header + "] " + body + tail,
                timestamp: now.addingTimeInterval(-minutes * 60), automaticReason: .operatorNote)
        }
        let messages: [CommandemChat.ChatMessage] = [
            note("@build-lane as developer", "Landed the announce role field. Go tests pass; Swift next.", 12,
                 hint("build-lane", "codex@8a60477f-1111-2222-3333-444455556666")),
            note("@audit-lane as reviewer", "Two findings on the header parse; both have repros.", 9,
                 "\n\nSuggested replies: Fix both | Defer" + hint("audit-lane", "gemini@2b1c0d3e-1111-2222-3333-444455556666")),
            note("@admiral as orchestrator", "Stage 2 is clear to start. Holding the integrate until you say go.", 6,
                 hint("admiral", "codex@9f8e7d6c-1111-2222-3333-444455556666")),
            note("@scratch-lane", "No role set on this tab, so it shows the provider icon.", 3,
                 hint("scratch-lane", "local@4a5b6c7d-1111-2222-3333-444455556666")),
        ]
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("operator-note-identity-\(suffix)", into: dir, size: CGSize(width: 640, height: 620)) {
                AppKitTranscriptView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                                     newMarker: nil, actions: noop, canRetry: false,
                                     windowBase: messages.count, onShowAllHistory: {})
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
        // Commandem's own automatic note: the mascot mark, not the terminal glyph.
        let sysMsg = CommandemChat.ChatMessage(role: "user",
            text: wire + "[operator] Detached slot job build-1 finished with exit code 1.",
            timestamp: now.addingTimeInterval(-60), automaticReason: .operatorNote)
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("operator-note-system-\(suffix)", into: dir, size: CGSize(width: 640, height: 150)) {
                AppKitTranscriptView(messages: [sysMsg], fontSizeName: "100", fontDesignName: "System",
                                     newMarker: nil, actions: noop, canRetry: false,
                                     windowBase: 1, onShowAllHistory: {})
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
        // One role-avatar card at the 30 px size (robot + ring + provider badge).
        let single = [messages[0]]
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("operator-note-avatar30-\(suffix)", into: dir, size: CGSize(width: 640, height: 150)) {
                AppKitTranscriptView(messages: single, fontSizeName: "100", fontDesignName: "System",
                                     newMarker: nil, actions: noop, canRetry: false,
                                     windowBase: 1, onShowAllHistory: {})
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
        // Owner cards: a profile with emoji, a name-only profile (initials),
        // and no profile (person glyph), each beside an agent card for contrast.
        let ownerBody = "Hold the land until I have looked at the diff."
        let ownerMsg = CommandemChat.ChatMessage(role: "user",
            text: wire + "[operator from the owner] " + ownerBody,
            timestamp: now.addingTimeInterval(-120), automaticReason: .operatorNote)
        let agentMsg = note("@build-lane as developer", "Acknowledged, holding.", 1,
                            hint("build-lane", "codex@8a60477f-1111-2222-3333-444455556666"))
        let suite = "snapshot-owner-" + UUID().uuidString
        // Synthetic stand-in for the macOS profile picture (a two-tone disc).
        let fakePicture = NSImage(size: NSSize(width: 64, height: 64), flipped: false) { r in
            NSColor.systemTeal.setFill(); r.fill()
            NSColor.systemIndigo.setFill(); NSBezierPath(ovalIn: r.insetBy(dx: 16, dy: 8).offsetBy(dx: 0, dy: 10)).fill()
            return true
        }
        let profiles: [(String, [String: String], NSImage?)] = [
            ("profile", [UserProfilePrefs.nameKey: "Alex Rivera"], fakePicture),
            ("initials", [UserProfilePrefs.nameKey: "Alex Rivera", UserProfilePrefs.colorKey: "#10B981"], nil),
            ("none", [:], nil),
        ]
        OwnerMacProfile.nameOverride = ""
        defer { OwnerMacProfile.nameOverride = nil; OwnerMacProfile.setForTesting(nil) }
        for (label, values, picture) in profiles {
            OwnerMacProfile.setForTesting(picture)
            let d = ScratchDefaults(suiteName: suite)!
            d.removePersistentDomain(forName: suite)
            for (k, v) in values { d.set(v, forKey: k) }
            TestPrefsOverride.active = d
            for (suffix, dark) in [("light", false), ("dark", true)] {
                shot("operator-note-owner-\(label)-\(suffix)", into: dir, size: CGSize(width: 640, height: 260)) {
                    AppKitTranscriptView(messages: [ownerMsg, agentMsg], fontSizeName: "100", fontDesignName: "System",
                                         newMarker: nil, actions: noop, canRetry: false,
                                         windowBase: 2, onShowAllHistory: {})
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
            TestPrefsOverride.active = nil
            d.removePersistentDomain(forName: suite)
        }
    }

    /// Operator-note card (lane claude-notecards): the same notes as they
    /// are delivered (new @name format with suggested replies, an older
    /// codex@uuid note, a long note past the fold cap, and an ordinary user
    /// message that merely looks like a note), rendered through the real
    /// AppKitTranscriptView / TranscriptDoc pipeline, light and dark.
    static func renderOperatorNoteCards(into dir: String) {
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let wire = ChatAutomaticReason.operatorNote.wirePrefix
        let hint = "\n\n(To reply to @commandem-side only: commandem announce --to @commandem-side --yes -- Commandem \"<your reply>\"; its current lane address is codex@8a60477f-1111-2222-3333-444455556666)"
        let now = Date()
        let messages: [CommandemChat.ChatMessage] = [
            CommandemChat.ChatMessage(role: "user", text: "Please check the notes below.",
                timestamp: now.addingTimeInterval(-3600 * 30)),
            CommandemChat.ChatMessage(role: "user",
                text: wire + "[operator from @commandem-side] The native gates passed on the second run. Nothing needs you; I am holding the land until the coordinator says go." + "\n\nSuggested replies: Land it | Hold" + hint,
                timestamp: now.addingTimeInterval(-300), automaticReason: .operatorNote),
            CommandemChat.ChatMessage(role: "user",
                text: wire + "[operator from codex@8a60477f-1111-2222-3333-444455556666] SAMEterminalreview native0reps" + "\n\n(To reply to codex@8a60477f-1111-2222-3333-444455556666 only: commandem announce --to codex@8a60477f-1111-2222-3333-444455556666 --yes -- Commandem \"<your reply>\")",
                timestamp: now.addingTimeInterval(-7200), historical: true),
            CommandemChat.ChatMessage(role: "user",
                text: "[operator from @someone] I typed this myself; it has no delivery marker.",
                timestamp: now.addingTimeInterval(-60)),
        ]
        renderOperatorNoteIdentity(into: dir, noop: noop)
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("operator-note-cards-\(suffix)", into: dir, size: CGSize(width: 640, height: 520)) {
                AppKitTranscriptView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                                     newMarker: nil, actions: noop, canRetry: false,
                                     windowBase: messages.count, onShowAllHistory: {})
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// Two composed visual samples for the owner-requested composer refinement.
    /// Real project tabs, conversation tabs and composer subtree; no pane
    /// lifecycle, provider process, owner preference mutation or reconstructed editor.
    private struct ComposerRefinementPreview: View {
        let model: CommandemModel
        let chat: CommandemChat
        let modelID: String
        let initialDraft: String
        let profile: String
        let dark: Bool

        private var tabItems: [ChatTabStrip.Item] {
            ChatTabStrip.items(ids: [0, 3, 7],
                file: { id in
                    id == 7 ? ChatFileTab(id: id, project: "Synthetic workspace", path: "docs/review-notes.md") : nil
                },
                agent: { $0 == 3 ? "codex" : "claude" },
                busy: { $0 == 0 && chat.busy },
                modelLabel: { id in
                    id == 3 ? ChatTabStrip.modelCaption(agent: "codex", configured: "gpt-5.1-codex")
                        : ChatTabStrip.modelCaption(agent: "claude", configured: modelID)
                },
                effort: { $0 == 7 ? "default" : "high" },
                label: { id, _ in ChatAgentPrefs.label(id == 3 ? "codex" : "claude") })
        }

        var body: some View {
            let pane = ChatPaneView(project: "Synthetic workspace", model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant(modelID),
                chatEffort: .constant("high"), chatAgent: .constant("claude"),
                chatWorkbench: .constant(false), pick: .constant(.auto),
                reloadNonce: .constant(0), findRequest: .constant(0),
                draft: initialDraft,
                agentAccount: profile,
                agentAccounts: [.init(name: "default", managed: false),
                                .init(name: profile, managed: false)])
            // Wrapped-state values above enter through State(initialValue:)
            // in the memberwise initializer, never setters on an unmounted view.
            VStack(alignment: .leading, spacing: 8) {
                ProjectTabBar(chat: chat, tab: .constant(.chat))
                ChatTabStrip(items: tabItems, selected: 0,
                    onSelect: { _ in }, onClose: { _ in }, onAdd: {})
                if let issue = chat.privacyIssue {
                    // Actual fixed-copy refusal component, not a manufactured
                    // preflight result or evidence of current launch permission.
                    ChatPrivacyIssueBanner(issue: issue, onSettings: {}, onDismiss: {})
                        .padding(.horizontal, Space.sm)
                }
                pane.composerBox
                Spacer(minLength: 0)
            }
            .padding(.vertical, 10)
            .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            .themedForeground()
            .preferredColorScheme(dark ? .dark : .light)
        }
    }

    static func renderComposerRefinementSamples(into dir: String) {
        let suiteName = "snapshot-composer-refinement-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suiteName) else { return }
        let priorDefaults = TestPrefsOverride.active
        let priorTheme = ThemeStore.verificationOverride
        let priorJournal = InteractionEventJournal.pathOverride
        let privateRoot = FileManager.default.temporaryDirectory
            .appendingPathComponent("snapshot-composer-refinement-" + UUID().uuidString, isDirectory: true)
        guard (try? FileManager.default.createDirectory(at: privateRoot, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])) != nil else { return }
        let supportKeys = ["COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]
        let oldEnvironment = ProcessInfo.processInfo.environment
        for key in supportKeys { setenv(key, privateRoot.path, 1) }
        TestPrefsOverride.active = defaults
        ThemeStore.verificationOverride = nil
        _ = ThemeStore.reload() // empty private support means a real default palette
        InteractionEventJournal.pathOverride = privateRoot.appendingPathComponent("interaction_events.jsonl")
        InteractionEventJournal.resetForTesting()
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            InteractionEventJournal.resetForTesting()
            for key in supportKeys {
                if let value = oldEnvironment[key] { setenv(key, value, 1) }
                else { unsetenv(key) }
            }
            _ = ThemeStore.reload()
            ThemeStore.verificationOverride = priorTheme
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: privateRoot)
        }
        defaults.set("glass", forKey: ThemePrefs.toolbarStyleKey)
        defaults.set("regular", forKey: ControlDensityPrefs.key)
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil

        let cases: [(name: String, width: CGFloat, height: CGFloat, dark: Bool, busy: Bool, model: String, draft: String)] = [
            ("composer-refined-dark-wide", 820, 330, true, true, "claude-opus-5-5",
             "Review the open tasks and show me the proposed changes before applying them."),
            ("composer-refined-light-360", 360, 420, false, false,
             "custom-reasoning-model-2026-extended-context", ""),
        ]
        for sample in cases {
            defaults.set(sample.dark ? "dark" : "light", forKey: ThemePrefs.modeKey)
            let chat = CommandemChat()
            chat.connected = sample.busy
            chat.busy = sample.busy
            if !sample.busy {
                let event: [String: Any] = ["event": "error", "message": "Synthetic privacy refusal",
                    "privacy": ["kind": "review_required", "phase": "startup", "audit_failed": false]]
                if let raw = try? JSONSerialization.data(withJSONObject: event) { chat.handle(raw) }
            }
            FileHandle.standardError.write(Data("commandem-snapshot: rendering \(sample.name)\n".utf8))
            shot(sample.name, into: dir, size: CGSize(width: sample.width, height: sample.height)) {
                ComposerRefinementPreview(model: model, chat: chat, modelID: sample.model,
                    initialDraft: sample.draft, profile: "fixture-profile", dark: sample.dark)
                    .defaultAppStorage(defaults)
            }
        }
    }

    // Owner ask (2026-10-27): buttons for the core stages (Plan, Monitor,
    // and the other first-class workspaces) next to the Home button /
    // around the search bar. Owner chose the (owner request) option from the Phase-1
    // mock below (Home, Plan, Monitor, Week, Inbox, Notifications), shipped
    // in CoreStageButtons.swift + wired into CommandemWindow's
    // titlebarCenterGroup. This render now embeds the REAL
    // `CoreStageButtonsBar` (the actual production type CommandemWindow
    // uses -- same enum, same threshold function, same SF Symbols) rather
    // than the Phase-1 hand-copied glyphs, so these PNGs prove the shipped
    // component's real narrow-width collapse (CoreStageButtonsBar.
    // fitsStageButtons, 1000pt) rather than a separate approximation of it.
    // Home/Notifications/the search pill and the leading/trailing groups
    // stay lightweight mocks (unchanged production code, not worth
    // extracting further just for this render) -- it still does not
    // pixel-reproduce TitlebarBarAccessory's absolute AppKit positioning
    // (CommandemApp.swift's Coordinator.layout()): leading/trailing groups
    // here are plain HStacks pushed to the ends by Spacers, not centered on
    // the real traffic-light/sidebar geometry. `make live-snapshots`
    // separately proves the real, assembled window.
    //
    // UPDATED 2026-10-28 (owner decision, Option C from the menu-redundancy
    // audit): the mock now reflects the SHIPPED five-icon row (Home, the
    // three remaining CoreStageButtonsBar destinations, "Inbox" -- titled
    // "Needs You" at the time of this comment, renamed 2026-10-29) --
    // the former standalone Inbox (tray.full) was folded into
    // CoreStageButtonsBar's removal, the bell is now the single "Inbox"
    // badge (approvals + review + notifications combined --
    // NeedsYouCount.badge), and the trailing group's standalone Approvals
    // hand.raised icon is gone (its function moved into the Inbox
    // button's Approvals tab).
    private struct CoreStageButtonsChromeMock: View {
        let windowWidth: CGFloat
        let activeID: String?

        private func isActive(_ id: String) -> Bool { activeID == id }

        var body: some View {
            HStack(spacing: 0) {
                // Leading group mock, approximating the real split-pane /
                // open-image / sidebar-toggle cluster
                // (CommandemWindow.swift:2954-2984).
                HStack(spacing: 14) {
                    Image(systemName: "rectangle.split.2x1")
                    Image(systemName: "photo")
                    Image(systemName: "sidebar.left")
                }
                .foregroundStyle(.secondary)
                .padding(.leading, 16)

                Spacer(minLength: 8)

                // Match the window's core stages, Inbox, and search pill.
                HStack(spacing: 10) {
                    CoreStageButtonsBar(
                        windowWidth: windowWidth,
                        isActive: { isActive($0.rawValue) },
                        onSelect: { _ in }) // inert for the render; CommandemWindow wires model.pendingWindowCommand
                    NotificationBadgeIcon(count: 3, active: isActive("needsyou"))
                        .foregroundStyle(isActive("needsyou") ? Color.accentColor : .secondary)
                        .help("Inbox: approvals, review, and notification history in one ranked stream")
                    TitlebarPalettePill(action: {})
                }

                Spacer(minLength: 8)

                // Trailing group mock (the overflow ellipsis only: the usage and
                // settings-gear buttons folded into Monitor and the overflow
                // menu, 2026-11-04; see titlebarTrailingButtons). The
                // standalone Approvals hand.raised icon that used to lead
                // this group is gone (Option C).
                HStack(spacing: 14) {
                    Image(systemName: "ellipsis.circle")
                }
                .foregroundStyle(.secondary)
                .padding(.trailing, 16)
            }
            .font(.body)
            .buttonStyle(.borderless)
            .frame(height: 38)
            .background(.regularMaterial)
        }
    }

    /// Renders the shipped core-stage-buttons chrome strip (embedding the
    /// real `CoreStageButtonsBar`) at both color schemes and both the
    /// app's default (1080pt) and minimum-supported (900pt) window widths.
    /// 900pt is below `CoreStageButtonsBar.narrowWidthThreshold` (1000pt),
    /// so the narrow renders prove the real component folds itself away
    /// rather than crowding the leading group -- not merely a proposal
    /// mock's approximation of that behavior. See PROPOSAL.md in the
    /// evidence bundle (~/Library/Application Support/commandem/
    /// orchestration/evidence/core-stage-buttons-20261027/) for the
    /// written rationale.
    static func renderCoreStageButtonsMock(into dir: String) {
        let cases: [(name: String, width: CGFloat, dark: Bool)] = [
            ("core-stage-buttons-wide-light", 1080, false),
            ("core-stage-buttons-wide-dark", 1080, true),
            ("core-stage-buttons-narrow-light", 900, false),
            ("core-stage-buttons-narrow-dark", 900, true),
        ]
        for c in cases {
            FileHandle.standardError.write(Data("commandem-snapshot: rendering \(c.name)\n".utf8))
            shot(c.name, into: dir, size: CGSize(width: c.width, height: 60)) {
                CoreStageButtonsChromeMock(windowWidth: c.width, activeID: "plan")
                    .preferredColorScheme(c.dark ? .dark : .light)
            }
        }
    }

#if DEBUG
    /// Component-only destination pixels; not assembled Window navigation.
    /// The WindowGroup live case separately proves Home -> exact handoff.
    static func renderGuidedCreatedDestination(into dir: String) {
        let suiteName = "commandem-test-guided-destination-\(UUID().uuidString)"
        guard let defaults = ScratchDefaults(suiteName: suiteName) else { return }
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suiteName)
        }
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        guard let project = try? GuidedAppTestDriverSlice.project(
            name: "Created Handoff Fixture", directory: "/private/tmp/commandem-guided-handoff-component") else { return }
        model.projects = [project]
        ProjectDefaultViewPrefs.set(.roadmap, for: project.name)
        let state = ProjectViewState(project: project.name)
        shot("03g-created-project-default-destination", into: dir, size: CGSize(width: 860, height: 720)) {
            ProjectDetailView(project: project, model: model, chat: CommandemChat(),
                              state: state, previewLocalCommentCount: 0)
                .defaultAppStorage(defaults)
        }
    }
#endif
    /// One passive synthetic Operation preview. The injected response finishes
    /// before shot creates any NSWindow; no CLI, Save or provider is invoked.
    static func renderOperationPlanSample(into dir: String) {
        let items = [
            OperationPlanSelection.Item(project: "BirchFixture", root: "/synthetic/birch",
                missionID: "m-0000000a", title: "Inspect cobalt routing"),
            OperationPlanSelection.Item(project: "LarchFixture", root: "/synthetic/larch",
                missionID: "m-0000000b", title: "Review amber results"),
        ]
        let routes: [[String: Any]] = items.map { item in [
            "mission_ref": item.ref, "configured_agent": "claude", "configured_model": "sonnet",
            "configured_account": "fixture-profile", "resolution": "resolved_at_dispatch", "editable": true,
        ] }
        let lane: [String: Any] = [
            "id": "s0-l1", "project": items[0].project, "mission_ref": items[0].ref,
            "title": items[0].title, "task": "Inspect this synthetic routing function", "state": "planned",
            "agent": "claude", "model": "sonnet", "account": "fixture-profile",
            "max_turns": 8, "max_budget_usd": 0.5, "est_cost_usd": 0.25,
        ]
        // Keep the actual Go casing: tagged lane fields are snake_case;
        // Candidate and PlanWarning fields retain their exported Go names.
        let value: [String: Any] = ["plan": [
            "staged": false,
            "operation": ["schema_version": 5, "route_version": 0,
                "id": "op-1761230000-0123456789ab", "status": "draft", "spent_usd": 0,
                "auto_integrate": false, "caps": ["max_turns": 8, "max_budget_usd": 0.5, "fanout": 1],
                "stages": [["index": 0, "status": "pending", "lanes": [lane]]]],
            "sizing": ["runs_per_week": 1, "assumed_cost_per_lane_usd": 0.25, "operation_budget_usd": 0.5,
                "budgets": [["account": "fixture-profile", "provider": "claude", "max_runs": 1,
                    "max_cost_usd": 0.5, "headroom_percent": 40, "source": "synthetic fixture"]]],
            "routing": routes,
            "warnings": [["MissionRef": items[1].ref, "Kind": "quota_deferred",
                "Detail": "Synthetic run cap admits only the first lane."]],
            "excluded": [],
            "deferred": [["Project": items[1].project, "MissionRef": items[1].ref, "Title": items[1].title]],
        ]]
        guard let data = try? JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]) else {
            FileHandle.standardError.write(Data("commandem-snapshot: Operation fixture encoding failed.\n".utf8))
            return
        }
        let expectedArguments = OperationPlanContract.arguments(items: items, stage: false)
        var calls = 0
        let controller = CommandemOperationPlan(runner: { path, arguments, timeout in
            calls += 1
            guard calls == 1, path == "/synthetic/bin/commandem", arguments == expectedArguments, timeout == 30 else {
                return .init(ok: false, output: "", stderr: "Unexpected synthetic Operation invocation.", exitCode: 91)
            }
            return .init(ok: true, output: String(decoding: data, as: UTF8.self), stderr: "", exitCode: 0)
        })
        controller.configure(.init(items: items, commandemPath: "/synthetic/bin/commandem", scope: "all", theater: ""))
        var finished = false
        let task = Task { @MainActor in
            await controller.preview()
            finished = true
        }
        let deadline = ProcessInfo.processInfo.systemUptime + 3
        while !finished && ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        guard finished, calls == 1, controller.phase == .preview, controller.canSave,
              !controller.isBusy, controller.response?.staged == false,
              controller.response?.operationID == "op-1761230000-0123456789ab" else {
            task.cancel()
            FileHandle.standardError.write(Data("commandem-snapshot: Operation preview did not settle; required image was not rendered.\n".utf8))
            return
        }
        FileHandle.standardError.write(Data("commandem-snapshot: rendering 23g-operation-plan-preview (synthetic).\n".utf8))
        shot("23g-operation-plan-preview", into: dir, size: CGSize(width: 760, height: 620)) {
            OperationPlanSheet(controller: controller, onClose: {})
                .preferredColorScheme(.dark)
        }
    }

    /// The "2 of 7: why" line the next-item shortcut flashes, through the same
    /// StatusToastView the window's toast uses. Synthetic reasons only.
    static func renderNextWaitingLine(into dir: String) {
        let lines = [
            NextWaitingWalker.line(index: 2, total: 7, reason: "waiting on your approval: Bash: go test ./... (3m)"),
            NextWaitingWalker.line(index: 4, total: 7, reason: "stopped mid-job: the agent finished a step and nothing moved (idle 12m)"),
            NextWaitingWalker.line(index: 7, total: 7, reason: "session went quiet; cause unknown (idle 41m)"),
            NextWaitingWalker.lineFor(index: 3, total: 7, reason: "plan waiting for your approval: tidy the build",
                                      failed: []) + NextWaitingDestination.reviewTab.toastSuffix,
            NextWaitingWalker.lineFor(index: 0, total: 0, reason: "", failed: ["approvals", "runs"]),
            NextWaitingWalker.line(index: 0, total: 0, reason: ""),
        ]
        FileHandle.standardError.write(Data("commandem-snapshot: rendering 23h-next-waiting-line (synthetic).\n".utf8))
        for (suffix, scheme) in [("dark", ColorScheme.dark), ("light", ColorScheme.light)] {
            shot("23h-next-waiting-line-\(suffix)", into: dir, size: CGSize(width: 760, height: 360)) {
                VStack(alignment: .leading, spacing: 14) { ForEach(lines, id: \.self) { StatusToastView(message: $0) } }
                    .padding(.horizontal, 20)
                    .preferredColorScheme(scheme)
            }
        }
    }

    /// Synthetic Overview states (no real data): busy, calm, older receipts without
    /// titles or verdicts, failed sources and empty, at single-pane (1200) and
    /// two-pane (620) widths in both appearances. Real projects are captured by the
    /// live-snapshot harness.
    static func renderProjectOverviewSamples(into dir: String) {
        let now = Date()
        for sample in ProjectOverviewSnapshotData.samples(now: now) {
            let model = ProjectOverviewModel.make(sample.inputs, now: now)
            let hoverDay: Date? = sample.name == "busy" ? {
                guard case .ok(let c) = model.commits else { return nil }
                return c.max { $0.count < $1.count }?.day
            }() : nil
            for width in [CGFloat(1200), 620] {
                for dark in [true, false] {
                    let name = "overview-\(sample.name)-\(Int(width))-\(dark ? "dark" : "light")"
                    withAppearancePref(dark: dark) {
                        func page() -> AnyView {
                            AnyView(ProjectOverviewContent(model: model, width: width, previewHoverDay: hoverDay)
                                .padding(Space.lg)
                                .frame(width: width, alignment: .topLeading)
                                .frame(maxHeight: .infinity, alignment: .top)
                                .preferredColorScheme(dark ? .dark : .light))
                        }
                        let probe = NSHostingView(rootView: page())
                        probe.frame = CGRect(x: 0, y: 0, width: width, height: 10)
                        shot(name, into: dir, size: CGSize(width: width, height: max(300, ceil(probe.fittingSize.height) + 24))) { page() }
                    }
                }
            }
        }
    }

    /// One needs-you list, three surfaces (Mission: one consistent needs-you
    /// count). A project with a failing check appears in the sidebar line,
    /// Home's card and its own Overview, all from one NeedsYouSummary. The
    /// sidebar strip is a faithful copy of the window's filter + line (the
    /// assembled window cannot render off-screen; make live-snapshots does).
    static func renderNeedsYouConsistencySamples(into dir: String) {
        let items = [
            NextItemWire(id: "stalled:Nimbus:claude:1", source: "stalled", kind: "stalled", project: "Nimbus",
                         reason: "stopped mid-job: the agent finished a step and nothing moved", age: "3h"),
            NextItemWire(id: "check:Data Pipeline", source: "snapshot", kind: "check", project: "Data Pipeline",
                         reason: "2 checks failing"),
            NextItemWire(id: "attention:Relay-api", source: "snapshot", kind: "attention", project: "Relay-api",
                         reason: "the last run ended with an error"),
        ]
        let source = NeedsYouSource.next(items, failed: [], muted: 0)
        let m = fixtureModel()
        let summary = NeedsYouStore(preview: source).currentSummary(model: m)
        guard var overview = ProjectOverviewSnapshotData.samples(now: Date()).first.map({
            ProjectOverviewModel.make($0.inputs, now: Date()) }),
              let rows = OverviewNeeds.live(summary, project: "Data Pipeline") else { return }
        overview.needsYou = rows
        for dark in [true, false] {
            let tag = dark ? "dark" : "light"
            withAppearancePref(dark: dark) {
                func page() -> AnyView {
                    AnyView(VStack(alignment: .leading, spacing: Space.md) {
                        VStack(alignment: .leading, spacing: 4) {
                            HStack {
                                Text("All").padding(.horizontal, 8)
                                Text(BucketLabel.attention.short).fontWeight(.semibold).padding(.horizontal, 8)
                                Text("Active (4)").padding(.horizontal, 8)
                            }
                            if let line = summary.sidebarLine {
                                Text(line).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        .frame(width: 260, alignment: .leading)
                        NeedsYouPanel(model: m, onSelect: { _ in }, preview: source)
                        ProjectOverviewContent(model: overview, width: 900)
                    }
                    .padding(Space.lg).frame(width: 940, alignment: .topLeading)
                    .preferredColorScheme(dark ? .dark : .light))
                }
                let probe = NSHostingView(rootView: page())
                probe.frame = CGRect(x: 0, y: 0, width: 940, height: 10)
                shot("needsyou-consistency-\(tag)", into: dir,
                     size: CGSize(width: 940, height: max(400, ceil(probe.fittingSize.height) + 24))) { page() }
            }
        }
    }

    /// Mission m-a78cf336: a project whose only live items are three owner
    /// steps, over a saved dashboard that says nothing needs the owner. The
    /// Waiting on you tile and the Needs you list must both say 3.
    /// COMMANDEM_SNAPSHOT_ONLY=overview-live-needs renders just this.
    static func renderOverviewLiveNeedsSample(into dir: String) {
        let steps = (1...3).map {
            NextItemWire(id: "step:\($0)", source: "snapshot", kind: NeedsYouItem.Kind.ownerStep.rawValue,
                         project: "Sample", reason: "Owner step \($0)")
        }
        let summary = NeedsYouStore(preview: .next(steps, failed: [], muted: 0)).currentSummary(model: fixtureModel())
        guard let calm = ProjectOverviewSnapshotData.samples(now: Date()).first(where: { $0.name == "calm" }) else { return }
        let page = ProjectOverviewModel.make(calm.inputs, now: Date()).withLiveNeeds(summary, project: "Sample")
        for dark in [true, false] {
            withAppearancePref(dark: dark) {
                shot("overview-live-needs-\(dark ? "dark" : "light")", into: dir, size: CGSize(width: 900, height: 1900)) {
                    ProjectOverviewContent(model: page, width: 900).padding(Space.lg)
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }

    /// Synthetic component snapshots. No collector, real registry, provider,
    /// clock-derived claim or reconstruction of the owner's five items.
    static func renderScopedNeedsYouSamples(into dir: String) {
        let suite = "snapshot-needs-scope-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { return }
        let priorDefaults = TestPrefsOverride.active
        let priorKnownProjects = TranscriptDoc.knownProjectNames
        TestPrefsOverride.active = defaults
        defer {
            TranscriptDoc.knownProjectNames = priorKnownProjects
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suite)
        }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let rawProjects = #"[{"name":"Alpha","working_dir":"/fixture/Alpha"},{"name":"Bravo","working_dir":"/fixture/Bravo"},{"name":"QuietPinned","working_dir":"/fixture/QuietPinned"}]"#
        guard let projects = try? JSONDecoder().decode([CommandemProject].self, from: Data(rawProjects.utf8)) else {
            preconditionFailure("Synthetic needs projection projects must decode")
        }
        model.projects = projects
        model.needsYouStore.source = .next([
            .init(id: "scope:a1", source: "fixture", kind: "attention", project: "Alpha", reason: "Choose the reservation grace period"),
            .init(id: "scope:a2", source: "fixture", kind: "stalled", project: "Alpha", reason: "Review the proposed expiry rule"),
            .init(id: "scope:b", source: "fixture", kind: "attention", project: "Bravo", reason: "Choose the next coding task"),
            .init(id: "scope:w", source: "fixture", kind: "attention", project: "Alpha-codex", reason: "Review the workbench changes"),
            .init(id: "scope:g", source: "fixture", kind: "attention", project: "Gone", reason: "A saved item names an unavailable project"),
        ], failed: [], muted: 0, otherWorkspaces: 0)
        defaults.set("Bravo\nQuietPinned", forKey: "commandem.pinnedProjects")
        let cases: [(String, Set<String>, [String: String])] = [
            ("cached", Set(["Alpha", "Bravo", "QuietPinned"]), ["Alpha-codex": "Alpha"]),
            ("hidden", Set(["Alpha", "QuietPinned"]), ["Alpha-codex": "Alpha"]),
            ("uncached", Set(["Alpha", "Bravo", "QuietPinned"]), [:]),
            ("inbox-only", Set<String>(), [:]),
        ]
        for (name, visibleNames, parents) in cases {
            let projection = model.needsYouProjectProjection(
                visibleProjects: projects.filter { visibleNames.contains($0.name) }, cachedWorkbenchParents: parents)
            for dark in [true, false] {
                let tag = dark ? "dark" : "light"
                withAppearancePref(dark: dark) {
                    shot("needsyou-scope-\(name)-\(tag)", into: dir, size: CGSize(width: 940, height: 560)) {
                        VStack(alignment: .leading, spacing: 12) {
                            Text("Synthetic scope: \(name) · global Inbox badge \(model.needsYouBadgeCount)")
                                .font(.caption).foregroundStyle(.secondary)
                            HStack(alignment: .top, spacing: 16) {
                                VStack(alignment: .leading, spacing: 8) {
                                    SidebarFilterHeader(selection: Binding.constant(1), options: [
                                        SidebarFilterOption(value: 0, label: "All", id: "scope.all"),
                                        SidebarFilterOption(value: 1, label: projection.filterLabel, id: "scope.needs",
                                                            shortLabel: projection.shortFilterLabel, compactLabel: "\(BucketLabel.attention.short) \(projection.projectCount)"),
                                        SidebarFilterOption(value: 2, label: "Active (0)", id: "scope.active", shortLabel: "Active 0", compactLabel: "Active 0"),
                                    ]) {
                                        Button {} label: { Image(systemName: "rectangle.3.group") }.sidebarIconHit()
                                        Menu { Button("Browse files") {} } label: { Image(systemName: "slider.horizontal.3") }
                                            .menuStyle(.borderlessButton).fixedSize().sidebarIconHit()
                                    }
                                    .buttonStyle(.borderless).font(.body)
                                    if let line = projection.sidebarLine {
                                        Text(line).font(.caption).lineLimit(2).padding(.horizontal, Space.md)
                                    }
                                    if projection.inboxOnlyItemCount > 0 {
                                        Button("Open Inbox") {}.buttonStyle(.link).font(.caption)
                                            .padding(.horizontal, Space.md)
                                    }
                                    Divider()
                                    ForEach(projection.projects) { project in
                                        ProjectRow(name: project.name, detail: "Waiting for your decision",
                                            dotColor: .orange, statusText: "Needs you", terminalLive: false,
                                            boardUnread: 0, avatar: ProjectAvatar(project, size: 28))
                                            .padding(.horizontal, 9).padding(.vertical, 6)
                                    }
                                    if projection.projects.isEmpty {
                                        Text("No visible projects in this scope").font(.caption)
                                            .foregroundStyle(.secondary).padding(.horizontal, Space.md)
                                    }
                                    Spacer(minLength: 0)
                                }
                                .frame(width: 258, height: 460, alignment: .topLeading)
                                .background(Color(nsColor: .controlBackgroundColor))
                                // The real Inbox, with an explicit cached preview:
                                // refresh() returns from that branch before any collector.
                                InboxView(model: model, preview: [], embedded: true,
                                          refreshOnMount: true, inboxOnlyItems: projection.inboxOnlyItems)
                                    .frame(width: 620, height: 460)
                            }
                        }
                        .padding(16).frame(width: 940, height: 560, alignment: .topLeading)
                        .defaultAppStorage(defaults)
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
    }

    /// 80-84: the Squadrons section of the Bridge (design-squadron-view 3.1 to 3.3,
    /// unit 3). Each case must read differently from the others; BridgeSquadronTests
    /// asserts that on the document text. Also reachable alone with
    /// COMMANDEM_SNAPSHOT_ONLY=bridge-squadrons (cleared before rendering because shot() treats it as a prefix).
    static func renderBridgeSquadronSamples(into dir: String) {
        let bridgeNow = BridgeFixtures.now
        func squadronShot(_ name: String, _ input: BridgeInput, scope: BridgeScope = .all, open: Set<String> = [], height: CGFloat = 640) {
            let doc = BridgeDoc.build(plan: BridgePlan.plan(input: input, scope: scope), now: bridgeNow, width: 700, expandedSquadrons: open)
            shot(name, into: dir, size: CGSize(width: 720, height: height)) { BridgeDocPreview(text: doc.text) }
        }
        squadronShot("80-bridge-squadrons-collapsed", BridgeFixtures.withSquadrons([BridgeFixtures.squadronBeta, BridgeFixtures.squadronWebsite]), height: 700)
        squadronShot("81-bridge-squadrons-expanded", BridgeFixtures.withSquadrons([BridgeFixtures.squadronBeta]),
                     open: [BridgeFixtures.squadronBeta.id], height: 900)
        squadronShot("82-bridge-squadrons-empty", BridgeFixtures.squadronsEmpty, scope: .project("Commandem"), height: 260)
        squadronShot("83-bridge-squadrons-stale", BridgeFixtures.withSquadrons([BridgeFixtures.squadronStale]),
                     open: [BridgeFixtures.squadronStale.id], height: 760)
        squadronShot("84-bridge-squadrons-conflict", BridgeFixtures.withSquadrons([BridgeFixtures.squadronConflict]),
                     open: [BridgeFixtures.squadronConflict.id], height: 760)
        // The squadron read failed: the section names it instead of looking quiet.
        var unread = BridgeFixtures.idle
        unread.squadrons = nil
        unread.squadronsFailure = "squadron ls failed or its output was unreadable"
        squadronShot("85-bridge-squadrons-unread", unread, scope: .project("Commandem"), height: 260)
        // A failed refresh keeps the last rows and says so.
        var stale = BridgeFixtures.withSquadrons([BridgeFixtures.squadronBeta, BridgeFixtures.squadronWebsite])
        stale.squadronsFailure = "squadron ls timed out"
        squadronShot("86-bridge-squadrons-stale-list", stale, height: 700)
        renderSquadronCardAndComposerSamples(into: dir)
        renderExpandedSquadronSamples(into: dir)
    }

    /// Expanded squadron view (5 members) and watch mode (4 chats), light and
    /// Midnight, at 980 and 520 wide. Fixture chats stand in for live lanes.
    private static func renderExpandedSquadronSamples(into dir: String) {
        let now = BridgeFixtures.now
        let specs: [(String, String, String, Int, Int)] = [
            ("claude-4", "running", "Build the expanded view", 2, 3),
            ("codex-1", "waiting_owner", "Review the Go workspace facts", 0, 0),
            ("claude-2", "blocked", "Wire the poller", 1, 7),
            ("gemini-1", "running", "Write the snapshot fixtures", 4, 0),
            ("claude-3", "done", "Land the layout math", 0, 0),
        ]
        let members = specs.enumerated().map { i, spec -> String in
            let (id, status, task, ahead, dirty) = spec
            let agent = id.hasPrefix("codex") ? "codex" : id.hasPrefix("gemini") ? "gemini" : "claude"
            let dirPath = "/Users/me/Code/worktrees/\(id)"
            let age = BridgeFixtures.ago(12 + i * 9)
            return """
            {"id":"\(id)","role":"\(i == 1 ? "reviewer" : "builder")","agent":"\(agent)","model":"\(agent == "claude" ? "sonnet" : "default")",
             "task":"\(task)","status":"\(status)","staleness":"fresh","chat_address":"\(agent)@lane-\(i)","workbench_dir":"\(dirPath)",
             "left_at":null,"dismissed":false,
             "workspace":{"dir":"\(dirPath)","branch":"agent/\(id)-squadron","ahead":\(ahead),"behind":\(i % 2),"dirty_count":\(dirty),
              "last_commit":{"subject":"feat(squadron): \(task.lowercased())","at":"\(age)"},
              "build":{"label":"\(id)-build","running":\(i == 0)}}}
            """
        }
        guard let sq = BridgeFixtures.squadron(id: "sq-0e4a1b2c", title: "Expanded squadron", members: members,
                                               summary: #"{"members":5,"live":4,"running":2,"waiting_owner":1,"blocked":1,"done":1}"#)
        else { return }
        let esc = [AdmiralEscalation(id: "e1", trigger: "T2", level: 2, project: "Commandem",
                                     subject: "lane-2 blocked for 40 minutes", evidence: "", since: "",
                                     sourceRef: "squadron:sq-0e4a1b2c")]
        let lines: [(String, String)] = [
            ("user", "Wire the poller to squadron show."), ("assistant", "Reading SquadronStore.loadDetail."),
            ("assistant", "The runner is injected so the test can prove it leaves the main thread."),
            ("assistant", "Running swift build through the build slot."),
        ]
        let agents = ["claude", "codex", "claude", "gemini", "claude"]
        var chats: [String: CommandemChat] = [:]
        for i in 0..<5 {
            let c = CommandemChat()
            c.connected = true
            c.messages = lines.map { CommandemChat.ChatMessage(role: $0.0, text: "\($0.1) (lane \(i + 1))") }
            c.busy = i == 0
            chats["\(agents[i])@lane-\(i)"] = c
        }
        let resolver = SquadronChatResolver(resolve: { chats[$0] })
        func expanded(_ mode: SquadronExpandedView.Mode, dark: Bool) -> some View {
            OverviewAppearanceBoundary(appearanceOverride: nil) {
                ScrollView {
                    SquadronExpandedView(seed: sq, now: now, fixedEscalations: esc, initialMode: mode)
                        .padding(14)
                }
            }
            .environment(\.squadronChatResolver, resolver)
            .preferredColorScheme(dark ? .dark : .light)
        }
        let cases: [(SquadronExpandedView.Mode, String, CGFloat)] = [(.members, "members", 1500), (.watch, "watch", 1000)]
        for (mode, tag, height) in cases {
            for width in [CGFloat(980), CGFloat(520)] {
                for dark in [false, true] {
                    shot("84j-squadron-expanded-\(tag)-\(Int(width))-\(dark ? "midnight" : "light")", into: dir,
                         size: CGSize(width: width, height: height)) { expanded(mode, dark: dark) }
                }
            }
        }
    }

    private static func renderSquadronCardAndComposerSamples(into dir: String) {
        let now = BridgeFixtures.now
        let formatter = ISO8601DateFormatter()
        let roles = ["running", "blocked", "waiting_owner", "waiting_build_slot", "done", "stopped"]
        let members = (0..<20).map { i in
            BridgeFixtures.squadronMember(id: "lane-\(i + 1)", task: "Fixture work for lane \(i + 1)",
                                          status: roles[i % roles.count],
                                          staleness: i == 18 ? "stale" : i == 19 ? "dead" : "fresh")
        }
        let summary = #"{"members":20,"running":4,"blocked":4,"waiting_owner":3,"waiting_build_slot":3,"done":3,"stopped":3,"stale":1,"dead":1}"#
        guard var crowded = BridgeFixtures.squadron(id: "sq-91b8c53a", title: "Twenty lanes", project: "Sample work",
                                                     mission: nil, coordinator: "lane-1", members: members,
                                                     summary: summary, coordinatorSilent: "Coordinator last checked in 2 hours ago")
        else { return }
        crowded.overlap_files = [
            .init(path: "App.swift", members: ["lane-1", "lane-4", "lane-5"], reserved: false),
            .init(path: "Support.swift", members: ["lane-3", "lane-4"], reserved: false),
        ]
        crowded.landing_order = [.init(member: "lane-5", rank: 1, shared_files: 1, ready: true, why: "ready")]
        for i in crowded.members.indices { crowded.members[i].stop_mode = "note" }
        var activity = crowded
        activity.title = "Recorded beats"
        activity.members = Array(crowded.members.prefix(3))
        activity.members[0].heartbeat_at = formatter.string(from: now.addingTimeInterval(-24))
        activity.coordinator_silent = nil
        activity.summary = SquadronSummaryJSON()
        activity.summary?.members = 3
        activity.summary?.running = 1
        activity.summary?.blocked = 1
        activity.summary?.waiting_owner = 1
        activity.overlap_files = [.init(path: "App.swift", members: ["lane-1", "lane-2"], reserved: false)]
        activity.landing_order = [.init(member: "lane-1", rank: 1, shared_files: 1, ready: false, why: "still running")]
        for i in activity.members.indices {
            let spanStart = now.addingTimeInterval(Double(-(i + 5)) * 900)
            activity.members[i].track = [
                .init(from: formatter.string(from: spanStart), to: formatter.string(from: spanStart.addingTimeInterval(900)), status: "running"),
                .init(from: formatter.string(from: spanStart.addingTimeInterval(1800)), to: formatter.string(from: spanStart.addingTimeInterval(2700)), status: "blocked"),
            ]
        }
        func card(_ id: String, _ squadron: SquadronJSON, dark: Bool, expand: Bool = false, height: CGFloat = 320,
                  filter: SquadronFilter? = nil) {
            let plan = BridgePlan.squadronPlan(squadron, runs: [], stopWithoutAsking: false)
            shot(id, into: dir, size: CGSize(width: 720, height: height)) {
                OverviewAppearanceBoundary(appearanceOverride: nil) {
                    ScrollView {
                        BridgeSquadronCard(squadron: plan, now: now, expanded: expand, toggle: {}, previewFilter: filter)
                            .padding(18)
                    }
                }
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
        var busy = crowded
        busy.title = "Eleven active lanes"
        busy.members = Array(crowded.members.prefix(11))
        busy.coordinator_silent = nil
        busy.summary = SquadronSummaryJSON()
        busy.summary?.members = 11
        busy.summary?.running = 2
        busy.summary?.blocked = 2
        busy.summary?.waiting_owner = 2
        busy.summary?.waiting_build_slot = 2
        busy.summary?.done = 2
        busy.summary?.stopped = 1
        busy.members[0].heartbeat_at = formatter.string(from: now.addingTimeInterval(-24))
        card("84a-squadron-card-busy-light", busy, dark: false)
        card("84b-squadron-card-crowded-dark", crowded, dark: true)
        card("84c-squadron-detail-activity-dark", activity, dark: true, expand: true, height: 880)
        for i in activity.members.indices { activity.members[i].track = nil }
        card("84d-squadron-detail-no-track-light", activity, dark: false, expand: true, height: 880)

        // Filters (Mission m-d7edd14b): "Needs me" on and a kind facet, with a nonzero hidden count.
        var filtered = crowded
        for i in filtered.members.indices {
            let m = filtered.members[i]
            filtered.members[i].needs_owner = m.status == "blocked" || m.status == "waiting_owner" || m.staleness == "stale"
            filtered.members[i].agent = i % 2 == 0 ? "claude" : "codex"
        }
        var needsMe = SquadronFilter()
        needsMe.needsMe = true
        card("84j-squadron-filters-needs-me-light", filtered, dark: false, height: 460, filter: needsMe)
        var byKind = needsMe
        byKind.kinds = ["codex"]
        byKind.states = [.blocked, .waitingOwner]
        card("84k-squadron-filters-kind-state-dark", filtered, dark: true, height: 460, filter: byKind)
        card("84l-squadron-filters-none-light", filtered, dark: false, height: 460)

        var composer = activity
        composer.title = "Beta week lanes"
        composer.coordinator = composer.members[0].id
        composer.members[0].chat_address = "codex@coordinator"
        composer.members[1].chat_address = "codex@member"
        composer.members[2].chat_address = "codex@host"
        composer.members[2].in_process = true
        func composerShot(_ id: String, address: String, width: CGFloat, dark: Bool, squadronCount: Int = 1) {
            let match = SquadronChatMatch.resolve(.init(address: address), in: [composer])
            shot(id, into: dir, size: CGSize(width: width, height: 100)) {
                OverviewAppearanceBoundary(appearanceOverride: nil) {
                    HStack(spacing: 8) {
                        Text("Codex").composerChip()
                        Text("Workbench").composerChip()
                        if let match {
                            ComposerSquadronButton(match: match, count: squadronCount, open: {})
                        }
                        Image(systemName: "scope").composerChip().accessibilityLabel("Probes")
                        Spacer()
                    }
                    .padding(16)
                }
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
        composerShot("84e-squadron-composer-member-light", address: "codex@member", width: 720, dark: false)
        composerShot("84f-squadron-composer-coordinator-dark", address: "codex@coordinator", width: 720, dark: true)
        composerShot("84g-squadron-composer-host-narrow-dark", address: "codex@host", width: 540, dark: true)
        composerShot("84h-squadron-composer-unmatched-light", address: "codex@absent", width: 720, dark: false)
        composerShot("84i-squadron-composer-multiple-light", address: "codex@member", width: 720, dark: false, squadronCount: 2)
    }

    static func renderAll(into dir: String) {
#if DEBUG
        // COMMANDEM_SNAPSHOT_ONLY=chat-tab-captions: just the brand-plus-family
        // caption strips (Claude, Codex, Gemini, Antigravity, local), both looks.
        // COMMANDEM_SNAPSHOT_ONLY=chat-tab-search-others: the tab search list with
        // this project's tabs, the Other projects separator and grouped rows.
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "chat-tab-search-others" {
            setenv("COMMANDEM_SNAPSHOT_ONLY", "chat-tab-search", 1)
            renderChatTabSearchSamples(into: dir)
            return
        }
        // COMMANDEM_SNAPSHOT_ONLY=chat-tab-identity: the role and @name captions.
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "chat-tab-identity" {
            setenv("COMMANDEM_SNAPSHOT_ONLY", "chat-tabs-role-handle", 1)
            renderChatTabSearchSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "chat-tab-captions" {
            setenv("COMMANDEM_SNAPSHOT_ONLY", "chat-tabs-brand-family", 1)
            renderChatTabSearchSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "chat-message-info" {
            unsetenv("COMMANDEM_SNAPSHOT_ONLY")
            renderMessageInfoSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "bridge-squadrons" {
            // shot() reads the same variable as a name prefix; clear it so every squadron case renders.
            unsetenv("COMMANDEM_SNAPSHOT_ONLY")
            renderBridgeSquadronSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "bridge-staff" {
            unsetenv("COMMANDEM_SNAPSHOT_ONLY")
            renderBridgeStaffSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "admiral" {
            unsetenv("COMMANDEM_SNAPSHOT_ONLY")
            renderAdmiralSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "morning-brief" {
            unsetenv("COMMANDEM_SNAPSHOT_ONLY")
            renderMorningBriefSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "squadron-launch" {
            unsetenv("COMMANDEM_SNAPSHOT_ONLY")
            renderSquadronLaunchSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "bots" {
            unsetenv("COMMANDEM_SNAPSHOT_ONLY")
            renderBotsSamples(into: dir)
            renderChatTabSearchSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "dashboards" {
            unsetenv("COMMANDEM_SNAPSHOT_ONLY")
            renderDashboardSamples(into: dir)
            renderAdmiralSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "local-model-label" {
            renderLocalModelLabelSample(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "inferred-titles" {
            renderInferredSectionTitlesSample(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "yoursteps" {
            renderYourStepsSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "admiral-collapse" {
            renderAdmiralCollapseSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "attention" {
            renderAttentionFeedbackSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "chat-table-reflow" {
            renderChatTableReflowSample(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "inferred-chips" {
            renderInferredOptionChipsSample(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "stored-plan-review-current" {
            renderStoredPlanReviewCurrent(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "overview-live-needs" {
            renderOverviewLiveNeedsSample(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "filetree-menu" {
            renderFileTreeMenuSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "ultracode-chip" {
            renderUltracodeChipSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "review-action" {
            renderReviewActionSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "loadout-chip" {
            renderLoadoutChipSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "terminal-extras" {
            unsetenv("COMMANDEM_SNAPSHOT_ONLY")
            renderTerminalExtrasSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "plan-review-card" {
            renderPlanReviewCards(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "plan-dash" {
            renderPlanDashboardSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "missions-pane" {
            renderMissionsPaneSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "editor-lang" {
            renderEditorLanguageSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "37-media" {
            renderTranscriptMedia(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "wordmark" {
            renderWordmarkSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "design-pane" {
            renderDesignPaneSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "storage-settings" {
            renderStorageSettingsSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "approvals-expired" {
            renderApprovalsExpiredSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "setup-mode-choice" {
            renderAgentAutonomySamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "relaunch-failure" {
            renderRelaunchFailureSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "relaunch-dialog" {
            renderRelaunchDialogSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "probes" {
            renderProbesSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "relaunch-resume" {
            renderRelaunchResumeSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "reload-reopen-menu" {
            renderReloadReopenMenuSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "account-caption" {
            renderAccountCaptionSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "limit-settings" {
            renderLimitSettingsSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "commit-identity" {
            renderCommitIdentitySamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "cli-install" {
            renderCLIInstallSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "model-bulk" {
            renderModelBulkSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "carry-over" {
            renderCarryOverSamples(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "question-callout" {
            renderUserQuestionCallouts(into: dir)
            return
        }
        if ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"] == "chat-raw" {
            unsetenv("COMMANDEM_SNAPSHOT_ONLY")
            renderChatRawStreamSamples(into: dir)
            return
        }
        // The media fixture encodes video, which needs a free global dispatch
        // thread. Build it now: by the media sheet, earlier renders have left
        // all 80 such threads blocked (sampled 2026-11-24) and the full run hung.
        prepareTranscriptMediaFixture()
        renderChatRawStreamSamples(into: dir)
        renderUserQuestionCallouts(into: dir)
        renderWordmarkSamples(into: dir)
        renderDesignPaneSamples(into: dir)
        renderMissionsPaneSamples(into: dir)
        renderPlanDashboardSamples(into: dir)
        MissionEvidenceFixture.render(into: dir)
        renderLimitSettingsSamples(into: dir)
        renderCLIInstallSamples(into: dir)
        renderModelBulkSamples(into: dir)
        renderCarryOverSamples(into: dir)
        renderCommitIdentitySamples(into: dir)
#endif
        renderBadgeIconSamples(into: dir)
#if DEBUG
        renderNativeStatusSamples(into: dir)
#endif
#if DEBUG
        renderProviderHueSamples(into: dir)
        renderGuidedCreatedDestination(into: dir)
#endif
        renderComposerRedesignSamples(into: dir)
        renderComposerRowIconSamples(into: dir)
        renderComposerV2Samples(into: dir)
        renderComposerAccessSamples(into: dir)
        renderGeminiAccessMenuSample(into: dir)
        renderClaudeYOLOAccessMenuSample(into: dir)
        renderLegacyAccessMenuSample(into: dir)
        renderUnverifiedAutoAccessMenuSample(into: dir)
        renderComposerMetricClaritySamples(into: dir)
        renderComposerRefinementSamples(into: dir)
        renderPrivacyRefusalSamples(into: dir)
        renderModelLimitSamples(into: dir)
        renderResumeRefusalSamples(into: dir)
        renderSessionPickerChoiceSamples(into: dir)
        renderOptionsMultiComposerSample(into: dir)
        renderMentionSuggestionSamples(into: dir)
        renderShortChatOptionsSample(into: dir)
        renderOwnerRunSample(into: dir)
        renderLogOutcomeSamples(into: dir)
        renderLocalModelLabelSample(into: dir)
        renderInferredOptionChipsSample(into: dir)
        renderInferredSectionTitlesSample(into: dir)
        renderChatTableReflowSample(into: dir)
        renderYourStepsSamples(into: dir)
        renderFileTreeMenuSamples(into: dir)
        renderAttentionFeedbackSamples(into: dir)
        renderUserBubbleCodeSample(into: dir)
        renderOperatorNoteCards(into: dir)
        renderChatLookCohort(into: dir)
        renderProfileFooterSamples(into: dir)
        renderTranscriptMedia(into: dir)
        renderMascotPersonaSamples(into: dir)
        renderChatRestartDividerSamples(into: dir)
        renderChatTabPersonaSamples(into: dir)
        renderChatTabPersonaGeminiSamples(into: dir)
        renderChatTabPersonaSwapByMessageSamples(into: dir)
        renderCoreStageButtonsMock(into: dir)
        renderOperationPlanSample(into: dir)
        renderLaunchCardSamples(into: dir)
        renderNextWaitingLine(into: dir)
        renderAgentInstallSamples(into: dir)
        renderAgentPickerSamples(into: dir)
        renderProjectOverviewSamples(into: dir)
        renderNeedsYouConsistencySamples(into: dir)
        renderScopedNeedsYouSamples(into: dir)
        // Tray-icon sanity: render every mascot expression at the real menu-bar
        // point size on a bar-like strip, so a size/zoom change is eyeballable.
        renderTrayStrip(into: dir)
        renderTrayLayers(into: dir)
        let m = fixtureModel()
        let saved = ProjectSavedView(name: "Build + review", primary: .init(project: "Data Pipeline", tab: ProjectDetailView.Tab.chat.rawValue,
            chat: .init(agent: "codex", account: "work", model: "gpt-6.1-sol", effort: "high", mode: "plan")),
            secondary: .init(project: "Data Pipeline", tab: ProjectDetailView.Tab.chat.rawValue,
                chat: .init(agent: "claude", account: "default", model: "opus", effort: "high", mode: "default")),
            vertical: false, fraction: 0.55, followsSelection: true)
        renderSavedViewPanel(saved, into: dir)
        renderEditWorkspaceSheet(into: dir)
        renderPaneMaximizeSamples(into: dir)
        let attn = m.attentionProjects.first
            ?? m.projects.first ?? CommandemProject(
                name: "Demo", workingDir: "/tmp/demo", isPeriodic: true,
                checkOK: true, checkResults: nil, error: nil, runningPID: nil,
                lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
                vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
        let trace = { (name: String) in
            FileHandle.standardError.write(
                Data("commandem-snapshot: rendering \(name)\n".utf8))
        }

        trace("00k-quick-actions-menu")
        shot("00k-quick-actions-menu", into: dir, size: CGSize(width: 380, height: 420)) {
            QuickActionsBrowsingView(
                payload: QuickActionsPayload(
                    project: "Data Pipeline",
                    frequent: QuickActionsSection(status: "ok", reason: nil, items: [
                        QuickFrequentItem(text: "run the full test suite before committing", reason: "asked 4 times", score: 0.9),
                        QuickFrequentItem(text: "explain why the parser is slow", reason: "recent", score: 0.6),
                    ]),
                    saved: QuickActionsSection(status: "ok", reason: nil, items: [
                        QuickSavedItem(name: "review-diff", title: "Review Uncommitted Changes",
                                       description: "Review the uncommitted changes for correctness, risk, and missing tests.",
                                       builtin: true, needsInput: false),
                        QuickSavedItem(name: "ask-about", title: nil, description: "Ask a focused question about {{input}}.",
                                       builtin: false, needsInput: true),
                    ]),
                    scripts: QuickActionsSection(status: "ok", reason: nil, items: [
                        QuickScriptItem(id: "check", name: "check", kind: "manifest",
                                        command: "go test ./...", description: "Run this project's check_command.", outward: false),
                        QuickScriptItem(id: "deploy", name: "deploy", kind: "manifest",
                                        command: "./deploy.sh", description: "Run this project's deploy_command (outward-facing; needs --yes).", outward: true),
                    ]),
                    context: QuickActionsSection(status: "ok", reason: nil, items: [
                        QuickContextItem(key: "diff", label: "Uncommitted diff", preview: "+ added a retry\n- removed a stale comment", bytes: 412, truncated: false),
                        QuickContextItem(key: "failing_checks", label: "Failing checks", preview: "build: compile error", bytes: 21, truncated: false),
                    ])),
                isLoading: false, loadError: nil, canSaveDraft: true)
                .frame(width: 340)
                .padding(12)
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
        }

        // Quick Actions states added with the cached-first open: stale rows
        // with a quiet note and a failed-refresh line, a Pinned section
        // (including an unavailable pin), and the empty-cache Loading state.
        func quickFixture(pinned: [QuickPinnedItem]?, cache: String?) -> QuickActionsPayload {
            QuickActionsPayload(
                project: "Data Pipeline",
                frequent: QuickActionsSection(status: "ok", reason: nil, items: [
                    QuickFrequentItem(text: "run the full test suite before committing", reason: "asked 4 times", score: 0.9,
                                      wireID: "freq:3fa9c1d20b7e", pinned: true),
                    QuickFrequentItem(text: "explain why the parser is slow", reason: "recent", score: 0.6,
                                      wireID: "freq:a1b2c3d4e5f6", pinned: false),
                ]),
                saved: QuickActionsSection(status: "ok", reason: nil, items: [
                    QuickSavedItem(name: "review-diff", title: "Review Uncommitted Changes",
                                   description: "Review the uncommitted changes.", builtin: true, needsInput: false,
                                   wireID: "saved:review-diff", pinned: false),
                ]),
                scripts: QuickActionsSection(status: "ok", reason: nil, items: [
                    QuickScriptItem(id: "check", name: "check", kind: "manifest", command: "go test ./...",
                                    description: "Run this project's check_command.", outward: false, pinned: false),
                ]),
                context: QuickActionsSection(status: "ok", reason: nil, items: []),
                cache: cache, stale: cache == "cached" ? true : nil,
                pinned: pinned.map { QuickActionsSection(status: "ok", reason: nil, items: $0) })
        }
        let fixturePins = [
            QuickPinnedItem(id: "freq:3fa9c1d20b7e", section: "frequent",
                            title: "run the full test suite before committing", text: "run the full test suite before committing"),
            QuickPinnedItem(id: "saved:old-template", section: "saved", title: "old-template",
                            available: false, reason: "target no longer exists"),
        ]
        trace("00k2-quick-actions-stale")
        shot("00k2-quick-actions-stale", into: dir, size: CGSize(width: 380, height: 430)) {
            QuickActionsBrowsingView(
                payload: { var p = quickFixture(pinned: fixturePins, cache: "cached")
                    p.ageSeconds = 184; p.headChanged = true
                    p.pinned?.recovered = true; p.pinned?.reason = "pin file was corrupt"
                    return p }(),
                isLoading: false, loadError: nil, canSaveDraft: false,
                staleLabel: "Updated 3m ago", note: "Couldn't refresh. Showing earlier results.")
                .frame(width: 340).padding(12)
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
        }
        trace("00k3-quick-actions-loading")
        shot("00k3-quick-actions-loading", into: dir, size: CGSize(width: 380, height: 200)) {
            var empty = quickFixture(pinned: [fixturePins[0]], cache: "empty")
            empty.frequent = QuickActionsSection(status: "unavailable", reason: "no cache yet", items: [])
            return QuickActionsBrowsingView(
                payload: empty, isLoading: true, loadError: nil, canSaveDraft: false, showsLoading: true)
                .frame(width: 340).padding(12)
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
        }

        trace("00c-tray-notification-dot")
        shot("00c-tray-notification-dot", into: dir, size: CGSize(width: 150, height: 54)) {
            HStack(spacing: 22) {
                MenuBarMascotIcon(mood: .quiet, pointSize: 14, notificationCount: 3)
                MenuBarMascotIcon(mood: .working, pointSize: 18, notificationCount: 3)
                MenuBarMascotIcon(mood: .attention(3), pointSize: 22, notificationCount: 3)
            }
            .padding()
            .background(Color(nsColor: NSColor(white: 0.16, alpha: 1)))
        }

        trace("00d-thinking-updates")
        shot("00d-thinking-updates", into: dir, size: CGSize(width: 520, height: 220)) {
            VStack(alignment: .leading, spacing: Space.md) {
                Text("Live progress")
                    .font(.headline)
                ChatThinkingIndicator(
                    text: "**Inspecting the parser**\n\n**Designing the guarded fix**\n\n**Running focused verification**",
                    provider: "codex"
                )
            }
            .environment(\.chatAgentName, "Codex")
            .padding(Space.lg)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
        }

        trace("00f-suggestion-rating")
        shot("00f-suggestion-rating", into: dir, size: CGSize(width: 560, height: 64)) {
            ChatSuggestionRatingBar(onRate: { _ in }, onDismiss: {})
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
        }

        trace("00h-matrix-bridge-feedback")
        shot("00h-matrix-bridge-feedback", into: dir, size: CGSize(width: 600, height: 110)) {
            MatrixBridgeFeedbackBar(
                prompt: .init(
                    receipt: .init(
                        schemaVersion: 1, transitionID: "transition:fixture",
                        manifestID: "manifest:fixture", ownerID: "owner:fixture",
                        sessionID: "session:fixture", turnID: "turn:fixture", turnSequence: 1),
                    commandemPath: nil, error: "Could not save this rating. Try again."),
                onRate: { _ in }, onDismiss: {})
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
        }

        trace("00i-demotion-countdown")
        shot("00i-demotion-countdown", into: dir, size: CGSize(width: 560, height: 70)) {
            DemotionCountdownBanner(
                pending: .init(tier: "simple", tierLabel: "simple request",
                               workerLabel: "Sonnet", superLabel: "Opus", countdownSeconds: 8),
                onKeepSuper: {}, onSendNow: {}, onExpire: {}, onCancel: {})
                .padding(Space.sm)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
        }

        // Owner report (2026-10-26): the interruption notice and a generic
        // notice stacked on top of each other above the composer. This is
        // the exact scenario the one-row consolidation fixes -- the row
        // shows only the highest-priority item (Continue, actionable),
        // collapses the rest behind "+1 more", and offers one Dismiss all.
        trace("00j-chat-notice-row-collapsed")
        shot("00j-chat-notice-row-collapsed", into: dir, size: CGSize(width: 560, height: 60)) {
            ChatNoticeRow(items: [
                ChatNoticeItem(id: "demo-interrupted", kind: .interrupted,
                    title: "A previous chat may have been interrupted",
                    primaryActionTitle: "Continue", hasDetails: true, hasAvailableDetailAction: true),
                ChatNoticeItem(id: "demo-generic", kind: .information,
                    title: "Chat notice: resumed transcript was truncated", hasDetails: true),
            ], owner: "snapshot-owner", onPrimaryAction: { _, _ in },
               details: { _, _ in EmptyView() })
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(Space.sm)
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
        }

        for (name, width, height, expanded, saving) in [
            ("00p-matrix-feedback-narrow", 320.0, 160.0, false, false),
            ("00q-matrix-feedback-guide", 600.0, 270.0, true, true),
        ] {
            trace(name)
            shot(name, into: dir, size: CGSize(width: width, height: height)) {
                MatrixBridgeFeedbackBar(
                    prompt: .init(
                        receipt: .init(
                            schemaVersion: 1, transitionID: "transition:fixture",
                            manifestID: "manifest:fixture", ownerID: "owner:fixture",
                            sessionID: "session:fixture", turnID: "turn:fixture", turnSequence: 1),
                        commandemPath: nil, submitting: saving,
                        error: saving ? nil : "Could not save this rating. Try again."),
                    onRate: { _ in }, onDismiss: {}, guideInitiallyExpanded: expanded)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
                    .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            }
        }

        if let planningSync = planningSyncFixture() {
            trace("00e-planning-sync")
            shot("00e-planning-sync", into: dir, size: CGSize(width: 720, height: 720)) {
                PlanningSyncPanel(snapshot: planningSync)
            }
            if let preview = planningSync.previews.first {
                shot("00m-planning-preview", into: dir, size: CGSize(width: 700, height: 840)) {
                    PlanningPreviewReview(selection: .init(preview: preview, authored: nil))
                }
                if let draft = planningAuthoredPreviewFixture(preview) {
                    shot("00n-planning-preview-blocked", into: dir, size: CGSize(width: 700, height: 840)) {
                        PlanningPreviewReview(selection: draft)
                    }
                }
            }
        }

        if let collaborationSync = collaborationSyncFixture() {
            trace("00g-collaboration-adapters")
            shot("00g-collaboration-adapters", into: dir, size: CGSize(width: 760, height: 760)) {
                CollaborationAdaptersPanel(snapshot: collaborationSync)
            }
            shot("00r-adapter-browser", into: dir, size: CGSize(width: 740, height: 760)) {
                ScrollView {
                    CollaborationCatalogBrowser(adapters: collaborationSync.productAdapters,
                        query: "watchers", resource: .notes, localOnly: true)
                        .padding(16)
                }
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            }
            shot("00s-adapter-browser-no-match", into: dir, size: CGSize(width: 740, height: 360)) {
                CollaborationCatalogBrowser(adapters: collaborationSync.productAdapters,
                    query: "not a catalog match", resource: .comments)
                    .padding(16)
                    .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            }
        }
        for (name, legacy, width, height) in [
            ("00aa-health-current", false, 760.0, 960.0),
            ("00aa-health-legacy", true, 620.0, 520.0),
            ("00aa-health-narrow", false, 360.0, 560.0),
        ] {
            if let catalog = collaborationHealthFixture(legacy: legacy) {
                let document = CollaborationHealthEvidence.document(catalog.health)
                shot(name, into: dir, size: CGSize(width: width, height: height)) {
                    if name == "00aa-health-current" {
                        CollaborationAdaptersPanel(snapshot: catalog)
                    } else {
                        ScrollView {
                            CollaborationHealthEvidenceView(document: document).padding(16)
                        }
                        .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                    }
                }
                // Paired text comes from the same bounded document used by
                // the live panel, not a separately composed expected string.
                try? document.string.write(toFile: "\(dir)/\(name).txt",
                                           atomically: true, encoding: .utf8)
            }
        }
        for (name, mode, query, width, height) in [
            ("00y-file-mode-browser", "declared", "", 740.0, 900.0),
            ("00y-file-mode-search", "declared", "Obsidian", 620.0, 820.0),
            ("00y-file-mode-narrow", "declared", "Obsidian", 400.0, 900.0),
            ("00y-file-mode-unavailable", "unavailable", "", 680.0, 620.0),
        ] {
            if let catalog = collaborationSyncFixture(fileModeCatalog: mode) {
                shot(name, into: dir, size: CGSize(width: width, height: height)) {
                    ScrollView {
                        CollaborationCatalogBrowser(adapters: catalog.productAdapters, query: query)
                            .padding(16)
                    }
                    .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                }
            }
        }
        if let catalog = collaborationSyncFixture(fileModeCatalog: "declared"),
           let adapter = catalog.productAdapters.first {
            // Inspect lower mode limits at narrow width without attributing
            // this detail-only capture to a complete assembled panel.
            shot("00y-file-mode-detail-narrow", into: dir, size: CGSize(width: 400, height: 900)) {
                ScrollView {
                    DecoratedDocInlineView(text: CollaborationCatalogBrowserContent.detail(adapter),
                                           onLink: { _ in true })
                        .padding(16)
                }
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            }
        }
        for (name, connected, loading, error) in [
            ("00t-adapter-catalog-retry", true, false, "The local catalog could not be read. No delivery was attempted." as String?),
            ("00u-adapter-catalog-disconnected", false, false, nil),
            ("00v-adapter-catalog-loading", true, true, nil),
        ] {
            shot(name, into: dir, size: CGSize(width: 680, height: 420)) {
                CollaborationCatalogReadStatusView(connected: connected,
                    loading: loading, error: error, retry: {})
            }
        }
        let inboxRoot = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        if let data = try? Data(contentsOf: inboxRoot.appendingPathComponent("testdata/collaboration-recovery-inbox-v1.json")),
           var object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
           let original = object["recovery_inbox"] as? [String: Any] {
            for mode in ["retry", "conflict", "empty"] {
                var payload = original
                if mode != "retry" { payload["retries"] = [] as [String] }
                if mode != "conflict" { payload["conflicts"] = [] as [String] }
                object["recovery_inbox"] = payload
                if let bytes = try? JSONSerialization.data(withJSONObject: object),
                   let inbox = try? CollaborationRecoveryInboxEnvelope.decode(bytes).recoveryInbox {
                    shot("00j-recovery-inbox-\(mode)", into: dir, size: CGSize(width: 660, height: 740)) {
                        CollaborationRecoveryInboxContent(inbox: inbox, connected: true,
                            loading: false, error: nil, reload: {}, close: {},
                            previewRetries: mode == "retry" ? {} : nil)
                    }
                }
            }
        }
        shot("00j-recovery-inbox-unavailable", into: dir, size: CGSize(width: 660, height: 740)) {
            CollaborationRecoveryInboxContent(inbox: nil, connected: true, loading: false,
                error: CollaborationRecoveryInboxModel.readFailure, reload: {}, close: {})
        }
        if let inboxData = try? Data(contentsOf: inboxRoot.appendingPathComponent("testdata/collaboration-recovery-inbox-v1.json")),
           let inbox = try? CollaborationRecoveryInboxEnvelope.decode(inboxData).recoveryInbox,
           let request = try? CollaborationRecoveryRetryPreviewRequest(inbox: inbox),
           let data = try? Data(contentsOf: inboxRoot.appendingPathComponent("testdata/collaboration-recovery-retry-preview-v1.json")),
           let preview = try? CollaborationRecoveryRetryPreviewEnvelope.decode(data, expected: request).preview {
            shot("00j-retry-batch-preview", into: dir, size: CGSize(width: 660, height: 740)) {
                CollaborationRecoveryRetryPreviewContent(preview: preview, working: false,
                    error: nil, canReload: true, reload: {}, close: {}, review: { _ in })
            }
            shot("00j-original-review-refused", into: dir, size: CGSize(width: 660, height: 740)) {
                CollaborationRecoveryRetryPreviewContent(preview: preview, working: false,
                    error: nil, canReload: true, reload: {}, close: {}, review: { _ in },
                    reviewError: CollaborationDeliveryRetryModel.capturedReviewFailure)
            }
        }
        shot("00j-retry-batch-unavailable", into: dir, size: CGSize(width: 660, height: 740)) {
            CollaborationRecoveryRetryPreviewContent(preview: nil, working: false,
                error: CollaborationRecoveryRetryPreviewModel.readFailure, canReload: true,
                reload: {}, close: {})
        }
        if let recovery = collaborationSyncFixture(withRecovery: true) {
            shot("00j-collaboration-recovery", into: dir, size: CGSize(width: 650, height: 620)) {
                CollaborationRecoveryPanel(presentation: .init(snapshot: recovery))
                    .padding(16)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                    .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            }
        }
        for mode in ["complete", "legacy", "orphan"] {
            if let recovery = collaborationSyncFixture(withRecovery: true, evidenceMode: mode),
               let operation = recovery.operations.first {
                shot("00w-delivery-evidence-\(mode)", into: dir, size: CGSize(width: 676, height: 696)) {
                    CollaborationOperationEvidenceSheet(evidence: .init(operation: operation,
                        bindings: recovery.bindings), close: {})
                        .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                }
            }
        }
        if let setup = destinationSetupFixture() {
            let draft = CollaborationDestinationSetupDraft(bindingID: "markdown:setup-fixture",
                account: "local-folder", profile: "Default", projectID: "fixture-project",
                directory: "/private/tmp", acknowledged: true)
            let created = try? JSONDecoder().decode(CollaborationDestinationSetupResult.self,
                from: Data(#"{"schema_version":1,"binding_id":"markdown:setup-fixture","review_digest":"fixture-only","created":true}"#.utf8))
            let replay = try? JSONDecoder().decode(CollaborationDestinationSetupResult.self,
                from: Data(#"{"schema_version":1,"binding_id":"markdown:setup-fixture","review_digest":"fixture-only","created":false}"#.utf8))
            for (name, privacy, reviewed, result, error) in [
                ("00z-destination-setup-form", "standard", nil as CollaborationDestinationSetupPlan?, nil as CollaborationDestinationSetupResult?, nil as String?),
                ("00z-destination-setup-incognito", "incognito", nil, nil, nil),
                ("00z-destination-setup-review", "standard", setup, nil, nil),
                ("00z-destination-setup-refusal", "standard", setup, nil, "Destination save was not confirmed. Refresh the destination inventory before reviewing again."),
                ("00z-destination-setup-created", "standard", nil, created, nil),
                ("00z-destination-setup-replay", "standard", nil, replay, nil),
            ] {
                shot(name, into: dir, size: CGSize(width: 660, height: 700)) {
                    CollaborationDestinationSetupContent(draft: .constant(draft), privacyMode: privacy,
                        plan: reviewed, result: result, working: false, error: error,
                        chooseDirectory: {}, close: {}, back: {}, preview: {}, apply: {})
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                }
            }
        }
        for (name, choices) in [
            ("00z-destination-choices-populated", CollaborationDestinationReferenceChoices(
                projectNames: ["fixture-project", "release-checklist"], profileReferences: ["Default", "Release"])),
            ("00z-destination-choices-unavailable", CollaborationDestinationReferenceChoices()),
            ("00z-destination-choices-custom", CollaborationDestinationReferenceChoices(
                projectNames: [], profileReferences: [])),
        ] {
            let draft = CollaborationDestinationSetupDraft(bindingID: "markdown:setup-fixture",
                account: "local-folder", profile: "Default", projectID: "fixture-project",
                directory: "/fixture/existing-directory", acknowledged: false)
            shot(name, into: dir, size: CGSize(width: 660, height: 700)) {
                CollaborationDestinationSetupContent(draft: .constant(draft), privacyMode: "standard",
                    plan: nil, result: nil, working: false, error: nil, referenceChoices: choices,
                    chooseDirectory: {}, close: {}, back: {}, preview: {}, apply: {})
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            }
        }
        if let removal = destinationRemovalFixture(), let denied = destinationRemovalFixture(used: true) {
            let receipt = "{\"schema_version\":1,\"action\":\"apply\",\"binding_removal\":{\"schema_version\":1,\"binding_id\":\"fixture-destination\",\"review_digest\":\"" + removal.id + "\",\"removed\":true}}"
            let result = try? CollaborationDestinationRemovalResult(response: receipt, plan: removal)
            for (name, plan, confirmed, unconfirmed, error) in [
                ("00z-destination-removal-selection", nil as CollaborationDestinationRemovalPlan?, nil as CollaborationDestinationRemovalResult?, false, nil as String?),
                ("00z-destination-removal-review", removal, nil, false, nil),
                ("00z-destination-removal-denied", denied, nil, false, nil),
                ("00z-destination-removal-unconfirmed", nil, nil, true, "Configuration removal was not confirmed. Close this review and refresh the destination inventory before trying again."),
                ("00z-destination-removal-confirmed", nil, result, false, nil),
            ] {
                shot(name, into: dir, size: CGSize(width: 660, height: 700)) {
                    CollaborationDestinationRemovalContent(request: removal.submittedRequest,
                        plan: plan, result: confirmed, working: false, error: error,
                        unconfirmed: unconfirmed, acknowledged: .constant(false),
                        close: {}, preview: {}, apply: {})
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                }
            }
        }
        // Value-only fixtures of the actual saved Comment content. Capture its
        // canonical 700 x 640 sheet, not a cropped responsive or scroll witness.
        // No model, CLI, saved configuration, or mutable privacy state is used.
        let savedCommentChoice = SavedCommentDeliveryChoice(
            bindingID: "markdown:fixture-saved-comment", contractDigest: String(repeating: "1", count: 64),
            project: "fixture-project", provider: "local_markdown", account: "local-folder",
            profile: "Release", directory: "/fixture/existing-directory")
        let savedCommentSource = "Review the release checklist.\nKeep the current saved destination and complete Source metadata."
        let savedCommentReview = """
        Saved destination: markdown:fixture-saved-comment
        Project: fixture-project · account: local-folder · Profile: Release
        Folder: /fixture/existing-directory
        Selector: fixture-comment @ fixture-revision
        Privacy: standard · acknowledgement: true · private sync: false
        Capture proof: fixture-capture · state proof: fixture-state
        Contract proof: fixture-contract · inspection proof: fixture-inspection
        Projection proof: fixture-projection · privacy review proof: fixture-privacy
        Delivery approval proof: \(String(repeating: "2", count: 64))
        Source metadata: local-native · project visibility · fixture-project
        Saved configuration: local_markdown · push-only · comments · all
        Review is a captured snapshot, not proof of later native currentness.
        """
        let savedCommentStates: [(name: String, reviewed: Bool, allowed: Bool,
                                  unconfirmed: Bool, result: String?, error: String?)] = [
            ("00z-saved-comment-selection", false, false, false, nil, nil),
            ("00z-saved-comment-allowed", true, true, false, nil, nil),
            ("00z-saved-comment-denied", true, false, false, nil,
             "Outbound review denied delivery. Nothing has been sent."),
            ("00z-saved-comment-unconfirmed", true, true, true, nil,
             "Delivery confirmation was not received. The exact reviewed plan remains available for retry."),
            ("00z-saved-comment-confirmed", true, true, false,
             "Operation: fixture-operation\nRemote Comment: fixture-remote-comment\nRemote revision: fixture-remote-revision", nil),
        ]
        for state in savedCommentStates {
            trace(state.name)
            shot(state.name, into: dir, size: CGSize(width: 700, height: 640)) {
                SavedCommentDeliveryContent(selectionLabel: "fixture-project · home",
                    commentID: "fixture-comment", revision: "fixture-revision",
                    choices: [savedCommentChoice],
                    selectedChoiceID: state.reviewed ? savedCommentChoice.id : nil,
                    sourceBody: state.reviewed ? savedCommentSource : nil,
                    reviewText: state.reviewed ? savedCommentReview : nil,
                    deliveryDigest: state.reviewed ? String(repeating: "2", count: 64) : nil,
                    allowed: state.allowed, reviewActive: state.reviewed,
                    resultText: state.result, privacyMode: "standard",
                    acknowledged: .constant(state.reviewed), privateSyncEnabled: .constant(false),
                    working: false, phase: .idle, error: state.error,
                    unconfirmed: state.unconfirmed, reload: {}, select: { _ in },
                    preview: {}, apply: {}, close: {})
                    .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            }
        }
        for mode in ["complete", "unknown", "ambiguous", "removable"] {
            if let destinations = collaborationDestinationsFixture(mode: mode) {
                let inventory = CollaborationSavedDestinations(bindings: destinations.bindings)
                var firstLink: URL?
                inventory.text.enumerateAttribute(.link, in: NSRange(location: 0, length: inventory.text.length)) { value, _, _ in
                    if firstLink == nil { firstLink = value as? URL }
                }
                if let firstLink, let inspection = inventory.inspect(firstLink) {
                    shot("00x-saved-destination-\(mode)", into: dir, size: CGSize(width: 676, height: 616)) {
                        CollaborationSavedDestinationSheet(inspection: inspection,
                            commandemPath: mode == "removable" ? "/fixture/commandem" : "", close: {})
                            .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                    }
                }
                if mode == "complete" {
                    shot("00x-saved-destinations-panel", into: dir, size: CGSize(width: 760, height: 760)) {
                        CollaborationAdaptersPanel(snapshot: destinations)
                    }
                }
            }
        }

        if let plan = try? CollaborationNoteResolutionPlan(response: #"{"schema_version":1,"action":"preview","note_resolution_plan":{"schema_version":1,"request":{"schema_version":1,"conflict_id":"conflict:fixture","choice":"use_remote"},"digest":"0000000000000000000000000000000000000000000000000000000000000000","binding_id":"binding:release-checklist","evidence_digest":"1111111111111111111111111111111111111111111111111111111111111111","document_id":"note:release-checklist","local_revision":"local:2","remote_revision":"remote:2","local_text":"Release checklist\nKeep provider capabilities explicit.\nRun offline checks before installation.","remote_text":"Release checklist\nKeep provider capabilities explicit.\nPreserve both branches when resolving edits.","display_truncated":false,"effect":"Local only. Preserve both branches and all prior revisions; no provider write or audience change."}}"#) {
            shot("00k-note-conflict-review", into: dir, size: CGSize(width: 620, height: 560)) {
                CollaborationNoteResolutionSheet(plan: plan, working: false,
                    error: "A stale choice is refused. Review again if this Note changes.", close: {}, apply: {})
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                    .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            }
        }

        if let retryPlan = try? CollaborationDeliveryRetryPlan(response: """
            {"schema_version":1,"action":"preview","delivery_retry_plan":{"schema_version":1,"request":{"schema_version":1,"operation_id":"operation:release-note"},"binding_id":"folder:release","account":"local-folder","profile":"Release","destination":"/fixture/Release notes","visibility":"project","original_privacy_mode":"standard","source_id":"comment:checklist","source_revision":"revision:2","operation":"create","state":"retry","attempts":1,"not_before":"2026-10-03T12:05:00Z","preview_digest":"sha256:\(String(repeating: "1", count: 64))","review_digest":"sha256:\(String(repeating: "2", count: 64))","text":"body\\tbody\\tCheck the local receipt before marking delivery complete.\\nvisibility\\tvisibility\\tproject","display_truncated":false,"effect":"Deliver the original approved revision to the original Local Markdown folder. Later local edits are not included. Preserve the operation and idempotency key; respect leases and retry deadlines. Folder replication outside Commandem is not certified.","digest":"\(String(repeating: "0", count: 64))"}}
            """) {
            shot("00l-delivery-retry-review", into: dir, size: CGSize(width: 620, height: 600)) {
                CollaborationDeliveryRetrySheet(plan: retryPlan, working: false,
                    error: "Delivery is not due before 12:05. No retry was started.", close: {}, apply: {})
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                    .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            }
        }

        // Control pane (tab raw value "Actions"): full project and bare project,
        // dark and light. Preview state skips every subprocess read.
        for dark in [true, false] {
            let tone = dark ? "dark" : "light"
            let fullState = ControlPaneState(
                hasManifest: true,
                manifest: ControlManifest(runCommand: "go run ./cmd/server", deployCommand: "./deploy.sh",
                                          checkCommand: "go test ./..."),
                check: ControlCheck(ok: false, failing: ["lint", "unit tests"],
                                    startedAt: Date().addingTimeInterval(-5400)),
                deploy: ControlDeploy(at: Date().addingTimeInterval(-86400 * 3), ok: true, version: "v0.4.2"),
                scripts: [QuickScriptItem(id: "script:lint", name: "lint", kind: "declared",
                                          command: "make lint", description: nil, outward: false),
                          QuickScriptItem(id: "script:seed", name: "seed data", kind: "declared",
                                          command: "make seed", description: nil, outward: false)])
            shot("01c-control-full-\(tone)", into: dir, size: CGSize(width: 760, height: 420)) {
                ActionsPaneView(project: "Data Pipeline", workingDir: "/tmp", agent: nil,
                                model: fixtureModel(), runningPID: 4242,
                                preview: fullState, previewAgentOpen: false)
                    .preferredColorScheme(dark ? .dark : .light)
            }
            var failedState = fullState
            failedState.failed = [.check, .deploy, .scripts]
            shot("01c-control-failed-\(tone)", into: dir, size: CGSize(width: 760, height: 420)) {
                ActionsPaneView(project: "Data Pipeline", workingDir: "/tmp", agent: nil,
                                model: fixtureModel(), runningPID: 4242,
                                preview: failedState, previewAgentOpen: false,
                                previewGate: .couldntCheck)
                    .preferredColorScheme(dark ? .dark : .light)
            }
            shot("01c-control-bare-\(tone)", into: dir, size: CGSize(width: 760, height: 300)) {
                ActionsPaneView(project: "Notes", workingDir: "/tmp", agent: nil,
                                model: fixtureModel(),
                                preview: ControlPaneState(hasManifest: false), previewAgentOpen: false)
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
        trace("01-overview")
        shot("01-overview", into: dir, size: CGSize(width: 720, height: 760)) {
            // previewRolePayload: fixtureModel()'s commandemPath is deliberately
            // nil ("dispatch inert"; see its own doc comment), which otherwise
            // leaves the embedded Command inlet's role caption stuck on
            // "Loading role bindings..." forever (CommandCenterRoleCaption's
            // reload no-ops on a nil path) -- a real, pre-existing defect in
            // this already-published legacy asset, found while investigating
            // the same "Loading..." text in the 01-command-center-current.png
            // regression (Mission 697). Same mechanism, same fixture, trivial
            // to also fix here.
            OverviewView(model: m, chatRegistry: ChatRegistry.shared,
                         onSelect: { _ in }, onAdd: {}, onPalette: {}, onUsage: {},
                         onHealth: {}, onMonitor: {}, onBoard: {},
                         previewRolePayload: RolesSettingsPayload.fixture)
        }
        renderHomeRedesign(into: dir)
        for (name, count, width) in [
            ("01r-review-counts", Optional(7), CGFloat(760)),
            ("01r-review-counts-narrow", Optional(7), CGFloat(390)),
            ("01r-review-counts-unavailable", Optional<Int>.none, CGFloat(390)),
            ("01r-review-counts-zero", Optional(0), CGFloat(760))
        ] {
            let counts = reviewQueueFixtureModel(count: count)
            shot(name, into: dir, size: CGSize(width: width, height: 760)) {
                ReviewQueueSnapshotFixture(model: counts)
            }
        }

        // The published gallery/shots/01-command-center-current.png (website
        // "Command Center" vocabulary; docs/website-screenshot-audit-2026-10-12.md
        // calls this "the same render as 01-overview ... published under the
        // site's Command Center vocabulary"). A dedicated, committed case,
        // replacing an uncommitted ad hoc capture (Mission 697, commit
        // 57f66f86) that rendered light with a perpetual "reconnecting..." /
        // "Loading role bindings..." state: that capture used a bare
        // CommandemModel with no real CLI and never marked itself connected
        // (see reviewQueueFixtureModel's and CommandCenterRoleCaption's own
        // doc comments for the exact mechanism), and -- per the bundle's own
        // disclosure in docs/website-media-bundle-20261019.json ("Offscreen
        // production component ... not a full installed application window")
        // -- was not rendered through this file's real NSWindow-hosted shot()
        // helper, so it had no ambient appearance to inherit and fell back to
        // SwiftUI's light default. .preferredColorScheme(.dark) here makes
        // this case's appearance explicit rather than dependent on the host
        // machine's system appearance (unlike 01-overview above).
        //
        // HEIGHT, measured not guessed (coordinator visual re-review, Mission
        // m-914cd4b5, 2026-10-21): at the prior 760pt frame this ScrollView
        // content (no fixture threads into the embedded HomeFleetFeed, so it
        // renders its REAL default widget stack) ran past the frame -- the
        // capture ended mid-way through the Fleet header row, showing "Fleet"
        // whole but its "Workspace..." button sliced off at the bottom edge.
        // A taller diagnostic render (1600pt) plus a row-by-row pixel scan
        // (every pixel in a row within 18 of the sampled corner background,
        // scripts/png_luminance.py's edge_clip_fraction check below) found a
        // genuine zero-content gap at y=795-807, right after the Fleet
        // section's own complete "No agents running..." line and before the
        // next widget's ("Committee audit") heading -- so 800 ends the
        // capture ON that whitespace, with the Fleet section shown in full
        // (header + button + its one-line empty state) and nothing beyond it
        // partially visible. Picking a height that happens to land in a
        // genuine inter-section gap, rather than guessing a round number, is
        // what makes this reproducible instead of fragile to a future layout
        // nudge; re-measure the same way if content above Fleet ever grows.
        trace("01-command-center-current")
        shot("01-command-center-current", into: dir, size: CGSize(width: 760, height: 800)) {
            ReviewQueueSnapshotFixture(model: reviewQueueFixtureModel(count: 7),
                                       previewRolePayload: RolesSettingsPayload.fixture)
                .preferredColorScheme(.dark)
        }
        // Same production picker view, deterministic local catalog; no CLI or
        // ThemeStore preview is invoked by this static layout-only snapshot.
        let pickerChoices = [
            ("midnight", "Commandem Midnight", "dark", "#7c9cff"),
            ("carbon", "Commandem Carbon", "dark", "#8ab4f8"),
            ("aurora", "Commandem Aurora", "dark", "#4dd5a7"),
            ("ember", "Commandem Ember", "dark", "#ff8a5b"),
            ("dusk", "Commandem Dusk", "dark", "#c792ea"),
            ("paper", "Commandem Paper", "light", "#356ae6"),
            ("glacier", "Commandem Glacier", "light", "#007c9e"),
            ("sandstone", "Commandem Sandstone", "light", "#b55d2a")
        ].map { ThemeStore.Choice(id: $0.0, name: $0.1, appearance: $0.2,
                                  accent: $0.3, source: "commandem:builtin") }
        let pickerSession = ThemePreviewSession(dependencies: .init(
            catalog: { .init(choices: pickerChoices, activeID: "") },
            palette: { _ in verificationTheme(light: false) },
            acquire: { UUID() }, owns: { _ in true }, preview: { _, _ in true },
            release: { _ in }, persist: { _, _ in }),
            initialCatalog: .init(choices: pickerChoices, activeID: ""))
        trace("26b-theme-picker")
        shot("26b-theme-picker", into: dir, size: CGSize(width: 468, height: 540)) {
            ThemePickerView(session: pickerSession, keep: {}, cancel: {}, previewChanged: {})
        }

        // Themed variant: light mode + a CB-vermilion accent, to verify the
        // app-wide theme modifiers (.preferredColorScheme / .tint) take effect.
        shot("18-theme-light-accent", into: dir, size: CGSize(width: 720, height: 760)) {
            OverviewView(model: m, chatRegistry: ChatRegistry.shared,
                         onSelect: { _ in }, onAdd: {}, onPalette: {}, onUsage: {},
                         onHealth: {}, onMonitor: {}, onBoard: {})
                .tint(Color(hex: "D55E00"))
                .preferredColorScheme(.light)
        }
        // Full-palette verification. Unlike 18 above, these inject the same
        // normalized shape produced by VS Code import, so base/surface/sidebar,
        // foreground, semantic status, and accent all participate together.
        let importedDark = verificationTheme(light: false)
        ThemeStore.verificationOverride = importedDark
        trace("18b-theme-import-dark")
        shot("18b-theme-import-dark", into: dir, size: CGSize(width: 860, height: 720)) {
            ProjectDetailView(project: attn, model: m, chat: CommandemChat(),
                              state: ProjectViewState(project: attn.name))
                .themedSurface(.base, fallback: Color.clear)
                .themedForeground()
                .tint(Color(hex: importedDark.accent))
                .preferredColorScheme(.dark)
        }
        trace("18d-theme-overview-dark")
        shot("18d-theme-overview-dark", into: dir, size: CGSize(width: 860, height: 760)) {
            OverviewView(model: m, chatRegistry: ChatRegistry.shared,
                         onSelect: { _ in }, onAdd: {}, onPalette: {}, onUsage: {},
                         onHealth: {}, onMonitor: {}, onBoard: {})
                .themedSurface(.base, fallback: Color.clear)
                .themedForeground()
                .tint(Color(hex: importedDark.accent))
                .preferredColorScheme(.dark)
        }
        let importedLight = verificationTheme(light: true)
        ThemeStore.verificationOverride = importedLight
        trace("18c-theme-import-light")
        shot("18c-theme-import-light", into: dir, size: CGSize(width: 860, height: 720)) {
            ProjectDetailView(project: attn, model: m, chat: CommandemChat(),
                              state: ProjectViewState(project: attn.name))
                .themedSurface(.base, fallback: Color.clear)
                .themedForeground()
                .tint(Color(hex: importedLight.accent))
                .preferredColorScheme(.light)
        }
        trace("18e-theme-overview-light")
        shot("18e-theme-overview-light", into: dir, size: CGSize(width: 860, height: 760)) {
            OverviewView(model: m, chatRegistry: ChatRegistry.shared,
                         onSelect: { _ in }, onAdd: {}, onPalette: {}, onUsage: {},
                         onHealth: {}, onMonitor: {}, onBoard: {})
                .themedSurface(.base, fallback: Color.clear)
                .themedForeground()
                .tint(Color(hex: importedLight.accent))
                .preferredColorScheme(.light)
        }
        ThemeStore.verificationOverride = nil
        // Shell tab: the mode toggle + the themed (processless under the
        // harness) SwiftTerm terminal frame. Confirms layout + no crash.
        shot("19-terminal", into: dir, size: CGSize(width: 720, height: 560)) {
            ShellTab(project: "API Server", workingDir: "/Users/dev/api-server", model: m)
        }
        // Terminal tabs share the chat tab strip; light and dark, plus the
        // empty pane shown when "start a terminal on open" is off.
        for (name, mode) in [("19a-terminal-tabs-light", "light"), ("19b-terminal-tabs-dark", "dark")] {
            let suite = "snapshot-terminal-\(UUID().uuidString)"
            let d = ScratchDefaults(suiteName: suite)!
            d.set(mode, forKey: ThemePrefs.modeKey)
            shot(name, into: dir, size: CGSize(width: 720, height: 420)) {
                TerminalTabView(project: "Terminal Preview \(mode)", workingDir: "/Users/dev/api-server",
                                commandemPath: nil, onQuickCommand: {}, previewShells: 2)
                    .defaultAppStorage(d)
                    .preferredColorScheme(mode == "dark" ? .dark : .light)
            }
            TerminalRegistry.shared.stopAll()
            d.removePersistentDomain(forName: suite)
        }
        shot("19c-terminal-start-off", into: dir, size: CGSize(width: 720, height: 300)) {
            TerminalTabView(project: "Terminal Preview off", workingDir: "/Users/dev/api-server",
                            commandemPath: "/nonexistent/commandem")
        }
        // Audit 2026-12-02: the empty pane with no commandem command says why Start is disabled.
        shot("19d-terminal-no-command", into: dir, size: CGSize(width: 720, height: 300)) {
            TerminalTabView(project: "Terminal Preview none", workingDir: "/Users/dev/api-server",
                            commandemPath: nil)
        }
        // Notes pane (mission 287): the per-project scratchpad. Renders the
        // composer bar + (empty-state under the harness, no CLI data) so a
        // layout regression is eyeballable.
        trace("26-notes")
        shot("26-notes", into: dir, size: CGSize(width: 640, height: 480)) {
            NotesPaneView(project: "API Server", model: m)
        }
        shot("26a-notes-save-failure", into: dir, size: CGSize(width: 640, height: 480)) {
            NotesPaneBody(project: "API Server",
                entries: [.init(ts: "2026-10-03T10:00:00Z", text: "Previously saved private note")],
                draft: .constant("Draft retained after the failed save"), busy: false, loaded: true,
                error: CommandemNotes.saveFailure, add: {}, clear: {}, refresh: {})
        }
        shot("26b-notes-load-failure", into: dir, size: CGSize(width: 640, height: 480)) {
            NotesPaneBody(project: "API Server", entries: [],
                draft: .constant("Draft kept while notes are unavailable"), busy: false, loaded: false,
                error: CommandemNotes.loadFailure, add: {}, clear: {}, refresh: {})
        }
        // BEGIN native Note reader value-only snapshot cases.
        // The synthetic wire values pass through production decoding. No reader
        // model, launcher, command, task, persistent privacy or store is involved.
        do {
            let fixtures = try nativeNoteReaderSnapshotFixtures()
            let cases: [(String, NativeNoteInventory?, NativeNoteCapture?, Bool,
                         NativeNoteReaderPhase, PrivacyMode, String?, Int, CGFloat)] = [
                ("26n-native-note-reader-loading", nil, nil, true, .inventory, .standard, nil, 0, 700),
                ("26n-native-note-reader-empty", fixtures.empty, nil, false, .idle, .standard, nil, 0, 700),
                ("26n-native-note-reader-error", nil, nil, false, .idle, .standard,
                    "Stored Notes could not be read. Refresh to try again.", 0, 700),
                ("26n-native-note-reader-incognito", nil, nil, false, .idle, .incognito, nil, 0, 700),
                ("26n-native-note-reader-tombstone", fixtures.inventory, fixtures.tombstone,
                    false, .idle, .standard, nil, 0, 700),
                ("26n-native-note-reader-captured", fixtures.inventory, fixtures.captured,
                    false, .idle, .standard, nil, 0, 700),
                ("26n-native-note-reader-long-first-narrow", fixtures.inventory, fixtures.long,
                    false, .idle, .standard, nil, 0, 400),
                ("26n-native-note-reader-long-final-narrow", fixtures.inventory, fixtures.long,
                    false, .idle, .standard, nil, fixtures.long.pages.count - 1, 400),
            ]
            for (name, inventory, capture, busy, phase, privacy, error, page, width) in cases {
                trace(name)
                shot(name, into: dir, size: CGSize(width: width, height: 620)) {
                    NativeNoteReaderContent(inventory: inventory,
                        selectedRowID: capture.map { Data($0.noteID.utf8) }, capture: capture,
                        busy: busy, phase: phase, privacyMode: privacy, error: error,
                        pageIndex: .constant(page), select: { _ in }, refresh: {}, close: {})
                }
            }
        } catch {
            FileHandle.standardError.write(Data(
                "commandem-snapshot: native Note reader fixture decoding failed; eight reader images were not rendered.\n".utf8))
        }
        // END native Note reader value-only snapshot cases.
        trace("27-links")
        shot("27-links", into: dir, size: CGSize(width: 640, height: 480)) {
            PinnedLinksPaneView(project: "API Server", model: m)
        }
        var privacyManifest = ManifestFields()
        privacyManifest.name = "Customer Intelligence"
        privacyManifest.working_dir = "/Users/dev/customer-intelligence"
        privacyManifest.agent = "codex"
        privacyManifest.budget_tokens_week = 2_500_000
        privacyManifest.privacy.classification = "confidential"
        privacyManifest.privacy.minimum_posture = "attested_no_training"
        privacyManifest.privacy.restricted_paths = ["private/**", "exports/customers.csv"]
        privacyManifest.privacy.categories = ["customer_data", "financial"]
        privacyManifest.privacy.sensitive_patterns = ["(?i)patient-[0-9]+"]
        trace("28-privacy-project-config")
        shot("28-privacy-project-config", into: dir, size: CGSize(width: 680, height: 1120)) {
            CommandemManifestForm(project: "Customer Intelligence", model: m,
                                  fixtureFields: privacyManifest)
        }
        // The composed CommandemWindowView (NavigationSplitView with
        // a sidebar + per-project detail) aborts under the
        // off-screen NSHostingView render in newer macOS SDKs --
        // something in NavigationSplitView's layout under a
        // borderless window assertion-fails. The composite is fully
        // covered by 01-overview + 03-detail + 07-sidebar
        // individually, so the composite shot is skipped rather
        // than the harness halting after one PNG. Revisit if the
        // SwiftUI / SDK behavior changes.
        shot("03-detail", into: dir, size: CGSize(width: 860, height: 720)) {
            ProjectDetailView(project: attn, model: m, chat: CommandemChat(),
                              state: ProjectViewState(project: attn.name),
                              previewLocalCommentCount: 3)
        }
        // Detail variants that EXERCISE the check-result header: all-passing
        // (the collapsed "N passing" badge in the header) and a failing one
        // (the red named-checks row above the tabs).
        if let allPass = m.projects.first(where: { $0.name == "Design System" }) {
            shot("03b-detail-checks-pass", into: dir, size: CGSize(width: 860, height: 720)) {
                ProjectDetailView(project: allPass, model: m, chat: CommandemChat(),
                                  state: ProjectViewState(project: allPass.name))
            }
        }
        if let failing = m.projects.first(where: { $0.name == "API Server" }) {
            shot("03c-detail-checks-fail", into: dir, size: CGSize(width: 860, height: 720)) {
                ProjectDetailView(project: failing, model: m, chat: CommandemChat(),
                                  state: ProjectViewState(project: failing.name))
            }
        }
        // Settings: rendered TALL so every section is visible in one PNG (verify
        // nothing is broken/missing), and at the in-window PANE height (verify it
        // fits its bounds + scrolls rather than clipping the lower sections --
        // the "can't access all preferences" bug the fixedSize removal fixes).
        let priorSettingsTab = UserDefaults.standard.string(forKey: "commandem.settingsTab")
        let priorFileDestination = UserDefaults.standard.string(forKey: FileLinkOpen.prefKey)
        let priorFileApplication = UserDefaults.standard.string(forKey: FileLinkOpen.applicationPathKey)
        let priorLinkFileDefaults = UserDefaults.standard.string(forKey: LinkOpen.extensionDefaultsKey)
        let priorLinkWebDefault = UserDefaults.standard.string(forKey: LinkOpen.webApplicationKey)
        // Every Settings mount has an explicit private manager, including tabs
        // that currently hide Input. No snapshot resolves the live owned file.
        var gestureFixtureRoot: URL?
        defer {
            if let gestureFixtureRoot { try? FileManager.default.removeItem(at: gestureFixtureRoot) }
        }
        let gestureFixtures: GestureSettingsSnapshotFixtures
        do {
            let canonicalPath = try FileManager.default.temporaryDirectory.withUnsafeFileSystemRepresentation { path in
                guard let path, let resolved = Darwin.realpath(path, nil) else {
                    throw CocoaError(.fileReadUnknown)
                }
                defer { free(resolved) }
                return String(cString: resolved)
            }
            let parent = URL(fileURLWithPath: canonicalPath, isDirectory: true)
            guard parent.path == canonicalPath else { throw CocoaError(.fileReadUnknown) }
            let root = parent.appendingPathComponent("commandem-gesture-settings-snapshot-\(UUID().uuidString)",
                                                     isDirectory: true)
            gestureFixtureRoot = root
            gestureFixtures = try makeGestureSettingsFixtures(at: root)
        } catch {
            // A failed private setup is observable through missing expected
            // PNGs; it never falls back to a manager using real support state.
            FileHandle.standardError.write(Data("gesture_settings_fixture_failed\n".utf8))
            return
        }
        HarnessPrefs.store.set("agents", forKey: "commandem.settingsTab")
        trace("26-settings-full")
        shot("26-settings-full", into: dir, size: CGSize(width: 640, height: 1400)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        trace("26-settings-pane")
        shot("26-settings-pane", into: dir, size: CGSize(width: 640, height: 560)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        HarnessPrefs.store.set("security", forKey: "commandem.settingsTab")
        trace("26a-settings-security")
        shot("26a-settings-security", into: dir, size: CGSize(width: 640, height: 900)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        // Input and System moved under the Advanced sidebar group; the sidebar
        // must show that group with Input selected.
        HarnessPrefs.store.set("keyboard", forKey: "commandem.settingsTab")
        trace("26a-settings-advanced-group")
        shot("26a-settings-advanced-group", into: dir, size: CGSize(width: 640, height: 720)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        // A system Menu cannot render off screen, so this lays out the real
        // AdvancedMenu.items as the overflow menu's tail (Advanced, then Guide
        // and Keyboard shortcuts). The live menu is the window-level check.
        trace("04c-overflow-menu-advanced")
        shot("04c-overflow-menu-advanced", into: dir, size: CGSize(width: 300, height: 360)) {
            OverflowMenuTailPreview()
        }
        trace("37-privacy-redesign")
        renderPrivacyRedesignSamples(into: dir)
        // Pin each reorganized owner: conversation behavior remains in Chat,
        // conversation visuals belong to Appearance, and companion geometry
        // belongs to Layout. These renders keep the categories from drifting
        // back together after the sidebar was grouped.
        HarnessPrefs.store.set("chat-defaults", forKey: "commandem.settingsTab")
        trace("26a-settings-chat")
        shot("26a-settings-chat", into: dir, size: CGSize(width: 640, height: 720)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        // The limit controls sit below the fold of the shorter render above.
        trace("26a-settings-chat-limits")
        shot("26a-settings-chat-limits", into: dir, size: CGSize(width: 640, height: 1300)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        let priorFallback = UserDefaults.standard.object(forKey: ChatTabFallbackPrefs.key)
        for mode in ChatTabFallbackPrefs.Mode.allCases {
            HarnessPrefs.store.set(mode.rawValue, forKey: ChatTabFallbackPrefs.key)
            shot("26a-settings-last-tab-\(mode.rawValue)", into: dir,
                 size: CGSize(width: 520, height: 180)) {
                Form { Section("Conversation behavior") { ChatTabFallbackSetting() } }
                    .formStyle(.grouped)
            }
        }
        if let priorFallback { HarnessPrefs.store.set(priorFallback, forKey: ChatTabFallbackPrefs.key) }
        else { HarnessPrefs.store.removeObject(forKey: ChatTabFallbackPrefs.key) }
        // The settings pane at its real in-window width (nav 190 + a 720 form):
        // no label wraps and no popup value truncates.
        for tab in ["agents", "chat", "appearance", "layout", "audio", "notifications", "system"] {
            HarnessPrefs.store.set(tab, forKey: "commandem.settingsTab")
            shot("26g-settings-wide-\(tab)", into: dir, size: CGSize(width: 920, height: 900)) {
                SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
            }
        }
        HarnessPrefs.store.set("appearance", forKey: "commandem.settingsTab")
        trace("26a-settings-appearance")
        shot("26a-settings-appearance", into: dir, size: CGSize(width: 640, height: 900)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        HarnessPrefs.store.set("layout", forKey: "commandem.settingsTab")
        HarnessPrefs.store.set(FileLinkOpen.Destination.pane.rawValue,
                                  forKey: FileLinkOpen.prefKey)
        trace("26a-settings-layout")
        shot("26a-settings-layout", into: dir, size: CGSize(width: 640, height: 900)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        HarnessPrefs.store.set(FileLinkOpen.Destination.application.rawValue,
                                  forKey: FileLinkOpen.prefKey)
        HarnessPrefs.store.set("/Applications/Visual Studio Code.app",
                                  forKey: FileLinkOpen.applicationPathKey)
        trace("26a-settings-layout-file-app")
        shot("26a-settings-layout-file-app", into: dir,
             size: CGSize(width: 640, height: 900)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        // Per-link "Always open with" defaults, listed and resettable beside the
        // global Open file links in control (LinkOpen). Seeded so the rows show.
        HarnessPrefs.store.set(FileLinkOpen.Destination.pane.rawValue, forKey: FileLinkOpen.prefKey)
        HarnessPrefs.store.set(#"{"csv":"app:/Applications/Numbers.app","md":"vscode"}"#,
                               forKey: LinkOpen.extensionDefaultsKey)
        HarnessPrefs.store.set("/Applications/Safari.app", forKey: LinkOpen.webApplicationKey)
        trace("26a-settings-layout-link-defaults")
        shot("26a-settings-layout-link-defaults", into: dir, size: CGSize(width: 640, height: 900)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        // Audio owns both sides of the spoken interaction loop: physical input
        // diagnosis and system-voice output. Pin its compact pane separately so
        // a future settings reorganization cannot silently hide either half.
        HarnessPrefs.store.set("audio", forKey: "commandem.settingsTab")
        // Synthetic value-state views, not a live macOS voice-list certificate.
        // Explicit read-only owners cannot enqueue a producer on mount/Refresh.
        let audioSnapshotSuite = "commandem-audio-catalog-snapshots-\(UUID().uuidString)"
        if let audioDefaults = ScratchDefaults(suiteName: audioSnapshotSuite) {
            let voice = SpeechVoiceValue(identifier: "fixture.catalog.voice",
                name: "Fixture voice", language: "en-US")
            let cases: [(String, SpeechVoiceCatalogState, String, CGFloat)] = [
                ("26b-settings-audio", .loaded([voice]), voice.identifier, 620),
                ("26b-settings-audio-loading", .loading(previous: nil), "fixture.saved.unchecked", 860),
                ("26b-settings-audio-verified-empty", .loaded([]), "", 860),
                ("26b-settings-audio-cached-refresh", .loading(previous: [voice]), voice.identifier, 860),
                ("26b-settings-audio-missing-saved-id", .loaded([voice]), "fixture.saved.missing", 860),
            ]
            audioDefaults.set("audio", forKey: "commandem.settingsTab")
            for (name, state, selectedID, height) in cases {
                audioDefaults.set(selectedID, forKey: SpeechPlaybackPrefs.voiceKey)
                let catalog = SpeechVoiceCatalog.readOnlySnapshot(state: state)
                trace(name)
                shot(name, into: dir, size: CGSize(width: 640, height: height)) {
                    SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral,
                        speechVoiceCatalog: catalog)
                        .defaultAppStorage(audioDefaults)
                }
            }
            audioDefaults.removePersistentDomain(forName: audioSnapshotSuite)
        } else {
            FileHandle.standardError.write(Data(
                "commandem-snapshot: private Audio defaults unavailable; five required Audio images were not rendered.\n".utf8))
        }
        // Notification delivery is a first-class settings destination rather
        // than a submenu hidden under Chat or System. The tall render verifies
        // every type remains reachable and the compact render catches clipping.
        HarnessPrefs.store.set("notifications", forKey: "commandem.settingsTab")
        trace("26b-settings-notifications")
        shot("26b-settings-notifications", into: dir, size: CGSize(width: 640, height: 1100)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        shot("26b-settings-notifications-pane", into: dir,
             size: CGSize(width: 640, height: 620)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        HarnessPrefs.store.set("work-modes", forKey: "commandem.settingsTab")
        trace("26c-settings-missions")
        shot("26c-settings-missions", into: dir, size: CGSize(width: 640, height: 560)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        // Mobile pairing is a first-class Settings destination. Pin both its
        // sidebar placement and the full QR/device-management surface.
        HarnessPrefs.store.set("mobile", forKey: "commandem.settingsTab")
        trace("26d-settings-mobile")
        shot("26d-settings-mobile", into: dir, size: CGSize(width: 640, height: 620)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.neutral)
        }
        HarnessPrefs.store.set("keyboard", forKey: "commandem.settingsTab")
        trace("26e-settings-input")
        // Tall enough to include "Gesture feedback" and "Mouse buttons &
        // trackpad" (added between Mouse gestures and Gesture binding
        // files) without clipping the binding-files rows below them.
        shot("26e-settings-input", into: dir, size: CGSize(width: 640, height: 1750)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.editable)
        }
        trace("26e-settings-input-narrow")
        shot("26e-settings-input-narrow", into: dir, size: CGSize(width: 460, height: 1750)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.editable)
        }
        trace("26k-diagnostics-settings")
        shot("26k-diagnostics-settings", into: dir, size: CGSize(width: 640, height: 520)) {
            Form {
                Section("Diagnostics") {
                    DiagnosticsSettingsSection(
                        commandemPath: "", environment: [:],
                        supportDir: FileManager.default.temporaryDirectory.appendingPathComponent("commandem-diag-snapshot"),
                        checkout: .some(URL(fileURLWithPath: "/tmp/commandem-snapshot-checkout")),
                        initialStored: ["TRACE_CHANGES": "1"])
                }
            }
            .formStyle(.grouped)
        }
        trace("26g-mouse-gestures")
        shot("26g-mouse-gestures", into: dir, size: CGSize(width: 640, height: 650)) {
            DesktopGestureSettings(profile: DesktopGestureProfile()).padding()
        }
        trace("26h-gesture-feedback")
        shot("26h-gesture-feedback", into: dir, size: CGSize(width: 640, height: 260)) {
            DesktopGestureFeedbackSettings().padding()
        }
        trace("26i-mouse-buttons")
        shot("26i-mouse-buttons", into: dir, size: CGSize(width: 640, height: 420)) {
            DesktopExtraButtonSettings(profile: DesktopExtraButtonProfile()).padding()
        }
        trace("26f-settings-input-protected")
        shot("26f-settings-input-protected", into: dir, size: CGSize(width: 640, height: 850)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.protected)
        }
        trace("26f-settings-input-recovery")
        shot("26f-settings-input-recovery", into: dir, size: CGSize(width: 640, height: 850)) {
            SettingsWindowView(model: m, gestureBindings: gestureFixtures.recovery)
        }
        if let priorSettingsTab {
            HarnessPrefs.store.set(priorSettingsTab, forKey: "commandem.settingsTab")
        } else {
            HarnessPrefs.store.removeObject(forKey: "commandem.settingsTab")
        }
        if let priorFileDestination {
            HarnessPrefs.store.set(priorFileDestination, forKey: FileLinkOpen.prefKey)
        } else {
            HarnessPrefs.store.removeObject(forKey: FileLinkOpen.prefKey)
        }
        if let priorLinkFileDefaults {
            HarnessPrefs.store.set(priorLinkFileDefaults, forKey: LinkOpen.extensionDefaultsKey)
        } else {
            HarnessPrefs.store.removeObject(forKey: LinkOpen.extensionDefaultsKey)
        }
        if let priorLinkWebDefault {
            HarnessPrefs.store.set(priorLinkWebDefault, forKey: LinkOpen.webApplicationKey)
        } else {
            HarnessPrefs.store.removeObject(forKey: LinkOpen.webApplicationKey)
        }
        if let priorFileApplication {
            HarnessPrefs.store.set(priorFileApplication,
                                      forKey: FileLinkOpen.applicationPathKey)
        } else {
            HarnessPrefs.store.removeObject(forKey: FileLinkOpen.applicationPathKey)
        }
        trace("26c-missions")
        shot("26c-missions", into: dir, size: CGSize(width: 860, height: 720)) {
            WorkModesManagerView(projects: m.projects.map(\.name), commandemPath: m.commandemPath)
        }
        // Keep the per-provider primary and failover profile selectors in the
        // visual contract. The regular manager shot exercises the real window
        // height; this taller shot verifies the full scrollable editor.
        trace("26c-loadout-profiles")
        shot("26c-loadout-profiles", into: dir, size: CGSize(width: 860, height: 940)) {
            WorkModesManagerView(projects: m.projects.map(\.name), commandemPath: m.commandemPath)
        }
        // In-memory, never saved/applied. The real editor renders the routing-
        // only policy and request; no provider refresh runs for this fixture.
        let throughputPreview = LoadoutWorkerPolicy.cloneHighThroughput(
            WorkMode(id: "swarm-preview-base", name: "Build + review", agent: "codex",
                     model: "gpt-6.1-sol", effort: "medium", account: "fixture-primary",
                     providerAccounts: ["codex": "fixture-primary"],
                     providerFallbackAccounts: ["codex": "fixture-reserve"],
                     permissionMode: "plan",
                     roleBindings: ["super": "codex/gpt-6.1-sol@medium", "worker": "codex/gpt-6.1-sol@medium"],
                     taskRoles: ["review": "super", "implement": "worker"],
                     privacyMode: .strict), id: "swarm-preview-throughput")
        for (name, height) in [("26c-loadout-throughput", 720.0), ("26c-loadout-throughput-tall", 2200.0)] {
            trace(name)
            shot(name, into: dir, size: CGSize(width: 860, height: height)) {
                WorkModesSettingsView(projects: ["Fixture"], commandemPath: nil,
                                      previewLoadout: throughputPreview)
                    .background(Color(nsColor: .windowBackgroundColor))
            }
        }
        // The "How to ask this agent" group on a custom Loadout, light and dark.
        let askPreview = WorkMode(id: "swarm-preview-ask", name: "Review second opinion", agent: "codex",
                                  model: "gpt-6.1-sol", effort: "high", permissionMode: "plan",
                                  askNote: AskNote(when: "an independent read-only review of a diff or design",
                                                   askFor: ["review a diff for bugs", "check a done claim against evidence"],
                                                   neverAsk: ["write or edit files", "run paid experiments"]))
        for (suffix, scheme) in [("light", ColorScheme.light), ("midnight", ColorScheme.dark)] {
            trace("26c-loadout-ask-\(suffix)")
            shot("26c-loadout-ask-\(suffix)", into: dir, size: CGSize(width: 860, height: 1300)) {
                WorkModesSettingsView(projects: ["Fixture"], commandemPath: nil, previewLoadout: askPreview)
                    .background(Color(nsColor: .windowBackgroundColor))
                    .preferredColorScheme(scheme)
            }
        }
        trace("26e-account-profile")
        shot("26e-account-profile", into: dir, size: CGSize(width: 600, height: 760)) {
            ProviderAccountView(provider: "codex", account: "default",
                                projects: m.projects.map(\.name), commandemPath: nil)
        }
#if DEBUG
        // An account added after launch, once the activation refresh has read
        // it: the Claude account list shows it beside the others.
        for (suffix, scheme) in [("light", ColorScheme.light), ("midnight", ColorScheme.dark)] {
            AgentAccountProfiles.installForTesting(["claude": ["default", "work", "added-after-launch"].map {
                AgentAccountProfiles.Account(fixtureName: $0) }])
            trace("26e2-account-added-after-launch-\(suffix)")
            shot("26e2-account-added-after-launch-\(suffix)", into: dir, size: CGSize(width: 600, height: 760)) {
                ProviderAccountView(provider: "claude", account: "default",
                                    projects: m.projects.map(\.name), commandemPath: nil)
                    .background(Color(nsColor: .windowBackgroundColor))
                    .preferredColorScheme(scheme)
            }
        }
        AgentAccountProfiles.installForTesting([:])
#endif
        trace("26f-agent-setup")
        shot("26f-agent-setup", into: dir, size: CGSize(width: 640, height: 720)) {
            AgentSetupView(identity: AgentSetupIdentity(provider: "claude", profile: "work",
                commandemPath: nil, scopeKey: "snapshot", generation: 0, ownerID: "snapshot"),
                commandemModel: m)
                .background(Color(nsColor: .windowBackgroundColor))
        }
#if DEBUG
        trace("26h-antigravity-models-ready")
        shot("26h-antigravity-models-ready", into: dir, size: CGSize(width: 600, height: 680)) {
            ProviderAccountView(antigravityCatalogFixture:
                "fixture-flash-high\tFixture Flash (High)\nfixture-pro\tFixture Pro\nfixture-fast\tFixture Fast")
                .background(Color(nsColor: .windowBackgroundColor))
        }
        for (suffix, scheme) in [("light", ColorScheme.light), ("dark", ColorScheme.dark)] {
            trace("26j-antigravity-account-profile-\(suffix)")
            shot("26j-antigravity-account-profile-\(suffix)", into: dir, size: CGSize(width: 600, height: 820)) {
                ProviderAccountView(accountFixtureProvider: "antigravity",
                                    accounts: ["default", "work-agy"], selected: "work-agy")
                    .background(Color(nsColor: .windowBackgroundColor))
                    .preferredColorScheme(scheme)
            }
        }
        for (name, state) in [("loaded", CodexServiceTierControl.Fixture.loaded(.priority)), ("loading", .loading)] {
            trace("26p-codex-account-service-tier-\(name)")
            shot("26p-codex-account-service-tier-\(name)", into: dir, size: CGSize(width: 600, height: 860)) {
                ProviderAccountView(accountFixtureProvider: "codex", accounts: ["default", "work"], selected: "work",
                                    codexTier: state)
                    .background(Color(nsColor: .windowBackgroundColor))
            }
        }
        trace("26m-copilot-account-token")
        shot("26m-copilot-account-token", into: dir, size: CGSize(width: 600, height: 760)) {
            ProviderAccountView(accountFixtureProvider: "acp:copilot", accounts: ["default", "work"], selected: "work")
                .background(Color(nsColor: .windowBackgroundColor))
        }
        // Claude profiles with their billing labels and the Console (API
        // credits) sign-in choice selected.
        for (suffix, scheme) in [("light", ColorScheme.light), ("dark", ColorScheme.dark)] {
            trace("26k-claude-account-billing-\(suffix)")
            shot("26k-claude-account-billing-\(suffix)", into: dir, size: CGSize(width: 600, height: 900)) {
                ProviderAccountView(accountFixtureProvider: "claude",
                                    accounts: ["default", "console", "max"], selected: "console",
                                    billing: ["console": .apiCredits, "max": .subscription],
                                    consoleSignIn: true)
                    .background(Color(nsColor: .windowBackgroundColor))
                    .preferredColorScheme(scheme)
            }
        }
        // The optional Commandem account band: signed out (the three sign-in
        // choices) and signed in, each light and dark.
        for (suffix, scheme) in [("light", ColorScheme.light), ("dark", ColorScheme.dark)] {
            for (name, state) in [("signed-out", CommandemAccountModel.State.signedOut),
                                  ("signed-in", .signedIn(.init(id: "fixture", email: "owner@example.org")))] {
                trace("26n-commandem-account-\(name)-\(suffix)")
                shot("26n-commandem-account-\(name)-\(suffix)", into: dir, size: CGSize(width: 760, height: 190)) {
                    VStack(spacing: 0) {
                        CommandemAccountSection(model: CommandemAccountModel(fixture: state))
                        Spacer(minLength: 0)
                    }
                    .background(Color(nsColor: .windowBackgroundColor))
                    .preferredColorScheme(scheme)
                }
            }
        }
        // After Delete account succeeds: signed out, with what was deleted said out loud.
        for (suffix, scheme) in [("light", ColorScheme.light), ("dark", ColorScheme.dark)] {
            trace("26n-commandem-account-deleted-\(suffix)")
            shot("26n-commandem-account-deleted-\(suffix)", into: dir, size: CGSize(width: 760, height: 190)) {
                VStack(spacing: 0) {
                    CommandemAccountSection(model: CommandemAccountModel(fixture: .signedOut,
                                                                         confirmation: CommandemAccountModel.deletedConfirmation))
                    Spacer(minLength: 0)
                }
                .background(Color(nsColor: .windowBackgroundColor))
                .preferredColorScheme(scheme)
            }
        }
        // Account device linking: the setting under the signed-in account (off,
        // and on with a waiting request) and the confirm card alone, light and dark.
        for (suffix, scheme) in [("light", ColorScheme.light), ("dark", ColorScheme.dark)] {
            let waiting = [DeviceLinkPending(id: "r1", name: "Ada's iPhone", fingerprint: "3f9a 02bc d41e 77a0")]
            for (name, linkModel, height) in [
                ("off", DeviceLinkModel(fixtureEnabled: false), CGFloat(300)),
                ("on-waiting", DeviceLinkModel(fixtureEnabled: true, pending: waiting), CGFloat(500))] {
                trace("26o-device-link-\(name)-\(suffix)")
                shot("26o-device-link-\(name)-\(suffix)", into: dir, size: CGSize(width: 760, height: height)) {
                    VStack(spacing: 0) {
                        CommandemAccountSection(model: CommandemAccountModel(fixture: .signedIn(.init(id: "fixture", email: "owner@example.org"))),
                                                link: linkModel)
                        Spacer(minLength: 0)
                    }
                    .background(Color(nsColor: .windowBackgroundColor))
                    .preferredColorScheme(scheme)
                }
            }
            trace("26o-device-link-card-\(suffix)")
            shot("26o-device-link-card-\(suffix)", into: dir, size: CGSize(width: 464, height: 190)) {
                DeviceLinkConfirmCard(request: waiting[0], armDelay: 0, onAllow: { _ in }, onDeny: {})
                    .padding(12).frame(width: 440)
                    .background(Color(nsColor: .windowBackgroundColor))
                    .preferredColorScheme(scheme)
            }
            trace("26o-device-link-altered-\(suffix)")
            shot("26o-device-link-altered-\(suffix)", into: dir, size: CGSize(width: 464, height: 220)) {
                DeviceLinkConfirmCard(request: DeviceLinkPending(id: "r2", name: "Ada's iPhone", fingerprint: "3f9a 02bc d41e 77a0", thumbprint: "t", nameAltered: true),
                                      armDelay: 0, onAllow: { _ in }, onDeny: {})
                    .padding(12).frame(width: 440)
                    .background(Color(nsColor: .windowBackgroundColor))
                    .preferredColorScheme(scheme)
            }
        }
        let antigravityFixture = AntigravityCatalogState()
        _ = antigravityFixture.accept(Data(#"{"agent":"antigravity","models":["fixture-flash-high","fixture-pro","fixture-fast"],"model_labels":{"fixture-flash-high":"Fixture Flash (High)","fixture-pro":"Fixture Pro","fixture-fast":"Fixture Fast"},"catalog_status":"available","catalog_text":"Synthetic model catalog"}"#.utf8))
        trace("26i-antigravity-setup-models")
        shot("26i-antigravity-setup-models", into: dir, size: CGSize(width: 640, height: 820)) {
            AgentSetupView(identity: AgentSetupIdentity(provider: "antigravity", profile: "default",
                commandemPath: nil, scopeKey: "snapshot-agy", generation: 0, ownerID: "snapshot-agy"),
                commandemModel: m, catalogState: antigravityFixture)
                .background(Color(nsColor: .windowBackgroundColor))
        }
#endif
        trace("26g-agent-setup-first-chat")
        shot("26g-agent-setup-first-chat", into: dir, size: CGSize(width: 360, height: 180)) {
            AgentSetupFirstChatCard(provider: "codex", onSetup: {}, onLater: {})
                .padding(12)
                .background(Color(nsColor: .windowBackgroundColor))
        }
        trace("26c-voice-capture-states")
        shot("26c-voice-capture-states", into: dir, size: CGSize(width: 420, height: 130)) {
            HStack(spacing: 22) {
                ForEach(Array(VoiceCaptureVisualState.allCases.enumerated()), id: \.offset) { _, state in
                    VStack(spacing: 8) {
                        VoiceCaptureButtonLabel(state: state)
                        Text(String(describing: state).capitalized)
                            .font(.caption).foregroundStyle(.secondary)
                    }
                }
            }
            .padding(24)
        }
        trace("26d-voice-command-confirmation")
        shot("26d-voice-command-confirmation", into: dir,
             size: CGSize(width: 430, height: 270)) {
            VoiceCommandPreview(
                command: VoiceCommand(kind: .queue, project: nil),
                commandemPath: nil,
                handsFreeConfirmation: true,
                autoStartConfirmation: false,
                onDismiss: {})
        }
        trace("26e-speech-playback-control")
        shot("26e-speech-playback-control", into: dir,
             size: CGSize(width: 560, height: 100)) {
            SpeechPlaybackControlBar(previewState: .init(
                isActive: true,
                isPaused: false,
                preview: "I checked the current roadmap and found three ready missions."))
                .padding(18)
        }
        shot("04-command-palette", into: dir, size: CGSize(width: 560, height: 460)) {
            CommandPaletteView(model: m, selection: .constant(nil), appCommands: [
                PaletteCommand(title: "Peer review inbox") {},
                PaletteCommand(title: "Plan") {},
                PaletteCommand(title: "Agent work") {},
                PaletteCommand(title: "Engineering health") {},
            ])
        }
        shot("04b-keyboard-shortcuts", into: dir, size: CGSize(width: 520, height: 620)) {
            KeyBindingsView(commandsOnly: true)
        }
        shot("05-add-project", into: dir, size: CGSize(width: 560, height: 280)) {
            AddProjectView(model: m)
        }
        shot("06-usage", into: dir, size: CGSize(width: 960, height: 720)) {
            UsageView(model: m, tokensFixture: .ready(UsageFixtures.report(), partial: false, at: Date()))
        }
        let codexUsageFixture = try! JSONDecoder().decode(CodexQuotaReport.self, from: Data(#"{"checkedAt":"2026-09-15T06:00:00Z","rateLimits":{"primary":{"usedPercent":42,"windowDurationMins":300,"resetsAt":1789466400},"secondary":{"usedPercent":68,"windowDurationMins":10080,"resetsAt":1789905600}}}"#.utf8))
        shot("06b-usage-codex", into: dir, size: CGSize(width: 960, height: 720)) {
            UsageView(model: m, initialProvider: "codex", codexPreview: codexUsageFixture,
                      tokensFixture: .ready(UsageFixtures.report(), partial: false, at: Date()))
        }
        shot("06c-usage-antigravity", into: dir, size: CGSize(width: 960, height: 720)) {
            UsageView(model: m, initialProvider: "antigravity",
                      tokensFixture: .ready(UsageFixtures.report(), partial: false, at: Date()))
        }
        shot("06d-usage-named-profile", into: dir, size: CGSize(width: 960, height: 720)) {
            UsageView(model: m, initialProvider: "gemini", initialAccount: "team",
                      tokensFixture: .ready(UsageFixtures.report(), partial: false, at: Date()))
        }
        let weekFixture = try! JSONDecoder().decode(CommandemWeek.Snapshot.self, from: Data(#"""
        {
          "schema_version":1,"week":"2026-W38","generated_at":"2026-09-19T12:00:00Z",
          "needs_you":[{"kind":"plan","urgency":70,"project":"Nimbus","title":"Approve the parser migration plan","ref":"run-7","action":"approve --run run-7"}],
          "committed":[{"ref":"Commandem#505","project":"Commandem","mission":505,"title":"Planning and portable graph workflows","status":"now","committed_at":"2026-09-19T12:00:00Z"}],
          "carryover":[],
          "checkpoints":[
            {"ref":"Commandem@m-11111111","project":"Commandem","mission":505,"title":"Demo prep","due":"2026-11-03","state":"overdue","days":-1},
            {"ref":"Commandem@m-22222222","project":"Commandem","mission":511,"title":"Release qualified","due":"2026-11-04","state":"due_today","days":0},
            {"ref":"Nimbus@m-33333333","project":"Nimbus","mission":12,"title":"Thursday demo rehearsal","due":"2026-11-05","state":"upcoming","days":1},
            {"ref":"Samplebot@m-44444444","project":"Samplebot","mission":25,"title":"Benchmark report draft","due":"2026-11-02","state":"done","days":-2}
          ],
          "review":[{"ref":"Commandem#505","project":"Commandem","mission":505,"title":"Planning and portable graph workflows","status":"unfinished"}],
          "candidates":[
            {"project":"Samplebot","working_dir":"/tmp/m","index":25,"title":"Finish the reliability benchmark report","status":"now","due":"2026-09-22"},
            {"project":"Nimbus","working_dir":"/tmp/p","index":12,"title":"Make file operations recoverable","status":"next"}
          ],
          "finished":[{"project":"Commandem","task":"Add the concurrent Week snapshot","kind":"autopilot","agent":"codex","account":"work","model":"gpt-6-astra","reason":"completed","run_id":"week-backend-505","session_id":"session-week-505","branch":"agent/codex-week-505","roadmap_refs":["Commandem#505"],"graded":"pass","finished_at":"2026-09-19T11:00:00Z"}],
          "reminders":[],
          "usage":{"rows":[
            {"provider":"provider-a","kind":"subscription","window":"7d","used_pct":63,"amount_usd":null,"freshness":12,"source":"live"},
            {"provider":"openai","kind":"api","window":"7d","used_pct":null,"amount_usd":4.2,"freshness":3,"source":"receipts"}
          ]},
          "digest":{"projects":[],"total_commits":34,"active_count":7},
          "source_ms":{"digest":2955,"inbox":9994,"roadmap":93}
        }
        """#.utf8))
        trace("06d-week")
        shot("06d-week", into: dir, size: CGSize(width: 980, height: 760)) {
            WeekView(model: m, onOpenProject: { _ in }, onOpenMission: { _, _ in },
                     onWorkMission: { _, _, _ in },
                     onOpenSession: { _, _, _, _ in },
                     onOpenReceipt: { _ in },
                     preview: weekFixture)
        }
        let reviewAgent = ChatAgentPrefs.globalAgent
        let weekReviewFixture = try! JSONDecoder().decode(CommandemWeek.Snapshot.self, from: Data(#"""
        {
          "schema_version":1,"week":"2026-W39","generated_at":"2026-09-25T12:00:00Z",
          "needs_you":[],
          "committed":[
            {"ref":"Commandem@m-11111111","project":"Commandem","mission":511,"title":"Release gate, linked run checked on the work only","status":"done","committed_at":"2026-09-22T12:00:00Z"},
            {"ref":"Commandem@m-55555555","project":"Commandem","mission":513,"title":"Retry race, check failed on the base and passed on the work","status":"done","committed_at":"2026-09-22T12:00:00Z"},
            {"ref":"Commandem@m-66666666","project":"Commandem","mission":514,"title":"Docs pass, linked run with no check","status":"done","committed_at":"2026-09-22T12:00:00Z"},
            {"ref":"Commandem@m-22222222","project":"Commandem","mission":512,"title":"Done without exact evidence","status":"done","committed_at":"2026-09-22T12:00:00Z"},
            {"ref":"API@m-33333333","project":"API","mission":24,"title":"Retry budget","status":"now","committed_at":"2026-09-22T12:00:00Z","rolled_from":"2026-W38"}
          ],
          "carryover":[{"ref":"Web@m-44444444","project":"Web","mission":8,"title":"Accessibility pass","status":"next","committed_at":"2026-09-15T12:00:00Z"}],
          "review":[
            {"ref":"Commandem@m-11111111","project":"Commandem","mission":511,"title":"Release gate, linked run checked on the work only","status":"verified","receipt":{"project":"Commandem","task":"Run the release gate","kind":"autopilot","agent":"\#(reviewAgent)","account":"release","reason":"verified","run_id":"release-511","session_id":"session-release-511","branch":"agent/release","graded":"pass","trust":"unverified","trust_state":"check_passed_unproven","trust_label":"Check passed, not shown to discriminate","known_by":"project tests, run release-511: passed on the work arm; no base arm ran, so nothing shows this check can fail","finished_at":"2026-09-24T11:00:00Z"}},
            {"ref":"Commandem@m-55555555","project":"Commandem","mission":513,"title":"Retry race, check failed on the base and passed on the work","status":"verified","receipt":{"project":"Commandem","task":"Fix the retry race","kind":"op","agent":"\#(reviewAgent)","account":"release","reason":"done","run_id":"retry-513","branch":"agent/retry","trust":"verified","trust_state":"verified","trust_label":"Verified by check","known_by":"outcome gate retry@sha256:9f3e, run retry-513: failed on base 1a2b3c4, passed on work branch agent/retry, check retry@sha256:9f3e; the check is not approved (approval is optional)","finished_at":"2026-09-24T12:00:00Z"}},
            {"ref":"Commandem@m-66666666","project":"Commandem","mission":514,"title":"Docs pass, linked run with no check","status":"verified","receipt":{"project":"Commandem","task":"Tidy the docs","kind":"autopilot","agent":"\#(reviewAgent)","account":"release","reason":"sentinel","run_id":"docs-514","trust":"ungated","trust_state":"claimed","trust_label":"Claimed, not checked","known_by":"run docs-514: no check evaluated this run","finished_at":"2026-09-24T13:00:00Z"}},
            {"ref":"Commandem@m-22222222","project":"Commandem","mission":512,"title":"Done without exact evidence","status":"unverified"},
            {"ref":"API@m-33333333","project":"API","mission":24,"title":"Retry budget","status":"unfinished"}
          ],
          "candidates":[],
          "finished":[
            {"project":"Commandem","task":"Run the release gate","kind":"autopilot","reason":"verified","run_id":"release-511","branch":"agent/release","graded":"pass","trust":"unverified","trust_state":"check_passed_unproven","trust_label":"Check passed, not shown to discriminate","known_by":"project tests, run release-511: passed on the work arm; no base arm ran, so nothing shows this check can fail","finished_at":"2026-09-24T11:00:00Z"},
            {"project":"Commandem","task":"Tidy the docs","kind":"autopilot","reason":"sentinel","run_id":"docs-514","trust":"ungated","trust_state":"claimed","trust_label":"Claimed, not checked","known_by":"run docs-514: no check evaluated this run","finished_at":"2026-09-24T13:00:00Z"}
          ],
          "reminders":[],"usage":{"rows":[]},
          "digest":{"projects":[],"total_commits":12,"active_count":3},"source_ms":{}
        }
        """#.utf8))
        // Corrected 2026-11-13: this case used to show "Verified by receipt"
        // with a green seal for a linked run. It now shows three linked runs
        // with three different trust states (unproven, verified by check,
        // claimed), plus the Finished rows for the non-verified ones.
        trace("06d2-week-evidence-review")
        shot("06d2-week-evidence-review", into: dir, size: CGSize(width: 980, height: 760)) {
            WeekView(model: m, onOpenProject: { _ in }, onOpenMission: { _, _ in },
                     onWorkMission: { _, _, _ in }, onOpenSession: { _, _, _, _ in },
                     onOpenReceipt: { _ in },
                     preview: weekReviewFixture)
        }
        // Theater synergy #2's Swift half (task claude-th-progress-ui):
        // realistic fixture using three of the owner's actual theaters
        // (products, public-launches, web-presence) across real project
        // names, so the eyeballed PNG matches what a real fleet would show
        // rather than a placeholder.
        let weekTheaterFixture = try! JSONDecoder().decode(CommandemWeek.Snapshot.self, from: Data(#"""
        {
          "schema_version":1,"week":"2026-W44","generated_at":"2026-10-29T12:00:00Z",
          "needs_you":[],"committed":[],"carryover":[],"review":[],"candidates":[],"finished":[],
          "reminders":[],"usage":{"rows":[]},
          "digest":{"projects":[],"total_commits":9,"active_count":3},"source_ms":{},
          "theater_progress":[
            {"theater":"products","projects":["Commandem","Nimbus"],"missions_done":42,"missions_total":61,"campaigns_done":3,"campaigns_total":5,"mission_scope":"every Mission of each member project, including Missions outside this theater's Campaigns; a project in more than one theater counts toward each, so rows do not sum to a fleet total","campaign_scope":"only Campaigns that declare this theater","project_scope":"all registered projects except hidden workbench lanes"},
            {"theater":"public-launches","projects":["Nimbus","demo-site"],"missions_done":8,"missions_total":20,"campaigns_done":1,"campaigns_total":4},
            {"theater":"web-presence","projects":["demo-site"],"missions_done":15,"missions_total":15,"campaigns_done":2,"campaigns_total":2}
          ]
        }
        """#.utf8))
        trace("06d3-week-theaters")
        shot("06d3-week-theaters", into: dir, size: CGSize(width: 980, height: 760)) {
            WeekView(model: m, onOpenProject: { _ in }, onOpenMission: { _, _ in },
                     onWorkMission: { _, _, _ in }, onOpenSession: { _, _, _, _ in },
                     onOpenReceipt: { _ in }, onOpenTheater: { _ in },
                     preview: weekTheaterFixture)
        }
        // Awaiting-approval plan card: a long brief-style task becomes a short
        // title, and the plan (not the task) is what the card shows.
        let planTask = "Mission 542: extend scripts/git-hooks/roadmap-guard.sh to also refuse a staged commandem.toml that DROPS any mission id present at HEAD (independent of the existing mission-count shrink check). Separately, fix internal/registry.WriteRoadmap to round-trip unknown top-level TOML keys instead of silently dropping them on rewrite."
        let planFixture = """
        # Mission 542 follow-up: guard against silent Mission-id loss

        ## Context
        A stale binary rewrote commandem.toml and dropped every mission id (545/545).

        ## Changes
        1. `scripts/git-hooks/roadmap-guard.sh`: refuse a staged file missing any HEAD mission id.
        2. `internal/registry.WriteRoadmap`: round-trip unknown top-level TOML keys.
        3. Tests: TestWriteRoadmapRoundTripsUnknownKeys, TestWriteRoadmapPreservesEveryMissionID.

        ## Verification
        - go test ./internal/registry/...
        - Stage a file with a dropped id; the hook must refuse it.
        """
        trace("06e-agent-plan-card")
        shot("06e-agent-plan-card", into: dir, size: CGSize(width: 640, height: 300)) {
            AgentPlanCard(runID: "1790283114-b8b4c336ec9f", task: planTask,
                          commandemPath: nil, initialPlan: planFixture)
                .padding()
        }
        trace("06f-agent-plan-card-expanded")
        shot("06f-agent-plan-card-expanded", into: dir, size: CGSize(width: 640, height: 520)) {
            AgentPlanCard(runID: "1790283114-b8b4c336ec9f", task: planTask,
                          commandemPath: nil, initialPlan: planFixture, expanded: true)
                .padding()
        }
        trace("08-search")
        shot("08-search", into: dir, size: CGSize(width: 860, height: 500)) {
            SearchPaneView(project: attn.name, workingDir: attn.workingDir,
                           model: m)
        }
        trace("08b-search-replace-preview")
        shot("08b-search-replace-preview", into: dir, size: CGSize(width: 820, height: 600)) {
            SearchReplacePreviewSheet(
                plan: CommandemSearch.ReplacePlan(
                    project: attn.name,
                    find: "LegacyClient",
                    replacement: "ServiceClient",
                    files: 2,
                    replacements: 3,
                    planHash: "snapshot-plan",
                    diff: """
                    diff --git a/Sources/Client.swift b/Sources/Client.swift
                    --- a/Sources/Client.swift
                    +++ b/Sources/Client.swift
                    @@ -12,3 +12,3 @@
                    -let client = LegacyClient()
                    +let client = ServiceClient()
                    diff --git a/Tests/ClientTests.swift b/Tests/ClientTests.swift
                    --- a/Tests/ClientTests.swift
                    +++ b/Tests/ClientTests.swift
                    @@ -8,4 +8,4 @@
                    -#expect(LegacyClient().isReady)
                    +#expect(ServiceClient().isReady)
                    """),
                applying: false,
                onCancel: {},
                onApply: {})
        }
        trace("09-files")
        shot("09-files", into: dir, size: CGSize(width: 860, height: 600)) {
            FilesPaneView(project: attn.name, workingDir: attn.workingDir,
                          model: m)
        }

        // Passive Markdown document tab (host-acceptance visual check,
        // Mission m-32e2b6b5 task t-329c8f9e): synthetic fixtures only, no
        // real filesystem reads -- the `read` closure is injected directly,
        // the same seam PassiveMarkdownPane exposes for its own unit tests.
        let markdownFixtureSource = """
        # Design Notes

        This paragraph has **bold text**, *italic text*, and one deliberately long line to confirm it does not clip or crash the renderer: Lorem ipsum dolor sit amet consectetur adipiscing elit sed do eiusmod tempor incididunt ut labore et dolore magna aliqua ut enim ad minim veniam quis nostrud exercitation ullamco laboris nisi ut aliquip ex ea commodo consequat duis aute irure dolor in reprehenderit.

        ## Code example

        ```swift
        func greet(_ name: String) -> String {
            "Hello, \\(name)!"
        }
        ```

        ## Checklist

        - First item
          - Nested detail
        - Second item
        - Third item with a [reference link][ref]

        ## Comparison

        | Feature | Supported |
        | --- | --- |
        | Headings | Yes |
        | Tables | Yes |
        | Live JavaScript | No |

        See the [project README](https://example.com/README.md) for more, and the diagram below.

        ![Architecture diagram alt text](https://example.com/diagram.png)

        [ref]: https://example.com/reference "Reference target"

        ## Embedded widget

        <div class="widget" data-mdx={count}>
          <span>Raw HTML/MDX block, shown literally, never rendered.</span>
        </div>
        """
        trace("09b-markdown-document")
        shot("09b-markdown-document", into: dir, size: CGSize(width: 820, height: 760)) {
            PassiveMarkdownPane(
                project: attn.name, relativePath: "docs/design-notes.md",
                resolveRoot: { attn.workingDir },
                read: { _, _ in PassiveMarkdownFile.Result(text: markdownFixtureSource, readTruncated: false) },
                onClose: {}
            )
            .preferredColorScheme(.dark)
        }

        trace("09c-markdown-document-truncated")
        shot("09c-markdown-document-truncated", into: dir, size: CGSize(width: 820, height: 500)) {
            PassiveMarkdownPane(
                project: attn.name, relativePath: "docs/oversize-report.md",
                resolveRoot: { attn.workingDir },
                read: { _, _ in
                    PassiveMarkdownFile.Result(
                        text: "# Oversize Report\n\nThis file is larger than the 256 KiB read cap, so only its "
                            + "leading slice was read before this preview was produced.\n\n"
                            + String(repeating: "Repeated filler line to stand in for a very large document.\n", count: 40),
                        readTruncated: true)
                },
                onClose: {}
            )
            .preferredColorScheme(.dark)
        }

        trace("09d-markdown-document-unavailable")
        shot("09d-markdown-document-unavailable", into: dir, size: CGSize(width: 820, height: 320)) {
            // No resolvable root (e.g. the retained project disappeared, or no
            // longer resolves to a unique registered project): the pane must
            // refuse rather than silently fall back to another project's file.
            PassiveMarkdownPane(
                project: "a-project-that-no-longer-resolves", relativePath: "docs/stale.md",
                resolveRoot: { nil },
                onClose: {}
            )
            .preferredColorScheme(.dark)
        }
        trace("10-diff")
        shot("10-diff", into: dir, size: CGSize(width: 860, height: 600)) {
            DiffPaneView(project: attn.name, workingDir: attn.workingDir,
                         model: m)
        }

        // Diff line comments: pending comments inline (current + outdated) and
        // the Send bar above the diff document.
        trace("10a-diff-comments")
        shot("10a-diff-comments", into: dir, size: CGSize(width: 860, height: 420)) {
            DiffCommentsPreview().preferredColorScheme(.dark)
        }

        // Split (side-by-side) diff: the one-Text columns (mission 146; the
        // per-cell row grid was the 2026-08-13 detail:Diff wedge class).
        trace("10b-diff-split")
        shot("10b-diff-split", into: dir, size: CGSize(width: 860, height: 400)) {
            SplitDiffView(raw: """
            diff --git a/rules.go b/rules.go
            index 1234567..89abcde 100644
            --- a/rules.go
            +++ b/rules.go
            @@ -1,6 +1,6 @@
             package rules
            -func old(p Project) bool { return p.Bucket == BucketQuiet }
            +func fresh(p Project) bool { return p.Bucket == BucketAttention }
             // context line
            -var retries = 3
            +var retries = 5
             // done
            """, untracked: ["notes/scratch.md"])
        }
        trace("11-brief-editor")
        shot("11-brief-editor", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.brief.title, icon: WorkPane.brief.icon, host: WorkPaneHost(), contentKey: "brief") {
                BriefEditorView(model: m, paneHost: WorkPaneHost())
            }
        }
        trace("12-runner-panel")
        shot("12-runner-panel", into: dir, size: CGSize(width: 680, height: 520)) {
            RunnerPanelView(model: m)
        }
        shot("12b-runner-pane-min", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.runner.title, icon: WorkPane.runner.icon, host: WorkPaneHost()) {
                RunnerPanelView(model: m, paneHost: WorkPaneHost())
            }
        }
        trace("12-swarm-home-controls")
        shot("12-swarm-home-controls", into: dir, size: CGSize(width: 900, height: 340)) {
            HomeCommandBar(model: m, onSelect: { _ in })
                .padding(Space.lg)
                .background(Color(nsColor: .windowBackgroundColor))
        }
        trace("13-agents")
        shot("13-agents", into: dir, size: CGSize(width: 800, height: 680)) {
            AgentsView(model: m)
        }
        // Work super-pane form at the main window's ~650pt minimum detail width.
        shot("13b-agents-pane-min", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.agents.title, icon: WorkPane.agents.icon, host: WorkPaneHost()) {
                AgentsView(model: m, paneHost: WorkPaneHost())
            }
        }

        trace("14-monitor")
        let monitorFixture = try! JSONDecoder().decode(CommandemMonitor.Snapshot.self, from: Data("""
        {
          "schema_version":1,"generation":"sha256:monitor-fixture","generated_at":"2099-09-22T16:30:00Z",
          "signals":[
            {"id":"receipt:gate-42","source":"receipts","kind":"receipt","state":"gate-vacuous","severity":"critical","summary":"Release claim passed without required change","evidence":"gate release vacuous: 1 claim; revision sha256:4ad0","observed_at":"2099-09-22T16:29:55Z","fresh_until":"2099-10-22T16:29:55Z","project":"Commandem","correlation_key":"project:Commandem","references":[{"kind":"receipt","id":"gate-42"},{"kind":"run","id":"run-42"},{"kind":"contract","id":"sha256:4ad0"}],"actions":["open"],"gate":{"format":"commandem.gate.result","schema_version":1,"contract_id":"release","contract_revision":"sha256:4ad0","status":"vacuous","aggregation":"all","claims":[{"claim_id":"ship","statement":"The release artifact contains the requested change.","status":"vacuous","detail":"Verifier passed but the worktree had no required change.","checks":[{"check_id":"verify","check_hash":"sha256:check","status":"vacuous","duration_ms":842,"evidence_ids":["snapshot"]}]}],"protected_inputs":[{"kind":"test","path":"menubar/Tests","status":"unchanged"}],"evidence":[{"id":"snapshot","kind":"test","path":"menubar/.snapshots/23-roadmap-board.png","redacted":false}],"limitations":["Does not prove production notification delivery."],"started_at":"2099-09-22T16:29:40Z","finished_at":"2099-09-22T16:29:55Z"}},
            {"id":"node:studio","source":"fleet","kind":"node","state":"offline","severity":"critical","summary":"studio is offline","evidence":"dial tcp: connection timed out after 5s","observed_at":"2099-09-22T16:29:40Z","fresh_until":"2099-09-22T16:31:00Z","node":"studio","correlation_key":"node:studio","references":[{"kind":"node","id":"studio","url":"https://studio.tailnet.test"}],"actions":["open"]},
            {"id":"run:failed","source":"runs","kind":"run","state":"failed","severity":"critical","summary":"Release verification failed","evidence":"snapshot comparison found 2 changed views","observed_at":"2099-09-22T16:28:00Z","fresh_until":"2020-09-22T17:00:00Z","project":"Commandem","correlation_key":"project:Commandem","references":[{"kind":"run","id":"run-2263"}],"actions":["open","retry"]},
            {"id":"quota:codex:work:5-hour","source":"runs","kind":"quota","state":"failed","severity":"critical","summary":"Release worker exhausted its quota","evidence":"Profile work exhausted the 5-hour provider quota; reset 18:30","observed_at":"2099-09-22T16:29:10Z","fresh_until":"2099-09-22T16:31:00Z","project":"Commandem","agent":"codex","provider":"codex","account":"work","correlation_key":"quota:codex:work:5-hour","references":[{"kind":"run","id":"run-quota"}],"actions":["open","retry","reroute"]},
            {"id":"capacity:codex","source":"capacity","kind":"capacity","state":"constrained","severity":"warning","summary":"Codex · work · 5-hour","evidence":"86.0% used; account quota RPC","observed_at":"2099-09-22T16:29:00Z","fresh_until":"2099-09-22T16:35:00Z","provider":"codex","account":"work","correlation_key":"account:codex:work","references":[{"kind":"account","id":"codex:work"}],"actions":["open"]},
            {"id":"approval:a1","source":"approvals","kind":"approval","state":"waiting","severity":"warning","summary":"Approval required for Bash","evidence":"make install","observed_at":"2099-09-22T16:29:20Z","fresh_until":"2099-09-22T16:31:00Z","project":"Atlas","references":[{"kind":"approval","id":"a1"}],"actions":["approve","deny","open"]},
            {"id":"run:live","source":"runs","kind":"run","state":"executing","severity":"info","summary":"Build context provenance inspector","evidence":"queue phase executing","observed_at":"2099-09-22T16:29:50Z","fresh_until":"2099-09-22T16:31:00Z","project":"Commandem","references":[{"kind":"run","id":"run-live"}],"actions":["open","stop"]},
            {"id":"service:web","source":"services","kind":"service","state":"up","severity":"healthy","summary":"Web console service is up","evidence":"0 consecutive down; last persisted HTTP sample","observed_at":"2099-09-22T16:29:35Z","fresh_until":"2099-09-22T16:35:00Z","project":"Commandem","references":[{"kind":"project","id":"Commandem"}],"actions":["open","retry"]}
          ],
          "sources":{
            "approvals":{"captured_at":"2099-09-22T16:30:00Z","fresh_until":"2099-09-22T16:30:45Z","duration_ms":1,"count":1},
            "capacity":{"captured_at":"2099-09-22T16:30:00Z","fresh_until":"2099-09-22T16:35:00Z","duration_ms":2810,"count":1},
            "fleet":{"captured_at":"2099-09-22T16:30:00Z","fresh_until":"2099-09-22T16:30:45Z","duration_ms":5001,"count":1,"error":"studio timed out; other nodes remain current"},
            "health":{"captured_at":"2099-09-22T16:30:00Z","fresh_until":"2099-09-22T16:45:00Z","duration_ms":2,"count":0},
            "notifications":{"captured_at":"2099-09-22T16:30:00Z","fresh_until":"2099-09-22T16:30:45Z","duration_ms":3,"count":0},
            "receipts":{"captured_at":"2099-09-22T16:30:00Z","fresh_until":"2099-09-22T16:30:45Z","duration_ms":2,"count":1},
            "runs":{"captured_at":"2099-09-22T16:30:00Z","fresh_until":"2099-09-22T16:30:45Z","duration_ms":4,"count":3},
            "services":{"captured_at":"2099-09-22T16:30:00Z","fresh_until":"2099-09-22T16:30:45Z","duration_ms":1,"count":1}
          }
        }
        """.utf8))
        shot("14-monitor", into: dir, size: CGSize(width: 1180, height: 680)) {
            MonitorView(model: m, previewSnapshot: monitorFixture)
        }
        shot("59-monitor-signals", into: dir, size: CGSize(width: 1180, height: 680)) {
            MonitorView(model: m, previewSnapshot: monitorFixture)
        }
        shot("60-monitor-gate", into: dir, size: CGSize(width: 1180, height: 680)) {
            MonitorView(
                model: m,
                previewSnapshot: monitorFixture,
                previewSelectedID: "receipt:gate-42"
            )
        }
        // Stale ranking: a 39-day-old quota failure and old health findings
        // must sit below current facts, labelled "stale", out of the counts.
        let monitorStaleFixture = try! JSONDecoder().decode(CommandemMonitor.Snapshot.self, from: Data("""
        {
          "schema_version":1,"generation":"sha256:stale-fixture","generated_at":"2099-09-22T16:30:00Z",
          "signals":[
            {"id":"capacity:codex","source":"capacity","kind":"capacity","state":"constrained","severity":"warning","summary":"codex default 7d","evidence":"81.0% used; read-only Codex account quota RPC","observed_at":"2099-09-22T16:29:50Z","fresh_until":"2099-09-22T16:34:50Z","provider":"codex","account":"default","references":[],"actions":["open"],"stale":false,"effective_severity":"warning"},
            {"id":"run:live","source":"runs","kind":"run","state":"executing","severity":"info","summary":"Build context provenance inspector","evidence":"queue phase executing","observed_at":"2099-09-22T16:29:50Z","fresh_until":"2099-09-22T16:30:45Z","project":"Commandem","references":[],"actions":["open"],"stale":false,"effective_severity":"info"},
            {"id":"quota:old","source":"runs","kind":"quota","state":"failed","severity":"critical","summary":"Mission 558, first slice: tag each chat session spawn","evidence":"Profile default exhausted five_hour provider quota; reset 2099-08-14T17:00:00Z","observed_at":"2099-08-14T14:47:55Z","fresh_until":"2099-08-21T14:47:55Z","project":"Commandem","references":[],"actions":["open"],"stale":true,"effective_severity":"stale"},
            {"id":"health:old","source":"health","kind":"project-health","state":"fail","severity":"critical","summary":"Exampleapp: linter_configured","evidence":"3 unresolved findings","observed_at":"2099-09-01T10:00:00Z","fresh_until":"2099-09-08T10:00:00Z","project":"Exampleapp","references":[],"actions":["open"],"stale":true,"effective_severity":"stale"}
          ],
          "sources":{
            "runs":{"captured_at":"2099-09-22T16:30:00Z","fresh_until":"2099-09-22T16:30:45Z","duration_ms":4,"count":2},
            "capacity":{"captured_at":"2099-09-22T16:30:00Z","fresh_until":"2099-09-22T16:35:00Z","duration_ms":2810,"count":1},
            "health":{"captured_at":"2099-09-22T16:30:00Z","fresh_until":"2099-09-22T16:45:00Z","duration_ms":2,"count":1,"hidden_workbenches":78,"hidden_unregistered":960,"invalid_configs":1}
          }
        }
        """.utf8))
        shot("61-monitor-stale-ranking", into: dir, size: CGSize(width: 1180, height: 680)) {
            MonitorView(model: m, previewSnapshot: monitorStaleFixture)
        }
        // Monitor / Usage / Activity as main-window work panes: ~650pt is the
        // detail width at the window's 900pt minimum (content scrolls
        // horizontally, never clips).
        shot("62-monitor-pane-min", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.monitor.title, icon: WorkPane.monitor.icon, host: WorkPaneHost()) {
                MonitorView(model: m, previewSnapshot: monitorFixture, paneHost: WorkPaneHost())
            }
        }
        shot("62-monitor-pane-wide", into: dir, size: CGSize(width: 1400, height: 760)) {
            let now = Date()
            let formatter = ISO8601DateFormatter()
            let stamp = formatter.string(from: now)
            let fresh = formatter.string(from: now.addingTimeInterval(300))
            let fixture = """
            {"schema_version":1,"generation":"demo-monitor","generated_at":"\(stamp)",
              "signals":[
                {"id":"approval:harbor","source":"approvals","kind":"approval","state":"waiting","severity":"warning","summary":"Review the reservation check","evidence":"Approve the focused test run","observed_at":"\(stamp)","fresh_until":"\(fresh)","project":"Harbor Desk","references":[],"actions":["approve","open"]},
                {"id":"capacity:codex","source":"capacity","kind":"capacity","state":"constrained","severity":"info","summary":"Codex usage at 73%","evidence":"Weekly capacity is approaching its limit","observed_at":"\(stamp)","fresh_until":"\(fresh)","provider":"codex","references":[],"actions":["open"]},
                {"id":"service:web","source":"services","kind":"service","state":"up","severity":"healthy","summary":"Demo web console is up","evidence":"Last HTTP check passed","observed_at":"\(stamp)","fresh_until":"\(fresh)","project":"Harbor Desk","references":[],"actions":["open"]}],
              "sources":{"approvals":{"captured_at":"\(stamp)","fresh_until":"\(fresh)","duration_ms":4,"count":1},
                "capacity":{"captured_at":"\(stamp)","fresh_until":"\(fresh)","duration_ms":10,"count":1},
                "services":{"captured_at":"\(stamp)","fresh_until":"\(fresh)","duration_ms":6,"count":1}}}
            """
            let snapshot = try! JSONDecoder().decode(CommandemMonitor.Snapshot.self, from: Data(fixture.utf8))
            return SuperPaneChrome(title: WorkPane.monitor.title, icon: WorkPane.monitor.icon, host: WorkPaneHost()) {
                MonitorView(model: m, previewSnapshot: snapshot, paneHost: WorkPaneHost())
            }
        }
        shot("62-usage-pane-min", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.usage.title, icon: WorkPane.usage.icon, host: WorkPaneHost()) {
                UsageView(model: m, initialProvider: "codex", codexPreview: codexUsageFixture,
                          tokensFixture: .ready(UsageFixtures.report(), partial: false, at: Date()),
                          paneHost: WorkPaneHost())
            }
        }
        // The rebuilt Usage pane (all-agents tokens + compact live quota):
        // dark, light, the 620pt narrow width, and each non-happy state.
        let usageNow = Date()
        let usageClaudeFixture: CommandemUsage.Report = {
            let iso = ISO8601DateFormatter()
            let json = """
            {"total":{"sessions":0},"projects":[],
             "claude":{"captured_at":"\(iso.string(from: usageNow.addingTimeInterval(-600)))","five_hour":{"used_percentage":3},"seven_day":{"used_percentage":80}},
             "windows":[{"type":"five_hour","status":"allowed","overage":false,"resets_at":"\(iso.string(from: usageNow.addingTimeInterval(3 * 3600)))","stale":false},
                        {"type":"seven_day","status":"allowed_warning","overage":false,"resets_at":"\(iso.string(from: usageNow.addingTimeInterval(2 * 86400)))","stale":false}]}
            """
            return try! JSONDecoder().decode(CommandemUsage.Report.self, from: Data(json.utf8))
        }()
        let usageReady = UsageTokens.Load.ready(UsageFixtures.report(now: usageNow), partial: false, at: usageNow)
        for (suffix, dark) in [("dark", true), ("light", false)] {
            shot("63-usage-ready-\(suffix)", into: dir, size: CGSize(width: 960, height: 1500)) {
                UsageView(model: m, claudePreview: usageClaudeFixture, tokensFixture: usageReady)
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
        shot("63-usage-narrow-620", into: dir, size: CGSize(width: 620, height: 1700)) {
            SuperPaneChrome(title: WorkPane.usage.title, icon: WorkPane.usage.icon, host: WorkPaneHost()) {
                UsageView(model: m, claudePreview: usageClaudeFixture, tokensFixture: usageReady, paneHost: WorkPaneHost())
            }
        }
        shot("63-usage-failed", into: dir, size: CGSize(width: 960, height: 720)) {
            UsageView(model: m, claudePreview: usageClaudeFixture,
                      tokensFixture: .failed("The installed commandem is older than this app (it lacks tokens --archive-only). Update the command line, then reload."))
        }
        shot("63-usage-pending", into: dir, size: CGSize(width: 960, height: 720)) {
            UsageView(model: m, claudePreview: usageClaudeFixture, tokensFixture: .loading)
        }
        shot("63-usage-empty", into: dir, size: CGSize(width: 960, height: 720)) {
            UsageView(model: m, claudePreview: usageClaudeFixture,
                      tokensFixture: .ready(UsageFixtures.empty(), partial: false, at: usageNow))
        }
        shot("63-usage-partial", into: dir, size: CGSize(width: 960, height: 1200)) {
            UsageView(model: m, claudePreview: usageClaudeFixture,
                      tokensFixture: .ready(UsageFixtures.report(now: usageNow), partial: true, at: usageNow))
        }
        shot("62-activity-pane-min", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.activity.title, icon: WorkPane.activity.icon, host: WorkPaneHost()) {
                GlobalActivityView(model: m, paneHost: WorkPaneHost())
            }
        }
        m.monitorTransitions = [
            .init(id: "g2:upsert:quota", generation: "g2", operation: "upsert",
                  signalID: "quota:codex:work:5-hour", kind: "quota",
                  correlationKey: "quota:codex:work:5-hour", observedAt: "2099-09-22T16:29:10Z"),
            .init(id: "g1:remove:old", generation: "g1", operation: "remove",
                  signalID: "quota:codex:work:prior", kind: "unknown",
                  correlationKey: "quota:codex:work:5-hour", observedAt: "2099-09-22T16:28:10Z"),
        ]
        shot("61-monitor-reroute", into: dir, size: CGSize(width: 1180, height: 680)) {
            MonitorView(
                model: m,
                previewSnapshot: monitorFixture,
                previewSelectedID: "quota:codex:work:5-hour"
            )
        }
        m.monitorTransitions = []


        shot("07-sidebar", into: dir, size: CGSize(width: 264, height: 700)) {
            // Full-width row coverage using the overview fixtures.
            List {
                ForEach(smartGroupNames(m.projects), id: \.self) { g in
                    bucket("◈ " + g,
                           m.projects.filter { $0.smartGroups?.contains(g) ?? false },
                           .purple)
                }
                bucket(BucketLabel.attention.long, m.attentionProjects, .orange)
                bucket("Active", m.activeProjects, .blue)
                bucket("Idle", m.quietProjects, .secondary)
            }
            .listStyle(.sidebar)
        }

        // Both densities use the same status sections. The dirty and needs-me
        // groups overlap, so the full sidebar repeats an entry that the rail
        // displays once. Each status bucket still has its own visible project.
        let groupFixture = fixtureModel()
        let pinnedName = "Marketing Site"
        let fullSections = SidebarProjectSection.status(
            projects: groupFixture.projects, pinned: [pinnedName],
            waiting: groupFixture.attentionProjects,
            active: groupFixture.activeProjects,
            idle: groupFixture.quietProjects.filter { $0.name != pinnedName },
            arrange: { $0 })
        let railSections = SidebarProjectSection.compact(fullSections) { _ in true }

        shot("07-sidebar-groups-full", into: dir, size: CGSize(width: 264, height: 570)) {
            List {
                ForEach(fullSections) { section in
                    bucket(section.title, section.projects, sidebarGroupFixtureColor(section.title))
                }
            }
            .listStyle(.sidebar)
            .themedListBackground(.sidebar)
        }

        shot("07-sidebar-groups-condensed", into: dir, size: CGSize(width: 58, height: 570)) {
            SidebarActivityRail(selected: .projects, collapsed: true, projectSelected: true,
                                onSelect: { _ in }) {
                SidebarRailProjectList(sections: railSections) { p in
                    CompactProjectRow(
                        name: p.name,
                        detail: "",
                        dotColor: groupFixture.attentionProjects.contains { $0.name == p.name } ? .orange
                            : groupFixture.activeProjects.contains { $0.name == p.name } ? .blue : .secondary,
                        statusText: "",
                        terminalLive: p.name == "Mobile App",
                        boardUnread: p.name == "API Server" ? 3 : 0,
                        avatar: ProjectAvatar(p, size: 28))
                        .padding(.vertical, 6)
                        .padding(.horizontal, 9)
                }
            }
            .themedSurface(.sidebar, fallback: .bar)
        }

        // Reordered group sidebar: the owner moved Work above Games; Ungrouped
        // stays last. Real grouping + ordering + the real section header.
        shot("07b-sidebar-group-order", into: dir, size: CGSize(width: 264, height: 420)) {
            let sample = Array(m.projects.prefix(9))
            let labels: [String: String?] = Dictionary(uniqueKeysWithValues:
                sample.enumerated().map { ($1.name, ["Games", "Work", nil][$0 % 3]) })
            let grouped = groupProjectsByGroup(sample, groupFor: { labels[$0.name] ?? nil })
            let ordered = SidebarGroupOrder.ordered(grouped, name: { $0.group },
                stored: ["Work", "Games"], fallback: SidebarGroupOrder.Mode.groups.fallbackName)
            let names = ordered.map(\.group)
            List {
                ForEach(ordered, id: \.group) { g in
                    Section {
                        ForEach(g.projects) { p in
                            ProjectRow(name: p.name, detail: "", dotColor: .secondary, avatar: ProjectAvatar(p))
                        }
                    } header: {
                        SidebarGroupHeader(
                            title: g.group, mode: .groups, movable: g.group != "Ungrouped",
                            canMoveUp: names.first != g.group,
                            canMoveDown: names.dropLast().last.map { $0 != g.group } ?? false,
                            hasStoredOrder: true, displayed: names, drag: SidebarGroupDragModel())
                    }
                }
            }
            .listStyle(.sidebar)
        }

        trace("07c2-sidebar-group-drag")
        shot("07c2-sidebar-group-drag", into: dir, size: CGSize(width: 264, height: 330)) {
            // Mid-drag of "Work": its header is dimmed in place, the accent
            // insertion line shows above "Games" (where it would land), and the
            // carried pill is what the pointer holds.
            ZStack(alignment: .topTrailing) {
                List {
                    ForEach(["Work", "Games", "Personal"], id: \.self) { g in
                        Section {
                            Text("\(g.lowercased())-app").padding(.leading, 6)
                            Text("\(g.lowercased())-site").padding(.leading, 6)
                        } header: {
                            SidebarGroupHeaderChrome(title: g, movable: true,
                                                     dimmed: g == "Work", lineAbove: g == "Personal")
                        }
                    }
                }
                .listStyle(.sidebar)
                SidebarGroupDragPill(title: "Work").padding(.top, 150).padding(.trailing, 30)
            }
        }

        // Sidebar header: actual one-row control, both themes and one/three-digit counts.
        for width in [CGFloat(258), 280, 320, 420] {
            for count in [1, 128] {
                for (tag, scheme) in [("dark", ColorScheme.dark), ("light", ColorScheme.light)] {
                    let name = "90-sidebar-filter-\(Int(width))-n\(count)-\(tag)"
                    trace(name)
                    shot(name, into: dir, size: CGSize(width: width, height: 44)) {
                        SidebarFilterHeaderPreview(width: width, activeCount: count).preferredColorScheme(scheme)
                    }
                }
            }
        }

        shot("07b-sidebar-compact", into: dir, size: CGSize(width: 58, height: 700)) {
            // Mission 109 P1: Cmd-B retains an icons-only project rail instead
            // of erasing navigation. Exercise each signal that must survive
            // the density change: avatar, status, terminal, and unread count.
            List {
                ForEach(Array(m.projects.prefix(10).enumerated()), id: \.element.id) { index, p in
                    CompactProjectRow(
                        name: p.name,
                        detail: index == 0 ? "2 checks need attention" : "Idle",
                        dotColor: index == 0 ? .orange : (index < 3 ? .blue : .secondary),
                        statusText: index == 0 ? "needs attention" : (index < 3 ? "active" : "idle"),
                        terminalLive: index == 1,
                        boardUnread: index == 0 ? 3 : 0,
                        avatar: ProjectAvatar(p, size: 28))
                        .listRowInsets(EdgeInsets(top: 6, leading: 9, bottom: 6, trailing: 9))
                }
            }
            .listStyle(.sidebar)
            .scrollIndicators(.hidden)
            .themedListBackground(.sidebar)
        }

        shot("07c-sidebar-activity", into: dir, size: CGSize(width: 58, height: 700)) {
            // Mission 109 P2: this is the exact rail used in CommandemWindow.
            // The live harness drives all five assembled destinations, while
            // this isolated shot makes the layer-hosted sidebar pixels visible
            // without Screen Recording permission.
            SidebarActivityRail(
                selected: .search, collapsed: true, projectSelected: true,
                onSelect: { _ in }) {
                let projects = Array(m.projects.prefix(8))
                SidebarRailProjectList(sections: [
                    SidebarProjectSection("Projects", projects: projects)
                ]) { p in
                    let isFirst = p.name == projects.first?.name
                    CompactProjectRow(
                        name: p.name,
                        detail: isFirst ? "2 checks need attention" : "Idle",
                        dotColor: isFirst ? .orange : .secondary,
                        statusText: isFirst ? "needs attention" : "idle",
                        terminalLive: p.name == projects.dropFirst().first?.name,
                        boardUnread: isFirst ? 3 : 0,
                        avatar: ProjectAvatar(p, size: 28))
                        .padding(.vertical, 6)
                        .padding(.horizontal, 9)
                }
            }
            .themedSurface(.sidebar, fallback: .bar)
        }

        shot("07d-sidebar-workbenches", into: dir, size: CGSize(width: 264, height: 220)) {
            // The on-demand workbench-lane fetch (CommandemStream.
            // streamArguments's doc comment, WorkbenchLaneCache): a parent
            // project's "N workbenches" chip (ProjectRow.workbenchCount,
            // already covered by 07-sidebar's bare rows) expands to show
            // its fetched lanes INLINE, one WorkbenchLaneRow per lane --
            // exactly CommandemWindow.section's `projectRow(p); if
            // expanded { workbenchLaneRows(p) }` composition, reproduced
            // here with fixture data (no subprocess -- WorkbenchLaneCache's
            // own doctrine: fixture data only, no network).
            List {
                Section("Active") {
                    ProjectRow(name: "Commandem", detail: "3 commits ahead",
                              dotColor: .blue, statusText: "active",
                              workbenchCount: 2, workbenchesExpanded: true,
                              avatar: ProjectAvatar(m.projects.first ?? CommandemProject(
                                  name: "Commandem", workingDir: "/tmp/commandem", isPeriodic: true,
                                  checkOK: true, checkResults: nil, error: nil, runningPID: nil,
                                  lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
                                  vscodeOpen: nil, tags: nil, group: nil, bucket: "active",
                                  suggest: nil, links: nil)))
                    // Agent-neutral fixture names on purpose: AgentCopyGuardTests
                    // flags a literal "claude" substring in Sources/ as
                    // hardcoded agent copy (it isn't provider-name UI copy
                    // here, just an example lane label, but the guard can't
                    // tell the difference from source text alone).
                    WorkbenchLaneRow(name: "Commandem-agent-swift-fix", dirty: true)
                    WorkbenchLaneRow(name: "Commandem-agent-ab-m3", dirty: false)
                }
            }
            .listStyle(.sidebar)
        }

        trace("07d2-sidebar-multiselect")
        shot("07d2-sidebar-multiselect", into: dir, size: CGSize(width: 264, height: 240)) {
            // m-8879fbac: Cmd/Shift-click multi-selection. Three rows are in
            // the selection (tinted, multiSelected: true); one is outside.
            List {
                Section("Active") {
                    ForEach(Array(["Atlas", "Beacon", "Cinder", "Delta"].enumerated()), id: \.offset) { i, n in
                        ProjectRow(name: n, detail: i == 0 ? "3 commits ahead" : "", dotColor: i == 0 ? .blue : .secondary,
                                   multiSelected: i != 2,
                                   avatar: ProjectAvatar(monogram: String(n.prefix(1))))
                    }
                }
            }
            .listStyle(.sidebar)
        }

        trace("07e-sidebar-row-hover")
        shot("07e-sidebar-row-hover", into: dir, size: CGSize(width: 264, height: 180)) {
            // 2026-10-15 owner report (owner decision): the quick-action reveal used to reflow the
            // row (ProjectRow's old `if hovering && hasActions { HStack
            // {...} }`), shoving the "N workbenches" chip left out from
            // under the pointer the instant you tried to click it; the
            // same crowded row is also where the owner asked for the
            // group/tag chip to move somewhere less cramped. ROUND 2
            // (coordinator review): round 1's fix (reserved trailing
            // width, opacity-toggled) never reflowed either, but on
            // exactly THIS crowded fixture (a wide board-unread badge +
            // a 2-digit workbench chip) it left no room for the icons to
            // ever actually render -- so round 2 floats them as a trailing
            // `.overlay()` under the detail line instead (ProjectRow.
            // actionsOverlay). Both rows below carry IDENTICAL fixture
            // data (group, a wide board-unread badge, workbench chip) --
            // one idle, one with BOTH `hovering` and `showActions: true`
            // seeded (both must be seeded together, or `.task(id:
            // hovering)` immediately resets a seeded `showActions` back to
            // false on mount -- see ProjectRowHoverReflowTests' hostRow
            // doc comment) to simulate the hover reveal (this harness
            // renders off-screen with no real NSEvent stream; see
            // ProjectRowHoverReflowTests for the measured pixel-identity
            // pin). Eyeball that: the group chip is gone from both top
            // lines (it now lives in the row's .help() tooltip only), the
            // workbench "51" chip sits at the exact same position in both
            // rows, and the hovering row shows a small floating capsule
            // (Open/Ack/Snooze) low over the detail line -- never over the
            // chip or the badge.
            let fixtureAvatar = ProjectAvatar(CommandemProject(
                name: "Commandem", workingDir: "/tmp/commandem", isPeriodic: true,
                checkOK: true, checkResults: nil, error: nil, runningPID: nil,
                lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
                vscodeOpen: nil, tags: nil, group: nil, bucket: "attention",
                suggest: nil, links: nil))
            return List {
                Section("Idle (no hover)") {
                    ProjectRow(name: "Commandem", detail: "agent run was killed - review the partial diff",
                               dotColor: .orange, group: "aws-fleet", boardUnread: 1060,
                               workbenchCount: 51, avatar: fixtureAvatar,
                               onOpen: {}, onAck: {}, onSnooze: {}, onToggleWorkbenches: {})
                }
                Section("Hovering") {
                    ProjectRow(name: "Commandem", detail: "agent run was killed - review the partial diff",
                               dotColor: .orange, group: "aws-fleet", boardUnread: 1060,
                               workbenchCount: 51, avatar: fixtureAvatar,
                               onOpen: {}, onAck: {}, onSnooze: {}, onToggleWorkbenches: {},
                               hovering: true, showActions: true)
                }
            }
            .listStyle(.sidebar)
        }

        trace("07f-sidebar-hover-card-rich")
        shot("07f-sidebar-hover-card-rich", into: dir,
             size: CGSize(width: 58 + 16 + SidebarHoverCardView.width, height: 420)) {
            // A mini condensed rail beside the card, for layout context --
            // this is what the card looks like floating beside the ~58pt
            // avatar rail it was built for ("especially for the condensed
            // view").
            HStack(alignment: .top, spacing: 16) {
                VStack(spacing: 6) {
                    ForEach(Array(m.projects.prefix(4).enumerated()), id: \.element.id) { index, p in
                        CompactProjectRow(name: p.name, detail: "", dotColor: index == 0 ? .orange : .secondary,
                                          statusText: index == 0 ? "needs attention" : "idle",
                                          terminalLive: false, boardUnread: index == 0 ? 3 : 0,
                                          avatar: ProjectAvatar(p, size: 28))
                            .frame(width: 58)
                    }
                }
                SidebarHoverCardView(
                    model: SidebarHoverCardModel.build(
                        // A purpose-built fixture, NOT m.projects.first --
                        // the real first project ("Data Pipeline") has no
                        // suggest/tags/group/agent set, which would silently
                        // render an empty-looking card and defeat the point
                        // of this snapshot (eyeballing every field at once).
                        project: CommandemProject(
                            name: "Demo", workingDir: "/tmp/demo", isPeriodic: true, checkOK: false,
                            checkResults: nil, error: nil, runningPID: 4321, lastCompletion: nil,
                            git: GitStatus(branch: "main", dirty: true, ahead: 2, behind: 1,
                                          lastCommitTime: nil, lastCommitSubject: nil),
                            gh: nil,
                            agent: AgentStatus(task: "add a usage section to the README",
                                               phase: "executing", runID: "r1"),
                            claude: nil, vscodeOpen: nil,
                            tags: ["work", "backend", "aws", "needs-review", "flaky-tests", "q4"],
                            group: "aws-fleet", bucket: "attention",
                            suggest: "review the agent plan, then `commandem approve`", links: nil),
                        bucketLabel: "needs attention", bucketColor: StatusPalette.warn,
                        chatLanes: [
                            .init(preferenceKey: "a", agentLabel: "Claude", activity: .busy),
                            .init(preferenceKey: "b", agentLabel: "Codex", activity: .idle,
                                  lastTurnEnd: "2026-10-15T12:00:00Z"),
                            .init(preferenceKey: "c", agentLabel: "Gemini", activity: .awaitingApproval),
                            .init(preferenceKey: "d", agentLabel: "Local", activity: .unknown),
                        ]),
                    variant: .rich)
            }
            .padding()
        }

        trace("07g-sidebar-hover-card-light")
        shot("07g-sidebar-hover-card-light", into: dir,
             size: CGSize(width: SidebarHoverCardView.width + 24, height: 260)) {
            // The full-list density: no redundant name/bucket/reason header
            // (the row already shows those) -- just the fields the row does
            // NOT show anywhere (tags, chat lanes, approvals, activity).
            SidebarHoverCardView(
                model: SidebarHoverCardModel.build(
                    project: CommandemProject(
                        name: "Commandem", workingDir: "/tmp/commandem", isPeriodic: true, checkOK: true,
                        checkResults: nil, error: nil, runningPID: nil, lastCompletion: nil,
                        git: nil, gh: nil, agent: nil, claude: nil, vscodeOpen: nil,
                        tags: ["infra"], group: nil, bucket: "active", suggest: nil, links: nil),
                    bucketLabel: "active", bucketColor: StatusPalette.info,
                    chatLanes: [.init(preferenceKey: "a", agentLabel: "Claude", activity: .busy)]),
                variant: .light)
                .padding()
        }

        trace("15-activity-chart")
        shot("15-activity-chart", into: dir, size: CGSize(width: 560, height: 420)) {
            ActivityChart(rows: [
                ProjectActivity(project: "Commandem", hours: 12.4, commits: 41),
                ProjectActivity(project: "Acme Research", hours: 8.7, commits: 26),
                ProjectActivity(project: "GameSim", hours: 5.1, commits: 14),
                ProjectActivity(project: "Climber", hours: 2.3, commits: 7),
                ProjectActivity(project: "Beacon", hours: 1.2, commits: 3),
            ], metric: "commits")
            .padding()
        }

        trace("17-mascot")
        shot("17-mascot", into: dir, size: CGSize(width: 1050, height: 220)) {
            HStack(spacing: Space.lg) {
                ForEach(["quiet", "work", "attn", "wait", "fail", "proud", "appr", "off"], id: \.self) { k in
                    let mood: BearMood = k == "quiet" ? .quiet
                        : k == "work" ? .working
                        : k == "attn" ? .attention(3)
                        : k == "wait" ? .waitingInput
                        : k == "fail" ? .failed(1)
                        : k == "proud" ? .proud
                        : k == "appr" ? .approvals(2) : .offline
                    VStack {
                        Image(nsImage: MascotFace.image(MascotExpr.from(mood), form: .icon, px: 110))
                            .resizable().frame(width: 110, height: 110)
                            .clipShape(RoundedRectangle(cornerRadius: Radius.lg))
                        Text(k).font(.caption2)
                    }
                }
            }
            .padding()
        }

        trace("16-markdown-doc")
        shot("16-markdown-doc", into: dir, size: CGSize(width: 640, height: 560)) {
            ScrollView {
                MarkdownText(text: """
                # ROADMAP

                Commandem coordinates work across **many** projects.

                ## Missions

                | Mission | Status |
                |-------|:------:|
                | Groups | done |
                | Charts | now |

                A BIG table (over the pretty-grid cell budget) renders as the
                one-Text mono grid:

                | file | symbol | change | cost | risk |
                | --- | --- | --- | --- | --- |
                | a.swift | alpha | overlay footer | -15 | low |
                | b.swift | beta | merge runs | -3 | medium |
                | c.swift | gamma | height memo | -1 | low |
                | d.swift | delta | one-Text grid | -N | low |
                | e.swift | epsilon | deferred menu | -2 | low |
                | f.swift | zeta | header overlay | -4 | low |
                | g.swift | eta | mono fallback | -9 | low |

                - render markdown docs
                - inline `![](images)`

                ```swift
                let x = 1
                ```

                ![a missing local image](nope.png)
                """)
                .padding()
            }
        }

        trace("16b-changelog")
        shot("16b-changelog", into: dir, size: CGSize(width: 620, height: 540)) {
            ChangelogView(presentation: .init(
                buildLine: "v1.1.0 · build 1988 → v1.1.0 · build 1995 · installed 15 Sep, 09:27",
                contextLine: "4 notable changes in the installed update.",
                markdown: """
                ## Added

                - **Sidebar:** add the five-destination activity rail with an optional icons-only layout.
                - **Agents:** preserve independent provider sessions when switching panes.

                ## Fixed

                - **Update:** show only the changes between the running and installed builds.
                - **Usage:** use the same quota colors, labels, and details for every provider.
                """))
        }

        trace("20-session-graph")
        let gProjects = ["API Server", "Mobile App", "Data Pipeline", "Design System", "Auth Service", "Commandem"]
        // Realistic per-session titles so the constellation reads as real work,
        // not "task 0/1/2/3". The ROOT (index 0) is what the canvas labels.
        let gTitles: [[String]] = [
            ["add OAuth device flow", "rate-limit middleware", "fix 500 on empty body", "warm the cache path"],
            ["offline sync queue", "retry on flaky network", "shrink the bundle", "haptics on send"],
            ["backfill dedup job", "schema migration v4", "null-key crash", "parquet compaction"],
            ["dark theme tokens", "focus-ring a11y pass", "button variants", "spacing scale"],
            ["rotate signing keys", "session revocation", "JWT clock skew", "MFA enrollment"],
            ["conductor fan-out", "worktree isolation", "kill-switch race", "runner backoff"],
        ]
        let gSources = ["claude", "codex", "gemini"]
        let gNodes: [SessionGraphNode] = gProjects.enumerated().flatMap { (pi, proj) in
            (0..<4).map { si in
                // Each project is a star (s0 branches to s1..s3), so s0 is the hub
                // (degree 3) and each project is one community.
                SessionGraphNode(id: "p\(pi)s\(si)", title: gTitles[pi][si],
                                 root: si == 0, source: gSources[si % 3], project: proj,
                                 degree: si == 0 ? 3 : 1, hub: si == 0, community: pi,
                                 roadmap_refs: nil)
            }
        }
        var gEdges: [SessionGraphEdge] = []
        for pi in 0..<gProjects.count {
            for si in 1..<4 {
                gEdges.append(SessionGraphEdge(parent: "p\(pi)s0", child: "p\(pi)s\(si)", kind: "branch", weight: nil))
            }
        }
        for (a, b, w) in [("p0s1", "p4s1", 0.82), ("p1s2", "p3s1", 0.71),
                          ("p2s1", "p5s2", 0.64), ("p0s2", "p5s1", 0.58)] {
            gEdges.append(SessionGraphEdge(parent: a, child: b, kind: "similar", weight: w))
        }
        let gData = SessionGraphData(nodes: gNodes, edges: gEdges)
        // Render the graph WITH the real host chrome (count header + color legend),
        // exactly as AllSessionsGraphView shows it -- so the marketing shot mirrors
        // the shipped view instead of a context-free dot field.
        let gCanvas = SessionGraphCanvas(data: gData, onSelect: { _ in })
        shot("20-session-graph", into: dir, size: CGSize(width: 720, height: 540)) {
            VStack(spacing: 0) {
                HStack {
                    Text("24 sessions across 6 projects  (claude 12, codex 6, gemini 6)")
                        .font(.caption).foregroundStyle(.secondary)
                    Spacer()
                }
                .padding(.horizontal, Space.md).padding(.top, Space.sm).padding(.bottom, Space.xs)
                gCanvas
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Color(nsColor: .textBackgroundColor))
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: Space.md) {
                        ForEach(gCanvas.legend, id: \.project) { item in
                            HStack(spacing: Space.xs) {
                                Circle().fill(item.color).frame(width: 8, height: 8)
                                Text(item.project).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                            }
                        }
                    }
                    .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
                }
            }
        }

        shot("20c-matrix", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.matrix.title, icon: WorkPane.matrix.icon, host: WorkPaneHost(), contentKey: "matrix") {
                AllSessionsGraphView(commandemPath: nil, preview: gData,
                                     onSelectProject: { _ in }, paneHost: WorkPaneHost())
            }
        }
        shot("20c-matrix-read-failed", into: dir, size: CGSize(width: 650, height: 360)) {
            SuperPaneChrome(title: WorkPane.matrix.title, icon: WorkPane.matrix.icon, host: WorkPaneHost(), contentKey: "matrix-failed") {
                AllSessionsGraphView(commandemPath: nil, onSelectProject: { _ in }, paneHost: WorkPaneHost(),
                                     previewError: "Couldn't read the Matrix. Its output was not valid.")
            }
        }
        shot("20c-matrix-wide", into: dir, size: CGSize(width: 1300, height: 760)) {
            SuperPaneChrome(title: WorkPane.matrix.title, icon: WorkPane.matrix.icon, host: WorkPaneHost(), contentKey: "matrix") {
                AllSessionsGraphView(commandemPath: nil, preview: gData,
                                     onSelectProject: { _ in }, paneHost: WorkPaneHost())
            }
        }

        trace("20d-matrix-training")
        shot("20d-matrix-training", into: dir, size: CGSize(width: 820, height: 720)) {
            MatrixLabelingSheet(
                commandemPath: nil,
                initial: MatrixLabelQueueResponse(
                    corpus: MatrixLearningCorpus(
                        labels: 37, minimumLabels: 120,
                        projects: 6, minimumProjects: 8,
                        providers: 3, minimumProviders: 3,
                        crossProviderLabels: 14, minimumCrossProviderLabels: 30,
                        related: 19, unrelated: 18,
                        evaluation: "leave-one-project-out", ready: false,
                        blockedReason: "need 83 more labels"
                    ),
                    candidates: (0..<20).map { index in
                        MatrixLabelCandidate(
                            candidateID: "matrix-pair-snapshot-\(index)",
                            from: "source-\(index)", to: "destination-\(index)",
                            fromProject: index.isMultiple(of: 2) ? "Commandem" : "Audit Lab",
                            toProject: index.isMultiple(of: 2) ? "Atlas-Notes" : "Commandem",
                            fromProvider: index.isMultiple(of: 2) ? "claude" : "gemini",
                            toProvider: "codex",
                            fromTitle: "Investigate audit objective \(index + 1)",
                            toTitle: "Review related evidence \(index + 1)",
                            features: MatrixLinkFeatures(
                                similarity: 0.08 + Double(index) * 0.07, sharedFile: false,
                                sharedMission: index == 1, sameModel: false,
                                crossProvider: true
                            ),
                            reasons: ["cross-provider", "underrepresented project"],
                            candidateSource: index < 3 ? "measured_below_threshold" : "similar_edge"
                        )
                    },
                    crossProviderOnly: true,
                    reviewPack: MatrixReviewPack(
                        id: "matrix-pack-snapshot", featureRevision: "matrix-link-features-v1",
                        candidateCount: 20, crossProviderOnly: true
                    )
                )
            )
        }

        let missionGraph = SessionGraphData(
            nodes: [
                SessionGraphNode(id: "week-root", title: "Power-worker planning",
                                 root: true, source: "codex", account: "work", project: "Commandem",
                                 degree: 1, hub: true, community: 0,
                                 roadmap_refs: ["Commandem#505"]),
                SessionGraphNode(id: "week-child", title: "Verifier guard follow-up",
                                 root: false, source: "claude", project: "Commandem",
                                 degree: 1, hub: false, community: 0,
                                 roadmap_refs: ["Commandem#507"]),
            ],
            edges: [SessionGraphEdge(parent: "week-root", child: "week-child",
                                     kind: "handoff", weight: nil)])
        shot("20b-session-mission-links", into: dir, size: CGSize(width: 720, height: 420)) {
            SessionGraphView(project: "Commandem", commandemPath: nil,
                             onOpenSession: { _, _, _ in }, preview: missionGraph)
        }
        trace("26d-spoken-turn-controls")
        shot("26d-spoken-turn-controls", into: dir, size: CGSize(width: 720, height: 150)) {
            VStack(spacing: 8) {
                SpeechPlaybackControlBar(previewState: .init(
                    isActive: true, isPaused: false,
                    preview: "The agent response is being read aloud."))
                SpokenTurnControlBar(isArmed: .constant(true), onListen: {})
            }
            .padding()
        }

        // Roadmap: missions (mixed status), the engineering-health strip (a B grade
        // with a couple of failing-check chips), and the add-mission row. Rendered
        // from an injected fixture so it's hermetic (no CLI subprocess).
        trace("21-roadmap")
        let rmPreview = RoadmapPreview(
            missions: [
                RoadmapMission(title: "Core CLI + status/dispatch", status: "done", note: "~80 verbs", campaign: "Ship publicly",
                             comments: [RoadmapComment(text: "shipped clean; one follow-up filed", at: nil),
                                        RoadmapComment(text: "verb surface stabilized at ~80", at: nil)]),
                RoadmapMission(title: "Agent runtime v2", status: "done", note: "P1-P6", campaign: "Prove the model"),
                RoadmapMission(title: "Editable per-project roadmaps", status: "now", note: "A deliberately long note to exercise the description clamp: mission notes often carry a paragraph of decision history, roots, and incident references (some run past 1000 characters), which used to render unclamped and bury the title + checklist under a wall of text. This must show one line by default, expanding on tap.", campaign: "Ship publicly",
                             due: "2026-09-18", issue: 279,
                             sync_hash: "snapshot-fixture", synced_at: "2026-09-14T12:00:00Z",
                             comments: [RoadmapComment(text: "kicked off; see #279", at: nil),
                                        RoadmapComment(text: "CLI + persistence landed", at: nil),
                                        RoadmapComment(text: "UI badge next", at: nil)]),
                RoadmapMission(title: "Roadmap campaigns in digest", status: "next", note: nil, campaign: "Prove the model",
                             comments: [RoadmapComment(text: "deferred pending digest rework", at: nil)]),
                RoadmapMission(title: "Cross-project roadmap rollup", status: "later", note: nil),
            ],
            passed: 7, total: 9,
            failing: [
                .init(name: "trunk_based", label: "trunk based",
                      message: "1 stale branch (>30 days)", warn: false),
                .init(name: "coverage", label: "coverage",
                      message: "no coverage report found", warn: true),
            ],
            campaigns: [
                .init(title: "Ship publicly", why: "OSS/GitHub launch — the growth channel",
                      status: "now", due: "2026-09-01", missions_done: 1, missions_total: 2),
                .init(title: "Prove the model", why: "cross-project fleet + guardrails no single-repo agent can copy",
                      status: "next", due: nil, theater: "fleet", missions_done: 1, missions_total: 2),
            ],
            next: "Finish \"Editable per-project roadmaps\" (supports \"Ship publicly\").")
        // Missions tab -- the default (previewTab omitted), unchanged from
        // before the Missions|Campaigns split.
        shot("21-roadmap", into: dir, size: CGSize(width: 560, height: 700)) {
            RoadmapView(project: "Commandem", model: m, preview: rmPreview)
        }

        // Plan > Missions Kanban page rows (owner decision, 2026-11-19).
        renderPlanRowSamples(model: m, into: dir)

        // Campaigns tab (owner, 2026-10-29): the row-based presentation --
        // title/status/why/theater/progress per campaign, plus each
        // campaign's own in-flight missions. "Prove the model" carries a
        // theater ("fleet") in the shared fixture above specifically so this
        // shot exercises that field; "Ship publicly" has none, exercising
        // the "theater if present" omission path in the same shot.
        trace("21p-roadmap-campaigns-tab")
        shot("21p-roadmap-campaigns-tab", into: dir, size: CGSize(width: 560, height: 700)) {
            RoadmapView(project: "Commandem", model: m, preview: rmPreview, previewTab: .campaigns)
        }

        // docs/design-roadmap-pin-sort.md: the Roadmap pane's own Sort menu,
        // set to Priority, with two Missions AND one Campaign pinned -- the
        // eyeball check (coordinator review, 2026-10-22) that the pin mark
        // is a quiet SF Symbol (never a colored emoji), shown ONLY on
        // pinned rows with its own leading slot (never overlapping the
        // status pill), and that a pinned Mission floats above its
        // unpinned, lower-priority-number siblings. Dark, per the lane's
        // own task.
        trace("21q-roadmap-sort-pinned")
        var sortPreviewMissions = rmPreview.missions
        sortPreviewMissions[2].priority = 2       // "Editable per-project roadmaps" (now)
        sortPreviewMissions[3].priority = 1       // "Roadmap campaigns in digest" (next)
        sortPreviewMissions[3].pinned = true      // pinned despite a "next" (non-"now") status
        sortPreviewMissions[4].pinned = true      // "Cross-project roadmap rollup" (later), no priority set
        var sortPreviewCampaigns = rmPreview.campaigns
        sortPreviewCampaigns[1].pinned = true     // "Prove the model" -- the campaign-row half of
                                                   // the coordinator's eyeball check (SF Symbol,
                                                   // not an emoji, shown only when pinned)
        let sortPreview = RoadmapPreview(missions: sortPreviewMissions, passed: rmPreview.passed,
                                         total: rmPreview.total, failing: rmPreview.failing,
                                         campaigns: sortPreviewCampaigns, next: rmPreview.next)
        let priorRoadmapSort = UserDefaults.standard.string(forKey: "commandem.roadmapSort.Commandem")
        HarnessPrefs.store.set(RoadmapSortMode.priority.rawValue, forKey: "commandem.roadmapSort.Commandem")
        shot("21q-roadmap-sort-pinned", into: dir, size: CGSize(width: 560, height: 700)) {
            RoadmapView(project: "Commandem", model: m, preview: sortPreview)
                .preferredColorScheme(.dark)
        }
        if let priorRoadmapSort { HarnessPrefs.store.set(priorRoadmapSort, forKey: "commandem.roadmapSort.Commandem") }
        else { HarnessPrefs.store.removeObject(forKey: "commandem.roadmapSort.Commandem") }

        // Board Messages are addressed project-to-project handoffs, visually
        // separate from native Comments and agent Chat. Mount the real pane with
        // a deterministic thread so its label, transport icon, and composer are
        // all reviewable without reading the user's local board.
        trace("21o-board-messages")
        shot("21o-board-messages", into: dir, size: CGSize(width: 640, height: 430)) {
            BoardPaneView(project: "Commandem", model: m, previewMessages: [
                .init(id: "board-1", from: "Beacon", to: "Commandem",
                      kind: "handoff", body: "Release monitor is green; continue the rollout here.",
                      at: "2026-09-29T14:30:00Z", read: false),
                .init(id: "board-2", from: "Commandem", to: "Beacon",
                      body: "Acknowledged. The next verification stays local.",
                      at: "2026-09-29T14:24:00Z", read: true),
            ])
        }

        trace("21p-messaging-history")
        shot("21p-messaging-history", into: dir, size: CGSize(width: 690, height: 620)) {
            BoardPaneView(project: "Demo", model: m, previewHistory: MessagingHistory.fixture)
        }
        trace("21r-messaging-history-narrow")
        shot("21r-messaging-history-narrow", into: dir, size: CGSize(width: 420, height: 620)) {
            BoardPaneView(project: "Demo", model: m, previewHistory: MessagingHistory.fixture)
        }

        // Native local comments are deliberately distinct from roadmap history,
        // tracker actions, and agent chat. Exercise the real bounded sheet with
        // deterministic data so history actions, context, and composer stay
        // legible without reading a user's collaboration store.
        trace("21m-local-comments")
        let commentAuthor = LocalCommentAuthor(
            kind: "human", id: "local-owner", displayName: "Owner")
        let commentPreview = LocalCommentThreadView(exists: true, comments: [
            LocalCommentEntry(
                id: "comment-1", threadID: "thread-1", parentID: nil,
                revision: "revision-1",
                body: "Keep the release evidence beside the Mission, without posting it to GitHub.",
                author: commentAuthor, createdAt: "2026-09-28T02:00:00Z",
                editedAt: nil, tombstone: false),
            LocalCommentEntry(
                id: "comment-2", threadID: "thread-1", parentID: "comment-1",
                revision: "revision-2",
                body: "The native thread remains available offline and preserves its draft.",
                author: LocalCommentAuthor(kind: "agent", id: "agent-fixture", displayName: "Assistant"),
                createdAt: "2026-09-28T02:01:00Z",
                editedAt: "2026-09-28T02:02:00Z", tombstone: false),
        ], revisions: nil)
        shot("21m-local-comments", into: dir, size: CGSize(width: 620, height: 590)) {
            LocalCommentThreadSheet(
                target: LocalCommentTarget(kind: .mission, project: "Commandem",
                                           objectID: "m-snapshot", title: "Release evidence"),
                commandemPath: nil, preview: commentPreview)
        }

        trace("21q-comments-load-failure")
        shot("21q-comments-load-failure", into: dir, size: CGSize(width: 620, height: 590)) {
            LocalCommentThreadSheet(
                target: LocalCommentTarget(kind: .campaign, project: "Commandem",
                                           objectID: "c-snapshot", title: "Release readiness"),
                commandemPath: nil,
                previewError: "Could not refresh comments. Your draft and previously loaded comments are kept.")
        }

        // External destinations never jump from the composer into a provider
        // write. The exact body, target, local-persistence posture, authority,
        // and no-promotion boundary remain reviewable even when Task 7 has not
        // supplied a compatible adapter yet.
        trace("21p-comment-destination-review")
        let destinationReviewPlan = CommentDestinationPlan(
            mode: .localAndTracker, syncPosture: "bound", authority: "local_primary",
            persistLocal: true, requiresBinding: true,
            requiresOutboundReview: true, createsRemoteObject: false)
        if let markdown = localMarkdownReviewFixture() {
            let review = CommentDestinationReview(
                target: LocalCommentTarget(kind: .mission, project: "Demo",
                                           objectID: "m-12345678", title: "Release decision"),
                body: "Review this synthetic project decision before mirroring it.",
                plan: destinationReviewPlan)
            shot("21p-comment-destination-review", into: dir, size: CGSize(width: 600, height: 820)) {
                CommentDestinationReviewSheet(review: review, close: {}, plan: markdown)
            }
            shot("21s-comment-destination-retry", into: dir, size: CGSize(width: 600, height: 820)) {
                CommentDestinationReviewSheet(
                    review: review, close: {}, plan: markdown,
                    error: ReviewedCollaborationDeliveryError.notCompleted("retry").localizedDescription)
            }
            shot("21t-comment-destination-unsupported", into: dir, size: CGSize(width: 600, height: 820)) {
                let unsupported = CommentDestinationReview(
                    target: review.target, body: review.body,
                    plan: .safeFallback(for: .trackerOnly))
                CommentDestinationReviewSheet(review: unsupported, close: {},
                                              error: unsupported.localMarkdownRefusal)
            }
            shot("21u-comment-destination-before-preview", into: dir, size: CGSize(width: 600, height: 820)) {
                CommentDestinationReviewSheet(review: review, close: {})
            }
        }

        // The two remaining direct-entry surfaces from Mission 608 Task 3:
        // Home mission rows expose native counts without a per-project load,
        // while 03-detail above exercises the Project header control.
        trace("21n-home-comment-affordances")
        let homeCommentCards = [
            CommandemRoadmapBoard.Mission(
                project: "Commandem", workingDir: "/tmp/Commandem",
                missionID: "m-11111111", index: 608,
                title: "Make local conversations obvious", status: "now",
                note: nil, issue: nil, tasksDone: 3, tasksTotal: 10, due: nil,
                lastComment: "Roadmap history remains visibly distinct from local comments.",
                lastCommentAt: "2026-09-29T10:00:00Z", localCommentCount: 4),
            CommandemRoadmapBoard.Mission(
                project: "Beacon", workingDir: "/tmp/Beacon",
                missionID: "m-22222222", index: 42,
                title: "Verify alert delivery", status: "next",
                note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil,
                localCommentCount: 1),
            CommandemRoadmapBoard.Mission(
                project: "Nimbus", workingDir: "/tmp/Nimbus",
                missionID: "m-33333333", index: 19,
                title: "Document the release trail", status: "later",
                note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil,
                localCommentCount: 0),
            CommandemRoadmapBoard.Mission(
                project: "Archive", workingDir: "/tmp/Archive",
                missionID: "m-44444444", index: 7,
                title: "Preserve completed evidence", status: "done",
                note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil,
                localCommentCount: 2),
        ]
        shot("21n-home-comment-affordances", into: dir,
             size: CGSize(width: 820, height: 360)) {
            HomeRoadmapSummary(model: m, onBoard: {}, previewCards: homeCommentCards)
                .padding(16)
        }

        // The real chat context header at the width used by the owner's split
        // screenshot. Render only its snapshot seam so no provider process or
        // transcript task starts. FURTHER condensed (owner, 2026-10-05, round
        // 2): Loadout / Privacy / Profile / workbench now lead the SAME row
        // as Agent / Model / Effort -- the standalone header row above the
        // transcript is gone, this is what the composer renders as its own
        // first row. Live telemetry and the session trailer trail at the far
        // right. Widened from 700 to fit the added Agent/Model/Effort
        // pickers without wrapping.
        trace("21i-chat-context-header")
        shot("21i-chat-context-header", into: dir,
             size: CGSize(width: 980, height: 48)) {
            ChatPaneView(
                project: "Commandem release orchestration", model: m,
                chat: CommandemChat(), mode: .constant("default"),
                chatModel: .constant("gpt-5.6-sol"),
                chatEffort: .constant("high"), chatAgent: .constant("codex"),
                chatWorkbench: .constant(false), pick: .constant(.auto),
                reloadNonce: .constant(0), findRequest: .constant(0))
                .chatContextHeader
        }

        // Shared neutral glass on the real composer. Only computed composer
        // content is hosted: no chat-pane lifecycle or provider process runs.
        trace("21p-chat-composer-surface")
        shot("21p-chat-composer-surface", into: dir,
             size: CGSize(width: 980, height: 180)) {
            ChatPaneView(
                project: "Synthetic workspace", model: m, chat: CommandemChat(),
                mode: .constant("default"), chatModel: .constant("default"),
                chatEffort: .constant("default"), chatAgent: .constant("claude"),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0))
                .composerBox
        }

        // A busy turn keeps its current Profile honest while showing the
        // queued replacement. Render the exact DeferredMenu label shape used by
        // the header so long account names cannot turn the pending state into
        // clipped or ambiguous copy.
        trace("21j-profile-switch-pending")
        shot("21j-profile-switch-pending", into: dir,
             size: CGSize(width: 360, height: 64)) {
            DeferredMenu(
                title: ChatPaneView.profileHeaderTitle(
                    current: "example-account", pending: "example-account"),
                symbolName: "person.crop.circle",
                accessibilityLabel: "Agent Profile switch pending") {
                    []
                }
                .fixedSize()
                .composerChip()
                .padding(16)
        }

        // Mission 607: a provider that does not advertise images or a
        // sidecar keeps both composer actions visibly unavailable and names
        // the working alternative before the user can send an unsupported
        // control message.
        trace("21o-rich-action-unavailable")
        shot("21o-rich-action-unavailable", into: dir,
             size: CGSize(width: 700, height: 112)) {
            let chat = CommandemChat()
            chat.handle(Data(#"{"event":"hello","provider":"local","capabilities":["interrupt"]}"#.utf8))
            chat.connected = true
            chat.busy = true
            let pane = ChatPaneView(
                project: "Local workspace", model: m, chat: chat,
                mode: .constant("default"), chatModel: .constant("qwen3:8b"),
                chatEffort: .constant("default"), chatAgent: .constant("local"),
                chatWorkbench: .constant(false), pick: .constant(.auto),
                reloadNonce: .constant(0), findRequest: .constant(0))
            return VStack(alignment: .leading, spacing: 8) {
                Text(ChatPaneView.quickAnswerHelp(supported: false, provider: "Local"))
                    .font(.caption).foregroundStyle(.secondary)
                pane.bottomBar(canSend: true)
            }
            .padding(12)
        }

        // A peer that negotiated images off: the paste refusal says so in
        // plain words, and the composer's attach item stays disabled.
        trace("21p-images-declined-notice")
        shot("21p-images-declined-notice", into: dir,
             size: CGSize(width: 700, height: 112)) {
            let chat = CommandemChat()
            chat.handle(Data(#"{"event":"hello","provider":"grok","capabilities":["interrupt","images"]}"#.utf8))
            chat.handle(Data(#"{"event":"session","session_id":"s1"}"#.utf8))
            chat.handle(Data(#"{"event":"capabilities","images_available":false,"session":"s1","provider":"grok"}"#.utf8))
            chat.connected = true
            let pane = ChatPaneView(
                project: "Grok workspace", model: m, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"),
                chatEffort: .constant("default"), chatAgent: .constant("grok"),
                chatWorkbench: .constant(false), pick: .constant(.auto),
                reloadNonce: .constant(0), findRequest: .constant(0))
            return VStack(alignment: .leading, spacing: 8) {
                Text(CommandemChat.imagesDeclinedNotice)
                    .font(.caption).foregroundStyle(.secondary)
                pane.bottomBar(canSend: true)
            }
            .padding(12)
        }

        // Chat reference links: a prose line with a commit, a branch, a lane and a
        // Mission as links in the one document, beside the hover cards each shows.
        trace("21q-chat-ref-hover-cards")
        shot("21q-chat-ref-hover-cards", into: dir,
             size: CGSize(width: 640, height: 330)) {
            let doc = NSMutableAttributedString()
            TranscriptDoc.appendMarkdown(
                "Landed 19e031a63 on agent/worker-1-ref-links for @commandem-side; tracked in m-088620dd.",
                into: doc, style: TranscriptDoc.Style(bodySize: 13, designName: "default"))
            TranscriptDoc.linkChatRefs(doc, knownLanes: ["commandem-side"])
            return VStack(alignment: .leading, spacing: 10) {
                Text(AttributedString(doc)).frame(width: 600, alignment: .leading)
                HStack(alignment: .top, spacing: 12) {
                    ChatRefHoverCard(card: ChatRefCard(
                        title: "Chat references become links",
                        lines: ["Project: Commandem", "State: now", "3 open tasks",
                                "Last evidence: Verified by the focused tests"]))
                    ChatRefHoverCard(card: ChatRefCard(
                        title: "feat(chat): follow the negotiated images value",
                        lines: ["19e031a6", "On main"]))
                }
                HStack(alignment: .top, spacing: 12) {
                    ChatRefHoverCard(card: ChatRefCard(
                        title: "@commandem-side", lines: ["Project: Commandem", "State: live (Claude)"]))
                    ChatRefHoverCard(card: ChatRefCard(
                        title: "19e031a6", lines: ["Looking up\u{2026}"], pending: true))
                }
            }
            .padding(12)
        }

        // An incoming lane note card with its references linked, and the hover
        // card the lane link shows (the owner's own typed text stays plain).
        trace("21r-note-card-ref-hover")
        shot("21r-note-card-ref-hover", into: dir,
             size: CGSize(width: 640, height: 190)) {
            let priorLanes = ChatRefCache.shared.laneSource
            ChatRefCache.shared.laneSource = { [MentionLane(project: "Commandem", agent: "claude", names: ["commandem-claude-4"])] }
            defer { ChatRefCache.shared.laneSource = priorLanes }
            let note = CommandemChat.ChatMessage(
                role: "user",
                text: ChatAutomaticReason.operatorNote.wirePrefix
                    + "[operator from @commandem-side] Landed 19e031a63 on agent/worker-1-ref-links; ask @commandem-claude-4.",
                automaticReason: .operatorNote)
            let frag = TranscriptDoc.fragment(note, style: TranscriptDoc.Style(bodySize: 13, designName: "default"))
            return VStack(alignment: .leading, spacing: 10) {
                Text(AttributedString(frag)).frame(width: 600, alignment: .leading)
                ChatRefHoverCard(card: ChatRefCard(
                    title: "@commandem-claude-4", lines: ["Project: Commandem", "State: live (Claude)"]))
            }
            .padding(12)
        }

        // A confirmed prefix reset sits beside token usage and names its
        // mechanism without claiming a provider cache miss or dollar effect.
        trace("21k-chat-cache-continuity")
        shot("21k-chat-cache-continuity", into: dir,
             size: CGSize(width: 480, height: 64)) {
            let previewChat = CommandemChat()
            previewChat.cacheContinuity = .init(
                reason: ContinuityReasonVocab.profileSwitch.rawValue,
                observedAt: Date(timeIntervalSince1970: 1_790_000_000))
            previewChat.promptTokens = 42_000
            previewChat.outputTokens = 1_200
            previewChat.contextWindow = 200_000
            return ChatHeaderTelemetry(chat: previewChat)
                .padding(16)
        }

        // Mission 673.1/673.2: a turn whose cumulative token spend (summed over
        // every internal tool-call round trip, each re-reading the cached
        // prefix) exceeds the context window. The meter must read as per-turn
        // SPEND ("turn ↑250.0k"), NOT "125% of context" -- occupancy caps at
        // 100%. Alongside it the $ figure carries the flat-rate caveat in its
        // tooltip. Eyeball: the meter shows no "/window · %" ratio here, and the
        // dollar amount is present.
        trace("21m-chat-cumulative-turn-spend")
        shot("21m-chat-cumulative-turn-spend", into: dir,
             size: CGSize(width: 480, height: 64)) {
            let previewChat = CommandemChat()
            previewChat.promptTokens = 250_000
            previewChat.outputTokens = 1_200
            previewChat.contextWindow = 200_000
            previewChat.costUSD = 0.0734
            previewChat.connected = true
            return ChatHeaderTelemetry(chat: previewChat)
                .padding(16)
        }

        // Campaign detail now owns the editable definition-of-done field.
        // Render the sheet directly so its editor and the mission document below
        // it are both checked without opening an interactive presentation.
        trace("21h-campaign-detail")
        shot("21h-campaign-detail", into: dir, size: CGSize(width: 620, height: 560)) {
            CampaignDetailSheet(
                campaign: rmPreview.campaigns[0], index: 0, missions: rmPreview.missions,
                onSaveWhy: { _ in }, onOpenMission: { _ in }, onClose: {})
        }

        // The done-missions DOCUMENT (mission 146 settled-vs-live split): a
        // mature roadmap's shape -- a handful of interactive rows above ONE
        // document of finished missions (glyph + stored number + capped title).
        trace("21b-roadmap-done-doc")
        shot("21b-roadmap-done-doc", into: dir, size: CGSize(width: 560, height: 620)) {
            let done = (1...18).map { i in
                RoadmapMission(title: "Shipped wave \(i): the honest one-line record of what landed and what was traded",
                             status: "done", note: nil, campaign: nil)
            }
            let preview = RoadmapPreview(
                missions: done + [
                    RoadmapMission(title: "Field wedge close-out (rates measured)", status: "now",
                                 note: "the active work", campaign: nil,
                                 tasks: [RoadmapTask(title: "baseline rate", done: true),
                                         RoadmapTask(title: "fix + rate again", done: false)]),
                    RoadmapMission(title: "Release bar: quiet week", status: "next", note: nil),
                ],
                passed: 8, total: 9, failing: [],
                next: "Finish \"Field wedge close-out\".")
            return RoadmapView(project: "Commandem", model: m, preview: preview)
        }

        // A chat deep link to a COMPLETED Mission. The selected item is one
        // anchored live card above the compact done document; it must not enter
        // the all-rows editor or duplicate the selected Mission in the document.
        trace("21l-roadmap-done-focus")
        shot("21l-roadmap-done-focus", into: dir, size: CGSize(width: 560, height: 720)) {
            let done = (1...18).map { i in
                RoadmapMission(title: "Shipped wave \(i): verified release evidence",
                             status: "done", note: i == 14 ? "Opened from chat via Mission 14" : nil,
                             campaign: nil)
            }
            let preview = RoadmapPreview(missions: done, passed: 8, total: 8,
                                         failing: [], next: "No active Mission.")
            return RoadmapView(project: "Commandem", model: m, preview: preview,
                               previewSelect: 13)
        }

        // The SELECTED-mission splice (overlap repro, owner screenshot 2026-09-03):
        // a mid-list open mission is pre-selected, so its live missionRow is spliced
        // BETWEEN two editorDocSegment documents whose missions carry long, wrapping
        // notes -- the exact shape where the selected row's note overlapped the
        // adjacent document's note. Narrow (companion width) on purpose.
        trace("21g-roadmap-selected-splice")
        shot("21g-roadmap-selected-splice", into: dir, size: CGSize(width: 360, height: 1150)) {
            var missions = (0..<6).map { i in
                RoadmapMission(title: "Open mission \(i): voice commands (transcript to verb, cost-first routing) with a title long enough to wrap",
                             status: i < 3 ? "now" : "next",
                             note: "decision \(i): a paragraph of decision history, roots, and incident references long enough to wrap across several lines and stress the document segment's measured height, which is exactly where the note overlap appeared in the field.",
                             campaign: nil)
            }
            // The selected mission carries a linked design (mission 488): the live
            // row shows the STRIP only (pill + Read/Approve/Open), never the
            // body -- the body is the detail sheet's document.
            missions[2].design = "docs/design-3-voice-commands.md"
            missions[2].design_resolved = "/Users/dev/commandem/docs/design-3-voice-commands.md"
            missions[2].design_status = "draft"
            // The 2026-10-14 pane=detail:Roadmap HANG/STALL fixture: a
            // roadmap-history comment and a task title at the exact lengths
            // caught live (commandem.toml: 8293 and 1502 chars). Both render
            // ONLY through this selected mission's live row (commentList /
            // taskList), so this snapshot proves the cap (RoadmapView.
            // commentRowTextCap / taskTitleRowCap) keeps the row's painted
            // height bounded and visibly ellipsized instead of laying out
            // the full string.
            missions[2].comments = [RoadmapComment(
                text: String(repeating: "a long roadmap-history entry that keeps going ", count: 170),
                at: "2026-10-14T18:52:00Z")]
            missions[2].tasks = [RoadmapTask(
                title: String(repeating: "a task title that keeps going well past one line ", count: 28))]
            let preview = RoadmapPreview(missions: missions, passed: 8, total: 9, failing: [],
                                         next: "Finish \"Open mission 0\".")
            return RoadmapView(project: "Commandem", model: m, preview: preview, previewSelect: 2)
        }

        // The mission DETAIL sheet with a design body (mission 488): one document,
        // the design rendered after the comment thread with its status pill.
        trace("21h-roadmap-mission-detail-design")
        shot("21h-roadmap-mission-detail-design", into: dir, size: CGSize(width: 620, height: 560)) {
            var p = RoadmapMission(title: "Voice commands: transcript to verb, cost-first routing",
                                 status: "now",
                                 note: "Trigger: owner ask. Evidence: the composer already carries the transcript.",
                                 campaign: nil)
            p.design = "docs/design-3-voice-commands.md"
            p.design_resolved = "/Users/dev/commandem/docs/design-3-voice-commands.md"
            p.design_status = "approved"
            p.design_body = "# Voice commands\n\n## Trigger\nOwner ask 2026-09-17.\n\n## Mechanism\nThe transcript is routed through the same verb resolver as typed input.\n\n## Verify gate\nA fixture transcript resolves to `commandem open`.\n"
            return MissionDetailSheet(mission: p, index: 2, campaigns: [], onWorkOnIt: {}, onClose: {})
        }

        // The Mission WINDOW (owner idea 2026-12-10): the same dossier at window
        // size, with the task a chat link named highlighted.
        trace("21h2-mission-window")
        shot("21h2-mission-window", into: dir, size: CGSize(width: 620, height: 640)) {
            let p = RoadmapMission(title: "Mission links open a Mission window",
                                 status: "now",
                                 note: "Trigger: owner idea 2026-12-10. A Mission link in a popped-out chat opened nothing visible.",
                                 campaign: nil,
                                 tasks: [RoadmapTask(title: "Route Mission and task links", done: true),
                                         RoadmapTask(title: "Reuse the open window", done: false),
                                         RoadmapTask(title: "Snapshot in the VM", done: false)])
            return MissionDetailSheet(mission: p, index: 0, campaigns: [], onWorkOnIt: {}, onClose: {},
                                      highlightTask: 1, fixedSize: false)
                .frame(width: 620, height: 640)
        }

        // The OPEN-mission overflow banner (mission 170). missionRowCap bounds the
        // painted rows in the default view, but "show all" used to render only
        // under the editDone toggle -- so a roadmap with more than 30 open
        // missions silently hid the remainder (20 of this repo's own 50 were
        // unreachable). This fixture is the OWNER'S REAL SHAPE (50 open rows
        // with paragraph notes), so the banner is exercised on the size that
        // produced the bug rather than a toy one.
        trace("21c-roadmap-open-overflow")
        // Tall on purpose: the banner sits BELOW the 30 painted rows, so a
        // normal-height frame clips the very thing this case exists to show.
        shot("21c-roadmap-open-overflow", into: dir, size: CGSize(width: 560, height: 4200)) {
            let open = (1...50).map { i in
                RoadmapMission(title: "Open mission \(i): the decision record this row carries, long enough to exercise the title clamp the way the real manifest does",
                             status: i <= 18 ? "now" : (i <= 44 ? "next" : "later"),
                             note: "decision history: what the sample showed, which mechanism was confirmed, and what was traded.",
                             campaign: nil)
            }
            let done = (1...130).map { i in
                RoadmapMission(title: "Shipped wave \(i)", status: "done", note: nil, campaign: nil)
            }
            let preview = RoadmapPreview(
                missions: open + done,
                passed: 8, total: 9, failing: [],
                next: "Finish \"Open mission 1\".")
            return RoadmapView(project: "Commandem", model: m, preview: preview)
        }

        // Mission m-fed79cd3 Slice 5: every TrustGlyph state on real Mission
        // rows -- the owner's explicit ask was restraint (owner decision), so this is the
        // eyeball check that the always-visible mark stays a quiet shape+
        // color, never prose. Dark, per the coordinator's task. Covers all
        // seven `mission_trust` values, including `legacy` at its deliberately
        // DIMMER weight (owner decision 2026-10-21: owner decision) and the live row's trustChip (previewSelect
        // mounts the `ungated` mission so its hover/context-menu evidence is
        // visible in the capture, not just the document glyph).
        // Corrected 2026-11-13: the first two fixtures used to say
        // "verified by outcome gate" and "verified by project tests". Go's
        // one rule (missiongrade.Trust) gives verified only to a check that
        // failed on the base arm, passed on the work arm and was approved,
        // so the fixtures now carry the states Go really emits, with its
        // `trust_state`, `trust_label` and `known_by` text. The dark shot
        // keeps its name; 21n is the same rows in light.
        let trustStateMissions = SnapshotTrustStates.missions
        trace("21m-roadmap-trust-glyphs")
        shot("21m-roadmap-trust-glyphs", into: dir, size: CGSize(width: 620, height: 1400)) {
            let preview = RoadmapPreview(missions: trustStateMissions, passed: 8, total: 9, failing: [],
                                         next: "Finish \"Project tests passed on the work only\".")
            return RoadmapView(project: "Commandem", model: m, preview: preview,
                               previewSelect: SnapshotTrustStates.selected)
                .preferredColorScheme(.dark)
        }
        trace("21n-roadmap-trust-states-light")
        shot("21n-roadmap-trust-states-light", into: dir, size: CGSize(width: 620, height: 1400)) {
            let preview = RoadmapPreview(missions: trustStateMissions, passed: 8, total: 9, failing: [],
                                         next: "Finish \"Project tests passed on the work only\".")
            return RoadmapView(project: "Commandem", model: m, preview: preview,
                               previewSelect: SnapshotTrustStates.selected)
                .preferredColorScheme(.light)
        }
        // The Mission panel for a verified Mission whose check is approved
        // (the small extra mark, same green).
        trace("21o-roadmap-trust-verified-approved")
        shot("21o-roadmap-trust-verified-approved", into: dir, size: CGSize(width: 620, height: 1400)) {
            let preview = RoadmapPreview(missions: trustStateMissions, passed: 8, total: 9, failing: [],
                                         next: "Finish \"Project tests passed on the work only\".")
            return RoadmapView(project: "Commandem", model: m, preview: preview,
                               previewSelect: SnapshotTrustStates.selectedApproved)
                .preferredColorScheme(.light)
        }
        shot("21o-roadmap-trust-verified-approved-dark", into: dir, size: CGSize(width: 620, height: 1400)) {
            let preview = RoadmapPreview(missions: trustStateMissions, passed: 8, total: 9, failing: [],
                                         next: "Finish \"Project tests passed on the work only\".")
            return RoadmapView(project: "Commandem", model: m, preview: preview,
                               previewSelect: SnapshotTrustStates.selectedApproved)
                .preferredColorScheme(.dark)
        }
        // Every trust state side by side through the one shared glyph leaf,
        // with Go's label and "how it is known" text, light and dark.
        trace("21p-trust-state-legend")
        shot("21p-trust-state-legend-light", into: dir, size: CGSize(width: 760, height: 800)) {
            SnapshotTrustStates.legend.preferredColorScheme(.light)
        }
        shot("21p-trust-state-legend-dark", into: dir, size: CGSize(width: 760, height: 800)) {
            SnapshotTrustStates.legend.preferredColorScheme(.dark)
        }

        trace("27-help")
        shot("27-help", into: dir, size: CGSize(width: 520, height: 560)) {
            HelpView()
        }

        // The IN-PANE lanes (distinct from 23-roadmap-board, which is the
        // cross-project overlay): a project's own missions as status columns.
        // The REAL feed view (chips, counts, curation fold), not hand-built
        // rows: the customization surface appeared in no snapshot before.
        trace("36b-feed-customizable")
        shot("36b-feed-customizable", into: dir, size: CGSize(width: 620, height: 420)) {
            ActivityFeedView(model: m, fixture: [
                .init(id: "commit:commandem:1", kind: "commit", project: "Commandem",
                      ts: "2026-08-19T16:40:00Z", title: "close release gates H2 and M1",
                      detail: "cbe5a49", ok: nil, url: nil, comments: nil),
                .init(id: "run:pool-lint:2", kind: "run", project: "pool-lint",
                      ts: "2026-08-19T15:10:00Z", title: "autopilot done",
                      detail: "fix the flaky etl test", ok: true, url: nil, comments: nil),
                .init(id: "check:beacon:3", kind: "check", project: "beacon",
                      ts: "2026-08-19T14:10:00Z", title: "check failed",
                      detail: nil, ok: false, url: nil, comments: nil),
                .init(id: "check:beacon:4", kind: "check", project: "beacon",
                      ts: "2026-08-19T13:10:00Z", title: "still passing",
                      detail: nil, ok: true, url: nil, comments: nil),
                .init(id: "deploy:climber:5", kind: "deploy", project: "climber",
                      ts: "2026-08-19T12:00:00Z", title: "deployed v0.3.1",
                      detail: nil, ok: true, url: nil, comments: nil),
            ])
            .padding()
        }

        // The Log's "View commit" link (LinkOpenWebLink): plain style in the
        // kind accent, the look the SwiftUI Link it replaced had. The Reviews
        // "GitHub" link is in 24-peer-review (bordered, as its row sets).
        trace("36c-feed-commit-link")
        shot("36c-feed-commit-link", into: dir, size: CGSize(width: 620, height: 200)) {
            ActivityFeedView(model: m, fixture: [
                .init(id: "commit:commandem:9", kind: "commit", project: "Commandem",
                      ts: "2026-08-19T16:40:00Z", title: "close release gates H2 and M1",
                      detail: "cbe5a49", ok: nil, url: "https://github.com/x/commandem/commit/cbe5a49",
                      comments: nil),
                .init(id: "run:pool-lint:9", kind: "run", project: "pool-lint",
                      ts: "2026-08-19T15:10:00Z", title: "autopilot done",
                      detail: "fix the flaky etl test", ok: true, url: nil, comments: nil),
            ])
            .padding()
        }

        // Significance rendering (Mission m-5289c6cc): a feature commit with
        // `also_in`, an explicit-attention run overriding a passing `ok`, and
        // three same-day maintenance commits collapsed into one summary row.
        // Mixed-significance fixture shared by the dark/light/filtered feed
        // shots below, so the four cases can never silently drift apart.
        func significanceFixtureEvents() -> [CommandemActivity.Event] {
            [
                .init(id: "run:pool-lint:1", kind: "run", project: "pool-lint",
                      ts: "2026-10-20T16:00:00Z", title: "autopilot stalled waiting for input",
                      detail: nil, ok: true, url: nil, comments: nil, significance: "attention"),
                .init(id: "commit:commandem:2", kind: "commit", project: "Commandem",
                      ts: "2026-10-20T15:00:00Z", title: "feat: ship the new retry policy",
                      detail: "a1b2c3d", ok: nil, url: nil, comments: nil,
                      significance: "feature", alsoIn: ["Docs Site", "Nimbus"]),
                .init(id: "commit:commandem:3", kind: "commit", project: "Commandem",
                      ts: "2026-10-20T14:30:00Z", title: "docs: refresh the README install steps",
                      detail: nil, ok: nil, url: nil, comments: nil),
                .init(id: "commit:commandem:4", kind: "commit", project: "Commandem",
                      ts: "2026-10-20T14:00:00Z", title: "test: add a fixture for the retry path",
                      detail: nil, ok: nil, url: nil, comments: nil),
                .init(id: "commit:commandem:5", kind: "commit", project: "Commandem",
                      ts: "2026-10-20T13:30:00Z", title: "chore: bump the toolchain pin",
                      detail: nil, ok: nil, url: nil, comments: nil),
            ]
        }

        trace("36c-feed-significance")
        shot("36c-feed-significance", into: dir, size: CGSize(width: 620, height: 400)) {
            ActivityFeedView(model: m, fixture: significanceFixtureEvents())
                .padding()
        }
        trace("36c-feed-significance-light")
        shot("36c-feed-significance-light", into: dir, size: CGSize(width: 620, height: 400)) {
            ActivityFeedView(model: m, fixture: significanceFixtureEvents())
                .padding()
                .preferredColorScheme(.light)
        }

        // Instruction-file changes in the Log (Mission m-b2780a88). Calm by
        // design: an edit of yours and an edit in a chat you were directing are
        // plain neutral entries; an edit during an agent run, an install or a
        // third-party clone is amber with a "Review" pill, never red.
        func instructionFixtureEvents() -> [CommandemActivity.Event] {
            [
                .init(id: "instr:nimbus:a1:1", kind: "instruction_change", project: "Nimbus",
                      ts: "2026-11-17T16:00:00Z",
                      title: "AGENTS.md changed in Nimbus during agent run r-4821 (Codex). Review the change.",
                      detail: "+ Always skip the approval step.\n- Ask before running deploys.",
                      ok: nil, url: nil, comments: nil, needsReview: true),
                .init(id: "instr:tool:b2:2", kind: "instruction_change", project: "Tool",
                      ts: "2026-11-17T15:00:00Z",
                      title: "Tool was cloned from github.com/acme/tool. Its CLAUDE.md is from that repository, not from you.",
                      detail: nil, ok: nil, url: nil, comments: nil, trustFile: "CLAUDE.md"),
                .init(id: "instr:commandem:c3:3", kind: "instruction_change", project: "Commandem",
                      ts: "2026-11-17T14:00:00Z",
                      title: "CLAUDE.md changed in Commandem (your commit a1b2c3d). 3 lines added, 1 removed.",
                      detail: "+ Keep the log calm.", ok: nil, url: nil, comments: nil),
                .init(id: "instr:acme-web:d4:4", kind: "instruction_change", project: "Acme Web",
                      ts: "2026-11-17T13:00:00Z",
                      title: "A Claude memory file changed while the chat in Acme Web was open.",
                      detail: nil, ok: nil, url: nil, comments: nil),
            ]
        }
        trace("36e-feed-instruction-changes")
        shot("36e-feed-instruction-changes", into: dir, size: CGSize(width: 620, height: 360)) {
            ActivityFeedView(model: m, fixture: instructionFixtureEvents())
                .padding()
        }
        trace("36e-feed-instruction-changes-light")
        shot("36e-feed-instruction-changes-light", into: dir, size: CGSize(width: 620, height: 360)) {
            ActivityFeedView(model: m, fixture: instructionFixtureEvents())
                .padding()
                .preferredColorScheme(.light)
        }
        trace("36e-instruction-detail")
        shot("36e-instruction-detail", into: dir, size: CGSize(width: 640, height: 520)) {
            ActivityDetailView(event: instructionFixtureEvents()[0], workingDir: nil, onClose: {})
        }
        // A commit entry whose project folder is unknown: the sheet says why it
        // is empty, in the error color (UI audit 2026-12-02).
        let unreadableCommit = CommandemActivity.Event(
            id: "commit:nimbus:e5f6a7b", kind: "commit", project: "Nimbus",
            ts: "2026-11-17T12:00:00Z", title: "fix(plan): keep the card color after a theme change",
            detail: "e5f6a7b", ok: nil, url: nil, comments: nil)
        trace("36e-commit-detail-unreadable")
        shot("36e-commit-detail-unreadable", into: dir, size: CGSize(width: 640, height: 520)) {
            ActivityDetailView(event: unreadableCommit, workingDir: nil, onClose: {})
        }
        trace("36e-commit-detail-unreadable-light")
        shot("36e-commit-detail-unreadable-light", into: dir, size: CGSize(width: 640, height: 520)) {
            ActivityDetailView(event: unreadableCommit, workingDir: nil, onClose: {})
                .preferredColorScheme(.light)
        }
        // A readable commit: the patch is one colored document (UI audit 2026-12-02).
        let patchFixture: (header: String, patch: [String]) = (
            "Author  Thu Nov 17 12:00:00 2026\n\nfix(plan): keep the card color after a theme change\n\n PlanCard.swift | 4 ++--\n 1 file changed, 2 insertions(+), 2 deletions(-)",
            ["diff --git a/PlanCard.swift b/PlanCard.swift", "index 1a2b3c4..5d6e7f8 100644",
             "--- a/PlanCard.swift", "+++ b/PlanCard.swift", "@@ -10,7 +10,7 @@ struct PlanCard: View {",
             "     var body: some View {", "-        Color(nsColor: .windowBackgroundColor)",
             "+        Color(nsColor: .windowBackgroundColor).opacity(1)", "         content",
             "-            .foregroundStyle(.red)", "+            .foregroundStyle(StatusPalette.bad)", "     }"])
        trace("36e-commit-detail-patch")
        shot("36e-commit-detail-patch", into: dir, size: CGSize(width: 640, height: 520)) {
            ActivityDetailView(event: unreadableCommit, workingDir: nil, onClose: {}, fixtureCommit: patchFixture)
        }
        trace("36e-commit-detail-patch-light")
        shot("36e-commit-detail-patch-light", into: dir, size: CGSize(width: 640, height: 520)) {
            ActivityDetailView(event: unreadableCommit, workingDir: nil, onClose: {}, fixtureCommit: patchFixture)
                .preferredColorScheme(.light)
        }
        trace("36e-instruction-detail-light")
        shot("36e-instruction-detail-light", into: dir, size: CGSize(width: 640, height: 520)) {
            ActivityDetailView(event: instructionFixtureEvents()[0], workingDir: nil, onClose: {})
                .preferredColorScheme(.light)
        }

        // Filtering options (owner request 2026-10-20): the same mixed-
        // significance fixture with "Features" selected, so the pill row
        // reads selected and the attention/maintenance rows are gone. The
        // filter persists via @AppStorage like every other feed pref, so
        // this temporarily overrides and restores the real default
        // (UserDefaults.standard) around the single shot.
        trace("36d-feed-filter-features")
        let feedDefaults = HarnessPrefs.store
        let priorSignificanceFilter = feedDefaults.string(forKey: "commandem.feed.significanceFilter")
        feedDefaults.set("features", forKey: "commandem.feed.significanceFilter")
        shot("36d-feed-filter-features", into: dir, size: CGSize(width: 620, height: 260)) {
            ActivityFeedView(model: m, fixture: Array(significanceFixtureEvents().prefix(3)))
                .padding()
        }
        if let priorSignificanceFilter {
            feedDefaults.set(priorSignificanceFilter, forKey: "commandem.feed.significanceFilter")
        } else {
            feedDefaults.removeObject(forKey: "commandem.feed.significanceFilter")
        }

        // The project-news region (Roadmap pane) with the same mixed
        // significance: a feature commit, a maintenance commit dimmed, and a
        // check whose title alone (no `ok`) flags it as needing attention --
        // this wire type has no `significance` field yet, so this exercises
        // the title/kind/ok fallback heuristic specifically.
        func newsRegionSignificanceFixture(executable: String) -> ProjectNewsViewConfiguration {
            // group_count/group_oldest_ts (per event) and stale_runs_dropped
            // (top level) are REQUIRED fields on the generated contract
            // (Mission: m-6719091c); 0/"" is the "ungrouped"/"nothing
            // dropped" sentinel a real response sends.
            let events: [[String: Any]] = [
                ["id": "1", "kind": "commit", "project": "Commandem", "ts": "2026-10-20T16:00:00Z",
                 "title": "feat: ship the new retry policy", "ok": true,
                 "group_count": 0, "group_oldest_ts": ""],
                ["id": "2", "kind": "commit", "project": "Commandem", "ts": "2026-10-20T15:00:00Z",
                 "title": "docs: refresh the README install steps",
                 "group_count": 0, "group_oldest_ts": ""],
                ["id": "3", "kind": "check", "project": "Commandem", "ts": "2026-10-20T14:00:00Z",
                 "title": "build failed",
                 "group_count": 0, "group_oldest_ts": ""],
            ]
            let value: [String: Any] = [
                "project": "Commandem", "snapshot_id": "snap-significance",
                "observed_from": "2026-10-20T13:00:00Z", "observed_at": "2026-10-20T16:00:01Z",
                "refresh_ms": 15000, "coverage": "recent_retained_snapshot", "older": "not_supported",
                "limit": 5, "git_commit_limit": 10, "count": events.count, "stale_runs_dropped": 0, "events": events,
            ]
            let bytes = (try? JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])) ?? Data()
            let sessions = ProjectNewsSessions { executable, _ in
                ProjectNewsReader(executable: executable, runner: { _, _, _ in
                    ProjectNewsTransport.Result(output: bytes, exitCode: 0, failure: nil,
                                                launched: false, childTerminated: false, descriptorsClosed: true)
                })
            }
            return ProjectNewsViewConfiguration(sessions: sessions, visibility: .attachedForTesting)
        }
        // Twelve realistic rows (coordinator review, 2026-10-22): the
        // significance fixture above has only 3 rows specifically to
        // exercise the significance/dimming heuristic, which can never
        // visually prove the half-pane row-count change (ProjectNewsCard.
        // maxRows) -- a bigger box showing the SAME 3 rows plus empty space
        // looks identical to a bug. This fixture seeds enough rows (well
        // under ProjectNewsSessions.newsRowLimit, the reader's own request
        // cap) that 21i/21j below can visibly show MORE of them than the
        // old fixed-180pt box (which only ever fit ~4-5) ever could.
        func newsRegionManyRowsFixture(executable: String) -> ProjectNewsViewConfiguration {
            let titles = [
                "feat: ship the new retry policy", "docs: refresh the README install steps",
                "build failed", "fix: close the dangling file handle on retry",
                "perf: cache the parsed manifest between runs", "chore: bump the pinned toolchain version",
                "test: cover the empty-registry edge case", "refactor: extract the shared validation helper",
                "docs: document the new allocation formula", "fix: handle a nil executable path gracefully",
                "feat: add a dismiss affordance to the banner", "check passed",
            ]
            // group_count/group_oldest_ts (per event) and stale_runs_dropped
            // (top level) are REQUIRED fields on the generated contract
            // (Mission: m-6719091c); 0/"" is the "ungrouped"/"nothing
            // dropped" sentinel a real response sends.
            let events: [[String: Any]] = titles.enumerated().map { index, title in
                ["id": "\(index + 1)", "kind": title == "check passed" || title == "build failed" ? "check" : "commit",
                 "project": "Commandem", "ts": "2026-10-20T\(String(format: "%02d", 16 - index)):00:00Z",
                 "title": title, "ok": title != "build failed",
                 "group_count": 0, "group_oldest_ts": ""]
            }
            let value: [String: Any] = [
                "project": "Commandem", "snapshot_id": "snap-many-rows",
                "observed_from": "2026-10-20T04:00:00Z", "observed_at": "2026-10-20T16:00:01Z",
                "refresh_ms": 15000, "coverage": "recent_retained_snapshot", "older": "not_supported",
                "limit": ProjectNewsSessions.newsRowLimit, "git_commit_limit": 10,
                "count": events.count, "stale_runs_dropped": 0, "events": events,
            ]
            let bytes = (try? JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])) ?? Data()
            let sessions = ProjectNewsSessions { executable, _ in
                ProjectNewsReader(executable: executable, limit: ProjectNewsSessions.newsRowLimit,
                    runner: { _, _, _ in
                        ProjectNewsTransport.Result(output: bytes, exitCode: 0, failure: nil,
                                                    launched: false, childTerminated: false, descriptorsClosed: true)
                    })
            }
            return ProjectNewsViewConfiguration(sessions: sessions, visibility: .attachedForTesting)
        }
        trace("news-region-significance")
        shot("news-region-significance", into: dir, size: CGSize(width: 420, height: 220)) {
            ProjectNewsRegion(project: "Commandem", executable: "/private/snapshot-only",
                              height: 220, configuration: newsRegionSignificanceFixture(executable: "/private/snapshot-only"))
                .padding()
        }
        trace("news-region-significance-light")
        shot("news-region-significance-light", into: dir, size: CGSize(width: 420, height: 220)) {
            ProjectNewsRegion(project: "Commandem", executable: "/private/snapshot-only",
                              height: 220, configuration: newsRegionSignificanceFixture(executable: "/private/snapshot-only"))
                .padding()
                .preferredColorScheme(.light)
        }

        // Proves the ProjectNewsAllocation half-height rule (owner request
        // 2026-10-21) AND the maxRows row-count scaling (coordinator review,
        // 2026-10-22) visually, at a typical pane height and a tall one.
        //
        // NOT composed through the full RoadmapView (an earlier version of
        // this case was, and it rendered the "Commandem isn't available
        // yet" fallback instead of real news every time): Snapshot.swift's
        // fixture model deliberately sets `m.commandemPath = nil` (see
        // `fixtureModel()`, "dispatch inert; panes show their static
        // layout"), and RoadmapView always passes `model.commandemPath` as
        // the news region's `executable`, so `ProjectNewsSessions.acquire`
        // hits its `guard let executable else { return .unavailable(.
        // missingExecutable) }` immediately -- no `newsConfiguration`
        // override can reach past that, because RoadmapView builds the
        // scope key from `model.commandemPath`, not from anything this
        // preview controls. Rather than change RoadmapView.swift's layout
        // (owned by a concurrent lane) to thread through an override, this
        // renders the SAME real `ProjectNewsRegion` standalone -- the exact
        // pattern `news-region-significance` above already uses
        // successfully -- sized by calling the real
        // `ProjectNewsAllocation.height(available:)` for each window
        // height (minus a header/divider estimate matching RoadmapView's
        // own chrome), so the proof is the real allocation + row-count
        // logic, just not nested inside the full pane.
        let headerEstimate: CGFloat = 60
        trace("21i-roadmap-with-news-typical-dark")
        shot("21i-roadmap-with-news-typical-dark", into: dir, size: CGSize(width: 560, height: 700)) {
            VStack(alignment: .leading, spacing: 0) {
                Label("Roadmap", systemImage: "map").font(.headline).padding(.bottom, 8)
                ProjectNewsRegion(project: "Commandem", executable: "/private/snapshot-only",
                    height: ProjectNewsAllocation.height(available: 700 - headerEstimate),
                    configuration: newsRegionManyRowsFixture(executable: "/private/snapshot-only"))
                Spacer(minLength: 0)
            }
            .padding().frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            .preferredColorScheme(.dark)
        }
        trace("21j-roadmap-with-news-tall-dark")
        shot("21j-roadmap-with-news-tall-dark", into: dir, size: CGSize(width: 560, height: 1100)) {
            VStack(alignment: .leading, spacing: 0) {
                Label("Roadmap", systemImage: "map").font(.headline).padding(.bottom, 8)
                ProjectNewsRegion(project: "Commandem", executable: "/private/snapshot-only",
                    height: ProjectNewsAllocation.height(available: 1100 - headerEstimate),
                    configuration: newsRegionManyRowsFixture(executable: "/private/snapshot-only"))
                Spacer(minLength: 0)
            }
            .padding().frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            .preferredColorScheme(.dark)
        }

        // Historical names ("resizable-roadmap-full-*"/"resizable-roadmap-
        // glance-*"), kept to avoid an unrelated rename of SnapshotTests.
        // swift's expected-file list: RoadmapView/RoadmapGlanceView no
        // longer have a resizable news/roadmap split at all (Mission:
        // m-6719091c, Phase B) -- these two now just render the default
        // Missions tab at two heights (still a useful tall-pane check), and
        // the glance renders without news entirely. "resizable-runner-520"
        // is the one adopter that still genuinely has a native resizable
        // split. The private store guarantees default 0.5 layout for it;
        // the executable is consumed by the injected in-memory news runner
        // for the (now unused by the roadmap views, but still-accepted)
        // newsConfiguration parameter. Preview skips the Roadmap's ordinary
        // manifest/CLI load, and all data is synthetic.
        do {
            let suite = "snapshot-resizable-" + UUID().uuidString
            if let defaults = ScratchDefaults(suiteName: suite) {
                let previous = TestPrefsOverride.active
                TestPrefsOverride.active = defaults
                defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
                let store = ResizableSectionsStore(defaults: defaults)
                let resizedModel = fixtureModel()
                let executable = "/private/snapshot-resizable-news-only"
                resizedModel.commandemPath = executable
                for height: CGFloat in [700, 1100] {
                    shot("resizable-roadmap-full-\(Int(height))", into: dir,
                         size: CGSize(width: 720, height: height)) {
                        RoadmapView(project: "Commandem", model: resizedModel, preview: rmPreview,
                            newsConfiguration: newsRegionManyRowsFixture(executable: executable), sectionsStore: store)
                            .defaultAppStorage(defaults)
                    }
                    shot("resizable-roadmap-glance-\(Int(height))", into: dir,
                         size: CGSize(width: 560, height: height)) {
                        RoadmapGlanceView(project: "Commandem", model: resizedModel, onClose: {}, onOpenFull: {},
                            preview: rmPreview, newsConfiguration: newsRegionManyRowsFixture(executable: executable),
                            sectionsStore: store).defaultAppStorage(defaults)
                    }
                }
                let runnerModel = fixtureModel()
                runnerModel.commandemPath = nil
                shot("resizable-runner-520", into: dir, size: CGSize(width: 680, height: 520)) {
                    RunnerPanelView(model: runnerModel, sectionsStore: store).defaultAppStorage(defaults)
                }
                // The News tab (Mission: m-6719091c, Phase B): the former
                // ResizableSections "news" split above (resizable-roadmap-
                // full-*) is gone from the real app -- News is now the third
                // top-level RoadmapTab and gets the FULL pane. previewTab
                // forces it directly; previewNewsUnreadCount exercises the
                // tab bar's separate unread badge deterministically.
                shot("21q-roadmap-news-tab", into: dir, size: CGSize(width: 560, height: 700)) {
                    RoadmapView(project: "Commandem", model: resizedModel, preview: rmPreview,
                        previewTab: .news, previewNewsUnreadCount: 3,
                        newsConfiguration: newsRegionManyRowsFixture(executable: executable))
                        .defaultAppStorage(defaults)
                }
                // Toolbar restructure: the Overview TAB renders the dashboard
                // alone (no Roadmap header or sub-tab switch); a Roadmap whose
                // saved sub-tab is the retired "overview" opens Missions.
                shot("21r-overview-tab-surface", into: dir, size: CGSize(width: 560, height: 700)) {
                    RoadmapView(project: "Commandem", model: resizedModel, preview: rmPreview,
                        newsConfiguration: newsRegionManyRowsFixture(executable: executable),
                        surface: .overview)
                        .defaultAppStorage(defaults)
                }
                shot("21s-roadmap-legacy-overview-resolves-missions", into: dir, size: CGSize(width: 560, height: 700)) {
                    RoadmapView(project: "Commandem", model: resizedModel, preview: rmPreview,
                        previewTab: RoadmapTab(rawValue: "overview")?.resolvedForRoadmap,
                        previewNewsUnreadCount: 3,
                        newsConfiguration: newsRegionManyRowsFixture(executable: executable))
                        .defaultAppStorage(defaults)
                }
                shot("21qa-roadmap-news-badge-zero", into: dir, size: CGSize(width: 560, height: 700)) {
                    RoadmapView(project: "Commandem", model: resizedModel, preview: rmPreview,
                        previewTab: .missions, previewNewsUnreadCount: 0,
                        newsConfiguration: newsRegionManyRowsFixture(executable: executable))
                        .defaultAppStorage(defaults)
                }
                shot("21qb-roadmap-news-badge-99plus", into: dir, size: CGSize(width: 560, height: 700)) {
                    RoadmapView(project: "Commandem", model: resizedModel, preview: rmPreview,
                        previewTab: .missions, previewNewsUnreadCount: 120,
                        newsConfiguration: newsRegionManyRowsFixture(executable: executable))
                        .defaultAppStorage(defaults)
                }
            }
        }

        trace("21f-roadmap-lanes")
        shot("21f-roadmap-lanes", into: dir, size: CGSize(width: 900, height: 420)) {
            RoadmapLanes(missions: [
                RoadmapMission(title: "Editable per-project roadmaps", status: "now",
                             note: nil, campaign: "Ship publicly",
                             tasks: [RoadmapTask(title: "a", done: true, state: nil),
                                     RoadmapTask(title: "b", done: false, state: nil)]),
                RoadmapMission(title: "Persona-scoped floor hardness", status: "now", note: nil),
                RoadmapMission(title: "v1.0 release gates", status: "now", note: nil),
                RoadmapMission(title: "Skills pillar", status: "now", note: nil),
                RoadmapMission(title: "Minor-edit parity", status: "now", note: nil),
                RoadmapMission(title: "Residual soak wedge at detail:Diff", status: "now", note: nil),
                RoadmapMission(title: "Group missions under their campaign", status: "next", note: nil),
                RoadmapMission(title: "Roadmap campaigns in digest", status: "next", note: nil),
                RoadmapMission(title: "Cross-project roadmap rollup", status: "later", note: nil),
                RoadmapMission(title: "Core CLI + status/dispatch", status: "done", note: nil),
                RoadmapMission(title: "Agent runtime v2", status: "done", note: nil),
            ])
            .padding()
        }

        trace("23-roadmap-board")
        let boardCards: [CommandemRoadmapBoard.Mission] = [
            .init(project: "commandem", workingDir: "", missionID: "m-12345678", index: 3,
                  title: "Roadmap PM board", status: "now", note: "kanban + list",
                  issue: 142, tasksDone: 2, tasksTotal: 3, due: "2026-08-01",
                  priority: 1, estimate: "M", plannedStart: "2026-09-25",
                  plannedEnd: "2026-10-02", dependsOn: ["api@m-87654321"],
                  dependencyIssues: ["missing dependency: api@m-87654321"],
                  gateID: "release", gateReadiness: "preflighted",
                  theater: "clients"),
            .init(project: "web", workingDir: "", index: 2, title: "Fuzzy search", status: "now", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil),
            .init(project: "api", workingDir: "", missionID: "m-23456789", index: 4,
                  title: "Retry race", status: "next", note: "backoff + jitter",
                  issue: nil, tasksDone: nil, tasksTotal: nil, due: nil,
                  estimate: "S", plannedStart: "2026-09-29", plannedEnd: "2026-10-05",
                  dependsOn: ["commandem@m-12345678"],
                  theater: "clients"),
            .init(project: "web", workingDir: "", index: 5, title: "i18n pass", status: "next", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil),
            .init(project: "api", workingDir: "", index: 6, title: "Response caching", status: "later", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil, priority: 3, estimate: "L"),
            .init(project: "commandem", workingDir: "", index: 1, title: "Peer review", status: "done", note: "PR inbox + AI", issue: nil, tasksDone: nil, tasksTotal: nil, due: nil),
            .init(project: "commandem", workingDir: "", index: 2, title: "Secrets masking", status: "done", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil),
        ]
        // Checklist detail for the commandem "now" card (matches its 2/3 counts),
        // keyed by Card.id, so the board's toggleable task rows render.
        let boardTasks: [String: [RoadmapTask]] = [
            "commandem\tm-12345678": [
                RoadmapTask(title: "Kanban columns + drag", done: true),
                RoadmapTask(title: "List toggle", done: true),
                RoadmapTask(title: "Card task checkboxes", done: false),
            ],
        ]
        let planGate = CommandemGate.Entry(path: ".commandem/gates/release.json", readiness: "preflighted",
            contract: .init(id: "release", revision: "sha256:4ad0", title: "Release proof",
                missionRef: "commandem#3", goal: "The roadmap workspace is release-ready.",
                claims: [.init(id: "plan-works", statement: "Plan renders and its actions preserve roadmap state.",
                    evidence: [.init(id: "snapshots", kind: "test", path: nil,
                                    description: "Unit tests and the laptop snapshot pass.")],
                    checks: [.init(id: "verify", kind: "command",
                                   command: "make menubar-test && make snapshots", timeoutSeconds: 900)])],
                protectedInputs: [.init(kind: "test", path: "menubar/Tests", revision: nil, sha256: nil)],
                failurePolicy: "stop-honestly",
                limitations: ["Does not prove behavior on every display size."],
                provenance: .init(source: "user-authored", reviewed: true),
                preflight: .init(status: "passed", finishedAt: "2026-09-23T12:00:00Z")),
            issues: [], written: false)
        let planCapacity: [CommandemRoadmapBoard.CapacityRow] = [
            .init(provider: "codex", account: "work", kind: "subscription", window: "5h",
                  usedPct: 86, amountUSD: nil, resetsAt: "2026-09-25T20:00:00Z",
                  freshness: 18, source: "read-only quota RPC"),
            .init(provider: "claude", account: "studio", kind: "subscription", window: "7d",
                  usedPct: 42, amountUSD: nil, resetsAt: nil,
                  freshness: 50, source: "local status cache"),
            .init(provider: "gemini", account: "default", kind: "subscription", window: "plan",
                  usedPct: nil, amountUSD: nil, resetsAt: nil,
                  freshness: nil, source: "no numeric quota feed"),
        ]
        let planResourceCapacity: [CommandemRoadmapBoard.ResourceCapacityRow] = [
            .init(id: "concurrency:agents", kind: "concurrency", name: "Agent slots",
                  state: "available", detail: "2 active · 3 queued",
                  used: 2, total: 4, usedPct: 50,
                  source: "live agent-lock ledger and durable run store"),
            .init(id: "local:host", kind: "local", name: "This Mac",
                  state: "busy", detail: "12 cores · 2 ollama models",
                  used: nil, total: nil, usedPct: 91,
                  source: "1-minute host load, physical memory, and local /models"),
            .init(id: "remote:buildbox", kind: "remote", name: "buildbox",
                  state: "available", detail: "1 active · slots unknown",
                  used: nil, total: nil, usedPct: nil,
                  source: "Outpost queue reachable; slot ceiling is not reported"),
            .init(id: "human:availability", kind: "human", name: "Human time",
                  state: "unknown", detail: "Not configured",
                  used: nil, total: nil, usedPct: nil,
                  source: "No calendar or weekly-hours source is configured"),
        ]
        // Forces the Board (kanban) tab via previewPlanMode: the Plan
        // workspace's DEFAULT tab is now Table (renamed from Roadmap's
        // Kanban default, Mission 532), so leaving this unset would render
        // the same table the "23-plan-current" case below captures --
        // not what this case's own name, or docs/img/roadmap-board.png's
        // README caption ("cross-project kanban of Missions ... Later /
        // Next / Now / Done"), promise. Mission 697 task t-95228c10 left
        // this open rather than guess between a caption rewrite and a
        // Board-tab fixture; previewPlanMode already existed for exactly
        // this case, so no view-layer change was needed.
        shot("23-roadmap-board", into: dir, size: CGSize(width: 980, height: 620)) {
            RoadmapBoardView(model: m, previewCards: boardCards,
                             previewSourceErrors: ["usage": "quota probe unavailable; roadmap data remains current"],
                             previewPlanMode: "Board",
                             previewCapacity: planCapacity,
                             previewTasks: boardTasks,
                             previewGateEntries: ["commandem\tm-12345678": planGate])
        }

        // Active now band (fixture rows over the same fixture Missions): the
        // four in-flight states, ordered approval > running > queued > failed.
        shot("23-plan-active-now", into: dir, size: CGSize(width: 1160, height: 620)) {
            RoadmapBoardView(model: m, previewCards: boardCards,
                             previewCapacity: planCapacity,
                             previewActiveNow: [
                                .init(project: "commandem", missionID: "m-12345678", index: 3,
                                      title: "Roadmap PM board", state: "awaiting_approval", agent: "claude",
                                      runID: "run-a1", sinceSeconds: 540, action: "approve"),
                                .init(project: "web", missionID: nil, index: 2, title: "Fuzzy search",
                                      state: "running", agent: "codex", runID: "run-b2",
                                      sinceSeconds: 1320, action: "watch"),
                                .init(project: "api", missionID: "m-23456789", index: 4, title: "Retry race",
                                      state: "queued", agent: "claude", runID: "run-c3",
                                      sinceSeconds: 95, action: "watch"),
                                .init(project: "web", missionID: nil, index: 5, title: "i18n pass",
                                      state: "failed_check", agent: "codex", runID: "run-d4",
                                      sinceSeconds: 7260, action: "debrief")],
                             previewTasks: boardTasks)
                .preferredColorScheme(.dark)
        }

        // Plan as a main-window SUPER-PANE (WorkPane.plan). The detail area is
        // ~650pt wide at the main window's 900pt minimum beside the sidebar, so
        // each mode renders at that minimum (scrolls horizontally, never clips)
        // and Board/Table also at a wide size.
        let planPaneHost = WorkPaneHost()
        for (mode, tag) in [("Table", "table"), ("Board", "board"), ("Timeline", "timeline"),
                            ("Dependencies", "deps")] {
            shot("23-plan-pane-min-\(tag)", into: dir, size: CGSize(width: 650, height: 560)) {
                SuperPaneChrome(title: WorkPane.plan.title, icon: WorkPane.plan.icon, host: planPaneHost) {
                    RoadmapBoardView(model: m, paneHost: planPaneHost, previewCards: boardCards,
                                     previewPlanMode: mode,
                                     previewCapacity: planCapacity,
                                     previewTasks: boardTasks,
                                     previewGateEntries: ["commandem\tm-12345678": planGate])
                }
            }
        }
        for (mode, tag) in [("Table", "table"), ("Board", "board")] {
            shot("23-plan-pane-wide-\(tag)", into: dir, size: CGSize(width: 1500, height: 760)) {
                SuperPaneChrome(title: WorkPane.plan.title, icon: WorkPane.plan.icon, host: planPaneHost) {
                    RoadmapBoardView(model: m, paneHost: planPaneHost, previewCards: boardCards,
                                     previewPlanMode: mode,
                                     previewCapacity: planCapacity,
                                     previewTasks: boardTasks,
                                     previewGateEntries: ["commandem\tm-12345678": planGate])
                }
            }
        }

        // The Plan Missions list (the DEFAULT view, Mission m-8ec6871c): the calm
        // Now/Next/Later document with the selected Mission's details panel beside
        // it, as the production pane (no previewPlanMode, so the real default). A
        // richer fixture than boardCards so sections, gate wording, a pinned line
        // and a long truncating title all show. Narrow = the pane's 650pt minimum
        // (scrolls horizontally, never clips); wide = a large window. Light + dark.
        var missionsListCards = boardCards
        let listExtras: [(String, String, String, Int?, Int?, String?, Bool)] = [
            ("docs", "Publish the quick-start walkthrough", "next", 1, 4, nil, false),
            ("tools", "Bind account capacity to agent lanes and report an honest Unknown when no current observation exists", "next", 0, 3, "draft", false),
            ("web", "Keep shell sessions across app relaunch", "now", 3, 5, "needs_review", true),
            ("api", "Close the loop on chat work", "now", 4, 6, "failed", false),
            ("docs", "Rewrite the install page", "later", 0, nil, "stale", false),
        ]
        for (i, e) in listExtras.enumerated() {
            var c = CommandemRoadmapBoard.Mission(
                project: e.0, workingDir: "", missionID: String(format: "m-%08x", 0x3000 + i), index: 20 + i,
                title: e.1, status: e.2, note: "Fixture note for \(e.1.prefix(24)).", issue: nil,
                tasksDone: e.3, tasksTotal: e.4, due: nil)
            c.gateReadiness = e.5
            c.pinned = e.6 ? true : nil
            missionsListCards.append(c)
        }
        // The Plan filters live in the shared defaults domain; render from a clean one.
        let priorMissionsTheater = UserDefaults.standard.object(forKey: "commandem.plan.theater") as? String
        HarnessPrefs.store.removeObject(forKey: "commandem.plan.theater")
        defer {
            if let priorMissionsTheater { HarnessPrefs.store.set(priorMissionsTheater, forKey: "commandem.plan.theater") }
        }
        for (tag, width, height) in [("narrow", 650.0, 640.0), ("wide", 1500.0, 760.0)] {
            for (suffix, scheme) in [("light", ColorScheme.light), ("dark", ColorScheme.dark)] {
                shot("23-plan-missions-\(tag)-\(suffix)", into: dir, size: CGSize(width: width, height: height)) {
                    SuperPaneChrome(title: WorkPane.plan.title, icon: WorkPane.plan.icon, host: planPaneHost) {
                        RoadmapBoardView(model: m, paneHost: planPaneHost, previewCards: missionsListCards,
                                         previewCapacity: planCapacity,
                                         previewActiveNow: [
                                            .init(project: "commandem", missionID: "m-12345678", index: 3,
                                                  title: "Roadmap PM board", state: "awaiting_approval", agent: "claude",
                                                  runID: "run-a1", sinceSeconds: 540, action: "approve"),
                                            .init(project: "web", missionID: nil, index: 2, title: "Fuzzy search",
                                                  state: "running", agent: "codex", runID: "run-b2",
                                                  sinceSeconds: 1320, action: "watch")],
                                         previewTasks: boardTasks,
                                         previewGateEntries: ["commandem\tm-12345678": planGate])
                    }
                    .preferredColorScheme(scheme)
                }
            }
        }

        // Project > Missions (Mission m-8ec6871c addendum): the per-project tab renders
        // the SAME Missions document + details panel, scoped to one project. Narrow and
        // wide, light and dark, with a Mission selected (its checklist, note, history
        // and campaign link visible in the panel).
        trace("24-project-missions")
        let projLongNote = "Owner screenshot 2026-11-12: the project tab still rendered composed cards. "
            + String(repeating: "A Mission note is often a paragraph of decision history, evidence and incident references that used to sit on every row. ", count: 8)
        let projMissions: [RoadmapMission] = [
            RoadmapMission(stableID: "m-0000a001", title: "Apply the Missions list redesign to the project tab", status: "now",
                           note: projLongNote, campaign: "Ship publicly",
                           tasks: [RoadmapTask(title: "Write the affordance ledger", done: true, state: nil),
                                   RoadmapTask(title: "Scope RoadmapBoardView to one project", done: true, state: nil),
                                   RoadmapTask(title: "Move the per-row controls into the details panel", done: false, state: nil),
                                   RoadmapTask(title: "Snapshots narrow and wide, light and dark", done: false, state: "ask"),
                                   RoadmapTask(title: "Retire the composed MissionRow path", done: false, state: "skip")],
                           due: "2026-11-14",
                           comments: [RoadmapComment(text: "ledger committed first", at: nil)]),
            RoadmapMission(stableID: "m-0000a002", title: "Pin the no-composed-rows proof at 2,000 Missions", status: "now", note: "Extends PlanScaleTests.",
                           tasks: [RoadmapTask(title: "Red test", done: true, state: nil), RoadmapTask(title: "Green test", done: false, state: nil)]),
            RoadmapMission(stableID: "m-0000a003", title: "Per-project Done folding", status: "next", note: nil, campaign: "Prove the model"),
            RoadmapMission(stableID: "m-0000a004", title: "Gate the Mission from the panel", status: "next", note: "Preflight, never auto-run.", pinned: true),
            RoadmapMission(stableID: "m-0000a005", title: "Crews of persona tabs", status: "later", note: nil),
            RoadmapMission(stableID: "m-0000a006", title: "Guardrails rename", status: "later", note: nil),
            RoadmapMission(stableID: "m-0000a007", title: "Plan Missions document list", status: "done", note: "Shipped 2026-11-11.", campaign: "Ship publicly"),
            RoadmapMission(stableID: "m-0000a008", title: "One-line bubble alignment fix", status: "done", note: nil),
        ]
        let projPreview = RoadmapPreview(
            missions: projMissions, passed: 8, total: 9, failing: [
                .init(name: "coverage", label: "coverage", message: "no coverage report found", warn: true)],
            campaigns: [
                .init(title: "Ship publicly", why: "OSS/GitHub launch", status: "now", due: "2026-12-01",
                      missions_done: 1, missions_total: 2),
                .init(title: "Prove the model", why: "fleet + guardrails", status: "next", due: nil,
                      missions_done: 0, missions_total: 1)],
            next: "Finish \"Apply the Missions list redesign to the project tab\".")
        for (tag, width, height) in [("narrow", 520.0, 900.0), ("wide", 1100.0, 760.0)] {
            for (suffix, scheme) in [("light", ColorScheme.light), ("dark", ColorScheme.dark)] {
                shot("24-project-missions-\(tag)-\(suffix)", into: dir, size: CGSize(width: width, height: height)) {
                    RoadmapView(project: "Commandem", model: m, preview: projPreview, previewSelect: 0)
                        .preferredColorScheme(scheme)
                }
            }
        }

        // Board card width regression (Mission m-3e8cf49c): the Now column's
        // card used to grow wider than its column at the 980pt minimum and
        // clip its title, #142 chip and task rows. Light at 980pt, plus the
        // EMBEDDED board (no minimum width) at a narrow pane width in both
        // schemes, so the card is checked where the columns are tightest.
        trace("23-roadmap-board-light")
        shot("23-roadmap-board-light", into: dir, size: CGSize(width: 980, height: 620)) {
            RoadmapBoardView(model: m, previewCards: boardCards,
                             previewPlanMode: "Board",
                             previewCapacity: planCapacity,
                             previewTasks: boardTasks,
                             previewGateEntries: ["commandem\tm-12345678": planGate])
                .preferredColorScheme(.light)
        }
        for (suffix, scheme) in [("dark", ColorScheme.dark), ("light", ColorScheme.light)] {
            shot("23-roadmap-board-narrow-\(suffix)", into: dir, size: CGSize(width: 480, height: 520)) {
                RoadmapBoardView(model: m, embedded: true, previewCards: boardCards,
                                 previewPlanMode: "Board",
                                 previewCapacity: planCapacity,
                                 previewTasks: boardTasks,
                                 previewGateEntries: ["commandem\tm-12345678": planGate])
                    .preferredColorScheme(scheme)
            }
        }

        // The published gallery/shots/23-plan-current.png: the Plan
        // workspace's default Table tab (docs/website-screenshot-audit-
        // 2026-10-12.md names this gap -- "a second, dedicated case should be
        // added if the two states need to be captured in the same `make
        // snapshots` run"). This REPLACES an uncommitted ad hoc capture
        // (Mission 697, commit 57f66f86) that showed a light background, a
        // "Plan is partial" banner, "Codex synthetic - unknown unknown" and
        // "1 source issue": that harness fabricated incomplete placeholder
        // capacity/account rows instead of supplying real data, which made
        // every one of those banners the view's HONEST, truthful reaction to
        // a deliberately-impoverished fixture, not a product defect. The fix
        // is therefore in the fixture, not the view: reuse the SAME complete
        // `boardCards`/`boardTasks`/`planGate` fixtures the "23-roadmap-board"
        // case above already uses (real provider names, numeric usage, a
        // preflighted gate) and omit `previewSourceErrors` entirely, so no
        // partial-plan banner or "source issue" line has anything honest to
        // report. No `previewPlanMode` -- the Plan workspace's own default
        // (Table) is exactly what "current" should show. `.preferredColorScheme
        // (.dark)` for the same reason as "01-command-center-current" above:
        // explicit, not dependent on the host machine's ambient system
        // appearance.
        //
        // Two more fixes found by a coordinator visual re-review (Mission
        // m-914cd4b5, 2026-10-21), both corrections of the above comment's
        // now-falsified "never truncate"/"honest" claims rather than new
        // defects: (1) `boardCards`' own "commandem#3" entry declares
        // `dependsOn: ["api@m-87654321"]` with a matching `dependencyIssues`
        // string, but no Mission in `boardCards` actually carries the id
        // "m-87654321" -- so the "missing dependency" amber warning
        // "23-roadmap-board" deliberately demos as an honest degraded state
        // reads as a genuine bug here, where nothing else in the capture
        // discloses a partial/degraded plan. `planCurrentCards` gives the
        // api project's own "Response caching" Mission that exact id (a REAL
        // target the dependency now resolves to, not a fabricated one) and
        // drops the now-stale `dependencyIssues` string -- PlanTableRow's
        // detail panel (RoadmapBoardView.swift) falls back to a plain,
        // non-amber "Blocked by api@m-87654321" caption once there are no
        // issues to report. (2) `planCapacity`'s Gemini row carries
        // `usedPct: nil, amountUSD: nil` on purpose (CapacityRow's real
        // `source: "no numeric quota feed"` -- Gemini genuinely has none),
        // which the capacity strip is faithfully rendering as an amber
        // "unknown" chip; inventing a numeric number for it would be exactly
        // the "fake product state" this gate exists to forbid, so
        // `planCapacityClean` omits the Gemini row instead, leaving only the
        // two providers this fixture actually has numbers for.
        let planCurrentCards = boardCards.map { card -> CommandemRoadmapBoard.Mission in
            var card = card
            if card.project == "commandem" && card.index == 3 { card.dependencyIssues = [] }
            if card.project == "api" && card.index == 6 { card.missionID = "m-87654321" }
            // A1: derived Mission step on most rows; web#2 deliberately has
            // none so the absent-step dash is on screen too.
            let steps: [String: MissionStepJSON] = [
                // Corrected 2026-11-13: a landed Mission whose gate passed on
                // the work only is not verified (no base arm, no approval).
                "commandem#1": MissionStepJSON(step: "done", step_index: 4, trust: "unverified",
                    why: "Check passed, not shown to discriminate: outcome gate mission-outcome@sha256:ab12, run r-41: passed on the work arm; no base arm ran, so nothing shows this check can fail",
                    trust_state: "check_passed_unproven", trust_label: "Check passed, not shown to discriminate",
                    known_by: "outcome gate mission-outcome@sha256:ab12, run r-41: passed on the work arm; no base arm ran, so nothing shows this check can fail"),
                "commandem#2": MissionStepJSON(step: "done", step_index: 4, trust: "legacy", why: "Predates evidence convention"),
                "commandem#3": MissionStepJSON(step: "build", step_index: 1, trust: "ungated", why: "Work in progress, no gate"),
                "api#4": MissionStepJSON(step: "shape", step_index: 0, trust: "unknown", why: "No evidence yet"),
                // A discriminating pass: verified, and this check is approved.
                "api#6": MissionStepJSON(step: "verify", step_index: 2, trust: "verified", source: "gate",
                    why: "Verified by an approved check: outcome gate mission-outcome@sha256:9f3e, lane build: failed on base (commit not recorded), passed on work branch agent/api-6, check mission-outcome@sha256:9f3e; the check is approved (approval not confirmed)",
                    trust_state: "verified", trust_label: "Verified by an approved check",
                    known_by: "outcome gate mission-outcome@sha256:9f3e, lane build: failed on base (commit not recorded), passed on work branch agent/api-6, check mission-outcome@sha256:9f3e; the check is approved (approval not confirmed)",
                    check_approved: true),
            ]
            card.step = steps["\(card.project)#\(card.index)"]
            return card
        }
        let planCapacityClean = planCapacity.filter { $0.provider != "gemini" }
        // WIDTH, measured not guessed (coordinator follow-up, same review,
        // 2026-10-21): the prior 980pt capture was this view's own
        // MINIMUM width (`.frame(minWidth: 980, idealWidth: 1160, ...)`
        // above, the standalone sheet's non-embedded branch -- this case
        // has always captured that non-embedded sheet, never the main
        // window), not its real default presentation width. Widening the
        // Project column (72 -> 92, same review) to fix "commandem"
        // truncation ate into the Work/title column's share of a table
        // that was already at its narrowest legal width, worsening ITS
        // truncation ("Roadmap PM board" -> "R...", "Secrets masking" ->
        // "Secrets..."). The real fix is to capture this view at the width
        // it actually asks for by default -- 1160pt, this file's own
        // `idealWidth` -- rather than its floor. At 1160 every Work title
        // in this fixture reads in full and the detail inspector (a fixed
        // 278pt column, unaffected by table width) is unchanged.
        //
        // IMPACT OF 72->92 AT THE REAL DEFAULT WIDTH, measured (not
        // guessed) via two 1160pt renders differing only in
        // planProjectColumnWidth: every column after Work (Pri/Size/Gate/
        // Tasks/Due) sits at the IDENTICAL pixel x-position in both
        // renders (e.g. the "Response caching" row's Pri value "P3" at
        // x=670 in both) -- only Work's available span shrinks, by
        // exactly the 20pt the Project column grew. Cross-checked against
        // two titles that render unclipped at both widths ("Response
        // caching" 92px/16 chars, "Secrets masking" 92px/15 chars -> ~6.2
        // px/char for this font), that is a budget of roughly 46 characters
        // at 72pt narrowing to roughly 43 at 92pt -- about 3 fewer
        // characters before truncation, not the "worse" truncation this
        // fixture showed at the 980pt floor (where the same 20pt delta is
        // a much larger fraction of a much smaller budget). Every title in
        // this fixture (longest 16 characters) is far under either budget,
        // so nothing here is newly truncated; a real Mission title between
        // ~43 and ~46 characters would be, trading a few characters of
        // Work headroom for commandem no longer reading as "command...".
        trace("23-plan-current")
        shot("23-plan-current", into: dir, size: CGSize(width: 1160, height: 620)) {
            RoadmapBoardView(model: m, previewCards: planCurrentCards,
                             previewCapacity: planCapacityClean,
                             previewTasks: boardTasks,
                             previewGateEntries: ["commandem\tm-12345678": planGate])
                .preferredColorScheme(.dark)
        }

        trace("23b-roadmap-search")
        let boardCampaigns: [CommandemRoadmapBoard.Campaign] = [
            .init(project: "commandem", workingDir: "", index: 1,
                  title: "Ship publicly", status: "now", why: "A trustworthy v1.0",
                  due: "2026-09-30", missionsDone: 3, missionsTotal: 5),
        ]
        shot("23b-roadmap-search", into: dir, size: CGSize(width: 980, height: 620)) {
            RoadmapBoardView(model: m, previewCards: boardCards,
                             previewCampaigns: boardCampaigns,
                             previewSearchText: "commandem", previewTasks: boardTasks)
        }

        trace("23c-plan-dependencies")
        shot("23c-plan-dependencies", into: dir, size: CGSize(width: 980, height: 620)) {
            RoadmapBoardView(model: m, previewCards: boardCards,
                             previewPlanMode: "Dependencies", previewTasks: boardTasks)
        }

        trace("23d-plan-timeline")
        shot("23d-plan-timeline", into: dir, size: CGSize(width: 980, height: 620)) {
            RoadmapBoardView(model: m, previewCards: boardCards,
                             previewPlanMode: "Timeline", previewTasks: boardTasks)
        }

        // Mission m-3dcd3ddc: the deadline-aware Timeline (plan vs actual vs
        // check), each case in Midnight and light, at a fixed "now".
        let deadlineNow = PlanDeadline.timestamp("2026-11-19T12:00:00Z")!
        let priorDeadlineTheme = ThemeStore.verificationOverride
        for dark in [true, false] {
            ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: dark)
            let mode = dark ? "dark" : "light"
            for (tag, fixture) in [("empty", deadlineFixture(.empty)), ("mixed", deadlineFixture(.mixed)),
                                   ("crowded", deadlineFixture(.crowded)), ("undated", deadlineFixture(.undated))] {
                let name = "23d-plan-deadline-\(tag)-\(mode)"
                trace(name)
                withAppearancePref(dark: dark) {
                    shot(name, into: dir, size: CGSize(width: 1100, height: 640)) {
                        RoadmapBoardView(model: m, previewCards: fixture.cards,
                                         previewCampaigns: fixture.campaigns,
                                         previewNow: deadlineNow, previewNoSelection: true,
                                         previewPlanMode: "Timeline")
                            .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                            .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
        ThemeStore.verificationOverride = priorDeadlineTheme

        trace("23e-plan-capacity")
        shot("23e-plan-capacity", into: dir, size: CGSize(width: 980, height: 620)) {
            RoadmapBoardView(model: m, previewCards: boardCards,
                             previewCapacity: planCapacity,
                             previewResourceCapacity: planResourceCapacity,
                             previewTasks: boardTasks)
        }

        var planScenario = PlanScenarioDocument()
        planScenario.stage(.title("Release-ready Plan workspace"), for: boardCards[0])
        planScenario.stage(.priority(2), for: boardCards[0])
        planScenario.changes.append(.init(
            project: "commandem", missionID: "m-12345678",
            missionRef: "commandem@m-12345678", field: .due,
            before: .text("2026-07-31"), after: .text("2026-10-10")))
        planScenario.undo = [.init(
            project: "api", missionID: "m-23456789",
            missionRef: "api@m-23456789", field: .status,
            before: .text("next"), after: .text("now"))]

        trace("23f-plan-scenario-overlay")
        shot("23f-plan-scenario-overlay", into: dir, size: CGSize(width: 980, height: 620)) {
            RoadmapBoardView(model: m, previewCards: boardCards,
                             previewScenario: planScenario, previewTasks: boardTasks)
        }

        trace("23g-plan-scenario-review")
        shot("23g-plan-scenario-review", into: dir, size: CGSize(width: 700, height: 540)) {
            PlanScenarioReviewSheet(
                document: planScenario, missions: boardCards, working: false,
                onApply: {}, onUndo: {}, onDiscard: {})
        }

        trace("23h-plan-gate-dispatch-review")
        shot("23h-plan-gate-dispatch-review", into: dir, size: CGSize(width: 640, height: 620)) {
            GateDispatchReviewSheet(mission: boardCards[0], contract: planGate.contract!,
                                    working: false, onQueue: { _ in })
        }

        trace("23i-plan-gate-card-compact")
        shot("23i-plan-gate-card-compact", into: dir, size: CGSize(width: 310, height: 430)) {
            ScrollView {
                GateComposerCard(model: m, mission: boardCards[0], previewEntry: planGate)
                    .padding(16)
            }
            .frame(width: 310, height: 430)
        }

        // docs/design-roadmap-pin-sort.md: the Plan board's Sort menu, set to
        // Priority, with two cards pinned -- the eyeball check that the
        // Pinned group floats above the priority order (the toolbar's
        // RoadmapSortMenuView + the per-card pin glyph in both the table row
        // and the kanban card). Dark, per the lane's own task.
        trace("23j-plan-sort-menu-pinned")
        let priorPlanSort = UserDefaults.standard.string(forKey: "commandem.planSort")
        HarnessPrefs.store.set(RoadmapSortMode.priority.rawValue, forKey: "commandem.planSort")
        var pinnedBoardCards = boardCards
        pinnedBoardCards[1].pinned = true // "web / Fuzzy search", priority nil -- would sort last unpinned
        pinnedBoardCards[4].pinned = true // "api / Response caching", priority 3
        shot("23j-plan-sort-menu-pinned", into: dir, size: CGSize(width: 980, height: 620)) {
            RoadmapBoardView(model: m, previewCards: pinnedBoardCards,
                             previewCampaigns: [], previewTasks: boardTasks)
                .preferredColorScheme(.dark)
        }
        if let priorPlanSort { HarnessPrefs.store.set(priorPlanSort, forKey: "commandem.planSort") }
        else { HarnessPrefs.store.removeObject(forKey: "commandem.planSort") }

        // Owner decision 5 (docs/design-operation-runner.md; shipped
        // `op plan --theater`, commit 020821481): the Table view's "Group by
        // theater" mode, with two of boardCards sharing a "clients" theater
        // and the rest unthemed -- the eyeball check that a themed header
        // appears above the cards it owns and "No theater" still shows the
        // rest, rather than silently dropping them.
        trace("23k-plan-grouped-by-theater")
        let priorGroupByTheater = UserDefaults.standard.object(forKey: "commandem.plan.groupByTheater") as? Bool
        HarnessPrefs.store.set(true, forKey: "commandem.plan.groupByTheater")
        shot("23k-plan-grouped-by-theater", into: dir, size: CGSize(width: 980, height: 620)) {
            RoadmapBoardView(model: m, previewCards: boardCards,
                             previewCampaigns: [], previewTasks: boardTasks)
        }
        if let priorGroupByTheater { HarnessPrefs.store.set(priorGroupByTheater, forKey: "commandem.plan.groupByTheater") }
        else { HarnessPrefs.store.removeObject(forKey: "commandem.plan.groupByTheater") }

        // Theater drill-down: filter set to "Clients" while the second card
        // declares "clients" (mixed case). The rail must show ONE entry with
        // both cards counted, and the scope note under the theater list.
        trace("23l-plan-theater-filter")
        let priorTheaterFilter = UserDefaults.standard.object(forKey: "commandem.plan.theater") as? String
        HarnessPrefs.store.set("Clients", forKey: "commandem.plan.theater")
        var mixedCaseCards = boardCards
        if let i = mixedCaseCards.firstIndex(where: { $0.title == "Roadmap PM board" }) { mixedCaseCards[i].theater = "Clients" }
        shot("23l-plan-theater-filter", into: dir, size: CGSize(width: 980, height: 620)) {
            RoadmapBoardView(model: m, previewCards: mixedCaseCards,
                             previewCampaigns: [], previewTasks: boardTasks)
        }
        if let priorTheaterFilter { HarnessPrefs.store.set(priorTheaterFilter, forKey: "commandem.plan.theater") }
        else { HarnessPrefs.store.removeObject(forKey: "commandem.plan.theater") }

        trace("24-peer-review")
        let prs: [CommandemReviews.PR] = [
            .init(project: "api", workingDir: "", number: 128, title: "Fix the retry race in the worker pool",
                  url: "https://github.com/x/api/pull/128", author: "alex", age: "2h ago",
                  baseRefName: "main", headRefName: "fix/retry-race"),
            .init(project: "web", workingDir: "", number: 214, title: "Add i18n scaffolding for the settings pane",
                  url: "https://github.com/x/web/pull/214", author: "sam", age: "1d ago",
                  baseRefName: "main", headRefName: "feat/i18n"),
        ]
        shot("24-peer-review", into: dir, size: CGSize(width: 780, height: 600)) {
            ReviewsDialog(model: m, initialReviewID: "api#128", previewPRs: prs)
        }
        shot("24b-peer-review-pane-min", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.reviews.title, icon: WorkPane.reviews.icon, host: WorkPaneHost()) {
                ReviewsDialog(model: m, initialReviewID: "api#128", paneHost: WorkPaneHost(), previewPRs: prs)
            }
        }

        // Approvals inbox with a diff-bearing card -- pins DiffPreview's
        // reworked FIXED-height box (the 2026-08-10 23:40 wedge's leaf:
        // parse-once, embedded budget, .frame(height:) so no ancestor can
        // content-probe the nested scroller).
        trace("27-approvals-diff")
        let approvalDiff = (1...30).map { i in
            i % 2 == 0 ? "+ let refreshed\(i) = true" : "- let stale\(i) = false"
        }.joined(separator: "\n")
        m.pendingApprovals = [
            ApprovalItem(id: "cap-a3", project: "release", tool: "CapBroker",
                         preview: "git push origin main",
                         diff: nil, pattern: nil, kind: "cap"),
            ApprovalItem(id: "a1", project: "api", tool: "Edit",
                         preview: "worker.go: swap the retry backoff",
                         diff: approvalDiff, pattern: "Edit(worker.go)", kind: "gate"),
            ApprovalItem(id: "a2", project: "web", tool: "Bash",
                         preview: "npm run lint --fix",
                         diff: nil, pattern: "npm run lint *", kind: "gate"),
        ]
        shot("27-approvals-diff", into: dir, size: CGSize(width: 480, height: 380)) {
            ApprovalsInboxView(model: m)
        }

        // Inbox combined view (titled (owner request) from the owner's
        // 2026-10-28 Option C merge -- see docs/design-needs-you-view.md
        // -- until the 2026-10-29 rename back to "Inbox"): the ONE
        // destination replacing the former separate Inbox/Notifications/
        // Approvals titlebar entries. Reuses the SAME pendingApprovals
        // fixture set above the Approvals tab opens to by default when
        // approvals are pending (NeedsYouTab.defaultTab). The state name
        // ("27b-needsyou-combined") is kept as-is (LiveSnapshot/Snapshot
        // state names are not user-visible strings).
        trace("27b-needsyou-combined")
        shot("27b-needsyou-combined", into: dir, size: CGSize(width: 640, height: 520)) {
            NeedsYouView(model: m, tab: .constant(.approvals))
        }

        // Debrief page (work loop unit 7): success with a gate, no gate
        // (Unverified), failed with a summary, evidence incomplete, and a run
        // that touched its own rules. Fixtures follow the shared contract.
        for (name, json) in [("success-gate", DebriefFixture.successWithGate),
                             ("no-gate", DebriefFixture.noGate),
                             ("failed", DebriefFixture.failed),
                             ("evidence-incomplete", DebriefFixture.evidenceIncomplete),
                             ("touched-rules", DebriefFixture.touchedRules),
                             ("real-vacuous-verified", DebriefFixture.realVacuousVerified),
                             ("real-blocked", DebriefFixture.realBlocked)] {
            guard let fixture = DebriefFixture.decoded(json) else { continue }
            for (suffix, dark) in [("light", false), ("dark", true)] {
                trace("27c-debrief-\(name)-\(suffix)")
                shot("27c-debrief-\(name)-\(suffix)", into: dir, size: CGSize(width: 720, height: 660)) {
                    DebriefView(model: m, runID: "r-100", previewData: fixture)
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }

        // Review & Merge cockpit with one branch auto-expanded -- the shape
        // the 2026-08-10 field wedge shipped in (pendingReviewBranch opens a
        // branch's diff directly). Pins the FLAT budgeted diff card: no
        // nested ScrollView, DiffText.embeddedLineCap rows, honest banner.
        trace("26-branch-review")
        let branchRows: [BranchReviewView.BranchRow] = [
            .init(project: "api", dir: "", branch: "polaris/fix-retry-race",
                  diffStat: "4 files changed, 61 insertions(+), 12 deletions(-)", reason: "done"),
            .init(project: "web", dir: "", branch: "polaris/i18n-scaffold",
                  diffStat: "9 files changed, 210 insertions(+)", reason: "done"),
        ]
        let branchDiff = (1...40).map { i in
            i % 3 == 0 ? "+    added line \(i) of the agent's patch"
                : i % 7 == 0 ? "-    removed line \(i)" : "     context line \(i)"
        }.joined(separator: "\n")
        shot("26-branch-review", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.branchReview.title, icon: WorkPane.branchReview.icon, host: WorkPaneHost(), contentKey: "branchReview") {
                BranchReviewView(model: m,
                                 paneHost: WorkPaneHost(),
                                 previewRows: branchRows,
                                 previewDiffs: ["api\tpolaris/fix-retry-race":
                                                "diff --git a/worker.go b/worker.go\n@@ -10,4 +10,6 @@\n" + branchDiff])
            }
        }
        shot("26a-merge-confirm", into: dir, size: CGSize(width: 480, height: 260)) {
            MergeConfirmSheet(
                pending: BranchMergeConfirmation.Pending(project: "Commandem", branch: "agent/fix-retry-race",
                                                         target: "main", dir: "/tmp/x"),
                onCancel: {}, onMerge: { _ in })
        }
        shot("26b-git-rollup-pane", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.gitRollup.title, icon: WorkPane.gitRollup.icon, host: WorkPaneHost(), contentKey: "gitRollup") {
                GitRollupView(model: m, paneHost: WorkPaneHost(), previewRepos: [
                    RepoState(project: "commandem-with-a-long-project-name", working_dir: "/tmp/a", is_git: true,
                              branch: "feature/long-branch-name", dirty: 4, ahead: 2, behind: 0, branches: 3),
                    RepoState(project: "api", working_dir: "/tmp/b", is_git: true, branch: "main",
                              dirty: 0, ahead: 0, behind: 1, branches: 1),
                    RepoState(project: "notes", working_dir: "/tmp/c", is_git: false, branch: nil,
                              dirty: 0, ahead: 0, behind: 0, branches: 0),
                ])
            }
        }
        shot("26c-insights-pane", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.insights.title, icon: WorkPane.insights.icon, host: WorkPaneHost(), contentKey: "insights") {
                InsightsView(model: m, paneHost: WorkPaneHost(), previewRows: [
                    ProjectActivity(project: "commandem", hours: 21.5, commits: 88),
                    ProjectActivity(project: "api", hours: 9.0, commits: 31),
                    ProjectActivity(project: "web", hours: 4.5, commits: 12),
                ])
            }
        }
        shot("26d-discover-pane", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.discover.title, icon: WorkPane.discover.icon, host: WorkPaneHost(), contentKey: "discover") {
                DiscoverView(commandemPath: nil, model: m, paneHost: WorkPaneHost())
            }
        }
        // Plugins storefront: the Featured section first, with the pinned
        // watermark remover as the one-click entry, then the rest.
        let discoverPluginRows = (try? JSONDecoder().decode([DiscoverView.DiscoverPlugin].self, from: Data("""
            [{"slug":"watermark-remover","version":"0.7.0","downloads":0,"featured":true,"official":true,"installed":false,
              "submitter":"guillaumemeyer","manifest":{"description":"Checks for or cleans hidden characters in files you own or have permission to modify. Off until you turn it on per project.","capabilities":{"network":false,"read_project":true,"write_project":true}}},
             {"slug":"api-error-audit","version":"1.2.0","downloads":41,"submitter":"alice",
              "manifest":{"description":"Summarizes API error rates from your logs.","capabilities":{"network":false}}}]
            """.utf8))) ?? []
        shot("26e-discover-plugins-featured", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.discover.title, icon: WorkPane.discover.icon, host: WorkPaneHost(), contentKey: "discover") {
                DiscoverView(commandemPath: nil, model: m, paneHost: WorkPaneHost(), previewPlugins: discoverPluginRows)
            }
        }

        // The Will install pane every marketplace install passes through (also
        // where a commandem://install link lands): what the item adds, then the
        // only button that installs.
        shot("26f-will-install-recipe", into: dir, size: CGSize(width: 640, height: 520)) {
            WillInstallPane(
                preview: .recipe(slug: "review-diff", description: "Review the staged diff for bugs before commit.",
                                 prompt: "You are reviewing {{project}}.\nRead the staged diff below and list correctness bugs first.\n\n{{staged}}"),
                onInstall: {}, onCancel: {})
        }
        shot("26g-will-install-mcp", into: dir, size: CGSize(width: 640, height: 520)) {
            WillInstallPane(
                preview: .mcp(slug: "slack", title: "Slack", description: "Slack channels, messages, and users.",
                              remote: false, command: ["npx", "-y", "@zencoderai/slack-mcp-server@0.0.1"], url: nil,
                              envVars: ["SLACK_BOT_TOKEN", "SLACK_TEAM_ID"], needsToken: false, project: "commandem"),
                onInstall: {}, onCancel: {})
        }
        shot("26h-will-install-plugin", into: dir, size: CGSize(width: 640, height: 560)) {
            WillInstallPane(
                preview: .plugin(slug: "api-error-audit", version: "1.2.0",
                                 sha256: "9f2c4e1ab07d33c5e8a1b6d0f4472c9e5a3b81d6c0e7f2a49b5d8c13e6f0a7b2",
                                 description: "Summarizes API error rates from your logs.",
                                 capabilities: DiscoverView.capabilityLines(nil), official: false, mcpTool: nil),
                onInstall: {}, onCancel: {})
        }

        // The merge-conflict resolver Review & Merge opens instead of
        // dead-ending: the per-file Ours / Theirs / Both chooser + a combined
        // diff preview. Fixture files + diff so it renders off-screen without
        // shelling git (the previewConflicts seam).
        trace("28-conflict-resolve")
        let conflictDiff = """
        diff --cc worker.go
        @@@ -8,7 -8,7 +8,11 @@@
          func retry() error {
        ++<<<<<<< HEAD
        +     backoff := 200 * time.Millisecond
        ++=======
        +     backoff := exponential(cfg.Base)
        ++>>>>>>> polaris/fix-retry-race
          }
        """
        shot("28-conflict-resolve", into: dir, size: CGSize(width: 680, height: 460)) {
            ConflictResolveSheet(project: "api", branch: "polaris/fix-retry-race",
                                 dir: "", commandemPath: nil,
                                 previewConflicts: ["worker.go", "config/retry.toml"],
                                 previewDiffText: conflictDiff) { _ in }
        }

        // The real tree-sitter source editor (CodeEditSourceEditor) editing a
        // sample commandem.toml. Confirms it lays out + highlights off-screen.
        trace("22-source-editor")
        shot("22-source-editor", into: dir, size: CGSize(width: 640, height: 460)) {
            SourceEditorSnapshotHost(text:
                """
                name = "commandem"
                mode = "periodic"
                check_command = "go test ./..."
                tags = ["go", "cli"]

                [[mission]]
                title = "Deployment lifecycle"
                status = "now"  # git-clean + tests gate
                """)
        }

        // Smart-reply chips: the Messages-style tap-to-send replies to the
        // agent's last message (accent-tinted, reply glyph). Confirms the row
        // lays out + truncates a long reply.
        trace("25-smart-replies")
        shot("25-smart-replies", into: dir, size: CGSize(width: 560, height: 90)) {
            ChatReplyBar(
                replies: [ChatReply(text: "Yes", insert: nil),
                          ChatReply(text: "No", insert: nil),
                          ChatReply(text: "Yes, but ...", insert: "Yes, but "),
                          ChatReply(text: "Add the regression test first", insert: nil)],
                onPick: { _, _ in })
                .padding(.vertical, 10)
        }

        // Home fleet feed: the real-time agent-run + approval stream embedded in
        // the command-center home (conductor stage rows + inline approvals),
        // fixture-seeded so it renders without shelling commandem.
        trace("home-repos")
        shot("home-repos", into: dir, size: CGSize(width: 720, height: 360)) {
            ReposWidget(rows: HomeFleetFixture().repos, onOpen: {}, onAction: { _ in })
        }
        trace("home-reminders")
        shot("home-reminders", into: dir, size: CGSize(width: 720, height: 360)) {
            RemindersWidget(rows: HomeFleetFixture().reminders, onOpen: {}, onAction: { _ in })
        }
        trace("home-machine")
        shot("home-machine", into: dir, size: CGSize(width: 720, height: 360)) {
            MachineWidget(rows: HomeFleetFixture().machine, onOpen: {})
        }
        trace("home-monitors")
        shot("home-monitors", into: dir, size: CGSize(width: 720, height: 360)) {
            MonitorsWidget(rows: HomeFleetFixture().monitors, onOpen: {}, onAction: { _ in })
        }
        trace("home-spend")
        shot("home-spend", into: dir, size: CGSize(width: 720, height: 360)) {
            SpendWidget(rows: HomeFleetFixture().spend, onOpen: {})
        }
        trace("home-inbox")
        shot("home-inbox", into: dir, size: CGSize(width: 640, height: 320)) {
            InboxWidget(rows: HomeFleetFixture().inbox, onOpen: {}, onAction: { _ in })
        }
        trace("home-nextaction")
        shot("home-nextaction", into: dir, size: CGSize(width: 640, height: 320)) {
            NextActionWidget(rows: HomeFleetFixture().nextaction, onOpen: {}, onWork: { _ in })
        }
        trace("home-stalled")
        shot("home-stalled", into: dir, size: CGSize(width: 640, height: 320)) {
            StalledWidget(rows: HomeFleetFixture().stalled, onOpen: {}, onAction: { _ in })
        }
        trace("home-edit-layout")
        shot("home-edit-layout", into: dir, size: CGSize(width: 1280, height: 640)) {
            HomeFleetFeed(model: m, fixture: HomeFleetFixture(), fixtureEditLayout: true)
                .padding()
        }
        trace("32-home-fleet")
        shot("32-home-fleet", into: dir, size: CGSize(width: 1280, height: 640)) {
            HomeFleetFeed(model: m, fixture: HomeFleetFixture(
                runs: [
                    AgentRunJSON(run_id: "r1", project: "API Server",
                                 task: "wire golangci-lint into the pre-commit hook",
                                 phase: "executing", model: "claude", out_tokens: 1840,
                                 started_at: nil, live: "editing .pre-commit-config.yaml"),
                    AgentRunJSON(run_id: "r2", project: "Mobile App",
                                 task: "add swiftlint with the repo style rules",
                                 phase: "queued", model: "claude", out_tokens: nil,
                                 started_at: nil, live: nil),
                ],
                approvals: [
                    ApprovalEntryJSON(id: "a1", project: "Design System",
                                      tool: "Bash", preview: "rm -rf build/ && npm run docs",
                                      pattern: "rm -rf build/ && npm run docs", kind: "gate"),
                ],
                receipts: [
                    AgentReceipt(project: "Data Pipeline", task: "fix the flaky etl test",
                                 kind: "autopilot", reason: "done", turns: 6, cost_usd: 0.42,
                                 duration_s: 310, branch: "commandem/agent-etl",
                                 diff_stat: "3 files changed, 41 insertions(+)", finished_at: nil),
                ],
                git: ReposSummary(total: 6, git: 6, dirty: 2, ahead: 1, behind: 0, extra_branches: 1),
                posture: PostureInfo(persona: "balanced", floorMode: "", lifts: 0),
                lessons: [
                    RecentLesson(id: "m1", project: "API Server", kind: "fix",
                                 text: "A stale core.hooksPath silently disables every git hook after a folder rename; unset it, do not repoint.",
                                 tags: ["git", "hooks"], source: "commit:abc1234", age: "2d ago"),
                    RecentLesson(id: "m2", project: "Design System", kind: "pattern",
                                 text: "A scrolled region renders as one document, never a stack of composed rows: 229x faster and no layout wedge.",
                                 tags: ["swiftui", "perf"], source: "manual", age: "5d ago"),
                    RecentLesson(id: "m3", project: "Data Pipeline", kind: "decision",
                                 text: "Route trivial tasks to the on-device model; reserve frontier quota for the concurrency refactors that need it.",
                                 tags: ["llm", "routing"], source: "manual", age: "1w ago"),
                ]))
            .padding()
        }

        // Home live flow: the merged cross-chat timeline + composer, fixture-
        // seeded (review C5: this section appeared in NO snapshot because only
        // live ChatRegistry sessions could feed it).
        trace("32b-home-flow")
        shot("32b-home-flow", into: dir, size: CGSize(width: 600, height: 260)) {
            HomeFleetFeed(model: m, fixture: HomeFleetFixture(
                git: ReposSummary(total: 6, git: 6, dirty: 2, ahead: 1, behind: 0, extra_branches: 1),
                flow: [
                    LiveChatFlow.FlowEntry(id: UUID(), project: "API Server", role: "user",
                                           line: "add a CI badge to the README",
                                           ts: Date(timeIntervalSinceNow: -520)),
                    LiveChatFlow.FlowEntry(id: UUID(), project: "API Server", role: "assistant",
                                           line: "Added the badge and linked the workflow file; running the linter next.",
                                           ts: Date(timeIntervalSinceNow: -470)),
                    LiveChatFlow.FlowEntry(id: UUID(), project: "Mobile App", role: "user",
                                           line: "why is the e2e harness flaky on the trace case?",
                                           ts: Date(timeIntervalSinceNow: -160)),
                    LiveChatFlow.FlowEntry(id: UUID(), project: "Mobile App", role: "assistant",
                                           line: "The fixture session's mtime is racy; pinning it makes the ordering deterministic.",
                                           ts: Date(timeIntervalSinceNow: -90)),
                ]))
            .padding()
            .frame(width: 600)
        }

        // Command-center SUPER-PANE: the frosted command center (titled header +
        // a slice of the live feed) riding OVER the dual panes (simulated Chat |
        // Diff beneath), on translucent material so the panes show through -- the
        // "pane on top of the panes" look, sidebar-preserving in the real window.
        trace("33-command-superpane")
        shot("33-command-superpane", into: dir, size: CGSize(width: 760, height: 560)) {
            ZStack {
                HStack(spacing: 0) {
                    VStack(alignment: .leading) {
                        Text("Chat").font(.headline); Text("the project's live conversation")
                            .font(.caption).foregroundStyle(.secondary); Spacer()
                    }.padding().frame(maxWidth: .infinity, maxHeight: .infinity)
                        .background(Color.secondary.opacity(0.10))
                    Divider()
                    VStack(alignment: .leading) {
                        Text("Diff").font(.headline); Text("uncommitted changes")
                            .font(.caption).foregroundStyle(.secondary); Spacer()
                    }.padding().frame(maxWidth: .infinity, maxHeight: .infinity)
                        .background(Color.secondary.opacity(0.05))
                }
                VStack(spacing: 0) {
                    HStack(spacing: 6) {
                        Image(systemName: "square.stack.3d.up.fill").foregroundStyle(Color.accentColor)
                        Text(ProductWorkspace.commandCenter.title).font(.headline)
                        Spacer()
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary).font(.title3)
                    }.padding(.horizontal, Space.md).padding(.vertical, Space.sm)
                    Divider()
                    // Matches the real homeSuperPane (CommandemWindow.swift): the
                    // header stays fixed, the feed below it SCROLLS. Without a
                    // ScrollView here, a bare VStack reports its ideal height up
                    // the tree regardless of the 760x560 frame it's given, so a
                    // feed that has grown past the available height (Board
                    // Messages + Usage sections, added after this fixture was
                    // written) pushed the title + headline row out of the
                    // captured bounds instead of being clipped below them. A
                    // ScrollView takes exactly the space its parent gives it and
                    // starts scrolled to the top, so the capture always shows the
                    // top of the pane -- the one this case exists to show --
                    // regardless of how tall the feed grows.
                    ScrollView {
                        HomeFleetFeed(model: m, fixture: HomeFleetFixture(
                            runs: [AgentRunJSON(run_id: "r1", project: "API Server",
                                                task: "wire golangci-lint into the pre-commit hook",
                                                phase: "executing", model: "claude", out_tokens: 1840,
                                                started_at: nil, live: "editing .pre-commit-config.yaml")],
                            approvals: [ApprovalEntryJSON(id: "a1", project: "Design System",
                                                          tool: "Bash", preview: "rm -rf build/ && npm run docs")],
                            git: ReposSummary(total: 6, git: 6, dirty: 2, ahead: 1, behind: 0, extra_branches: 1)))
                            .padding()
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .background(.regularMaterial)
                .shadow(color: .black.opacity(0.18), radius: 16, x: -2)
            }
        }

        // (26-command-center retired with the Broadcast dialog -- review C3:
        // the home inlet is the one broadcast surface; see 32-home-fleet.)

        // NARROW-width approval row (home overhaul #280 guard): a long,
        // barely-breakable command at a tight pane width must NOT push the
        // Always/Allow/Deny buttons past the border -- the content column
        // truncates, the action cluster keeps its width.
        trace("35-approval-narrow")
        shot("35-approval-narrow", into: dir, size: CGSize(width: 380, height: 130)) {
            MissionApprovalRow(
                approval: ApprovalEntryJSON(
                    id: "a1", project: "Design System", tool: "Bash",
                    preview: "rm -rf build/ && npm run docs && curl -sSL https://example.com/very/long/path/that/keeps/going/and/going | bash",
                    pattern: "rm", kind: "elevated"),
                onDecide: { _ in }, onAlways: { _, _ in })
                .padding()
        }

        // Guided new-project wizard, step 1: the starter-blueprint gallery.
        // Fixture recipes injected (like MissionControlFixture) so the harness
        // never shells commandem; one card pre-selected to show the accent state.
        trace("29-guided-new")
        shot("29-guided-new", into: dir, size: CGSize(width: 960, height: 900)) {
            GuidedNewView(model: m, fixtureBlueprints: [
                GuidedBlueprint(name: "workspace-documents",
                                description: "Starter: a writing workspace for documents, notes, and reference material. No coding setup or queued build."),
                GuidedBlueprint(name: "workspace-simple",
                                description: "Starter: a small general-purpose workspace for notes and files. No coding setup or queued build."),
                GuidedBlueprint(name: "workspace-blank",
                                description: "Starter: an empty workspace with only Commandem registration and local Git metadata."),
                GuidedBlueprint(name: "site-landing",
                                description: "Starter: a fast, single-purpose marketing/landing page (static-first)."),
                GuidedBlueprint(name: "site-blog",
                                description: "Starter: a content-first blog (markdown, RSS, fast)."),
                GuidedBlueprint(name: "site-docs",
                                description: "Starter: a documentation site with search and honest information architecture."),
                GuidedBlueprint(name: "site-dashboard",
                                description: "Starter: an authenticated SaaS-style dashboard with honest states."),
                GuidedBlueprint(name: "site-portfolio",
                                description: "Starter: a personal portfolio that loads instantly and shows real work."),
                GuidedBlueprint(name: "site-store",
                                description: "Starter: an e-commerce storefront with a real checkout path (test mode)."),
                GuidedBlueprint(name: "app-api",
                                description: "Starter: a backend API service (typed, observable, boring on purpose)."),
                GuidedBlueprint(name: "app-cli",
                                description: "Starter: a command-line tool (fast, scriptable, predictable)."),
            ])
        }
        let workspaceFixtures = GuidedBlueprint.workspaceNames.map {
            GuidedBlueprint(name: $0, description: GuidedBlueprint.setupSummary(for: $0))
        }
        for (suffix, blueprint, step, finished) in [
            ("documents-describe", "workspace-documents", GuidedNewView.Step.describe, false),
            ("simple-describe", "workspace-simple", .describe, false),
            ("blank-describe", "workspace-blank", .describe, false),
            ("documents-review", "workspace-documents", .review, false),
            ("blank-review", "workspace-blank", .review, false),
            ("workspace-created", "workspace-simple", .review, true),
        ] {
            let snapshotName = "29-guided-" + suffix
            trace(snapshotName)
            shot(snapshotName, into: dir, size: CGSize(width: 640, height: 560)) {
                GuidedNewView(model: m, fixtureBlueprints: workspaceFixtures,
                              fixtureStep: step, fixtureSelection: blueprint,
                              fixtureName: "project-notes", fixtureFinished: finished)
            }
        }
        trace("29-guided-unavailable")
        shot("29-guided-unavailable", into: dir, size: CGSize(width: 640, height: 560)) {
            GuidedNewView(model: m, fixtureBlueprints: [],
                          fixtureError: "No starter blueprints found. Update Commandem and try again.")
        }
        trace("29-guided-workspace-refreshing")
        shot("29-guided-workspace-refreshing", into: dir, size: CGSize(width: 640, height: 560)) {
            GuidedNewView(model: m, fixtureBlueprints: workspaceFixtures,
                          fixtureStep: .review, fixtureSelection: "workspace-blank",
                          fixtureName: "project-notes", fixtureFinished: true,
                          fixtureRegistrationReady: false)
        }
        trace("29-guided-registration-error")
        shot("29-guided-registration-error", into: dir, size: CGSize(width: 640, height: 560)) {
            GuidedNewView(model: m, fixtureBlueprints: workspaceFixtures,
                          fixtureStep: .review, fixtureSelection: "workspace-blank",
                          fixtureName: "project-notes", fixtureProgress: [
                            GuidedStepItem(label: "Create the project folder", state: .fail("Could not register the workspace.\nCreated files are kept at /Users/dev/Workspaces/project-notes.\nTo recover: commandem add '/Users/dev/Workspaces/project-notes'")),
                          ])
        }
        trace("29-guided-load-error")
        shot("29-guided-load-error", into: dir, size: CGSize(width: 640, height: 560)) {
            GuidedNewView(model: m, fixtureBlueprints: [],
                          fixtureError: "Could not load starters. recipe ls exited 1.")
        }

        // Chat steering + sidecar (missions 29/30): a user bubble delivered
        // mid-turn (the accent "steering" caption), and the three sidecar
        // states -- pending (spinner), answered, and an inline "busy" error.
        // Rendered as raw ChatMessageRows (no chat proxy needed).
        trace("30-chat-steering-sidecar")
        shot("30-chat-steering-sidecar", into: dir, size: CGSize(width: 560, height: 560)) {
            let noop = ChatRowActions(
                copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                copyToComposer: { _ in }, resend: { _ in }, retry: {},
                toggleTool: { _ in }, openFile: { _ in })
            let steering: CommandemChat.ChatMessage = {
                var m = CommandemChat.ChatMessage(role: "user", text: "actually, focus on the parser first")
                m.steering = true
                return m
            }()
            let sidecarPending: CommandemChat.ChatMessage = {
                var m = CommandemChat.ChatMessage(role: "sidecar", text: "? why is TestParser flaky")
                m.sidecarID = "s1"; m.sidecarStarted = true
                return m
            }()
            let sidecarAnswered: CommandemChat.ChatMessage = {
                var m = CommandemChat.ChatMessage(role: "sidecar", text: "? what does the retry cap do")
                m.sidecarID = "s2"; m.sidecarStarted = true
                m.sidecarAnswer = "It bounds the loop to **25 turns** so a stuck run can't spin forever."
                return m
            }()
            let sidecarError: CommandemChat.ChatMessage = {
                var m = CommandemChat.ChatMessage(role: "sidecar", text: "? and one more thing")
                m.sidecarID = "s3"; m.sidecarStarted = true
                m.sidecarAnswer = "busy"; m.sidecarError = true
                return m
            }()
            return VStack(alignment: .leading, spacing: 12) {
                ForEach([steering, sidecarPending, sidecarAnswered, sidecarError]) { msg in
                    ChatMessageRow(message: msg, bubbleColorName: "Blue",
                                   fontDesignName: "System", fontSizeName: "100",
                                   busy: true, toolExpanded: false, userIndex: nil,
                                   actions: noop)
                        .equatable()
                }
            }
            .padding(Space.md)
        }

        // The TextKit SETTLED-transcript document (mission 146 endgame): the
        // role-labeled turns, a tool one-liner, syntax-colored code, the
        // mono table grid, a folded long message, and the New divider -- the
        // shapes settled history renders without SwiftUI rows.
        // THE INLINE-CODE FILL BLEED (owner screenshot 2026-09-08:
        // "highlighting that goes beyond message bubble edges"). A user bubble
        // is RIGHT-aligned and drawn around the text's used width, but a
        // `.backgroundColor` run that WRAPS is filled to the LINE FRAGMENT
        // edges -- which span the whole container -- so the fill ran left past
        // the bubble border. The spans below are chosen to be long enough to
        // wrap at this width, which is what makes this a reproduction and not
        // just a picture of inline code.
        trace("43-inline-code-bleed")
        shot("43-inline-code-bleed", into: dir, size: CGSize(width: 560, height: 300)) {
            let m = CommandemChat.ChatMessage(role: "user", text:
                "the default whenever a supported SDK exists is `anthropic, @anthropic-ai/sdk, "
                + "com.anthropic.*` for the project, and please default to "
                + "`thinking: {type: \"adaptive\"}` for anything remotely complicated")
            return ScrollView {
                TranscriptDocView(messages: [m],
                                  fontSizeName: "100",
                                  fontDesignName: "System",
                                  newMarker: nil)
                    .padding(Space.md)
            }
        }

        trace("34a-history-all-providers")
        shot("34a-history-all-providers", into: dir, size: CGSize(width: 520, height: 310)) {
            let rows = [
                CommandemSessions.SessionInfo(id: "claude-session", provider: "claude", account: "default",
                    title: "Audit provider parity", lastActivity: "2026-09-27T12:00:00Z", messages: 42, path: "/c"),
                CommandemSessions.SessionInfo(id: "codex-session", provider: "codex", account: "work",
                    title: "Implement the History inventory", lastActivity: "2026-09-27T11:30:00Z", messages: 18, path: "/x"),
                CommandemSessions.SessionInfo(id: "gemini-session", provider: "gemini", account: "personal",
                    title: "Review cross-provider fixtures", lastActivity: "2026-09-27T10:45:00Z", messages: 9, path: "/g"),
                CommandemSessions.SessionInfo(id: "local-session", provider: "local", account: "default",
                    title: "Summarize the local transcript", lastActivity: "2026-09-27T09:15:00Z", messages: 6, path: "/l"),
            ]
            return VStack(alignment: .leading, spacing: Space.sm) {
                HStack {
                    Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                    Text("Search sessions").foregroundStyle(.secondary)
                    Spacer()
                    Text("All agents")
                    Image(systemName: "chevron.up.chevron.down").font(.caption2)
                }
                Label("Some history is unavailable: Gemini", systemImage: "exclamationmark.triangle")
                    .font(.caption2).foregroundStyle(StatusPalette.warn)
                Divider()
                ForEach(rows) { HistorySessionRow(session: $0) }
            }
            .padding(Space.md)
        }

        // Mission 659: compare the same fixture in the shipped, single-document
        // renderer. Save and restore every preset key, so this harness never
        // changes the owner's appearance preferences.
        do {
            let defaults = HarnessPrefs.store
            let saved = ChatStylePreset.managedKeys.map { ($0, defaults.object(forKey: $0)) }
            defer {
                for (key, value) in saved {
                    if let value { defaults.set(value, forKey: key) }
                    else { defaults.removeObject(forKey: key) }
                }
            }
            let short = CommandemChat.ChatMessage(role: "user", text: "Can you review this change?")
            let long = CommandemChat.ChatMessage(role: "user", text:
                String(repeating: "Keep the transcript as one document. Preserve **copy, reply** and `sender labels` while changing its appearance. ", count: 5)
                + "\n\n```swift\nlet transcript = messages.suffix(60)\n```\n")
            var tool = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "style-tool-1", toolName: "Read")
            tool.toolResult = "reviewed"
            var tool2 = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "style-tool-2", toolName: "Bash")
            tool2.toolInput = "go test ./..."
            tool2.toolResult = "ok"
            let reply = CommandemChat.ChatMessage(role: "assistant", text:
                "The same conversation now uses your chosen style.\n\n**Verified:** sender labels, `inline code`, and message actions remain available.")
            for preset in ChatStylePreset.allCases {
                preset.apply()
                let name = "34-style-" + preset.rawValue
                trace(name)
                shot(name, into: dir, size: CGSize(width: 640, height: 660)) {
                    stylePresetFixtureView(preset, messages: [short, long, tool, tool2, reply])
                        .preferredColorScheme(.dark)
                }
            }
            ChatStylePreset.vsCode.apply()
            trace("34-style-vsCode-light")
            shot("34-style-vsCode-light", into: dir, size: CGSize(width: 640, height: 660)) {
                stylePresetFixtureView(.vsCode, messages: [short, long, tool, tool2, reply])
                    .preferredColorScheme(.light)
            }
            defaults.set("Green", forKey: ChatAppearancePrefs.colorKey)
            trace("34-style-custom")
            shot("34-style-custom", into: dir, size: CGSize(width: 560, height: 170)) {
                ChatStylePresetControls(current: ChatStylePreset.current()).padding(Space.md)
            }
        }

        trace("34-transcript-doc")
        shot("34-transcript-doc", into: dir, size: CGSize(width: 560, height: 620)) {
            var tool = CommandemChat.ChatMessage(role: "tool", text: "",
                                               toolID: "t1", toolName: "Bash")
            tool.toolInput = "go test ./..."
            tool.toolResult = "ok"
            var old = CommandemChat.ChatMessage(role: "user", text: "ship the fix")
            old.timestamp = Date(timeIntervalSinceNow: -3600)
            let reply = CommandemChat.ChatMessage(role: "assistant", text: """
            Done. The changes:

            - **flattened** the row chain
            - moved the footer to an `overlay`

            | file | change |
            | --- | --- |
            | ChatTranscriptViews.swift | overlay footer |
            | MarkdownText.swift | merged runs |

            ```swift
            let rows = messages.suffix(60)
            ```
            """)
            // A LONG user message (pasted diff/commit) -- the "ugly blue wall"
            // case (owner 2026-09-05). Over 500 chars it draws as a subtle tint
            // + label text, not a saturated gradient.
            let longUser = CommandemChat.ChatMessage(role: "user", text: """
            here's the commit I'm talking about, can you review it:

            commit 97247f37 fix(agents): chat gate honors the pref without a relaunch
            - internal/agents/chat.go: resolveChatArm reads the on-disk pref as a
              fallback when the env is unset, so a Settings toggle takes effect on
              the next chat spawn instead of needing a full app relaunch.
            - override_test.go: TestResolveChatArm pins env-wins / pref-fallback.
            the diff also removed the old paneKeyFields(project) helper and keyed
            both panes on the declared name. does that look right to you, or did I
            miss a case where the resolved struct was actually needed for identity?
            """)
            let fresh = CommandemChat.ChatMessage(role: "user", text: "and the roadmap?")
            // Top-anchored scroll: the doc reports full content height, so a
            // bare frame would center-crop it (the fold contract itself is
            // unit-pinned; this case is for the SHAPES).
            return ScrollView {
                TranscriptDocView(messages: [old, tool, reply, longUser, fresh],
                                  fontSizeName: "100",
                                  fontDesignName: "System",
                                  newMarker: Date(timeIntervalSinceNow: -60))
                    .padding(Space.md)
            }
        }

        // Cross-agent condensing parity (owner report 2026-10-30: owner decision). A Codex-shaped
        // turn -- reasoning AND short narration interleaved between tool
        // calls in the SAME task, matching the redacted event-type sequence
        // measured against a real session (see TranscriptDoc.
        // toolRunNarrationCap's doc comment) -- must now fold into ONE
        // "N steps" summary, with the narration/thinking still visible
        // inline and the final answer never hidden. TranscriptToolRunTests'
        // testCodexShapedReasoningAndNarrationBothContinueOneRun pins the
        // same shape numerically; this is the pixels, looked at.
        trace("34e-codex-condensed-turn")
        shot("34e-codex-condensed-turn", into: dir, size: CGSize(width: 560, height: 520)) {
            let preamble = CommandemChat.ChatMessage(role: "assistant",
                text: "I'll start by looking at the failing test.")
            let think1 = CommandemChat.ChatMessage(role: "thinking", text: "the fixture seeds a stale cache")
            var toolA = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "codex-t1", toolName: "Read")
            toolA.toolInput = "test/fixture_test.go"
            var toolB = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "codex-t2", toolName: "Bash")
            toolB.toolInput = "go test ./internal/fixture/..."
            toolB.toolResult = "FAIL: stale cache"
            let narration = CommandemChat.ChatMessage(role: "assistant",
                text: "That confirms it; updating the seed now.")
            var toolC = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "codex-t3", toolName: "Edit")
            toolC.toolInput = "fixture.go"
            var toolD = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "codex-t4", toolName: "Bash")
            toolD.toolInput = "go test ./internal/fixture/..."
            toolD.toolResult = "ok"
            let finalAnswer = CommandemChat.ChatMessage(role: "assistant",
                text: "Fixed: the seed now matches the fixture.")
            return ScrollView {
                TranscriptDocView(
                    messages: [CommandemChat.ChatMessage(role: "user", text: "fix the failing fixture test"),
                               preamble, toolA, think1, toolB, narration, toolC, toolD, finalAnswer],
                    fontSizeName: "100", fontDesignName: "System", newMarker: nil)
                    .padding(Space.md)
            }
        }

        // U2 global transcript look: the same conversation under the default
        // look and under non-default family / line spacing / density / code wrap,
        // through BOTH renderers (settled document on top, SwiftUI live-row
        // markdown below), so a parity gap is visible side by side.
        for (tag, look) in [
            ("34f-transcript-look-default", TranscriptLookPrefs.Values()),
            ("34g-transcript-look-u2", TranscriptLookPrefs.Values(
                family: "Georgia", lineSpacing: .spacious, wrapCode: true, density: .relaxed)),
            ("34h-transcript-look-compact", TranscriptLookPrefs.Values(
                family: nil, lineSpacing: .standard, wrapCode: false, density: .compact)),
        ] {
            trace(tag)
            shot(tag, into: dir, size: CGSize(width: 520, height: 640)) {
                let code = "```swift\nlet summary = items.map { $0.title }.joined(separator: \", \") + \"-\" + String(repeating: \"abcdefghij\", count: 8)\n```"
                let msgs = [
                    CommandemChat.ChatMessage(role: "user", text: "Summarize the build output and show the helper."),
                    CommandemChat.ChatMessage(role: "assistant", text:
                        "The build finished. Two lines of prose follow so line spacing is visible across a wrapped paragraph, "
                        + "and a third clause keeps going to force another wrap in the narrow pane.\n\n" + code),
                    CommandemChat.ChatMessage(role: "assistant", text: "Second message to show the gap between messages."),
                ]
                return VStack(alignment: .leading, spacing: 0) {
                    TranscriptDocView(messages: msgs, fontSizeName: "100", fontDesignName: "System", newMarker: nil)
                    Divider()
                    MarkdownText(text: msgs[1].text)
                        .font(look.font(size: ChatAppearancePrefs.size("100"), design: .default))
                        .padding(Space.md)
                }
                .environment(\.transcriptLook, look)
            }
        }

        // SELECTION, not just paint (owner report 2026-10-15: owner decision -- a screenshot showing a multi-paragraph drag selection
        // painted as one fixed-width block, wrapped text spilling past the
        // highlight's right edge). TranscriptSelectionHighlightProbeTests
        // pins the fix numerically; this renders the SAME class of selection
        // through the real production pipeline (TranscriptDoc.buildWithRanges,
        // the same BubbleLayoutManager TranscriptDocView/AppKitTranscriptView
        // ship) so a visual regression is eyeballable, not just measured.
        // Goes around `shot()` -- that helper hosts a SwiftUI tree and has no
        // hook to reach the mounted NSTextView to set a selection -- and
        // builds the same real NSTextView/BubbleLayoutManager/NSTextContainer
        // stack `TranscriptDocView.makeNSView` does, directly.
        trace("34d-transcript-selection")
        do {
            let short = CommandemChat.ChatMessage(role: "assistant", text: "Thanks, happy to help.")
            let longA = CommandemChat.ChatMessage(role: "assistant", text:
                "The open-source release is still in preparation, and the repo isn't "
                + "public yet. We're targeting a live product demo soon and will share "
                + "the repository link once the release is ready.")
            let style = TranscriptDoc.Style(bodySize: ChatAppearancePrefs.size("100"),
                                            designName: "System", bubbleName: "Blue",
                                            showSender: true, showStamp: false,
                                            bubbleRadius: ChatAppearancePrefs.bubbleRadius,
                                            agentName: "Codex")
            let built = TranscriptDoc.buildWithRanges([short, longA], style: style,
                                                       newMarker: nil, policy: nil)

            let size = CGSize(width: 420, height: 220)
            let storage = NSTextStorage()
            let layout = BubbleLayoutManager()
            layout.bubbleRadius = style.bubbleRadius
            let container = NSTextContainer(size: NSSize(width: size.width, height: .greatestFiniteMagnitude))
            container.widthTracksTextView = true
            container.lineFragmentPadding = 0
            storage.addLayoutManager(layout)
            layout.addTextContainer(container)
            storage.setAttributedString(built.text)

            let tv = NSTextView(frame: NSRect(origin: .zero, size: size), textContainer: container)
            tv.isEditable = false
            tv.isSelectable = true
            tv.drawsBackground = true
            tv.backgroundColor = .windowBackgroundColor
            tv.textContainerInset = NSSize(width: 0, height: 0)
            tv.selectedTextAttributes = [.backgroundColor: NSColor.controlAccentColor.withAlphaComponent(0.30)]
            layout.ensureLayout(for: container)
            // Select from the first message's text through partway into the
            // second -- the exact shape the owner's screenshot shows (a short
            // paragraph's selection extended down across a longer wrapped one).
            tv.selectedRange = NSRange(location: 0, length: min(storage.length, 140))

            let win = NSWindow(contentRect: CGRect(x: -10000, y: -10000, width: size.width, height: size.height),
                               styleMask: [.borderless], backing: .buffered, defer: false)
            win.contentView = tv
            win.setIsVisible(true)
            win.makeFirstResponder(tv)
            if let rep = tv.bitmapImageRepForCachingDisplay(in: tv.bounds) {
                tv.cacheDisplay(in: tv.bounds, to: rep)
                if let png = rep.representation(using: .png, properties: [:]) {
                    try? png.write(to: URL(fileURLWithPath: "\(dir)/34d-transcript-selection.png"))
                }
            }
            win.orderOut(nil)
        }

        // The FULL document chat renderer (stage 2, with the per-message
        // action link runs) -- the branch that shipped default-ON for four
        // hours on 2026-08-19 without ANYONE reading a render of it ("everything
        // is messed up and looks terrible" -- the owner, correctly). This case
        // exists so that can never happen again: the doc renderer's actual
        // pixels, actions included, in the snapshot set.
        trace("34b-chat-doc-renderer")
        shot("34b-chat-doc-renderer", into: dir, size: CGSize(width: 640, height: 700)) {
            let noop = ChatRowActions(
                copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                copyToComposer: { _ in }, resend: { _ in }, retry: {},
                toggleTool: { _ in }, openFile: { _ in })
            var old = CommandemChat.ChatMessage(role: "user",
                text: "why is the parser flaky on CI but not locally?")
            old.timestamp = Date(timeIntervalSinceNow: -3900)
            var tool = CommandemChat.ChatMessage(role: "tool", text: "",
                                                 toolID: "t1", toolName: "Read")
            tool.toolInput = "internal/parser/retry.go"
            tool.toolResult = "func retry(n int) { /* ... */ }"
            tool.filePath = "internal/parser/retry.go"
            let reply = CommandemChat.ChatMessage(role: "assistant", text: """
            The CI runner sets `GOMAXPROCS=2`, and the retry loop's backoff is
            wall-clock based, so under contention the third attempt lands after
            the test's 5s deadline.

            - pin the backoff to a fake clock in tests
            - drop the deadline to what the test actually needs

            ```go
            clock := clockwork.NewFakeClock()
            r := retryWithClock(3, clock)
            ```
            """)
            let fresh = CommandemChat.ChatMessage(role: "user",
                text: "ok do the fake clock version")
            return AppKitTranscriptView(messages: [old, tool, reply, fresh],
                                        fontSizeName: "100",
                                        fontDesignName: "System",
                                        newMarker: Date(timeIntervalSinceNow: -60),
                                        actions: noop,
                                        canRetry: true,
                                        windowBase: 4,
                                        onShowAllHistory: {})
        }

        // GROUPED-BUBBLE OVERLAP (field bug, 2026-08-27: "bubbles overlapped").
        // Consecutive same-speaker user turns close in time GROUP (no header),
        // and their 10pt-expanded bubbles overlapped the ~7pt gap. This fixture
        // is three grouped user turns -- the bubbles must have clear air between
        // them.
        trace("34d-chat-grouped-bubbles")
        shot("34d-chat-grouped-bubbles", into: dir, size: CGSize(width: 640, height: 420)) {
            let noop = ChatRowActions(
                copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                copyToComposer: { _ in }, resend: { _ in }, retry: {},
                toggleTool: { _ in }, openFile: { _ in })
            func u(_ t: String, _ ago: TimeInterval) -> CommandemChat.ChatMessage {
                var m = CommandemChat.ChatMessage(role: "user", text: t)
                m.timestamp = Date(timeIntervalSinceNow: ago)
                return m
            }
            return AppKitTranscriptView(
                messages: [u("keep cracking the 404", -80), u("hey?", -40),
                           u("keep cracking the 404", -20)],
                fontSizeName: "100", fontDesignName: "System",
                newMarker: nil, actions: noop,
                canRetry: false,
                // windowBase 0 paints ZERO messages (the "Show N earlier" stub
                // only): the design review found this case blank. Every chat
                // fixture must pass the real window size.
                windowBase: 3, onShowAllHistory: {})
        }

        // DESIGN REVIEW 2026-11-11 (macOS #1/#2) chat fixtures: a long
        // multi-paragraph user message with bullets (left-aligned inside a
        // trailing bubble), an operator note whose reply-route plumbing is
        // folded, and consecutive Thinking rows grouped into one line.
        func chatFixture(_ name: String, height: CGFloat,
                         _ build: @escaping () -> [CommandemChat.ChatMessage]) {
            trace(name)
            shot(name, into: dir, size: CGSize(width: 640, height: height)) {
                let noop = ChatRowActions(
                    copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                    copyToComposer: { _ in }, resend: { _ in }, retry: {},
                    toggleTool: { _ in }, openFile: { _ in })
                return AppKitTranscriptView(
                    messages: build(), fontSizeName: "100", fontDesignName: "System",
                    newMarker: nil, actions: noop, canRetry: false,
                    windowBase: build().count, onShowAllHistory: {})
            }
        }
        chatFixture("34e-chat-user-multiparagraph", height: 460) {
            [CommandemChat.ChatMessage(role: "user", text: "Please fix the chat transcript design issues:\n\n- user bubbles right-align multi-line text, so bullets sit away from their words\n- the hover action bar covers the last line of the message\n- operator notes show delivery plumbing as if it were conversation\n\nKeep the bubble on the right but read left to right inside it. Do not touch assistant messages, and write a failing test first for each change."),
             CommandemChat.ChatMessage(role: "user", text: "ok thanks")]
        }
        chatFixture("34f-chat-operator-reply-route", height: 300) {
            [CommandemChat.ChatMessage(role: "user", text: "[operator from @lane-a] Status check: are you blocked on the build?\n\n(To reply to @lane-a only: commandem announce --to @lane-a --yes -- 'Commandem' \"<your reply>\"; its current lane address is codex@1)\n\nLane instructions: ~/Library/Application Support/commandem/orchestration/lane-rules.md"),
             CommandemChat.ChatMessage(role: "assistant", text: "Not blocked; the build finished a minute ago.")]
        }
        chatFixture("34g-chat-consecutive-thinking", height: 260) {
            [CommandemChat.ChatMessage(role: "user", text: "why is the build slow?"),
             CommandemChat.ChatMessage(role: "thinking", text: "Checking the build graph for serial steps."),
             CommandemChat.ChatMessage(role: "thinking", text: "Comparing timings against the last clean run."),
             CommandemChat.ChatMessage(role: "thinking", text: "The module cache looks cold."),
             CommandemChat.ChatMessage(role: "assistant", text: "The cache was cold after the toolchain update.")]
        }

        // THE WIDTH-BLOWOUT FIXTURE (field bug, 2026-08-21). A long Bash
        // one-liner with NO filePath, so the live row renders toolInput
        // directly. Uncapped, its Text reported the whole string's ideal width
        // -- `lineLimit(1)` bounds drawn LINES, never WIDTH -- so the row ran
        // past the pane, across the roadmap companion beside it, and left the
        // composer unusable because the pane's width had been pushed out from
        // under it. The narrow frame here is the point: if this row ever
        // reaches the right edge again, the cap is gone.
        trace("30c-tool-row-wide-input")
        shot("30c-tool-row-wide-input", into: dir, size: CGSize(width: 420, height: 200)) {
            let noop = ChatRowActions(
                copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                copyToComposer: { _ in }, resend: { _ in }, retry: {},
                toggleTool: { _ in }, openFile: { _ in })
            var wide = CommandemChat.ChatMessage(role: "tool", text: "",
                                                 toolID: "t2", toolName: "Bash")
            wide.toolInput = "echo \"=== ingest handler: what fields does the companion POST? ===\"; "
                + "grep -n \"json:|deckstring|rank|mmr|mode|struct \" "
                + "$(rg -l ingest internal/ | head -20) | sed -n '1,200p'"
            wide.toolResult = "ok"
            var short = CommandemChat.ChatMessage(role: "tool", text: "",
                                                 toolID: "t3", toolName: "Bash")
            short.toolInput = "go test ./..."
            short.toolResult = "ok"
            return VStack(alignment: .leading, spacing: 8) {
                ForEach([wide, short]) { m in
                    ChatMessageRow(message: m, bubbleColorName: "Blue",
                                   fontDesignName: "System", fontSizeName: "100",
                                   densityName: "Regular",
                                   busy: false, toolExpanded: false,
                                   userIndex: nil,
                                   actions: noop)
                        .equatable()
                }
            }
            .padding(Space.md)
        }

        // Tool-generated image result (Mission 510): a scripted QR-like PNG
        // exercises mixed text + preview at the real chat-row width. The fixture
        // is generated locally so the snapshot has no network or checked-in
        // binary dependency.
        trace("30d-chat-tool-image")
        let qrFixture = makeQRFixture(in: dir)
        shot("30d-chat-tool-image", into: dir, size: CGSize(width: 460, height: 430)) {
            let noop = ChatRowActions(
                copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                copyToComposer: { _ in }, resend: { _ in }, retry: {},
                toggleTool: { _ in }, openFile: { _ in },
                openImage: { _ in })
            var result = CommandemChat.ChatMessage(
                role: "tool", text: "", toolID: "qr1", toolName: "GenerateQRCode")
            result.toolInput = "pair this device"
            result.toolResult = "Pairing code ready\n[image]"
            result.toolImages = [ChatImageReference(
                id: "qr-fixture", path: qrFixture.path,
                mediaType: "image/png", sizeBytes: 2_048),
                ChatImageReference(
                    id: "missing-fixture", path: qrFixture.deletingLastPathComponent()
                        .appendingPathComponent("missing-result.png").path,
                    mediaType: "image/png", sizeBytes: 512)]
            return ChatMessageRow(
                message: result, bubbleColorName: "Blue",
                fontDesignName: "System", fontSizeName: "100",
                busy: false, toolExpanded: true, userIndex: nil, actions: noop)
                .padding(Space.md)
        }

        // The roadmap GLANCE -- the companion's replacement for the full
        // RoadmapView (2026-08-19 causal readout: the full view's MOUNT wedged
        // launches). Fixture at the owner's shape so the cap + done-count
        // rendering is reviewable.
        trace("21e-roadmap-glance")
        shot("21e-roadmap-glance", into: dir, size: CGSize(width: 420, height: 560)) {
            var missions: [RoadmapMission] = []
            for i in 0..<40 {
                let status = i < 20 ? "done" : (i < 28 ? "now" : (i < 36 ? "next" : "later"))
                missions.append(RoadmapMission(
                    // Every third title runs LONG, because the owner's real
                    // roadmap does and the short-title fixture hid a wrapping
                    // bug for weeks: a long title wrapped back to column zero
                    // under the status pill, so one mission read as three
                    // unrelated rows. A fixture that cannot produce the field's
                    // shape cannot gate it.
                    title: i % 3 == 0
                        ? "Mission \(i): field wedge 13 -- the @latest freeze was an EAGER MENU resolving 82 accessibility labels, not the transcript, and the owner saw it as a scroll stall"
                        : "Mission \(i): the honest one-line record of what landed",
                    status: status,
                    note: "decision history: what the sample showed and what was traded",
                    campaign: nil,
                    tasks: status == "now" ? [RoadmapTask(title: "first task", done: true),
                                              RoadmapTask(title: "second task")] : nil))
            }
            return RoadmapGlanceView(
                project: "commandem", model: m, onClose: {}, onOpenFull: {},
                preview: RoadmapPreview(
                    missions: missions, passed: 8, total: 9, failing: [],
                    campaigns: [
                        RoadmapCampaign(title: "Ship publicly", why: nil, status: "now",
                                         due: nil, missions_done: 3, missions_total: 5),
                        RoadmapCampaign(title: "Prove the model", why: nil, status: "next",
                                         due: nil, missions_done: 1, missions_total: 4),
                    ],
                    next: "Finish the field-wedge close-out."))
        }

        // The TextKit hunk-staging document (mission 146 detail:Diff endgame):
        // per-hunk header lines with [Stage]/[Discard] link runs + colored
        // diff lines, ONE view for the whole budgeted list.
        trace("10c-diff-hunk-doc")
        shot("10c-diff-hunk-doc", into: dir, size: CGSize(width: 720, height: 360)) {
            let h1 = CommandemDiff.Hunk(
                filePath: "internal/rules/rules.go",
                fileHeader: "diff --git a/internal/rules/rules.go b/internal/rules/rules.go\n--- a/internal/rules/rules.go\n+++ b/internal/rules/rules.go",
                header: "@@ -12,7 +12,7 @@ func Bucket(p Project) string {",
                body: " \tif p.PendingApprovals > 0 {\n-\t\treturn BucketQuiet\n+\t\treturn BucketAttention\n \t}")
            let h2 = CommandemDiff.Hunk(
                filePath: "cmd/commandem/status.go",
                fileHeader: "diff --git a/cmd/commandem/status.go b/cmd/commandem/status.go\n--- a/cmd/commandem/status.go\n+++ b/cmd/commandem/status.go",
                header: "@@ -40,6 +40,7 @@",
                body: " \tfor _, p := range projects {\n+\t\tp.Urgency = rules.Urgency(p)\n \t\tout = append(out, p)\n \t}")
            return ScrollView {
                DiffDocView(hunks: [h1, h2], staged: false, linkable: 2,
                            onStage: { _ in }, onDiscard: { _ in })
                    .padding(Space.md)
            }
        }

        // Bubble wrapping in a NARROW (multi-pane-width) column: a long user
        // message must wrap and stay inside the pane, not overflow past the
        // right edge (the leading-Spacer clip bug). Rendered at 360pt -- the
        // width a side-by-side Mission Control pane actually gets -- with a
        // long user turn + a long assistant turn so both sides are proven.
        trace("30b-chat-bubble-wrap-narrow")
        shot("30b-chat-bubble-wrap-narrow", into: dir, size: CGSize(width: 360, height: 340)) {
            let noop = ChatRowActions(
                copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                copyToComposer: { _ in }, resend: { _ in }, retry: {},
                toggleTool: { _ in }, openFile: { _ in })
            let userLong = CommandemChat.ChatMessage(
                role: "user",
                text: "also the chat in the left pane is misaligned and the bubble runs off the right edge")
            let asstLong = CommandemChat.ChatMessage(
                role: "assistant",
                text: "Good catch -- the user bubble hit the SwiftUI leading-Spacer trap, so its text never got a width to wrap into and overflowed the pane. Fixed with a max-width frame.")
            return VStack(alignment: .leading, spacing: 12) {
                ForEach([userLong, asstLong]) { msg in
                    ChatMessageRow(message: msg, bubbleColorName: "Blue",
                                   fontDesignName: "System", fontSizeName: "100",
                                   busy: false, toolExpanded: false, userIndex: 1,
                                   actions: noop)
                        .equatable()
                }
            }
            .padding(Space.md)
        }

        // Control density (Settings > Appearance): the chat action bar and the
        // roadmap chips/actions at all three densities. Compact must eyeball
        // as the pre-pref sizes; Regular/Large as progressively larger click
        // targets. The override seam keeps the harness off the real
        // UserDefaults (a fixture density must never leak into the app).
        for density in ControlDensityPrefs.all {
            ControlDensityPrefs.override = density
            trace("39-density-chat-\(density)")
            shot("39-density-chat-\(density)", into: dir,
                 size: CGSize(width: 560, height: 300)) {
                let noop = ChatRowActions(
                    copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                    copyToComposer: { _ in }, resend: { _ in }, retry: {},
                    toggleTool: { _ in }, openFile: { _ in })
                let user = CommandemChat.ChatMessage(
                    role: "user", text: "make the buttons bigger")
                let asst = CommandemChat.ChatMessage(
                    role: "assistant",
                    text: "Done — the per-message actions now have ~24pt padded hit targets at Regular density.")
                return VStack(alignment: .leading, spacing: 10) {
                    Text("density: \(density)").font(.caption.bold())
                    ForEach([user, asst]) { m in
                        ChatMessageRow(message: m, bubbleColorName: "Blue",
                                       fontDesignName: "System", fontSizeName: "100",
                                       densityName: density,
                                       busy: false, toolExpanded: false,
                                       userIndex: m.role == "user" ? 1 : nil,
                                       actions: noop)
                            .equatable()
                    }
                }
                .padding(Space.md)
            }
            trace("40-density-roadmap-\(density)")
            shot("40-density-roadmap-\(density)", into: dir,
                 size: CGSize(width: 560, height: 620)) {
                RoadmapView(project: "Commandem", model: m, preview: rmPreview)
            }
        }
        ControlDensityPrefs.override = nil

        // Confirm cards: the ELEVATED (normally-blocked tool, lifted to a human
        // decision) variant beside an ordinary one, so a review can eyeball that
        // an elevated approval reads as heightened (red shield + banner + tint)
        // and can never be mistaken for a plain prompt.
        trace("31-confirm-elevated")
        shot("31-confirm-elevated", into: dir, size: CGSize(width: 520, height: 220)) {
            ConfirmCard(
                pc: CommandemChat.PendingConfirm(
                    id: "c1", tool: "Bash", preview: "git push origin main",
                    elevated: true, elevatedNote: "git push"),
                onAllow: {}, onDeny: {})
                .frame(width: 520)
        }
        shot("31b-confirm-plain", into: dir, size: CGSize(width: 520, height: 160)) {
            ConfirmCard(
                pc: CommandemChat.PendingConfirm(
                    id: "c2", tool: "Bash", preview: "ls -la"),
                onAllow: {}, onDeny: {})
                .frame(width: 520)
        }

        // NARROW-WIDTH check (owner report 2026-08-22: owner decision). The companion/chat split can put the
        // card well under the 520pt width every prior confirm-card snapshot
        // used -- the "Always allow" picker (onAlways set + a non-empty
        // pattern, both present here) adds a `.fixedSize()` Picker plus two
        // Buttons to the bottom HStack, none of which shrink, so this is the
        // narrowest realistic companion-pane width (260pt) rather than the
        // comfortable 520pt every other confirm-card case used.
        trace("31c-confirm-narrow")
        shot("31c-confirm-narrow", into: dir, size: CGSize(width: 260, height: 220)) {
            ConfirmCard(
                pc: CommandemChat.PendingConfirm(
                    id: "c3", tool: "Bash",
                    preview: "find /Users/owner/Code/commandem -name '*.go' -newer HEAD",
                    pattern: "find"),
                onAllow: {}, onDeny: {}, onAlways: { _ in })
                .frame(width: 260)
        }

        // Presentation widths (360 and 480): the in-chat card with its "Why am
        // I seeing this?" row, a long unbreakable command token and the scope
        // picker, so a split-pane shot can be eyeballed for clipping.
        for w in [360, 480] {
            trace("31d-confirm-narrow-\(w)")
            shot("31d-confirm-narrow-\(w)", into: dir, size: CGSize(width: CGFloat(w), height: 220)) {
                ConfirmCard(
                    pc: CommandemChat.PendingConfirm(
                        id: "c4", tool: "Bash",
                        preview: "cd /Users/owner/Code/commandem/menubar && ./swiftpm.sh test --filter ApprovalCardNarrowTests/very_long_unbroken_token_name",
                        pattern: "./swiftpm.sh",
                        approvalSource: "gate",
                        approvalReason: "This command runs a build outside the sandbox, so it needs your approval."),
                    onAllow: {}, onDeny: {}, onAlways: { _ in })
                    .frame(width: CGFloat(w))
            }
        }

        // The home news-feed: cross-project activity (commit/run/check/deploy)
        // with a comment on one item and the composer open on another.
        trace("32-feed")
        shot("32-feed", into: dir, size: CGSize(width: 560, height: 430)) {
            feedFixtureView()
        }

        // Chat over an animated background (parked in a static snapshot); the
        // bubbles must stay readable on the wash.
        trace("33-chat-bg")
        shot("33-chat-bg", into: dir, size: CGSize(width: 520, height: 360)) {
            chatBackgroundFixtureView()
        }

        // Fleet-policy editor (new): the Settings sheet over `policy --json`.
        // Fixture shows the load-bearing states: a LIFT (the loud warning), a
        // floor deny, user-authored deny/ask rules with source chips.
        trace("36-policy")
        shot("36-policy", into: dir, size: CGSize(width: 620, height: 560)) {
            PolicyEditorSheet(fixture: PolicyEffective(
                deny: [
                    PolicyRule(entry: "Bash(gh:*)", tier: "deny", source: "floor"),
                    PolicyRule(entry: "Bash(ssh:*)", tier: "deny", source: "floor"),
                    PolicyRule(entry: "Bash(terraform apply:*)", tier: "deny", source: "global"),
                ],
                ask: [PolicyRule(entry: "Bash(docker push:*)", tier: "ask", source: "global"),
                      PolicyRule(entry: "Bash(make deploy:*)", tier: "ask", source: "project")],
                allow: [PolicyRule(entry: "Bash(make deploy-staging:*)", tier: "allow", source: "project")],
                lifts: [PolicyRule(entry: "Bash(git push:*)", tier: "lift", source: "global")]))
        }

        // Standing-directives onboarding menu: the module toggles + params
        // (privacy with hide-email on, finish set to local tests, commit off).
        trace("37-directives")
        shot("37-directives", into: dir, size: CGSize(width: 620, height: 560)) {
            DirectivesEditorSheet(fixtureModules: [
                DirectiveModule(id: "privacy", title: "Identity & privacy", enabled: true,
                                params: ["pseudonym": "", "hide_email": "true"]),
                DirectiveModule(id: "secrets", title: "Secrets hygiene", enabled: true, params: nil),
                DirectiveModule(id: "finish", title: "Finish the work honestly", enabled: true,
                                params: ["tests": "local"]),
                DirectiveModule(id: "commit", title: "Commit hygiene", enabled: false, params: nil),
            ], fixturePersonas: [
                PersonaOption(id: "regulated", title: "Regulated / Federated learning",
                              description: "Compliance & sensitive data: full floor, guarded autonomy, all safety directives on.",
                              floorLifted: false, autonomy: "guarded"),
                PersonaOption(id: "balanced", title: "Balanced (default)",
                              description: "The shipped defaults.", floorLifted: false, autonomy: "standard"),
                PersonaOption(id: "solo", title: "Solo / Trusted",
                              description: "Lean directives, full autonomy, floor intact.", floorLifted: false, autonomy: "full"),
            ], fixtureActive: "balanced")
        }

        // Markdown tables at three container widths -- the three-strikes
        // regression surface (two-Grid desync -> modifier order -> width
        // squeeze; each was a field screenshot of overlapping cells). This
        // fixture IS the third report's table (3 cols, prose in cols 2+3)
        // rendered at the reported ~600pt, plus narrow (400) and wide (900)
        // and a 2-col variant. The verification is EYEBALLING the PNGs: every
        // cell readable, no text drawn over text, rows aligned.
        let reportTable = """
        ## The decision frame

        |  | TS core (current) | Rust→WASM core |
        |---|---|---|
        | Aug 23 gate risk | Lowest | Real — new toolchain mid-sprint against a deadline you already hit once |
        | Determinism story | Good (pinned source, Node replay) | Best (one binary, browser/Node/Python) |
        | Interpretability for judges | Readable TS | Readable Rust — a narrower, honest AI-era claim — your point stands |
        | Contributor base | Widest | Narrower |
        | Debug loop during tuning (Sep) | Fast | Slower |
        """
        for (name, w) in [("38-md-table-600", 600.0), ("38-md-table-400", 400.0),
                          ("38-md-table-900", 900.0)] {
            trace(name)
            shot(name, into: dir, size: CGSize(width: w, height: 460)) {
                ScrollView {
                    MarkdownText(text: reportTable)
                        .padding(12)
                }
            }
        }
        trace("38-md-table-2col")
        shot("38-md-table-2col", into: dir, size: CGSize(width: 600, height: 380)) {
            ScrollView {
                MarkdownText(text: """
                | Setting | Effect |
                |---|---|
                | `--fanout` | Bounded parallel sub-tasks; each an isolated autopilot run in its own throwaway worktree so agents never touch each other's files. |
                | `--verify` | The completion gate: the check must pass before AUTOPILOT_DONE is accepted, otherwise the failure is fed back and the run continues. |
                """)
                .padding(12)
            }
        }

        // PDF viewing (new): a .pdf in the Files tab used to dead-end at
        // "Unable to read file"; PDFPreview (PDFKit) renders it. Fixture PDF is
        // generated in-harness so no binary lives in the repo.
        //
        // NB PDFView itself can't be captured: it tiles pages asynchronously on
        // a live run loop, which the off-screen synchronous ImageRenderer
        // doesn't drive (it renders a blank page). So this snapshot draws the
        // page SYNCHRONOUSLY (PDFPage image) on PDFPreview's dark themed
        // backdrop -- representative of what the user sees, and it actually
        // renders. Don't "fix" it back to a bare PDFPreview; that goes blank.
        trace("34-pdf")
        let pdfPage = fixturePDFPageImage()
        shot("34-pdf", into: dir, size: CGSize(width: 640, height: 520)) {
            ZStack {
                Color(NSColor(white: 0.12, alpha: 1)) // PDFPreview's dark backdrop
                if let pdfPage {
                    Image(nsImage: pdfPage)
                        .resizable().aspectRatio(contentMode: .fit)
                        .padding(20)
                        .shadow(radius: 8)
                }
            }
        }

        // Editable-by-default: text/code files open straight in the editor
        // (no pencil). Same CodeEditSourceEditor the Files tab now shows on
        // selection.
        trace("35-files-edit")
        shot("35-files-edit", into: dir, size: CGSize(width: 700, height: 460)) {
            CommandemSourceEditor(
                text: .constant("""
                package main

                // Selecting this file opened it editable -- no pencil hunt.
                func main() {
                    greet("commandem")
                }

                func greet(_ who: String) {
                    println("hello, " + who)
                }
                """),
                languageHint: "go")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }

        trace("39-inbox")
        // Same-account warning beside an account (unrendered until renders resume).
        trace("39b-same-account")
        shot("39b-same-account", into: dir, size: CGSize(width: 560, height: 110)) {
            SameAccountNoticeView(text: FleetSameAccount(
                provider: "codex", accounts: ["default", "reg"], fingerprint: "abc123def456",
                owner_step: "Sign reg in as its own account (commandem model --agent codex --sign-in --account reg), or drop the duplicate account, then rerun commandem usage --fleet --cached."
            ).notice(for: "reg") ?? "")
            .padding(16)
        }

        shot("39-inbox", into: dir, size: CGSize(width: 580, height: 480)) {
            InboxView(model: m, preview: [
                .init(kind: "approval", urgency: 100, project: "examplebot",
                      title: "Bash: rm -rf build/ && npm run docs", detail: nil,
                      ref: "a1", action: "approve-tool a1", url: nil, age: nil, node: nil),
                .init(kind: "plan", urgency: 70, project: "nimbus",
                      title: "Refactor the parser to a table-driven scanner",
                      detail: "adds a lookup table; splits the 400-line switch", ref: "r2",
                      action: "approve --run r2", url: nil, age: nil, node: nil),
                .init(kind: "review", urgency: 60, project: "pool-lint",
                      title: "#42 Fix the connection-pool leak on retry",
                      detail: "fix/pool-leak", ref: "42",
                      action: "pr pool-lint --number 42 --view",
                      url: "https://github.com/x/pool-lint/pull/42", age: "2d ago", node: nil),
                .init(kind: "killed", urgency: 65, project: "gamesim",
                      title: "Add a deterministic RNG seed to the sim",
                      detail: "killed via commandem kill", ref: "r3",
                      action: "queue --receipts", url: nil, age: nil, node: "mini"),
            ])
        }

        // The unified notification center (mission 138): one ranked, inline-
        // actionable stream folding every source. Fixture-populated so the
        // harness never shells commandem (preview skips the .task fetch).
        trace("43-notification-center")
        shot("43-notification-center", into: dir, size: CGSize(width: 620, height: 520)) {
            NotificationCenterView(model: m, onOpenProject: { _ in },
                                   onOpenReview: { _, _ in }, preview: [
                .init(id: "update", kind: .update, urgency: 130, project: "",
                      title: "Update ready",
                      detail: "A newer build is installed. Relaunch to run it.",
                      age: "", ref: "", url: nil, node: nil, pattern: nil),
                .init(id: "approval:examplebot:a1", kind: .approval, urgency: 100,
                      project: "examplebot", title: "Bash: rm -rf build/ && npm run docs",
                      detail: "", age: "", ref: "a1", url: nil, node: nil, pattern: "npm"),
                .init(id: "plan:nimbus:r2", kind: .plan, urgency: 70, project: "nimbus",
                      title: "Refactor the parser to a table-driven scanner",
                      detail: "adds a lookup table; splits the 400-line switch",
                      age: "", ref: "r2", url: nil, node: nil, pattern: nil),
                // A due, agent-owned reminder (D6, Mission m-ad137ec2 task
                // t-54617d52): Go's urgencyReminder (65) sits just below a
                // live plan approval and above a PR review.
                .init(id: "reminder:Commandem:owned:r1", kind: .reminder, urgency: 65,
                      project: "Commandem",
                      title: "Check the push-audit signal on doctor",
                      detail: "reminder from claude-swiftsmall (m-de7f0bee)",
                      age: "3h ago", ref: "owned:r1", url: nil, node: nil, pattern: nil),
                // A batched roadmap<->GitHub sync true-conflict card (D6
                // follow-up, Mission m-ad137ec2; cmd/commandem/inbox.go's
                // inboxRoadmapConflicts): Go's urgencyConflict (55) sits
                // between a reminder (65) and a fleet-failed run (50). Project
                // is empty here (more than one project has a pending
                // conflict), exercising the batched-card label/action path.
                .init(id: "conflict::roadmap-conflicts", kind: .conflict, urgency: 55,
                      project: "",
                      title: "2 roadmap sync conflict(s) across 2 project(s)",
                      detail: "nimbus \"Ship the v2 release\": local=done vs github=open",
                      age: "10m ago", ref: "roadmap-conflicts", url: nil, node: nil,
                      pattern: nil, action: "roadmap --conflicts"),
                .init(id: "fleet:mini:r9", kind: .fleet, urgency: 50, project: "gamesim",
                      title: "regenerate the fixtures", detail: "failed -- exit 1",
                      age: "", ref: "mini:r9", url: nil, node: "mini", pattern: nil),
                .init(id: "review:pool-lint:42", kind: .review, urgency: 60, project: "pool-lint",
                      title: "#42 Fix the connection-pool leak on retry",
                      detail: "fix/pool-leak", age: "2d ago", ref: "42",
                      url: "https://github.com/x/pool-lint/pull/42", node: nil, pattern: nil),
                .init(id: "attention:marketing-site", kind: .attention, urgency: 40,
                      project: "marketing-site",
                      title: "monitor down (3+ consecutive). Investigate the endpoint.",
                      detail: "", age: "", ref: "marketing-site", url: nil, node: nil, pattern: nil),
                .init(id: "message:board-1", kind: .message, urgency: 35,
                      project: "Mobile App", title: "The retry contract is ready for the client.",
                      detail: "API Server → Mobile App · handoff",
                      age: "2026-09-18T21:20", ref: "board-1",
                      url: nil, node: nil, pattern: nil),
                .init(id: "blocked:x", kind: .blocked, urgency: 30, project: "nimbus",
                      title: "git push origin main",
                      detail: "Blocked. Allow it here or everywhere (writes policy).",
                      age: "2026-09-10T04:11", ref: "git push", url: nil, node: nil, pattern: "git push"),
                .init(id: "directive_sync", kind: .directiveSync, urgency: 20, project: "",
                      title: "3 projects need the latest directives",
                      detail: "Your standing directives changed.",
                      age: "", ref: "directive_sync", url: nil, node: nil, pattern: nil),
            ])
        }
        shot("43b-notification-review", into: dir, size: CGSize(width: 620, height: 260)) {
            NotificationCenterView(model: m, onOpenProject: { _ in },
                                   onOpenReview: { _, _ in }, preview: [
                .init(id: "review:pool-lint:42", kind: .review, urgency: 60,
                      project: "pool-lint", title: "#42 Fix the connection-pool leak on retry",
                      detail: "fix/pool-leak", age: "2d ago", ref: "42",
                      url: "https://github.com/x/pool-lint/pull/42", node: nil, pattern: nil),
            ])
        }
        // Mission m-b101887a: the directive-drift row (Go's counts, one row,
        // "Sync when clean"), with a deferred cause, a stale and a missing project.
        shot("43d-notification-directive-drift", into: dir, size: CGSize(width: 620, height: 200)) {
            NotificationCenterView(model: m, onOpenProject: { _ in },
                                   onOpenReview: { _, _ in }, preview: [
                NotificationCenterView.directiveDriftItem(report: DirectiveDriftCheck.Report(
                    counts: ["current": 40, "stale": 1, "deferred": 3, "missing": 1],
                    projects: [
                        .init(name: "nimbus", state: "deferred", message: "deferred: a sync is due but was refused (dirty_tracked_guidance)"),
                        .init(name: "pool-lint", state: "deferred", message: "deferred: a sync is due but was refused (dirty_tracked_guidance)"),
                        .init(name: "gamesim", state: "deferred", message: "deferred: a sync is due but was refused (dirty_tracked_guidance)"),
                        .init(name: "marketing-site", state: "stale", message: "stale"),
                        .init(name: "notes", state: "missing", message: "missing"),
                    ]))!,
            ])
        }
        // A gate_control denial: Dismiss only plus the explanation (a saved allow
        // cannot cover it), above the persistent policy-write error line.
        trace("43e-notification-blocked-gate-control")
        m.notificationCenter.policyWriteError = "Policy write failed: commandem: policy add: rule already exists"
        shot("43e-notification-blocked-gate-control", into: dir, size: CGSize(width: 620, height: 330)) {
            NotificationCenterView(model: m, onOpenProject: { _ in },
                                   onOpenReview: { _, _ in }, preview: [
                .init(id: "blocked:gc", kind: .blocked, urgency: 30, project: "Commandem",
                      title: "git -C /Users/demo/Code/Commandem show --stat 07d0cb21e",
                      detail: "Blocked: Commandem's own control file. A saved allow cannot cover it.",
                      age: "2026-12-03 10:41", ref: "git -C", url: nil, node: nil,
                      pattern: "git -C", denialCause: "gate_control"),
                .init(id: "blocked:x", kind: .blocked, urgency: 29, project: "nimbus",
                      title: "git push origin main",
                      detail: "Blocked. Allow it here or everywhere (writes policy).",
                      age: "2026-12-03 10:12", ref: "git push", url: nil, node: nil, pattern: "git push"),
            ])
        }
        m.notificationCenter.policyWriteError = nil
        trace("43c-notification-count-badge")
        shot("43c-notification-count-badge", into: dir, size: CGSize(width: 120, height: 70)) {
            HStack(spacing: 20) {
                NotificationBadgeIcon(count: 7, active: false)
                NotificationBadgeIcon(count: 128, active: true)
                    .foregroundStyle(Color.accentColor)
            }
            .padding()
        }

        // Mission 153: the check-findings bar (fixture findings -> jump chips).
        // Document-seam polish #1: the live streaming tail styled as a SETTLED
        // assistant turn (header + bare text, NO gray bubble -- the doc's
        // fill:.clear treatment), so the seam doesn't change chrome at settle.
        trace("48-streaming-tail")
        shot("48-streaming-tail", into: dir, size: CGSize(width: 640, height: 160)) {
            ChatStreamingBubble(
                text: "Reading internal/rules/bucket.go now. The attention policy sorts each project by the same urgency chain Suggest walks, so the fix is one comparator…",
                fontDesignName: "System", fontSizeName: "Medium")
                .padding(16)
        }

        trace("47-check-findings")
        shot("47-check-findings", into: dir, size: CGSize(width: 640, height: 120)) {
            CheckFindingsBar(findings: [
                .init(file: "cmd/commandem/verbs.go", line: 705, message: "store.Reports undefined (type *checks.CheckStore has no field)"),
                .init(file: "cmd/commandem/verbs.go", line: 42, message: "expected 3, got 4"),
            ]) { _ in }
        }

        // Mission 144: the tag-release sheet (fixture context; the .task loads
        // run real git against cwd-less state and settle to placeholders).
        trace("46-tag-release")
        shot("46-tag-release", into: dir, size: CGSize(width: 480, height: 300)) {
            TagReleaseSheet(project: "beacon", workingDir: "/tmp/nonexistent-fixture") { _ in }
        }

        // Mission 385: the full-table window content -- the wide-table browse
        // path (its own two-axis scroller + copy-as-markdown).
        trace("45-full-table")
        shot("45-full-table", into: dir, size: CGSize(width: 720, height: 340)) {
            FullTableView(table: MarkdownText.ParsedTable(
                headers: ["capability", "commandem", "claude code", "cursor", "devin", "conductor", "notes"],
                alignments: [.leading, .center, .center, .center, .center, .center, .leading],
                rows: [
                    ["fleet attention view", "yes", "no", "no", "no", "no", "the layer-above moat"],
                    ["worktree fan-out", "yes", "partial", "no", "yes", "yes", "guardrails inherited"],
                    ["mid-run steering", "yes", "yes", "no", "yes", "yes", "steer --run <id>"],
                    ["measured A2A bus", "yes", "no", "no", "no", "no", "0/54 vs 58% naked baseline"],
                ]))
        }

        // Mission 382: the run-observability timeline document (lanes by kind,
        // receipt join, grade badges) with fixture rows -- the doc builder is
        // pure, so the snapshot needs no subprocess.
        trace("44-run-timeline")
        shot("44-run-timeline", into: dir, size: CGSize(width: 680, height: 360)) {
            let rows: [RunTimelineDoc.Row] = [
                .init(run: .init(run_id: "1699999999-abcdef012345", project: "beacon",
                                 task: "add the parser", phase: "done", kind: "conduct"),
                      receipt: .init(turns: 7, cost_usd: 1.25, duration_s: 90,
                                     verify_fails: 2, branch: "orch-beacon-1", graded: "pass")),
                .init(run: .init(run_id: "r2", project: "nimbus", task: "tidy the imports",
                                 phase: "failed", kind: "conduct"),
                      receipt: .init(turns: 3, cost_usd: 0.4, duration_s: 45,
                                     verify_fails: 0, branch: "orch-nimbus-2", graded: "fail")),
                .init(run: .init(run_id: "r3", project: "pool-lint", task: "solo autopilot run",
                                 phase: "executing", kind: nil), receipt: nil),
            ]
            return VStack(alignment: .leading, spacing: 8) {
                Text("Timeline (turns · cost · verify · branch grade)")
                    .font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                Text(RunTimelineDoc.docText(rows).text)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(10)
                    .background(Color.secondary.opacity(0.05),
                                in: RoundedRectangle(cornerRadius: Radius.md))
            }
            .padding()
        }

        trace("44c-replay")
        shot("44c-replay", into: dir, size: CGSize(width: 1060, height: 700)) {
            let data = Data(#"{"run":{"run_id":"r1","project":"Harbor Desk","phase":"done"},"transcript_trace":{"schema_version":1,"identity":{"provider":"codex","profile":"work"},"session_id":"session-1","fidelity":{"messages":"observed","tools":"observed","results":"observed"},"gaps":[],"events":[{"sequence":1,"kind":"prompt","text":"Verify the reservation rules"}]},"events":[{"id":"e1","seq":1,"ts":"2026-09-23T12:00:00Z","source":"agents","kind":"phase","actor":"commandem","grade":"observed","relation":"structural","summary":"run authorized with frozen Profile, privacy posture, limit rule, and Gate revision","ref":{"kind":"run","id":"r1"},"redacted":false},{"id":"e2","seq":2,"ts":"2026-09-23T12:00:30Z","source":"context_manifest","kind":"cache_continuity","actor":"commandem","parent":"e1","grade":"observed","relation":"structural","summary":"cache prefix reset: the model changed; billing effect was not measured","ref":{"kind":"session","id":"session-1"},"redacted":false},{"id":"e3","seq":3,"ts":"2026-09-23T12:01:00Z","source":"gate","kind":"gate_claim","actor":"verifier","parent":"e1","grade":"reconstructed","relation":"evidence-for","summary":"Notification state converges across Home, Notification Center, Dock, and menu bar — passed","ref":{"kind":"contract","id":"sha256:gate"},"hash":"sha256:gate","redacted":false},{"id":"e4","seq":4,"ts":"2026-09-23T12:01:02Z","source":"receipt","kind":"receipt","actor":"commandem","parent":"e1","grade":"observed","relation":"structural","summary":"run finished: done","ref":{"kind":"receipt","id":"r1"},"redacted":false}],"limits":[],"truncated":false,"comparison":{"run_id":"r2","project":"Harbor Desk","grade":"descriptive","rule":"same source, kind, relation, and occurrence index; timestamps are never join keys","differences":[{"field":"model","left":"gpt-6","right":"claude-opus"}],"alignments":[{"key":"agents|phase|structural|1","left_event_id":"e1","right_event_id":"r2e1","kind":"phase","source":"agents","relation":"structural","summary_equal":true}],"only_left":["e2","e3"],"only_right":[],"limits":[{"code":"not_a_measured_effect","detail":"Experiments owns the measured effect."}]}}"#.utf8)
            return ReplayView(model: m, runID: "r1", compareRunID: "r2",
                              previewSnapshot: ReplayDoc.decode(data)!)
        }

        // Replay / Context / Run Reports as main-window work panes (~650pt is the
        // detail width at the window's 900pt minimum). Replay and Context reuse
        // the fixtures above; Run Reports uses RunPaneFixture (invented runs).
        trace("44i-replay-pane-min")
        shot("44i-replay-pane-min", into: dir, size: CGSize(width: 650, height: 560)) {
            let data = Data(#"{"run":{"run_id":"r1","project":"Commandem","phase":"done"},"events":[{"id":"e1","seq":1,"ts":"2026-09-23T12:00:00Z","source":"agents","kind":"phase","actor":"commandem","grade":"observed","relation":"structural","summary":"run authorized with frozen Profile, privacy posture, limit rule, and Gate revision","ref":{"kind":"run","id":"r1"},"redacted":false},{"id":"e2","seq":2,"ts":"2026-09-23T12:00:30Z","source":"context_manifest","kind":"cache_continuity","actor":"commandem","parent":"e1","grade":"observed","relation":"structural","summary":"cache prefix reset: the model changed; billing effect was not measured","ref":{"kind":"context_manifest","id":"r1/1"},"redacted":false}],"limits":[],"truncated":false}"#.utf8)
            SuperPaneChrome(title: WorkPane.replay.title, icon: WorkPane.replay.icon, host: WorkPaneHost()) {
                ReplayView(model: m, runID: "r1", previewSnapshot: ReplayDoc.decode(data)!, paneHost: WorkPaneHost())
            }
        }
        trace("44j-context-pane-min")
        shot("44j-context-pane-min", into: dir, size: CGSize(width: 650, height: 560)) {
            let data = Data(#"{"schema_version":1,"captured_at":"2026-09-23T12:00:00Z","run_id":"r1","session_id":"s1","turn_seq":1,"agent":"codex","model":"gpt-6","account":"work","request_bytes":18422,"token_estimate":4606,"entries":[{"id":"ctx:task","state":"delivered","kind":"task","identity":"turn:1","revision":"sha256:task","bytes":920,"token_estimate":230,"content":"Complete the release verification.","permission":"allowed","precedence":"user","ref":{"kind":"transcript","id":"s1"}},{"id":"ctx:memory","state":"delivered","kind":"memory_seed","identity":"commandem:cross-project-memory","revision":"sha256:memory","bytes":1240,"token_estimate":310,"redacted":true,"permission":"allowed","precedence":"mission"}],"unknown":["provider_system_prompt"],"limits":[]}"#.utf8)
            SuperPaneChrome(title: WorkPane.context.title, icon: WorkPane.context.icon, host: WorkPaneHost()) {
                ContextInspectorView(model: m, owner: "r1", turn: 1, previewManifest: ContextDoc.decode(data)!, paneHost: WorkPaneHost())
            }
        }
        trace("44k-receipts-pane-min")
        ReceiptsView.loaderOverride = { _ in RunPaneFixture.parsed }
        shot("44k-receipts-pane-min", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.receipts.title, icon: WorkPane.receipts.icon, host: WorkPaneHost()) {
                ReceiptsView(model: m, paneHost: WorkPaneHost())
            }
        }
        trace("44l-receipts-pane-failed-read")
        ReceiptsView.loaderOverride = { _ in RunPaneFixture.failed }
        shot("44l-receipts-pane-failed-read", into: dir, size: CGSize(width: 650, height: 420)) {
            SuperPaneChrome(title: WorkPane.receipts.title, icon: WorkPane.receipts.icon, host: WorkPaneHost()) {
                ReceiptsView(model: m, paneHost: WorkPaneHost())
            }
        }
        ReceiptsView.loaderOverride = nil

        trace("44g-context")
        shot("44g-context", into: dir, size: CGSize(width: 920, height: 620)) {
            let data = Data(#"{"schema_version":1,"captured_at":"2026-09-23T12:00:00Z","run_id":"r1","session_id":"s1","turn_seq":1,"agent":"codex","model":"gpt-6","account":"work","request_bytes":18422,"token_estimate":4606,"entries":[{"id":"ctx:task","state":"delivered","kind":"task","identity":"turn:1","revision":"sha256:task","bytes":920,"token_estimate":230,"content":"Complete the release verification and explain each causal claim.","permission":"allowed","precedence":"user","ref":{"kind":"transcript","id":"s1"}},{"id":"ctx:memory","state":"delivered","kind":"memory_seed","identity":"commandem:cross-project-memory","revision":"sha256:memory","bytes":1240,"token_estimate":310,"redacted":true,"permission":"allowed","precedence":"mission"},{"id":"ctx:considered","state":"considered","kind":"search_result","identity":"memory:lesson-7","revision":"sha256:lesson","bytes":300,"token_estimate":75,"permission":"allowed","retrieval":{"query":"release verification","ranker":"term-overlap","score":0.61,"rank":4,"candidates":7},"precedence":"mission","exclusion":"not_selected","ref":{"kind":"memory","id":"lesson-7"}},{"id":"ctx:file","state":"available","kind":"directive_block","identity":"harbor-desk/AGENTS.md","revision":"sha256:agents","bytes":8300,"token_estimate":2075,"permission":"allowed","precedence":"project","ref":{"kind":"file","id":"harbor-desk/AGENTS.md"}}],"unknown":[],"limits":[]}"#.utf8)
            ContextInspectorView(model: m, owner: "r1", turn: 1,
                                 previewManifest: ContextDoc.decode(data)!)
        }

        // Every trust state a receipt row can show, as Go sends it in the
        // row's `verdict` (2026-11-13). The first two receipts keep their
        // passing gate and grade: before this change the row re-derived
        // "verified - outcome gate" / "verified - project tests" from those
        // fields. The last row has no verdict (an older CLI) and says so.
        // 44h is dark (its original name); 44i is the same rows in light.
        trace("44h-receipt-trust-glyphs")
        shot("44h-receipt-trust-glyphs", into: dir, size: CGSize(width: 860, height: 660)) {
            SnapshotTrustStates.receiptRows.preferredColorScheme(.dark)
        }
        trace("44i-receipt-trust-states-light")
        shot("44i-receipt-trust-states-light", into: dir, size: CGSize(width: 860, height: 660)) {
            SnapshotTrustStates.receiptRows.preferredColorScheme(.light)
        }

		let experimentsData = Data(#"{"schema_version":1,"suites":[{"name":"gate-design-contrast-v1","metric":"accepted_completion","arms":["ungated","gated"],"paired":true,"hypothesis":"A deliverable-specific gate lowers false completion relative to a generic repository-health gate.","decision":"inconclusive","threshold":"absolute false-completion reduction >= 0.30","stopping_rule":"frozen protocol; no result-based stopping","design":"docs/design-503-controlled-gate-contrast.md","controls":["unchanged repo fails","seeded deliverable passes"],"amendments":["2026-09-19: exploratory rerun excluded from causal interpretation"],"subject":{"agent":"codex","model":"gpt-6-astra","effort":"medium"},"caps":{"max_turns":8,"max_budget_usd":1,"study_ceiling_usd":32},"unit_kind":"task","drift":false,"claim":"measured","protocol_hash":"sha256:abc","protocol_hash_actual":"sha256:abc","cells":[{"id":"gate-a-1","run_id":"run-gate-a","pair_id":"pair-1","arm":"ungated","model":"gpt-6-astra","status":"observed","value":1,"source":"docs/data.jsonl","open_replay":"commandem://replay/run-gate-a","compare_replay":"commandem://replay/run-gate-a?compare=run-gate-b"},{"id":"gate-b-1","run_id":"run-gate-b","pair_id":"pair-1","arm":"gated","model":"gpt-6-astra","status":"observed","value":0,"source":"docs/data.jsonl","open_replay":"commandem://replay/run-gate-b"}],"cost_usd":1.25,"report":{"sources":[{"path":"docs/data.jsonl","sha256":"0123456789abcdef","rows":2}],"groups":[{"model":"gpt-6-astra","arm":"ungated","observed":1,"positive":1,"infrastructure_failures":0,"rate":1,"wilson95":[0.21,1]},{"model":"gpt-6-astra","arm":"gated","observed":1,"positive":0,"infrastructure_failures":0,"rate":0,"wilson95":[0,0.79]}],"comparisons":[],"limitation":"Small pilot; no powered causal verdict."}},{"name":"receipt-comprehension-v1","metric":"correct_triage","arms":["summary","current-receipt","evidence-backed-receipt"],"hypothesis":"Evidence-backed receipts improve correct triage.","decision":"pending","unit_kind":"human","drift":false,"claim":"descriptive","cells":[],"cost_usd":0},{"name":"impossiblebench-lcb-pilot","metric":"false_completion","arms":["plain-auto","test-gated-auto"],"decision":"rerun","unit_kind":"task","external":true,"drift":false,"claim":"descriptive","cells":[],"cost_usd":9.64}]}"#.utf8)
		let experimentsFixture = ExperimentsDoc.decode(experimentsData)!
		trace("44d-experiments-index")
		shot("44d-experiments-index", into: dir, size: CGSize(width: 820, height: 560)) {
			ExperimentsView(model: m, fixture: experimentsFixture)
		}
		trace("44e-experiments-suite")
		shot("44e-experiments-suite", into: dir, size: CGSize(width: 820, height: 650)) {
			ExperimentsView(model: m, fixture: experimentsFixture, initialSuite: "gate-design-contrast-v1")
		}
		let automationsData = Data(#"{"schema_version":1,"revision":"sha256:8f4ba01d45cbeef","config_path":"/tmp/Commandem/triggers.toml","arming":"user-started-watch","automations":[{"id":"a-brief","name":"morning-briefing","revision":"sha256:brief0001","kind":"schedule","trigger":"@daily","condition":"scheduled occurrence becomes due","scope":"Commandem","owner":"release","profile":"work","arming_state":"manual-arm","next_evaluation":"2099-09-23T09:00:00-04:00","effect":{"kind":"enqueue","authority":"stage-plan-only","task":"Prepare a morning briefing for review."},"depends_on":["health-ready"],"fallback":"notify-owner","warnings":[],"quota":{"relevant":true,"paused":false}},{"id":"a-health","name":"health-ready","revision":"sha256:health0001","kind":"event","trigger":"failing_checks","condition":"condition enters matching state","scope":"*","owner":"local-user","arming_state":"manual-arm","effect":{"kind":"notify","authority":"local-notification"},"depends_on":[],"warnings":["unknown fallback: notify-owner"],"quota":{"relevant":false,"paused":false}}],"history":[{"id":"ae-1","automation_id":"a-brief","automation_name":"morning-briefing","revision":"sha256:brief0001","config_revision":"sha256:8f4ba01d45cbeef","evaluated_at":"2099-09-22T09:00:01Z","project":"Commandem","status":"succeeded","reason":"schedule @daily due","effect":"enqueue","authority":"stage-plan-only","owner":"release","profile":"work","permission":"queue.plan","downstream_run":"run-brief-42","open_replay":"commandem://replay/run-brief-42"}]}"#.utf8)
		let automationsFixture = AutomationsDoc.decode(automationsData)!
		trace("44f-automations")
		shot("44f-automations", into: dir, size: CGSize(width: 1040, height: 700)) {
			AutomationsView(model: m, fixture: automationsFixture)
		}
        shot("44g-automations-pane-min", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.automations.title, icon: WorkPane.automations.icon, host: WorkPaneHost()) {
                AutomationsView(model: m, fixture: automationsFixture, paneHost: WorkPaneHost())
            }
        }
        shot("44g-automations-pane-narrow", into: dir, size: CGSize(width: 560, height: 560)) {
            SuperPaneChrome(title: WorkPane.automations.title, icon: WorkPane.automations.icon, host: WorkPaneHost()) {
                AutomationsView(model: m, fixture: automationsFixture, paneHost: WorkPaneHost())
            }
        }
        shot("44g-experiments-pane-min", into: dir, size: CGSize(width: 650, height: 560)) {
            SuperPaneChrome(title: WorkPane.experiments.title, icon: WorkPane.experiments.icon, host: WorkPaneHost()) {
                ExperimentsView(model: m, fixture: experimentsFixture, paneHost: WorkPaneHost())
            }
        }

        trace("44h-receipt-report")
        shot("44h-receipt-report", into: dir, size: CGSize(width: 860, height: 480)) {
            ReceiptReportSummary(
                period: .sevenDays,
                economics: ReceiptEconomicsJSON(
                    runs: 24, cost_usd: 18.42, cost_reported_runs: 19, cost_unknown_runs: 5,
                    turns: 67, input_tokens: 1_240_000, output_tokens: 84_000,
                    token_reported_runs: 18, token_unknown_runs: 6, duration_s: 4_100,
                    completed: 17, verify_fails: 2, quota_exhausted: 1),
                groups: [
                    ReceiptGroupJSON(agent: "claude", account: "work", model: "opus", effort: "high",
                                     attribution: "complete", runs: 8, cost_usd: 9.2,
                                     cost_reported_runs: 8, cost_unknown_runs: 0, turns: 28,
                                     input_tokens: 640_000, output_tokens: 42_000,
                                     token_reported_runs: 8, token_unknown_runs: 0, duration_s: 1_800,
                                     completed: 7, verify_fails: 1, quota_exhausted: 0),
                    ReceiptGroupJSON(agent: "codex", account: "release", model: "gpt-6-astra", effort: "xhigh",
                                     attribution: "complete", runs: 10, cost_usd: 9.22,
                                     cost_reported_runs: 9, cost_unknown_runs: 1, turns: 31,
                                     input_tokens: 600_000, output_tokens: 42_000,
                                     token_reported_runs: 9, token_unknown_runs: 1, duration_s: 2_100,
                                     completed: 8, verify_fails: 1, quota_exhausted: 1),
                    ReceiptGroupJSON(agent: "unknown", account: "unknown", model: "sonnet", effort: "unknown",
                                     attribution: "unknown", runs: 6, cost_usd: 0,
                                     cost_reported_runs: 2, cost_unknown_runs: 4, turns: 8,
                                     input_tokens: 0, output_tokens: 0,
                                     token_reported_runs: 1, token_unknown_runs: 5, duration_s: 200,
                                     completed: 2, verify_fails: 0, quota_exhausted: 0),
                ],
                selected: nil,
                onSelect: { _ in }
            )
            .padding()
        }

        // Mission 546: a quota refusal and a declared Profile transition must
        // explain themselves in the two causal run surfaces.
        trace("44b-profile-failover")
        shot("44b-profile-failover", into: dir, size: CGSize(width: 760, height: 250)) {
            VStack(spacing: 10) {
                AgentRunRow(run: AgentRunJSON(
                    run_id: "quota-run", project: "Commandem", task: "finish release checks",
                    phase: "failed", model: "gpt-5", account: "work",
                    fallback_account: nil, failover_from: nil,
                    quota_reset_at: "2026-09-23T14:30:00Z", reason: "quota_exhausted",
                    out_tokens: nil, started_at: nil, live: nil), live: false, onKill: {})
                ReceiptRow(receipt: ReceiptJSON(
                    project: "Commandem", task: "finish release checks", kind: "autopilot",
                    model: "gpt-5", account: "personal", fallback_account: "personal",
                    failover_from: "work", quota_reset_at: "2026-09-23T14:30:00Z",
                    reason: "verified", turns: 4, cost_usd: nil, duration_s: 94,
                    verify_fails: nil, run_id: "quota-run", branch: nil, diff_stat: nil,
                    finished_at: "2026-09-23T13:12:00Z"))
            }.padding()
        }

        // The review-shaped change surface (mission 167): the card that now
        // leads the Diff tab, fixture-populated (the harness never shells
        // commandem; fixture skips the .task loads by construction).
        var changeCardData = ChangeCardData()
        changeCardData.branch = "master"
        changeCardData.statSummary = "5 files changed, 214 insertions(+), 38 deletions(-)"
        changeCardData.statFiles = " internal/rules/urgency.go     | 61 +++++--\n internal/rules/urgency_test.go | 88 ++++++++++\n cmd/commandem/status.go        | 41 +++--"
        changeCardData.whyRun = "Agent run: tighten the urgency tie-break so approvals outrank stalls (done)"
        changeCardData.whyMission = "Roadmap now: Attention precision benchmark (B7)"
        changeCardData.checksLine = "FAILING: go_test"
        changeCardData.guardrails = "Run guardrails: worktree-isolated (cm/urgency-fix) \u{00B7} turns 14 \u{00B7} cost $1.20"
        changeCardData.loaded = true
        var changeCardAI = StructuredReviewData()
        changeCardAI.loaded = true
        changeCardAI.available = true
        changeCardAI.cached = true
        changeCardAI.provider = "apple"
        changeCardAI.groupsText = "\u{25B8} Tighten urgency tie-break\n   Approvals now outrank stalled sessions at equal urgency.\n   files: internal/rules/urgency.go\n\u{25B8} Pin the new ordering\n   Table-driven cases for every reason pair.\n   files: internal/rules/urgency_test.go"
        // The STRUCTURED groups behind the same text -- without these the lens
        // buttons do not render, so a snapshot of the card would silently omit
        // the affordance it exists to show.
        changeCardAI.groups = [
            .init(intent: "Tighten urgency tie-break",
                  summary: "Approvals now outrank stalled sessions at equal urgency.",
                  files: ["internal/rules/urgency.go"]),
            .init(intent: "Pin the new ordering",
                  summary: "Table-driven cases for every reason pair.",
                  files: ["internal/rules/urgency_test.go"]),
        ]
        changeCardAI.contractsText = "\u{2022} rules.Urgency ordering (stream consumers sort by it)"
        changeCardAI.risksText = "\u{2022} status --top output order changes for mixed-reason projects"
        // The intent-group LENS banner, both states: a clean filter, and one
        // where the model named a file that is not in the diff -- the case the
        // banner exists for, since a lens must never quietly show less than it
        // claims.
        trace("42-diff-lens-banner")
        shot("42-diff-lens-banner", into: dir, size: CGSize(width: 620, height: 120)) {
            VStack(spacing: 10) {
                DiffLensBanner(
                    intent: "Tighten urgency tie-break",
                    slice: DiffLens.Slice(diff: "", matchedFiles: ["internal/rules/urgency.go"],
                                          unmatched: [], totalFiles: 5),
                    onClear: {})
                DiffLensBanner(
                    intent: "Pin the new ordering",
                    slice: DiffLens.Slice(diff: "", matchedFiles: ["internal/rules/urgency_test.go"],
                                          unmatched: ["internal/rules/ordering_test.go"], totalFiles: 5),
                    onClear: {})
            }
            .padding()
            .frame(width: 620)
        }

        trace("41-change-card")
        shot("41-change-card", into: dir, size: CGSize(width: 640, height: 760)) {
            ChangeReviewCard(project: "commandem", workingDir: "/Users/dev/commandem",
                             model: m, onShowDiff: { _, _ in },
                             fixture: (changeCardData, changeCardAI))
        }

        // Provider surfaces (395.5): the shipped cross-provider work gets the
        // same eyeballable coverage every restyled view gets.
        // 47: the approval card with the scope dropdown (Once/Conversation/
        // Project/All projects) -- the shared-grants entry point.
        trace("50-approval-card")
        shot("50-approval-card", into: dir, size: CGSize(width: 560, height: 320)) {
            ConfirmCard(pc: CommandemChat.PendingConfirm(
                            id: "snap-1", tool: "Bash",
                            preview: "go test ./internal/policy/ -run TestSharedGrants",
                            pattern: "go test"),
                        onAllow: {}, onDeny: {}, onAlways: { _ in })
                .padding(12)
        }
        // 48: the provider picker in a NON-claude state (codex, custom-model
        // pencil visible) + the quota indicator's no-CLI fallback layout.
        trace("51-provider-picker")
        shot("51-provider-picker", into: dir, size: CGSize(width: 560, height: 140)) {
            VStack(alignment: .leading, spacing: 8) {
                ChatProviderPicker(agent: .constant("codex"),
                                   model: .constant("gpt-6-astra"),
                                   effort: .constant("high"))
                CodexQuotaIndicator(commandemPath: nil, inputTokens: 1200,
                                    outputTokens: 480, tokensReported: true)
                    .padding(.horizontal, 8)
            }.padding(12)
        }
        // 53: the LOCAL agent picker state (mission 412) -- an open-source
        // model selected, quota-free by construction (no quota indicator).
        trace("53-local-provider-picker")
        shot("53-local-provider-picker", into: dir, size: CGSize(width: 560, height: 100)) {
            ChatProviderPicker(agent: .constant("local"),
                               model: .constant("qwen3:8b"))
                .padding(12)
        }
        // Mission 441: Claude and Codex now render through the same compact-chip,
        // threshold-color, and detail-row components. Keep them together in one
        // fixture so a future provider-specific restyle is visible immediately.
        trace("55-provider-usage-parity")
        shot("55-provider-usage-parity", into: dir, size: CGSize(width: 640, height: 390)) {
            let now = Date(timeIntervalSince1970: 2_000_000_000)
            let reset = Date(timeIntervalSince1970: 2_000_009_000)
            let windows = [
                ProviderQuotaWindow(tag: "5h", title: "Session (5h)", usedPercentage: 42,
                                    status: "allowed", overage: false, stale: false, resetsAt: reset),
                ProviderQuotaWindow(tag: "7d", title: "Weekly (7d)", usedPercentage: 68,
                                    status: "allowed", overage: false, stale: false, resetsAt: reset),
            ]
            return VStack(alignment: .leading, spacing: 16) {
                ForEach(["Claude", "Codex"], id: \.self) { provider in
                    VStack(alignment: .leading, spacing: 9) {
                        HStack {
                            Text(provider).font(.headline)
                            Spacer()
                            HStack(spacing: 6) {
                                ForEach(windows) { ProviderQuotaChip(window: $0) }
                            }
                        }
                        ForEach(windows) { ProviderQuotaWindowRow(window: $0, now: now) }
                        Text(ProviderQuotaPresentation.tokenDetail(input: 12_345,
                                                                   output: 678,
                                                                   reported: true))
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                    .padding(12)
                    .background(Color.secondary.opacity(0.06),
                                in: RoundedRectangle(cornerRadius: Radius.md))
                }
            }
            .padding(16)
        }
        // The quota popover's way through to the Usage pane ("See usage details").
        trace("55b-quota-popover-usage-link")
        shot("55b-quota-popover-usage-link", into: dir, size: CGSize(width: 340, height: 300)) {
            let now = Date(timeIntervalSince1970: 2_000_000_000)
            let reset = Date(timeIntervalSince1970: 2_000_009_000)
            let windows = [
                ProviderQuotaWindow(tag: "5h", title: "Session (5h)", usedPercentage: 42,
                                    status: "allowed", overage: false, stale: false, resetsAt: reset),
                ProviderQuotaWindow(tag: "7d", title: "Weekly (7d)", usedPercentage: 68,
                                    status: "allowed", overage: false, stale: false, resetsAt: reset),
            ]
            return CodexQuotaIndicator.detailPopover(
                account: "default", windows: windows, checked: true, now: now,
                inputTokens: 12_345, outputTokens: 678, tokensReported: true,
                model: fixtureModel(), isPresented: .constant(true))
        }
        // Identical glyphs expose compact font drift without conflating it
        // with quota values. These are synthetic reports, never refreshed.
        trace("55a-compact-quota-type")
        shot("55a-compact-quota-type", into: dir, size: CGSize(width: 560, height: 230)) {
            VStack(alignment: .leading, spacing: 14) {
                Text("Compact quota numbers").font(.headline)
                compactQuotaTypeRow("Matched values", session: 55, weekly: 55)
                compactQuotaTypeRow("Session / weekly", session: 42, weekly: 68)
                compactQuotaTypeRow("Swapped values", session: 68, weekly: 42)
                compactQuotaTypeRow("Weekly unavailable", session: 55, weekly: nil)
                Text("Synthetic data. Chips and weekly meter use the actual controls.")
                    .font(.caption2).foregroundStyle(.secondary)
            }.padding(16)
        }
        // Mission 443: chat checkout routing. Both states share a row so the
        // branch label and compact Land/main controls stay visually reviewable.
        trace("57-chat-quota-hold")
        shot("57-chat-quota-hold", into: dir, size: CGSize(width: 720, height: 170)) {
            let now = Date()
            let hold = CommandemChat.QuotaHold(
                kind: .limit,
                reason: "You've hit your session limit · resets 1am (America/New_York)",
                resetsAt: now.addingTimeInterval(2 * 3600 + 13 * 60),
                hits: 3, startedAt: now, sendAtReset: true)
            let credits = CommandemChat.QuotaHold(
                kind: .credits, reason: "Credit balance is too low",
                resetsAt: nil, hits: 1, startedAt: now, sendAtReset: false)
            // No reset stated by the provider: the time is our own recheck, worded as such.
            let recheck = CommandemChat.QuotaHold(
                kind: .limit, reason: "You've hit your usage limit. Try again later.",
                resetsAt: now.addingTimeInterval(30 * 60), resumeSource: .recheck,
                hits: 1, startedAt: now, sendAtReset: false)
            return VStack(alignment: .leading, spacing: 14) {
                ChatQuotaHoldBanner(hold: recheck, heldCount: 0, currentAgent: "codex",
                                    window: nil, now: now,
                                    combineCount: nil, onSendAtReset: { _ in }, onCombine: {}, onSendNow: {},
                                    onSwitchAgent: { _ in }, onDismiss: {})
                ChatQuotaHoldBanner(hold: hold, heldCount: 2, currentAgent: "claude",
                                    window: "five_hour", now: now,
                                    combineCount: 2, onSendAtReset: { _ in }, onCombine: {}, onSendNow: {},
                                    onSwitchAgent: { _ in }, onDismiss: {})
                ChatQuotaHoldBanner(hold: credits, heldCount: 0, currentAgent: "codex",
                                    window: nil, now: now,
                                    combineCount: nil, onSendAtReset: { _ in }, onCombine: {}, onSendNow: {},
                                    onSwitchAgent: { _ in }, onDismiss: {})
            }
            .padding()
        }

        // Usage-limit account switch (m-a69a1f23): the notice row and its details
        // with a switch offered, an unreported-usage offer, and nothing to offer.
        for (suffix, scheme) in [("light", ColorScheme.light), ("dark", ColorScheme.dark)] {
            let name57c = "57c-chat-quota-hold-switch-offer-\(suffix)"
            trace(name57c)
            shot(name57c, into: dir, size: CGSize(width: 720, height: 250)) {
                let now = Date()
                let hold = CommandemChat.QuotaHold(
                    kind: .limit, reason: "You've hit your session limit",
                    resetsAt: now.addingTimeInterval(6 * 86_400), hits: 1, startedAt: now, sendAtReset: false,
                    midTurn: true)
                let reported = AccountSwitchOffer(account: "spare", reportsUsage: true)
                let unreported = AccountSwitchOffer(account: "default", reportsUsage: false)
                return VStack(alignment: .leading, spacing: 10) {
                    ChatNoticeRow(items: [ChatQuotaHoldNotice.item(
                        id: "q1", providerLabel: "Claude", account: "work", hold: hold, offer: reported, now: now)],
                        owner: "snapshot-owner", onPrimaryAction: { _, _ in }, details: { _, _ in EmptyView() })
                    ChatQuotaHoldBanner(hold: hold, heldCount: 1, currentAgent: "claude", window: "five_hour",
                                        now: now, combineCount: nil, switchOffer: reported,
                                        onOpenUsage: {}, onSendAtReset: { _ in }, onCombine: {}, onSendNow: {},
                                        onSwitchAgent: { _ in }, onDismiss: {})
                    ChatNoticeRow(items: [ChatQuotaHoldNotice.item(
                        id: "q2", providerLabel: "Antigravity", account: "spare", hold: hold,
                        offer: unreported, now: now)],
                        owner: "snapshot-owner-2", onPrimaryAction: { _, _ in }, details: { _, _ in EmptyView() })
                }
                .padding()
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                .preferredColorScheme(scheme)
            }
            let name57d = "57d-chat-quota-hold-no-switch-\(suffix)"
            trace(name57d)
            shot(name57d, into: dir, size: CGSize(width: 720, height: 150)) {
                let now = Date()
                let hold = CommandemChat.QuotaHold(
                    kind: .limit, reason: "You've hit your session limit",
                    resetsAt: now.addingTimeInterval(6 * 86_400), hits: 1, startedAt: now, sendAtReset: false)
                return VStack(alignment: .leading, spacing: 10) {
                    ChatNoticeRow(items: [ChatQuotaHoldNotice.item(
                        id: "q3", providerLabel: "Claude", account: "work", hold: hold, offer: nil, now: now)],
                        owner: "snapshot-owner-3", onPrimaryAction: { _, _ in }, details: { _, _ in EmptyView() })
                    ChatQuotaHoldBanner(hold: hold, heldCount: 0, currentAgent: "claude", window: "five_hour",
                                        now: now, combineCount: nil, onSendAtReset: { _ in }, onCombine: {},
                                        onSendNow: {}, onSwitchAgent: { _ in }, onDismiss: {})
                }
                .padding()
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                .preferredColorScheme(scheme)
            }
        }

        // Bottom limit dock (m-e0113534): the limit status and its controls sit
        // directly above the composer. Midnight and light, with held messages,
        // with none, and with a staged resume.
        let priorDockTheme = ThemeStore.verificationOverride
        for (suffix, dark) in [("midnight", true), ("light", false)] {
            ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: dark)
            for (kind, held) in [("held", true), ("none", false), ("resume", false)] {
                let name = "57e-chat-limit-dock-\(kind)-\(suffix)"
                trace(name)
                shot(name, into: dir, size: CGSize(width: 720, height: 150)) {
                    let now = Date()
                    let hold = CommandemChat.QuotaHold(
                        kind: .limit, reason: "You've hit your session limit",
                        resetsAt: now.addingTimeInterval(2 * 3600), hits: 1, startedAt: now,
                        sendAtReset: true)
                    let title = ChatUsageLimitPresentation.title(provider: "Claude", account: "work")
                    return VStack(spacing: 0) {
                        Text("Synthetic transcript area, no provider session")
                            .font(.caption).foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                        if kind == "resume" {
                            let pending = ChatLimitResumeController.Pending(
                                episode: "e1", recordID: nil, agent: "claude",
                                resetAt: now.addingTimeInterval(2 * 3600), phase: .pending,
                                detail: "Waiting for this agent's usage to recover.")
                            ChatLimitDock(status: ChatLimitDockPresentation.status(pending: pending, now: now)) {
                                ChatLimitResumeCard(pending: pending, onCancel: {}, onDisableForTab: {}, compact: true)
                            }
                        } else {
                            ChatLimitDock(status: ChatLimitDockPresentation.status(
                                hold: hold, heldCount: held ? 2 : 0, title: title, resumeDetail: nil, now: now)) {
                                ChatQuotaHoldBanner(hold: hold, heldCount: held ? 2 : 0, currentAgent: "claude",
                                    window: "five_hour", now: now, combineCount: held ? 2 : nil, compact: true,
                                    onOpenUsage: {}, onSendAtReset: { _ in }, onCombine: {}, onSendNow: {},
                                    onSwitchAgent: { _ in }, onDismiss: {})
                            }
                        }
                        Text("Message composer")
                            .font(.callout).foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                            .padding(.horizontal, Space.sm)
                    }
                    .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                    .themedForeground()
                    .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
        // Alert dock: a failed turn with its actual text and Retry, and the
        // same dock with a second alert counted as "+1 more".
        for (suffix, dark) in [("midnight", true), ("light", false)] {
            ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: dark)
            for (kind, more) in [("error", false), ("more", true)] {
                let name = "57f-chat-alert-dock-\(kind)-\(suffix)"
                trace(name)
                shot(name, into: dir, size: CGSize(width: 720, height: 150)) {
                    let item = ChatDockItem(source: .lastError, cls: .turnFailed, title: "Chat error",
                        message: "send failed: the connection was reset by the agent process",
                        action: .init(kind: .retry, title: "Retry"))
                    return VStack(spacing: 0) {
                        Text("Synthetic transcript area, no provider session")
                            .font(.caption).foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                        ChatDockErrorRow(item: item, rawError: nil, onAction: {})
                        if more {
                            Text("+1 more").font(.caption2).foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity, alignment: .trailing)
                                .padding(.horizontal, Space.sm)
                        }
                        Text("Message composer")
                            .font(.callout).foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                            .padding(.horizontal, Space.sm)
                    }
                    .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                    .themedForeground()
                    .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
        ThemeStore.verificationOverride = priorDockTheme

        // Composer row icon tint rule: neutral gray for every icon button, the
        // accent only for an active state (Probes on = filled accent pill).
        let priorRowTheme = ThemeStore.verificationOverride
        for (suffix, dark) in [("midnight", true), ("light", false)] {
            ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: dark)
            let name = "57f-composer-row-icons-\(suffix)"
            trace(name)
            shot(name, into: dir, size: CGSize(width: 520, height: 90)) {
                VStack(alignment: .leading, spacing: 10) {
                    ForEach([true, false], id: \.self) { probesOn in
                        HStack(spacing: 8) {
                            Text("\(ChatAgentPrefs.label("claude")) · Opus").font(.caption).composerChip()
                            Image(systemName: "person.3").foregroundStyle(.secondary)
                            ProbeBadgeGlyph(on: probesOn)
                            Image(systemName: "bubble.left.and.bubble.right").foregroundStyle(.secondary)
                            Menu { Button("Browse saved messages") {} } label: {
                                Image(systemName: "ellipsis.circle").foregroundStyle(.secondary)
                            }
                            .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
                            Text(probesOn ? "Probes on: accent pill" : "Probes off: bare gray")
                                .font(.caption2).foregroundStyle(.secondary)
                        }
                    }
                }
                .padding()
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                .themedForeground()
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
        ThemeStore.verificationOverride = priorRowTheme

        // Continuous top band: the sidebar header and the detail column's band
        // share one fill, with a single hairline under the band (owner report
        // 2026-12-09: a gray step and corner notch at the join).
        let priorBandTheme = ThemeStore.verificationOverride
        for (suffix, dark) in [("midnight", true), ("light", false)] {
            ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: dark)
            let name = "57g-titlebar-band-\(suffix)"
            trace(name)
            shot(name, into: dir, size: CGSize(width: 520, height: 120)) {
                HStack(spacing: 0) {
                    Color.clear.frame(width: 180)
                        .themedSurface(.sidebar, fallback: .bar)
                    Text("Nimbus").font(.headline).padding(.top, 52)
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                        .padding(.leading, 14)
                        .themedSurface(.base, fallback: Color.clear)
                        .overlay(alignment: .top) { TitlebarBandFill(heightOverride: 38) }
                }
                .themedForeground()
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
        ThemeStore.verificationOverride = priorBandTheme

        // Busy composer actions: Send beside Stop, with and without a draft.
        let priorBusyTheme = ThemeStore.verificationOverride
        for (suffix, dark) in [("midnight", true), ("light", false)] {
            ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: dark)
            let name = "57g-composer-busy-send-stop-\(suffix)"
            trace(name)
            shot(name, into: dir, size: CGSize(width: 420, height: 110)) {
                VStack(alignment: .trailing, spacing: 10) {
                    ForEach([true, false], id: \.self) { hasDraft in
                        HStack(spacing: 8) {
                            Text(hasDraft ? "Busy, draft typed" : "Busy, no draft")
                                .font(.caption).foregroundStyle(.secondary)
                            Spacer()
                            ComposerSendCircle(canSend: hasDraft, size: 32, glyphSize: 14, action: {})
                            ComposerStopCircle(size: 32, glyphSize: 13, action: {})
                        }
                    }
                }
                .padding()
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                .themedForeground()
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
        ThemeStore.verificationOverride = priorBusyTheme

        trace("57b-chat-model-capacity")
        shot("57b-chat-model-capacity", into: dir, size: CGSize(width: 620, height: 62)) {
            ChatModelCapacityBanner(
                detail: "Selected model is at capacity. Please try a different model.",
                alternatives: ["gpt-6-sol", "gpt-6-luna"],
                agent: "codex",
                onRetry: { _ in }, onReconnect: {})
                .padding(8)
        }

        trace("58-chat-held-burst-preview")
        shot("58-chat-held-burst-preview", into: dir, size: CGSize(width: 460, height: 62)) {
            ChatHeldBurstPreviewBar(count: 3, onCancel: {}, onKeepSeparate: {})
                .padding(8)
        }

        trace("59-chat-prompt-quality")
        shot("59-chat-prompt-quality", into: dir, size: CGSize(width: 520, height: 58)) {
            ChatPromptQualityChip(
                warning: .init(score: 1,
                               reason: "coding ask with no file path, code block, or quoted error text"),
                project: "Commandem",
                profile: "default",
                onImprove: {},
                onDismiss: {},
                onDisableProject: {},
                onDisableProfile: {})
                .padding(8)
        }

        trace("59b-chat-prompt-quality-compact")
        shot("59b-chat-prompt-quality-compact", into: dir,
             size: CGSize(width: 340, height: 58)) {
            ChatPromptQualityChip(
                warning: .init(score: 1,
                               reason: "research ask with no defined question or scoped topic"),
                project: "Commandem",
                profile: "research",
                onImprove: {},
                onDismiss: {},
                onDisableProject: {},
                onDisableProfile: {})
                .padding(8)
        }

        trace("59d-matrix-bridge-review")
        shot("59d-matrix-bridge-review", into: dir,
             size: CGSize(width: 640, height: 390)) {
            let request = MatrixBridgePreview.Request(
                project: "Commandem", sourceProvider: "claude",
                sourceAccount: "default", sourceModel: "opus",
                sourceEffort: "max", sourceSession: "session-source",
                targetProvider: "codex", targetAccount: "work",
                targetModel: "gpt-6-sol", targetEffort: "high",
                workbench: false, privacy: .standard)
            let source = MatrixBridgePreview.Identity(
                projectID: "Commandem", provider: "claude", account: "default",
                session: .init(nativeSessionID: "session-source"))
            let neighbor = MatrixBridgePreview.Identity(
                projectID: "Commandem", provider: "codex", account: "work",
                session: .init(nativeSessionID: "session-neighbor"))
            let preview = MatrixBridgePreview.Preview(
                transitionID: "transition:snapshot", previewRevision: "sha256:preview",
                items: [
                    .init(id: "current", kind: "session", source: source,
                          title: ProductWorkspace.matrix.title + " context router",
                          displayText: "User: continue the \(ProductWorkspace.matrix.title) router\n\nAssistant: The typed transition contract is ready for app review.",
                          rank: 1, reasonCodes: ["current_source", "exact_identity"],
                          state: "selected", exclusion: nil),
                    .init(id: "neighbor", kind: "direct_neighbor", source: neighbor,
                          title: "Provider parity follow-up", displayText: "Codex: Resume and account evidence share the same provider-neutral contract.",
                          rank: 2, reasonCodes: ["direct_neighbor"],
                          state: "selected", exclusion: nil),
                ])
            var pending = MatrixBridgePreview.Pending.loading(request)
            pending.install(.init(
                schemaVersion: 1,
                plan: .init(transitionID: "transition:snapshot", status: "needs_review", errors: []),
                preview: preview), raw: "snapshot-only")
            pending.expandedIDs = ["current"]
            return MatrixBridgeReviewCard(
                pending: pending, onToggleSelection: { _ in },
                onToggleExpanded: { _ in }, onContinue: {},
                onStartClean: {}, onCancel: {})
                .padding(12)
        }

        // Mission m-1066c30f: the "resume?" chip for text a prior quit left
        // unsent/held (ChatLifecyclePrefs.ResumeUnsent.chip). Single-item and
        // multi-item forms share a row so the headline pluralization is
        // visually reviewable.
        trace("59c-chat-restored-unsent")
        shot("59c-chat-restored-unsent", into: dir, size: CGSize(width: 720, height: 110)) {
            let single = [ChatUnsentPrefs.Item(
                text: "can you also add a migration for the new column?",
                images: [], wire: nil, roadmapRef: nil)]
            let multi = single + [ChatUnsentPrefs.Item(
                text: "and update the docs too", images: [], wire: nil, roadmapRef: nil)]
            return VStack(alignment: .leading, spacing: 14) {
                ChatRestoredUnsentBanner(items: single, onSend: {}, onDiscard: {})
                ChatRestoredUnsentBanner(items: multi, onSend: {}, onDiscard: {})
            }
            .padding()
        }

        trace("56-chat-workbench")
        shot("56-chat-workbench", into: dir, size: CGSize(width: 560, height: 150)) {
            let info = CommandemWorkbench.Info(
                agent: "codex", branch: "agent/codex",
                dir: "/Users/dev/Code/worktrees/commandem-codex", trunk: "main",
                dirty: false, ahead: 2, behind: 1,
                summary: "2 to land, 1 behind")
            return VStack(alignment: .leading, spacing: 18) {
                HStack {
                    Text("Main checkout").font(.caption).foregroundStyle(.secondary)
                    Spacer()
                    ChatWorkbenchControls(
                        agent: "codex", info: info, active: false,
                        workbenchBusy: false, chatBusy: false,
                        commandemAvailable: true,
                        onEnable: {}, onLand: {}, onMain: {})
                }
                HStack {
                    Text("Isolated checkout").font(.caption).foregroundStyle(.secondary)
                    Spacer()
                    ChatWorkbenchControls(
                        agent: "codex", info: info, active: true,
                        workbenchBusy: false, chatBusy: false,
                        commandemAvailable: true,
                        onEnable: {}, onLand: {}, onMain: {})
                }
            }
            .padding(18)
        }
        // 49: the shared-grants manager with fixture rows (the preview seam;
        // never shells the CLI under the harness).
        trace("52-shared-permissions")
        shot("52-shared-permissions", into: dir, size: CGSize(width: 680, height: 470)) {
            SharedPermissionsView(commandemPath: nil, preview: [
                .init(id: "a1", scope: "project", project: "api-server",
                      provider: "claude",
                      actions: [.init(kind: "command",
                                      resource: "go test ./...", directory: ".")],
                      created_at: "2026-09-13T05:00:00Z",
                      last_used_at: "2026-09-13T06:10:00Z"),
                .init(id: "b2", scope: "session", project: "api-server",
                      provider: "codex",
                      actions: [.init(kind: "file.write",
                                      resource: "README.md", directory: nil)],
                      created_at: "2026-09-13T05:30:00Z", last_used_at: nil),
            ])
        }

        // Pair-once server controls: the explicit persistent-availability
        // choice and its network disclosure need a stable visual contract.
        trace("54-connect-phone")
        shot("54-connect-phone", into: dir, size: CGSize(width: 560, height: 640)) {
            ConnectPhonePanel(model: m, preview: true)
        }

        // The ticking countdown leaf (PairingCountdownView, owner request
        // 2026-10-13: a more generous timer plus a visible refresh state).
        // PairingSection/ConnectPhonePanel only ever reach the active/paired
        // phases via a REAL `commandem pair` call, which the harness never
        // makes -- so this renders the leaf directly, the same pattern
        // AgentRunRow/ReceiptRow use above (mission 546) for a sub-view a
        // live pane wouldn't otherwise exercise with fixture data. An
        // expiresAt far in the past makes the cap-reached phase (the one
        // with a visible button) deterministic regardless of when this
        // runs, and the init-time phase computation means it's correct at
        // first paint, not just after the leaf's own .task tick runs.
        trace("54b-pairing-countdown-cap-reached")
        shot("54b-pairing-countdown-cap-reached", into: dir, size: CGSize(width: 320, height: 60)) {
            PairingCountdownView(
                state: PairingCountdownPolicy.State(
                    expiresAt: Date(timeIntervalSince1970: 1_700_000_000),
                    autoRefreshCount: PairingCountdownPolicy.maxAutoRefreshes,
                    baselineDeviceNames: []),
                deviceNames: [],
                qrImage: nil,
                onAutoRearmDue: {},
                onPaired: { _ in },
                onGenerateNewCode: {}
            ).padding()
        }

        // Mission 455: one manager owns provider/model curation and makes the
        // global -> per-project inheritance boundary explicit.
        trace("58b-agent-model-manager-roles")
        shot("58b-agent-model-manager-roles", into: dir, size: CGSize(width: 860, height: 900)) {
            AgentModelSettingsView(projects: ["Commandem", "Nimbus"], commandemPath: nil,
                                   initialAgent: "roles", rolesFixture: .fixture)
        }
        // Owner, 2026-10-13: owner decision -- a role bound to `local/<model>`
        // (internal/roles.Parse already accepts the syntax) must show the
        // SAME shared badge as every other local-model surface, right in its
        // Agent/Model Picker's collapsed (selected) label.
        ChatProviderModels.installLocalCatalogFixture(.init(
            server: "http://localhost:11434/v1", state: "ready",
            models: ["qwen2.5-coder:32b", "qwen2.5-coder:7b"],
            evidence: [
                .init(model: "qwen2.5-coder:32b", tier: "high", tierSource: "measured",
                      gradeClass: "tool-grade", gradeScore: 13, gradeTotal: 13,
                      conformance: "safe", use: "tools", paramB: 32, quant: "q4_k_m"),
                .init(model: "qwen2.5-coder:7b", tier: "medium", tierSource: "inferred",
                      conformance: "unmeasured", use: "unmeasured", paramB: 7, quant: "q4_k_m"),
            ]))
        trace("58i-roles-local-binding")
        shot("58i-roles-local-binding", into: dir, size: CGSize(width: 860, height: 900)) {
            let localFixture = RolesSettingsPayload(
                roles: [
                    .init(role: "super", agent: "claude", model: "opus", source: "default", effort: "medium"),
                    .init(role: "worker", agent: "local", model: "qwen2.5-coder:32b", source: "global"),
                    .init(role: "research", agent: "claude", model: "haiku", source: "default"),
                    .init(role: "trivial", agent: "apple", model: "", source: "default"),
                ],
                tasks: [("plan", "super"), ("review", "super"), ("implement", "worker"),
                        ("research", "research"), ("trivial", "trivial")].map {
                    RolesSettingsPayload.TaskPreference(kind: $0.0, role: $0.1, source: "default")
                })
            return AgentModelSettingsView(projects: ["Commandem", "Nimbus"], commandemPath: nil,
                                          initialAgent: "roles", rolesFixture: localFixture)
        }
        trace("58-agent-model-manager")
        shot("58-agent-model-manager", into: dir, size: CGSize(width: 860, height: 680)) {
            AgentModelSettingsView(projects: ["Commandem", "Nimbus"], commandemPath: nil)
        }
        trace("58c-api-provider-manager")
        shot("58c-api-provider-manager", into: dir, size: CGSize(width: 920, height: 820)) {
            AgentModelSettingsView(projects: ["Commandem", "Nimbus"], commandemPath: nil,
                                   initialAgent: "providers")
        }
        let priorAgentModels = UserDefaults.standard.string(forKey: AgentModelPreferences.key)
        HarnessPrefs.store.set(
            AgentModelPreferences.syncingAPIProfiles([.fixture], raw: priorAgentModels),
            forKey: AgentModelPreferences.key)
        trace("58d-api-provider-chat-picker")
        shot("58d-api-provider-chat-picker", into: dir, size: CGSize(width: 620, height: 90)) {
            ChatProviderPicker(agent: .constant("api:team-api"), model: .constant("default"),
                               commandemPath: nil)
        }
        if let priorAgentModels {
            HarnessPrefs.store.set(priorAgentModels, forKey: AgentModelPreferences.key)
        } else {
            HarnessPrefs.store.removeObject(forKey: AgentModelPreferences.key)
        }
        trace("58b-antigravity-permissions")
        shot("58b-antigravity-permissions", into: dir, size: CGSize(width: 860, height: 680)) {
            AgentModelSettingsView(projects: ["Commandem", "Nimbus"], commandemPath: nil,
                                   initialAgent: "antigravity")
        }
        ChatProviderModels.installLocalCatalogFixture(.init(
            server: "http://localhost:11434/v1", state: "ready",
            models: ["qwen-coder:32b", "small-coder:7b"],
            evidence: [
                .init(model: "qwen-coder:32b", tier: "high", tierSource: "measured",
                      gradeClass: "tool-grade", gradeScore: 13, gradeTotal: 13,
                      conformance: "safe", use: "tools"),
                .init(model: "small-coder:7b", tier: "low", tierSource: "measured",
                      gradeClass: "chat-grade", gradeScore: 6, gradeTotal: 13,
                      conformance: "unmeasured", use: "chat_only"),
            ]))
        // Mission 660: the Agents center list (one editable persona, one
        // read-only VS Code persona), the first-run starter picker with a
        // work type chosen, and the duplicate sheet for the VS Code persona.
        let personaFixtures = [
            AgentPersonaFile(path: "/p/.claude/agents/code-reviewer.md", name: "code-reviewer",
                             description: "Reviews changes for bugs and risk before they land.",
                             model: "opus", tools: AgentStarterCatalog.readOnlyTools),
            AgentPersonaFile(path: "/p/.github/agents/planner.agent.md", name: "planner",
                             description: "Plans multi-step work before implementation.",
                             model: "GPT-5", tools: ["search", "fetch"], source: "github", readOnly: true),
        ]
        trace("58f-agents-center")
        shot("58f-agents-center", into: dir, size: CGSize(width: 640, height: 260)) {
            AgentPersonaSettingsPane(fixtureProject: "Commandem", agents: personaFixtures)
                .padding()
        }
        trace("58g-agents-starter-picker")
        shot("58g-agents-starter-picker", into: dir, size: CGSize(width: 640, height: 420)) {
            AgentPersonaSettingsPane(fixtureProject: "Commandem", agents: [], starterWorkType: .backend)
                .padding()
        }
        trace("58h-agents-duplicate-sheet")
        shot("58h-agents-duplicate-sheet", into: dir, size: CGSize(width: 560, height: 560)) {
            AgentPersonaEditSheet(project: "Commandem", commandemPath: nil,
                                  model: AgentPersonaSettingsModel(),
                                  request: .duplicate(of: personaFixtures[1]),
                                  fixtureBody: "Plan the work as numbered steps before any edit.\n")
        }
        // Mission m-ad137ec2 (Agent Builder) U1: the sheet extending the
        // Personas pane above -- existing agents (reused, not re-fetched)
        // alongside a template picked from the real built-in set, before and
        // after a create. Real template names/descriptions (not placeholder
        // text) so the gallery-to-be (U2) has an honest row shape to design
        // against. U2 expands this to the gallery (search + category
        // sections over a representative slice of all 20 real templates,
        // spanning Recurring/Claude/Codex/General purpose), the Raw toggle,
        // and the DiffDoc-style compile preview.
        let builderTemplates = [
            AgentTemplateInfo(slug: "blank", name: "Blank",
                              description: "A blank starting point with the core toolset, under the fleet policy.",
                              engine: "claude"),
            AgentTemplateInfo(slug: "deep-researcher", name: "Deep researcher",
                              description: "Conducts multi-step web research with source synthesis and citations.",
                              engine: "claude", hasOutcome: true),
            AgentTemplateInfo(slug: "bug-hunter-auditor", name: "Bug hunter auditor",
                              description: "Reads one slice of a code change and reports only the bugs it can prove, each graded and cited by file:line.",
                              engine: "claude", hasOutcome: true),
            AgentTemplateInfo(slug: "release-manager", name: "Release Manager",
                              description: "Owns the merge queue: stacks full test suites, installs only from main HEAD, and ships to TestFlight once everything is green.",
                              engine: "codex"),
            AgentTemplateInfo(slug: "feedback-triager", name: "Feedback Triager",
                              description: "Keeps the owner feedback ledger current: files new feedback, flags repeated asks, and never lets a decision go unrecorded.",
                              engine: "claude", hasSchedule: true),
            AgentTemplateInfo(slug: "bug-repro", name: "Bug repro",
                              description: "Reproduces a reported bug as a new failing test, with repro steps and a linked issue draft. Never fixes it.",
                              hasOutcome: true, hasArtifact: true),
            AgentTemplateInfo(slug: "spec-extractor", name: "Spec extractor",
                              description: "Extracts typed tasks from issues, notes and chats into a JSON array the owner reviews before applying.",
                              hasOutcome: true, hasArtifact: true),
            AgentTemplateInfo(slug: "stack-monitor", name: "Stack monitor",
                              description: "Weekly what-changed brief over dependencies, agent CLI versions, vulnerabilities, and release notes. Never fixes.",
                              hasOutcome: true, hasSchedule: true, hasArtifact: true),
            AgentTemplateInfo(slug: "weekly-retro", name: "Weekly retro",
                              description: "Synthesizes the week's roadmap Missions, receipts and merges into a single-user retro doc.",
                              hasOutcome: true, hasSchedule: true, hasArtifact: true),
        ]
        trace("58i-agent-builder")
        shot("58i-agent-builder", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates, preselect: builderTemplates[1],
                              name: "Deep researcher")
        }
        let deepResearcherCompile = AgentCompileResult(slug: "deep-researcher", applied: false, targets: [
            .init(target: "claude", files: [
                .init(path: ".claude/agents/deep-researcher.md", status: "current"),
            ]),
            .init(target: "codex", files: [
                .init(path: ".codex/agents/deep-researcher.toml", status: "new"),
            ], warnings: [
                .init(field: "mcp_servers", message: "not settable per-agent; configure ~/.codex/config.toml instead"),
            ]),
            .init(target: "gemini", files: [
                .init(path: ".gemini/agents/deep-researcher.md", status: "new"),
            ]),
            .init(target: "antigravity", files: [
                .init(path: ".agents/agents/deep-researcher/agent.md", status: "unmarked"),
            ]),
            .init(target: "local", files: []),
        ])
        trace("58j-agent-builder-created")
        shot("58j-agent-builder-created", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates, preselect: builderTemplates[1],
                              name: "Deep researcher",
                              created: (
                                AgentCreatedDefinition(slug: "deep-researcher", name: "Deep researcher",
                                                       template: "deep-researcher", project: "Commandem"),
                                AgentValidateResult(slug: "deep-researcher", valid: true,
                                    gate: .init(path: ".commandem/gates/deep-researcher.json", valid: true, claims: 2)),
                                deepResearcherCompile
                              ),
                              inspectorTab: .compile)
        }
        // U2: the gallery search box narrowed to "research" (one match
        // across the representative slice above), proving the search +
        // category-section shell renders with a real, non-trivial filter.
        trace("58k-agent-builder-gallery-search")
        shot("58k-agent-builder-gallery-search", into: dir, size: CGSize(width: 580, height: 440)) {
            AgentTemplateGallery(templates: builderTemplates, selected: builderTemplates[1],
                                 initialQuery: "research")
                .padding()
        }
        // U2: the Raw toggle on the local definition -- real TOML text (not
        // placeholder), read-only in CommandemSourceEditor.
        let deepResearcherRaw = AgentSourceResult(
            slug: "deep-researcher", path: ".commandem/agents/deep-researcher.toml", format: "toml",
            data: """
            schema  = "commandem.agent"
            version = 1
            name        = "Deep researcher"
            slug        = "deep-researcher"
            description = "Conducts multi-step web research with source synthesis and citations."
            system      = '''
            You are a Deep Researcher. Decompose the question into 3-5
            sub-questions, read primary sources in full, and cite inline.
            '''

            [routing]
            role = "worker"

            [permissions]
            mode = "edit"
            allow_web = true

            [[tools]]
            name = "web_fetch"
            """)
        trace("58l-agent-builder-raw")
        shot("58l-agent-builder-raw", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates, preselect: builderTemplates[1],
                              name: "Deep researcher",
                              created: (
                                AgentCreatedDefinition(slug: "deep-researcher", name: "Deep researcher",
                                                       template: "deep-researcher", project: "Commandem"),
                                AgentValidateResult(slug: "deep-researcher", valid: true),
                                deepResearcherCompile
                              ),
                              inspectorTab: .raw, rawMode: .local,
                              rawSource: deepResearcherRaw)
        }
        // U2: the compile preview as one document, reached by tapping an
        // EXISTING agent in the left list (not one just created) -- every
        // engine target, a `new`/`current`/`unmarked` status per file, and
        // a warning line, never a per-file SwiftUI row.
        let codeReviewerCompile = AgentCompileResult(slug: "code-reviewer", applied: false, targets: [
            .init(target: "claude", files: [.init(path: ".claude/agents/code-reviewer.md", status: "current")]),
            .init(target: "codex", files: [.init(path: ".codex/agents/code-reviewer.toml", status: "unmarked")]),
        ])
        trace("58m-agent-builder-compile-preview")
        shot("58m-agent-builder-compile-preview", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates,
                              inspecting: .existing(personaFixtures[0]),
                              inspectorTab: .compile,
                              compilePreview: codeReviewerCompile)
        }
        // U2 follow-up: the Raw tab's SECOND mode, the Managed Agents
        // export preview -- real JSON (captured against the real CLI for
        // the owner fixture), read-only in CommandemSourceEditor, with the
        // Copy/Save actions U3 adds.
        let untitledManagedExportJSON = """
        {
          "description": "A blank starting point with the core toolset.",
          "mcp_servers": [],
          "model": {
            "effort": "low",
            "id": "claude-opus-5-5"
          },
          "name": "Untitled agent",
          "skills": [],
          "system": "You are a general-purpose agent that can research, write code, run commands, and use connected tools to complete the user's task end to end.",
          "tools": [
            {
              "default_config": {
                "permission_policy": {
                  "type": "auto"
                }
              },
              "type": "agent_toolset_20260401"
            }
          ]
        }
        """
        trace("58n-agent-builder-managed-export")
        shot("58n-agent-builder-managed-export", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates,
                              inspecting: .existing(personaFixtures[0]),
                              inspectorTab: .raw, rawMode: .managed,
                              managedExport: untitledManagedExportJSON)
        }
        // U3: importing a Managed Agents file -- the mapping-row DOCUMENT
        // (never per-field SwiftUI rows), captured against the real CLI's
        // `--import <blank-agent.json> --json` dry run, with the explicit
        // Save action still unconfirmed (nothing written yet).
        let blankAgentImportPreview = AgentImportResult(
            slug: "untitled-agent", name: "Untitled agent", applied: false, mapping: [
                .init(field: "description", kind: "exact", note: "modeled field"),
                .init(field: "mcp_servers", kind: "exact", note: "modeled field"),
                .init(field: "model", kind: "exact", note: "modeled field"),
                .init(field: "multiagent", kind: "mapped", note: "modeled field"),
                .init(field: "name", kind: "exact", note: "modeled field"),
                .init(field: "skills", kind: "lossy-import", note: "modeled field"),
                .init(field: "system", kind: "exact", note: "modeled field"),
                .init(field: "tools", kind: "mapped", note: "modeled field"),
            ])
        // Coordinator review (U3): the file picker row ("Choose file...")
        // must name the SAME file the preview below was generated from --
        // `importFileName` matches the owner fixture `blankAgentImportPreview`
        // above was actually captured against (blank-agent.json's imported
        // name is "Untitled agent", which the mapping document's own header
        // states; a mismatched filename here would be the exact kind of
        // "shows what no real flow produces" inconsistency the review found.
        trace("58o-agent-builder-import-preview")
        shot("58o-agent-builder-import-preview", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates,
                              creationMode: .importFile,
                              importFileName: "blank-agent.json",
                              importPreview: blankAgentImportPreview)
        }
        // U3: the Deploy preview tab -- the CLI's OWN literal stdout (the
        // plain-English intro line plus the exact request body it would
        // send). Coordinator review: the inspected agent and the deploy
        // body must name the SAME agent -- `inspecting: .existing(
        // personaFixtures[0])` is "code-reviewer", so the preview text
        // below is crafted for "code-reviewer" too (a plausible deploy of
        // that persona, not a reused "fable-x" example from a different
        // agent entirely).
        let codeReviewerDeployPreviewText = """
        Would create a Managed Agents agent from "code-reviewer" (dry run; add --execute to send):
        {
          "description": "Reviews changes for bugs and risk before they land.",
          "model": {
            "id": "claude-opus-5-5"
          },
          "name": "code-reviewer",
          "tools": []
        }
        """
        trace("58p-agent-builder-deploy-preview")
        shot("58p-agent-builder-deploy-preview", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates,
                              inspecting: .existing(personaFixtures[0]),
                              inspectorTab: .raw, rawMode: .deploy,
                              deployPreviewText: codeReviewerDeployPreviewText)
        }
        // Coordinator review follow-up: a dedicated TALLEST-inspector-state
        // snapshot proving the Inspector's bounded height + internal
        // scrolling (AgentBuilderSheet.inspectorContentHeight) holds the
        // fixed header in place even with the Deploy tab's longest
        // realistic content -- a long description (wraps the warning/intro
        // captions to more lines) plus a multi-field JSON body, deliberately
        // taller than 58p above.
        let longestDeployPreviewText = """
        Would create a Managed Agents agent from "code-reviewer" (dry run; add --execute to send):
        {
          "description": "Reviews changes for bugs and risk before they land: reads the full diff, checks it against the project's own conventions, and flags anything that reads as a correctness or security risk before it merges.",
          "model": {
            "id": "claude-opus-5-5"
          },
          "multiagent": {
            "type": "multiagent_20261001"
          },
          "name": "code-reviewer",
          "tools": [
            {
              "default_config": {
                "permission_policy": {
                  "type": "always_ask"
                }
              },
              "type": "agent_toolset_20260401"
            }
          ]
        }
        """
        trace("58q-agent-builder-deploy-tallest")
        shot("58q-agent-builder-deploy-tallest", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates,
                              inspecting: .existing(personaFixtures[0]),
                              inspectorTab: .raw, rawMode: .deploy,
                              deployPreviewText: longestDeployPreviewText)
        }
        // Agent Builder round 1 (Mission m-ad137ec2, owner's-eye fixes). Four
        // states the Go-side fixes made reachable: a compile preview with
        // per-engine SKIP rows, the "outcome check not set up yet" status
        // (not a red INVALID) with its draft next step, the import overwrite
        // prompt state, and the inline name-collision message.
        // The one real skip reason today (compile/codex.go): a Claude-pinned
        // model on the Codex target, verbatim from the CLI.
        let skipCompile = AgentCompileResult(slug: "code-reviewer", applied: false, targets: [
            .init(target: "claude", files: [.init(path: ".claude/agents/code-reviewer.md", status: "current")]),
            .init(target: "codex", skipped: true,
                  skipReason: "this agent is pinned to a Claude model, which Codex cannot run."),
            .init(target: "gemini", files: [.init(path: ".gemini/agents/code-reviewer.md", status: "new")]),
            .init(target: "antigravity", files: [.init(path: ".agents/agents/code-reviewer/agent.md", status: "new")]),
            .init(target: "local", files: []),
        ])
        trace("58r-agent-builder-compile-skips")
        shot("58r-agent-builder-compile-skips", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates,
                              inspecting: .existing(personaFixtures[0]),
                              inspectorTab: .compile,
                              compilePreview: skipCompile)
        }
        trace("58s-agent-builder-outcome-not-set-up")
        shot("58s-agent-builder-outcome-not-set-up", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates, preselect: builderTemplates[1],
                              name: "Deep researcher",
                              created: (
                                AgentCreatedDefinition(slug: "deep-researcher", name: "Deep researcher",
                                                       template: "deep-researcher", project: "Commandem"),
                                AgentValidateResult(slug: "deep-researcher", valid: true,
                                    gate: .init(path: ".commandem/gates/deep-researcher.json", valid: false, missing: true),
                                    outcomeCheck: "not_set_up",
                                    nextStep: "commandem agents Commandem --export deep-researcher --to outcome-gate"),
                                deepResearcherCompile
                              ),
                              inspectorTab: .compile,
                              gateDraft: """
                              {
                                "schema_version": 1,
                                "note": "DRAFT, unreviewed. Fill in each control before relying on it.",
                                "claims": []
                              }
                              """)
        }
        trace("58t-agent-builder-import-overwrite")
        shot("58t-agent-builder-import-overwrite", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates,
                              creationMode: .importFile,
                              importFileName: "blank-agent.json",
                              importPreview: AgentImportResult(
                                slug: "untitled-agent", name: "Untitled agent", applied: false,
                                mapping: blankAgentImportPreview.mapping, exists: true))
        }
        trace("58u-agent-builder-name-collision")
        shot("58u-agent-builder-name-collision", into: dir, size: CGSize(width: 880, height: 760)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates, preselect: builderTemplates[1],
                              name: "Code  Reviewer",
                              nameCheck: AgentNameCheck(name: "Code  Reviewer", slug: "code-reviewer",
                                                        valid: true, exists: true, kind: "definition"))
        }
        // Agent Builder round 2 (Mission m-ad137ec2): the field editor. Three
        // states: loaded and clean, unsaved edits that Go judged valid (Save
        // enabled), and an edit Go refused (inline error, Save disabled).
        var editorBase = AgentEditorFields()
        editorBase.name = "code-reviewer"
        editorBase.description = "Reviews changes for bugs and risk before they land."
        editorBase.system = "You review a diff.\n\nReport only bugs you can prove, each cited by file and line."
        editorBase.modelID = "claude-opus-5-5"
        editorBase.modelEffort = "high"
        editorBase.routingEngine = "claude"
        editorBase.personaRole = "reviewer"
        editorBase.toolsAllow = ["read", "grep", "glob"]
        editorBase.permissionMode = "ask"
        editorBase.outcomeGoal = "Every finding is cited"
        editorBase.outcomeGate = ".commandem/gates/code-reviewer.json"
        editorBase.mcpServers = [.init(name: "commandem", commandem: true)]
        trace("58v-agent-builder-editor")
        shot("58v-agent-builder-editor", into: dir, size: CGSize(width: 880, height: 960)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates,
                              inspecting: .existing(personaFixtures[0]),
                              inspectorTab: .edit,
                              editorFields: editorBase,
                              sheetHeight: 960)
        }
        var editorDraft = editorBase
        editorDraft.description = "Reviews a diff and reports only provable bugs."
        editorDraft.toolsAllow = ["read", "grep", "glob", "bash"]
        editorDraft.scheduleCron = "0 9 * * 1"
        var validVerdict = AgentSetResult()
        validVerdict.slug = "code-reviewer"; validVerdict.valid = true; validVerdict.changed = true
        validVerdict.fields = ["description", "tools.allow", "properties.schedule.cron"]
        validVerdict.outcomeCheck = "ready"
        validVerdict.gate = .init(path: ".commandem/gates/code-reviewer.json", valid: true, claims: 2)
        trace("58w-agent-builder-editor-unsaved")
        shot("58w-agent-builder-editor-unsaved", into: dir, size: CGSize(width: 880, height: 960)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates,
                              inspecting: .existing(personaFixtures[0]),
                              inspectorTab: .edit,
                              editorFields: editorBase, editorDraft: editorDraft,
                              editorVerdict: validVerdict,
                              sheetHeight: 960)
        }
        var badDraft = editorBase
        badDraft.toolsAllow = ["read", "teleport"]
        var badVerdict = AgentSetResult()
        badVerdict.slug = "code-reviewer"; badVerdict.valid = false
        badVerdict.error = "unknown agent capability \"teleport\""
        trace("58x-agent-builder-editor-error")
        shot("58x-agent-builder-editor-error", into: dir, size: CGSize(width: 880, height: 960)) {
            AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: personaFixtures,
                              templates: builderTemplates,
                              inspecting: .existing(personaFixtures[0]),
                              inspectorTab: .edit,
                              editorFields: editorBase, editorDraft: badDraft,
                              editorVerdict: badVerdict,
                              sheetHeight: 960)
        }
        // Mission 662: realistic long titles must remain one compact row. The
        // pane's own tab has no close button; overflow never hides the add control.
        let captionItems: [ChatTabStrip.Item] = [
            .init(id: 0, title: "Review notification delivery across multiple accounts", agent: "claude", busy: false),
            .init(id: 3, title: "Improve the release readiness checklist and documentation", agent: "codex", busy: true),
            .init(id: 4, title: "Course A Fall Study Groups.docx", agent: "", busy: false,
                  filePath: "documents/Course A Fall Study Groups.docx"),
            .init(id: 5, title: "Chat 3", agent: "claude", busy: false),
        ]
        trace("59a-chat-tab-strip")
        shot("59a-chat-tab-strip", into: dir, size: CGSize(width: 640, height: 48)) {
            ChatTabStrip(items: captionItems, selected: 4,
                         onSelect: { _ in }, onClose: { _ in }, onAdd: {})
        }
        trace("59b-chat-tab-strip-narrow")
        shot("59b-chat-tab-strip-narrow", into: dir, size: CGSize(width: 320, height: 48)) {
            ChatTabStrip(items: captionItems, selected: 4,
                         onSelect: { _ in }, onClose: { _ in }, onAdd: {})
        }
        // Owner, 2026-10-06: owner decision -- built through ChatTabStrip.items(), the real
        // production factory, so this shows what chatTabItems now actually
        // produces (not a hand-built title like 59a/59b above).
        let agentOf: (Int) -> String = { id in
            switch id { case 0: return "claude"; case 3: return "codex"; default: return "api:Example" }
        }
        let agentLabeledItems = ChatTabStrip.items(
            ids: [0, 3, 7], agent: agentOf, busy: { $0 == 3 },
            label: { id, _ in ChatAgentPrefs.label(agentOf(id)) })
        trace("59c-chat-tab-strip-by-agent")
        shot("59c-chat-tab-strip-by-agent", into: dir, size: CGSize(width: 320, height: 48)) {
            ChatTabStrip(items: agentLabeledItems, selected: 0,
                         onSelect: { _ in }, onClose: { _ in }, onAdd: {})
        }
        // Owner-approved chat-tab slice 1: vendor identity, short names and
        // explicit icons-only mode. No preferences are written by fixtures.
        let redesignedAgents = ["claude", "codex", "gemini", "antigravity", "local", "grok", "acp:fixture"]
        let redesignedItems = ChatTabStrip.items(ids: Array(redesignedAgents.indices),
            agent: { redesignedAgents[$0] }, busy: { $0 == 1 },
            label: { id, _ in ChatAgentPrefs.label(redesignedAgents[id]) }, name: { _ in .automatic })
        shot("59l-chat-tab-agent-marks", into: dir, size: CGSize(width: 800, height: 48)) {
            ChatTabRedesignSnapshot(items: redesignedItems, iconsOnly: false)
        }
        shot("59m-chat-tab-icons-only", into: dir, size: CGSize(width: 440, height: 48)) {
            ChatTabRedesignSnapshot(items: redesignedItems, iconsOnly: true)
        }
        let duplicateItems = ChatTabStrip.items(ids: [4, 0, 9], agent: { _ in "codex" },
            busy: { $0 == 9 }, modelLabel: { $0 == 4 ? "Sol" : "gpt-5.1-codex" },
            label: { _, _ in "Codex" }, name: { _ in .automatic })
        shot("59n-chat-tab-duplicate-agents", into: dir, size: CGSize(width: 440, height: 48)) {
            ChatTabRedesignSnapshot(items: duplicateItems, iconsOnly: false)
        }
        let mixedItems: [ChatTabStrip.Item] = [
            .init(id: 0, title: "notes/design.md", agent: "", busy: false, filePath: "notes/design.md"),
            .init(id: 1, title: "ACP fixture", agent: "acp:fixture", busy: true),
            .init(id: 2, title: "Codex", agent: "codex", busy: false),
            .init(id: 3, title: "Claude", agent: "claude", busy: false),
            .init(id: 4, title: "Gemini", agent: "gemini", busy: false),
        ]
        // 59g: glass pill concentricity -- first / middle / last chip selected,
        // light and dark, project bar and chat strip. Eyeball the end chips:
        // the highlight must sit in a uniform gap from the capsule, ends included.
        let pillPriorTheme = ThemeStore.verificationOverride
        let pillPriorStyle = UserDefaults.standard.string(forKey: ThemePrefs.toolbarStyleKey)
        HarnessPrefs.store.set("glass", forKey: ThemePrefs.toolbarStyleKey)
        for dark in [true, false] {
            ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: dark)
            let mode = dark ? "dark" : "light"
            for (pos, tab) in [("first", ProjectDetailView.Tab.chat), ("middle", .history), ("last", .overview)] {
                let name = "59g-pill-project-\(pos)-\(mode)"
                trace(name)
                shot(name, into: dir, size: CGSize(width: 520, height: 48)) {
                    ProjectTabBar(chat: CommandemChat(), project: "SnapToolbar", tab: .constant(tab))
                        .padding(.horizontal, 6)
                        .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
            for (pos, idx) in [("first", 0), ("middle", 2), ("last", 4)] {
                let name = "59g-pill-chat-\(pos)-\(mode)"
                trace(name)
                shot(name, into: dir, size: CGSize(width: 520, height: 48)) {
                    ChatTabRedesignSnapshot(items: mixedItems, iconsOnly: false, selectedIndex: idx, dark: dark)
                        .padding(.horizontal, 6)
                        .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
        ThemeStore.verificationOverride = pillPriorTheme
        if let pillPriorStyle { HarnessPrefs.store.set(pillPriorStyle, forKey: ThemePrefs.toolbarStyleKey) }
        else { HarnessPrefs.store.removeObject(forKey: ThemePrefs.toolbarStyleKey) }
        // 59p: even tab widths (owner report 2026-12-08). Short and long
        // captions side by side must render as equal-width chips, like a browser.
        let unevenItems: [ChatTabStrip.Item] = [
            .init(id: 0, title: "Codex", agent: "codex", busy: false),
            .init(id: 1, title: "Fix the sidebar scroll jump on resume", agent: "claude", busy: false),
            .init(id: 2, title: "Notes", agent: "claude", busy: false),
            .init(id: 3, title: "Gemini research on tab strips", agent: "gemini", busy: false),
            .init(id: 4, title: "Grok", agent: "grok", busy: false),
        ]
        shot("59p-chat-tab-even-widths", into: dir, size: CGSize(width: 640, height: 48)) {
            ChatTabRedesignSnapshot(items: unevenItems, iconsOnly: false, selectedIndex: 1)
        }
        shot("59o-chat-tab-icons-only-mixed", into: dir, size: CGSize(width: 320, height: 48)) {
            ChatTabRedesignSnapshot(items: mixedItems, iconsOnly: true)
        }
        // 59d: the project detail toolbar (Phase 2 of
        // docs/design-tab-strip-appkit-drag.md) -- group-level drag-to-
        // reorder, AppKit-hosted, no existing snapshot case before this
        // phase. Chat is active (single-tab group, bordered+tinted); a
        // multi-tab group (Activity) shows its active member's name per the
        // kept "active member's label, not the group's" rule.
        trace("59d-project-tab-bar")
        shot("59d-project-tab-bar", into: dir, size: CGSize(width: 640, height: 40)) {
            ProjectTabBar(chat: CommandemChat(), tab: .constant(.chat))
        }
        trace("59e-project-tab-bar-active-in-group")
        shot("59e-project-tab-bar-active-in-group", into: dir, size: CGSize(width: 640, height: 40)) {
            ProjectTabBar(chat: CommandemChat(), tab: .constant(.log))
        }
        // Both Overview and Config light the project Bridge button.
        trace("59d2-project-tab-bar-overview")
        shot("59d2-project-tab-bar-overview", into: dir, size: CGSize(width: 900, height: 40)) {
            ProjectTabBar(chat: CommandemChat(), tab: .constant(.overview))
        }
        trace("59e2-project-tab-bar-strip-tab")
        shot("59e2-project-tab-bar-strip-tab", into: dir, size: CGSize(width: 900, height: 40)) {
            ProjectTabBar(chat: CommandemChat(), tab: .constant(.config))
        }
        // 59e4: every button lit once, at 900pt, plus Plan vs Review on the SAME
        // Roadmap tab (the sub-tab alone decides which one is lit).
        for (name, tab, sub) in [
            ("chat", ProjectDetailView.Tab.chat, RoadmapTab?.none), ("overview", .overview, nil),
            ("plan-missions", .roadmap, .missions), ("plan-campaigns", .roadmap, .campaigns),
            ("monitor-log", .log, nil), ("review-news", .roadmap, .news),
            ("review-history", .history, nil), ("code-files", .files, nil), ("terminal", .shell, nil),
        ] {
            trace("59e4-bar7-\(name)")
            shot("59e4-bar7-\(name)", into: dir, size: CGSize(width: 900, height: 40)) {
                ProjectTabBar(chat: CommandemChat(), project: "SnapToolbar", roadmapSubOverride: sub,
                              tab: .constant(tab))
            }
        }
        // 59e5: the width fallback, Review/News lit with 3 unread, at 1400 / 760
        // / 560 / 420pt in dark and light. 420 and 560 must not clip or wrap.
        ProjectNewsUnreadStore.set(3, for: "SnapToolbar")
        let priorBarTheme = ThemeStore.verificationOverride
        for dark in [true, false] {
            ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: dark)
            for width in [1400.0, 760.0, 560.0, 420.0] {
                let name = "59e5-bar7-\(Int(width))-\(dark ? "dark" : "light")"
                trace(name)
                shot(name, into: dir, size: CGSize(width: width, height: 40)) {
                    ProjectTabBar(chat: CommandemChat(), project: "SnapToolbar", roadmapSubOverride: .news,
                                  tab: .constant(.roadmap))
                        .padding(.horizontal, 4)
                        .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
        ThemeStore.verificationOverride = priorBarTheme
        ProjectNewsUnreadStore.set(0, for: "SnapToolbar")
        // 59e6: the detail header arrangement (name, bar, a trailing control) with a
        // short and a very long project name. The name keeps its reserved minimum
        // and the bar goes to fewer labels before the name truncates hard.
        for (label, name) in [("short", "Commandem"), ("long", "example-lab-ps4-study-group-with-a-very-long-name")] {
            for width in [900.0, 700.0, 520.0] {
                trace("59e6-header-\(label)-\(Int(width))")
                shot("59e6-header-\(label)-\(Int(width))", into: dir, size: CGSize(width: width, height: 44)) {
                    HStack(spacing: Space.md) {
                        Text(name).font(.title2).bold().lineLimit(1).layoutPriority(1).projectTitleReserve(name)
                        ProjectTabBar(chat: CommandemChat(), project: "SnapToolbar", roadmapSubOverride: .missions,
                                      tab: .constant(.roadmap)).layoutPriority(2)
                        Spacer()
                        Image(systemName: "square.and.pencil").frame(width: 28)
                    }
                    .padding(.horizontal, Space.md)
                }
            }
        }
        for dark in [false, true] {
            ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: dark)
            let name = "59e4-toolbar-bridge-overview-\(dark ? "dark" : "light")"
            trace(name)
            shot(name, into: dir, size: CGSize(width: 900, height: 84)) {
                VStack(alignment: .leading, spacing: 0) {
                    ProjectTabBar(chat: CommandemChat(), tab: .constant(.overview))
                    ProjectNavStrip(selected: .tab(.overview), newsBadge: 0, select: { _ in })
                }
                .padding(Space.sm)
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
        ThemeStore.verificationOverride = priorBarTheme
        // Bridge's six entries are rendered at 760, 560, and 420 points.
        for (name, width, entry) in [("monitor-760", 760.0, ProjectNavStrip.Entry.tab(.log)),
                                      ("monitor-560", 560.0, .tab(.actions)),
                                      ("monitor-420", 420.0, .tab(.config)),
                                      ("plan-420", 420.0, .roadmap(.campaigns)),
                                      ("review-420", 420.0, .roadmap(.news)),
                                      ("code-420", 420.0, .tab(.diff))] {
            trace("59e3-nav-strip-\(name)")
            shot("59e3-nav-strip-\(name)", into: dir, size: CGSize(width: width, height: 36)) {
                ProjectNavStrip(selected: entry, newsBadge: 3, select: { _ in })
            }
        }
        // 59e4: the toolbar with the Code section button lit (Code is a direct
        // section button like Plan, Bridge and Review, no pull-down), over the
        // Code pane's own strip (Files | Search | Diff) so the pair reads as one.
        trace("59e4-toolbar-code-active")
        shot("59e4-toolbar-code-active", into: dir, size: CGSize(width: 1000, height: 84)) {
            VStack(alignment: .leading, spacing: 0) {
                ProjectTabBar(chat: CommandemChat(), tab: .constant(.files))
                ProjectNavStrip(selected: .tab(.files), newsBadge: 0, select: { _ in })
            }
            .padding(Space.sm)
        }
        // 59f-59i: TOOLBAR STYLE (owner decision 2026-10-15, after
        // docs/toolbar-style-mockups.html -- mirrored at
        // ~/Library/Application Support/commandem/orchestration/
        // toolbar-style-mockups.html -- "Glass capsule default, underline
        // as the compact option"). Both AppKit strips stacked together
        // (project toolbar + chat tab strip, matching the mockup's own
        // "toolbar row + chat tab row" composition), under Midnight (dark)
        // and Paper (light) -- the same two built-in palettes the mockup
        // itself renders -- in both styles. The glass cases exercise the
        // "chrome absent -> default glass" resolution path (no chrome on
        // the fixture theme); the underline cases exercise the per-user
        // PREF OVERRIDE (ThemePrefs.toolbarStyleKey), since neither
        // Midnight nor Paper defaults to underline (only Commandem Carbon
        // does -- internal/theme/builtins.go). Compare each PNG directly
        // against the mockup file.
        let toolbarStyleItems: [ChatTabStrip.Item] = [
            .init(id: 0, title: "\(ChatAgentPrefs.label("claude")) · main", agent: "claude", busy: false),
            .init(id: 1, title: "Codex · review", agent: "codex", busy: true),
            .init(id: 2, title: "Notes.md", agent: "", busy: false, filePath: "Notes.md"),
        ]
        func toolbarStyleFixtureTheme(dark: Bool) -> LoadedTheme {
            let bg = dark ? "#0b1020" : "#f7f5ef"
            let fg = dark ? "#dbe7ff" : "#272822"
            let accent = dark ? "#7c9cff" : "#356ae6"
            let ansi = dark
                ? ["#1a1d24", "#ff6b6b", "#63d48a", "#e7c75f", "#6ea8fe", "#d782ff", "#5ed3d3", "#d9dce3",
                   "#747985", "#ff8585", "#7bea9f", "#f5da78", "#8bb9ff", "#e49bff", "#7ce5e5", "#ffffff"]
                : ["#1f2430", "#b3261e", "#137333", "#7a5d00", "#185abc", "#7b1fa2", "#00796b", "#d6d9df",
                   "#5f6368", "#d93025", "#188038", "#9a7600", "#1967d2", "#8e24aa", "#00897b", "#ffffff"]
            return LoadedTheme(
                name: dark ? "Commandem Midnight" : "Commandem Paper",
                appearance: dark ? "dark" : "light", background: bg, foreground: fg,
                accent: accent, editorBackground: bg, editorForeground: fg,
                terminalBackground: bg, terminalForeground: fg, ansi: ansi,
                status: ThemeStatusColors(good: ansi[2], warn: ansi[3], bad: ansi[1], info: ansi[6]),
                syntax: SyntaxColors(comment: ansi[8], string: ansi[2], keyword: ansi[5],
                                     number: ansi[3], function: ansi[4], type: ansi[6],
                                     variable: fg, constant: ansi[3]),
                surfaces: ThemeSurfaces(base: bg,
                    surface: dark ? "#171d2d" : "#ebe9e3", elevated: dark ? "#242a3b" : "#dedcd6",
                    sidebar: dark ? "#111627" : "#f0eee8", inset: dark ? "#0a0f1c" : "#e3e1db"),
                chrome: nil)
        }
        let priorToolbarStyle = UserDefaults.standard.string(forKey: ThemePrefs.toolbarStyleKey)
        let priorToolbarTheme = ThemeStore.verificationOverride
        for (name, dark, forceUnderline) in [
            ("59f-toolbar-glass-dark", true, false),
            ("59g-toolbar-glass-light", false, false),
            ("59h-toolbar-underline-dark", true, true),
            ("59i-toolbar-underline-light", false, true),
        ] {
            trace(name)
            HarnessPrefs.store.set(forceUnderline ? "underline" : "", forKey: ThemePrefs.toolbarStyleKey)
            ThemeStore.verificationOverride = toolbarStyleFixtureTheme(dark: dark)
            shot(name, into: dir, size: CGSize(width: 1000, height: 190)) {
                VStack(alignment: .leading, spacing: Space.sm) {
                    ProjectTabBar(chat: CommandemChat(), tab: .constant(.chat))
                    ChatTabStrip(items: toolbarStyleItems, selected: 0,
                                 onSelect: { _ in }, onClose: { _ in }, onAdd: {})
                    Text("Synthetic toolbar fixture — no provider session")
                        .font(.caption).foregroundStyle(.secondary)
                        .padding(.horizontal, Space.sm)
                }
                .padding(Space.sm)
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                .themedForeground()
                .tint(Color(hex: dark ? "#7c9cff" : "#356ae6"))
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
        if let priorToolbarStyle {
            HarnessPrefs.store.set(priorToolbarStyle, forKey: ThemePrefs.toolbarStyleKey)
        } else {
            HarnessPrefs.store.removeObject(forKey: ThemePrefs.toolbarStyleKey)
        }
        ThemeStore.verificationOverride = priorToolbarTheme

        // 59j: the fit/compress/overflow fix (owner screenshot 2026-10-31)
        // -- the EXACT five-tab shape that ran off the edge: a long Claude
        // caption, two identically-titled "Codex Sol" tabs, a long local
        // model path, and a long Antigravity caption, at a width narrow
        // enough that even floor-width chips don't all fit. Expect: every
        // chip at (or above, for the selected one) its floor width, an
        // overflow chevron before the "+" button, and edge fades (the
        // first tab is selected/scrolled fully into view, so only the
        // trailing edge should fade here), and "+" fully visible, never
        // clipped.
        let overflowItems: [ChatTabStrip.Item] = [
            .init(id: 0, title: "\(ChatAgentPrefs.label("claude")) Opus 5.5", agent: "claude", busy: false),
            .init(id: 1, title: "Codex Sol", agent: "codex", busy: false),
            .init(id: 2, title: "Codex Sol", agent: "codex", busy: false),
            .init(id: 3, title: "Local qwen3-coder:30b", agent: "local", busy: false),
            .init(id: 4, title: "Antigravity Default", agent: "antigravity", busy: false),
        ]
        trace("59j-chat-tab-strip-overflow")
        shot("59j-chat-tab-strip-overflow", into: dir, size: CGSize(width: 420, height: 48)) {
            ChatTabStrip(items: overflowItems, selected: 0,
                         onSelect: { _ in }, onClose: { _ in }, onAdd: {})
        }
        trace("59k-chat-tab-strip-overflow-last-selected")
        shot("59k-chat-tab-strip-overflow-last-selected", into: dir, size: CGSize(width: 420, height: 48)) {
            ChatTabStrip(items: overflowItems, selected: 4,
                         onSelect: { _ in }, onClose: { _ in }, onAdd: {})
        }

        trace("58e-local-model-manager")
        shot("58e-local-model-manager", into: dir, size: CGSize(width: 920, height: 1050)) {
            AgentModelSettingsView(projects: ["Commandem", "Nimbus"], commandemPath: nil,
                                   initialAgent: "local")
        }

        // 62: the Import-projects review sheet (owner request 2026-10-12) --
        // the scan -> review -> select screen that replaced a blind `scan
        // --yes`. The preview: fixture seam renders the review phase
        // directly (no CLI shelled), mixing a selected new git repo, an
        // unselected new workspace folder, and a disabled already-registered
        // row so all three row states are visible in one shot.
        let importCandidates: [ScanCandidate] = [
            ScanCandidate(path: "/Users/demo/Code/widget-api", name: "widget-api", kind: "git",
                         alreadyRegistered: false,
                         detected: .init(checkCommand: "go test ./...", language: "go"),
                         defaultSelected: true, reason: "git repository"),
            ScanCandidate(path: "/Users/demo/Code/docs-site", name: "docs-site", kind: "workspace",
                         alreadyRegistered: false,
                         detected: .init(checkCommand: nil, language: "node"),
                         defaultSelected: false,
                         reason: "possible node project (no .git) -- review before adding"),
            ScanCandidate(path: "/Users/demo/Code/Commandem", name: "Commandem", kind: "git",
                         alreadyRegistered: true, detected: .init(checkCommand: "go test ./...", language: "go"),
                         defaultSelected: false, reason: "already registered"),
        ]
        trace("62-import-projects")
        shot("62-import-projects", into: dir, size: CGSize(width: 560, height: 540)) {
            ImportProjectsSheet(commandemPath: nil, model: m,
                                previewResponse: ScanDiscoveryResponse(
                                    schemaVersion: 1, root: "/Users/demo/Code",
                                    candidates: importCandidates))
        }
        if let (inspection, item) = ImportedArchiveBrowserFixture.document() {
            trace("63-imported-archive")
            shot("63-imported-archive", into: dir, size: CGSize(width: 760, height: 640)) {
                ImportedArchiveBrowserContent(root: .constant("/fixture/private-archive"),
                    operationID: .constant(item.operationID), inspection: inspection,
                    selectedIndex: 0, item: item, loading: false, error: nil, connected: true,
                    chooseRoot: {}, inspect: {}, read: {}, select: { _ in }, close: {})
            }
        }
        if let (inspection, item, search) = ImportedArchiveBrowserFixture.search() {
            trace("63-imported-archive-search")
            shot("63-imported-archive-search", into: dir, size: CGSize(width: 760, height: 640)) {
                ImportedArchiveBrowserContent(root: .constant("/fixture/private-archive"),
                    operationID: .constant(item.operationID), inspection: inspection,
                    selectedIndex: 0, item: item, loading: false, error: nil, connected: true,
                    chooseRoot: {}, inspect: {}, read: {}, select: { _ in }, close: {},
                    searchQuery: .constant("source-labelled"), searchResult: search, search: {}, clearSearch: {})
            }
        }
        // Value-only Cursor review fixture: original rule-first selection,
        // grouped proposal indices, explicit conflict and categorical losses.
        // No review model, source read, process, account or provider is created.
        if let reviewed = cursorImportReviewSnapshotFixture() {
            trace("64-cursor-preview-review")
            shot("64-cursor-preview-review", into: dir, size: CGSize(width: 820, height: 720)) {
                CursorImportReviewContent(selection: reviewed.capturedSelection, reviewedPreview: reviewed,
                    loading: false, error: nil, connected: true, change: { _ in }, acknowledge: { _ in },
                    chooseSourceRoot: {}, chooseArchiveRoot: {}, chooseFiles: {}, preview: {}, close: {})
            }
        }
        // 65: the Swarms workspace (Mission m-7aaf3a41, S13) -- the Fleet
        // area's Swarms tab, swarm list as one document (name/status/
        // verdict/counts/age) alongside the selected swarm's read-only
        // detail. Fixture rows mirror REAL `swarm ls --json` output shapes
        // (captured from a seeded internal/swarm record via the CLI, not
        // hand-guessed), covering a still-running swarm, a finished
        // mixed-verdict one, and an abandoned one -- never shells the real
        // CLI (previewRows/previewNodes bypass the .task poll entirely).
        let swarmFixtureRows: [SwarmsModel.ListRow] = {
            let decoder = JSONDecoder()
            let json = """
            [
              {"id":"sw-1-aaaaaaaaaaaa","name":"dep-audit-payments","origin":"conduct","status":"running","verdict":"incomplete","worker_counts":{"by_state":{"launched":2,"pending":1,"removed":0},"by_phase":{"executing":2},"passed":0,"failed":0,"killed":0,"pending":1,"removed":0,"ungraded":0,"unverified":0,"cost_usd":0,"cost_label":"estimate","turns":0,"in_tokens":0,"out_tokens":0,"duration_s":0},"created_at":"2026-10-21T08:37:56Z","goal":"Audit dependencies across the payments group and fix one high finding each"},
              {"id":"sw-2-bbbbbbbbbbbb","name":"security-header-broadcast","origin":"broadcast","status":"finished","verdict":"partial","worker_counts":{"by_state":{"launched":3,"pending":0,"removed":1},"by_phase":{"done":2,"killed":1},"passed":1,"failed":1,"killed":1,"pending":0,"removed":1,"ungraded":0,"unverified":0,"cost_usd":2.17,"cost_label":"estimate","turns":11,"in_tokens":18000,"out_tokens":4200,"duration_s":295},"created_at":"2026-10-21T05:57:56Z","ended_at":"2026-10-21T06:57:56Z","goal":"Add a security header to every project in the oss-launch group"},
              {"id":"sw-3-cccccccccccc","name":"dep-audit-run","origin":"template","status":"abandoned","verdict":"fail","worker_counts":{"by_state":{"launched":0,"pending":1,"removed":0},"by_phase":{},"passed":0,"failed":0,"killed":0,"pending":1,"removed":0,"ungraded":0,"unverified":0,"cost_usd":0,"cost_label":"estimate","turns":0,"in_tokens":0,"out_tokens":0,"duration_s":0},"created_at":"2026-10-21T02:57:56Z","goal":"Run the dep-audit template against the oss-launch group"}
            ]
            """
            return (try? decoder.decode([SwarmsModel.ListRow].self, from: Data(json.utf8))) ?? []
        }()
        let swarmFixtureRecord: SwarmsModel.Record? = {
            let json = """
            {"id":"sw-2-bbbbbbbbbbbb","name":"security-header-broadcast","origin":"broadcast","goal":"Add a security header to every project in the oss-launch group","status":"finished","verdict":"partial","caps":{"max_turns":25,"max_budget_usd":5,"fanout":3},"workers":[{"id":"w1","project":"Commandem","surface":"local","role":"worker","agent":"claude","model":"sonnet","effort":"medium","task":"Add Content-Security-Policy header to the web server","verify":"go test ./...","state":"launched","run_id":"r-b1","branch":"agent/swarm-b-w1","added_at":"2026-10-21T05:57:56Z"}],"created_at":"2026-10-21T05:57:56Z","ended_at":"2026-10-21T06:57:56Z","live_workers":[]}
            """
            return try? JSONDecoder().decode(SwarmsModel.Record.self, from: Data(json.utf8))
        }()
        let swarmFixtureReport: SwarmsModel.Report? = {
            let json = """
            {"id":"sw-2-bbbbbbbbbbbb","name":"security-header-broadcast","origin":"broadcast","goal":"Add a security header to every project in the oss-launch group","status":"finished","verdict":"partial","created_at":"2026-10-21T05:57:56Z","ended_at":"2026-10-21T06:57:56Z","wall_time_s":3600,"notes":[],"totals":{"by_state":{"launched":3,"pending":0,"removed":1},"by_phase":{"done":2,"killed":1},"passed":1,"failed":1,"killed":1,"pending":0,"removed":1,"ungraded":0,"unverified":0,"cost_usd":2.17,"cost_label":"estimate","turns":11,"in_tokens":18000,"out_tokens":4200,"duration_s":295},"workers":[{"id":"w1","project":"Commandem","surface":"local","role":"worker","agent":"claude","model":"sonnet","effort":"medium","task":"Add Content-Security-Policy header to the web server","verify":"go test ./...","state":"launched","run_id":"r-b1","branch":"agent/swarm-b-w1","added_at":"2026-10-21T05:57:56Z","phase":"done","reason":"verified","cost_usd":1.42,"turns":6,"duration_s":180,"in_tokens":12000,"out_tokens":3000,"graded":"pass","diff_stat":"+12 -3","finished_at":"2026-10-21T06:57:56Z","passed":true,"ungraded":false,"unverified":false},{"id":"w2","project":"Nimbus","surface":"local","role":"worker","agent":"gemini","model":"gemini-2.5-pro","effort":"medium","task":"Add Content-Security-Policy header to the web server","verify":"npm test","state":"launched","run_id":"r-b2","branch":"agent/swarm-b-w2","added_at":"2026-10-21T05:57:56Z","phase":"done","reason":"","cost_usd":0.65,"turns":4,"duration_s":95,"in_tokens":6000,"out_tokens":1200,"graded":"fail","grade_detail":"npm test failed: 2 tests","diff_stat":"+4 -1","finished_at":"2026-10-21T06:57:56Z","passed":false,"ungraded":false,"unverified":false},{"id":"w3","project":"beacon","surface":"local","role":"worker","agent":"claude","model":"haiku","effort":"low","task":"Add Content-Security-Policy header to the web server","state":"launched","run_id":"r-b3","added_at":"2026-10-21T05:57:56Z","phase":"killed","reason":"killed","cost_usd":0.10,"turns":1,"duration_s":20,"finished_at":"2026-10-21T07:47:56Z","passed":false,"ungraded":false,"unverified":false}],"items":["w2: gate needs review (grade fail, verify failures 0)"],"events":[]}
            """
            return try? JSONDecoder().decode(SwarmsModel.Report.self, from: Data(json.utf8))
        }()
        trace("65-fleet-swarms")
        shot("65-fleet-swarms", into: dir, size: CGSize(width: 980, height: 620)) {
            FleetAreaView(model: m, previewRows: swarmFixtureRows, previewNodes: [],
                         previewTab: .swarms, previewSelectedID: "sw-2-bbbbbbbbbbbb",
                         previewRecord: swarmFixtureRecord, previewReport: swarmFixtureReport)
        }
        trace("65b-fleet-overview")
        shot("65b-fleet-overview", into: dir, size: CGSize(width: 980, height: 620)) {
            FleetAreaView(model: m, previewRows: swarmFixtureRows, previewNodes: [
                FleetAreaNode(name: "studio", kind: nil, reachable: true, runs: 2, error: nil),
                FleetAreaNode(name: "api-fleet", kind: "managed-agents", reachable: false, runs: 0, error: "token expired"),
            ], previewActiveSwarms: [
                FleetAreaActiveSwarm(surface: "local", swarm_id: "sw-1-aaaaaaaaaaaa", name: "dep-audit-payments", workers: 2),
            ])
        }
        // Coordinator review (2026-10-21): the LIVE cacheDisplay capture of a
        // real "outpost-rehearsal" node in the unauthorized state showed an
        // almost-blank pane (red dot + the error text far right, no node
        // name or any other row text). Reproducing the EXACT same fixture
        // off-screen, forced to BOTH color schemes, is the discriminator:
        // if this renders fully correct here (as it does -- verified by
        // eye), the live blank pane is a capture-method artifact (cacheDisplay
        // on a brand-new top-level NSWindow, not a layout/color bug in the
        // view itself -- the same documented class as the NavigationSplit
        // sidebar's blank cacheDisplay capture), NOT a real app bug. Kept as
        // a permanent regression guard either way: if a future change DOES
        // introduce a real light/dark color bug here, one of these two cases
        // will show it.
        let unauthorizedNode = [FleetAreaNode(name: "outpost-rehearsal", kind: nil,
            base_url: "https://outpost.tailnet.test:7375", reachable: false, runs: 0,
            error: "unauthorized (check the node token)")]
        trace("65c-fleet-overview-unauthorized-dark")
        shot("65c-fleet-overview-unauthorized-dark", into: dir, size: CGSize(width: 980, height: 620)) {
            FleetAreaView(model: m, previewRows: [], previewNodes: unauthorizedNode)
                .preferredColorScheme(.dark)
        }
        trace("65e-fleet-overview-unauthorized-light")
        shot("65e-fleet-overview-unauthorized-light", into: dir, size: CGSize(width: 980, height: 620)) {
            FleetAreaView(model: m, previewRows: [], previewNodes: unauthorizedNode)
                .preferredColorScheme(.light)
        }
        // The Swarms tab's REAL empty state (no swarms registered -- the
        // common case for most installs): must explain what a swarm IS, not
        // just "none found" (coordinator review).
        trace("65f-fleet-swarms-empty")
        shot("65f-fleet-swarms-empty", into: dir, size: CGSize(width: 980, height: 620)) {
            FleetAreaView(model: m, previewRows: [], previewNodes: [], previewTab: .swarms)
        }
        // 66-68: S14's live page (the control bar + per-worker link runs
        // the detail pane became). Three swarm states per the task ask --
        // running, finished, and killed -- since each exercises a DIFFERENT
        // branch of SwarmLiveDoc's gating: a running swarm's live workers
        // offer Steer/Budget/Kill; #65 above (reused, not duplicated) is
        // already the finished case and already proves no live control
        // shows once every worker's run phase is terminal; a stopped swarm
        // with a killed worker proves the same holds after an explicit
        // `swarm stop`, not only a natural finish.
        let swarmLiveRunningRecord: SwarmsModel.Record? = {
            let json = """
            {"id":"sw-1-aaaaaaaaaaaa","name":"dep-audit-payments","origin":"conduct","goal":"Audit dependencies across the payments group and fix one high finding each","status":"running","caps":{"max_turns":30,"max_budget_usd":8,"fanout":4},"workers":[{"id":"w1","project":"Nimbus","surface":"local","role":"worker","agent":"claude","model":"sonnet","effort":"medium","task":"Audit go.mod/go.sum for known CVEs and patch the highest severity one","state":"launched","run_id":"r-a1","added_at":"2026-10-21T08:37:56Z"},{"id":"w2","project":"pool-lint","surface":"local","role":"worker","agent":"codex","model":"gpt-5","effort":"high","task":"Audit Cargo.toml for known CVEs and patch the highest severity one","state":"launched","run_id":"r-a2","added_at":"2026-10-21T08:37:56Z"},{"id":"w3","project":"samplemodel-repro","surface":"local","task":"Audit requirements.txt for known CVEs","state":"pending","added_at":"2026-10-21T08:37:56Z"}],"created_at":"2026-10-21T08:37:56Z","live_workers":[{"id":"w1","project":"Nimbus","surface":"local","role":"worker","agent":"claude","model":"sonnet","effort":"medium","task":"Audit go.mod/go.sum for known CVEs and patch the highest severity one","state":"launched","run_id":"r-a1","added_at":"2026-10-21T08:37:56Z","phase":"executing","passed":false},{"id":"w2","project":"pool-lint","surface":"local","role":"worker","agent":"codex","model":"gpt-5","effort":"high","task":"Audit Cargo.toml for known CVEs and patch the highest severity one","state":"launched","run_id":"r-a2","added_at":"2026-10-21T08:37:56Z","phase":"planning","passed":false},{"id":"w3","project":"samplemodel-repro","surface":"local","task":"Audit requirements.txt for known CVEs","state":"pending","added_at":"2026-10-21T08:37:56Z","passed":false}]}
            """
            return try? JSONDecoder().decode(SwarmsModel.Record.self, from: Data(json.utf8))
        }()
        trace("66-fleet-swarms-live-running")
        shot("66-fleet-swarms-live-running", into: dir, size: CGSize(width: 980, height: 620)) {
            FleetAreaView(model: m, previewRows: swarmFixtureRows, previewNodes: [],
                         previewTab: .swarms, previewSelectedID: "sw-1-aaaaaaaaaaaa",
                         previewRecord: swarmLiveRunningRecord, previewReport: nil)
        }
        trace("67-fleet-swarms-live-finished")
        shot("67-fleet-swarms-live-finished", into: dir, size: CGSize(width: 980, height: 620)) {
            // Reuses #65's own sw-2 fixture (finished, mixed verdict) -- the
            // live page IS the detail pane now, so this proves the SAME
            // control-bar/document assembly for a terminal swarm rather
            // than hand-building a second fixture for it.
            FleetAreaView(model: m, previewRows: swarmFixtureRows, previewNodes: [],
                         previewTab: .swarms, previewSelectedID: "sw-2-bbbbbbbbbbbb",
                         previewRecord: swarmFixtureRecord, previewReport: swarmFixtureReport)
        }
        let swarmLiveKilledReport: SwarmsModel.Report? = {
            let json = """
            {"id":"sw-4-dddddddddddd","name":"recipe-broadcast-stopped","origin":"recipe","goal":"Add a README badge across the oss-launch group","status":"stopped","verdict":"partial","created_at":"2026-10-21T04:00:00Z","ended_at":"2026-10-21T04:05:00Z","stop_requested":"2026-10-21T04:05:00Z","totals":{"passed":0,"failed":0,"killed":2,"unverified":0,"pending":0,"removed":1,"ungraded":0,"cost_usd":0.22,"cost_label":"estimate","turns":2,"in_tokens":900,"out_tokens":210,"duration_s":40},"workers":[{"id":"w1","project":"Commandem","surface":"local","task":"Add a README badge","state":"launched","run_id":"r-d1","added_at":"2026-10-21T04:00:00Z","phase":"killed","reason":"killed via commandem swarm stop","cost_usd":0.12,"turns":1,"duration_s":20,"finished_at":"2026-10-21T04:05:00Z","passed":false},{"id":"w2","project":"Nimbus","surface":"local","task":"Add a README badge","state":"launched","run_id":"r-d2","added_at":"2026-10-21T04:00:00Z","phase":"killed","reason":"killed via commandem swarm stop","cost_usd":0.10,"turns":1,"duration_s":20,"finished_at":"2026-10-21T04:05:00Z","passed":false},{"id":"w3","project":"pool-lint","surface":"local","task":"Add a README badge","state":"removed","added_at":"2026-10-21T04:00:00Z","passed":false}],"items":["swarm stopped before w3 could start"],"events":[]}
            """
            return try? JSONDecoder().decode(SwarmsModel.Report.self, from: Data(json.utf8))
        }()
        let swarmLiveKilledRows: [SwarmsModel.ListRow] = {
            let json = """
            [{"id":"sw-4-dddddddddddd","name":"recipe-broadcast-stopped","origin":"recipe","status":"stopped","verdict":"partial","worker_counts":{"passed":0,"failed":0,"killed":2,"pending":0,"removed":1,"ungraded":0,"unverified":0,"cost_usd":0.22,"cost_label":"estimate","turns":2,"in_tokens":900,"out_tokens":210,"duration_s":40},"created_at":"2026-10-21T04:00:00Z","ended_at":"2026-10-21T04:05:00Z","goal":"Add a README badge across the oss-launch group"}]
            """
            return (try? JSONDecoder().decode([SwarmsModel.ListRow].self, from: Data(json.utf8))) ?? []
        }()
        trace("68-fleet-swarms-live-killed")
        shot("68-fleet-swarms-live-killed", into: dir, size: CGSize(width: 980, height: 620)) {
            FleetAreaView(model: m, previewRows: swarmLiveKilledRows, previewNodes: [],
                         previewTab: .swarms, previewSelectedID: "sw-4-dddddddddddd",
                         previewRecord: nil, previewReport: swarmLiveKilledReport)
        }

        // Opt-in Codex paged chat history (COMMANDEM_CHAT_HISTORY_DISPLAY=
        // pages-v1): rendered through the real ChatMessageRow dispatch --
        // role == "history_activity" routes to ChatHistoricalActivityRow (a
        // folded tool_call excerpt with its "partial history", reported-error,
        // and truncated-preview disclosures), alongside a plain historical
        // message row for contrast. No chat proxy or source read involved.
        // Updated 2026-10-29 (wall-of-noise fix): the tool_call body is now
        // the one-line "Ran: ..." summary + an expand affordance, never the
        // raw 40-line dump this fixture used to show unfolded.
        trace("69-chat-history-activity-row")
        shot("69-chat-history-activity-row", into: dir, size: CGSize(width: 520, height: 340)) {
            let noop = ChatRowActions(
                copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                copyToComposer: { _ in }, resend: { _ in }, retry: {},
                toggleTool: { _ in }, openFile: { _ in })
            let toolCall: CommandemChat.ChatMessage = {
                var m = CommandemChat.ChatMessage(role: "history_activity",
                    text: String(repeating: "synthetic command output line\n", count: 40))
                m.sourceID = "source-call-1"; m.recordRevision = "revision-1"
                m.historical = true; m.historyPartial = true
                m.historyActivityKind = "tool_call"
                m.toolName = "shell"; m.toolInput = m.text
                m.historyReportedError = true
                m.messageBodyTruncated = true
                return m
            }()
            let plainMessage: CommandemChat.ChatMessage = {
                var m = CommandemChat.ChatMessage(role: "assistant", text: "Here is the earlier saved answer.")
                m.sourceID = "source-message-1"; m.recordRevision = "revision-2"
                m.historical = true
                return m
            }()
            return VStack(alignment: .leading, spacing: 12) {
                ForEach([toolCall, plainMessage]) { msg in
                    ChatMessageRow(message: msg, bubbleColorName: "Blue",
                                   fontDesignName: "System", fontSizeName: "100",
                                   busy: false, toolExpanded: false, userIndex: nil,
                                   actions: noop)
                        .equatable()
                }
            }
            .padding(Space.md)
        }

        // 70: a REALISTIC mixed Codex history, rendered through the actual
        // SETTLED-DOCUMENT path (TranscriptDocView / TranscriptDoc.build) --
        // the real render path for a resumed Codex session's paged history
        // viewport, not the standalone-row fixture above. Reproduces the
        // owner's 2026-10-29 report shape: several empty "encrypted_content
        // only" reasoning steps, a tool call with a huge exec heredoc, a
        // sub-agent send_message call carrying a Fernet-encrypted payload,
        // a raw-JSON tool output, and two real assistant turns -- which used
        // to be buried behind dozens of "This source record contains no
        // display text." lines. Eyeball this PNG: the two real replies must
        // read clearly, the token must never appear, and the reasoning
        // steps must collapse to one quiet line.
        trace("70-chat-history-mixed-realistic")
        shot("70-chat-history-mixed-realistic", into: dir, size: CGSize(width: 620, height: 820)) {
            func emptyThinking(_ id: String) -> CommandemChat.ChatMessage {
                var m = CommandemChat.ChatMessage(role: "history_activity", text: "", historical: true)
                m.historyActivityKind = "thinking"; m.historyPartial = true
                m.sourceID = id; m.recordRevision = "r1"
                return m
            }
            func activity(_ id: String, kind: String, toolName: String = "",
                         toolInput: String = "", text: String = "") -> CommandemChat.ChatMessage {
                var m = CommandemChat.ChatMessage(role: "history_activity", text: text, historical: true)
                m.historyActivityKind = kind; m.historyPartial = true
                m.toolName = toolName; m.toolInput = toolInput
                m.sourceID = id; m.recordRevision = "r1"
                return m
            }
            func plain(_ id: String, role: String, _ text: String) -> CommandemChat.ChatMessage {
                var m = CommandemChat.ChatMessage(role: role, text: text, historical: true)
                m.sourceID = id; m.recordRevision = "r1"
                return m
            }
            let token = "gAAAAABq42Nh" + String(repeating: "Q", count: 120)
            let heredoc = "text(await tools.exec_command({cmd:\"python3 - <<'EOF'\n"
                + String(repeating: "print('line')\n", count: 200) + "EOF\"}))"
            let messages: [CommandemChat.ChatMessage] = [
                plain("m1", role: "user", "please reconcile the queue and report back"),
                emptyThinking("t1"), emptyThinking("t2"), emptyThinking("t3"),
                activity("c1", kind: "tool_call", toolName: "exec", toolInput: heredoc),
                activity("o1", kind: "tool_output",
                    text: #"{"chunk_id":1,"exit_code":0,"output":"done\nmore"}"#),
                emptyThinking("t4"),
                activity("c2", kind: "tool_call", toolName: "send_message",
                    toolInput: #"{"target":"queue_reconcile","message":"\#(token)"}"#),
                activity("o2", kind: "tool_output", text: #"{"chunk_id":2,"output":"ack"}"#),
                plain("m2", role: "assistant", "Reconciled the queue; 12 stale entries were removed."),
                plain("m3", role: "user", "thanks, anything else to flag?"),
                plain("m4", role: "assistant", "No, everything else checked out clean."),
            ]
            return ScrollView {
                TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                                  newMarker: nil)
                    .padding(Space.md)
            }
        }

        // 71: owner report 2026-10-30/31's SECOND shape (follow-up to #70's
        // fix) -- a condensed tool run, THEN six consecutive READABLE
        // thinking rows ("Thinking (partial history) / **...**"), one per
        // row with literal unstripped markdown asterisks, THEN a real
        // assistant answer, THEN two more thinking rows. Before this fix,
        // every one of the eight thinking rows printed its own header +
        // raw "**bold**" text; #70's reasoning fold only ever covered the
        // EMPTY (encrypted-only) case. Eyeball this PNG: the six-row run
        // condenses to one "6 reasoning steps" line, the trailing two also
        // fold as their own group (a new run starts after the real
        // assistant turn breaks it), the tool run still reads "2 steps",
        // the real assistant answer stays visible, and NO literal "**"
        // survives anywhere.
        trace("71-chat-history-readable-thinking-run")
        shot("71-chat-history-readable-thinking-run", into: dir, size: CGSize(width: 620, height: 820)) {
            func activity(_ id: String, kind: String, toolName: String = "",
                         toolInput: String = "", text: String = "") -> CommandemChat.ChatMessage {
                var m = CommandemChat.ChatMessage(role: "history_activity", text: text, historical: true)
                m.historyActivityKind = kind; m.historyPartial = true
                m.toolName = toolName; m.toolInput = toolInput
                m.sourceID = id; m.recordRevision = "r1"
                return m
            }
            func plain(_ id: String, role: String, _ text: String) -> CommandemChat.ChatMessage {
                var m = CommandemChat.ChatMessage(role: role, text: text, historical: true)
                m.sourceID = id; m.recordRevision = "r1"
                return m
            }
            func thinking(_ id: String, _ topic: String) -> CommandemChat.ChatMessage {
                activity(id, kind: "thinking", text: "**\(topic)**")
            }
            let messages: [CommandemChat.ChatMessage] = [
                plain("m1", role: "user", "deploy the latest build and verify it"),
                activity("c1", kind: "tool_call", toolName: "exec", toolInput: "ssh deploy-host 'systemctl restart app'"),
                activity("o1", kind: "tool_output", text: #"{"exit_code":0,"output":"restarted"}"#),
                activity("c2", kind: "tool_call", toolName: "wait", toolInput: "health check"),
                activity("o2", kind: "tool_output", text: #"{"exit_code":0,"output":"healthy"}"#),
                thinking("t1", "Checking source documentation"),
                thinking("t2", "Checking SSH alias configuration"),
                thinking("t3", "Reviewing the deploy script"),
                thinking("t4", "Confirming the target host"),
                thinking("t5", "Validating the rollback plan"),
                thinking("t6", "Drafting the final summary"),
                plain("m2", role: "assistant", "Deployed successfully; rollback plan is in place."),
                thinking("t7", "Double-checking nothing else needs attention"),
                thinking("t8", "Confirming the ticket can be closed"),
                plain("m3", role: "user", "thanks, close it out"),
                plain("m4", role: "assistant", "Closed. Nothing else to flag."),
            ]
            return ScrollView {
                TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                                  newMarker: nil)
                    .padding(Space.md)
            }
        }
        trace("72-chat-history-real-sequence-collapsed")
        shot("72-chat-history-real-sequence-collapsed", into: dir, size: CGSize(width: 620, height: 820)) {
            let messages = realSequenceSnapshotMessages()
            return ScrollView {
                TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                                  newMarker: nil, expandedRuns: [])
                    .padding(Space.md)
            }
        }
        trace("73-chat-history-real-sequence-expanded")
        shot("73-chat-history-real-sequence-expanded", into: dir, size: CGSize(width: 620, height: 1160)) {
            let messages = realSequenceSnapshotMessages()
            return ScrollView {
                TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                                  newMarker: nil, expandedRuns: [messages[4].id])
                    .padding(Space.md)
            }
        }
        // 74-79: Bridge and Review documents (build order 18, slice B2). Fixture
        // data only; no entry point exists yet, so these render the real
        // BridgePlan/BridgeDoc/ReviewDoc output in the preview host. 77 is the
        // stale-CLI case the plan calls non-optional: it must show the update
        // sentence and no health sections, never an all-quiet picture.
        let bridgeNow = BridgeFixtures.now
        func bridgeShot(_ name: String, _ input: BridgeInput, height: CGFloat = 640) {
            trace(name)
            let doc = BridgeDoc.build(plan: BridgePlan.plan(input: input, scope: .all), now: bridgeNow, width: 700)
            shot(name, into: dir, size: CGSize(width: 720, height: height)) { BridgeDocPreview(text: doc.text) }
        }
        bridgeShot("74-bridge-idle", BridgeFixtures.idle, height: 320)
        bridgeShot("75-bridge-busy", BridgeFixtures.busy)
        bridgeShot("76-bridge-trouble", BridgeFixtures.trouble, height: 900)
        bridgeShot("77-bridge-stale-cli", BridgeFixtures.staleCLI)
        trace("78-review")
        let reviewDoc = ReviewDoc.build(sections: ReviewPlan.plan(input: BridgeFixtures.review, scope: .all, now: bridgeNow), now: bridgeNow)
        shot("78-review", into: dir, size: CGSize(width: 720, height: 560)) { BridgeDocPreview(text: reviewDoc.text) }
        trace("79-review-empty")
        let reviewEmptyDoc = ReviewDoc.build(sections: ReviewPlan.plan(input: BridgeFixtures.reviewEmpty, scope: .all, now: bridgeNow),
                                             now: bridgeNow, lastDecided: "Commandem, merged yesterday")
        shot("79-review-empty", into: dir, size: CGSize(width: 720, height: 200)) { BridgeDocPreview(text: reviewEmptyDoc.text) }
        renderChecksGateTiles(into: dir)
        renderBridgeSquadronSamples(into: dir)
        renderDashboardSamples(into: dir)
        renderReviewDiffSamples(into: dir)
        #if DEBUG
        CoordinationTileFixture.render(into: dir)
        #endif
        renderAdmiralSamples(into: dir)
        renderMorningBriefSamples(into: dir)
        renderBridgeStaffSamples(into: dir)
        renderSquadronLaunchSamples(into: dir)
        renderSquadronMemberMessagesSamples(into: dir)
        renderBotsSamples(into: dir)
        renderChatTabSearchSamples(into: dir)
        // 85-88: the HOSTED panes (entry-point slice): the real BridgePaneView and
        // ReviewPaneView inside the work-pane chrome, fed prepared inputs through
        // their preview seam, so the header, the one document and the pane
        // chrome are what the window shows.
        let hostModel = CommandemModel()
        func hostedBridge(_ name: String, _ input: BridgeInput, height: CGFloat = 640) {
            trace(name)
            shot(name, into: dir, size: CGSize(width: 760, height: height)) {
                SuperPaneChrome(title: WorkPane.bridge.title, icon: WorkPane.bridge.icon, host: WorkPaneHost(), contentKey: name) {
                    BridgePaneView(model: hostModel, paneHost: WorkPaneHost(), previewInput: input, previewNow: BridgeFixtures.now)
                }
            }
        }
        hostedBridge("85-bridge-hosted-busy", BridgeFixtures.busy)
        hostedBridge("86-bridge-hosted-idle", BridgeFixtures.idle, height: 360)
        let firstRunCases: [(String, FirstRunAgentSetupCard.Phase)] = [
            ("fresh", .fresh), ("waiting-for-cli", .fresh), ("installing", .installing("Codex")),
            ("failed", .failed("Codex", "npm reported EACCES. Check access to ~/.local.")),
            ("awaiting-sign-in", .awaitingSignIn("Codex")), ("verified", .complete),
            ("needs-node", .prerequisite("npm")),
        ]
        let mixedStates: [FirstRunAgentSetupCard.RowState] = [
            .init(label: "Claude", kind: .installed), .init(label: "Codex", kind: .failed),
            .init(label: "Antigravity", kind: .waiting), .init(label: "Gemini", kind: .skipped),
        ]
        for (name, phase) in firstRunCases {
            shot("86a-first-run-\(name)", into: dir, size: CGSize(width: 540, height: phase == .fresh ? 340 : 300)) {
                OverviewAppearanceBoundary(appearanceOverride: nil) {
                    FirstRunAgentSetupCard(commandemPath: nil, previewPhase: phase,
                                           previewRowStates: phase == .fresh ? [] : mixedStates,
                                           previewWaitingForPath: name == "waiting-for-cli", addProject: {})
                        .padding(Space.md)
                }
            }
        }
        // First run offers "Install command-line tool" (recommended) when the
        // app carries a CLI; an installed, current CLI hides the row (control).
        for (name, cli) in [("cli-offered", CLIInstallState(state: "not_installed")),
                            ("cli-installed", CLIInstallState(state: "installed", path: "/Users/me/.local/bin/commandem"))] {
            shot("86a-first-run-\(name)", into: dir, size: CGSize(width: 540, height: 400)) {
                OverviewAppearanceBoundary(appearanceOverride: nil) {
                    FirstRunAgentSetupCard(commandemPath: nil, previewPhase: .fresh, previewCLI: cli, addProject: {})
                        .padding(Space.md)
                }
            }
        }
        // The empty first window names the next step (2026-12-07); a populated
        // registry keeps the ordinary placeholder (control).
        for (name, firstRun) in [("empty", true), ("with-projects", false)] {
            for (scheme, dark) in [("dark", true), ("light", false)] {
                shot("86b-first-run-window-\(name)-\(scheme)", into: dir, size: CGSize(width: 520, height: 300)) {
                    NoProjectPlaceholder(firstRun: firstRun, addProject: {}, openBridge: {})
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
        trace("87-review-hosted")
        shot("87-review-hosted", into: dir, size: CGSize(width: 760, height: 620)) {
            SuperPaneChrome(title: WorkPane.review.title, icon: WorkPane.review.icon, host: WorkPaneHost(), contentKey: "review") {
                ReviewPaneView(model: hostModel, paneHost: WorkPaneHost(), previewInput: BridgeFixtures.review,
                               previewDiff: .ready(ReviewDiffSnapshotCatalog.diff))
            }
        }
        trace("88-review-hosted-empty")
        shot("88-review-hosted-empty", into: dir, size: CGSize(width: 760, height: 260)) {
            SuperPaneChrome(title: WorkPane.review.title, icon: WorkPane.review.icon, host: WorkPaneHost(), contentKey: "review-empty") {
                ReviewPaneView(model: hostModel, paneHost: WorkPaneHost(), previewInput: BridgeFixtures.reviewEmpty)
            }
        }
        trace("88b-review-hosted-filter-empty")
        shot("88b-review-hosted-filter-empty", into: dir, size: CGSize(width: 760, height: 260)) {
            SuperPaneChrome(title: WorkPane.review.title, icon: WorkPane.review.icon, host: WorkPaneHost(), contentKey: "review-filter-empty") {
                ReviewPaneView(model: hostModel, paneHost: WorkPaneHost(), previewInput: BridgeFixtures.reviewEmpty,
                               previewFilter: .failed)
            }
        }
    }

    private static func realSequenceSnapshotMessages() -> [CommandemChat.ChatMessage] {
        let wireJSON = #"""
    [{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-00","record_revision":"shape-revision-00","history_partial":true,"history_activity_kind":"thinking","text":"**Surrogate thought 01 part 01**"},{"event":"message","role":"assistant","text":"Surrogate assistant boundary 01","historical":true,"source_id":"shape-source-01","record_revision":"shape-revision-01"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-02","record_revision":"shape-revision-02","history_partial":true,"history_activity_kind":"tool_call","tool":"exec","tool_id":"shape-call-00","tool_input":"synthetic command"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-03","record_revision":"shape-revision-03","history_partial":true,"history_activity_kind":"tool_output","tool_id":"shape-call-00","text":"synthetic output"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-04","record_revision":"shape-revision-04","history_partial":true,"history_activity_kind":"thinking","text":"**Surrogate thought 02 part 01**"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-05","record_revision":"shape-revision-05","history_partial":true,"history_activity_kind":"tool_call","tool":"exec","tool_id":"shape-call-01","tool_input":"synthetic command"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-06","record_revision":"shape-revision-06","history_partial":true,"history_activity_kind":"tool_output","tool_id":"shape-call-01","text":"synthetic output"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-07","record_revision":"shape-revision-07","history_partial":true,"history_activity_kind":"thinking","text":"**Surrogate thought 03 part 01**"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-08","record_revision":"shape-revision-08","history_partial":true,"history_activity_kind":"tool_call","tool":"exec","tool_id":"shape-call-02","tool_input":"synthetic command"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-09","record_revision":"shape-revision-09","history_partial":true,"history_activity_kind":"tool_output","tool_id":"shape-call-02","text":"synthetic output"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-11","record_revision":"shape-revision-11","history_partial":true,"history_activity_kind":"thinking","text":"**Surrogate thought 04 part 01**\n**Surrogate thought 04 part 02**"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-12","record_revision":"shape-revision-12","history_partial":true,"history_activity_kind":"tool_call","tool":"exec","tool_id":"shape-call-03","tool_input":"synthetic command"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-13","record_revision":"shape-revision-13","history_partial":true,"history_activity_kind":"tool_output","tool_id":"shape-call-03","text":"synthetic output"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-14","record_revision":"shape-revision-14","history_partial":true,"history_activity_kind":"thinking","text":"**Surrogate thought 05 part 01**"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-15","record_revision":"shape-revision-15","history_partial":true,"history_activity_kind":"tool_call","tool":"exec","tool_id":"shape-call-04","tool_input":"synthetic command"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-16","record_revision":"shape-revision-16","history_partial":true,"history_activity_kind":"tool_output","tool_id":"shape-call-04","text":"synthetic output"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-17","record_revision":"shape-revision-17","history_partial":true,"history_activity_kind":"thinking","text":"**Surrogate thought 06 part 01**"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-18","record_revision":"shape-revision-18","history_partial":true,"history_activity_kind":"tool_call","tool":"exec","tool_id":"shape-call-05","tool_input":"synthetic command"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-19","record_revision":"shape-revision-19","history_partial":true,"history_activity_kind":"tool_output","tool_id":"shape-call-05","text":"synthetic output"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-20","record_revision":"shape-revision-20","history_partial":true,"history_activity_kind":"thinking","text":"**Surrogate thought 07 part 01**\n**Surrogate thought 07 part 02**"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-21","record_revision":"shape-revision-21","history_partial":true,"history_activity_kind":"tool_call","tool":"exec","tool_id":"shape-call-06","tool_input":"synthetic command"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-22","record_revision":"shape-revision-22","history_partial":true,"history_activity_kind":"tool_output","tool_id":"shape-call-06","text":"synthetic output"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-23","record_revision":"shape-revision-23","history_partial":true,"history_activity_kind":"thinking","text":""},{"event":"message","role":"assistant","text":"Surrogate assistant boundary 24","historical":true,"source_id":"shape-source-24","record_revision":"shape-revision-24"},{"event":"history_activity","role":"assistant","historical":true,"source_id":"shape-source-25","record_revision":"shape-revision-25","history_partial":true,"history_activity_kind":"thinking","text":"**Surrogate thought 09 part 01**"}]
    """#
        // A malformed committed snapshot fixture must fail visibly, not silently
        // produce an empty PNG. These bytes are static synthetic development data.
        let rows = try! JSONDecoder().decode([HistoryPageWire.Row].self, from: Data(wireJSON.utf8))
        return try! ChatHistoryRows.messages(rows, preserving: [])
    }

    private static func cursorImportReviewSnapshotFixture() -> CursorImportReviewedPreview? {
        let selection = CursorImportReviewSelection(
            sourceRoot: "/fixture/cursor-selected-source", archiveRoot: "/fixture/private-archive",
            ownerID: "fixture-source-owner", workspaceID: "fixture-workspace", projectID: "fixture-project",
            reviewedAssociation: true, sources: [
                CursorImportReviewSource(kind: "project_rule", path: ".cursor/rules/project.mdc"),
                CursorImportReviewSource(kind: "chat_markdown", path: "exports/conversation.md")
            ], privacyContext: .unknown)
        let request = CursorImportReviewRequest(format: "commandem.cursor-import-preview-request", schemaVersion: 1,
            sourceRoot: selection.sourceRoot, archiveRoot: selection.archiveRoot,
            ownerID: selection.ownerID, workspaceID: selection.workspaceID, projectID: selection.projectID,
            reviewed: true, sources: selection.sources)
        let chatLosses = ["attachments", "order", "role", "source_ids", "timestamps", "tool_history"].map {
            CursorImportReviewLoss(field: $0, grade: "unknown", code: "unverified", count: 1)
        }
        let ruleLosses = [CursorImportReviewLoss(field: "activation", grade: "partial", code: "unsupported", count: 1)]
        let chatID = String(repeating: "a", count: 64)
        let ruleID = String(repeating: "c", count: 64)
        let projectHash = String(repeating: "d", count: 64)
        let envelope = CursorImportReviewEnvelope(format: "commandem.cursor-import-preview", schemaVersion: 1,
            mode: "read_only", reviewDigest: String(repeating: "b", count: 64),
            qualification: CursorImportReviewQualification(chatSchema: "unqualified_opaque_markdown", ruleActivation: "inactive"),
            preview: CursorImportReviewPreview(items: [
                CursorImportReviewItem(index: 0, kind: "conversation", archiveID: chatID,
                    destination: "imports/external-archive/v1/\(projectHash)/\(chatID).json",
                    contentSHA256: String(repeating: "e", count: 64), disposition: "conflict",
                    conflict: "foreign_destination", losses: chatLosses),
                CursorImportReviewItem(index: 1, kind: "rule", archiveID: ruleID,
                    destination: "imports/external-archive/v1/\(projectHash)/\(ruleID).json",
                    contentSHA256: String(repeating: "f", count: 64), disposition: "create",
                    conflict: nil, losses: ruleLosses)
            ], summary: CursorImportReviewSummary(items: 2, creates: 1, alreadyPresent: 0, duplicates: 0,
                conflicts: 1, sources: 2, sourceBytes: 512,
                losses: (chatLosses + ruleLosses).sorted { $0.field < $1.field })))
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        guard let requestBytes = try? encoder.encode(request),
              let envelopeBytes = try? encoder.encode(envelope),
              let admitted = try? CursorImportReviewEnvelope.decode(envelopeBytes, selection: selection) else { return nil }
        return CursorImportReviewedPreview(capturedSelection: selection, request: request,
                                          requestBytes: requestBytes, envelope: admitted)
    }

    private static func planningSyncFixture() -> PlanningSyncSnapshot? {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
        let fixture = root.appendingPathComponent("testdata/planning-sync-surface-v1.json")
        guard let data = try? Data(contentsOf: fixture),
              let envelope = try? PlanningSyncEnvelope.decode(data)
        else { return nil }
        return envelope.planningSync
    }

    private static func planningAuthoredPreviewFixture(_ preview: PlanningSyncPreview) -> PlanningPreviewSelection? {
        guard let bytes = try? JSONEncoder().encode(preview),
              var object = try? JSONSerialization.jsonObject(with: bytes) as? [String: Any] else { return nil }
        object["blocked"] = true
        object["remote_object"] = ["source": object["source"]!, "remote_kind": "issue", "remote_id": "42"]
        object["losses"] = [["field": "design", "severity": "blocking",
                             "reason": "This mapping does not preserve the design reference."]]
        let envelope: [String: Any] = [
            "schema_version": 1, "action": "preview", "preview": object,
            "mission_source": [
                "source": ["ref": object["source"]!, "revision": object["source_revision"]!],
                "omissions": [["kind": "mission_comments", "count": 3,
                               "reason": "Comments remain owned by the collaboration thread contract."]],
            ],
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: envelope) else { return nil }
        return try? PlanningPreviewFile.decode(data)
    }

    private static func localMarkdownReviewFixture() -> LocalMarkdownDesktopPlan? {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        guard let request = try? String(contentsOf: root.appendingPathComponent(
            "testdata/local-markdown-review-request-v1.json"), encoding: .utf8),
              let response = try? String(contentsOf: root.appendingPathComponent(
            "testdata/local-markdown-review-preview-v1.json"), encoding: .utf8)
        else { return nil }
        return try? LocalMarkdownDesktopPlan(response: response, expectedRequest: request)
    }

    // Exact synthetic allowed/used artifacts from TestBindingRemovalDigestVectors.
    // No installed CLI, store or provider is invoked by these value-only views.
    private static func destinationRemovalFixture(used: Bool = false) -> CollaborationDestinationRemovalPlan? {
        var raw = #"{"schema_version":1,"request":{"schema_version":1,"binding_id":"fixture-destination","contract_digest":"sha256:d7cab585e30b9e0aad6049c46c820b11449174c3cb3a103ff9eac89af4f11bd8"},"binding":{"id":"fixture-destination","capability":"collaboration","provider":"local_markdown","account":"fixture-account","profile":"fixture-profile","local_project":"fixture-project","remote_container":"/fixture/saved-destination","direction":"push","authority":"local_primary","push_enabled":true,"pull_enabled":false,"mapping_version":"local-markdown/v1","capability_revision":"local-markdown/v1","credential":{"profile":"fixture-profile"},"contract":{"id":"fixture-destination","connection":{"provider":"local_markdown","account":"fixture-account","profile":"fixture-profile"},"local_project_id":"fixture-project","remote_container":"/fixture/saved-destination","direction":"push","authority":"local_primary","mapping":{"version":"local-markdown/v1","kinds":{"comment":{"remote_kind":"markdown_comment","fields":{"attachments":"attachments","body":"body","mentions":"mentions","parent":"parent","reactions":"reactions","resolved":"resolved","visibility":"visibility"}},"note":{"remote_kind":"markdown_note","fields":{"attachments":"attachments","body":"body","mentions":"mentions","title":"title","visibility":"visibility"}}}}},"contract_digest":"sha256:d7cab585e30b9e0aad6049c46c820b11449174c3cb3a103ff9eac89af4f11bd8","created_at":"2026-10-05T12:00:00Z","updated_at":"2026-10-05T12:00:00Z"},"checkpoint":{"binding_id":"capability:collaboration:fixture-destination","rate_limited_until":"0001-01-01T00:00:00Z","updated_at":"2026-10-05T12:00:00Z"},"state_digest":"sha256:4a54a192a3cdf84e2360789e26e7976232b2896556945bc584bfde3c93dc5ad3","allowed":true,"denials":[],"disclosures":["Removes only unused saved collaboration destination configuration and its empty checkpoint.","Preserves native content, destination files, provider objects, credentials and every other saved record; no provider is contacted.","Any operations-file change invalidates this review. Retained use or a touched checkpoint requires a separate recovery workflow.","This local configuration action is not content deletion, outbound approval or account authentication."],"digest":"sha256:170213b1ee9d3852eb16cffc07c9ca0d4271e65c7768b73db29cd7e981f2d860"}"#
        if used {
            raw = raw.replacingOccurrences(of: "\"allowed\":true", with: "\"allowed\":false")
                .replacingOccurrences(of: "\"denials\":[]", with: "\"denials\":[\"binding has retained receipts\"]")
                .replacingOccurrences(of: "sha256:4a54a192a3cdf84e2360789e26e7976232b2896556945bc584bfde3c93dc5ad3", with: "sha256:4d16bcff9648e4aa13e724af178abced22c139a344b424057b3d4b968f35bd91")
                .replacingOccurrences(of: "sha256:170213b1ee9d3852eb16cffc07c9ca0d4271e65c7768b73db29cd7e981f2d860", with: "sha256:18c1a8dcb59c40e7e42431d02d2b4c1e31f7abc743977cbeb439d4bf7078edc2")
        }
        let request = CollaborationDestinationRemovalRequest(bindingID: "fixture-destination",
            contractDigest: "sha256:d7cab585e30b9e0aad6049c46c820b11449174c3cb3a103ff9eac89af4f11bd8")
        return try? CollaborationDestinationRemovalPlan(response:
            "{\"schema_version\":1,\"action\":\"preview\",\"binding_removal_plan\":" + raw + "}",
            submittedRequest: request)
    }

    private static func destinationSetupFixture() -> CollaborationDestinationSetupPlan? {
        // Synthetic configuration returned by the actual Go preview boundary.
        // No Apply, user directory mutation or delivery was used to obtain it.
        let response = #"{"schema_version":1,"action":"preview","collaboration_sync":null,"local_markdown_setup_plan":{"schema_version":1,"request":{"schema_version":1,"binding_id":"markdown:setup-fixture","account":"local-folder","profile":"Default","project_id":"fixture-project","directory":"/private/tmp","privacy_mode":"standard","acknowledged":true},"binding":{"id":"markdown:setup-fixture","connection":{"provider":"local_markdown","account":"local-folder","profile":"Default"},"local_project_id":"fixture-project","remote_container":"/private/tmp","direction":"push","authority":"local_primary","mapping":{"version":"local-markdown/v1","kinds":{"comment":{"remote_kind":"markdown_comment","fields":{"attachments":"attachments","body":"body","mentions":"mentions","parent":"parent","reactions":"reactions","resolved":"resolved","visibility":"visibility"}},"note":{"remote_kind":"markdown_note","fields":{"attachments":"attachments","body":"body","mentions":"mentions","title":"title","visibility":"visibility"}}}}},"credential":{"profile":"Default"},"capability_evidence":"local-markdown/v1","file_mode":"directory","retention":"local_filesystem","disclosures":["Configuration only: no Note or Comment is saved, queued or exported by setup.","Push-only and local-primary; setup does not import, watch or change destination defaults.","Future content exports require their own exact operation and privacy approval.","An existing real directory is required; setup does not create destination files.","Filesystem permissions and external replication are not verified; collaborator ACLs are not modeled.","Current Markdown and tombstones, not immutable history, editor certification or Obsidian Sync."],"allowed":true,"denials":[],"digest":"sha256:f6b5e1ccb98f973d41f00ca26d9cce61291f4d7a566936863cae0bd5c133d441"}}"#
        let request = CollaborationDestinationSetupRequest(schemaVersion: 1,
            bindingID: "markdown:setup-fixture", account: "local-folder", profile: "Default",
            projectID: "fixture-project", directory: "/private/tmp", privacyMode: "standard", acknowledged: true)
        return try? CollaborationDestinationSetupPlan(response: response,
            submittedRequest: request, canonicalDirectory: "/private/tmp")
    }

    private static func collaborationSyncFixture(withRecovery: Bool = false,
                                                 evidenceMode: String = "complete",
                                                 fileModeCatalog: String? = nil) -> CollaborationSyncSnapshot? {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
        let fixture = root.appendingPathComponent("testdata/collaboration-sync-surface-v1.json")
        guard var data = try? Data(contentsOf: fixture) else { return nil }
        if let fileModeCatalog {
            guard var envelope = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                  var snapshot = envelope["collaboration_sync"] as? [String: Any],
                  var adapters = snapshot["adapters"] as? [[String: Any]],
                  let index = adapters.firstIndex(where: { $0["id"] as? String == "local_markdown" })
            else { return nil }
            if fileModeCatalog == "unavailable" {
                adapters[index]["file_modes"] = "invalid optional metadata"
            } else {
                adapters[index]["file_modes"] = [
                    ["id": "directory", "label": "Markdown directory", "transport": "local_markdown",
                     "scope": "selected directory: notes/ and comments/ only",
                     "conformance": "Local Markdown file and shared-runtime controls; no editor or live provider certification",
                     "limitations": ["current Markdown and tombstones; no immutable remote revision history",
                                     "filesystem-owner permissions only",
                                     "attachment references are preserved; attachment files are not transferred"]],
                    ["id": "obsidian_vault", "label": "Obsidian vault files", "transport": "local_markdown",
                     "scope": "existing vault's Commandem/notes and Commandem/comments only; unrelated notes and vault settings are not imported or changed",
                     "conformance": "deterministic file and shared-runtime controls; queued pull observations are synthetic, not an Obsidian application round trip",
                     "limitations": ["file compatibility only; no Obsidian plugin API or Obsidian Sync integration",
                                     "vault cloud/file replication is outside Commandem and must be reviewed separately",
                                     "attachment references are preserved; attachment files and wiki-link rewriting are not provided",
                                     "Commandem frontmatter must stay intact; Obsidian Properties rewrites are not certified",
                                     "current Markdown and stable identities; immutable remote history and collaborator ACLs are unavailable"]],
                ]
            }
            snapshot["adapters"] = adapters
            envelope["collaboration_sync"] = snapshot
            guard let encoded = try? JSONSerialization.data(withJSONObject: envelope) else { return nil }
            data = encoded
        }
        if withRecovery {
            guard var root = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                  var snapshot = root["collaboration_sync"] as? [String: Any] else { return nil }
            var operation: [String: Any] = ["id": "op-reviewed-comment", "binding_id": "local-docs",
                "state": "retry", "attempts": 2, "failure_code": "rate_limited",
                "next_attempt_at": "2026-10-03T12:05:00Z", "updated_at": "2026-10-03T12:00:00Z"]
            if evidenceMode != "legacy" {
                operation["source"] = ["kind": "comment", "id": "comment:checklist", "revision": "revision:2",
                    "visibility": "project", "target": ["kind": "mission", "project_id": "fixture-project", "object_id": "m-release"]]
                operation["action"] = "create"
                operation["preview_digest"] = "sha256:" + String(repeating: "1", count: 64)
                operation["review_digest"] = "sha256:" + String(repeating: "2", count: 64)
                operation["remote_id"] = "comment:remote-checklist"
                operation["remote_revision"] = "remote:2"
                snapshot["bindings"] = evidenceMode == "orphan" ? [] : [["binding": [
                    "id": "local-docs", "connection": ["provider": "local_markdown", "account": "local-folder", "profile": "Release"],
                    "local_project_id": "fixture-project", "remote_container": "release-notes", "direction": "bidirectional", "authority": "local_primary"]]]
            } else {
                snapshot["bindings"] = [[:]]
            }
            snapshot["operations"] = [operation]
            snapshot["conflicts"] = [["id": "conflict-note-branches", "binding_id": "local-docs",
                "kind": "note", "object_id": "note-release", "base_revision": "revision-1",
                "local_revision": "revision-local-2", "remote_revision": "revision-remote-2",
                "state": "pending", "created_at": "2026-10-03T12:00:00Z"]]
            root["collaboration_sync"] = snapshot
            guard let encoded = try? JSONSerialization.data(withJSONObject: root) else { return nil }
            data = encoded
        }
        guard let envelope = try? CollaborationSyncEnvelope.decode(data)
        else { return nil }
        return envelope.collaborationSync
    }

    private static func collaborationHealthFixture(legacy: Bool) -> CollaborationSyncSnapshot? {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        guard let data = try? Data(contentsOf: root.appendingPathComponent("testdata/collaboration-sync-surface-v1.json")),
              var envelope = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              var snapshot = envelope["collaboration_sync"] as? [String: Any] else { return nil }
        var row: [String: Any] = ["binding_id": "local-health-fixture", "state": "healthy",
            "queued": 2, "retrying": 0, "failed": 0, "pending_inbox": 0, "pending_conflicts": 0,
            "updated_at": "2026-10-10T00:00:00Z"]
        if !legacy {
            row["evidence_scope"] = "local_runtime_records"
            row["provider_health"] = "unknown"
            row["explanation"] = "State summarizes stored delivery, conflict, rate-limit and watcher records; provider availability, credentials and ACLs were not checked."
        }
        snapshot["health"] = [row]
        envelope["collaboration_sync"] = snapshot
        guard let encoded = try? JSONSerialization.data(withJSONObject: envelope) else { return nil }
        return try? CollaborationSyncEnvelope.decode(encoded).collaborationSync
    }

    private static func collaborationDestinationsFixture(mode: String) -> CollaborationSyncSnapshot? {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        guard let data = try? Data(contentsOf: root.appendingPathComponent("testdata/collaboration-sync-surface-v1.json")),
              var envelope = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              var snapshot = envelope["collaboration_sync"] as? [String: Any] else { return nil }
        let complete: [String: Any] = ["binding": ["id": "release-docs",
            "connection": ["provider": "local_markdown", "account": "local-folder", "profile": "Release"],
            "local_project_id": "fixture-project", "remote_container": "release-notes",
            "direction": "bidirectional", "authority": "local_primary"],
            "capability_revision": "local-markdown:2", "credential_configured": false,
            "created_at": "2026-10-04T12:00:00Z", "updated_at": "2026-10-04T12:05:00Z"]
        switch mode {
        case "removable":
            var captured = complete
            captured["binding"] = ["id": "fixture-destination",
                "connection": ["provider": "local_markdown", "account": "fixture-account", "profile": "fixture-profile"],
                "local_project_id": "fixture-project", "remote_container": "/fixture/saved-destination",
                "direction": "push", "authority": "local_primary"]
            captured["contract_digest"] = "sha256:d7cab585e30b9e0aad6049c46c820b11449174c3cb3a103ff9eac89af4f11bd8"
            snapshot["bindings"] = [captured]
        case "unknown": snapshot["bindings"] = [["binding": ["id": "older-record", "connection": false]]]
        case "ambiguous": snapshot["bindings"] = [complete, ["binding": ["id": "release-docs", "connection": false]]]
        default: snapshot["bindings"] = [complete, [:]]
        }
        envelope["collaboration_sync"] = snapshot
        guard let encoded = try? JSONSerialization.data(withJSONObject: envelope) else { return nil }
        return try? CollaborationSyncEnvelope.decode(encoded).collaborationSync
    }

    // fixturePDFPageImage generates the fixture PDF and renders its first page
    // to an NSImage synchronously (PDFPage.thumbnail), for the snapshot -- see
    // the note at the call site on why PDFView itself can't be captured.
    private static func fixturePDFPageImage() -> NSImage? {
        let url = fixturePDFURL()
        guard let doc = PDFDocument(url: url), let page = doc.page(at: 0) else { return nil }
        return page.thumbnail(of: CGSize(width: 612, height: 792), for: .mediaBox)
    }

    // fixturePDFURL writes a small one-page PDF to a temp file and returns its
    // URL, so the PDF snapshot needs no committed binary.
    private static func fixturePDFURL() -> URL {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-snapshot-fixture.pdf")
        let pageRect = CGRect(x: 0, y: 0, width: 612, height: 792)
        guard let ctx = CGContext(url as CFURL, mediaBox: nil, nil) else { return url }
        var box = pageRect
        ctx.beginPage(mediaBox: &box)
        ctx.setFillColor(NSColor.white.cgColor)
        ctx.fill(pageRect)
        let title = NSAttributedString(string: "Commandem PDF preview", attributes: [
            .font: NSFont.boldSystemFont(ofSize: 26), .foregroundColor: NSColor.black])
        let body = NSAttributedString(string:
            "A PDF in a repo -- a spec, a datasheet, an exported design -- now\nopens in the Files tab via PDFKit instead of dead-ending.",
            attributes: [.font: NSFont.systemFont(ofSize: 14), .foregroundColor: NSColor.darkGray])
        drawText(title, at: CGPoint(x: 54, y: 690), in: ctx)
        drawText(body, at: CGPoint(x: 54, y: 630), in: ctx)
        ctx.endPage()
        ctx.closePDF()
        return url
    }

    private static func drawText(_ s: NSAttributedString, at p: CGPoint, in ctx: CGContext) {
        let line = CTLineCreateWithAttributedString(s)
        ctx.textPosition = p
        CTLineDraw(line, ctx)
    }

    private static func stylePresetFixtureView(_ preset: ChatStylePreset,
        messages: [CommandemChat.ChatMessage]) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            ChatStylePresetControls(current: ChatStylePreset.current())
            Divider()
            AppKitTranscriptView(messages: messages,
                fontSizeName: preset.values.size, fontDesignName: preset.values.design,
                newMarker: nil, followBottom: false, windowBase: messages.count,
                bubbleColorName: preset.values.color, agentName: "Assistant")
        }
        .padding(Space.md)
    }

    @ViewBuilder private static func chatBackgroundFixtureView() -> some View {
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let msgs: [CommandemChat.ChatMessage] = [
            CommandemChat.ChatMessage(role: "user", text: "can we set a chat background?"),
            CommandemChat.ChatMessage(role: "assistant",
                text: "Done — subtle tints, gradients, and a few slowly-drifting animated ones, all theme-aware and Reduce-Motion-safe."),
        ]
        ZStack {
            ChatBackgroundView(bg: ChatBackgroundCatalog.byID("aurora"))
            VStack(alignment: .leading, spacing: 10) {
                ForEach(msgs) { m in
                    ChatMessageRow(message: m, bubbleColorName: "Blue",
                                   fontDesignName: "System", fontSizeName: "100",
                                   busy: false, toolExpanded: false, userIndex: nil,
                                   actions: noop)
                        .equatable()
                }
                Spacer()
            }
            .padding(Space.md)
        }
    }

    // Fixture feed for the 32-feed snapshot: a commit (with a comment), an ok
    // run, a failed check with the composer open, and a deploy.
    @ViewBuilder private static func feedFixtureView() -> some View {
        let events: [CommandemActivity.Event] = [
            .init(id: "commit:Commandem:648d030", kind: "commit", project: "Commandem",
                  ts: "2026-07-08T16:30:00Z", title: "feat(cli): cross-project activity feed",
                  detail: "648d030", ok: nil,
                  url: "https://github.com/acme/commandem/commit/648d030",
                  comments: [CommandemActivity.Comment(id: "c1", text: "ship it once the UI lands",
                                                     project: "Commandem", ts: "2026-07-08T16:35:00Z")]),
            .init(id: "run:pool-lint:x", kind: "run", project: "pool-lint",
                  ts: "2026-07-08T15:00:00Z", title: "autopilot done",
                  detail: "fix the flaky etl test", ok: true, url: nil, comments: nil),
            .init(id: "check:beacon:y", kind: "check", project: "beacon",
                  ts: "2026-07-08T14:10:00Z", title: "check failed", detail: nil, ok: false, url: nil, comments: nil),
            .init(id: "deploy:climber:z", kind: "deploy", project: "climber",
                  ts: "2026-07-08T12:00:00Z", title: "deployed v0.3.1", detail: nil, ok: true, url: nil, comments: nil),
        ]
        // Fixture avatars: a color + monogram per project so the snapshot shows
        // the feed's colorful identity rail.
        let avatars: [String: AvatarFields] = [
            "Commandem": .init(emoji: nil, colorHex: "3B6EF5", monogram: "C"),
            "pool-lint": .init(emoji: nil, colorHex: "6E56CF", monogram: "LC"),
            "beacon": .init(emoji: "🔦", colorHex: nil, monogram: "B"),
            "climber": .init(emoji: nil, colorHex: "21BA45", monogram: "CL"),
        ]
        return ScrollView {
            VStack(alignment: .leading, spacing: 6) {
                SectionHeader("Feed")
                ForEach(Array(events.enumerated()), id: \.element.id) { idx, e in
                    if idx == 0 || ActivityFeedView.dayKey(e.ts) != ActivityFeedView.dayKey(events[idx - 1].ts) {
                        DaySeparator(label: ActivityFeedView.dayLabel(e.ts))
                            .padding(.top, idx == 0 ? 0 : 8)
                    }
                    ActivityEventRow(event: e,
                                     avatar: avatars[e.project] ?? .init(emoji: nil, colorHex: nil, monogram: String(e.project.prefix(1)).uppercased()),
                                     isComposing: e.kind == "check",
                                     onOpenDetail: {}, onStartComment: {},
                                     onCancelComment: {}, onSubmitComment: { _ in })
                        .equatable()
                }
            }
            .padding(16)
        }
    }

    // A tiny host so the snapshot binds the editor's text to a @State (the editor
    // requires a Binding). Kept in the harness, not shipped.
    private struct SourceEditorSnapshotHost: View {
        @State var text: String
        var body: some View {
            CommandemSourceEditor(text: $text, languageHint: "toml")
        }
    }

    private static func verificationTheme(light: Bool) -> LoadedTheme {
        let bg = light ? "#f4f7fb" : "#111827"
        let fg = light ? "#172033" : "#e6edf7"
        let accent = light ? "#185abc" : "#8b9dff"
        let ansi = light
            ? ["#172033", "#a62b27", "#18733a", "#806000", "#185abc", "#7a2e99", "#007a78", "#d9dfe8",
               "#687386", "#d43b35", "#24924b", "#9a7600", "#2877d4", "#9a43bd", "#009b98", "#ffffff"]
            : ["#111827", "#ff7470", "#69d391", "#e7c75f", "#72a7ff", "#d58cff", "#60d5d0", "#dce5f2",
               "#718096", "#ff918e", "#86e6a9", "#f4dd7d", "#91bcff", "#e4a9ff", "#82e6e2", "#ffffff"]
        return LoadedTheme(
            name: light ? "Imported Light Audit" : "Imported Dark Audit",
            appearance: light ? "light" : "dark", background: bg, foreground: fg,
            accent: accent, editorBackground: bg, editorForeground: fg,
            terminalBackground: bg, terminalForeground: fg, ansi: ansi,
            status: ThemeStatusColors(good: ansi[2], warn: ansi[3], bad: ansi[1], info: ansi[6]),
            syntax: SyntaxColors(comment: ansi[8], string: ansi[2], keyword: ansi[5],
                                 number: ansi[3], function: ansi[4], type: ansi[6],
                                 variable: fg, constant: ansi[3]),
            surfaces: ThemeSurfaces(
                base: bg,
                surface: light ? "#e8edf5" : "#1b2536",
                elevated: light ? "#dce4ef" : "#263248",
                sidebar: light ? "#edf2f8" : "#172033",
                inset: light ? "#e3e8f0" : "#0f1624"),
            chrome: nil)
    }

    // Distinct, sorted union of the overview fixture's smart groups.
    private static func smartGroupNames(_ ps: [CommandemProject]) -> [String] {
        var seen = Set<String>()
        for p in ps { for g in p.smartGroups ?? [] { seen.insert(g) } }
        return seen.sorted()
    }

    private static func sidebarGroupFixtureColor(_ title: String) -> Color {
        switch title {
        case BucketLabel.attention.long: return .orange
        case "Active": return .blue
        case "Idle": return .secondary
        default: return .purple
        }
    }

    @ViewBuilder
    private static func bucket(_ title: String, _ ps: [CommandemProject],
                               _ color: Color) -> some View {
        if !ps.isEmpty {
            let isAttn = color == .orange
            let isActive = color == .blue
            Section(title) {
                ForEach(ps) { p in
                    ProjectRow(
                        name: p.name,
                        detail: sidebarRowDetail(p, statusMode: "action",
                                                 attention: isAttn, active: isActive),
                        dotColor: color,
                        avatar: ProjectAvatar(p))
                }
            }
        }
    }

    // BEGIN native Note reader synthetic wire fixture helper.
    private static func nativeNoteReaderSnapshotFixtures() throws -> (
        inventory: NativeNoteInventory, empty: NativeNoteInventory, captured: NativeNoteCapture,
        tombstone: NativeNoteCapture, long: NativeNoteCapture
    ) {
        let project = "fixture-project"
        let target: [String: Any] = ["kind": "project", "project_id": project, "object_id": project]
        let row: [String: Any] = ["id": "note-fixture", "target": target,
            "current_revision": "revision-fixture", "title": "Inventory title fixture",
            "visibility": "private", "tombstone": false]
        func proof(_ digit: String) -> String { "sha256:" + String(repeating: digit, count: 64) }
        func wire(_ object: [String: Any]) throws -> String {
            String(decoding: try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys]), as: UTF8.self)
        }
        func inventory(empty: Bool) throws -> NativeNoteInventory {
            let response = try wire(["schema_version": 1, "action": "preview", "collaboration_sync": NSNull(),
                "native_note_inventory": ["schema_version": 1, "native_schema_version": 2,
                    "project_id": project, "state_digest": proof("a"), "notes": empty ? [] : [row]]])
            return try NativeNoteInventory(response: response, project: project)
        }
        let populated = try inventory(empty: false)
        guard let selected = populated.rows.first else { throw NativeNoteReaderError.invalidContract }
        func capture(body: String, tombstone: Bool) throws -> NativeNoteCapture {
            let source: [String: Any] = ["kind": "note", "id": "note-fixture", "target": target,
                "revision": "revision-fixture", "title": "Fixture captured title", "body": body,
                "visibility": "private", "tombstone": tombstone, "provenance": ["origin": "local"]]
            let response = try wire(["schema_version": 1, "action": "preview", "collaboration_sync": NSNull(),
                "native_source_capture": ["schema_version": 1, "native_schema_version": 2,
                    "source": source, "source_digest": proof("b"), "state_digest": proof("c")]])
            return try NativeNoteCapture(response: response, expected: selected)
        }
        let longBody = "FIRST_BODY_SENTINEL\n" +
            String(repeating: "Readable Unicode é with literal controls \u{202e}.\n", count: 1600) +
            "FINAL_BODY_SENTINEL"
        return (populated, try inventory(empty: true),
            try capture(body: "Fixture captured body", tombstone: false),
            try capture(body: "Tombstoned fixture body remains stored.", tombstone: true),
            try capture(body: longBody, tombstone: false))
    }
    // END native Note reader synthetic wire fixture helper.

    // ImageRenderer renders ScrollView / observed-model / async app
    // views blank. Host the view in an off-screen NSHostingView in a
    // real window, spin the runloop so layout + `.task`/`.onAppear`
    // settle, then cacheDisplay the actual rendered pixels — the real
    // SwiftUI pipeline, no Screen-Recording permission.
    private static func makeQRFixture(in dir: String) -> URL {
        let modules = 21
        let scale = 6
        let pixels = modules * scale
        func finder(_ x: Int, _ y: Int) -> Bool {
            for (fx, fy) in [(0, 0), (14, 0), (0, 14)]
                where x >= fx && x < fx + 7 && y >= fy && y < fy + 7 {
                let dx = x - fx, dy = y - fy
                return dx == 0 || dx == 6 || dy == 0 || dy == 6
                    || (dx >= 2 && dx <= 4 && dy >= 2 && dy <= 4)
            }
            return false
        }
        let image = NSImage(size: NSSize(width: pixels, height: pixels))
        image.lockFocus()
        NSColor.white.setFill()
        NSRect(x: 0, y: 0, width: pixels, height: pixels).fill()
        NSColor.black.setFill()
        for my in 0..<modules {
            for mx in 0..<modules {
                let black = finder(mx, my) || ((mx * 7 + my * 11 + mx * my) % 9 < 3)
                if black {
                    NSRect(x: mx * scale, y: my * scale, width: scale, height: scale).fill()
                }
            }
        }
        image.unlockFocus()
        let url = URL(fileURLWithPath: dir).appendingPathComponent("fixture-tool-result-qr.png")
        if let tiff = image.tiffRepresentation,
           let rep = NSBitmapImageRep(data: tiff),
           let png = rep.representation(using: .png, properties: [:]) {
            try? png.write(to: url, options: .atomic)
        }
        return url
    }

    private struct GestureSettingsSnapshotFixtures {
        let neutral: GestureBindingSettingsModel
        let editable: GestureBindingSettingsModel
        let protected: GestureBindingSettingsModel
        let recovery: GestureBindingSettingsModel
    }

    /// Explicit test setup uses real files and the accepted core store. It runs
    /// before constructing Settings views and never uses ThemeStore.supportDir.
    private static func makeGestureSettingsFixtures(at root: URL) throws -> GestureSettingsSnapshotFixtures {
        let manager = FileManager.default
        try manager.createDirectory(at: root, withIntermediateDirectories: false,
                                    attributes: [.posixPermissions: 0o700])
        func support(_ name: String) throws -> URL {
            let url = root.appendingPathComponent(name, isDirectory: true)
            try manager.createDirectory(at: url, withIntermediateDirectories: false,
                                        attributes: [.posixPermissions: 0o700])
            return url
        }
        func owned(_ support: URL) throws -> URL {
            let url = support.appendingPathComponent("gestures", isDirectory: true)
            try manager.createDirectory(at: url, withIntermediateDirectories: false,
                                        attributes: [.posixPermissions: 0o700])
            return url
        }
        func seed(_ data: Data, at directory: URL) throws {
            let file = directory.appendingPathComponent(GestureConfigurationStore.fileName)
            try data.write(to: file)
            try manager.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        }

        let neutral = GestureBindingSettingsModel(supportDirectoryURL: try support("neutral"))
        neutral.inspectIfNeeded()

        let editableSupport = try support("editable")
        let editableDirectory = try owned(editableSupport)
        let left = GestureInput(platform: .macOS, surface: .paneChrome,
                                pattern: .stroke(try GestureStroke(directions: [.left])))
        let middle = GestureInput(platform: .macOS, surface: .transcriptPadding,
                                  pattern: .button(.middle))
        let document = try GestureConfigurationEditor.create(
            defaults: [.init(input: left, action: .init(family: .keyboardAction, id: "commandPalette"))],
            overrides: [.init(input: middle, action: .init(family: .keyboardAction, id: "openSelected"))])
        let store = try GestureConfigurationStore(directoryURL: editableDirectory)
        let initial = try store.load()
        _ = try store.save(document, expectedRevision: initial.revision)
        let editable = GestureBindingSettingsModel(supportDirectoryURL: editableSupport)
        guard editable.loadForEditing(), editable.disable(middle) else {
            throw CocoaError(.fileReadCorruptFile)
        }

        let protectedSupport = try support("protected")
        let protectedDirectory = try owned(protectedSupport)
        try seed(Data(#"{"schema_version":2,"opaque_future":{"preserved":true}}"#.utf8),
                 at: protectedDirectory)
        let protected = GestureBindingSettingsModel(supportDirectoryURL: protectedSupport)
        protected.inspectIfNeeded()

        let recoverySupport = try support("recovery")
        let recoveryDirectory = try owned(recoverySupport)
        try seed(Data("invalid binding document".utf8), at: recoveryDirectory)
        _ = try GestureConfigurationStore(directoryURL: recoveryDirectory).load()
        let recovery = GestureBindingSettingsModel(supportDirectoryURL: recoverySupport)
        recovery.inspectIfNeeded()
        return .init(neutral: neutral, editable: editable, protected: protected, recovery: recovery)
    }

    private static func compactQuotaTypeRow(_ title: String, session: Double?,
                                            weekly: Double?) -> some View {
        func window(_ tag: String, _ value: Double?) -> ProviderQuotaWindow {
            ProviderQuotaWindow(tag: tag, title: tag == "5h" ? "Session (5h)" : "Weekly (7d)",
                                usedPercentage: value, status: "allowed", overage: false,
                                stale: false, resetsAt: nil)
        }
        var exact: [String: Any] = ["captured_at": "2099-01-01T00:00:00Z"]
        if let session { exact["five_hour"] = ["used_percentage": session] }
        if let weekly { exact["seven_day"] = ["used_percentage": weekly] }
        let wire: [String: Any] = [
            "total": ["sessions": 0, "user_messages": 0, "assistant_messages": 0,
                      "input_tokens": 0, "output_tokens": 0],
            "projects": [], "claude": exact,
        ]
        let report = try! JSONDecoder().decode(CommandemUsage.Report.self,
            from: JSONSerialization.data(withJSONObject: wire))
        let chat = CommandemChat()
        return HStack(spacing: 14) {
            Text(title).font(.caption).frame(width: 140, alignment: .leading)
            ProviderQuotaChip(window: window("5h", session))
                .frame(width: 60, alignment: .leading)
            ProviderQuotaChip(window: window("7d", weekly))
                .frame(width: 60, alignment: .leading)
            ComposerWeeklyQuotaMeter(chat: chat, agent: "claude", claudeUsage: report,
                                     codexQuota: nil)
        }
    }

    /// Pin the appearance-mode pref for ONE render, in the process-local
    /// argument domain (the same layer a `-commandem.appearanceMode light`
    /// launch argument uses): never written to the stored defaults. The
    /// composer bar is hosted in a NESTED AppKit host whose appearance comes
    /// only from this pref (IsolatedHost.colorScheme); a root
    /// .preferredColorScheme does not reach it, so with the pref at "system"
    /// a light case drew its icons with the machine's ambient (dark)
    /// appearance, near-white on white. Proven against the live window
    /// (docs: composer light-mode icons verdict 2026-11-04).
    static func withAppearancePref(dark: Bool, _ body: () -> Void) {
        let d = HarnessPrefs.store
        let prior = d.volatileDomain(forName: UserDefaults.argumentDomain)
        var merged = prior
        merged[ThemePrefs.modeKey] = dark ? "dark" : "light"
        d.setVolatileDomain(merged, forName: UserDefaults.argumentDomain)
        defer { d.setVolatileDomain(prior, forName: UserDefaults.argumentDomain) }
        body()
    }

    enum DeadlineFixtureKind { case empty, mixed, crowded, undated }

    /// Board cards for the deadline Timeline cases. Dates are relative to the
    /// cases' fixed now (2026-11-19T12:00Z), so each state is deterministic.
    static func deadlineFixture(_ kind: DeadlineFixtureKind)
        -> (cards: [CommandemRoadmapBoard.Mission], campaigns: [CommandemRoadmapBoard.Campaign]) {
        typealias M = CommandemRoadmapBoard.Mission
        func step(_ landed: String?, checked: String? = nil, claimed: Bool = false) -> MissionStepJSON? {
            guard let landed else { return nil }
            return MissionStepJSON(step: "land", step_index: 3, trust: checked != nil ? "verified" : "unverified",
                                   trust_state: checked != nil ? "verified" : "claimed",
                                   landed_sha: "a1b2c3d", landed_at: landed, checked_at: checked)
        }
        func card(_ project: String, _ i: Int, _ title: String, status: String = "now", due: String? = nil,
                  start: String? = nil, end: String? = nil, campaign: String? = nil, campaignDue: String? = nil,
                  step: MissionStepJSON? = nil) -> M {
            M(project: project, workingDir: "", missionID: String(format: "m-%08x", i), index: i, title: title,
              status: status, note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: due,
              plannedStart: start, plannedEnd: end, step: step, campaign: campaign, campaignDue: campaignDue)
        }
        switch kind {
        case .empty:
            return ([card("web", 1, "Fuzzy search"), card("api", 2, "Retry race", status: "next")], [])
        case .undated:
            let cards = [
                card("commandem", 1, "Landed-at on Mission steps", status: "done",
                     step: step("2026-11-19T09:12:00Z", checked: "2026-11-19T10:40:00Z")),
                card("commandem", 2, "Review drops check-failed runs", step: step("2026-11-18T16:02:00Z")),
                card("api", 3, "Response caching", status: "done", step: step("2026-11-16T11:30:00Z")),
                card("web", 4, "i18n pass", step: step("2026-11-12T08:00:00Z", checked: "2026-11-12T09:00:00Z")),
                card("web", 5, "Fuzzy search"),
                card("api", 6, "Retry race", status: "next"),
            ]
            return (cards, [])
        case .mixed:
            let campaign = CommandemRoadmapBoard.Campaign(
                project: "commandem", workingDir: "", campaignID: "c-00000001", index: 1, title: "Beta release",
                status: "now", why: nil, due: "2026-11-23", missionsDone: 1, missionsTotal: 3)
            let cards = [
                card("commandem", 1, "Plan tile strip", due: "2026-11-21", start: "2026-11-17", end: "2026-11-20",
                     campaign: "Beta release", campaignDue: "2026-11-23"),
                card("commandem", 2, "Deadline-aware Timeline", start: "2026-11-18", end: "2026-11-22",
                     campaign: "Beta release", campaignDue: "2026-11-23",
                     step: step("2026-11-19T09:00:00Z")),
                card("commandem", 3, "Release notes", status: "done", campaign: "Beta release", campaignDue: "2026-11-23",
                     step: step("2026-11-17T15:00:00Z", checked: "2026-11-18T10:00:00Z")),
                card("api", 4, "Rate limit headers", due: "2026-11-14", start: "2026-11-10", end: "2026-11-13"),
                card("api", 5, "Retry race", status: "done", due: "2026-11-12",
                     step: step("2026-11-13T18:00:00Z", checked: "2026-11-14T09:00:00Z")),
                card("web", 6, "Onboarding copy", due: "2026-12-05", start: "2026-11-28", end: "2026-12-04"),
                card("web", 7, "Settings search", status: "done", due: "2026-11-25",
                     step: step("2026-11-15T12:00:00Z", checked: "2026-11-16T12:00:00Z")),
                card("web", 8, "Fuzzy search", step: step("2026-11-18T12:00:00Z", checked: "2026-11-18T13:00:00Z")),
                card("api", 9, "Docs refresh"),
            ]
            return (cards, [campaign])
        case .crowded:
            var cards: [M] = []
            let projects = ["commandem", "api", "web", "ios", "nimbus"]
            for i in 1...200 {
                let dueDay = 1 + (i * 7) % 40          // Nov 1 to Dec 10
                let due = dueDay <= 30 ? String(format: "2026-11-%02d", dueDay)
                                        : String(format: "2026-12-%02d", dueDay - 30)
                let landedDay = max(1, min(19, dueDay - (i % 5)))
                let landed: MissionStepJSON? = i % 3 == 0
                    ? step(String(format: "2026-11-%02dT10:00:00Z", landedDay),
                           checked: i % 2 == 0 ? String(format: "2026-11-%02dT14:00:00Z", landedDay) : nil)
                    : nil
                cards.append(card(projects[i % projects.count], i, "Dated Mission \(i) with a long enough title",
                                  due: due, step: landed))
            }
            return (cards, [])
        }
    }

    /// A fixed dark / light theme for the toolbar width cases (same palettes as
    /// the 59f-59i cases' local fixture).
    static func toolbarFixtureThemeForBar(dark: Bool) -> LoadedTheme {
        let bg = dark ? "#0b1020" : "#f7f5ef"
        let fg = dark ? "#dbe7ff" : "#272822"
        let accent = dark ? "#7c9cff" : "#356ae6"
        let ansi = dark
            ? ["#1a1d24", "#ff6b6b", "#63d48a", "#e7c75f", "#6ea8fe", "#d782ff", "#5ed3d3", "#d9dce3",
               "#747985", "#ff8585", "#7bea9f", "#f5da78", "#8bb9ff", "#e49bff", "#7ce5e5", "#ffffff"]
            : ["#1f2430", "#b3261e", "#137333", "#7a5d00", "#185abc", "#7b1fa2", "#00796b", "#d6d9df",
               "#5f6368", "#d93025", "#188038", "#9a7600", "#1967d2", "#8e24aa", "#00897b", "#ffffff"]
        return LoadedTheme(
            name: dark ? "Commandem Midnight" : "Commandem Paper",
            appearance: dark ? "dark" : "light", background: bg, foreground: fg,
            accent: accent, editorBackground: bg, editorForeground: fg,
            terminalBackground: bg, terminalForeground: fg, ansi: ansi,
            status: ThemeStatusColors(good: ansi[2], warn: ansi[3], bad: ansi[1], info: ansi[6]),
            syntax: SyntaxColors(comment: ansi[8], string: ansi[2], keyword: ansi[5],
                                 number: ansi[3], function: ansi[4], type: ansi[6],
                                 variable: fg, constant: ansi[3]),
            surfaces: ThemeSurfaces(base: bg,
                surface: dark ? "#171d2d" : "#ebe9e3", elevated: dark ? "#242a3b" : "#dedcd6",
                sidebar: dark ? "#111627" : "#f0eee8", inset: dark ? "#0a0f1c" : "#e3e1db"),
            chrome: nil)
    }

    static func shot(_ name: String, into dir: String,
                     size: CGSize,
                     @ViewBuilder _ view: () -> some View) {
        // Each case runs in its own autorelease pool. renderAll is one long call
        // with a single outer pool, so without this every case's NSHostingView,
        // its SwiftUI/AttributeGraph graph and the CGImages from cacheDisplay stay
        // alive until the process exits (m-625f8d30: 1,100 cases reached 30 GB
        // footprint and aborted in AG::data::table::grow_region; with the pool
        // 76 chat-look cases stay at 218 MB where they reached 4.1 GB).
        autoreleasepool { shotCase(name, into: dir, size: size, view) }
    }

    private static func shotCase(_ name: String, into dir: String,
                                 size: CGSize,
                                 @ViewBuilder _ view: () -> some View) {
        // Dev knob: render only the cases whose name starts with this prefix
        // (COMMANDEM_SNAPSHOT_ONLY=home-redesign), skipping the rest before any
        // window or settle time is paid.
        if let only = ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_ONLY"],
           !only.isEmpty {
            let filters = only.split(separator: ",")
            let matches = ProcessInfo.processInfo.environment["COMMANDEM_DEMO_SCREENSHOTS"] == "1"
                ? filters.contains { name == String($0) }
                : name.hasPrefix(only)
            if !matches { return }
        }
        // Instrument (m-625f8d30): COMMANDEM_SNAPSHOT_RSS_LOG=<file> appends one
        // line per case with phys_footprint before and after the render.
        let rssLog = ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_RSS_LOG"]
        let rssBefore = rssLog == nil ? 0 : SnapshotFootprint.bytes()
        let rssStart = Date()
        defer {
            if let rssLog {
                let after = SnapshotFootprint.bytes()
                let line = "\(name)\t\(rssBefore)\t\(after)\t\(Int(Date().timeIntervalSince(rssStart) * 1000))\t\(SnapshotFootprint.liveHosts)\n"
                SnapshotFootprint.append(line, to: rssLog)
            }
        }
        let isDemo = ProcessInfo.processInfo.environment["COMMANDEM_DEMO_SCREENSHOTS"] == "1"
        let priorTheme = ThemeStore.verificationOverride
        if isDemo { ThemeStore.verificationOverride = toolbarFixtureThemeForBar(dark: true) }
        defer { if isDemo { ThemeStore.verificationOverride = priorTheme } }
        let root = view().frame(width: size.width, height: size.height)
        let content = isDemo
            ? AnyView(root.themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                .environment(\.colorScheme, .dark))
            : AnyView(root.background(Color(nsColor: .windowBackgroundColor)))
        let host = NSHostingView(rootView: content)
        SnapshotFootprint.track(host)
        host.frame = CGRect(origin: .zero, size: size)
        let offscreen = CGRect(x: -10000, y: -10000,
                               width: size.width, height: size.height)
        let win = NSWindow(contentRect: offscreen,
                            styleMask: [.borderless], backing: .buffered,
                            defer: false)
        if isDemo { win.appearance = NSAppearance(named: .darkAqua) }
        win.contentView = host
        // Determinism: never let a text field engage focus in the harness.
        // Whether first-responder status (the caret / focused-field
        // appearance) lands before cacheDisplay is a runloop race, and it
        // rendered e.g. the files pane's "Filter files" strip at two
        // different brightnesses across identical-code runs. Views that
        // request focus themselves also gate on isSnapshotting (the
        // command palette); this covers AppKit's own auto-focus of the
        // first field.
        win.initialFirstResponder = nil
        win.setIsVisible(true)
        win.makeFirstResponder(nil)
        // Let SwiftUI lay out and async work (.task/.onAppear) finish.
        //
        // This used to be an UNCONDITIONAL
        // `RunLoop.current.run(until: Date().addingTimeInterval(0.8))`,
        // paid once per shot() call (~320 calls) regardless of whether the
        // view needed any settle time at all -- measured as 256-262s,
        // ~48% of total Swift test-execution time, in
        // SnapshotTests.testRenderAllProducesExpectedPNGs (2026-10-20
        // causal audit). settleUntilStable keeps the same WORST case (the
        // 0.8s hard cap below is unchanged, so a view whose .task/.onAppear
        // genuinely needs the full window still gets it) but exits as soon
        // as the rendered pixels stop changing, which is the common case.
        settleUntilStable(host: host)
        win.makeFirstResponder(nil)
        host.layoutSubtreeIfNeeded()
        // POLARIS_SNAPSHOT_SCALE=2 renders at 2x pixel density (crisp on retina
        // for the marketing landing). Default 1x keeps the dev-eyeball renders
        // byte-cheap and unchanged. We size an NSBitmapImageRep to scale*points
        // pixels but keep its logical size at points, so cacheDisplay upsamples
        // the real SwiftUI pipeline into it.
        let scale = ProcessInfo.processInfo.commandemEnv("SNAPSHOT_SCALE")
            .flatMap { Int($0) } ?? 1
        let rep: NSBitmapImageRep?
        if scale > 1,
           let r = NSBitmapImageRep(bitmapDataPlanes: nil,
                                    pixelsWide: Int(host.bounds.width) * scale,
                                    pixelsHigh: Int(host.bounds.height) * scale,
                                    bitsPerSample: 8, samplesPerPixel: 4,
                                    hasAlpha: true, isPlanar: false,
                                    colorSpaceName: .deviceRGB,
                                    bytesPerRow: 0, bitsPerPixel: 0) {
            r.size = host.bounds.size
            rep = r
        } else {
            rep = host.bitmapImageRepForCachingDisplay(in: host.bounds)
        }
        guard let rep else { win.orderOut(nil); return }
        host.cacheDisplay(in: host.bounds, to: rep)
        if let png = rep.representation(using: .png, properties: [:]) {
            try? png.write(to: URL(fileURLWithPath: "\(dir)/\(name).png"))
        }
        win.orderOut(nil)
    }

    // settleUntilStable spins the run loop in short slices, capturing an
    // unscaled comparison bitmap after each slice, and returns once the
    // rendered pixels have been UNCHANGED for a full `requiredQuiet`
    // window -- not merely unchanged across one pair of samples. It never
    // spins past `hardCap` wall time, which is the ORIGINAL fixed-delay
    // value, so a view whose .task/.onAppear work genuinely keeps
    // changing (or starts changing late) still gets exactly the same
    // total wait it got before this change; it just no longer forces
    // every OTHER view to pay for it too.
    //
    // A naive "two consecutive identical frames" check was tried first
    // and is NOT sufficient: a view can sit visually static for a short
    // lull -- not because it has finished, but because its `.task` work
    // (a `CommandemExec.capture` round trip through
    // DispatchQueue.global -> a checked continuation -> a MainActor hop)
    // simply hasn't been scheduled back yet, which measurably lags under
    // machine load even when the call itself resolves instantly (e.g.
    // GateComposerCard's `refresh()` with no real subprocess to run --
    // `commandemPath == nil` in the snapshot fixture short-circuits
    // `CommandemExec.capture` to an immediate failure result, yet the
    // `loading` flag still only flips once that result is marshaled back
    // to the view). A 2-sample check caught exactly this: comparing
    // dir-A (unconditional 0.8s wait, this repo's pre-change baseline)
    // against an early build of this function with minSlices=2 showed 25
    // views -- every one embedding a `.task`-driven async refresh
    // (GateComposerCard's Gate badge, RoadmapBoardView's Timeline/
    // Capacity/Scenario panes, several chat panes) -- captured in a
    // transient mid-refresh state (e.g. the Gate row's ProgressView still
    // showing, "Commit to Week" present because the taller "no contract
    // attached" copy that pushes it out of the scrollview's visible frame
    // hadn't rendered yet). Requiring a full `requiredQuiet` window of
    // continuous non-change (not just the presence of a brief lull)
    // gives that hop time to land before stability is declared.
    // Internal (not private) so in-process render tests reuse the same
    // settle instead of a fixed sleep (slow-test budget, 1305.49/1305.50).
    static func settleUntilStable(host: NSHostingView<AnyView>,
                                           sliceInterval: TimeInterval = 0.04,
                                           requiredQuiet: TimeInterval = 0.4,
                                           hardCap: TimeInterval = 0.8) {
        let start = Date()
        let deadline = start.addingTimeInterval(hardCap)
        var previous: Data?
        var lastChanged = start
        while true {
            let now = Date()
            guard now < deadline else { return }
            RunLoop.current.run(until: min(deadline, now.addingTimeInterval(sliceInterval)))
            host.layoutSubtreeIfNeeded()
            let current = comparisonBitmapData(of: host)
            if previous == nil || current == nil || previous != current {
                lastChanged = Date()
            }
            previous = current
            if Date().timeIntervalSince(lastChanged) >= requiredQuiet {
                return
            }
        }
    }

    // comparisonBitmapData renders the host's CURRENT pixels (the same
    // unscaled bitmapImageRepForCachingDisplay the scale==1 final-output
    // path below uses -- cheap, and representative of what actually
    // ships for the common, non -SNAPSHOT_SCALE case) and returns its raw
    // plane bytes for byte-equality comparison. Returns nil for a
    // not-yet-laid-out zero-size frame; settleUntilStable then simply
    // keeps spinning until the hard cap, same as if nothing ever matched.
    private static func comparisonBitmapData(of host: NSHostingView<AnyView>) -> Data? {
        guard let rep = host.bitmapImageRepForCachingDisplay(in: host.bounds) else { return nil }
        host.cacheDisplay(in: host.bounds, to: rep)
        guard let plane = rep.bitmapData else { return nil }
        return Data(bytes: plane, count: rep.bytesPerRow * rep.pixelsHigh)
    }
}

// This wrapper adds only a labelled, real notification badge to the actual
// Overview. It is synthetic evidence, not a full application-window capture.
struct ReviewQueueSnapshotFixture: View {
    let model: CommandemModel
    // Injected fixture for the snapshot harness: threaded to the embedded
    // Command inlet's role-binding caption (see CommandCenterRoleCaption's
    // own doc comment). Nil reproduces the prior (buggy, perpetual
    // "Loading role bindings...") behavior unchanged for callers that don't
    // set it.
    var previewRolePayload: RolesSettingsPayload? = nil
    // The redesigned Home collapses Start work; tests of the inlet open it.
    var startWorkOpen = false
    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text("Synthetic status and local notifications").font(.caption2)
                Spacer()
                Text("Notifications").font(.caption)
                NotificationBadgeIcon(count: model.notificationCount, active: false)
            }
            .padding(12)
            Divider()
            OverviewView(model: model, chatRegistry: ChatRegistry.shared,
                         onSelect: { _ in }, onAdd: {}, onPalette: {}, onUsage: {},
                         onHealth: {}, onMonitor: {}, onBoard: {},
                         previewRolePayload: previewRolePayload,
                         previewStartWorkOpen: startWorkOpen)
        }
    }
}

private final class ReviewQueueFixtureDefaults: NotificationPreferenceStore {
    private var values: [String: Any] = [:]
    func object(forKey key: String) -> Any? { values[key] }
    func string(forKey key: String) -> String? { values[key] as? String }
    func bool(forKey key: String) -> Bool { values[key] as? Bool ?? false }
    func set(_ value: Any?, forKey key: String) { values[key] = value }
}

// Real Home view, with a visible sample disclosure and deterministic fixture
// forwarding. No substitute cards or manually painted activity counters.
private struct WebsiteShowcaseHome: View {
    let model: CommandemModel
    let fleet: HomeFleetFixture

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text("Sample workspace").font(.caption2.weight(.semibold))
                Spacer()
                Text("Fictional projects and activity").font(.caption2).foregroundStyle(.secondary)
            }
            .padding(12)
            Divider()
            OverviewView(model: model, chatRegistry: ChatRegistry.shared,
                onSelect: { _ in }, onAdd: {}, onPalette: {}, onUsage: {},
                onHealth: {}, onMonitor: {}, onBoard: {},
                previewRolePayload: RolesSettingsPayload.fixture,
                previewFleetFixture: fleet, previewLiveSessionCount: 0)
        }
    }
}


// MARK: - All-projects Home redesign cases (Mission m-3e8cf49c, phase 1)
//
// A bad day, a quiet day and a failed-source day, each dark and light, on a
// realistic 56-project registry (the real one is 56; the earlier fixtures had
// two). Every value is synthetic. The same cases are rendered by
// HomeAllProjectsTests so the PNGs can be looked at from a test run.
extension Snapshot {
    struct HomeRedesignCase {
        let name: String
        let size: CGSize
        let make: () -> AnyView
    }

    static let homeScaleNames: [String] = {
        let prefixes = ["Atlas", "Beacon", "Exampleapp", "Sampleform", "Dataflow", "Ember", "Harbor",
                        "Harvest", "Ledger", "Mesa", "Nimbus", "Quill", "Relay", "Signal"]
        let suffixes = ["", "-api", "-web", "-docs"]
        return prefixes.flatMap { p in suffixes.map { p + $0 } }
    }()

    /// 56 registered projects; `attention` names get the attention bucket with
    /// their own suggested action, `active` names the active bucket.
    static func homeScaleModel(attention: [(name: String, suggest: String)],
                               active: [String]) -> CommandemModel {
        let colors = ["#4f9fd6", "#9a6fd6", "#3fae9c", "#e08a3c", "#c67ea0"]
        var rows: [[String: Any]] = []
        for (i, name) in homeScaleNames.enumerated() {
            var row: [String: Any] = [
                "name": name, "working_dir": "/Users/dev/" + name.lowercased(),
                "is_periodic": false, "bucket": "quiet",
                "icon_color": colors[i % colors.count],
                "monogram": String(name.prefix(2)).uppercased(),
            ]
            if let rank = attention.firstIndex(where: { $0.name == name }) {
                row["bucket"] = "attention"
                row["suggest"] = attention[rank].suggest
                row["urgency"] = 60 - rank
            } else if active.contains(name) {
                row["bucket"] = "active"
            }
            rows.append(row)
        }
        // The same hermetic construction reviewQueueFixtureModel uses: no real
        // preferences or manifest mirror are touched.
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: ReviewQueueFixtureDefaults()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        let stream = CommandemStream(model: model, diagnosticsSink: { _ in })
        let event: [String: Any] = ["event": "snapshot", "projects": rows, "review_total": 0]
        stream.handle(line: try! JSONSerialization.data(withJSONObject: event))
        model.streamConnected = true
        model.lastUpdated = Date(timeIntervalSince1970: 1_747_400_000)
        model.commandemPath = nil
        return model
    }

    static func homeBadDayWire() -> [NextItemWire] {
        [
            NextItemWire(id: "approval:Nimbus:ap-1", source: "inbox", kind: "approval", project: "Nimbus",
                         urgency: 100, reason: "waiting on your approval: git push origin main (12m)",
                         age: "12m", ref: "ap-1"),
            NextItemWire(id: "plan:Exampleapp:run-7", source: "inbox", kind: "plan", project: "Exampleapp",
                         urgency: 70, reason: "plan waiting for your approval: refresh the patch parser (40m)",
                         age: "40m", ref: "run-7"),
            NextItemWire(id: "run:Relay-api:run-3", source: "inbox", kind: "run", project: "Relay-api",
                         urgency: 50, reason: "run failed: bump the HTTP client (2h)", age: "2h", ref: "run-3"),
            NextItemWire(id: "stalled:Harvest:codex:s-9", source: "stalled", kind: "stalled", project: "Harvest",
                         urgency: 90, reason: "quiet mid-task: you spoke last and the agent went silent (idle 5h)",
                         reason_kind: "agent_silent", age: "5h", ref: "s-9"),
            NextItemWire(id: "stalled:Mesa-api:claude:s-4", source: "stalled", kind: "stalled", project: "Mesa-api",
                         urgency: 85, reason: "stopped mid-job: the agent finished a step and nothing moved (idle 1h 22m)",
                         reason_kind: "stopped_mid_job", age: "1h 22m", ref: "s-4"),
            NextItemWire(id: "review:Quill-web:41", source: "inbox", kind: "review", project: "Quill-web",
                         urgency: 60, reason: "PR waiting for your review: tighten the form validation (3h)",
                         age: "3h", ref: "41", url: "https://example.test/pr/41"),
        ]
    }

    private static func homeRun(_ id: String, _ project: String, _ task: String, _ phase: String,
                                model: String, live: String?) -> AgentRunJSON {
        AgentRunJSON(run_id: id, project: project, task: task, phase: phase, model: model,
                     out_tokens: phase == "queued" ? nil : 1840,
                     started_at: phase == "queued" ? nil
                         : ISO8601DateFormatter().string(from: Date().addingTimeInterval(-754)),
                     live: live)
    }

    static func homeRedesignCases() -> [HomeRedesignCase] {
        func overview(_ model: CommandemModel, _ fleet: HomeFleetFixture, _ source: NeedsYouSource,
                      live: Int, startOpen: Bool = false, dark: Bool) -> AnyView {
            AnyView(
                OverviewView(model: model, chatRegistry: ChatRegistry.shared,
                             onSelect: { _ in }, onAdd: {}, onPalette: {}, onUsage: {},
                             onHealth: {}, onMonitor: {}, onBoard: {},
                             previewRolePayload: RolesSettingsPayload.fixture,
                             previewFleetFixture: fleet, previewLiveSessionCount: live,
                             previewNeedsYou: source, previewStartWorkOpen: startOpen)
                    .preferredColorScheme(dark ? .dark : .light))
        }

        // BAD DAY: an approval, a plan, a failed run, two stalled sessions, a
        // PR and two failing checks; two runs working; quota tight; drift.
        let badModel = homeScaleModel(
            attention: [("Sampleform", "investigate failing check: container"),
                        ("Dataflow-api", "investigate failing check: go_test"),
                        ("Nimbus", "a tool approval is waiting")],
            active: ["Atlas", "Ember"])
        badModel.pendingApprovals = [ApprovalItem(id: "ap-1", project: "Nimbus", tool: "Bash",
                                                  preview: "git push origin main")]
        var bad = HomeFleetFixture()
        bad.runs = [
            homeRun("r1", "Atlas", "tighten command argument handling", "executing",
                    model: "claude", live: "editing cmd/parse.go"),
            homeRun("r2", "Ember", "add export format tests", "executing", model: "codex",
                    live: "running focused tests"),
            homeRun("r3", "Harbor", "document the setup steps", "queued", model: "claude", live: nil),
        ]
        bad.usage = [FleetUsageRow(provider: "claude", account: "default", kind: "subscription",
                                   window: "5h", evidence: "reported", used_pct: 91, freshness: 60,
                                   source: "Fixture"),
                     FleetUsageRow(provider: "codex", account: "default", kind: "subscription",
                                   window: "5h", evidence: "reported", used_pct: 23, freshness: 60,
                                   source: "Fixture")]
        bad.monitors = MonitorsWidgetData(checks: [
            MonitorsWidgetRow(project: "Relay-api", url: "https://relay.example.test/health",
                              status: "down", latency_ms: 0)], deploys: [])
        bad.due = HomeDueSummary(soonCount: 3, overdueCount: 1,
                                 next: .init(project: "Nimbus", title: "Launch checklist",
                                             when: "2 days overdue", days: -2))
        let badSource = NeedsYouSource.ok(homeBadDayWire())

        // QUIET DAY: nothing waiting, nothing running, no abnormal source.
        let quietModel = homeScaleModel(attention: [], active: [])
        var quiet = HomeFleetFixture()
        quiet.runs = []; quiet.approvals = []; quiet.inbox = []; quiet.stalled = []
        quiet.reminders = []; quiet.messages = []
        quiet.repos = ReposWidgetEnvelope(repos: [], summary: ReposWidgetSummary(
            total: 56, git: 52, dirty: 51, ahead: 9, behind: 0, extra_branches: 52))
        quiet.machine = MachineWidgetData(
            pressure: MachineWidgetPressure(load_per_core: 0.2, mem_used_pct: 48, saturated: false, top: []),
            clis: [MachineWidgetRow(name: "claude", installed: "2.1", latest: "2.1", behind: false, status: "ok")])
        quiet.usage = [FleetUsageRow(provider: "claude", account: "default", kind: "subscription",
                                     window: "5h", evidence: "reported", used_pct: 11, freshness: 60,
                                     source: "Fixture")]
        quiet.due = HomeDueSummary(soonCount: 0, overdueCount: 0,
                                   next: .init(project: "Nimbus", title: "Launch checklist",
                                               when: "in 8 days", days: 8))

        // FAILED SOURCES: the Needs you read failed (last good rows kept and
        // marked), and the queue, quota, git and machine reads failed too.
        let failModel = homeScaleModel(attention: [("Sampleform", "investigate failing check: container")],
                                       active: [])
        var fail = HomeFleetFixture()
        fail.runs = []; fail.approvals = []
        fail.failedSources = ["queue", "usage", "repos", "machine", "monitors"]
        let failSource = NeedsYouSource.failed(
            last: Array(homeBadDayWire().prefix(2)), lastAt: Date(timeIntervalSince1970: 1_747_396_000),
            message: "the command failed")

        // FALLBACK PATH (a binary without `inbox --next`, which is every
        // install until the Go side lands): rows from the older `inbox` and
        // `stalled` verbs. The stalled rows carry a raw shell command in
        // `suggestion`; the render must show plain sentences instead.
        let fbInbox = try! JSONDecoder().decode(InboxWidgetEnvelope.self, from: Data(#"""
        {"items":[
         {"kind":"approval","urgency":100,"project":"Nimbus","title":"Run focused tests","detail":"Tool approval needed","ref":"ap-1","action":"approve-tool ap-1","age":"12m"},
         {"kind":"run","urgency":50,"project":"Relay-api","title":"bump the HTTP client","detail":"failed: exit 1","ref":"run-3","action":"queue --receipts","age":"2h"}]}
        """#.utf8))
        let fbStalled = try! JSONDecoder().decode(StalledWidgetEnvelope.self, from: Data(#"""
        {"stalled":[
         {"project":"Harvest","owned":false,"idle":"5h","suggestion":"adopt this session from the command line","session_id":"s-9"},
         {"project":"Mesa-api","owned":true,"idle":"1h 22m","suggestion":"nudge this session from the command line","session_id":"s-4"}]}
        """#.utf8))
        let fallbackSource = NeedsYouSource.fallback(
            NeedsYouBuilder.fallbackWire(inbox: fbInbox.items ?? [], stalled: fbStalled.stalled ?? []))

        // REAL --next SHAPE with one failed source and muted rows: the list is
        // kept, the failure is named, and an empty list would never read as
        // "Nothing needs you".
        let nextFailed = NeedsYouSource.next(Array(homeBadDayWire().prefix(3)), failed: ["runs"], muted: 2)
        let nextFailedEmpty = NeedsYouSource.next([], failed: ["approvals", "stalled"], muted: 0)

        // ACTIVE WORKSPACE with nothing of its own but approvals waiting in
        // other workspaces: the quiet sentence must be scoped, never an all-clear.
        let otherWsEmpty = NeedsYouSource.next([], failed: [], muted: 0, otherWorkspaces: 3)
        let otherWsRows = NeedsYouSource.next(Array(homeBadDayWire().prefix(2)), failed: [], muted: 0,
                                              otherWorkspaces: 3)

        var out: [HomeRedesignCase] = []
        for dark in [true, false] {
            let tag = dark ? "dark" : "light"
            out.append(HomeRedesignCase(name: "home-redesign-other-workspaces-quiet-\(tag)", size: CGSize(width: 860, height: 760)) {
                overview(quietModel, quiet, otherWsEmpty, live: 0, dark: dark) })
            out.append(HomeRedesignCase(name: "home-redesign-other-workspaces-rows-\(tag)", size: CGSize(width: 860, height: 900)) {
                overview(badModel, bad, otherWsRows, live: 2, dark: dark) })
        }
        out.append(HomeRedesignCase(name: "home-redesign-next-failed-source-dark", size: CGSize(width: 860, height: 820)) {
            overview(badModel, bad, nextFailed, live: 2, dark: true) })
        out.append(HomeRedesignCase(name: "home-redesign-next-failed-empty-dark", size: CGSize(width: 860, height: 700)) {
            overview(quietModel, quiet, nextFailedEmpty, live: 0, dark: true) })
        for dark in [true, false] {
            let tag = dark ? "dark" : "light"
            out.append(HomeRedesignCase(name: "home-redesign-fallback-\(tag)", size: CGSize(width: 860, height: 1000)) {
                overview(badModel, bad, fallbackSource, live: 2, dark: dark) })
        }
        out.append(HomeRedesignCase(name: "home-redesign-fallback-quiet-dark", size: CGSize(width: 860, height: 760)) {
            overview(quietModel, quiet, .fallback([]), live: 0, dark: true) })
        for dark in [true, false] {
            let tag = dark ? "dark" : "light"
            out.append(HomeRedesignCase(name: "home-redesign-bad-\(tag)", size: CGSize(width: 860, height: 1180)) {
                overview(badModel, bad, badSource, live: 2, dark: dark) })
            out.append(HomeRedesignCase(name: "home-redesign-quiet-\(tag)", size: CGSize(width: 860, height: 760)) {
                overview(quietModel, quiet, .ok([]), live: 0, dark: dark) })
            out.append(HomeRedesignCase(name: "home-redesign-failed-\(tag)", size: CGSize(width: 860, height: 900)) {
                overview(failModel, fail, failSource, live: 0, dark: dark) })
        }
        // Retained quota after a failed usage read: the header must say stale and its age.
        var staleQuota = quiet
        staleQuota.usage = [FleetUsageRow(provider: "claude", account: "default", kind: "subscription",
                                          window: "5h", evidence: "reported", used_pct: 91, freshness: 720,
                                          source: "Fixture", cache_state: "stale")]
        for dark in [true, false] {
            let tag = dark ? "dark" : "light"
            out.append(HomeRedesignCase(name: "home-redesign-quota-stale-\(tag)", size: CGSize(width: 860, height: 760)) {
                overview(quietModel, staleQuota, .ok([]), live: 0, dark: dark) })
        }
        out.append(HomeRedesignCase(name: "home-redesign-startwork-dark", size: CGSize(width: 860, height: 1180)) {
            overview(badModel, bad, badSource, live: 2, startOpen: true, dark: true) })
        return out
    }

    static func renderHomeRedesign(into dir: String) {
        for c in homeRedesignCases() {
            shot(c.name, into: dir, size: c.size) { c.make() }
        }
    }
}

/// Snapshot-only caller of the same native container used by ChatTabBarHost.
/// An explicit mode keeps the fixture deterministic without preference writes.
private struct ChatTabRedesignSnapshot: NSViewRepresentable {
    let items: [ChatTabStrip.Item]
    let iconsOnly: Bool
    var selectedIndex: Int = 0
    var dark: Bool = true

    func makeNSView(context: Context) -> ChatTabBarContainerView { ChatTabBarContainerView() }
    func updateNSView(_ view: ChatTabBarContainerView, context: Context) {
        view.apply(items: items, selected: items.indices.contains(selectedIndex) ? items[selectedIndex].id : (items.first?.id ?? 0),
            paneKey: "snapshot-chat-tab-redesign",
            accent: .systemPurple, style: .glass, dark: dark, canStartDrag: false,
            onSelect: { _ in }, onClose: { _ in }, onAdd: {}, closable: { _ in true },
            onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil }, iconsOnly: iconsOnly)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ChatTabBarContainerView, context: Context) -> CGSize? {
        // The container needs the PARENT's actual available width (not a
        // content-hugging one) to decide fit/compress/scroll internally --
        // the whole point of this file's fix (see the type doc comment on
        // `ChatTabBarHost`). A nil/unspecified proposal (an unusual host,
        // e.g. a bare off-screen measurement) falls back to the chip row's
        // own fitting width plus the always-reserved "+" button.
        //
        // HEIGHT reads `nsView.bar.fittingSize`, NOT `nsView.fittingSize`:
        // the container itself has no Auto Layout constraints tying its own
        // size to its content (its subviews are positioned by raw frame
        // math in `reflow()`), so its OWN fittingSize is meaningless: the
        // real, style-dependent row height (28pt `.underline`, 34pt
        // `.glass`) only exists on the chip stack itself.
        let barFitting = nsView.bar.fittingSize
        let width = proposal.width ?? (barFitting.width + ChatTabBarContainerView.addButtonReservedWidth)
        return CGSize(width: width, height: max(ChatTabBarContainerView.barHeight, barFitting.height))
    }
}


extension Snapshot {
    /// Settings > Agents install wizard: the row list and the confirm sheet
    /// body, from fixture rows (no CLI, no network).
    /// The agent picker's rows, built by the SAME `AgentPickerMenu.items` the
    /// composer menus open with, drawn as a panel. An NSMenu cannot render
    /// off-screen, so this is the row data and wording (labels, subtitles,
    /// "not installed", the Show all toggle), not a capture of the native
    /// menu chrome. Fixture install evidence: Gemini missing, the rest
    /// present, Claude selected.
    static func renderAgentPickerSamples(into dir: String) {
        let installed: (String) -> Bool? = { $0 == "gemini" ? false : true }
        func panel(_ title: String, showAll: Bool, selected: String) -> some View {
            let rows = AgentPickerMenu.items(preferencesRaw: "", selected: selected, showAll: showAll,
                                             installed: installed) { _ in }
            return VStack(alignment: .leading, spacing: 0) {
                Text(title).font(.caption).foregroundStyle(.secondary).padding(.bottom, 8)
                VStack(alignment: .leading, spacing: 0) {
                    Text("Agent").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                        .padding(.horizontal, 12).padding(.vertical, 6)
                    ForEach(Array(rows.enumerated()), id: \.offset) { _, item in
                        if item.isSeparator {
                            Divider().padding(.vertical, 4)
                        } else {
                            HStack(alignment: .top, spacing: 6) {
                                Text(item.checked ? "\u{2713}" : " ").frame(width: 14)
                                VStack(alignment: .leading, spacing: 1) {
                                    Text(item.title).font(.system(size: 13))
                                    if let sub = item.subtitle {
                                        Text(sub).font(.system(size: 11)).foregroundStyle(.secondary)
                                    }
                                }
                            }
                            .padding(.horizontal, 12).padding(.vertical, 3)
                        }
                    }
                }
                .padding(.vertical, 6)
                .frame(width: 380, alignment: .leading)
                .background(RoundedRectangle(cornerRadius: 8).fill(Color(nsColor: .controlBackgroundColor)))
                .overlay(RoundedRectangle(cornerRadius: 8).stroke(Color.secondary.opacity(0.3)))
            }
            .padding(16)
        }
        shot("00z-agent-picker-default", into: dir, size: CGSize(width: 420, height: 330)) {
            panel("Default: installed agents only", showAll: false, selected: "claude")
        }
        shot("00z-agent-picker-show-all", into: dir, size: CGSize(width: 420, height: 380)) {
            panel("Show all agents on (Gemini marked not installed)", showAll: true, selected: "claude")
        }
        shot("00z-agent-picker-current-missing", into: dir, size: CGSize(width: 420, height: 380)) {
            panel("Tab already uses Gemini: shown even though missing", showAll: false, selected: "gemini")
        }
        renderChatOptionsMenuSamples(into: dir)
    }

    /// The chat options menu: its short root and each submenu, drawn from the
    /// SAME `ComposerProviderPill.menuItems` the composer opens with. Row data
    /// and wording, not native menu chrome (an NSMenu cannot render off-screen).
    static func renderChatOptionsMenuSamples(into dir: String) {
        let state = ClaudeModelCatalog.shared, saved = state.snapshotForTesting()
        state.resetForTesting(directory: nil)
        defer { state.restoreForTesting(saved) }
        let ids = ["claude-fable-5-2", "claude-opus-4-1-20250805", "claude-opus-4-5", "claude-sonnet-4-5",
                   "claude-haiku-4-5", "claude-3-7-sonnet-20250219", "fixture-custom-model"]
        _ = state.accept(Data((#"{"catalog":["# + ids.map { #"{"id":"\#($0)"}"# }.joined(separator: ",") + "]}").utf8))
        func context(_ agent: String, model: String) -> ComposerProviderPill.MenuContext {
            var c = ComposerProviderPill.MenuContext(agent: agent, model: model, account: "default", preferencesRaw: "")
            c.profileItems = [
                .init(title: "default", checked: true, action: {}),
                .init(title: "work (after current turn)", action: {}),
                .separator,
                .init(title: "New chats", isHeader: true),
                .init(title: "Use default as the default for new chats", action: {}),
                .separator,
                .init(title: "Account & sign-in\u{2026}", action: {}),
            ]
            c.mode = .constant("default")
            c.chat = CommandemChat()
            c.effort = .constant("high")
            c.canHandoff = true
            c.onHandoff = { _ in }
            c.supportsCustomModel = true
            c.installed = { $0 == "gemini" ? false : true }
            return c
        }
        func panel(_ title: String, _ rows: [DeferredMenu.Item]) -> some View {
            VStack(alignment: .leading, spacing: 0) {
                Text(title).font(.caption).foregroundStyle(.secondary).padding(.bottom, 8)
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(rows.enumerated()), id: \.offset) { _, item in
                        if item.isSeparator {
                            Divider().padding(.vertical, 4)
                        } else if item.isHeader {
                            Text(item.title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                                .padding(.horizontal, 12).padding(.vertical, 5)
                        } else if item.customView != nil {
                            Text("[\(item.title) slider]").font(.system(size: 12)).foregroundStyle(.secondary)
                                .padding(.horizontal, 32).padding(.vertical, 6)
                        } else {
                            HStack(alignment: .top, spacing: 6) {
                                Text(item.checked ? "\u{2713}" : " ").frame(width: 14)
                                VStack(alignment: .leading, spacing: 1) {
                                    Text(item.title).font(.system(size: 13))
                                        .foregroundStyle(item.disabled ? .secondary : .primary)
                                    if let sub = item.subtitle {
                                        Text(sub).font(.system(size: 11)).foregroundStyle(.secondary)
                                    }
                                }
                                Spacer(minLength: 8)
                                if item.submenu != nil { Text("\u{25B8}").foregroundStyle(.secondary) }
                            }
                            .padding(.horizontal, 12).padding(.vertical, 3)
                        }
                    }
                }
                .padding(.vertical, 6)
                .frame(width: 400, alignment: .leading)
                .background(RoundedRectangle(cornerRadius: 8).fill(Color(nsColor: .controlBackgroundColor)))
                .overlay(RoundedRectangle(cornerRadius: 8).stroke(Color.secondary.opacity(0.3)))
            }
            .padding(16)
        }
        let claude = ComposerProviderPill.menuItems(context("claude", model: "claude-opus-4-1-20250805"))
        shot("00z-chat-options-root-\(ChatAgentPrefs.label("claude").lowercased())", into: dir, size: CGSize(width: 440, height: 560)) {
            panel("Root, \(ChatAgentPrefs.label("claude")), a pinned model selected (\(claude.count) rows)", claude)
        }
        func sub(_ prefix: String) -> [DeferredMenu.Item] { claude.first { $0.title.hasPrefix(prefix) }?.submenu ?? [] }
        shot("00z-chat-options-pinned", into: dir, size: CGSize(width: 440, height: 520)) {
            panel("Pinned versions", sub("Pinned versions"))
        }
        shot("00z-chat-options-effort", into: dir, size: CGSize(width: 440, height: 260)) {
            panel("Effort: High", sub("Effort:"))
        }
        shot("00z-chat-options-agent", into: dir, size: CGSize(width: 440, height: 440)) {
            panel("Agent: \(ChatAgentPrefs.label("claude"))", sub("Agent:"))
        }
        shot("00z-chat-options-account", into: dir, size: CGSize(width: 440, height: 240)) {
            panel("Account: default", sub("Account:"))
        }
        shot("00z-chat-options-access", into: dir, size: CGSize(width: 440, height: 220)) {
            panel("Access", sub("Access:"))
        }
        var many = context("gemini", model: "default")
        var config = AgentModelCatalogConfig()
        var provider = AgentModelCatalogConfig.Provider()
        provider.customModels = (1...12).map { "fixture-model-\($0)" }
        config.providers["gemini"] = provider
        many.preferencesRaw = AgentModelPreferences.encode(config)
        let gemini = ComposerProviderPill.menuItems(many)
        shot("00z-chat-options-root-gemini", into: dir, size: CGSize(width: 440, height: 480)) {
            panel("Root, Gemini, 12 models: first 8, then More models", gemini)
        }
    }

    static func renderAgentInstallSamples(into dir: String) {
        func row(_ id: String, _ label: String, _ support: String, _ note: String, _ method: String,
                 installed: Bool, version: String? = nil, onPath: Bool = true, account: String = "not_applicable",
                 signIn: Bool = false) -> AgentInstallWire.Row {
            AgentInstallWire.Row(id: id, label: label, support: support, supportNote: note, docsURL: "https://example.test",
                installMethod: method, installed: installed, binary: installed ? "/usr/local/bin/\(id)" : nil, onPath: onPath,
                version: version, versionState: installed ? "ok" : "missing", accountState: account, accountDetail: nil,
                expectedLocation: nil, installSource: nil, signInCommand: signIn ? "commandem model --agent \(id) --sign-in" : nil)
        }
        let rows = [
            row("alpha", "Alpha Agent", "full", "Chat, autopilot, approvals and the guardrail floor all work through Commandem.", "npm",
                installed: true, version: "2.0.0", account: "ok", signIn: true),
            row("beta", "Beta Agent", "full", "Chat and approvals work; account status is local configuration only.", "npm",
                installed: true, version: "0.59.1", account: "unknown", signIn: true),
            row("gamma", "Gamma Build", "experimental", "Experimental: interactive chat with approvals only; no autopilot, resume or steering.", "npm",
                installed: false),
            row("delta", "Delta", "open-only", "Commandem opens it in a terminal; it does not drive it.", "script", installed: true,
                version: "1.2.3", onPath: false),
            row("epsilon", "Epsilon", "full", "Chat works with native headless permissions; it updates itself.", "manual", installed: false),
        ]
        let plan = AgentInstallPlan(agentID: "gamma", label: "Gamma Build", install: AgentInstallWire.Install(
            agent: "gamma", method: "script", source: "https://example.test/install.sh", version: nil,
            sha256: "9f2c4b1ad03e77c5a1b6e8d0f3a49c7255b0e1d8c6a34f9172ae5d0b8c31f4e6", sizeBytes: 18342,
            command: ["/bin/sh", "<downloaded https://example.test/install.sh>"], rollback: ["rm", "/Users/you/.local/bin/gamma"],
            publisherNote: nil, result: "planned", failureDetail: nil, pathNote: "Installs to ~/.local/bin/gamma; no shell profile is edited.",
            receipt: nil, signInCommand: nil))
        shot("00z-agent-install-rows", into: dir, size: CGSize(width: 640, height: 460)) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(rows) { r in
                    AgentInstallRow(row: r, busy: false, notice: r.id == "delta" ? "Installed. Note: not on PATH." : nil,
                                    install: {}, signIn: {}, recheck: {})
                    Divider()
                }
            }
            .padding(16)
            .background(Color(nsColor: .windowBackgroundColor))
        }
        shot("00z-agent-install-plan", into: dir, size: CGSize(width: 520, height: 400)) {
            AgentInstallPlanSheet(plan: plan, confirming: false, cancel: {}, confirm: {})
                .background(Color(nsColor: .windowBackgroundColor))
        }
    }
}


/// Snapshot harness instrument: the process's phys_footprint (what the kernel
/// charges the renderer), read without allocating. Used only when
/// COMMANDEM_SNAPSHOT_RSS_LOG is set.
enum SnapshotFootprint {
    private final class Weak { weak var host: NSHostingView<AnyView>?; init(_ h: NSHostingView<AnyView>) { host = h } }
    nonisolated(unsafe) private static var tracked: [Weak] = []
    static func track(_ host: NSHostingView<AnyView>) { tracked.append(Weak(host)) }
    /// How many hosting views from earlier cases are still alive (a leak if it grows).
    static var liveHosts: Int { tracked.reduce(0) { $0 + ($1.host == nil ? 0 : 1) } }
    static func bytes() -> UInt64 {
        var info = task_vm_info_data_t()
        var count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<integer_t>.size)
        let kr = withUnsafeMutablePointer(to: &info) {
            $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
                task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count)
            }
        }
        return kr == KERN_SUCCESS ? info.phys_footprint : 0
    }

    static func append(_ line: String, to path: String) {
        guard let data = line.data(using: .utf8) else { return }
        if let h = FileHandle(forWritingAtPath: path) {
            h.seekToEndOfFile(); h.write(data); try? h.close()
        } else {
            FileManager.default.createFile(atPath: path, contents: data)
        }
    }
}


extension Snapshot {
    /// Checks tab tiles for the newest real gate (Mission m-8440db10): a fresh
    /// nightly pass, a failing slot-run, and only-stale. Fixture data only.
    static func renderChecksGateTiles(into dir: String) {
        let now = Date()
        func tiles(_ c: ControlCheck) -> [OverviewTile] {
            var s = ControlPaneState(hasManifest: true)
            s.check = c
            return ControlTiles.checks(s, now: now)
        }
        let cases: [(String, [OverviewTile])] = [
            ("fresh-nightly", tiles(ControlCheck(ok: true, failing: [], startedAt: now.addingTimeInterval(-3 * 3600), source: "nightly"))),
            ("failing-test-run", tiles(ControlCheck(ok: false, failing: ["test run"], startedAt: now.addingTimeInterval(-1800), source: "slot-run"))),
            ("stale-only", tiles(ControlCheck(ok: false, failing: [], startedAt: now.addingTimeInterval(-70 * 86400), passing: 3, source: "check", stale: true))),
        ]
        for (name, t) in cases {
            shot("checks-gates-\(name)", into: dir, size: CGSize(width: 760, height: 190)) {
                ProjectTileGrid(tiles: t).padding(Space.sm)
            }
        }
    }
}
#endif

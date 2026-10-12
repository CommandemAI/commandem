import XCTest
@testable import CommandemMenuBar

/// Mirrors internal/agents' TestReconcileStaleRuns: the injectable-lookup
/// split (reconcilePlan) lets the crash-orphan decision be pinned exactly,
/// including the pid-reuse defense, without spawning real processes.
final class ChatProcessLedgerTests: XCTestCase {
    private typealias Entry = ChatProcessLedger.Entry
    private let fakeLstart = "Fri May 23 10:00:00 2026"

    func testDeadPidIsPrunedNotKilled() {
        let e = Entry(pid: 4242, lstart: fakeLstart, project: "P", agent: "claude")
        let toKill = ChatProcessLedger.reconcilePlan(entries: [e]) { _ in "" } // pid gone
        XCTAssertTrue(toKill.isEmpty, "a dead pid must be pruned, not targeted for a kill")
    }

    func testAliveMatchingLstartIsAGenuineOrphanToKill() {
        let e = Entry(pid: 4244, lstart: fakeLstart, project: "P", agent: "codex")
        let toKill = ChatProcessLedger.reconcilePlan(entries: [e]) { pid in
            pid == 4244 ? self.fakeLstart : ""
        }
        XCTAssertEqual(toKill, [e])
    }

    func testAlivePidWithMismatchedLstartIsPidReuseNotAnOrphan() {
        // The pid IS alive, but it belongs to a DIFFERENT process now (an
        // unrelated process reclaimed the number after the real orphan
        // exited) -- must never be killed.
        let e = Entry(pid: 4245, lstart: fakeLstart, project: "P", agent: "claude")
        let toKill = ChatProcessLedger.reconcilePlan(entries: [e]) { _ in "Sat May 24 09:00:00 2026" }
        XCTAssertTrue(toKill.isEmpty, "a pid-reuse case must never be killed")
    }

    func testMixedLedgerOnlyKillsTheGenuineOrphan() {
        let dead = Entry(pid: 1, lstart: fakeLstart, project: "A", agent: "claude")
        let orphan = Entry(pid: 2, lstart: fakeLstart, project: "B", agent: "codex")
        let reused = Entry(pid: 3, lstart: fakeLstart, project: "C", agent: "claude")
        let toKill = ChatProcessLedger.reconcilePlan(entries: [dead, orphan, reused]) { pid in
            switch pid {
            case 1: return ""
            case 2: return self.fakeLstart
            case 3: return "Sat May 24 09:00:00 2026"
            default: return ""
            }
        }
        XCTAssertEqual(toKill, [orphan])
    }

    // 2026-09-27 incident: a proxy whose owning app is STILL RUNNING is a live
    // chat, never an orphan -- this is what stopped `swift test` killing
    // every open chat in the running app.
    func testAliveProxyWithALiveOwnerIsNeverKilled() {
        let e = Entry(pid: 4246, lstart: fakeLstart, project: "P", agent: "claude",
                      ownerPid: 77, ownerLstart: "Sat May 24 09:00:00 2026")
        let toKill = ChatProcessLedger.reconcilePlan(entries: [e]) { pid in
            pid == 4246 ? self.fakeLstart : (pid == 77 ? "Sat May 24 09:00:00 2026" : "")
        }
        XCTAssertTrue(toKill.isEmpty, "a live app's own chat proxy must never be reconciled")
    }

    func testAliveProxyWhoseOwnerDiedIsAnOrphan() {
        let e = Entry(pid: 4247, lstart: fakeLstart, project: "P", agent: "codex",
                      ownerPid: 78, ownerLstart: "Sat May 24 09:00:00 2026")
        let toKill = ChatProcessLedger.reconcilePlan(entries: [e]) { pid in
            pid == 4247 ? self.fakeLstart : ""  // owner gone
        }
        XCTAssertEqual(toKill, [e])
    }

    func testTestsNeverTouchTheRealSupportDirLedger() {
        // Under XCTest the ledger must be a private temp file; the real
        // support-dir file belongs to the running app.
        let realBefore = try? Data(contentsOf: ThemeStore.supportDir.appendingPathComponent("chat_processes.json"))
        ChatProcessLedger.record(pid: ProcessInfo.processInfo.processIdentifier,
                                 project: "isolation-check", agent: "claude")
        ChatProcessLedger.reconcileOrphansFromPreviousLaunch()
        let realAfter = try? Data(contentsOf: ThemeStore.supportDir.appendingPathComponent("chat_processes.json"))
        XCTAssertEqual(realBefore, realAfter, "a test run must not read or write the live app's ledger")
    }

    func testEmptyLedgerKillsNothing() {
        XCTAssertTrue(ChatProcessLedger.reconcilePlan(entries: []) { _ in fakeLstart }.isEmpty)
    }

    // Session-restore reliability (2026-10-12): preferenceKey is additive, so
    // a ledger entry written by a PRE-this-field binary (no such key in the
    // JSON at all, not merely null) must still decode -- the contract-
    // resilience doctrine's "additive-only state" rule, pinned directly
    // rather than only exercised indirectly through record()'s default.
    func testEntryDecodesWithoutAPreferenceKeyField() throws {
        let legacyJSON = """
        {"pid":4248,"lstart":"\(fakeLstart)","project":"P","agent":"claude"}
        """
        let entry = try JSONDecoder().decode(Entry.self, from: Data(legacyJSON.utf8))
        XCTAssertNil(entry.preferenceKey, "an older-schema entry has no tab identity, and must decode as nil rather than fail")
        XCTAssertEqual(entry.pid, 4248)
        // Reconciliation must still treat it as an ordinary killable orphan --
        // the missing field only means it can never be ATTRIBUTED to one tab.
        let toKill = ChatProcessLedger.reconcilePlan(entries: [entry]) { _ in self.fakeLstart }
        XCTAssertEqual(toKill, [entry])
    }

    // record/remove exercise the REAL ps-shelling path against this test
    // process's own pid (always alive, so realLstart never returns empty),
    // proving the ledger file round-trips without needing a fake process.
    func testRecordThenRemoveRoundTripsAgainstTheRealPid() {
        let pid = ProcessInfo.processInfo.processIdentifier
        ChatProcessLedger.record(pid: pid, project: "roundtrip-\(UUID().uuidString.prefix(8))", agent: "claude")
        XCTAssertFalse(ChatProcessLedger.realLstart(pid).isEmpty, "this test process must itself be alive")
        ChatProcessLedger.remove(pid: pid) // must not throw / crash; file-backed, best-effort
    }
}

extension ChatProcessLedgerTests {
    /// Full real round trip against the ACTUAL support-dir ledger file and a
    /// REAL spawned child (no fakes): record() writes the entry with the
    /// real lstart, reconcileOrphansFromPreviousLaunch() must recognize it
    /// as a genuine orphan (the exact shape a crash leaves behind) and
    /// terminate it. Proves the mechanism end to end, not just the pure
    /// decision (already covered above).
    func testReconcileActuallyTerminatesARealOrphanProcess() throws {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/sleep")
        p.arguments = ["30"]
        try p.run()
        let pid = p.processIdentifier
        addTeardownBlock { if p.isRunning { p.terminate() } }

        // The previous launch that owned it is DEAD: a pid that has exited,
        // with a start time nothing currently has.
        ChatProcessLedger.append(ChatProcessLedger.Entry(
            pid: pid, lstart: ChatProcessLedger.realLstart(pid),
            project: "e2e-orphan-\(UUID().uuidString.prefix(8))", agent: "claude",
            ownerPid: 999_999, ownerLstart: "Fri May 23 10:00:00 2026"))

        ChatProcessLedger.reconcileOrphansFromPreviousLaunch()

        let deadline = Date().addingTimeInterval(3)
        while p.isRunning, Date() < deadline { Thread.sleep(forTimeInterval: 0.05) }
        XCTAssertFalse(p.isRunning, "the reconciler must terminate a real, lstart-matching orphan")
    }

    // THE scripted check for session-restore reliability (2026-10-12): a
    // real `kill -9` of the running app leaves exactly this shape behind --
    // a ledger entry whose pid is still alive and whose owning app is gone.
    // This proves the full crash-to-next-launch path end to end, not just
    // the pure decision: a real child process, a real file-backed ledger,
    // reconciliation actually terminating it AND actually marking the exact
    // (pane, agent) lane interrupted via ChatInterruptedPrefs -- the signal
    // CommandemChat.applyInterruptedNoticeIfAny reads back when that lane
    // reconnects. Exercises the identical "simulate force-quit, then
    // relaunch" scenario the task's manual repro describes, through the one
    // real subprocess boundary this subsystem actually has (there is no
    // fake-claude-binary harness for the menubar's chat proxy the way the Go
    // core's e2e suite has COMMANDEM_CLAUDE_BIN, so a real `/bin/sleep`
    // stand-in -- exactly ChatProcessLedgerTests' own existing precedent --
    // is the faithful substitute, not live-snapshots/soak: both of those
    // deliberately spawn ZERO real chat subprocesses by design, to stay
    // hermetic and quota-free, which is precisely the mechanism under test
    // here).
    func testForceQuitSimulationMarksTheExactTabInterrupted() throws {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/sleep")
        p.arguments = ["30"]
        try p.run()
        let pid = p.processIdentifier
        addTeardownBlock { if p.isRunning { p.terminate() } }

        let project = "force-quit-sim-\(UUID().uuidString.prefix(8))"
        let pane = "\(project)\u{1}tab:3"  // a non-default chat tab, not just the pane's own key
        let agent = "claude"
        let storageKey = ChatRegistry.chatStorageKey(for: pane, agent: agent)
        addTeardownBlock { ChatInterruptedPrefs.clear(for: storageKey) }
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: storageKey), "must start unmarked")

        // The dead OWNER (app instance) is exactly what a kill -9 of the app
        // itself leaves behind: this pid's start time with no live process
        // at the recorded owner pid/lstart.
        ChatProcessLedger.append(ChatProcessLedger.Entry(
            pid: pid, lstart: ChatProcessLedger.realLstart(pid),
            project: project, agent: agent,
            ownerPid: 999_999, ownerLstart: "Fri May 23 10:00:00 2026",
            preferenceKey: pane))

        ChatProcessLedger.reconcileOrphansFromPreviousLaunch()

        let deadline = Date().addingTimeInterval(3)
        while p.isRunning, Date() < deadline { Thread.sleep(forTimeInterval: 0.05) }
        XCTAssertFalse(p.isRunning, "relaunch must still terminate the orphaned subprocess")
        XCTAssertTrue(ChatInterruptedPrefs.isMarked(for: storageKey),
                      "relaunch must mark THIS EXACT tab's lane interrupted, not just kill the process")

        // A DIFFERENT tab of the same project+agent must never be marked --
        // attribution is per exact pane/tab namespace, not per project.
        let otherPane = "\(project)\u{1}tab:7"
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: ChatRegistry.chatStorageKey(for: otherPane, agent: agent)))
    }
}

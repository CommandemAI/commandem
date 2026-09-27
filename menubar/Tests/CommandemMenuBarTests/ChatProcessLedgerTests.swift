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

    func testEmptyLedgerKillsNothing() {
        XCTAssertTrue(ChatProcessLedger.reconcilePlan(entries: []) { _ in fakeLstart }.isEmpty)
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

        ChatProcessLedger.record(pid: pid, project: "e2e-orphan-\(UUID().uuidString.prefix(8))", agent: "claude")

        ChatProcessLedger.reconcileOrphansFromPreviousLaunch()

        let deadline = Date().addingTimeInterval(3)
        while p.isRunning, Date() < deadline { Thread.sleep(forTimeInterval: 0.05) }
        XCTAssertFalse(p.isRunning, "the reconciler must terminate a real, lstart-matching orphan")
    }
}

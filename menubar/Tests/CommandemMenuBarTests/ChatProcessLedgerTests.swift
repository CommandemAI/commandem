import XCTest
import Foundation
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

    // ownedLiveEntries pure-decision matrix (recoverFromFreeze's cleanup):
    // the owner-scoped replacement for the 2026-10-12 blind `pkill -f
    // "commandem chat"` incident. Every case the hang-recovery audit
    // explicitly asked for (two app owners, standalone CLI proxies, reused
    // pids, missing ownership, failed signaling) is covered here or in the
    // real-subprocess test below.
    private let myLstart = "Sat Oct 13 00:00:00 2026"
    private let myPid: Int32 = 500

    func testOwnedAliveMatchingIsSelected() {
        let e = Entry(pid: 4300, lstart: fakeLstart, project: "P", agent: "claude",
                      ownerPid: myPid, ownerLstart: myLstart)
        let mine = ChatProcessLedger.ownedLiveEntries(entries: [e], selfPid: myPid, selfLstart: myLstart) {
            $0 == 4300 ? self.fakeLstart : ""
        }
        XCTAssertEqual(mine, [e], "this instance's own live proxy must be selected")
    }

    // "Two app owners with identical proxy command lines" (audit's own
    // phrasing): a DIFFERENT app instance's proxy must never be selected,
    // regardless of what its command line looks like -- the selector never
    // inspects argv at all, only the recorded owner identity.
    func testForeignOwnerIsNeverSelectedEvenWhenAlive() {
        let e = Entry(pid: 4301, lstart: fakeLstart, project: "P", agent: "claude",
                      ownerPid: 999, ownerLstart: "Sat Oct 13 00:00:01 2026")
        let mine = ChatProcessLedger.ownedLiveEntries(entries: [e], selfPid: myPid, selfLstart: myLstart) {
            $0 == 4301 ? self.fakeLstart : ""
        }
        XCTAssertTrue(mine.isEmpty, "a foreign app instance's proxy must never be reaped")
    }

    // A standalone CLI `commandem chat` session (never spawned by any app
    // instance) has no owner recorded at all -- must be left alone, never
    // treated as "this instance's" by default.
    func testMissingOwnershipIsNeverSelected() {
        let e = Entry(pid: 4302, lstart: fakeLstart, project: "P", agent: "codex")
        let mine = ChatProcessLedger.ownedLiveEntries(entries: [e], selfPid: myPid, selfLstart: myLstart) {
            $0 == 4302 ? self.fakeLstart : ""
        }
        XCTAssertTrue(mine.isEmpty, "a standalone CLI proxy with no recorded owner must never be reaped")
    }

    // The proxy pid is alive, but a DIFFERENT, unrelated process reclaimed
    // that number after the real proxy exited -- the owner match alone is
    // not enough; the proxy's own start time must also still match.
    func testReusedProxyPidIsNeverSelectedDespiteMatchingOwner() {
        let e = Entry(pid: 4303, lstart: fakeLstart, project: "P", agent: "claude",
                      ownerPid: myPid, ownerLstart: myLstart)
        let mine = ChatProcessLedger.ownedLiveEntries(entries: [e], selfPid: myPid, selfLstart: myLstart) { _ in
            "Sat Oct 13 00:00:02 2026" // alive, but not THIS proxy
        }
        XCTAssertTrue(mine.isEmpty, "a reused proxy pid must never be reaped")
    }

    // The owner pid matches, but its recorded start time does not -- an
    // unrelated process has since reclaimed what used to be this app
    // instance's pid. Must never be mistaken for "mine".
    func testReusedOwnerPidIsNeverSelectedDespiteMatchingPid() {
        let e = Entry(pid: 4304, lstart: fakeLstart, project: "P", agent: "claude",
                      ownerPid: myPid, ownerLstart: "Sat Oct 13 00:00:03 2026")
        let mine = ChatProcessLedger.ownedLiveEntries(entries: [e], selfPid: myPid, selfLstart: myLstart) {
            $0 == 4304 ? self.fakeLstart : ""
        }
        XCTAssertTrue(mine.isEmpty, "an owner-pid-reuse case must never be reaped")
    }

    // A dead proxy (already exited on its own) must be left for ordinary
    // reconciliation, never "signaled" -- there's nothing there to signal.
    func testDeadProxyIsNeverSelectedEvenIfOwnedByMe() {
        let e = Entry(pid: 4305, lstart: fakeLstart, project: "P", agent: "claude",
                      ownerPid: myPid, ownerLstart: myLstart)
        let mine = ChatProcessLedger.ownedLiveEntries(entries: [e], selfPid: myPid, selfLstart: myLstart) { _ in "" }
        XCTAssertTrue(mine.isEmpty, "a pid that has already exited must never be targeted")
    }

    func testEmptySelfLstartSelectsNothing() {
        // A failed self-lookup must never be treated as "matches everything".
        let e = Entry(pid: 4306, lstart: fakeLstart, project: "P", agent: "claude",
                      ownerPid: myPid, ownerLstart: myLstart)
        let mine = ChatProcessLedger.ownedLiveEntries(entries: [e], selfPid: myPid, selfLstart: "") {
            $0 == 4306 ? self.fakeLstart : ""
        }
        XCTAssertTrue(mine.isEmpty)
    }

    // The full mixed ledger: one genuinely mine, one foreign app instance,
    // one standalone CLI session, one reused pid -- only the genuine one
    // is selected. This is the exact shape `recoverFromFreeze` will see on
    // a real machine with several live chats across different origins.
    func testMixedLedgerSelectsOnlyTheGenuineOwnedProxy() {
        let genuine = Entry(pid: 4310, lstart: fakeLstart, project: "mine", agent: "claude",
                            ownerPid: myPid, ownerLstart: myLstart)
        let foreignApp = Entry(pid: 4311, lstart: fakeLstart, project: "other-app", agent: "claude",
                               ownerPid: 601, ownerLstart: "Sat Oct 13 00:00:04 2026")
        let standaloneCLI = Entry(pid: 4312, lstart: fakeLstart, project: "standalone", agent: "codex")
        let reused = Entry(pid: 4313, lstart: fakeLstart, project: "reused", agent: "claude",
                           ownerPid: myPid, ownerLstart: myLstart)
        let lookup: (Int32) -> String = { pid in
            switch pid {
            case 4310: return self.fakeLstart
            case 4311: return self.fakeLstart
            case 4312: return self.fakeLstart
            case 4313: return "Sat Oct 13 00:00:05 2026" // pid reuse: doesn't match
            default: return ""
            }
        }
        let mine = ChatProcessLedger.ownedLiveEntries(
            entries: [genuine, foreignApp, standaloneCLI, reused],
            selfPid: myPid, selfLstart: myLstart, lstartLookup: lookup)
        XCTAssertEqual(mine, [genuine])
    }

    // ReapOutcome / reapOneTarget pure decision matrix (2026-10-13
    // review): shouldPrune/possiblyInterrupted computed from an
    // already-resolved status, AND reapOneTarget's gating -- it must
    // never even CALL `signal` unless the pre-kill lookup confirms the
    // target still matches its recorded identity -- all without a real
    // kill(2) or a real `ps`.
    private typealias ReapOutcome = ChatProcessLedger.ReapOutcome

    func testShouldPruneOnlyWhenFinalStatusIsConfirmedDead() {
        let e = Entry(pid: 5000, lstart: fakeLstart, project: "P", agent: "claude")
        let dead = ReapOutcome(entry: e, verifiedAliveBeforeSignal: true, signalSent: true, finalStatus: .dead)
        XCTAssertTrue(dead.shouldPrune)

        let stillAlive = ReapOutcome(entry: e, verifiedAliveBeforeSignal: true, signalSent: true,
                                     finalStatus: .alive(fakeLstart))
        XCTAssertFalse(stillAlive.shouldPrune, "a survivor after the wait must never be pruned")

        let lookupFailed = ReapOutcome(entry: e, verifiedAliveBeforeSignal: true, signalSent: true,
                                       finalStatus: .lookupFailed)
        XCTAssertFalse(lookupFailed.shouldPrune, "a ps failure must never be treated as confirmed dead")
    }

    func testShouldPruneIgnoresWhetherTheSignalItselfSucceeded() {
        let e = Entry(pid: 5001, lstart: fakeLstart, project: "P", agent: "claude")
        // The signal failed to send, but the final status is dead anyway
        // (e.g. it exited on its own in the same instant) -- still safe
        // to prune: the FINAL status is authoritative, not the signal
        // call's own return value.
        let diedAnyway = ReapOutcome(entry: e, verifiedAliveBeforeSignal: true, signalSent: false, finalStatus: .dead)
        XCTAssertTrue(diedAnyway.shouldPrune)
        // The signal "succeeded" (kill() returned 0) but the process
        // survived the whole bounded wait -- must NOT be pruned despite
        // a "successful" signal call.
        let signalledButAlive = ReapOutcome(entry: e, verifiedAliveBeforeSignal: true, signalSent: true,
                                            finalStatus: .alive(fakeLstart))
        XCTAssertFalse(signalledButAlive.shouldPrune, "SIGTERM failure/survival must keep the entry")
    }

    func testPossiblyInterruptedOnlyWhenVerifiedAliveBeforeSignal() {
        let e = Entry(pid: 5002, lstart: fakeLstart, project: "P", agent: "claude")
        // Already dead before we even looked -- nothing to interrupt,
        // even though it's also confirmed-dead (and thus safe to prune).
        let alreadyGone = ReapOutcome(entry: e, verifiedAliveBeforeSignal: false, signalSent: false, finalStatus: .dead)
        XCTAssertTrue(alreadyGone.shouldPrune)
        XCTAssertFalse(alreadyGone.possiblyInterrupted,
                      "a lane never found running has nothing to report as interrupted")

        let genuinelyLive = ReapOutcome(entry: e, verifiedAliveBeforeSignal: true, signalSent: true, finalStatus: .dead)
        XCTAssertTrue(genuinelyLive.possiblyInterrupted,
                     "a lane found genuinely running right before being signalled is possibly interrupted")
    }

    func testReapOneTargetNeverSignalsAnEntryAlreadyDeadBeforeKill() {
        let e = Entry(pid: 5003, lstart: fakeLstart, project: "P", agent: "claude")
        var signalCalled = false
        let outcome = ChatProcessLedger.reapOneTarget(e,
            preKillLookup: { _ in .dead },
            signal: { _ in signalCalled = true; return true },
            lookupAfterSignal: { _ in .dead })
        XCTAssertFalse(signalCalled, "an entry already dead before we looked must never be signalled")
        XCTAssertFalse(outcome.signalSent)
        XCTAssertTrue(outcome.shouldPrune, "already gone is still safe to prune")
        XCTAssertFalse(outcome.possiblyInterrupted)
    }

    func testReapOneTargetNeverSignalsOnAPreKillLookupFailure() {
        let e = Entry(pid: 5004, lstart: fakeLstart, project: "P", agent: "claude")
        var signalCalled = false
        let outcome = ChatProcessLedger.reapOneTarget(e,
            preKillLookup: { _ in .lookupFailed },
            signal: { _ in signalCalled = true; return true },
            lookupAfterSignal: { _ in .dead })
        XCTAssertFalse(signalCalled, "an uncertain pre-kill lookup must never be signalled")
        XCTAssertFalse(outcome.shouldPrune, "an uncertain outcome must be retained, not pruned")
        XCTAssertFalse(outcome.possiblyInterrupted)
    }

    func testReapOneTargetNeverSignalsAReusedPid() {
        // Alive, but a DIFFERENT process now holds this pid than the one
        // recorded at spawn (its lstart doesn't match) -- must never be
        // mistaken for ours, even though the pid itself is alive.
        let e = Entry(pid: 5005, lstart: fakeLstart, project: "P", agent: "claude")
        var signalCalled = false
        let outcome = ChatProcessLedger.reapOneTarget(e,
            preKillLookup: { _ in .alive("Sat Oct 13 00:00:09 2026") },
            signal: { _ in signalCalled = true; return true },
            lookupAfterSignal: { _ in .dead })
        XCTAssertFalse(signalCalled, "a reused pid must never be signalled")
        XCTAssertFalse(outcome.shouldPrune, "a reused-pid entry is left alone, not pruned here")
        XCTAssertFalse(outcome.possiblyInterrupted)
    }

    func testReapOneTargetSignalsAndPollsWhenVerifiedAliveBeforeKill() {
        let e = Entry(pid: 5006, lstart: fakeLstart, project: "P", agent: "claude")
        var signalCalled = false
        let outcome = ChatProcessLedger.reapOneTarget(e,
            preKillLookup: { _ in .alive(self.fakeLstart) },
            signal: { _ in signalCalled = true; return true },
            lookupAfterSignal: { _ in .dead })
        XCTAssertTrue(signalCalled, "a verified-alive, identity-matching target must be signalled")
        XCTAssertTrue(outcome.signalSent)
        XCTAssertTrue(outcome.shouldPrune)
        XCTAssertTrue(outcome.possiblyInterrupted)
    }

    func testFailedSignalRetainsTheEntryThroughProductionWriteBack() {
        assertRecoveryRetainsEntry(signalSent: false, finalStatus: .alive(fakeLstart))
    }

    func testPostSignalLookupFailureRetainsTheEntryThroughProductionWriteBack() {
        assertRecoveryRetainsEntry(signalSent: true, finalStatus: .lookupFailed)
    }

    private func assertRecoveryRetainsEntry(
        signalSent: Bool, finalStatus: ChatProcessLedger.ProcessLookupResult,
        file: StaticString = #filePath, line: UInt = #line
    ) {
        let unresolved = injectedRecoveryEntry(pid: 2_000_000_101)
        let confirmedDead = injectedRecoveryEntry(pid: 2_000_000_102)
        var lookups: [Int32: Int] = [:]
        var signaled: [Int32] = []
        let attempted = ChatProcessLedger.reapOwnChatProxies(
            boundedWaitSeconds: 0, lookupTimeout: 0.05,
            statusLookup: { pid, timeout in
                XCTAssertGreaterThan(timeout, 0, file: file, line: line)
                XCTAssertLessThanOrEqual(timeout, 0.05, file: file, line: line)
                if pid == getpid() { return .alive(self.myLstart) }
                lookups[pid, default: 0] += 1
                if lookups[pid, default: 0] <= 2 { return .alive(self.fakeLstart) }
                return pid == unresolved.pid ? finalStatus : .dead
            }, signal: { pid in
                signaled.append(pid)
                return pid == unresolved.pid ? signalSent : true
            })
        XCTAssertEqual(attempted, [unresolved.pid, confirmedDead.pid], file: file, line: line)
        XCTAssertEqual(signaled, [unresolved.pid, confirmedDead.pid], file: file, line: line)
        // The confirmed-dead companion forces actual ledger write-back.
        // Selection on a second call reveals what that write retained:
        // dropping unresolved entries or retaining dead entries fails here.
        let selectedAgain = ChatProcessLedger.reapOwnChatProxies(
            boundedWaitSeconds: 0, lookupTimeout: 0.05,
            statusLookup: { pid, _ in
                .alive(pid == getpid() ? self.myLstart : self.fakeLstart)
            }, signal: { _ in false })
        XCTAssertEqual(selectedAgain, [unresolved.pid],
                       "uncertainty/failure must survive production pruning while confirmed death is removed",
                       file: file, line: line)
    }

    func testProductionSelectionUsesFiniteLookupForOwnerAndCandidate() {
        let e = injectedRecoveryEntry(pid: 2_000_000_103)
        var checked: [Int32] = []
        var signalCalled = false
        let result = ChatProcessLedger.reapOwnChatProxies(
            boundedWaitSeconds: 0, lookupTimeout: 0.025,
            statusLookup: { pid, timeout in
                checked.append(pid)
                XCTAssertGreaterThan(timeout, 0)
                XCTAssertLessThanOrEqual(timeout, 0.025)
                return pid == getpid() ? .alive(self.myLstart) : .lookupFailed
            }, signal: { _ in signalCalled = true; return true })
        XCTAssertEqual(checked, [getpid(), e.pid],
                       "initial owner and candidate selection must use the finite lookup seam")
        XCTAssertTrue(result.isEmpty)
        XCTAssertFalse(signalCalled)
        let retained = ChatProcessLedger.reapOwnChatProxies(
            boundedWaitSeconds: 0, lookupTimeout: 0.025,
            statusLookup: { pid, _ in .alive(pid == getpid() ? self.myLstart : self.fakeLstart) },
            signal: { _ in false })
        XCTAssertEqual(retained, [e.pid], "an uncertain candidate lookup must retain the ledger entry")
    }

    func testUncertainInitialOwnerLookupNeverSelectsOrSignals() {
        let e = injectedRecoveryEntry(pid: 2_000_000_104)
        var checked: [Int32] = []
        var signalCalled = false
        let result = ChatProcessLedger.reapOwnChatProxies(
            boundedWaitSeconds: 0, lookupTimeout: 0.025,
            statusLookup: { pid, timeout in
                checked.append(pid)
                XCTAssertGreaterThan(timeout, 0)
                XCTAssertLessThanOrEqual(timeout, 0.025)
                return .lookupFailed
            }, signal: { _ in signalCalled = true; return true })
        XCTAssertEqual(checked, [getpid()])
        XCTAssertTrue(result.isEmpty)
        XCTAssertFalse(signalCalled)
        let retained = ChatProcessLedger.reapOwnChatProxies(
            boundedWaitSeconds: 0, lookupTimeout: 0.025,
            statusLookup: { pid, _ in .alive(pid == getpid() ? self.myLstart : self.fakeLstart) },
            signal: { _ in false })
        XCTAssertEqual(retained, [e.pid], "an uncertain owner lookup must leave entries available for retry")
    }

    private func injectedRecoveryEntry(pid: Int32) -> Entry {
        let pane = "recovery-control-\(UUID().uuidString)"
        let entry = Entry(pid: pid, lstart: fakeLstart, project: "cleanup-control", agent: "claude",
                          ownerPid: getpid(), ownerLstart: myLstart, preferenceKey: pane)
        ChatProcessLedger.append(entry)
        addTeardownBlock {
            ChatProcessLedger.remove(pid: pid)
            ChatInterruptedPrefs.clear(for: ChatRegistry.chatStorageKey(for: pane, agent: entry.agent))
        }
        return entry
    }

    func testPsFailureClassificationRequiresIndependentAbsenceProof() {
        let failure = ChatProcessLedger.PsLookupResult.exited(status: 1, wasSignaled: false, output: "")
        XCTAssertEqual(ChatProcessLedger.classifyPsLookup(failure, existenceLookup: { .present }), .lookupFailed)
        XCTAssertEqual(ChatProcessLedger.classifyPsLookup(failure, existenceLookup: { .unknown }), .lookupFailed)
        XCTAssertEqual(ChatProcessLedger.classifyPsLookup(failure, existenceLookup: { .absent }), .dead)
        for result in [ChatProcessLedger.PsLookupResult.failed, .timedOut] {
            XCTAssertEqual(ChatProcessLedger.classifyPsLookup(result, existenceLookup: { .absent }), .lookupFailed,
                           "a failed/timed-out instrument never proves the target exited")
        }
        let signaled = ChatProcessLedger.PsLookupResult.exited(status: SIGTERM, wasSignaled: true, output: "")
        XCTAssertEqual(ChatProcessLedger.classifyPsLookup(signaled, existenceLookup: { .present }), .lookupFailed)
        let emptySuccess = ChatProcessLedger.PsLookupResult.exited(status: 0, wasSignaled: false, output: "")
        XCTAssertEqual(ChatProcessLedger.classifyPsLookup(emptySuccess, existenceLookup: { .unknown }), .lookupFailed)
        let alive = ChatProcessLedger.PsLookupResult.exited(status: 0, wasSignaled: false, output: fakeLstart)
        XCTAssertEqual(ChatProcessLedger.classifyPsLookup(alive, existenceLookup: { .unknown }), .alive(fakeLstart))
    }

    func testRealLookupRunnerNonzeroExitCannotDeclareALiveTargetDead() {
        let pid = getpid()
        var rawResult = ChatProcessLedger.PsLookupResult.failed
        let result = ChatProcessLedger.lookupStatus(pid, timeout: 1,
            psLookup: { pid, timeout in
                rawResult = ChatProcessLedger.runPsLookup(pid, timeout: timeout,
                    executableURL: URL(fileURLWithPath: "/bin/sh"), arguments: ["-c", "exit 7"],
                    processStarted: { p in self.addTeardownBlock { self.stopAndReapFixture(p) } })
                return rawResult
            }, existenceLookup: { _ in .present })
        XCTAssertEqual(rawResult, .exited(status: 7, wasSignaled: false, output: ""),
                       "the controlled nonzero exit must actually reach the real runner")
        XCTAssertEqual(result, .lookupFailed,
                       "a real lookup subprocess error must stay unresolved for a live target")
    }

    func testRealLookupRunnerControlsSuccessfulOutputAndSpawnFailure() {
        let alive = ChatProcessLedger.lookupStatus(getpid(), timeout: 1,
            psLookup: { pid, timeout in
                ChatProcessLedger.runPsLookup(pid, timeout: timeout,
                    executableURL: URL(fileURLWithPath: "/bin/sh"),
                    arguments: ["-c", "printf '%s\\n' \"$1\"", "lookup-fixture", self.fakeLstart],
                    processStarted: { p in self.addTeardownBlock { self.stopAndReapFixture(p) } })
            }, existenceLookup: { _ in .unknown })
        XCTAssertEqual(alive, .alive(fakeLstart), "the real runner must also discriminate a successful lookup")
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("lookup-missing-\(UUID().uuidString)")
        let missing = ChatProcessLedger.runPsLookup(getpid(), timeout: 1,
            executableURL: dir.appendingPathComponent("missing"), arguments: [])
        XCTAssertEqual(missing, .failed)
    }

    func testRealLookupRunnerRejectsInvalidUTF8WithoutDeclaringDeath() {
        let result = ChatProcessLedger.lookupStatus(getpid(), timeout: 1,
            psLookup: { pid, timeout in
                ChatProcessLedger.runPsLookup(pid, timeout: timeout,
                    executableURL: URL(fileURLWithPath: "/bin/sh"), arguments: ["-c", "printf '\\377'"],
                    processStarted: { p in self.addTeardownBlock { self.stopAndReapFixture(p) } })
            }, existenceLookup: { _ in .present })
        XCTAssertEqual(result, .lookupFailed, "unparseable real subprocess output must retain uncertainty")
    }

    func testRealLookupTimeoutIsBoundedAndStaysUnresolved() throws {
        let dir = try fixtureDirectory()
        let receipt = dir.appendingPathComponent("lookup-ready")
        var observedProcess: Process?
        var rawResult = ChatProcessLedger.PsLookupResult.failed
        addTeardownBlock {
            if let observedProcess { self.stopAndReapFixture(observedProcess) }
        }
        let started = Date()
        let result = ChatProcessLedger.lookupStatus(getpid(), timeout: 1,
            psLookup: { pid, timeout in
                rawResult = ChatProcessLedger.runPsLookup(pid, timeout: timeout,
                    executableURL: URL(fileURLWithPath: "/bin/sh"),
                    arguments: ["-c", "trap '' TERM; printf '%s\\n' \"$$\" > \"$1\"; exec /bin/sleep 30",
                                "lookup-fixture", receipt.path],
                    processStarted: { observedProcess = $0 })
                return rawResult
            }, existenceLookup: { _ in .present })
        XCTAssertEqual(rawResult, .timedOut, "the timeout control must reach the real deadline path")
        XCTAssertEqual(result, .lookupFailed)
        XCTAssertLessThan(Date().timeIntervalSince(started), 3,
                          "a lookup whose child ignores TERM must still return within its bounded cleanup allowance")
        let text = try String(contentsOf: receipt, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)
        let childPid = try XCTUnwrap(Int32(text), "receipt proves the trap was installed in the real runner child")
        let child = try XCTUnwrap(observedProcess)
        XCTAssertEqual(childPid, child.processIdentifier)
        XCTAssertFalse(child.isRunning, "the runner must reap its timeout fixture, even when it ignores TERM")
    }

    // Exercise the reducer used by production write-back, rather than a
    // copy of its filter: changing production back to PID-only deletion
    // must delete one of these replacements and fail this control.
    func testPruningMatchesExactEntryIdentityNotBarePid() {
        let reapedPid: Int32 = 6000
        let oldDeadEntry = Entry(pid: reapedPid, lstart: "Sat Oct 13 00:00:10 2026",
                                 project: "old", agent: "claude", ownerPid: myPid, ownerLstart: myLstart)
        // A NEW, unrelated proxy legitimately recorded at the SAME pid
        // number (reused) moments later by a concurrent record() call --
        // a different lstart, project, and agent entirely.
        let newLegitimateEntry = Entry(pid: reapedPid, lstart: "Sat Oct 13 00:00:11 2026",
                                       project: "new", agent: "codex", ownerPid: myPid, ownerLstart: myLstart)
        var otherOwnerEntry = oldDeadEntry
        otherOwnerEntry.ownerPid = myPid + 1
        otherOwnerEntry.ownerLstart = "Sat Oct 13 00:00:12 2026"
        let dead = ReapOutcome(entry: oldDeadEntry, verifiedAliveBeforeSignal: true,
                               signalSent: true, finalStatus: .dead)
        let remaining = ChatProcessLedger.pruningConfirmedEntries(
            [oldDeadEntry, newLegitimateEntry, otherOwnerEntry], outcomes: [dead])
        XCTAssertEqual(remaining, [newLegitimateEntry, otherOwnerEntry],
                       "only the confirmed-dead complete identity may be pruned; a new birth or owner must survive")
    }
}

extension ChatProcessLedgerTests {
    /// Real-process check through the XCTest-private file-backed ledger.
    /// Capture the fixture owner's live birth identity, record its proxy,
    /// then join the owner before reconciliation. Both children have shared
    /// readiness/teardown so a failed assertion cannot leave a live fixture
    /// or a stale entry behind.
    func testReconcileActuallyTerminatesARealOrphanProcess() throws {
        let owner = try startReadySleeper()
        let ownerBirth = ChatProcessLedger.realLstart(owner.processIdentifier)
        let ownerLstart = try XCTUnwrap(ownerBirth.isEmpty ? nil : ownerBirth,
                                        "the fixture owner must have a real live birth identity")
        let p = try startReadySleeper()
        let pid = p.processIdentifier
        let proxyBirth = ChatProcessLedger.realLstart(pid)
        let proxyLstart = try XCTUnwrap(proxyBirth.isEmpty ? nil : proxyBirth)

        ChatProcessLedger.append(ChatProcessLedger.Entry(
            pid: pid, lstart: proxyLstart,
            project: "e2e-orphan-\(UUID().uuidString.prefix(8))", agent: "claude",
            ownerPid: owner.processIdentifier, ownerLstart: ownerLstart))

        stopAndReapFixture(owner)
        XCTAssertFalse(owner.isRunning, "the recorded owner must be joined before reconciliation")
        XCTAssertTrue(p.isRunning, "the proxy must still be alive after the fixture owner exits")

        ChatProcessLedger.reconcileOrphansFromPreviousLaunch()

        let deadline = Date().addingTimeInterval(3)
        while p.isRunning, Date() < deadline { Thread.sleep(forTimeInterval: 0.05) }
        XCTAssertFalse(p.isRunning, "the reconciler must terminate a real, lstart-matching orphan")
    }

    // Exercise the owner-dead/proxy-alive shape through the real reconciler
    // and exact-tab marker. Stand-in children prove process selection and
    // notice attribution; they do not model provider IPC or prove an active
    // response was interrupted by a real app crash.
    func testForceQuitSimulationMarksTheExactTabInterrupted() throws {
        let project = "force-quit-sim-\(UUID().uuidString.prefix(8))"
        let pane = "\(project)\u{1}tab:3"  // a non-default chat tab, not just the pane's own key
        let agent = "claude"
        let storageKey = ChatRegistry.chatStorageKey(for: pane, agent: agent)
        let owner = try startReadySleeper()
        let ownerBirth = ChatProcessLedger.realLstart(owner.processIdentifier)
        let ownerLstart = try XCTUnwrap(ownerBirth.isEmpty ? nil : ownerBirth,
                                        "the fixture owner must have a real live birth identity")
        let p = try startReadySleeper(preferenceKey: pane, agent: agent)
        let pid = p.processIdentifier
        let proxyBirth = ChatProcessLedger.realLstart(pid)
        let proxyLstart = try XCTUnwrap(proxyBirth.isEmpty ? nil : proxyBirth)
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: storageKey), "must start unmarked")

        ChatProcessLedger.append(ChatProcessLedger.Entry(
            pid: pid, lstart: proxyLstart,
            project: project, agent: agent,
            ownerPid: owner.processIdentifier, ownerLstart: ownerLstart,
            preferenceKey: pane))

        stopAndReapFixture(owner)
        XCTAssertFalse(owner.isRunning, "the recorded owner must be joined before reconciliation")
        XCTAssertTrue(p.isRunning, "the proxy must still be alive after the fixture owner exits")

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

    // A readiness receipt follows trap installation; exec then replaces the
    // shell with one sleeper, so teardown owns one PID rather than a tree.
    private func startReadySleeper(ignoringTERM: Bool = false,
                                   preferenceKey: String? = nil,
                                   agent: String = "claude") throws -> Process {
        let dir = try fixtureDirectory()
        let ready = dir.appendingPathComponent("ready")
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/sh")
        let trap = ignoringTERM ? "trap '' TERM; " : ""
        p.arguments = ["-c", trap + "printf 'ready\\n' > \"$1\"; exec /bin/sleep 30",
                       "cleanup-fixture", ready.path]
        addTeardownBlock {
            if p.processIdentifier > 0 {
                self.stopAndReapFixture(p)
                ChatProcessLedger.remove(pid: p.processIdentifier)
            }
            if let preferenceKey {
                ChatInterruptedPrefs.clear(for: ChatRegistry.chatStorageKey(for: preferenceKey, agent: agent))
            }
        }
        try p.run()
        let deadline = Date().addingTimeInterval(3)
        while (try? String(contentsOf: ready, encoding: .utf8)) != "ready\n", Date() < deadline {
            Thread.sleep(forTimeInterval: 0.01)
        }
        XCTAssertEqual(try String(contentsOf: ready, encoding: .utf8), "ready\n",
                       "the fixture must acknowledge readiness before the production signal")
        XCTAssertTrue(p.isRunning, "the ready fixture must still be alive")
        return p
    }

    private func fixtureDirectory() throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("cleanup-fixture-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        return dir
    }

    private func stopAndReapFixture(_ process: Process) {
        if process.isRunning { process.terminate() }
        let deadline = Date().addingTimeInterval(0.5)
        while process.isRunning, Date() < deadline { Thread.sleep(forTimeInterval: 0.01) }
        if process.isRunning { kill(process.processIdentifier, SIGKILL) }
        process.waitUntilExit()
        XCTAssertFalse(process.isRunning, "teardown must reap every test-owned child before removing its receipt")
    }

    // THE scripted check for recoverFromFreeze's cleanup (2026-10-13,
    // replacing the unscoped `pkill -f "commandem chat"` -- a SCOPE
    // DEFECT proven from source, docs/hang-recovery-audit.md. Which, if
    // any, specific session a past invocation of that command reaped is
    // NOT established and is not claimed here or anywhere in this file.)
    // Spawns real stand-in proxies for BOTH "mine" and "foreign": the
    // foreign owner is backed by a genuinely alive, genuinely separate
    // REAL process (its own real pid + real start time), not a
    // fabricated number nothing holds -- so "a foreign owner is never
    // touched" is verified against an actual process identity. Proves
    // the real subprocess boundary, not just the pure matrices above:
    // only the genuinely-owned proxy is actually signaled and actually
    // dies; the foreign one is never touched, and only the reaped tab's
    // lane gets the honest possibly-interrupted notice.
    func testReapOwnChatProxiesOnlyTouchesEntriesOwnedByThisProcess() throws {
        let minePane = "reap-mine-\(UUID().uuidString.prefix(8))"
        let foreignPane = "reap-foreign-\(UUID().uuidString.prefix(8))"
        let agent = "claude"
        let mine = try startReadySleeper(preferenceKey: minePane, agent: agent)
        let foreign = try startReadySleeper(preferenceKey: foreignPane, agent: agent)

        // A REAL, genuinely alive process stands in for "a different app
        // instance" -- its own real pid + real start time. ownedLiveEntries
        // never itself looks up the owner's liveness (it only compares
        // owner pid/lstart against THIS test's own identity), but using a
        // real process here means the "foreign owner" the test claims is
        // something actually alive, not an invented value nothing backs.
        let ownerStandIn = try startReadySleeper()
        let foreignOwnerPid = ownerStandIn.processIdentifier
        let foreignOwnerLstart = ChatProcessLedger.realLstart(foreignOwnerPid)
        XCTAssertFalse(foreignOwnerLstart.isEmpty, "the foreign owner stand-in must itself be alive")

        let selfPid = ProcessInfo.processInfo.processIdentifier
        let selfLstart = ChatProcessLedger.realLstart(selfPid)
        XCTAssertFalse(selfLstart.isEmpty, "this test process must itself be alive")

        // Owned by THIS process -- exactly what recoverFromFreeze cleans up:
        // a chat this same running app instance spawned.
        ChatProcessLedger.append(ChatProcessLedger.Entry(
            pid: mine.processIdentifier, lstart: ChatProcessLedger.realLstart(mine.processIdentifier),
            project: "reap-own", agent: agent, ownerPid: selfPid, ownerLstart: selfLstart,
            preferenceKey: minePane))

        // Owned by the REAL, alive stand-in process -- never this test.
        ChatProcessLedger.append(ChatProcessLedger.Entry(
            pid: foreign.processIdentifier, lstart: ChatProcessLedger.realLstart(foreign.processIdentifier),
            project: "reap-foreign", agent: agent, ownerPid: foreignOwnerPid,
            ownerLstart: foreignOwnerLstart, preferenceKey: foreignPane))

        let reaped = ChatProcessLedger.reapOwnChatProxies()
        XCTAssertEqual(reaped, [mine.processIdentifier], "only this instance's own proxy must be targeted")

        let deadline = Date().addingTimeInterval(3)
        while mine.isRunning, Date() < deadline { Thread.sleep(forTimeInterval: 0.05) }
        XCTAssertFalse(mine.isRunning, "this instance's own proxy must be terminated")
        XCTAssertTrue(foreign.isRunning, "a foreign owner's proxy must never be touched")

        XCTAssertTrue(ChatInterruptedPrefs.isMarked(for: ChatRegistry.chatStorageKey(for: minePane, agent: agent)),
                      "the reaped tab's lane must be marked possibly-interrupted, same as a crash orphan")
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: ChatRegistry.chatStorageKey(for: foreignPane, agent: agent)),
                       "an untouched foreign proxy must never be marked interrupted")
    }

    // THE scripted check for retention-on-failure (2026-10-13 review): a
    // child that IGNORES SIGTERM must have its ledger entry KEPT, not
    // pruned -- the only cleanup receipt for a still-held proxy must
    // survive so the NEXT launch's reconciler (whose owner really will be
    // dead by then) gets a real chance to retry it. Verified
    // BEHAVIORALLY, with no private accessor into the ledger file: a
    // SECOND call to reapOwnChatProxies() re-selects the same pid only if
    // its entry is still there -- had the first call pruned it, the
    // second call would select nothing.
    func testReapOwnChatProxiesRetainsEntryWhenChildIgnoresSIGTERM() throws {
        let pane = "reap-stubborn-\(UUID().uuidString.prefix(8))"
        let agent = "claude"
        let stubborn = try startReadySleeper(ignoringTERM: true, preferenceKey: pane, agent: agent)
        let pid = stubborn.processIdentifier
        let selfPid = ProcessInfo.processInfo.processIdentifier
        let selfLstart = ChatProcessLedger.realLstart(selfPid)

        ChatProcessLedger.append(ChatProcessLedger.Entry(
            pid: pid, lstart: ChatProcessLedger.realLstart(pid),
            project: "reap-stubborn", agent: agent, ownerPid: selfPid, ownerLstart: selfLstart,
            preferenceKey: pane))

        let firstReap = ChatProcessLedger.reapOwnChatProxies(boundedWaitSeconds: 0.3)
        XCTAssertEqual(firstReap, [pid], "the stubborn proxy must still be targeted (signalled)")
        XCTAssertTrue(stubborn.isRunning, "a SIGTERM-ignoring child must survive the signal")

        // The entry must have been RETAINED, not pruned: a second call
        // selects it again. Had it been pruned, ownedLiveEntries would
        // find nothing recorded for this pid and reapOwnChatProxies would
        // return empty here.
        let secondReap = ChatProcessLedger.reapOwnChatProxies(boundedWaitSeconds: 0.1)
        XCTAssertEqual(secondReap, [pid], "an unresolved (still-alive) entry must be RETAINED in the "
                       + "ledger for the next launch to retry, never pruned on a signal the child survived")
    }
}

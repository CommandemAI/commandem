import XCTest
import Foundation
import Darwin
@testable import CommandemMenuBar

/// Baseline RED intent, recorded before runtime validation: the previous
/// launch wrapper removed every examined receipt, including a live owner's
/// proxy and failures whose exit was unresolved. Restoring that unconditional
/// write-back must fail the retained-entry assertions below. These controls
/// call the production wrapper and inspect its XCTest-private ledger; they
/// do not reproduce the pruning implementation in a test-only reducer.
///
/// Injected process identities are synthetic and never receive an OS signal.
/// Real stand-ins are owned direct children with readiness and joined teardown.
/// Neither kind establishes provider continuity or adopt-on-relaunch behavior.
final class ChatOrphanReconciliationTests: XCTestCase {
    private typealias Entry = ChatProcessLedger.Entry
    private typealias Status = ChatProcessLedger.ProcessLookupResult
    private typealias Outcome = ChatProcessLedger.OrphanReconciliationOutcome
    private typealias Disposition = ChatProcessLedger.OrphanReconciliationDisposition
    private let proxyBirth = "Tue Oct 13 00:00:00 2026"
    private let ownerBirth = "Tue Oct 13 00:00:01 2026"
    private let replacementBirth = "Tue Oct 13 00:00:02 2026"
    private let ownerPID: Int32 = 2_000_210_000
    private let timeout: TimeInterval = 0.025

    func testLiveOwnerReceiptSurvivesConfirmedDeadWriteBack() throws {
        let fixture = try ledgerFixture()
        let live = fixture.entry(pid: 2_000_200_001, ownerPid: ownerPID, ownerBirth: ownerBirth)
        let dead = fixture.entry(pid: 2_000_200_002)
        try fixture.append([live, dead])
        var signaled: [Int32] = []
        let outcomes = reconcile { pid, _ in
            if pid == live.pid { return .alive(self.proxyBirth) }
            if pid == self.ownerPID { return .alive(self.ownerBirth) }
            return pid == dead.pid ? .dead : .lookupFailed
        } signal: { signaled.append($0); return true }

        assertOutcome(live, outcomes, .liveOwner, attempted: false, signaled: false)
        assertOutcome(dead, outcomes, .confirmedDead, attempted: false, signaled: false)
        XCTAssertTrue(signaled.isEmpty)
        XCTAssertEqual(try fixture.remaining(), [live], "actual write-back must retain a live owner's receipt")
        assertMarked(live, false)
        assertMarked(dead, false)
    }

    func testInitialCandidateLookupFailureSurvivesConfirmedDeadWriteBack() throws {
        try assertLookupUncertainty(stage: .candidate)
    }

    func testInitialOwnerLookupFailureSurvivesConfirmedDeadWriteBack() throws {
        try assertLookupUncertainty(stage: .owner)
    }

    func testOwnerRevalidationFailureSurvivesConfirmedDeadWriteBack() throws {
        try assertLookupUncertainty(stage: .ownerBeforeSignal)
    }

    func testProxyRevalidationFailureSurvivesConfirmedDeadWriteBack() throws {
        try assertLookupUncertainty(stage: .proxyBeforeSignal)
    }

    func testMatchingOwnerReturningBeforeSignalPreventsCleanup() throws {
        let fixture = try ledgerFixture()
        let target = fixture.entry(pid: 2_000_200_010, ownerPid: ownerPID, ownerBirth: ownerBirth)
        let dead = fixture.entry(pid: 2_000_200_011)
        try fixture.append([target, dead])
        var ownerReads = 0
        var signaled: [Int32] = []
        let outcomes = reconcile { pid, _ in
            if pid == target.pid { return .alive(self.proxyBirth) }
            if pid == self.ownerPID {
                ownerReads += 1
                return ownerReads == 1 ? .dead : .alive(self.ownerBirth)
            }
            return pid == dead.pid ? .dead : .lookupFailed
        } signal: { signaled.append($0); return true }
        XCTAssertEqual(ownerReads, 2, "owner identity must be checked again immediately before acting")
        XCTAssertTrue(signaled.isEmpty)
        assertOutcome(target, outcomes, .liveOwner, attempted: false, signaled: false)
        XCTAssertEqual(try fixture.remaining(), [target])
        assertMarked(target, false)
    }

    func testChangedProxyBirthBeforeSignalPrunesOnlyItsObsoleteReceipt() throws {
        let fixture = try ledgerFixture()
        let old = fixture.entry(pid: 2_000_200_012, ownerPid: ownerPID, ownerBirth: ownerBirth)
        let replacement = fixture.replacement(of: old, birth: replacementBirth)
        try fixture.append([old])
        var proxyReads = 0
        var signaled: [Int32] = []
        let outcomes = reconcile { pid, _ in
            if pid == old.pid {
                proxyReads += 1
                if proxyReads == 2 {
                    self.replaceReceipt(fixture, old: old, new: replacement)
                    return .alive(self.replacementBirth)
                }
                return .alive(self.proxyBirth)
            }
            return pid == self.ownerPID ? .dead : .lookupFailed
        } signal: { signaled.append($0); return true }
        XCTAssertEqual(proxyReads, 2)
        XCTAssertTrue(signaled.isEmpty)
        assertOutcome(old, outcomes, .obsoleteProxyIdentity, attempted: false, signaled: false)
        XCTAssertEqual(try fixture.remaining(), [replacement], "full-identity write-back must preserve the replacement")
        assertMarked(old, false)
        assertMarked(replacement, false)
    }

    func testReplacementOwnerDuringFinalLookupBlocksSignalAndMark() throws {
        let fixture = try ledgerFixture()
        let old = fixture.entry(pid: 2_000_200_013, ownerPid: ownerPID, ownerBirth: ownerBirth)
        let replacement = fixture.replacement(of: old, ownerPid: ownerPID + 1, ownerBirth: replacementBirth)
        let dead = fixture.entry(pid: 2_000_200_014)
        try fixture.append([old, dead])
        var proxyReads = 0
        var signaled: [Int32] = []
        let outcomes = reconcile { pid, _ in
            if pid == old.pid {
                proxyReads += 1
                if proxyReads == 2 { self.replaceReceipt(fixture, old: old, new: replacement) }
                return .alive(self.proxyBirth)
            }
            if pid == self.ownerPID { return .dead }
            return pid == dead.pid ? .dead : .lookupFailed
        } signal: { signaled.append($0); return true }
        XCTAssertTrue(signaled.isEmpty, "a same-birth proxy with a replaced owner receipt is no longer this selection")
        assertOutcome(old, outcomes, .receiptUnresolved, attempted: false, signaled: false)
        XCTAssertEqual(try fixture.remaining(), [replacement])
        assertMarked(old, false)
        assertMarked(replacement, false)
    }

    func testFailedSignalRetainsTheVerifiedLiveReceiptThroughWriteBack() throws {
        try assertPostSignalRetention(signalSent: false, finalStatus: .alive(proxyBirth), disposition: .signalFailed)
    }

    func testPostSignalLookupFailureRetainsTheReceiptThroughWriteBack() throws {
        try assertPostSignalRetention(signalSent: true, finalStatus: .lookupFailed, disposition: .exitUncertain)
    }

    func testBlankLookupBirthsRetainEveryUnresolvedLaunchStage() throws {
        let blank = Status.alive(" \n\t")
        for stage in [UncertainStage.candidate, .owner, .ownerBeforeSignal, .proxyBeforeSignal] {
            try assertLookupUncertainty(stage: stage, failure: blank)
        }
        try assertPostSignalRetention(signalSent: true, finalStatus: blank, disposition: .exitUncertain)
    }

    func testFailedSignalWithIndependentDeathCanPruneTheOriginalReceipt() throws {
        let fixture = try ledgerFixture()
        let target = fixture.entry(pid: 2_000_200_020, ownerPid: ownerPID, ownerBirth: ownerBirth)
        try fixture.append([target])
        var reads = 0
        var signaled: [Int32] = []
        let outcomes = reconcile { pid, _ in
            if pid == target.pid {
                reads += 1
                return reads < 3 ? .alive(self.proxyBirth) : .dead
            }
            return pid == self.ownerPID ? .dead : .lookupFailed
        } signal: { signaled.append($0); return false }
        XCTAssertEqual(signaled, [target.pid])
        assertOutcome(target, outcomes, .confirmedDead, attempted: true, signaled: false)
        XCTAssertTrue(try fixture.remaining().isEmpty, "pruning follows independent exit evidence, not signal success")
        assertMarked(target, true)
    }

    func testProductionPruningPreservesSamePidReplacementBirthAndOwner() throws {
        for replaceOwner in [false, true] {
            let fixture = try ledgerFixture()
            let old = fixture.entry(pid: replaceOwner ? 2_000_200_121 : 2_000_200_021,
                                    ownerPid: ownerPID, ownerBirth: ownerBirth)
            let replacement = replaceOwner
                ? fixture.replacement(of: old, ownerPid: ownerPID + 1, ownerBirth: replacementBirth)
                : fixture.replacement(of: old, birth: replacementBirth)
            try fixture.append([old])
            var reads = 0
            let outcomes = reconcile { pid, _ in
                if pid == old.pid {
                    reads += 1
                    return reads < 3 ? .alive(self.proxyBirth) : .dead
                }
                return pid == self.ownerPID ? .dead : .lookupFailed
            } signal: { pid in
                XCTAssertEqual(pid, old.pid)
                self.replaceReceipt(fixture, old: old, new: replacement)
                return true
            }
            assertOutcome(old, outcomes, .confirmedDead, attempted: true, signaled: true)
            XCTAssertEqual(try fixture.remaining(), [replacement], "write-back must match the full original entry, not bare PID")
            assertMarked(old, true)
            assertMarked(replacement, false)
        }
    }

    func testAlreadyDeadAndReusedProxyIdentitiesArePrunedWithoutSignalOrMark() throws {
        let fixture = try ledgerFixture()
        let dead = fixture.entry(pid: 2_000_200_022)
        let reused = fixture.entry(pid: 2_000_200_023)
        try fixture.append([dead, reused])
        var signaled: [Int32] = []
        let outcomes = reconcile { pid, _ in
            if pid == dead.pid { return .dead }
            return pid == reused.pid ? .alive(self.replacementBirth) : .lookupFailed
        } signal: { signaled.append($0); return true }
        XCTAssertTrue(signaled.isEmpty)
        assertOutcome(dead, outcomes, .confirmedDead, attempted: false, signaled: false)
        assertOutcome(reused, outcomes, .obsoleteProxyIdentity, attempted: false, signaled: false)
        XCTAssertTrue(try fixture.remaining().isEmpty)
        assertMarked(dead, false)
        assertMarked(reused, false)
    }

    func testMalformedIdentitiesAreRetainedInsteadOfBecomingLegacyOrphans() throws {
        let fixture = try ledgerFixture()
        let invalid = [
            fixture.entry(pid: 0),
            fixture.entry(pid: -1),
            fixture.entry(pid: 2_000_200_030, birth: ""),
            fixture.entry(pid: 2_000_200_031, ownerPid: ownerPID, ownerBirth: nil),
            fixture.entry(pid: 2_000_200_032, ownerPid: nil, ownerBirth: ownerBirth),
            fixture.entry(pid: 2_000_200_033, ownerPid: 0, ownerBirth: ownerBirth),
            fixture.entry(pid: 2_000_200_034, ownerPid: ownerPID, ownerBirth: ""),
            fixture.entry(pid: 2_000_200_130, birth: " \n\t"),
            fixture.entry(pid: 2_000_200_131, ownerPid: ownerPID, ownerBirth: " \n\t")
        ]
        let dead = fixture.entry(pid: 2_000_200_035)
        try fixture.append(invalid + [dead])
        var checked: [Int32] = []
        var signaled: [Int32] = []
        let fixturePIDs = Set(invalid.map { $0.pid })
        let outcomes = reconcile { pid, _ in
            checked.append(pid)
            if pid == dead.pid { return .dead }
            if pid == self.ownerPID { return .alive(self.ownerBirth) }
            return fixturePIDs.contains(pid) ? .alive(self.proxyBirth) : .lookupFailed
        } signal: { signaled.append($0); return true }
        XCTAssertTrue(signaled.isEmpty)
        XCTAssertFalse(checked.contains(0))
        XCTAssertFalse(checked.contains(-1))
        XCTAssertFalse(checked.contains(ownerPID), "malformed owner fields must not trigger an owner lookup")
        XCTAssertEqual(try fixture.remaining(), invalid)
        for entry in invalid {
            assertOutcome(entry, outcomes, .invalidIdentity, attempted: false, signaled: false)
            assertMarked(entry, false)
        }
    }

    func testFiniteTimeoutIsPassedToSelectionOwnerAndPostSignalLookups() throws {
        let fixture = try ledgerFixture()
        let target = fixture.entry(pid: 2_000_200_036, ownerPid: ownerPID, ownerBirth: ownerBirth)
        try fixture.append([target])
        var calls: [Int32] = []
        var proxyReads = 0
        let outcomes = reconcile { pid, limit in
            XCTAssertTrue(limit.isFinite)
            XCTAssertEqual(limit, self.timeout)
            if pid == target.pid || pid == self.ownerPID { calls.append(pid) }
            if pid == target.pid {
                proxyReads += 1
                return proxyReads < 3 ? .alive(self.proxyBirth) : .dead
            }
            return pid == self.ownerPID ? .dead : .lookupFailed
        } signal: { _ in true }
        XCTAssertEqual(calls, [target.pid, ownerPID, ownerPID, target.pid, target.pid],
                       "initial and per-signal checks plus exit lookup all use the finite seam")
        assertOutcome(target, outcomes, .confirmedDead, attempted: true, signaled: true)
        XCTAssertTrue(try fixture.remaining().isEmpty)
    }

    func testInvalidWaitInputsPerformNoLookupSignalOrLedgerMutation() throws {
        let fixture = try ledgerFixture()
        let target = fixture.entry(pid: 2_000_200_037)
        try fixture.append([target])
        for (wait, limit) in [(TimeInterval(-1), timeout), (.infinity, timeout), (.nan, timeout),
                              (0, 0), (0, -.infinity), (0, .nan)] {
            let outcomes = ChatProcessLedger.reconcileOrphansFromPreviousLaunch(
                boundedWaitSeconds: wait, lookupTimeout: limit,
                statusLookup: { _, _ in XCTFail("invalid limits must not start a lookup"); return .dead },
                signal: { _ in XCTFail("invalid limits must not signal"); return true })
            XCTAssertTrue(outcomes.isEmpty)
            XCTAssertEqual(try fixture.remaining(), [target])
            assertMarked(target, false)
        }
    }

    func testUnreadableReceiptAfterSelectionBlocksSignalAndPreservesRawLedger() throws {
        let fixture = try ledgerFixture()
        let target = fixture.entry(pid: 2_000_200_038, ownerPid: ownerPID, ownerBirth: ownerBirth)
        let dead = fixture.entry(pid: 2_000_200_039)
        try fixture.append([target, dead])
        let malformed = Data("{unresolved-test-receipt".utf8)
        var proxyReads = 0
        var signaled: [Int32] = []
        let outcomes = reconcile { pid, _ in
            if pid == target.pid {
                proxyReads += 1
                if proxyReads == 2 {
                    do { try malformed.write(to: fixture.path, options: .atomic) }
                    catch { XCTFail("owned receipt treatment failed: \(error)") }
                }
                return .alive(self.proxyBirth)
            }
            if pid == self.ownerPID { return .dead }
            return pid == dead.pid ? .dead : .lookupFailed
        } signal: { signaled.append($0); return true }
        XCTAssertTrue(signaled.isEmpty)
        assertOutcome(target, outcomes, .receiptUnresolved, attempted: false, signaled: false)
        XCTAssertEqual(try Data(contentsOf: fixture.path), malformed,
                       "a failed final read must not be converted to an empty ledger and saved")
        assertMarked(target, false)
    }

    func testLegacyOwnerlessReceiptStillRequiresFinalLiveProxyProof() throws {
        let fixture = try ledgerFixture()
        let legacy = fixture.entry(pid: 2_000_200_040)
        try fixture.append([legacy])
        var reads = 0
        var signaled: [Int32] = []
        let outcomes = reconcile { pid, _ in
            guard pid == legacy.pid else { return .lookupFailed }
            reads += 1
            return reads < 3 ? .alive(self.proxyBirth) : .dead
        } signal: { signaled.append($0); return true }
        XCTAssertEqual(signaled, [legacy.pid])
        XCTAssertEqual(reads, 3)
        assertOutcome(legacy, outcomes, .confirmedDead, attempted: true, signaled: true)
        XCTAssertTrue(try fixture.remaining().isEmpty)
        assertMarked(legacy, true)
    }

    func testRealIgnoredTERMSurvivorKeepsItsReceiptForAnotherLaunch() throws {
        let fixture = try ledgerFixture()
        let owner = try readyChild(in: fixture)
        let proxy = try readyChild(in: fixture, ignoringTERM: true)
        let ownerStart = try birth(of: owner)
        let proxyStart = try birth(of: proxy)
        let entry = fixture.entry(pid: proxy.process.processIdentifier, birth: proxyStart,
                                  ownerPid: owner.process.processIdentifier, ownerBirth: ownerStart)
        let dead = fixture.entry(pid: 2_000_200_041)
        try fixture.append([entry, dead])
        stopAndJoin(owner)
        XCTAssertTrue(owner.joined, "owner death must be joined before the launch treatment")
        XCTAssertTrue(proxy.process.isRunning)

        let allowed = Set([entry.pid, owner.process.processIdentifier])
        var signaled: [Int32] = []
        let run = {
            ChatProcessLedger.reconcileOrphansFromPreviousLaunch(
                boundedWaitSeconds: 0.05, lookupTimeout: 0.5,
                statusLookup: { pid, limit in
                    XCTAssertEqual(limit, 0.5)
                    if pid == dead.pid { return .dead }
                    guard allowed.contains(pid) else { return .lookupFailed }
                    return ChatProcessLedger.lookupStatus(pid, timeout: limit)
                }, signal: { pid in
                    signaled.append(pid)
                    guard pid == entry.pid, proxy.process.isRunning,
                          ChatProcessLedger.lookupStatus(pid, timeout: 0.5) == .alive(proxyStart) else { return false }
                    return kill(pid, SIGTERM) == 0
                })
        }
        let first = run()
        assertOutcome(entry, first, .survivedSignal, attempted: true, signaled: true)
        XCTAssertEqual(signaled, [entry.pid], "actual TERM must be delivered only to this ready child")
        XCTAssertTrue(proxy.process.isRunning, "installed ignored-TERM treatment must survive the delivered signal")
        XCTAssertEqual(try fixture.remaining(), [entry], "confirmed-dead companion forces actual retention write-back")
        assertMarked(entry, true)
        assertMarked(dead, false)

        let second = run()
        assertOutcome(entry, second, .survivedSignal, attempted: true, signaled: true)
        XCTAssertEqual(signaled, [entry.pid, entry.pid], "a later launch must still find the unresolved exact receipt")
        XCTAssertEqual(try fixture.remaining(), [entry])
        XCTAssertTrue(proxy.process.isRunning)
    }

    func testRealForeignLiveOwnerAndProxyAreRetainedWithoutSignalOrMark() throws {
        let fixture = try ledgerFixture()
        let owner = try readyChild(in: fixture)
        let proxy = try readyChild(in: fixture)
        let entry = fixture.entry(pid: proxy.process.processIdentifier, birth: try birth(of: proxy),
                                  ownerPid: owner.process.processIdentifier, ownerBirth: try birth(of: owner))
        let dead = fixture.entry(pid: 2_000_200_042)
        try fixture.append([entry, dead])
        let allowed = Set([entry.pid, owner.process.processIdentifier])
        var signaled: [Int32] = []
        let outcomes = ChatProcessLedger.reconcileOrphansFromPreviousLaunch(
            boundedWaitSeconds: 0, lookupTimeout: 0.5,
            statusLookup: { pid, limit in
                XCTAssertEqual(limit, 0.5)
                if pid == dead.pid { return .dead }
                guard allowed.contains(pid) else { return .lookupFailed }
                return ChatProcessLedger.lookupStatus(pid, timeout: limit)
            }, signal: { signaled.append($0); return false })
        assertOutcome(entry, outcomes, .liveOwner, attempted: false, signaled: false)
        XCTAssertTrue(signaled.isEmpty)
        XCTAssertTrue(owner.process.isRunning)
        XCTAssertTrue(proxy.process.isRunning)
        XCTAssertEqual(try fixture.remaining(), [entry])
        assertMarked(entry, false)
        assertMarked(dead, false)
    }

    private enum UncertainStage: Equatable { case candidate, owner, ownerBeforeSignal, proxyBeforeSignal }

    private func assertLookupUncertainty(stage: UncertainStage, failure: Status = .lookupFailed) throws {
        let fixture = try ledgerFixture()
        let target = fixture.entry(pid: fixture.syntheticPID + 1, ownerPid: ownerPID, ownerBirth: ownerBirth)
        let dead = fixture.entry(pid: fixture.syntheticPID + 2)
        try fixture.append([target, dead])
        var reads: [Int32: Int] = [:]
        var signaled: [Int32] = []
        let outcomes = reconcile { pid, _ in
            reads[pid, default: 0] += 1
            if pid == dead.pid { return .dead }
            if pid == target.pid {
                if stage == .candidate || (stage == .proxyBeforeSignal && reads[pid] == 2) { return failure }
                return .alive(self.proxyBirth)
            }
            if pid == self.ownerPID {
                if stage == .owner || (stage == .ownerBeforeSignal && reads[pid] == 2) { return failure }
                return .dead
            }
            return .lookupFailed
        } signal: { signaled.append($0); return true }
        XCTAssertTrue(signaled.isEmpty)
        assertOutcome(target, outcomes, .lookupUncertain, attempted: false, signaled: false)
        assertOutcome(dead, outcomes, .confirmedDead, attempted: false, signaled: false)
        XCTAssertEqual(try fixture.remaining(), [target])
        assertMarked(target, false)
        assertMarked(dead, false)
        switch stage {
        case .candidate: XCTAssertNil(reads[ownerPID])
        case .owner: XCTAssertEqual(reads[ownerPID], 1)
        case .ownerBeforeSignal: XCTAssertEqual(reads[ownerPID], 2)
        case .proxyBeforeSignal: XCTAssertEqual(reads[target.pid], 2)
        }
    }

    private func assertPostSignalRetention(signalSent: Bool, finalStatus: Status, disposition: Disposition) throws {
        let fixture = try ledgerFixture()
        let target = fixture.entry(pid: fixture.syntheticPID + 1, ownerPid: ownerPID, ownerBirth: ownerBirth)
        let dead = fixture.entry(pid: fixture.syntheticPID + 2)
        let otherPane = target.preferenceKey! + "-other-tab"
        let otherKey = ChatRegistry.chatStorageKey(for: otherPane, agent: target.agent)
        fixture.preferenceKeys.append(otherKey)
        try fixture.append([target, dead])
        var reads = 0
        var signaled: [Int32] = []
        let outcomes = reconcile { pid, _ in
            if pid == target.pid {
                reads += 1
                return reads < 3 ? .alive(self.proxyBirth) : finalStatus
            }
            if pid == self.ownerPID { return .dead }
            return pid == dead.pid ? .dead : .lookupFailed
        } signal: { signaled.append($0); return signalSent }
        XCTAssertEqual(signaled, [target.pid])
        assertOutcome(target, outcomes, disposition, attempted: true, signaled: signalSent)
        XCTAssertEqual(try fixture.remaining(), [target])
        assertMarked(target, true, "verified-live orphan warrants only a qualified possible-interruption marker")
        assertMarked(dead, false)
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: otherKey), "attribution is exact-tab, never the entire project")
    }

    private func reconcile(lookup: (Int32, TimeInterval) -> Status,
                           signal: (Int32) -> Bool) -> [Outcome] {
        ChatProcessLedger.reconcileOrphansFromPreviousLaunch(
            boundedWaitSeconds: 0, lookupTimeout: timeout, statusLookup: lookup, signal: signal)
    }

    private func assertOutcome(_ entry: Entry, _ outcomes: [Outcome], _ expected: Disposition,
                               attempted: Bool, signaled: Bool,
                               file: StaticString = #filePath, line: UInt = #line) {
        let matches = outcomes.filter { $0.entry == entry }
        XCTAssertEqual(matches.count, 1, file: file, line: line)
        guard let outcome = matches.first else { return }
        XCTAssertEqual(outcome.disposition, expected, file: file, line: line)
        XCTAssertEqual(outcome.verifiedAliveBeforeSignal, attempted, file: file, line: line)
        XCTAssertEqual(outcome.possiblyInterrupted, attempted, file: file, line: line)
        XCTAssertEqual(outcome.signalSent, signaled, file: file, line: line)
    }

    private func assertMarked(_ entry: Entry, _ expected: Bool, _ reason: String = "",
                              file: StaticString = #filePath, line: UInt = #line) {
        guard let pane = entry.preferenceKey else { return }
        XCTAssertEqual(ChatInterruptedPrefs.isMarked(for: ChatRegistry.chatStorageKey(for: pane, agent: entry.agent)),
                       expected, reason, file: file, line: line)
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: ChatRegistry.chatStorageKey(for: entry.project, agent: entry.agent)),
                       "a receipt for one tab must not mark the broad project namespace", file: file, line: line)
    }

    private func replaceReceipt(_ fixture: LedgerFixture, old: Entry, new: Entry) {
        do { try fixture.replace(old, with: new) }
        catch { XCTFail("owned receipt replacement treatment failed: \(error)") }
    }

    private final class LedgerFixture {
        let path: URL
        let project = "orphan-control-" + UUID().uuidString
        let baseline: Data?
        let baselineEntries: [Entry]
        let syntheticPID: Int32
        let sentinel: Entry
        var sentinelInstalled = false
        var preferenceKeys: [String] = []
        var ownedChildren: [OwnedChild] = []
        let proxyBirth: String
        init(path: URL, baseline: Data?, baselineEntries: [Entry], syntheticPID: Int32, proxyBirth: String) {
            self.path = path; self.baseline = baseline; self.proxyBirth = proxyBirth
            self.baselineEntries = baselineEntries
            self.syntheticPID = syntheticPID
            let sentinelProject = "orphan-sentinel-" + UUID().uuidString
            let sentinelPane = sentinelProject + "-tab"
            sentinel = Entry(pid: syntheticPID, lstart: "unrelated-private-receipt",
                             project: sentinelProject, agent: "claude", preferenceKey: sentinelPane)
            preferenceKeys = [ChatRegistry.chatStorageKey(for: project, agent: "claude"),
                              ChatRegistry.chatStorageKey(for: sentinelPane, agent: "claude")]
        }
        func entry(pid: Int32, birth: String? = nil, ownerPid: Int32? = nil, ownerBirth: String? = nil) -> Entry {
            let pane = project + "-tab-" + UUID().uuidString
            preferenceKeys.append(ChatRegistry.chatStorageKey(for: pane, agent: "claude"))
            return Entry(pid: pid, lstart: birth ?? proxyBirth, project: project, agent: "claude",
                         ownerPid: ownerPid, ownerLstart: ownerBirth, preferenceKey: pane)
        }
        func replacement(of old: Entry, birth: String? = nil,
                         ownerPid: Int32? = nil, ownerBirth: String? = nil) -> Entry {
            entry(pid: old.pid, birth: birth ?? old.lstart,
                  ownerPid: ownerPid ?? old.ownerPid, ownerBirth: ownerBirth ?? old.ownerLstart)
        }
        func read() throws -> [Entry] {
            guard FileManager.default.fileExists(atPath: path.path) else { return [] }
            return try JSONDecoder().decode([Entry].self, from: Data(contentsOf: path))
        }
        func write(_ entries: [Entry]) throws {
            try JSONEncoder().encode(entries).write(to: path, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
        }
        func append(_ entries: [Entry]) throws {
            for key in preferenceKeys { ChatInterruptedPrefs.clear(for: key) }
            ChatProcessLedger.append(sentinel)
            sentinelInstalled = true
            for entry in entries { ChatProcessLedger.append(entry) }
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
            let installed = try read()
            guard installed.contains(sentinel), entries.allSatisfy(installed.contains) else {
                throw NSError(domain: "OrphanFixture", code: 5,
                              userInfo: [NSLocalizedDescriptionKey: "owned ledger treatment was not delivered"])
            }
        }
        func replace(_ old: Entry, with new: Entry) throws {
            var entries = try read()
            guard let index = entries.firstIndex(of: old) else {
                throw NSError(domain: "OrphanFixture", code: 1,
                              userInfo: [NSLocalizedDescriptionKey: "original owned receipt was absent"])
            }
            entries[index] = new
            try write(entries)
            XCTAssertTrue(try read().contains(new), "the replacement treatment must be delivered")
        }
        func remaining() throws -> [Entry] {
            let entries = try read()
            assertUnrelatedReceiptsPreserved(entries)
            return entries.filter { $0.project == project }
        }
        private func assertUnrelatedReceiptsPreserved(_ entries: [Entry]) {
            if sentinelInstalled {
                XCTAssertTrue(entries.contains(sentinel), "an unrelated private receipt must survive this treatment")
                XCTAssertFalse(ChatInterruptedPrefs.isMarked(for:
                    ChatRegistry.chatStorageKey(for: sentinel.preferenceKey!, agent: sentinel.agent)))
            }
            for entry in baselineEntries {
                XCTAssertTrue(entries.contains(entry), "this fixture must preserve every pre-existing private receipt")
            }
        }
        func cleanup() throws {
            defer { for key in preferenceKeys { ChatInterruptedPrefs.clear(for: key) } }
            guard ownedChildren.allSatisfy({ !$0.started || $0.joined }) else {
                XCTFail("unjoined owned child: preserve its private ledger receipt instead of claiming cleanup")
                return
            }
            do {
                let current = try read()
                assertUnrelatedReceiptsPreserved(current)
                var kept = current.filter { $0.project != project && $0 != sentinel }
                // A deliberately regressed write-back may have deleted a
                // prior fixture receipt. Fail the assertion above, then put
                // back missing baseline identities without overwriting any
                // newer same-PID receipt created outside this fixture.
                for entry in baselineEntries where !kept.contains(entry) {
                    if !kept.contains(where: { $0.pid == entry.pid }) { kept.append(entry) }
                }
                if kept.isEmpty, baseline == nil {
                    if FileManager.default.fileExists(atPath: path.path) { try FileManager.default.removeItem(at: path) }
                } else { try write(kept) }
            } catch {
                // Only the malformed-receipt control intentionally prevents
                // decoding. Restore its captured XCTest-private baseline.
                if let baseline { try baseline.write(to: path, options: .atomic) }
                else if FileManager.default.fileExists(atPath: path.path) { try FileManager.default.removeItem(at: path) }
            }
        }
    }

    private func ledgerFixture() throws -> LedgerFixture {
        guard NSClassFromString("XCTestCase") != nil
                || ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil else {
            throw NSError(domain: "OrphanFixture", code: 2,
                          userInfo: [NSLocalizedDescriptionKey: "private XCTest ledger is required"])
        }
        let path = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-test-\(getpid())-chat_processes.json")
        let baseline: Data?
        let baselineEntries: [Entry]
        if FileManager.default.fileExists(atPath: path.path) {
            baseline = try Data(contentsOf: path)
            baselineEntries = try JSONDecoder().decode([Entry].self, from: baseline!)
        } else { baseline = nil; baselineEntries = [] }
        // append() replaces by PID, so nested controls need distinct synthetic
        // identities even before their LIFO teardown runs. Reserve a free
        // three-PID group from a bounded test-only range against the baseline.
        let occupied = Set(baselineEntries.flatMap { [$0.pid, $0.ownerPid ?? 0] })
        guard let syntheticPID = stride(from: Int32(2_000_190_000), to: Int32(2_000_199_990), by: 10)
            .first(where: { candidate in (0..<3).allSatisfy { !occupied.contains(candidate + Int32($0)) } }) else {
            throw NSError(domain: "OrphanFixture", code: 6,
                          userInfo: [NSLocalizedDescriptionKey: "private synthetic identity range was exhausted"])
        }
        let fixture = LedgerFixture(path: path, baseline: baseline, baselineEntries: baselineEntries,
                                    syntheticPID: syntheticPID, proxyBirth: proxyBirth)
        addTeardownBlock { try fixture.cleanup() }
        return fixture
    }

    private final class OwnedChild {
        let process = Process()
        let exited = DispatchSemaphore(value: 0)
        var started = false
        var joined = false
    }

    private func readyChild(in fixture: LedgerFixture, ignoringTERM: Bool = false) throws -> OwnedChild {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("orphan-child-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let child = OwnedChild()
        fixture.ownedChildren.append(child)
        let ready = directory.appendingPathComponent("ready")
        child.process.executableURL = URL(fileURLWithPath: "/bin/sh")
        let trap = ignoringTERM ? "trap '' TERM; " : ""
        child.process.arguments = ["-c", "umask 077; " + trap + "printf 'ready\\n' > \"$1\"; exec /bin/sleep 60",
                                   "orphan-owned-fixture", ready.path]
        child.process.environment = ["PATH": "/usr/bin:/bin", "HOME": directory.path, "TMPDIR": directory.path]
        child.process.standardInput = FileHandle.nullDevice
        child.process.standardOutput = FileHandle.nullDevice
        child.process.standardError = FileHandle.nullDevice
        child.process.terminationHandler = { _ in child.exited.signal() }
        addTeardownBlock {
            self.stopAndJoin(child)
            guard !child.started || child.joined else { return }
            try FileManager.default.removeItem(at: directory)
        }
        try child.process.run()
        child.started = true
        let deadline = DispatchTime.now() + 3
        while (try? String(contentsOf: ready, encoding: .utf8)) != "ready\n", DispatchTime.now() < deadline {
            Thread.sleep(forTimeInterval: 0.01)
        }
        guard (try? String(contentsOf: ready, encoding: .utf8)) == "ready\n", child.process.isRunning else {
            throw NSError(domain: "OrphanFixture", code: 3,
                          userInfo: [NSLocalizedDescriptionKey: "owned child readiness was not witnessed"])
        }
        return child
    }

    private func birth(of child: OwnedChild) throws -> String {
        guard case .alive(let birth) = ChatProcessLedger.lookupStatus(child.process.processIdentifier, timeout: 0.5),
              !birth.isEmpty else {
            throw NSError(domain: "OrphanFixture", code: 4,
                          userInfo: [NSLocalizedDescriptionKey: "owned child's live birth was not witnessed"])
        }
        return birth
    }

    private func stopAndJoin(_ child: OwnedChild) {
        guard child.started else {
            child.process.terminationHandler = nil
            return
        }
        guard !child.joined else { return }
        if child.process.isRunning { child.process.terminate() }
        var receipt = child.exited.wait(timeout: .now() + 0.5)
        if receipt == .timedOut {
            if child.process.isRunning {
                let pid = child.process.processIdentifier
                if pid > 0 { kill(pid, SIGKILL) }
            }
            receipt = child.exited.wait(timeout: .now() + 3)
        }
        XCTAssertEqual(receipt, .success, "teardown must receive this direct child's terminal receipt")
        guard receipt == .success else { return }
        child.process.waitUntilExit() // terminal handler already witnessed exit
        child.process.terminationHandler = nil
        child.joined = true
        XCTAssertFalse(child.process.isRunning, "owned child must be joined before receipt removal")
    }
}

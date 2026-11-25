import XCTest
@testable import CommandemMenuBar

/// 2026-11-25 incident (app hang, failed auto-restart, 3.7 h chat outage):
/// the Swift-side fixes. Fixture numbers come from the incident report
/// (126 s episode, load 295 on 16 cores, 0.453 s of CPU).
final class IncidentRecoveryTests: XCTestCase {

    // MARK: Fix 3: no restart when descheduled under saturation

    func testLiveVerdictReadsTheFrozenShapeAsDescheduled() {
        // Runnable main that used 4 ms of CPU in a 1 s tick.
        XCTAssertEqual(MainThreadVerdict.live(runState: MainThreadVerdict.stateRunning,
                                              cpuDelta: 0.004, wallDelta: 1), .descheduled)
        // Waiting in the kernel is blocked, whatever the CPU.
        XCTAssertEqual(MainThreadVerdict.live(runState: MainThreadVerdict.stateWaiting,
                                              cpuDelta: 0, wallDelta: 1), .blocked)
        XCTAssertEqual(MainThreadVerdict.live(runState: MainThreadVerdict.stateUninterruptible,
                                              cpuDelta: 0, wallDelta: 1), .blocked)
        // A runnable main that is actually computing is neither.
        XCTAssertEqual(MainThreadVerdict.live(runState: MainThreadVerdict.stateRunning,
                                              cpuDelta: 0.9, wallDelta: 1), .running)
        XCTAssertEqual(MainThreadVerdict.live(runState: MainThreadVerdict.stateRunning,
                                              cpuDelta: 0, wallDelta: 0), .unknown)
    }

    func testSaturatedDescheduledEpisodeIsNotRestartedUntilTheCeiling() {
        // Red before the fix: the production decision restarted at 120 s.
        XCTAssertTrue(RenderWatch.shouldRecover(since: 126.169, threshold: 30, alreadyRecovering: false,
                                                saturated: true), "control: the saturation-only policy restarts at 126 s")
        XCTAssertFalse(RenderWatch.shouldRecover(since: 126.169, threshold: 30, alreadyRecovering: false,
                                                 saturated: true, mainVerdict: .descheduled))
        XCTAssertFalse(RenderWatch.shouldRecover(since: 899, threshold: 30, alreadyRecovering: false,
                                                 saturated: true, mainVerdict: .descheduled))
        XCTAssertTrue(RenderWatch.shouldRecover(since: 900, threshold: 30, alreadyRecovering: false,
                                                saturated: true, mainVerdict: .descheduled),
                      "the hard ceiling restarts even a descheduled episode")
    }

    func testGenuinelyBlockedOrUnknownMainKeepsTheBoundedRestart() {
        for verdict in [MainThreadVerdict.blocked, .running, .unknown] {
            XCTAssertTrue(RenderWatch.shouldRecover(since: 126, threshold: 30, alreadyRecovering: false,
                                                    saturated: true, mainVerdict: verdict), "\(verdict)")
            XCTAssertFalse(RenderWatch.shouldRecover(since: 100, threshold: 30, alreadyRecovering: false,
                                                     saturated: true, mainVerdict: verdict),
                           "the saturated bar (120 s) still applies: \(verdict)")
        }
        // Unsaturated descheduled episodes are not covered by the deferral.
        XCTAssertTrue(RenderWatch.shouldRecover(since: 31, threshold: 30, alreadyRecovering: false,
                                                saturated: false, mainVerdict: .descheduled))
    }

    func testLiveReadingWinsOverTheSampleVerdict() {
        XCTAssertEqual(MainThreadVerdict.combine(live: .blocked, sample: .descheduled), .blocked)
        XCTAssertEqual(MainThreadVerdict.combine(live: .unknown, sample: .descheduled), .descheduled)
        XCTAssertEqual(MainThreadVerdict.combine(live: .running, sample: .descheduled), .running)
    }

    func testLiveMainThreadReadingWorksOnTheTestThread() {
        MainThreadVerdict.captureMainThreadPort()
        let exp = expectation(description: "main hop")
        DispatchQueue.main.async { exp.fulfill() }
        wait(for: [exp], timeout: 5)
        XCTAssertNotNil(MainThreadVerdict.readMainThread(), "thread_info must answer for the captured main port")
    }

    private func sample(leaf: String, leafImage: String) -> String {
        """
        Call graph:
            1561 Thread_1   DispatchQueue_1: com.apple.main-thread  (serial)
            + 1561 start  (in dyld) + 6652  [0x1]
            +   1561 NSApplicationMain  (in AppKit) + 880  [0x2]
            +     1561 CommandemWindowView.projectRow(_:)  (in Commandem) + 3664  [0x3]
            +       1561 View.contextMenu<A>(menuItems:)  (in SwiftUI) + 900  [0x4]
            +         1561 \(leaf)  (in \(leafImage)) + 12  [0x5]
            1561 Thread_2
            + 1561 read  (in libsystem_kernel.dylib) + 8  [0x6]

        Total number in stack (recursive counted multiple, when >=5):

        Binary Images:
        """
    }

    func testFrozenUserSpaceLeafSampleClassifiesAsDescheduled() {
        // The 13:45 shape: main on one user-space leaf in every sample.
        let text = sample(leaf: "specialized _ArrayBuffer._consumeAndCreateNew", leafImage: "libswiftCore.dylib")
        XCTAssertEqual(MainThreadVerdict.fromSample(text), .descheduled)
    }

    func testKernelWaitLeafSampleClassifiesAsBlocked() {
        let text = sample(leaf: "__psynch_cvwait", leafImage: "libsystem_kernel.dylib")
        XCTAssertEqual(MainThreadVerdict.fromSample(text), .blocked)
    }

    func testSpreadLeavesAreNotCalledDescheduled() {
        let text = """
        Call graph:
            1000 Thread_1   DispatchQueue_1: com.apple.main-thread  (serial)
            + 1000 start  (in dyld) + 1  [0x1]
            +   500 a  (in Commandem) + 1  [0x2]
            +   500 b  (in Commandem) + 1  [0x3]

        Binary Images:
        """
        XCTAssertEqual(MainThreadVerdict.fromSample(text), .unknown)
    }

    // MARK: Fix 2: a relaunch that actually relaunches

    private func makeFixture() throws -> (dir: URL, log: URL, marker: URL, receipt: URL) {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("relaunch-test-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        return (dir, dir.appendingPathComponent("open.log"), dir.appendingPathComponent("opened"),
                dir.appendingPathComponent("receipt.json"))
    }

    private func writeScript(_ url: URL, _ body: String) throws {
        try ("#!/bin/sh\n" + body + "\n").write(to: url, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: url.path)
    }

    /// A fake `open` that records its argv and whether the parent was still
    /// alive at call time; `creates` decides whether it "starts" the app.
    private func fakeOpen(_ f: (dir: URL, log: URL, marker: URL, receipt: URL),
                          parent: Int32, creates: Bool) throws -> URL {
        let url = f.dir.appendingPathComponent("fake-open")
        try writeScript(url, """
        if kill -0 \(parent) 2>/dev/null; then alive=yes; else alive=no; fi
        echo "$* parent_alive=$alive" >> '\(f.log.path)'
        \(creates ? "touch '\(f.marker.path)'" : ":")
        """)
        return url
    }

    private func fakeProbe(_ f: (dir: URL, log: URL, marker: URL, receipt: URL)) throws -> URL {
        let url = f.dir.appendingPathComponent("fake-probe")
        try writeScript(url, "[ -e '\(f.marker.path)' ] && echo 424242; exit 0")
        return url
    }

    private func spawn(_ path: String, _ args: [String]) throws -> Process {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: path)
        p.arguments = args
        try p.run()
        addTeardownBlock { if p.isRunning { p.terminate() } }
        return p
    }

    private func lines(_ url: URL) -> [String] {
        ((try? String(contentsOf: url, encoding: .utf8)) ?? "")
            .split(separator: "\n").map(String.init)
    }

    private func receipt(_ url: URL) throws -> [String: Any] {
        let data = try Data(contentsOf: url)
        return try XCTUnwrap(try JSONSerialization.jsonObject(with: data) as? [String: Any])
    }

    func testLegacyFixedSleepRelaunchOpensWhileTheParentIsStillAlive() throws {
        // CONTROL: the instrument can fail. The old `sleep 1; open` helper
        // against a parent that takes 3 s to die calls open with the parent alive.
        let f = try makeFixture()
        let parent = try spawn("/bin/sleep", ["3"])
        let opener = try fakeOpen(f, parent: parent.processIdentifier, creates: true)
        let legacy = try spawn("/bin/sh", ["-c", "sleep 1; \"$2\" \"$1\"", "sh", "/Applications/Fake.app", opener.path])
        legacy.waitUntilExit()
        XCTAssertEqual(lines(f.log), ["/Applications/Fake.app parent_alive=yes"],
                       "the legacy helper raced the dying parent")
    }

    func testRelaunchWaitsForTheParentThenOpensAndVerifies() throws {
        let f = try makeFixture()
        let parent = try spawn("/bin/sleep", ["3"])
        let opener = try fakeOpen(f, parent: parent.processIdentifier, creates: true)
        let probe = try fakeProbe(f)
        let helper = try spawn("/bin/sh", RecoveryRelaunch.arguments(
            bundle: "/Applications/Fake.app", parentPid: parent.processIdentifier, receipt: f.receipt,
            opener: opener.path, probe: probe.path, maxParentWait: 20, verifyWait: 3))
        helper.waitUntilExit()
        XCTAssertEqual(lines(f.log), ["/Applications/Fake.app parent_alive=no"],
                       "open ran exactly once, after the parent was gone")
        let r = try receipt(f.receipt)
        XCTAssertEqual(r["ok"] as? Bool, true)
        XCTAssertEqual(r["attempts"] as? Int, 1)
        XCTAssertEqual(r["new_pid"] as? String, "424242")
        XCTAssertEqual(r["parent_wait_exhausted"] as? Bool, false)
        XCTAssertEqual(r["parent_killed"] as? Bool, false)
    }

    func testRelaunchThatNeverStartsRecordsAFailureAndOneRetryWithNewInstance() throws {
        let f = try makeFixture()
        let parent = try spawn("/bin/sleep", ["1"])
        let opener = try fakeOpen(f, parent: parent.processIdentifier, creates: false)
        let probe = try fakeProbe(f)
        let helper = try spawn("/bin/sh", RecoveryRelaunch.arguments(
            bundle: "/Applications/Fake.app", parentPid: parent.processIdentifier, receipt: f.receipt,
            opener: opener.path, probe: probe.path, maxParentWait: 20, verifyWait: 1))
        helper.waitUntilExit()
        XCTAssertEqual(lines(f.log), ["/Applications/Fake.app parent_alive=no",
                                       "-n /Applications/Fake.app parent_alive=no"])
        let r = try receipt(f.receipt)
        XCTAssertEqual(r["ok"] as? Bool, false)
        XCTAssertEqual(r["attempts"] as? Int, 2)
        XCTAssertEqual(r["new_pid"] as? String, "")
    }

    func testRelaunchBoundsTheParentWaitAndSaysSo() throws {
        let f = try makeFixture()
        let parent = try spawn("/bin/sleep", ["60"])
        let opener = try fakeOpen(f, parent: parent.processIdentifier, creates: true)
        let probe = try fakeProbe(f)
        let helper = try spawn("/bin/sh", RecoveryRelaunch.arguments(
            bundle: "/Applications/Fake.app", parentPid: parent.processIdentifier, receipt: f.receipt,
            opener: opener.path, probe: probe.path, maxParentWait: 1, verifyWait: 2))
        helper.waitUntilExit()
        let r = try receipt(f.receipt)
        XCTAssertEqual(r["parent_wait_exhausted"] as? Bool, true)
        XCTAssertEqual(r["parent_killed"] as? Bool, true)
        XCTAssertEqual(r["ok"] as? Bool, true)
        XCTAssertFalse(parent.isRunning, "a parent that outlives the bound is killed, not raced")
    }

    func testReceiptSummaryNamesEveryField() throws {
        let data = Data(#"{"ok":false,"attempts":2,"new_pid":""}"#.utf8)
        let line = try XCTUnwrap(RecoveryRelaunch.summary(of: data))
        XCTAssertTrue(line.contains("ok=0") || line.contains("ok=false") || line.contains("ok=\(false)"), line)
        XCTAssertTrue(line.contains("attempts=2"), line)
    }

    // MARK: Fix 5: the reaper never returns silently

    private let fakeLstart = "Fri May 23 10:00:00 2026"
    private var myLstart: String { ChatProcessLedger.realLstart(getpid()) }

    private func owned(_ pid: Int32, owner: Int32 = getpid(), ownerLstart: String? = nil) -> ChatProcessLedger.Entry {
        let entry = ChatProcessLedger.Entry(pid: pid, lstart: fakeLstart, project: "incident-\(pid)", agent: "claude",
                                            ownerPid: owner, ownerLstart: ownerLstart ?? myLstart)
        ChatProcessLedger.append(entry)
        addTeardownBlock { ChatProcessLedger.remove(pid: pid) }
        return entry
    }

    func testReaperWithEveryLookupFailedNamesEachEntryAndSummarizes() {
        let entries = [owned(2_000_001_001), owned(2_000_001_002)]
        var logged: [String] = []
        let result = ChatProcessLedger.reapOwnChatProxies(
            boundedWaitSeconds: 0, lookupTimeout: 0.05,
            statusLookup: { _, _ in .lookupFailed },
            signal: { _ in XCTFail("nothing unresolved may be signalled"); return false },
            log: { logged.append($0) })
        XCTAssertTrue(result.isEmpty)
        for e in entries {
            XCTAssertEqual(logged.filter { $0.hasPrefix("RECOVERY-REAP-UNRESOLVED pid=\(e.pid) ") }.count, 1,
                           "one unresolved line per entry: \(logged)")
        }
        XCTAssertEqual(logged.filter { $0.hasPrefix("RECOVERY-REAP-SUMMARY ") }.count, 1, "\(logged)")
        XCTAssertTrue(logged.last?.contains("outcome=self-lookup-failed") == true, "\(logged)")
    }

    func testReaperWithUnreadableCandidatesStillNamesThemAndSummarizes() {
        let entries = [owned(2_000_001_011), owned(2_000_001_012)]
        let me = getpid(), mine = myLstart
        var logged: [String] = []
        let result = ChatProcessLedger.reapOwnChatProxies(
            boundedWaitSeconds: 0, lookupTimeout: 0.05,
            statusLookup: { pid, _ in pid == me ? .alive(mine) : .lookupFailed },
            signal: { _ in XCTFail("unreadable identity must never be signalled"); return false },
            log: { logged.append($0) })
        XCTAssertTrue(result.isEmpty)
        for e in entries {
            XCTAssertEqual(logged.filter { $0.hasPrefix("RECOVERY-REAP-UNRESOLVED pid=\(e.pid) ") }.count, 1, "\(logged)")
        }
        XCTAssertTrue(logged.last?.hasPrefix("RECOVERY-REAP-SUMMARY outcome=nothing-to-reap") == true, "\(logged)")
    }

    func testReaperReadsIdentityWithOneBatchedLookupPerPhase() {
        let entries = (0..<4).map { owned(2_000_001_020 + Int32($0)) }
        let me = getpid(), mine = myLstart, fake = fakeLstart
        var batches: [[Int32]] = []
        var signalled: [Int32] = []
        var logged: [String] = []
        let result = ChatProcessLedger.reapOwnChatProxies(
            boundedWaitSeconds: 0, lookupTimeout: 0.05,
            signal: { signalled.append($0); return true },
            batchLookup: { pids, _ in
                batches.append(pids)
                var map: [Int32: String] = [me: mine]
                for p in pids where p != me { map[p] = fake }
                return map
            },
            log: { logged.append($0) })
        XCTAssertEqual(Set(result), Set(entries.map { $0.pid }))
        XCTAssertEqual(batches.count, 2, "selection + pre-signal revalidation, not one ps per process: \(batches)")
        XCTAssertEqual(Set(signalled), Set(entries.map { $0.pid }))
        XCTAssertEqual(logged.filter { $0.hasPrefix("RECOVERY-REAPED") }.count, 4, "\(logged)")
        XCTAssertTrue(logged.last?.contains("lookups=2") == true, "\(logged)")
    }

    func testReaperStopsStartingTargetsOnceTheBudgetIsSpent() {
        let entries = (0..<4).map { owned(2_000_001_030 + Int32($0)) }
        let me = getpid(), mine = myLstart, fake = fakeLstart
        var clock = 0.0
        var dead = Set<Int32>()
        var logged: [String] = []
        var signalled: [Int32] = []
        _ = ChatProcessLedger.reapOwnChatProxies(
            boundedWaitSeconds: 0, lookupTimeout: 0.05, totalBudgetSeconds: 5,
            statusLookup: { pid, _ in
                if pid == me { return .alive(mine) }
                return dead.contains(pid) ? .dead : .alive(fake)
            },
            signal: { signalled.append($0); dead.insert($0); return true },
            monotonic: { clock += 1.5; return clock },
            log: { logged.append($0) })
        XCTAssertLessThan(signalled.count, entries.count, "the budget must stop later targets")
        XCTAssertTrue(logged.contains { $0.contains("status=budget-exhausted") }, "\(logged)")
        XCTAssertTrue(logged.last?.contains("overBudget=") == true && logged.last?.contains("overBudget=0") == false, "\(logged)")
    }

    func testBatchPsOutputParsesPidAndLstart() {
        let map = ChatProcessLedger.parseBatchLstart("  97903 Tue Nov 25 02:35:43 2026\n    1 Mon Nov 24 09:00:00 2026\n")
        XCTAssertEqual(map[97903], "Tue Nov 25 02:35:43 2026")
        XCTAssertEqual(map[1], "Mon Nov 24 09:00:00 2026")
        XCTAssertTrue(ChatProcessLedger.parseBatchLstart("garbage\n\n").isEmpty)
    }

    func testRealBatchLookupAnswersForThisProcessWithOneSpawn() throws {
        let map = try XCTUnwrap(ChatProcessLedger.runBatchLstart([getpid(), 2_000_001_999], timeout: 5))
        XCTAssertEqual(map[getpid()], myLstart)
        XCTAssertNil(map[2_000_001_999])
    }

    // MARK: Fix 7: watchdog thread hygiene

    private func source(_ name: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        return try String(contentsOf: root.appendingPathComponent(name), encoding: .utf8)
    }

    private func constructors(_ text: String) -> Int {
        text.split(separator: "\n").filter { !$0.trimmingCharacters(in: .whitespaces).hasPrefix("//") }
            .joined(separator: "\n").components(separatedBy: "ISO8601DateFormatter(").count - 1
    }

    func testRecoveryAndTracePathsConstructNoPerCallFormatter() throws {
        let chat = try source("CommandemChat.swift")
        let start = try XCTUnwrap(chat.range(of: "enum ChatTrace {"))
        let end = try XCTUnwrap(chat.range(of: "// `chats` is intentionally not @Published", range: start.upperBound..<chat.endIndex))
        XCTAssertEqual(constructors(String(chat[start.lowerBound..<end.lowerBound])), 0, "CHATTRACE_BUILDS_A_FORMATTER_PER_LINE")
        XCTAssertEqual(constructors(try source("InteractionEventJournal.swift")), 0,
                       "NOTIFICATION_JOURNAL_BUILDS_A_FORMATTER_PER_POST")
        // RenderWatch keeps exactly one cached static (`stampFormatter`); a per-call one would make it 2+.
        XCTAssertLessThanOrEqual(constructors(try source("RenderWatch.swift")), 1)
        XCTAssertEqual(constructors(try source("RecoveryRelaunch.swift")), 0)
        // The instrument can fail: it counts a constructor when one is present.
        XCTAssertEqual(constructors("let f = ISO8601DateFormatter()"), 1)
    }

    func testSharedStampFormattersMatchAFreshFormatter() {
        let date = Date(timeIntervalSince1970: 1_764_078_379.123)
        let plain = ISO8601DateFormatter()
        XCTAssertEqual(ISODateCache.string(from: date), plain.string(from: date))
        let frac = ISO8601DateFormatter()
        frac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        XCTAssertEqual(ISODateCache.fractionalString(from: date), frac.string(from: date))
        XCTAssertEqual(ISODateCache.parseFractional(frac.string(from: date)), frac.date(from: frac.string(from: date)))
    }

    func testHostPressureNoteNeedsNoSubprocessAndNamesItsFields() {
        let line = HostPressureNote.line()
        for field in ["memLevel=", "swapUsed=", "diskFree="] { XCTAssertTrue(line.contains(field), line) }
    }
}

import XCTest
@testable import CommandemMenuBar

/// The crash logger has to work on the worst thread on the worst day, so the
/// parts that could silently fail are pinned here rather than trusted.
final class CrashLoggerTests: XCTestCase {

    /// A crash handler that blocks on a held lock reports NOTHING -- and it
    /// runs precisely when something is mid-update holding one. try() means a
    /// contended read degrades to a labelled unknown instead of hanging the
    /// dying process.
    func testContextReadNeverBlocks() {
        let done = expectation(description: "context returned")
        RenderWatch.withLockHeldForTesting {
            DispatchQueue.global().async {
                let ctx = RenderWatch.contextForCrash()
                XCTAssertEqual(ctx, "unknown(lock held)",
                               "a contended read must degrade, not block")
                done.fulfill()
            }
            // Hold it long enough that a blocking implementation would miss
            // the expectation entirely.
            Thread.sleep(forTimeInterval: 0.3)
        }
        wait(for: [done], timeout: 2)
    }

    /// And it must actually write where the wedge log lives, since that is the
    /// file anyone debugging a freeze already reads.
    func testCrashLineLandsInTheStormLog() throws {
        // ISOLATED: this used to write through the process-global stormLog
        // into the OWNER'S real render_storms.log -- the very file the
        // release bar's quiet-week evidence reads (41 probe lines had
        // accumulated there). The injectable seam keeps the append/rotate
        // contract under test without polluting field evidence.
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("crashlogger-test-\(UUID().uuidString)")
        let log = dir.appendingPathComponent("render_storms.log")
        defer { try? FileManager.default.removeItem(at: dir) }
        let marker = "CRASH exception TestException: probe pane=unit-test"
        RenderWatch.persistForTesting(marker, to: log)
        let text = try String(contentsOf: log, encoding: .utf8)
        XCTAssertTrue(text.contains(marker),
                      "the crash line must reach render_storms.log, the file a freeze "
                      + "investigation already opens")
    }
}

/// persist() used to tear lines under concurrent appends (47 blank lines and
/// ~70 fragments in one day's real log). Every append must now be one intact line.
final class RenderLogAppendTests: XCTestCase {
    func testConcurrentAppendsStayWholeLines() throws {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("renderlog-append-\(UUID().uuidString)")
        let log = dir.appendingPathComponent("render_storms.log")
        defer { try? FileManager.default.removeItem(at: dir) }
        let threads = 16, perThread = 40
        let padding = String(repeating: "x", count: 200)   // 640 lines stay under the 256KB rotation cap
        DispatchQueue.concurrentPerform(iterations: threads) { t in
            for i in 0..<perThread {
                RenderWatch.persistForTesting("T\(t)-\(i) \(padding) END", to: log)
            }
        }
        let text = try String(contentsOf: log, encoding: .utf8)
        let lines = text.split(separator: "\n", omittingEmptySubsequences: false).dropLast()
        XCTAssertEqual(lines.count, threads * perThread, "every append is exactly one line")
        XCTAssertFalse(lines.contains { $0.isEmpty }, "no blank lines")
        var seen = Set<String>()
        for line in lines {
            XCTAssertTrue(line.hasSuffix(padding + " END"), "torn line: \(line.prefix(80))")
            let words = line.split(separator: " ")
            let key = words.first { $0.hasPrefix("T") && $0.contains("-") }.map(String.init) ?? "?"
            seen.insert(key)
        }
        XCTAssertEqual(seen.count, threads * perThread, "no line lost or duplicated")
    }
}

final class RenderLogTagTests: XCTestCase {
    func testLineTagFormat() {
        XCTAssertEqual(RenderWatch.lineTag(pid: 7141, commit: "abc1234", debug: false), "[pid=7141 build=abc1234]")
        XCTAssertEqual(RenderWatch.lineTag(pid: 9, commit: "abc1234", debug: true), "[pid=9 build=abc1234+debug]")
        XCTAssertEqual(RenderWatch.lineTag(pid: 9, commit: nil, debug: false), "[pid=9 build=unknown]")
        XCTAssertEqual(RenderWatch.lineTag(pid: 9, commit: "", debug: false), "[pid=9 build=unknown]")
    }

    func testPersistedLinesCarryPidAndBuildTag() throws {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("renderlog-tag-\(UUID().uuidString)")
        let log = dir.appendingPathComponent("render_storms.log")
        defer { try? FileManager.default.removeItem(at: dir) }
        let pid = ProcessInfo.processInfo.processIdentifier
        // STALL lines carry the window field after the message: the id when
        // the window is known, "?" when it is not. Each form is pinned exactly.
        RenderWatch.persistForTesting("STALL probe", to: log, window: "tag-fixture")
        RenderWatch.persistForTesting("STALL probe", to: log)
        let lines = try String(contentsOf: log, encoding: .utf8)
            .split(separator: "\n", omittingEmptySubsequences: true).map(String.init)
        XCTAssertEqual(lines.count, 2, lines.joined(separator: "\n"))
        for (line, window) in zip(lines, ["tag-fixture", "?"]) {
            XCTAssertNotNil(line.range(of: "^\\S+ \\[pid=\(pid) build=\\S+\\] STALL probe window=\(NSRegularExpression.escapedPattern(for: window))$",
                                       options: .regularExpression), line)
            XCTAssertTrue(line.hasSuffix(" window=\(window)"), "window field present: \(line)")
        }
    }
}

final class RenderLogSaturationLabelTests: XCTestCase {
    func testLabelMarksOnlyGenuineSaturation() {
        // The owner's ordinary state (about 1.0/core on 16 cores) is not saturation.
        XCTAssertEqual(RenderWatch.loadNote(load: 15.99, cores: 16), " load=15.99/16c")
        XCTAssertEqual(RenderWatch.loadNote(load: 24.0, cores: 16), " load=24.00/16c")   // exactly 1.5/core
        XCTAssertEqual(RenderWatch.loadNote(load: 24.5, cores: 16), " load=24.50/16c SATURATED")
        XCTAssertEqual(RenderWatch.loadNote(load: 190, cores: 16), " load=190.00/16c SATURATED")
        XCTAssertEqual(RenderWatch.loadNote(load: 0.5, cores: 0), " load=0.50/0c")
    }
}

final class RenderWatchHarnessIsolationTests: XCTestCase {
    private let real = URL(fileURLWithPath: "/real/support", isDirectory: true)
    private let tmp = URL(fileURLWithPath: "/tmp", isDirectory: true)

    func testHarnessWithoutOverrideGetsItsOwnTempDir() {
        for key in ["COMMANDEM_LIVE_SNAPSHOT", "POLARIS_SNAPSHOT", "COMMANDEM_SOAK"] {
            let root = RenderWatch.diagnosticsRoot(env: [key: "/x"], resolved: real, temp: tmp, pid: 42)
            XCTAssertEqual(root.path, "/tmp/commandem-harness-renderwatch-42", key)
        }
    }

    func testHarnessWithExplicitSupportDirKeepsItSoSoakCanReadItsOwnLog() {
        let env = ["COMMANDEM_SOAK": "1", "COMMANDEM_SUPPORT_DIR": "/soak/support"]
        XCTAssertEqual(RenderWatch.diagnosticsRoot(env: env, resolved: real, temp: tmp, pid: 1), real)
    }

    func testOrdinaryAppKeepsTheRealSupportDir() {
        XCTAssertEqual(RenderWatch.diagnosticsRoot(env: [:], resolved: real, temp: tmp, pid: 1), real)
        XCTAssertEqual(RenderWatch.diagnosticsRoot(env: ["COMMANDEM_DEBUG_FREEZE_MS": "5"], resolved: real, temp: tmp, pid: 1), real)
    }

    func testTrackingRunLoopModesAreNotStalls() {
        XCTAssertTrue(RenderWatch.isTrackingRunLoopMode("NSEventTrackingRunLoopMode"))
        XCTAssertTrue(RenderWatch.isTrackingRunLoopMode("NSModalPanelRunLoopMode"))
        XCTAssertFalse(RenderWatch.isTrackingRunLoopMode("kCFRunLoopDefaultMode"))
        XCTAssertFalse(RenderWatch.isTrackingRunLoopMode(nil))
    }

    /// The live signal itself: while a real NSEventTracking-mode run loop turn
    /// runs on main, the background-readable mode is the tracking one. This
    /// proves CFRunLoopCopyCurrentMode works cross-thread, not just the mapping.
    func testMainRunLoopModeIsVisibleFromABackgroundThreadDuringTracking() {
        let seen = expectation(description: "tracking mode observed off-main")
        DispatchQueue.main.async {
            let mode = RunLoop.Mode.eventTracking
            RunLoop.main.perform(inModes: [mode]) {
                DispatchQueue.global().async {
                    let m = CFRunLoopCopyCurrentMode(CFRunLoopGetMain())?.rawValue as String?
                    if RenderWatch.isTrackingRunLoopMode(m) { seen.fulfill() }
                }
                // Hold main inside the tracking-mode turn long enough for the probe.
                Thread.sleep(forTimeInterval: 0.3)
            }
            RunLoop.main.run(mode: mode, before: Date(timeIntervalSinceNow: 1))
        }
        wait(for: [seen], timeout: 5)
    }
}

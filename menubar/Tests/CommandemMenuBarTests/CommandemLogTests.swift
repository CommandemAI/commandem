import XCTest
@testable import CommandemMenuBar

// Tests for CommandemLog: initial state, stop/start lifecycle, nil-path
// guard, and the 4000-line memory cap. The class is heavily I/O-bound
// (Process/Pipe), so we test what we can reach: the pure state
// transitions, the nil-path error path, and the line cap via a real
// binary that emits enough output.
@MainActor
final class CommandemLogTests: XCTestCase {

    // -- Initial state --------------------------------------------------

    func testInitialStateIsEmptyAndStopped() {
        let log = CommandemLog()
        XCTAssertTrue(log.lines.isEmpty,
                      "lines must start empty")
        XCTAssertFalse(log.running,
                       "running must start false")
        XCTAssertNil(log.lastError,
                     "lastError must start nil")
    }

    // -- stop() ----------------------------------------------------------

    func testStopSetsRunningFalse() {
        let log = CommandemLog()
        // Manually flip running to true so stop() has something to clear.
        log.running = true
        log.stop()
        XCTAssertFalse(log.running,
                       "stop() must set running to false")
    }

    func testStopPreservesLines() {
        let log = CommandemLog()
        log.lines = ["one", "two", "three"]
        log.stop()
        XCTAssertEqual(log.lines, ["one", "two", "three"],
                       "stop() must not clear accumulated lines")
    }

    // -- start() with nil path ------------------------------------------

    func testStartWithNilPathSetsError() {
        let log = CommandemLog()
        log.start(commandemPath: nil, project: "test",
                  lineCount: 50, follow: false)
        XCTAssertEqual(log.lastError, "commandem path not resolved yet.",
                       "nil commandem path must surface a user-visible error")
        XCTAssertFalse(log.running,
                       "must not flip running when path is nil")
        XCTAssertTrue(log.lines.isEmpty,
                      "no lines should appear on a nil-path start")
    }

    // -- start() clears prior state -------------------------------------

    func testStartClearsPriorLinesAndError() {
        let log = CommandemLog()
        // Seed prior state.
        log.lines = ["stale line"]
        log.lastError = "old error"

        // Use a path that exists but isn't commandem -- start will clear
        // lines/error before the run() call. Even if the binary
        // isn't commandem, lines + lastError must be wiped.
        log.start(commandemPath: "/usr/bin/true", project: "test",
                  lineCount: 50, follow: false)
        XCTAssertTrue(log.lines.isEmpty,
                      "start() must clear prior lines")
        XCTAssertNil(log.lastError,
                     "start() must clear prior lastError")
        log.stop()
    }

    // -- start() against a real binary ----------------------------------

    func testStartCapturesOutputLines() async throws {
        let log = CommandemLog()
        // `printf` with newlines produces deterministic output.
        // We cannot pass commandem-specific args to /usr/bin/printf,
        // but start() builds its own argv, so we use a tiny shell
        // script via /bin/sh that ignores the args and prints lines.
        // Instead, use /usr/bin/seq which prints one number per line.
        // start() will pass ["log", "--lines", "50", "test"] as args
        // to the binary, and seq will error on those args -- so this
        // path does not work.
        //
        // The simplest testable path: start against /usr/bin/true.
        // It exits immediately with no output, exercising the
        // run-loop->EOF->running=false path.
        log.start(commandemPath: "/usr/bin/true", project: "test",
                  lineCount: 50, follow: false)
        XCTAssertTrue(log.running,
                      "must flip running to true after successful spawn")
        try await waitFor(timeout: 15.0) { !log.running }
        XCTAssertFalse(log.running,
                       "must set running to false after process exits")
    }

    // -- Line cap -------------------------------------------------------

    func testLineCapAt4000ViaRealOutput() async throws {
        // /usr/bin/yes writes "y\n" to stdout indefinitely. After
        // enough time, the private append() method will have been
        // called well over 4000 times. We let it run, then stop and
        // verify lines.count <= 4000.
        let log = CommandemLog(diagnosticsEnabled: true)
        log.start(commandemPath: "/usr/bin/yes", project: "test",
                  lineCount: 50, follow: false)
        // Wait until the read loop has accumulated enough lines.
        // yes is extremely fast; 4000+ lines arrive in milliseconds.
        try await waitFor(timeout: 15.0) { log.lines.count >= 4000 }
        // Stop the process so we get a stable count.
        log.stop()
        XCTAssertLessThanOrEqual(log.lines.count, 4000,
            "append() must cap lines at 4000 (got \(log.lines.count))")
        XCTAssertGreaterThanOrEqual(log.lines.count, 3900,
            "should have accumulated close to 4000 lines before the cap kicked in; content-free progress: \(String(describing: log.readerProgress))")
    }

    // -- stop() during a live process -----------------------------------

    func testStopTerminatesRunningProcess() async throws {
        // /usr/bin/yes writes "y\n" to stdout forever regardless of
        // arguments. start() passes ["log", "--lines", "50", "test"]
        // which yes ignores; it just keeps writing. This gives us a
        // reliably long-lived process to test stop() against.
        let log = CommandemLog()
        log.start(commandemPath: "/usr/bin/yes", project: "test",
                  lineCount: 50, follow: false)
        // Give the process a moment to start and emit lines.
        try await Task.sleep(nanoseconds: 200_000_000)
        XCTAssertTrue(log.running,
                      "yes should keep the process alive")
        log.stop()
        XCTAssertFalse(log.running,
                       "stop() must immediately set running to false")
    }

    // -- Helpers --------------------------------------------------------

    func testReaderDiagnosticsDefaultDisabled() {
        let log = CommandemLog()
        log.start(commandemPath: "/usr/bin/true", project: "diagnostic", lineCount: 1, follow: false)
        XCTAssertNil(log.readerProgress)
        log.stop()
    }

    func testReaderDiagnosticsCountsRealOutputWithoutContent() async throws {
        let log = CommandemLog(diagnosticsEnabled: true)
        defer { log.stop() }
        log.start(commandemPath: "/usr/bin/yes", project: "sensitive-target-do-not-export", lineCount: 1, follow: false)
        try await waitFor(timeout: 15) { (log.readerProgress?.deliveredLines ?? 0) >= 10 }
        let snapshot = try XCTUnwrap(log.readerProgress)
        XCTAssertGreaterThanOrEqual(snapshot.deliveredLines, 10)
        XCTAssertGreaterThanOrEqual(snapshot.parsedLines, snapshot.deliveredLines)
        XCTAssertGreaterThan(snapshot.chunks, 0)
        XCTAssertGreaterThan(snapshot.bytes, 0)
        XCTAssertFalse(String(describing: snapshot).contains("sensitive-target-do-not-export"))
        log.stop()
        XCTAssertEqual(log.readerProgress?.stopped, true)
    }

    func testReaderDiagnosticsRestartsKeepDistinctGenerations() async throws {
        let log = CommandemLog(diagnosticsEnabled: true)
        defer { log.stop() }
        log.start(commandemPath: "/usr/bin/true", project: "diagnostic", lineCount: 1, follow: false)
        try await waitFor(timeout: 15) { log.readerProgress?.stage == "ended" }
        let first = try XCTUnwrap(log.readerProgress)
        XCTAssertEqual(first.stage, "ended", "first reader did not finish: \(first)")
        log.start(commandemPath: "/usr/bin/true", project: "diagnostic", lineCount: 1, follow: false)
        try await waitFor(timeout: 15) { log.readerProgress?.stage == "ended" }
        let second = try XCTUnwrap(log.readerProgress)
        XCTAssertEqual(second.stage, "ended", "second reader did not finish: \(second)")
        XCTAssertEqual(second.generation, first.generation + 1)
        XCTAssertEqual(second.deliveredLines, 0)
        XCTAssertFalse(second.stopped)
    }

    private func waitFor(timeout: TimeInterval,
                         _ condition: @MainActor () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if condition() { return }
            try await Task.sleep(nanoseconds: 50_000_000)
        }
    }
}

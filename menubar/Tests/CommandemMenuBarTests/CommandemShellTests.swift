import XCTest
@testable import CommandemMenuBar

// Tests for CommandemShell: the Line model + clear() + the
// run-against-a-fake-binary path. We use /usr/bin/true to verify
// run() exits cleanly without depending on any shell-installed
// program, and /usr/bin/printf to verify stdout capture.
@MainActor
final class CommandemShellTests: XCTestCase {

    func testClearEmptiesLines() {
        let s = CommandemShell(project: "test", interactiveShell: false)
        // Manually populate (lines is @Published; assignable in tests).
        s.lines = [
            CommandemShell.Line(kind: .command, text: "echo hi"),
            CommandemShell.Line(kind: .stdout, text: "hi"),
            CommandemShell.Line(kind: .status, text: "[exit 0]"),
        ]
        s.clear()
        XCTAssertTrue(s.lines.isEmpty)
    }

    func testLineIDsAreStable() {
        // Identifiable id must be unique per Line so SwiftUI ForEach
        // doesn't conflate them.
        let a = CommandemShell.Line(kind: .stdout, text: "same text")
        let b = CommandemShell.Line(kind: .stdout, text: "same text")
        XCTAssertNotEqual(a.id, b.id,
                          "two lines with identical text must still be distinct rows")
    }

    func testRunCommandAddsCommandLineAndStatus() async throws {
        let s = CommandemShell(project: "test", interactiveShell: false)
        let tmp = NSTemporaryDirectory()
        s.run(cmd: "true", in: tmp)
        // run() spawns a Process via DispatchQueue.global; poll for
        // completion rather than guessing a sleep duration. zsh -i
        // can take many seconds to load .zshrc on a loaded
        // machine; the cap bounds a true hang, not normal latency.
        try await waitFor(timeout: 20.0) { !s.running }
        XCTAssertFalse(s.running,
                       "run must clear `running` after the process exits")
        // First line is the user's command echo. CommandemShell.run
        // is deliberately quiet on exit 0 (no "[exit 0]" noise), so
        // a successful `true` leaves just the command line itself.
        XCTAssertEqual(s.lines.first?.kind, .command)
        XCTAssertEqual(s.lines.first?.text, "$ true")
    }

    func testNonZeroExitAddsStatusLine() async throws {
        // The complementary contract: a failing command emits an
        // "[exit N]" status line. `false` always exits 1 -- universal
        // tiny binary.
        let s = CommandemShell(project: "test", interactiveShell: false)
        s.run(cmd: "false", in: NSTemporaryDirectory())
        try await waitFor(timeout: 20.0) { !s.running }
        XCTAssertTrue(s.lines.contains(where: { $0.kind == .status }),
                      "non-zero exit must surface a [exit N] line")
    }

    func testRunRecordsHistory() async throws {
        let s = CommandemShell(project: "test", interactiveShell: false)
        s.run(cmd: "true", in: NSTemporaryDirectory())
        try await waitFor(timeout: 20.0) { !s.running }
        XCTAssertEqual(s.history.last, "true",
                       "every run appends the command to history (for ↑/↓ nav)")
    }

    // waitFor polls `condition` on the main actor every 50ms until
    // true or `timeout` elapses. Used instead of a flat sleep so the
    // tests pass on cold machines + busy CI without artificially
    // inflating the wait.
    private func waitFor(timeout: TimeInterval,
                         _ condition: @MainActor () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if condition() { return }
            try await Task.sleep(nanoseconds: 50_000_000)
        }
    }
}

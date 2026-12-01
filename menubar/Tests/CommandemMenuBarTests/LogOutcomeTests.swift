import XCTest
@testable import CommandemMenuBar

// The Output tab maps `commandem log` by exit status, never by stderr prose.
final class LogOutcomeTests: XCTestCase {
    func testZeroIsTail() {
        XCTAssertEqual(LogOutcome.map(exitStatus: 0, output: ["a"]), .tail)
    }

    func testNoLogStatusIsEmptyStateEvenWithDifferentProse() {
        XCTAssertEqual(LogOutcome.map(exitStatus: 3, output: ["something else entirely"]), .noLogSet)
        XCTAssertEqual(LogOutcome.map(exitStatus: 3, output: []), .noLogSet)
    }

    func testOtherFailureIsReadErrorWithReason() {
        XCTAssertEqual(
            LogOutcome.map(exitStatus: 1, output: ["commandem: tailing /x", "commandem: tail failed: denied", ""]),
            .readFailed(reason: "tail failed: denied"))
        // Prose that merely looks like the no-log message must not be mistaken for it.
        XCTAssertEqual(
            LogOutcome.map(exitStatus: 1, output: ["commandem: no log resolvable for X."]),
            .readFailed(reason: "no log resolvable for X."))
        XCTAssertEqual(LogOutcome.map(exitStatus: 2, output: []), .readFailed(reason: "exit status 2"))
    }

    @MainActor
    func testLogMapsRealProcessExitStatus() async throws {
        let dir = NSTemporaryDirectory() + "logoutcome-\(UUID().uuidString)"
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(atPath: dir) }
        let script = dir + "/fake"
        try "#!/bin/sh\necho 'commandem: no log resolvable for X.' >&2\nexit 3\n"
            .write(toFile: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script)
        let log = CommandemLog()
        log.start(commandemPath: script, project: "X", lineCount: 10, follow: false)
        let deadline = Date().addingTimeInterval(15)
        while log.running && Date() < deadline { try await Task.sleep(nanoseconds: 50_000_000) }
        XCTAssertEqual(log.outcome, .noLogSet)
        XCTAssertTrue(log.lines.isEmpty, "stderr prose must not render as log lines")
    }
}

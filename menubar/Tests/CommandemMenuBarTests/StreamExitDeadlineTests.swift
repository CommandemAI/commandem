import Foundation
import XCTest
@testable import CommandemMenuBar

/// No process is launched: these receivers withhold only the termination observation.
/// Actual owned TERM resistance/KILL closure is covered by SidebarStreamLifecycleReceivingTests.
final class StreamExitDeadlineTests: XCTestCase {
    private final class Lines: @unchecked Sendable {
        private let lock = NSLock()
        private var value: [String] = []
        func append(_ line: String) { lock.lock(); value.append(line); lock.unlock() }
        var all: [String] { lock.lock(); defer { lock.unlock() }; return value }
    }

    func testMissingExitObservationReturnsByDeadlineWithoutInventingExit() async throws {
        let returned = expectation(description: "waitForExit returns within its production deadline")
        let deadline = expectation(description: "deadline records exitPending")
        let lines = Lines()
        let diagnostics = StreamAttemptDiagnostics(requesterID: UUID()) { line in
            lines.append(line)
            if line.contains("event=exitDeadline reason=exitPending") { deadline.fulfill() }
        }
        let stdout = Pipe(), stderr = Pipe()
        let attempt = try StreamAttemptTransport(stdout: stdout.fileHandleForReading,
                                                 stderr: stderr.fileHandleForReading,
                                                 diagnostics: diagnostics)
        defer {
            attempt.closeUnstarted()
            for h in [stdout.fileHandleForReading, stdout.fileHandleForWriting,
                      stderr.fileHandleForReading, stderr.fileHandleForWriting] { try? h.close() }
        }
        let waiter = Task {
            _ = await attempt.waitForExit() // Existing baseline API; no timeout seam required.
            returned.fulfill()
        }
        await fulfillment(of: [returned, deadline], timeout: 4.5)
        XCTAssertFalse(diagnostics.snapshot().processExited,
                       "a deadline is neither child exit nor a successful join")
        XCTAssertNil(diagnostics.snapshot().exitCode)
        XCTAssertTrue(lines.all.contains { $0.contains("event=exitDeadline reason=exitPending") })
        // Always release the old unbounded baseline waiter after the finite assertion.
        // This is fixture cleanup, never evidence of actual child exit.
        attempt.observeExit()
        await waiter.value
        _ = await attempt.waitForExit() // The late observation must remain consumable.
    }

    func testObservedExitReturnsPromptlyWithoutDeadlineDiagnostic() async throws {
        let returned = expectation(description: "already-observed exit returns promptly")
        let lines = Lines()
        let diagnostics = StreamAttemptDiagnostics(requesterID: UUID()) { lines.append($0) }
        let stdout = Pipe(), stderr = Pipe()
        let attempt = try StreamAttemptTransport(stdout: stdout.fileHandleForReading,
                                                 stderr: stderr.fileHandleForReading,
                                                 diagnostics: diagnostics)
        defer {
            attempt.closeUnstarted()
            for h in [stdout.fileHandleForReading, stdout.fileHandleForWriting,
                      stderr.fileHandleForReading, stderr.fileHandleForWriting] { try? h.close() }
        }
        diagnostics.record(.processExited, reason: .exited, code: 0)
        attempt.observeExit()
        let waiter = Task { _ = await attempt.waitForExit(); returned.fulfill() }
        await fulfillment(of: [returned], timeout: 0.5)
        await waiter.value
        XCTAssertTrue(diagnostics.snapshot().processExited)
        XCTAssertEqual(diagnostics.snapshot().exitCode, 0)
        XCTAssertFalse(lines.all.contains { $0.contains("event=exitDeadline") })
    }
}

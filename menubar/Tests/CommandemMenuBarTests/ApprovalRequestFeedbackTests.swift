import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ApprovalRequestFeedbackTests: XCTestCase {
    private func alwaysBody(_ name: String, endMarker: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/\(name)"), encoding: .utf8)
        let start = try XCTUnwrap(source.range(of: "private func always("))
        let end = try XCTUnwrap(source.range(of: endMarker, range: start.upperBound..<source.endIndex))
        return String(source[start.lowerBound..<end.lowerBound])
    }

    private func assertAwaitedFeedback(_ body: String, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(body.contains("await CommandemExec.capture"), "scoped approval must await its actual CLI result", file: file, line: line)
        XCTAssertTrue(body.contains("CommandemDispatch.approveToolAlwaysArgs"), "reuse the real argument builder", file: file, line: line)
        XCTAssertFalse(body.contains("CommandemDispatch.approveToolAlways("), "fire-and-forget cannot report acceptance", file: file, line: line)
        XCTAssertFalse(body.contains("pendingApprovals.removeAll"), "the authoritative stream owns pending-row reconciliation", file: file, line: line)
        XCTAssertFalse(body.contains("Always allowing"), "delivery is not proof of a durable grant", file: file, line: line)
        XCTAssertFalse(body.contains("Saved"), "the legacy bridge may acknowledge delivery only", file: file, line: line)
        XCTAssertTrue(body.contains("result.ok") && body.contains("result.combined"), "accepted/failure feedback must consume the actual status and diagnostic", file: file, line: line)
        XCTAssertTrue(body.contains("Approval request accepted"), file: file, line: line)
        XCTAssertTrue(body.contains("Approval request failed"), file: file, line: line)
        guard let requested = body.range(of: "model.flash(\"Requested"), let task = body.range(of: "Task {") else {
            XCTFail("missing immediate Requested feedback or owned async request", file: file, line: line)
            return
        }
        XCTAssertLessThan(requested.lowerBound, task.lowerBound, "Requested must precede asynchronous completion", file: file, line: line)
    }

    func testApprovalsInboxAlwaysWaitsWithoutClaimingPersistence() throws {
        assertAwaitedFeedback(try alwaysBody("ApprovalsInbox.swift", endMarker: "\n}\n\n// DiffPreview"))
    }

    func testNotificationAlwaysWaitsWithoutClaimingPersistence() throws {
        assertAwaitedFeedback(try alwaysBody("NotificationCenterView.swift", endMarker: "\n    private func approvePlan("))
    }

    private func checkRealCapture(exitCode: Int, source: String) async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("approval-request-feedback-\(UUID().uuidString)", isDirectory: true)
            .resolvingSymlinksInPath()
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer {
            do { try FileManager.default.removeItem(at: root) }
            catch { XCTFail("owned approval fixture cleanup failed: \(error)") }
        }
        let fifo = root.appendingPathComponent("release")
        let ready = root.appendingPathComponent("ready")
        let argv = root.appendingPathComponent("argv.json")
        let home = root.appendingPathComponent("home", isDirectory: true)
        try FileManager.default.createDirectory(at: home, withIntermediateDirectories: false)
        guard mkfifo(fifo.path, 0o600) == 0 else {
            XCTFail("INSTRUMENT_INVALID: cannot create owned FIFO: \(errno)")
            return
        }
        let executable = root.appendingPathComponent("fake-commandem")
        let script = #"""
        #!/usr/bin/python3 -I
        import json,os,select,sys
        from pathlib import Path
        fd=os.open(os.environ['APPROVAL_TEST_FIFO'],os.O_RDWR|os.O_NONBLOCK)
        Path(os.environ['APPROVAL_TEST_ARGV']).write_text(json.dumps(sys.argv[1:]))
        Path(os.environ['APPROVAL_TEST_READY']).write_text('ready')
        if not select.select([fd],[],[],5)[0]:
            sys.stderr.write('INSTRUMENT_INVALID: owned release was not delivered\n')
            sys.exit(98)
        os.read(fd,1)
        os.close(fd)
        code=int(os.environ['APPROVAL_TEST_EXIT'])
        if code:
            sys.stderr.write('commandem: deliver decision: fixture storage unavailable\n')
        else:
            sys.stdout.write('Allowed Bash in fixture-project.\n')
        sys.exit(code)
        """#
        try script.write(to: executable, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        let expected = CommandemDispatch.approveToolAlwaysArgs(id: "owned-request", scope: "project",
            pattern: "command: ssh fixture-host", source: source)
        let env = ["PATH": "/usr/bin:/bin", "HOME": home.path,
                   "APPROVAL_TEST_FIFO": fifo.path, "APPROVAL_TEST_READY": ready.path,
                   "APPROVAL_TEST_ARGV": argv.path, "APPROVAL_TEST_EXIT": String(exitCode)]
        var result: CommandemExec.Result?
        let pending = Task {
            result = await CommandemExec.capture(commandemPath: executable.path, expected,
                                                timeout: 8, environment: env)
        }
        // Ready is written only after the real child opens its owned FIFO.
        // Parent never writes until the negative completion observation below.
        let deadline = Date().addingTimeInterval(3)
        while !FileManager.default.fileExists(atPath: ready.path), Date() < deadline {
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        let delivered = FileManager.default.fileExists(atPath: ready.path)
        if delivered {
            // Keep the actual child behind the barrier while the main actor
            // has a bounded chance to observe an incorrectly early completion.
            try? await Task.sleep(nanoseconds: 200_000_000)
            XCTAssertNil(result, "capture completed before its actual child exited")
        }
        let fd = open(fifo.path, O_WRONLY | O_NONBLOCK)
        var sent = -1
        if fd >= 0 {
            var byte: UInt8 = 1
            sent = withUnsafePointer(to: &byte) { Darwin.write(fd, $0, 1) }
            close(fd)
        }
        // Join on every post-launch path. The child also has a five-second
        // self-bound; no recursive test runner, descendant or provider exists.
        await pending.value
        guard delivered, sent == 1 else {
            XCTFail("INSTRUMENT_INVALID: child/barrier delivery missing")
            return
        }
        let captured = try XCTUnwrap(result)
        XCTAssertNotEqual(captured.exitCode, 98, "fixture's self-deadline cannot count as a product result")
        XCTAssertEqual(captured.exitCode, Int32(exitCode))
        XCTAssertEqual(captured.ok, exitCode == 0)
        let actual = try JSONDecoder().decode([String].self, from: Data(contentsOf: argv))
        XCTAssertEqual(actual, expected, "actual fake CLI must receive the real scope/source/pattern argv")
        if exitCode == 0 {
            XCTAssertEqual(captured.output, "Allowed Bash in fixture-project.")
            XCTAssertTrue(captured.stderr.isEmpty)
        } else {
            XCTAssertTrue(captured.output.isEmpty)
            XCTAssertTrue(captured.stderr.contains("fixture storage unavailable"))
            XCTAssertTrue(captured.combined.contains("fixture storage unavailable"))
        }
    }

    func testRealApprovalCaptureWaitsForFailureAndRetainsReason() async throws {
        try await checkRealCapture(exitCode: 7, source: "approval_inbox")
    }

    func testRealApprovalCaptureWaitsForSuccessWithoutInventingSavedState() async throws {
        try await checkRealCapture(exitCode: 0, source: "notification")
    }
}

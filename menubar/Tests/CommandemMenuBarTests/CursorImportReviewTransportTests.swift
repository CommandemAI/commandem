import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class CursorImportReviewTransportTests: XCTestCase {
    func testPinnedReceiverGetsExactPreviewArgvAndOriginalUTF8Stdin() async throws {
        let fixture = try CursorReviewProcessFixture()
        defer { fixture.remove() }
        let input = try cursorReviewRequestData(sources: [
            ["kind": "project_rule", "path": ".cursor/rules/e\u{0301}.mdc"],
            ["kind": "chat_markdown", "path": "exports/\u{00e9}.md"],
            ["kind": "chat_markdown", "path": "exports/e\u{0301}.md"]
        ])
        let response = try fixture.write("response.json", data: cursorReviewResponseData(kinds: ["conversation", "conversation", "rule"]))
        let stdin = fixture.directory.appendingPathComponent("stdin.json")
        let argv = fixture.directory.appendingPathComponent("argv.txt")
        let binary = try fixture.script("""
        printf '%s\\n' "$@" > \(fixture.quote(argv.path))
        /bin/cat > \(fixture.quote(stdin.path))
        printf '%s' 'synthetic-private-diagnostic' >&2
        exec /bin/cat \(fixture.quote(response.path))
        """)
        let arguments = ["import", "--preview-cursor", "-", "--json"]
        let result = await CursorImportReviewTransport.capture(commandemPath: binary.path,
            arguments: arguments, input: input, timeout: 3)
        XCTAssertTrue(result.ok)
        XCTAssertEqual(result.exitCode, 0)
        XCTAssertNil(result.failure)
        XCTAssertEqual(result.output, try Data(contentsOf: response))
        XCTAssertEqual(try Data(contentsOf: stdin), input, "The immutable request is delivered on stdin, not reparsed or added to argv.")
        XCTAssertEqual(try String(contentsOf: argv, encoding: .utf8).split(separator: "\n").map(String.init), arguments)
        XCTAssertFalse(String(reflecting: result).contains("synthetic-private-diagnostic"))
    }

    func testInputCapIsInclusiveAndOneOverRefusesBeforeLaunch() async throws {
        let fixture = try CursorReviewProcessFixture()
        defer { fixture.remove() }
        let stdin = fixture.directory.appendingPathComponent("input.bin")
        let delivered = fixture.directory.appendingPathComponent("delivered")
        let binary = try fixture.script("""
        printf '%s' 'delivered' > \(fixture.quote(delivered.path))
        /bin/cat > \(fixture.quote(stdin.path))
        printf '%s' '{}'
        """)
        let input = Data(repeating: 97, count: 512 * 1024)
        let exact = await CursorImportReviewTransport.capture(commandemPath: binary.path,
            arguments: [], input: input, timeout: 3)
        XCTAssertTrue(exact.ok)
        XCTAssertEqual(try Data(contentsOf: stdin), input)
        try FileManager.default.removeItem(at: delivered)
        let over = await CursorImportReviewTransport.capture(commandemPath: binary.path,
            arguments: [], input: input + Data([97]), timeout: 3)
        XCTAssertFalse(over.ok)
        XCTAssertEqual(over.failure, .inputLimit)
        XCTAssertTrue(over.output.isEmpty)
        XCTAssertFalse(FileManager.default.fileExists(atPath: delivered.path), "Oversized input must refuse before admitting the receiving process.")
    }

    func testMaximumSyntheticMetadataAndWhitespaceCalibrateActualStdoutCeiling() async throws {
        let fixture = try CursorReviewProcessFixture()
        defer { fixture.remove() }
        let compact = try cursorReviewResponseData(kinds: Array(repeating: "conversation", count: 256))
        let limit = 2 * 1024 * 1024
        XCTAssertLessThan(compact.count, limit, "Maximal item metadata is measured separately from the transport ceiling.")
        // Whitespace is legal JSON and preserves the exact 256-item semantic
        // object. It calibrates the byte ceiling, not real Go encoder output.
        let exactPayload = compact + Data(repeating: 32, count: limit - compact.count)
        let exactFile = try fixture.write("exact.json", data: exactPayload)
        let exactBinary = try fixture.script("/bin/cat >/dev/null\nexec /bin/cat \(fixture.quote(exactFile.path))")
        let exact = await CursorImportReviewTransport.capture(commandemPath: exactBinary.path,
            arguments: [], input: Data("{}".utf8), timeout: 5)
        XCTAssertTrue(exact.ok)
        XCTAssertEqual(exact.output, exactPayload)
        XCTAssertNoThrow(try JSONSerialization.jsonObject(with: exact.output))
        let overFile = try fixture.write("over.json", data: exactPayload + Data([32]))
        let overBinary = try fixture.script("/bin/cat >/dev/null\nexec /bin/cat \(fixture.quote(overFile.path))")
        let over = await CursorImportReviewTransport.capture(commandemPath: overBinary.path,
            arguments: [], input: Data("{}".utf8), timeout: 5)
        XCTAssertFalse(over.ok)
        XCTAssertEqual(over.failure, .outputLimit)
        XCTAssertTrue(over.output.isEmpty)
    }

    func testConcurrentStdinAndBothPipeDrainAtInclusiveCaps() async throws {
        let fixture = try CursorReviewProcessFixture()
        defer { fixture.remove() }
        let stdout = try fixture.write("stdout.bin", data: Data(repeating: 65, count: 256 * 1024))
        let stderr = try fixture.write("stderr.bin", data: Data(repeating: 66, count: 16 * 1024))
        let received = fixture.directory.appendingPathComponent("stdin.bin")
        let binary = try fixture.script("""
        /bin/cat \(fixture.quote(stderr.path)) >&2
        /bin/cat \(fixture.quote(stdout.path))
        /bin/cat > \(fixture.quote(received.path))
        """)
        let input = Data(repeating: 67, count: 512 * 1024)
        let result = await CursorImportReviewTransport.capture(commandemPath: binary.path,
            arguments: [], input: input, timeout: 5, stdoutLimit: 256 * 1024, stderrLimit: 16 * 1024)
        XCTAssertTrue(result.ok, "A child may fill both pipes before reading a pipe-sized request; writer and readers must make concurrent progress.")
        XCTAssertEqual(result.output, try Data(contentsOf: stdout))
        XCTAssertEqual(try Data(contentsOf: received), input)
    }

    func testRealStdoutAndStderrOverflowDiscardAllContent() async throws {
        for stream in ["stdout", "stderr", "both"] {
            let fixture = try CursorReviewProcessFixture()
            defer { fixture.remove() }
            let large = try fixture.write("large.bin", data: Data(repeating: 120, count: 256 * 1024))
            let body: String
            if stream == "stdout" { body = "exec /bin/cat \(fixture.quote(large.path))" }
            else if stream == "stderr" { body = "exec /bin/cat \(fixture.quote(large.path)) >&2" }
            else {
                body = """
                i=0
                while [ "$i" -lt 256 ]; do
                    printf '%1024s' ''
                    printf '%1024s' '' >&2
                    i=$((i + 1))
                done
                """
            }
            let binary = try fixture.script(body)
            let result = await CursorImportReviewTransport.capture(commandemPath: binary.path,
                arguments: [], input: Data(), timeout: 3, stdoutLimit: 1024, stderrLimit: 1024)
            XCTAssertFalse(result.ok, stream)
            XCTAssertTrue(result.output.isEmpty, stream)
            XCTAssertNotNil(result.failure, stream)
            if stream == "stdout" { XCTAssertEqual(result.failure, .outputLimit) }
            if stream == "stderr" { XCTAssertEqual(result.failure, .stderrLimit) }
            XCTAssertLessThan(String(reflecting: result).utf8.count, 1024)
        }
    }

    func testNonReadingInputTimesOutAndReapsOnlyOwnedChild() async throws {
        let fixture = try CursorReviewProcessFixture()
        defer { fixture.remove() }
        let receipt = fixture.directory.appendingPathComponent("child-pid")
        let binary = try fixture.script("printf '%s\\n' \"$$\" > \(fixture.quote(receipt.path))\nexec /bin/sleep 60")
        let started = ContinuousClock.now
        let result = await CursorImportReviewTransport.capture(commandemPath: binary.path,
            arguments: [], input: Data(repeating: 97, count: 512 * 1024), timeout: 1)
        XCTAssertFalse(result.ok)
        XCTAssertEqual(result.failure, .timeout)
        XCTAssertTrue(result.output.isEmpty)
        XCTAssertLessThan(started.duration(to: .now), .seconds(5), "A full stdin pipe must not prevent deadline admission or owned-child reaping.")
        try assertReaped(receipt)
    }

    func testCallerCancellationReapsOwnedChildAndReturnsNoPrivateOutput() async throws {
        let fixture = try CursorReviewProcessFixture()
        defer { fixture.remove() }
        let receipt = fixture.directory.appendingPathComponent("child-pid")
        let binary = try fixture.script("""
        printf '%s\\n' "$$" > \(fixture.quote(receipt.path))
        printf '%s' 'synthetic-private-cancel-output'
        exec /bin/sleep 60
        """)
        let task = Task {
            await CursorImportReviewTransport.capture(commandemPath: binary.path,
                arguments: [], input: Data(repeating: 97, count: 512 * 1024), timeout: 4)
        }
        let deadline = ContinuousClock.now + .seconds(2)
        while !FileManager.default.fileExists(atPath: receipt.path), ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        guard FileManager.default.fileExists(atPath: receipt.path) else {
            task.cancel()
            _ = await task.value
            XCTFail("Exact receiving child failed to deliver its bounded readiness receipt")
            return
        }
        task.cancel()
        let result = await task.value
        XCTAssertFalse(result.ok)
        XCTAssertEqual(result.failure, .cancelled)
        XCTAssertTrue(result.output.isEmpty)
        XCTAssertFalse(String(reflecting: result).contains("synthetic-private-cancel-output"))
        try assertReaped(receipt)
    }

    func testSetupRequiredNonzeroAndLaunchRefusalsAreZeroContent() async throws {
        let fixture = try CursorReviewProcessFixture()
        defer { fixture.remove() }
        let calls = fixture.directory.appendingPathComponent("calls")
        let binary = try fixture.script("""
        printf '%s\\n' "$@" > \(fixture.quote(calls.path))
        /bin/cat >/dev/null
        printf '%s' 'synthetic-private-refused-output'
        printf '%s' 'archive_setup_required synthetic-private-diagnostics' >&2
        exit 1
        """)
        let arguments = ["import", "--preview-cursor", "-", "--json"]
        let failed = await CursorImportReviewTransport.capture(commandemPath: binary.path,
            arguments: arguments, input: try cursorReviewRequestData(), timeout: 3)
        XCTAssertFalse(failed.ok)
        XCTAssertEqual(failed.exitCode, 1)
        XCTAssertTrue(failed.output.isEmpty)
        XCTAssertNil(failed.failure, "Nonzero stderr is not parsed into an invented schema or setup action.")
        XCTAssertFalse(String(reflecting: failed).contains("synthetic-private"))
        XCTAssertEqual(try String(contentsOf: calls, encoding: .utf8).split(separator: "\n").map(String.init), arguments)
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.directory.appendingPathComponent("imports").path))
        let missing = await CursorImportReviewTransport.capture(commandemPath: fixture.directory.appendingPathComponent("missing").path,
            arguments: [], input: Data(), timeout: 3)
        XCTAssertFalse(missing.ok)
        XCTAssertEqual(missing.failure, .launch)
        XCTAssertTrue(missing.output.isEmpty)
    }

    #if DEBUG
    func testDescriptorRefusalsStopAtExactFailureAndReapOwnedChild() async throws {
        for position in 1...3 {
            let fixture = try CursorReviewProcessFixture()
            defer { fixture.remove() }
            let binary = try fixture.script("exec /bin/sleep 60")
            let probe = CursorReviewDescriptorProbe(refuseAt: position)
            let result = await CursorImportReviewTransport.captureForTesting(commandemPath: binary.path,
                arguments: [], input: Data(), timeout: 3,
                configureDescriptor: { handle, pid in probe.configure(handle, process: pid) })
            let observed = probe.snapshot()
            XCTAssertEqual(observed.count, position, "Do not access later descriptors after any setup refusal.")
            XCTAssertEqual(observed.configured, position - 1)
            XCTAssertGreaterThan(observed.process, 0, "The control must reach the actual launched harmless receiver.")
            XCTAssertFalse(result.ok)
            XCTAssertEqual(result.failure, .launch)
            XCTAssertTrue(result.output.isEmpty)
            XCTAssertGreaterThanOrEqual(result.exitCode, 0)
            assertReaped(observed.process)
        }
    }
    #endif

    private func assertReaped(_ receipt: URL, file: StaticString = #filePath, line: UInt = #line) throws {
        let raw = try String(contentsOf: receipt, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)
        let process = try XCTUnwrap(Int32(raw), file: file, line: line)
        assertReaped(process, file: file, line: line)
    }

    private func assertReaped(_ process: Int32, file: StaticString = #filePath, line: UInt = #line) {
        errno = 0
        XCTAssertEqual(kill(process, 0), -1, "Only the exact PID delivered by this test-owned receiver is probed.", file: file, line: line)
        XCTAssertEqual(errno, ESRCH, file: file, line: line)
    }
}

#if DEBUG
private final class CursorReviewDescriptorProbe: @unchecked Sendable {
    private let lock = NSLock()
    private let refuseAt: Int
    private var count = 0
    private var process: Int32 = 0
    private var configured = 0
    init(refuseAt: Int) { self.refuseAt = refuseAt }
    func configure(_ handle: FileHandle, process: Int32) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        count += 1
        self.process = process
        guard count < refuseAt else { return false }
        let descriptor = handle.fileDescriptor
        guard fcntl(descriptor, F_SETFL, fcntl(descriptor, F_GETFL) | O_NONBLOCK) != -1 else { return false }
        configured += 1
        return true
    }
    func snapshot() -> (count: Int, process: Int32, configured: Int) {
        lock.lock()
        defer { lock.unlock() }
        return (count, process, configured)
    }
}
#endif

private struct CursorReviewProcessFixture {
    let directory: URL
    init() throws {
        directory = FileManager.default.temporaryDirectory.appendingPathComponent("cursor-review-test-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
            attributes: [.posixPermissions: 0o700])
    }
    func write(_ name: String, data: Data) throws -> URL {
        let url = directory.appendingPathComponent(name)
        try data.write(to: url, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
        return url
    }
    func script(_ body: String) throws -> URL {
        let binary = try write("receiving-fake", data: Data(("#!/bin/sh\n" + body + "\n").utf8))
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        return binary
    }
    func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }
    func remove() { try? FileManager.default.removeItem(at: directory) }
}

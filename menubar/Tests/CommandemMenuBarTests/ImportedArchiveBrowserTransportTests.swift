import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class ImportedArchiveBrowserTransportTests: XCTestCase {
    func testPinnedTemporaryReceiverGetsExactReadArgumentsAndSeparatePrivateStreams() async throws {
        let fixture = try ImportedBrowserProcessFixture()
        defer { fixture.remove() }
        let payload = try importedReadFixture()
        let json = try fixture.write("response.json", data: payload)
        let diagnostics = try fixture.write("diagnostics.txt", data: Data("private-stderr-canary".utf8))
        let receipt = fixture.directory.appendingPathComponent("arguments.txt")
        let binary = try fixture.script("""
        printf '%s\\n' "$@" > \(fixture.quote(receipt.path))
        /bin/cat \(fixture.quote(diagnostics.path)) >&2
        exec /bin/cat \(fixture.quote(json.path))
        """)
        let arguments = ["import", "--read-archive", importedRoot, "--operation-id", importedOperation,
                         "--item-index", "0", "--json"]
        let result = await ImportedArchiveBrowserTransport.capture(commandemPath: binary.path,
            arguments: arguments, timeout: 3)
        XCTAssertTrue(result.ok)
        XCTAssertEqual(result.exitCode, 0)
        XCTAssertNil(result.failure)
        XCTAssertEqual(result.output, payload)
        XCTAssertFalse(String(reflecting: result).contains("private-stderr-canary"), "Private diagnostics are drained, never retained in results.")
        let received = try String(contentsOf: receipt, encoding: .utf8).split(separator: "\n").map(String.init)
        XCTAssertEqual(received, arguments, "Only the pinned receiver executable receives the fixed direct argv.")
    }

    func testActualStdoutAndStderrOverflowReturnZeroContentWithoutPipeDeadlock() async throws {
        for mode in ["stdout", "stderr", "both"] {
            let fixture = try ImportedBrowserProcessFixture()
            defer { fixture.remove() }
            // A real 256 KiB delivery exceeds the pipe buffer; a fake oversized
            // Result alone would not test the production transport's drain.
            let huge = try fixture.write("large.txt", data: Data(repeating: 120, count: 256 * 1024))
            let binary: URL
            switch mode {
            case "stdout": binary = try fixture.script("exec /bin/cat \(fixture.quote(huge.path))")
            case "stderr": binary = try fixture.script("exec /bin/cat \(fixture.quote(huge.path)) >&2")
            default:
                binary = try fixture.script("""
                i=0
                while [ "$i" -lt 256 ]; do
                    printf '%1024s' ''
                    printf '%1024s' '' >&2
                    i=$((i + 1))
                done
                """)
            }
            let result = await ImportedArchiveBrowserTransport.capture(commandemPath: binary.path,
                arguments: ["import", "--json"], timeout: 3, stdoutLimit: 1024, stderrLimit: 1024)
            XCTAssertFalse(result.ok, mode)
            XCTAssertTrue(result.output.isEmpty, mode)
            XCTAssertNotNil(result.failure, mode)
            if mode == "stdout" { XCTAssertEqual(result.failure, .outputLimit) }
            if mode == "stderr" { XCTAssertEqual(result.failure, .stderrLimit) }
            XCTAssertLessThan(String(reflecting: result).count, 1024, "A refusal must not retain captured private buffers.")
        }
    }

    func testExactCapsAndLargeTwoPipeDrainHealthyControl() async throws {
        let fixture = try ImportedBrowserProcessFixture()
        defer { fixture.remove() }
        let count = 256 * 1024
        let diagnosticCount = ImportedArchiveBrowserTransport.stderrLimit
        let stdout = try fixture.write("stdout.txt", data: Data(repeating: 65, count: count))
        let stderr = try fixture.write("stderr.txt", data: Data(repeating: 66, count: diagnosticCount))
        let binary = try fixture.script("""
        /bin/cat \(fixture.quote(stderr.path)) >&2
        exec /bin/cat \(fixture.quote(stdout.path))
        """)
        let result = await ImportedArchiveBrowserTransport.capture(commandemPath: binary.path,
            arguments: [], timeout: 3, stdoutLimit: count, stderrLimit: diagnosticCount)
        XCTAssertTrue(result.ok, "Exactly bounded real data on both pipes must drain successfully.")
        XCTAssertNil(result.failure)
        XCTAssertEqual(result.output.count, count)
        XCTAssertEqual(result.output, Data(repeating: 65, count: count))
    }

    func testTimeoutReapsExactOwnedTemporaryChildAndReturnsNoContent() async throws {
        let fixture = try ImportedBrowserProcessFixture()
        defer { fixture.remove() }
        let receipt = fixture.directory.appendingPathComponent("child-pid.txt")
        let pendingReceipt = receipt.appendingPathExtension("pending")
        let binary = try fixture.script("""
        printf '%s\\n' "$$" > \(fixture.quote(pendingReceipt.path)) &&
            /bin/mv \(fixture.quote(pendingReceipt.path)) \(fixture.quote(receipt.path))
        printf '%s' 'private-timeout-canary'
        exec /bin/sleep 60
        """)
        let result = await ImportedArchiveBrowserTransport.capture(commandemPath: binary.path,
            arguments: [], timeout: 1, stdoutLimit: 1024, stderrLimit: 1024)
        XCTAssertFalse(result.ok)
        XCTAssertEqual(result.failure, .timeout)
        XCTAssertTrue(result.output.isEmpty)
        let rawPID = try String(contentsOf: receipt, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)
        let child = try XCTUnwrap(Int32(rawPID))
        errno = 0
        let exists = kill(child, 0)
        XCTAssertEqual(exists, -1, "The exact launched temporary child must be reaped before capture completes.")
        XCTAssertEqual(errno, ESRCH)
        XCTAssertFalse(String(reflecting: result).contains("private-timeout-canary"))
    }

    func testCancellationReapsExactOwnedTemporaryChildBeforeReturning() async throws {
        let fixture = try ImportedBrowserProcessFixture()
        defer { fixture.remove() }
        let receipt = fixture.directory.appendingPathComponent("cancel-child-pid.txt")
        let pendingReceipt = receipt.appendingPathExtension("pending")
        // File existence gates delivery below; publish only the complete PID.
        let binary = try fixture.script("""
        printf '%s\\n' "$$" > \(fixture.quote(pendingReceipt.path)) &&
            /bin/mv \(fixture.quote(pendingReceipt.path)) \(fixture.quote(receipt.path))
        printf '%s' 'private-cancel-canary'
        exec /bin/sleep 60
        """)
        let task = Task {
            await ImportedArchiveBrowserTransport.capture(commandemPath: binary.path,
                arguments: [], timeout: 3, stdoutLimit: 1024, stderrLimit: 1024)
        }
        // This is delivery polling for this exact harmless receiving process,
        // not a sleep-based assertion about arbitrary owner/native processes.
        let deadline = ContinuousClock.now + .seconds(2)
        while !FileManager.default.fileExists(atPath: receipt.path), ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        guard FileManager.default.fileExists(atPath: receipt.path) else {
            task.cancel()
            _ = await task.value
            XCTFail("Owned cancellation fixture did not deliver its PID receipt")
            return
        }
        let rawPID = try String(contentsOf: receipt, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)
        let child = try XCTUnwrap(Int32(rawPID))
        task.cancel()
        let result = await task.value
        XCTAssertFalse(result.ok)
        XCTAssertEqual(result.failure, .cancelled)
        XCTAssertTrue(result.output.isEmpty)
        errno = 0
        XCTAssertEqual(kill(child, 0), -1)
        XCTAssertEqual(errno, ESRCH)
        XCTAssertFalse(String(reflecting: result).contains("private-cancel-canary"))
    }

    func testNonzeroAndMissingExecutableRefuseWithoutPrivateOutput() async throws {
        let fixture = try ImportedBrowserProcessFixture()
        defer { fixture.remove() }
        let binary = try fixture.script("""
        printf '%s' 'private-failure-stdout'
        printf '%s' 'private-failure-stderr' >&2
        exit 19
        """)
        let failed = await ImportedArchiveBrowserTransport.capture(commandemPath: binary.path,
            arguments: [], timeout: 3)
        XCTAssertFalse(failed.ok)
        XCTAssertEqual(failed.exitCode, 19)
        XCTAssertTrue(failed.output.isEmpty)
        XCTAssertFalse(String(reflecting: failed).contains("private-failure"))
        let missing = await ImportedArchiveBrowserTransport.capture(commandemPath:
            fixture.directory.appendingPathComponent("missing-executable").path, arguments: [], timeout: 3)
        XCTAssertFalse(missing.ok)
        XCTAssertEqual(missing.failure, .launch)
        XCTAssertTrue(missing.output.isEmpty)
    }

    #if DEBUG
    func testReaderSetupFailureControlStopsAfterFirstRefusalAndReapsOwnChild() async throws {
        let fixture = try ImportedBrowserProcessFixture()
        defer { fixture.remove() }
        let binary = try fixture.script("exec /bin/sleep 60")
        let probe = ImportedBrowserConfigurationProbe(refuseAt: 1)
        let result = await ImportedArchiveBrowserTransport.captureForTesting(commandemPath: binary.path,
            arguments: [], configuration: { handle, process in probe.configure(handle, process: process) })
        let delivered = probe.snapshot()
        XCTAssertGreaterThan(delivered.process, 0, "The refusal must reach the launched receiving child, not a preflight-only refusal.")
        XCTAssertEqual(delivered.count, 1, "After first reader refusal, do not configure the already-closed second pipe.")
        XCTAssertFalse(result.ok)
        XCTAssertEqual(result.failure, .launch)
        XCTAssertTrue(result.output.isEmpty)
        XCTAssertGreaterThanOrEqual(result.exitCode, 0, "Capture must resolve only after the owned launched child terminates.")
        errno = 0
        XCTAssertEqual(kill(delivered.process, 0), -1)
        XCTAssertEqual(errno, ESRCH)
    }

    func testSecondReaderSetupFailureReturnsZeroAndReapsOwnChild() async throws {
        let fixture = try ImportedBrowserProcessFixture()
        defer { fixture.remove() }
        let binary = try fixture.script("exec /bin/sleep 60")
        let probe = ImportedBrowserConfigurationProbe(refuseAt: 2)
        let result = await ImportedArchiveBrowserTransport.captureForTesting(commandemPath: binary.path,
            arguments: [], configuration: { handle, process in probe.configure(handle, process: process) })
        let delivered = probe.snapshot()
        XCTAssertGreaterThan(delivered.process, 0)
        XCTAssertEqual(delivered.count, 2, "The second reader refusal requires the first real descriptor configuration to succeed.")
        XCTAssertTrue(delivered.firstConfigured)
        XCTAssertFalse(result.ok)
        XCTAssertEqual(result.failure, .launch)
        XCTAssertTrue(result.output.isEmpty)
        XCTAssertGreaterThanOrEqual(result.exitCode, 0)
        errno = 0
        XCTAssertEqual(kill(delivered.process, 0), -1)
        XCTAssertEqual(errno, ESRCH)
    }
    #endif
}

#if DEBUG
private final class ImportedBrowserConfigurationProbe: @unchecked Sendable {
    private let lock = NSLock()
    private let refuseAt: Int
    private var count = 0
    private var process: Int32 = 0
    private var firstConfigured = false

    init(refuseAt: Int) { self.refuseAt = refuseAt }

    func configure(_ handle: FileHandle, process: Int32) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        count += 1
        self.process = process
        // Return false on every call after the chosen refusal. In the BEFORE
        // first-reader control, this makes the illegal second call measurable
        // without asking Foundation for a descriptor from an already-closed
        // FileHandle (which could turn an intended assertion into a crash).
        guard count < refuseAt else { return false }
        let descriptor = handle.fileDescriptor
        let configured = fcntl(descriptor, F_SETFL, fcntl(descriptor, F_GETFL) | O_NONBLOCK) != -1
        firstConfigured = configured
        return configured
    }

    func snapshot() -> (count: Int, process: Int32, firstConfigured: Bool) {
        lock.lock()
        defer { lock.unlock() }
        return (count, process, firstConfigured)
    }
}
#endif

private struct ImportedBrowserProcessFixture {
    let directory: URL
    init() throws {
        directory = FileManager.default.temporaryDirectory.appendingPathComponent("imported-browser-test-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
            attributes: [.posixPermissions: 0o700])
    }
    func write(_ name: String, data: Data) throws -> URL {
        let path = directory.appendingPathComponent(name)
        try data.write(to: path, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
        return path
    }
    func script(_ body: String) throws -> URL {
        let binary = try write("receiving-fake", data: Data(("#!/bin/sh\n" + body + "\n").utf8))
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        return binary
    }
    func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }
    func remove() { try? FileManager.default.removeItem(at: directory) }
}

import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class ProjectNewsTransportTests: XCTestCase {
    func testExactArgumentsAndBoundedNonzeroUnavailableBody() async throws {
        for exit in [0, 1] {
            let fixture = try NewsReceiverFixture()
            defer { fixture.close() }
            let payload = Data((exit == 0 ? "{\"ok\":true}" : "{\"project\":\"\",\"checked_at\":\"2026-10-20T00:00:00Z\",\"reason_code\":\"source_unavailable\",\"error\":\"Unavailable\"}").utf8)
            let file = try fixture.write("body", payload)
            let args = fixture.root.appendingPathComponent("args")
            let binary = try fixture.script("printf '%s\\n' \"$@\" > \(fixture.quote(args.path))\n/bin/cat \(fixture.quote(file.path))\nexit \(exit)")
            let result = await ProjectNewsTransport.read(executable: binary.path, project: "exact project; literal", configuration: fixture.configuration())
            XCTAssertEqual(result.output, payload)
            XCTAssertEqual(result.exitCode, Int32(exit))
            XCTAssertEqual(result.ok, exit == 0)
            XCTAssertNil(result.failure)
            XCTAssertEqual(try String(contentsOf: args).split(separator: "\n").map(String.init),
                           ["activity", "exact project; literal", "--news-json", "--limit", "5"])
            fixture.assertClosed(result)
        }
    }

    func testExactPhysicalCapsAndOneExcessByteRefuseWithoutPartialOutput() async throws {
        for stream in ["stdout", "stderr"] {
            for excess in [0, 1] {
                let fixture = try NewsReceiverFixture()
                defer { fixture.close() }
                let payload = try fixture.write("payload", Data(repeating: 65, count: 1024 + excess))
                let binary = try fixture.script("exec /bin/cat \(fixture.quote(payload.path))\(stream == "stderr" ? " >&2" : "")")
                var configuration = fixture.configuration()
                configuration.stdoutCap = 1024; configuration.stderrCap = 1024
                let result = await ProjectNewsTransport.read(executable: binary.path, project: "fixture", configuration: configuration)
                XCTAssertEqual(fixture.bytes(stdout: stream == "stdout"), 1024 + excess)
                if excess == 0 {
                    XCTAssertTrue(result.ok)
                    XCTAssertEqual(result.output.count, stream == "stdout" ? 1024 : 0)
                } else {
                    XCTAssertEqual(result.failure, stream == "stdout" ? .stdoutLimit : .stderrLimit)
                    XCTAssertTrue(result.output.isEmpty)
                }
                fixture.assertClosed(result)
            }
        }
    }

    func testMixedStreamHealthyDrainAndPrivateDiagnosticsAreNotRetained() async throws {
        let fixture = try NewsReceiverFixture()
        defer { fixture.close() }
        let output = try fixture.write("body", Data(repeating: 67, count: 256 * 1024))
        let marker = "private-news-stderr-marker"
        let diagnostic = try fixture.write("diagnostic", Data(marker.utf8))
        let binary = try fixture.script("""
        /bin/cat \(fixture.quote(diagnostic.path)) >&2
        i=0
        while [ "$i" -lt 128 ]; do
            printf '%64s' '' >&2
            printf '%1024s' ''
            i=$((i+1))
        done
        exec /bin/cat \(fixture.quote(output.path))
        """)
        let result = await ProjectNewsTransport.read(executable: binary.path, project: "fixture", configuration: fixture.configuration())
        XCTAssertTrue(result.ok)
        XCTAssertEqual(result.output.count, 384 * 1024)
        XCTAssertFalse(String(reflecting: result).contains(marker))
        XCTAssertEqual(fixture.bytes(stdout: false), 128 * 64 + marker.utf8.count)
        fixture.assertClosed(result)
    }

    func testStderrOverflowBeforeStdoutIsClassifiedWithoutWaitingForDeadline() async throws {
        let fixture = try NewsReceiverFixture()
        defer { fixture.close() }
        // Builtins keep this one direct child: no cat subprocess survives an
        // overflow signal. This arm distinguishes an omitted stderr drain.
        let binary = try fixture.script("""
        i=0
        while [ "$i" -lt 256 ]; do
            printf '%1024s' '' >&2
            i=$((i+1))
        done
        printf '%s' '{}'
        """)
        let result = await ProjectNewsTransport.read(executable: binary.path,
            project: "fixture", configuration: fixture.configuration())
        XCTAssertEqual(result.failure, .stderrLimit)
        XCTAssertEqual(fixture.bytes(stdout: false), ProjectNewsTransport.stderrLimit + 1,
            "The real receiver must observe the first excess stderr byte.")
        XCTAssertTrue(result.output.isEmpty)
        fixture.assertClosed(result)
    }

    func testCompleteOutputDoesNotFinishWhileDirectChildStillOwnsWork() async throws {
        let fixture = try NewsReceiverFixture()
        defer { fixture.close() }
        let observed = expectation(description: "receiver observed actual stdout")
        let binary = try fixture.script("printf '%s' '{}'; IFS= read -r -t 8 end <&4")
        var configuration = fixture.configuration()
        let once = NewsOnce()
        configuration.didObserveBytes = { stdout, count in
            fixture.observe(stdout: stdout, count: count)
            if stdout { once.run { observed.fulfill() } }
        }
        let frozen = configuration
        let task = Task { await ProjectNewsTransport.read(executable: binary.path, project: "fixture", configuration: frozen) }
        await fulfillment(of: [observed], timeout: 5)
        XCTAssertTrue(fixture.processRunning)
        XCTAssertEqual(fixture.pool.activeCount, 1)
        fixture.releaseWork()
        let result = await task.value
        XCTAssertTrue(result.ok)
        XCTAssertEqual(result.output, Data("{}".utf8))
        fixture.assertClosed(result)
    }

    func testParentExitWithSeparatelyOwnedWriterTimesOutWithoutFalseSuccess() async throws {
        let fixture = try NewsReceiverFixture()
        defer { fixture.close() }
        let binary = try fixture.script("printf '%s' '{}'; exit 0")
        var configuration = fixture.configuration()
        configuration.duration = 0.3
        configuration.didPreparePipes = { output, _ in fixture.startInheritedWriter(output) }
        let result = await ProjectNewsTransport.read(executable: binary.path, project: "fixture", configuration: configuration)
        XCTAssertEqual(result.failure, .deadline)
        XCTAssertTrue(result.output.isEmpty)
        XCTAssertTrue(fixture.extraRunning, "Inherited writer really remained alive; this is not a fabricated absent EOF.")
        fixture.joinExtra()
        XCTAssertFalse(fixture.extraRunning)
        fixture.assertClosed(result)
    }

    func testCancellationAndDeadlineJoinActualChildAndDescriptors() async throws {
        for cancel in [false, true] {
            let fixture = try NewsReceiverFixture()
            defer { fixture.close() }
            let launched = expectation(description: "exact fixture birth captured")
            var configuration = fixture.configuration()
            configuration.duration = cancel ? 4 : 0.3
            let baseLaunch = configuration.didLaunch
            configuration.didLaunch = { process in baseLaunch?(process); launched.fulfill() }
            let binary = try fixture.script("IFS= read -r -t 8 end <&4")
            let frozen = configuration
            let task = Task { await ProjectNewsTransport.read(executable: binary.path, project: "fixture", configuration: frozen) }
            await fulfillment(of: [launched], timeout: 5)
            if cancel { task.cancel() }
            let result = await task.value
            XCTAssertEqual(result.failure, cancel ? .cancelled : .deadline)
            XCTAssertTrue(result.output.isEmpty)
            fixture.assertClosed(result)
        }
    }

    func testCancellationBeforeInvocationLaunchesNothing() async throws {
        let fixture = try NewsReceiverFixture()
        defer { fixture.close() }
        let gate = NewsAsyncGate()
        let task = Task {
            await gate.wait()
            return await ProjectNewsTransport.read(executable: "/bin/echo", project: "fixture", configuration: fixture.configuration())
        }
        task.cancel()
        gate.release()
        let result = await task.value
        XCTAssertEqual(result.failure, .cancelled)
        XCTAssertFalse(result.launched)
        XCTAssertEqual(fixture.pool.activeCount, 0)
    }

    func testFinishGateKeepsBothLeasesUntilClosedCompletionAndAllowsLaterAdmission() async throws {
        let pool = ProjectNewsTransport.Admission()
        let fixtures = try (0..<2).map { _ in try NewsReceiverFixture(pool: pool) }
        defer { fixtures.forEach { $0.close() } }
        let gate = NewsFinishGate()
        defer { gate.releaseAll() }
        let bothGated = expectation(description: "both actual exited captures reached finish gate")
        bothGated.expectedFulfillmentCount = 2
        let cancellationObserved = expectation(description: "actual serial cancellation observed before lease assertion")
        var tasks: [Task<ProjectNewsTransport.Result, Never>] = []
        for fixture in fixtures {
            let binary = try fixture.script("printf '%s' '{}'")
            var configuration = fixture.configuration()
            configuration.finishGate = { release in gate.hold(release); bothGated.fulfill() }
            configuration.didObserveCancellation = { cancellationObserved.fulfill() }
            let frozen = configuration
            tasks.append(Task { await ProjectNewsTransport.read(executable: binary.path, project: "fixture", configuration: frozen) })
        }
        await fulfillment(of: [bothGated], timeout: 5)
        XCTAssertEqual(pool.activeCount, 2)
        tasks[0].cancel()
        await fulfillment(of: [cancellationObserved], timeout: 2)
        var third = ProjectNewsTransport.Configuration(); third.admission = pool
        let busy = await ProjectNewsTransport.read(executable: "/bin/echo", project: "third", configuration: third)
        XCTAssertEqual(busy.failure, .busy)
        XCTAssertFalse(busy.launched)
        XCTAssertEqual(pool.activeCount, 2, "Cancellation does not manufacture an available lease.")
        gate.releaseAll()
        var results: [ProjectNewsTransport.Result] = []
        for (index, task) in tasks.enumerated() {
            let result = await task.value
            XCTAssertEqual(result.failure, index == 0 ? .cancelled : nil)
            results.append(result)
        }
        for (fixture, result) in zip(fixtures, results) { fixture.assertClosed(result) }
        XCTAssertEqual(pool.activeCount, 0)
        let last = try NewsReceiverFixture(pool: pool)
        defer { last.close() }
        let binary = try last.script("printf '%s' '{}'")
        let healthy = await ProjectNewsTransport.read(executable: binary.path, project: "fixture", configuration: last.configuration())
        XCTAssertTrue(healthy.ok)
        last.assertClosed(healthy)
    }

    func testRefusedTerminationRetainsLeaseUntilFixtureActuallyExits() async throws {
        let fixture = try NewsReceiverFixture()
        defer { fixture.close() }
        let unresolved = expectation(description: "injected refused signal observed while child remains alive")
        let binary = try fixture.script("IFS= read -r -t 8 end <&4")
        var configuration = fixture.configuration()
        configuration.duration = 0.3
        configuration.terminate = { _ in false }
        configuration.cleanupUnresolved = { unresolved.fulfill() }
        let frozen = configuration
        let task = Task { await ProjectNewsTransport.read(executable: binary.path, project: "fixture", configuration: frozen) }
        await fulfillment(of: [unresolved], timeout: 5)
        XCTAssertTrue(fixture.processRunning)
        XCTAssertEqual(fixture.pool.activeCount, 1)
        fixture.releaseWork()
        let result = await task.value
        XCTAssertEqual(result.failure, .deadline)
        fixture.assertClosed(result)
    }

    func testInvalidArgumentsAndMissingExecutableRefuseWithoutLeaseLeak() async throws {
        let fixture = try NewsReceiverFixture()
        defer { fixture.close() }
        for (binary, project, limit) in [("relative", "p", 5), ("/bin/echo", "", 5), ("/bin/echo", "p", 0), ("/bin/echo", "p", 51), ("/bin/echo", "x\0y", 5)] {
            let result = await ProjectNewsTransport.read(executable: binary, project: project, limit: limit, configuration: fixture.configuration())
            XCTAssertEqual(result.failure, .invalidRequest)
            XCTAssertFalse(result.launched)
        }
        let result = await ProjectNewsTransport.read(executable: fixture.root.appendingPathComponent("absent").path,
            project: "fixture", configuration: fixture.configuration())
        XCTAssertEqual(result.failure, .launch)
        XCTAssertEqual(fixture.pool.activeCount, 0)
    }
}

private final class NewsOnce: @unchecked Sendable {
    private let lock = NSLock()
    private var done = false
    func run(_ body: () -> Void) {
        lock.lock(); let first = !done; done = true; lock.unlock()
        if first { body() }
    }
}

private final class NewsFinishGate: @unchecked Sendable {
    private let lock = NSLock()
    private var callbacks: [@Sendable () -> Void] = []
    func hold(_ callback: @escaping @Sendable () -> Void) { lock.lock(); callbacks.append(callback); lock.unlock() }
    func releaseAll() { lock.lock(); let pending = callbacks; callbacks = []; lock.unlock(); pending.forEach { $0() } }
}

private final class NewsAsyncGate: @unchecked Sendable {
    private let lock = NSLock()
    private var released = false
    private var continuation: CheckedContinuation<Void, Never>?
    func wait() async {
        await withCheckedContinuation { continuation in
            lock.lock()
            if released { lock.unlock(); continuation.resume() }
            else { self.continuation = continuation; lock.unlock() }
        }
    }
    func release() {
        lock.lock(); released = true; let continuation = self.continuation; self.continuation = nil; lock.unlock()
        continuation?.resume()
    }
}

private final class NewsReceiverFixture: @unchecked Sendable {
    let root: URL
    let pool: ProjectNewsTransport.Admission
    private let lock = NSLock()
    private var process: Process?
    private var birth: String?
    private var extra: Process?
    private var extraBirth: String?
    private var stdoutBytes = 0
    private var stderrBytes = 0
    private var closedReaders = 0
    private var allClosesObserved = true
    private let startGate: Int32
    private let workGate: Int32

    init(pool: ProjectNewsTransport.Admission = .init()) throws {
        self.pool = pool
        root = FileManager.default.temporaryDirectory.appendingPathComponent("news-receiver-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let start = root.appendingPathComponent("start"), work = root.appendingPathComponent("work")
        guard mkfifo(start.path, 0o600) == 0, mkfifo(work.path, 0o600) == 0 else { throw NSError(domain: "news-fixture", code: 1) }
        startGate = Darwin.open(start.path, O_RDWR | O_NONBLOCK)
        workGate = Darwin.open(work.path, O_RDWR | O_NONBLOCK)
        guard startGate >= 0, workGate >= 0 else { throw NSError(domain: "news-fixture", code: 2) }
    }

    func write(_ name: String, _ data: Data) throws -> URL {
        let path = root.appendingPathComponent(name)
        try data.write(to: path, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
        return path
    }
    func quote(_ text: String) -> String { "'" + text.replacingOccurrences(of: "'", with: "'\\''") + "'" }
    func script(_ body: String) throws -> URL {
        let prologue = "#!/bin/sh\nexec 3<> \(quote(root.appendingPathComponent("start").path))\nexec 4<> \(quote(root.appendingPathComponent("work").path))\nIFS= read -r -t 8 launch <&3 || exit 91\nexec 3>&-\n"
        let path = try write("receiving-fake", Data((prologue + body + "\n").utf8))
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: path.path)
        return path
    }
    func configuration() -> ProjectNewsTransport.Configuration {
        var configuration = ProjectNewsTransport.Configuration()
        configuration.admission = pool
        configuration.duration = 4
        configuration.didLaunch = { [self] process in
            let birth = Self.birth(process.processIdentifier)
            lock.lock(); self.process = process; self.birth = birth; lock.unlock()
            let receipt = "pid=\(process.processIdentifier) birth=\(birth ?? "UNKNOWN") delivered=true\n"
            try? Data(receipt.utf8).write(to: root.appendingPathComponent("child.receipt"), options: .atomic)
            var bytes = Array("start\n".utf8)
            _ = Darwin.write(startGate, &bytes, bytes.count)
        }
        configuration.didObserveBytes = { [self] stdout, count in observe(stdout: stdout, count: count) }
        configuration.didCloseReader = { [self] descriptor in
            errno = 0
            let closed = fcntl(descriptor, F_GETFD) == -1 && errno == EBADF
            lock.lock(); closedReaders += 1; allClosesObserved = allClosesObserved && closed; lock.unlock()
        }
        return configuration
    }
    func observe(stdout: Bool, count: Int) {
        lock.lock(); defer { lock.unlock() }
        if stdout { stdoutBytes += count } else { stderrBytes += count }
    }
    func bytes(stdout: Bool) -> Int { lock.lock(); defer { lock.unlock() }; return stdout ? stdoutBytes : stderrBytes }
    var processRunning: Bool { lock.lock(); defer { lock.unlock() }; return process?.isRunning ?? false }
    var extraRunning: Bool { lock.lock(); defer { lock.unlock() }; return extra?.isRunning ?? false }
    func releaseWork() { var bytes = Array("end\n".utf8); _ = Darwin.write(workGate, &bytes, bytes.count) }
    func startInheritedWriter(_ output: FileHandle) {
        let child = Process()
        child.executableURL = URL(fileURLWithPath: "/bin/sleep")
        child.arguments = ["20"]
        child.standardInput = FileHandle.nullDevice
        child.standardOutput = output
        child.standardError = FileHandle.nullDevice
        do {
            try child.run()
            let birth = Self.birth(child.processIdentifier)
            lock.lock(); extra = child; extraBirth = birth; lock.unlock()
            XCTAssertNotNil(birth, "Independently owned inherited writer requires a kernel birth receipt")
            let receipt = "pid=\(child.processIdentifier) birth=\(birth ?? "UNKNOWN") delivered=true\n"
            try? Data(receipt.utf8).write(to: root.appendingPathComponent("writer.receipt"), options: .atomic)
        } catch { XCTFail("Private inherited-writer launch failed") }
    }
    func joinExtra() {
        lock.lock(); let extra = self.extra, birth = extraBirth; lock.unlock()
        if let extra {
            if extra.isRunning, let birth, Self.birth(extra.processIdentifier) == birth { _ = Darwin.kill(extra.processIdentifier, SIGKILL) }
            extra.waitUntilExit()
            XCTAssertNotEqual(Self.birth(extra.processIdentifier), birth,
                "The exact separately owned writer must be gone after its actual join")
        }
    }
    func assertClosed(_ result: ProjectNewsTransport.Result, file: StaticString = #filePath, line: UInt = #line) {
        lock.lock(); let process = self.process, birth = self.birth, count = closedReaders, closes = allClosesObserved; lock.unlock()
        XCTAssertTrue(result.closed, file: file, line: line)
        XCTAssertTrue(result.childTerminated, file: file, line: line)
        XCTAssertEqual(count, 2, file: file, line: line)
        XCTAssertTrue(closes, file: file, line: line)
        XCTAssertNotNil(birth, "Kernel birth must be observed while the start barrier owns the exact child", file: file, line: line)
        XCTAssertFalse(process?.isRunning ?? true, file: file, line: line)
        process?.waitUntilExit()
        XCTAssertNotEqual(process.flatMap { Self.birth($0.processIdentifier) }, birth,
            "The same direct-child birth must be absent after actual join", file: file, line: line)
        XCTAssertEqual(pool.activeCount, 0, file: file, line: line)
    }
    func close() {
        releaseWork()
        joinExtra()
        lock.lock(); let process = self.process, birth = self.birth; lock.unlock()
        if let process {
            if process.isRunning, let birth, Self.birth(process.processIdentifier) == birth { _ = Darwin.kill(process.processIdentifier, SIGKILL) }
            process.waitUntilExit()
        }
        _ = Darwin.close(startGate); _ = Darwin.close(workGate)
        lock.lock()
        let receipt: [String: Any] = ["fixture": root.lastPathComponent,
            "pid": process?.processIdentifier ?? 0, "birth": birth ?? "UNKNOWN", "birth_observed": birth != nil,
            "direct_child_joined": process == nil || process?.isRunning == false,
            "same_child_birth_absent": process == nil || Self.birth(process!.processIdentifier) != birth,
            "extra_pid": extra?.processIdentifier ?? 0, "extra_birth": extraBirth ?? "NONE",
            "extra_birth_observed": extra == nil || extraBirth != nil,
            "extra_child_joined": extra == nil || extra?.isRunning == false,
            "closed_reader_callbacks": closedReaders, "closes_observed_ebadf": allClosesObserved,
            "stdout_observed_bytes": stdoutBytes, "stderr_observed_bytes": stderrBytes,
            "remaining_news_leases": pool.activeCount]
        lock.unlock()
        if let bytes = try? JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys]),
           let line = String(data: bytes, encoding: .utf8) { print("news_receiver_receipt " + line) }
        try? FileManager.default.removeItem(at: root)
    }
    static func birth(_ pid: Int32) -> String? {
        var info = kinfo_proc(), length = MemoryLayout<kinfo_proc>.size
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
        let status = mib.withUnsafeMutableBufferPointer { sysctl($0.baseAddress, UInt32($0.count), &info, &length, nil, 0) }
        guard status == 0, length == MemoryLayout<kinfo_proc>.size else { return nil }
        let start = info.kp_proc.p_un.__p_starttime
        return "\(start.tv_sec).\(start.tv_usec)"
    }
}

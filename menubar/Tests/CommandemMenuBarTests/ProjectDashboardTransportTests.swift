// Real Capture controls with owned synthetic executables; never a real Go CLI.
import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class ProjectDashboardTransportTests: XCTestCase {
    func testLiteralDashboardArgumentsAndUnchangedNewsArgumentsWithNonzeroBody() async throws {
        for dashboard in [true, false] {
            for status in [0, 7] {
                let f = try DashboardReceiverFixture()
                defer { f.close() }
                let marker = f.root.appendingPathComponent("must-not-exist")
                let project = "literal e\u{0301} 🧪; ' \" $(printf marker > " + f.quote(marker.path) + ")\nend"
                let payload = Data("opaque-test-body".utf8)
                let body = try f.write("body", payload)
                let args = f.root.appendingPathComponent("argv")
                let binary = try f.script("printf '%s\\0' \"$@\" > \(f.quote(args.path))\n/bin/cat \(f.quote(body.path))\nexit \(status)")
                let result: ProjectNewsTransport.Result
                if dashboard {
                    result = await ProjectNewsTransport.readProjectDashboard(executable: binary.path, project: project, configuration: f.configuration())
                } else {
                    result = await ProjectNewsTransport.read(executable: binary.path, project: project, limit: 5, configuration: f.configuration())
                }
                let expected = dashboard ? ["projects", "dashboard", project, "--json"] : ["activity", project, "--news-json", "--limit", "5"]
                let expectedBytes = expected.reduce(into: Data()) { $0.append(contentsOf: $1.utf8); $0.append(0) }
                XCTAssertEqual(try Data(contentsOf: args), expectedBytes, "Exact argument bytes, including Unicode/newline/metacharacters")
                XCTAssertFalse(FileManager.default.fileExists(atPath: marker.path), "Project was never shell source")
                XCTAssertEqual(result.output, payload)
                XCTAssertEqual(result.exitCode, Int32(status))
                XCTAssertNil(result.failure)
                XCTAssertEqual(result.ok, status == 0)
                f.assertClosed(result)
            }
        }
    }

    func testInvalidDashboardArgumentsAndConfigurationRefuseWithoutLaunch() async throws {
        let f = try DashboardReceiverFixture()
        defer { f.close() }
        let binary = try f.script("printf '%s' '{}'")
        for (binary, project) in [("relative", "p"), ("/bad\0path", "p"), (binary.path, ""), (binary.path, "x\0y")] {
            let r = await ProjectNewsTransport.readProjectDashboard(executable: binary, project: project, configuration: f.configuration())
            XCTAssertEqual(r.failure, .invalidRequest)
            f.assertNoLaunch(r)
        }
        for arm in 0..<6 {
            var c = f.configuration()
            switch arm {
            case 0: c.duration = .nan
            case 1: c.duration = 0
            case 2: c.stdoutCap = 0
            case 3: c.stdoutCap = ProjectNewsTransport.stdoutLimit + 1
            case 4: c.stderrCap = 0
            default: c.stderrCap = ProjectNewsTransport.stderrLimit + 1
            }
            let r = await ProjectNewsTransport.readProjectDashboard(executable: binary.path, project: "fixture", configuration: c)
            XCTAssertEqual(r.failure, .invalidRequest)
            f.assertNoLaunch(r)
        }
        let absent = await ProjectNewsTransport.readProjectDashboard(executable: f.root.appendingPathComponent("absent").path,
            project: "fixture", configuration: f.configuration())
        XCTAssertEqual(absent.failure, .launch)
        XCTAssertFalse(absent.launched)
        XCTAssertTrue(absent.closed)
        XCTAssertEqual(f.launchCount, 0)
        XCTAssertEqual(f.readerCloseCount, 2)
        XCTAssertTrue(f.readerClosesAreEBADF)
        XCTAssertEqual(f.pool.activeCount, 0)
    }

    func testDashboardCancellationBeforeInvocationLaunchesNothing() async throws {
        let f = try DashboardReceiverFixture()
        defer { f.close() }
        let gate = DashboardInvocationGate()
        defer { gate.release() }
        let binary = try f.script("printf '%s' '{}'")
        let c = f.configuration()
        let task = Task {
            await gate.wait()
            return await ProjectNewsTransport.readProjectDashboard(executable: binary.path, project: "fixture", configuration: c)
        }
        task.cancel()
        gate.release()
        let r = await task.value
        XCTAssertEqual(r.failure, .cancelled)
        f.assertNoLaunch(r)
    }

    func testBornDashboardCancellationAndDeadlineJoinChildAndTwoReaders() async throws {
        for cancel in [true, false] {
            let f = try DashboardReceiverFixture()
            defer { f.close() }
            let born = expectation(description: "owned dashboard child birth observed")
            let binary = try f.script("IFS= read -r -t 8 end <&4")
            var c = f.configuration()
            c.duration = cancel ? 4 : 0.3
            let launch = c.didLaunch
            c.didLaunch = { process in launch?(process); born.fulfill() }
            let frozen = c
            let task = Task { await ProjectNewsTransport.readProjectDashboard(executable: binary.path, project: "fixture", configuration: frozen) }
            await fulfillment(of: [born], timeout: 5)
            XCTAssertEqual(f.launchCount, 1)
            if cancel {
                XCTAssertTrue(f.processRunning)
                task.cancel()
            }
            let r = await task.value
            XCTAssertEqual(r.failure, cancel ? .cancelled : .deadline)
            XCTAssertTrue(r.output.isEmpty)
            f.assertClosed(r)
        }
    }

    func testNewsAndDashboardShareTwoFinishGateLeasesUntilActualClosure() async throws {
        let pool = ProjectNewsTransport.Admission()
        let dashboard = try DashboardReceiverFixture(pool: pool)
        defer { dashboard.close() }
        let news = try DashboardReceiverFixture(pool: pool)
        defer { news.close() }
        let third = try DashboardReceiverFixture(pool: pool)
        defer { third.close() }
        let gate = DashboardFinishGate()
        defer { gate.releaseAll() }
        let gated = expectation(description: "both actual captures reached finish gate")
        gated.expectedFulfillmentCount = 2
        let cancelled = expectation(description: "dashboard cancellation processed by Capture queue")
        let dashboardBinary = try dashboard.script("printf '%s' '{}'")
        let newsBinary = try news.script("printf '%s' '{}'")
        let thirdBinary = try third.script("printf '%s' '{}'")
        var dc = dashboard.configuration(), nc = news.configuration()
        dc.duration = 10; nc.duration = 10
        dc.finishGate = { release in gate.hold(release); gated.fulfill() }
        nc.finishGate = { release in gate.hold(release); gated.fulfill() }
        dc.didObserveCancellation = { cancelled.fulfill() }
        let dashboardConfig = dc, newsConfig = nc
        let d = Task { await ProjectNewsTransport.readProjectDashboard(executable: dashboardBinary.path, project: "fixture", configuration: dashboardConfig) }
        let n = Task { await ProjectNewsTransport.read(executable: newsBinary.path, project: "fixture", configuration: newsConfig) }
        await fulfillment(of: [gated], timeout: 5)
        dashboard.assertBornChildAndReadersClosed()
        news.assertBornChildAndReadersClosed()
        XCTAssertEqual(pool.activeCount, 2)
        d.cancel()
        await fulfillment(of: [cancelled], timeout: 2)
        let busyDashboard = await ProjectNewsTransport.readProjectDashboard(executable: thirdBinary.path, project: "third", configuration: third.configuration())
        let busyNews = await ProjectNewsTransport.read(executable: thirdBinary.path, project: "third", configuration: third.configuration())
        for r in [busyDashboard, busyNews] {
            XCTAssertEqual(r.failure, .busy)
            XCTAssertFalse(r.launched)
            XCTAssertTrue(r.closed)
        }
        XCTAssertEqual(third.launchCount, 0)
        XCTAssertEqual(pool.activeCount, 2, "Publication cancellation cannot free a physical receiving lease")
        gate.releaseAll()
        let dr = await d.value, nr = await n.value
        XCTAssertEqual(dr.failure, .cancelled)
        XCTAssertTrue(dr.output.isEmpty)
        XCTAssertTrue(nr.ok)
        dashboard.assertClosed(dr)
        news.assertClosed(nr)
        XCTAssertEqual(pool.activeCount, 0)
        let later = await ProjectNewsTransport.readProjectDashboard(executable: thirdBinary.path, project: "third", configuration: third.configuration())
        XCTAssertTrue(later.ok)
        third.assertClosed(later)
    }

    func testRefusedDashboardTerminationKeepsLeaseUntilOwnedWorkRelease() async throws {
        let f = try DashboardReceiverFixture()
        defer { f.close() }
        let unresolved = expectation(description: "actual live child signal refusal observed")
        let binary = try f.script("IFS= read -r -t 8 end <&4")
        var c = f.configuration()
        c.duration = 0.3
        c.terminate = { _ in false }
        c.cleanupUnresolved = { unresolved.fulfill() }
        let frozen = c
        let task = Task { await ProjectNewsTransport.readProjectDashboard(executable: binary.path, project: "fixture", configuration: frozen) }
        await fulfillment(of: [unresolved], timeout: 5)
        XCTAssertTrue(f.processRunning)
        XCTAssertEqual(f.launchCount, 1)
        XCTAssertEqual(f.pool.activeCount, 1, "No timeout-return fiction while owned child is alive")
        f.releaseWork()
        let r = await task.value
        XCTAssertEqual(r.failure, .deadline)
        XCTAssertTrue(r.output.isEmpty)
        f.assertClosed(r)
    }

    func testDashboardPhysicalCapsAndOneExcessByteOpposeBothStreams() async throws {
        for stdout in [true, false] {
            for excess in [0, 1] {
                let f = try DashboardReceiverFixture()
                defer { f.close() }
                let payload = try f.write("payload", Data(repeating: 65, count: 1024 + excess))
                let binary = try f.script("exec /bin/cat \(f.quote(payload.path))\(stdout ? "" : " >&2")")
                var c = f.configuration()
                c.stdoutCap = 1024; c.stderrCap = 1024
                let r = await ProjectNewsTransport.readProjectDashboard(executable: binary.path, project: "fixture", configuration: c)
                XCTAssertEqual(f.bytes(stdout: stdout), 1024 + excess, "Actual receiver consumed cap versus first excess byte")
                if excess == 0 {
                    XCTAssertTrue(r.ok)
                    XCTAssertEqual(r.output, stdout ? Data(repeating: 65, count: 1024) : Data())
                } else {
                    XCTAssertEqual(r.failure, stdout ? .stdoutLimit : .stderrLimit)
                    XCTAssertTrue(r.output.isEmpty, "No partial successful-looking body on overflow")
                }
                f.assertClosed(r)
            }
        }
    }

    func testCompleteDashboardOutputCannotFinishBeforeOwnedChildReleasesWork() async throws {
        let f = try DashboardReceiverFixture()
        defer { f.close() }
        let observed = expectation(description: "Capture observed owned stdout")
        let once = DashboardOnce()
        let binary = try f.script("printf '%s' '{}'; IFS= read -r -t 8 end <&4")
        var c = f.configuration()
        c.didObserveBytes = { stdout, count in
            f.observe(stdout: stdout, count: count)
            if stdout { once.run { observed.fulfill() } }
        }
        let frozen = c
        let task = Task { await ProjectNewsTransport.readProjectDashboard(executable: binary.path, project: "fixture", configuration: frozen) }
        await fulfillment(of: [observed], timeout: 5)
        XCTAssertTrue(f.processRunning)
        XCTAssertEqual(f.pool.activeCount, 1)
        XCTAssertEqual(f.bytes(stdout: true), 2)
        f.releaseWork()
        let r = await task.value
        XCTAssertTrue(r.ok)
        XCTAssertEqual(r.output, Data("{}".utf8))
        f.assertClosed(r)
    }
}

private final class DashboardOnce: @unchecked Sendable {
    private let lock = NSLock()
    private var done = false
    func run(_ body: () -> Void) {
        lock.lock(); let first = !done; done = true; lock.unlock()
        if first { body() }
    }
}
private final class DashboardFinishGate: @unchecked Sendable {
    private let lock = NSLock()
    private var callbacks: [@Sendable () -> Void] = []
    private var released = false
    func hold(_ callback: @escaping @Sendable () -> Void) {
        lock.lock()
        if released { lock.unlock(); callback() }
        else { callbacks.append(callback); lock.unlock() }
    }
    func releaseAll() {
        lock.lock(); released = true; let pending = callbacks; callbacks = []; lock.unlock()
        pending.forEach { $0() }
    }
}
private final class DashboardInvocationGate: @unchecked Sendable {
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

// Instrument adaptation of NewsReceiverFixture, private to this new test file.
// No old helper visibility change, no fake subprocess/closure observations.
private final class DashboardReceiverFixture: @unchecked Sendable {
    let root: URL
    let pool: ProjectNewsTransport.Admission
    private let lock = NSLock()
    private var process: Process?
    private var birth: String?
    private var launches = 0
    private var stdoutBytes = 0
    private var stderrBytes = 0
    private var closedReaders = 0
    private var allClosesObserved = true
    private let startGate: Int32
    private let workGate: Int32

    init(pool: ProjectNewsTransport.Admission = .init()) throws {
        self.pool = pool
        root = FileManager.default.temporaryDirectory.appendingPathComponent("dashboard-receiver-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let start = root.appendingPathComponent("start"), work = root.appendingPathComponent("work")
        guard mkfifo(start.path, 0o600) == 0, mkfifo(work.path, 0o600) == 0 else {
            try? FileManager.default.removeItem(at: root)
            throw NSError(domain: "dashboard-fixture", code: 1)
        }
        let startFD = Darwin.open(start.path, O_RDWR | O_NONBLOCK)
        let workFD = Darwin.open(work.path, O_RDWR | O_NONBLOCK)
        guard startFD >= 0, workFD >= 0 else {
            if startFD >= 0 { _ = Darwin.close(startFD) }
            if workFD >= 0 { _ = Darwin.close(workFD) }
            try? FileManager.default.removeItem(at: root)
            throw NSError(domain: "dashboard-fixture", code: 2)
        }
        startGate = startFD; workGate = workFD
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
        var c = ProjectNewsTransport.Configuration()
        c.admission = pool; c.duration = 4
        c.didLaunch = { [self] process in
            let birth = Self.birth(process.processIdentifier)
            lock.lock(); self.process = process; self.birth = birth; launches += 1; lock.unlock()
            XCTAssertNotNil(birth, "INSTRUMENT_INVALID: birth missing at owned start barrier")
            let receipt = "pid=\(process.processIdentifier) birth=\(birth ?? "UNKNOWN") delivered=true\n"
            try? Data(receipt.utf8).write(to: root.appendingPathComponent("child.receipt"), options: .atomic)
            var bytes = Array("start\n".utf8)
            _ = Darwin.write(startGate, &bytes, bytes.count)
        }
        c.didObserveBytes = { [self] stdout, count in observe(stdout: stdout, count: count) }
        c.didCloseReader = { [self] descriptor in
            errno = 0
            let closed = fcntl(descriptor, F_GETFD) == -1 && errno == EBADF
            lock.lock(); closedReaders += 1; allClosesObserved = allClosesObserved && closed; lock.unlock()
        }
        return c
    }
    func observe(stdout: Bool, count: Int) {
        lock.lock(); defer { lock.unlock() }
        if stdout { stdoutBytes += count } else { stderrBytes += count }
    }
    func bytes(stdout: Bool) -> Int { lock.lock(); defer { lock.unlock() }; return stdout ? stdoutBytes : stderrBytes }
    var launchCount: Int { lock.lock(); defer { lock.unlock() }; return launches }
    var readerCloseCount: Int { lock.lock(); defer { lock.unlock() }; return closedReaders }
    var readerClosesAreEBADF: Bool { lock.lock(); defer { lock.unlock() }; return allClosesObserved }
    var processRunning: Bool { lock.lock(); defer { lock.unlock() }; return process?.isRunning ?? false }
    func releaseWork() { var bytes = Array("end\n".utf8); _ = Darwin.write(workGate, &bytes, bytes.count) }
    func assertNoLaunch(_ r: ProjectNewsTransport.Result, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertFalse(r.launched, file: file, line: line)
        XCTAssertTrue(r.closed, file: file, line: line)
        XCTAssertTrue(r.output.isEmpty, file: file, line: line)
        XCTAssertEqual(launchCount, 0, file: file, line: line)
        XCTAssertEqual(readerCloseCount, 0, file: file, line: line)
        XCTAssertEqual(pool.activeCount, 0, file: file, line: line)
    }
    func assertBornChildAndReadersClosed(file: StaticString = #filePath, line: UInt = #line) {
        lock.lock(); let process = self.process, birth = self.birth, count = closedReaders, closes = allClosesObserved; lock.unlock()
        XCTAssertEqual(count, 2, file: file, line: line)
        XCTAssertTrue(closes, file: file, line: line)
        XCTAssertNotNil(birth, file: file, line: line)
        XCTAssertFalse(process?.isRunning ?? true, file: file, line: line)
        process?.waitUntilExit()
        XCTAssertNotEqual(process.flatMap { Self.birth($0.processIdentifier) }, birth,
            "Exact owned child birth absent after actual join", file: file, line: line)
    }
    func assertClosed(_ r: ProjectNewsTransport.Result, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(r.closed, file: file, line: line)
        XCTAssertTrue(r.launched, file: file, line: line)
        XCTAssertTrue(r.childTerminated, file: file, line: line)
        XCTAssertTrue(r.descriptorsClosed, file: file, line: line)
        XCTAssertEqual(launchCount, 1, file: file, line: line)
        assertBornChildAndReadersClosed(file: file, line: line)
        XCTAssertEqual(pool.activeCount, 0, file: file, line: line)
    }
    func close() {
        releaseWork()
        lock.lock(); let process = self.process, birth = self.birth; lock.unlock()
        if let process {
            if process.isRunning, let birth, Self.birth(process.processIdentifier) == birth { _ = Darwin.kill(process.processIdentifier, SIGKILL) }
            process.waitUntilExit()
        }
        _ = Darwin.close(startGate); _ = Darwin.close(workGate)
        lock.lock()
        let receipt: [String: Any] = ["fixture": root.lastPathComponent,
            "pid": process?.processIdentifier ?? 0, "birth": birth ?? "UNKNOWN", "birth_observed": birth != nil,
            "launches": launches, "direct_child_joined": process == nil || process?.isRunning == false,
            "same_child_birth_absent": process == nil || Self.birth(process!.processIdentifier) != birth,
            "closed_reader_callbacks": closedReaders, "closes_observed_ebadf": allClosesObserved,
            "stdout_observed_bytes": stdoutBytes, "stderr_observed_bytes": stderrBytes,
            "remaining_shared_leases": pool.activeCount]
        lock.unlock()
        if let bytes = try? JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys]),
           let line = String(data: bytes, encoding: .utf8) { print("dashboard_receiver_receipt " + line) }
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

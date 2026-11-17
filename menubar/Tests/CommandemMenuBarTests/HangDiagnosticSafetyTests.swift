import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// All processes and files here belong to this fixture. Identity refusal is
/// injected metadata; this does not manufacture PID reuse or sample the owner.
final class HangDiagnosticSafetyTests: XCTestCase {
    private final class Receipt: @unchecked Sendable {
        private let lock = NSLock()
        private var events: [HangDiagnosticProcess.DeadlineEvent] = []
        private var exits: [HangDiagnosticProcess.Exit] = []
        private var signals = 0
        func event(_ value: HangDiagnosticProcess.DeadlineEvent) { lock.lock(); defer { lock.unlock() }; events.append(value) }
        func exit(_ value: HangDiagnosticProcess.Exit) { lock.lock(); defer { lock.unlock() }; exits.append(value) }
        func signal() { lock.lock(); defer { lock.unlock() }; signals += 1 }
        func snapshot() -> ([HangDiagnosticProcess.DeadlineEvent], [HangDiagnosticProcess.Exit], Int) {
            lock.lock(); defer { lock.unlock() }; return (events, exits, signals)
        }
    }
    private func row(pid: Int32 = 42, birth: Int64 = 100, state: Int32 = 1) -> RelaunchProcessCensus.Row {
        .init(pid: pid, ppid: 1, startSeconds: birth, startMicroseconds: 2, state: state)
    }
    func testSignalIdentityRequiresSameLiveBirthAndEffectiveOwner() {
        let original = RelaunchProcessCensus.SignalIdentity(process: row(), uid: 501)
        XCTAssertTrue(original.matches(.init(process: row(), uid: 501), expectedUID: 501))
        XCTAssertFalse(original.matches(.init(process: row(pid: 43), uid: 501), expectedUID: 501))
        XCTAssertFalse(RelaunchProcessCensus.SignalIdentity(process: row(pid: 1), uid: 501).matches(.init(process: row(pid: 1), uid: 501), expectedUID: 501))
        XCTAssertFalse(RelaunchProcessCensus.SignalIdentity(process: row(birth: 0), uid: 501).matches(.init(process: row(birth: 0), uid: 501), expectedUID: 501))
        XCTAssertFalse(original.matches(.init(process: row(birth: 101), uid: 501), expectedUID: 501))
        XCTAssertFalse(original.matches(.init(process: row(), uid: 502), expectedUID: 501))
        XCTAssertFalse(original.matches(.init(process: row(), uid: 501), expectedUID: 502))
        XCTAssertFalse(original.matches(.init(process: row(state: Int32(SZOMB)), uid: 501), expectedUID: 501))
    }
    func testUnknownIdentityRefusesSignalAndWaitsForActualExit() async throws {
        try await assertRefusal(.ownershipUnavailable, identity: { _ in nil })
    }
    func testDifferentBirthRefusesSignalAndWaitsForActualExit() async throws {
        let calls = NSLock()
        var first = true
        try await assertRefusal(.identityChanged, identity: { pid in
            calls.lock(); defer { calls.unlock() }
            guard let live = RelaunchProcessCensus.signalIdentity(pid) else { return nil }
            if first { first = false; return live }
            let row = live.process
            return .init(process: .init(pid: row.pid, ppid: row.ppid,
                startSeconds: row.startSeconds + 1, startMicroseconds: row.startMicroseconds, state: row.state), uid: live.uid)
        })
    }
    func testInitialParentMismatchCannotBindDiagnosticSignalProof() async throws {
        // Metadata injection only; the real own child remains naturally bounded.
        // This pins initial admission, not an actual foreign process or PID reuse.
        try await assertRefusal(.ownershipUnavailable, identity: { pid in
            guard let actual = RelaunchProcessCensus.signalIdentity(pid) else { return nil }
            let row = actual.process
            return .init(process: .init(pid: row.pid, ppid: 1,
                startSeconds: row.startSeconds, startMicroseconds: row.startMicroseconds, state: row.state), uid: actual.uid)
        })
    }
    func testChangedParentBeforeSignalRefusesBoundDiagnosticProof() async throws {
        let lock = NSLock()
        var initial = true
        try await assertRefusal(.identityChanged, identity: { pid in
            lock.lock(); defer { lock.unlock() }
            guard let actual = RelaunchProcessCensus.signalIdentity(pid) else { return nil }
            if initial { initial = false; return actual }
            let row = actual.process
            return .init(process: .init(pid: row.pid, ppid: 1,
                startSeconds: row.startSeconds, startMicroseconds: row.startMicroseconds, state: row.state), uid: actual.uid)
        })
    }
    private func assertRefusal(_ expected: HangDiagnosticProcess.DeadlineEvent,
                               identity: @escaping (Int32) -> RelaunchProcessCensus.SignalIdentity?) async throws {
        let deadline = expectation(description: "named deadline refusal")
        let done = expectation(description: "actual natural child exit")
        let receipt = Receipt()
        try HangDiagnosticProcess.launch(executable: URL(fileURLWithPath: "/bin/sleep"), arguments: ["0.5"], timeout: 0.02,
            deadlineObserved: { event in
                receipt.event(event)
                XCTAssertTrue(receipt.snapshot().1.isEmpty, "a refusal is not a completed child")
                deadline.fulfill()
            }, identity: identity, signal: { _, _ in receipt.signal(); return 0 }) { exit, _ in
                receipt.exit(exit); done.fulfill()
            }
        await fulfillment(of: [deadline, done], timeout: 3, enforceOrder: true)
        let result = receipt.snapshot()
        XCTAssertEqual(result.0, [expected]); XCTAssertEqual(result.2, 0)
        XCTAssertEqual(result.1, [.init(status: 0, wasSignaled: false, timedOut: true)])
        XCTAssertTrue(expected.note.contains("child_exit=pending"))
    }
    func testSignalFailureIsNamedWithoutClaimingAnExit() async throws {
        let deadline = expectation(description: "signal failed")
        let done = expectation(description: "actual child exit")
        let receipt = Receipt()
        try HangDiagnosticProcess.launch(executable: URL(fileURLWithPath: "/bin/sleep"), arguments: ["0.5"], timeout: 0.02,
            deadlineObserved: { event in
                receipt.event(event); XCTAssertTrue(receipt.snapshot().1.isEmpty); deadline.fulfill()
            }, signal: { _, _ in receipt.signal(); errno = EPERM; return -1 }) { exit, _ in
                receipt.exit(exit); done.fulfill()
            }
        await fulfillment(of: [deadline, done], timeout: 3, enforceOrder: true)
        let result = receipt.snapshot()
        XCTAssertEqual(result.0, [.signalFailed(EPERM)]); XCTAssertEqual(result.2, 1)
        XCTAssertEqual(result.1, [.init(status: 0, wasSignaled: false, timedOut: true)])
    }
    func testLoadedICULibraryDoesNotCountAsMainThreadWait() {
        let stack = "Thread_1 com.apple.main-thread\n__ulock_wait\nBinary Images:\nlibicucore ICU CFDateFormatter\n"
        XCTAssertEqual(HangPressureSnapshot.mainWait(stack), .unknown)
        XCTAssertEqual(HangPressureSnapshot.mainWait(stack, truncated: true), .unknown)
        XCTAssertEqual(HangPressureSnapshot.mainWait("Thread_1 com.apple.main-thread\n__ulock_wait\nCFDateFormatter\nBinary Images:\n"), .icuWait)
    }
    func testUnknownExecutableNameIsRetainedAsApprovedMetadata() {
        let input = "PID COMMAND %CPU\n1 IgnoredFirst 0.0\nPID COMMAND %CPU\n42 NewVendorWorker 12.5\n"
        XCTAssertEqual(HangPressureSnapshot.parse(Data(input.utf8)), .rows([.init(pid: 42, executable: "NewVendorWorker", cpu: 12.5)]))
    }
    private func directory() throws -> URL {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("hang-safety-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        return root
    }
    func testOutputSymlinkIsRefusedAndItsTargetIsNotAppended() throws {
        let root = try directory(), sentinel = root.appendingPathComponent("sentinel")
        let bytes = Data("untouched".utf8)
        try bytes.write(to: sentinel)
        var result: HangSampleCapture.Outcome?
        HangSampleCapture.request(context: "fixture", targetPID: 42, outputDirectory: root, disabled: false,
            isExecutable: { _ in true }, launch: { command, done in
                try FileManager.default.createSymbolicLink(at: command.outputURL, withDestinationURL: sentinel)
                done(.init(status: 0, wasSignaled: false))
            }, trailer: { "must-not-append" }, report: { result = $0 })
        XCTAssertEqual(result, .failedOutput(.notRegular))
        XCTAssertEqual(try Data(contentsOf: sentinel), bytes)
    }
    func testReaderRejectsSubstitutedInodeSymlinkAndMultipleLinks() throws {
        let root = try directory()
        let stack = Data("Thread_1 com.apple.main-thread\nmach_msg2_trap\nThread_2 background\n".utf8)
        var artifact: HangSampleCapture.Artifact?
        HangSampleCapture.request(context: "fixture", targetPID: 42, outputDirectory: root, disabled: false,
            isExecutable: { _ in true }, launch: { command, done in
                try stack.write(to: command.outputURL)
                done(.init(status: 0, wasSignaled: false))
            }, report: { outcome in if case .verifiedOutput(let value, _) = outcome { artifact = value } })
        let captured = try XCTUnwrap(artifact)
        XCTAssertEqual(HangPressureSnapshot.mainWait(in: captured), .machMessageWait)
        let original = root.appendingPathComponent("original")
        try FileManager.default.moveItem(at: captured.url, to: original)
        try stack.write(to: captured.url)
        XCTAssertEqual(HangPressureSnapshot.mainWait(in: captured), .unknown, "same-size different inode is not captured evidence")
        try FileManager.default.removeItem(at: captured.url)
        try FileManager.default.createSymbolicLink(at: captured.url, withDestinationURL: original)
        XCTAssertEqual(HangPressureSnapshot.mainWait(in: captured), .unknown)
        try FileManager.default.removeItem(at: captured.url)
        try FileManager.default.moveItem(at: original, to: captured.url)
        try FileManager.default.linkItem(at: captured.url, to: root.appendingPathComponent("second-link"))
        XCTAssertEqual(HangPressureSnapshot.mainWait(in: captured), .unknown)
    }
}

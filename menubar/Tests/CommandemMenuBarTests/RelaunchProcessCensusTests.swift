import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class RelaunchProcessCensusTests: XCTestCase {
    private typealias Census = RelaunchProcessCensus
    private func row(_ pid: Int32, _ ppid: Int32, birth: Int64 = 10,
                     state: Int32 = Int32(SRUN)) -> Census.Row {
        .init(pid: pid, ppid: ppid, startSeconds: birth, startMicroseconds: 1, state: state)
    }

    func testLiveDescendantsIncludeNestedWorkersButExcludeForeignAndZombieRows() {
        let root = row(10, 1)
        let rows = [root, row(11, 10), row(12, 11), row(13, 10, state: Int32(SZOMB)),
                    row(14, 13), row(20, 1)]
        XCTAssertEqual(Census.counts(roots: [10, 12], rows: rows,
            before: [10: root, 12: rows[2]], after: [10: root, 12: rows[2]]), [10: 3, 12: 0])
    }

    func testHealthyEmptyAndZombieOnlyTreesAreKnownZero() {
        let root = row(10, 1)
        for rows in [[root], [root, row(11, 10, state: Int32(SZOMB))]] {
            XCTAssertEqual(Census.counts(roots: [10], rows: rows,
                before: [10: root], after: [10: root]), [10: 0])
        }
    }

    func testUnavailableTruncatedDuplicateOrCyclicRowsNeverBecomeZero() {
        let root = row(10, 1)
        let invalid: [[Census.Row]?] = [nil, [], [root, root],
            [row(10, 11), row(11, 10)], [root, row(-1, 10)]]
        for rows in invalid {
            XCTAssertNil(Census.counts(roots: [10], rows: rows,
                before: [10: root], after: [10: root])[10])
        }
    }

    func testMissingChangedOrZombieRootIdentityStaysUnknown() {
        let root = row(10, 1)
        let changed = row(10, 1, birth: 11)
        let zombie = row(10, 1, state: Int32(SZOMB))
        let identities: [([Int32: Census.Row], [Int32: Census.Row])] = [
            ([:], [10: root]), ([10: root], [:]), ([10: root], [10: changed]),
            ([10: zombie], [10: root]), ([10: root], [10: zombie])]
        for (before, after) in identities {
            XCTAssertNil(Census.counts(roots: [10], rows: [root], before: before, after: after)[10])
        }
        XCTAssertNil(Census.counts(roots: [10], rows: [changed],
            before: [10: root], after: [10: root])[10])
    }

    func testOneUncertainRootDoesNotEraseAnotherStableRoot() {
        let root = row(10, 1), other = row(20, 1)
        XCTAssertEqual(Census.counts(roots: [0, -1, 10, 10, 20], rows: [root, other],
            before: [10: root, 20: other], after: [10: root]), [10: 0])
    }

    func testAlreadyCancelledRequestStaysUnknown() async {
        let worker = Task {
            withUnsafeCurrentTask { $0?.cancel() }
            return await Census.descendants(of: [getpid()])
        }
        let result = await worker.value
        XCTAssertTrue(result.isEmpty)
    }

    func testActualOwnedTreeDistinguishesOneDescendantFromAnEmptyLeaf() async throws {
        let tree = try OwnedTree()
        defer { tree.close() }
        let leaf = try tree.readyPID()
        // Independent kernel existence witness; no product result creates the fixture.
        let rootBirth = try XCTUnwrap(Self.birth(tree.process.processIdentifier), "INVALID_INSTRUMENT: owned root missing")
        let leafBirth = try XCTUnwrap(Self.birth(leaf), "INVALID_INSTRUMENT: owned leaf missing")
        let observed = await Census.descendants(of: [tree.process.processIdentifier, leaf])
        XCTAssertTrue(tree.process.isRunning, "INVALID_INSTRUMENT: finite tree expired during sample")
        XCTAssertEqual(Self.birth(tree.process.processIdentifier), rootBirth, "INVALID_INSTRUMENT: owned root changed")
        XCTAssertEqual(Self.birth(leaf), leafBirth, "INVALID_INSTRUMENT: owned leaf changed")
        XCTAssertEqual(observed[tree.process.processIdentifier], 1)
        XCTAssertEqual(observed[leaf], 0)
    }

    private static func birth(_ pid: Int32) -> String? {
        var info = kinfo_proc(), size = MemoryLayout<kinfo_proc>.stride
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
        let code = mib.withUnsafeMutableBufferPointer {
            sysctl($0.baseAddress, UInt32($0.count), &info, &size, nil, 0)
        }
        guard code == 0, size == MemoryLayout<kinfo_proc>.stride else { return nil }
        let start = info.kp_proc.p_un.__p_starttime
        return "\(start.tv_sec).\(start.tv_usec)"
    }

    private final class OwnedTree: @unchecked Sendable {
        enum Failure: Error { case invalidReadiness }
        let process = Process()
        private let output = Pipe()
        private let ready = DispatchSemaphore(value: 0)
        private let exited = DispatchSemaphore(value: 0)
        private let lock = NSLock()
        private var bytes = Data()
        private var pid: Int32?
        private var invalid = false

        init() throws {
            process.executableURL = URL(fileURLWithPath: "/bin/sh")
            // Exactly one finite leaf. No providers, files, app launch, signals or raw logs.
            process.arguments = ["-c", "/bin/sleep 5 & child=$!; printf '%s\\n' \"$child\"; wait \"$child\""]
            process.standardInput = FileHandle.nullDevice
            process.standardOutput = output
            process.standardError = FileHandle.nullDevice
            process.terminationHandler = { [exited] _ in exited.signal() }
            output.fileHandleForReading.readabilityHandler = { [weak self] handle in
                guard let self else { return }
                let next = handle.availableData
                lock.lock(); defer { lock.unlock() }
                guard pid == nil, !invalid else { return }
                guard !next.isEmpty, bytes.count + next.count <= 64 else {
                    invalid = true; ready.signal(); return
                }
                bytes.append(next)
                if let end = bytes.firstIndex(of: 10) {
                    guard let value = Int32(String(decoding: bytes[..<end], as: UTF8.self)), value > 1 else {
                        invalid = true; ready.signal(); return
                    }
                    pid = value; ready.signal()
                }
            }
            do { try process.run() }
            catch { output.fileHandleForReading.readabilityHandler = nil; throw error }
        }

        func readyPID() throws -> Int32 {
            guard ready.wait(timeout: .now() + 2) == .success else { throw Failure.invalidReadiness }
            lock.lock(); defer { lock.unlock() }
            guard !invalid, let pid else { throw Failure.invalidReadiness }
            return pid
        }

        func close() {
            XCTAssertEqual(exited.wait(timeout: .now() + 6), .success,
                           "INVALID_INSTRUMENT: finite owned tree did not close")
            output.fileHandleForReading.readabilityHandler = nil
            try? output.fileHandleForReading.close()
            try? output.fileHandleForWriting.close()
        }
    }
}

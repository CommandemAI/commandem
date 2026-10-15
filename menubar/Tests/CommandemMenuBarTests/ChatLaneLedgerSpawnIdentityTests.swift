import XCTest
import Foundation
@testable import CommandemMenuBar

/// Synthetic child lifetime is independent of the numeric PID lookup. Each
/// rejected arm supplies a plausible replacement birth through the real
/// Binding registration path while the exact original child has exited.
final class ChatLaneLedgerSpawnIdentityTests: XCTestCase {
    private typealias Entry = ChatProcessLedger.Entry
    private typealias Metadata = ChatProcessLedger.Metadata
    private let pid: Int32 = 2_000_121_001
    private let ownerPID: Int32 = 2_000_121_002

    func testCurrentChildRegistersOppositeControl() throws {
        try exercise(.never)
    }

    func testOriginalChildExitsWhileRegistrationIsQueued() throws {
        try exercise(.queued)
    }

    func testOriginalChildExitsDuringProxyBirthLookup() throws {
        try exercise(.proxyBirth)
    }

    func testOriginalChildExitsDuringOwnerBirthLookup() throws {
        try exercise(.ownerBirth)
    }

    func testOriginalChildExitsDuringInitialLedgerRead() throws {
        try exercise(.initialRead)
    }

    func testObservedTurnEndStillPublishesAfterRegisteredChildExits() throws {
        let child = SyntheticChild()
        let queue = DispatchQueue(label: "lane-spawn.exit-after-registration")
        var entries: [Entry] = [] // queue-confined; assertions follow a barrier
        var writes = 0
        let binding = ChatProcessLedger.Binding(
            pid: pid, project: "spawn-private-fixture", agent: "codex", address: address,
            initialMetadata: Metadata(state: "busy", preview: "Turn in progress"),
            ownerPID: ownerPID, queue: queue,
            birthLookup: { _ in
                XCTAssertFalse(Thread.isMainThread)
                return "Thu Oct 15 10:00:00 2026"
            }, read: {
                XCTAssertFalse(Thread.isMainThread)
                return entries
            }, write: { rows in
                XCTAssertFalse(Thread.isMainThread)
                writes += 1
                entries = rows
                return true
            }, stillCurrent: { child.isRunning })
        defer { binding.close(); queue.sync {} }
        drain(binding)
        XCTAssertEqual(writes, 1)
        child.exit()
        binding.update(Metadata(state: "idle", lastTurnEnd: "2026-10-15T14:00:00Z", preview: "Turn ended"))
        drain(binding)
        XCTAssertEqual(writes, 2, "lifetime witness protects registration, not observed terminal metadata")
        XCTAssertEqual(entries.first?.state, "idle")
        XCTAssertEqual(entries.first?.lastTurnEnd, "2026-10-15T14:00:00Z")
        XCTAssertFalse(child.sawMainCallback)
    }

    private enum ExitPoint: Equatable { case never, queued, proxyBirth, ownerBirth, initialRead }
    private let address = "codex@44444444-4444-4444-8444-444444444444"

    private func exercise(_ point: ExitPoint) throws {
        let child = SyntheticChild()
        let queue = DispatchQueue(label: "lane-spawn.original-lifetime.\(point)")
        let sentinel = Entry(pid: 2_000_122_001, lstart: "unrelated-birth",
                             project: "unrelated-private-fixture", agent: "claude")
        var entries = [sentinel] // queue-confined; assertions follow a barrier
        var writes = 0
        var reads = 0
        var births: [Int32] = []
        queue.suspend()
        let binding = ChatProcessLedger.Binding(
            pid: pid, project: "spawn-private-fixture", agent: "codex", address: address,
            initialMetadata: Metadata(state: "busy", preview: "Turn in progress"),
            ownerPID: ownerPID, queue: queue,
            birthLookup: { target in
                XCTAssertFalse(Thread.isMainThread)
                births.append(target)
                if target == self.pid, point == .proxyBirth { child.exit() }
                if target == self.ownerPID, point == .ownerBirth { child.exit() }
                // A birth for a PID now occupied by a replacement must not be
                // attributed to the exact original child after it has exited.
                return target == self.pid ? "plausible-replacement-birth" : "owner-birth"
            }, read: {
                XCTAssertFalse(Thread.isMainThread)
                reads += 1
                if point == .initialRead { child.exit() }
                return entries
            }, write: { rows in
                XCTAssertFalse(Thread.isMainThread)
                writes += 1
                entries = rows
                return true
            }, stillCurrent: { child.isRunning })
        defer { binding.close(); queue.sync {} }
        if point == .queued { child.exit() }
        queue.resume()
        drain(binding)
        if point == .never {
            XCTAssertEqual(writes, 1)
            XCTAssertEqual(entries.count, 2)
            XCTAssertEqual(entries.first { $0.pid == pid }?.lstart, "plausible-replacement-birth")
            XCTAssertEqual(births, [pid, ownerPID])
            XCTAssertEqual(reads, 1)
        } else {
            XCTAssertEqual(writes, 0, "exited original child cannot acquire a replacement PID's receipt")
            XCTAssertEqual(entries, [sentinel])
            switch point {
            case .queued:
                XCTAssertTrue(births.isEmpty, "exact child exit is checked before any PID lookup")
                XCTAssertEqual(reads, 0)
            case .proxyBirth:
                XCTAssertEqual(births, [pid], "exact child exit is checked before owner lookup")
                XCTAssertEqual(reads, 0)
            case .ownerBirth:
                XCTAssertEqual(births, [pid, ownerPID])
                XCTAssertEqual(reads, 0)
            case .initialRead:
                XCTAssertEqual(births, [pid, ownerPID])
                XCTAssertEqual(reads, 1, "the lifetime witness is checked again immediately before first write")
            case .never: break
            }
        }
        XCTAssertFalse(child.sawMainCallback)
    }

    private func drain(_ binding: ChatProcessLedger.Binding) {
        let done = expectation(description: "synthetic-child registration drained")
        binding.drainForTesting { done.fulfill() }
        wait(for: [done], timeout: 10)
    }

    private final class SyntheticChild {
        private let lock = NSLock()
        private var running = true
        private var callbackOnMain = false
        var isRunning: Bool {
            lock.lock(); defer { lock.unlock() }
            callbackOnMain = callbackOnMain || Thread.isMainThread
            return running
        }
        var sawMainCallback: Bool {
            lock.lock(); defer { lock.unlock() }
            return callbackOnMain
        }
        func exit() { lock.lock(); running = false; lock.unlock() }
    }
}

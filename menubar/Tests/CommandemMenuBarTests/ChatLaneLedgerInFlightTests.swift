import XCTest
import Foundation
@testable import CommandemMenuBar

/// Same real Binding persistence path in both arms. The healthy arm keeps B;
/// the discriminating arm returns to A while B's write remains in flight.
final class ChatLaneLedgerInFlightTests: XCTestCase {
    private typealias Entry = ChatProcessLedger.Entry
    private typealias Metadata = ChatProcessLedger.Metadata

    func testHeldWriteWithoutNewSnapshotKeepsItsState() throws {
        try exerciseHeldWrite(returnToPrevious: false)
    }

    func testLatestSnapshotCanReturnToPreviousWhileWriteIsInFlight() throws {
        try exerciseHeldWrite(returnToPrevious: true)
    }

    private func exerciseHeldWrite(returnToPrevious: Bool) throws {
        let queue = DispatchQueue(label: "lane-storage.inflight-reversion.\(returnToPrevious)")
        let started = expectation(description: "second persistence callback is held")
        let release = DispatchSemaphore(value: 0)
        let initial = Metadata(state: "busy", preview: "Turn in progress")
        let awaiting = Metadata(state: "awaiting-approval", preview: "Awaiting approval")
        // These variables are confined to queue; assertions follow its barrier.
        var entries: [Entry] = []
        var writeCount = 0
        let binding = ChatProcessLedger.Binding(
            pid: 2_000_111_001, project: "held-write-private-fixture", agent: "codex",
            preferenceKey: "held-write-pane", address: "codex@33333333-3333-4333-8333-333333333333",
            initialMetadata: initial, ownerPID: 2_000_111_002, queue: queue,
            birthLookup: { _ in
                XCTAssertFalse(Thread.isMainThread)
                return "Thu Oct 15 10:00:00 2026"
            }, read: {
                XCTAssertFalse(Thread.isMainThread)
                return entries
            }, write: { rows in
                XCTAssertFalse(Thread.isMainThread)
                writeCount += 1
                if writeCount == 2 {
                    started.fulfill()
                    XCTAssertEqual(release.wait(timeout: .now() + 10), .success,
                                   "the owner must release the deliberately held B write")
                }
                entries = rows
                return true
            })
        defer {
            release.signal()
            binding.close()
            queue.sync {}
        }
        drain(binding)
        XCTAssertEqual(writeCount, 1)
        XCTAssertEqual(entries.first?.state, "busy", "A must be durably established before B")
        binding.update(awaiting)
        wait(for: [started], timeout: 10)
        // B has been taken from pending but has not advanced persisted yet.
        if returnToPrevious { binding.update(initial) }
        release.signal()
        drain(binding)
        XCTAssertEqual(entries.first?.state, returnToPrevious ? "busy" : "awaiting-approval",
                       "the latest snapshot must win even when it equals the previously persisted A")
        XCTAssertEqual(writeCount, returnToPrevious ? 3 : 2,
                       "B completes once; a newer A requires one following write")
    }

    private func drain(_ binding: ChatProcessLedger.Binding) {
        let drained = expectation(description: "held-write queue drained")
        binding.drainForTesting { drained.fulfill() }
        wait(for: [drained], timeout: 10)
    }
}

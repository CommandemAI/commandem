import XCTest
import Foundation
@testable import CommandemMenuBar

/// Private byte-backed controls for queue cancellation and exact receipt RMW.
/// No control calls production bind(), realLstart() or the owner's ledger.
final class ChatLaneLedgerStorageTests: XCTestCase {
    private typealias Entry = ChatProcessLedger.Entry
    private typealias Metadata = ChatProcessLedger.Metadata
    private typealias Binding = ChatProcessLedger.Binding
    private let pid: Int32 = 2_000_101_001
    private let ownerPID: Int32 = 2_000_101_002
    private let birth = "Thu Oct 15 10:00:00 2026"
    private let ownerBirth = "Thu Oct 15 09:00:00 2026"
    private let address = "codex@11111111-1111-4111-8111-111111111111"
    private let ended = "2026-10-15T14:00:00Z"

    func testRegistrationAndDistinctUpdatesPreserveOtherRowsOffMain() throws {
        let store = try Store()
        let queue = DispatchQueue(label: "lane-storage.basic")
        let binding = makeBinding(store, queue: queue)
        defer { finish(binding, queue: queue, store: store) }
        drain(binding)
        XCTAssertEqual(store.saveCount, 1)
        let initial = try XCTUnwrap(try store.snapshot().first { $0.pid == pid })
        XCTAssertEqual(initial.address, address)
        XCTAssertEqual(initial.lstart, birth)
        XCTAssertEqual(initial.ownerPid, ownerPID)
        XCTAssertEqual(initial.ownerLstart, ownerBirth)
        XCTAssertEqual(initial.preferenceKey, "fixture-pane\u{01}tab:0")
        XCTAssertNil(initial.sessionID)
        XCTAssertNil(initial.state)

        store.resetSaves()
        let busy = Metadata(state: "busy", preview: "Turn in progress")
        binding.update(busy)
        binding.update(busy)
        drain(binding)
        XCTAssertEqual(store.saveCount, 1)
        binding.update(busy)
        drain(binding)
        XCTAssertEqual(store.saveCount, 1, "identical persisted metadata performs no transaction")
        binding.update(Metadata(sessionID: "session-observed", state: "idle", lastTurnEnd: ended,
                                preview: "Turn ended"))
        drain(binding)
        XCTAssertEqual(store.saveCount, 2)
        let final = try XCTUnwrap(try store.snapshot().first { $0.pid == pid })
        XCTAssertEqual(final.sessionID, "session-observed")
        XCTAssertEqual(final.state, "idle")
        XCTAssertEqual(final.lastTurnEnd, ended)
        XCTAssertEqual(final.preview, "Turn ended")
        XCTAssertTrue(try store.snapshot().contains(store.sentinel))
        XCTAssertEqual(store.birthPIDs, [pid, ownerPID])
        XCTAssertFalse(store.sawMainCallback, "birth, read and write callbacks must all run off main")
    }

    func testInitEventModelLandsInTheWrittenEntryAndOnlyWhenItChanges() throws {
        let store = try Store()
        let queue = DispatchQueue(label: "lane-storage.model")
        let binding = makeBinding(store, queue: queue)
        defer { finish(binding, queue: queue, store: store) }
        drain(binding)
        XCTAssertNil(try store.snapshot().first { $0.pid == pid }?.model, "no init event yet: nothing guessed")
        store.resetSaves()
        let published = Published()
        MainActor.assumeIsolated {
            let lifecycle = ChatLaneLifecycle(ephemeral: false) { published.items.append($0); binding.update($0) }
            lifecycle.observedModel("claude-sonnet-5-5")
            lifecycle.observedModel("claude-sonnet-5-5")
            lifecycle.observedModel("")
            lifecycle.observedModel(nil)
        }
        drain(binding)
        XCTAssertEqual(try store.snapshot().first { $0.pid == pid }?.model, "claude-sonnet-5-5")
        XCTAssertEqual(published.items.count, 1, "an unchanged or empty model publishes nothing")
        XCTAssertEqual(store.saveCount, 1)
    }

    func testQueuedSnapshotsCoalesceToLatestAndDeduplicate() throws {
        let store = try Store()
        let queue = DispatchQueue(label: "lane-storage.coalesce")
        let binding = makeBinding(store, queue: queue)
        defer { finish(binding, queue: queue, store: store) }
        drain(binding)
        store.resetSaves()
        queue.suspend()
        binding.update(Metadata(state: "busy", preview: "Turn in progress"))
        binding.update(Metadata(sessionID: "early", state: "busy", preview: "Turn in progress"))
        let latest = Metadata(sessionID: "final", state: "idle", lastTurnEnd: ended, preview: "Turn ended")
        binding.update(latest)
        binding.update(latest)
        queue.resume()
        drain(binding)
        XCTAssertEqual(store.saveCount, 1)
        XCTAssertEqual(try store.snapshot().first { $0.pid == pid }?.sessionID, "final")
        XCTAssertEqual(try store.snapshot().first { $0.pid == pid }?.state, "idle")
        binding.update(latest)
        drain(binding)
        XCTAssertEqual(store.saveCount, 1)
    }

    func testCloseBeforeQueuedBirthSkipsEveryCallback() throws {
        let store = try Store()
        let queue = DispatchQueue(label: "lane-storage.cancel-before-birth")
        queue.suspend()
        let binding = makeBinding(store, queue: queue)
        defer { finish(binding, queue: queue, store: store) }
        binding.update(Metadata(state: "busy"))
        binding.close()
        binding.update(Metadata(state: "idle"))
        queue.resume()
        drain(binding)
        XCTAssertTrue(store.birthPIDs.isEmpty)
        XCTAssertEqual(store.readCount, 0)
        XCTAssertEqual(store.saveCount, 0)
        XCTAssertEqual(try store.snapshot(), [store.sentinel])
    }

    func testCloseDropsQueuedUpdateAndRemovesOnlyItsReceipt() throws {
        let store = try Store()
        let queue = DispatchQueue(label: "lane-storage.cancel-update")
        let binding = makeBinding(store, queue: queue)
        defer { finish(binding, queue: queue, store: store) }
        drain(binding)
        store.resetSaves()
        queue.suspend()
        binding.update(Metadata(state: "busy"))
        binding.close()
        queue.resume()
        drain(binding)
        XCTAssertEqual(store.saveCount, 1, "only removal writes; the cancelled busy snapshot cannot run")
        XCTAssertEqual(try store.snapshot(), [store.sentinel])
        binding.update(Metadata(state: "idle"))
        binding.close()
        drain(binding)
        XCTAssertEqual(store.saveCount, 1)
        XCTAssertFalse(store.sawMainCallback)
    }

    func testQueuedUpdateAndClosePreserveReplacementBirthOwnerAndAddress() throws {
        for changedField in ["birth", "owner", "address"] {
            let store = try Store()
            let queue = DispatchQueue(label: "lane-storage.replacement.\(changedField)")
            let binding = makeBinding(store, queue: queue)
            drain(binding)
            let original = try XCTUnwrap(try store.snapshot().first { $0.pid == pid })
            var replacement = Entry(pid: original.pid,
                                    lstart: changedField == "birth" ? "Thu Oct 15 10:00:01 2026" : original.lstart,
                                    project: original.project, agent: original.agent,
                                    ownerPid: changedField == "owner" ? ownerPID + 1 : original.ownerPid,
                                    ownerLstart: changedField == "owner" ? "Thu Oct 15 09:00:01 2026" : original.ownerLstart,
                                    preferenceKey: original.preferenceKey,
                                    address: changedField == "address" ? "codex@22222222-2222-4222-8222-222222222222" : original.address)
            replacement.sessionID = "replacement-session"
            replacement.state = "awaiting-approval"
            store.resetSaves()
            queue.suspend()
            binding.update(Metadata(sessionID: "stale-session", state: "idle", lastTurnEnd: ended))
            try store.overwrite([store.sentinel, replacement])
            queue.resume()
            drain(binding)
            XCTAssertEqual(try store.snapshot(), [store.sentinel, replacement], changedField)
            binding.close()
            drain(binding)
            XCTAssertEqual(try store.snapshot(), [store.sentinel, replacement], changedField)
            XCTAssertEqual(store.saveCount, 0, "stale binding cannot overwrite or remove \(changedField) replacement")
            finish(binding, queue: queue, store: store)
        }
    }

    func testQueuedUpdateCannotRecreateExternallyRemovedReceipt() throws {
        let store = try Store()
        let queue = DispatchQueue(label: "lane-storage.removed")
        let binding = makeBinding(store, queue: queue)
        defer { finish(binding, queue: queue, store: store) }
        drain(binding)
        store.resetSaves()
        queue.suspend()
        binding.update(Metadata(state: "busy"))
        try store.overwrite([store.sentinel])
        queue.resume()
        drain(binding)
        XCTAssertEqual(try store.snapshot(), [store.sentinel])
        XCTAssertEqual(store.saveCount, 0)
    }

    func testCloseDuringBirthDoesNotWaitForOrPublishLookup() throws {
        let store = try Store()
        let queue = DispatchQueue(label: "lane-storage.cancel-during-birth")
        let started = expectation(description: "birth callback entered")
        let release = DispatchSemaphore(value: 0)
        let binding = makeBinding(store, queue: queue, birthLookup: { pid in
            store.noteBirth(pid)
            started.fulfill()
            XCTAssertEqual(release.wait(timeout: .now() + 10), .success)
            return self.birth
        })
        defer { finish(binding, queue: queue, store: store) }
        wait(for: [started], timeout: 10)
        // This must return while the callback remains blocked on release.
        binding.close()
        release.signal()
        drain(binding)
        XCTAssertEqual(store.birthPIDs, [pid], "cancelled lookup must not launch an owner lookup")
        XCTAssertEqual(store.readCount, 0)
        XCTAssertEqual(store.saveCount, 0)
        XCTAssertEqual(try store.snapshot(), [store.sentinel])
    }

    func testCloseDuringInFlightWriteRemovesItAfterward() throws {
        let store = try Store()
        let queue = DispatchQueue(label: "lane-storage.cancel-inflight-write")
        let started = expectation(description: "write callback entered")
        let release = DispatchSemaphore(value: 0)
        var first = true // accessed only on the injected serial queue
        let binding = makeBinding(store, queue: queue, write: { entries in
            if first {
                first = false
                started.fulfill()
                XCTAssertEqual(release.wait(timeout: .now() + 10), .success)
            }
            return store.write(entries)
        })
        defer { finish(binding, queue: queue, store: store) }
        wait(for: [started], timeout: 10)
        binding.close() // no persistence lock is acquired by the caller
        binding.update(Metadata(state: "busy"))
        release.signal()
        drain(binding)
        XCTAssertEqual(store.saveCount, 2, "an already-running write completes, then exact removal follows")
        XCTAssertEqual(try store.snapshot(), [store.sentinel])
        XCTAssertFalse(store.sawMainCallback)
    }

    func testMalformedAndUnresolvedReadsNeverTruncate() throws {
        for unresolved in [false, true] {
            let store = try Store()
            let queue = DispatchQueue(label: "lane-storage.unresolved.\(unresolved)")
            let raw = Data("{private-invalid-ledger".utf8)
            if !unresolved { try raw.write(to: store.path, options: .atomic) }
            let binding = makeBinding(store, queue: queue, read: unresolved ? {
                store.noteRead()
                return nil
            } : nil)
            drain(binding)
            binding.update(Metadata(state: "busy"))
            drain(binding)
            binding.close()
            drain(binding)
            XCTAssertEqual(store.saveCount, 0)
            XCTAssertFalse(store.sawMainCallback)
            if unresolved { XCTAssertEqual(try store.snapshot(), [store.sentinel]) }
            else { XCTAssertEqual(try Data(contentsOf: store.path), raw) }
            finish(binding, queue: queue, store: store)
        }
    }

    func testFailedMetadataWriteDoesNotDeduplicateAnUnpersistedSnapshot() throws {
        let store = try Store()
        let queue = DispatchQueue(label: "lane-storage.failed-write")
        var attempts = 0 // accessed on the serial writer queue
        let binding = makeBinding(store, queue: queue, write: { entries in
            attempts += 1
            if attempts == 2 { return false }
            return store.write(entries)
        })
        defer { finish(binding, queue: queue, store: store) }
        drain(binding)
        let busy = Metadata(state: "busy", preview: "Turn in progress")
        binding.update(busy)
        drain(binding)
        XCTAssertNil(try store.snapshot().first { $0.pid == pid }?.state)
        binding.update(busy)
        drain(binding)
        XCTAssertEqual(attempts, 3)
        XCTAssertEqual(try store.snapshot().first { $0.pid == pid }?.state, "busy")
    }

    private func makeBinding(_ store: Store, queue: DispatchQueue,
                             birthLookup: ((Int32) -> String)? = nil,
                             read: (() -> [Entry]?)? = nil,
                             write: (([Entry]) -> Bool)? = nil) -> Binding {
        Binding(pid: pid, project: "ledger-storage-fixture", agent: "codex",
                preferenceKey: "fixture-pane", address: address, ownerPID: ownerPID, queue: queue,
                birthLookup: birthLookup ?? { pid in
                    store.noteBirth(pid)
                    return pid == self.pid ? self.birth : self.ownerBirth
                }, read: read ?? store.read, write: write ?? store.write)
    }

    private func drain(_ binding: Binding, file: StaticString = #filePath, line: UInt = #line) {
        let done = expectation(description: "writer queue drained")
        binding.drainForTesting { done.fulfill() }
        wait(for: [done], timeout: 10)
    }

    private func finish(_ binding: Binding, queue: DispatchQueue, store: Store) {
        binding.close()
        queue.sync {}
        try? FileManager.default.removeItem(at: store.directory)
    }

    private final class Store {
        let directory: URL
        let path: URL
        let sentinel = Entry(pid: 2_000_102_001, lstart: "Thu Oct 15 08:00:00 2026",
                             project: "unrelated-private-fixture", agent: "claude",
                             ownerPid: 2_000_102_002, ownerLstart: "Thu Oct 15 07:00:00 2026",
                             preferenceKey: "unrelated-pane")
        private let lock = NSLock()
        private var saves = 0
        private var reads = 0
        private var births: [Int32] = []
        private var mainCallback = false

        init() throws {
            directory = FileManager.default.temporaryDirectory
                .appendingPathComponent("chat-lane-storage-\(UUID().uuidString)", isDirectory: true)
            path = directory.appendingPathComponent("chat_processes.json")
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            try overwrite([sentinel])
        }

        var saveCount: Int { lock.lock(); defer { lock.unlock() }; return saves }
        var readCount: Int { lock.lock(); defer { lock.unlock() }; return reads }
        var birthPIDs: [Int32] { lock.lock(); defer { lock.unlock() }; return births }
        var sawMainCallback: Bool { lock.lock(); defer { lock.unlock() }; return mainCallback }
        func resetSaves() { lock.lock(); defer { lock.unlock() }; saves = 0 }
        func noteBirth(_ pid: Int32) {
            lock.lock(); defer { lock.unlock() }
            mainCallback = mainCallback || Thread.isMainThread
            births.append(pid)
        }
        func noteRead() {
            lock.lock(); defer { lock.unlock() }
            mainCallback = mainCallback || Thread.isMainThread
            reads += 1
        }
        func read() -> [Entry]? {
            noteRead()
            lock.lock(); defer { lock.unlock() }
            return try? JSONDecoder().decode([Entry].self, from: Data(contentsOf: path))
        }
        func write(_ entries: [Entry]) -> Bool {
            lock.lock(); defer { lock.unlock() }
            mainCallback = mainCallback || Thread.isMainThread
            do {
                try JSONEncoder().encode(entries).write(to: path, options: .atomic)
                saves += 1
                return true
            } catch { return false }
        }
        func snapshot() throws -> [Entry] {
            lock.lock(); defer { lock.unlock() }
            return try JSONDecoder().decode([Entry].self, from: Data(contentsOf: path))
        }
        func overwrite(_ entries: [Entry]) throws {
            lock.lock(); defer { lock.unlock() }
            try JSONEncoder().encode(entries).write(to: path, options: .atomic)
        }
    }
}

private final class Published { var items: [ChatProcessLedger.Metadata] = [] }

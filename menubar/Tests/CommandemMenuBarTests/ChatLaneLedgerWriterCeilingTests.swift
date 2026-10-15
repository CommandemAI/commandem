import XCTest
import Foundation
@testable import CommandemMenuBar

/// Calls the production writer loader with an explicit private URL. Every RMW
/// uses real Binding and byte-backed callbacks, so an unknown field that
/// Codable would silently discard discriminates the unguarded seam stage.
final class ChatLaneLedgerWriterCeilingTests: XCTestCase {
    private typealias Entry = ChatProcessLedger.Entry
    private let pid: Int32 = 2_000_131_001
    private let address = "codex@55555555-5555-4555-8555-555555555555"

    func testMissingLedgerBootstrapsWithoutConfusingItWithAnUnresolvedRead() throws {
        let fixture = try Fixture(object: [])
        try FileManager.default.removeItem(at: fixture.path)
        XCTAssertEqual(ChatProcessLedger.loadWriterEntries(at: fixture.path), [])
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.path.path),
                       "an inspection read must not create the missing file")
        let queue = DispatchQueue(label: "lane-ceiling.first-spawn")
        let binding = bind(fixture, queue: queue)
        defer { finish(binding, queue: queue, fixture: fixture) }
        drain(binding)
        XCTAssertEqual(fixture.writeCount, 1)
        let rows = try JSONDecoder().decode([Entry].self, from: Data(contentsOf: fixture.path))
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(rows.first?.pid, pid)
        XCTAssertEqual(rows.first?.address, address)
        XCTAssertFalse(fixture.sawMainPersistenceCallback)
    }

    func testOldestLegacyAndCurrentFlatRowsRemainWritableOppositeControl() throws {
        var oldest = legacyRow
        oldest.removeValue(forKey: "ownerPid")
        oldest.removeValue(forKey: "ownerLstart")
        oldest.removeValue(forKey: "preferenceKey")
        for row in [oldest, legacyRow, currentRow] {
            let fixture = try Fixture(object: [row])
            let queue = DispatchQueue(label: "lane-ceiling.known")
            let binding = bind(fixture, queue: queue)
            defer { finish(binding, queue: queue, fixture: fixture) }
            drain(binding)
            XCTAssertNotNil(ChatProcessLedger.loadWriterEntries(at: fixture.path))
            XCTAssertEqual(fixture.writeCount, 1)
            let entries = try JSONDecoder().decode([Entry].self, from: Data(contentsOf: fixture.path))
            XCTAssertEqual(entries.count, 2)
            XCTAssertEqual(entries.first { $0.pid == pid }?.address, address)
            XCTAssertEqual(entries.first { $0.pid == 9001 }?.project, "known-private-fixture")
            XCTAssertFalse(fixture.sawMainPersistenceCallback)
        }
    }

    func testFutureRowKeyRefusesAllRegistrationRMWAndPreservesSiblingBytes() throws {
        var future = currentRow
        future["pid"] = 9002
        future["future_lane_contract"] = ["opaque": ["must", "survive"]]
        try assertRefused([legacyRow, future])
    }

    func testFutureObjectRootRefusesWithoutFormatMigration() throws {
        try assertRefused(["schema_version": 2, "lanes": [currentRow], "future_envelope": true])
    }

    func testKnownFieldWrongTypeRefusesWithoutRepair() throws {
        var malformed = currentRow
        malformed["state"] = ["unknown-type": true]
        try assertRefused([malformed])
    }

    func testFutureFieldAddedToOwnReceiptBlocksMetadataUpdateAndRemoval() throws {
        let fixture = try Fixture(object: [legacyRow])
        let queue = DispatchQueue(label: "lane-ceiling.future-own-receipt")
        let binding = bind(fixture, queue: queue)
        defer { finish(binding, queue: queue, fixture: fixture) }
        drain(binding)
        var rows = try XCTUnwrap(JSONSerialization.jsonObject(
            with: Data(contentsOf: fixture.path)) as? [[String: Any]])
        let index = try XCTUnwrap(rows.firstIndex {
            ($0["pid"] as? NSNumber)?.int32Value == pid
        })
        rows[index]["future_receipt_metadata"] = ["preserve": "exactly"]
        let baseline = try fixture.overwrite(rows)
        fixture.resetWrites()
        binding.update(ChatProcessLedger.Metadata(state: "idle", lastTurnEnd: "2026-10-15T14:00:00Z"))
        drain(binding)
        binding.close()
        drain(binding)
        XCTAssertEqual(fixture.writeCount, 0, "a newer row blocks update and exact removal RMW")
        XCTAssertEqual(try Data(contentsOf: fixture.path), baseline)
        XCTAssertFalse(fixture.sawMainPersistenceCallback)
    }

    private var legacyRow: [String: Any] {
        ["pid": 9001, "lstart": "known-proxy-birth", "project": "known-private-fixture", "agent": "claude",
         "ownerPid": 9003, "ownerLstart": "known-owner-birth", "preferenceKey": "known-pane"]
    }

    private var currentRow: [String: Any] {
        var row = legacyRow
        row["address"] = "claude@66666666-6666-4666-8666-666666666666"
        row["session_id"] = "known-session"
        row["state"] = "idle"
        row["last_turn_end"] = "2026-10-15T13:00:00Z"
        row["preview"] = "Turn ended"
        return row
    }

    private func assertRefused(_ object: Any,
                               file: StaticString = #filePath, line: UInt = #line) throws {
        let fixture = try Fixture(object: object)
        let baseline = try Data(contentsOf: fixture.path)
        // This assertion is the direct production-loader oracle. The actual
        // Binding RMW below independently proves there is no destructive save.
        XCTAssertNil(ChatProcessLedger.loadWriterEntries(at: fixture.path), file: file, line: line)
        let queue = DispatchQueue(label: "lane-ceiling.refused")
        let binding = bind(fixture, queue: queue)
        defer { finish(binding, queue: queue, fixture: fixture) }
        drain(binding)
        binding.update(ChatProcessLedger.Metadata(state: "idle", lastTurnEnd: "2026-10-15T14:00:00Z"))
        drain(binding)
        binding.close()
        drain(binding)
        XCTAssertEqual(fixture.writeCount, 0, file: file, line: line)
        XCTAssertEqual(try Data(contentsOf: fixture.path), baseline, file: file, line: line)
        XCTAssertFalse(fixture.sawMainPersistenceCallback, file: file, line: line)
    }

    private func bind(_ fixture: Fixture, queue: DispatchQueue) -> ChatProcessLedger.Binding {
        ChatProcessLedger.Binding(
            pid: pid, project: "ceiling-private-fixture", agent: "codex", address: address,
            initialMetadata: ChatProcessLedger.Metadata(state: "busy"), ownerPID: 2_000_131_002,
            queue: queue, birthLookup: { _ in
                XCTAssertFalse(Thread.isMainThread)
                return "private-birth"
            }, read: fixture.read, write: fixture.write)
    }

    private func drain(_ binding: ChatProcessLedger.Binding) {
        let done = expectation(description: "private ceiling RMW drained")
        binding.drainForTesting { done.fulfill() }
        wait(for: [done], timeout: 10)
    }

    private func finish(_ binding: ChatProcessLedger.Binding, queue: DispatchQueue, fixture: Fixture) {
        binding.close()
        queue.sync {}
        try? FileManager.default.removeItem(at: fixture.root)
    }

    private final class Fixture {
        let root: URL
        let path: URL
        private let lock = NSLock()
        private var writes = 0
        private var mainPersistence = false

        init(object: Any) throws {
            root = FileManager.default.temporaryDirectory
                .appendingPathComponent("chat-lane-ceiling-\(UUID().uuidString)", isDirectory: true)
            path = root.appendingPathComponent("chat_processes.json")
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            _ = try overwrite(object)
        }

        var writeCount: Int { lock.lock(); defer { lock.unlock() }; return writes }
        var sawMainPersistenceCallback: Bool { lock.lock(); defer { lock.unlock() }; return mainPersistence }
        func resetWrites() { lock.lock(); writes = 0; lock.unlock() }
        func read() -> [Entry]? {
            lock.lock(); mainPersistence = mainPersistence || Thread.isMainThread; lock.unlock()
            return ChatProcessLedger.loadWriterEntries(at: path)
        }
        func write(_ rows: [Entry]) -> Bool {
            lock.lock(); defer { lock.unlock() }
            mainPersistence = mainPersistence || Thread.isMainThread
            do {
                try JSONEncoder().encode(rows).write(to: path, options: .atomic)
                writes += 1
                return true
            } catch { return false }
        }
        @discardableResult
        func overwrite(_ object: Any) throws -> Data {
            let data = try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
            try data.write(to: path, options: .atomic)
            return data
        }
    }
}

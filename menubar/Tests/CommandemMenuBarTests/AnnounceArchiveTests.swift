import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

// Note records are archived, never deleted (owner: "notes are deleted?
// shouldn't they be archived"). Every test redirects the archive and the live
// stores to temp directories; nothing touches the real support directory.
final class AnnounceArchiveTests: XCTestCase {
    private var root: URL!
    private var logged: LockedLines!

    final class LockedLines: @unchecked Sendable {
        private let l = NSLock(); private var v: [String] = []
        func add(_ s: String) { l.lock(); v.append(s); l.unlock() }
        var all: [String] { l.lock(); defer { l.unlock() }; return v }
    }

    override func setUp() {
        super.setUp()
        var template = Array("/private/var/tmp/cm-archive-XXXXXX".utf8CString)
        let path = template.withUnsafeMutableBufferPointer { b -> String in
            mkdtemp(b.baseAddress!); return String(cString: b.baseAddress!)
        }
        root = URL(fileURLWithPath: path, isDirectory: true)
        logged = LockedLines()
        let sink = logged!
        AnnounceArchive.failureSink = { sink.add($0) }
    }

    override func tearDown() {
        AnnounceArchive.failureSink = { NSLog("commandem-announce: %@", $0) }
        try? FileManager.default.setAttributes([.posixPermissions: 0o700],
            ofItemAtPath: root.appendingPathComponent("announce-archive").path)
        try? FileManager.default.removeItem(at: root)
        super.tearDown()
    }

    private var archiveDir: URL { root.appendingPathComponent("announce-archive", isDirectory: true) }

    // The derived archive path is a regular file, so creating the directory
    // fails for the owner too (a 0500 directory would be re-chmodded to 0700).
    private func blockArchive() throws {
        try Data("x".utf8).write(to: archiveDir)
    }

    private func entries(_ kind: String) throws -> [[String: Any]] {
        let names = (try? FileManager.default.contentsOfDirectory(atPath: archiveDir.path)) ?? []
        var out: [[String: Any]] = []
        for n in names.sorted() where n.hasPrefix(kind + "-") && n.hasSuffix(".jsonl") {
            let text = try String(contentsOf: archiveDir.appendingPathComponent(n), encoding: .utf8)
            for line in text.split(separator: "\n") {
                out.append(try XCTUnwrap(JSONSerialization.jsonObject(with: Data(line.utf8)) as? [String: Any]))
            }
        }
        return out
    }

    private func mode(_ url: URL) -> Int {
        var info = stat(); stat(url.path, &info); return Int(info.st_mode & 0o7777)
    }

    // MARK: named store

    private func named(_ id: String, resolved: Date, now: Date) -> NamedAnnounceRecord {
        let created = now.addingTimeInterval(-7200)
        return NamedAnnounceRecord(
            schema_version: 1, id: id, name: "fixture", project: "Fixture",
            preference_key: "Fixture", message: nil, from: nil, from_project: nil, options: nil,
            created_at: NamedAnnounceRecord.stamp(created),
            expires_at: NamedAnnounceRecord.stamp(created.addingTimeInterval(7 * 24 * 3600)),
            outcome: .delivered, resolved_at: NamedAnnounceRecord.stamp(resolved),
            recipient_address: "codex@11111111-1111-4111-8111-111111111111")
    }

    private func namedStore(count: Int, now: Date) throws -> (URL, [NamedAnnounceRecord]) {
        let dir = root.appendingPathComponent("announce_named", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        var all: [NamedAnnounceRecord] = []
        for i in 0..<count {
            let r = named("named-\(i)", resolved: now.addingTimeInterval(-3500 + Double(i)), now: now)
            XCTAssertTrue(r.valid())
            let url = dir.appendingPathComponent(r.id + ".json")
            try JSONEncoder().encode(r).write(to: url)
            chmod(url.path, 0o600)
            all.append(r)
        }
        return (dir, all)
    }

    func testNamedPruneArchivesRecordsAndLiveKeepsCap() throws {
        let (dir, all) = try namedStore(count: NamedAnnounceStore.maxHistory + 3, now: Date())
        try NamedAnnounceStore.pruneHistory(directory: dir)
        let live = try FileManager.default.contentsOfDirectory(atPath: dir.path).filter { $0.hasSuffix(".json") }
        XCTAssertEqual(live.count, NamedAnnounceStore.maxHistory)
        let archived = try entries("named")
        XCTAssertEqual(Set(archived.compactMap { ($0["record"] as? [String: Any])?["id"] as? String }),
                       ["named-0", "named-1", "named-2"])
        for e in archived {
            XCTAssertEqual(e["reason"] as? String, "pruned")
            XCTAssertEqual(e["kind"] as? String, "named")
            let rec = try JSONSerialization.data(withJSONObject: try XCTUnwrap(e["record"]))
            let decoded = try JSONDecoder().decode(NamedAnnounceRecord.self, from: rec)
            XCTAssertEqual(decoded, all.first { $0.id == decoded.id })
        }
    }

    func testNamedPruneKeepsRecordsLiveAndLogsWhenArchiveUnwritable() throws {
        try blockArchive()
        let (dir, _) = try namedStore(count: NamedAnnounceStore.maxHistory + 2, now: Date())
        try NamedAnnounceStore.pruneHistory(directory: dir)
        let live = try FileManager.default.contentsOfDirectory(atPath: dir.path).filter { $0.hasSuffix(".json") }
        XCTAssertEqual(live.count, NamedAnnounceStore.maxHistory + 2, "nothing may be dropped when the archive fails")
        let lines = logged.all
        XCTAssertTrue(lines.contains { $0.contains("archive named record \"named-0\" failed") }, "\(lines)")
    }

    // MARK: receipt store

    private func receipt(_ id: String) -> AnnounceOutcomeReceipt {
        AnnounceOutcomeReceipt(schema_version: 1, id: id, project: "Fixture", outcome: .skipped,
            staged_at: "2026-11-01T00:00:00.000Z", resolved_at: "2026-11-01T00:00:01.000Z",
            to: nil, from: nil, draft_requested: false, matching_lanes: 0, reason: .noMatchingLiveLane)
    }

    func testReceiptPruneArchivesContentFreeReceiptsAndLiveKeepsCap() throws {
        let dir = root.appendingPathComponent("announce_receipts", isDirectory: true)
        let total = AnnounceReceiptStore.maxReceipts + 3
        for i in 0..<total { try AnnounceReceiptStore.write(receipt("r-\(i)"), directory: dir) }
        let live = Set(try FileManager.default.contentsOfDirectory(atPath: dir.path)
            .filter { $0.hasSuffix(".json") }.map { String($0.dropLast(5)) })
        XCTAssertEqual(live.count, AnnounceReceiptStore.maxReceipts)
        let archived = try entries("receipts")
        XCTAssertEqual(archived.count, 3)
        let ids = Set(archived.compactMap { ($0["record"] as? [String: Any])?["id"] as? String })
        XCTAssertEqual(ids.union(live), Set((0..<total).map { "r-\($0)" }))
        XCTAssertTrue(ids.isDisjoint(with: live))
        for e in archived {
            XCTAssertEqual(e["reason"] as? String, "pruned")
            let rec = try JSONSerialization.data(withJSONObject: try XCTUnwrap(e["record"]))
            let decoded = try JSONDecoder().decode(AnnounceOutcomeReceipt.self, from: rec)
            XCTAssertEqual(decoded, receipt(decoded.id))
            XCTAssertNil((e["record"] as? [String: Any])?["message"], "receipt archives stay content-free")
        }
    }

    func testReceiptPruneKeepsReceiptsLiveWhenArchiveUnwritable() throws {
        try blockArchive()
        let dir = root.appendingPathComponent("announce_receipts", isDirectory: true)
        let total = AnnounceReceiptStore.maxReceipts + 2
        for i in 0..<total { try AnnounceReceiptStore.write(receipt("r-\(i)"), directory: dir) }
        let live = try FileManager.default.contentsOfDirectory(atPath: dir.path).filter { $0.hasSuffix(".json") }
        XCTAssertEqual(live.count, total)
        XCTAssertTrue(logged.all.contains { $0.contains("archive receipts record") && $0.contains("kept in live store") })
    }

    // MARK: trace store

    private final class Clock: @unchecked Sendable {
        private let l = NSLock(); private var t = 1_800_000_000.0
        func next() -> Date { l.lock(); defer { l.unlock() }; t += 1; return Date(timeIntervalSince1970: t) }
    }
    private let lane = "codex@11111111-1111-4111-8111-111111111111"

    private func fillTrace(_ store: AnnounceDeliveryTraceStore, ids: [String], retire: Bool = true) throws {
        for id in ids {
            let o = try XCTUnwrap(AnnounceDeliveryObservation(id: id, lane: lane, store: store))
            if retire { o.record(.retired, reason: .confirmationDeadline) }
            _ = try? store.flushForTesting()
        }
    }

    private func traceStore() throws -> (AnnounceDeliveryTraceStore, URL) {
        let dir = root.appendingPathComponent("announce_delivery", isDirectory: true)
        let clock = Clock()
        return (AnnounceDeliveryTraceStore(directory: dir, now: { clock.next() }), dir)
    }

    func testTraceAtCapRotatesCompletedNotesAndKeepsRecording() throws {
        let (store, dir) = try traceStore()
        let first = (0..<AnnounceDeliveryTraceStore.maxNotes).map { "t-\($0)" }
        try fillTrace(store, ids: first)
        try fillTrace(store, ids: ["t-new-1", "t-new-2"], retire: false)
        XCTAssertNoThrow(try store.flushForTesting(), "capacity must not be reported while the archive works")
        XCTAssertNotNil(try store.snapshotForTesting(id: "t-new-1"))
        XCTAssertNotNil(try store.snapshotForTesting(id: "t-new-2"))
        let live = try FileManager.default.contentsOfDirectory(atPath: dir.path).filter { $0.hasSuffix(".json") }
        XCTAssertLessThanOrEqual(live.count, AnnounceDeliveryTraceStore.maxNotes)
        let archived = try entries("trace")
        XCTAssertFalse(archived.isEmpty)
        let archivedIDs = Set(archived.compactMap { ($0["record"] as? [String: Any])?["id"] as? String })
        XCTAssertTrue(archivedIDs.contains("t-0"), "the oldest completed note rotates first")
        XCTAssertEqual(archivedIDs.intersection(Set(live.map { String($0.dropLast(5)) })), [])
        XCTAssertEqual(archivedIDs.union(Set(live.map { String($0.dropLast(5)) })).count,
                       AnnounceDeliveryTraceStore.maxNotes + 2, "no trace is lost")
        for e in archived { XCTAssertEqual(e["reason"] as? String, "rotated") }
    }

    func testTraceKeepsActiveNotesLive() throws {
        let (store, dir) = try traceStore()
        try fillTrace(store, ids: (0..<AnnounceDeliveryTraceStore.maxNotes).map { "a-\($0)" }, retire: false)
        try fillTrace(store, ids: ["a-extra"], retire: false)
        let live = try FileManager.default.contentsOfDirectory(atPath: dir.path).filter { $0.hasSuffix(".json") }
        XCTAssertEqual(live.count, AnnounceDeliveryTraceStore.maxNotes, "active observations are never archived")
        XCTAssertEqual(try entries("trace").count, 0)
    }

    func testTraceCapacityReportedOnlyWhenArchiveFails() throws {
        try blockArchive()
        let (store, dir) = try traceStore()
        try fillTrace(store, ids: (0..<AnnounceDeliveryTraceStore.maxNotes).map { "f-\($0)" })
        try fillTrace(store, ids: ["f-extra"], retire: false)
        XCTAssertThrowsError(try store.flushForTesting()) {
            XCTAssertEqual($0 as? AnnounceDeliveryTraceStore.Refusal, .noteCapacity)
        }
        let live = try FileManager.default.contentsOfDirectory(atPath: dir.path).filter { $0.hasSuffix(".json") }
        XCTAssertEqual(live.count, AnnounceDeliveryTraceStore.maxNotes, "records stay live when archiving fails")
        XCTAssertTrue(logged.all.contains { $0.contains("archive trace record") && $0.contains("kept in live store") })
    }

    // MARK: modes and Go envelope

    func testArchiveDirectoryAndFileModes() throws {
        try AnnounceArchive.append(kind: .receipts, id: "m-1", reason: .pruned, record: receipt("m-1"), directory: archiveDir)
        XCTAssertEqual(mode(archiveDir), 0o700)
        let files = try FileManager.default.contentsOfDirectory(atPath: archiveDir.path)
        XCTAssertEqual(files.count, 1)
        XCTAssertTrue(files[0].hasPrefix("receipts-") && files[0].hasSuffix(".jsonl"))
        XCTAssertEqual(mode(archiveDir.appendingPathComponent(files[0])), 0o600)
    }

    func testArchiveLineMatchesSharedGoldenWithGoReader() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        let golden = try String(contentsOf: url.appendingPathComponent("contract/announce-archive-golden.jsonl"),
                                encoding: .utf8)
        let at = Date(timeIntervalSince1970: 1_793_491_200.5) // 2026-11-01T00:00:00.5Z
        try AnnounceArchive.append(kind: .receipts, id: "golden-1", reason: .pruned,
                                   record: receipt("golden-1"), directory: archiveDir, now: at)
        let written = try String(contentsOf: AnnounceArchive.path(kind: .receipts, at: at, directory: archiveDir), encoding: .utf8)
        XCTAssertEqual(written, golden, "Swift archive line drifted from the Go-read golden line")
    }

    func testRealStoreLayoutDerivesSupportArchive() {
        let support = URL(fileURLWithPath: "/x/support", isDirectory: true)
        for live in ["announce_named", "announce_receipts", "announce_delivery"] {
            XCTAssertEqual(AnnounceArchive.directory(forLive: support.appendingPathComponent(live)).path,
                           "/x/support/announce-archive")
        }
    }

    func testArchiveVocabularyMatchesSharedContract() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        let fixture = try XCTUnwrap(JSONSerialization.jsonObject(
            with: Data(contentsOf: url.appendingPathComponent("contract/vocab.json"))) as? [String: Any])
        let kinds = try XCTUnwrap(fixture["announce_archive_kinds"] as? [String])
        let reasons = try XCTUnwrap(fixture["announce_archive_reasons"] as? [String])
        XCTAssertTrue(Set(AnnounceArchive.Kind.allCases.map(\.rawValue)).isSubset(of: Set(kinds)))
        XCTAssertEqual(Set(AnnounceArchive.Reason.allCases.map(\.rawValue)), Set(reasons))
    }
}

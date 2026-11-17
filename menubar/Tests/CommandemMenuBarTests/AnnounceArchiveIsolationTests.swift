import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

// Guard: a store built on a temp directory archives inside that temp tree and
// never reaches the real support directory. The product has no test sniffing;
// isolation comes from each store deriving its archive from its own root.
final class AnnounceArchiveIsolationTests: XCTestCase {
    private var root: URL!
    private var sentinel: URL!

    override func setUp() {
        super.setUp()
        func temp(_ prefix: String) -> URL {
            var template = Array("/private/var/tmp/\(prefix)-XXXXXX".utf8CString)
            let path = template.withUnsafeMutableBufferPointer { b -> String in
                mkdtemp(b.baseAddress!); return String(cString: b.baseAddress!)
            }
            return URL(fileURLWithPath: path, isDirectory: true)
        }
        root = temp("cm-iso"); sentinel = temp("cm-iso-sentinel")
    }
    override func tearDown() {
        try? FileManager.default.removeItem(at: root)
        try? FileManager.default.removeItem(at: sentinel)
        super.tearDown()
    }

    // Resolved the way the product does; read-only observation.
    private var realArchive: URL {
        CommandemSupportDir.resolved.appendingPathComponent("announce-archive", isDirectory: true)
    }
    private func fingerprint(_ url: URL) -> String {
        guard let names = try? FileManager.default.contentsOfDirectory(atPath: url.path) else { return "absent" }
        return names.sorted().map { n -> String in
            let a = try? FileManager.default.attributesOfItem(atPath: url.appendingPathComponent(n).path)
            return "\(n):\(a?[.size] ?? 0):\(a?[.modificationDate] ?? "")"
        }.joined(separator: "|")
    }
    private func lineCount(_ dir: URL, prefix: String) -> Int {
        let names = (try? FileManager.default.contentsOfDirectory(atPath: dir.path)) ?? []
        return names.filter { $0.hasPrefix(prefix + "-") && $0.hasSuffix(".jsonl") }.reduce(0) { total, n in
            let text = (try? String(contentsOf: dir.appendingPathComponent(n), encoding: .utf8)) ?? ""
            return total + text.split(separator: "\n").count
        }
    }

    func testAllThreeStoresArchiveInsideTheirOwnRootAndNeverTheRealSupportDir() throws {
        let realBefore = fingerprint(realArchive)
        let tempArchive = root.appendingPathComponent("announce-archive", isDirectory: true)

        // Named store past its history cap.
        let named = root.appendingPathComponent("announce_named", isDirectory: true)
        try FileManager.default.createDirectory(at: named, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let now = Date()
        for i in 0..<(NamedAnnounceStore.maxHistory + 2) {
            let created = now.addingTimeInterval(-7200)
            let r = NamedAnnounceRecord(
                schema_version: 1, id: "n-\(i)", name: "fixture", project: "Fixture",
                preference_key: "Fixture", message: nil, from: nil, from_project: nil, options: nil,
                created_at: NamedAnnounceRecord.stamp(created),
                expires_at: NamedAnnounceRecord.stamp(created.addingTimeInterval(7 * 24 * 3600)),
                outcome: .delivered,
                resolved_at: NamedAnnounceRecord.stamp(now.addingTimeInterval(-3500 + Double(i))),
                recipient_address: "codex@11111111-1111-4111-8111-111111111111")
            let url = named.appendingPathComponent(r.id + ".json")
            try JSONEncoder().encode(r).write(to: url); chmod(url.path, 0o600)
        }
        try NamedAnnounceStore.pruneHistory(directory: named)

        // Receipt store past its cap.
        let receipts = root.appendingPathComponent("announce_receipts", isDirectory: true)
        for i in 0..<(AnnounceReceiptStore.maxReceipts + 2) {
            try AnnounceReceiptStore.write(AnnounceOutcomeReceipt(
                schema_version: 1, id: "r-\(i)", project: "Fixture", outcome: .skipped,
                staged_at: "2026-11-01T00:00:00.000Z", resolved_at: "2026-11-01T00:00:01.000Z",
                to: nil, from: nil, draft_requested: false, matching_lanes: 0,
                reason: .noMatchingLiveLane), directory: receipts)
        }

        // Trace store past its cap.
        final class Clock: @unchecked Sendable {
            private let l = NSLock(); private var t = 1_800_000_000.0
            func next() -> Date { l.lock(); defer { l.unlock() }; t += 1; return Date(timeIntervalSince1970: t) }
        }
        let clock = Clock()
        let store = AnnounceDeliveryTraceStore(
            directory: root.appendingPathComponent("announce_delivery", isDirectory: true),
            now: { clock.next() })
        let lane = "codex@11111111-1111-4111-8111-111111111111"
        for id in (0..<(AnnounceDeliveryTraceStore.maxNotes + 2)).map({ "t-\($0)" }) {
            let o = try XCTUnwrap(AnnounceDeliveryObservation(id: id, lane: lane, store: store))
            o.record(.retired, reason: .confirmationDeadline)
            _ = try? store.flushForTesting()
        }

        // (a) every archive line is inside the temp tree.
        XCTAssertEqual(lineCount(tempArchive, prefix: "named"), 2)
        XCTAssertEqual(lineCount(tempArchive, prefix: "receipts"), 2)
        XCTAssertGreaterThan(lineCount(tempArchive, prefix: "trace"), 0)
        XCTAssertEqual(fingerprint(sentinel), "", "an unrelated directory must stay empty")
        // (b) the real support directory's archive is untouched.
        XCTAssertEqual(fingerprint(realArchive), realBefore, realArchive.path)
    }
}

import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

// Mechanism (2026-11-12 live sample): AnnounceWatch.tick -> pruneHistory ->
// sort(by:) built new ISO8601DateFormatters inside the comparator, ~83% of the
// busy samples of a process burning a core. These pin the algorithm result and
// the formatter budget.
final class NamedAnnounceHistoryPruneTests: XCTestCase {
    private func record(_ id: String, resolved: String?, now: Date) -> NamedAnnounceRecord {
        let created = now.addingTimeInterval(-3600)
        return NamedAnnounceRecord(
            schema_version: 1, id: id, name: "fixture", project: "Fixture",
            preference_key: "Fixture", message: nil, from: nil, from_project: nil, options: nil,
            created_at: NamedAnnounceRecord.stamp(created),
            expires_at: NamedAnnounceRecord.stamp(created.addingTimeInterval(7 * 24 * 60 * 60)),
            outcome: .delivered, resolved_at: resolved,
            recipient_address: "codex@11111111-1111-4111-8111-111111111111")
    }

    // The previous algorithm, verbatim, as the oracle.
    private func legacyOrder(_ records: [NamedAnnounceRecord]) -> [NamedAnnounceRecord] {
        records.sorted {
            func parse(_ v: String) -> Date? {
                let f = ISO8601DateFormatter()
                f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
                return f.date(from: v) ?? ISO8601DateFormatter().date(from: v)
            }
            let left = $0.resolved_at.flatMap(parse) ?? .distantPast
            let right = $1.resolved_at.flatMap(parse) ?? .distantPast
            return left == right ? $0.id > $1.id : left > right
        }
    }

    func testHistoryOrderMatchesLegacyAlgorithmIncludingTiesAndMalformedDates() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        func stamp(_ s: Double) -> String { NamedAnnounceRecord.stamp(now.addingTimeInterval(s)) }
        var records: [NamedAnnounceRecord] = []
        for i in 0..<60 {
            records.append(record("r-\(i)", resolved: stamp(Double(i % 7)), now: now)) // many equal dates
        }
        records.append(record("whole-second", resolved: "2027-01-15T08:00:00Z", now: now)) // no fractional part
        records.append(record("bad-a", resolved: "not a date", now: now))
        records.append(record("bad-b", resolved: "", now: now))
        records.append(record("nil-a", resolved: nil, now: now))
        records.append(record("nil-b", resolved: nil, now: now))
        XCTAssertEqual(NamedAnnounceStore.historyOrder(records).map(\.id), legacyOrder(records).map(\.id))
        XCTAssertEqual(NamedAnnounceStore.historyOrder(records.reversed()).map(\.id),
                       legacyOrder(records.reversed()).map(\.id))
    }

    private func stagedDirectory(count: Int, now: Date) throws -> URL {
        var template = Array("/private/var/tmp/cm-prune-XXXXXX".utf8CString)
        let path = try XCTUnwrap(template.withUnsafeMutableBufferPointer { b -> String? in
            guard let base = b.baseAddress, mkdtemp(base) != nil else { return nil }
            return String(cString: base)
        })
        let root = URL(fileURLWithPath: path, isDirectory: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        let dir = root.appendingPathComponent("announce_named", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        let encoder = JSONEncoder()
        for i in 0..<count {
            let r = record("history-\(i)", resolved: NamedAnnounceRecord.stamp(now.addingTimeInterval(-3500 + Double(i))), now: now)
            XCTAssertTrue(r.valid())
            try encoder.encode(r).write(to: dir.appendingPathComponent(r.id + ".json"), options: [])
            chmod(dir.appendingPathComponent(r.id + ".json").path, 0o600)
        }
        return dir
    }

    func testPruneAtCapDoesNotBuildAFormatterPerComparison() throws {
        let now = Date()
        let dir = try stagedDirectory(count: NamedAnnounceStore.maxHistory + 1, now: now)
        defer { try? FileManager.default.removeItem(at: dir) }
        let before = NamedAnnounceRecord.formatterCreations
        let start = Date()
        try NamedAnnounceStore.pruneHistory(directory: dir)
        let elapsed = Date().timeIntervalSince(start)
        let created = NamedAnnounceRecord.formatterCreations - before
        let names = try FileManager.default.contentsOfDirectory(atPath: dir.path).filter { $0.hasSuffix(".json") }
        XCTAssertEqual(names.count, NamedAnnounceStore.maxHistory)
        XCTAssertFalse(names.contains("history-0.json"))
        // Old code: thousands (>= 2 per comparison plus 4+ per record validation).
        XCTAssertLessThanOrEqual(created, 8, "formatters constructed during one prune")
        XCTAssertLessThan(elapsed, 2.0)
    }

    func testUnchangedDirectorySkipsTheScan() throws {
        let now = Date()
        let dir = try stagedDirectory(count: 40, now: now)
        defer { try? FileManager.default.removeItem(at: dir) }
        try NamedAnnounceStore.pruneHistory(directory: dir)
        let scans = NamedAnnounceStore.pruneScanCount
        try NamedAnnounceStore.pruneHistory(directory: dir)
        XCTAssertEqual(NamedAnnounceStore.pruneScanCount, scans, "unchanged directory must not be rescanned")
        // A change (a new file) must trigger a scan again.
        let r = record("history-new", resolved: NamedAnnounceRecord.stamp(now), now: now)
        let url = dir.appendingPathComponent(r.id + ".json")
        try JSONEncoder().encode(r).write(to: url)
        chmod(url.path, 0o600)
        try NamedAnnounceStore.pruneHistory(directory: dir)
        XCTAssertEqual(NamedAnnounceStore.pruneScanCount, scans + 1)
    }
}

import Foundation
import XCTest
@testable import CommandemMenuBar

final class SeededSimulationMailboxTimestampTests: XCTestCase {
    func testGoNanoTimestampsRemainAValidSevenDayMailboxRecord() throws {
        // Actual Go producer fractions from one passing and two failed app
        // probes. Identity/body are synthetic constants; only time is varied.
        let pairs = [
            ("2026-11-12T12:04:45.81477Z", "2026-11-19T12:04:45.81477Z"),
            ("2026-11-12T11:56:17.660789Z", "2026-11-19T11:56:17.660789Z"),
            ("2026-11-12T12:11:13.063269Z", "2026-11-19T12:11:13.063269Z"),
            ("2026-11-12T12:20:16.064738Z", "2026-11-19T12:20:16.064738Z")
        ]
        for (created, expires) in pairs {
            let data = try JSONSerialization.data(withJSONObject: [
                "schema_version": 1, "id": "fixture.123", "name": "harbor-build", "project": "Harbor Desk",
                "preference_key": "Harbor Desk\u{1}tab:1", "message": "Fictional note",
                "from": "claude@11111111-2222-3333-4444-555555555555",
                "from_name": "harbor-desk-claude", "from_project": "Harbor Desk",
                "created_at": created, "expires_at": expires, "outcome": "stored"
            ])
            var record = try JSONDecoder().decode(NamedAnnounceRecord.self, from: data)
            let delta = try XCTUnwrap(record.expiryDate).timeIntervalSince(try XCTUnwrap(record.createdDate))
            print("MAILBOX_TIMESTAMP_CONTROL created=\(created) interval=\(String(format: "%.12f", delta)) valid=\(record.valid())")
            XCTAssertTrue(record.valid(), "Go producer's exact seven-day record must validate")
            let directory = URL(fileURLWithPath: "/Users/Shared")
                .appendingPathComponent("harbor-mailbox-control-" + UUID().uuidString)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
            defer { try? FileManager.default.removeItem(at: directory) }
            let path = directory.appendingPathComponent("fixture.123.json")
            try data.write(to: path)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
            XCTAssertEqual(try NamedAnnounceStore.pending(directory: directory).map(\.id), [record.id])
            record = NamedAnnounceRecord(schema_version: 1, id: record.id, name: record.name,
                project: record.project, preference_key: record.preference_key, message: record.message,
                from: record.from, from_project: nil, options: nil, created_at: created,
                expires_at: "2026-11-18T12:11:13.063269Z", outcome: .stored, resolved_at: nil, recipient_address: nil)
            XCTAssertFalse(record.valid(), "A wrong lifetime remains refused")
        }
    }
}

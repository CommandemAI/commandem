import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

// Baseline has no dependency on the proposed telemetry implementation.
// Run this same method in TWO fresh processes with trace=1 and trace=0;
// classify captured stdout/stderr externally, without swapping global stderr.
final class NativeMailboxLockBaselineTests: XCTestCase {
    func testPruneHistoryUsesProductionLockAndPreservesPendingPayload() throws {
        let trace = ProcessInfo.processInfo.environment["COMMANDEM_TRACE_MAILBOX_LOCKS"]
        if trace == nil { throw XCTSkip("NATIVE_BASELINE_INSTRUMENT_INVALID missing explicit trace arm") }
        guard trace == "1" || trace == "0" else {
            return XCTFail("NATIVE_BASELINE_INSTRUMENT_INVALID missing explicit trace arm")
        }
        var template = Array("/private/var/tmp/cm-native-lock-baseline-XXXXXX".utf8CString)
        let createdPath = template.withUnsafeMutableBufferPointer { buffer -> String? in
            guard let base = buffer.baseAddress, mkdtemp(base) != nil else { return nil }
            return String(cString: base)
        }
        let path = try XCTUnwrap(createdPath, "NATIVE_BASELINE_INSTRUMENT_INVALID private mkdir")
        let root = URL(fileURLWithPath: path, isDirectory: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let directory = root.appendingPathComponent("announce_named", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        guard let resolved = realpath(directory.path, nil) else {
            return XCTFail("NATIVE_BASELINE_INSTRUMENT_INVALID physical path")
        }
        defer { free(resolved) }
        XCTAssertEqual(String(cString: resolved), directory.path,
                       "NATIVE_BASELINE_INSTRUMENT_INVALID fixture alias")
        var metadata = stat()
        XCTAssertEqual(lstat(directory.path, &metadata), 0)
        XCTAssertEqual(metadata.st_mode & mode_t(S_IFMT), mode_t(S_IFDIR))
        XCTAssertEqual(metadata.st_mode & mode_t(0o7777), mode_t(0o700))
        XCTAssertEqual(metadata.st_uid, geteuid())

        let now = Date()
        let recipient = "codex@11111111-1111-4111-8111-111111111111"
        func record(_ id: String, terminal: Bool, resolved: Date? = nil) -> NamedAnnounceRecord {
            let created = now.addingTimeInterval(-3600)
            return NamedAnnounceRecord(
                schema_version: 1, id: id, name: "fixture", project: "Fixture",
                preference_key: "Fixture", message: terminal ? nil : "synthetic private pending payload",
                from: nil, from_project: nil, options: nil,
                created_at: NamedAnnounceRecord.stamp(created),
                expires_at: NamedAnnounceRecord.stamp(created.addingTimeInterval(7 * 24 * 60 * 60)),
                outcome: terminal ? .delivered : .stored,
                resolved_at: resolved.map(NamedAnnounceRecord.stamp),
                recipient_address: terminal ? recipient : nil)
        }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        func stage(_ record: NamedAnnounceRecord) throws -> Data {
            guard record.valid() else {
                throw NSError(domain: "NativeMailboxBaselineFixtureInvalid", code: 1)
            }
            let data = try encoder.encode(record)
            let file = Darwin.open(directory.appendingPathComponent(record.id + ".json").path,
                                   O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
            guard file >= 0 else { throw NSError(domain: "NativeMailboxBaselineFixtureOpen", code: 1) }
            defer { Darwin.close(file) }
            try data.withUnsafeBytes { bytes in
                var offset = 0
                while offset < bytes.count {
                    let count = Darwin.write(file, bytes.baseAddress!.advanced(by: offset), bytes.count - offset)
                    if count < 0 && errno == EINTR { continue }
                    guard count > 0 else { throw NSError(domain: "NativeMailboxBaselineFixtureWrite", code: 1) }
                    offset += count
                }
            }
            return data
        }
        let pending = record("pending-private", terminal: false)
        let pendingBytes = try stage(pending)
        for index in 0...NamedAnnounceStore.maxHistory {
            _ = try stage(record("history-\(index)", terminal: true,
                                 resolved: now.addingTimeInterval(-3500 + Double(index))))
        }

        // Existing production API, unchanged in the baseline. No injected
        // recorder, future type or test-only replacement lock is referenced.
        try NamedAnnounceStore.pruneHistory(directory: directory)

        let names = try FileManager.default.contentsOfDirectory(atPath: directory.path)
        XCTAssertEqual(names.filter { $0.hasPrefix("history-") }.count, NamedAnnounceStore.maxHistory)
        XCTAssertFalse(names.contains("history-0.json"), "oldest terminal must be pruned")
        XCTAssertTrue(names.contains("history-\(NamedAnnounceStore.maxHistory).json"))
        XCTAssertEqual(try Data(contentsOf: directory.appendingPathComponent("pending-private.json")), pendingBytes)
        XCTAssertEqual(try NamedAnnounceStore.pending(directory: directory, now: now), [pending])
        var lockMetadata = stat()
        XCTAssertEqual(lstat(directory.appendingPathComponent(".mailbox.lck").path, &lockMetadata), 0)
        XCTAssertEqual(lockMetadata.st_mode & mode_t(S_IFMT), mode_t(S_IFREG))
        XCTAssertEqual(lockMetadata.st_uid, geteuid())
        XCTAssertEqual(lockMetadata.st_nlink, 1)
        XCTAssertEqual(lockMetadata.st_size, 0)
        print("MAILBOX_NATIVE_BASELINE storage=healthy terminal=512 pending=1")
    }
}

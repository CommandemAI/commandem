import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

// Evidence (hang samples): the 3 s announce tick re-read every named-announce
// file each time. The drain now keys the directory read on the directory
// signature, with a 60 s fallback so a missed change cannot strand a record.
final class NamedAnnounceRescanTests: XCTestCase {
    private let instant = Date(timeIntervalSince1970: 1_700_000_000)
    private let address = "codex@11111111-1111-4111-8111-111111111111"
    private let key = "Fixture\u{1}tab:alpha"

    private actor Sink {
        private(set) var ids: [String] = []
        func add(_ id: String) { ids.append(id) }
    }

    private func directory() throws -> URL {
        var template = Array("/private/var/tmp/cm-rescan-XXXXXX".utf8CString)
        let path = try XCTUnwrap(template.withUnsafeMutableBufferPointer { b -> String? in
            guard let base = b.baseAddress, mkdtemp(base) != nil else { return nil }
            return String(cString: base)
        })
        let url = URL(fileURLWithPath: path, isDirectory: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        return url
    }

    private func stage(_ id: String, in dir: URL) throws {
        let record = NamedAnnounceRecord(
            schema_version: 1, id: id, name: "finisher", project: "Fixture", preference_key: key,
            message: "Continue.", from: nil, from_project: nil, options: nil,
            created_at: NamedAnnounceRecord.stamp(instant.addingTimeInterval(-60)),
            expires_at: NamedAnnounceRecord.stamp(instant.addingTimeInterval(-60 + 7 * 24 * 3600)),
            outcome: .stored, resolved_at: nil, recipient_address: nil)
        XCTAssertTrue(FileManager.default.createFile(
            atPath: dir.appendingPathComponent(id + ".json").path,
            contents: try JSONEncoder().encode(record), attributes: [.posixPermissions: 0o600]))
    }

    private func tick(_ worker: NamedAnnounceDrain, _ dir: URL, at now: Date, lane: Bool, sink: Sink) async {
        let live = NamedAnnounceWatch.LiveLane(project: "Fixture", preferenceKey: key, address: address)
        await worker.drain(directory: dir, now: { now }, select: { _ in lane ? live : nil },
                           dispatch: { record, _, acknowledge in
            await sink.add(record.id)
            await acknowledge(true)
        })
    }

    func testUnchangedDirectoryIsNotRescannedAcrossTicks() async throws {
        let dir = try directory()
        try stage("waiting", in: dir)
        let worker = NamedAnnounceDrain(), sink = Sink()
        await tick(worker, dir, at: instant, lane: false, sink: sink)
        let before = NamedAnnounceStore.pendingScanCount
        for i in 1...19 { await tick(worker, dir, at: instant.addingTimeInterval(Double(i) * 3), lane: false, sink: sink) }
        XCTAssertLessThanOrEqual(NamedAnnounceStore.pendingScanCount - before, 1,
                                 "19 idle ticks (57 s) must not re-read the directory")
    }

    func testRecordKeepsBeingRetriedWhileUnchangedAndDeliversWhenLaneAppears() async throws {
        let dir = try directory()
        try stage("waiting", in: dir)
        let worker = NamedAnnounceDrain(), sink = Sink()
        await tick(worker, dir, at: instant, lane: false, sink: sink)
        await tick(worker, dir, at: instant.addingTimeInterval(3), lane: true, sink: sink)
        let ids = await sink.ids
        XCTAssertEqual(ids, ["waiting"])
    }

    func testNewRecordIsNoticedOnNextTick() async throws {
        let dir = try directory()
        let worker = NamedAnnounceDrain(), sink = Sink()
        await tick(worker, dir, at: instant, lane: true, sink: sink)
        try stage("fresh", in: dir)
        await tick(worker, dir, at: instant.addingTimeInterval(3), lane: true, sink: sink)
        let ids = await sink.ids
        XCTAssertEqual(ids, ["fresh"])
    }

    func testFallbackRescanFindsRecordWhenChangeSignalIsSuppressed() async throws {
        let dir = try directory()
        let worker = NamedAnnounceDrain(), sink = Sink()
        await tick(worker, dir, at: instant, lane: true, sink: sink)
        var info = stat()
        XCTAssertEqual(stat(dir.path, &info), 0)
        let times = [info.st_atimespec, info.st_mtimespec]
        try stage("silent", in: dir)
        // Restore the directory mtime: the change signal is suppressed.
        XCTAssertEqual(utimensat(AT_FDCWD, dir.path, times, 0), 0)
        await tick(worker, dir, at: instant.addingTimeInterval(3), lane: true, sink: sink)
        var ids = await sink.ids
        XCTAssertEqual(ids, [], "suppressed signal: not seen before the fallback interval")
        await tick(worker, dir, at: instant.addingTimeInterval(NamedAnnounceDrain.fallbackScanInterval + 1),
                   lane: true, sink: sink)
        ids = await sink.ids
        XCTAssertEqual(ids, ["silent"])
    }
}

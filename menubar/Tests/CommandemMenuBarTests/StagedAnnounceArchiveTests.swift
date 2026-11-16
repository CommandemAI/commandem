import Foundation
import XCTest
@testable import CommandemMenuBar

/// Existing tick entry, real draft routing and private sibling stores. No provider is launched.
@MainActor
final class StagedAnnounceArchiveTests: XCTestCase {
    private final class LockedLines: @unchecked Sendable {
        private let lock = NSLock()
        private var lines: [String] = []
        func append(_ line: String) { lock.lock(); lines.append(line); lock.unlock() }
        var all: [String] { lock.lock(); defer { lock.unlock() }; return lines }
    }

    private final class Fixture {
        let root: URL
        let id = "staged-" + UUID().uuidString
        let project = "archive-route-" + UUID().uuidString
        let message = "Synthetic note retained verbatim."
        let logged = LockedLines()
        var events: [String] = []
        init(root: URL) { self.root = root }
        var stageDirectory: URL { root.appendingPathComponent("announce", isDirectory: true) }
        var receipts: URL { root.appendingPathComponent("receipts", isDirectory: true) }
        var archive: URL { root.appendingPathComponent("announce-archive", isDirectory: true) }
        var stage: URL { stageDirectory.appendingPathComponent(id + ".json") }
        func stagedBytes() throws -> Data {
            try JSONSerialization.data(withJSONObject: [
                "id": id, "project": project, "message": message, "draft": true,
                "retained_extra": ["source": "original-json"], "options": ["Synthetic reply"]
            ], options: [.sortedKeys])
        }
        func writeStage() throws -> Data {
            let bytes = try stagedBytes()
            try bytes.write(to: stage)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: stage.path)
            return bytes
        }
        func archived() throws -> [[String: Any]] {
            guard FileManager.default.fileExists(atPath: archive.path) else { return [] }
            let files = try FileManager.default.contentsOfDirectory(at: archive, includingPropertiesForKeys: nil)
            return try files.filter { $0.lastPathComponent.hasPrefix("staged-") && $0.pathExtension == "jsonl" }
                .sorted { $0.path < $1.path }.flatMap { file in
                    try String(contentsOf: file, encoding: .utf8).split(separator: "\n").map { line in
                        try XCTUnwrap(JSONSerialization.jsonObject(with: Data(line.utf8)) as? [String: Any])
                    }
                }
        }
    }

    private func withFixture(_ body: (Fixture, ChatRegistry) async throws -> Void) async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("staged-archive-" + UUID().uuidString, isDirectory: true)
        let f = Fixture(root: root)
        let fm = FileManager.default
        try fm.createDirectory(at: f.stageDirectory, withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o700])
        let oldStage = AnnounceWatch.dirOverride
        let oldReceipt = AnnounceReceiptStore.dirOverride
        let oldNamed = NamedAnnounceStore.dirOverride
        let oldOutbox = NotificationOutboxWatch.fileOverride
        let oldSink = AnnounceWatch.sink
        let oldFailureSink = AnnounceArchive.failureSink
        AnnounceWatch.dirOverride = f.stageDirectory
        AnnounceReceiptStore.dirOverride = f.receipts
        NamedAnnounceStore.dirOverride = root.appendingPathComponent("named", isDirectory: true)
        NotificationOutboxWatch.fileOverride = root.appendingPathComponent("empty-outbox.jsonl")
        AnnounceWatch.sink = { f.events.append($0) }
        let logged = f.logged
        AnnounceArchive.failureSink = { logged.append($0) }
        defer {
            AnnounceWatch.dirOverride = oldStage
            AnnounceReceiptStore.dirOverride = oldReceipt
            NamedAnnounceStore.dirOverride = oldNamed
            NotificationOutboxWatch.fileOverride = oldOutbox
            AnnounceWatch.sink = oldSink
            AnnounceArchive.failureSink = oldFailureSink
            try? fm.removeItem(at: root)
        }
        try await ChatRegistry.withIsolatedRegistryForTesting { registry in
            try await body(f, registry)
        }
    }

    private func assertArchived(_ f: Fixture, file: StaticString = #filePath, line: UInt = #line) throws {
        let entries = try f.archived()
        XCTAssertEqual(entries.count, 1, "the original staged note must survive routing", file: file, line: line)
        let entry = try XCTUnwrap(entries.first, file: file, line: line)
        XCTAssertEqual(entry["kind"] as? String, "staged", file: file, line: line)
        XCTAssertEqual(entry["reason"] as? String, "routed", file: file, line: line)
        let record = try XCTUnwrap(entry["record"] as? [String: Any], file: file, line: line)
        let expected = try XCTUnwrap(JSONSerialization.jsonObject(with: f.stagedBytes()) as? [String: Any])
        XCTAssertEqual(record as NSDictionary, expected as NSDictionary,
                       "archive the original JSON, including unknown fields", file: file, line: line)
        let attrs = try FileManager.default.attributesOfItem(atPath: f.archive.path)
        XCTAssertEqual((attrs[.posixPermissions] as? NSNumber)?.intValue, 0o700, file: file, line: line)
        for url in try FileManager.default.contentsOfDirectory(at: f.archive, includingPropertiesForKeys: nil) {
            let attrs = try FileManager.default.attributesOfItem(atPath: url.path)
            XCTAssertEqual((attrs[.posixPermissions] as? NSNumber)?.intValue, 0o600, file: file, line: line)
        }
    }

    func testRoutedNoteArchivesOriginalStageBeforeRemoval() async throws {
        try await withFixture { f, registry in
            _ = try f.writeStage()
            await AnnounceWatch.tick()
            XCTAssertEqual(f.events, ["drafted:\(f.project)"])
            XCTAssertEqual(registry.existingChat(for: f.project)?.pendingAnnounceNote?.message, f.message)
            XCTAssertTrue(AnnounceReceiptStore.hasValidReceipt(id: f.id))
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.stage.path))
            try assertArchived(f)
            await AnnounceWatch.tick()
            XCTAssertEqual(f.events, ["drafted:\(f.project)"], "no repeated routing")
            try assertArchived(f)
        }
    }

    func testExistingReceiptArchivesLeftoverStageWithoutRoutingAgain() async throws {
        try await withFixture { f, registry in
            let bytes = try f.writeStage()
            let source = try JSONDecoder().decode(AnnounceRecord.self, from: bytes)
            try AnnounceReceiptStore.write(AnnounceReceiptStore.receipt(for: source, resolution:
                AnnounceWatch.Resolution(outcome: .drafted, matchingLanes: 0, reason: .pendingNoteSaved)))
            await AnnounceWatch.tick()
            XCTAssertTrue(f.events.isEmpty)
            XCTAssertNil(registry.existingChat(for: f.project))
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.stage.path))
            try assertArchived(f)
        }
    }

    func testArchiveFailureKeepsStageAndReceiptSuppressesRetryUntilArchiveRecovers() async throws {
        try await withFixture { f, registry in
            let bytes = try f.writeStage()
            // A regular file blocks directory creation even for the current owner.
            let blocker = Data("owned fixture blocker".utf8)
            try blocker.write(to: f.archive)
            await AnnounceWatch.tick()
            XCTAssertEqual(f.events, ["drafted:\(f.project)"])
            XCTAssertEqual(registry.existingChat(for: f.project)?.pendingAnnounceNote?.message, f.message)
            XCTAssertTrue(AnnounceReceiptStore.hasValidReceipt(id: f.id))
            XCTAssertEqual(try? Data(contentsOf: f.stage), bytes, "failed append must keep the original stage")
            XCTAssertEqual(try Data(contentsOf: f.archive), blocker, "the blocker must not be repaired or deleted")
            XCTAssertTrue(f.logged.all.contains { $0.contains("archive staged record \"\(f.id)\" failed") })
            XCTAssertFalse(f.logged.all.contains { $0.contains(f.message) }, "failure diagnostics are content-free")
            await AnnounceWatch.tick()
            XCTAssertEqual(f.events, ["drafted:\(f.project)"], "the durable receipt suppresses the failed-archive retry")
            XCTAssertEqual(try? Data(contentsOf: f.stage), bytes, "the receipt path must also keep the stage on failure")
            try FileManager.default.removeItem(at: f.archive) // Only this fixture's known regular file.
            await AnnounceWatch.tick()
            XCTAssertEqual(f.events, ["drafted:\(f.project)"])
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.stage.path))
            try assertArchived(f)
        }
    }

    func testReceiptFailureStillRoutesOnceWhenArchiveSucceeds() async throws {
        try await withFixture { f, registry in
            _ = try f.writeStage()
            try Data("owned receipt blocker".utf8).write(to: f.receipts)
            await AnnounceWatch.tick()
            XCTAssertEqual(f.events, ["drafted:\(f.project)"])
            XCTAssertEqual(registry.existingChat(for: f.project)?.pendingAnnounceNote?.message, f.message)
            XCTAssertFalse(AnnounceReceiptStore.hasValidReceipt(id: f.id))
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.stage.path))
            try assertArchived(f)
            await AnnounceWatch.tick()
            XCTAssertEqual(f.events, ["drafted:\(f.project)"], "receipt failure alone still cannot cause a duplicate")
        }
    }
}

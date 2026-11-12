import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class LiveChatRelaunchPersistenceTests: XCTestCase {
    private func root() throws -> URL {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("relaunch-store-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        return root
    }
    private var tab: LiveChatRelaunchPlan.Observed {
        .init(project: "Harbor", namespace: "Harbor", agent: "codex", account: "default",
              sessionID: "owned-exact-session", live: true, midTurn: true, privacy: "standard")
    }
    func testPrivateFrameIsConsumedBeforeReuseAndUnsafeFilesRefuse() throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let dir = root.appendingPathComponent("journal")
        XCTAssertTrue(LiveChatRelaunchFile.write([tab], directory: dir))
        XCTAssertEqual(LiveChatRelaunchFile.take(directory: dir), [tab])
        XCTAssertEqual(LiveChatRelaunchFile.take(directory: dir), [])
        let canary = root.appendingPathComponent("canary")
        try Data("owned canary".utf8).write(to: canary)
        let file = dir.appendingPathComponent("previous-live.json")
        try FileManager.default.removeItem(at: file)
        try FileManager.default.createSymbolicLink(at: file, withDestinationURL: canary)
        XCTAssertNil(LiveChatRelaunchFile.take(directory: dir))
        XCTAssertFalse(LiveChatRelaunchFile.write([tab], directory: dir))
        XCTAssertEqual(try String(contentsOf: canary, encoding: .utf8), "owned canary")
        try FileManager.default.removeItem(at: file)
        XCTAssertEqual(Darwin.mkfifo(file.path, 0o600), 0)
        XCTAssertNil(LiveChatRelaunchFile.take(directory: dir), "nonregular input must refuse without waiting for a writer")
        try FileManager.default.removeItem(at: file)
        XCTAssertTrue(FileManager.default.createFile(atPath: file.path,
            contents: Data(repeating: 65, count: LiveChatRelaunchFile.byteLimit + 1), attributes: [.posixPermissions: 0o600]))
        XCTAssertNil(LiveChatRelaunchFile.take(directory: dir))
        let unsafe = root.appendingPathComponent("unsafe")
        try FileManager.default.createDirectory(at: unsafe, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o755])
        XCTAssertFalse(LiveChatRelaunchFile.write([tab], directory: unsafe))
        let alias = root.appendingPathComponent("alias")
        try FileManager.default.createSymbolicLink(at: alias, withDestinationURL: unsafe)
        XCTAssertNil(LiveChatRelaunchFile.take(directory: alias))
    }

    private actor Writer {
        var frames: [[LiveChatRelaunchPlan.Observed]] = []
        var gate: CheckedContinuation<Void, Never>?
        func write(_ frame: [LiveChatRelaunchPlan.Observed]) async -> Bool {
            frames.append(frame)
            if frames.count == 1 { await withCheckedContinuation { gate = $0 } }
            return true
        }
        func release() { gate?.resume(); gate = nil }
        var count: Int { frames.count }
    }
    func testOneWorkerCoalescesAndQuitBoundDoesNotInventCompletion() async throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let writer = Writer()
        let journal = LiveChatRelaunchJournal(directory: root, reader: { [] }, writer: { await writer.write($0) })
        journal.submit([tab])
        for _ in 0..<100 {
            if await writer.count == 1 { break }
            try await Task.sleep(for: .milliseconds(5))
        }
        let firstCount = await writer.count
        XCTAssertEqual(firstCount, 1)
        journal.submit([])
        journal.submit([tab, tab])
        let quit = expectation(description: "finite quit callback reports unknown filesystem completion")
        journal.finishForQuit { succeeded in XCTAssertFalse(succeeded); quit.fulfill() }
        await fulfillment(of: [quit], timeout: 3)
        let stillOne = await writer.count
        XCTAssertEqual(stillOne, 1, "an unresolved worker retains its single slot")
        await writer.release()
        for _ in 0..<100 {
            if journal.isIdleForTesting { break }
            try await Task.sleep(for: .milliseconds(5))
        }
        XCTAssertTrue(journal.isIdleForTesting)
        let frames = await writer.frames
        XCTAssertEqual(frames, [[tab], [tab, tab]], "only the newest pending frame is written")
        let firstTake = await journal.take(), secondTake = await journal.take()
        XCTAssertEqual(firstTake, [])
        XCTAssertEqual(secondTake, [])
    }
    func testContinuationMarkerFollowsSessionAcrossTabsAndProjects() throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let directory = root.appendingPathComponent("claims")
        XCTAssertTrue(LiveChatRelaunchFile.claimContinuation(tab, directory: directory))
        XCTAssertFalse(LiveChatRelaunchFile.claimContinuation(tab, directory: directory))
        let alias = LiveChatRelaunchPlan.Observed(project: "Harbor Alias", namespace: "Harbor Alias",
            agent: "codex", account: "default", sessionID: "owned-exact-session", live: true, midTurn: true, privacy: "standard")
        XCTAssertFalse(LiveChatRelaunchFile.claimContinuation(alias, directory: directory), "a different tab/project alias must not replay the same provider/account session")
        let next = LiveChatRelaunchPlan.Observed(project: "Harbor", namespace: "Harbor", agent: "codex",
            account: "default", sessionID: "different-owned-session", live: true, midTurn: true, privacy: "standard")
        XCTAssertTrue(LiveChatRelaunchFile.claimContinuation(next, directory: directory))
        let account = LiveChatRelaunchPlan.Observed(project: "Harbor", namespace: "Harbor", agent: "codex",
            account: "different-owned-account", sessionID: "owned-exact-session", live: true, midTurn: true, privacy: "standard")
        XCTAssertTrue(LiveChatRelaunchFile.claimContinuation(account, directory: directory))
    }

}

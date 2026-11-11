import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class OpenChatTabPresenceTests: XCTestCase {
    private func fixture() throws -> URL {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("open-tabs-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        return root
    }
    private var idle: OpenChatTabMount {
        .init(project: "Harbor", preferenceKey: "Harbor\u{1}tab:1", agent: "codex",
              chatStarted: false, ephemeral: false, fileTab: false)
    }
    func testOwnedIdleSnapshotIsPrivateAndRetiresWithoutAChildProcess() throws {
        let root = try fixture(), dir = root.appendingPathComponent("presence")
        let pid = getpid(), now = Date(timeIntervalSince1970: 1_800_000_000)
        XCTAssertTrue(OpenChatTabPresence.write([idle], directory: dir, pid: pid,
                                               birth: "owned fixture", token: "fixture", now: now))
        let file = dir.appendingPathComponent("\(pid).fixture.json")
        guard FileManager.default.fileExists(atPath: file.path) else {
            XCTFail("mounted idle status was not published"); return
        }
        let raw = try Data(contentsOf: file)
        let obj = try XCTUnwrap(JSONSerialization.jsonObject(with: raw) as? [String: Any])
        XCTAssertEqual(obj["owner_pid"] as? Int32, pid)
        let rows = try XCTUnwrap(obj["tabs"] as? [[String: Any]])
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(rows.first?["preference_key"] as? String, idle.preferenceKey)
        XCTAssertEqual(rows.first?["chat_started"] as? Bool, false)
        XCTAssertNil(rows.first?["pid"])
        for (url, mode) in [(dir, 0o700), (file, 0o600)] {
            let attrs = try FileManager.default.attributesOfItem(atPath: url.path)
            XCTAssertEqual((attrs[.posixPermissions] as? NSNumber)?.intValue, mode)
        }
        XCTAssertTrue(OpenChatTabPresence.write([], directory: dir, pid: pid,
                                               birth: "owned fixture", token: "fixture", now: now))
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
    }

    func testUnsafeDirectoryAndSymlinkAreRefusedWithoutTouchingTarget() throws {
        let root = try fixture(), dir = root.appendingPathComponent("presence")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o755])
        XCTAssertFalse(OpenChatTabPresence.write([idle], directory: dir, pid: getpid(),
                                                birth: "owned fixture", token: "fixture", now: Date()))
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: dir.path), [])
        let link = root.appendingPathComponent("link")
        try FileManager.default.createSymbolicLink(at: link, withDestinationURL: dir)
        XCTAssertFalse(OpenChatTabPresence.write([idle], directory: link, pid: getpid(),
                                                birth: "owned fixture", token: "fixture", now: Date()))
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: dir.path), [])
    }

    func testIneligibleRowsAndInvalidTokenCannotPublish() throws {
        let root = try fixture(), dir = root.appendingPathComponent("presence")
        for tab in [OpenChatTabMount(project: "Harbor", preferenceKey: "Harbor", agent: "codex",
                                    chatStarted: true, ephemeral: false, fileTab: false),
                    .init(project: "Harbor", preferenceKey: "Harbor", agent: "codex",
                          chatStarted: false, ephemeral: true, fileTab: false)] {
            XCTAssertFalse(OpenChatTabPresence.write([tab], directory: dir, pid: getpid(),
                                                    birth: "owned fixture", token: "fixture", now: Date()))
        }
        XCTAssertFalse(OpenChatTabPresence.write([idle], directory: dir, pid: getpid(),
                                                birth: "owned fixture", token: "../escape", now: Date()))
        XCTAssertFalse(FileManager.default.fileExists(atPath: dir.path))
    }

    func testExistingPublisherSymlinkIsNotFollowedOrRetired() throws {
        let root = try fixture(), dir = root.appendingPathComponent("presence")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        let target = root.appendingPathComponent("canary")
        let bytes = Data("untouched".utf8)
        try bytes.write(to: target)
        let file = dir.appendingPathComponent("\(getpid()).fixture.json")
        try FileManager.default.createSymbolicLink(at: file, withDestinationURL: target)
        for rows in [[idle], []] {
            XCTAssertFalse(OpenChatTabPresence.write(rows, directory: dir, pid: getpid(),
                birth: "owned fixture", token: "fixture", now: Date()))
        }
        XCTAssertEqual(try Data(contentsOf: target), bytes)
        XCTAssertEqual(try FileManager.default.destinationOfSymbolicLink(atPath: file.path), target.path)
    }

    func testStalledWriterKeepsOneSlotAndOnlyTheNewestPendingFrame() async {
        actor Gate {
            var calls: [[OpenChatTabMount]] = []
            var blocked: CheckedContinuation<Void, Never>?
            func write(_ rows: [OpenChatTabMount]) async -> Bool {
                calls.append(rows)
                if calls.count == 1 { await withCheckedContinuation { blocked = $0 } }
                return true
            }
            func count() -> Int { calls.count }
            func release() { blocked?.resume(); blocked = nil }
            func frames() -> [[OpenChatTabMount]] { calls }
        }
        let gate = Gate(), first = idle
        let writer = OpenChatTabPresence(writer: { await gate.write($0) })
        await writer.submit([first])
        for _ in 0..<100 {
            if await gate.count() == 1 { break }
            try? await Task.sleep(for: .milliseconds(10))
        }
        let started = await gate.count()
        XCTAssertEqual(started, 1)
        for _ in 0..<20 { await writer.submit([first, first]) }
        await writer.submit([])
        let stillOne = await gate.count()
        XCTAssertEqual(stillOne, 1, "an unresolved worker must retain its only slot")
        await gate.release()
        for _ in 0..<100 {
            if await gate.count() == 2 { break }
            try? await Task.sleep(for: .milliseconds(10))
        }
        let frames = await gate.frames()
        XCTAssertEqual(frames, [[first], []], "intermediate snapshots must be coalesced")
    }
}

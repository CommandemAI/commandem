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

    func testWriterPrunesOnlyOldSafePublishersWhoseProcessesAreAbsent() throws {
        let root = try fixture()
        let dir = root.appendingPathComponent("presence")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let old = now.addingTimeInterval(-120)
        let pid = getpid()
        let stalePIDs = (700_000..<700_105).map(Int32.init)

        func file(_ name: String) -> URL { dir.appendingPathComponent(name) }

        func plant(_ name: String, pid: Int32, observedAt: Date, modifiedAt: Date? = nil,
                   permissions: Int = 0o600, malformed: Bool = false) throws {
            let data: Data
            if malformed {
                data = Data("not a publisher".utf8)
            } else {
                data = try JSONSerialization.data(withJSONObject: [
                    "schema_version": 1, "owner_pid": pid, "owner_lstart": "fixture birth",
                    "observed_at": NamedAnnounceRecord.stamp(observedAt),
                    "tabs": [["project": "Harbor", "agent": "codex",
                              "preference_key": "Harbor", "chat_started": false]]
                ])
            }
            try data.write(to: file(name))
            try FileManager.default.setAttributes(
                [.posixPermissions: permissions, .modificationDate: modifiedAt ?? old], ofItemAtPath: file(name).path)
        }

        for deadPID in stalePIDs {
            try plant("\(deadPID).stale.json", pid: deadPID, observedAt: old)
        }
        let preserved = [
            "700200.live.json", "700201.fresh.json", "700202.modified.json", "700203.invalid.json",
            "700204.mismatched.json", "700205.unrelated.name.json", "700206.public.json",
            "700207.symlink.json", "700208.hardlink.json", "700209.fifo.json", "README",
            "\(pid).prior.json", "\(pid).fixture.json"
        ]
        try plant("700200.live.json", pid: 700_200, observedAt: old)
        try plant("700201.fresh.json", pid: 700_201, observedAt: now)
        try plant("700202.modified.json", pid: 700_202, observedAt: old, modifiedAt: now)
        try plant("700203.invalid.json", pid: 700_203, observedAt: old, malformed: true)
        try plant("700204.mismatched.json", pid: 123, observedAt: old)
        try plant("700205.unrelated.name.json", pid: 700_205, observedAt: old)
        try plant("700206.public.json", pid: 700_206, observedAt: old, permissions: 0o644)
        let outside = root.appendingPathComponent("outside.json")
        let canary = Data("untouched".utf8)
        try canary.write(to: outside)
        try FileManager.default.createSymbolicLink(at: file("700207.symlink.json"), withDestinationURL: outside)
        try plant("700208.hardlink.json", pid: 700_208, observedAt: old)
        let hardlink = root.appendingPathComponent("hardlink.json")
        try FileManager.default.linkItem(at: file("700208.hardlink.json"), to: hardlink)
        XCTAssertEqual(Darwin.mkfifo(file("700209.fifo.json").path, 0o600), 0)
        try canary.write(to: file("README"))
        try plant("\(pid).prior.json", pid: pid, observedAt: old)

        XCTAssertTrue(OpenChatTabPresence.write([idle], directory: dir, pid: pid, birth: "fixture birth",
                                                token: "fixture", now: now, isDefinitelyAbsent: { $0 != 700_200 }))
        let remaining = Set(try FileManager.default.contentsOfDirectory(atPath: dir.path))
        XCTAssertTrue(stalePIDs.allSatisfy { !remaining.contains("\($0).stale.json") })
        XCTAssertEqual(remaining, Set(preserved))
        XCTAssertEqual(try Data(contentsOf: outside), canary)
        XCTAssertEqual(try FileManager.default.destinationOfSymbolicLink(atPath: file("700207.symlink.json").path),
                       outside.path)
        XCTAssertEqual(try Data(contentsOf: hardlink), try Data(contentsOf: file("700208.hardlink.json")))
    }

    /// Convicted 2026-12-03: of 102 files in the real chat_open_tabs, 98 belonged to
    /// dead pids and 3 to pids since recycled by other processes (owner_lstart
    /// differs from the live process start). Only the live app's file was real.
    func testWriterPrunesPublishersWhosePidWasRecycledByAnotherProcess() throws {
        let root = try fixture()
        let dir = root.appendingPathComponent("presence")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let old = now.addingTimeInterval(-120)
        func plant(_ pid: Int32, lstart: String) throws {
            let data = try JSONSerialization.data(withJSONObject: [
                "schema_version": 1, "owner_pid": pid, "owner_lstart": lstart,
                "observed_at": NamedAnnounceRecord.stamp(old),
                "tabs": [["project": "Harbor", "agent": "codex", "preference_key": "Harbor", "chat_started": false]]
            ])
            let url = dir.appendingPathComponent("\(pid).t.json")
            try data.write(to: url)
            try FileManager.default.setAttributes([.posixPermissions: 0o600, .modificationDate: old], ofItemAtPath: url.path)
        }
        try plant(700_300, lstart: "Sat Nov 14 17:42:21 2026")   // recycled: the pid now runs something else
        try plant(700_301, lstart: "Tue Nov 17 10:31:11 2026")   // same process, still the publisher
        try plant(700_302, lstart: "Tue Nov 17 10:31:11 2026")   // birth unreadable: keep
        let births: [Int32: String] = [700_300: "Tue Nov 17 22:59:31 2026", 700_301: "Tue  Nov 17 10:31:11 2026"]
        XCTAssertTrue(OpenChatTabPresence.write([idle], directory: dir, pid: getpid(), birth: "fixture birth",
                                                token: "fixture", now: now,
                                                isDefinitelyAbsent: { _ in false },
                                                processBirth: { births[$0] }))
        let remaining = Set(try FileManager.default.contentsOfDirectory(atPath: dir.path))
        XCTAssertFalse(remaining.contains("700300.t.json"), "a recycled pid's file must be pruned")
        XCTAssertTrue(remaining.contains("700301.t.json"), "the live publisher (same birth, whitespace aside) stays")
        XCTAssertTrue(remaining.contains("700302.t.json"), "an unreadable birth never prunes")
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

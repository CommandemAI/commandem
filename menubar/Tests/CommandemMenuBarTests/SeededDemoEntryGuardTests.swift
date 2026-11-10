import AppKit
import Darwin
import SwiftTerm
import XCTest
@testable import CommandemMenuBar

#if DEBUG
@MainActor
final class SeededDemoEntryGuardTests: XCTestCase {
    private func root() throws -> URL {
        XCTAssertFalse(SeededDemoWorkspace.requested(), "Run in the ordinary private native test caller, not a demo App")
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("demo-entry-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        print("DEMO_ENTRY_OWNED_EVIDENCE " + root.path) // Retained, including failures.
        return root
    }
    private func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }
    private func executable(_ root: URL, _ name: String, resolver: Bool) throws -> URL {
        let file = root.appendingPathComponent(name)
        let exitTrap = "rc=$?; printf '%s\\n' \"$rc\" > " + quote(file.path + ".exit")
        let body = "#!/bin/sh\nset -eu\numask 077\ntrap " + quote(exitTrap) + " EXIT\n"
            + "printf '%s\\n' \"$$\" > " + quote(file.path + ".pid")
            + "\nprintf '%s\\n' \"$@\" > " + quote(file.path + ".argv")
            + (resolver ? "\nprintf '%s\\n' owned-fake-resolver-refusal >&2\nexit 1\n" : "\nexit 0\n")
        try body.write(to: file, atomically: false, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: file.path)
        return file
    }
    private func absent(_ pid: Int32) -> Bool {
        guard pid > 0 else { return false }
        errno = 0
        return Darwin.kill(pid, 0) == -1 && errno == ESRCH
    }
    private func until(_ predicate: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(5)
        repeat {
            if predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        } while Date() < deadline
        XCTFail("INSTRUMENT_INVALID: owned fake delivery/closure did not settle")
        throw NSError(domain: "DemoEntryFixture", code: 1)
    }

    func testDemoTerminalDoesNotSpawnWhileOrdinaryOwnedFakeDoes() async throws {
        let root = try root()
        let prior = SeededDemoWorkspace.forceActiveForTesting
        defer { SeededDemoWorkspace.forceActiveForTesting = prior }
        SeededDemoWorkspace.forceActiveForTesting = false
        XCTAssertFalse(SeededDemoWorkspace.active)
        XCTAssertFalse(isSnapshotting, "Snapshot suppression cannot substitute for the demo guard")
        let ordinary = TerminalRegistry.isolatedForTesting()
        let fake = try executable(root, "ordinary-terminal", resolver: false)
        let id = ordinary.newSession(for: "owned-ordinary", workingDir: root.path, executable: fake.path, arguments: [])
        let view = try XCTUnwrap(ordinary.view(project: "owned-ordinary", session: id))
        let process = try XCTUnwrap(view.process)
        let pid = process.shellPid
        XCTAssertGreaterThan(pid, 0, "healthy actual PTY must launch the owned fake")
        try await until { !process.running && self.absent(pid) }
        XCTAssertEqual(try String(contentsOfFile: fake.path + ".exit", encoding: .utf8).trimmingCharacters(in: .newlines), "0")
        // Do not call terminate()/shared close on a reaped PID. This isolated
        // registry drops known-closed views; SwiftTerm deinit does not signal.
        SeededDemoWorkspace.forceActiveForTesting = true
        let demo = TerminalRegistry.isolatedForTesting()
        let blocked = try executable(root, "demo-terminal", resolver: false)
        let disabled = demo.newSession(for: "owned-demo", workingDir: root.path, executable: blocked.path, arguments: [])
        let disabledView = try XCTUnwrap(demo.view(project: "owned-demo", session: disabled))
        XCTAssertEqual(disabledView.process.shellPid, 0, "demo entry must not call startProcess")
        XCTAssertFalse(disabledView.process.running)
        XCTAssertFalse(FileManager.default.fileExists(atPath: blocked.path + ".pid"))
        XCTAssertFalse(demo.isLive("owned-demo"), "disabled terminal must not advertise a live shell")
        let terminal = disabledView.getTerminal()
        let text = terminal.getText(start: Position(col: 0, row: 0), end: Position(col: terminal.cols - 1, row: terminal.rows - 1))
        XCTAssertTrue(text.contains("Demo workspace: terminal execution is disabled."))
        // On baseline RED only the finite owned fake may have launched. Wait
        // for its natural exit so failed assertions never leave a child live.
        let unexpected = disabledView.process.shellPid
        if unexpected > 0 { try await until { !disabledView.process.running && self.absent(unexpected) } }
    }

    func testDemoCloudRefusesBeforeResolverWhileOrdinaryOwnedResolverIsCalled() async throws {
        let root = try root()
        let prior = SeededDemoWorkspace.forceActiveForTesting
        let log = CloudDispatchLog.pathOverride
        defer { SeededDemoWorkspace.forceActiveForTesting = prior; CloudDispatchLog.pathOverride = log }
        CloudDispatchLog.pathOverride = root.appendingPathComponent("cloud.jsonl")
        SeededDemoWorkspace.forceActiveForTesting = false
        let fake = try executable(root, "ordinary-resolver", resolver: true)
        var ordinary: [CloudDispatchOutcome] = []
        CloudDispatcher.dispatch(project: "owned-ordinary", workingDir: root.path, task: "synthetic local control", commandemPath: fake.path) { ordinary.append($0) }
        try await until { ordinary.count == 1 }
        XCTAssertEqual(ordinary[0].status, "error")
        XCTAssertTrue(ordinary[0].error?.contains("owned-fake-resolver-refusal") == true)
        XCTAssertEqual(try String(contentsOfFile: fake.path + ".argv", encoding: .utf8).trimmingCharacters(in: .newlines), "__resolve-claude-bin")
        let pid = try XCTUnwrap(Int32(try String(contentsOfFile: fake.path + ".pid", encoding: .utf8).trimmingCharacters(in: .newlines)))
        try await until { self.absent(pid) }
        XCTAssertEqual(try String(contentsOfFile: fake.path + ".exit", encoding: .utf8).trimmingCharacters(in: .newlines), "1")
        SeededDemoWorkspace.forceActiveForTesting = true
        let blocked = try executable(root, "demo-resolver", resolver: true)
        var demo: [CloudDispatchOutcome] = []
        CloudDispatcher.dispatch(project: "owned-demo", workingDir: root.path, task: "synthetic refused request", commandemPath: blocked.path) { demo.append($0) }
        try await until { demo.count == 1 }
        XCTAssertEqual(demo[0].status, "error")
        XCTAssertEqual(demo[0].error, "Demo workspace: cloud dispatch is disabled.")
        XCTAssertFalse(FileManager.default.fileExists(atPath: blocked.path + ".pid"), "demo must refuse before resolver execution")
        XCTAssertEqual(CloudDispatchLog.read().map(\.project), ["owned-ordinary", "owned-demo"])
        if let raw = try? String(contentsOfFile: blocked.path + ".pid", encoding: .utf8), let unexpected = Int32(raw.trimmingCharacters(in: .newlines)) {
            try await until { self.absent(unexpected) }
        }
    }
}
#endif

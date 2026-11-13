import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Calls the real production launch functions. The three async action seams
/// must also be used by their owner Views; this fixture does not reimplement
/// dispatch or claim to drive a sheet, drag gesture, or button click.
/// Run this class serially: the deliberately poisoned inherited environment
/// is restored after each actual child has exited.
@MainActor
final class DispatchPrivacySiteTests: XCTestCase {
    private enum Site: CaseIterable {
        case enqueue, handoff, stalledWidget, board, home, gate, chatAction, chatOpen, chatRun, globalCapture
    }
    private enum FixtureError: Error { case receiptTimeout, childStillRunning, invalidReceipt, environmentNotDelivered }
    private let project = "synthetic-dispatch-origin"
    private let task = "synthetic task with spaces"

    private func shellQuote(_ value: String) -> String {
        "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'"
    }

    private func mission() -> CommandemRoadmapBoard.Mission {
        .init(project: project, workingDir: "/fixture/origin", missionID: "m-synthetic",
              index: 1, title: task, status: "now", note: nil, issue: nil,
              tasksDone: nil, tasksTotal: nil, due: nil)
    }

    private func contract() throws -> CommandemGate.Contract {
        try JSONDecoder().decode(CommandemGate.Contract.self, from: Data(#"""
        {"id":"m-synthetic","revision":"sha256:synthetic","title":"Synthetic gate",
         "mission_ref":"synthetic-dispatch-origin@m-synthetic","goal":"Fixture only",
         "claims":[],"protected_inputs":[],"failure_policy":"stop-honestly",
         "limitations":["Does not exercise a provider"],
         "provenance":{"source":"synthetic-fixture","reviewed":true}}
        """#.utf8))
    }

    private func exercise(_ site: Site, mode: PrivacyMode) async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-dispatch-site-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let executable = root.appendingPathComponent("fake-commandem")
        let receipt = root.appendingPathComponent("received")
        let partial = root.appendingPathComponent("received.partial")
        let script = """
        #!/bin/sh
        set -eu
        printf '%s\\n' "$$" "${COMMANDEM_PRIVACY_MODE+x}" "${COMMANDEM_PRIVACY_MODE-}" \\
          "${COMMANDEM_CHAT_INCOGNITO+x}" "${COMMANDEM_CHAT_INCOGNITO-}" \\
          "${COMMANDEM_DISPATCH_FIXTURE_SENTINEL-}" "$#" "$@" > \(shellQuote(partial.path))
        /bin/mv \(shellQuote(partial.path)) \(shellQuote(receipt.path))
        exit 0
        """
        try Data(script.utf8).write(to: executable)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)

        let poisoned = ["COMMANDEM_PRIVACY_MODE": "synthetic-poison",
                        "COMMANDEM_CHAT_INCOGNITO": "synthetic-poison",
                        "COMMANDEM_DISPATCH_FIXTURE_SENTINEL": UUID().uuidString]
        let previous = poisoned.keys.reduce(into: [String: String]()) { saved, key in
            if let value = getenv(key) { saved[key] = String(cString: value) }
        }
        for (key, value) in poisoned { setenv(key, value, 1) }
        defer {
            for key in poisoned.keys {
                if let value = previous[key] { setenv(key, value, 1) }
                else { unsetenv(key) }
            }
        }

        let observedEnvironment = ProcessInfo.processInfo.environment
        guard poisoned.allSatisfy({ observedEnvironment[$0.key] == $0.value }) else {
            XCTFail("INVALID_INSTRUMENT: inherited poison and sentinel must reach ProcessInfo before launch")
            throw FixtureError.environmentNotDelivered
        }

        let expected: [String]
        var result: CommandemExec.Result?
        switch site {
        case .chatAction:
            expected = ["enqueue", project, task]
            result = await CommandemDispatch.chatAction(commandemPath: executable.path,
                arguments: expected, privacyMode: mode)
        case .chatOpen:
            expected = ["open", project, "--agent", "codex"]
            CommandemDispatch.open(commandemPath: executable.path, project: project,
                agent: "codex", privacyMode: mode)
        case .chatRun:
            expected = ["run", project]
            CommandemDispatch.runJob(commandemPath: executable.path, project: project, privacyMode: mode)
        case .globalCapture:
            expected = ["enqueue", project, task]
            result = await CommandemExec.capture(commandemPath: executable.path, expected)
        case .enqueue:
            expected = ["enqueue", project, task]
            CommandemDispatch.enqueue(commandemPath: executable.path, project: project,
                                      task: task, privacyMode: mode)
        case .handoff:
            expected = ["handoff", "synthetic-destination", task, "--from", project]
            CommandemDispatch.handoff(commandemPath: executable.path, from: project,
                                      to: "synthetic-destination", task: task, privacyMode: mode)
        case .stalledWidget:
            let row = StalledWidgetRow(project: project, owned: true, idle: "1h", suggestion: "Nudge")
            expected = ["nudge", project, "--yes"]
            XCTAssertEqual(row.nudgeArguments, expected)
            CommandemDispatch.homeWidgetAction(commandemPath: executable.path,
                                               arguments: row.nudgeArguments, privacyMode: mode)
        case .board:
            expected = ["enqueue", project, task]
            result = await RoadmapBoardView.queueMission(commandemPath: executable.path,
                                                         mission: mission(), privacyMode: mode)
        case .home:
            expected = ["enqueue", "--projects", project, task]
            result = await HomeCommandBar.queueTask(commandemPath: executable.path,
                                                    arguments: expected, privacyMode: mode)
        case .gate:
            let contract = try contract()
            let route = CommandemGate.DispatchRoute()
            expected = CommandemGate.dispatchArgs(for: mission(), contract: contract, route: route)
            result = await CommandemGate.dispatch(commandemPath: executable.path, mission: mission(),
                                                  contract: contract, route: route, privacyMode: mode)
        }
        if let result {
            XCTAssertTrue(result.ok, "Fake CLI must exit successfully: \(result.stderr)")
            XCTAssertEqual(result.exitCode, 0)
        }

        let deadline = Date().addingTimeInterval(8)
        while !FileManager.default.fileExists(atPath: receipt.path), Date() < deadline {
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        guard FileManager.default.fileExists(atPath: receipt.path) else { throw FixtureError.receiptTimeout }
        var rows = try String(contentsOf: receipt, encoding: .utf8).components(separatedBy: "\n")
        guard rows.last == "" else { throw FixtureError.invalidReceipt }
        rows.removeLast()
        guard rows.count >= 7, let pid = Int32(rows[0]), pid > 1 else { throw FixtureError.invalidReceipt }
        while kill(pid, 0) == 0, Date() < deadline {
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        guard kill(pid, 0) == -1, errno == ESRCH else { throw FixtureError.childStillRunning }
        // Receiving/argv/closure assertions precede the semantic RED, so an
        // absent child cannot masquerade as a missing privacy flag.
        XCTAssertEqual(Int(rows[6]), expected.count)
        XCTAssertEqual(Array(rows.dropFirst(7)), expected)
        XCTAssertEqual(rows[5], poisoned["COMMANDEM_DISPATCH_FIXTURE_SENTINEL"])
        if mode == .standard {
            XCTAssertEqual(Array(rows[1...4]), ["", "", "", ""],
                           "SEMANTIC_RED: Standard must remove both poisoned inherited keys at \(site)")
        } else {
            XCTAssertEqual(Array(rows[1...4]), ["x", mode.rawValue, "x", "1"],
                           "SEMANTIC_RED: the actual \(site) child must receive captured \(mode.rawValue)")
        }
    }

    private func matrix(_ site: Site) async throws {
        for mode in [PrivacyMode.incognito, .strict, .standard] { try await exercise(site, mode: mode) }
    }
    func testChatCustomActionActualChildReceivesCapturedPrivacy() async throws { try await matrix(.chatAction) }
    func testChatOpenActualChildReceivesCapturedPrivacy() async throws { try await matrix(.chatOpen) }
    func testChatRunActualChildReceivesCapturedPrivacy() async throws { try await matrix(.chatRun) }
    func testGlobalCaptureClearsInheritedPrivacyWithoutAnOrigin() async throws {
        try await exercise(.globalCapture, mode: .standard)
    }
    func testEnqueueActualChildReceivesCapturedPrivacy() async throws { try await matrix(.enqueue) }
    func testHandoffActualChildReceivesCapturedPrivacy() async throws { try await matrix(.handoff) }
    func testStalledWidgetNudgeActualChildReceivesCapturedPrivacy() async throws { try await matrix(.stalledWidget) }
    func testBoardQueueActualChildReceivesCapturedPrivacy() async throws { try await matrix(.board) }
    func testHomeQueueActualChildReceivesCapturedPrivacy() async throws { try await matrix(.home) }
    func testGateQueueActualChildReceivesCapturedPrivacy() async throws { try await matrix(.gate) }
}

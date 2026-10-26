import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// A named receipt observes the actual local request pipe, never a provider.
@MainActor
final class NamedAnnounceTransportTests: XCTestCase {
    private var root: URL!
    private var suite: String!
    private var defaults: UserDefaults!
    private var previousDefaults: UserDefaults?
    private var environment: [String: String?] = [:]

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("named-transport-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        suite = "commandem-named-transport-" + UUID().uuidString
        defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        previousDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        for key in ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"] {
            environment.updateValue(getenv(key).map { String(cString: $0) }, forKey: key)
            setenv(key, root.path, 1)
        }
    }

    override func tearDownWithError() throws {
        TestPrefsOverride.active = previousDefaults
        defaults.removePersistentDomain(forName: suite)
        for key in ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"] {
            if let value = environment[key] ?? nil { setenv(key, value, 1) }
            else { unsetenv(key) }
        }
        try FileManager.default.removeItem(at: root)
    }

    func testDisconnectedNamedSendRefusesWithoutBubbleOrRespawn() {
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting(commandemPath: "/not-a-provider", project: "Fixture")
        var receipts: [Bool] = []
        chat.sendNamedAnnounce("synthetic offline note") { receipts.append($0) }
        XCTAssertEqual(receipts, [false])
        XCTAssertFalse(chat.canAcceptNamedAnnounce)
        XCTAssertTrue(chat.messages.isEmpty)
        XCTAssertNil(chat.processIdentifierForTesting)
    }

    func testActualPipeWriteAcknowledgesOnceAndPreservesExactText() async throws {
        let input = Pipe()
        let output = root.appendingPathComponent("received.jsonl")
        XCTAssertTrue(FileManager.default.createFile(atPath: output.path, contents: nil,
                                                     attributes: [.posixPermissions: 0o600]))
        let outputHandle = try FileHandle(forWritingTo: output)
        let child = Process()
        child.executableURL = URL(fileURLWithPath: "/usr/bin/head")
        child.arguments = ["-n", "1"]
        child.standardInput = input
        child.standardOutput = outputHandle
        child.standardError = FileHandle.nullDevice
        let exited = expectation(description: "finite local receiver exited")
        child.terminationHandler = { _ in exited.fulfill() }
        try child.run()
        let chat = CommandemChat()
        chat.testSeedTransportCapableProcess(child, transportDir: root.path,
                                             stdin: input.fileHandleForWriting)
        let journal = root.appendingPathComponent("named-interaction.jsonl")
        let previousJournal = InteractionEventJournal.pathOverride
        InteractionEventJournal.pathOverride = journal
        InteractionEventJournal.resetForTesting()
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = previousJournal
            InteractionEventJournal.resetForTesting()
        }
        chat.handle(Data(#"{"event":"hello","provider":"codex","capabilities":["steer"]}"#.utf8))
        chat.connected = true
        XCTAssertFalse(chat.canAcceptNamedAnnounce, "hello/connected alone is not a ready-generation acknowledgment")
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        let accepted = expectation(description: "actual write acknowledged")
        var receipts: [Bool] = []
        defer {
            chat.stop()
            try? input.fileHandleForWriting.close()
            try? outputHandle.close()
            if child.isRunning { child.terminate() }
            child.waitUntilExit()
        }
        chat.busy = true // Named mail promises the next turn, even on a steering-capable busy lane.
        XCTAssertTrue(chat.canAcceptNamedAnnounce)
        chat.sendNamedAnnounce("[operator] synthetic named note") {
            receipts.append($0)
            accepted.fulfill()
        }
        await fulfillment(of: [accepted, exited], timeout: 3)
        XCTAssertEqual(receipts, [true])
        XCTAssertFalse(child.isRunning)
        let payload = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: output)) as? [String: Any])
        XCTAssertEqual(payload["text"] as? String, "[operator] synthetic named note")
        XCTAssertNil(payload["type"], "NAMED_NEXT_TURN_MUST_NOT_STEER: named mail is queued input, never a current-turn control")
        XCTAssertEqual(chat.messages.filter { $0.role == "user" }.count, 1)
        InteractionEventJournal.flushForTesting()
        let journalText = (try? String(contentsOf: journal, encoding: .utf8)) ?? ""
        let rows = journalText.split(separator: "\n").compactMap {
            (try? JSONSerialization.jsonObject(with: Data($0.utf8))) as? [String: Any]
        }
        let eligible = rows.filter { $0["stage"] as? String == "eligible" }
        let submitted = rows.filter { $0["stage"] as? String == "submitted" }
        XCTAssertEqual(eligible.count, 1, "NAMED_ELIGIBLE_EVIDENCE_MISSING")
        XCTAssertEqual(submitted.count, 1, "NAMED_SUBMITTED_EVIDENCE_MISSING")
        if let first = eligible.first, let last = submitted.first {
            XCTAssertEqual(first["event_id"] as? String, last["event_id"] as? String)
        }
    }

    func testActualWriteErrorNeverAcknowledgesDelivery() async throws {
        let input = Pipe()
        let child = Process()
        child.executableURL = URL(fileURLWithPath: "/bin/sleep")
        child.arguments = ["5"]
        child.standardInput = input
        child.standardOutput = FileHandle.nullDevice
        child.standardError = FileHandle.nullDevice
        let exited = expectation(description: "owned error receiver exited")
        child.terminationHandler = { _ in exited.fulfill() }
        try child.run()
        let chat = CommandemChat()
        chat.testSeedTransportCapableProcess(child, transportDir: root.path,
                                             stdin: input.fileHandleForWriting)
        chat.connected = true
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        // Keep the process alive but make OUR descriptor invalid. This proves
        // an actual write failure without SIGPIPE or any provider process.
        try input.fileHandleForWriting.close()
        let rejected = expectation(description: "actual descriptor error acknowledged")
        var receipts: [Bool] = []
        defer {
            chat.stop()
            if child.isRunning { child.terminate() }
            child.waitUntilExit()
        }
        XCTAssertTrue(chat.canAcceptNamedAnnounce)
        chat.sendNamedAnnounce("synthetic rejected note") {
            receipts.append($0)
            rejected.fulfill()
        }
        await fulfillment(of: [rejected], timeout: 3)
        XCTAssertEqual(receipts, [false])
        XCTAssertTrue(chat.lastError?.hasPrefix("send failed:") == true)
        if child.isRunning { child.terminate() }
        await fulfillment(of: [exited], timeout: 3)
        XCTAssertFalse(child.isRunning)
    }
}

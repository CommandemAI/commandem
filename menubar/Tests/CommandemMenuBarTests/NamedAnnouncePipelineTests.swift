import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Production tick, exact in-memory lane, real private pipe and durable receipt.
@MainActor
final class NamedAnnouncePipelineTests: XCTestCase {
    func testProductionTickRequiresExactReadyTabAndWritesOnceToLocalPipe() async throws {
        let raw = FileManager.default.temporaryDirectory
            .appendingPathComponent("named-pipeline-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: raw, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: raw) }
        let buffer = try XCTUnwrap(Darwin.realpath(raw.path, nil))
        defer { free(buffer) }
        let physical = String(cString: buffer)
        let root = URL(fileURLWithPath: physical, isDirectory: true)
        var rawAttributes = stat(), physicalAttributes = stat()
        guard root.path == physical,
              Darwin.lstat(raw.path, &rawAttributes) == 0,
              Darwin.lstat(physical, &physicalAttributes) == 0,
              rawAttributes.st_dev == physicalAttributes.st_dev,
              rawAttributes.st_ino == physicalAttributes.st_ino,
              rawAttributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              physicalAttributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              rawAttributes.st_mode & mode_t(0o7777) == mode_t(0o700),
              physicalAttributes.st_mode & mode_t(0o7777) == mode_t(0o700),
              rawAttributes.st_uid == geteuid(), physicalAttributes.st_uid == geteuid() else {
            throw NSError(domain: "NamedPipelineFixture", code: 1,
                          userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: physical root mismatch"])
        }
        let named = root.appendingPathComponent("named", isDirectory: true)
        try FileManager.default.createDirectory(at: named, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        let previousDelivery = AnnounceDeliveryTraceStore.testingOverride
        let delivery = AnnounceDeliveryTraceStore(directory: root.appendingPathComponent("trace"))
        AnnounceDeliveryTraceStore.testingOverride = delivery
        let previousNamed = NamedAnnounceStore.dirOverride
        let previousLegacy = AnnounceWatch.dirOverride
        let previousDefaults = TestPrefsOverride.active
        let previousJournal = InteractionEventJournal.pathOverride
        let suite = "commandem-named-pipeline-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let environmentKeys: [String] = [
            "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_HOME", "POLARIS_SUPPORT_DIR"
        ]
        var environment: [String: String?] = [:]
        for key in environmentKeys {
            environment.updateValue(getenv(key).map { String(cString: $0) }, forKey: key)
        }
        NamedAnnounceStore.dirOverride = named
        AnnounceWatch.dirOverride = root.appendingPathComponent("legacy-absent", isDirectory: true)
        TestPrefsOverride.active = defaults
        ChatAutoContinuePrefs.setDefaultOn(false)
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        InteractionEventJournal.resetForTesting()
        for key in environment.keys { setenv(key, root.path, 1) }
        defer {
            XCTAssertNoThrow(try delivery.flushForTesting())
            AnnounceDeliveryTraceStore.testingOverride = previousDelivery
            NamedAnnounceStore.dirOverride = previousNamed
            AnnounceWatch.dirOverride = previousLegacy
            TestPrefsOverride.active = previousDefaults
            defaults.removePersistentDomain(forName: suite)
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = previousJournal
            InteractionEventJournal.resetForTesting()
            for (key, value) in environment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
        }

        let project = "named-pipeline-" + UUID().uuidString
        let targetKey = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
        let wrongKey = ChatRegistry.chatTabKey(paneKey: project, tab: 2)
        let target = ChatRegistry.shared.chat(project: project, key: targetKey, agent: "codex")
        let wrong = ChatRegistry.shared.chat(project: project, key: wrongKey, agent: "codex")
        var children: [Process] = []
        var handles: [FileHandle] = []
        defer {
            for handle in handles { try? handle.close() }
            // Only the waiting wrong-tab receiver normally needs termination.
            // Failure cleanup also joins an unfinished owned target receiver.
            for child in children {
                if child.isRunning { child.terminate() }
                child.waitUntilExit()
            }
            ChatRegistry.shared.closeChatTab(namespace: targetKey)
            ChatRegistry.shared.closeChatTab(namespace: wrongKey)
        }
        @MainActor func seed(_ chat: CommandemChat, label: String,
                  exited: XCTestExpectation? = nil) throws -> (Process, URL) {
            let input = Pipe()
            let output = root.appendingPathComponent(label + ".jsonl")
            XCTAssertTrue(FileManager.default.createFile(atPath: output.path, contents: nil,
                                                         attributes: [.posixPermissions: 0o600]))
            let writer = try FileHandle(forWritingTo: output)
            handles.append(input.fileHandleForWriting)
            handles.append(input.fileHandleForReading)
            handles.append(writer)
            let child = Process()
            child.executableURL = URL(fileURLWithPath: "/usr/bin/head")
            child.arguments = ["-n", "1"]
            child.standardInput = input
            child.standardOutput = writer
            child.standardError = FileHandle.nullDevice
            if let exited { child.terminationHandler = { _ in exited.fulfill() } }
            try child.run()
            children.append(child)
            chat.testSeedTransportCapableProcess(child, transportDir: root.path,
                                                 stdin: input.fileHandleForWriting)
            chat.handle(Data(#"{"event":"hello","provider":"codex","capabilities":["steer"]}"#.utf8))
            chat.connected = true
            return (child, output)
        }
        let targetExited = expectation(description: "target finite receiver exited")
        let (targetChild, targetOutput) = try seed(target, label: "target", exited: targetExited)
        let (_, wrongOutput) = try seed(wrong, label: "wrong-tab")
        wrong.handle(Data(#"{"event":"ready"}"#.utf8))
        wrong.busy = true
        XCTAssertFalse(target.canAcceptNamedAnnounce)
        XCTAssertTrue(wrong.canAcceptNamedAnnounce)
        XCTAssertNotEqual(target.registryPreferenceKey, wrong.registryPreferenceKey)
        let targetAddress = target.announceAddress
        let liveAddresses = Set([targetAddress, wrong.announceAddress])
        XCTAssertEqual(Set(ChatRegistry.shared.runningChats(for: project).map(\.announceAddress)), liveAddresses)

        let created = Date().addingTimeInterval(-60)
        let sender = "codex@00000000-0000-4000-8000-000000000099"
        let record = NamedAnnounceRecord(
            schema_version: 1, id: "pipeline-note", name: "finisher", project: project,
            preference_key: target.registryPreferenceKey, message: "Continue the synthetic queued task.",
            from: sender, from_project: "Source Fixture", options: ["Ready", "Blocked"],
            created_at: NamedAnnounceRecord.stamp(created),
            expires_at: NamedAnnounceRecord.stamp(created.addingTimeInterval(7 * 24 * 3600)),
            outcome: .stored, resolved_at: nil, recipient_address: nil)
        XCTAssertTrue(record.valid())
        let recordURL = named.appendingPathComponent(record.id + ".json")
        let storedBytes = try JSONEncoder().encode(record)
        XCTAssertTrue(FileManager.default.createFile(atPath: recordURL.path, contents: storedBytes,
                                                     attributes: [.posixPermissions: 0o600]))
        let expected = NamedAnnounceWatch.composed(record)
        XCTAssertTrue(expected.hasPrefix("[note from " + sender + "]"))
        XCTAssertTrue(expected.contains("commandem announce --to " + sender))
        XCTAssertTrue(expected.contains("Suggested replies: Ready | Blocked"))
        XCTAssertTrue(expected.contains("Lane instructions: ~/Library/Application Support/commandem/orchestration/lane-rules.md"))

        await AnnounceWatch.tick()
        XCTAssertEqual(try Data(contentsOf: recordURL), storedBytes,
                       "pre-ready target must stay stored even when the wrong tab is ready")
        XCTAssertTrue(try Data(contentsOf: targetOutput).isEmpty)
        XCTAssertTrue(try Data(contentsOf: wrongOutput).isEmpty)
        XCTAssertTrue(target.messages.isEmpty)
        XCTAssertTrue(wrong.messages.isEmpty)
        XCTAssertEqual(Set(ChatRegistry.shared.runningChats(for: project).map(\.announceAddress)), liveAddresses)

        target.handle(Data(#"{"event":"ready"}"#.utf8))
        target.busy = true
        XCTAssertTrue(target.canAcceptNamedAnnounce)
        let delivered = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
            guard let data = try? Data(contentsOf: recordURL),
                  let terminal = try? JSONDecoder().decode(NamedAnnounceRecord.self, from: data)
            else { return false }
            return terminal.outcome == .uncertain && terminal.recipient_address == targetAddress
                && terminal.message == nil && terminal.options == nil
        }, object: nil)
        await AnnounceWatch.tick()
        await fulfillment(of: [delivered, targetExited], timeout: 3)
        XCTAssertFalse(targetChild.isRunning)
        guard !targetChild.isRunning else { return } // Failure cleanup terminates and joins it.
        targetChild.waitUntilExit()
        XCTAssertEqual(targetChild.terminationReason, .exit)
        XCTAssertEqual(targetChild.terminationStatus, 0)
        let received = try Data(contentsOf: targetOutput)
        let lines = received.split(separator: 0x0A)
        XCTAssertEqual(lines.count, 1)
        let payload = try XCTUnwrap(JSONSerialization.jsonObject(with: received) as? [String: Any])
        let providerText = try XCTUnwrap(payload["text"] as? String)
        XCTAssertTrue(providerText.hasPrefix("⟳ commandem automatic v1: operator_note\n\n" + expected + "\n\n"))
        // The target is mid-turn, so the note is a steer and the durable record
        // stays claimed (uncertain) until the provider accepts it into the turn.
        XCTAssertEqual(payload["type"] as? String, "steer")
        XCTAssertTrue(providerText.contains(
            "commandem announce --ack \(record.id) --evidence"
        ), "the busy Codex recipient must receive the exact acted receipt command")
        let steerID = try XCTUnwrap(payload["id"] as? String)
        var terminalBytes = try Data(contentsOf: recordURL)
        XCTAssertEqual(try JSONDecoder().decode(NamedAnnounceRecord.self, from: terminalBytes).outcome, .uncertain)
        target.handle(Data(#"{"event":"accepted_mid_turn","user_message_id":"\#(steerID)"}"#.utf8))
        let confirmed = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
            (try? JSONDecoder().decode(NamedAnnounceRecord.self,
                from: Data(contentsOf: recordURL)))?.outcome == .delivered
        }, object: nil)
        await fulfillment(of: [confirmed], timeout: 3)
        terminalBytes = try Data(contentsOf: recordURL)
        let terminal = try JSONDecoder().decode(NamedAnnounceRecord.self, from: terminalBytes)
        XCTAssertEqual(terminal.outcome, .delivered)
        let trace = try XCTUnwrap(delivery.snapshotForTesting(id: record.id))
        let observed = try XCTUnwrap(trace.receivers.first)
        XCTAssertEqual(observed.lane, targetAddress)
        XCTAssertEqual(observed.bubble_id?.uuidString, steerID)
        XCTAssertTrue(observed.stages.contains { $0.stage == .bytesWritten })
        XCTAssertTrue(observed.stages.contains { $0.stage == .providerAcknowledged })
        XCTAssertEqual(terminal.recipient_address, targetAddress)
        XCTAssertNil(terminal.message)
        XCTAssertNil(terminal.options)
        XCTAssertTrue(terminal.valid())
        XCTAssertTrue(try Data(contentsOf: wrongOutput).isEmpty)
        XCTAssertTrue(wrong.messages.isEmpty)

        await AnnounceWatch.tick()
        XCTAssertEqual(try Data(contentsOf: recordURL), terminalBytes)
        XCTAssertEqual(try Data(contentsOf: targetOutput), received)
        XCTAssertEqual(target.messages.filter { $0.role == "user" }.count, 1)
        XCTAssertTrue(try Data(contentsOf: wrongOutput).isEmpty)
        XCTAssertTrue(wrong.messages.isEmpty)
        XCTAssertFalse(FileManager.default.fileExists(atPath: AnnounceWatch.dir.path))
    }
}

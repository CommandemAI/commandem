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
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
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

    func testOwnedByteReceiverCannotConfirmProviderAcceptanceWithoutExactCodexAck() async throws {
        for (provider, busy, terminal) in [("codex", true, "none"), ("codex", false, "none"),
                                           ("claude", true, "none"), ("codex", true, "stop"),
                                           ("codex", true, "privacy"), ("codex", true, "ack-privacy")] {
            let input = Pipe()
            let output = root.appendingPathComponent(UUID().uuidString + ".jsonl")
            XCTAssertTrue(FileManager.default.createFile(atPath: output.path, contents: nil,
                attributes: [.posixPermissions: 0o600]))
            let outputHandle = try FileHandle(forWritingTo: output)
            let child = Process()
            child.executableURL = URL(fileURLWithPath: "/usr/bin/head")
            child.arguments = ["-n", "1"]
            child.standardInput = input
            child.standardOutput = outputHandle
            child.standardError = FileHandle.nullDevice
            let exited = expectation(description: "owned byte receiver: \(provider), busy=\(busy)")
            child.terminationHandler = { _ in exited.fulfill() }
            try child.run()
            let chat = CommandemChat()
            defer {
                chat.stop()
                try? input.fileHandleForWriting.close()
                try? outputHandle.close()
                if child.isRunning { child.terminate() }
                child.waitUntilExit()
            }
            chat.testSeedTransportCapableProcess(child, transportDir: root.path, stdin: input.fileHandleForWriting)
            chat.registryAgent = provider
            XCTAssertTrue(chat.announceAddress.hasPrefix(provider + "@"), "INSTRUMENT_INVALID: lane identity must match the fake provider")
            chat.handle(Data("{\"event\":\"hello\",\"provider\":\"\(provider)\",\"capabilities\":[\"steer\"]}".utf8))
            chat.connected = true
            chat.handle(Data(#"{"event":"ready"}"#.utf8))
            chat.busy = busy
            let directory = root.appendingPathComponent("trace-" + UUID().uuidString)
            let store = AnnounceDeliveryTraceStore(directory: directory,
                now: { Date(timeIntervalSince1970: 1_000) })
            let id = "note-" + UUID().uuidString
            let observation = try XCTUnwrap(AnnounceDeliveryObservation(id: id,
                lane: chat.announceAddress, store: store))
            chat.sendNamedAnnounce("Synthetic trace input with no provider behind the pipe", observation: observation) { _ in }
            await fulfillment(of: [exited], timeout: 3)
            let payload = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: output)) as? [String: Any])
            let bubbleID = try XCTUnwrap(payload["privacy_message_id"] as? String)
            try store.flushForTesting()
            var receiver = try XCTUnwrap(store.snapshotForTesting(id: id)?.receivers.first)
            XCTAssertEqual(receiver.bubble_id?.uuidString, bubbleID, "Trace must bind the actual written bubble")
            XCTAssertEqual(receiver.generation, chat.generation)
            XCTAssertTrue(receiver.stages.contains { $0.stage == .bytesWritten },
                "Owned head process received the actual bytes, not merely a registry match")
            XCTAssertFalse(receiver.stages.contains { $0.stage == .providerAcknowledged },
                "This byte-only fake never acknowledges an input")
            let supportsAck = provider == "codex" && busy
            XCTAssertEqual(receiver.acknowledgement, supportsAck ? .codexSteer : .unavailable,
                "Only a Codex steer can currently acknowledge; idle and Claude must name unavailable coverage")

            if terminal == "stop" { chat.stop() }
            if terminal == "ack-privacy" {
                chat.handle(Data("{\"event\":\"accepted_mid_turn\",\"user_message_id\":\"\(bubbleID)\"}".utf8))
            }
            if terminal == "privacy" || terminal == "ack-privacy" {
                chat.handle(Data("{\"event\":\"steer_failed\",\"user_message_id\":\"\(bubbleID)\",\"privacy\":{\"kind\":\"blocked\",\"phase\":\"steer\",\"audit_failed\":false,\"occurrence_id\":\"po-1234567890abcdef12345678\"}}".utf8))
            }
            try store.flushForTesting()
            receiver = try XCTUnwrap(store.snapshotForTesting(id: id)?.receivers.first)
            if terminal == "stop" {
                XCTAssertTrue(receiver.stages.contains { $0.stage == .retired && $0.reason == .processRetired })
            }
            if terminal == "privacy" || terminal == "ack-privacy" {
                XCTAssertTrue(receiver.stages.contains { $0.stage == .privacyRefused && $0.reason == .privacyRefused })
                XCTAssertNil(receiver.stages.first { $0.stage == .privacyRefused }?.episode_id,
                    "A privacy occurrence id must not be mislabelled as a recovery episode")
            }
            let acceptsAck = supportsAck && (terminal == "none" || terminal == "ack-privacy")
            chat.handle(Data("{\"event\":\"accepted_mid_turn\",\"user_message_id\":\"\(UUID().uuidString)\"}".utf8))
            try store.flushForTesting()
            receiver = try XCTUnwrap(store.snapshotForTesting(id: id)?.receivers.first)
            XCTAssertEqual(receiver.stages.contains { $0.stage == .providerAcknowledged }, terminal == "ack-privacy",
                "An unrelated bubble cannot change this note's acknowledgement")
            chat.handle(Data("{\"event\":\"accepted_mid_turn\",\"user_message_id\":\"\(bubbleID)\"}".utf8))
            try store.flushForTesting()
            receiver = try XCTUnwrap(store.snapshotForTesting(id: id)?.receivers.first)
            XCTAssertEqual(receiver.stages.filter { $0.stage == .providerAcknowledged }.count, acceptsAck ? 1 : 0)
            // Duplicate acknowledgement cannot grow the bounded per-note trace.
            chat.handle(Data("{\"event\":\"accepted_mid_turn\",\"user_message_id\":\"\(bubbleID)\"}".utf8))
            try store.flushForTesting()
            receiver = try XCTUnwrap(store.snapshotForTesting(id: id)?.receivers.first)
            XCTAssertEqual(receiver.stages.filter { $0.stage == .providerAcknowledged }.count, acceptsAck ? 1 : 0)
        }
    }

    /// The real deadline stays 30 s; the mechanism test below runs a 1 s
    /// deadline (longer than its 3 s byte wait, so the "not retired yet" check
    /// is meaningful) so the suite does not wait 30 s (slow-test budget, 1305.49).
    func testConfirmationDeadlineIsThirtySeconds() {
        XCTAssertEqual(CommandemChat.announceConfirmationDeadline, 30)
        XCTAssertNil(CommandemChat().announceConfirmationDeadlineForTesting, "production never sets the test deadline")
    }

    func testByteOnlySteerReachesItsObservationDeadline() async throws {
        let input = Pipe()
        let output = root.appendingPathComponent("deadline-bytes.jsonl")
        XCTAssertTrue(FileManager.default.createFile(atPath: output.path, contents: nil,
                                                     attributes: [.posixPermissions: 0o600]))
        let writer = try FileHandle(forWritingTo: output)
        let child = Process()
        child.executableURL = URL(fileURLWithPath: "/bin/cat")
        child.standardInput = input
        child.standardOutput = writer
        child.standardError = FileHandle.nullDevice
        try child.run()
        let chat = CommandemChat()
        defer {
            chat.stop()
            try? input.fileHandleForWriting.close()
            try? writer.close()
            if child.isRunning { child.terminate() }
            child.waitUntilExit()
        }
        chat.announceConfirmationDeadlineForTesting = 4 // longer than the 3 s byte wait below
        chat.registryAgent = "codex"
        chat.testSeedTransportCapableProcess(child, transportDir: root.path, stdin: input.fileHandleForWriting)
        chat.handle(Data(#"{"event":"hello","provider":"codex","capabilities":["steer"]}"#.utf8))
        chat.connected = true
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        chat.busy = true
        let store = AnnounceDeliveryTraceStore(directory: root.appendingPathComponent("deadline-trace"))
        let id = "actual-deadline-" + UUID().uuidString
        let selected = try XCTUnwrap(AnnounceDeliveryObservation(id: id, lane: chat.announceAddress, store: store))
        chat.sendNamedAnnounce("Synthetic byte-only deadline control", observation: selected) { _ in }
        let bytes = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
            (try? Data(contentsOf: output).isEmpty) == false
        }, object: nil)
        await fulfillment(of: [bytes], timeout: 3)
        let payload = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: output)) as? [String: Any])
        XCTAssertEqual(payload["type"] as? String, "steer")
        let initial = try XCTUnwrap(store.snapshotForTesting(id: id))
        XCTAssertFalse(initial.receivers[0].stages.contains { $0.stage == .providerAcknowledged || $0.stage == .retired })
        let expired = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
            (try? store.snapshotForTesting(id: id)?.receivers.first?.stages.contains {
                $0.stage == .retired && $0.reason == .confirmationDeadline
            }) == true
        }, object: nil)
        await fulfillment(of: [expired], timeout: 8)
        let final = try XCTUnwrap(store.snapshotForTesting(id: id))
        let retirement = try XCTUnwrap(final.receivers[0].stages.first { $0.reason == .confirmationDeadline })
        let start = try XCTUnwrap(NamedAnnounceRecord.date(final.selected_at))
        let end = try XCTUnwrap(NamedAnnounceRecord.date(retirement.at))
        XCTAssertGreaterThanOrEqual(end.timeIntervalSince(start), 3.9, "retired before its deadline")
        XCTAssertLessThan(end.timeIntervalSince(start), 8)
        XCTAssertFalse(final.receivers[0].stages.contains { $0.stage == .providerAcknowledged })
        XCTAssertEqual(chat.messages.filter { $0.role == "user" }.count, 1, "A deadline must never resend the input")
    }

    func testHeldOwnerInputFollowsRecoveryPipeWrite() async throws {
        let pipe = Pipe()
        let received = root.appendingPathComponent("held-recovery.jsonl")
        XCTAssertTrue(FileManager.default.createFile(atPath: received.path, contents: nil,
                                                       attributes: [.posixPermissions: 0o600]))
        let output = try FileHandle(forWritingTo: received)
        let child = Process()
        child.executableURL = URL(fileURLWithPath: "/usr/bin/head")
        child.arguments = ["-n", "3"]
        child.standardInput = pipe
        child.standardOutput = output
        child.standardError = FileHandle.nullDevice
        let exited = expectation(description: "local recovery receiver")
        child.terminationHandler = { _ in exited.fulfill() }
        try child.run()
        let chat = CommandemChat()
        defer {
            chat.stop()
            try? pipe.fileHandleForWriting.close()
            try? output.close()
            if child.isRunning { child.terminate() }
            child.waitUntilExit()
        }
        chat.setLastStartArgsForTesting(commandemPath: "/usr/bin/false", project: "Fixture", agent: "claude")
        chat.registryAgent = "claude"
        chat.testSeedLimitResumeStdioProcess(child, stdin: pipe.fileHandleForWriting)
        chat.handle(Data(#"{"event":"hello","provider":"claude"}"#.utf8))
        chat.connected = true
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        let texts = ["First held owner instruction", "Second held owner instruction"]
        let bubbles = texts.map { CommandemChat.ChatMessage(role: "user", text: $0, queued: true) }
        chat.messages.append(contentsOf: bubbles)
        chat.testSetHeldSends(zip(bubbles, texts).map { bubble, text in
            CommandemChat.HeldSend(id: bubble.id, text: text, images: [], wire: nil,
                                   roadmapRef: nil, authorship: .ownerComposed)
        })
        chat.testArmHeldResumeReceipt()
        let acknowledged = expectation(description: "continuation write acknowledged")
        chat.sendNamedAnnounce("Synthetic background-agent continuation", automaticReason: .quotaResume) { accepted in
            XCTAssertTrue(accepted)
            acknowledged.fulfill()
        }
        await fulfillment(of: [acknowledged, exited], timeout: 10)
        let bytes = try String(contentsOf: received, encoding: .utf8)
        let continuation = try XCTUnwrap(bytes.range(of: "Synthetic background-agent continuation"))
        let first = try XCTUnwrap(bytes.range(of: texts[0]))
        let second = try XCTUnwrap(bytes.range(of: texts[1]))
        XCTAssertLessThan(continuation.lowerBound, first.lowerBound)
        XCTAssertLessThan(first.lowerBound, second.lowerBound)
        XCTAssertTrue(chat.heldSends.isEmpty)
        let owners = chat.messages.filter { texts.contains($0.text) }
        XCTAssertEqual(owners.map(\.text), texts)
        XCTAssertTrue(owners.allSatisfy { $0.authorship == .ownerComposed && $0.automaticReason == nil })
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
        // A steering-capable lane that is mid-turn must take named mail as a
        // steer. A plain line is held for the NEXT turn (hours away on a long
        // Codex turn) and blocks every later steer behind it; the receipt
        // used to say delivered anyway (2026-11-03 body loss).
        chat.busy = true
        XCTAssertTrue(chat.canAcceptNamedAnnounce)
        chat.sendNamedAnnounce("[operator] synthetic named note") {
            receipts.append($0)
            accepted.fulfill()
        }
        await fulfillment(of: [exited], timeout: 3)
        XCTAssertEqual(receipts, [], "a pipe write alone must not acknowledge a mid-turn steer")
        XCTAssertFalse(child.isRunning)
        let payload = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: output)) as? [String: Any])
        XCTAssertEqual(payload["text"] as? String, "⟳ commandem automatic v1: operator_note\n\n[operator] synthetic named note")
        XCTAssertEqual(payload["type"] as? String, "steer", "NAMED_BUSY_CODEX_MUST_STEER")
        let steerID = try XCTUnwrap(payload["id"] as? String)
        chat.handle(Data(#"{"event":"accepted_mid_turn","user_message_id":"\#(steerID)"}"#.utf8))
        await fulfillment(of: [accepted], timeout: 3)
        XCTAssertEqual(receipts, [true], "the provider's acceptance into the running turn is the receipt")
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

    func testQueuedSteerNeverAcknowledgesAndIdleWriteDoes() async throws {
        for busy in [true, false] {
            let input = Pipe()
            let child = Process()
            child.executableURL = URL(fileURLWithPath: "/usr/bin/head")
            child.arguments = ["-n", "1"]
            child.standardInput = input
            child.standardOutput = FileHandle.nullDevice
            child.standardError = FileHandle.nullDevice
            let exited = expectation(description: "receiver exited busy=\(busy)")
            child.terminationHandler = { _ in exited.fulfill() }
            try child.run()
            let chat = CommandemChat()
            chat.testSeedTransportCapableProcess(child, transportDir: root.path, stdin: input.fileHandleForWriting)
            chat.handle(Data(#"{"event":"hello","provider":"codex","capabilities":["steer"]}"#.utf8))
            chat.connected = true
            chat.handle(Data(#"{"event":"ready"}"#.utf8))
            chat.busy = busy
            var receipts: [Bool] = []
            chat.sendNamedAnnounce("[operator] note") { receipts.append($0) }
            await fulfillment(of: [exited], timeout: 3)
            try await Task.sleep(nanoseconds: 100_000_000)
            if busy {
                XCTAssertEqual(receipts, [])
                let id = try XCTUnwrap(chat.messages.last(where: { $0.role == "user" })?.id.uuidString)
                chat.handle(Data(#"{"event":"steer_queued","user_message_id":"\#(id)"}"#.utf8))
                XCTAssertEqual(receipts, [false], "a declined steer is queued for a later turn, not delivered")
            } else {
                XCTAssertEqual(receipts, [true], "an idle lane starts the turn at write time")
            }
            chat.stop()
            try? input.fileHandleForWriting.close()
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


// NEW presentation contract: input is always a real captured transport
// transaction. No future origin field or synthesized replay marker is seeded.
extension NamedAnnounceTransportTests {
    private struct ReasonCapture {
        let message: CommandemChat.ChatMessage
        let wireText: String
        let sources: [String]
    }

    private func reasonAdmission(_ condition: Bool, _ detail: String) throws {
        guard condition else {
            XCTFail("INSTRUMENT_INVALID: " + detail)
            throw NSError(domain: "AutomaticReasonAdmission", code: 1)
        }
    }

    private func captureReasonTurn(owner: Bool, ownerText: String? = nil) async throws -> ReasonCapture {
        let original = ownerText ?? (owner ? "[operator] Owner entered this literal text."
            : "[operator] synthetic queued note for label audit.")
        let input = Pipe()
        let file = root.appendingPathComponent("reason-received.jsonl")
        try reasonAdmission(FileManager.default.createFile(atPath: file.path, contents: nil,
            attributes: [.posixPermissions: 0o600]), "owned receiver file")
        let output = try FileHandle(forWritingTo: file)
        let child = Process()
        child.executableURL = URL(fileURLWithPath: "/usr/bin/head")
        child.arguments = ["-n", "1"]
        child.standardInput = input
        child.standardOutput = output
        child.standardError = FileHandle.nullDevice
        let exited = expectation(description: "reason finite receiver exited")
        child.terminationHandler = { _ in exited.fulfill() }
        try child.run()
        let chat = CommandemChat()
        chat.testSeedLimitResumeStdioProcess(child, stdin: input.fileHandleForWriting)
        let previousJournal = InteractionEventJournal.pathOverride
        let journal = root.appendingPathComponent("reason-journal.jsonl")
        InteractionEventJournal.pathOverride = journal
        InteractionEventJournal.resetForTesting()
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = previousJournal
            InteractionEventJournal.resetForTesting()
        }
        defer {
            chat.stop()
            try? input.fileHandleForWriting.close()
            try? output.close()
            if child.isRunning { child.terminate() }
            child.waitUntilExit()
        }
        chat.handle(Data(#"{"event":"hello","provider":"codex","capabilities":["steer"]}"#.utf8))
        chat.connected = true
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        try reasonAdmission(chat.canAcceptNamedAnnounce, "actual ready lane")
        if owner {
            chat.sendOwnerMessage(original)
            await fulfillment(of: [exited], timeout: 3)
        } else {
            let acknowledged = expectation(description: "reason actual pipe write acknowledged")
            var receipts: [Bool] = []
            chat.sendNamedAnnounce(original) { accepted in
                receipts.append(accepted)
                acknowledged.fulfill()
            }
            await fulfillment(of: [acknowledged, exited], timeout: 3)
            try reasonAdmission(receipts == [true], "one actual named pipe acknowledgment")
        }
        try reasonAdmission(!child.isRunning && child.terminationStatus == 0,
                            "natural finite receiver exit0")
        let data = try Data(contentsOf: file)
        let lines = data.split(separator: 0x0A, omittingEmptySubsequences: true)
        try reasonAdmission(data.last == 0x0A && lines.count == 1, "one complete NDJSON frame")
        let payload = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(lines[0])) as? [String: Any],
                                    "INSTRUMENT_INVALID: request object")
        let wire = try XCTUnwrap(payload["text"] as? String, "INSTRUMENT_INVALID: actual wire text")
        let prefix = "⟳ commandem automatic v1: operator_note\n\n"
        try reasonAdmission(owner ? wire == original : wire == prefix + original,
                            "NEW exact original owner body or version1 automatic prefix plus untouched suffix")
        let messages = chat.messages.filter { $0.role == "user" }
        try reasonAdmission(messages.count == 1, "one actual user bubble")
        InteractionEventJournal.flushForTesting()
        let rows = try String(contentsOf: journal, encoding: .utf8).split(separator: "\n").map {
            try JSONSerialization.jsonObject(with: Data($0.utf8)) as? [String: Any]
        }.compactMap { $0 }
        let eligible = rows.filter { $0["stage"] as? String == "eligible" }
        let submitted = rows.filter { $0["stage"] as? String == "submitted" }
        try reasonAdmission(eligible.count == 1 && submitted.count == 1, "one eligible/submitted pair")
        let eventID = try XCTUnwrap(eligible[0]["event_id"] as? String,
                                    "INSTRUMENT_INVALID: actual event id")
        try reasonAdmission(submitted[0]["event_id"] as? String == eventID,
                            "actual eligible/submitted identity")
        let sources = [eligible[0], submitted[0]].map { $0["source"] as? String ?? "" }
        print("AUTOMATIC_REASON_BASELINE admitted=true receiver_joined=true owner=\(owner) frame_count=1")
        return ReasonCapture(message: messages[0], wireText: wire, sources: sources)
    }

    func testAutomaticNamedTurnDisclosesReasonAndEvidenceSource() async throws {
        let captured = try await captureReasonTurn(owner: false)
        let reason = "Automatic · operator note"
        var style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        let rendered = TranscriptDoc.fragment(captured.message, style: style).string
        XCTAssertEqual(rendered.components(separatedBy: reason).count - 1, 1,
                       "AUTOMATIC_REASON_VISIBLE_MISSING: named origin must be visible exactly once")
        XCTAssertFalse(rendered.hasPrefix("● You"),
                       "AUTOMATIC_REASON_VISIBLE_MISSING: external automatic note is not owner authorship")
        style.showSender = false
        XCTAssertEqual(TranscriptDoc.fragment(captured.message, style: style).string
            .components(separatedBy: reason).count - 1, 1,
                       "AUTOMATIC_REASON_VISIBLE_MISSING: hiding sender headers must not hide reason")
        XCTAssertEqual(captured.sources, ["operator_note", "operator_note"],
                       "AUTOMATIC_REASON_SOURCE_MISSING: actual eligible/submitted origin is not composer")
    }

    func testAutomaticNamedReplayDisclosesReasonFromCapturedWire() async throws {
        let captured = try await captureReasonTurn(owner: false)
        let replay = CommandemChat()
        let event: [String: Any] = ["event": "message", "role": "user",
                                  "text": captured.wireText, "historical": true]
        replay.handle(try JSONSerialization.data(withJSONObject: event))
        replay.flushHistory()
        let messages = replay.messages.filter { $0.role == "user" }
        try reasonAdmission(messages.count == 1 && messages[0].historical,
                            "captured actual wire decoded by production historical handler")
        let reason = "Automatic · operator note"
        var style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        let rendered = TranscriptDoc.fragment(messages[0], style: style).string
        XCTAssertEqual(rendered.components(separatedBy: reason).count - 1, 1,
                       "AUTOMATIC_REASON_REPLAY_MISSING: actual replay must retain reported reason once")
        XCTAssertFalse(rendered.hasPrefix("● You"),
                       "AUTOMATIC_REASON_REPLAY_MISSING: replayed automatic note is not owner authorship")
        style.showSender = false
        XCTAssertEqual(TranscriptDoc.fragment(messages[0], style: style).string
            .components(separatedBy: reason).count - 1, 1,
                       "AUTOMATIC_REASON_REPLAY_MISSING: sender preference must not erase reported reason")
    }

    func testExplicitOwnerTurnKeepsYouEvenWithLiteralOperatorText() async throws {
        let captured = try await captureReasonTurn(owner: true)
        let style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        let rendered = TranscriptDoc.fragment(captured.message, style: style).string
        XCTAssertTrue(rendered.hasPrefix("● You"), "Explicit owner turn keeps ordinary sender")
        XCTAssertFalse(rendered.contains("Automatic · operator note"),
                       "Owner literal operator prefix is not automatic provenance")
        XCTAssertEqual(captured.wireText, "[operator] Owner entered this literal text.")
        XCTAssertEqual(captured.sources, ["composer", "composer"])
    }
}

// NEW actual-writer opposite: literal valid marker is still an explicit owner turn.
extension NamedAnnounceTransportTests {
    func testActualOwnerKnownMarkerLookalikeRemainsOwnerAndExactLiteralWire() async throws {
        let literal = "⟳ commandem automatic v1: operator_note\n\nLiteral owner instruction."
        let captured = try await captureReasonTurn(owner: true, ownerText: literal)
        XCTAssertEqual(captured.wireText, literal)
        XCTAssertNil(captured.message.automaticReason)
        XCTAssertEqual(captured.sources, ["composer", "composer"])
        let rendered = TranscriptDoc.fragment(captured.message,
            style: .init(bodySize: 13, designName: "System")).string
        XCTAssertTrue(rendered.hasPrefix("● You"))
        XCTAssertTrue(rendered.contains("⟳ commandem automatic v1: operator_note"))
        XCTAssertTrue(rendered.contains("Literal owner instruction."))
        XCTAssertFalse(rendered.contains("reported, unverified"))
    }
}

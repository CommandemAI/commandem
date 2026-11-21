import Darwin
import Foundation
import Observation
import XCTest
@testable import CommandemMenuBar

/// Actual announce tick/store/claim/pipe receipts with synthetic usage replies.
/// This is neither provider-start proof nor verification of a real usage reader.
@MainActor
final class ChatLimitResumeNamedPipelineTests: XCTestCase {
    private enum Invalid: Error { case root, phase, process, request, record }

    @MainActor
    private final class PhaseObserver {
        let controller: ChatLimitResumeController
        let phase: ChatLimitResumeController.Phase
        let arrived: XCTestExpectation
        private var done = false

        init(_ controller: ChatLimitResumeController, phase: ChatLimitResumeController.Phase,
             arrived: XCTestExpectation) {
            self.controller = controller; self.phase = phase; self.arrived = arrived
        }

        func arm() {
            guard !done else { return }
            if controller.pending?.phase == phase {
                done = true
                arrived.fulfill()
                return
            }
            withObservationTracking { _ = controller.pending } onChange: { [weak self] in
                Task { @MainActor [weak self] in self?.arm() }
            }
        }
    }

    @MainActor
    private final class Fixture {
        let root: URL
        let named: URL
        let project: String
        let session = "fixture-session-" + UUID().uuidString.lowercased()
        let reset = Date().addingTimeInterval(3600)
        let chat: CommandemChat
        let client: LimitNamedPipelineClient
        let exited = XCTestExpectation(description: "owned finite receiver exited")
        let output: URL
        var process: Process?
        var handles: [FileHandle] = []
        var restartError: Error?
        var restartCount = 0

        init(root: URL, named: URL, finalGateReady: Bool) throws {
            self.root = root; self.named = named
            let project = "limit-named-pipeline-" + UUID().uuidString.lowercased()
            self.project = project
            output = root.appendingPathComponent("receiver.jsonl")
            let key = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
            chat = ChatRegistry.shared.chat(project: project, key: key, agent: "codex")
            client = LimitNamedPipelineClient(named: named, finalGateReady: finalGateReady)
            chat.setLastStartArgsForTesting(commandemPath: "/usr/bin/false", project: project, agent: "codex")
            chat.setSessionIDForTesting(session)
            let client = self.client
            chat.limitResumeClientForTesting = ChatLimitResumeClient { try await client.perform($0) }
            chat.limitResumeRestartForTesting = { [weak self] _ in
                guard let self else { return false }
                self.restartCount += 1
                do {
                    // Mirror only the already-admitted restart's local pipe
                    // state. No start(), provider or commandem process runs.
                    self.chat.quotaHold = nil
                    try self.seedReceiver()
                    return true
                } catch {
                    self.restartError = error
                    return false
                }
            }
            try event(["event": "hello", "provider": "codex", "account": "default", "resumed": session])
        }

        func event(_ fields: [String: Any]) throws {
            chat.handle(try JSONSerialization.data(withJSONObject: fields))
        }

        func reject() throws {
            chat.busy = true
            try event(["event": "ratelimit", "rate_status": "rejected", "rate_type": "five_hour",
                       "resets_at": ISO8601DateFormatter().string(from: reset), "overage": false])
        }

        func seedReceiver() throws {
            guard process == nil else { throw Invalid.process }
            let input = Pipe()
            guard FileManager.default.createFile(atPath: output.path, contents: nil,
                attributes: [.posixPermissions: 0o600]) else { throw Invalid.process }
            let writer = try FileHandle(forWritingTo: output)
            handles += [input.fileHandleForReading, input.fileHandleForWriting, writer]
            let child = Process()
            child.executableURL = URL(fileURLWithPath: "/usr/bin/head")
            child.arguments = ["-n", "1"]
            child.standardInput = input
            child.standardOutput = writer
            child.standardError = FileHandle.nullDevice
            let exited = self.exited
            child.terminationHandler = { _ in exited.fulfill() }
            try child.run()
            process = child
            chat.testSeedLimitResumeStdioProcess(child, stdin: input.fileHandleForWriting)
        }

        func ready() throws {
            try event(["event": "hello", "provider": "codex", "account": "default", "resumed": session])
            try event(["event": "session", "session_id": session])
            try event(["event": "ready"])
        }

        func close() async {
            // Await the active controller directly before stop() queues its
            // harmless empty cancellation, and before restoring private stores.
            if let controller = chat.limitResumeController { await controller.cancel() }
            chat.releaseQuotaHold(dispatch: false)
            chat.autoContinue = false
            chat.stop()
            for handle in handles { try? handle.close() }
            if let process {
                if process.isRunning { process.terminate() }
                process.waitUntilExit()
            }
            ChatRegistry.shared.closeChatTab(namespace: chat.registryPreferenceKey)
        }
    }

    private func withFixture(finalGateReady: Bool,
                             _ body: (Fixture) async throws -> Void) async throws {
        let raw = FileManager.default.temporaryDirectory
            .appendingPathComponent("limit-named-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: raw, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: raw) }
        let physicalBuffer = try XCTUnwrap(Darwin.realpath(raw.path, nil))
        defer { free(physicalBuffer) }
        let root = URL(fileURLWithPath: String(cString: physicalBuffer), isDirectory: true)
        var logicalInfo = stat(), physicalInfo = stat()
        guard Darwin.lstat(raw.path, &logicalInfo) == 0, Darwin.lstat(root.path, &physicalInfo) == 0,
              logicalInfo.st_dev == physicalInfo.st_dev, logicalInfo.st_ino == physicalInfo.st_ino,
              logicalInfo.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              physicalInfo.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              logicalInfo.st_mode & mode_t(0o7777) == mode_t(0o700),
              physicalInfo.st_mode & mode_t(0o7777) == mode_t(0o700),
              logicalInfo.st_uid == geteuid(), physicalInfo.st_uid == geteuid() else { throw Invalid.root }
        let named = root.appendingPathComponent("named", isDirectory: true)
        try FileManager.default.createDirectory(at: named, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        let suite = "commandem-limit-named-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previousDefaults = TestPrefsOverride.active
        let previousNamed = NamedAnnounceStore.dirOverride
        let previousLegacy = AnnounceWatch.dirOverride
        let previousJournal = InteractionEventJournal.pathOverride
        let variables = ["COMMANDEM_HOME": root.path, "POLARIS_HOME": root.path,
                         "COMMANDEM_SUPPORT_DIR": root.path, "POLARIS_SUPPORT_DIR": root.path,
                         "COMMANDEM_AGENT_RUN": "", "COMMANDEM_PLUGIN": "",
                         "COMMANDEM_NO_DOTENV": "1", "POLARIS_NO_DOTENV": "1",
                         "COMMANDEM_CLAUDE_BIN": "/usr/bin/false", "COMMANDEM_CODEX_BIN": "/usr/bin/false",
                         "COMMANDEM_GEMINI_BIN": "/usr/bin/false"]
        let priorEnvironment = variables.keys.map { ($0, getenv($0).map { String(cString: $0) }) }
        for (key, value) in variables { setenv(key, value, 1) }
        TestPrefsOverride.active = defaults
        NamedAnnounceStore.dirOverride = named
        AnnounceWatch.dirOverride = root.appendingPathComponent("legacy-absent", isDirectory: true)
        InteractionEventJournal.pathOverride = root.appendingPathComponent("events.jsonl")
        InteractionEventJournal.resetForTesting()
        defaults.set(false, forKey: ChatAutoContinuePrefs.defaultOnKey)
        defaults.set(false, forKey: ChatLifecyclePrefs.sendAtResetKey)
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = previousJournal
            InteractionEventJournal.resetForTesting()
            TestPrefsOverride.active = previousDefaults
            NamedAnnounceStore.dirOverride = previousNamed
            AnnounceWatch.dirOverride = previousLegacy
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in priorEnvironment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
        }
        guard CommandemSupportDir.resolved.standardizedFileURL == root.standardizedFileURL,
              !KillSentinel.active else { throw Invalid.root }
        let fixture = try Fixture(root: root, named: named, finalGateReady: finalGateReady)
        do { try await body(fixture) }
        catch { await fixture.close(); throw error }
        await fixture.close()
    }

    private func admitRestart(_ fixture: Fixture) async throws -> ChatLimitResumeController {
        try fixture.reject()
        XCTAssertNotNil(fixture.chat.quotaHold)
        XCTAssertFalse(fixture.chat.busy)
        let controller = try XCTUnwrap(fixture.chat.limitResumeController)
        let pending = expectation(description: "owned controller staged a pending operation")
        let observer = PhaseObserver(controller, phase: .pending, arrived: pending)
        observer.arm()
        await fulfillment(of: [pending], timeout: 5)
        withExtendedLifetime(observer) {}
        guard controller.pending?.phase == .pending else { throw Invalid.phase }
        // Synthetic post-reset time admits the fake usage reader. No claim is
        // made about a real elapsed reset, real usage, or real provider startup.
        await fixture.chat.tickLimitResume(now: fixture.reset.addingTimeInterval(1))
        if let error = fixture.restartError { throw error }
        guard fixture.restartCount == 1, fixture.process?.isRunning == true,
              fixture.chat.testTransportDir == nil,
              controller.pending?.phase == .waitingForProvider else { throw Invalid.process }
        XCTAssertFalse(fixture.chat.canAcceptNamedAnnounce)
        try fixture.ready()
        XCTAssertTrue(fixture.chat.canAcceptNamedAnnounce)
        return controller
    }

    func testSchemaTwoProductionTickWritesOneOwnedPipeLineAndNeverReplays() async throws {
        try await withFixture(finalGateReady: true) { fixture in
            let controller = try await admitRestart(fixture)
            await AnnounceWatch.tick()
            let released = await fixture.client.releasedRecord()
            let original = try XCTUnwrap(released)
            let recordURL = fixture.named.appendingPathComponent(original.id + ".json")
            let delivered = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
                guard let data = try? Data(contentsOf: recordURL),
                      let record = try? JSONDecoder().decode(NamedAnnounceRecord.self, from: data)
                else { return false }
                return record.outcome == .delivered
            }, object: nil)
            await fulfillment(of: [delivered, fixture.exited], timeout: 5)
            let child = try XCTUnwrap(fixture.process)
            guard !child.isRunning else { throw Invalid.process }
            child.waitUntilExit()
            XCTAssertEqual(child.terminationReason, .exit)
            XCTAssertEqual(child.terminationStatus, 0)
            let bytes = try Data(contentsOf: fixture.output)
            XCTAssertEqual(bytes.split(separator: 0x0A).count, 1)
            let payload = try XCTUnwrap(JSONSerialization.jsonObject(with: bytes) as? [String: Any])
            XCTAssertEqual(payload["text"] as? String, "⟳ commandem automatic v1: quota_resume\n\n" + NamedAnnounceWatch.composed(original))
            let terminalBytes = try Data(contentsOf: recordURL)
            let terminal = try JSONDecoder().decode(NamedAnnounceRecord.self, from: terminalBytes)
            XCTAssertEqual(terminal.outcome, .delivered)
            XCTAssertEqual(terminal.recipient_address, fixture.chat.announceAddress)
            XCTAssertEqual(terminal.auto_resume, original.auto_resume)
            XCTAssertNil(terminal.message)
            XCTAssertNil(terminal.options)
            XCTAssertTrue(terminal.valid())
            XCTAssertNil(controller.pending)
            let requests = await fixture.client.requests()
            XCTAssertEqual(requests.map(\.action), [.stage, .check, .release, .check])
            await AnnounceWatch.tick()
            await AnnounceWatch.tick()
            XCTAssertEqual(try Data(contentsOf: fixture.output), bytes)
            XCTAssertEqual(try Data(contentsOf: recordURL), terminalBytes)
            XCTAssertEqual(fixture.chat.messages.filter { $0.role == "user" }.count, 1)
        }
    }

    func testSchemaTwoFinalUsageRefusalKeepsStoredBodyAndWritesZeroBytes() async throws {
        try await withFixture(finalGateReady: false) { fixture in
            let controller = try await admitRestart(fixture)
            await AnnounceWatch.tick()
            let released = await fixture.client.releasedRecord()
            let original = try XCTUnwrap(released)
            let recordURL = fixture.named.appendingPathComponent(original.id + ".json")
            let current = try JSONDecoder().decode(NamedAnnounceRecord.self, from: Data(contentsOf: recordURL))
            XCTAssertEqual(current, original)
            XCTAssertTrue(try Data(contentsOf: fixture.output).isEmpty)
            XCTAssertTrue(fixture.process?.isRunning == true)
            XCTAssertEqual(controller.pending?.phase, .awaitingDelivery)
            let requests = await fixture.client.requests()
            XCTAssertEqual(requests.map(\.action), [.stage, .check, .release, .check],
                           "the negative final usage treatment must reach the real select gate")
            XCTAssertTrue(fixture.chat.messages.filter { $0.role == "user" }.isEmpty)
            await AnnounceWatch.tick()
            XCTAssertTrue(try Data(contentsOf: fixture.output).isEmpty)
            XCTAssertEqual(try JSONDecoder().decode(NamedAnnounceRecord.self,
                from: Data(contentsOf: recordURL)), original)
        }
    }

    func testDurableStoredIntentReattachesToExactTabAndIsClaimedOnce() async throws {
        try await withFixture(finalGateReady: true) { fixture in
            let now = Date()
            let timestamp = ISO8601DateFormatter()
            let binding = ChatLimitResumeSpec.Binding(episode: "reattaching-episode",
                ownerAddress: "codex@00000000-0000-4000-8000-000000000099",
                sessionID: fixture.session, agent: "codex", account: "default",
                rejectedAt: timestamp.string(from: now.addingTimeInterval(-3600)),
                resetAt: timestamp.string(from: now.addingTimeInterval(-1)))
            let spec = ChatLimitResumeSpec(project: fixture.project,
                preferenceKey: fixture.chat.registryPreferenceKey, binding: binding)
            let id = ChatLimitResumeID.forEpisode(binding.episode)
            let backend = fixture.client
            _ = try await backend.perform(.init(action: .release, spec: spec, id: id, lastAssistant: nil))
            let resumed = expectation(description: "fresh tab looked up the exact provider session")
            fixture.chat.limitResumeLookupForTesting = {
                resumed.fulfill()
                return ChatLimitResumeIntent(id: id, spec: spec, outcome: "stored")
            }
            fixture.chat.setLastStartArgsForTesting(commandemPath: "/usr/bin/false",
                project: fixture.project, agent: "codex")
            fixture.chat.setRequestedResumeForTesting(fixture.session)
            try fixture.seedReceiver()
            try fixture.ready()
            await fulfillment(of: [resumed], timeout: 5)
            XCTAssertNotEqual(fixture.chat.announceAddress, binding.ownerAddress)
            XCTAssertEqual(fixture.chat.restoredLimitResumeOwner(binding, id: id), binding.ownerAddress)
            XCTAssertNil(fixture.chat.restoredLimitResumeOwner(binding, id: "unmatched"))
            await AnnounceWatch.tick()

            let recordURL = fixture.named.appendingPathComponent(id + ".json")
            let delivered = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
                guard let bytes = try? Data(contentsOf: recordURL),
                      let record = try? JSONDecoder().decode(NamedAnnounceRecord.self, from: bytes)
                else { return false }
                return record.outcome == .delivered && record.recipient_address == binding.ownerAddress
            }, object: nil)
            await fulfillment(of: [delivered, fixture.exited], timeout: 5)
            let terminal = try Data(contentsOf: recordURL)
            await AnnounceWatch.tick()
            XCTAssertEqual(try Data(contentsOf: recordURL), terminal)
            XCTAssertEqual(try Data(contentsOf: fixture.output).split(separator: 0x0A).count, 1)
            let calls = await backend.requests()
            XCTAssertEqual(calls.map(\.action), [.release, .check])
        }
    }

    func testManualTakeoverCancelsMatchingDurableIntentWhileLookupIsInFlight() async throws {
        try await withFixture(finalGateReady: true) { fixture in
            let now = Date(), timestamp = ISO8601DateFormatter()
            let binding = ChatLimitResumeSpec.Binding(episode: "lookup-takeover-episode",
                ownerAddress: "codex@00000000-0000-4000-8000-000000000099",
                sessionID: fixture.session, agent: "codex", account: "default",
                rejectedAt: timestamp.string(from: now.addingTimeInterval(-3600)),
                resetAt: timestamp.string(from: now.addingTimeInterval(-1)))
            let spec = ChatLimitResumeSpec(project: fixture.project,
                preferenceKey: fixture.chat.registryPreferenceKey, binding: binding)
            let id = ChatLimitResumeID.forEpisode(binding.episode)
            let backend = fixture.client
            _ = try await backend.perform(.init(action: .release, spec: spec, id: id, lastAssistant: nil))
            let lookupStarted = expectation(description: "fresh ready tab began lookup")
            var lookupReply: CheckedContinuation<ChatLimitResumeIntent?, Never>?
            fixture.chat.limitResumeLookupForTesting = {
                await withCheckedContinuation {
                    lookupReply = $0
                    lookupStarted.fulfill()
                }
            }
            fixture.chat.setRequestedResumeForTesting(fixture.session)
            try fixture.seedReceiver()
            try fixture.ready()
            await fulfillment(of: [lookupStarted], timeout: 5)
            let complete = try XCTUnwrap(lookupReply)
            fixture.chat.cancelLimitResume(source: .manualSend)
            complete.resume(returning: .init(id: id, spec: spec, outcome: "stored"))

            let recordURL = fixture.named.appendingPathComponent(id + ".json")
            let cancelled = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
                guard let data = try? Data(contentsOf: recordURL),
                      let record = try? JSONDecoder().decode(NamedAnnounceRecord.self, from: data)
                else { return false }
                return record.outcome == .cancelled
            }, object: nil)
            await fulfillment(of: [cancelled], timeout: 5)
            await AnnounceWatch.tick()
            let calls = await backend.requests()
            XCTAssertEqual(calls.map(\.action), [.release, .cancel],
                               "Manual takeover must cancel the durable intent returned by lookup")
            XCTAssertEqual(calls.last?.cancelSource, .manualSend)
            XCTAssertTrue(try Data(contentsOf: fixture.output).isEmpty)
        }
    }

    func testPriorOwnerSchemaTwoRecordCannotBorrowReplacementTabPipeOrGate() async throws {
        try await withFixture(finalGateReady: true) { fixture in
            try fixture.seedReceiver()
            try fixture.ready()
            XCTAssertTrue(fixture.chat.canAcceptNamedAnnounce)
            let now = Date()
            let foreign = ChatLimitResumeSpec.Binding(episode: "prior-owner-episode",
                ownerAddress: "codex@00000000-0000-4000-8000-000000000099",
                sessionID: "prior-owner-session", agent: "codex", account: "default",
                rejectedAt: ISO8601DateFormatter().string(from: now.addingTimeInterval(-3600)),
                resetAt: ISO8601DateFormatter().string(from: now.addingTimeInterval(-1)))
            let record = NamedAnnounceRecord(schema_version: 2,
                id: ChatLimitResumeID.forEpisode(foreign.episode), name: "auto-prior-owner",
                project: fixture.project, preference_key: fixture.chat.registryPreferenceKey,
                message: "Continue the prior owner's synthetic task.", from: nil, from_project: nil,
                options: nil, created_at: NamedAnnounceRecord.stamp(now),
                expires_at: NamedAnnounceRecord.stamp(now.addingTimeInterval(7 * 24 * 3600)),
                outcome: .stored, resolved_at: nil, recipient_address: nil, auto_resume: foreign)
            guard record.valid() else { throw Invalid.record }
            let bytes = try JSONEncoder().encode(record)
            let recordURL = fixture.named.appendingPathComponent(record.id + ".json")
            guard FileManager.default.createFile(atPath: recordURL.path, contents: bytes,
                attributes: [.posixPermissions: 0o600]) else { throw Invalid.record }
            XCTAssertNotEqual(foreign.ownerAddress, fixture.chat.announceAddress)
            XCTAssertEqual(ChatRegistry.shared.runningChats(for: fixture.project).count, 1)
            await AnnounceWatch.tick()
            XCTAssertEqual(try Data(contentsOf: recordURL), bytes)
            XCTAssertTrue(try Data(contentsOf: fixture.output).isEmpty)
            XCTAssertTrue(fixture.chat.messages.filter { $0.role == "user" }.isEmpty)
            let requests = await fixture.client.requests()
            XCTAssertTrue(requests.isEmpty, "a replacement owner may not even borrow a final usage check")
        }
    }
}

private actor LimitNamedPipelineClient {
    private let named: URL
    private let finalGateReady: Bool
    private var recorded: [ChatLimitResumeRequest] = []
    private var checks = 0
    private var released: NamedAnnounceRecord?

    init(named: URL, finalGateReady: Bool) {
        self.named = named; self.finalGateReady = finalGateReady
    }

    func requests() -> [ChatLimitResumeRequest] { recorded }
    func releasedRecord() -> NamedAnnounceRecord? { released }

    func perform(_ request: ChatLimitResumeRequest) async throws -> ChatLimitResumeReply {
        recorded.append(request)
        let id = request.id ?? ChatLimitResumeID.forEpisode(request.spec.binding.episode)
        switch request.action {
        case .stage:
            return reply(id: id, outcome: "pending")
        case .check:
            checks += 1
            return reply(id: id, ready: checks == 1 || finalGateReady, outcome: released == nil ? "pending" : "stored")
        case .release:
            let now = Date()
            let record = NamedAnnounceRecord(schema_version: 2, id: id, name: "auto-pipeline",
                project: request.spec.project, preference_key: request.spec.preferenceKey,
                message: "Continue the bounded synthetic task.", from: nil, from_project: nil,
                options: nil, created_at: NamedAnnounceRecord.stamp(now),
                expires_at: NamedAnnounceRecord.stamp(now.addingTimeInterval(7 * 24 * 3600)),
                outcome: .stored, resolved_at: nil, recipient_address: nil, auto_resume: request.spec.binding)
            guard record.valid(), FileManager.default.createFile(
                atPath: named.appendingPathComponent(id + ".json").path,
                contents: try JSONEncoder().encode(record), attributes: [.posixPermissions: 0o600]) else {
                throw CocoaError(.fileWriteUnknown)
            }
            released = record
            return reply(id: id, ready: true, outcome: "stored")
        case .cancel:
            // Only cleanup of this synthetic backend's own unclaimed note.
            if var record = released,
               let data = try? Data(contentsOf: named.appendingPathComponent(id + ".json")),
               let current = try? JSONDecoder().decode(NamedAnnounceRecord.self, from: data),
               current.outcome == .stored {
                record.message = nil; record.options = nil
                record.outcome = .cancelled
                record.resolved_at = NamedAnnounceRecord.stamp(max(Date(), record.createdDate ?? .distantPast))
                try JSONEncoder().encode(record).write(to: named.appendingPathComponent(id + ".json"))
            }
            return reply(id: id, outcome: "cancelled")
        }
    }

    private func reply(id: String, ready: Bool = false, outcome: String) -> ChatLimitResumeReply {
        ChatLimitResumeReply(schemaVersion: 1,
            result: .init(id: id, name: nil, ready: ready,
                          reason: "synthetic pipe fixture result", outcome: outcome, expiresAt: nil))
    }
}

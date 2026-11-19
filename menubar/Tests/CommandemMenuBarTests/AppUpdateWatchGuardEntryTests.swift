import AppKit
import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

private final class RelaunchGuardLogBox: @unchecked Sendable {
    private let lock = NSLock()
    private var rows: [String] = []
    func append(_ row: String) { lock.lock(); rows.append(row); lock.unlock() }
    var lines: [String] { lock.lock(); defer { lock.unlock() }; return rows }
}

/// Drives the real AppUpdateWatch.relaunch() entry and real registry teardown.
/// Hooks intercept only descendant observation, prompt presentation, external
/// relaunch launch, and logging. No app is terminated/reopened, no modal alert
/// is displayed, and the only process is an owned local cat stand-in proxy.
@MainActor
final class AppUpdateWatchGuardEntryTests: XCTestCase {
    private enum FixtureError: Error { case admission, drain }
    @MainActor private final class Fixture {
        var prompts: [[RelaunchGuardChat]] = []
        var answers: [@MainActor (Bool) -> Void] = []
        var descendantRequests: [[Int32]] = []
        var launches = 0
        var children: [(Process, Pipe)] = []
        var ownedBridgeRoots: [URL] = []
        let logs = RelaunchGuardLogBox()
        let project = "synthetic-relaunch-" + UUID().uuidString
        let namespace = "synthetic-relaunch-private-namespace-" + UUID().uuidString

        func chat(agent: String, busy: Bool, live: Bool, transportBridge: Bool = false) throws -> CommandemChat {
            let chat = ChatRegistry.shared.chat(project: project, key: namespace, agent: agent)
            chat.busy = busy
            if live {
                let process = Process()
                let input = Pipe()
                if transportBridge {
                    let root = FileManager.default.temporaryDirectory.appendingPathComponent("relaunch-bridge-" + UUID().uuidString, isDirectory: true)
                    try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                            attributes: [.posixPermissions: 0o700])
                    ownedBridgeRoots.append(root)
                    let script = root.appendingPathComponent("simulated-bridge")
                    try "#!/bin/sh\nexec /bin/cat\n".write(to: script, atomically: false, encoding: .utf8)
                    try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
                    process.executableURL = script
                    // Immutable launch intent matches both real bridge builders.
                    // The owned script ignores these args; this is no real host.
                    process.arguments = ["chat", "--transport=unix-v1", "--transport-attach"]
                } else {
                    process.executableURL = URL(fileURLWithPath: "/bin/cat")
                }
                process.standardInput = input
                process.standardOutput = FileHandle.nullDevice
                process.standardError = FileHandle.nullDevice
                try process.run()
                children.append((process, input))
                chat.testSeedTransportCapableProcess(process, transportDir: "",
                                                     stdin: input.fileHandleForWriting)
                guard process.isRunning else { throw FixtureError.admission }
            }
            XCTAssertEqual(chat.registryAgent, agent)
            XCTAssertEqual(chat.busy, busy)
            XCTAssertEqual(chat.isRunning, live)
            XCTAssertTrue(chat.mentionTurns.isEmpty)
            return chat
        }

        func answer(_ accepted: Bool) {
            let pending = answers
            answers.removeAll()
            for completion in pending { completion(accepted) }
        }

        func contains(_ chat: CommandemChat) -> Bool {
            ChatRegistry.shared.allChats().contains { $0.chat === chat }
        }
    }

    private func waitUntil(seconds: TimeInterval = 4, _ predicate: () -> Bool) async -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + seconds
        while !predicate() && ProcessInfo.processInfo.systemUptime < deadline {
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        return predicate()
    }

    private func withFixture(_ body: (Fixture) async throws -> Void) async throws {
        let name = "commandem-test-relaunch-guard-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        let oldDefaults = TestPrefsOverride.active
        let oldRecovery = LiveChatRelaunchRecovery.active
        let oldEffects = AppUpdateWatch.guardEffectsForTesting
        let oldProgress = RelaunchProgress.shared.inProgress
        let oldWaiting = RelaunchProgress.shared.waitingChats
        guard !oldProgress else {
            XCTFail("INSTRUMENT_INVALID: another relaunch is already in progress in this test worker")
            throw FixtureError.admission
        }
        LiveChatRelaunchRecovery.active = nil
        TestPrefsOverride.active = defaults
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        ChatRegistry.shared.forceFinishQuit()
        ChatRegistry.shared.stopAll()
        RelaunchProgress.shared.inProgress = false
        RelaunchProgress.shared.waitingChats = 0
        let fixture = Fixture()
        let logs = fixture.logs
        AppUpdateWatch.guardEffectsForTesting = RelaunchGuardEffects(
            descendants: { pids in
                fixture.descendantRequests.append(pids)
                return Dictionary(uniqueKeysWithValues: pids.map { ($0, 0) })
            },
            confirm: { chats, completion in
                fixture.prompts.append(chats)
                fixture.answers.append(completion)
            },
            launch: { fixture.launches += 1; return false },
            log: { logs.append($0) })

        var bodyError: Error?
        do { try await body(fixture) } catch { bodyError = error }
        // Baseline RED can already have removed the registry and armed a
        // bounded quit timer. Drain it while the harmless launch hook is STILL
        // installed; restoring hooks first could later terminate XCTest.
        fixture.answer(false)
        ChatRegistry.shared.forceFinishQuit()
        ChatRegistry.shared.stopAll()
        for (child, input) in fixture.children {
            try? input.fileHandleForWriting.close()
            if child.isRunning { child.terminate() }
        }
        let drained = await waitUntil { !RelaunchProgress.shared.inProgress
            && fixture.children.allSatisfy { !$0.0.isRunning } }
        if !drained {
            for (child, _) in fixture.children where child.isRunning { kill(child.processIdentifier, SIGKILL) }
        }
        let joined = await waitUntil(seconds: 2) { !RelaunchProgress.shared.inProgress
            && fixture.children.allSatisfy { !$0.0.isRunning } }
        guard joined else {
            XCTFail("INSTRUMENT_INVALID: owned relaunch callbacks/process did not drain; safe hooks retained")
            throw FixtureError.drain
        }
        // Remove only fixture-owned files, after every child has drained.
        for root in fixture.ownedBridgeRoots {
            do { try FileManager.default.removeItem(at: root) }
            catch { XCTFail("INSTRUMENT_INVALID: owned simulated-bridge files did not clean up: \(error)") }
        }
        // Let an answered confirmation's actor continuation retire before the
        // explicit reset. No real helper can be reached during this barrier.
        await Task.yield()
        await Task.yield()
        AppUpdateWatch.resetGuardForTesting()
        AppUpdateWatch.guardEffectsForTesting = oldEffects
        RelaunchProgress.shared.inProgress = oldProgress
        RelaunchProgress.shared.waitingChats = oldWaiting
        LiveChatRelaunchRecovery.active = oldRecovery
        TestPrefsOverride.active = oldDefaults
        defaults.removePersistentDomain(forName: name)
        if let bodyError { throw bodyError }
    }

    private func firstPress(_ fixture: Fixture) async {
        AppUpdateWatch.relaunch()
        let observed = await waitUntil { !fixture.prompts.isEmpty || fixture.launches > 0
            || RelaunchProgress.shared.inProgress }
        XCTAssertTrue(observed, "Actual entry must reach either the guard or original teardown")
    }

    func testQueuedResendWithBusyFalseAsksBeforeStoppingOwnedProxy() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "codex", busy: false, live: true)
            let queued = "SYNTHETIC_QUEUED_TURN_CONTENT_CANARY"
            chat.pendingResend = queued
            XCTAssertFalse(chat.busy)
            XCTAssertFalse(chat.tierRoutingPending)
            XCTAssertNil(chat.quotaHold)
            await firstPress(fixture)
            XCTAssertEqual(fixture.prompts.count, 1,
                           "SEMANTIC_RED: an actionable queued resend is work even before busy becomes true")
            XCTAssertEqual(fixture.prompts.first?.first?.busy, true,
                           "Capture queued work as a content-free flag, without changing chat.busy")
            XCTAssertFalse(chat.busy)
            XCTAssertTrue(fixture.contains(chat), "Queue admission must precede real registry teardown")
            XCTAssertTrue(fixture.children[0].0.isRunning, "The queued turn's proxy must remain intact")
            XCTAssertEqual(chat.pendingResend, queued)
            XCTAssertEqual(fixture.launches, 0)
            for line in fixture.logs.lines { XCTAssertFalse(line.contains(queued)) }
            fixture.answer(false)
            await Task.yield()
            XCTAssertTrue(fixture.contains(chat))
            XCTAssertTrue(fixture.children[0].0.isRunning)
            XCTAssertEqual(fixture.launches, 0)
        }
    }

    func testUnarmedHeldItemWithBusyFalseDoesNotBecomeQueuedWork() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "codex", busy: false, live: true)
            chat.testSetHeldSends([.init(id: UUID(), text: "SYNTHETIC_HELD_NOT_ARMED",
                                       images: [], wire: nil, roadmapRef: nil)])
            XCTAssertEqual(chat.heldCount, 1)
            XCTAssertNil(chat.pendingResend)
            XCTAssertNil(chat.quotaHold)
            XCTAssertFalse(chat.tierRoutingPending)
            XCTAssertFalse(chat.busy)
            await firstPress(fixture)
            let launched = await waitUntil { fixture.launches == 1 }
            XCTAssertTrue(launched)
            XCTAssertEqual(fixture.prompts.count, 0,
                           "A local held item without a dispatch commitment is not active queued work")
            XCTAssertFalse(fixture.contains(chat))
        }
    }

    func testEmptyPendingResendWithBusyFalseIsNoActionableTurn() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "codex", busy: false, live: true)
            chat.pendingResend = ""
            XCTAssertFalse(chat.busy)
            await firstPress(fixture)
            let launched = await waitUntil { fixture.launches == 1 }
            XCTAssertTrue(launched)
            XCTAssertEqual(fixture.prompts.count, 0)
            XCTAssertFalse(fixture.contains(chat))
        }
    }

    func testDeliveredRoutingAndRouteQueueAskWhileChatBusyIsFalse() async throws {
        for routing in [true, false] {
            try await withFixture { fixture in
                let chat = try fixture.chat(agent: "codex", busy: false, live: true)
                chat.testSeedRelaunchQueueFacts(routing: routing, routedQueue: !routing)
                XCTAssertEqual(chat.testRelaunchQueueFacts.routing, routing)
                XCTAssertEqual(chat.testRelaunchQueueFacts.queued, routing ? 0 : 1)
                XCTAssertFalse(chat.busy)
                await firstPress(fixture)
                XCTAssertEqual(fixture.prompts.count, 1, "SEMANTIC_RED: delivered queued routing work requires confirmation")
                XCTAssertEqual(fixture.prompts.first?.first?.busy, true)
                XCTAssertFalse(chat.busy)
                XCTAssertTrue(fixture.contains(chat))
                XCTAssertTrue(fixture.children[0].0.isRunning)
                XCTAssertEqual(fixture.launches, 0)
            }
        }
    }

    func testDeliveredArmedHeldQueueAsksWhileChatBusyIsFalse() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "codex", busy: false, live: true)
            chat.testSetHeldSends([.init(id: UUID(), text: "SYNTHETIC_ARMED_HELD", images: [], wire: nil, roadmapRef: nil)])
            chat.testSeedRelaunchQueueFacts(armedHeld: true)
            XCTAssertEqual(chat.heldCount, 1)
            XCTAssertTrue(chat.testRelaunchQueueFacts.armedHeld)
            XCTAssertFalse(chat.busy)
            await firstPress(fixture)
            XCTAssertEqual(fixture.prompts.count, 1, "SEMANTIC_RED: ready-drain commitment requires confirmation")
            XCTAssertEqual(fixture.prompts.first?.first?.busy, true)
            XCTAssertFalse(chat.busy)
            XCTAssertTrue(fixture.contains(chat))
            XCTAssertTrue(fixture.children[0].0.isRunning)
            XCTAssertEqual(fixture.launches, 0)
        }
    }

    func testLimitAndPrivacyBlockedReadyQueuesRemainHealthyIdleOpposites() async throws {
        for limit in [true, false] {
            for armedHeld in [true, false] {
                try await withFixture { fixture in
                    let chat = try fixture.chat(agent: "codex", busy: false, live: true)
                    if armedHeld {
                        chat.testSetHeldSends([.init(id: UUID(), text: "SYNTHETIC_BLOCKED_HELD", images: [], wire: nil, roadmapRef: nil)])
                    } else { chat.pendingResend = "SYNTHETIC_BLOCKED_RESEND" }
                    chat.testSeedRelaunchQueueFacts(armedHeld: armedHeld, limitBlocked: limit, privacyBlocked: !limit)
                    XCTAssertEqual(chat.testRelaunchQueueFacts.limitBlocked, limit)
                    XCTAssertEqual(chat.testRelaunchQueueFacts.privacyBlocked, !limit)
                    XCTAssertEqual(chat.testRelaunchQueueFacts.armedHeld, armedHeld)
                    XCTAssertFalse(chat.busy)
                    await firstPress(fixture)
                    let launched = await waitUntil { fixture.launches == 1 }
                    XCTAssertTrue(launched)
                    XCTAssertEqual(fixture.prompts.count, 0, "Suppressed ready text is not an actionable queue")
                }
            }
        }
    }

    func testDeliveredUnacceptedDraftsRemainHealthyIdleOpposites() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "codex", busy: false, live: true)
            chat.pendingDraft = "SYNTHETIC_COMPOSER_DRAFT"
            chat.restoredUnsent = [.init(text: "SYNTHETIC_UNACCEPTED_RESTORE", images: [], wire: nil, roadmapRef: nil)]
            chat.testSeedRelaunchQueueFacts(decisionDraft: true)
            XCTAssertTrue(chat.testRelaunchQueueFacts.decisionDraft)
            XCTAssertEqual(chat.testRelaunchQueueFacts.queued, 0)
            XCTAssertFalse(chat.tierRoutingPending)
            XCTAssertFalse(chat.busy)
            await firstPress(fixture)
            let launched = await waitUntil { fixture.launches == 1 }
            XCTAssertTrue(launched)
            XCTAssertEqual(fixture.prompts.count, 0, "Unaccepted draft/decision state is not submitted work")
        }
    }

    func testBusyStoppedChatBlocksFirstPressBeforeRegistryTeardown() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "codex", busy: true, live: false)
            await firstPress(fixture)
            XCTAssertEqual(fixture.prompts.count, 1, "SEMANTIC_RED: busy does not require a live proxy")
            XCTAssertTrue(fixture.contains(chat), "First press must not consume the real registry")
            XCTAssertTrue(chat.busy)
            XCTAssertFalse(RelaunchProgress.shared.inProgress, "Quit starts only after explicit confirmation")
            XCTAssertEqual(fixture.launches, 0)
            if let row = fixture.prompts.first?.first {
                XCTAssertTrue(row.busy)
                XCTAssertFalse(row.live)
                XCTAssertFalse(row.willDetach)
            }
        }
    }

    func testIdleLiveCodexWithKnownZeroChildrenProceedsWithoutConfirmation() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "codex", busy: false, live: true)
            let pid = try XCTUnwrap(fixture.children.first?.0.processIdentifier)
            await firstPress(fixture)
            let launched = await waitUntil { fixture.launches == 1 }
            XCTAssertTrue(launched)
            XCTAssertEqual(fixture.prompts.count, 0, "A live proxy alone is not active Codex work")
            XCTAssertTrue(fixture.descendantRequests.contains { $0.contains(pid) },
                          "Known-zero child observation must be delivered for the actual proxy PID")
            XCTAssertFalse(fixture.contains(chat), "Safe path must still execute real registry teardown")
        }
    }

    func testIdleLiveClaudeWithKnownZeroChildrenProceedsWithoutConfirmation() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "claude", busy: false, live: true)
            let pid = try XCTUnwrap(fixture.children.first?.0.processIdentifier)
            await firstPress(fixture)
            let launched = await waitUntil { fixture.launches == 1 }
            XCTAssertTrue(launched)
            XCTAssertEqual(fixture.prompts.count, 0, "A live proxy alone is not observed Claude work")
            XCTAssertTrue(fixture.descendantRequests.contains { $0.contains(pid) },
                          "Known-zero child observation must reach the actual proxy")
            XCTAssertFalse(fixture.contains(chat), "Safe path still executes real registry teardown")
        }
    }

    func testCancelKeepsActualRegistryAndLiveProxyIntact() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "claude", busy: true, live: true)
            await firstPress(fixture)
            XCTAssertEqual(fixture.answers.count, 1, "Actual guard must provide the production confirmation callback")
            fixture.answer(false)
            await Task.yield()
            XCTAssertTrue(fixture.contains(chat))
            XCTAssertTrue(fixture.children[0].0.isRunning)
            XCTAssertEqual(fixture.launches, 0)
            XCTAssertFalse(RelaunchProgress.shared.inProgress)
        }
    }

    func testExplicitConfirmationProceedsThroughActualTeardownAndHelperOnce() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "claude", busy: true, live: true)
            await firstPress(fixture)
            XCTAssertEqual(fixture.answers.count, 1, "SEMANTIC_RED: first press must wait for an actual confirmation")
            XCTAssertEqual(fixture.launches, 0)
            fixture.answer(true)
            let launched = await waitUntil { fixture.launches == 1 && !fixture.children[0].0.isRunning }
            XCTAssertTrue(launched)
            XCTAssertFalse(fixture.contains(chat))
            XCTAssertFalse(fixture.children[0].0.isRunning)
            XCTAssertEqual(fixture.launches, 1)
        }
    }

    func testStoppedTransportBridgeAsksWhenProviderTreeIsUnobservable() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "codex", busy: false, live: true, transportBridge: true)
            let (bridge, input) = try XCTUnwrap(fixture.children.first)
            chat.testSeedTransportCapableProcess(bridge, transportDir: "fixture-transport",
                                                 stdin: input.fileHandleForWriting)
            TestPrefsOverride.defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
            let row = try XCTUnwrap(ChatRegistry.shared.relaunchGuardChats().first)
            XCTAssertTrue(row.live)
            XCTAssertFalse(row.willDetach)
            XCTAssertNil(row.pid, "an attach bridge PID is not the separate host's provider subtree")
            await firstPress(fixture)
            XCTAssertEqual(fixture.prompts.count, 1, "unobservable stopped transport work requires a decision")
            XCTAssertTrue(fixture.prompts.first?.contains { $0.workUncertain } == true)
            XCTAssertEqual(fixture.launches, 0)
            XCTAssertTrue(fixture.contains(chat)); XCTAssertTrue(bridge.isRunning)
            fixture.answer(false)
            await Task.yield()
            XCTAssertTrue(bridge.isRunning); XCTAssertEqual(fixture.launches, 0)
        }
    }

    func testDetachingTransportBridgeRemainsSafeWithoutAProviderCensusRoot() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "codex", busy: false, live: true, transportBridge: true)
            let (bridge, input) = try XCTUnwrap(fixture.children.first)
            chat.testSeedTransportCapableProcess(bridge, transportDir: "fixture-transport",
                                                 stdin: input.fileHandleForWriting)
            XCTAssertEqual(Array((bridge.arguments ?? []).prefix(3)), ["chat", "--transport=unix-v1", "--transport-attach"])
            TestPrefsOverride.defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
            let row = try XCTUnwrap(ChatRegistry.shared.relaunchGuardChats().first)
            XCTAssertTrue(row.live); XCTAssertTrue(row.willDetach)
            await firstPress(fixture)
            let finished = await waitUntil { fixture.launches == 1 && !bridge.isRunning }
            XCTAssertTrue(finished, "owned simulated bridge must finish through stdin EOF; helper is intercepted")
            XCTAssertEqual(fixture.prompts.count, 0)
            XCTAssertFalse(fixture.contains(chat))
        }
    }

    func testStaleTransportDirectoryCannotExemptPlainStdioProcess() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "codex", busy: false, live: true)
            let (plain, input) = try XCTUnwrap(fixture.children.first)
            chat.testSeedTransportCapableProcess(plain, transportDir: "stale-fixture-transport",
                                                 stdin: input.fileHandleForWriting)
            TestPrefsOverride.defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
            XCTAssertNotEqual(Array((plain.arguments ?? []).prefix(3)), ["chat", "--transport=unix-v1", "--transport-attach"])
            let row = try XCTUnwrap(ChatRegistry.shared.relaunchGuardChats().first)
            XCTAssertTrue(row.live)
            XCTAssertFalse(row.willDetach, "recorded directory alone cannot prove current bridge launch intent")
            await firstPress(fixture)
            XCTAssertEqual(fixture.prompts.count, 1)
            XCTAssertTrue(fixture.prompts.first?.contains { $0.workUncertain } == true)
            XCTAssertEqual(fixture.launches, 0)
            XCTAssertTrue(fixture.contains(chat)); XCTAssertTrue(plain.isRunning)
            fixture.answer(false)
            await Task.yield()
            XCTAssertTrue(plain.isRunning)
        }
    }

    func testGuardLogLineExcludesSyntheticChatContentAndRawNamespace() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "claude", busy: false, live: true)
            let content = "SYNTHETIC_PRIVATE_CHAT_CONTENT_CANARY"
            chat.messages = [.init(role: "user", text: content)]
            chat.pendingResend = content
            chat.lastError = content
            await firstPress(fixture)
            let lines = fixture.logs.lines.filter { $0.hasPrefix("relaunch-work id=") }
            XCTAssertFalse(lines.isEmpty, "The actual guard decision must emit its content-free row")
            for line in lines {
                for forbidden in [content, fixture.project, fixture.namespace] {
                    XCTAssertFalse(line.contains(forbidden), "Guard logs must not copy chat content or raw identity")
                }
                XCTAssertTrue(line.contains("busy=1"), "The queued resend is committed work even while chat.busy is false")
                XCTAssertTrue(line.contains("live=1"))
            }
        }
    }

    func testRuntimeMirrorTracksBusyProcessesAndNestedMentions() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "codex", busy: false, live: true)
            let initial = try XCTUnwrap(RelaunchChatInventory.observedSnapshot())
            XCTAssertEqual(initial.count, 1)
            XCTAssertTrue(initial[0].live)
            XCTAssertEqual(initial[0].agent, "codex")
            XCTAssertEqual(initial[0].label, "")
            chat.busy = true
            XCTAssertEqual(RelaunchChatInventory.observedSnapshot()?.first?.busy, true)
            chat.busy = false
            XCTAssertEqual(RelaunchChatInventory.observedSnapshot()?.first?.busy, false)
            let mention = CommandemChat()
            chat.mentionTurns["fixture"] = mention
            mention.busy = true
            let withMention = try XCTUnwrap(RelaunchChatInventory.observedSnapshot())
            XCTAssertEqual(withMention.count, 2)
            XCTAssertTrue(withMention.contains { $0.busy })
            chat.mentionTurns.removeAll()
            XCTAssertEqual(RelaunchChatInventory.observedSnapshot()?.count, 1)
            ChatRegistry.shared.stopAll()
            XCTAssertEqual(RelaunchChatInventory.observedSnapshot()?.count, 0)
        }
    }

    func testRepeatedRelaunchRequestsCannotSubstituteForConfirmation() async throws {
        try await withFixture { fixture in
            let chat = try fixture.chat(agent: "claude", busy: true, live: true)
            await firstPress(fixture)
            AppUpdateWatch.relaunch()
            AppUpdateWatch.relaunch()
            await Task.yield()
            XCTAssertEqual(fixture.prompts.count, 1)
            XCTAssertEqual(fixture.launches, 0)
            XCTAssertTrue(chat.isRunning)
        }
    }

    func testActualLogWriterPersistsOnlyContentFreeAssessment() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let url = root.appendingPathComponent("log")
        let row = RelaunchGuardChat(id: "private-id-canary", label: "private-title-canary",
                                   agent: "claude", busy: true, live: true, pid: 123, willDetach: false)
        AppUpdateWatch.writeNote(RelaunchWorkGuard.logLine(chat: row, descendants: [123: 2]), to: url)
        let written = try String(contentsOf: url, encoding: .utf8)
        XCTAssertTrue(written.contains("kind=stop"))
        XCTAssertTrue(written.contains("descendants=2"))
        XCTAssertFalse(written.contains("private-id-canary"))
        XCTAssertFalse(written.contains("private-title-canary"))
    }

    func testLargeChatInventoryKeepsConfirmationWithinABoundedWindow() throws {
        let rows = (0..<200).map { index in
            RelaunchGuardChat(id: "fixture-\(index)", label: "Harbor project · Chat \(index)",
                              agent: "claude", busy: false, live: true, pid: nil, willDetach: false)
        }
        let alert = AppUpdateWatch.relaunchConfirmationAlert(chats: rows)
        alert.layout()
        XCTAssertLessThanOrEqual(alert.window.frame.height, 600,
                                 "Owner has 100+ projects; the decision must remain reachable")
        let list = try XCTUnwrap(alert.accessoryView as? NSScrollView)
        let text = try XCTUnwrap(list.documentView as? NSTextView)
        XCTAssertTrue(list.hasVerticalScroller)
        XCTAssertTrue(text.string.contains("Chat 0"))
        XCTAssertTrue(text.string.contains("and 150 more"))
        XCTAssertGreaterThan(text.frame.height, list.contentView.bounds.height)
    }

    func testActualConfirmationAlertDefaultsToCancelWithoutShowingIt() throws {
        let alert = AppUpdateWatch.relaunchConfirmationAlert(chats: [
            .init(id: "synthetic", label: "Synthetic chat", agent: "claude", busy: false,
                  live: true, pid: nil, willDetach: false)
        ])
        XCTAssertEqual(alert.alertStyle, .warning)
        XCTAssertEqual(alert.buttons.count, 2)
        XCTAssertEqual(alert.buttons.first?.title, "Not now")
        XCTAssertTrue(alert.buttons.dropFirst().allSatisfy { $0.title.contains("Relaunch") })
        XCTAssertFalse(alert.buttons.dropFirst().contains { $0.keyEquivalent == "\r" },
                       "Return must not silently confirm a destructive relaunch")
        alert.layout()
        let content = try XCTUnwrap(alert.window.contentView)
        for button in alert.buttons {
            XCTAssertTrue(content.bounds.contains(button.convert(button.bounds, to: content)))
            XCTAssertGreaterThanOrEqual(button.bounds.width, button.fittingSize.width)
        }
        // Deliberately no runModal/beginSheet/orderFront/activation.
    }
}

import Darwin
import Foundation
import Observation
import XCTest
@testable import CommandemMenuBar

// Handler/controller integration with synthetic transport only. This does not
// verify a real provider, mailbox pipe write, or elapsed wall-clock timer.
// The canonical global mirror and tab opt-outs intentionally survive appearance
// Reset: resetting appearance must not reactivate automatic provider spend.
@MainActor
final class ChatLimitResumeIntegrationTests: XCTestCase {
    private enum Invalid: Error { case fixture, phase, request, deadline }

    @MainActor private final class Fixture {
        let chat = CommandemChat()
        let client = ChatLimitIntegrationClient()
        let session = "fixture-session-" + UUID().uuidString.lowercased()
        let reset = Date().addingTimeInterval(3600)
        var restarts: [ChatLimitResumeSpec] = []

        init() throws {
            chat.registryProject = "Fixture"
            chat.registryPreferenceKey = "Fixture\u{1}tab:integration"
            chat.registryAgent = "claude"
            chat.setLastStartArgsForTesting(commandemPath: "/usr/bin/false", project: "Fixture", agent: "claude")
            chat.setSessionIDForTesting(session)
            let client = self.client
            chat.limitResumeClientForTesting = ChatLimitResumeClient { try await client.perform($0) }
            chat.limitResumeRestartForTesting = { [weak self] spec in
                self?.restarts.append(spec)
                return true // Admission witness only; never start a process.
            }
            try event(["event": "hello", "provider": "claude", "account": "default", "resumed": session])
            guard chat.processIdentifierForTesting == nil, !KillSentinel.active else { throw Invalid.fixture }
        }

        func event(_ fields: [String: Any]) throws {
            chat.handle(try JSONSerialization.data(withJSONObject: fields))
        }

        func reject() throws {
            guard reset > Date() else { throw Invalid.deadline }
            chat.busy = true
            try event(["event": "ratelimit", "rate_status": "rejected", "rate_type": "five_hour",
                       "resets_at": ISO8601DateFormatter().string(from: reset), "overage": false])
        }
    }

    @MainActor private final class PhaseObserver {
        let controller: ChatLimitResumeController
        let wanted: ChatLimitResumeController.Phase?
        let arrived: XCTestExpectation
        private var finished = false

        init(_ controller: ChatLimitResumeController, wanted: ChatLimitResumeController.Phase?,
             arrived: XCTestExpectation) {
            self.controller = controller; self.wanted = wanted; self.arrived = arrived
        }

        func arm() {
            guard !finished else { return }
            if controller.pending?.phase == wanted {
                finished = true
                arrived.fulfill()
                return
            }
            withObservationTracking { _ = controller.pending } onChange: { [weak self] in
                Task { @MainActor [weak self] in self?.arm() }
            }
        }
    }

    private func withFixture(_ body: (Fixture, UserDefaults) async throws -> Void) async throws {
        let suite = "limit-resume-integration-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(suite, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let previousDefaults = TestPrefsOverride.active
        let previousJournal = InteractionEventJournal.pathOverride
        let variables = ["COMMANDEM_HOME": root.path, "POLARIS_HOME": root.path,
                         "COMMANDEM_SUPPORT_DIR": root.path, "POLARIS_SUPPORT_DIR": root.path,
                         "COMMANDEM_AGENT_RUN": "", "COMMANDEM_PLUGIN": "",
                         "COMMANDEM_NO_DOTENV": "1", "COMMANDEM_CLAUDE_BIN": "/usr/bin/false",
                         "COMMANDEM_CODEX_BIN": "/usr/bin/false", "COMMANDEM_GEMINI_BIN": "/usr/bin/false"]
        let previousEnvironment = variables.keys.map { key in (key, getenv(key).map { String(cString: $0) }) }
        for (key, value) in variables { setenv(key, value, 1) }
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("events.jsonl")
        defaults.set(false, forKey: ChatAutoContinuePrefs.defaultOnKey)
        defaults.set(false, forKey: ChatLifecyclePrefs.sendAtResetKey)
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = previousJournal
            TestPrefsOverride.active = previousDefaults
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in previousEnvironment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
            try? FileManager.default.removeItem(at: root)
        }
        guard CommandemSupportDir.resolved.standardizedFileURL == root.standardizedFileURL else { throw Invalid.fixture }
        let fixture = try Fixture()
        func close() async {
            await fixture.client.close()
            fixture.chat.cancelLimitResume()
            if let controller = fixture.chat.limitResumeController { await controller.cancel() }
            fixture.chat.releaseQuotaHold(dispatch: false)
            fixture.chat.autoContinue = false
            fixture.chat.stop()
        }
        do { try await body(fixture, defaults) }
        catch { await close(); throw error }
        await close()
    }

    private func waitRequest(_ client: ChatLimitIntegrationClient, _ action: ChatLimitResumeRequest.Action,
                             count: Int = 1) async throws {
        let arrived = expectation(description: "actual handler requested \(action)")
        await client.observe(action, count: count, arrived: arrived)
        await fulfillment(of: [arrived], timeout: 5)
        let requests = await client.requests()
        guard requests.filter({ $0.action == action }).count >= count else { throw Invalid.request }
    }

    private func waitPhase(_ controller: ChatLimitResumeController,
                           _ phase: ChatLimitResumeController.Phase?) async throws {
        let arrived = expectation(description: "actual controller reaches \(String(describing: phase))")
        let observer = PhaseObserver(controller, wanted: phase, arrived: arrived)
        observer.arm()
        await fulfillment(of: [arrived], timeout: 5)
        withExtendedLifetime(observer) {}
        guard controller.pending?.phase == phase else { throw Invalid.phase }
    }

    private func stage(_ fixture: Fixture) async throws -> ChatLimitResumeController {
        try fixture.reject()
        XCTAssertNotNil(fixture.chat.quotaHold)
        XCTAssertFalse(fixture.chat.busy)
        XCTAssertNil(fixture.chat.pendingResend)
        let controller = try XCTUnwrap(fixture.chat.limitResumeController,
                                      "INSTRUMENT_INVALID: real rejected handler never installed its controller")
        try await waitRequest(fixture.client, .stage)
        try await waitPhase(controller, .pending)
        return controller
    }

    func testRelaunchTeardownDoesNotCancelPendingOrReleasedResume() async throws {
        for released in [false, true] {
            try await withFixture { fixture, _ in
                let controller = try await stage(fixture)
                if released {
                    await fixture.client.setCheck(.ready)
                    await fixture.chat.tickLimitResume(now: fixture.reset.addingTimeInterval(1))
                    XCTAssertEqual(controller.pending?.phase, .waitingForProvider)
                    let requests = await fixture.client.requests()
                    let stage = try XCTUnwrap(requests.first { $0.action == .stage })
                    let id = try XCTUnwrap(controller.pending?.recordID)
                    await controller.providerReady(spec: stage.spec, id: id, lastAssistant: nil)
                    try await waitRequest(fixture.client, .release)
                    try await waitPhase(controller, .awaitingDelivery)
                }

                let cancelled = expectation(description: "relaunch teardown must leave the mailbox intent live")
                cancelled.isInverted = true
                await fixture.client.observe(.cancel, count: 1, arrived: cancelled)
                fixture.chat.stop(preserveRelaunchSnapshot: true)
                await fulfillment(of: [cancelled], timeout: 0.5)
                let requests = await fixture.client.requests()
                XCTAssertFalse(requests.contains { $0.action == .cancel },
                               "relaunch must preserve the \(released ? "released" : "pending") intent")
                XCTAssertEqual(requests.filter { $0.action == .stage }.count, 1)
            }
        }
    }

    // Mission m-e0113534: a turn claude started itself (task notifications from
    // background agents) is open at the provider but never marked busy by an app
    // send. A limit that ends it must still stage the resume.
    private func limitError(_ fixture: Fixture) throws {
        fixture.chat.rateLimit = .init(status: "rejected", type: "five_hour", resetsAt: fixture.reset, overage: false)
        try fixture.event(["event": "error", "message": "You've hit your usage limit."])
    }

    private func stageCount(_ fixture: Fixture) async -> Int {
        await fixture.client.requests().filter { $0.action == .stage }.count
    }

    func testSelfStartedTurnWithToolEventsHittingLimitStagesOnce() async throws {
        try await withFixture { fixture, _ in
            XCTAssertFalse(fixture.chat.busy)
            try fixture.event(["event": "tool", "tool": "Agent", "tool_id": "t1", "tool_input": "{}"])
            XCTAssertFalse(fixture.chat.busy, "no app send happened")
            try limitError(fixture)
            XCTAssertEqual(fixture.chat.quotaHold?.midTurn, true)
            try await waitRequest(fixture.client, .stage)
            try limitError(fixture)
            let staged = await stageCount(fixture)
            XCTAssertEqual(staged, 1)
        }
    }

    func testZeroOutputLimitOnConnectedChatStagesOnce() async throws {
        try await withFixture { fixture, _ in
            fixture.chat.connected = true
            XCTAssertFalse(fixture.chat.busy)
            try limitError(fixture)
            try await waitRequest(fixture.client, .stage)
            let staged = await stageCount(fixture)
            XCTAssertEqual(staged, 1)
        }
    }

    func testOwnerInterruptedTurnDoesNotStage() async throws {
        try await withFixture { fixture, _ in
            fixture.chat.connected = true
            try fixture.event(["event": "delta", "text": "working"])
            fixture.chat.interrupt()
            try limitError(fixture)
            XCTAssertNotNil(fixture.chat.quotaHold)
            XCTAssertEqual(fixture.chat.quotaHold?.midTurn, false)
            let staged = await stageCount(fixture)
            XCTAssertEqual(staged, 0)
        }
    }

    func testIdleRejectedRateLimitDoesNotStage() async throws {
        try await withFixture { fixture, _ in
            XCTAssertFalse(fixture.chat.busy)
            try fixture.event(["event": "ratelimit", "rate_status": "rejected", "rate_type": "five_hour",
                               "resets_at": ISO8601DateFormatter().string(from: fixture.reset), "overage": false])
            XCTAssertNil(fixture.chat.quotaHold)
            let staged = await stageCount(fixture)
            XCTAssertEqual(staged, 0)
        }
    }

    func testFailedStagingGuardShowsAResetNoticeInsteadOfGoingSilent() async throws {
        try await withFixture { fixture, _ in
            fixture.chat.setSessionIDForTesting(nil) // a staging guard now fails
            fixture.chat.busy = true
            try limitError(fixture)
            XCTAssertNotNil(fixture.chat.quotaHold)
            fixture.chat.fireLimitResetForTesting()
            XCTAssertNil(fixture.chat.quotaHold, "a hold nobody controls must not outlive its reset")
            XCTAssertEqual(fixture.chat.notice, "The limit has reset. Send Continue to pick up.")
        }
    }

    func testPendingResumeCancelsFifteenMinutesAfterFirstCheckWithANotice() async throws {
        try await withFixture { fixture, _ in
            let controller = try await stage(fixture)
            await fixture.client.setCheck(.notReady)
            await fixture.chat.tickLimitResume(now: fixture.reset.addingTimeInterval(1))
            XCTAssertEqual(controller.pending?.phase, .pending)
            await fixture.chat.tickLimitResume(now: fixture.reset.addingTimeInterval(1 + 15 * 60 + 61))
            try await waitRequest(fixture.client, .cancel)
            try await waitPhase(controller, nil)
            XCTAssertEqual(fixture.chat.notice, "The limit has reset. Send Continue to pick up.")
            XCTAssertNil(fixture.chat.quotaHold)
        }
    }

    func testRejectionJustBeforeWholeSecondStagesResume() async throws {
        try await withFixture { fixture, _ in
            let boundary = Date(timeIntervalSince1970: 1_795_473_760)
            let now = boundary.addingTimeInterval(-0.0001)
            fixture.chat.rateLimit = .init(status: "rejected", type: "five_hour",
                                           resetsAt: now.addingTimeInterval(3600), overage: false)
            fixture.chat.enterQuotaHold(kind: .limit, raw: "Provider usage limit reached.",
                                        midTurn: true, now: now)
            try await waitRequest(fixture.client, .stage)
            let requests = await fixture.client.requests()
            let binding = try XCTUnwrap(requests.first?.spec.binding)
            let rejectedAt = try XCTUnwrap(ChatLimitResumeSpec.date(binding.rejectedAt))
            XCTAssertEqual(rejectedAt, boundary.addingTimeInterval(-1))
        }
    }

    func testRejectedHandlerStagesOnceAndDuplicateErrorDoesNotStageAgain() async throws {
        try await withFixture { fixture, _ in
            _ = try await stage(fixture)
            try fixture.event(["event": "error", "message": "You've hit your usage limit."])
            try fixture.event(["event": "ratelimit", "rate_status": "rejected", "rate_type": "five_hour",
                               "resets_at": ISO8601DateFormatter().string(from: fixture.reset)])
            let requests = await fixture.client.requests()
            XCTAssertEqual(requests.filter { $0.action == .stage }.count, 1)
            let original = try XCTUnwrap(requests.first { $0.action == .stage })
            XCTAssertEqual(original.spec.binding.sessionID, fixture.session)
            XCTAssertEqual(original.spec.binding.agent, "claude")
            XCTAssertEqual(original.spec.binding.account, "default")
            XCTAssertEqual(original.spec.preferenceKey, fixture.chat.registryPreferenceKey)
            XCTAssertEqual(original.spec.binding.ownerAddress, fixture.chat.announceAddress)
            XCTAssertTrue(fixture.restarts.isEmpty)
            XCTAssertNil(fixture.chat.pendingResend)
        }
    }

    func testUnknownAndNotReadyTicksNeverRestartOrStageContinuationText() async throws {
        try await withFixture { fixture, _ in
            let controller = try await stage(fixture)
            await fixture.client.setCheck(.unreadable)
            await fixture.chat.tickLimitResume(now: fixture.reset.addingTimeInterval(1))
            XCTAssertEqual(controller.pending?.phase, .pending)
            await fixture.client.setCheck(.notReady)
            await fixture.chat.tickLimitResume(now: fixture.reset.addingTimeInterval(62))
            let requests = await fixture.client.requests()
            XCTAssertEqual(requests.filter { $0.action == .check }.count, 2)
            XCTAssertTrue(requests.allSatisfy { $0.action != .release })
            XCTAssertTrue(fixture.restarts.isEmpty)
            XCTAssertNil(fixture.chat.pendingResend)
            XCTAssertNil(fixture.chat.processIdentifierForTesting)
            XCTAssertNotNil(fixture.chat.quotaHold)
        }
    }

    func testFailedStageExplanationEndsWithItsHoldAndCannotAttachToLaterCreditsHold() async throws {
        try await withFixture { fixture, _ in
            await fixture.client.setStageFailure(true)
            try fixture.reject()
            let controller = try XCTUnwrap(fixture.chat.limitResumeController)
            try await waitRequest(fixture.client, .stage)
            try await waitRequest(fixture.client, .cancel)
            try await waitPhase(controller, nil)
            XCTAssertNotNil(controller.schedulingIssue)
            XCTAssertNotNil(fixture.chat.limitResumeHoldDetail)
            XCTAssertNil(controller.cancellationIssue)
            XCTAssertTrue(fixture.restarts.isEmpty)

            fixture.chat.releaseQuotaHold(dispatch: false)
            XCTAssertNil(fixture.chat.limitResumeHoldDetail)
            XCTAssertNil(controller.schedulingIssue)
            fixture.chat.enterQuotaHold(kind: .credits, raw: "Synthetic credits unavailable.")
            XCTAssertNil(fixture.chat.limitResumeHoldDetail,
                         "a different hold must not borrow the earlier scheduling failure")
            let requests = await fixture.client.requests()
            XCTAssertEqual(requests.map(\.action), [.stage, .cancel])
            XCTAssertNil(fixture.chat.notice)
            XCTAssertNil(fixture.chat.processIdentifierForTesting)
        }
    }

    func testCancelThenLateReadyCheckCannotRestart() async throws {
        try await withFixture { fixture, _ in
            let controller = try await stage(fixture)
            await fixture.client.setCheck(.held)
            let checking = Task { await fixture.chat.tickLimitResume(now: fixture.reset.addingTimeInterval(1)) }
            defer { checking.cancel() }
            try await waitRequest(fixture.client, .check)
            fixture.chat.cancelLimitResume()
            try await waitRequest(fixture.client, .cancel)
            await fixture.client.completeHeldCheck(ready: true)
            await checking.value
            try await waitPhase(controller, nil)
            XCTAssertTrue(fixture.restarts.isEmpty)
            XCTAssertNil(fixture.chat.pendingResend)
            XCTAssertNil(fixture.chat.processIdentifierForTesting)
        }
    }

    func testGlobalAndTabOptOutPreventStageAndTimerOnlyContinuation() async throws {
        for global in [true, false] {
            try await withFixture { fixture, defaults in
                if global { defaults.set(false, forKey: ChatLimitResumePrefs.defaultKey) }
                else { ChatLimitResumePrefs.setEnabled(false, for: fixture.chat.registryPreferenceKey, defaults: defaults) }
                try fixture.reject()
                XCTAssertNil(fixture.chat.limitResumeController)
                // Deliver the callback only after admitting its due-state
                // treatment. This is not a measurement of the real timer.
                fixture.chat.quotaHold?.resetsAt = Date().addingTimeInterval(-1)
                guard let due = fixture.chat.quotaHold?.resetsAt, due <= Date() else { throw Invalid.deadline }
                fixture.chat.fireLimitResetForTesting()
                await fixture.chat.tickLimitResume(now: fixture.reset.addingTimeInterval(1))
                let requests = await fixture.client.requests()
                XCTAssertTrue(requests.isEmpty)
                XCTAssertTrue(fixture.restarts.isEmpty)
                XCTAssertNil(fixture.chat.pendingResend)
                XCTAssertNil(fixture.chat.processIdentifierForTesting)
                // Opt-out still never continues by itself, and no longer waits
                // silently: the reset says what to do (Mission m-e0113534).
                XCTAssertNil(fixture.chat.quotaHold, "a hold nobody controls must not outlive its reset")
                XCTAssertEqual(fixture.chat.notice, "The limit has reset. Send Continue to pick up.")
            }
        }
    }

    func testMissingOrWrongObservedAccountCannotBorrowTheSelectedDefault() async throws {
        let observedAccounts: [String?] = [nil, "other-profile"]
        for observed in observedAccounts {
            try await withFixture { fixture, _ in
                var hello: [String: Any] = ["event": "hello", "provider": "claude", "resumed": fixture.session]
                if let observed { hello["account"] = observed }
                // The omitted account is an explicit unknown-identity control,
                // not a default-account hello used to admit a positive fixture.
                try fixture.event(hello)
                try fixture.reject()
                XCTAssertNil(fixture.chat.limitResumeController)
                await fixture.chat.tickLimitResume(now: fixture.reset.addingTimeInterval(1))
                let requests = await fixture.client.requests()
                XCTAssertTrue(requests.isEmpty)
                XCTAssertTrue(fixture.restarts.isEmpty)
                XCTAssertNil(fixture.chat.pendingResend)
                XCTAssertNil(fixture.chat.processIdentifierForTesting)
            }
        }
    }

    func testTypedTakeoverCancelsGeneratedIntentAndKeepsPassiveHeldFollowUpAtDueCallback() async throws {
        try await withFixture { fixture, _ in
            let controller = try await stage(fixture)
            fixture.chat.send("Synthetic typed follow-up")
            try await waitRequest(fixture.client, .cancel)
            try await waitPhase(controller, nil)
            XCTAssertEqual(fixture.chat.heldSends.map(\.text), ["Synthetic typed follow-up"])
            XCTAssertTrue(fixture.chat.messages.contains { $0.role == "user" && $0.queued })
            XCTAssertEqual(fixture.chat.quotaHold?.sendAtReset, false)
            // This admits only the callback's decision boundary. No elapsed
            // scheduler/wake claim is inferred from invoking a DEBUG seam.
            fixture.chat.quotaHold?.resetsAt = Date().addingTimeInterval(-1)
            guard let due = fixture.chat.quotaHold?.resetsAt, due <= Date() else { throw Invalid.deadline }
            fixture.chat.fireLimitResetForTesting()
            XCTAssertNil(fixture.chat.quotaHold)
            XCTAssertEqual(fixture.chat.heldSends.map(\.text), ["Synthetic typed follow-up"])
            XCTAssertNil(fixture.chat.pendingResend)
            XCTAssertTrue(fixture.restarts.isEmpty)
            XCTAssertNil(fixture.chat.processIdentifierForTesting)
            let requests = await fixture.client.requests()
            XCTAssertEqual(requests.filter { $0.action == .stage }.count, 1)
            XCTAssertFalse(requests.contains { $0.action == .release })
        }
    }

    func testWrongProviderHelloCancelsRecoveryWithoutFreshSessionFallback() async throws {
        try await withFixture { fixture, _ in
            let controller = try await stage(fixture)
            await fixture.client.setCheck(.ready)
            await fixture.chat.tickLimitResume(now: fixture.reset.addingTimeInterval(1))
            XCTAssertEqual(fixture.restarts.count, 1, "ready control must reach the restart admission probe")
            XCTAssertEqual(controller.pending?.phase, .waitingForProvider)
            try fixture.event(["event": "hello", "provider": "codex", "account": "default", "resumed": fixture.session])
            try await waitRequest(fixture.client, .cancel)
            try await waitPhase(controller, nil)
            await fixture.chat.tickLimitResume(now: fixture.reset.addingTimeInterval(62))
            XCTAssertEqual(fixture.restarts.count, 1, "mismatched hello must not launch a replacement conversation")
            XCTAssertNil(fixture.chat.pendingResend)
            XCTAssertNil(fixture.chat.processIdentifierForTesting)
            XCTAssertFalse(fixture.chat.connected)
            let requests = await fixture.client.requests()
            XCTAssertFalse(requests.contains { $0.action == .release })
        }
    }
}

private actor ChatLimitIntegrationClient {
    enum Check: Sendable { case unreadable, notReady, ready, held }
    enum Failure: Error { case unreadable, closed }
    private struct Waiter {
        let action: ChatLimitResumeRequest.Action
        let count: Int
        let arrived: XCTestExpectation
    }
    private var closed = false
    private var mode: Check = .notReady
    private var stageFailure = false
    private var recorded: [ChatLimitResumeRequest] = []
    private var waiters: [Waiter] = []
    private var heldChecks: [(ChatLimitResumeRequest, CheckedContinuation<ChatLimitResumeReply, Error>)] = []

    func requests() -> [ChatLimitResumeRequest] { recorded }
    func setCheck(_ mode: Check) { self.mode = mode }
    func setStageFailure(_ value: Bool) { stageFailure = value }

    func observe(_ action: ChatLimitResumeRequest.Action, count: Int, arrived: XCTestExpectation) {
        if recorded.filter({ $0.action == action }).count >= count { arrived.fulfill() }
        else { waiters.append(Waiter(action: action, count: count, arrived: arrived)) }
    }

    func perform(_ request: ChatLimitResumeRequest) async throws -> ChatLimitResumeReply {
        guard !closed else {
            // Cleanup may still retire a controller after closing this fake.
            // Keep that synthetic barrier terminal; never open another hold.
            if request.action == .cancel { return reply(request, outcome: "cancelled") }
            throw Failure.closed
        }
        recorded.append(request)
        let ready = waiters.filter { waiter in recorded.filter { $0.action == waiter.action }.count >= waiter.count }
        waiters.removeAll { waiter in recorded.filter { $0.action == waiter.action }.count >= waiter.count }
        for waiter in ready { waiter.arrived.fulfill() }
        switch request.action {
        case .stage:
            if stageFailure { throw Failure.unreadable }
            return reply(request, outcome: "pending")
        case .cancel: return reply(request, outcome: "cancelled")
        case .release: return reply(request, ready: true, outcome: "released")
        case .check:
            switch mode {
            case .unreadable: throw Failure.unreadable
            case .notReady: return reply(request)
            case .ready: return reply(request, ready: true)
            case .held:
                return try await withCheckedThrowingContinuation { heldChecks.append((request, $0)) }
            }
        }
    }

    func completeHeldCheck(ready: Bool) {
        guard !heldChecks.isEmpty else { return }
        let (request, continuation) = heldChecks.removeFirst()
        continuation.resume(returning: reply(request, ready: ready))
    }

    func close() {
        closed = true
        let checks = heldChecks
        heldChecks.removeAll()
        waiters.removeAll()
        for (_, continuation) in checks { continuation.resume(throwing: Failure.closed) }
    }

    private func reply(_ request: ChatLimitResumeRequest, ready: Bool = false,
                       outcome: String? = nil) -> ChatLimitResumeReply {
        ChatLimitResumeReply(schemaVersion: 1,
            result: .init(id: request.id ?? ChatLimitResumeID.forEpisode(request.spec.binding.episode),
                          name: nil, ready: ready, reason: "synthetic integration result",
                          outcome: outcome, expiresAt: nil))
    }
}

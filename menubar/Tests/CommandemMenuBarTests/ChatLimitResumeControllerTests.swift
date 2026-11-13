import Foundation
import XCTest
@testable import CommandemMenuBar

/// Fake responses validate controller coordination;
/// they are not evidence that a real usage reader delivered a treatment.
@MainActor
final class ChatLimitResumeControllerTests: XCTestCase {
    private let instant = Date(timeIntervalSince1970: 1_800_000_000)
    private let recordID = "auto-09797db44227f644d964e28421c1c49b"

    private func spec(tab: String = "Fixture\u{1}tab:1") -> ChatLimitResumeSpec {
        let formatter = ISO8601DateFormatter()
        return ChatLimitResumeSpec(project: "Fixture", preferenceKey: tab,
            binding: .init(episode: "fixture-episode", ownerAddress: "codex@11111111-1111-4111-8111-111111111111",
                           sessionID: "fixture-session", agent: "codex", account: "default",
                           rejectedAt: formatter.string(from: instant),
                           resetAt: formatter.string(from: instant.addingTimeInterval(120))))
    }

    private func reply(ready: Bool = false, outcome: String? = nil) -> ChatLimitResumeReply {
        ChatLimitResumeReply(schemaVersion: 1,
            result: .init(id: recordID, name: nil, ready: ready,
                          reason: "fixture response", outcome: outcome, expiresAt: nil))
    }

    private func controller(_ fake: LimitResumeFakeClient,
                            restart: @escaping @MainActor (ChatLimitResumeSpec, String) -> Bool)
        -> ChatLimitResumeController {
        let id = recordID
        return ChatLimitResumeController(
            client: .init(recordID: { _ in id }, perform: { try await fake.perform($0) }),
            enabled: { _ in true }, restart: restart)
    }

    private func stage(_ controller: ChatLimitResumeController, fake: LimitResumeFakeClient,
                       spec: ChatLimitResumeSpec) async {
        let task = Task { await controller.stage(spec, now: instant) }
        await fake.waitFor(.stage, count: 1)
        await fake.complete(.stage, with: reply(outcome: "pending"))
        await task.value
    }

    func testCancelBeforeLateStageReplyCancelsKnownIDAndCancelsAgain() async {
        let fake = LimitResumeFakeClient()
        var restarts = 0
        let controller = controller(fake) { _, _ in restarts += 1; return true }
        let binding = spec()
        let staging = Task { await controller.stage(binding, now: instant) }
        await fake.waitFor(.stage, count: 1)
        let cancelling = Task { await controller.cancel() }
        await fake.waitFor(.cancel, count: 1)
        let beforeStageReply = await fake.requests()
        XCTAssertEqual(beforeStageReply.map(\.action), [.stage, .cancel])
        XCTAssertEqual(beforeStageReply.map(\.id), [recordID, recordID],
                       "ID must be known before any stage acknowledgment")
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await cancelling.value
        XCTAssertNil(controller.pending)
        await fake.complete(.stage, with: reply(outcome: "pending"))
        await fake.waitFor(.cancel, count: 2)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await staging.value
        XCTAssertNil(controller.pending)
        XCTAssertNil(controller.cancellationIssue)
        XCTAssertEqual(restarts, 0)
    }

    func testCancelDuringReadyCheckCannotRestartAfterStaleCompletion() async {
        let fake = LimitResumeFakeClient()
        var restarts = 0
        let controller = controller(fake) { _, _ in restarts += 1; return true }
        let binding = spec()
        await stage(controller, fake: fake, spec: binding)
        let checking = Task { await controller.tick(now: instant.addingTimeInterval(120)) }
        await fake.waitFor(.check, count: 1)
        let cancelling = Task { await controller.cancel() }
        await fake.waitFor(.cancel, count: 1)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await cancelling.value
        await fake.complete(.check, with: reply(ready: true))
        await checking.value
        XCTAssertEqual(restarts, 0)
        XCTAssertNil(controller.pending)
    }

    func testUnreadableCheckAndNotReadyRespectOneMinuteCadence() async {
        let fake = LimitResumeFakeClient()
        var restarts = 0
        let controller = controller(fake) { _, _ in restarts += 1; return true }
        let binding = spec()
        await stage(controller, fake: fake, spec: binding)
        await controller.tick(now: instant.addingTimeInterval(119))
        var calls = await fake.requests()
        XCTAssertEqual(calls.map(\.action), [.stage], "no pre-reset usage check")
        let failedCheck = Task { await controller.tick(now: instant.addingTimeInterval(120)) }
        await fake.waitFor(.check, count: 1)
        await fake.fail(.check)
        await failedCheck.value
        XCTAssertEqual(controller.pending?.phase, .pending)
        await controller.tick(now: instant.addingTimeInterval(179))
        calls = await fake.requests()
        XCTAssertEqual(calls.filter { $0.action == .check }.count, 1)
        let notReady = Task { await controller.tick(now: instant.addingTimeInterval(180)) }
        await fake.waitFor(.check, count: 2)
        await fake.complete(.check, with: reply(ready: false))
        await notReady.value
        XCTAssertEqual(restarts, 0)
        XCTAssertEqual(controller.pending?.phase, .pending)
        let cancelling = Task { await controller.cancel() }
        await fake.waitFor(.cancel, count: 1)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await cancelling.value
    }

    func testReadyRecoveryRestartsOnceThenReleasesAndRechecksNamedDelivery() async {
        let fake = LimitResumeFakeClient()
        var restartBindings: [ChatLimitResumeSpec] = []
        let controller = controller(fake) { binding, id in
            XCTAssertEqual(id, self.recordID)
            restartBindings.append(binding)
            return true
        }
        let binding = spec()
        await stage(controller, fake: fake, spec: binding)
        await controller.stage(binding, now: instant)
        let checking = Task { await controller.tick(now: instant.addingTimeInterval(120)) }
        await fake.waitFor(.check, count: 1)
        await fake.complete(.check, with: reply(ready: true))
        await checking.value
        await controller.tick(now: instant.addingTimeInterval(179))
        XCTAssertEqual(restartBindings, [binding])
        XCTAssertEqual(controller.pending?.phase, .waitingForProvider)
        await controller.providerReady(spec: spec(tab: "Fixture\u{1}tab:2"),
                                       id: recordID, lastAssistant: nil)
        var calls = await fake.requests()
        XCTAssertEqual(calls.map(\.action), [.stage, .check], "foreign tab cannot release")
        let releasing = Task {
            await controller.providerReady(spec: binding, id: recordID,
                                           lastAssistant: "Fixture work paused.")
        }
        await fake.waitFor(.release, count: 1)
        // check/release intentionally omit outcome, matching the real wire.
        await fake.complete(.release, with: reply(ready: true))
        await releasing.value
        XCTAssertEqual(controller.pending?.phase, .awaitingDelivery)
        let admission = Task {
            await controller.mayDeliverNamed(spec: binding, id: recordID,
                                             now: instant.addingTimeInterval(181))
        }
        await fake.waitFor(.check, count: 2)
        await fake.complete(.check, with: reply(ready: true))
        let accepted = await admission.value
        XCTAssertTrue(accepted)
        calls = await fake.requests()
        XCTAssertEqual(calls.map(\.action), [.stage, .check, .release, .check])
        XCTAssertNil(calls.first(where: { $0.action == .release })?.lastAssistant,
                     "the CLI accepts assistant context only during staging")
        controller.namedAttemptClaimed(spec: binding, id: recordID)
        XCTAssertNil(controller.pending)
        XCTAssertEqual(restartBindings.count, 1)
    }

    func testLateReleaseAfterSuccessfulCancellationCancelsSameIDAgain() async {
        let fake = LimitResumeFakeClient()
        let controller = controller(fake) { _, _ in true }
        let binding = spec()
        await stage(controller, fake: fake, spec: binding)
        let checking = Task { await controller.tick(now: instant.addingTimeInterval(120)) }
        await fake.waitFor(.check, count: 1)
        await fake.complete(.check, with: reply(ready: true))
        await checking.value
        let releasing = Task {
            await controller.providerReady(spec: binding, id: recordID, lastAssistant: nil)
        }
        await fake.waitFor(.release, count: 1)
        let cancelling = Task { await controller.cancel() }
        await fake.waitFor(.cancel, count: 1)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await cancelling.value
        await fake.complete(.release, with: reply(ready: true))
        await fake.waitFor(.cancel, count: 2)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await releasing.value
        let calls = await fake.requests()
        XCTAssertEqual(calls.filter { $0.action == .cancel }.map(\.id), [recordID, recordID])
        XCTAssertNil(controller.pending)
        XCTAssertNil(controller.cancellationIssue)
    }

    func testLostStageReplyStillCancelsDeterministicID() async {
        let fake = LimitResumeFakeClient()
        let controller = controller(fake) { _, _ in
            XCTFail("an unreadable stage must not restart")
            return false
        }
        let staging = Task { await controller.stage(spec(), now: instant) }
        await fake.waitFor(.stage, count: 1)
        await fake.fail(.stage)
        await fake.waitFor(.cancel, count: 1)
        let calls = await fake.requests()
        XCTAssertEqual(calls.map(\.id), [recordID, recordID])
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await staging.value
        XCTAssertNil(controller.pending)
        XCTAssertNotNil(controller.schedulingIssue,
                        "LIMIT_STAGE_FAILURE_HIDDEN: failed scheduling must retain a visible explanation after cleanup")
        XCTAssertNil(controller.cancellationIssue)
    }

    func testFailedCancellationStaysVisibleAndCannotRestartBeforeRetry() async {
        let fake = LimitResumeFakeClient()
        var restarts = 0
        let controller = controller(fake) { _, _ in restarts += 1; return true }
        await stage(controller, fake: fake, spec: spec())
        let cancelling = Task { await controller.cancel() }
        await fake.waitFor(.cancel, count: 1)
        await fake.fail(.cancel)
        await cancelling.value
        XCTAssertEqual(controller.pending?.phase, .cancelFailed)
        await controller.tick(now: instant.addingTimeInterval(180))
        let retry = Task { await controller.cancel() }
        await fake.waitFor(.cancel, count: 2)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await retry.value
        let calls = await fake.requests()
        XCTAssertEqual(calls.map(\.action), [.stage, .cancel, .cancel])
        XCTAssertEqual(restarts, 0)
        XCTAssertNil(controller.pending)
    }

    func testExplicitEndClearsCleanedSchedulingFailureWithoutAnotherCancellation() async {
        let fake = LimitResumeFakeClient()
        let controller = controller(fake) { _, _ in
            XCTFail("failed scheduling must never restart")
            return false
        }
        let staging = Task { await controller.stage(spec(), now: instant) }
        await fake.waitFor(.stage, count: 1)
        await fake.fail(.stage)
        await fake.waitFor(.cancel, count: 1)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await staging.value
        guard controller.pending == nil, controller.schedulingIssue != nil,
              controller.cancellationIssue == nil else {
            XCTFail("INSTRUMENT_INVALID: cleaned failed scheduling was not admitted")
            return
        }
        await controller.cancel() // Same end action used by explicit stop/dismiss.
        XCTAssertNil(controller.schedulingIssue,
                     "LIMIT_STAGE_FAILURE_RESURRECTED: an ended hold must not retain its scheduling explanation")
        XCTAssertNil(controller.cancellationIssue)
        let calls = await fake.requests()
        XCTAssertEqual(calls.map(\.action), [.stage, .cancel])
    }

    func testStageCancelledTombstoneDoesNotPublishFreshPending() async {
        let fake = LimitResumeFakeClient()
        var restarts = 0
        let controller = controller(fake) { _, _ in restarts += 1; return true }
        let staging = Task { await controller.stage(spec(), now: instant) }
        await fake.waitFor(.stage, count: 1)
        await fake.complete(.stage, with: reply(outcome: "cancelled"))
        await staging.value
        await controller.tick(now: instant.addingTimeInterval(180))
        let calls = await fake.requests()
        XCTAssertEqual(calls.map(\.action), [.stage])
        XCTAssertNil(controller.pending)
        XCTAssertEqual(restarts, 0)
    }

    func testStageMissingOutcomeCancelsInsteadOfPublishingPending() async {
        let fake = LimitResumeFakeClient()
        let controller = controller(fake) { _, _ in
            XCTFail("unconfirmed pending stage must not restart")
            return false
        }
        let staging = Task { await controller.stage(spec(), now: instant) }
        await fake.waitFor(.stage, count: 1)
        await fake.complete(.stage, with: reply())
        await fake.waitFor(.cancel, count: 1)
        XCTAssertEqual(controller.pending?.phase, .cancelling)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await staging.value
        XCTAssertNil(controller.pending)
    }

    func testOnlyStageReceivesAssistantTailBoundedAtUTF8Boundary() async {
        let fake = LimitResumeFakeClient()
        let controller = controller(fake) { _, _ in false }
        let staging = Task {
            await controller.stage(spec(), now: instant,
                                   lastAssistant: String(repeating: "🎯", count: 1000))
        }
        await fake.waitFor(.stage, count: 1)
        let calls = await fake.requests()
        XCTAssertEqual(calls.first?.lastAssistant?.utf8.count, 2400)
        XCTAssertEqual(calls.first?.lastAssistant, String(repeating: "🎯", count: 600))
        await fake.complete(.stage, with: reply(outcome: "pending"))
        await staging.value
        let cancelling = Task { await controller.cancel() }
        await fake.waitFor(.cancel, count: 1)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await cancelling.value
    }

    func testReleaseNotReadyCancelsOwnIDWithoutRestartLoop() async {
        let fake = LimitResumeFakeClient()
        var restarts = 0
        let controller = controller(fake) { _, _ in restarts += 1; return true }
        let binding = spec()
        await stage(controller, fake: fake, spec: binding)
        let checking = Task { await controller.tick(now: instant.addingTimeInterval(120)) }
        await fake.waitFor(.check, count: 1)
        await fake.complete(.check, with: reply(ready: true))
        await checking.value
        let releasing = Task {
            await controller.providerReady(spec: binding, id: recordID, lastAssistant: nil)
        }
        await fake.waitFor(.release, count: 1)
        await fake.complete(.release, with: reply(ready: false))
        await fake.waitFor(.cancel, count: 1)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await releasing.value
        await controller.tick(now: instant.addingTimeInterval(240))
        let calls = await fake.requests()
        XCTAssertEqual(calls.map(\.action), [.stage, .check, .release, .cancel])
        XCTAssertEqual(restarts, 1)
        XCTAssertNil(controller.pending)
    }

    func testLostReleaseReplyCancelsPossiblyInsertedSameIDWithoutRestartLoop() async {
        let fake = LimitResumeFakeClient()
        var restarts = 0
        let controller = controller(fake) { _, _ in restarts += 1; return true }
        let binding = spec()
        await stage(controller, fake: fake, spec: binding)
        let checking = Task { await controller.tick(now: instant.addingTimeInterval(120)) }
        await fake.waitFor(.check, count: 1)
        await fake.complete(.check, with: reply(ready: true))
        await checking.value
        let releasing = Task {
            await controller.providerReady(spec: binding, id: recordID, lastAssistant: nil)
        }
        await fake.waitFor(.release, count: 1)
        // The request reached the fake backend, but its reply was lost. This
        // cannot tell the controller whether the named note was inserted.
        await fake.fail(.release)
        await fake.waitFor(.cancel, count: 1)
        XCTAssertEqual(controller.pending?.phase, .cancelling)
        let beforeCancel = await fake.requests()
        XCTAssertEqual(beforeCancel.map(\.action), [.stage, .check, .release, .cancel])
        XCTAssertEqual(beforeCancel.suffix(2).map(\.id), [recordID, recordID])
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await releasing.value
        await controller.tick(now: instant.addingTimeInterval(240))
        let calls = await fake.requests()
        XCTAssertEqual(calls.count, 4, "retired release cannot start a second restart loop")
        XCTAssertEqual(restarts, 1)
        XCTAssertNil(controller.pending)
    }

    func testDeliveredCheckOutcomeEndsPendingCardWithoutRestart() async {
        let fake = LimitResumeFakeClient()
        var restarts = 0
        let controller = controller(fake) { _, _ in restarts += 1; return true }
        await stage(controller, fake: fake, spec: spec())
        let checking = Task { await controller.tick(now: instant.addingTimeInterval(120)) }
        await fake.waitFor(.check, count: 1)
        await fake.complete(.check, with: reply(outcome: "delivered"))
        await checking.value
        XCTAssertNil(controller.pending)
        XCTAssertEqual(restarts, 0)
    }

    func testLostCancelReplyThenClaimedTerminalReconcilesWithoutClaimingCancellation() async {
        let fake = LimitResumeFakeClient()
        let controller = controller(fake) { _, _ in
            XCTFail("cancelled coordination must not restart")
            return false
        }
        await stage(controller, fake: fake, spec: spec())
        let lostCancel = Task { await controller.cancel() }
        await fake.waitFor(.cancel, count: 1)
        await fake.fail(.cancel)
        await lostCancel.value
        XCTAssertEqual(controller.pending?.phase, .cancelFailed)
        let retry = Task { await controller.cancel() }
        await fake.waitFor(.cancel, count: 2)
        // The backend reconciles a claim that won before cancellation. This
        // is a terminal observation, not a successful cancellation receipt.
        await fake.complete(.cancel, with: reply(outcome: "uncertain"))
        await retry.value
        XCTAssertNil(controller.pending)
        XCTAssertTrue(controller.cancellationIssue?.contains("already claimed") == true)
        XCTAssertTrue(controller.cancellationIssue?.contains("uncertain") == true)
        XCTAssertFalse(controller.cancellationIssue?.contains("cancelled") == true)
        await controller.tick(now: instant.addingTimeInterval(300))
        let calls = await fake.requests()
        XCTAssertEqual(calls.map(\.action), [.stage, .cancel, .cancel])
    }

    func testDeliveredAndExpiredCancelResultsEndCardWithHonestOutcome() async {
        for outcome in ["delivered", "expired"] {
            let fake = LimitResumeFakeClient()
            let controller = controller(fake) { _, _ in false }
            await stage(controller, fake: fake, spec: spec())
            let cancelling = Task { await controller.cancel() }
            await fake.waitFor(.cancel, count: 1)
            await fake.complete(.cancel, with: reply(outcome: outcome))
            await cancelling.value
            XCTAssertNil(controller.pending, outcome)
            XCTAssertTrue(controller.cancellationIssue?.contains(outcome) == true, outcome)
            XCTAssertFalse(controller.cancellationIssue?.contains("cancelled") == true, outcome)
        }
    }

    func testForeignTerminalCancelResponseCannotResolveCurrentEpisode() async {
        let fake = LimitResumeFakeClient()
        let controller = controller(fake) { _, _ in false }
        await stage(controller, fake: fake, spec: spec())
        let cancelling = Task { await controller.cancel() }
        await fake.waitFor(.cancel, count: 1)
        let foreign = ChatLimitResumeReply(schemaVersion: 1,
            result: .init(id: "foreign-id", name: nil, ready: false,
                          reason: "fixture terminal", outcome: "delivered", expiresAt: nil))
        await fake.complete(.cancel, with: foreign)
        await cancelling.value
        XCTAssertEqual(controller.pending?.phase, .cancelFailed)
        XCTAssertNil(controller.cancellationIssue)
        let retry = Task { await controller.cancel() }
        await fake.waitFor(.cancel, count: 2)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await retry.value
        XCTAssertNil(controller.pending)
    }

    func testProviderReadyDeadlineCancelsAtSixtySecondsButNotFiftyNine() async {
        let fake = LimitResumeFakeClient()
        var restarts = 0
        let controller = controller(fake) { _, _ in restarts += 1; return true }
        let binding = spec()
        await stage(controller, fake: fake, spec: binding)
        let checking = Task { await controller.tick(now: instant.addingTimeInterval(120)) }
        await fake.waitFor(.check, count: 1)
        await fake.complete(.check, with: reply(ready: true))
        await checking.value
        XCTAssertEqual(controller.pending?.phase, .waitingForProvider)
        await controller.tick(now: instant.addingTimeInterval(179))
        let beforeDeadline = await fake.requests()
        XCTAssertEqual(beforeDeadline.map(\.action), [.stage, .check])
        XCTAssertEqual(controller.pending?.phase, .waitingForProvider)
        let deadline = Task { await controller.tick(now: instant.addingTimeInterval(180)) }
        await fake.waitFor(.cancel, count: 1)
        XCTAssertEqual(controller.pending?.phase, .cancelling)
        await fake.complete(.cancel, with: reply(outcome: "cancelled"))
        await deadline.value
        await controller.providerReady(spec: binding, id: recordID, lastAssistant: nil)
        await controller.tick(now: instant.addingTimeInterval(240))
        let afterDeadline = await fake.requests()
        XCTAssertEqual(afterDeadline.map(\.action), [.stage, .check, .cancel])
        XCTAssertEqual(afterDeadline.last?.id, recordID)
        XCTAssertEqual(restarts, 1, "startup timeout must not admit another restart")
        XCTAssertNil(controller.pending)
    }

    func testPreferencesDefaultOnAndOptOutPreservesCompleteTabNamespace() throws {
        let suite = "commandem-limit-resume-prefs-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let first = "Fixture\u{1}tab:1"
        let second = "Fixture\u{1}secondary\u{1}tab:1"
        XCTAssertTrue(ChatLimitResumePrefs.enabled(for: first, defaults: defaults))
        ChatLimitResumePrefs.setEnabled(false, for: first, defaults: defaults)
        XCTAssertFalse(ChatLimitResumePrefs.enabled(for: first, defaults: defaults))
        XCTAssertTrue(ChatLimitResumePrefs.enabled(for: second, defaults: defaults))
        defaults.set(false, forKey: ChatLimitResumePrefs.defaultKey)
        ChatLimitResumePrefs.setEnabled(true, for: first, defaults: defaults)
        XCTAssertFalse(ChatLimitResumePrefs.enabled(for: first, defaults: defaults))
        XCTAssertFalse(ChatLimitResumePrefs.enabled(for: second, defaults: defaults))
    }

    func testDeterministicIDMatchesGoSHA256FirstSixteenBytes() {
        // Standard SHA-256 abc vector: byte truncation, lowercase hex and
        // episode-only input must agree with Go, before the first stage call.
        XCTAssertEqual(ChatLimitResumeID.forEpisode("abc"),
                       "auto-ba7816bf8f01cfea414140de5dae2223")
        XCTAssertEqual(ChatLimitResumeID.forEpisode("fixture-episode"), recordID)
    }
}

private actor LimitResumeFakeClient {
    enum Failure: Error { case unreadable }
    private struct Waiter {
        let action: ChatLimitResumeRequest.Action
        let count: Int
        let continuation: CheckedContinuation<Void, Never>
    }
    private var recorded: [ChatLimitResumeRequest] = []
    private var pending: [(ChatLimitResumeRequest.Action,
                           CheckedContinuation<ChatLimitResumeReply, Error>)] = []
    private var waiters: [Waiter] = []

    func requests() -> [ChatLimitResumeRequest] { recorded }

    func perform(_ request: ChatLimitResumeRequest) async throws -> ChatLimitResumeReply {
        try await withCheckedThrowingContinuation { continuation in
            recorded.append(request)
            pending.append((request.action, continuation))
            let satisfied = waiters.filter { count($0.action) >= $0.count }
            waiters = waiters.filter { count($0.action) < $0.count }
            for waiter in satisfied { waiter.continuation.resume() }
        }
    }

    func waitFor(_ action: ChatLimitResumeRequest.Action, count expected: Int) async {
        if count(action) >= expected { return }
        await withCheckedContinuation { continuation in
            waiters.append(Waiter(action: action, count: expected, continuation: continuation))
        }
    }

    func complete(_ action: ChatLimitResumeRequest.Action, with reply: ChatLimitResumeReply) {
        take(action).resume(returning: reply)
    }

    func fail(_ action: ChatLimitResumeRequest.Action) {
        take(action).resume(throwing: Failure.unreadable)
    }

    private func count(_ action: ChatLimitResumeRequest.Action) -> Int {
        recorded.filter { $0.action == action }.count
    }

    private func take(_ action: ChatLimitResumeRequest.Action)
        -> CheckedContinuation<ChatLimitResumeReply, Error> {
        guard let index = pending.firstIndex(where: { $0.0 == action }) else {
            preconditionFailure("INSTRUMENT_INVALID: no pending fixture request")
        }
        return pending.remove(at: index).1
    }
}

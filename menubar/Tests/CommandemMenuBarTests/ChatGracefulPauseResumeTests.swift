import XCTest
@testable import CommandemMenuBar

// Graceful pause/resume across app quit and relaunch (mission m-1066c30f,
// owner decisions 2026-09-25). Three things must hold:
//
//   1. pauseForQuit() honors ChatLifecyclePrefs.PauseOnQuit -- bounded waits
//      are ACTUAL bounds (never a run-loop spin), drain waits however long
//      the turn takes, never stops early, and .never is today's immediate
//      stop.
//   2. persistUnsentForQuit()/applyRestoredUnsentIfAny() round-trip a chat's
//      unsent (pendingResend) + held (heldSends) text through ChatUnsentPrefs,
//      keyed per pane+agent so a restore never crosses lanes.
//   3. ChatLifecyclePrefs.resumeUnsent decides auto-resend (fires + clears,
//      never populates the chip) vs chip (populates restoredUnsent, never
//      fires on its own), and a restore never double-fires.
//
// gates on `busy` alone (see CommandemChat.pauseForQuit's doc comment), so
// these drive the state machine directly -- no real `claude` subprocess,
// no real stdin pipe. Where the real code path would spend a turn (send()
// with no stdin attached), the pre-existing test precedent in
// ChatCapacityErrorTests (testSendWhileHeldQueuesLocallyAndForceBypasses)
// already establishes that a stdin-less send() is a silent, harmless no-op
// -- so these tests assert the STATE the policy branch produces
// (restoredUnsent populated vs disk cleared), the same contract the app
// actually depends on.
@MainActor
final class ChatGracefulPauseResumeTests: XCTestCase {

    // Every test uses a unique-per-run pane name (ProcessInfo-seeded so
    // parallel `swift test` invocations never collide) so persisted
    // UserDefaults state can never bleed into another test file, mirroring
    // ChatRegistryBoundTests' "bound-probe-"/"keep-probe-" convention.
    private let runID = UUID().uuidString.prefix(8)
    private var allocatedProjects: [String] = []
    // ISOLATION: the per-pane keys above are already UUID-qualified, but
    // ChatLifecyclePrefs.resumeUnsentKey is a GLOBAL key with no injectable
    // `defaults` parameter -- several tests here WRITE it, so without this
    // redirect two concurrent `swift test` workers could race on the real,
    // shared defaults domain.
    private var suiteName: String!
    private var defaults: UserDefaults!

    private func makeChat(pane suffix: String, agent: String = "claude") -> CommandemChat {
        let project = "pause-resume-\(runID)-\(suffix)"
        allocatedProjects.append(project)
        let c = CommandemChat()
        c.registryProject = project
        c.registryPreferenceKey = project
        c.registryAgent = agent
        return c
    }

    // Owner 2026-09-27: a hold must survive a CRASH, not only a graceful
    // quit -- held messages are persisted the moment they are held.
    @MainActor
    func testHeldMessagesArePersistedWhenHeldNotOnlyAtQuit() throws {
        let chat = makeChat(pane: "crash-hold")
        let key = try XCTUnwrap(chat.unsentStorageKey)
        chat.handle(Data(#"{"event":"error","message":"You've hit your session limit · resets 1am (America/New_York)"}"#.utf8))
        XCTAssertNotNil(chat.quotaHold)
        chat.send("first while held")
        chat.send("second while held")
        // No persistUnsentForQuit() call: the record must already be on disk.
        let snap = try XCTUnwrap(ChatUnsentPrefs.load(for: key))
        XCTAssertEqual(snap.held.map(\.text), ["first while held", "second while held"])
        // Delivering (or discarding) the queue clears the record, so a later
        // relaunch cannot resend what already went out.
        chat.releaseQuotaHold(dispatch: false)
        XCTAssertEqual(chat.heldCount, 2, "release without dispatch keeps them held")
        XCTAssertNotNil(ChatUnsentPrefs.load(for: key))
        _ = chat.consumeHeldBurst(try XCTUnwrap(chat.heldBurstMerge))
        XCTAssertEqual(chat.heldCount, 0)
        XCTAssertNil(ChatUnsentPrefs.load(for: key), "an emptied queue clears the persisted record")
    }

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-graceful-pause-resume-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        // Unsent state is persisted under a key DERIVED from the pane +
        // agent, not the bare project name, so clear via the same
        // ChatRegistry.chatStorageKey the code itself uses.
        for p in allocatedProjects {
            for agent in ["claude", "codex"] {
                ChatUnsentPrefs.clear(for: ChatRegistry.chatStorageKey(for: p, agent: agent))
            }
        }
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    // MARK: - (a) pauseForQuit honors PauseOnQuit

    func testNeverStopsImmediatelyEvenWhileBusy() {
        let chat = makeChat(pane: "never")
        chat.busy = true
        var completed = false
        chat.pauseForQuit(policy: .never) { completed = true }
        XCTAssertTrue(completed, ".never must stop synchronously, ignoring busy entirely")
        XCTAssertFalse(chat.busy, "stop() clears busy")
    }

    func testIdleChatStopsImmediatelyUnderAnyPolicy() {
        for policy: ChatLifecyclePrefs.PauseOnQuit in [.bounded, .drain, .never] {
            let chat = makeChat(pane: "idle-\(policy.rawValue)")
            chat.busy = false
            var completed = false
            chat.pauseForQuit(policy: policy) { completed = true }
            XCTAssertTrue(completed, "an idle chat never waits, regardless of policy")
        }
    }

    func testBoundedFiresPromptlyWhenTheTurnFinishesBeforeTheBound() {
        let chat = makeChat(pane: "bounded-early")
        chat.busy = true
        var completed = false
        chat.pauseForQuit(policy: .bounded, boundSeconds: 5) { completed = true }
        XCTAssertFalse(completed, "must not fire before the turn ends or the bound elapses")
        chat.busy = false  // the turn finishes well inside the 5s bound
        XCTAssertTrue(completed, "the busy-cleared edge fires the completion synchronously")
        XCTAssertFalse(chat.busy)
    }

    func testBoundedStopsAfterTheBoundWhenStillBusy() {
        let chat = makeChat(pane: "bounded-timeout")
        chat.busy = true
        let exp = expectation(description: "bounded timeout fires")
        chat.pauseForQuit(policy: .bounded, boundSeconds: 0.05) { exp.fulfill() }
        wait(for: [exp], timeout: 2)
        XCTAssertFalse(chat.busy, "the bound elapsed, so stop() ran and cleared busy")
    }

    func testBoundedNeverFiresTwiceWhenTheEdgeAndTheTimerBothLand() {
        let chat = makeChat(pane: "bounded-once")
        chat.busy = true
        var count = 0
        chat.pauseForQuit(policy: .bounded, boundSeconds: 0.05) { count += 1 }
        let settle = expectation(description: "let the timer window pass")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { settle.fulfill() }
        wait(for: [settle], timeout: 2)
        XCTAssertEqual(count, 1, "completion must fire exactly once even once busy is also false")
    }

    func testDrainWaitsUntilTheTurnFinishesRegardlessOfDuration() {
        let chat = makeChat(pane: "drain")
        chat.busy = true
        var completed = false
        // boundSeconds is passed but must be IGNORED entirely under .drain --
        // no timer is armed, so a tiny bound proves nothing fires early.
        chat.pauseForQuit(policy: .drain, boundSeconds: 0.01) { completed = true }
        let settle = expectation(description: "wait past what a bound would have fired")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { settle.fulfill() }
        wait(for: [settle], timeout: 2)
        XCTAssertFalse(completed, "drain must never time out on its own")
        chat.busy = false
        XCTAssertTrue(completed, "drain fires once the turn actually ends, however long that took")
    }

    // A second Relaunch press means "now" (owner, 2026-10-08: relaunch
    // sometimes needed two presses). The force must end even an unbounded
    // drain at once, through the same idempotent finish -- exactly one
    // completion, and the proxy stopped rather than orphaned.
    func testForceFinishEndsAQuitPauseImmediatelyAndOnlyOnce() {
        let chat = makeChat(pane: "force")
        chat.busy = true
        var count = 0
        chat.pauseForQuit(policy: .drain, boundSeconds: 60) { count += 1 }
        XCTAssertEqual(count, 0, "still waiting on the busy turn")
        chat.forceFinishPauseForQuit()
        XCTAssertEqual(count, 1, "the force finishes the pause synchronously")
        XCTAssertFalse(chat.busy, "stop() ran, so nothing is left running")
        chat.forceFinishPauseForQuit()
        chat.busy = false
        XCTAssertEqual(count, 1, "a later edge or second force must not fire again")
    }

    @MainActor func testRelaunchTitleNamesTheWaitAndTheEscape() {
        XCTAssertEqual(RelaunchProgress.buttonTitle(inProgress: false, waiting: 0), "Relaunch to Update")
        XCTAssertEqual(RelaunchProgress.buttonTitle(inProgress: true, waiting: 0), "Relaunching…")
        XCTAssertEqual(RelaunchProgress.buttonTitle(inProgress: true, waiting: 1),
                       "Waiting for 1 running chat… Relaunch Now")
        XCTAssertEqual(RelaunchProgress.buttonTitle(inProgress: true, waiting: 2),
                       "Waiting for 2 running chats… Relaunch Now")
    }

    // MARK: - (b) unsent/held text persists to the right lane

    func testUnsentTextPersistsAndRestoresToTheRightLane() throws {
        let chat = makeChat(pane: "persist-lane", agent: "claude")
        chat.pendingResend = "resend me"
        chat.pendingResendRoadmapRef = "m-1"
        chat.pendingImages = ["img1"]
        chat.testSetHeldSends([
            .init(id: UUID(), text: "held one", images: [], wire: nil, roadmapRef: nil),
            .init(id: UUID(), text: "held two", images: ["img2"], wire: "wire-two", roadmapRef: "m-2"),
        ])
        chat.persistUnsentForQuit()

        let key = try XCTUnwrap(chat.unsentStorageKey)
        let loaded = try? XCTUnwrap(ChatUnsentPrefs.load(for: key))
        XCTAssertEqual(loaded?.pendingResend?.text, "resend me")
        XCTAssertEqual(loaded?.pendingResend?.roadmapRef, "m-1")
        XCTAssertEqual(loaded?.pendingResend?.images, ["img1"])
        XCTAssertEqual(loaded?.held.count, 2)
        XCTAssertEqual(loaded?.held.first?.text, "held one")
        XCTAssertEqual(loaded?.held.last?.text, "held two")
        XCTAssertEqual(loaded?.held.last?.wire, "wire-two")
        XCTAssertEqual(loaded?.held.last?.roadmapRef, "m-2")

        // A DIFFERENT agent on the SAME pane must never see this text --
        // chatStorageKey folds the agent in, so the lanes are disjoint.
        let other = makeChat(pane: "persist-lane", agent: "codex")
        XCTAssertNil(ChatUnsentPrefs.load(for: try XCTUnwrap(other.unsentStorageKey)),
                    "a different agent's lane must not see another lane's unsent text")
    }

    func testPersistWithNothingPendingClearsRatherThanLeavesAStaleRecord() {
        let chat = makeChat(pane: "persist-empty")
        let key = try! XCTUnwrap(chat.unsentStorageKey)
        // Seed a stale record as if from an earlier quit, then prove a
        // NOW-empty chat clears it instead of leaving it stranded.
        ChatUnsentPrefs.save(.init(pendingResend: .init(text: "stale", images: [], wire: nil, roadmapRef: nil),
                                   held: []), for: key)
        XCTAssertNotNil(ChatUnsentPrefs.load(for: key))
        chat.persistUnsentForQuit()
        XCTAssertNil(ChatUnsentPrefs.load(for: key), "an idle chat's persist must clear a stale disk record")
    }

    // MARK: - (c) resumeUnsent: auto-resend vs chip

    func testAutoResendClearsDiskAndNeverPopulatesTheChip() {
        defaults.removeObject(forKey: ChatLifecyclePrefs.resumeUnsentKey)  // default = autoResend
        let chat = makeChat(pane: "auto-resend")
        let key = try! XCTUnwrap(chat.unsentStorageKey)
        ChatUnsentPrefs.save(.init(
            pendingResend: .init(text: "a resend", images: [], wire: nil, roadmapRef: nil),
            held: [.init(text: "a held one", images: [], wire: nil, roadmapRef: nil)]),
            for: key)

        chat.applyRestoredUnsentIfAny()

        XCTAssertTrue(chat.restoredUnsent.isEmpty, "auto-resend must never populate the chip")
        XCTAssertNil(ChatUnsentPrefs.load(for: key), "the disk record is cleared once acted on")
    }

    func testChipPopulatesFromBothPendingResendAndHeldWithoutDoubleFiring() {
        defaults.set(ChatLifecyclePrefs.ResumeUnsent.chip.rawValue,
                                  forKey: ChatLifecyclePrefs.resumeUnsentKey)
        let chat = makeChat(pane: "chip")
        let key = try! XCTUnwrap(chat.unsentStorageKey)
        ChatUnsentPrefs.save(.init(
            pendingResend: .init(text: "a resend", images: [], wire: nil, roadmapRef: nil),
            held: [.init(text: "a held one", images: [], wire: nil, roadmapRef: nil)]),
            for: key)

        chat.applyRestoredUnsentIfAny()
        XCTAssertEqual(chat.restoredUnsent.count, 2, "both the resend and the held item surface")
        XCTAssertEqual(chat.restoredUnsent.first?.text, "a resend",
                       "the in-flight resend leads, ahead of the older held queue")
        XCTAssertNil(ChatUnsentPrefs.load(for: key), "the disk record clears the moment the chip is shown")

        // (d) No double-send: a second `ready` (e.g. a reconnect) must not
        // re-populate or duplicate the chip -- the disk record is already gone.
        chat.applyRestoredUnsentIfAny()
        XCTAssertEqual(chat.restoredUnsent.count, 2, "a second ready must not duplicate the chip")
    }

    // Owner 2026-10-09: "relaunching got rid of all the messages queued to
    // send after reset". The record carried the queue but not its hold, so a
    // relaunch before the reset auto-resent them into the live limit. The
    // hold must travel with the queue and come back as a hold.
    func testHeldQueuePersistsItsHoldAndRelaunchRestoresTheHoldNotASend() throws {
        defaults.removeObject(forKey: ChatLifecyclePrefs.resumeUnsentKey)  // autoResend
        let reset = Date().addingTimeInterval(3600)
        let before = makeChat(pane: "hold-relaunch")
        let key = try XCTUnwrap(before.unsentStorageKey)
        before.quotaHold = .init(kind: .limit, reason: "You've hit your session limit", resetsAt: reset,
                                 hits: 1, startedAt: Date(), sendAtReset: true)
        before.send("held one")
        before.send("held two")
        let snap = try XCTUnwrap(ChatUnsentPrefs.load(for: key))
        XCTAssertEqual(snap.held.map(\.text), ["held one", "held two"])
        XCTAssertEqual(try XCTUnwrap(snap.holdResetsAt).timeIntervalSince1970,
                       reset.timeIntervalSince1970, accuracy: 0.001)
        XCTAssertEqual(snap.holdSendAtReset, true)

        // The relaunched instance for the same lane.
        let after = makeChat(pane: "hold-relaunch")
        after.applyRestoredUnsentIfAny()
        XCTAssertEqual(after.quotaHold?.resetsAt?.timeIntervalSince1970 ?? 0,
                       reset.timeIntervalSince1970, accuracy: 0.001, "the hold comes back")
        XCTAssertEqual(after.quotaHold?.sendAtReset, true, "and keeps the send-at-reset choice")
        XCTAssertEqual(after.heldCount, 2, "both messages are held again, not sent")
        XCTAssertEqual(after.messages.filter { $0.queued }.map(\.text), ["⟳ commandem automatic v1: restored_message\n\nheld one", "⟳ commandem automatic v1: restored_message\n\nheld two"])
        XCTAssertNotNil(ChatUnsentPrefs.load(for: key)?.holdResetsAt,
                        "still held, so a second relaunch restores them again")
    }

    // Control: once the reset has passed, the restore behaves as before
    // (auto-resend), so the fix cannot strand messages behind a stale hold.
    func testRestoredHoldWhoseResetHasPassedResendsAsBefore() throws {
        defaults.removeObject(forKey: ChatLifecyclePrefs.resumeUnsentKey)
        let chat = makeChat(pane: "hold-expired")
        let key = try XCTUnwrap(chat.unsentStorageKey)
        var snap = ChatUnsentPrefs.Snapshot(
            pendingResend: nil, held: [.init(text: "held", images: [], wire: nil, roadmapRef: nil)])
        snap.holdResetsAt = Date().addingTimeInterval(-60)
        ChatUnsentPrefs.save(snap, for: key)
        chat.applyRestoredUnsentIfAny()
        XCTAssertNil(chat.quotaHold, "an expired hold is not re-entered")
        XCTAssertEqual(chat.heldCount, 0)
        XCTAssertNil(ChatUnsentPrefs.load(for: key))
    }

    // Records written before the hold fields existed still decode.
    func testLegacyUnsentRecordWithoutHoldFieldsStillDecodes() throws {
        let chat = makeChat(pane: "hold-legacy")
        let key = try XCTUnwrap(chat.unsentStorageKey)
        defaults.set(Data(#"{"held":[{"text":"old","images":[]}]}"#.utf8),
                                  forKey: "commandem.chatUnsent.\(key)")
        let snap = try XCTUnwrap(ChatUnsentPrefs.load(for: key))
        XCTAssertEqual(snap.held.map(\.text), ["old"])
        XCTAssertNil(snap.holdResetsAt)
    }

    func testApplyRestoredUnsentNeverClobbersAnActiveSessionsOwnPending() {
        let chat = makeChat(pane: "no-clobber")
        let key = try! XCTUnwrap(chat.unsentStorageKey)
        ChatUnsentPrefs.save(.init(
            pendingResend: .init(text: "from a prior quit", images: [], wire: nil, roadmapRef: nil),
            held: []), for: key)

        // Simulate a LIVE model-switch resend already in flight on this exact
        // instance -- restoring must not stomp it.
        chat.pendingResend = "an active in-session resend"
        chat.applyRestoredUnsentIfAny()

        XCTAssertTrue(chat.restoredUnsent.isEmpty,
                      "an active session's own pending resend must not be clobbered by a restore")
        XCTAssertNotNil(ChatUnsentPrefs.load(for: key),
                        "the disk record survives untouched for a later opportunity")
    }

    func testSendRestoredUnsentClearsTheChip() {
        let chat = makeChat(pane: "send-chip")
        chat.restoredUnsent = [.init(text: "one", images: [], wire: nil, roadmapRef: nil)]
        chat.sendRestoredUnsent()
        XCTAssertTrue(chat.restoredUnsent.isEmpty)
    }

    func testDiscardRestoredUnsentClearsWithoutTouchingDisk() {
        let chat = makeChat(pane: "discard-chip")
        let key = try! XCTUnwrap(chat.unsentStorageKey)
        chat.restoredUnsent = [.init(text: "one", images: [], wire: nil, roadmapRef: nil)]
        chat.discardRestoredUnsent()
        XCTAssertTrue(chat.restoredUnsent.isEmpty)
        XCTAssertNil(ChatUnsentPrefs.load(for: key), "discard never re-persists what was already cleared")
    }

    // MARK: - ChatRegistry.stopAllForQuit: the fan-out + single completion

    func testRegistryStopAllForQuitWaitsForEveryBusyChatBeforeCompleting() {
        let r = ChatRegistry.shared
        let busyProject = "pause-resume-registry-\(runID)-busy"
        let idleProject = "pause-resume-registry-\(runID)-idle"
        let a = r.chat(for: busyProject)
        let b = r.chat(for: idleProject)
        a.busy = true
        b.busy = false

        var completed = false
        r.stopAllForQuit { completed = true }
        XCTAssertFalse(completed, "must wait for the still-busy chat")

        a.busy = false  // the turn finishes
        XCTAssertTrue(completed, "fires once every chat -- including the busy one -- has stopped")
    }
}

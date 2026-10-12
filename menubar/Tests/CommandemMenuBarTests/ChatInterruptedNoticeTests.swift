import XCTest
@testable import CommandemMenuBar

/// Session-restore reliability (2026-10-12): a kill -9 / OS-killed wedge /
/// power loss skips the graceful quit path entirely (ChatRegistry.
/// stopAllForQuit never runs), so ChatProcessLedger.
/// reconcileOrphansFromPreviousLaunch() is the only place that can observe
/// "this exact pane+agent lane's subprocess outlived its owning app" --
/// recorded in ChatInterruptedPrefs and surfaced once the lane reconnects.
///
/// Mirrors ChatGracefulPauseResumeTests' style: no real `claude` subprocess,
/// no real stdin pipe. The precedent that matters here is the same one that
/// file states (`testSendWhileHeldQueuesLocallyAndForceBypasses` /
/// CommandemChat.send's `guard let stdin else { return }`): a stdin-less
/// send() is a silent, harmless no-op, which is exactly the proof these
/// tests need that `continueFromInterruption()` is a MANUAL, explicit send
/// rather than anything that could fire on its own.
@MainActor
final class ChatInterruptedNoticeTests: XCTestCase {
    private let runID = UUID().uuidString.prefix(8)
    private var allocatedKeys: [String] = []

    private func makeChat(pane suffix: String, agent: String = "claude") -> CommandemChat {
        let project = "interrupted-\(runID)-\(suffix)"
        let c = CommandemChat()
        c.registryProject = project
        c.registryPreferenceKey = project
        c.registryAgent = agent
        allocatedKeys.append(ChatRegistry.chatStorageKey(for: project, agent: agent))
        return c
    }

    override func tearDown() {
        for key in allocatedKeys { ChatInterruptedPrefs.clear(for: key) }
        super.tearDown()
    }

    // MARK: - ChatInterruptedPrefs itself

    func testMarkConsumeIsReadOnce() {
        let key = "test-pref-\(runID)-a"
        allocatedKeys.append(key)
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key))
        ChatInterruptedPrefs.mark(for: key)
        XCTAssertTrue(ChatInterruptedPrefs.isMarked(for: key))
        XCTAssertTrue(ChatInterruptedPrefs.consume(for: key), "first read must see the mark")
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key), "consume clears it")
        XCTAssertFalse(ChatInterruptedPrefs.consume(for: key), "a second read must never see it again")
    }

    func testClearRemovesAnUnconsumedMark() {
        let key = "test-pref-\(runID)-b"
        allocatedKeys.append(key)
        ChatInterruptedPrefs.mark(for: key)
        ChatInterruptedPrefs.clear(for: key)
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key))
    }

    // Additive-state tolerance: a garbage (non-boolean) value under the
    // raw key must degrade to "not marked", never crash -- the same
    // quarantine-corrupt-but-continue doctrine the file-backed stores use,
    // applied to this UserDefaults-backed one.
    func testGarbageValueDegradesToUnmarkedRatherThanCrashing() {
        let key = "test-pref-\(runID)-c"
        allocatedKeys.append(key)
        UserDefaults.standard.set(["unexpected": "shape"], forKey: "commandem.chatInterrupted.\(key)")
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key))
        XCTAssertFalse(ChatInterruptedPrefs.consume(for: key))
    }

    // MARK: - CommandemChat wiring at the `ready` boundary

    func testApplyInterruptedNoticeShowsBannerOnceThenConsumesTheMarker() {
        let chat = makeChat(pane: "ready-once")
        let key = try! XCTUnwrap(chat.unsentStorageKey)
        ChatInterruptedPrefs.mark(for: key)
        XCTAssertFalse(chat.interruptedNotice)
        chat.applyInterruptedNoticeIfAny()
        XCTAssertTrue(chat.interruptedNotice, "a marked lane must surface the banner on reconnect")
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key), "the durable marker must be consumed, not left for next time")
        // A later reconnect of the SAME lane for a DIFFERENT crash must not
        // find a stale mark lying around.
        chat.interruptedNotice = false
        chat.applyInterruptedNoticeIfAny()
        XCTAssertFalse(chat.interruptedNotice, "nothing marked now, so no banner")
    }

    func testApplyInterruptedNoticeIsANoOpWhenNothingWasMarked() {
        let chat = makeChat(pane: "ready-clean")
        chat.applyInterruptedNoticeIfAny()
        XCTAssertFalse(chat.interruptedNotice, "a normal relaunch with no crash must never show the banner")
    }

    func testDismissClearsTheBannerWithoutMarkingAnythingAgain() {
        let chat = makeChat(pane: "dismiss")
        let key = try! XCTUnwrap(chat.unsentStorageKey)
        ChatInterruptedPrefs.mark(for: key)
        chat.applyInterruptedNoticeIfAny()
        XCTAssertTrue(chat.interruptedNotice)
        chat.dismissInterruptedNotice()
        XCTAssertFalse(chat.interruptedNotice)
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key), "dismiss must never resurrect the durable marker")
    }

    // The owner's explicit requirement: reconnecting/dismissing must never
    // spend a turn. A bare chat (no start(), no stdin) proves `send()` is a
    // silent no-op here -- `lastError` stays nil and no bubble is appended,
    // which is exactly the state `guard let stdin else { return }` leaves
    // behind (see CommandemChat.send). Continue is the ONLY action that
    // calls send() at all; Dismiss (above) never does.
    func testContinueIsAManualSendThatNeverFiresOnItsOwn() {
        let chat = makeChat(pane: "continue")
        chat.interruptedNotice = true
        XCTAssertTrue(chat.messages.isEmpty)
        chat.continueFromInterruption()
        XCTAssertFalse(chat.interruptedNotice, "Continue clears the banner")
        XCTAssertNil(chat.lastError, "a stdin-less send must stay a silent no-op, never surface an error")
        XCTAssertTrue(chat.messages.isEmpty, "with no live process, Continue's send() must not fabricate a bubble")
    }
}

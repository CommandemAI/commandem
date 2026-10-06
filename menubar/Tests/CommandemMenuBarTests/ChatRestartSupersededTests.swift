import XCTest
@testable import CommandemMenuBar

// Mission m-b8e348b0: "Chat pane double-restart after relaunch shrinks the
// visible transcript."
//
// Trigger/evidence: chat_events.log showed a Claude pane resume the SAME
// session TWICE within ~14s (two KEPT-ACROSS-RESTART lines), the second time
// REPLACING a 226-row preload with a 6-row replay -- "why did you just clear
// the chat session." Mechanism (this slice): the deferred-restart sites in
// ChatActions (restartOnCurrentSettings, the stopGenerating fallback,
// retryFlaggedClean, startFreshAfterRefusal, forkConversation, editAndRewind)
// all `stop()` then `start()` after a 300ms sleep. routeTierTurn carried a
// generation guard across that window so a stale closure could not fire a
// SECOND resume once another restart intervened; its six siblings did not. So
// a model switch (etc.) whose 300ms window overlapped the pane's own .task
// restart ran start() twice -- a double resume, and the second one is what
// shrank the transcript.
//
// Fix: start() takes expectedGeneration. A deferred caller captures
// `chat.generation` right after its stop() and passes it; if a newer
// stop()/start() has since advanced the generation, the stale start is a
// no-op (START-SUPERSEDED) instead of a duplicate resume.
//
// This test drives start(expectedGeneration:) directly (a nil binary path
// returns before spawning, so no subprocess) and asserts on `generation`,
// which start() advances exactly once per run that is NOT superseded. RED
// without the guard body (the stale start advances the generation, i.e. runs
// a second resume); GREEN with it.
@MainActor
final class ChatRestartSupersededTests: XCTestCase {
    func testSupersededDeferredStartDoesNotResumeTwice() {
        let c = CommandemChat()
        // A deferred restart's own stop() has just run; it captured this.
        c.stop()
        let capturedByDeferredRestart = c.generation
        // During its 300ms wait, ANOTHER restart intervened (the pane's .task
        // stop()+start(), a second model switch, ...), advancing the generation.
        c.stop()
        XCTAssertNotEqual(c.generation, capturedByDeferredRestart,
                          "an intervening restart must advance the generation")

        // The stale deferred closure now fires. It MUST be a no-op: the newer
        // restart owns the conversation, so this must not issue a second resume.
        let beforeStale = c.generation
        c.start(commandemPath: nil, project: "superseded-test", mode: "default",
                resume: "@latest", expectedGeneration: capturedByDeferredRestart)
        XCTAssertEqual(c.generation, beforeStale,
                       "a superseded deferred start must not run a second resume")
    }

    func testCurrentDeferredStartStillRuns() {
        let c = CommandemChat()
        c.stop()
        let captured = c.generation  // nothing intervenes
        // A deferred start whose expectation still matches the live generation
        // runs normally -- the common case where no second restart raced it.
        c.start(commandemPath: nil, project: "current-test", mode: "default",
                resume: "@latest", expectedGeneration: captured)
        XCTAssertEqual(c.generation, captured &+ 1,
                       "a non-superseded deferred start runs (advances the generation)")
    }

    func testDirectStartIsUnguardedByDefault() {
        // The direct callers (the pane's .task, the cold-start retry,
        // reconnectChat) pass no expectation and must always run.
        let c = CommandemChat()
        let before = c.generation
        c.start(commandemPath: nil, project: "direct-test", mode: "default", resume: "@latest")
        XCTAssertEqual(c.generation, before &+ 1,
                       "a start with no generation expectation is never superseded")
    }
}

import XCTest
@testable import CommandemMenuBar

// Mission m-b78d462e task 2: CommandemChat.detectContinuityHint is the ONE
// place that has both a start() call's PREVIOUS settings (lastStartArgs,
// captured before it is overwritten) and its NEW ones, so it is the only
// place that can confirm the four Swift-decided continuity classes
// (--fork-session is confirmed independently, entirely Go-side, from
// opts.Fork + opts.ResumeID -- see internal/agents.effectiveContinuityReason).
// These cases pin the exact decision shape described in its doc comment,
// including the quota-hold non-reset case the mission explicitly calls out.
@MainActor
final class ContinuityHintTests: XCTestCase {
    private func args(agent: String = "claude", mode: String = "default",
                       model: String = "", account: String = "default") -> CommandemChat.StartArgs {
        CommandemChat.StartArgs(commandemPath: "/usr/bin/true", project: "proj",
                                 mode: mode, model: model, effort: "", agent: agent,
                                 account: account, workbench: false, noSeed: false,
                                 privacyMode: .standard)
    }

    func testNoPreviousLaunchReportsNothing() {
        XCTAssertNil(CommandemChat.detectContinuityHint(
            previous: nil, fork: false, resume: nil, liveSessionID: nil,
            mode: "default", agent: "claude", model: "", account: "default"))
    }

    func testForkIsNeverReportedHere() {
        // chat.go/agentproxy.go confirm fork entirely on their own; reporting
        // it again here would double-tag the same reset.
        XCTAssertNil(CommandemChat.detectContinuityHint(
            previous: args(), fork: true, resume: "sess-1", liveSessionID: "sess-1",
            mode: "acceptEdits", agent: "codex", model: "gpt", account: "work"))
    }

    func testAgentSwitchFiresWithoutRequiringSameSession() {
        // The defining property: restartResume() itself resolves to the NEW
        // agent's OWN last session when the agent differs, so an agent
        // switch's `resume` is almost never == the OLD provider's
        // liveSessionID. Requiring equality here would make this class
        // undetectable, exactly backwards from the mission's headline example.
        XCTAssertEqual("agent_switch", CommandemChat.detectContinuityHint(
            previous: args(agent: "claude"), fork: false,
            resume: "codex-sess-9", liveSessionID: "claude-sess-1",
            mode: "default", agent: "codex", model: "", account: "default"))
    }

    func testAgentSwitchFiresEvenWithNoResumeAtAll() {
        XCTAssertEqual("agent_switch", CommandemChat.detectContinuityHint(
            previous: args(agent: "claude"), fork: false,
            resume: nil, liveSessionID: "claude-sess-1",
            mode: "default", agent: "gemini", model: "", account: "default"))
    }

    func testModeFlipRequiresTheSameLiveSession() {
        XCTAssertEqual("mode_flip", CommandemChat.detectContinuityHint(
            previous: args(mode: "default"), fork: false,
            resume: "sess-1", liveSessionID: "sess-1",
            mode: "acceptEdits", agent: "claude", model: "", account: "default"))
    }

    func testModeFlipIsNotReportedWhenRestartLandsOnADifferentSession() {
        // Picking a different past conversation via the session picker at
        // the same time as changing mode is "open a different conversation",
        // not "reset the one in progress" -- there is no in-progress
        // conversation to have reset.
        XCTAssertNil(CommandemChat.detectContinuityHint(
            previous: args(mode: "default"), fork: false,
            resume: "sess-2", liveSessionID: "sess-1",
            mode: "acceptEdits", agent: "claude", model: "", account: "default"))
    }

    func testModelSwitchRequiresTheSameLiveSession() {
        XCTAssertEqual("model_switch", CommandemChat.detectContinuityHint(
            previous: args(model: "sonnet"), fork: false,
            resume: "sess-1", liveSessionID: "sess-1",
            mode: "default", agent: "claude", model: "opus", account: "default"))
    }

    func testProfileSwitchRequiresTheSameLiveSession() {
        XCTAssertEqual("profile_switch", CommandemChat.detectContinuityHint(
            previous: args(account: "default"), fork: false,
            resume: "sess-1", liveSessionID: "sess-1",
            mode: "default", agent: "claude", model: "", account: "work"))
    }

    // The mission's own caveat: the quota-hold teardown (freezeQueuedIntoHold
    // -> stop()) resumes the SAME session id with EVERY setting unchanged
    // (releaseQuotaHold/resumeInterruptedTurn replay lastStartArgs
    // verbatim). Nothing here should tag that as any kind of reset --
    // whether the server-side cache survives the wait is unmeasured, not
    // assumed either way.
    func testIdenticalRestartReportsNothingTheQuotaHoldCase() {
        XCTAssertNil(CommandemChat.detectContinuityHint(
            previous: args(agent: "claude", mode: "default", model: "opus", account: "work"),
            fork: false, resume: "sess-1", liveSessionID: "sess-1",
            mode: "default", agent: "claude", model: "opus", account: "work"))
    }

    func testAgentSwitchOutranksAModeChangeInTheSameRestart() {
        XCTAssertEqual("agent_switch", CommandemChat.detectContinuityHint(
            previous: args(agent: "claude", mode: "default"), fork: false,
            resume: nil, liveSessionID: "sess-1",
            mode: "acceptEdits", agent: "codex", model: "", account: "default"))
    }
}

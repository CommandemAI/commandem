import XCTest
@testable import CommandemMenuBar

final class MentionRouteTests: XCTestCase {
    func testLeadingMention() {
        for agent in MentionRoute.agents {
            let route = MentionRoute.parse("  @\(agent) inspect this\n", knownAgents: MentionRoute.agents)
            XCTAssertEqual(route.agent, agent)
            XCTAssertEqual(route.remainder, "inspect this")
        }
    }

    func testMidTextAndUnknownNamesRemainUnchanged() {
        for text in ["ask @codex to inspect", "@unknown inspect", "@codexExtra inspect", "@codex", "@codex: ", "", "plain text"] {
            let route = MentionRoute.parse(text, knownAgents: MentionRoute.agents)
            XCTAssertNil(route.agent)
            XCTAssertEqual(route.remainder, text)
        }
        XCTAssertNil(MentionRoute.parse("@codex inspect", knownAgents: ["claude"]).agent)
    }

    func testCaseInsensitiveAndBoundaries() {
        let route = MentionRoute.parse("@CoDeX:\ninspect @gemini", knownAgents: ["CODEX"])
        XCTAssertEqual(route.agent, "codex")
        XCTAssertEqual(route.remainder, "inspect @gemini")
    }

    func testAdmiralAndItsOldNameKeepTheirOwnPath() {
        for text in ["@Commander inspect", "@Admiral inspect"] {
            XCTAssertNil(MentionRoute.parse(text, knownAgents: MentionRoute.agents + ["commander", "admiral"]).agent, text)
            XCTAssertEqual(CommanderSummon.parse(text, agentName: "Commander"), "inspect", text)
        }
    }
    func testTypeaheadOffersAdmiralFirstAndEveryAdapter() {
        // The old name is a hidden alias: typeahead offers Admiral for either default name.
        for name in ["Commander", "Admiral"] {
            XCTAssertEqual(MentionRoute.completions(query: "", commander: name, knownAgents: MentionRoute.agents),
                           ["@Admiral ", "@claude ", "@codex ", "@antigravity ", "@gemini ", "@goose ", "@local "], name)
            XCTAssertEqual(MentionRoute.completions(query: "CO", commander: name, knownAgents: MentionRoute.agents),
                           ["@codex "], name)
        }
    }

    @MainActor
    func testMentionUsesIndependentChildAndKeepsPrimaryTranscript() async {
        let chat = CommandemChat()
        chat.registryPreferenceKey = "fixture#primary"
        chat.messages = [.init(role: "assistant", text: "primary answer")]
        let child = chat.makeMentionTurn("@codex inspect", task: "inspect", agent: "codex")
        XCTAssertTrue(child.isMentionTurn)
        XCTAssertFalse(child.autoContinue)
        XCTAssertEqual(child.pendingResend, "inspect")
        XCTAssertEqual(child.registryPreferenceKey, "fixture#primary#mention:codex")
        XCTAssertEqual(chat.messages.first?.text, "primary answer")
        XCTAssertEqual(chat.messages.last?.sidecarAgent, "codex")
        child.handle(Data(#"{"event":"message","role":"assistant","text":"old answer","historical":true}"#.utf8))
        child.messages.append(.init(role: "assistant", text: "cached previous answer"))
        child.messages.append(.init(role: "user", text: "inspect"))
        child.handle(Data(#"{"event":"message","role":"assistant","text":"inspection complete"}"#.utf8))
        child.handle(Data(#"{"event":"result","session_id":"mention-session"}"#.utf8))
        XCTAssertEqual(chat.messages.last?.sidecarAnswer, "inspection complete")
        XCTAssertEqual(chat.messages.last?.sidecarError, false)
        XCTAssertEqual(child.sessionID, "mention-session")
        XCTAssertNil(chat.sessionID)
        await Task.yield()
        chat.stop()
    }

    @MainActor
    func testFailureAndStopSettleMentionAndTearDownChild() async {
        let chat = CommandemChat()
        let child = chat.makeMentionTurn("@goose inspect", task: "inspect", agent: "goose")
        child.handle(Data(#"{"event":"error","message":"goose CLI not installed"}"#.utf8))
        XCTAssertEqual(chat.messages.last?.sidecarError, true)
        XCTAssertTrue(chat.messages.last?.sidecarAnswer?.contains("goose CLI not installed") == true)
        await Task.yield()
        chat.stop()
        XCTAssertTrue(chat.mentionTurns.isEmpty)
        XCTAssertNil(child.mentionEvent)
    }

    @MainActor
    func testMentionLaunchUsesExistingAdapterPermissionMode() {
        for agent in MentionRoute.agents {
            let args = CommandemChat.launchArguments(project: "fixture", mode: "plan", resume: "mention-session",
                                                    fork: false, model: "", effort: "default", agent: agent)
            XCTAssertEqual(Array(args.prefix(5)), ["chat", "--agent", agent, "--mode", "plan"])
            XCTAssertTrue(args.contains("--resume"))
            XCTAssertEqual(args.last, "fixture")
        }
    }

    @MainActor
    func testMentionApprovalBelongsToChildAndParentStopSettlesBubble() {
        let chat = CommandemChat()
        let child = chat.makeMentionTurn("@codex inspect", task: "inspect", agent: "codex")
        child.handle(Data(#"{"event":"confirm","confirm_id":"approval-1","tool":"Bash","tool_input":"git status"}"#.utf8))
        XCTAssertEqual(child.pendingConfirm?.id, "approval-1")
        XCTAssertNil(chat.pendingConfirm)
        chat.stop()
        XCTAssertTrue(chat.mentionTurns.isEmpty)
        XCTAssertNil(child.pendingConfirm)
        XCTAssertNil(child.mentionEvent)
        XCTAssertEqual(chat.messages.last?.sidecarError, true)
    }

}

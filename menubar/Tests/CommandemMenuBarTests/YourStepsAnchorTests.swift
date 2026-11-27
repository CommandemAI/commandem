import XCTest
@testable import CommandemMenuBar

/// Owner-step anchors resolve to a concrete message, fall back to the saved
/// excerpt with a reason, Get help drafts the step, and Branch from here
/// obeys canRewind. Pure value tests; no chat is started.
@MainActor
final class YourStepsAnchorTests: XCTestCase {
    private let ask = "Please approve the Developer ID identity in Keychain, then tell me when it is done."

    private func msgs() -> (all: [CommandemChat.ChatMessage], ask: CommandemChat.ChatMessage) {
        let u1 = CommandemChat.ChatMessage(role: "user", text: "set up the release")
        let a1 = CommandemChat.ChatMessage(role: "assistant", text: "The profile is ready.   \(ask)")
        let u2 = CommandemChat.ChatMessage(role: "user", text: "ok, doing it")
        let a2 = CommandemChat.ChatMessage(role: "assistant", text: "Much later unrelated reply about tests.")
        return ([u1, a1, u2, a2], a1)
    }

    func testConcreteAnchorJumpsToTheAskingMessageNotTheLastOne() {
        let (all, a1) = msgs()
        let j = NeedsYouAnchor.jump(anchor: "uuid:abc", excerpt: "..." + ask, anchorNote: nil, in: all)
        XCTAssertEqual(j, .message(a1.id), "must land on the asking message, not the last assistant message")
        XCTAssertEqual(NeedsYouAnchor.resolve("latest", in: all), all[3].id, "old data still means the last assistant message")
    }

    // The 6:19 PM false Needs you: "last-ask" is per project, so a Codex tab
    // in the same project must not be marked by a Claude session's question.
    func testLastAskMarksNothingInATabWithoutTheAskingText() {
        let codex = [CommandemChat.ChatMessage(role: "user", text: "status?"),
                     CommandemChat.ChatMessage(role: "assistant", text: "Status: the build is green and the branch is pushed.")]
        XCTAssertNil(NeedsYouAnchor.resolve(NeedsYouAnchor.lastAsk, in: codex, excerpt: "Which approach do you want me to take, A or B?"))
        XCTAssertNil(NeedsYouAnchor.resolve(NeedsYouAnchor.lastAsk, in: codex, excerpt: nil), "an absent excerpt must not fall back to the last message")
        XCTAssertEqual(NeedsYouAnchor.jump(anchor: NeedsYouAnchor.lastAsk, excerpt: nil, anchorNote: nil, in: codex), .none)
    }

    func testLastAskMarksTheOptionsEndingTurnWhoseTailMatches() {
        let tail = "Two ways to do it.\n\n```options\nShip now\nWait for review\n```"
        let asking = CommandemChat.ChatMessage(role: "assistant", text: "Context first. " + tail)
        let later = CommandemChat.ChatMessage(role: "assistant", text: "An unrelated later note about tests.")
        let all = [CommandemChat.ChatMessage(role: "user", text: "go"), asking,
                   CommandemChat.ChatMessage(role: "user", text: "hm"), later]
        XCTAssertEqual(NeedsYouAnchor.resolve(NeedsYouAnchor.lastAsk, in: all, excerpt: tail), asking.id)
    }

    func testMissingMessageShowsExcerptWithReasonInsteadOfDrifting() {
        let (all, _) = msgs()
        let compacted = [all[3]]
        let j = NeedsYouAnchor.jump(anchor: "uuid:abc", excerpt: ask, anchorNote: nil, in: compacted)
        XCTAssertEqual(j, .excerptOnly(reason: NeedsYouAnchor.notLoadedReason))
        XCTAssertNil(NeedsYouAnchor.resolve("uuid:abc", in: compacted, excerpt: ask))
        XCTAssertEqual(NeedsYouAnchor.jump(anchor: "uuid:abc", excerpt: nil, anchorNote: nil, in: all),
                       .excerptOnly(reason: NeedsYouAnchor.notLoadedReason), "no saved excerpt cannot match either")
        XCTAssertEqual(NeedsYouAnchor.jump(anchor: nil, excerpt: ask, anchorNote: nil, in: all), .none)
    }

    func testRedactionMaskDoesNotBreakTheMatch() {
        let (all, _) = msgs()
        let real = CommandemChat.ChatMessage(role: "assistant", text: "Use sk-live-0123456789abcdef now.  \(ask)")
        let masked = "Use [redacted:token] now.  " + ask
        XCTAssertEqual(NeedsYouAnchor.resolve("uuid:abc", in: all + [real], excerpt: masked), real.id)
    }

    func testGetHelpDraftCarriesStepMissionAndExcerpt() {
        let step = YourStep(id: "x", project: "Commandem", taskID: "t-3", title: "Approve the signing identity",
                            missionID: "m-2", missionTitle: "Notarize the release", note: "Open Keychain Access.",
                            anchor: "uuid:abc", chatSession: "claude@l", askExcerpt: "Line one\nLine two")
        let d = StepHelp.draft(for: step)
        for needle in ["Approve the signing identity", "Open Keychain Access.", "m-2", "Notarize the release",
                       "> Line one", "> Line two", "walk me through"] {
            XCTAssertTrue(d.contains(needle), "draft missing \(needle): \(d)")
        }
        XCTAssertFalse(d.contains("\u{2014}"), "no em-dashes in user-facing text")
        // A step with no chat and no excerpt still gets a draft.
        let bare = StepHelp.draft(for: YourStep(id: "y", project: "Pathem", taskID: "t-9", title: "Back up the keystore"))
        XCTAssertTrue(bare.contains("Back up the keystore"))
        XCTAssertFalse(bare.contains("saved, redacted"))
    }

    func testBranchIsGatedByCanRewindAndTargetsTheNextOwnerMessage() {
        let (all, a1) = msgs()
        XCTAssertEqual(StepBranch.plan(messages: all, askID: a1.id, canRewind: false).isUnavailable, true)
        guard case .rewind(let fromEnd, let expect) = StepBranch.plan(messages: all, askID: a1.id, canRewind: true) else {
            return XCTFail("expected a rewind plan")
        }
        XCTAssertEqual(fromEnd, 1)
        XCTAssertEqual(expect, "ok, doing it", "rewind to just before the next owner message keeps the ask")
        // The ask is the last turn: a plain fork.
        XCTAssertEqual(StepBranch.plan(messages: Array(all.prefix(2)), askID: a1.id, canRewind: true), .fork)
        // Not loaded: nothing to branch from.
        XCTAssertEqual(StepBranch.plan(messages: [all[3]], askID: a1.id, canRewind: true).isUnavailable, true)
        // The Go policy gate itself.
        XCTAssertFalse(ChatEditPolicy.canRewind(privacy: .incognito, supportsFork: true))
    }

    func testWireCarriesExcerptIntoTheStep() throws {
        let json = #"{"id":"owner_step:P:t-1","kind":"owner_step","project":"P","reason":"x","ref":"t-1","anchor":"uuid:abc","ask_excerpt":"the ask","anchor_note":"transcript_missing"}"#
        let w = try JSONDecoder().decode(NextItemWire.self, from: Data(json.utf8))
        let s = YourStep(item: NeedsYouBuilder.item(from: w))
        XCTAssertEqual(s?.askExcerpt, "the ask")
        XCTAssertEqual(s?.anchorNote, "transcript_missing")
    }
}

private extension StepBranchPlan {
    var isUnavailable: Bool { if case .unavailable = self { return true } else { return false } }
}

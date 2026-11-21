import Foundation
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-16: "You've reached your Fable limit. Switch to another
/// model ..." produced no recovery. These pin the classifier, the ladder, and
/// the chat's behavior against a recording fake proxy (no real provider).
final class ChatModelLimitClassifierTests: XCTestCase {
    static let ownerText = "You've reached your Fable limit. Switch to another model, or manage usage credits at https://claude.ai/settings/usage?from=cc_cli_limit_message, to continue."

    func testOwnerTextIsAModelLimitNamingFable() {
        XCTAssertEqual(ChatCapacityError.modelLimit(Self.ownerText), .init(model: "Fable"))
        XCTAssertNil(ChatCapacityError.kind(Self.ownerText), "must not enter the account quota hold")
        XCTAssertFalse(ChatCapacityError.isModelCapacity(Self.ownerText))
    }

    func testCloseVariantsClassify() {
        let cases: [(String, String)] = [
            ("You\u{2019}ve reached your Opus limit.", "Opus"),
            ("you have reached your sonnet limit", "Sonnet"),
            ("YOU'VE REACHED YOUR HAIKU LIMIT.", "Haiku"),
            ("Error: You've reached the Fable limit for this plan", "Fable"),
            ("You've reached your Opus 4 limit", "Opus 4"),
        ]
        for (raw, model) in cases {
            XCTAssertEqual(ChatCapacityError.modelLimit(raw)?.model, model, raw)
        }
    }

    func testAccountWideAndOtherWordingKeepsItsClassification() {
        for raw in [
            "You've hit your session limit · resets 1am (America/New_York)",
            "You've hit your limit · resets 1am",
            "usage limit reached",
            "rate_limit_exceeded",
            "You've reached your weekly limit",
            "You've reached your usage limit. Resets at 3pm",
            "You've reached your limit",
            "You've reached your Claude Max limit",
            "You've reached your organization's limit",
            "You've reached your Pro plan limit",
            "Selected model is at capacity. Please try a different model.",
            "Credit balance is too low",
            "the budget limit was discussed",
        ] {
            XCTAssertNil(ChatCapacityError.modelLimit(raw), raw)
        }
        XCTAssertEqual(ChatCapacityError.kind("You've hit your session limit · resets 1am"), .limit)
        XCTAssertEqual(ChatCapacityError.kind("usage limit reached"), .limit)
        XCTAssertEqual(ChatCapacityError.kind("rate_limit_exceeded"), .limit)
        XCTAssertTrue(ChatCapacityError.isModelCapacity("Selected model is at capacity. Please try a different model."))
    }

    func testAmbiguousTextThatAlsoCarriesAnAccountPatternFailsSafe() {
        XCTAssertNil(ChatCapacityError.modelLimit("You've reached your Fable limit. usage limit reached, resets 1am"))
    }
}

/// Antigravity rejecting a selector it does not know. The text below is
/// reconstructed from the owner's report (2026-11-17): the first and last listed
/// models and the --model value are theirs; the middle entry and the separators
/// are assumptions, so the parser is also tested with newline-separated lists.
final class ChatInvalidModelSelectionClassifierTests: XCTestCase {
    static let text = #"invalid model selection (--model "gemini-4-argon-medium" ...): model "gemini-4-argon-medium" is not recognized. Available models: Gemini 3.8 Flash (High), Gemini 3.8 Flash (Low), GPT-OSS 120B (Medium)"#

    func testParsesTheRequestedSelectorAndTheListedModels() {
        let found = ChatCapacityError.invalidModelSelection(Self.text)
        XCTAssertEqual(found?.requested, "gemini-4-argon-medium")
        XCTAssertEqual(found?.available, ["Gemini 3.8 Flash (High)", "Gemini 3.8 Flash (Low)", "GPT-OSS 120B (Medium)"])
    }

    func testNewlineListsParseToo() {
        let raw = "invalid model selection (--model \"x-1\"): model is not recognized.\nAvailable models:\n- Gemini 3.8 Flash (High)\n- GPT-OSS 120B (Medium)"
        XCTAssertEqual(ChatCapacityError.invalidModelSelection(raw)?.available, ["Gemini 3.8 Flash (High)", "GPT-OSS 120B (Medium)"])
    }

    func testOtherErrorsAreNotInvalidSelections() {
        for raw in ["Selected model is at capacity", "You've reached your Fable limit.", "model is not recognized by this tool",
                    "invalid model selection but nothing else", "Individual quota reached. Resets in 3h"] {
            XCTAssertNil(ChatCapacityError.invalidModelSelection(raw), raw)
        }
        XCTAssertNil(ChatCapacityError.kind(Self.text), "not an account quota")
        XCTAssertNil(ChatCapacityError.modelLimit(Self.text), "not a per-model limit")
    }
}

final class QuotaHoldScopeTests: XCTestCase {
    private func hold(family: String?, agent: String = "claude", account: String = "default") -> CommandemChat.QuotaHold {
        .init(kind: .limit, reason: "", resetsAt: nil, hits: 1, startedAt: Date(), sendAtReset: false,
              agent: agent, account: account, family: family)
    }

    func testAModelHoldCoversOnlyItsFamily() {
        let fable = hold(family: "fable")
        XCTAssertTrue(fable.covers(agent: "claude", account: "default", model: "fable"))
        XCTAssertTrue(fable.covers(agent: "claude", account: "default", model: "claude-fable-5"))
        XCTAssertFalse(fable.covers(agent: "claude", account: "default", model: "opus"))
        XCTAssertTrue(fable.covers(agent: "claude", account: "default", model: "default"), "an unknown target is never released on a guess")
    }

    func testAnAccountWideHoldCoversEveryModelOfItsAgentAndAccountOnly() {
        let wide = hold(family: nil)
        XCTAssertTrue(wide.covers(agent: "claude", account: "default", model: "opus"))
        XCTAssertFalse(wide.covers(agent: "codex", account: "default", model: "default"), "another agent is not held")
        XCTAssertFalse(wide.covers(agent: "claude", account: "work", model: "opus"), "another account is not held")
    }

    func testAHoldWithoutProvenanceStillCoversEverything() {
        let legacy = hold(family: nil, agent: "")
        XCTAssertTrue(legacy.covers(agent: "codex", account: "work", model: "gpt"))
    }
}

final class ChatModelFallbackLadderTests: XCTestCase {
    private let catalogue = ["default", "opus", "fable", "sonnet", "haiku"]

    func testFableFallsToOpusThenTheRest() {
        let plan = ChatModelFallback.plan(limited: "Fable", current: "fable", catalogue: catalogue)
        XCTAssertEqual(plan.primary, "opus")
        XCTAssertEqual(plan.others, ["sonnet", "haiku"])
    }

    func testOpusFallsToSonnetAndNeverUpward() {
        let plan = ChatModelFallback.plan(limited: "Opus", current: "opus", catalogue: catalogue)
        XCTAssertEqual(plan.primary, "sonnet")
        XCTAssertEqual(plan.others, ["fable", "haiku"], "a stronger model is a manual choice, never automatic")
    }

    func testHaikuHasNothingBelowButOffersTheRest() {
        let plan = ChatModelFallback.plan(limited: "Haiku", current: "haiku", catalogue: catalogue)
        XCTAssertNil(plan.primary)
        XCTAssertEqual(plan.others, ["fable", "opus", "sonnet"])
    }

    func testHiddenModelsAreNotInTheCatalogueSoTheyAreSkipped() {
        let plan = ChatModelFallback.plan(limited: "Fable", current: "fable", catalogue: ["default", "fable", "sonnet"])
        XCTAssertEqual(plan.primary, "sonnet")
    }

    func testPinnedIdsRankByFamilyAndLimitedFamilyIsExcluded() {
        let plan = ChatModelFallback.plan(limited: "Opus", current: "opus",
                                          catalogue: ["default", "claude-opus-4-1", "claude-sonnet-5", "opus"])
        XCTAssertEqual(plan.primary, "claude-sonnet-5")
        XCTAssertFalse(plan.others.contains("claude-opus-4-1"))
    }

    func testFallbackChainModelLinksReplaceTheDefaultOrder() {
        let plan = ChatModelFallback.plan(limited: "Fable", current: "fable", catalogue: catalogue,
                                          chain: ["haiku", "not-in-catalogue", "fable", "sonnet"])
        XCTAssertEqual(plan.primary, "haiku", "the rule's order wins; a hidden or limited entry is skipped")
        XCTAssertEqual(plan.others.first, "sonnet")
        XCTAssertTrue(plan.others.contains("opus"))
    }

    func testUnusableChainFallsBackToTheDefaultLadder() {
        let plan = ChatModelFallback.plan(limited: "Fable", current: "fable", catalogue: catalogue, chain: ["fable", "gone"])
        XCTAssertEqual(plan.primary, "opus")
    }

    func testUnknownTierOffersEverythingByHandWithNoAutomaticTarget() {
        let plan = ChatModelFallback.plan(limited: "Zeta", current: "default", catalogue: catalogue)
        XCTAssertNil(plan.primary)
        XCTAssertEqual(plan.others, ["opus", "fable", "sonnet", "haiku"])
    }
}

/// Chat-level behavior. A fake `commandem chat` records every spawn (with its
/// --model) and every turn frame, and answers per the mode files.
@MainActor
final class ChatModelLimitChatTests: XCTestCase {
    private var root: URL!
    private var script: URL!
    private var suite: String!
    private var defaults: UserDefaults!
    private var priorDefaults: UserDefaults?
    private var environment: [String: String?] = [:]
    private var chats: [CommandemChat] = []

    override func setUpWithError() throws {
        try super.setUpWithError()
        root = FileManager.default.temporaryDirectory.appendingPathComponent("model-limit-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        script = root.appendingPathComponent("fake-commandem")
        let dir = root.path.replacingOccurrences(of: "'", with: "'\\''")
        let body = #"""
        #!/bin/sh
        umask 077
        [ "$1" = chat ] || { printf '%s\n' '{}'; exit 0; }
        root='\#(dir)'
        model=default; prev=""
        for a in "$@"; do [ "$prev" = "--model" ] && model="$a"; prev="$a"; done
        printf '%s\n' "$model" >> "$root/spawns.log"
        account=default; prev=""
        for a in "$@"; do [ "$prev" = "--account" ] && account="$a"; prev="$a"; done
        printf '%s\n' "$account" >> "$root/accounts.log"
        agent=claude; prev=""
        for a in "$@"; do [ "$prev" = "--agent" ] && agent="$a"; prev="$a"; done
        printf '%s\n' "$agent" >> "$root/agents.log"
        resumed=; prev=""
        for a in "$@"; do
          if [ "$prev" = "--resume" ] && [ "$a" = "synthetic-limit-session" ]; then resumed="$a"; fi
          prev="$a"
        done
        printf '{"event":"hello","provider":"%s","account":"%s","resumed":"%s","capabilities":[]}\n' "$agent" "$account" "$resumed"
        printf '%s\n' '{"event":"session","session_id":"synthetic-limit-session"}'
        printf '%s\n' '{"event":"ready"}'
        while IFS= read -r line; do
          printf '%s\n' "$line" >> "$root/frames.jsonl"
          printf '%s %s\n' "$model" "$line" >> "$root/frames-by-model.log"
          printf '%s %s %s\n' "$account" "$model" "$line" >> "$root/frames-by-account.log"
          [ -f "$root/delay" ] && sleep 1
          mode=$(cat "$root/mode"); limited=$(cat "$root/limited")
          text=""
          case "$mode" in
            unavailable_default)
              if [ "$account" = "default" ] && [ "$model" = "gemini-4-argon-medium" ]; then
                err='invalid model selection (--model "gemini-4-argon-medium" ...): model "gemini-4-argon-medium" is not recognized. Available models: Gemini 3.8 Flash (High), Gemini 3.8 Flash (Low), GPT-OSS 120B (Medium)'
                printf '{"event":"error","message":%s}\n' "$(python3 -c 'import json,sys; print(json.dumps(sys.argv[1]))' "$err")"
                continue
              fi ;;
            ratelimit)
              case "$limited" in *" $model "*)
                printf '%s\n' "{\"event\":\"ratelimit\",\"rate_status\":\"rejected\",\"rate_type\":\"$(cat "$root/ratetype")\"}"
                continue ;;
              esac ;;
            account) text="You've hit your session limit · resets 1am (America/New_York)" ;;
            models) case "$limited" in *" $model "*)
                name=$(printf '%s' "$model" | awk '{print toupper(substr($0,1,1)) substr($0,2)}')
                text="You've reached your $name limit. Switch to another model, or manage usage credits at https://claude.ai/settings/usage?from=cc_cli_limit_message, to continue." ;;
              esac ;;
          esac
          if [ -n "$text" ]; then
            printf '%s\n' "{\"event\":\"message\",\"role\":\"assistant\",\"text\":\"$text\"}"
            if [ "$(cat "$root/shape")" = error ]; then
              printf '%s\n' "{\"event\":\"error\",\"message\":\"$text\"}"
            else
              printf '%s\n' '{"event":"result"}'
            fi
          else
            answer="done on the answering model"
            case "$line" in *'"second"'*) answer="done with the queued message" ;; esac
            printf '{"event":"message","role":"assistant","text":"%s"}\n' "$answer"
            printf '%s\n' '{"event":"result"}'
          fi
          # the real proxy hands the next queued message to claude right after a
          # finished turn; model that gap so a slow decision lets it through
          [ -n "$text" ] && [ -f "$root/release" ] && sleep 0.5
        done
        """#
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        suite = "commandem-model-limit-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        environment = Dictionary(uniqueKeysWithValues: ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map {
            ($0, getenv($0).map { String(cString: $0) })
        })
        for key in environment.keys { setenv(key, root.path, 1) }
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        ChatAutoContinuePrefs.setDefaultOn(false)
        defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
    }

    override func tearDownWithError() throws {
        for chat in chats { chat.stop() }
        chats = []
        TestPrefsOverride.active = priorDefaults
        defaults.removePersistentDomain(forName: suite)
        for (key, value) in environment {
            if let value { setenv(key, value, 1) } else { unsetenv(key) }
        }
        try? FileManager.default.removeItem(at: root)
        try super.tearDownWithError()
    }

    private func waitFor(_ what: String, _ condition: () -> Bool) async throws {
        for _ in 0..<300 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTFail("did not settle: \(what)")
        throw NSError(domain: "ModelLimitFixture", code: 2)
    }

    private func lines(_ name: String) -> [String] {
        ((try? String(contentsOf: root.appendingPathComponent(name), encoding: .utf8)) ?? "")
            .split(separator: "\n").map(String.init)
    }
    private func frames() -> [[String: Any]] {
        lines("frames.jsonl").compactMap {
            (try? JSONSerialization.jsonObject(with: Data($0.utf8))) as? [String: Any]
        }
    }

    private func start(mode: String, limited: [String], shape: String = "error",
                       model: String = "fable", autoFallback: Bool = true,
                       agent: String = "claude", rateType: String = "seven_day_fable") async throws -> CommandemChat {
        try mode.write(to: root.appendingPathComponent("mode"), atomically: true, encoding: .utf8)
        try (" " + limited.joined(separator: " ") + " ").write(to: root.appendingPathComponent("limited"), atomically: true, encoding: .utf8)
        try shape.write(to: root.appendingPathComponent("shape"), atomically: true, encoding: .utf8)
        try rateType.write(to: root.appendingPathComponent("ratetype"), atomically: true, encoding: .utf8)
        defaults.set(autoFallback, forKey: ChatLifecyclePrefs.modelLimitFallbackKey)
        let chat = CommandemChat()
        chats.append(chat)
        chat.modelLadderSource = { _, _, _ in ["default", "opus", "fable", "sonnet", "haiku"] }
        chat.start(commandemPath: script.path, project: "synthetic-limit-project", mode: "default",
                   resume: nil, model: model, agent: agent, account: "default", privacyMode: .standard)
        try await waitFor("chat ready") { chat.isRunning && chat.connected && !chat.loading }
        return chat
    }

    private func userBubbles(_ chat: CommandemChat, _ text: String) -> Int {
        chat.messages.filter { $0.role == "user" && $0.text.hasPrefix(text) }.count
    }

    func testAutomaticFallbackResendsOnceOnTheNextModelWithoutDuplicatingTheBubble() async throws {
        let chat = try await start(mode: "models", limited: ["fable"])
        chat.sendOwnerMessage("summarize the Missions", images: ["/tmp/synthetic-attachment.png"])
        try await waitFor("fallback answered") {
            self.lines("spawns.log").count == 2 && self.frames().count == 2
                && chat.messages.contains { $0.role == "assistant" && $0.text.contains("done on the answering model") }
        }
        XCTAssertEqual(lines("spawns.log"), ["fable", "opus"])
        let sent = frames()
        XCTAssertEqual(sent.compactMap { $0["text"] as? String }, ["summarize the Missions", "summarize the Missions"])
        XCTAssertEqual(sent.map { ($0["images"] as? [String]) ?? [] }, [["/tmp/synthetic-attachment.png"], ["/tmp/synthetic-attachment.png"]],
                       "attachments ride the resend")
        XCTAssertEqual(userBubbles(chat, "summarize the Missions"), 1, "one bubble, not two")
        let label = CommandemChat.modelNoticeName("opus", account: "default")
        XCTAssertTrue(chat.messages.contains { $0.role == "system" && $0.text.hasPrefix("Fable limit reached. Continued this turn on \(label).") },
                      "the notice names the model by the same catalogue label the banner button uses")
        XCTAssertFalse(chat.messages.contains { $0.role == "assistant" && $0.text.contains("reached your Fable limit") })
        XCTAssertNil(chat.modelLimit)
        XCTAssertNil(chat.quotaHold)
        XCTAssertEqual(chat.modelFallbackApplied?.model, "opus", "the picker follows the chat")
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(frames().count, 2, "exactly one resend")
    }

    func testAnAssistantReplyThatQuotesTheLimitSentenceIsOrdinaryText() async throws {
        let chat = try await start(mode: "models", limited: ["fable"], shape: "result")
        chat.messages.append(.init(role: "assistant", text: ChatModelLimitClassifierTests.ownerText))
        chat.sendOwnerMessage("plain question")
        try await waitFor("turn finished") { self.frames().count == 1 && !chat.busy
            && chat.messages.filter { $0.role == "assistant" }.count >= 2 }
        try await Task.sleep(for: .milliseconds(600))
        XCTAssertEqual(lines("spawns.log"), ["fable"], "a quoted sentence never switches model")
        XCTAssertEqual(frames().count, 1)
        XCTAssertNil(chat.modelLimit)
        XCTAssertNil(chat.modelFallbackApplied)
        XCTAssertEqual(userBubbles(chat, "plain question"), 1)
        XCTAssertEqual(chat.messages.filter { $0.role == "assistant" && $0.text.contains("reached your Fable limit") }.count, 2,
                       "neither the earlier quote nor this turn's reply is deleted")
    }

    func testRetryRemovesOnlyLimitLinesAfterTheRefusedBubble() async throws {
        let chat = try await start(mode: "models", limited: ["fable"])
        let earlier = CommandemChat.ChatMessage(role: "assistant", text: ChatModelLimitClassifierTests.ownerText)
        chat.messages.append(earlier)
        chat.sendOwnerMessage("new question")
        try await waitFor("fallback answered") {
            self.lines("spawns.log") == ["fable", "opus"]
                && chat.messages.contains { $0.role == "assistant" && $0.text.contains("done on the answering model") }
        }
        XCTAssertTrue(chat.messages.contains { $0.id == earlier.id }, "an earlier quote is history, not this turn's refusal")
    }

    func testQueuedMessageNeverReachesTheLimitedModelWhileTheRuleIsRead() async throws {
        try "x".write(to: root.appendingPathComponent("release"), atomically: true, encoding: .utf8)
        try "x".write(to: root.appendingPathComponent("delay"), atomically: true, encoding: .utf8)
        let chat = try await start(mode: "models", limited: ["fable"])
        chat.modelLimitRuleSource = { _, _ in
            try? await Task.sleep(for: .milliseconds(900)) // a slow limits read
            return nil
        }
        chat.sendOwnerMessage("first")
        try await waitFor("first in flight") { chat.busy && self.frames().count == 1 }
        chat.sendOwnerMessage("second") // the proxy queues it and releases it when the turn ends
        try await waitFor("second delivered on the fallback") {
            self.lines("frames-by-model.log").contains { $0.hasPrefix("opus ") && $0.contains("second") }
        }
        let byModel = lines("frames-by-model.log")
        XCTAssertFalse(byModel.contains { $0.hasPrefix("fable ") && $0.contains("second") },
                       "the queued message must not reach the limited model: \(byModel)")
        XCTAssertEqual(byModel.filter { $0.contains("second") }.count, 1, "delivered exactly once")
    }

    func testFallbackModelAlsoLimitedStopsAndShowsTheBannerWithoutASecondResend() async throws {
        let chat = try await start(mode: "models", limited: ["fable", "opus"])
        chat.sendOwnerMessage("hard question")
        try await waitFor("second limit shown") { chat.modelLimit != nil }
        let limit = try XCTUnwrap(chat.modelLimit)
        XCTAssertEqual(limit.model, "Opus")
        XCTAssertEqual(limit.primary, "sonnet")
        XCTAssertTrue(limit.autoFailed)
        try await Task.sleep(for: .milliseconds(600))
        XCTAssertEqual(lines("spawns.log"), ["fable", "opus"], "no third spawn")
        XCTAssertEqual(frames().count, 2, "no second automatic resend")
        XCTAssertEqual(userBubbles(chat, "hard question"), 1)
        XCTAssertNil(chat.quotaHold)
    }

    func testAutomaticFallbackOffShowsTheBannerAndDoesNotResend() async throws {
        let chat = try await start(mode: "models", limited: ["fable"], autoFallback: false)
        chat.sendOwnerMessage("hello")
        try await waitFor("banner state") { chat.modelLimit != nil }
        let limit = try XCTUnwrap(chat.modelLimit)
        XCTAssertEqual(limit.model, "Fable")
        XCTAssertEqual(limit.primary, "opus")
        XCTAssertEqual(limit.others, ["sonnet", "haiku"])
        XCTAssertFalse(limit.autoFailed)
        try await Task.sleep(for: .milliseconds(600))
        XCTAssertEqual(lines("spawns.log"), ["fable"])
        XCTAssertEqual(frames().count, 1)
        XCTAssertNil(chat.modelFallbackApplied)
        // The owner's own retry from the banner resends once, bubble not duplicated.
        XCTAssertTrue(chat.retryAfterModelLimit(on: "sonnet"))
        try await waitFor("manual retry answered") {
            self.lines("spawns.log") == ["fable", "sonnet"] && self.frames().count == 2
                && chat.messages.contains { $0.role == "assistant" && $0.text.contains("done on the answering model") }
        }
        XCTAssertEqual(userBubbles(chat, "hello"), 1)
        XCTAssertNil(chat.modelLimit)
    }

    func testAccountWideLimitStillEntersTheQuotaHoldWithNoModelSwitch() async throws {
        let chat = try await start(mode: "account", limited: [])
        chat.sendOwnerMessage("anything")
        try await waitFor("quota hold") { chat.quotaHold != nil }
        XCTAssertEqual(chat.quotaHold?.kind, .limit)
        XCTAssertNil(chat.modelLimit)
        XCTAssertNil(chat.modelFallbackApplied)
        try await Task.sleep(for: .milliseconds(600))
        XCTAssertEqual(lines("spawns.log"), ["fable"], "no model switch")
        XCTAssertEqual(frames().count, 1)
    }

    func testMessageQueuedDuringTheFallbackRestartIsDeliveredNotStuck() async throws {
        try "x".write(to: root.appendingPathComponent("delay"), atomically: true, encoding: .utf8)
        let chat = try await start(mode: "models", limited: ["fable"])
        chat.sendOwnerMessage("first")
        try await waitFor("first in flight") { chat.busy && self.frames().count == 1 }
        chat.messages.append(.init(role: "user", text: "second", queued: true))
        // The fake logs stdin before the app has handled the result events.
        // The completed-response marker proves the queued turn has settled.
        try await waitFor("both frames received and the queued turn completed") {
            self.lines("spawns.log") == ["fable", "opus"]
                && self.frames().compactMap { $0["text"] as? String }.suffix(2) == ["first", "second"]
                && chat.completedResponseText == "done with the queued message"
                && !chat.busy
        }
        XCTAssertFalse(chat.messages.contains { $0.queued }, "nothing left queued behind a dead proxy")
        XCTAssertEqual(userBubbles(chat, "second"), 1)
        XCTAssertEqual(userBubbles(chat, "first"), 1)
    }

    func testResendKeepsAttachmentsEvenWhenTheSendRingForgotTheTurn() async throws {
        let chat = try await start(mode: "models", limited: ["fable"], autoFallback: false)
        chat.sendOwnerMessage("with a picture", images: ["/tmp/synthetic-old.png"])
        try await waitFor("banner state") { chat.modelLimit != nil }
        chat.forgetSentTurnsForTesting()
        XCTAssertTrue(chat.retryAfterModelLimit(on: "opus"))
        try await waitFor("retry delivered") { self.frames().count == 2 }
        XCTAssertEqual(frames().last?["images"] as? [String], ["/tmp/synthetic-old.png"])
    }

    func testFailoverRuleChainOrderIsUsedAndDisclosed() async throws {
        let chat = try await start(mode: "models", limited: ["fable"])
        chat.modelLimitRuleSource = { _, _ in .init(action: "failover", models: ["haiku", "opus"]) }
        chat.sendOwnerMessage("chain question")
        try await waitFor("chain fallback") { self.lines("spawns.log") == ["fable", "haiku"] && self.frames().count == 2 }
        XCTAssertTrue(chat.messages.contains { $0.role == "system" && $0.text.contains("Order taken from your fallback chain.") })
    }

    func testStopRuleStillGetsThePerModelFallbackAndSaysWhichOrderApplied() async throws {
        let chat = try await start(mode: "models", limited: ["fable"])
        chat.modelLimitRuleSource = { _, _ in .init(action: "stop", models: ["haiku"]) }
        chat.sendOwnerMessage("stop rule question")
        try await waitFor("default fallback") { self.lines("spawns.log") == ["fable", "opus"] && self.frames().count == 2 }
        XCTAssertTrue(chat.messages.contains { $0.role == "system" && $0.text.contains("your quota rule is stop") })
    }

    func testUnclassifiedErrorNamingACatalogueModelOffersTheBannerButNeverSwitches() async throws {
        let chat = try await start(mode: "models", limited: [])
        chat.handle(Data(#"{"event":"error","message":"provider refused: sonnet is not available for this plan"}"#.utf8))
        let limit = try XCTUnwrap(chat.modelLimit)
        XCTAssertTrue(limit.named)
        XCTAssertNil(limit.primary, "no automatic target")
        XCTAssertTrue(limit.others.contains("opus"))
        XCTAssertFalse(limit.others.contains("sonnet"))
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(lines("spawns.log"), ["fable"])
    }

    func testTheBannerLabelsModelsWithTheChatsAccount() {
        let named = CommandemChat.ModelLimitState(model: "Fable", detail: "", current: "fable",
            primary: "opus", others: [], autoFailed: false, account: "work")
        XCTAssertEqual(named.account, "work")
    }

    func testUnrecognizedAntigravityModelOffersTheListedModelsAndIsNeverResent() async throws {
        let chat = try await start(mode: "models", limited: [], model: "gemini-4-argon-medium", agent: "antigravity")
        chat.modelLadderSource = { _, _, _ in ["default", "gemini-4-argon-medium", "gemini-3-8-flash-high", "gemini-3-8-flash-low", "gpt-oss-120b-medium"] }
        chat.modelLabelSource = { _, _ in
            ["gemini-3-8-flash-high": "Gemini 3.8 Flash (High)", "gemini-3-8-flash-low": "Gemini 3.8 Flash (Low)",
             "gpt-oss-120b-medium": "GPT-OSS 120B (Medium)"]
        }
        chat.sendOwnerMessage("hello")
        try await waitFor("first turn sent") { self.frames().count == 1 }
        chat.handle(Data(try JSONSerialization.data(withJSONObject: ["event": "error", "message": ChatInvalidModelSelectionClassifierTests.text])))
        let state = try XCTUnwrap(chat.modelLimit)
        XCTAssertEqual(state.requested, "gemini-4-argon-medium")
        XCTAssertEqual(state.others, ["gemini-3-8-flash-high", "gemini-3-8-flash-low", "gpt-oss-120b-medium"])
        XCTAssertNil(state.primary, "never an automatic choice")
        XCTAssertFalse(chat.retryAfterModelLimit(on: "gemini-4-argon-medium"), "the model the account lacks is never resent")
        XCTAssertTrue(chat.retryAfterModelLimit(on: "gemini-3-8-flash-high"))
        try await waitFor("resent on the chosen model") { self.lines("spawns.log").last == "gemini-3-8-flash-high" && self.frames().count == 2 }
        XCTAssertEqual(userBubbles(chat, "hello"), 1)
    }

    /// Quantem tab 5 (owner, 2026-11-17): a hold recorded from a Fable refusal
    /// kept blocking sends after the tab moved to Opus.
    private func holdThenSwitch(rateType: String, to model: String) async throws -> CommandemChat {
        // Fable refuses; Opus answers unless the window is account-wide.
        let chat = try await start(mode: "ratelimit", limited: rateType == "five_hour" ? ["fable", "opus"] : ["fable"],
                                   rateType: rateType)
        chat.sendOwnerMessage("first")
        try await waitFor("hold entered") { chat.quotaHold != nil }
        chat.sendOwnerMessage("second") // held behind the limit
        XCTAssertEqual(chat.heldCount, 1)
        // The pane restarts the chat on the newly selected model (stop, then start).
        chat.stop()
        chat.start(commandemPath: script.path, project: "synthetic-limit-project", mode: "default",
                   resume: nil, model: model, agent: "claude", account: "default", privacyMode: .standard)
        return chat
    }

    func testAFableHoldDoesNotBlockTheTabOnceItSwitchesToOpus() async throws {
        let chat = try await holdThenSwitch(rateType: "seven_day_fable", to: "opus")
        try await waitFor("held message delivered on opus") {
            self.lines("frames-by-model.log").contains { $0.hasPrefix("opus ") && $0.contains("second") }
        }
        XCTAssertNil(chat.quotaHold, "the refused model is not the one in use")
        XCTAssertEqual(chat.heldCount, 0)
    }

    func testAnAccountWideHoldStillBlocksEveryModel() async throws {
        let chat = try await holdThenSwitch(rateType: "five_hour", to: "opus")
        try await waitFor("restarted on opus") { self.lines("spawns.log").last == "opus" }
        try await Task.sleep(for: .milliseconds(600))
        XCTAssertNotNil(chat.quotaHold, "an account-wide window holds every model")
        XCTAssertFalse(self.lines("frames-by-model.log").contains { $0.hasPrefix("opus ") && $0.contains("second") })
    }

    /// A hold saved for Fable must not come back on a tab that is now on Opus.
    func testARestoredFableHoldIsNotRecreatedOnAnOpusTab() async throws {
        let soon = Date().addingTimeInterval(3600).timeIntervalSinceReferenceDate
        let json = """
        {"held":[{"text":"carried over","images":[]}],"holdResetsAt":\(soon),"holdSendAtReset":true,
         "holdCredits":false,"holdReason":"Provider usage limit reached.",
         "holdAgent":"claude","holdAccount":"default","holdFamily":"fable"}
        """
        let snapshot = try JSONDecoder().decode(ChatUnsentPrefs.Snapshot.self, from: Data(json.utf8))
        ChatUnsentPrefs.save(snapshot, for: ChatRegistry.chatStorageKey(for: "synthetic-limit-project", agent: "claude"))
        let chat = try await start(mode: "models", limited: [], model: "opus")
        try await waitFor("restored message delivered") {
            self.lines("frames-by-model.log").contains { $0.hasPrefix("opus ") && $0.contains("carried over") }
        }
        XCTAssertNil(chat.quotaHold, "the refused model is not the one in use")
    }

    /// Switching agent always restarts the session, even under a hold.
    func testSwitchingAgentUnderAHoldStillRestartsTheSession() async throws {
        let chat = try await start(mode: "ratelimit", limited: ["fable"], rateType: "five_hour")
        chat.sendOwnerMessage("first")
        try await waitFor("hold entered") { chat.quotaHold != nil }
        chat.stop()
        chat.start(commandemPath: script.path, project: "synthetic-limit-project", mode: "default",
                   resume: nil, model: "default", agent: "codex", account: "default", privacyMode: .standard)
        try await waitFor("restarted on the other agent") { self.lines("agents.log").last == "codex" }
    }

    /// A hold saved by an older build has no provenance. Once its reset has
    /// passed it must stop blocking the next send.
    func testALegacyHoldWhoseResetHasPassedNoLongerBlocksASend() async throws {
        let chat = try await start(mode: "models", limited: [], model: "opus")
        chat.quotaHold = CommandemChat.QuotaHold(kind: .limit, reason: "Provider usage limit reached.",
            resetsAt: Date().addingTimeInterval(-600), hits: 1, startedAt: Date().addingTimeInterval(-7200), sendAtReset: false)
        chat.sendOwnerMessage("hello after the reset")
        try await waitFor("sent, not held") { self.frames().count == 1 }
        XCTAssertNil(chat.quotaHold)
        XCTAssertEqual(chat.heldCount, 0)
    }

    func testALegacyHoldWithAFutureResetStillBlocks() async throws {
        let chat = try await start(mode: "models", limited: [], model: "opus")
        chat.quotaHold = CommandemChat.QuotaHold(kind: .limit, reason: "Provider usage limit reached.",
            resetsAt: Date().addingTimeInterval(3600), hits: 1, startedAt: Date(), sendAtReset: false)
        chat.sendOwnerMessage("hello before the reset")
        XCTAssertEqual(chat.heldCount, 1)
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(frames().count, 0)
        XCTAssertNotNil(chat.quotaHold)
    }

    func testFallbackPreferenceDefaultsOnAndIsWrittenOnlyWhenToggled() {
        let fresh = ScratchDefaults(suiteName: "commandem-model-limit-pref-" + UUID().uuidString)!
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = fresh
        defer { TestPrefsOverride.active = prior }
        XCTAssertTrue(ChatLifecyclePrefs.modelLimitFallback)
        XCTAssertNil(fresh.object(forKey: ChatLifecyclePrefs.modelLimitFallbackKey), "reading never writes")
        fresh.set(false, forKey: ChatLifecyclePrefs.modelLimitFallbackKey)
        XCTAssertFalse(ChatLifecyclePrefs.modelLimitFallback)
    }

    private func installTwoAccountAntigravityFixture(includeArgonOnNamed: Bool = true) {
        let defaultJSON = #"""
        {"agent":"antigravity","models":["gemini-3-8-flash-high","gemini-3-8-flash-low","gpt-oss-120b-medium"],
         "model_labels":{"gemini-3-8-flash-high":"Gemini 3.8 Flash (High)","gemini-3-8-flash-low":"Gemini 3.8 Flash (Low)","gpt-oss-120b-medium":"GPT-OSS 120B (Medium)"},
         "catalog_status":"available","catalog_text":"default"}
        """#
        _ = ChatProviderModels.acceptAntigravityCatalog(Data(defaultJSON.utf8), account: "default")
        if includeArgonOnNamed {
            let namedJSON = #"""
            {"agent":"antigravity","models":["gemini-4-argon-medium","gemini-3-8-flash-high"],
             "model_labels":{"gemini-4-argon-medium":"Gemini 4 Argon (Medium)","gemini-3-8-flash-high":"Gemini 3.8 Flash (High)"},
             "catalog_status":"available","catalog_text":"scarcrux-gmail"}
            """#
            _ = ChatProviderModels.acceptAntigravityCatalog(Data(namedJSON.utf8), account: "scarcrux-gmail")
        } else {
            AntigravityCatalogState.shared.forget(account: "scarcrux-gmail")
        }
    }

    func testAccountAwarePickerLabelsModelsOnAnotherAccountAndOffersAccountSwitch() throws {
        installTwoAccountAntigravityFixture(includeArgonOnNamed: true)
        defer {
            ChatProviderModels.markAntigravityCatalogUnavailable(account: "default")
            AntigravityCatalogState.shared.forget(account: "scarcrux-gmail")
        }
        XCTAssertEqual(ChatProviderModels.models(for: "antigravity", account: "default"),
                       ["default", "gemini-3-8-flash-high", "gemini-3-8-flash-low", "gpt-oss-120b-medium"])
        let cross = ChatProviderModels.crossAccountModels(for: "antigravity", account: "default")
        XCTAssertEqual(cross, [.init(model: "gemini-4-argon-medium", account: "scarcrux-gmail", label: "Gemini 4 Argon (Medium)")])
        XCTAssertEqual(cross.first?.menuTitle, "Gemini 4 Argon (Medium) · on scarcrux-gmail")
    }

    func testAccountAwareCrossAccountLookupWorksAcrossClaudeCodexGeminiAndAntigravity() {
        let claudeSaved = ClaudeModelCatalog.shared.snapshotForTesting()
        let codexSaved = ChatProviderModels.snapshotCodexForTesting()
        defer {
            ClaudeModelCatalog.shared.restoreForTesting(claudeSaved)
            ChatProviderModels.restoreCodexForTesting(codexSaved)
            ChatProviderModels.geminiCatalog.forget(account: "scarcrux-gmail")
            _ = ChatProviderModels.geminiCatalog.markUnavailable(account: "default")
            AntigravityCatalogState.shared.forget(account: "scarcrux-gmail")
            ChatProviderModels.markAntigravityCatalogUnavailable(account: "default")
        }
        installTwoAccountAntigravityFixture(includeArgonOnNamed: true)
        XCTAssertEqual(ChatProviderModels.accountOffering(model: "gemini-4-argon-medium", agent: "antigravity", excludingAccount: "default"), "scarcrux-gmail")

        let geminiDefault = #"{"agent":"gemini","models":["gemini-2.5-flash"],"model_labels":{"gemini-2.5-flash":"Gemini 2.5 Flash"},"catalog_status":"available","catalog_text":"default"}"#
        let geminiNamed = #"{"agent":"gemini","models":["gemini-2.5-pro","gemini-2.5-flash"],"model_labels":{"gemini-2.5-pro":"Gemini 2.5 Pro","gemini-2.5-flash":"Gemini 2.5 Flash"},"catalog_status":"available","catalog_text":"scarcrux-gmail"}"#
        _ = ChatProviderModels.geminiCatalog.accept(Data(geminiDefault.utf8), account: "default")
        _ = ChatProviderModels.geminiCatalog.accept(Data(geminiNamed.utf8), account: "scarcrux-gmail")
        XCTAssertEqual(ChatProviderModels.accountOffering(model: "gemini-2.5-pro", agent: "gemini", excludingAccount: "default"), "scarcrux-gmail")

        ChatProviderModels.acceptCodexCatalogForTesting(["gpt-5-mini"], account: "default")
        ChatProviderModels.acceptCodexCatalogForTesting(["gpt-5.6-sol", "gpt-5-mini"], account: "work-codex")
        XCTAssertEqual(ChatProviderModels.accountOffering(model: "gpt-5.6-sol", agent: "codex", excludingAccount: "default"), "work-codex")

        _ = ClaudeModelCatalog.shared.accept(Data(#"{"agent":"claude","account":"default","models":["claude-sonnet-4-5"]}"#.utf8), account: "default")
        _ = ClaudeModelCatalog.shared.accept(Data(#"{"agent":"claude","account":"max-acct","models":["claude-opus-5-5","claude-sonnet-4-5"]}"#.utf8), account: "max-acct")
        XCTAssertEqual(ChatProviderModels.accountOffering(model: "claude-opus-5-5", agent: "claude", excludingAccount: "default"), "max-acct")
    }

    func testUnavailableModelAvailableOnAnotherAccountShowsSwitchAccountBannerMarksNotSentAndSendsOnceAfterSwitch() async throws {
        installTwoAccountAntigravityFixture(includeArgonOnNamed: true)
        defer {
            ChatProviderModels.markAntigravityCatalogUnavailable(account: "default")
            AntigravityCatalogState.shared.forget(account: "scarcrux-gmail")
        }
        try "unavailable_default".write(to: root.appendingPathComponent("mode"), atomically: true, encoding: .utf8)
        try "".write(to: root.appendingPathComponent("limited"), atomically: true, encoding: .utf8)
        try "error".write(to: root.appendingPathComponent("shape"), atomically: true, encoding: .utf8)
        let chat = CommandemChat()
        chats.append(chat)
        chat.start(commandemPath: script.path, project: "synthetic-limit-project", mode: "default",
                   resume: nil, model: "gemini-4-argon-medium", agent: "antigravity", account: "default", privacyMode: .standard)
        try await waitFor("chat ready on default") { chat.isRunning && chat.connected && !chat.loading }
        chat.sendOwnerMessage("test")
        try await waitFor("unavailable model banner shown") { chat.modelLimit != nil && !chat.busy }
        let state = try XCTUnwrap(chat.modelLimit)
        XCTAssertEqual(state.requested, "gemini-4-argon-medium")
        XCTAssertEqual(state.availableOnAccount, "scarcrux-gmail")
        XCTAssertEqual(state.bannerTitle(agent: "antigravity"),
                       "Gemini 4 Argon (Medium) is on your scarcrux-gmail account; this chat uses default · Switch account")
        let userBubble = try XCTUnwrap(chat.messages.last(where: { $0.role == "user" }))
        XCTAssertTrue(userBubble.notSent, "message submitted while model is unavailable must be marked Not sent")
        XCTAssertEqual(frames().count, 1, "never silently resent to another model")

        XCTAssertTrue(chat.switchAccountAfterModelLimit(to: "scarcrux-gmail"))
        try await waitFor("held message sent once on scarcrux-gmail") {
            self.lines("accounts.log") == ["default", "scarcrux-gmail"]
                && self.lines("frames-by-account.log").contains { $0.hasPrefix("scarcrux-gmail gemini-4-argon-medium ") && $0.contains("test") }
                && chat.messages.contains { $0.role == "assistant" && $0.text.contains("done on the answering model") }
        }
        XCTAssertNil(chat.modelLimit, "stale banner must clear when switching account")
        XCTAssertNil(chat.lastError, "stale error must clear when switching account")
        XCTAssertEqual(userBubbles(chat, "test"), 1, "held message sends once without duplicating the bubble")
        XCTAssertFalse(chat.messages.contains { $0.notSent }, "Not sent status clears once delivered")
    }

    func testUnavailableModelOnNoAccountOffersClosestModelAndNeverSwitchesSilently() async throws {
        installTwoAccountAntigravityFixture(includeArgonOnNamed: false)
        defer {
            ChatProviderModels.markAntigravityCatalogUnavailable(account: "default")
            AntigravityCatalogState.shared.forget(account: "scarcrux-gmail")
        }
        try "unavailable_default".write(to: root.appendingPathComponent("mode"), atomically: true, encoding: .utf8)
        try "".write(to: root.appendingPathComponent("limited"), atomically: true, encoding: .utf8)
        try "error".write(to: root.appendingPathComponent("shape"), atomically: true, encoding: .utf8)
        let chat = CommandemChat()
        chats.append(chat)
        chat.start(commandemPath: script.path, project: "synthetic-limit-project", mode: "default",
                   resume: nil, model: "gemini-4-argon-medium", agent: "antigravity", account: "default", privacyMode: .standard)
        try await waitFor("chat ready on default") { chat.isRunning && chat.connected && !chat.loading }
        chat.sendOwnerMessage("test")
        try await waitFor("unavailable model banner shown") { chat.modelLimit != nil && !chat.busy }
        let state = try XCTUnwrap(chat.modelLimit)
        XCTAssertNil(state.availableOnAccount)
        XCTAssertEqual(state.closestModel, "gemini-3-8-flash-high")
        XCTAssertEqual(state.bannerTitle(agent: "antigravity"),
                       "Gemini 4 Argon (Medium) is no longer offered · Switch to Gemini 3.8 Flash (High)")
        XCTAssertTrue(chat.messages.last(where: { $0.role == "user" })?.notSent == true)
        XCTAssertEqual(frames().count, 1, "never sent to a different model without the owner's tap")

        let closest = try XCTUnwrap(state.closestModel)
        XCTAssertTrue(chat.retryAfterModelLimit(on: closest))
        try await waitFor("resent on closest model after owner tap") {
            self.lines("spawns.log") == ["gemini-4-argon-medium", "gemini-3-8-flash-high"]
                && chat.messages.contains { $0.role == "assistant" && $0.text.contains("done on the answering model") }
        }
        XCTAssertNil(chat.modelLimit)
        XCTAssertEqual(userBubbles(chat, "test"), 1)
    }

    func testStaleBannerClearsAndMidSendAccountSwitchHoldsAndDeliversOnNewAccount() async throws {
        installTwoAccountAntigravityFixture(includeArgonOnNamed: true)
        defer {
            ChatProviderModels.markAntigravityCatalogUnavailable(account: "default")
            AntigravityCatalogState.shared.forget(account: "scarcrux-gmail")
        }
        try "unavailable_default".write(to: root.appendingPathComponent("mode"), atomically: true, encoding: .utf8)
        try "".write(to: root.appendingPathComponent("limited"), atomically: true, encoding: .utf8)
        try "error".write(to: root.appendingPathComponent("shape"), atomically: true, encoding: .utf8)
        try "x".write(to: root.appendingPathComponent("delay"), atomically: true, encoding: .utf8)
        let chat = CommandemChat()
        chats.append(chat)
        chat.start(commandemPath: script.path, project: "synthetic-limit-project", mode: "default",
                   resume: nil, model: "gemini-4-argon-medium", agent: "antigravity", account: "default", privacyMode: .standard)
        try await waitFor("chat ready on default") { chat.isRunning && chat.connected && !chat.loading }
        // Simulate a prior error banner from default, then a send coinciding with an account switch to scarcrux-gmail.
        chat.modelLimit = .init(model: "Gemini 4 Argon (Medium)", detail: "not recognized",
                                current: "gemini-4-argon-medium", primary: nil, others: [],
                                autoFailed: false, named: true, account: "default", requested: "gemini-4-argon-medium")
        chat.lastError = "invalid model selection"
        chat.sendOwnerMessage("test")
        try? FileManager.default.removeItem(at: root.appendingPathComponent("delay"))
        chat.stop()
        chat.start(commandemPath: script.path, project: "synthetic-limit-project", mode: "default",
                   resume: "synthetic-limit-session", model: "gemini-4-argon-medium",
                   agent: "antigravity", account: "scarcrux-gmail", privacyMode: .standard)
        XCTAssertNil(chat.modelLimit, "stale model-limit banner must clear when new launch starts")
        XCTAssertNil(chat.lastError, "stale error must clear when new launch starts")
        try await waitFor("mid-switch message delivered on scarcrux-gmail") {
            self.lines("frames-by-account.log").contains { $0.hasPrefix("scarcrux-gmail gemini-4-argon-medium ") && $0.contains("test") }
                && chat.messages.contains { $0.role == "assistant" && $0.text.contains("done on the answering model") }
        }
        XCTAssertEqual(userBubbles(chat, "test"), 1)
    }
}

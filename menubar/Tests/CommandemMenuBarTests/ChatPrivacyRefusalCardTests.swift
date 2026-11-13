import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// The refusal card's (owner request): only the owner's click acknowledges, the
/// app waits for the proxy's reply, and the same message goes out again with
/// the authorship it had. A recording fake proxy stands in for the CLI; it
/// refuses the first turn and answers an acknowledgement line.
@MainActor
final class ChatPrivacyRefusalCardTests: XCTestCase {
    private static let occurrence = "po-0123456789abcdef01234567"
    private var root: URL!
    private var script: URL!
    private var frames: URL!
    private var suite: String!
    private var defaults: UserDefaults!
    private var priorDefaults: UserDefaults?
    private var priorJournal: URL?
    private var environment: [String: String?] = [:]
    private var chats: [CommandemChat] = []

    override func setUpWithError() throws {
        try super.setUpWithError()
        root = FileManager.default.temporaryDirectory.appendingPathComponent("privacy-card-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        script = root.appendingPathComponent("fake-commandem")
        frames = root.appendingPathComponent("frames.jsonl")
        let dir = root.path.replacingOccurrences(of: "'", with: "'\\''")
        // The first turn line is refused; `ackable` and `accept` are read from
        // files so each case sets them before it starts the chat.
        let body = """
        #!/bin/sh
        umask 077
        [ "$1" = chat ] || { printf '%s\\n' '{}'; exit 0; }
        root='\(dir)'
        ackable=$(cat "$root/ackable")
        accept=$(cat "$root/accept")
        rule=$(cat "$root/rule")
        printf '%s\\n' '{"event":"hello","provider":"codex","resumed":"","capabilities":[]}'
        printf '%s\\n' '{"event":"session","session_id":"synthetic-card-session"}'
        printf '%s\\n' '{"event":"ready"}'
        turns=0
        while IFS= read -r line; do
          printf '%s\\n' "$line" >> "$root/frames.jsonl"
          case "$line" in
            *'"type":"privacy_ack"'*)
              printf '%s\\n' "{\\"event\\":\\"notice\\",\\"text\\":\\"Privacy acknowledged. Send the message again.\\",\\"privacy_ack\\":{\\"occurrence_id\\":\\"\(Self.occurrence)\\",\\"accepted\\":$accept}}" ;;
            *)
              turns=$((turns + 1))
              if [ "$turns" -eq 1 ]; then
                printf '%s\\n' "{\\"event\\":\\"error\\",\\"message\\":\\"privacy gate requires acknowledgement\\",\\"privacy\\":{\\"kind\\":\\"review_required\\",\\"phase\\":\\"turn\\",\\"audit_failed\\":false,\\"occurrence_id\\":\\"\(Self.occurrence)\\",\\"ackable\\":$ackable,\\"categories\\":[\\"email_address\\"],\\"rule_id\\":\\"$rule\\",\\"rule_source\\":\\"global_setting\\",\\"cause\\":\\"sensitive_findings\\"}}"
              fi ;;
          esac
        done
        """
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        suite = "commandem-privacy-card-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        priorDefaults = TestPrefsOverride.active
        priorJournal = InteractionEventJournal.pathOverride
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        InteractionEventJournal.resetForTesting()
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
        InteractionEventJournal.flushForTesting()
        InteractionEventJournal.pathOverride = priorJournal
        InteractionEventJournal.resetForTesting()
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
        throw NSError(domain: "PrivacyCardFixture", code: 2)
    }

    private func received() -> [[String: Any]] {
        guard let bytes = try? Data(contentsOf: frames) else { return [] }
        return bytes.split(separator: 10).compactMap {
            (try? JSONSerialization.jsonObject(with: Data($0))) as? [String: Any]
        }
    }

    private func startedChat(ackable: Bool, accept: Bool = true, rule: PrivacyRuleID = .ownerAsk) async throws -> CommandemChat {
        try (ackable ? "true" : "false").write(to: root.appendingPathComponent("ackable"), atomically: true, encoding: .utf8)
        try (accept ? "true" : "false").write(to: root.appendingPathComponent("accept"), atomically: true, encoding: .utf8)
        try rule.rawValue.write(to: root.appendingPathComponent("rule"), atomically: true, encoding: .utf8)
        let chat = CommandemChat()
        chats.append(chat)
        chat.start(commandemPath: script.path, project: "synthetic-card-project", mode: "default",
                   resume: nil, agent: "codex", account: "default", privacyMode: .standard)
        try await waitFor("chat ready") { chat.isRunning && chat.connected && !chat.loading }
        return chat
    }

    private func refusedIssue(_ chat: CommandemChat) async throws -> ChatPrivacyIssueOccurrence {
        try await waitFor("refusal presented") { chat.privacyIssue != nil }
        return try XCTUnwrap(chat.privacyIssue)
    }

    func testSendAnywayAcknowledgesThenResendsTheSameMessageWithTheSameAuthorship() async throws {
        let chat = try await startedChat(ackable: true)
        chat.sendOwnerMessage("synthetic note for jane", authorship: .ownerComposed)
        let issue = try await refusedIssue(chat)
        XCTAssertTrue(issue.offersSendAnyway)
        XCTAssertEqual(issue.kinds, ["email_address"])
        XCTAssertEqual(issue.ruleID, .ownerAsk)
        XCTAssertNil(chat.pendingDraft, "an answerable refusal keeps the message; it is not pushed back to the composer")
        // Nothing acknowledges on its own.
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(received().count, 1, "only the refused turn was written before the owner answered")
        XCTAssertEqual(chat.privacyIssue?.ackState, .idle)

        chat.acknowledgePrivacyIssue(id: issue.id)
        XCTAssertEqual(chat.privacyIssue?.ackState, .waiting, "the app waits for the proxy's reply")
        try await waitFor("ack then resend") { self.received().count == 3 }
        let lines = received()
        XCTAssertEqual(lines[1]["type"] as? String, "privacy_ack")
        XCTAssertEqual(lines[1]["occurrence_id"] as? String, Self.occurrence)
        XCTAssertNil(lines[1]["text"], "an acknowledgement is not a message")
        XCTAssertEqual(lines[2]["text"] as? String, lines[0]["text"] as? String, "the same message")
        XCTAssertEqual(lines[2]["authorship"] as? String, ChatPrivacyAuthorship.ownerComposed.rawValue)
        XCTAssertEqual(lines[0]["authorship"] as? String, ChatPrivacyAuthorship.ownerComposed.rawValue)
        try await waitFor("card cleared") { chat.privacyIssue == nil }
        XCTAssertEqual(chat.messages.filter { $0.role == "user" }.count, 1, "the transcript shows the message once")
        XCTAssertNil(chat.notice, "the proxy's ack text is never a notice")
    }

    func testANonAckableRefusalOffersNoSendAndCannotBeAcknowledged() async throws {
        let chat = try await startedChat(ackable: false, rule: .ownerBlock)
        chat.sendOwnerMessage("synthetic blocked note", authorship: .ownerComposed)
        let issue = try await refusedIssue(chat)
        XCTAssertFalse(issue.offersSendAnyway)
        XCTAssertEqual(issue.reason, PrivacyRuleID.ownerBlock.explanation + " This comes from your setting for all projects.")
        XCTAssertEqual(chat.pendingDraft, "synthetic blocked note", "the text goes back to the composer as before")
        chat.acknowledgePrivacyIssue(id: issue.id)
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(received().count, 1, "no acknowledgement line can be written for it")
        XCTAssertEqual(chat.privacyIssue?.ackState, .idle)
    }

    /// A note the app sends by itself can be refused, but the app never answers
    /// for the owner: no acknowledgement is written until the owner clicks, a
    /// wrong card id writes nothing, and the resend keeps the note's authorship.
    func testAnAutomaticSendNeverAcknowledgesItself() async throws {
        let chat = try await startedChat(ackable: true, rule: .otherAsk)
        chat.sendNamedAnnounce("synthetic mounted note for jane", authorship: .automatic) { _ in }
        let issue = try await refusedIssue(chat)
        try await Task.sleep(for: .milliseconds(400))
        XCTAssertEqual(received().count, 1, "an automatic send must not acknowledge its own refusal")
        XCTAssertEqual(received().first?["authorship"] as? String, ChatPrivacyAuthorship.automatic.rawValue)
        chat.acknowledgePrivacyIssue(id: UUID())
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(received().count, 1, "only the card the owner sees can be answered")
        // Unconditional: this used to return early when no Send anyway was
        // offered, so the authorship assertion below could silently not run.
        XCTAssertTrue(issue.offersSendAnyway, "an ackable refusal of resendable text offers Send anyway")
        chat.acknowledgePrivacyIssue(id: issue.id)
        try await waitFor("owner's answer resends") { self.received().count == 3 }
        XCTAssertEqual(received()[2]["authorship"] as? String, ChatPrivacyAuthorship.automatic.rawValue,
                       "the owner's click does not turn the note into the owner's text")
    }

    func testARefusedAcknowledgementSendsNothingAndEditReturnsTheText() async throws {
        let chat = try await startedChat(ackable: true, accept: false)
        chat.sendOwnerMessage("synthetic note to edit", authorship: .ownerRelayed)
        let issue = try await refusedIssue(chat)
        chat.acknowledgePrivacyIssue(id: issue.id)
        try await waitFor("ack refused") { chat.privacyIssue?.ackState == .refused }
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(received().count, 2, "the turn and the ack only; nothing was resent")
        chat.editPrivacyRefusedMessage(id: issue.id)
        XCTAssertNil(chat.privacyIssue)
        XCTAssertEqual(chat.pendingDraft, "synthetic note to edit")
    }

    func testPayloadDecodesAdditiveFieldsAndStaysSafeWithoutThem() throws {
        func decode(_ json: String) throws -> ChatPrivacyIssuePayload.Value? {
            try JSONDecoder().decode(ChatPrivacyIssuePayload.self, from: Data(json.utf8)).value
        }
        let legacy = try XCTUnwrap(decode(#"{"kind":"blocked","phase":"turn","audit_failed":false}"#))
        XCTAssertFalse(legacy.ackable)
        XCTAssertNil(legacy.occurrenceID)
        XCTAssertNil(legacy.cause)
        let noID = try XCTUnwrap(decode(#"{"kind":"review_required","phase":"turn","audit_failed":false,"ackable":true}"#))
        XCTAssertFalse(noID.ackable, "ackable without a valid occurrence id is not answerable")
        let badID = try XCTUnwrap(decode(#"{"kind":"review_required","phase":"turn","audit_failed":false,"ackable":true,"occurrence_id":"po-XYZ"}"#))
        XCTAssertFalse(badID.ackable)
        let full = try XCTUnwrap(decode(#"{"kind":"blocked","phase":"turn","audit_failed":false,"cause":"credential","authorship":"relayed","rule_id":"other_block","rule_source":"project_setting","categories":["email_address","not a kind!"]}"#))
        XCTAssertEqual(full.cause, .credential)
        XCTAssertEqual(full.authorship, .relayed)
        XCTAssertEqual(full.ruleID, .otherBlock)
        XCTAssertEqual(full.ruleSource, .projectSetting)
        XCTAssertEqual(full.kinds, ["email_address"])
    }
}

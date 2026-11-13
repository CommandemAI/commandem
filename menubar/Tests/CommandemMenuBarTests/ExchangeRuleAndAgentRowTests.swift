import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner screenshots 2026-11-13 (Conversation + Vivid): "too many horizontal lines" (a hairline above every
/// user header, including steering messages with tool rows between), and a collapsed agent-start tool row that
/// printed raw JSON arguments.
@MainActor
final class ExchangeRuleAndAgentRowTests: XCTestCase {
    override func tearDown() {
        TranscriptDoc.legacyExchangeRuleForTesting = false
        super.tearDown()
    }

    private func style(_ preset: ChatStylePreset) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        s.apply(look: Snapshot.chatLook(for: preset, colour: .vivid))
        s.colour = .vivid
        return s
    }

    private func msg(_ role: String, _ text: String, steering: Bool = false) -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: role, text: text)
        m.steering = steering
        return m
    }

    private func tool() -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "tool", text: "")
        m.toolName = "Bash"; m.toolInput = "ls"; m.toolResult = "ok"
        return m
    }

    /// Message index (of the user messages) -> whether its fragment carries a hairlineTop band.
    private func rules(_ messages: [CommandemChat.ChatMessage], _ preset: ChatStylePreset) -> [Int] {
        let built = TranscriptDoc.buildWithRanges(messages, style: style(preset), newMarker: nil)
        var found: [Int] = []
        for (i, m) in messages.enumerated() where m.role == "user" {
            guard let r = built.ranges[m.id] else { continue }
            var has = false
            built.text.enumerateAttribute(TranscriptDoc.bandAttr, in: r) { v, _, _ in
                if let d = v as? BandDecoration, d.kind == .hairlineTop { has = true }
            }
            if has { found.append(i) }
        }
        return found
    }

    private var threeUsers: [CommandemChat.ChatMessage] {
        [msg("user", "first"), tool(), msg("user", "steer one", steering: true), tool(), msg("user", "steer two", steering: true)]
    }

    func testConversationDrawsNoExchangeHairlineAtAll() {
        XCTAssertEqual(rules(threeUsers, .conversation), [])
        XCTAssertEqual(rules([msg("user", "q"), msg("assistant", "a"), msg("user", "q2")], .conversation), [],
                       "a bubble look needs no rule after an assistant reply either")
    }

    func testConsoleAndPageDrawOneOnlyAfterAnAssistantReplyWithProse() {
        for preset in [ChatStylePreset.console, .page] {
            XCTAssertEqual(rules(threeUsers, preset), [], "\(preset.name): never between users, never above the first")
            let doc = [msg("user", "q"), msg("assistant", "a reply"), tool(), msg("user", "q2"),
                       tool(), msg("user", "steer", steering: true)]
            XCTAssertEqual(rules(doc, preset), [3], "\(preset.name): exactly one, above the user after the reply")
            XCTAssertEqual(rules([msg("assistant", "hello"), msg("user", "q")], preset), [1])
            XCTAssertEqual(rules([msg("user", "a"), msg("assistant", "  \n"), msg("user", "b")], preset), [],
                           "an assistant message with no visible prose does not count")
        }
    }

    /// Seen red: the pre-fix rule draws a hairline above every later user header, in Conversation too.
    func testTheControlReproducesTheOwnerScreenshot() {
        TranscriptDoc.legacyExchangeRuleForTesting = true
        XCTAssertEqual(rules(threeUsers, .conversation).count, 2, "legacy behaviour: a rule above each later user message")
        TranscriptDoc.legacyExchangeRuleForTesting = false
        XCTAssertEqual(rules(threeUsers, .conversation), [])
    }

    // MARK: agent start row

    /// The wording is pinned in ChatLookAuditTests ("Started agent: <description> (<type>)" at every colour
    /// level). This keeps the other half: an ordinary tool row still prints its input.
    func testAnOrdinaryToolRowStillPrintsItsInput() {
        var bash = CommandemChat.ChatMessage(role: "tool", text: "")
        bash.toolName = "Bash"; bash.toolInput = "ls -la"; bash.toolResult = "done"
        XCTAssertTrue(TranscriptDoc.buildWithRanges([bash], style: style(.conversation), newMarker: nil).text.string.contains("ls -la"))
    }
}

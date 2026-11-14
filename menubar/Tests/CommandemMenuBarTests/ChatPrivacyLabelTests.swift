import AppKit
import XCTest
@testable import CommandemMenuBar

/// The label on a message that carried personal data and was sent: one quiet
/// chip in the transcript document, never a banner, a notice or a second chip.
@MainActor
final class ChatPrivacyLabelTests: XCTestCase {
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    private func decode(_ json: String) throws -> ChatPrivacyLabelPayload {
        try JSONDecoder().decode(ChatPrivacyLabelPayload.self, from: Data(json.utf8))
    }

    private func labelEvent(message: UUID, categories: String = #"["email_address"]"#,
                            extra: String = "") -> Data {
        Data(#"{"event":"notice","text":"Personal data detected (email_address); sent, not blocked.","user_message_id":"\#(message.uuidString)","privacy_label":{"message_id":"\#(message.uuidString)","categories":\#(categories),"rule_id":"owner_label","rule_source":"default","authorship":"owner_composed"\#(extra)}}"#.utf8)
    }

    private func chatWithUserMessage() -> (CommandemChat, UUID) {
        let chat = CommandemChat()
        let message = CommandemChat.ChatMessage(role: "user", text: "synthetic message with an address")
        chat.messages = [message, CommandemChat.ChatMessage(role: "assistant", text: "synthetic reply")]
        return (chat, message.id)
    }

    private func occurrences(of needle: String, in text: String) -> Int {
        text.components(separatedBy: needle).count - 1
    }

    func testPayloadKeepsOnlyClosedValuesAndNeedsItsMessage() throws {
        let id = UUID()
        let good = try XCTUnwrap(decode(#"{"message_id":"\#(id.uuidString)","categories":["payment_card","email_address","email_address"],"inserted_content":true,"rule_id":"log_only_default","rule_source":"project_setting","authorship":"relayed"}"#).value)
        XCTAssertEqual(good.messageID, id)
        XCTAssertEqual(good.label.kinds, ["email_address", "payment_card"])
        XCTAssertTrue(good.label.insertedContent)
        XCTAssertEqual(good.label.ruleID, .logOnlyDefault)
        XCTAssertEqual(good.label.ruleSource, .projectSetting)
        XCTAssertEqual(good.label.authorship, .relayed)
        XCTAssertEqual(good.label.chipText, "Personal data: email, card number")

        XCTAssertNil(try decode(#"{"categories":["email_address"]}"#).value, "a label must name its message")
        XCTAssertNil(try decode(#"{"message_id":"not-a-uuid","categories":["email_address"]}"#).value)
        // Anything that is not a category-shaped token is dropped, so a value
        // can never ride this field into the transcript.
        XCTAssertNil(try decode(#"{"message_id":"\#(id.uuidString)","categories":["jane.doe@example.org","4242 4242"]}"#).value)
        let unknown = try XCTUnwrap(decode(#"{"message_id":"\#(id.uuidString)","categories":["future_kind"],"rule_id":"future_rule","rule_source":"future_source","authorship":"future"}"#).value)
        XCTAssertNil(unknown.label.ruleID)
        XCTAssertNil(unknown.label.ruleSource)
        XCTAssertEqual(unknown.label.authorship, .unknown)
        XCTAssertEqual(unknown.label.chipText, "Personal data: personal data")
        XCTAssertFalse(unknown.label.chipText.contains("future_kind"), "an unrecognised kind never shows as a raw token")
    }

    func testALabelBecomesOneChipOnItsMessageAndNeverANotice() {
        let (chat, id) = chatWithUserMessage()
        chat.handle(labelEvent(message: id))
        XCTAssertEqual(chat.messages.first?.privacyLabel?.kinds, ["email_address"])
        XCTAssertNil(chat.notice, "a label is not a notice")
        XCTAssertNil(chat.privacyIssue)
        XCTAssertNil(chat.lastError)
        XCTAssertEqual(chat.messages.count, 2, "a label adds no row")

        // The same label again, and a second label for the same message: still
        // one label, with the kinds merged.
        chat.handle(labelEvent(message: id))
        chat.handle(labelEvent(message: id, categories: #"["payment_card"]"#))
        XCTAssertEqual(chat.messages.first?.privacyLabel?.kinds, ["email_address", "payment_card"])
        XCTAssertNil(chat.notice)
    }

    func testALabelThatCannotBePlacedIsDroppedQuietly() {
        let (chat, id) = chatWithUserMessage()
        chat.handle(labelEvent(message: UUID()))
        chat.handle(Data(#"{"event":"notice","text":"Personal data detected (email_address); sent, not blocked.","privacy_label":{"categories":["email_address"]}}"#.utf8))
        chat.handle(Data(#"{"event":"notice","text":"Personal data detected (x); sent, not blocked.","privacy_label":null}"#.utf8))
        XCTAssertNil(chat.messages.first(where: { $0.id == id })?.privacyLabel)
        XCTAssertNil(chat.notice, "the proxy's plain-text copy of a label never falls back to the notice slot")
        // An ordinary notice still shows.
        chat.handle(Data(#"{"event":"notice","text":"synthetic ordinary notice"}"#.utf8))
        XCTAssertEqual(chat.notice, "synthetic ordinary notice")
    }

    func testTheDocumentShowsExactlyOneChipWithItsReasonAndSettingLink() throws {
        var message = CommandemChat.ChatMessage(role: "user", text: "synthetic message with an address")
        let plain = TranscriptDoc.build([message], style: style, newMarker: nil)
        XCTAssertEqual(occurrences(of: "Personal data:", in: plain.string), 0, "no label, no chip")

        let label = ChatPrivacyLabel(kinds: ["email_address"], insertedContent: false, ruleID: .ownerLabel,
                                     ruleSource: .globalSetting, authorship: .ownerComposed)
        message.privacyLabel = label
        for _ in 0..<3 { // rebuilding never repeats the chip
            let doc = TranscriptDoc.build([message], style: style, newMarker: nil)
            XCTAssertEqual(occurrences(of: "Personal data: email", in: doc.string), 1)
            let range = (doc.string as NSString).range(of: "Personal data: email")
            let tip = try XCTUnwrap(doc.attribute(.toolTip, at: range.location, effectiveRange: nil) as? String)
            XCTAssertTrue(tip.contains("Sent with a label, not blocked"))
            XCTAssertTrue(tip.contains(PrivacyRuleID.ownerLabel.explanation), "the hover names the rule")
            XCTAssertTrue(tip.contains(PrivacyRuleSource.globalSetting.explanation), "the hover names the source")
            XCTAssertTrue(tip.contains(ChatPrivacyLabel.settingsPath), "the hover says where the setting is")
            XCTAssertFalse(tip.contains("\u{2014}"), "no em-dash in user-facing strings")
            let link = try XCTUnwrap(doc.attribute(.link, at: range.location, effectiveRange: nil) as? URL)
            let hit = try XCTUnwrap(TranscriptDoc.parseLink(link))
            XCTAssertEqual(hit.action, TranscriptDoc.privacyLabelAction)
            XCTAssertEqual(hit.id, message.id)
        }
        // The chip sits on the header line, before the message body: no row of its own.
        let doc = TranscriptDoc.build([message], style: style, newMarker: nil)
        let text = doc.string as NSString
        let chip = text.range(of: "Personal data: email")
        let body = text.range(of: "synthetic message with an address")
        XCTAssertLessThan(chip.location, body.location)
        let headerLine = text.substring(with: text.lineRange(for: chip))
        XCTAssertTrue(headerLine.contains("You"), "the chip shares the sender header line: \(headerLine)")
    }

    func testAGroupedTurnStillShowsItsChipAndTheKeyRepaintsOnlyThatMessage() {
        let first = CommandemChat.ChatMessage(role: "user", text: "synthetic first")
        var second = CommandemChat.ChatMessage(role: "user", text: "synthetic second")
        second.timestamp = first.timestamp.addingTimeInterval(5)
        let before = TranscriptDoc.fragmentKey(second, style: style, grouped: true)
        let untouched = TranscriptDoc.fragmentKey(first, style: style)
        second.privacyLabel = ChatPrivacyLabel(kinds: ["us_ssn"], insertedContent: true, ruleID: nil,
                                               ruleSource: nil, authorship: .ownerRelayed)
        XCTAssertNotEqual(TranscriptDoc.fragmentKey(second, style: style, grouped: true), before)
        XCTAssertEqual(TranscriptDoc.fragmentKey(first, style: style), untouched)
        let doc = TranscriptDoc.build([first, second], style: style, newMarker: nil)
        XCTAssertEqual(occurrences(of: "Personal data: Social Security number", in: doc.string), 1)
    }

    func testUserFacingCopyHasNoEmDash() {
        var strings = PrivacyRuleID.allCases.map(\.explanation) + PrivacyRuleSource.allCases.map(\.explanation)
            + PrivacyMessagesRule.allCases.map(\.title)
            + PrivacyMessagesSettingsModel.Scope.allCases.flatMap { [$0.title, $0.detail] }
        for cause in ChatPrivacyRefusalCause.allCases {
            var issue = ChatPrivacyIssueOccurrence(kind: .blocked, phase: .turn, auditFailed: false)
            issue.cause = cause
            if let reason = issue.reason { strings.append(reason) }
        }
        for text in strings {
            XCTAssertFalse(text.contains("\u{2014}"), text)
        }
    }
}

/// An unattended run has no chat to show a chip in. Its Debrief carries one
/// quiet line instead, naming kinds by display name and never a raw token.
final class DebriefPersonalDataLineTests: XCTestCase {
    private func text(_ extra: String) throws -> String {
        let json = #"{"debrief":{"schema_version":1,"run_id":"r-100","project":"Demo","kind":"autopilot","asked_for":{"task":"synthetic task"},"who":{"agent":"example-agent"}\#(extra)}}"#
        let data = try XCTUnwrap(try JSONDecoder().decode(DebriefPayload.self, from: Data(json.utf8)).debrief)
        return String(DebriefDoc.docText(data).characters)
    }

    func testARunThatSentPersonalDataShowsOneQuietLine() throws {
        let page = try text(#","personal_data_sent":["email_address","payment_card","jane.doe@example.org"]"#)
        XCTAssertEqual(page.components(separatedBy: "Personal data sent: email, card number. Logged on a privacy receipt, not blocked.").count - 1, 1)
        XCTAssertFalse(page.contains("jane.doe"), "anything that is not a category name is dropped")
        XCTAssertFalse(page.contains("email_address"), "kinds show by display name")
    }

    func testARunThatSentNoneShowsNothing() throws {
        XCTAssertFalse(try text("").contains("Personal data"))
        XCTAssertFalse(try text(#","personal_data_sent":[]"#).contains("Personal data"))
    }
}

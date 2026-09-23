import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Contracts for the Board pane's thread document conversion.
///
/// The thread renders as ONE AttributedString (not a ForEach of message rows),
/// the repo's render doctrine. These pin the read-only affordances the header
/// carried (sender -> recipient, kind, unread accent) and BOTH caps: the
/// per-message body fold and the total newest-anchored byte budget.
final class BoardDocTests: XCTestCase {

    private func msg(_ from: String, _ to: String, _ body: String,
                     kind: String = "note", read: Bool = false,
                     at: String = "2026-08-27T12:00:00Z")
        -> CommandemBoard.Message {
        CommandemBoard.Message(id: "\(from)-\(to)-\(body.prefix(4))",
                               from: from, to: to, kind: kind, body: body,
                               at: at, read: read)
    }

    private func doc(_ messages: [CommandemBoard.Message])
        -> (text: AttributedString, hidden: Int) {
        BoardPaneView.boardDocText(messages, me: "beta")
    }

    func testThreadRendersChronologicallyDespiteNewestFirstInput() {
        // Input is newest-first (as the CLI returns it); the document reads
        // oldest-at-top like a conversation.
        let d = doc([
            msg("gamma", "beta", "second message"),
            msg("alpha", "beta", "first message"),
        ])
        let s = String(d.text.characters)
        XCTAssertEqual(d.hidden, 0)
        let first = s.range(of: "first message")
        let second = s.range(of: "second message")
        XCTAssertNotNil(first); XCTAssertNotNil(second)
        XCTAssertTrue(first!.lowerBound < second!.lowerBound,
                      "oldest message renders above the newest")
    }

    func testHeaderCarriesSenderRecipientAndKind() {
        let d = doc([msg("alpha", "beta", "regen fixtures", kind: "handoff")])
        let s = String(d.text.characters)
        XCTAssertTrue(s.contains("alpha \u{2192} beta"), "sender -> recipient survives")
        XCTAssertTrue(s.contains("(handoff)"), "a non-note kind is labeled")
    }

    func testOwnerNoteReadsAsYou() {
        let d = doc([msg("", "beta", "fleet freeze")])
        XCTAssertTrue(String(d.text.characters).contains("you \u{2192} beta"),
                      "a note with no sender project reads as 'you'")
    }

    func testUnreadHeaderIsAccentReadIsSecondary() {
        let unread = doc([msg("alpha", "beta", "x", read: false)])
        XCTAssertTrue(unread.text.runs.contains { $0.foregroundColor == .accentColor },
                      "an unread message's header is accent-colored")
        let read = doc([msg("alpha", "beta", "x", read: true)])
        XCTAssertFalse(read.text.runs.contains { $0.foregroundColor == .accentColor },
                       "a read message's header is not accent-colored")
    }

    func testTotalBudgetBoundsCountKeepingNewestNotOldest() {
        // The per-message fold caps each body at rowCap; the TOTAL budget then
        // bounds the COUNT (a row count is itself a cost). Many rowCap-sized
        // messages must exceed the budget, hiding the OLDEST while the newest
        // survives -- and the hidden count is reported, never silently dropped.
        let body = String(repeating: "z", count: DisplaySlice.rowCap)
        // newest-first input: index 0 is the newest.
        var msgs = [msg("alpha", "beta", "NEWEST " + body)]
        for i in 0..<20 { msgs.append(msg("alpha", "beta", "old\(i) " + body)) }
        msgs.append(msg("alpha", "beta", "OLDEST " + body))
        let d = doc(msgs)
        let s = String(d.text.characters)
        XCTAssertGreaterThan(d.hidden, 0, "the oldest over-budget messages are hidden and counted")
        XCTAssertTrue(s.contains("NEWEST"), "the newest message is always painted")
        XCTAssertFalse(s.contains("OLDEST"), "the oldest falls off the budget")
    }

    func testEmptyThreadIsEmptyDocument() {
        let d = doc([])
        XCTAssertEqual(d.hidden, 0)
        XCTAssertTrue(String(d.text.characters).isEmpty)
    }

    func testFleetClearUsesUnreadMarkReadContract() {
        XCTAssertEqual(CommandemBoard.unreadArgs,
                       ["board", "--unread", "--json"])
        XCTAssertEqual(CommandemBoard.markAllReadArgs,
                       ["board", "--unread", "--mark-read", "--json"])
    }

    func testUnreadWireMessageDecodesOmittedFalseAndDefaultFields() throws {
        // Matches Go's board.Message JSON tags: false/empty fields use
        // `omitempty`, so an unread owner note has no read/from/kind keys.
        let data = Data(#"{"id":"board-1","to":"demo","body":"ready","at":"2026-09-23T14:00:00Z"}"#.utf8)
        let message = try JSONDecoder().decode(CommandemBoard.Message.self,
                                               from: data)

        XCTAssertEqual(message.id, "board-1")
        XCTAssertEqual(message.from, "")
        XCTAssertEqual(message.kind, "note")
        XCTAssertFalse(message.read)
    }

    func testFleetClearMarksOnlyReturnedMessageIDs() {
        let first = msg("alpha", "beta", "first")
        let second = msg("gamma", "beta", "second")
        let alreadyRead = msg("delta", "beta", "third", read: true)
        let updated = CommandemBoard.applyingReadIDs(
            [second.id], to: [first, second, alreadyRead])
        XCTAssertFalse(updated[0].read)
        XCTAssertTrue(updated[1].read)
        XCTAssertTrue(updated[2].read)
    }

    func testMessageTargetRoutesOwnerAndBroadcastNotesToSender() {
        let inbound = CommandemBoard.Message(
            id: "in", from: "API Server", to: "you", kind: "note",
            body: "ready", at: "2026-09-21T18:00:00Z")
        let broadcast = CommandemBoard.Message(
            id: "all", from: "Mobile App", to: "all", kind: "status",
            body: "verified", at: "2026-09-21T18:00:00Z")
        let addressed = CommandemBoard.Message(
            id: "to", from: "API Server", to: "Mobile App", kind: "handoff",
            body: "ship", at: "2026-09-21T18:00:00Z")
        XCTAssertEqual(CommandemBoard.targetProject(for: inbound), "API Server")
        XCTAssertEqual(CommandemBoard.targetProject(for: broadcast), "Mobile App")
        XCTAssertEqual(CommandemBoard.targetProject(for: addressed), "Mobile App")
    }
}

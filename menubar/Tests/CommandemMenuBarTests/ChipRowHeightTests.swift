import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// 2026-09-29 field report (two screenshots, 10:00 and 15:25): with the
/// composer empty and suggestion chips showing, the chat pane carried a large
/// empty band -- the chip row floated in the middle of it, with equal empty
/// space above and below, and the transcript ended two thirds of the way down.
/// The earlier 02:37 screenshot had no chip row and no band.
///
/// Mechanism: both chip bars wrap their chips in a horizontal ScrollView,
/// which is flexible on BOTH axes. In the pane's VStack it therefore competed
/// with the greedy transcript for leftover height and was handed a large
/// share, centering one row of chips in it. A chip row must answer with its
/// content height no matter how much height it is offered.
@MainActor
final class ChipRowHeightTests: XCTestCase {
    private func height(of view: some View, offered: CGFloat = 1000) -> CGFloat {
        let controller = NSHostingController(rootView: view)
        return controller.sizeThatFits(in: CGSize(width: 520, height: offered)).height
    }

    func testDefaultReplyChipsUseFixedCopyAndAnIdleOnlyLeaf() throws {
        let source = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/ChatComposerViews.swift")
        let text = try String(contentsOf: source, encoding: .utf8)
        let definition = try XCTUnwrap(text.range(of: "struct DefaultReplyChips: View"),
                                       "Default reply chips must have their own idle leaf")
        let leaf = text[definition.lowerBound...]
        XCTAssertTrue(leaf.contains("[\"Continue\", \"Status check\", \"What's next?\", \"Stop and summarize\"]"))
        XCTAssertTrue(leaf.contains("!chat.busy"))
        XCTAssertTrue(leaf.contains("modifierFlags.contains(.option)"))
        XCTAssertFalse(leaf.contains("requestSmartReplies"))
        XCTAssertFalse(leaf.contains("chat.streaming"))
    }

    func testReplyChipRowKeepsItsContentHeightWhenOfferedMore() {
        let bar = ChatReplyBar(replies: [ChatReply(text: "Yes", insert: nil),
                                         ChatReply(text: "Add the regression test first", insert: nil)],
                               onPick: { _, _ in })
        let tall = height(of: bar, offered: 1000)
        let short = height(of: bar, offered: 60)
        XCTAssertLessThan(tall, 80, "a chip row offered 1000pt must stay one row tall, got \(tall)")
        XCTAssertEqual(tall, short, accuracy: 1, "the row's height must not depend on the height offered")
    }

    func testSuggestionChipRowLayoutKeepsItsContentHeightWhenOfferedMore() {
        let row = ChipScrollRow {
            Text("continue now").font(.caption).padding(.horizontal, 10).padding(.vertical, 5)
            Text("I'm seeing major visual artifacts").font(.caption).padding(.horizontal, 10).padding(.vertical, 5)
        }
        let tall = height(of: row, offered: 1000)
        XCTAssertLessThan(tall, 80, "the shared chip scroller must stay one row tall, got \(tall)")
        XCTAssertEqual(tall, height(of: row, offered: 60), accuracy: 1)
    }

    /// Every other occupant of the same chip slot must hold its own height
    /// too, or it reopens the band this file exists to prevent.
    func testOtherChipSlotBarsKeepTheirContentHeight() {
        let rating = ChatSuggestionRatingBar(onRate: { _ in }, onDismiss: {})
        let feedback = MatrixBridgeFeedbackBar(
            prompt: .init(
                receipt: .init(
                    schemaVersion: 1, transitionID: "transition:fixture",
                    manifestID: "manifest:fixture", ownerID: "owner:fixture",
                    sessionID: "session:fixture", turnID: "turn:fixture", turnSequence: 1),
                commandemPath: nil, error: "Could not save this rating. Try again."),
            onRate: { _ in }, onDismiss: {})
        for (name, tall, short) in [
            ("suggestion rating", height(of: rating, offered: 1000), height(of: rating, offered: 60)),
            ("matrix feedback", height(of: feedback, offered: 1000), height(of: feedback, offered: 60)),
        ] {
            XCTAssertLessThan(tall, 120, "\(name) bar took \(tall)pt when offered 1000pt")
            XCTAssertEqual(tall, short, accuracy: 1, "\(name) bar height depends on the height offered")
        }
    }
}

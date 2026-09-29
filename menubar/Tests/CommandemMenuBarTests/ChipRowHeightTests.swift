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
}

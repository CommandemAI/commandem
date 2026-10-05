import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

@MainActor
final class ReplyingIndicatorTests: XCTestCase {
    func testIndependentChatsKeepIndependentStarts() throws {
        let first = CommandemChat()
        let second = CommandemChat()
        first.busy = true
        let firstStart = try XCTUnwrap(first.turnStartedAt)
        XCTAssertNil(second.turnStartedAt)
        second.busy = true
        let secondStart = try XCTUnwrap(second.turnStartedAt)
        first.busy = false
        XCTAssertNil(first.turnStartedAt)
        XCTAssertEqual(second.turnStartedAt, secondStart)
        XCTAssertGreaterThanOrEqual(secondStart, firstStart)
        second.busy = false
    }

    func testApprovalHidesClockWithoutResettingTurnStart() throws {
        let chat = CommandemChat()
        let indicator = ReplyingIndicatorBar(chat: chat)
        chat.busy = true
        let start = try XCTUnwrap(chat.turnStartedAt)
        chat.pendingConfirm = .init(id: "clock-confirm", tool: "Bash", preview: "echo fixture")
        XCTAssertFalse(indicator.show)
        XCTAssertEqual(chat.turnStartedAt, start)
        chat.pendingConfirm = nil
        XCTAssertTrue(indicator.show)
        XCTAssertEqual(chat.turnStartedAt, start)
        chat.busy = false
    }

    func testTurnStartIsStableAcrossRepeatedBusyAndContentChanges() throws {
        let chat = CommandemChat()
        XCTAssertNil(chat.turnStartedAt)
        chat.busy = true
        let start = try XCTUnwrap(chat.turnStartedAt)
        chat.busy = true
        chat.streaming = "Answer delta"
        chat.thinking = "Thinking delta"
        XCTAssertEqual(chat.turnStartedAt, start)
        chat.busy = false
        XCTAssertNil(chat.turnStartedAt)
        // A distinct false->true transition starts a new turn rather than
        // retaining a previous turn's elapsed display state.
        chat.busy = true
        XCTAssertNotNil(chat.turnStartedAt)
        XCTAssertGreaterThanOrEqual(try XCTUnwrap(chat.turnStartedAt), start)
        chat.busy = false
    }

    func testCustomActivitySurvivesAnswerAndReasoningBuffers() throws {
        let chat = CommandemChat()
        let indicator = ReplyingIndicatorBar(chat: chat)
        XCTAssertFalse(indicator.show)
        chat.busy = true
        XCTAssertTrue(indicator.show)
        chat.streaming = "An answer is being streamed"
        XCTAssertTrue(indicator.show)
        chat.thinking = "A provider reasoning event"
        XCTAssertTrue(indicator.show, "Custom activity must not depend on model thinking")
        let host = NSHostingView(rootView: indicator)
        host.frame = NSRect(x: 0, y: 0, width: 400, height: 40)
        host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        XCTAssertNotNil(bitmap.representation(using: .png, properties: [:]))
        chat.busy = false
        XCTAssertFalse(indicator.show)
    }
}

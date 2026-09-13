import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

@MainActor
final class ReplyingIndicatorTests: XCTestCase {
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

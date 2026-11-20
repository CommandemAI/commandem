import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SquadronComposerIsolationTests: XCTestCase {
    private struct Host: View {
        let chat: CommandemChat
        let model: CommandemModel
        let streamPaint: (String) -> Void

        var body: some View {
            VStack {
                ComposerChips(chat: chat, model: model, compact: false,
                              identity: .init(address: "codex@fixture"))
                    .equatable()
                StreamingSibling(chat: chat, paint: streamPaint)
            }
        }
    }

    // Match the real pane: the transcript's own leaf observes the stream.
    // Putting that read in the common parent measures parent reassignment.
    private struct StreamingSibling: View {
        let chat: CommandemChat
        let paint: (String) -> Void

        var body: some View {
            let text = chat.streaming
            let _ = paint(text)
            Text(text).monospaced().frame(width: 240, height: 20)
        }
    }

    func testAStreamingFlushDoesNotReevaluateTheSquadronChip() {
        _ = NSApplication.shared
        let chat = CommandemChat()
        chat.streaming = "stream fixture 000"
        let model = CommandemModel()
        var bodyEvaluations = 0
        var painted = ""
        var checked = false
        ComposerSquadronChip.onBodyForTesting = { bodyEvaluations += 1 }
        ComposerSquadronChip.onMatchCheckForTesting = { checked = true }
        defer {
            ComposerSquadronChip.onBodyForTesting = nil
            ComposerSquadronChip.onMatchCheckForTesting = nil
        }

        let hosting = NSHostingView(rootView: Host(chat: chat, model: model, streamPaint: { painted = $0 }))
        hosting.frame = NSRect(x: 0, y: 0, width: 720, height: 100)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.setFrameOrigin(NSPoint(x: -12000, y: -12000))
        window.contentView = hosting
        window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil }

        hosting.layoutSubtreeIfNeeded()
        let deadline = Date().addingTimeInterval(2)
        while !checked && Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        XCTAssertTrue(checked, "The chip must finish its initial match before measuring streaming")
        RunLoop.current.run(until: Date().addingTimeInterval(0.1))
        let baseline = bodyEvaluations
        XCTAssertGreaterThan(baseline, 0, "The real chip leaf must mount")
        for tick in 1...100 {
            chat.streaming = "stream fixture " + String(format: "%03d", tick)
            RunLoop.current.run(until: Date().addingTimeInterval(0.002))
        }
        hosting.layoutSubtreeIfNeeded()
        RunLoop.current.run(until: Date().addingTimeInterval(0.05))
        XCTAssertEqual(painted, "stream fixture 100", "The adjacent streaming host must receive the treatment")
        XCTAssertEqual(bodyEvaluations - baseline, 0, "SQUADRON_CHIP_STREAMING_INVALIDATION")
    }
}

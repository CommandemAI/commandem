import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The POST-LAUNCH transaction probe (recurring wedge, 2026-08-13 12:56Z +
/// 15:39Z: identical shape top3 724/483/457, light window, no stream, no
/// saturation, the second one 32s after a fresh launch). Hypothesis under
/// test: the @latest replay completing tens of seconds post-launch drives
/// historyBuffer flush -> transcript swap (60 painted rows at once) ->
/// settled-doc build -> scroll-to-bottom forced layout as ONE stacked
/// sequence. This drives the REAL machinery -- CommandemChat.handle replay
/// (hello/session/historical/ready) into a hosted REAL ChatTranscriptView
/// -- and measures the flush transaction plus the runloop slices that
/// service its deferred scroll/paint work.
@MainActor
final class PostLaunchSequenceProbeTests: XCTestCase {

    func testReplayFlushSwapScrollTransaction() throws {
        let chat = CommandemChat()
        let actions = ChatMessageRowTests.actions(tag: "postlaunch")
        let view = ChatTranscriptView(project: "probe-postlaunch",
                                      chat: chat,
                                      bubbleColorName: "Blue",
                                      fontDesignName: "System",
                                      fontSizeName: "100",
                                      showAllHistory: false,
                                      expandedTools: [],
                                      findScrollTarget: nil,
                                      isResume: true,
                                      onShowAllHistory: {},
                                      actions: actions)
        let hosting = NSHostingView(rootView: AnyView(view.frame(width: 700)))
        hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 800)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        // Post-launch idle: pane mounted on an empty chat, replay pending.
        RunLoop.main.run(until: Date().addingTimeInterval(0.3))

        func emit(_ obj: [String: Any]) {
            chat.handle(try! JSONSerialization.data(withJSONObject: obj))
        }
        emit(["event": "hello", "schema_version": 1])
        emit(["event": "session", "session_id": "probe-\(UUID().uuidString)"])
        // The 85-message window from the wedge's own shape line: real light
        // rows + the real 724/483/457 near the end + user turns interleaved.
        var texts: [String] = []
        for i in 0..<80 {
            texts.append(Wedge26Rows.light[i % Wedge26Rows.light.count])
        }
        texts.append(Wedge26Rows.top724)
        texts.append(Wedge26Rows.top483)
        texts.append(Wedge26Rows.top457)
        texts.append("and the final user turn before the wedge")
        texts.append("ack")
        for (i, t) in texts.enumerated() {
            emit(["event": "message",
                  "role": i % 2 == 0 ? "user" : "assistant",
                  "historical": true,
                  "text": t])
        }

        // THE TRANSACTION: ready flushes the buffered history in one publish.
        let t0 = Date()
        emit(["event": "ready"])
        hosting.layoutSubtreeIfNeeded()
        let flush = Date().timeIntervalSince(t0)

        // The deferred halves (scrollTo tasks, two-phase paint, sentinel
        // work) land in runloop slices; measure each slice's wall time so a
        // stacked multi-pass sequence shows up as consecutive heavy slices.
        var slices: [Int] = []
        for _ in 0..<10 {
            let s = Date()
            RunLoop.main.run(until: Date().addingTimeInterval(0.12))
            hosting.layoutSubtreeIfNeeded()
            let spent = Date().timeIntervalSince(s) - 0.12
            slices.append(max(0, Int(spent * 1000)))
        }
        let ms = { (t: TimeInterval) in Int((t * 1000).rounded()) }
        print("layout-probe-postlaunch: flush=\(ms(flush))ms sliceOverruns=\(slices)ms total=\(ms(flush) + slices.reduce(0, +))ms")
    }
}

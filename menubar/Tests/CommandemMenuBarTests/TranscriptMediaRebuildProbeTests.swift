import AppKit
import Combine
import XCTest
@testable import CommandemMenuBar

/// What a media answer costs a long chat: 2,000 messages, 60 with a local
/// picture. Same method as ChatColourPerfProbeTests: opt-in (wall clock on a
/// busy machine is not a gate), numbers printed, the knob validated first.
///   COMMANDEM_PROBES=1 swift test --filter TranscriptMediaRebuildProbeTests
@MainActor
final class TranscriptMediaRebuildProbeTests: XCTestCase {
    func testLongChatRebuildCostAfterMediaAnswers() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the media rebuild probe")
        TranscriptMedia.resetForTesting()
        let fixture = try MediaFixture.project()
        defer { try? FileManager.default.removeItem(at: fixture) }
        let root = fixture.appendingPathComponent("proj")
        var messages: [CommandemChat.ChatMessage] = []
        var images = 0
        for i in 0..<2000 {
            let role = i % 2 == 0 ? "user" : "assistant"
            var text = "Message \(i). " + String(repeating: "The quick brown fox jumps over the lazy dog. ", count: 5)
            if i % 33 == 1, images < 60 {
                try MediaFixture.png(root.appendingPathComponent("docs/p\(images).png"), width: 64, height: 48)
                text += "\n\n![picture \(images)](docs/p\(images).png)\n"
                images += 1
            }
            messages.append(CommandemChat.ChatMessage(role: role, text: text))
        }
        XCTAssertEqual(images, 60, "INSTRUMENT_INVALID: the fixture must hold 60 pictures")

        var publishes = 0
        let sink = TranscriptMedia.Epoch.shared.$value.dropFirst().sink { _ in publishes += 1 }
        defer { sink.cancel() }
        func style() -> TranscriptDoc.Style {
            var s = MediaFixture.style(root: root)
            s.mediaEpoch = TranscriptMedia.epoch
            return s
        }
        func timed(_ s: TranscriptDoc.Style) -> (ms: Double, doc: NSAttributedString) {
            let t = DispatchTime.now().uptimeNanoseconds
            let d = TranscriptDoc.build(messages, style: s, newMarker: nil)
            return (Double(DispatchTime.now().uptimeNanoseconds - t) / 1e6, d)
        }
        let first = timed(style())
        XCTAssertEqual(MediaFixture.media(first.doc).count, 0, "control: the first build has no answered picture yet")
        // Answers arrive in the background; let the run loop deliver them.
        let deadline = Date().addingTimeInterval(30)
        while TranscriptMedia.pendingResolutionCount > 0, Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        RunLoop.current.run(until: Date().addingTimeInterval(0.4))
        let afterAnswer = timed(style())
        XCTAssertEqual(MediaFixture.media(afterAnswer.doc).count, 60, "control: every picture is a real attachment after the answers")
        let steady = timed(style())
        let line = String(format: "MEDIA-REBUILD-PROBE messages=2000 images=60 firstBuild=%.1fms postAnswerRebuild=%.1fms steadyRebuild=%.1fms epochPublishes=%d",
                          first.ms, afterAnswer.ms, steady.ms, publishes)
        print(line)
        add(XCTAttachment(string: line))
    }
}

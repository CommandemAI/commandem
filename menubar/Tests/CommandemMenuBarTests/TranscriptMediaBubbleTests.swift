import AppKit
import XCTest
@testable import CommandemMenuBar

/// One message is one bubble, also when its body holds pictures and a video
/// poster. (The 2026-11-13 audit read two bubbles of different widths on the
/// conversation look as one message split in two. The sheet's fixture had TWO
/// consecutive agent messages there, which draw as two bubbles by design;
/// this pins both halves of that.)
final class TranscriptMediaBubbleTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }

    override func setUpWithError() throws {
        base = try MediaFixture.project()
        try FileManager.default.createDirectory(at: root.appendingPathComponent("recordings"), withIntermediateDirectories: true)
        TranscriptMedia.resetForTesting()
        TranscriptMedia.holdsLoadsForTesting = true
    }

    override func tearDown() {
        TranscriptMedia.holdsLoadsForTesting = false
        try? FileManager.default.removeItem(at: base)
    }

    /// The distinct bubble decorations in `doc`, each with the one range it covers.
    private func bubbles(_ doc: NSAttributedString) -> [(deco: BubbleDecoration, range: NSRange)] {
        var found: [(BubbleDecoration, NSRange)] = []
        doc.enumerateAttribute(TranscriptDoc.bubbleAttr, in: NSRange(location: 0, length: doc.length)) { value, range, _ in
            if let deco = value as? BubbleDecoration { found.append((deco, range)) }
        }
        return found
    }

    @MainActor
    func testAMessageWithPicturesAndAPosterIsOneBubble() throws {
        try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        // A poster needs only a file with a video extension; nothing is decoded while loads are held.
        try Data("stub".utf8).write(to: root.appendingPathComponent("recordings/walk.mp4"))
        try Data("stub".utf8).write(to: root.appendingPathComponent("recordings/phone.mov"))
        let body = """
            I recorded the walkthrough. Double-click the poster to open it.

            [walk.mp4](recordings/walk.mp4)

            The same flow on a phone:

            ![Phone recording](recordings/phone.mov)

            And the screen it ends on:

            ![Final screen](docs/shot.png)

            That is everything.
            """
        for preset in [ChatStylePreset.conversation, .bubbles, .page, .console] {
            var style = MediaFixture.style(root: root, colour: .balanced)
            style.apply(look: Snapshot.chatLook(for: preset, colour: .balanced))
            let message = CommandemChat.ChatMessage(role: "assistant", text: body)
            let doc = TranscriptDoc.build([message], style: style, newMarker: nil)
            XCTAssertEqual(MediaFixture.media(doc).count, 3, "control: two posters and a picture are in the body")
            let found = bubbles(doc)
            XCTAssertEqual(found.count, 1, "\(preset): one message, one bubble run; got \(found.map(\.range))")
            let bubble = try XCTUnwrap(found.first)
            XCTAssertEqual(bubble.deco.messageID, message.id)
            let text = doc.string as NSString
            for landmark in ["I recorded the walkthrough", "walk.mp4", "The same flow on a phone", "Final screen", "That is everything."] {
                let at = text.range(of: landmark)
                XCTAssertTrue(at.location != NSNotFound && NSLocationInRange(at.location, bubble.range),
                              "\(preset): \(landmark) is inside the one bubble")
            }
            for attachment in MediaFixture.attachments(doc) {
                XCTAssertTrue(NSLocationInRange(attachment.range.location, bubble.range), "\(preset): every picture is inside it")
            }
        }
    }

    @MainActor
    func testTwoConsecutiveAgentMessagesAreTwoBubbles() throws {
        try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        var style = MediaFixture.style(root: root, colour: .balanced)
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .balanced))
        let first = CommandemChat.ChatMessage(role: "assistant", text: "Here it is.\n\n![Shot](docs/shot.png)")
        let second = CommandemChat.ChatMessage(role: "assistant", text: "And a second, separate message.")
        let found = bubbles(TranscriptDoc.build([first, second], style: style, newMarker: nil))
        XCTAssertEqual(found.map(\.deco.messageID), [first.id, second.id],
                       "what the audit's sheet showed: two messages from one speaker, so two bubbles")
    }
}

import AppKit
import XCTest
@testable import CommandemMenuBar

/// What the document build pays per media reference: only a real media
/// reference keeps a message out of the fragment cache, and its path is
/// checked on the building thread once, not on every build.
final class TranscriptMediaResolutionTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }
    private var priorTTL: TimeInterval = 0

    override func setUpWithError() throws {
        base = try MediaFixture.project()
        TranscriptMedia.resetForTesting()
        TranscriptMedia.holdsLoadsForTesting = true
        priorTTL = TranscriptMedia.resolutionTTL
        try MediaFixtureProcessHandshake.requireIfRequested()
    }

    override func tearDown() {
        TranscriptMedia.resolutionTTL = priorTTL
        TranscriptMedia.holdsLoadsForTesting = false
        try? FileManager.default.removeItem(at: base)
    }

    func testOnlyARealMediaReferenceBypassesTheFragmentCache() throws {
        try MediaFixture.png(root.appendingPathComponent("docs/a.png"))
        let style = MediaFixture.style(root: root)
        let ordinary = [
            "Call `items![0]`, see [the guide](docs/guide.md), then `.move(to: x)` it.",
            "The notes are in:\n[notes](docs/notes.movie)\n",
            "A `.mov` is mentioned here, with [a link](docs/a.md) elsewhere.",
            "![Hosted](https://images.invalid/a.png)",
            "![Chart](data:image/png;base64,iVBORw0KGgo=)",
        ]
        for text in ordinary {
            XCTAssertFalse(TranscriptMedia.mayHoldMedia(text, style: style), text)
            let message = CommandemChat.ChatMessage(role: "assistant", text: text)
            XCTAssertTrue(TranscriptDoc.fragment(message, style: style) === TranscriptDoc.fragment(message, style: style),
                          "served from the fragment cache, not rebuilt: \(text)")
        }
        for text in ["![Shot](docs/a.png)", "Watch:\n[clip](recordings/a.mov)\n", "[clip](recordings/a.MP4?t=3)",
                     "![Shot](\(root.appendingPathComponent("docs/a.png").absoluteString))"] {
            XCTAssertTrue(TranscriptMedia.mayHoldMedia(text, style: style), text)
        }
        // Control: the identity check does tell a rebuilt fragment from a cached one.
        let media = CommandemChat.ChatMessage(role: "assistant", text: "![Shot](docs/a.png)")
        XCTAssertFalse(TranscriptDoc.fragment(media, style: style) === TranscriptDoc.fragment(media, style: style))
        XCTAssertFalse(TranscriptMedia.mayHoldMedia("![Shot](docs/a.png)", style: MediaFixture.style(root: nil)),
                       "no media root: every message is cached as before")
        // Tool images have no project media root but still must not enter the
        // long-lived text-fragment cache. Markdown-only coverage misses this.
        let imageURL = root.appendingPathComponent("docs/a.png")
        let bytes = try imageURL.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
        var tool = CommandemChat.ChatMessage(role: "tool", text: "")
        tool.toolName = "Read"
        tool.toolResult = "[image]"
        tool.toolImages = [.init(id: "synthetic-fragment-tool-image", path: imageURL.path,
                                 mediaType: "image/png", sizeBytes: bytes)]
        let noRoot = MediaFixture.style(root: nil)
        let toolFirst = TranscriptDoc.fragment(tool, style: noRoot)
        let toolNext = TranscriptDoc.fragment(tool, style: noRoot)
        XCTAssertEqual(MediaFixture.media(toolFirst).count, 1, "control: the actual tool attachment was built")
        XCTAssertFalse(toolFirst === toolNext, "tool images bypass the text-fragment cache independently of the Markdown root")
        XCTAssertTrue(TranscriptMedia.isVideoTarget("a/b.M4V#t=1"))
        XCTAssertFalse(TranscriptMedia.isVideoTarget("a/b.mov.txt"))
    }

    func testPathChecksNeverRunOnTheBuildingThread() throws {
        TranscriptMedia.resolutionTTL = 0 // every later use counts as stale
        let style = MediaFixture.style(root: root)
        let markdown = "![Report](docs/report.png)"
        let onCaller = TranscriptMedia.resolutionsOnCaller
        let inBackground = TranscriptMedia.resolutionsInBackground
        for _ in 0..<5 {
            XCTAssertTrue(MediaFixture.document(markdown, style: style).string.contains("[image: Report]"))
        }
        XCTAssertEqual(TranscriptMedia.resolutionsOnCaller, onCaller,
                       "five builds of one reference: no path check on the building thread (it was one before 2026-11-16)")
        let deadline = Date().addingTimeInterval(10)
        while TranscriptMedia.resolutionsInBackground == inBackground, Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.05))
        }
        XCTAssertGreaterThan(TranscriptMedia.resolutionsInBackground, inBackground,
                             "control: the later checks do happen, off the building thread")
        // The assertion above remains RED. Do not add an unrelated second
        // wait when a disabled-refresh mutation already proved the failure.
        guard TranscriptMedia.resolutionsInBackground > inBackground else { return }

        // The file appears. A background check notices; the build after it shows the picture.
        let changed = expectation(forNotification: TranscriptMedia.didChangeResolution, object: nil)
        try MediaFixture.png(root.appendingPathComponent("docs/report.png"))
        _ = MediaFixture.document(markdown, style: style)
        wait(for: [changed], timeout: 10)
        XCTAssertEqual(MediaFixture.media(MediaFixture.document(markdown, style: style)).count, 1,
                       "a file that appears later is picked up without a path check on the building thread")
        XCTAssertEqual(TranscriptMedia.resolutionsOnCaller, onCaller)
    }
}

import AppKit
import XCTest
@testable import CommandemMenuBar

/// Video posters in the settled transcript. The clips are generated into a
/// temp directory by the test (AVAssetWriter, a few KB each); nothing binary
/// is committed.
final class TranscriptMediaVideoTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }
    private var outside: URL { base.appendingPathComponent("outside") }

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

    private func clip(_ url: URL, width: Int = 320, height: Int = 180, seconds: Int = 3) throws -> URL {
        try XCTSkipUnless(TranscriptMediaFixture.writeVideo(to: url, width: width, height: height, seconds: seconds, hue: 0.6),
                          "no H.264 encoder on this machine; the fixture clip could not be written")
        let bytes = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
        XCTAssertLessThan(bytes, 200_000, "the fixture clip stays tiny")
        return url
    }

    private func load(_ file: URL, timeout: TimeInterval = 30) {
        let path = MediaFixture.real(file)
        let done = expectation(forNotification: TranscriptMedia.didFinishLoad, object: nil) { note in
            (note.object as? NSString).map { $0 as String } == path
        }
        TranscriptMedia.holdsLoadsForTesting = false
        wait(for: [done], timeout: timeout)
        TranscriptMedia.holdsLoadsForTesting = true
    }

    private func link(in doc: NSAttributedString, at text: String) -> URL? {
        let range = (doc.string as NSString).range(of: text)
        guard range.location != NSNotFound else { return nil }
        return doc.attribute(.link, at: range.location, effectiveRange: nil) as? URL
    }

    func testLocalVideoBecomesOnePosterWithItsDurationInTheCaption() throws {
        let demo = try clip(root.appendingPathComponent("recordings/demo.mp4"))
        let style = MediaFixture.style(root: root)
        let forms = [
            "![Demo](recordings/demo.mp4)\n",
            "[demo.mp4](recordings/demo.mp4)\n",
            "Watch the recording:\n[the demo](recordings/demo.mp4)\nthen tell me what you think.\n",
        ]
        let started = TranscriptMedia.loadsStarted
        for markdown in forms {
            let doc = MediaFixture.document(markdown, style: style)
            let posters = MediaFixture.media(doc)
            XCTAssertEqual(posters.count, 1, markdown)
            XCTAssertEqual(posters.first?.kind, .video)
            XCTAssertEqual(posters.first?.url.path, MediaFixture.real(demo))
            XCTAssertFalse(posters.first?.settled ?? true, "the build never generates a frame")
            XCTAssertEqual(posters.first?.bounds.size, TranscriptMedia.reservedBox, "16:9 is reserved until the clip is read")
            XCTAssertEqual(link(in: doc, at: "demo.mp4")?.path, MediaFixture.real(demo),
                           "the caption's file name is a file link (click and Open With apply)")
            XCTAssertTrue(doc.string.contains(TranscriptMedia.humanSize(posters.first?.key.size ?? -1)))
            XCTAssertFalse(doc.string.contains("[image:"))
        }
        XCTAssertEqual(TranscriptMedia.loadsStarted, started, "nothing is generated while the document is built")
        let prose = MediaFixture.document(forms[2], style: style)
        XCTAssertTrue(prose.string.contains("Watch the recording:") && prose.string.contains("then tell me what you think."),
                      "the lines around the link stay prose")

        load(demo)
        XCTAssertEqual(TranscriptMedia.loadsStarted, started + 1, "one generation serves every waiting attachment")
        let facts = try XCTUnwrap(TranscriptMedia.knownFacts(MediaFixture.media(prose)[0].key))
        XCTAssertFalse(facts.failed)
        XCTAssertEqual(facts.duration ?? 0, 3, accuracy: 0.3)
        let size = try XCTUnwrap(facts.size)
        XCTAssertLessThanOrEqual(max(size.width, size.height), CGFloat(TranscriptImage.maxPixelSize), "the poster is capped at 512px")
        XCTAssertNotNil(TranscriptImage.cached(MediaFixture.media(prose)[0].key), "cached by path, size and mtime")

        let again = MediaFixture.document(forms[1], style: style)
        XCTAssertTrue(MediaFixture.media(again).first?.settled ?? false, "a later build takes the poster from the cache")
        XCTAssertTrue(again.string.contains("demo.mp4 · 0:03 · "), "caption is file name, duration and size: \(again.string)")
        XCTAssertFalse(again.string.contains("—"))
        XCTAssertEqual(TranscriptMedia.loadsStarted, started + 1)
    }

    /// A remote or out-of-project video is never handed to a decoder. The
    /// assertion is on the decoder seam: AVURLAsset does not go through
    /// URLProtocol, so the request recorder the first version of this test
    /// used could not see the one regression that matters (a remote URL given
    /// to AVURLAsset) and its "nothing is fetched" line could not fail.
    func testOutsideProjectSymlinkEscapeAndRemoteVideosNeverReachADecoder() throws {
        let secret = try clip(outside.appendingPathComponent("secret.mp4"))
        try FileManager.default.createSymbolicLink(at: root.appendingPathComponent("leak.mp4"), withDestinationURL: secret)
        let log = MediaLoadLog()
        let prior = TranscriptMedia.loader
        TranscriptMedia.loader = log.recordingLoader()
        defer { TranscriptMedia.loader = prior }
        let style = MediaFixture.style(root: root)
        let started = TranscriptMedia.loadsStarted
        for src in [secret.path, "../outside/secret.mp4", "leak.mp4", "https://videos.invalid/clip.mp4"] {
            for markdown in ["![clip](\(src))\n", "[clip](\(src))\n"] {
                let doc = MediaFixture.document(markdown, style: style)
                XCTAssertTrue(MediaFixture.attachments(doc).isEmpty, "\(markdown) must not become a poster")
                XCTAssertTrue(doc.string.contains("clip"))
            }
        }
        let remote = MediaFixture.document("[clip](https://videos.invalid/clip.mp4)\n", style: style)
        XCTAssertEqual(link(in: remote, at: "clip")?.absoluteString, "https://videos.invalid/clip.mp4",
                       "a remote video stays a plain link")
        TranscriptMedia.holdsLoadsForTesting = false
        RunLoop.current.run(until: Date().addingTimeInterval(0.4))
        XCTAssertEqual(TranscriptMedia.loadsStarted, started, "no load is started for any of them")
        XCTAssertTrue(log.seen.isEmpty, "no decoder was handed a remote or out-of-project video: \(log.seen)")

        // Control: the same log does see an in-project clip reach the decoder.
        TranscriptMedia.holdsLoadsForTesting = true
        let ok = try clip(root.appendingPathComponent("recordings/ok.mp4"), seconds: 1)
        XCTAssertEqual(MediaFixture.media(MediaFixture.document("[ok.mp4](recordings/ok.mp4)\n", style: style)).count, 1)
        load(ok)
        XCTAssertEqual(log.seen.map(\.lastPathComponent), ["ok.mp4"], "the log must see a real load or this test proves nothing")
    }

    func testPlaceholderAndPosterHeightsAreEqual() throws {
        // A portrait clip: its poster does not have the reserved 16:9 shape.
        let tall = try clip(root.appendingPathComponent("recordings/tall.mov"), width: 180, height: 320)
        let style = MediaFixture.style(root: root)
        let doc = MediaFixture.document("Before.\n\n[tall.mov](recordings/tall.mov)\n\nAfter.\n", style: style)
        let poster = try XCTUnwrap(MediaFixture.media(doc).first)
        let before = MediaFixture.height(doc)
        let text = doc.string
        let placeholder = try XCTUnwrap(poster.image)
        load(tall)
        XCTAssertTrue(poster.settled)
        XCTAssertFalse(poster.image === placeholder, "the poster replaced the placeholder in the same attachment")
        XCTAssertEqual(poster.bounds.size, TranscriptMedia.reservedBox, "the reserved box is not resized")
        XCTAssertEqual(MediaFixture.height(doc), before, "placeholder and final heights are equal")
        XCTAssertEqual(doc.string, text)
        // The build after the load knows the poster is portrait. It keeps the
        // box it reserved, so nothing below the poster moves then either.
        let again = MediaFixture.document("Before.\n\n[tall.mov](recordings/tall.mov)\n\nAfter.\n", style: style)
        let later = try XCTUnwrap(MediaFixture.media(again).first)
        XCTAssertTrue(later.settled)
        XCTAssertEqual(later.bounds.size, TranscriptMedia.reservedBox, "the first box is kept")
        XCTAssertEqual(MediaFixture.height(again), before, "no layout shift on the rebuild after the load")
    }

    func testUndecodableVideoFallsBackToALabelledFileLink() throws {
        let broken = root.appendingPathComponent("recordings/broken.mp4")
        try Data("this is not a video".utf8).write(to: broken)
        let style = MediaFixture.style(root: root)
        let markdown = "[broken.mp4](recordings/broken.mp4)\n"
        let first = MediaFixture.document(markdown, style: style)
        let poster = try XCTUnwrap(MediaFixture.media(first).first)
        let before = MediaFixture.height(first)
        XCTAssertEqual(link(in: first, at: "broken.mp4")?.path, MediaFixture.real(broken), "the link is there from the first build")
        load(broken)
        XCTAssertEqual(TranscriptMedia.knownFacts(poster.key)?.failed, true)
        XCTAssertNil(TranscriptImage.cached(poster.key))
        XCTAssertEqual(MediaFixture.height(first), before, "the failure tile does not move the document")
        let second = MediaFixture.document(markdown, style: style)
        XCTAssertTrue(MediaFixture.attachments(second).isEmpty, "a file the decoder refused gets no poster")
        XCTAssertEqual(link(in: second, at: "broken.mp4")?.path, MediaFixture.real(broken), "it keeps a labelled file link")
        XCTAssertFalse(second.string.contains("[image:"))
    }

    func testAtMostTwoPostersPerMessage() throws {
        var lines: [String] = []
        for i in 0..<3 {
            _ = try clip(root.appendingPathComponent("recordings/c\(i).mp4"), seconds: 1)
            lines.append("[c\(i).mp4](recordings/c\(i).mp4)")
        }
        let doc = MediaFixture.document(lines.joined(separator: "\n\n") + "\n", style: MediaFixture.style(root: root))
        XCTAssertEqual(MediaFixture.media(doc).count, TranscriptMedia.postersPerMessage)
        XCTAssertEqual(TranscriptMedia.postersPerMessage, 2)
        XCTAssertNotNil(link(in: doc, at: "c2.mp4"), "the third video is still a file link")
    }

    @MainActor
    func testDoubleClickOnAPosterOpensThroughLinkOpenNotTheImagePane() throws {
        let demo = try clip(root.appendingPathComponent("recordings/demo.mp4"))
        try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        let doc = MediaFixture.document("![Shot](docs/shot.png)\n\n[demo.mp4](recordings/demo.mp4)\n", style: MediaFixture.style(root: root))
        let ranges = MediaFixture.attachments(doc)
        let image = try XCTUnwrap(ranges.first { ($0.attachment as? TranscriptMedia.Attachment)?.kind == .image })
        let video = try XCTUnwrap(ranges.first { ($0.attachment as? TranscriptMedia.Attachment)?.kind == .video })
        XCTAssertNil(TranscriptMedia.video(selected: image.range, in: doc), "an image is not a video")
        XCTAssertEqual(TranscriptMedia.video(selected: video.range, in: doc)?.path, MediaFixture.real(demo))

        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 500, height: 700),
                              styleMask: [.titled], backing: .buffered, defer: false)
        let view = TranscriptTextView(frame: NSRect(x: 0, y: 0, width: 500, height: 700))
        view.isEditable = false
        view.isSelectable = true
        view.textStorage?.setAttributedString(doc)
        window.contentView = view
        var images: [URL] = []
        var files: [(String, LinkOpen.Choice?)] = []
        view.onOpenImage = { images.append($0) }
        view.linkOpenRoute = LinkOpen.Route(openFile: { files.append(($0, $1)) }, projectRoots: { [] })
        let layout = try XCTUnwrap(view.layoutManager), container = try XCTUnwrap(view.textContainer)
        layout.ensureLayout(for: container)
        func doubleClick(_ range: NSRange) {
            let glyphs = layout.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
            let rect = layout.boundingRect(forGlyphRange: glyphs, in: container)
            let inView = NSPoint(x: rect.midX + view.textContainerOrigin.x, y: rect.midY + view.textContainerOrigin.y)
            let inWindow = view.convert(inView, to: nil)
            func event(_ type: NSEvent.EventType, clicks: Int) -> NSEvent {
                NSEvent.mouseEvent(with: type, location: inWindow, modifierFlags: [],
                                   timestamp: ProcessInfo.processInfo.systemUptime,
                                   windowNumber: window.windowNumber, context: nil,
                                   eventNumber: 0, clickCount: clicks, pressure: 1)!
            }
            for clicks in 1...2 {
                NSApp.postEvent(event(.leftMouseUp, clicks: clicks), atStart: false)
                view.mouseDown(with: event(.leftMouseDown, clicks: clicks))
            }
        }
        doubleClick(video.range)
        XCTAssertEqual(files.map(\.0), [MediaFixture.real(demo)], "the poster opens through the pane's LinkOpen route")
        XCTAssertNil(files.first?.1, "no forced choice: Open With and the per-kind default decide")
        XCTAssertTrue(images.isEmpty, "a video never goes to the image pane")
        doubleClick(image.range)
        XCTAssertEqual(images.count, 1, "an image still opens in the image pane")
        XCTAssertEqual(files.count, 1)

        // With no pane route the same double-click goes to LinkOpen.open.
        view.linkOpenRoute = nil
        var opened: [URL] = []
        let prior = LinkOpen.system
        LinkOpen.system = LinkOpen.System(open: { url, _, _, _ in opened.append(url) }, handler: { _ in nil },
                                          ask: { _ in .cancel }, notice: { _ in })
        defer { LinkOpen.system = prior }
        doubleClick(video.range)
        XCTAssertEqual(opened.map(\.path), [MediaFixture.real(demo)])
        withExtendedLifetime(window) {}
    }
}

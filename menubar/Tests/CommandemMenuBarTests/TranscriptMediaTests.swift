import AppKit
import ImageIO
import UniformTypeIdentifiers
import XCTest
@testable import CommandemMenuBar

/// Shared fixtures for the transcript media tests: a throwaway project
/// directory under the temp dir, never the real support directory.
enum MediaFixture {
    static func project() throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("media-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir.appendingPathComponent("proj/docs"), withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: dir.appendingPathComponent("outside"), withIntermediateDirectories: true)
        return dir
    }

    @discardableResult
    static func png(_ url: URL, width: Int = 400, height: Int = 300) throws -> URL {
        let context = try XCTUnwrap(CGContext(data: nil, width: width, height: height,
            bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        context.setFillColor(CGColor(red: 0.2, green: 0.6, blue: 0.8, alpha: 1))
        context.fill(CGRect(x: 0, y: 0, width: width, height: height))
        let destination = try XCTUnwrap(CGImageDestinationCreateWithURL(
            url as CFURL, UTType.png.identifier as CFString, 1, nil))
        CGImageDestinationAddImage(destination, try XCTUnwrap(context.makeImage()), nil)
        XCTAssertTrue(CGImageDestinationFinalize(destination))
        return url
    }

    static func style(root: URL?, colour: ChatColourLevel = .off) -> TranscriptDoc.Style {
        var style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        style.mediaRoot = root?.path
        style.colour = colour
        return style
    }

    /// The document for `markdown`. The build touches no file: a reference
    /// seen for the first time is a reserved box while its check runs in the
    /// background. This helper waits for those answers and builds again, which
    /// is what the app does when the epoch changes. Use `firstBuild` to see
    /// the reserved boxes.
    static func document(_ markdown: String, style: TranscriptDoc.Style, role: String = "assistant") -> NSAttributedString {
        let first = firstBuild(markdown, style: style, role: role)
        _ = first
        let deadline = Date().addingTimeInterval(10)
        while TranscriptMedia.pendingResolutionCount > 0, Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        return firstBuild(markdown, style: style, role: role)
    }

    /// A document build for several messages, after any first-seen reference
    /// has been answered in the background (see `document`).
    static func build(_ messages: [CommandemChat.ChatMessage], style: TranscriptDoc.Style) -> NSAttributedString {
        _ = TranscriptDoc.build(messages, style: style, newMarker: nil)
        let deadline = Date().addingTimeInterval(10)
        while TranscriptMedia.pendingResolutionCount > 0, Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        return TranscriptDoc.build(messages, style: style, newMarker: nil)
    }

    static func firstBuild(_ markdown: String, style: TranscriptDoc.Style, role: String = "assistant") -> NSAttributedString {
        TranscriptDoc.build([CommandemChat.ChatMessage(role: role, text: markdown)], style: style, newMarker: nil)
    }

    static func attachments(_ doc: NSAttributedString) -> [(attachment: NSTextAttachment, range: NSRange)] {
        var found: [(NSTextAttachment, NSRange)] = []
        doc.enumerateAttribute(.attachment, in: NSRange(location: 0, length: doc.length)) { value, range, _ in
            if let attachment = value as? NSTextAttachment { found.append((attachment, range)) }
        }
        return found
    }

    static func media(_ doc: NSAttributedString) -> [TranscriptMedia.Attachment] {
        attachments(doc).compactMap { $0.attachment as? TranscriptMedia.Attachment }
    }

    static func real(_ url: URL) -> String { url.resolvingSymlinksInPath().path }

    static func height(_ doc: NSAttributedString, width: CGFloat = 500) -> CGFloat {
        let storage = NSTextStorage(attributedString: doc)
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: NSSize(width: width, height: 100_000))
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        layout.ensureLayout(for: container)
        return layout.usedRect(for: container).height
    }
}

/// A URL loading hook that records every request URLSession.shared is asked to
/// make and fails `.invalid` hosts at once, so no test here reaches the network.
final class MediaRequestRecorder: URLProtocol {
    nonisolated(unsafe) static var seen: [URL] = []
    override class func canInit(with request: URLRequest) -> Bool {
        if let url = request.url { seen.append(url) }
        return request.url?.host?.hasSuffix(".invalid") == true
    }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func startLoading() {
        client?.urlProtocol(self, didFailWithError: URLError(.cannotFindHost))
    }
    override func stopLoading() {}
}

/// Records every URL a decoder is handed, when installed in `TranscriptMedia.loader`.
final class MediaLoadLog: @unchecked Sendable {
    private let lock = NSLock()
    private var urls: [URL] = []
    func note(_ url: URL) { lock.lock(); urls.append(url); lock.unlock() }
    var seen: [URL] { lock.lock(); defer { lock.unlock() }; return urls }

    /// The live decoders, with every call recorded here first.
    func recordingLoader() -> TranscriptMedia.Loader {
        var loader = TranscriptMedia.Loader.live
        loader.image = { url in self.note(url); return await TranscriptMedia.Loader.live.image(url) }
        loader.video = { url in self.note(url); return await TranscriptMedia.Loader.live.video(url) }
        return loader
    }
}

/// Records the rects TextKit asks the view to repaint (an invalidated
/// character range arrives here), so a repaint is observed without a screen.
final class RepaintRecordingTextView: TranscriptTextView {
    var repaints: [NSRect] = []
    override func setNeedsDisplay(_ rect: NSRect, avoidAdditionalLayout flag: Bool) {
        repaints.append(rect)
        super.setNeedsDisplay(rect, avoidAdditionalLayout: flag)
    }
}

final class TranscriptMediaTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }
    private var outside: URL { base.appendingPathComponent("outside") }

    override func setUpWithError() throws {
        base = try MediaFixture.project()
        TranscriptMedia.resetForTesting()
        TranscriptMedia.holdsLoadsForTesting = true
        try MediaFixtureProcessHandshake.requireIfRequested()
    }

    override func tearDown() {
        TranscriptMedia.holdsLoadsForTesting = false
        try? FileManager.default.removeItem(at: base)
    }

    /// Release held loads and wait for `file` to finish.
    private func load(_ file: URL, timeout: TimeInterval = 20) {
        let path = MediaFixture.real(file)
        let done = expectation(forNotification: TranscriptMedia.didFinishLoad, object: nil) { note in
            (note.object as? NSString).map { $0 as String } == path
        }
        TranscriptMedia.holdsLoadsForTesting = false
        wait(for: [done], timeout: timeout)
    }

    // MARK: What renders

    func testInProjectImageBecomesOneAttachmentCaptionedWithItsAltText() throws {
        let shot = try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        try MediaFixture.png(root.appendingPathComponent("docs/my shot.png"))
        let style = MediaFixture.style(root: root)
        let forms = ["docs/shot.png", shot.path, shot.absoluteString, "./docs/../docs/shot.png"]
        for src in forms {
            let doc = MediaFixture.document("Here is the screen.\n\n![Login screen](\(src))\n", style: style)
            let media = MediaFixture.media(doc)
            XCTAssertEqual(media.count, 1, src)
            XCTAssertEqual(media.first?.url.path, MediaFixture.real(shot), src)
            XCTAssertEqual(media.first?.kind, .image)
            XCTAssertTrue(doc.string.contains("Login screen"), "alt text is the caption")
            XCTAssertFalse(doc.string.contains("[image:"), src)
            // Same affordance as a tool image: no link on the attachment, a
            // double-click (which selects exactly that character) opens the original.
            let range = try XCTUnwrap(MediaFixture.attachments(doc).first?.range)
            XCTAssertNil(doc.attribute(.link, at: range.location, effectiveRange: nil))
            XCTAssertEqual(TranscriptImage.url(selected: range, in: doc)?.path, MediaFixture.real(shot))
        }
        let spaced = MediaFixture.document("![Spaced](docs/my%20shot.png)\n", style: style)
        XCTAssertEqual(MediaFixture.media(spaced).count, 1, "a percent-encoded path is decoded once")
        let unnamed = MediaFixture.document("![](docs/shot.png)\n", style: style)
        XCTAssertTrue(unnamed.string.contains("shot.png"), "no alt text: the file name is the caption")
    }

    func testPathOutsideTheProjectAndSymlinkEscapesAreNotRendered() throws {
        let secret = try MediaFixture.png(outside.appendingPathComponent("secret.png"))
        let inside = try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        try FileManager.default.createSymbolicLink(at: root.appendingPathComponent("leak.png"), withDestinationURL: secret)
        try FileManager.default.createSymbolicLink(at: root.appendingPathComponent("linkdir"), withDestinationURL: outside)
        try FileManager.default.createSymbolicLink(at: root.appendingPathComponent("alias.png"), withDestinationURL: inside)
        let style = MediaFixture.style(root: root)
        let started = TranscriptMedia.loadsStarted
        let escapes = [secret.path, "../outside/secret.png", "docs/../../outside/secret.png", secret.absoluteString,
                       "leak.png", "linkdir/secret.png"]
        for src in escapes {
            let doc = MediaFixture.document("![secret](\(src))\n", style: style)
            XCTAssertTrue(MediaFixture.attachments(doc).isEmpty, "\(src) must not be rendered")
            XCTAssertTrue(doc.string.contains("[image: secret]"), "\(src) keeps the textual fallback")
            XCTAssertEqual(TranscriptMedia.resolve(src, root: root.path), .none, src)
        }
        // Control: the same instrument renders a symlink that STAYS inside.
        let kept = MediaFixture.document("![alias](alias.png)\n", style: style)
        XCTAssertEqual(MediaFixture.media(kept).first?.url.path, MediaFixture.real(inside))
        TranscriptMedia.holdsLoadsForTesting = false
        XCTAssertEqual(TranscriptMedia.loadsStarted, started + 1, "only the in-project file is ever opened")
    }

    func testRemoteImageBecomesALinkAndIsNeverFetched() throws {
        URLProtocol.registerClass(MediaRequestRecorder.self)
        defer { URLProtocol.unregisterClass(MediaRequestRecorder.self) }
        MediaRequestRecorder.seen = []
        // Control: the recorder does see a request made through URLSession.shared.
        let control = URL(string: "https://control.invalid/ping")!
        let answered = expectation(description: "control request answered")
        URLSession.shared.dataTask(with: control) { _, _, _ in answered.fulfill() }.resume()
        wait(for: [answered], timeout: 10)
        XCTAssertEqual(MediaRequestRecorder.seen.filter { $0.host == "control.invalid" }.isEmpty, false,
                       "the recorder must see requests or this test proves nothing")
        MediaRequestRecorder.seen = []

        let started = TranscriptMedia.loadsStarted
        let remote = URL(string: "https://images.invalid/diagram.png")!
        let doc = MediaFixture.document("![Architecture diagram](\(remote.absoluteString))\n\n![](http://images.invalid/x.png)\n",
                                        style: MediaFixture.style(root: root))
        TranscriptMedia.holdsLoadsForTesting = false
        RunLoop.current.run(until: Date().addingTimeInterval(0.4))
        XCTAssertTrue(MediaRequestRecorder.seen.isEmpty, "a remote image is never fetched: \(MediaRequestRecorder.seen)")
        XCTAssertEqual(TranscriptMedia.loadsStarted, started)
        XCTAssertTrue(MediaFixture.attachments(doc).isEmpty)
        XCTAssertFalse(doc.string.contains("[image:"))
        let label = (doc.string as NSString).range(of: "Architecture diagram")
        XCTAssertNotEqual(label.location, NSNotFound, "the link is labelled with the alt text")
        XCTAssertEqual(doc.attribute(.link, at: label.location, effectiveRange: nil) as? URL, remote)
        XCTAssertTrue(doc.string.contains("images.invalid"), "no alt text: the host labels the link")
    }

    func testDataURLMissingFileAndOtherTypesKeepTheTextualFallback() throws {
        try "notes".write(to: root.appendingPathComponent("docs/notes.txt"), atomically: true, encoding: .utf8)
        let style = MediaFixture.style(root: root)
        for (alt, src) in [("Chart", "data:image/png;base64,iVBORw0KGgo="), ("Gone", "docs/missing.png"),
                           ("Notes", "docs/notes.txt"), ("Script", "javascript:alert(1)")] {
            let doc = MediaFixture.document("![\(alt)](\(src))\n", style: style)
            XCTAssertTrue(MediaFixture.attachments(doc).isEmpty, src)
            XCTAssertTrue(doc.string.contains("[image: \(alt)]"), src)
            var linked = false
            doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { value, _, _ in
                if value != nil { linked = true }
            }
            XCTAssertFalse(linked, "\(src) must not become a link")
        }
    }

    func testNonChatSurfaceRendersNoMedia() throws {
        try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        let style = MediaFixture.style(root: nil)
        let local = MediaFixture.document("![Local](\(root.appendingPathComponent("docs/shot.png").path))\n", style: style)
        XCTAssertTrue(MediaFixture.attachments(local).isEmpty)
        XCTAssertTrue(local.string.contains("[image: Local]"))
        let remote = MediaFixture.document("![Remote](https://images.invalid/a.png)\n", style: style)
        XCTAssertTrue(remote.string.contains("[image: Remote]"), "surfaces with no project root are unchanged")
    }

    func testPerMessageImageCap() throws {
        var lines: [String] = []
        for i in 0..<6 {
            try MediaFixture.png(root.appendingPathComponent("docs/s\(i).png"), width: 40, height: 30)
            lines.append("![shot \(i)](docs/s\(i).png)")
        }
        let style = MediaFixture.style(root: root)
        let doc = MediaFixture.document(lines.joined(separator: "\n\n") + "\n", style: style)
        XCTAssertEqual(MediaFixture.media(doc).count, TranscriptMedia.imagesPerMessage)
        XCTAssertEqual(TranscriptMedia.imagesPerMessage, 4, "the tool-image cap")
        XCTAssertTrue(doc.string.contains("[image: shot 4]") && doc.string.contains("[image: shot 5]"),
                      "images past the cap keep their text")
        // The cap is per message, not per document.
        let two = TranscriptDoc.build([
            CommandemChat.ChatMessage(role: "assistant", text: lines.joined(separator: "\n\n")),
            CommandemChat.ChatMessage(role: "user", text: "and this"),
            CommandemChat.ChatMessage(role: "assistant", text: "![again](docs/s0.png)"),
        ], style: style, newMarker: nil)
        XCTAssertEqual(MediaFixture.media(two).count, 5)
    }

    // MARK: Nothing is decoded on the build

    func testBuildReservesTheBoxAndThePictureArrivesWithoutAHeightChange() throws {
        let shot = try MediaFixture.png(root.appendingPathComponent("docs/shot.png"), width: 400, height: 300)
        let style = MediaFixture.style(root: root)
        let started = TranscriptMedia.loadsStarted
        let doc = MediaFixture.document("Before.\n\n![Login](docs/shot.png)\n\nAfter.\n", style: style)
        let attachment = try XCTUnwrap(MediaFixture.media(doc).first)
        XCTAssertFalse(attachment.settled, "the build shows a placeholder, it does not decode")
        XCTAssertNil(TranscriptImage.cached(attachment.key), "nothing was decoded on the build")
        XCTAssertEqual(TranscriptMedia.loadsStarted, started, "the load is deferred, not run inline")
        XCTAssertEqual(attachment.bounds.size, NSSize(width: 267, height: 200),
                       "the box already has the picture's shape, from the file header (400x300 in 320x200)")
        XCTAssertNotNil(attachment.image, "the placeholder is drawn")
        let before = MediaFixture.height(doc)
        let text = doc.string

        load(shot)
        XCTAssertTrue(attachment.settled, "the picture is installed into the SAME attachment")
        XCTAssertNotNil(TranscriptImage.cached(attachment.key))
        XCTAssertEqual(attachment.bounds.size, NSSize(width: 267, height: 200), "installing the picture never resizes it")
        XCTAssertEqual(MediaFixture.height(doc), before, "placeholder and final heights are equal")
        XCTAssertEqual(doc.string, text, "no text changes when the picture arrives")

        // A later build knows the picture's shape: it reserves the exact box
        // and needs no second load.
        let again = MediaFixture.document("Before.\n\n![Login](docs/shot.png)\n\nAfter.\n", style: style)
        let known = try XCTUnwrap(MediaFixture.media(again).first)
        XCTAssertTrue(known.settled)
        XCTAssertEqual(known.bounds.size, NSSize(width: 267, height: 200), "the same box on every later build")
        XCTAssertEqual(MediaFixture.height(again), before, "a rebuild after the load moves nothing")
        XCTAssertEqual(TranscriptMedia.loadsStarted, started + 1)
    }

    func testAFileThatAppearsLaterIsPickedUpOnTheNextBuild() throws {
        let style = MediaFixture.style(root: root)
        let message = CommandemChat.ChatMessage(role: "assistant", text: "![Report](docs/report.png)")
        let first = MediaFixture.build([message], style: style)
        XCTAssertTrue(first.string.contains("[image: Report]"))
        try MediaFixture.png(root.appendingPathComponent("docs/report.png"))
        TranscriptMedia.resetForTesting()
        let second = MediaFixture.build([message], style: style)
        XCTAssertEqual(MediaFixture.media(second).count, 1,
                       "a media message is rebuilt, not served from the text-fragment cache")
    }

    @MainActor
    func testAnArrivingPictureRepaintsItsCharacterInTheMountedTextView() throws {
        let shot = try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        let doc = MediaFixture.document("![Login](docs/shot.png)\n", style: MediaFixture.style(root: root))
        let attachment = try XCTUnwrap(MediaFixture.media(doc).first)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 500, height: 400),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        let view = RepaintRecordingTextView(frame: NSRect(x: 0, y: 0, width: 500, height: 400))
        view.isEditable = false
        view.textStorage?.setAttributedString(doc)
        window.contentView = view
        func pixels() throws -> Data {
            let rep = try XCTUnwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds))
            view.cacheDisplay(in: view.bounds, to: rep)
            return try XCTUnwrap(rep.tiffRepresentation)
        }
        let placeholder = try pixels()
        let layout = try XCTUnwrap(view.layoutManager), container = try XCTUnwrap(view.textContainer)
        let range = try XCTUnwrap(MediaFixture.attachments(doc).first?.range)
        let glyphs = layout.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
        let box = layout.boundingRect(forGlyphRange: glyphs, in: container)
        view.repaints = []
        load(shot)
        RunLoop.current.run(until: Date().addingTimeInterval(0.2))
        XCTAssertTrue(attachment.settled)
        XCTAssertTrue(view.repaints.contains { $0.intersects(box) },
                      "the text view is told to repaint the attachment's rect: \(view.repaints)")
        XCTAssertNotEqual(try pixels(), placeholder, "TextKit draws the installed picture, not the placeholder")
        withExtendedLifetime(window) {}
    }

    // MARK: Look

    private func corners(of image: NSImage) throws -> (corner: CGFloat, centre: CGFloat) {
        var rect = NSRect(origin: .zero, size: image.size)
        let cg = try XCTUnwrap(image.cgImage(forProposedRect: &rect, context: nil, hints: nil))
        let rep = NSBitmapImageRep(cgImage: cg)
        return (rep.colorAt(x: 0, y: 0)?.alphaComponent ?? -1,
                rep.colorAt(x: rep.pixelsWide / 2, y: rep.pixelsHigh / 2)?.alphaComponent ?? -1)
    }

    func testToolImageIsFramedWithTheLookAndCaptioned() throws {
        let file = try MediaFixture.png(base.appendingPathComponent("tool-result.png"), width: 640, height: 400)
        let bytes = try file.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
        let reference = ChatImageReference(id: "t", path: file.path, mediaType: "image/png", sizeBytes: bytes)

        // Colour on: the look's radius, a hairline in the palette's meta colour.
        var vivid = MediaFixture.style(root: nil, colour: .vivid)
        vivid.bubbleRadius = 14
        let look = TranscriptImage.Frame(style: vivid)
        XCTAssertEqual(look.radius, vivid.rowLook.radius)
        XCTAssertEqual(look.border, vivid.palette.color(.meta).withAlphaComponent(TranscriptImage.Frame.borderAlpha))
        XCTAssertEqual(look.captionColor, vivid.palette.color(.meta))
        // Colour off: the system separator.
        XCTAssertEqual(TranscriptImage.Frame(style: MediaFixture.style(root: nil)).border, NSColor.separatorColor)

        // The build never decodes: the first append reserves the box and asks
        // for the thumbnail, which the image lane then delivers.
        let warm = NSMutableAttributedString()
        TranscriptImage.append([reference], to: warm, style: vivid)
        XCTAssertEqual((MediaFixture.attachments(warm).first?.attachment as? TranscriptMedia.Attachment)?.settled, false)
        let arrived = expectation(forNotification: TranscriptMedia.didFinishLoad, object: nil) { note in
            ((note.object as? NSString).map { $0 as String } ?? "").hasSuffix("/tool-result.png")
        }
        TranscriptMedia.holdsLoadsForTesting = false
        wait(for: [arrived], timeout: 20)

        let text = NSMutableAttributedString()
        TranscriptImage.append([reference], to: text, style: vivid,
                               name: "tool-result.png") // 98d70be06: the caption names the file the agent read, never the hashed copy
        let attachment = try XCTUnwrap(MediaFixture.attachments(text).first?.attachment)
        XCTAssertEqual(attachment.bounds.size, TranscriptMedia.reservedBox,
                       "a tool image's first box is the reserved 16:9 one: the build reads no header (the box was the picture's shape before 2026-11-16)")
        let rounded = try corners(of: try XCTUnwrap(attachment.image))
        XCTAssertEqual(rounded.corner, 0, accuracy: 0.01, "the corner is clipped to the look's radius")
        XCTAssertEqual(rounded.centre, 1, accuracy: 0.01)
        let caption = "tool-result.png · " + ByteCountFormatter.string(fromByteCount: Int64(bytes), countStyle: .file)
        let range = (text.string as NSString).range(of: caption)
        XCTAssertNotEqual(range.location, NSNotFound, "caption is the file name and a human size: \(text.string)")
        XCTAssertEqual(text.attribute(.foregroundColor, at: range.location, effectiveRange: nil) as? NSColor, look.captionColor)
        XCTAssertEqual(text.string.components(separatedBy: "\n").filter { !$0.isEmpty }.count, 2, "one picture line, one caption line")
        XCTAssertFalse(text.string.contains("—"))

        // A square look keeps square corners (the frame follows the look).
        var square = vivid
        square.bubbleRadius = 0
        let flat = NSMutableAttributedString()
        TranscriptImage.append([reference], to: flat, style: square)
        let squared = try corners(of: try XCTUnwrap(MediaFixture.attachments(flat).first?.attachment.image))
        XCTAssertGreaterThan(squared.corner, 0.2, "radius 0 draws to the corner")
    }

    @MainActor
    func testDocumentWithATranscriptImageSealsForNativeHistory() throws {
        let file = try MediaFixture.png(base.appendingPathComponent("tool.png"))
        var message = CommandemChat.ChatMessage(role: "tool", text: "")
        message.toolImages = [ChatImageReference(id: "t", path: file.path, mediaType: "image/png", sizeBytes: 10)]
        message.toolResult = "[image]"
        try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        let doc = TranscriptDoc.build([message, CommandemChat.ChatMessage(role: "assistant", text: "![Login](docs/shot.png)")],
                                      style: MediaFixture.style(root: root), newMarker: nil)
        XCTAssertEqual(MediaFixture.attachments(doc).count, 2)
        let seal = ChatHistoryViewport.sealNativeBodyReporting(doc)
        XCTAssertNil(seal.rejection, "an image attachment must not refuse the native body seal")
        let sealed = try XCTUnwrap(seal.sealed)
        XCTAssertTrue(ChatHistoryViewport.nativeBodyMatches(sealed, doc))
    }

    /// The audit's contact sheet showed the Markdown caption dimmer than the
    /// tool caption in the same look. Both captions are one unit of chrome.
    func testMarkdownAndToolCaptionsShareOneColourAndFont() throws {
        let file = try MediaFixture.png(base.appendingPathComponent("tool-capture.png"))
        try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        var tool = CommandemChat.ChatMessage(role: "tool", text: "")
        tool.toolName = "Read"
        tool.toolResult = "[image]"
        tool.filePath = file.path // 98d70be06: the caption names the file the agent read
        tool.toolImages = [ChatImageReference(id: "t", path: file.path, mediaType: "image/png", sizeBytes: 10)]
        let reply = CommandemChat.ChatMessage(role: "assistant", text: "Here it is.\n\n![Dashboard after the change](docs/shot.png)\n")
        for colour in [ChatColourLevel.off, .balanced] {
            let doc = TranscriptDoc.build([tool, reply], style: MediaFixture.style(root: root, colour: colour), newMarker: nil)
            let text = doc.string as NSString
            let toolCaption = text.range(of: "tool-capture.png · ") // the caption line, not the tool row header that also names the file
            let markdownCaption = text.range(of: "Dashboard after the change")
            XCTAssertNotEqual(toolCaption.location, NSNotFound)
            XCTAssertNotEqual(markdownCaption.location, NSNotFound)
            func ink(_ range: NSRange) -> NSColor? { doc.attribute(.foregroundColor, at: range.location, effectiveRange: nil) as? NSColor }
            func font(_ range: NSRange) -> NSFont? { doc.attribute(.font, at: range.location, effectiveRange: nil) as? NSFont }
            XCTAssertEqual(ink(markdownCaption), ink(toolCaption), "color \(colour): one caption color")
            XCTAssertEqual(font(markdownCaption), font(toolCaption), "color \(colour): one caption font")
        }
    }
}

import AppKit
import ImageIO
import UniformTypeIdentifiers
import XCTest
@testable import CommandemMenuBar

final class TranscriptImageTests: XCTestCase {
    private func fixture() throws -> ChatImageReference {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent(UUID().uuidString).appendingPathExtension("png")
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        let context = try XCTUnwrap(CGContext(data: nil, width: 4000, height: 3000,
            bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        context.setFillColor(CGColor(red: 0.2, green: 0.6, blue: 0.8, alpha: 1))
        context.fill(CGRect(x: 0, y: 0, width: 4000, height: 3000))
        let destination = try XCTUnwrap(CGImageDestinationCreateWithURL(
            url as CFURL, UTType.png.identifier as CFString, 1, nil))
        CGImageDestinationAddImage(destination, try XCTUnwrap(context.makeImage()), nil)
        XCTAssertTrue(CGImageDestinationFinalize(destination))
        let size = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
        return ChatImageReference(id: UUID().uuidString, path: url.path,
                                  mediaType: "image/png", sizeBytes: size)
    }

    func testSettledSplitIgnoresImages() {
        let plain = (0..<60).map { _ in CommandemChat.ChatMessage(role: "tool", text: "result") }
        for index in [0, 1, 30, 59] {
            var images = plain
            images[index].toolImages = [ChatImageReference(id: "image", path: "/tmp/image.png",
                mediaType: "image/png", sizeBytes: 42)]
            XCTAssertEqual(ChatTranscriptView.settledSplit(plain),
                           ChatTranscriptView.settledSplit(images))
        }
    }

    func testThumbnailIsDownsampledAndReused() throws {
        let ref = try fixture()
        let image = try XCTUnwrap(TranscriptImage.thumbnail(ref))
        let cg = try XCTUnwrap(image.cgImage(forProposedRect: nil, context: nil, hints: nil))
        XCTAssertEqual(cg.width, 512)
        XCTAssertEqual(cg.height, 384)
        XCTAssertLessThanOrEqual(max(cg.width, cg.height), 512)
        XCTAssertLessThanOrEqual(cg.bytesPerRow * cg.height, 512 * 512 * 4)
        XCTAssertTrue(image === TranscriptImage.thumbnail(ref))
    }

    func testDocumentContainsOneImageAttachmentEvenBetweenToolCalls() throws {
        let ref = try fixture()
        var message = CommandemChat.ChatMessage(role: "tool", text: "")
        message.toolImages = [ref]
        message.toolResult = "scan ready\n[image]"
        let other = CommandemChat.ChatMessage(role: "tool", text: "")
        let style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        let doc = TranscriptDoc.build([other, message, other], style: style, newMarker: nil)
        var count = 0
        doc.enumerateAttribute(.attachment, in: NSRange(location: 0, length: doc.length)) { value, range, _ in
            guard let attachment = value as? NSTextAttachment else { return }
            count += 1
            XCTAssertEqual(range.length, 1)
            XCTAssertLessThanOrEqual(attachment.bounds.width, 320)
            XCTAssertLessThanOrEqual(attachment.bounds.height, 200)
            // The original rides the attachment, not a `.link`: a link on the
            // attachment went through the Markdown file router, which sends a
            // tool image (outside the project) to VS Code.
            XCTAssertEqual((attachment as? TranscriptImage.Attachment)?.url, ref.localURL)
            XCTAssertNil(doc.attribute(.link, at: range.location, effectiveRange: nil))
        }
        XCTAssertEqual(count, 1)
        var without = message
        without.toolImages = []
        XCTAssertNotEqual(TranscriptDoc.docKey([message], style: style, newMarker: nil),
                          TranscriptDoc.docKey([without], style: style, newMarker: nil))
    }

    func testTextKitLaysOutThumbnailAndDoubleClickOpensTheOriginal() throws {
        let ref = try fixture()
        let text = NSMutableAttributedString()
        TranscriptImage.append([ref], to: text)
        let storage = NSTextStorage(attributedString: text)
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 400, height: 2000))
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        layout.ensureLayout(for: container)
        let rect = layout.boundingRect(forGlyphRange: NSRange(location: 0, length: 1), in: container)
        XCTAssertGreaterThan(rect.width, 200)
        // The build reads no header (TranscriptMedia.toolPicture): an unseen
        // picture holds the reserved 16:9 box, 320 x 180, until its decode lands.
        XCTAssertGreaterThanOrEqual(rect.height, 180)
        XCTAssertLessThanOrEqual(rect.width, 320)
        XCTAssertNil(text.attribute(.link, at: 0, effectiveRange: nil))
        // What a double-click on the image leaves selected -> the original.
        XCTAssertEqual(TranscriptImage.url(selected: NSRange(location: 0, length: 1), in: text),
                       ref.localURL)
        // Anything else selected (the newline, a wider range, nothing) is not an image.
        XCTAssertNil(TranscriptImage.url(selected: NSRange(location: 1, length: 1), in: text))
        XCTAssertNil(TranscriptImage.url(selected: NSRange(location: 0, length: 2), in: text))
        XCTAssertNil(TranscriptImage.url(selected: NSRange(location: 0, length: 0), in: text))
        // A foreign attachment (a Markdown image, say) is not ours to open.
        let foreign = NSAttributedString(attachment: NSTextAttachment())
        XCTAssertNil(TranscriptImage.url(selected: NSRange(location: 0, length: 1), in: foreign))
    }

    /// Owner report 2026-09-23: "no line spacing separation between multiple
    /// images". Measured at layout, not just asserted on attributes: the gap
    /// between two stacked thumbnails must be at least the paragraph gap.
    func testStackedImagesHaveLaidOutSeparation() throws {
        let first = try fixture(), second = try fixture()
        let text = NSMutableAttributedString()
        TranscriptImage.append([first, second], to: text)
        let storage = NSTextStorage(attributedString: text)
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 400, height: 4000))
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        layout.ensureLayout(for: container)
        var rects: [NSRect] = []
        text.enumerateAttribute(.attachment, in: NSRange(location: 0, length: text.length)) { value, range, _ in
            guard value is TranscriptImage.Attachment else { return }
            let glyphs = layout.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
            rects.append(layout.boundingRect(forGlyphRange: glyphs, in: container))
        }
        XCTAssertEqual(rects.count, 2)
        let gap = rects[1].minY - rects[0].maxY
        XCTAssertGreaterThanOrEqual(gap, TranscriptImage.paragraphGap,
            "stacked images must not touch (gap \(gap)pt)")
    }

    func testMissingImageFallbackAndFourImageRenderCap() throws {
        let missing = ChatImageReference(id: "missing", path: "/missing/fixture.png",
                                         mediaType: "image/png", sizeBytes: 1)
        let fallback = NSMutableAttributedString()
        TranscriptImage.append([missing], to: fallback)
        // The build touches no file: a picture not seen before holds its reserved
        // box, and the text appears once the background load has refused it.
        // f0704c32c: a file the system confirms gone renders as one caption, no longer "[image] Image unavailable".
        let goneCaption = "Image no longer available"
        XCTAssertFalse(fallback.string.contains(goneCaption), "not decided during the build")
        let key = TranscriptImage.Key(path: missing.path, size: missing.sizeBytes)
        let deadline = Date().addingTimeInterval(10)
        while TranscriptMedia.knownFacts(key)?.failed != true, Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.02))
        }
        let settled = NSMutableAttributedString()
        TranscriptImage.append([missing], to: settled)
        XCTAssertTrue(settled.string.contains(goneCaption), "after the load refused it")
        XCTAssertFalse(settled.string.contains("fixture.png"), "the transient file's own name is not shown")
        XCTAssertFalse(settled.string.contains("[image]"), settled.string)
        let ref = try fixture()
        let output = NSMutableAttributedString()
        TranscriptImage.append(Array(repeating: ref, count: 10), to: output)
        var count = 0
        output.enumerateAttribute(.attachment, in: NSRange(location: 0, length: output.length)) { value, _, _ in
            if value is NSTextAttachment { count += 1 }
        }
        XCTAssertEqual(count, 4)
    }
}

/// The claim the delegate tests cannot make: that AppKit itself delivers a
/// real double-click on the image to `textView(_:doubleClickedOn:in:at:)`.
/// A synthesized click-count-2 mouse-down goes through NSTextView.mouseDown
/// (with its mouse-up already queued so the tracking loop returns).
final class TranscriptImageDoubleClickProbeTests: XCTestCase {
    func testRealDoubleClickOpensTheOriginal() throws {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent(UUID().uuidString).appendingPathExtension("png")
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        let rep = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 600, pixelsHigh: 400,
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
        try XCTUnwrap(rep.representation(using: .png, properties: [:])).write(to: url)
        let ref = ChatImageReference(id: "probe", path: url.path, mediaType: "image/png", sizeBytes: 1)
        let text = NSMutableAttributedString()
        TranscriptImage.append([ref], to: text)

        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 500, height: 400),
                              styleMask: [.titled], backing: .buffered, defer: false)
        let tv = TranscriptTextView(frame: NSRect(x: 0, y: 0, width: 500, height: 400))
        tv.isEditable = false
        tv.isSelectable = true
        tv.textStorage?.setAttributedString(text)
        window.contentView = tv
        var opened: [URL] = []
        tv.onOpenImage = { opened.append($0) }
        let lm = try XCTUnwrap(tv.layoutManager), tc = try XCTUnwrap(tv.textContainer)
        lm.ensureLayout(for: tc)
        let rect = lm.boundingRect(forGlyphRange: NSRange(location: 0, length: 1), in: tc)
        let inView = NSPoint(x: rect.midX + tv.textContainerOrigin.x, y: rect.midY + tv.textContainerOrigin.y)
        let inWindow = tv.convert(inView, to: nil)
        func event(_ type: NSEvent.EventType, clicks: Int) -> NSEvent {
            NSEvent.mouseEvent(with: type, location: inWindow, modifierFlags: [],
                               timestamp: ProcessInfo.processInfo.systemUptime,
                               windowNumber: window.windowNumber, context: nil,
                               eventNumber: 0, clickCount: clicks, pressure: 1)!
        }
        for clicks in 1...2 {
            NSApp.postEvent(event(.leftMouseUp, clicks: clicks), atStart: false)
            tv.mouseDown(with: event(.leftMouseDown, clicks: clicks))
        }
        XCTAssertEqual(opened, [url], "one real double-click opens the original exactly once")
        withExtendedLifetime(window) {}
    }
}

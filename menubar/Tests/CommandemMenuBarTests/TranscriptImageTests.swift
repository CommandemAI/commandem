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

    func testDocumentContainsOneLinkedAttachmentEvenBetweenToolCalls() throws {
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
            XCTAssertEqual(doc.attribute(.link, at: range.location, effectiveRange: nil) as? URL, ref.localURL)
        }
        XCTAssertEqual(count, 1)
        var without = message
        without.toolImages = []
        XCTAssertNotEqual(TranscriptDoc.docKey([message], style: style, newMarker: nil),
                          TranscriptDoc.docKey([without], style: style, newMarker: nil))
    }

    func testTextKitLaysOutThumbnailAndRoutesItsFileLink() throws {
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
        XCTAssertGreaterThanOrEqual(rect.height, 200)
        XCTAssertLessThanOrEqual(rect.width, 320)
        let url = try XCTUnwrap(text.attribute(.link, at: 0, effectiveRange: nil) as? URL)
        var opened: String?
        XCTAssertTrue(FileLinkOpen.routeMarkdownURL(url) { opened = $0 })
        XCTAssertEqual(opened, ref.path)
    }

    func testMissingImageFallbackAndFourImageRenderCap() throws {
        let missing = ChatImageReference(id: "missing", path: "/missing/fixture.png",
                                         mediaType: "image/png", sizeBytes: 1)
        let fallback = NSMutableAttributedString()
        TranscriptImage.append([missing], to: fallback)
        XCTAssertTrue(fallback.string.contains("[image] Image unavailable"))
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

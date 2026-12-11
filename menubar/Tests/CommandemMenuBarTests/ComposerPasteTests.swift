import AppKit
import XCTest
@testable import CommandemMenuBar

/// Cmd-V of an image into the chat composer (roadmap t-60752dd0). Every case
/// uses a private named pasteboard, never the real clipboard.
@MainActor
final class ComposerPasteTests: XCTestCase {
    private var made: [NSPasteboard] = []
    private var dirs: [URL] = []

    override func tearDown() {
        made.forEach { $0.releaseGlobally() }
        dirs.forEach { try? FileManager.default.removeItem(at: $0) }
        super.tearDown()
    }

    private func pasteboard() -> NSPasteboard {
        let pb = NSPasteboard(name: NSPasteboard.Name("composer-paste-test-\(UUID().uuidString)"))
        pb.clearContents()
        made.append(pb)
        return pb
    }

    private func tempDir() -> URL {
        let d = FileManager.default.temporaryDirectory.appendingPathComponent("composer-paste-\(UUID().uuidString)")
        try? FileManager.default.createDirectory(at: d, withIntermediateDirectories: true)
        dirs.append(d)
        return d
    }

    private func imageReps() -> NSBitmapImageRep {
        let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 6, pixelsHigh: 4, bitsPerSample: 8, samplesPerPixel: 4,
                                   hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
        NSColor.systemBlue.setFill()
        NSRect(x: 0, y: 0, width: 6, height: 4).fill()
        NSGraphicsContext.restoreGraphicsState()
        return rep
    }

    private func png() -> Data { imageReps().representation(using: .png, properties: [:])! }
    private func tiff() -> Data { imageReps().tiffRepresentation! }

    private func run(_ pb: NSPasteboard, supports: Bool = true) -> (ComposerPaste.Outcome, [String]) {
        var added: [String] = []
        let outcome = ComposerPaste.handle(pb, supportsImages: supports, add: { added.append($0) })
        return (outcome, added)
    }

    /// The "before": the composer's text view reads no image type at all, so
    /// Cmd-V with the text view focused did nothing. The fix does not change
    /// this; it routes around it in `paste`.
    func testTheTextViewItselfReadsNoImageType() {
        let tv = ComposerTextView()
        tv.isRichText = false
        let types = tv.readablePasteboardTypes
        XCTAssertFalse(types.contains(.png))
        XCTAssertFalse(types.contains(.tiff))
        XCTAssertFalse(types.contains(.rtfd))
    }

    func testScreenshotPNGDataAttaches() throws {
        let pb = pasteboard()
        pb.setData(png(), forType: .png)
        let (outcome, added) = run(pb)
        XCTAssertEqual(outcome, .attached(1))
        XCTAssertEqual(added.count, 1)
        XCTAssertNotNil(Data(base64Encoded: try XCTUnwrap(added.first)))
    }

    func testTIFFOnlyDataAttachesAndOneImageIsNeverAttachedTwice() {
        let pb = pasteboard()
        pb.setData(tiff(), forType: .tiff)
        XCTAssertEqual(run(pb).0, .attached(1))
        let both = pasteboard()
        both.declareTypes([.png, .tiff], owner: nil)
        both.setData(png(), forType: .png)
        both.setData(tiff(), forType: .tiff)
        let (outcome, added) = run(both)
        XCTAssertEqual(outcome, .attached(1))
        XCTAssertEqual(added.count, 1)
    }

    func testTextOnlyStillPastesText() {
        let text = pasteboard()
        text.setString("hello", forType: .string)
        XCTAssertEqual(run(text).0, .notAttachment)
        XCTAssertFalse(ComposerPaste.hasAttachment(text))
        XCTAssertEqual(ComposerPaste.companionText(text), "hello")
    }

    /// chat_events.log 2026-12-10T22:45:22Z: tiff=true text=true fell through to paste-text.
    func testTIFFPlusTextAttachesTheImageAndKeepsTheText() {
        let pb = pasteboard()
        pb.declareTypes([.string, .tiff], owner: nil)
        pb.setString("a caption worth keeping", forType: .string)
        pb.setData(tiff(), forType: .tiff)
        XCTAssertTrue(ComposerPaste.hasAttachment(pb))
        let (outcome, added) = run(pb)
        XCTAssertEqual(outcome, .attached(1))
        XCTAssertEqual(added.count, 1)
        XCTAssertEqual(ComposerPaste.companionText(pb), "a caption worth keeping")
    }

    func testPNGPlusTextAttachesTheImageAndAnImageURLIsNotMeaningful() {
        let pb = pasteboard()
        pb.declareTypes([.string, .png], owner: nil)
        pb.setString("https://example.com/pic.png", forType: .string)
        pb.setData(png(), forType: .png)
        XCTAssertTrue(ComposerPaste.hasAttachment(pb))
        XCTAssertEqual(run(pb).0, .attached(1))
        XCTAssertNil(ComposerPaste.companionText(pb), "an image URL is just the image's name")
        let prose = pasteboard()
        prose.declareTypes([.string, .png], owner: nil)
        prose.setString("see https://example.com/page", forType: .string)
        prose.setData(png(), forType: .png)
        XCTAssertEqual(run(prose).0, .attached(1))
        XCTAssertEqual(ComposerPaste.companionText(prose), "see https://example.com/page")
    }

    func testImageWithTextForAChatThatCannotTakeImagesPastesTheText() {
        let pb = pasteboard()
        pb.declareTypes([.string, .png], owner: nil)
        pb.setString("some words", forType: .string)
        pb.setData(png(), forType: .png)
        let (outcome, added) = run(pb, supports: false)
        XCTAssertEqual(outcome, .notAttachment)
        XCTAssertTrue(added.isEmpty)
    }

    func testFileURLPlusTextAttachesTheFileAndKeepsMeaningfulText() throws {
        let dir = tempDir()
        let image = dir.appendingPathComponent("shot.png")
        try png().write(to: image)
        let pb = pasteboard()
        pb.writeObjects([image as NSURL])
        pb.addTypes([.string], owner: nil)
        pb.setString("look at this", forType: .string)
        XCTAssertEqual(run(pb).0, .attached(1))
        XCTAssertEqual(ComposerPaste.companionText(pb), "look at this")
        pb.setString("shot.png", forType: .string)
        XCTAssertNil(ComposerPaste.companionText(pb))
    }

    /// The owner's 2026-12-10T22:45:22Z Office shape copy (type list from chat_events.log).
    func testOwnersOfficeShapeCopyAttachesTheImage() {
        let pb = pasteboard()
        let names = ["com.microsoft.Art--Text-ClipFormat", "public.html", "public.rtf", "public.utf8-plain-text",
                     "public.tiff", "com.apple.webarchive", "com.apple.flat-rtfd", "com.microsoft.DataObject"]
        pb.declareTypes(names.map { NSPasteboard.PasteboardType($0) }, owner: nil)
        for n in names where n != "public.tiff" && n != "public.utf8-plain-text" {
            pb.setData(Data("x".utf8), forType: NSPasteboard.PasteboardType(n))
        }
        pb.setString("Box label and some text", forType: .string)
        pb.setData(tiff(), forType: .tiff)
        XCTAssertTrue(ComposerPaste.hasAttachment(pb))
        XCTAssertFalse(ComposerPaste.richTextPreview(pb))
        XCTAssertEqual(run(pb).0, .attached(1))
        XCTAssertTrue(ComposerPaste.diagnose(pb).contains("drawing_marker=true"))
    }

    func testWordStyleRichTextPlusTIFFWithoutMarkerIsTextOnly() {
        let pb = pasteboard()
        pb.declareTypes([.rtf, .html, .string, .tiff], owner: nil)
        pb.setData(Data("{\\rtf1 hi}".utf8), forType: .rtf)
        pb.setData(Data("<b>hi</b>".utf8), forType: .html)
        pb.setString("a paragraph of prose", forType: .string)
        pb.setData(tiff(), forType: .tiff)
        XCTAssertTrue(ComposerPaste.richTextPreview(pb))
        XCTAssertFalse(ComposerPaste.hasAttachment(pb), "hasAttachment and handle agree")
        let (outcome, added) = run(pb)
        XCTAssertEqual(outcome, .notAttachment)
        XCTAssertTrue(added.isEmpty)
        XCTAssertTrue(ComposerPaste.diagnose(pb).contains("rich_text_preview=true"))
    }

    func testSafariImageWithExtensionlessURLAttachesWithNoText() {
        let pb = pasteboard()
        pb.declareTypes([.string, .URL, .png], owner: nil)
        pb.setString("https://example.com/image/12345", forType: .string)
        pb.setString("https://example.com/image/12345", forType: .URL)
        pb.setData(png(), forType: .png)
        XCTAssertTrue(ComposerPaste.hasAttachment(pb))
        XCTAssertEqual(run(pb).0, .attached(1))
        XCTAssertNil(ComposerPaste.companionText(pb))
    }

    /// A screenshot copy puts the file name in public.utf8-plain-text beside
    /// the PNG bytes. That name used to veto the bytes, so Cmd-V inserted the
    /// name and attached nothing.
    func testScreenshotFileNameBesideImageBytesAttaches() throws {
        let pb = pasteboard()
        pb.declareTypes([.string, .png], owner: nil)
        pb.setString("Screenshot 2026-12-06 at 4.50.00 PM.png", forType: .string)
        pb.setData(png(), forType: .png)
        XCTAssertTrue(ComposerPaste.bareImageFileName("Screenshot 2026-12-06 at 4.50.00 PM.png"))
        XCTAssertFalse(ComposerPaste.bareImageFileName("https://example.com/pic.png"))
        XCTAssertTrue(ComposerPaste.hasAttachment(pb))
        let (outcome, added) = run(pb)
        XCTAssertEqual(outcome, .attached(1))
        XCTAssertEqual(added.count, 1)
        XCTAssertNotNil(Data(base64Encoded: try XCTUnwrap(added.first)))
    }

    func testImageFileAttachesAndANonImageFileDoesNot() throws {
        let dir = tempDir()
        let image = dir.appendingPathComponent("shot.png")
        try png().write(to: image)
        let doc = dir.appendingPathComponent("notes.txt")
        try "x".write(to: doc, atomically: true, encoding: .utf8)
        let pb = pasteboard()
        pb.writeObjects([image as NSURL])
        XCTAssertEqual(run(pb).0, .attached(1))
        let other = pasteboard()
        other.writeObjects([doc as NSURL])
        XCTAssertEqual(run(other).0, .notAttachment)
    }

    func testAnImageForAChatThatCannotTakeImagesIsRefusedNotDropped() {
        let pb = pasteboard()
        pb.setData(png(), forType: .png)
        let (outcome, added) = run(pb, supports: false)
        XCTAssertEqual(outcome, .unsupported)
        XCTAssertTrue(added.isEmpty)
    }

    func testUnreadableImageDataSaysWhy() {
        let pb = pasteboard()
        pb.setData(Data("not an image".utf8), forType: .png)
        guard case .failed(let why) = run(pb).0 else { return XCTFail("expected a failure") }
        XCTAssertTrue(why.contains("public.png"), why)
    }

    func testFilePromiseWithClipboardPNGAttachesWithoutAFileURL() throws {
        let provider = ImagePromise()
        let pb = pasteboard()
        let imageItem = NSPasteboardItem()
        XCTAssertTrue(imageItem.setData(png(), forType: .png))
        XCTAssertTrue(pb.writeObjects([NSFilePromiseProvider(fileType: "public.png", delegate: provider), imageItem]))
        defer { withExtendedLifetime(provider) {} }
        XCTAssertTrue(pb.canReadObject(forClasses: [NSFilePromiseReceiver.self], options: nil))
        XCTAssertFalse(pb.canReadObject(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]))
        XCTAssertTrue(ComposerPaste.hasAttachment(pb))

        let (outcome, added) = run(pb)
        XCTAssertEqual(outcome, .attached(1))
        let base64 = try XCTUnwrap(added.first)
        let data = try XCTUnwrap(Data(base64Encoded: base64))
        XCTAssertNotNil(NSImage(data: data))
        XCTAssertEqual(added.count, 1)
    }

    private final class ImagePromise: NSObject, NSFilePromiseProviderDelegate {
        func filePromiseProvider(_ provider: NSFilePromiseProvider, fileNameForType type: String) -> String { "Screenshot.png" }

        func filePromiseProvider(_ provider: NSFilePromiseProvider, writePromiseTo url: URL, completionHandler: @escaping (Error?) -> Void) {
            XCTFail("A clipboard paste must not trigger the drag-only file promise")
            completionHandler(CocoaError(.fileReadUnknown))
        }
    }

    /// A screenshot's floating thumbnail is a file promise. Receiving one
    /// outside a drag raises NSInternalInconsistencyException, so a paste of
    /// one is refused with a reason instead.
    func testAFilePromiseOnThePasteboardIsRefusedWithAReason() {
        let provider = ImagePromise()
        let pb = pasteboard()
        pb.writeObjects([NSFilePromiseProvider(fileType: "public.png", delegate: provider)])
        guard case .failed(let why) = run(pb).0 else { return XCTFail("expected a refusal") }
        XCTAssertTrue(why.contains("dropped"), why)
        withExtendedLifetime(provider) {}
    }

    func testCmdVRoutesAnImageToTheHookAndReadsTheInjectedPasteboard() {
        let tv = ComposerTextView(frame: NSRect(x: 0, y: 0, width: 200, height: 40))
        tv.isRichText = false
        tv.string = "draft"
        let pb = pasteboard()
        pb.setData(png(), forType: .png)
        tv.pasteboardSource = { pb }
        var seen: NSPasteboard?
        tv.onPasteAttachments = { seen = $0; return true }
        tv.paste(nil)
        XCTAssertTrue(seen === pb)
        XCTAssertEqual(tv.string, "draft", "an image paste must not touch the draft text")
        seen = nil
        tv.pasteAsPlainText(nil)
        XCTAssertTrue(seen === pb, "Paste and Match Style uses the same image hook")
        XCTAssertEqual(tv.string, "draft")
        let item = NSMenuItem(title: "Paste and Match Style", action: #selector(NSTextView.pasteAsPlainText(_:)), keyEquivalent: "")
        XCTAssertTrue(tv.validateUserInterfaceItem(item))
    }

    // Durable screenshots (Mission m-4bd9e63b): a pasted TEXT path to a temp
    // image is read at paste time and attached as bytes, so the Go cache
    // keeps it after the source vanishes; other text stays text.
    func testPastedTempImagePathIsReadAndAttachedAsBytes() throws {
        let file = tempDir().appendingPathComponent("Screenshot 2026-11-27.png")
        try png().write(to: file)
        let pb = pasteboard()
        pb.setString(file.path, forType: .string)
        let (outcome, added) = run(pb)
        XCTAssertEqual(outcome, .readTempImage(file))
        XCTAssertTrue(added.isEmpty, "the read happens off the main thread, not inside handle")
        let done = expectation(description: "loaded")
        var b64: String?
        ComposerPaste.loadTempImage(file) { b64 = $0; done.fulfill() }
        // Event-driven; the ceiling only bounds a hang. 5 s failed when the
        // background read queue was starved under machine load.
        wait(for: [done], timeout: 60)
        XCTAssertEqual(Data(base64Encoded: try XCTUnwrap(b64)), try Data(contentsOf: file))
    }

    func testQuotedAndEscapedTempPathsResolve() throws {
        let file = tempDir().appendingPathComponent("Screen Shot.png")
        try png().write(to: file)
        XCTAssertEqual(ComposerPaste.tempImagePath(fromText: "\"\(file.path)\"\n"), file)
        XCTAssertEqual(ComposerPaste.tempImagePath(fromText: file.path.replacingOccurrences(of: " ", with: "\\ ")), file)
    }

    func testPathsOutsideTempDirsAndNonImagesStayText() throws {
        XCTAssertFalse(ComposerPaste.isTempPath("/Users/fixture/Pictures/a.png"))
        XCTAssertTrue(ComposerPaste.isTempPath("/var/folders/ab/cd/T/TemporaryItems/NSIRD_screencaptureui_X/Shot.png"))
        let pb = pasteboard()
        pb.setString("/Users/fixture/Pictures/a.png", forType: .string)
        XCTAssertEqual(run(pb).0, .notAttachment)
        let txt = tempDir().appendingPathComponent("notes.txt")
        try Data("hi".utf8).write(to: txt)
        pb.clearContents()
        pb.setString(txt.path, forType: .string)
        XCTAssertEqual(run(pb).0, .notAttachment)
        let gone = tempDir().appendingPathComponent("missing.png")
        pb.clearContents()
        pb.setString(gone.path, forType: .string)
        XCTAssertEqual(run(pb).0, .notAttachment, "a vanished file cannot be rescued; it stays text")
    }
}

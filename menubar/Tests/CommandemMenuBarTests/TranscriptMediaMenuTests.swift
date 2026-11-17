import XCTest
import AppKit
@testable import CommandemMenuBar

/// Right-click on an inline picture or a video poster offers the same LinkOpen
/// menu a file link does (no new opener).
@MainActor
final class TranscriptMediaMenuTests: XCTestCase {
    private var dir: URL!

    override func setUpWithError() throws {
        dir = FileManager.default.temporaryDirectory.appendingPathComponent("media-menu-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws { try? FileManager.default.removeItem(at: dir) }

    private func mount(_ file: URL) throws -> (TranscriptTextView, NSWindow, NSPoint) { try mountPicture(file) }

    private func menu(_ view: TranscriptTextView, _ window: NSWindow, at point: NSPoint) throws -> NSMenu {
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: point, modifierFlags: [],
            timestamp: 0, windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
        return try XCTUnwrap(view.menu(for: event))
    }

    func testRightClickOnInlinePictureOffersTheLinkOpenMenu() throws {
        let file = dir.appendingPathComponent("shot.png")
        try Data([1]).write(to: file)
        let (view, window, point) = try mount(file)
        view.linkOpenRoute = LinkOpen.Route(openFile: { _, _ in }, projectRoots: { [self.dir.path] })
        let titles = try menu(view, window, at: point).items.map(\.title)
        XCTAssertTrue(titles.contains { $0.hasPrefix("Open in ") }, "\(titles)")
        XCTAssertTrue(titles.contains("Open With"), "\(titles)")
        XCTAssertTrue(titles.contains("Reveal in Finder"), "\(titles)")
    }

    func testRightClickOnPosterOffersTheSameMenuAndNoRouteMeansNoFileItems() throws {
        let file = dir.appendingPathComponent("clip.mp4")
        try Data([1]).write(to: file)
        let (view, window, point) = try mount(file)
        view.linkOpenRoute = LinkOpen.Route(openFile: { _, _ in }, projectRoots: { [self.dir.path] })
        XCTAssertTrue(try menu(view, window, at: point).items.map(\.title).contains("Open With"))
        // Control: without a route the picture offers no file actions, so the
        // items above come from the route and not from the attachment alone.
        view.linkOpenRoute = nil
        XCTAssertFalse(try menu(view, window, at: point).items.map(\.title).contains("Open With"))
    }

    func testRightClickOnPlainTextOffersNoOpenWith() throws {
        let file = dir.appendingPathComponent("shot.png")
        try Data([1]).write(to: file)
        let (view, window, _) = try mount(file)
        view.linkOpenRoute = LinkOpen.Route(openFile: { _, _ in }, projectRoots: { [self.dir.path] })
        let titles = try menu(view, window, at: view.convert(NSPoint(x: 5, y: 5), to: nil)).items.map(\.title)
        XCTAssertFalse(titles.contains("Open With"), "\(titles)")
    }
}

/// Quick Look on a picture or poster: a menu item, and a data source that
/// only ever hands the panel a file inside the allowed roots.
@MainActor
final class TranscriptQuickLookTests: XCTestCase {
    private var dir: URL!
    private var outside: URL!

    override func setUpWithError() throws {
        let base = FileManager.default.temporaryDirectory.appendingPathComponent("ql-\(UUID().uuidString)")
        dir = base.appendingPathComponent("proj")
        outside = base.appendingPathComponent("outside")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: outside, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws {
        TranscriptQuickLook.present = nil
        try? FileManager.default.removeItem(at: dir.deletingLastPathComponent())
    }

    func testDataSourceHandsOutOnlyFilesInsideTheRootsAfterSymlinkResolution() throws {
        let inside = dir.appendingPathComponent("shot.png")
        try Data([1]).write(to: inside)
        let secret = outside.appendingPathComponent("secret.png")
        try Data([1]).write(to: secret)
        let link = dir.appendingPathComponent("link.png")
        try FileManager.default.createSymbolicLink(at: link, withDestinationURL: secret)

        XCTAssertEqual(TranscriptQuickLook.confined(inside, roots: [dir.path])?.lastPathComponent, "shot.png")
        XCTAssertNil(TranscriptQuickLook.confined(secret, roots: [dir.path]), "outside the project")
        XCTAssertNil(TranscriptQuickLook.confined(link, roots: [dir.path]), "a symlink inside the project that points outside")
        XCTAssertNil(TranscriptQuickLook.confined(dir.appendingPathComponent("missing.png"), roots: [dir.path]))
        XCTAssertNil(TranscriptQuickLook.confined(inside, roots: []), "no roots, no Quick Look")

        let source = TranscriptQuickLook.DataSource(url: inside)
        XCTAssertEqual(source.numberOfPreviewItems(in: nil), 1)
        XCTAssertEqual((source.previewPanel(nil, previewItemAt: 0) as? NSURL)?.lastPathComponent, "shot.png")
        XCTAssertNil(source.previewPanel(nil, previewItemAt: 1))
    }

    func testSpaceOnASelectedPictureIsQuickLookAndOnlyWhenConfined() throws {
        let inside = dir.appendingPathComponent("shot.png")
        try Data([1]).write(to: inside)
        let secret = outside.appendingPathComponent("secret.png")
        try Data([1]).write(to: secret)
        var shown: [URL] = []
        TranscriptQuickLook.present = { shown.append($0) }
        func space(_ view: NSView, _ window: NSWindow) throws -> NSEvent {
            try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [], timestamp: 0,
                windowNumber: window.windowNumber, context: nil, characters: " ", charactersIgnoringModifiers: " ",
                isARepeat: false, keyCode: 49))
        }
        for file in [inside, secret] {
            let (view, window, _) = try mountPicture(file)
            view.linkOpenRoute = LinkOpen.Route(openFile: { _, _ in }, projectRoots: { [self.dir.path] })
            view.setSelectedRange(NSRange(location: ("caption line\n" as NSString).length, length: 1))
            view.keyDown(with: try space(view, window))
            RunLoop.current.run(until: Date().addingTimeInterval(0.4)) // the file checks run off the main thread
        }
        XCTAssertEqual(shown.map(\.lastPathComponent), ["shot.png"], "Space previews only the confined picture")
    }

    func testMenuOffersQuickLookOnlyForAConfinedPicture() throws {
        let inside = dir.appendingPathComponent("shot.png")
        try Data([1]).write(to: inside)
        let secret = outside.appendingPathComponent("secret.png")
        try Data([1]).write(to: secret)
        var shown: [URL] = []
        TranscriptQuickLook.present = { shown.append($0) }

        for (file, expected) in [(inside, true), (secret, false)] {
            let (view, window, point) = try mountPicture(file)
            view.linkOpenRoute = LinkOpen.Route(openFile: { _, _ in }, projectRoots: { [self.dir.path] })
            let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: point, modifierFlags: [],
                timestamp: 0, windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
            let menu = try XCTUnwrap(view.menu(for: event))
            let item = menu.items.first { $0.title == "Quick Look" }
            XCTAssertEqual(item != nil, expected, "\(file.lastPathComponent): \(menu.items.map(\.title))")
            if let item, let target = item.target, let action = item.action {
                _ = target.perform(action, with: item)
            }
            RunLoop.current.run(until: Date().addingTimeInterval(0.4))
        }
        XCTAssertEqual(shown.map(\.lastPathComponent), ["shot.png"], "only the confined file reaches the panel")
    }
}

@MainActor
func mountPicture(_ file: URL) throws -> (TranscriptTextView, NSWindow, NSPoint) {
        let attachment = TranscriptImage.Attachment(url: file)
        attachment.bounds = CGRect(x: 0, y: 0, width: 120, height: 80)
        let text = NSMutableAttributedString(string: "caption line\n")
        text.append(NSAttributedString(attachment: attachment))
        text.append(NSAttributedString(string: "\nafter\n"))
        let view = TranscriptTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        view.textStorage?.setAttributedString(text)
        let window = NSWindow(contentRect: view.frame, styleMask: [.titled], backing: .buffered, defer: false)
        window.contentView = view
        view.layoutManager?.ensureLayout(for: view.textContainer!)
        let lm = try XCTUnwrap(view.layoutManager)
        let glyph = lm.glyphIndexForCharacter(at: ("caption line\n" as NSString).length)
        let rect = lm.boundingRect(forGlyphRange: NSRange(location: glyph, length: 1), in: view.textContainer!)
        let inView = NSPoint(x: view.textContainerOrigin.x + rect.midX, y: view.textContainerOrigin.y + rect.midY)
        return (view, window, view.convert(inView, to: nil))
}

import AppKit
import XCTest
@testable import CommandemMenuBar

/// Review items 2 to 4 of the media branch: the Quick Look panel is owned by
/// one view and let go with it, a SwiftUI document caps its pictures, and the
/// media work is scoped to the chat's media root and its messages.
@MainActor
final class TranscriptMediaScopeTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }

    override func setUpWithError() throws {
        base = try MediaFixture.project()
        TranscriptMedia.resetForTesting()
        TranscriptMedia.holdsLoadsForTesting = true
    }

    override func tearDown() {
        TranscriptQuickLook.present = nil
        TranscriptQuickLook.closePanel = nil
        TranscriptMedia.holdsLoadsForTesting = false
        try? FileManager.default.removeItem(at: base)
    }

    // MARK: Item 2, Quick Look panel control

    func testOnlyTheViewThatOpenedQuickLookTakesPanelControlAndLosingItsWindowReleasesIt() throws {
        let file = root.appendingPathComponent("shot.png")
        try Data([1]).write(to: file)
        var shown: [URL] = []
        var closed = 0
        TranscriptQuickLook.present = { shown.append($0) }
        TranscriptQuickLook.closePanel = { closed += 1 }
        let (first, _, _) = try mountPicture(file)
        let (second, _, _) = try mountPicture(file)

        TranscriptQuickLook.show(file, owner: first)
        XCTAssertEqual(shown.count, 1)
        XCTAssertTrue(TranscriptQuickLook.hasSource)
        XCTAssertTrue(first.acceptsPreviewPanelControl(nil), "the opener takes control")
        XCTAssertFalse(second.acceptsPreviewPanelControl(nil), "another pane must not")

        first.window?.contentView = NSView() // the chat's view leaves its window
        XCTAssertEqual(closed, 1, "the panel is closed with the view that opened it")
        XCTAssertFalse(TranscriptQuickLook.hasSource, "the static data source is cleared")
        XCTAssertFalse(first.acceptsPreviewPanelControl(nil))
    }

    // MARK: Item 3, per-document image cap in the SwiftUI path

    func testASwiftUIDocumentShowsAtMostTheCapOfPictures() {
        var markdown = ""
        for i in 0..<10 { markdown += "![p\(i)](docs/p\(i).png)\n\n" }
        let segments = MarkdownText.cachedSegments(markdown, scale: 1)
        let images = segments.indices.filter { if case .image = segments[$0] { return true } else { return false } }
        XCTAssertEqual(images.count, 10, "control: ten image segments")
        let over = TranscriptMedia.imageOverCap(in: segments)
        XCTAssertEqual(over.count, 10 - TranscriptMedia.imagesPerMessage)
        XCTAssertEqual(Set(images.prefix(TranscriptMedia.imagesPerMessage)).intersection(over), [], "the first ones are shown")
    }

    // MARK: Item 4, once per message, scoped per root

    func testAMessageIsScreenedForMediaOncePerRoot() {
        let text = "![Shot](docs/shot.png)"
        let before = TranscriptMedia.mayHoldEvaluations
        for _ in 0..<5 { XCTAssertTrue(TranscriptMedia.mayHoldMedia(text, root: root.path)) }
        XCTAssertEqual(TranscriptMedia.mayHoldEvaluations - before, 1, "five view updates, one scan")
        XCTAssertFalse(TranscriptMedia.mayHoldMedia(text, root: nil), "a different root is its own answer")
    }

    func testAnAnswerWakesOnlyTheChatsOfItsRoot() throws {
        try MediaFixture.png(root.appendingPathComponent("docs/a.png"))
        let other = base.appendingPathComponent("outside").path
        let mine = TranscriptMedia.EpochFollower(); mine.root = root.path
        let theirs = TranscriptMedia.EpochFollower(); theirs.root = other
        var mineWoke = 0, theirsWoke = 0
        let a = mine.objectWillChange.sink { mineWoke += 1 }
        let b = theirs.objectWillChange.sink { theirsWoke += 1 }
        defer { a.cancel(); b.cancel() }
        let otherBefore = TranscriptMedia.epoch(forRoot: other)

        _ = TranscriptMedia.resolveForBuild("docs/a.png", root: root.path)
        let deadline = Date().addingTimeInterval(10)
        while TranscriptMedia.pendingResolutionCount > 0, Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        RunLoop.current.run(until: Date().addingTimeInterval(0.3))

        XCTAssertGreaterThanOrEqual(mineWoke, 1, "control: the owning root heard its answer")
        XCTAssertEqual(theirsWoke, 0, "another root is not woken")
        XCTAssertEqual(TranscriptMedia.epoch(forRoot: other), otherBefore)
        XCTAssertGreaterThan(TranscriptMedia.epoch(forRoot: root.path), 0)
    }

    // MARK: Quick Look menu on the main thread

    func testBuildingTheMenuTouchesNoDiskAndAnEscapingSymlinkStillShowsNothing() throws {
        let inside = root.appendingPathComponent("shot.png")
        try Data([1]).write(to: inside)
        let secret = base.appendingPathComponent("outside/secret.png")
        try Data([1]).write(to: secret)
        let link = root.appendingPathComponent("link.png")
        try FileManager.default.createSymbolicLink(at: link, withDestinationURL: secret)
        final class Touches: @unchecked Sendable { var main = 0 }
        let touches = Touches()
        TranscriptQuickLook.fileSystemProbe = { _ in if Thread.isMainThread { touches.main += 1 } }
        defer { TranscriptQuickLook.fileSystemProbe = nil }
        var shown: [URL] = []
        var told: [String] = []
        TranscriptQuickLook.present = { shown.append($0) }
        TranscriptQuickLook.refusal = { told.append($0) }
        defer { TranscriptQuickLook.refusal = nil }

        for file in [inside, link] {
            let (view, window, point) = try mountPicture(file)
            view.linkOpenRoute = LinkOpen.Route(openFile: { _, _ in }, projectRoots: { [self.root.path] })
            let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: point, modifierFlags: [],
                timestamp: 0, windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
            let menu = try XCTUnwrap(view.menu(for: event))
            XCTAssertEqual(touches.main, 0, "the menu is built from text alone")
            if let item = menu.items.first(where: { $0.title == "Quick Look" }), let target = item.target, let action = item.action {
                _ = target.perform(action, with: item)
            }
            RunLoop.current.run(until: Date().addingTimeInterval(0.5))
        }
        XCTAssertEqual(shown.map(\.lastPathComponent), ["shot.png"], "the symlink that escapes is refused at the action")
        XCTAssertEqual(told, [TranscriptQuickLook.refusalMessage], "and the owner is told why, once; the good file says nothing")
    }
}

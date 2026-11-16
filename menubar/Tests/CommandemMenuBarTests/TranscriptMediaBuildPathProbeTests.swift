import AppKit
import XCTest
@testable import CommandemMenuBar

/// The document build touches no file. A probe sits on every file-system
/// access TranscriptMedia makes (the confinement stat, the header read) and
/// records which thread made it.
@MainActor
final class TranscriptMediaBuildPathProbeTests: XCTestCase {
    private var fixture: URL!
    private var root: URL!
    private let touched = TouchLog()

    private final class TouchLog: @unchecked Sendable {
        private let lock = NSLock()
        private var all: [(path: String, main: Bool)] = []
        func note(_ path: String) { lock.lock(); all.append((path, Thread.isMainThread)); lock.unlock() }
        var entries: [(path: String, main: Bool)] { lock.lock(); defer { lock.unlock() }; return all }
        func reset() { lock.lock(); all = []; lock.unlock() }
    }

    override func setUpWithError() throws {
        TranscriptMedia.resetForTesting()
        fixture = try MediaFixture.project()
        root = fixture.appendingPathComponent("proj")
        try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        let log = touched
        TranscriptMedia.fileSystemProbe = { log.note($0) }
    }

    override func tearDownWithError() throws {
        TranscriptMedia.fileSystemProbe = nil
        try? FileManager.default.removeItem(at: fixture)
        TranscriptMedia.resetForTesting()
    }

    func testProbeSeesAFileTouchOnTheCallingThread() throws {
        // Control: the probe can fire. The blocking resolver, called from
        // this (main) thread, is exactly what a build must never do.
        _ = TranscriptMedia.resolve("docs/shot.png", root: root.path)
        XCTAssertTrue(touched.entries.contains { $0.main }, "control: a main-thread file touch is recorded")
    }

    func testBuildShowsAReservedBoxAndTouchesNoFile() throws {
        let style = MediaFixture.style(root: root)
        let markdown = "Picture:\n\n![Shot](docs/shot.png)\n\nClip: \n\n[walk](docs/walk.mp4)\n\n![Remote](https://example.invalid/a.png)\n"
        let first = MediaFixture.firstBuild(markdown, style: style)
        XCTAssertTrue(touched.entries.filter { $0.main }.isEmpty, "the build touched the file system: \(touched.entries)")
        XCTAssertTrue(MediaFixture.media(first).isEmpty, "no file is known yet, so no picture attachment")
        let boxes = MediaFixture.attachments(first).compactMap { $0.attachment as? TranscriptMedia.PendingAttachment }
        XCTAssertEqual(boxes.count, 2, "one reserved box for the image and one for the video link")
        XCTAssertEqual(boxes.first?.bounds.size, TranscriptMedia.reservedBox)
        XCTAssertTrue(first.string.contains("Remote"), "a remote image is a link at once")

        // The checks run in the background, never on the main thread.
        let deadline = Date().addingTimeInterval(10)
        while TranscriptMedia.pendingResolutionCount > 0, Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        XCTAssertFalse(touched.entries.isEmpty, "control: the confinement stat did run")
        XCTAssertTrue(touched.entries.allSatisfy { !$0.main }, "every file touch was off the main thread: \(touched.entries)")

        // The next build (what the epoch triggers) swaps in the picture.
        touched.reset()
        let second = MediaFixture.firstBuild(markdown, style: style)
        XCTAssertEqual(MediaFixture.media(second).count, 1)
        XCTAssertTrue(touched.entries.filter { $0.main }.isEmpty, "the rebuild is also free of file touches: \(touched.entries)")
    }

    func testARefusedPathSwapsToTheTextForm() throws {
        let style = MediaFixture.style(root: root)
        let markdown = "![Secret](../outside/secret.png)\n"
        let first = MediaFixture.firstBuild(markdown, style: style)
        XCTAssertEqual(MediaFixture.attachments(first).compactMap { $0.attachment as? TranscriptMedia.PendingAttachment }.count, 1)
        let deadline = Date().addingTimeInterval(10)
        while TranscriptMedia.pendingResolutionCount > 0, Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        let second = MediaFixture.firstBuild(markdown, style: style)
        XCTAssertTrue(MediaFixture.attachments(second).isEmpty)
        XCTAssertTrue(second.string.contains("[image: Secret]"))
    }

    func testToolImageBuildDoesNotReadTheHeader() throws {
        let file = root.appendingPathComponent("docs/tool.png")
        try MediaFixture.png(file)
        let reference = ChatImageReference(id: "t1", path: file.path, mediaType: "image/png", sizeBytes: 100)
        let out = NSMutableAttributedString()
        TranscriptImage.append([reference], to: out, style: MediaFixture.style(root: root))
        XCTAssertTrue(touched.entries.isEmpty, "tool image build touched the file system: \(touched.entries)")
        _ = out
        XCTAssertEqual(MediaFixture.media(out).count, 1)
    }
}

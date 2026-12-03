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
        private var all: [(path: String, main: Bool, thread: String)] = []
        func note(_ path: String) { lock.lock(); all.append((path, Thread.isMainThread, Thread.current.name ?? "")); lock.unlock() }
        var entries: [(path: String, main: Bool, thread: String)] { lock.lock(); defer { lock.unlock() }; return all }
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

    private func waitForAnswers() {
        let deadline = Date().addingTimeInterval(10)
        while TranscriptMedia.pendingResolutionCount > 0, Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        RunLoop.current.run(until: Date().addingTimeInterval(0.3)) // past the coalescing window
    }

    /// Twelve references answered in a burst are one epoch change, so a chat
    /// with many pictures rebuilds once.
    func testABurstOfAnswersIsOneEpochChange() throws {
        var markdown = ""
        for i in 0..<12 {
            try MediaFixture.png(root.appendingPathComponent("docs/b\(i).png"))
            markdown += "![b\(i)](docs/b\(i).png)\n\n"
        }
        var publishes = 0
        let sink = TranscriptMedia.Epoch.shared.$value.dropFirst().sink { _ in publishes += 1 }
        defer { sink.cancel() }
        let before = TranscriptMedia.epoch
        for i in 0..<12 { _ = TranscriptMedia.resolveForBuild("docs/b\(i).png", root: root.path) }
        waitForAnswers()
        XCTAssertEqual(TranscriptMedia.resolutionsInBackground >= 12, true, "control: all twelve were answered")
        XCTAssertEqual(publishes, 1, "twelve answers in one burst: exactly one rebuild trigger")
        XCTAssertEqual(TranscriptMedia.epoch, before + 1)
    }

    /// Only a message that holds a media reference depends on the epoch.
    func testAnUnrelatedRowKeepsItsKeyAcrossAMediaAnswer() throws {
        let plain = CommandemChat.ChatMessage(role: "assistant", text: "Nothing to see here.")
        let media = CommandemChat.ChatMessage(role: "assistant", text: "![Shot](docs/shot.png)")
        XCTAssertFalse(TranscriptMedia.epochMatters([plain], root: root.path))
        XCTAssertTrue(TranscriptMedia.epochMatters([plain, media], root: root.path))
        XCTAssertFalse(TranscriptMedia.epochMatters([media], root: nil))
        func style(_ epoch: Int, matters: Bool) -> TranscriptDoc.Style {
            var s = MediaFixture.style(root: root)
            s.mediaEpoch = matters ? epoch : 0
            return s
        }
        // A plain row's style, and so its tail-row key, is the same at every epoch.
        XCTAssertEqual(style(1, matters: TranscriptMedia.epochMatters([plain], root: root.path)),
                       style(9, matters: TranscriptMedia.epochMatters([plain], root: root.path)))
        // A media row's style changes with the epoch.
        XCTAssertNotEqual(style(1, matters: true), style(9, matters: true))
        // The settled document reuses the cached fragment of a plain message:
        // its cache key does not read the epoch at all.
        XCTAssertEqual(TranscriptDoc.fragmentKey(plain, style: style(1, matters: true)),
                       TranscriptDoc.fragmentKey(plain, style: style(9, matters: true)))
        let keyA = TranscriptFragmentHost.key([plain], style: style(1, matters: false), expanded: [], expandedRuns: [])
        let keyB = TranscriptFragmentHost.key([plain], style: style(9, matters: false), expanded: [], expandedRuns: [])
        XCTAssertEqual(keyA, keyB)
        let mediaA = TranscriptFragmentHost.key([media], style: style(1, matters: true), expanded: [], expandedRuns: [])
        let mediaB = TranscriptFragmentHost.key([media], style: style(9, matters: true), expanded: [], expandedRuns: [])
        XCTAssertNotEqual(mediaA, mediaB, "control: a media row does re-key")
    }

    /// Once a path's size is known, a rebuild resolves nothing and reserves
    /// the true box at once.
    func testASecondBuildDoesNoResolutionAndHasTheFinalLayout() throws {
        try MediaFixture.png(root.appendingPathComponent("docs/wide.png"), width: 400, height: 300)
        let style = MediaFixture.style(root: root)
        let markdown = "![Wide](docs/wide.png)\n"
        _ = MediaFixture.firstBuild(markdown, style: style)
        waitForAnswers()
        let backgroundBefore = TranscriptMedia.resolutionsInBackground
        let callerBefore = TranscriptMedia.resolutionsOnCaller
        touched.reset()
        let second = MediaFixture.firstBuild(markdown, style: style)
        let attachment = try XCTUnwrap(MediaFixture.media(second).first, "the second build has the real attachment at once")
        XCTAssertEqual(attachment.bounds.size, NSSize(width: 267, height: 200), "the picture's true box, not the 16:9 reservation")
        XCTAssertTrue(MediaFixture.attachments(second).allSatisfy { !($0.attachment is TranscriptMedia.PendingAttachment) })
        XCTAssertEqual(TranscriptMedia.resolutionsInBackground, backgroundBefore)
        XCTAssertEqual(TranscriptMedia.resolutionsOnCaller, callerBefore)
        XCTAssertEqual(TranscriptMedia.pendingResolutionCount, 0)
        // The build itself touches no file. It does start the display load of
        // the now-known picture (`TranscriptMedia.request`), which stats the
        // file on the load thread and may land before this line under load:
        // that is the picture being shown, not a resolution. Anything else
        // (the main thread, the resolution queue, a header read) is a touch
        // the build must not make.
        let loadThread = "commandem.transcript-media.load"
        XCTAssertTrue(touched.entries.allSatisfy { !$0.main && $0.thread == loadThread },
                      "only the picture's display load may touch the file: \(touched.entries); \(FlakeDiagnostics.load())")
    }

    /// Control for the load-thread allowance above: a resolution touch is
    /// recorded off the main thread but NOT on the load thread, so the
    /// second-build assertion would flag it.
    func testAResolutionTouchIsNotOnTheLoadThread() throws {
        _ = TranscriptMedia.resolveForBuild("docs/shot.png", root: root.path)
        waitForAnswers()
        XCTAssertFalse(touched.entries.isEmpty, "control: the resolution touched the file")
        XCTAssertTrue(touched.entries.allSatisfy { $0.thread != "commandem.transcript-media.load" },
                      "resolution never runs on the load thread: \(touched.entries)")
    }

    func testTheRememberedSizesDropOnlyTheLeastRecentlyUsed() {
        let lru = TranscriptMedia.BoundedLRU<Int, Int>(limit: 20)
        for i in 0..<20 { lru[i] = i }
        _ = lru[0] // 0 is recent now
        lru[100] = 100 // over the limit: the oldest tenth goes
        XCTAssertNotNil(lru[0], "a recently used entry survives")
        XCTAssertNil(lru[1], "the least recently used entry is dropped")
        XCTAssertNotNil(lru[100])
        XCTAssertGreaterThan(lru.count, 15, "never everything")
    }
}

import AppKit
import XCTest
@testable import CommandemMenuBar

/// The shared thumbnail cache (tool images, Markdown images, posters): least
/// recently used within a byte budget, and no churn when a transcript holds
/// more pictures than the budget.
final class TranscriptMediaCacheTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }

    override func setUpWithError() throws {
        base = try MediaFixture.project()
        TranscriptMedia.resetForTesting()
        TranscriptImage.resetCacheForTesting()
        TranscriptMedia.holdsLoadsForTesting = false
        try MediaFixtureProcessHandshake.requireIfRequested()
    }

    override func tearDown() {
        TranscriptMedia.holdsLoadsForTesting = false
        TranscriptImage.resetCacheForTesting()
        try? FileManager.default.removeItem(at: base)
    }

    private func finished(_ name: String) -> XCTestExpectation {
        expectation(forNotification: TranscriptMedia.didFinishLoad, object: nil) { note in
            ((note.object as? NSString).map { $0 as String } ?? "").hasSuffix("/" + name)
        }
    }

    /// Rebuild the way a mounted transcript does: the new document exists
    /// before the old one is released.
    private func rebuilds(_ messages: [CommandemChat.ChatMessage], style: TranscriptDoc.Style,
                          keeping first: NSAttributedString, times: Int = 3) -> [NSAttributedString] {
        var mounted = first
        var built: [NSAttributedString] = []
        for _ in 0..<times {
            let next = TranscriptDoc.build(messages, style: style, newMarker: nil)
            built.append(next)
            mounted = next
        }
        withExtendedLifetime(mounted) {}
        return [built[built.count - 1]]
    }

    /// Measure the actual decoded image costs through the same lookup used by
    /// a rebuild, not the display-box area or an assumed decoder dimension.
    /// Only Ints escape each lookup; this helper adds no image retention.
    private func assertMountedImagesExceedTheStrongBudget(_ document: NSAttributedString,
                                                         count: Int, file: StaticString = #filePath,
                                                         line: UInt = #line) {
        let costs = MediaFixture.media(document).compactMap { attachment in
            TranscriptImage.cached(attachment.key).map { TranscriptImage.cost($0) }
        }
        print("MEDIA_CACHE_FIXTURE discovered=\(costs.count) expected=\(count) decoded_cost_bytes=\(costs.reduce(0, +)) strong_bytes=\(TranscriptImage.cachedBytes) budget_bytes=\(TranscriptImage.cacheByteBudget)")
        XCTAssertEqual(costs.count, count, "all actually mounted decoded pictures remain discoverable", file: file, line: line)
        if costs.count == count {
            XCTAssertGreaterThan(costs.reduce(0, +), TranscriptImage.cacheByteBudget,
                                 "INSTRUMENT_INVALID: the actual thumbnails must exceed the strong budget", file: file, line: line)
        }
        XCTAssertLessThanOrEqual(TranscriptImage.cachedBytes, TranscriptImage.cacheByteBudget, file: file, line: line)
    }

    func testFortyMarkdownPicturesDoNotThrashOnRebuild() throws {
        var messages: [CommandemChat.ChatMessage] = []
        var waits: [XCTestExpectation] = []
        for m in 0..<10 {
            var lines: [String] = []
            for i in 0..<4 {
                let name = "p\(m)-\(i).png"
                try MediaFixture.png(root.appendingPathComponent("docs/\(name)"), width: 640, height: 480)
                lines.append("![picture \(m) \(i)](docs/\(name))")
                waits.append(finished(name))
            }
            messages.append(CommandemChat.ChatMessage(role: "assistant", text: lines.joined(separator: "\n\n")))
        }
        let style = MediaFixture.style(root: root)
        let first = TranscriptDoc.build(messages, style: style, newMarker: nil)
        XCTAssertEqual(MediaFixture.media(first).count, 40)
        wait(for: waits, timeout: 60)
        XCTAssertTrue(MediaFixture.media(first).allSatisfy(\.settled))
        // Runtime fixture witness: actual thumbnail costs exceed the budget;
        // continued discoverability therefore cannot be only strong-cache hits.
        assertMountedImagesExceedTheStrongBudget(first, count: 40)

        let started = TranscriptMedia.loadsStarted, decodes = TranscriptImage.decodes
        let last = try XCTUnwrap(rebuilds(messages, style: style, keeping: first).last)
        XCTAssertEqual(MediaFixture.media(last).filter(\.settled).count, 40, "every picture on screen is reused, none is a placeholder")
        XCTAssertEqual(TranscriptMedia.loadsStarted, started, "a rebuild requests nothing again")
        XCTAssertEqual(TranscriptImage.decodes, decodes, "a rebuild decodes nothing again")
    }

    func testFortyToolImagesAreNeverDecodedOnTheBuildAndDoNotThrash() throws {
        var messages: [CommandemChat.ChatMessage] = []
        var names: [String] = []
        for m in 0..<10 {
            var tool = CommandemChat.ChatMessage(role: "tool", text: "")
            tool.toolName = "Read"
            tool.toolResult = "[image]"
            tool.toolImages = try (0..<4).map { i in
                let name = "t\(m)-\(i).png"
                names.append(name)
                let file = try MediaFixture.png(base.appendingPathComponent(name), width: 640, height: 480)
                let bytes = try file.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
                return ChatImageReference(id: name, path: file.path, mediaType: "image/png", sizeBytes: bytes)
            }
            messages.append(tool)
        }
        let style = MediaFixture.style(root: nil)

        // The build reserves each box and decodes nothing.
        TranscriptMedia.holdsLoadsForTesting = true
        let before = TranscriptImage.decodes
        let held = TranscriptDoc.build(messages, style: style, newMarker: nil)
        XCTAssertEqual(MediaFixture.media(held).count, 40)
        XCTAssertEqual(TranscriptImage.decodes, before, "a tool image is not decoded on the document build")
        // Preserve the failure, then stop before waiting for background-load
        // notifications that a synchronous decode mutation will never emit.
        guard TranscriptImage.decodes == before else { return }
        XCTAssertTrue(MediaFixture.media(held).allSatisfy { !$0.settled && $0.bounds.size == NSSize(width: 267, height: 200) },
                      "each placeholder already has the picture's own box (640x480 in 320x200)")
        let height = MediaFixture.height(held)

        let waits = names.map(finished)
        TranscriptMedia.holdsLoadsForTesting = false
        wait(for: waits, timeout: 60)
        XCTAssertTrue(MediaFixture.media(held).allSatisfy(\.settled), "the pictures are installed into the same attachments")
        XCTAssertEqual(MediaFixture.height(held), height, "nothing moves when they arrive")
        XCTAssertEqual(TranscriptImage.decodes, before + 40, "control: the counter sees the background decodes")
        assertMountedImagesExceedTheStrongBudget(held, count: 40)

        let started = TranscriptMedia.loadsStarted
        let last = try XCTUnwrap(rebuilds(messages, style: style, keeping: held).last)
        XCTAssertEqual(MediaFixture.media(last).filter(\.settled).count, 40)
        XCTAssertEqual(TranscriptImage.decodes, before + 40, "a rebuild decodes nothing again")
        XCTAssertEqual(TranscriptMedia.loadsStarted, started)
    }

    func testCacheEvictsTheLeastRecentlyUsedWithinItsByteBudget() {
        func key(_ i: Int) -> TranscriptImage.Key { .init(path: "/lru/\(i).png", size: i) }
        // 1 MiB each (512 x 512 RGBA8); nothing else retains them, so an
        // evicted entry is really gone.
        for i in 0..<16 { TranscriptImage.store(NSImage(size: NSSize(width: 512, height: 512)), for: key(i)) }
        XCTAssertEqual(TranscriptImage.cachedBytes, TranscriptImage.cacheByteBudget)
        XCTAssertNotNil(TranscriptImage.cached(key(0)), "sixteen worst-case thumbnails fit; reading the oldest makes it the newest")
        TranscriptImage.store(NSImage(size: NSSize(width: 512, height: 512)), for: key(16))
        XCTAssertNotNil(TranscriptImage.cached(key(0)), "the entry just used survives (first-in-first-out would drop it)")
        XCTAssertNil(TranscriptImage.cached(key(1)), "the least recently used entry is the one evicted")
        XCTAssertLessThanOrEqual(TranscriptImage.cachedBytes, TranscriptImage.cacheByteBudget)
        // Smaller thumbnails: more of them fit the same budget.
        TranscriptImage.resetCacheForTesting()
        for i in 0..<40 { TranscriptImage.store(NSImage(size: NSSize(width: 320, height: 200)), for: key(i)) }
        XCTAssertNotNil(TranscriptImage.cached(key(0)), "forty ordinary thumbnails fit where sixteen entries was the old limit")
    }
}

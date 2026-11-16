import AppKit
import XCTest
@testable import CommandemMenuBar

/// Loading limits for transcript media: a time limit per file with separate
/// lanes for images and videos, and a byte and pixel cap before any decode.
/// The decoders are replaced through `TranscriptMedia.loader`; every file is
/// generated in a temp directory.
final class TranscriptMediaLimitsTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }
    private var priorLoader: TranscriptMedia.Loader!
    private var priorLimit: TimeInterval = 0

    /// Lets a stub loader ignore cancellation until the test is over.
    private final class Hold: @unchecked Sendable {
        private let lock = NSLock()
        private var open = false
        var released: Bool { lock.lock(); defer { lock.unlock() }; return open }
        func release() { lock.lock(); open = true; lock.unlock() }
    }

    private final class Counter: @unchecked Sendable {
        private let lock = NSLock()
        private var urls: [URL] = []
        func note(_ url: URL) { lock.lock(); urls.append(url); lock.unlock() }
        var seen: [URL] { lock.lock(); defer { lock.unlock() }; return urls }
    }

    override func setUpWithError() throws {
        base = try MediaFixture.project()
        try FileManager.default.createDirectory(at: root.appendingPathComponent("recordings"), withIntermediateDirectories: true)
        TranscriptMedia.resetForTesting()
        priorLoader = TranscriptMedia.loader
        priorLimit = TranscriptMedia.loadTimeLimit
    }

    override func tearDown() {
        TranscriptMedia.loader = priorLoader
        TranscriptMedia.loadTimeLimit = priorLimit
        TranscriptMedia.holdsLoadsForTesting = false
        try? FileManager.default.removeItem(at: base)
    }

    private func finished(_ file: URL) -> XCTestExpectation {
        let path = MediaFixture.real(file)
        return expectation(forNotification: TranscriptMedia.didFinishLoad, object: nil) { note in
            (note.object as? NSString).map { $0 as String } == path
        }
    }

    private func key(_ src: String) throws -> TranscriptImage.Key {
        guard case .local(let file) = TranscriptMedia.resolve(src, root: root.path) else {
            XCTFail("\(src) did not resolve"); throw CocoaError(.fileNoSuchFile)
        }
        return file.key
    }

    func testAFileThatNeverFinishesTimesOutIsLabelledAndStallsNothingElse() throws {
        let hang = root.appendingPathComponent("recordings/hang.mp4")
        let later = root.appendingPathComponent("recordings/later.mp4")
        try Data("stub".utf8).write(to: hang)
        try Data("stub".utf8).write(to: later)
        let shot = try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        let hold = Hold()
        defer { hold.release() }
        var loader = TranscriptMedia.Loader.live
        loader.video = { url in
            if url.lastPathComponent == "hang.mp4" {
                // Never finishes, and ignores cancellation: the worst case.
                while !hold.released { try? await Task.sleep(nanoseconds: 20_000_000) }
                return .failed(.undecodable)
            }
            return .loaded(TranscriptMedia.Loaded(picture: NSImage(size: NSSize(width: 160, height: 90)), duration: 2))
        }
        TranscriptMedia.loader = loader
        TranscriptMedia.loadTimeLimit = 3

        let markdown = "[hang.mp4](recordings/hang.mp4)\n\n![Shot](docs/shot.png)\n\n[later.mp4](recordings/later.mp4)\n"
        let style = MediaFixture.style(root: root)
        let imageDone = finished(shot), hangDone = finished(hang), laterDone = finished(later)
        let began = Date()
        let doc = MediaFixture.document(markdown, style: style)
        XCTAssertEqual(MediaFixture.media(doc).count, 3)

        // The image is on its own lane: it arrives while the video still hangs.
        wait(for: [imageDone], timeout: 2)
        XCTAssertNil(TranscriptMedia.knownFacts(try key("recordings/hang.mp4")), "control: the video is still loading")
        XCTAssertNotNil(TranscriptImage.cached(try key("docs/shot.png")))

        // The hung video is given up at the limit, and the next video then loads.
        wait(for: [hangDone, laterDone], timeout: 12, enforceOrder: true)
        XCTAssertGreaterThan(Date().timeIntervalSince(began), 2.5, "control: the hang really lasted until the limit")
        XCTAssertEqual(TranscriptMedia.knownFacts(try key("recordings/hang.mp4"))?.failure, .timedOut)
        XCTAssertEqual(TranscriptMedia.knownFacts(try key("recordings/later.mp4"))?.failure, nil)
        let hung = try XCTUnwrap(MediaFixture.media(doc).first { $0.url.lastPathComponent == "hang.mp4" })
        XCTAssertTrue(hung.settled, "the waiting box is told, so it stops looking like it is loading")

        // The next build says why there is no poster, on the file link.
        let again = MediaFixture.document(markdown, style: style)
        XCTAssertEqual(MediaFixture.media(again).map { $0.url.lastPathComponent }.sorted(), ["later.mp4", "shot.png"])
        XCTAssertTrue(again.string.contains("hang.mp4") && again.string.contains("Preview timed out"), again.string)
        XCTAssertFalse(again.string.contains("—"))
    }

    private func crc32(_ bytes: [UInt8]) -> UInt32 {
        var c: UInt32 = 0xFFFF_FFFF
        for byte in bytes {
            c ^= UInt32(byte)
            for _ in 0..<8 { c = (c & 1) != 0 ? (c >> 1) ^ 0xEDB8_8320 : c >> 1 }
        }
        return ~c
    }

    /// A PNG that is only a header: it CLAIMS `width` x `height` and holds no pixels.
    private func headerOnlyPNG(_ url: URL, width: UInt32, height: UInt32) throws {
        func be(_ v: UInt32) -> [UInt8] { [UInt8(v >> 24), UInt8((v >> 16) & 0xFF), UInt8((v >> 8) & 0xFF), UInt8(v & 0xFF)] }
        func chunk(_ type: String, _ data: [UInt8]) -> [UInt8] {
            let body = Array(type.utf8) + data
            return be(UInt32(data.count)) + body + be(crc32(body))
        }
        var bytes: [UInt8] = [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]
        bytes += chunk("IHDR", be(width) + be(height) + [8, 2, 0, 0, 0])
        bytes += chunk("IDAT", [0x78, 0x9C, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01])
        bytes += chunk("IEND", [])
        try Data(bytes).write(to: url)
    }

    func testOversizedImagesAreRefusedBeforeAnyDecode() throws {
        let normal = try MediaFixture.png(root.appendingPathComponent("docs/normal.png"))
        // 30000 x 30000 in the header: 900 megapixels.
        let huge = root.appendingPathComponent("docs/huge.png")
        try headerOnlyPNG(huge, width: 30000, height: 30000)
        XCTAssertEqual(TranscriptImage.pixelSize(of: huge), NSSize(width: 30000, height: 30000),
                       "control: the header is readable, so the cap is what refuses it")
        // Over the byte cap (a sparse file: no disk is used).
        let heavy = try MediaFixture.png(root.appendingPathComponent("docs/heavy.png"))
        let handle = try FileHandle(forWritingTo: heavy)
        try handle.truncate(atOffset: UInt64(TranscriptMedia.maximumImageBytes) + 1024)
        try handle.close()

        let decoded = Counter()
        var loader = TranscriptMedia.Loader.live
        loader.image = { url in decoded.note(url); return await TranscriptMedia.Loader.live.image(url) }
        TranscriptMedia.loader = loader

        let markdown = "![Normal](docs/normal.png)\n\n![Huge](docs/huge.png)\n\n![Heavy](docs/heavy.png)\n"
        let style = MediaFixture.style(root: root)
        let all = [finished(normal), finished(huge), finished(heavy)]
        let doc = MediaFixture.document(markdown, style: style)
        XCTAssertEqual(MediaFixture.media(doc).count, 3)
        wait(for: all, timeout: 20)

        XCTAssertEqual(decoded.seen.map(\.lastPathComponent), ["normal.png"],
                       "control: the counter sees a decode; neither oversized file reached the decoder")
        XCTAssertEqual(TranscriptMedia.knownFacts(try key("docs/huge.png"))?.failure, .tooLarge)
        XCTAssertEqual(TranscriptMedia.knownFacts(try key("docs/heavy.png"))?.failure, .tooLarge)
        XCTAssertNil(TranscriptMedia.knownFacts(try key("docs/normal.png"))?.failure)

        let again = MediaFixture.document(markdown, style: style)
        XCTAssertEqual(MediaFixture.media(again).map { $0.url.lastPathComponent }, ["normal.png"])
        XCTAssertEqual(again.string.components(separatedBy: "Too large to preview").count - 1, 2, again.string)
        let name = (again.string as NSString).range(of: "huge.png")
        XCTAssertEqual((again.attribute(.link, at: name.location, effectiveRange: nil) as? URL)?.lastPathComponent, "huge.png",
                       "the fallback is a labelled file link")
    }
}

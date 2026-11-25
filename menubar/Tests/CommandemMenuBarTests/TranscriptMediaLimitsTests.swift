import AppKit
import ImageIO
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
        try MediaFixtureProcessHandshake.requireIfRequested()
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

    @MainActor
    func testDeletedToolImageSettlesAsACompactTextLine() throws {
        let file = try MediaFixture.png(root.appendingPathComponent("temporary-preview.png"))
        let bytes = try Data(contentsOf: file).count
        let reference = ChatImageReference(id: "fixture", path: file.path, mediaType: "image/png", sizeBytes: bytes)
        try FileManager.default.removeItem(at: file)
        let loaded = expectation(forNotification: TranscriptMedia.didFinishLoad, object: nil) { note in
            (note.object as? NSString).map { $0 as String } == file.path
        }
        let frame = TranscriptImage.Frame(style: nil)
        _ = TranscriptMedia.toolPicture(reference, look: frame)
        wait(for: [loaded], timeout: 3)
        // No name was read for this one (a bare reference): the line carries
        // the size, and never the transient file's own name.
        let compact = TranscriptMedia.toolPicture(reference, look: frame)
        XCTAssertEqual(compact.string, "Image no longer available (" + TranscriptMedia.humanSize(bytes) + ")\n")
        let named = TranscriptMedia.toolPicture(reference, look: frame, name: "screen-s.png")
        XCTAssertEqual(named.string, "Image no longer available: screen-s.png (" + TranscriptMedia.humanSize(bytes) + ")\n")
        XCTAssertNil(compact.attribute(.attachment, at: 0, effectiveRange: nil))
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

    /// Valid PNG, not a forged header. One-bit grayscale is only 7.5 MB of
    /// source pixels at 10000 x 6000, and PNG compression keeps the file small.
    /// ImageIO itself writes the complete stream; no malformed IDAT is used.
    private func validHighPixelPNG(_ url: URL) throws {
        let width = 10_000, height = 6_000
        let bytesPerRow = (width + 7) / 8
        let bits = Data(count: bytesPerRow * height)
        let provider = try XCTUnwrap(CGDataProvider(data: bits as CFData))
        let image = try XCTUnwrap(CGImage(width: width, height: height,
            bitsPerComponent: 1, bitsPerPixel: 1, bytesPerRow: bytesPerRow,
            space: CGColorSpaceCreateDeviceGray(), bitmapInfo: CGBitmapInfo(rawValue: 0),
            provider: provider, decode: nil, shouldInterpolate: false, intent: .defaultIntent))
        let destination = try XCTUnwrap(CGImageDestinationCreateWithURL(
            url as CFURL, "public.png" as CFString, 1, nil))
        CGImageDestinationAddImage(destination, image, nil)
        guard CGImageDestinationFinalize(destination) else {
            XCTFail("valid high-pixel PNG fixture encoding failed")
            throw CocoaError(.fileWriteUnknown)
        }
        let source = try XCTUnwrap(CGImageSourceCreateWithURL(url as CFURL,
            [kCGImageSourceShouldCache: false] as CFDictionary))
        XCTAssertEqual(CGImageSourceGetCount(source), 1)
        let actual = try XCTUnwrap(TranscriptImage.pixelSize(of: url), "actual ImageIO header must be readable before testing a cap")
        XCTAssertEqual(actual, NSSize(width: width, height: height))
        XCTAssertGreaterThan(actual.width * actual.height, CGFloat(TranscriptMedia.maximumPixels))
        let bytes = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize
        XCTAssertLessThan(try XCTUnwrap(bytes), TranscriptMedia.maximumImageBytes,
                          "this fixture tests pixels, independently of the byte cap")
    }

    func testOversizedImagesAreRefusedBeforeAnyDecode() throws {
        let normal = try MediaFixture.png(root.appendingPathComponent("docs/normal.png"))
        // A complete valid 60-megapixel PNG, with only 7.5 MB of raw bits.
        let huge = root.appendingPathComponent("docs/huge.png")
        try validHighPixelPNG(huge)
        XCTAssertEqual(TranscriptImage.pixelSize(of: huge), NSSize(width: 10000, height: 6000),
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


    /// A PNG that is only a signature and an IHDR chunk declaring 60000 x
    /// 60000. ImageIO reports no size for it, so the declared header is what
    /// must refuse it, and a header-less non-image must not be decoded either.
    func testHeaderOnlyPNGIsRefusedByDeclaredSizeBeforeDecode() throws {
        func word(_ v: UInt32) -> [UInt8] { [UInt8(v >> 24), UInt8((v >> 16) & 255), UInt8((v >> 8) & 255), UInt8(v & 255)] }
        let ihdr: [UInt8] = [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A] + word(13) + Array("IHDR".utf8)
            + word(60_000) + word(60_000) + [8, 6, 0, 0, 0] + word(0)
        let forged = root.appendingPathComponent("docs/forged.png")
        try Data(ihdr).write(to: forged)
        let junk = root.appendingPathComponent("docs/junk.png")
        try Data("not a picture at all".utf8).write(to: junk)
        XCTAssertNil(TranscriptImage.pixelSize(of: forged), "control: ImageIO alone sees no size, so the header read is what refuses")
        XCTAssertEqual(TranscriptImage.declaredPixelSize(of: forged), NSSize(width: 60_000, height: 60_000))
        XCTAssertNil(TranscriptImage.declaredPixelSize(of: junk))

        let decoded = Counter()
        var loader = TranscriptMedia.Loader.live
        loader.image = { url in decoded.note(url); return await TranscriptMedia.Loader.live.image(url) }
        TranscriptMedia.loader = loader
        let outcomeForged = try XCTUnwrap(boundedOutcome("docs/forged.png"))
        let outcomeJunk = try XCTUnwrap(boundedOutcome("docs/junk.png"))
        guard case .failed(let a) = outcomeForged, case .failed(let b) = outcomeJunk else {
            return XCTFail("both files must be refused: \(outcomeForged) \(outcomeJunk)")
        }
        XCTAssertEqual(a, .tooLarge)
        XCTAssertEqual(b, .undecodable)
        XCTAssertTrue(decoded.seen.isEmpty, "neither file reached the decoder: \(decoded.seen)")
    }

    private func boundedOutcome(_ src: String) throws -> TranscriptMedia.Outcome? {
        let file = try localFile(src)
        let done = expectation(description: "bounded \(src)")
        var result: TranscriptMedia.Outcome?
        Task { result = await TranscriptMedia.boundedLoad(file); done.fulfill() }
        wait(for: [done], timeout: 20)
        return result
    }

    private func localFile(_ src: String) throws -> TranscriptMedia.LocalFile {
        guard case .local(let file) = TranscriptMedia.resolve(src, root: root.path) else {
            XCTFail("bounded control file did not resolve: \(src)")
            throw CocoaError(.fileNoSuchFile)
        }
        return file
    }

    /// The harmful cap-removal controls use bounded fake decoders. The actual
    /// large PNG's header remains real, but no harmful arm decodes 60M pixels.
    func testPixelAndByteCapsRefuseBeforeBoundedFakeDecode() async throws {
        let normal = try MediaFixture.png(root.appendingPathComponent("docs/bounded-normal.png"), width: 8, height: 8)
        let huge = root.appendingPathComponent("docs/bounded-huge.png")
        try validHighPixelPNG(huge)
        let heavy = try MediaFixture.png(root.appendingPathComponent("docs/bounded-heavy.png"), width: 8, height: 8)
        let handle = try FileHandle(forWritingTo: heavy)
        try handle.truncate(atOffset: UInt64(TranscriptMedia.maximumImageBytes) + 1024)
        try handle.close()
        let decoded = Counter()
        var loader = TranscriptMedia.Loader.live
        loader.image = { url in
            decoded.note(url)
            return .loaded(TranscriptMedia.Loaded(picture: NSImage(size: NSSize(width: 8, height: 8))))
        }
        TranscriptMedia.loader = loader
        TranscriptMedia.loadTimeLimit = 1
        for (url, oversized) in [(normal, false), (huge, true), (heavy, true)] {
            let result = await TranscriptMedia.boundedLoad(try localFile("docs/" + url.lastPathComponent))
            switch result {
            case .loaded:
                XCTAssertFalse(oversized, "oversized fixture reached the fake decoder: \(url.lastPathComponent)")
            case .failed(let reason):
                XCTAssertTrue(oversized, "healthy normal control was refused: \(reason)")
                XCTAssertEqual(reason, .tooLarge)
            }
        }
        XCTAssertEqual(decoded.seen.map(\.lastPathComponent), ["bounded-normal.png"],
                       "the real pixel/byte preflight must refuse before even a bounded fake decoder")
    }

    /// A cancellation-ignoring decoder with its OWN independent five-second
    /// bound. It suspends rather than spinning a cancelled Task.sleep loop.
    private final class PendingDecoders: @unchecked Sendable {
        private let lock = NSLock()
        private var open = false
        private var pending: [CheckedContinuation<Void, Never>] = []
        private var enteredCount = 0
        private var returnedCount = 0
        private var safetyReleased = false
        init() {
            DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 5) { [weak self] in
                self?.release(safety: true)
            }
        }
        func pause() async {
            await withCheckedContinuation { continuation in
                lock.lock()
                enteredCount += 1
                if open { lock.unlock(); continuation.resume() }
                else { pending.append(continuation); lock.unlock() }
            }
            lock.lock(); returnedCount += 1; lock.unlock()
        }
        func release(safety: Bool = false) {
            lock.lock()
            guard !open else { lock.unlock(); return }
            open = true; safetyReleased = safety
            let waiting = pending; pending.removeAll()
            lock.unlock()
            for continuation in waiting { continuation.resume() }
        }
        var state: (entered: Int, returned: Int, safety: Bool) {
            lock.lock(); defer { lock.unlock() }
            return (enteredCount, returnedCount, safetyReleased)
        }
    }

    func testAbandonedLoadCapRefusesNewDecoderThenRecoversAfterRelease() async throws {
        let hold = PendingDecoders()
        defer { hold.release() }
        let videoCalls = Counter(), imageCalls = Counter()
        for name in ["stuck-0.mp4", "stuck-1.mp4", "blocked.mp4", "recovery.mp4"] {
            try Data("bounded fake video".utf8).write(to: root.appendingPathComponent("recordings/" + name))
        }
        let image = try MediaFixture.png(root.appendingPathComponent("docs/other-lane.png"), width: 8, height: 8)
        var loader = TranscriptMedia.Loader.live
        loader.video = { url in
            videoCalls.note(url)
            if url.lastPathComponent.hasPrefix("stuck-") {
                await hold.pause()
                return .failed(.undecodable)
            }
            return .loaded(TranscriptMedia.Loaded(picture: NSImage(size: NSSize(width: 8, height: 8)), duration: 1))
        }
        loader.image = { url in
            imageCalls.note(url)
            return .loaded(TranscriptMedia.Loaded(picture: NSImage(size: NSSize(width: 8, height: 8))))
        }
        TranscriptMedia.loader = loader
        TranscriptMedia.loadTimeLimit = 0.2
        XCTAssertEqual(TranscriptMedia.maximumAbandonedLoads, 2, "two real stuck workers deliver the exact cap")
        for i in 0..<2 {
            let outcome = await TranscriptMedia.boundedLoad(try localFile("recordings/stuck-\(i).mp4"))
            guard case .failed(let reason) = outcome else { XCTFail("stuck decoder did not time out"); return }
            XCTAssertEqual(reason, .timedOut)
            // Timeout resumes its caller just before accounting the abandoned
            // worker. Let that existing asynchronous accounting finish before
            // judging the admission boundary (no new production test seam).
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        XCTAssertEqual(hold.state.entered, 2, "both control workers actually entered the cancellation-ignoring decoder")
        XCTAssertEqual(hold.state.returned, 0)
        let blocked = await TranscriptMedia.boundedLoad(try localFile("recordings/blocked.mp4"))
        if case .failed(let reason) = blocked { XCTAssertEqual(reason, .timedOut) }
        else { XCTFail("abandoned cap admitted another decoder") }
        XCTAssertEqual(videoCalls.seen.map(\.lastPathComponent), ["stuck-0.mp4", "stuck-1.mp4"], "cap refusal must not invoke a third decoder")
        let otherLane = await TranscriptMedia.boundedLoad(try localFile("docs/" + image.lastPathComponent))
        if case .loaded = otherLane {} else { XCTFail("a capped video lane must not block a healthy image") }
        XCTAssertEqual(imageCalls.seen.count, 1)
        hold.release()
        var recovered = false
        for _ in 0..<30 {
            let outcome = await TranscriptMedia.boundedLoad(try localFile("recordings/recovery.mp4"))
            if case .loaded = outcome { recovered = true; break }
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        XCTAssertTrue(recovered, "returning abandoned workers must release lane admission")
        for _ in 0..<30 where hold.state.returned != 2 { try await Task.sleep(nanoseconds: 20_000_000) }
        XCTAssertEqual(hold.state.returned, 2, "both bounded fake workers must return before fixture teardown")
        XCTAssertFalse(hold.state.safety, "recovery must follow this test's manual release, not the safety deadline")
    }

}

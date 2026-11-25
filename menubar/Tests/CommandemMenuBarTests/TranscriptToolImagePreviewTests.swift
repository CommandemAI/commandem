import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-24: every image an agent read showed a large empty
/// card saying "Preview timed out: the file did not answer". This file holds
/// what is shown instead: the name the agent read, one compact row when there
/// is no preview, and a kept preview that outlives the transient file. Why the
/// loads timed out is TranscriptMediaStarvedQueueTests.
final class TranscriptToolImagePreviewTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }
    private var store: URL { base.appendingPathComponent("support/chat-image-previews") }
    private var priorLoader: TranscriptMedia.Loader!
    private var priorLimit: TimeInterval = 0

    private final class Hold: @unchecked Sendable {
        private let lock = NSLock()
        private var open = false
        var released: Bool { lock.lock(); defer { lock.unlock() }; return open }
        func release() { lock.lock(); open = true; lock.unlock() }
    }
    private final class Counter: @unchecked Sendable {
        private let lock = NSLock()
        private var n = 0
        var value: Int { lock.lock(); defer { lock.unlock() }; return n }
        func add() { lock.lock(); n += 1; lock.unlock() }
    }
    private final class Events: @unchecked Sendable {
        private let lock = NSLock()
        private var onMain: [String] = []
        private var offMain: [String] = []
        func record(_ path: String) {
            let main = Thread.isMainThread
            lock.lock(); if main { onMain.append(path) } else { offMain.append(path) }; lock.unlock()
        }
        var main: [String] { lock.lock(); defer { lock.unlock() }; return onMain }
        var background: [String] { lock.lock(); defer { lock.unlock() }; return offMain }
    }

    override func setUpWithError() throws {
        base = try MediaFixture.project()
        TranscriptMedia.resetForTesting()
        TranscriptImage.resetCacheForTesting()
        priorLoader = TranscriptMedia.loader
        priorLimit = TranscriptMedia.loadTimeLimit
        TranscriptPreviewStore.directoryForTesting = store
        try MediaFixtureProcessHandshake.requireIfRequested()
    }

    override func tearDown() {
        TranscriptPreviewStore.drainForTesting()
        TranscriptPreviewStore.directoryForTesting = nil
        TranscriptPreviewStore.byteLimit = TranscriptPreviewStore.defaultByteLimit
        TranscriptPreviewStore.fileLimit = TranscriptPreviewStore.defaultFileLimit
        TranscriptMedia.fileSystemProbe = nil
        TranscriptMedia.loader = priorLoader
        TranscriptMedia.loadTimeLimit = priorLimit
        TranscriptMedia.resetForTesting()
        TranscriptImage.resetCacheForTesting()
        try? FileManager.default.removeItem(at: base)
    }

    /// A transient tool image as the Go proxy writes it: a hashed name in a
    /// folder outside the project.
    private func reference(_ id: String = "e730dc1b1a8ef012fbfa26f2", width: Int = 400, height: Int = 300) throws -> ChatImageReference {
        let dir = base.appendingPathComponent("tool-images")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let url = try MediaFixture.png(dir.appendingPathComponent(id + ".png"), width: width, height: height)
        let bytes = try XCTUnwrap(url.resourceValues(forKeys: [.fileSizeKey]).fileSize)
        return ChatImageReference(id: id, path: url.path, mediaType: "image/png", sizeBytes: bytes)
    }

    /// The Read row for `reference`. `filePath` is what the agent asked for.
    private func message(_ reference: ChatImageReference, read filePath: String = "/tmp/shots/screen-s.png") -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "tool", text: "")
        m.toolID = "t-" + reference.id
        m.toolName = "Read"
        m.filePath = filePath
        m.toolResult = "[image]"
        m.toolImages = [reference]
        return m
    }

    private func build(_ messages: [CommandemChat.ChatMessage]) -> NSAttributedString {
        TranscriptDoc.build(messages, style: MediaFixture.style(root: root), newMarker: nil)
    }

    private func finished(_ reference: ChatImageReference) -> XCTestExpectation {
        let path = reference.path
        return expectation(forNotification: TranscriptMedia.didFinishLoad, object: nil) { note in
            (note.object as? NSString).map { $0 as String } == path
        }
    }

    private func key(_ reference: ChatImageReference) -> TranscriptImage.Key {
        .init(path: reference.path, size: reference.sizeBytes)
    }

    private func pictures(_ doc: NSAttributedString) -> [NSTextAttachment] {
        var found: [NSTextAttachment] = []
        doc.enumerateAttribute(.attachment, in: NSRange(location: 0, length: doc.length)) { value, _, _ in
            if let attachment = value as? NSTextAttachment { found.append(attachment) }
        }
        return found
    }

    // MARK: No preview: one compact row

    func testADeletedImageIsOneCompactRowNamedAsTheAgentReadIt() throws {
        let ref = try reference()
        try FileManager.default.removeItem(at: ref.localURL)
        let done = finished(ref)
        _ = build([message(ref)])
        wait(for: [done], timeout: 10)
        XCTAssertEqual(TranscriptMedia.knownFacts(key(ref))?.failure, .missing)

        let doc = build([message(ref)])
        let line = "Image no longer available: screen-s.png (" + TranscriptMedia.humanSize(ref.sizeBytes) + ")"
        XCTAssertTrue(doc.string.contains(line), doc.string)
        XCTAssertFalse(doc.string.contains(ref.id), "the hashed transient name is not shown: \(doc.string)")
        XCTAssertTrue(pictures(doc).isEmpty, "no box is reserved for a picture that cannot come")
        XCTAssertEqual(doc.string.components(separatedBy: "\n").filter { $0.contains("no longer available") }.count, 1)
    }

    /// A file that does not answer is tried once more in the background, then
    /// settles as one compact row. The mounted document is told to rebuild, so
    /// the box that said Loading does not stay as an empty card.
    func testASlowImageIsRetriedOnceThenSettlesAsACompactRowNotAnEmptyCard() throws {
        let ref = try reference()
        let hold = Hold()
        defer { hold.release() }
        let tries = Counter()
        var loader = TranscriptMedia.Loader.live
        loader.image = { _ in
            tries.add()
            while !hold.released { try? await Task.sleep(nanoseconds: 20_000_000) }
            return .failed(.undecodable)
        }
        TranscriptMedia.loader = loader
        TranscriptMedia.loadTimeLimit = 0.15
        TranscriptMedia.retryBackoff = [0.2]
        let epochBefore = TranscriptMedia.epoch(forRoot: root.path)

        let done = finished(ref)
        let first = build([message(ref)])
        XCTAssertEqual((pictures(first).first as? TranscriptMedia.Attachment)?.statusText, TranscriptMedia.loadingLabel)
        wait(for: [done], timeout: 10)
        XCTAssertEqual(tries.value, 2, "tried, then retried once in the background")
        XCTAssertEqual(TranscriptMedia.knownFacts(key(ref))?.failure, .timedOut)

        let deadline = Date().addingTimeInterval(3)
        while TranscriptMedia.epoch(forRoot: root.path) == epochBefore, Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.02))
        }
        XCTAssertGreaterThan(TranscriptMedia.epoch(forRoot: root.path), epochBefore,
                             "a mounted transcript is told to rebuild, so the empty box goes away")

        let doc = build([message(ref)])
        let line = "Image preview unavailable: screen-s.png (" + TranscriptMedia.humanSize(ref.sizeBytes) + ")"
        XCTAssertTrue(doc.string.contains(line), doc.string)
        XCTAssertTrue(pictures(doc).isEmpty, "no empty card")
        XCTAssertFalse(doc.string.contains("did not answer"), doc.string)
        XCTAssertFalse(doc.string.contains(ref.id), doc.string)
    }

    // MARK: Names

    func testAPictureIsCaptionedWithTheNameTheAgentReadNeverTheHashedOne() throws {
        let ref = try reference()
        let done = finished(ref)
        _ = build([message(ref)])
        wait(for: [done], timeout: 10)
        let named = build([message(ref)])
        XCTAssertEqual(pictures(named).count, 1)
        XCTAssertTrue(named.string.contains("screen-s.png · " + TranscriptMedia.humanSize(ref.sizeBytes)), named.string)
        XCTAssertFalse(named.string.contains(ref.id), named.string)

        // A tool that returned a picture without reading a file has no name.
        let unnamed = build([message(ref, read: "")])
        XCTAssertTrue(unnamed.string.contains("PNG image · " + TranscriptMedia.humanSize(ref.sizeBytes)), unnamed.string)
        XCTAssertFalse(unnamed.string.contains(ref.id), unnamed.string)
    }

    // MARK: The kept preview

    func testACapturedPreviewStillRendersAfterTheSourceIsDeleted() throws {
        let ref = try reference()
        TranscriptMedia.captureToolImages([ref])
        TranscriptPreviewStore.drainForTesting()
        let thumb = try XCTUnwrap(TranscriptPreviewStore.thumbnailURL(id: ref.id))
        XCTAssertTrue(FileManager.default.fileExists(atPath: thumb.path), "a thumbnail was kept when the result arrived")

        // The transient file goes away and the app is relaunched: nothing in memory.
        try FileManager.default.removeItem(at: ref.localURL)
        TranscriptMedia.resetForTesting()
        TranscriptImage.resetCacheForTesting()

        let done = finished(ref)
        _ = build([message(ref)])
        wait(for: [done], timeout: 10)
        XCTAssertNil(TranscriptMedia.knownFacts(key(ref))?.failure)
        let kept = try XCTUnwrap(TranscriptImage.cached(key(ref)), "the kept thumbnail was loaded")
        XCTAssertEqual(kept.size, NSSize(width: 400, height: 300))
        let doc = build([message(ref)])
        let attachment = try XCTUnwrap(pictures(doc).first as? TranscriptMedia.Attachment)
        XCTAssertTrue(attachment.settled)
        XCTAssertNil(attachment.statusText)
        XCTAssertFalse(doc.string.contains("no longer available"), doc.string)

        // A double-click opens the kept copy of a small image.
        let open = TranscriptPreviewStore.openableURL(for: ref.localURL)
        XCTAssertNotEqual(open, ref.localURL)
        XCTAssertTrue(FileManager.default.fileExists(atPath: open.path))
        XCTAssertEqual(open.deletingLastPathComponent().resolvingSymlinksInPath(), store.resolvingSymlinksInPath())
    }

    func testThePreviewFolderIsPrivateAndBounded() throws {
        TranscriptPreviewStore.fileLimit = 6
        var refs: [ChatImageReference] = []
        for index in 0..<8 {
            let ref = try reference(String(format: "%024x", index + 1), width: 64 + index, height: 48)
            refs.append(ref)
            TranscriptMedia.captureToolImages([ref])
            TranscriptPreviewStore.drainForTesting()
        }
        func mode(_ url: URL) throws -> Int {
            (try FileManager.default.attributesOfItem(atPath: url.path)[.posixPermissions] as? NSNumber)?.intValue ?? -1
        }
        XCTAssertEqual(try mode(store), 0o700)
        var files = try FileManager.default.contentsOfDirectory(at: store, includingPropertiesForKeys: nil)
        XCTAssertFalse(files.isEmpty)
        XCTAssertLessThanOrEqual(files.count, 6, "bounded by count: \(files.map(\.lastPathComponent))")
        for file in files { XCTAssertEqual(try mode(file), 0o600, file.lastPathComponent) }
        XCTAssertTrue(TranscriptPreviewStore.hasThumbnail(id: refs[7].id), "the newest is kept")
        XCTAssertFalse(TranscriptPreviewStore.hasThumbnail(id: refs[0].id), "the oldest went first")

        TranscriptPreviewStore.byteLimit = 1
        TranscriptPreviewStore.prune()
        files = try FileManager.default.contentsOfDirectory(at: store, includingPropertiesForKeys: nil)
        XCTAssertTrue(files.isEmpty, "bounded by bytes: \(files.map(\.lastPathComponent))")

        // An id that could name another folder is never written anywhere.
        TranscriptPreviewStore.byteLimit = TranscriptPreviewStore.defaultByteLimit
        let escaping = ChatImageReference(id: "../escaped", path: refs[7].path, mediaType: "image/png", sizeBytes: refs[7].sizeBytes)
        TranscriptMedia.captureToolImages([escaping])
        TranscriptPreviewStore.drainForTesting()
        XCTAssertNil(TranscriptPreviewStore.thumbnailURL(id: escaping.id))
        XCTAssertFalse(FileManager.default.fileExists(atPath: store.deletingLastPathComponent().appendingPathComponent("escaped.thumb.png").path))
        XCTAssertTrue(try FileManager.default.contentsOfDirectory(at: store, includingPropertiesForKeys: nil).isEmpty)
    }

    // MARK: The render path

    /// Building the document touches no file: not the transient image, not the
    /// kept preview. The control at the end proves the probe sees the same
    /// work when it does happen, off the main thread.
    func testBuildingADocumentWithToolImagesTouchesNoFileOnTheCallingThread() throws {
        let kept = try reference("aaaaaaaaaaaaaaaaaaaaaaaa")
        let fresh = try reference("bbbbbbbbbbbbbbbbbbbbbbbb")
        let gone = try reference("cccccccccccccccccccccccc")
        TranscriptMedia.captureToolImages([kept])
        TranscriptPreviewStore.drainForTesting()
        try FileManager.default.removeItem(at: gone.localURL)
        TranscriptMedia.resetForTesting()
        TranscriptImage.resetCacheForTesting()

        let events = Events()
        TranscriptMedia.fileSystemProbe = { events.record($0) }
        let messages = [message(kept), message(fresh), message(gone)]
        let waits = [finished(kept), finished(fresh), finished(gone)]
        XCTAssertTrue(Thread.isMainThread)
        _ = build(messages)                    // reserved boxes
        wait(for: waits, timeout: 15)
        TranscriptPreviewStore.drainForTesting()
        let settled = build(messages)          // two pictures and one compact row
        XCTAssertEqual(pictures(settled).count, 2)
        XCTAssertTrue(settled.string.contains("Image no longer available"), settled.string)
        XCTAssertEqual(events.main, [], "the build touched a file")
        // Control: the loads did touch files, and the probe saw them.
        XCTAssertTrue(events.background.contains { $0.hasSuffix("aaaaaaaaaaaaaaaaaaaaaaaa.thumb.png") }, "\(events.background)")
        XCTAssertTrue(events.background.contains(fresh.path), "\(events.background)")
    }
}

import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The actual ChatMessageRow entry, not just a direct boundedLoad caller.
/// Fake decoders are bounded independently, and all file effects are private.
final class TranscriptToolImageBoundsTests: XCTestCase {
    private var base: URL!
    private var oldLoader: TranscriptMedia.Loader!
    private var oldLimit: TimeInterval = 0
    private var prefs: UserDefaults!
    private var prefsName = ""

    private final class Calls: @unchecked Sendable {
        private let lock = NSLock()
        private var paths: [String] = []
        func add(_ url: URL) { lock.lock(); paths.append(url.path); lock.unlock() }
        var value: [String] { lock.lock(); defer { lock.unlock() }; return paths }
    }

    /// A decoder that ignores cancellation but suspends without occupying a
    /// thread. It has its own five-second safety release, independent of the
    /// product deadline. Teardown explicitly releases it before deleting files.
    private final class Hold: @unchecked Sendable {
        private let lock = NSLock()
        private var open = false
        private var waiters: [CheckedContinuation<Void, Never>] = []
        private var enteredCount = 0
        private var returnedCount = 0
        private var safetyUsed = false
        init() {
            DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 5) { [weak self] in
                self?.release(safety: true)
            }
        }
        func pause() async {
            await withCheckedContinuation { done in
                lock.lock(); enteredCount += 1
                if open { lock.unlock(); done.resume() }
                else { waiters.append(done); lock.unlock() }
            }
            lock.lock(); returnedCount += 1; lock.unlock()
        }
        func release(safety: Bool = false) {
            lock.lock()
            guard !open else { lock.unlock(); return }
            open = true; safetyUsed = safety
            let all = waiters; waiters.removeAll(); lock.unlock()
            for done in all { done.resume() }
        }
        var state: (entered: Int, returned: Int, safety: Bool) {
            lock.lock(); defer { lock.unlock() }
            return (enteredCount, returnedCount, safetyUsed)
        }
    }

    override func setUpWithError() throws {
        base = try MediaFixture.project()
        prefsName = "commandem.tool-image-bounds." + UUID().uuidString
        prefs = try XCTUnwrap(ScratchDefaults(suiteName: prefsName))
        oldLoader = TranscriptMedia.loader
        oldLimit = TranscriptMedia.loadTimeLimit
        TranscriptMedia.resetForTesting()
        TranscriptImage.resetCacheForTesting()
    }

    override func tearDown() {
        TranscriptMedia.loader = oldLoader
        TranscriptMedia.loadTimeLimit = oldLimit
        TranscriptMedia.holdsLoadsForTesting = false
        prefs.removePersistentDomain(forName: prefsName)
        try? FileManager.default.removeItem(at: base)
    }

    private func reference(_ name: String, claimed: Int = 10) throws -> ChatImageReference {
        // Explicit tool references legitimately live outside the project.
        let path = base.appendingPathComponent("outside/" + name)
        try FileManager.default.createDirectory(at: path.deletingLastPathComponent(), withIntermediateDirectories: true)
        _ = try MediaFixture.png(path, width: 8, height: 8)
        return .init(id: UUID().uuidString, path: MediaFixture.real(path), mediaType: "image/png", sizeBytes: claimed)
    }

    private func key(_ ref: ChatImageReference) -> TranscriptImage.Key {
        .init(path: ref.path, size: ref.sizeBytes)
    }

    @MainActor private func row(_ references: [ChatImageReference]) -> some View {
        var message = CommandemChat.ChatMessage(role: "tool", text: "")
        message.toolName = "read_image"
        message.toolResult = "[image]"
        message.toolImages = references
        let actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        return ChatMessageRow(message: message, bubbleColorName: "Blue", fontDesignName: "System", fontSizeName: "100",
            densityName: "regular", busy: false, toolExpanded: true, userIndex: nil, contextTurn: nil, actions: actions)
            .environment(\.transcriptMediaRoot, base.appendingPathComponent("proj").path)
            .defaultAppStorage(prefs)
    }

    @MainActor private func mount(_ references: [ChatImageReference]) -> NSWindow {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: AnyView(row(references)))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 700)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        host.layoutSubtreeIfNeeded()
        XCTAssertFalse(window.isKeyWindow)
        XCTAssertFalse(NSScreen.screens.contains { $0.frame.intersects(window.frame) })
        return window
    }

    @MainActor private func close(_ window: NSWindow) {
        (window.contentView as? NSHostingView<AnyView>)?.rootView = AnyView(EmptyView())
        window.contentView = nil; window.orderOut(nil); window.close()
    }

    @MainActor private func until(_ seconds: TimeInterval = 2, _ condition: () -> Bool) -> Bool {
        let end = Date().addingTimeInterval(seconds)
        while !condition(), Date() < end { RunLoop.main.run(until: Date().addingTimeInterval(0.01)) }
        return condition()
    }

    @MainActor func testActualToolRowRefusesPixelCapAndLoadsOutsideProjectOpposite() throws {
        let huge = try reference("too-many-pixels.png"), healthy = try reference("allowed-outside.png")
        let pixels = Calls(), decoded = Calls()
        var loader = TranscriptMedia.Loader.live
        loader.imagePixels = { url in
            pixels.add(url)
            return url.path == huge.path ? NSSize(width: 10000, height: 6000) : NSSize(width: 8, height: 8)
        }
        loader.image = { url in decoded.add(url); return .loaded(.init(picture: NSImage(size: NSSize(width: 8, height: 8)))) }
        TranscriptMedia.loader = loader
        let window = mount([huge, healthy]); defer { close(window) }
        XCTAssertTrue(until { TranscriptMedia.knownFacts(self.key(huge)) != nil && TranscriptImage.cached(self.key(healthy)) != nil },
                      "ACTUAL_TOOL_ROW_BYPASSED_BOUNDED_LOADER")
        XCTAssertEqual(TranscriptMedia.knownFacts(key(huge))?.failure, .tooLarge, "TOOL_ROW_PIXEL_CAP_NOT_ENFORCED")
        XCTAssertTrue(pixels.value.contains(huge.path), "pixel treatment must actually reach the header reader")
        XCTAssertEqual(decoded.value, [healthy.path], "oversize pixels must not reach even the bounded fake decoder")
        XCTAssertNotNil(TranscriptImage.cached(key(healthy)), "explicit outside-project tool references remain supported")
        XCTAssertNil(TranscriptImage.cached(key(huge)))
    }

    @MainActor func testActualToolRowDeadlineReleasesNextImageWhileDecoderStillHeld() throws {
        let hung = try reference("held-image.png"), healthy = try reference("next-image.png")
        let hold = Hold(), decoded = Calls()
        defer { hold.release() }
        var loader = TranscriptMedia.Loader.live
        loader.imagePixels = { _ in NSSize(width: 8, height: 8) }
        loader.image = { url in
            decoded.add(url)
            if url.path == hung.path { await hold.pause() }
            return .loaded(.init(picture: NSImage(size: NSSize(width: 8, height: 8))))
        }
        TranscriptMedia.loader = loader
        TranscriptMedia.loadTimeLimit = 0.15
        // Mount first alone to establish that the held decoder really entered;
        // then add the opposite, so task ordering cannot change the test.
        let window = mount([hung]); defer { close(window) }
        XCTAssertTrue(until { hold.state.entered == 1 }, "ACTUAL_TOOL_ROW_DID_NOT_REACH_DECODER")
        let host = try XCTUnwrap(window.contentView as? NSHostingView<AnyView>)
        host.rootView = AnyView(row([hung, healthy])); host.layoutSubtreeIfNeeded()
        XCTAssertTrue(until { TranscriptImage.cached(self.key(healthy)) != nil }, "HUNG_TOOL_IMAGE_BLOCKED_NEXT_IMAGE")
        XCTAssertEqual(TranscriptMedia.knownFacts(key(hung))?.failure, .timedOut)
        XCTAssertEqual(hold.state.entered, 1)
        XCTAssertEqual(hold.state.returned, 0, "the opposite must load before releasing the timed-out decoder")
        XCTAssertTrue(decoded.value.contains(healthy.path))
        hold.release()
        XCTAssertTrue(until { hold.state.returned == 1 }, "owned fake decoder did not reap")
        XCTAssertFalse(hold.state.safety, "the independent safety deadline must not make this test pass")
    }

    @MainActor func testSettledToolImageUsesActualBytesNotClaimedSize() throws {
        let heavy = try reference("sparse-heavy.png", claimed: 1)
        let normal = try reference("small-tool.png", claimed: 1)
        let handle = try FileHandle(forWritingTo: heavy.localURL)
        try handle.truncate(atOffset: UInt64(TranscriptMedia.maximumImageBytes) + 1024)
        try handle.close()
        XCTAssertEqual(heavy.sizeBytes, 1)
        XCTAssertGreaterThan(try XCTUnwrap(heavy.localURL.resourceValues(forKeys: [.fileSizeKey]).fileSize), TranscriptMedia.maximumImageBytes)
        let decoded = Calls()
        var loader = TranscriptMedia.Loader.live
        loader.imagePixels = { _ in NSSize(width: 8, height: 8) }
        loader.image = { url in decoded.add(url); return .loaded(.init(picture: NSImage(size: NSSize(width: 8, height: 8)))) }
        TranscriptMedia.loader = loader
        let doc = NSMutableAttributedString()
        TranscriptImage.append([heavy, normal], to: doc)
        XCTAssertEqual(doc.length > 0, true)
        XCTAssertTrue(until { TranscriptMedia.knownFacts(self.key(heavy)) != nil && TranscriptImage.cached(self.key(normal)) != nil })
        XCTAssertEqual(TranscriptMedia.knownFacts(key(heavy))?.failure, .tooLarge, "TOOL_CLAIMED_SIZE_BYPASSED_ACTUAL_BYTE_CAP")
        XCTAssertEqual(decoded.value, [normal.path], "the actual oversized file must never reach the decoder")
        XCTAssertNotNil(TranscriptImage.cached(key(normal)), "legacy tool cache key remains compatible")
    }
}

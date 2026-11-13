import XCTest
import SwiftUI
import AppKit
import Darwin
@testable import CommandemMenuBar

@MainActor
final class ChatElapsedClockTests: XCTestCase {
    func testFormatsMinuteAndHourBoundaries() {
        for (seconds, expected) in [(0, "0:00"), (9, "0:09"), (59, "0:59"),
                                    (60, "1:00"), (3599, "59:59"), (3600, "1:00:00"),
                                    (3661, "1:01:01"), (36_000, "10:00:00"), (-1, "0:00")] {
            XCTAssertEqual(ChatElapsedClockTime.format(seconds: seconds), expected)
        }
    }

    func testElapsedUsesStartNotAccumulatedTicks() {
        let start = Date(timeIntervalSince1970: 1_000)
        XCTAssertEqual(ChatElapsedClockTime.seconds(startedAt: start, now: start), 0)
        XCTAssertEqual(ChatElapsedClockTime.seconds(startedAt: start, now: start.addingTimeInterval(3.99)), 3)
        XCTAssertEqual(ChatElapsedClockTime.seconds(startedAt: start, now: start.addingTimeInterval(127.9)), 127,
                       "A delayed main-thread wake must catch up to elapsed time")
        XCTAssertEqual(ChatElapsedClockTime.seconds(startedAt: start, now: start.addingTimeInterval(-2)), 0)
        XCTAssertEqual(ChatElapsedClockTime.seconds(startedAt: start, now: Date(timeIntervalSince1970: .infinity)), 0)
        XCTAssertEqual(ChatElapsedClockTime.seconds(startedAt: start, now: Date(timeIntervalSince1970: Double.greatestFiniteMagnitude)), Int.max)
    }

    func testImmediateMountAndChangedStartDoNotShowPreviousTurn() {
        let oldStart = Date(timeIntervalSince1970: 1_000)
        let now = oldStart.addingTimeInterval(125)
        XCTAssertEqual(ChatElapsedClockTime.text(startedAt: oldStart, sample: nil, now: now), "2:05")
        let oldSample = ChatElapsedClockSample(startedAt: oldStart, now: now)
        let newStart = now.addingTimeInterval(-3)
        XCTAssertEqual(ChatElapsedClockTime.text(startedAt: newStart, sample: oldSample, now: now), "0:03")
        XCTAssertEqual(ChatElapsedClockTime.text(startedAt: oldStart, sample: oldSample, now: now.addingTimeInterval(5)), "2:05",
                       "Matching samples remain stable between one-Hz updates")
    }

    // This captures only this test process's own window. It neither requests
    // screen-recording/AX permissions nor captures the owner's running app.
    // Capture precedes any forced layout, so a bitmap refresh cannot secretly
    // repair the native .timer failure this regression gate must discriminate.
    func testActivityClockTicksInActualConstraintQuietHost() async throws {
        guard HostConstraintStats.quiet else { throw XCTSkip("Requires default constraint-quiet host") }
        let suiteName = "commandem-clock-test-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suiteName))
        defaults.set("Working", forKey: CustomMessages.thinkingWordsKey)
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let app = NSApplication.shared
        let oldPolicy = app.activationPolicy()
        app.setActivationPolicy(.accessory)
        app.finishLaunching()
        defer { app.setActivationPolicy(oldPolicy) }
        let evidence = FileManager.default.temporaryDirectory.appendingPathComponent("commandem-clock-render-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: evidence, withIntermediateDirectories: true)
        let chat = CommandemChat()
        chat.busy = true
        let start = Date().addingTimeInterval(-65)
        chat.turnStartedAt = start
        let statsBefore = HostConstraintStats.snapshot()
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 1260, height: 210),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: QuietActivityHost(chat: chat, defaults: defaults)
            .frame(width: 420, height: 70)
            .scaleEffect(3, anchor: .topLeading)
            .frame(width: 1260, height: 210, alignment: .topLeading))
        // Ordered in so it draws and ticks, but parked off every display (the
        // SavedCommentDeliveryWiringTests precedent): CGWindowListCreateImage
        // reads this window's own buffer by ID, so position does not affect the
        // capture. At (40, 40) it flashed a 3x-zoomed activity row on the
        // owner's desktop during every pre-commit Swift run (2026-10-09).
        window.orderFrontRegardless()
        defer { chat.busy = false; window.orderOut(nil); window.close() }

        // Each wait below polls for the EXACT condition the following
        // assertion checks (never a looser one), instead of a fixed sleep.
        // Under heavy host load the render chain (SwiftUI -> NSHostingView
        // layout -> window-server composite) and, for the ticking cases, the
        // real wall-clock second the one-Hz timer needs, can both take
        // longer than a guessed fixed duration -- a fixed sleep then either
        // raced a render that hadn't landed, or didn't give the clock enough
        // real ticks to show a visible difference. Polling with a generous
        // cap gives both cases the time they actually need while still
        // returning immediately once the condition is already true.
        let firstPixels = try await pollForClockRegion(window, timeout: 10, tag: "first", evidence: evidence) {
            hasVisiblePixels($0)
        }
        let lastPixels = try await pollForClockRegion(window, timeout: 20, tag: "last", evidence: evidence) {
            changedPixelCount(firstPixels, $0) > 25
        }
        XCTAssertTrue(hasVisiblePixels(firstPixels), "Mounted activity clock must paint immediately")
        XCTAssertTrue(hasVisiblePixels(lastPixels), "The second capture must not be a blank-render false positive")
        let changed = changedPixelCount(firstPixels, lastPixels)
        print("clock-render-significant-changed-pixels \(changed)")
        XCTAssertGreaterThan(changed, 25, "Visible clock glyphs must advance, not merely differ by capture noise")
        XCTAssertEqual(chat.turnStartedAt, start, "Ticks must not reset the source timestamp")
        XCTAssertGreaterThan(HostConstraintStats.snapshot().swallowed, statsBefore.swallowed,
                             "Fixture must exercise the real constraint-quiet guard")

        // A new start re-keys the clock without displaying stale previous-turn
        // state. Ending a turn unmounts the clock, not merely a hidden timer.
        chat.turnStartedAt = Date().addingTimeInterval(-5)
        let restartPixels = try await pollForClockRegion(window, timeout: 10, tag: "restart", evidence: evidence) {
            changedPixelCount($0, lastPixels) > 25
        }
        XCTAssertTrue(hasVisiblePixels(restartPixels))
        XCTAssertGreaterThan(changedPixelCount(restartPixels, lastPixels), 25,
                             "New start must replace the previous elapsed display")
        chat.busy = false
        let idlePixels = try await pollForClockRegion(window, timeout: 10, tag: "idle", evidence: evidence) {
            !hasVisiblePixels($0)
        }
        XCTAssertFalse(hasVisiblePixels(idlePixels), "Idle must contain no clock")
    }

    /// Poll by repeatedly taking a FRESH capture of the clock region and
    /// testing the given predicate against it, returning the EXACT data
    /// that satisfied the predicate (and saving ITS evidence PNGs) --
    /// never a later, separately-taken capture. The first version of this
    /// conversion captured once inside the poll condition (discarded) and
    /// again, independently, right after the poll returned; those two
    /// captures could diverge, because this environment's window-server
    /// capture occasionally hands back a one-off noisy/stale frame. That
    /// divergence reproduced BOTH directions in a 15-run diagnostic batch:
    /// the "last" wait sometimes reported a change on its very first probe
    /// (0.01s in) yet the real before/after comparison then read 0 changed
    /// pixels, and other times it ran the full 20s timeout reporting 0
    /// changed pixels despite real time clearly having passed. Requiring
    /// the SAME capture on two consecutive probes (50ms apart) before
    /// accepting it filters out a one-off bad frame -- a genuine value is
    /// stable for a full one-Hz tick period, a torn/stale read is not.
    ///
    /// A thrown error (captureOwnWindow's own XCTSkip when the window
    /// server has nothing to hand back yet) is retried rather than treated
    /// as permanent: removing the original fixed floor sleep exposed a real
    /// race the floor used to paper over -- the very first capture attempt
    /// can land before `orderFrontRegardless()`'s window is actually
    /// composited, which this code cannot tell apart from a genuinely
    /// permission-less environment. A truly permission-less host still
    /// ends up skipping, just after this call's own timeout.
    @discardableResult
    private func pollForClockRegion(_ window: NSWindow, timeout: TimeInterval, tag: String, evidence: URL,
                                     until predicate: (Data) -> Bool) async throws -> Data {
        let deadline = Date().addingTimeInterval(timeout)
        var lastError: Error?
        var previous: Data?
        while Date() < deadline {
            do {
                let image = try captureOwnWindow(window)
                let clock = try clockRegion(image)
                let data = try pixels(clock)
                if predicate(data), data == previous {
                    try save(image, to: evidence.appendingPathComponent("\(tag).png"))
                    try save(clock, to: evidence.appendingPathComponent("\(tag)-clock.png"))
                    return data
                }
                previous = data
                lastError = nil
            } catch {
                lastError = error
                previous = nil
            }
            try await Task.sleep(nanoseconds: 50_000_000)
        }
        if let lastError { throw lastError }
        XCTFail("INVALID_CLOCK_CAPTURE_TIMEOUT: \(tag) condition never became true within \(timeout)s")
        throw CocoaError(.featureUnsupported)
    }

    private func captureOwnWindow(_ window: NSWindow) throws -> CGImage {
        // The symbol remains available at runtime on new SDKs where its direct
        // declaration is unavailable. This is a test-only compatibility shim.
        typealias Capture = @convention(c) (CGRect, UInt32, UInt32, UInt32) -> Unmanaged<CGImage>?
        guard let symbol = dlsym(UnsafeMutableRawPointer(bitPattern: -2), "CGWindowListCreateImage") else {
            throw XCTSkip("Own-window capture unavailable on this macOS")
        }
        let capture = unsafeBitCast(symbol, to: Capture.self)
        guard let image = capture(.null, CGWindowListOption.optionIncludingWindow.rawValue,
                                  CGWindowID(window.windowNumber),
                                  CGWindowImageOption.boundsIgnoreFraming.rawValue)?.takeRetainedValue() else {
            throw XCTSkip("Own-window capture unavailable in this test environment; no permission requested")
        }
        return image
    }

    private func save(_ image: CGImage, to url: URL) throws {
        let data = try XCTUnwrap(NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:]))
        try data.write(to: url)
        print("clock-render-evidence \(url.path)")
    }

    private func clockRegion(_ image: CGImage) throws -> CGImage {
        // Fixed three-times fixture scale + isolated "Working" word. This
        // region excludes both the animated spinner and rotating-word text.
        // Compare the painted numerals themselves, not accessibility text or
        // OCR (the faint caption's colon is inconsistently recognized).
        let scale = CGFloat(image.width) / 1260
        return try XCTUnwrap(image.cropping(to: CGRect(x: 240 * scale, y: 70 * scale,
                                                     width: 115 * scale, height: 85 * scale)))
    }

    private func pixels(_ image: CGImage) throws -> Data {
        let rowBytes = image.width * 4
        let bitmapInfo = CGImageAlphaInfo.premultipliedLast.rawValue | CGBitmapInfo.byteOrder32Big.rawValue
        let context = try XCTUnwrap(CGContext(data: nil, width: image.width, height: image.height,
                                              bitsPerComponent: 8, bytesPerRow: rowBytes,
                                              space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: bitmapInfo))
        context.draw(image, in: CGRect(x: 0, y: 0, width: image.width, height: image.height))
        return Data(bytes: try XCTUnwrap(context.data), count: rowBytes * image.height)
    }

    private func hasVisiblePixels(_ data: Data) -> Bool {
        stride(from: 0, to: data.count, by: 4).filter { data[$0] >= 8 }.count > 25
    }

    private func changedPixelCount(_ first: Data, _ last: Data) -> Int {
        guard first.count == last.count else { return 0 }
        return stride(from: 0, to: first.count, by: 4)
            .filter { abs(Int(first[$0]) - Int(last[$0])) >= 8 }.count
    }
}

private struct QuietActivityHost: NSViewRepresentable {
    let chat: CommandemChat
    let defaults: UserDefaults

    func makeNSView(context: Context) -> CountingHostingView<AnyView> {
        let host = CountingHostingView(rootView: AnyView(ReplyingIndicatorBar(chat: chat)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color.black)
            .defaultAppStorage(defaults)
            .environment(\.colorScheme, .dark)))
        host.translatesAutoresizingMaskIntoConstraints = false
        host.sizingOptions = []
        host.setContentHuggingPriority(.defaultLow, for: .horizontal)
        host.setContentHuggingPriority(.defaultLow, for: .vertical)
        host.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        host.setContentCompressionResistancePriority(.defaultLow, for: .vertical)
        return host
    }

    func updateNSView(_ host: CountingHostingView<AnyView>, context: Context) {}
}

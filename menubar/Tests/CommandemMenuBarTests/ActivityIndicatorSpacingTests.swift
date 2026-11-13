import XCTest
import SwiftUI
import AppKit
import Darwin
import ImageIO
@testable import CommandemMenuBar

// Matched actual-source controls retain passive spacing evidence and reject
// the reproduced quiet-host rotation overlap and multiline custom-word row.
@MainActor
final class ActivityIndicatorSpacingTests: XCTestCase {
    func testCaptureBoundaryStripeCannotBecomeClock() throws {
        let reference = try inkGeometry(oracleImage(), row: 0)
        for edge in [OracleInk(1259...1259, 0...0, 8),
                     OracleInk(1259...1259, 0...209, 15)] {
            let actual = try inkGeometry(oracleImage(extra: [edge]), row: 0)
            for name in ["wordInkRight", "clockInkLeft", "clockInkRight", "inkGap", "wordInkHeight"] {
                XCTAssertEqual(metric(name, in: actual), metric(name, in: reference), name)
            }
            XCTAssertTrue(actual.contains("captureBoundaryExcluded=true"))
        }
        // Opt-in saved-artifact control: read the authentic failed capture
        // without mutating it. Normal gates always run the synthetic controls.
        if let path = ProcessInfo.processInfo.environment["COMMANDEM_ACTIVITY_SPACING_ARCHIVE"] {
            let source = try XCTUnwrap(CGImageSourceCreateWithURL(URL(fileURLWithPath: path) as CFURL, nil))
            let image = try XCTUnwrap(CGImageSourceCreateImageAtIndex(source, 0, nil))
            XCTAssertEqual(image.width, 518)
            XCTAssertEqual(image.height, 259)
            for row in 0..<3 {
                let actual = try inkGeometry(image, row: row)
                XCTAssertTrue(actual.contains("captureBoundaryExcluded=true"))
                XCTAssertTrue((6...11).contains(try XCTUnwrap(metric("inkGap", in: actual))))
                XCTAssertLessThanOrEqual(try XCTUnwrap(metric("clockInkRight", in: actual)), 182)
                print("activity-spacing-authentic row=\(row) \(actual)")
            }
        }
    }

    func testClockOracleRefusesUnknownBoundaryAndInteriorInk() throws {
        for artifact in [OracleInk(1259...1259, 0...209, 16),
                         OracleInk(1259...1259, 100...100, 8),
                         OracleInk(1200...1200, 0...209, 8),
                         OracleInk(1258...1259, 0...209, 8)] {
            let actual = try inkGeometry(oracleImage(extra: [artifact]), row: 0)
            XCTAssertNil(metric("inkGap", in: actual), "Unknown component must refuse: \(actual)")
        }
        let tiny = try XCTUnwrap(CGContext(data: nil, width: 1, height: 1, bitsPerComponent: 8,
                                           bytesPerRow: 4, space: CGColorSpaceCreateDeviceRGB(),
                                           bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue | CGBitmapInfo.byteOrder32Big.rawValue))
        tiny.setFillColor(CGColor(gray: 8.0 / 255, alpha: 1))
        tiny.fill(CGRect(x: 0, y: 0, width: 1, height: 1))
        let tinyImage = try XCTUnwrap(tiny.makeImage())
        // A degenerate capture may refuse cropping or return unknown groups,
        // but must not read a nonexistent preceding column or qualify text.
        let geometry = try? inkGeometry(tinyImage, row: 0)
        XCTAssertNil(geometry.flatMap { metric("inkGap", in: $0) })
    }

    func testClockOracleRetainsGapAndCompleteClockDiscrimination() throws {
        let reference = try inkGeometry(oracleImage(), row: 0)
        XCTAssertTrue((6...11).contains(try XCTUnwrap(metric("inkGap", in: reference))))
        let wide = try inkGeometry(oracleImage(clock: 300...359), row: 0)
        XCTAssertFalse((6...11).contains(try XCTUnwrap(metric("inkGap", in: wide))))
        let outside = try inkGeometry(oracleImage(word: 490...570, clock: 594...653), row: 0)
        XCTAssertGreaterThan(try XCTUnwrap(metric("clockInkRight", in: outside)), 182)
        let clipped = try inkGeometry(oracleImage(clock: 194...210), row: 0)
        func width(_ value: String) throws -> Double {
            try XCTUnwrap(metric("clockInkRight", in: value)) - XCTUnwrap(metric("clockInkLeft", in: value))
        }
        XCTAssertGreaterThan(abs(try width(clipped) - width(reference)), 1)
        for clock in [Optional<ClosedRange<Int>>.none, 171...230] {
            let actual = try inkGeometry(oracleImage(clock: clock), row: 0)
            XCTAssertNil(metric("inkGap", in: actual), "Missing/merged clock must refuse: \(actual)")
        }
    }

    private struct OracleInk {
        let x: ClosedRange<Int>
        let y: ClosedRange<Int>
        let intensity: UInt8
        init(_ x: ClosedRange<Int>, _ y: ClosedRange<Int>, _ intensity: UInt8) {
            self.x = x; self.y = y; self.intensity = intensity
        }
    }

    private func oracleImage(word: ClosedRange<Int> = 90...170,
                             clock: ClosedRange<Int>? = 194...253,
                             extra: [OracleInk] = []) throws -> CGImage {
        let rowBytes = 1260 * 4
        let context = try XCTUnwrap(CGContext(data: nil, width: 1260, height: 210,
                                             bitsPerComponent: 8, bytesPerRow: rowBytes,
                                             space: CGColorSpaceCreateDeviceRGB(),
                                             bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue | CGBitmapInfo.byteOrder32Big.rawValue))
        let bytes = try XCTUnwrap(context.data).assumingMemoryBound(to: UInt8.self)
        for pixel in 0..<(1260 * 210) {
            for channel in 0..<3 { bytes[pixel * 4 + channel] = 0 }
            bytes[pixel * 4 + 3] = 255
        }
        var ink = [OracleInk(word, 90...110, 128)] + extra
        if let clock { ink.append(OracleInk(clock, 95...105, 64)) }
        for region in ink {
            for y in region.y {
                for x in region.x {
                    for channel in 0..<3 { bytes[y * rowBytes + x * 4 + channel] = region.intensity }
                }
            }
        }
        return try XCTUnwrap(context.makeImage())
    }

    func testMountedActivityWordsStayAdjacentToCompleteClocks() async throws {
        guard HostConstraintStats.quiet else { throw XCTSkip("Requires default constraint-quiet host") }
        let suiteName = "commandem-spacing-test-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suiteName))
        defaults.set("vibing", forKey: CustomMessages.thinkingWordsKey)
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent("commandem-activity-spacing-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let app = NSApplication.shared
        let oldPolicy = app.activationPolicy()
        app.setActivationPolicy(.accessory)
        app.finishLaunching()
        defer { app.setActivationPolicy(oldPolicy) }
        let quiet = CommandemChat()
        let plain = CommandemChat()
        let narrow = CommandemChat()
        let statsBefore = HostConstraintStats.snapshot()
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 1260, height: 630),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: VStack(spacing: 0) {
            ActivitySpacingHost(chat: quiet, defaults: defaults, quiet: true).frame(width: 420, height: 70)
            ActivitySpacingHost(chat: plain, defaults: defaults, quiet: false).frame(width: 420, height: 70)
            ActivitySpacingHost(chat: narrow, defaults: defaults, quiet: true).frame(width: 190, height: 70)
                .frame(width: 420, height: 70, alignment: .leading)
        }.frame(width: 420, height: 210)
            .scaleEffect(3, anchor: .topLeading)
            .frame(width: 1260, height: 630, alignment: .topLeading)
            .background(Color.black))
        // Ordered in so it draws and ticks, but parked off every display (the
        // SavedCommentDeliveryWiringTests precedent): CGWindowListCreateImage
        // reads this window's own buffer by ID, so position does not affect the
        // capture. At (40, 40) it flashed a 3x-zoomed activity row on the
        // owner's desktop during every pre-commit Swift run (2026-10-09).
        window.orderFrontRegardless()
        defer { quiet.busy = false; plain.busy = false; narrow.busy = false; window.orderOut(nil); window.close() }
        try await Task.sleep(nanoseconds: 400_000_000)
        try await quiesce(window)
        try snapshot(window, tag: "idle", directory: directory)
        quiet.busy = true
        plain.busy = true
        narrow.busy = true
        let start = Date().addingTimeInterval(-65)
        quiet.turnStartedAt = start
        plain.turnStartedAt = start
        narrow.turnStartedAt = start
        for (delay, tag) in [(100_000_000, "mounted-busy-100ms"), (400_000_000, "mounted-busy-500ms")] {
            try await Task.sleep(nanoseconds: UInt64(delay))
            try await quiesce(window)
            try snapshot(window, tag: tag, directory: directory)
        }
        defaults.set("reticulating", forKey: CustomMessages.thinkingWordsKey)
        try await Task.sleep(nanoseconds: 500_000_000)
        try await quiesce(window)
        try snapshot(window, tag: "long-settled", directory: directory)
        defaults.set("vibing", forKey: CustomMessages.thinkingWordsKey)
        for (delay, tag) in [(100_000_000, "long-to-short-100ms"), (400_000_000, "long-to-short-500ms"),
                             (700_000_000, "long-to-short-1200ms")] {
            try await Task.sleep(nanoseconds: UInt64(delay))
            try await quiesce(window)
            try snapshot(window, tag: tag, directory: directory)
        }
        defaults.set("  vibing  ", forKey: CustomMessages.thinkingWordsKey)
        try await Task.sleep(nanoseconds: 300_000_000)
        try await quiesce(window)
        try snapshot(window, tag: "trimmed-custom", directory: directory)
        for (seconds, tag) in [(605.0, "minutes"), (3665.0, "hours"), (36005.0, "long-hours")] {
            let date = Date().addingTimeInterval(-seconds)
            quiet.turnStartedAt = date
            plain.turnStartedAt = date
            narrow.turnStartedAt = date
            try await Task.sleep(nanoseconds: 400_000_000)
            try await quiesce(window)
            try snapshot(window, tag: tag, directory: directory)
        }
        defaults.set("Reviewing the campaign objectives and coordinating the next mission", forKey: CustomMessages.thinkingWordsKey)
        try await Task.sleep(nanoseconds: 500_000_000)
        try await quiesce(window)
        try snapshot(window, tag: "custom-long", directory: directory)
        defaults.set("vibing,reticulating", forKey: CustomMessages.thinkingWordsKey)
        var rotatedWordEdges: [Double] = []
        for index in 0..<12 {
            try await Task.sleep(nanoseconds: 250_000_000)
            try await quiesce(window)
            rotatedWordEdges.append(try XCTUnwrap(snapshot(window, tag: "rotating-\(index)", directory: directory)))
        }
        XCTAssertGreaterThan(try XCTUnwrap(rotatedWordEdges.max()) - XCTUnwrap(rotatedWordEdges.min()), 10,
                             "The fixture must actually display both short and long rotating words")
        XCTAssertGreaterThan(HostConstraintStats.snapshot().swallowed, statsBefore.swallowed,
                             "Spacing correction must preserve the real quiet-host guard")
        print("activity-spacing-directory \(directory.path)")
    }

    private func captureWindowImage(_ window: NSWindow) throws -> CGImage {
        typealias Capture = @convention(c) (CGRect, UInt32, UInt32, UInt32) -> Unmanaged<CGImage>?
        guard let symbol = dlsym(UnsafeMutableRawPointer(bitPattern: -2), "CGWindowListCreateImage") else {
            throw XCTSkip("Own-window capture unavailable; no permission requested")
        }
        let capture = unsafeBitCast(symbol, to: Capture.self)
        return try XCTUnwrap(capture(.null, CGWindowListOption.optionIncludingWindow.rawValue,
                                     CGWindowID(window.windowNumber), CGWindowImageOption.boundsIgnoreFraming.rawValue)?.takeRetainedValue())
    }

    /// Wait for the window's actual rendered content to quiesce before
    /// capturing, rather than trusting a fixed sleep to have been long
    /// enough. Every state mutation this test makes (a busy flip, a new
    /// `turnStartedAt`, a `defaults.set`) reaches the screen only through an
    /// async chain this Task's own sleep does not bound: SwiftUI re-render ->
    /// NSHostingView layout -> real window-server compositing. Under heavy
    /// host load that chain can still be in flight once a fixed duration
    /// elapses, so poll the actual captured ink to quiescence (unchanged
    /// across consecutive probes) instead of guessing a duration. This is
    /// additive -- the original nominal delay before each call is kept as a
    /// floor, preserving each checkpoint's intended timing; this only adds a
    /// generous, bounded wait for the render to have actually landed. It
    /// never forces convergence toward any particular value, so it is safe
    /// even for the rotating-word loop, which deliberately samples across
    /// time: a capture that is already settled when probed returns at once.
    private func quiesce(_ window: NSWindow, timeout: TimeInterval = 5.0) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        var last: String?
        var stableTicks = 0
        while Date() < deadline {
            let image = try captureWindowImage(window)
            let probe = try inkGeometry(image, row: 0)
            if probe == last {
                stableTicks += 1
                if stableTicks >= 3 { return }
            } else {
                stableTicks = 0
            }
            last = probe
            try await Task.sleep(nanoseconds: 30_000_000)
        }
    }

    @discardableResult
    private func snapshot(_ window: NSWindow, tag: String, directory: URL) throws -> Double? {
        let image = try captureWindowImage(window)
        let data = try XCTUnwrap(NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:]))
        try data.write(to: directory.appendingPathComponent("\(tag).png"))
        let quiet = try inkGeometry(image, row: 0)
        let plain = try inkGeometry(image, row: 1)
        let narrow = try inkGeometry(image, row: 2)
        print("activity-spacing \(tag) quiet=\(quiet) plain=\(plain) narrow=\(narrow)")
        if tag != "idle" {
            for metrics in [quiet, plain, narrow] {
                let gap = try XCTUnwrap(metric("inkGap", in: metrics), "Word and clock must remain visibly separated: \(tag)")
                XCTAssertTrue((6...11).contains(gap), "Settled visible gap must remain bounded: \(tag), \(metrics)")
            }
            XCTAssertLessThanOrEqual(try XCTUnwrap(metric("clockInkRight", in: narrow)), 182,
                                     "Complete hour clock must stay inside the narrow pane's trailing inset")
            let plainClockWidth = try XCTUnwrap(metric("clockInkRight", in: plain)) - XCTUnwrap(metric("clockInkLeft", in: plain))
            for metrics in [quiet, narrow] {
                let clockWidth = try XCTUnwrap(metric("clockInkRight", in: metrics)) - XCTUnwrap(metric("clockInkLeft", in: metrics))
                XCTAssertEqual(clockWidth, plainClockWidth, accuracy: 1,
                               "Quiet and narrow panes must paint the full clock, not merely a contained fragment")
            }
        }
        if tag == "custom-long" {
            for metrics in [quiet, plain, narrow] {
                XCTAssertLessThanOrEqual(try XCTUnwrap(metric("wordInkHeight", in: metrics)), 16,
                                         "Custom activity words must remain a single line, not displace the clock")
            }
        }
        return metric("wordInkRight", in: quiet)
    }

    private func inkGeometry(_ image: CGImage, row: Int) throws -> String {
        let scale = CGFloat(image.width) / 1260
        let originY = CGFloat(row) * 210 * scale
        let crop = try XCTUnwrap(image.cropping(to: CGRect(x: 0, y: originY, width: CGFloat(image.width), height: 210 * scale)))
        let rowBytes = crop.width * 4
        let context = try XCTUnwrap(CGContext(data: nil, width: crop.width, height: crop.height,
                                              bitsPerComponent: 8, bytesPerRow: rowBytes,
                                              space: CGColorSpaceCreateDeviceRGB(),
                                              bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue | CGBitmapInfo.byteOrder32Big.rawValue))
        context.draw(crop, in: CGRect(x: 0, y: 0, width: crop.width, height: crop.height))
        let bytes = try XCTUnwrap(context.data).assumingMemoryBound(to: UInt8.self)
        var columns: [Int] = []
        var wordMinY = crop.height
        var wordMaxY = -1
        var captureBoundaryExcluded = false
        for x in Int(80 * scale)..<crop.width {
            var visible = false
            var maximumIntensity: UInt8 = 0
            var touchesBoundary = false
            for y in 0..<crop.height {
                let intensity = bytes[y * rowBytes + x * 4]
                maximumIntensity = max(maximumIntensity, intensity)
                if intensity >= 8 {
                    visible = true
                    if y == 0 || y == crop.height - 1 { touchesBoundary = true }
                }
                // Secondary word ink is brighter than the tertiary clock.
                if intensity >= 96 { wordMinY = min(wordMinY, y); wordMaxY = max(wordMaxY, y) }
            }
            // Measured WindowServer capture-outline artifact, not text ink.
            // Never suppress a bright edge, an interior component or a glyph
            // wholly inside the row. Unknown shapes remain invalid below.
            if x > 0, x == crop.width - 1, visible, maximumIntensity <= 15, touchesBoundary,
               (0..<crop.height).allSatisfy({ bytes[$0 * rowBytes + (x - 1) * 4] < 8 }) {
                captureBoundaryExcluded = true
            } else if visible { columns.append(x) }
        }
        guard let first = columns.first else { return "blank" }
        var groups: [ClosedRange<Int>] = []
        var groupStart = first
        var previous = first
        for column in columns.dropFirst() {
            if column - previous > Int(20 * scale) { groups.append(groupStart...previous); groupStart = column }
            previous = column
        }
        groups.append(groupStart...previous)
        guard groups.count == 2, let clock = groups.last else { return "groups=\(groups)" }
        let word = groups[groups.count - 2]
        let gap = CGFloat(clock.lowerBound - word.upperBound - 1) / (3 * scale)
        let clockLeft = CGFloat(clock.lowerBound) / (3 * scale)
        let clockRight = CGFloat(clock.upperBound) / (3 * scale)
        let wordRight = CGFloat(word.upperBound) / (3 * scale)
        let wordHeight = CGFloat(max(0, wordMaxY - wordMinY + 1)) / (3 * scale)
        return "wordInkRight=\(wordRight),clockInkLeft=\(clockLeft),clockInkRight=\(clockRight),inkGap=\(gap),wordInkHeight=\(wordHeight),groups=\(groups),captureBoundaryExcluded=\(captureBoundaryExcluded)"
    }

    private func metric(_ name: String, in metrics: String) -> Double? {
        guard let range = metrics.range(of: "\(name)=") else { return nil }
        return Double(metrics[range.upperBound...].prefix { $0 != "," })
    }
}

private struct ActivitySpacingHost: NSViewRepresentable {
    let chat: CommandemChat
    let defaults: UserDefaults
    let quiet: Bool

    func makeNSView(context: Context) -> NSHostingView<AnyView> {
        let view = AnyView(ReplyingIndicatorBar(chat: chat)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color.black)
            .defaultAppStorage(defaults)
            .environment(\.colorScheme, .dark))
        let host: NSHostingView<AnyView> = quiet ? CountingHostingView(rootView: view) : NSHostingView(rootView: view)
        host.translatesAutoresizingMaskIntoConstraints = false
        host.sizingOptions = []
        host.setContentHuggingPriority(.defaultLow, for: .horizontal)
        host.setContentHuggingPriority(.defaultLow, for: .vertical)
        host.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        host.setContentCompressionResistancePriority(.defaultLow, for: .vertical)
        return host
    }
    func updateNSView(_ host: NSHostingView<AnyView>, context: Context) {}
}

import XCTest
import SwiftUI
import AppKit
import Darwin
@testable import CommandemMenuBar

// Matched actual-source controls retain passive spacing evidence and reject
// the reproduced quiet-host rotation overlap and multiline custom-word row.
@MainActor
final class ActivityIndicatorSpacingTests: XCTestCase {
    func testMountedActivityWordsStayAdjacentToCompleteClocks() async throws {
        guard HostConstraintStats.quiet else { throw XCTSkip("Requires default constraint-quiet host") }
        let suiteName = "commandem-spacing-test-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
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
        let window = NSWindow(contentRect: NSRect(x: 40, y: 40, width: 1260, height: 630),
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
        window.orderFrontRegardless()
        defer { quiet.busy = false; plain.busy = false; narrow.busy = false; window.orderOut(nil); window.close() }
        try await Task.sleep(nanoseconds: 400_000_000)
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
            try snapshot(window, tag: tag, directory: directory)
        }
        defaults.set("reticulating", forKey: CustomMessages.thinkingWordsKey)
        try await Task.sleep(nanoseconds: 500_000_000)
        try snapshot(window, tag: "long-settled", directory: directory)
        defaults.set("vibing", forKey: CustomMessages.thinkingWordsKey)
        for (delay, tag) in [(100_000_000, "long-to-short-100ms"), (400_000_000, "long-to-short-500ms"),
                             (700_000_000, "long-to-short-1200ms")] {
            try await Task.sleep(nanoseconds: UInt64(delay))
            try snapshot(window, tag: tag, directory: directory)
        }
        defaults.set("  vibing  ", forKey: CustomMessages.thinkingWordsKey)
        try await Task.sleep(nanoseconds: 300_000_000)
        try snapshot(window, tag: "trimmed-custom", directory: directory)
        for (seconds, tag) in [(605.0, "minutes"), (3665.0, "hours"), (36005.0, "long-hours")] {
            let date = Date().addingTimeInterval(-seconds)
            quiet.turnStartedAt = date
            plain.turnStartedAt = date
            narrow.turnStartedAt = date
            try await Task.sleep(nanoseconds: 400_000_000)
            try snapshot(window, tag: tag, directory: directory)
        }
        defaults.set("Reviewing the campaign objectives and coordinating the next mission", forKey: CustomMessages.thinkingWordsKey)
        try await Task.sleep(nanoseconds: 500_000_000)
        try snapshot(window, tag: "custom-long", directory: directory)
        defaults.set("vibing,reticulating", forKey: CustomMessages.thinkingWordsKey)
        var rotatedWordEdges: [Double] = []
        for index in 0..<12 {
            try await Task.sleep(nanoseconds: 250_000_000)
            rotatedWordEdges.append(try XCTUnwrap(snapshot(window, tag: "rotating-\(index)", directory: directory)))
        }
        XCTAssertGreaterThan(try XCTUnwrap(rotatedWordEdges.max()) - XCTUnwrap(rotatedWordEdges.min()), 10,
                             "The fixture must actually display both short and long rotating words")
        XCTAssertGreaterThan(HostConstraintStats.snapshot().swallowed, statsBefore.swallowed,
                             "Spacing correction must preserve the real quiet-host guard")
        print("activity-spacing-directory \(directory.path)")
    }

    @discardableResult
    private func snapshot(_ window: NSWindow, tag: String, directory: URL) throws -> Double? {
        typealias Capture = @convention(c) (CGRect, UInt32, UInt32, UInt32) -> Unmanaged<CGImage>?
        guard let symbol = dlsym(UnsafeMutableRawPointer(bitPattern: -2), "CGWindowListCreateImage") else {
            throw XCTSkip("Own-window capture unavailable; no permission requested")
        }
        let capture = unsafeBitCast(symbol, to: Capture.self)
        let image = try XCTUnwrap(capture(.null, CGWindowListOption.optionIncludingWindow.rawValue,
                                         CGWindowID(window.windowNumber), CGWindowImageOption.boundsIgnoreFraming.rawValue)?.takeRetainedValue())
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
        for x in Int(80 * scale)..<crop.width {
            var visible = false
            for y in 0..<crop.height {
                let intensity = bytes[y * rowBytes + x * 4]
                if intensity >= 8 { visible = true }
                // Secondary word ink is brighter than the tertiary clock.
                if intensity >= 96 { wordMinY = min(wordMinY, y); wordMaxY = max(wordMaxY, y) }
            }
            if visible { columns.append(x) }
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
        guard groups.count >= 2, let clock = groups.last else { return "groups=\(groups)" }
        let word = groups[groups.count - 2]
        let gap = CGFloat(clock.lowerBound - word.upperBound - 1) / (3 * scale)
        let clockLeft = CGFloat(clock.lowerBound) / (3 * scale)
        let clockRight = CGFloat(clock.upperBound) / (3 * scale)
        let wordRight = CGFloat(word.upperBound) / (3 * scale)
        let wordHeight = CGFloat(max(0, wordMaxY - wordMinY + 1)) / (3 * scale)
        return "wordInkRight=\(wordRight),clockInkLeft=\(clockLeft),clockInkRight=\(clockRight),inkGap=\(gap),wordInkHeight=\(wordHeight),groups=\(groups)"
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

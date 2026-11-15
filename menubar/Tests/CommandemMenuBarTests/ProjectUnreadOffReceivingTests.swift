import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Actual owned rows, not a replacement swatch/leaf preview. The Vivid row
/// locates the existing accent capsule; Off is inspected in that same rectangle.
@MainActor
final class ProjectUnreadOffReceivingTests: XCTestCase {
    private struct Paint { let image: NSBitmapImageRep; let labels: [String]; let accent: CGRect? }
    private struct Pixel: Hashable { let x: Int; let y: Int }
    private enum Invalid: Error { case row }
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private let accent = NSColor(srgbRed: 0.8, green: 0.1, blue: 0.8, alpha: 1)
    private func labels(_ root: NSView) -> [String] {
        var queue: [Any] = [root], seen: Set<ObjectIdentifier> = [], values: [String] = []
        while !queue.isEmpty, seen.count < 512 {
            let object = queue.removeFirst() as AnyObject
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let accessible = object as? any NSAccessibilityProtocol {
                if let value = accessible.accessibilityLabel() { values.append(value) }
                queue += accessible.accessibilityChildren() ?? []
            } else {
                if let value = object.accessibilityLabel?() { values.append(value) }
                queue += object.accessibilityChildren?() ?? []
            }
            if let view = object as? NSView { queue += view.subviews }
        }
        XCTAssertTrue(queue.isEmpty, "INSTRUMENT_INVALID: owned row AX traversal exceeded its finite bound")
        return values
    }
    private func colour(_ image: NSBitmapImageRep, _ x: Int, _ y: Int) throws -> NSColor {
        try XCTUnwrap(image.colorAt(x: x, y: y)?.usingColorSpace(.sRGB))
    }
    private func purple(_ c: NSColor) -> Bool {
        c.redComponent > 0.55 && c.greenComponent < 0.35 && c.blueComponent > 0.55
    }
    private func render(compact: Bool, dark: Bool, level: ChatColourLevel, count: Int) async throws -> Paint {
        TestPrefsOverride.defaults.set(level.rawValue, forKey: TranscriptLookPrefs.colourKey)
        let width: CGFloat = compact ? 58 : 258, side: CGFloat = compact ? 28 : 18
        let avatar = ProjectAvatar(colorHex: "0000FF", monogram: "H", size: side)
        let row: AnyView = compact
            ? AnyView(CompactProjectRow(name: "Owned", detail: "Fixture", dotColor: .red,
                statusText: "idle", terminalLive: false, boardUnread: count, avatar: avatar))
            : AnyView(ProjectRow(name: "Owned", detail: "Fixture", dotColor: .red,
                statusText: "idle", boardUnread: count, avatar: avatar))
        let host = NSHostingView(rootView: row.defaultAppStorage(TestPrefsOverride.defaults)
            .accentColor(Color(nsColor: accent)).frame(width: width, height: 64)
            .background(dark ? Color.black : Color.white)
            .environment(\.colorScheme, dark ? .dark : .light))
        host.frame = CGRect(x: 0, y: 0, width: width, height: 64)
        let window = Window(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.setFrameOrigin(NSPoint(x: -30000, y: -30000)); window.contentView = host; window.orderBack(nil)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let deadline = ContinuousClock.now.advanced(by: .seconds(2))
        var lastReceipt = "no bitmap"
        var lastImage: NSBitmapImageRep?
        while ContinuousClock.now < deadline {
            host.layoutSubtreeIfNeeded()
            if let image = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(width * 4), pixelsHigh: 256,
                bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) {
                image.size = host.bounds.size
                window.effectiveAppearance.performAsCurrentDrawingAppearance { host.cacheDisplay(in: host.bounds, to: image) }
                var blue = 0, accentBounds: CGRect?
                for y in 0..<image.pixelsHigh { for x in 0..<image.pixelsWide {
                    let c = try colour(image, x, y)
                    if c.blueComponent > 0.7 && c.redComponent < 0.25 && c.greenComponent < 0.4 { blue += 1 }
                    if purple(c) {
                        let pixel = CGRect(x: x, y: y, width: 1, height: 1)
                        accentBounds = accentBounds.map { $0.union(pixel) } ?? pixel
                    }
                } }
                let nativeLabels = labels(host)
                // Compact exposes the raw count on its row label. Expanded
                // intentionally combines/overrides child AX in current product;
                // do not invent a new AX guarantee merely for the fixture.
                let rowSeen = nativeLabels.contains { $0.contains("Owned") }
                let countSeen = !compact || count == 0 || nativeLabels.contains { $0.contains("\(count) unread board message") }
                let opaque = WindowSelfCapture.opaqueSampleFraction(image)
                lastImage = image
                lastReceipt = "compact=\(compact) dark=\(dark) level=\(level.rawValue) count=\(count) blue=\(blue) requiredBlue=\(Int(side * side * 4)) rowSeen=\(rowSeen) countSeen=\(countSeen) opaque=\(opaque) nativeLabels=\(Array(nativeLabels.prefix(24))) host=\(NSStringFromRect(host.bounds)) window=\(NSStringFromRect(window.frame))"
                // No accent-colour admission: the treatment must be free to remove it at Off.
                if blue > Int(side * side * 4), opaque >= 0.95 {
                    XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
                    return Paint(image: image, labels: nativeLabels, accent: accentBounds)
                }
            }
            try await Task.sleep(for: .milliseconds(20))
        }
        if let lastImage, let data = lastImage.representation(using: .png, properties: [:]) {
            let url = FileManager.default.temporaryDirectory.appendingPathComponent("unread-fixture-" + UUID().uuidString + ".png")
            try data.write(to: url, options: .withoutOverwriting)
            print("UNREAD_FIXTURE_PAINT " + url.path)
        }
        print("UNREAD_FIXTURE_ADMISSION " + lastReceipt)
        XCTFail("INSTRUMENT_INVALID: actual owned row must paint its known avatar and opaque ground")
        throw Invalid.row
    }
    private func dominant(_ image: NSBitmapImageRep, in rect: CGRect) throws -> NSColor {
        var histogram: [String: (Int, NSColor)] = [:]
        let inner = rect.insetBy(dx: 2, dy: 2)
        for y in Int(inner.minY)..<Int(inner.maxY) { for x in Int(inner.minX)..<Int(inner.maxX) {
            let c = try colour(image, x, y)
            let key = "\(Int((c.redComponent * 255).rounded()))/\(Int((c.greenComponent * 255).rounded()))/\(Int((c.blueComponent * 255).rounded()))"
            let old = histogram[key]?.0 ?? 0; histogram[key] = (old + 1, c)
        } }
        let value = try XCTUnwrap(histogram.values.max { $0.0 < $1.0 })
        XCTAssertGreaterThan(value.0, 12, "INSTRUMENT_INVALID: actual unread capsule needs an opaque interior")
        return value.1
    }
    private func distance(_ one: NSColor, _ two: NSColor) -> CGFloat {
        abs(one.redComponent - two.redComponent) + abs(one.greenComponent - two.greenComponent)
            + abs(one.blueComponent - two.blueComponent)
    }
    /// Foreground pixels differ from the measured pill fill. Remove components
    /// touching the rectangle edge, which are the outside rounded corners.
    private func glyphs(_ image: NSBitmapImageRep, in rect: CGRect, fill: NSColor) throws -> Set<Pixel> {
        let minX = Int(rect.minX), maxX = Int(rect.maxX), minY = Int(rect.minY), maxY = Int(rect.maxY)
        var candidates: Set<Pixel> = []
        for y in minY..<maxY { for x in minX..<maxX {
            if distance(try colour(image, x, y), fill) > 0.4 { candidates.insert(Pixel(x: x, y: y)) }
        } }
        var queue = Array(candidates.filter { $0.x == minX || $0.x == maxX - 1 || $0.y == minY || $0.y == maxY - 1 })
        var edge = Set(queue), index = 0
        while index < queue.count {
            let p = queue[index]; index += 1
            for n in [Pixel(x: p.x - 1, y: p.y), Pixel(x: p.x + 1, y: p.y), Pixel(x: p.x, y: p.y - 1), Pixel(x: p.x, y: p.y + 1)] {
                if candidates.contains(n), edge.insert(n).inserted { queue.append(n) }
            }
        }
        return candidates.subtracting(edge)
    }
    func testActualOffUnreadCapsulesAreNeutralAndKeepTheirCountAtBothDensitiesAndAppearances() async throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        ThemeStore.verificationOverride = nil
        XCTAssertEqual(cappedBadgeCount(1), "1"); XCTAssertEqual(cappedBadgeCount(9), "9")
        XCTAssertEqual(cappedBadgeCount(17), "9+")
        for dark in [false, true] { for compact in [false, true] {
            let vivid = try await render(compact: compact, dark: dark, level: .vivid, count: 17)
            let rect = try XCTUnwrap(vivid.accent, "INSTRUMENT_INVALID: current accent capsule must really paint")
            let vividFill = try dominant(vivid.image, in: rect)
            XCTAssertTrue(purple(vividFill), "INSTRUMENT_INVALID: do not mistake text/row background for the unread capsule")
            let off = try await render(compact: compact, dark: dark, level: .off, count: 17)
            let fill = try dominant(off.image, in: rect)
            let channels = [fill.redComponent, fill.greenComponent, fill.blueComponent]
            XCTAssertLessThanOrEqual(try XCTUnwrap(channels.max()) - (try XCTUnwrap(channels.min())), 0.025,
                "Actual Off numeric unread capsule is still accent-coloured")
            // The owned offscreen SwiftUI host publishes no native AX nodes
            // on this toolchain. Pin the real formatter and its source join;
            // never invent native publication from a raster or hidden swatch.
            if compact {
                let row = CompactProjectRow(name: "Owned", detail: "Fixture", dotColor: .red,
                    statusText: "idle", terminalLive: false, boardUnread: 17,
                    avatar: ProjectAvatar(colorHex: "0000FF", monogram: "H", size: 28))
                XCTAssertTrue(row.accessibilityDescriptionForTesting.contains("17 unread board messages"))
            }
            let oldGlyphs = try glyphs(vivid.image, in: rect, fill: vividFill)
            let newGlyphs = try glyphs(off.image, in: rect, fill: fill)
            XCTAssertGreaterThan(oldGlyphs.count, 8, "INSTRUMENT_INVALID: the actual capped count must paint")
            XCTAssertGreaterThan(newGlyphs.count, 8, "Neutral must not mean hiding the unread number")
            let overlap = Double(oldGlyphs.intersection(newGlyphs).count) / Double(max(1, oldGlyphs.union(newGlyphs).count))
            XCTAssertGreaterThanOrEqual(overlap, 0.82, "changing only paint must preserve count glyphs, font and placement")
            let core = try XCTUnwrap(newGlyphs.max { a, b in
                let ca = off.image.colorAt(x: a.x, y: a.y) ?? .clear
                let cb = off.image.colorAt(x: b.x, y: b.y) ?? .clear
                return TranscriptContrast.ratio(ca, fill) < TranscriptContrast.ratio(cb, fill)
            })
            XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(try colour(off.image, core.x, core.y), fill), 4.5,
                "the actual count needs text contrast on its neutral capsule")
        } }
    }
    func testActualOtherLevelsKeepTheExistingAccentCountAndZeroStaysAbsent() async throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        ThemeStore.verificationOverride = nil
        for compact in [false, true] {
            let reference = try await render(compact: compact, dark: false, level: .vivid, count: 17)
            let rect = try XCTUnwrap(reference.accent)
            let expected = try dominant(reference.image, in: rect)
            for level in [ChatColourLevel.calm, .balanced] {
                let actual = try await render(compact: compact, dark: false, level: level, count: 17)
                XCTAssertEqual(actual.accent, reference.accent, "non-Off geometry is unchanged")
                XCTAssertLessThanOrEqual(distance(try dominant(actual.image, in: rect), expected), 0.01)
                if compact {
                    let row = CompactProjectRow(name: "Owned", detail: "Fixture", dotColor: .red,
                        statusText: "idle", terminalLive: false, boardUnread: 17,
                        avatar: ProjectAvatar(colorHex: "0000FF", monogram: "H", size: 28))
                    XCTAssertTrue(row.accessibilityDescriptionForTesting.contains("17 unread board messages"))
                }
            }
            var zeroReference: Paint?
            for level in [ChatColourLevel.vivid, .off] {
                let empty = try await render(compact: compact, dark: false, level: level, count: 0)
                XCTAssertNil(empty.accent, "zero unread has no numeric badge")
                if compact { XCTAssertFalse(empty.labels.contains { $0.contains("unread board message") }) }
                if let zeroReference {
                    var changed = 0
                    for y in 0..<empty.image.pixelsHigh { for x in 0..<empty.image.pixelsWide {
                        if distance(try colour(empty.image, x, y), try colour(zeroReference.image, x, y)) > 0.03 { changed += 1 }
                    } }
                    XCTAssertLessThanOrEqual(changed, 2, "Off must not invent an otherwise invisible neutral zero badge")
                } else { zeroReference = empty }
            }
        }
    }
    func testNumericBadgeReadsColourOnlyInItsSmallLeafAndBothRowsUseIt() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar")
        let leaf = try String(contentsOf: root.appendingPathComponent("ProjectUnreadBadge.swift"), encoding: .utf8)
        let window = try String(contentsOf: root.appendingPathComponent("CommandemWindow.swift"), encoding: .utf8)
        XCTAssertTrue(leaf.contains("@AppStorage(TranscriptLookPrefs.colourKey)"))
        XCTAssertFalse(window.contains("@AppStorage(TranscriptLookPrefs.colourKey)"))
        XCTAssertTrue(window.contains(".accessibilityLabel(accessibilityDescription)"))
        XCTAssertEqual(window.components(separatedBy: "ProjectUnreadBadge(count: boardUnread, density:").count - 1, 2)
        XCTAssertEqual(leaf.components(separatedBy: "Text(text)").count - 1, 2)
        XCTAssertTrue(leaf.contains("var maximum: Int? = 9"), "Existing unread callers retain their cap")
        XCTAssertTrue(leaf.contains("maximum.map { cappedBadgeCount(count, max: $0) } ?? String(count)"))
        XCTAssertTrue(window.contains(".accessibilityLabel(\"\\(boardUnread) unread board messages\")"),
            "the expanded caller keeps its existing uncapped semantic label")
    }
}

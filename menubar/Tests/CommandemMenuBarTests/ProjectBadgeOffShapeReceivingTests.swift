import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Actual row receiving via the same private preference route production uses.
/// No fixture paints neutral ink or supplies a separate form override.
@MainActor
final class ProjectBadgeOffShapeReceivingTests: XCTestCase {
    private struct Paint {
        let image: NSBitmapImageRep
        let blue: CGRect
        let badge: CGRect
    }
    private enum Invalid: Error { case paint }
    private func isBlue(_ colour: NSColor) -> Bool {
        colour.blueComponent > 0.7 && colour.redComponent < 0.25 && colour.greenComponent < 0.4
    }
    private func render(compact: Bool, status: String, output: URL, dark: Bool = false) async throws -> Paint {
        let width: CGFloat = compact ? 58 : 258
        let side: CGFloat = compact ? 28 : 18
        let avatar = ProjectAvatar(colorHex: "0000FF", monogram: "H", size: side)
        let content: AnyView = compact
            ? AnyView(CompactProjectRow(name: "Owned", detail: "Fixture", dotColor: .red,
                statusText: status, terminalLive: false, boardUnread: 0, avatar: avatar))
            : AnyView(ProjectRow(name: "Owned", detail: "Fixture", dotColor: .red,
                statusText: status, avatar: avatar))
        let host = NSHostingView(rootView: content
            .defaultAppStorage(TestPrefsOverride.defaults)
            .frame(width: width, height: 64).background(dark ? Color.black : Color.white)
            .environment(\.colorScheme, dark ? .dark : .light))
        host.frame = CGRect(x: 0, y: 0, width: width, height: 64)
        let window = NSWindow(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let deadline = ContinuousClock.now.advanced(by: .seconds(2))
        while ContinuousClock.now < deadline {
            host.layoutSubtreeIfNeeded()
            if let image = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(width * 4), pixelsHigh: 256,
                bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) {
                image.size = host.bounds.size
                window.effectiveAppearance.performAsCurrentDrawingAppearance { host.cacheDisplay(in: host.bounds, to: image) }
                var blue: CGRect?
                for y in 0..<image.pixelsHigh { for x in 0..<image.pixelsWide {
                    guard let c = image.colorAt(x: x, y: y)?.usingColorSpace(.sRGB), c.alphaComponent > 0.95,
                          isBlue(c) else { continue }
                    let pixel = CGRect(x: x, y: y, width: 1, height: 1)
                    blue = blue.map { $0.union(pixel) } ?? pixel
                } }
                if let blue, blue.width / 4 >= side * 0.9,
                   WindowSelfCapture.opaqueSampleFraction(image) >= 0.95 {
                    let icon = blue.applying(CGAffineTransform(scaleX: 0.25, y: 0.25))
                    let badge = IconStatusBadgeGeometry.frame(on: icon, flipped: true)
                        .applying(CGAffineTransform(scaleX: 4, y: 4))
                    if let data = image.representation(using: .png, properties: [:]) {
                        let file = output.appendingPathComponent((compact ? "compact" : "expanded") + (dark ? "-dark-" : "-light-") + status.replacingOccurrences(of: " ", with: "-") + ".png")
                        try data.write(to: file, options: .withoutOverwriting)
                        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
                    }
                    return Paint(image: image, blue: blue, badge: badge)
                }
            }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTFail("INSTRUMENT_INVALID: actual private owned row did not paint its known avatar and opaque ground")
        throw Invalid.paint
    }
    private func centre(_ paint: Paint) throws -> NSColor {
        try XCTUnwrap(paint.image.colorAt(x: Int(paint.badge.midX), y: Int(paint.badge.midY))?.usingColorSpace(.sRGB))
    }
    private func distance(_ one: NSColor, _ two: NSColor) -> CGFloat {
        abs(one.redComponent - two.redComponent) + abs(one.greenComponent - two.greenComponent)
            + abs(one.blueComponent - two.blueComponent)
    }
    private func badgeDifference(_ a: Paint, _ b: Paint) throws -> Int {
        XCTAssertEqual(a.blue, b.blue, "INSTRUMENT_INVALID: state shape must not move the avatar")
        var changed = 0
        let region = a.badge.insetBy(dx: -3, dy: -3).intersection(CGRect(x: 0, y: 0, width: a.image.pixelsWide, height: a.image.pixelsHigh))
        for y in Int(region.minY)..<Int(region.maxY) { for x in Int(region.minX)..<Int(region.maxX) {
            let one = try XCTUnwrap(a.image.colorAt(x: x, y: y)?.usingColorSpace(.sRGB))
            let two = try XCTUnwrap(b.image.colorAt(x: x, y: y)?.usingColorSpace(.sRGB))
            if abs(one.redComponent - two.redComponent) + abs(one.greenComponent - two.greenComponent)
                + abs(one.blueComponent - two.blueComponent) > 0.1 { changed += 1 }
        } }
        return changed
    }
    func testActualOffRowsKeepNeedsYouSolidAndWorkingHollowAtBothDensities() async throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        ThemeStore.verificationOverride = nil
        TestPrefsOverride.defaults.set("off", forKey: TranscriptLookPrefs.colourKey)
        let output = FileManager.default.temporaryDirectory.appendingPathComponent("owned-off-rows-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        for compact in [false, true] {
            let idle = try await render(compact: compact, status: "idle", output: output)
            let active = try await render(compact: compact, status: "active", output: output)
            let needs = try await render(compact: compact, status: "needs attention", output: output)
            let waiting = try await render(compact: compact, status: "waiting for input", output: output)
            // The existing offset can put the badge centre outside the
            // avatar's rounded corner. Compare the ACTUAL idle pixels there;
            // do not assume that location is blue or even inside the avatar.
            let idleCentre = try centre(idle)
            XCTAssertLessThanOrEqual(distance(try centre(active), idleCentre), 0.06,
                "Off working is hollow at the exact idle-reference location")
            XCTAssertGreaterThan(distance(try centre(needs), idleCentre), 0.1,
                "Needs-you stays visibly solid at Off")
            XCTAssertGreaterThan(distance(try centre(waiting), idleCentre), 0.1,
                "Waiting for input uses existing needs-you priority")
            XCTAssertGreaterThan(try badgeDifference(active, idle), 8, "Hiding the working badge is not a hollow ring")
            XCTAssertGreaterThan(try badgeDifference(needs, idle), 8)
            XCTAssertGreaterThan(try badgeDifference(waiting, idle), 8)
            XCTAssertEqual(active.badge, needs.badge, "Form changes no reference geometry or position")
        }
    }
    func testActualCalmRowsPreserveTheCurrentSolidTreatment() async throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        ThemeStore.verificationOverride = nil
        TestPrefsOverride.defaults.set("calm", forKey: TranscriptLookPrefs.colourKey)
        let output = FileManager.default.temporaryDirectory.appendingPathComponent("owned-calm-rows-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        for compact in [false, true] {
            let idle = try await render(compact: compact, status: "idle", output: output)
            let active = try await render(compact: compact, status: "active", output: output)
            let needs = try await render(compact: compact, status: "needs attention", output: output)
            let idleCentre = try centre(idle)
            XCTAssertGreaterThan(distance(try centre(active), idleCentre), 0.1)
            XCTAssertGreaterThan(distance(try centre(needs), idleCentre), 0.1)
            XCTAssertEqual(active.badge, needs.badge)
        }
    }
    func testActualOffRowNeedsYouInkIsMonochromeInBothAppearances() async throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        ThemeStore.verificationOverride = nil
        TestPrefsOverride.defaults.set("off", forKey: TranscriptLookPrefs.colourKey)
        let output = FileManager.default.temporaryDirectory.appendingPathComponent("owned-off-neutral-rows-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        for dark in [false, true] {
            for compact in [false, true] {
                let needs = try await render(compact: compact, status: "needs attention", output: output, dark: dark)
                let ink = try centre(needs)
                XCTAssertGreaterThanOrEqual(ink.alphaComponent, 0.95)
                let channels = [ink.redComponent, ink.greenComponent, ink.blueComponent]
                XCTAssertLessThanOrEqual(try XCTUnwrap(channels.max()) - (try XCTUnwrap(channels.min())), 0.025,
                    "The actual SwiftUI leaf must neutralize Off badge ink, not only native tab icons")
            }
        }
    }
}

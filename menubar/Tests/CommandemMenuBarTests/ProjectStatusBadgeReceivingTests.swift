import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectStatusBadgeReceivingTests: XCTestCase {
    private struct Sample {
        let red: CGRect?
        let blue: CGRect?
        let scale: CGFloat
    }
    private enum FixtureFailure: Error { case noAvatarPaint }

    private func bounds(_ rep: NSBitmapImageRep, matching predicate: (NSColor) -> Bool) -> CGRect? {
        var box: CGRect?
        for y in 0..<rep.pixelsHigh {
            for x in 0..<rep.pixelsWide {
                guard let c = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB),
                      c.alphaComponent > 0.95, predicate(c) else { continue }
                let pixel = CGRect(x: x, y: y, width: 1, height: 1)
                box = box.map { $0.union(pixel) } ?? pixel
            }
        }
        return box
    }

    private func render<V: View>(_ view: V, width: CGFloat, iconSide: CGFloat, requireBlue: Bool = true) async throws -> Sample {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: view
            .frame(width: width, height: 64)
            .background(Color.white)
            .environment(\.colorScheme, .light))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 64)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: .aqua)
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let deadline = ContinuousClock.now.advanced(by: .seconds(2))
        while ContinuousClock.now < deadline {
            host.layoutSubtreeIfNeeded()
            // Independently calibrated: the correct ratio failed at 1x and
            // one 2x phase; 4x recognizes every tested phase and still rejects
            // a wrong fixed9pt badge. Keep the original predicates/tolerances.
            if let image = NSBitmapImageRep(bitmapDataPlanes: nil,
                pixelsWide: Int(width * 4), pixelsHigh: 64 * 4, bitsPerSample: 8,
                samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) {
                image.size = host.bounds.size
                window.effectiveAppearance.performAsCurrentDrawingAppearance { host.cacheDisplay(in: host.bounds, to: image) }
                let scale = CGFloat(image.pixelsWide) / width
                let blue = bounds(image) { $0.blueComponent > 0.7 && $0.redComponent < 0.25 && $0.greenComponent < 0.4 }
                // Independent native red/blue/neutral controls established this mask.
                // Semantic Color.red paints about(.90,.42,.32) in this fixture,
                // so the former absolute green<.35 test rejected known red.
                let red = bounds(image) { $0.redComponent - $0.greenComponent > 0.25
                    && $0.redComponent - $0.blueComponent > 0.25 }
                let text = bounds(image) { $0.redComponent < 0.35 && $0.greenComponent < 0.35 && $0.blueComponent < 0.35 }
                let bodyPainted = requireBlue ? (blue?.width ?? 0) / scale >= iconSide * 0.7 : (text?.width ?? 0) / scale >= 8
                if bodyPainted, WindowSelfCapture.opaqueSampleFraction(image) >= 0.95 {
                    return Sample(red: red, blue: blue, scale: scale)
                }
            }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTFail("INSTRUMENT_INVALID: owned row never painted its known-blue avatar (or actual dark label for the no-avatar arm) and opaque ground")
        throw FixtureFailure.noAvatarPaint
    }

    private func avatar(_ side: CGFloat) -> ProjectAvatar { ProjectAvatar(colorHex: "0000FF", monogram: "H", size: side) }
    private func compact(status: String) -> CompactProjectRow {
        CompactProjectRow(name: "Owned", detail: "Fixture", dotColor: .red,
                          statusText: status, terminalLive: false, boardUnread: 0, avatar: avatar(28))
    }

    func testExpandedAvatarEighteenAndTwentyEightKeepTheActualCompactReferenceRatios() async throws {
        let rail = try await render(compact(status: "active"), width: 58, iconSide: 28)
        let badge28 = try XCTUnwrap(rail.red, "INSTRUMENT_INVALID: actual compact reference did not paint red")
        let avatar28 = try XCTUnwrap(rail.blue)
        guard badge28.width / rail.scale > 6, avatar28.width / rail.scale >= 26 else {
            return XCTFail("INSTRUMENT_INVALID: original28pt avatar/reference badge was not painted")
        }
        for side in [CGFloat(18), 28] {
            for width in [CGFloat(258), 320] {
                let expanded = try await render(ProjectRow(name: "Owned", detail: "Fixture", dotColor: .red,
                                                           statusText: "active", avatar: avatar(side)),
                                                width: width, iconSide: side)
                let badge = try XCTUnwrap(expanded.red, "Actual expanded state must remain visible")
                let icon = try XCTUnwrap(expanded.blue)
                XCTAssertEqual(icon.width / expanded.scale, side, accuracy: 1.5)
                // Ratios of ACTUAL painted shapes, not an assumed9pt mark on every icon.
                XCTAssertEqual(badge.width / icon.width, badge28.width / avatar28.width, accuracy: 0.05)
                XCTAssertEqual(badge.height / icon.height, badge28.height / avatar28.height, accuracy: 0.05)
                XCTAssertEqual((badge.midX - icon.maxX) / icon.width,
                               (badge28.midX - avatar28.maxX) / avatar28.width, accuracy: 0.06)
                XCTAssertEqual((badge.midY - icon.midY) / icon.height,
                               (badge28.midY - avatar28.midY) / avatar28.height, accuracy: 0.06)
            }
        }
    }

    func testSemanticIdleHasNoStatusMarkInCompactOrExpandedRows() async throws {
        let rail = try await render(compact(status: "idle"), width: 58, iconSide: 28)
        XCTAssertNil(rail.red, "Idle must omit the mark, not choose a different colour")
        let expanded = try await render(ProjectRow(name: "Owned", detail: "Fixture", dotColor: .red,
                                                   statusText: "idle", avatar: avatar(18)), width: 258, iconSide: 18)
        XCTAssertNil(expanded.red, "Idle must omit the mark, not choose a different colour")
    }

    func testReusedNilStatusUsesTheExistingCanonicalIdleFallback() async throws {
        // Existing ProjectRow.statusLabel treats an unrecognized legacy colour
        // as idle; omission must follow that same semantic compatibility path.
        let sample = try await render(ProjectRow(name: "Owned", detail: "Fixture", dotColor: .red,
                                                 avatar: avatar(18)), width: 258, iconSide: 18)
        XCTAssertNil(sample.red, "A nil semantic status must respect the existing idle fallback")
    }

    func testReusedRowWithoutAnExplicitAvatarDoesNotLoseItsActiveState() async throws {
        let sample = try await render(ProjectRow(name: "Owned", detail: "Fixture", dotColor: .red,
                                                 statusText: "active"), width: 258, iconSide: 18, requireBlue: false)
        XCTAssertNotNil(sample.red, "A reused row must retain status using the existing ProjectAvatar fallback")
    }
}

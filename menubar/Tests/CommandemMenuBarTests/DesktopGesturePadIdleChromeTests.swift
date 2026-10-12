import AppKit
import XCTest
@testable import CommandemMenuBar

/// The pad strip sits permanently in every pane's bottom safeAreaInset
/// (CommandemWindow.swift) even when the user never enabled gestures and
/// is not practicing. It must not paint visible chrome in that state, only
/// stop painting -- the layout space is a separate, larger change.
@MainActor
final class DesktopGesturePadIdleChromeTests: XCTestCase {
    private func cachedPixel(_ pad: DesktopGesturePadNSView, x: Int, y: Int) throws -> NSColor {
        let bitmap = try XCTUnwrap(pad.bitmapImageRepForCachingDisplay(in: pad.bounds))
        pad.cacheDisplay(in: pad.bounds, to: bitmap)
        return try XCTUnwrap(bitmap.colorAt(x: x, y: y))
    }

    func testIdlePadPaintsNothingWhenDisabledAndNotPracticing() throws {
        let pad = DesktopGesturePadNSView(frame: NSRect(x: 0, y: 0, width: 200, height: 26))
        pad.profile = DesktopGestureProfile(defaults: nil)
        pad.practice = false
        let sample = try cachedPixel(pad, x: 100, y: 13)
        XCTAssertEqual(sample.alphaComponent, 0, "idle pad (disabled, not practicing) must not paint any background")
    }

    func testPracticePadStillPaintsItsBackgroundTint() throws {
        let pad = DesktopGesturePadNSView(frame: NSRect(x: 0, y: 0, width: 200, height: 26))
        pad.profile = DesktopGestureProfile(defaults: nil)
        pad.practice = true
        let sample = try cachedPixel(pad, x: 100, y: 13)
        XCTAssertGreaterThan(sample.alphaComponent, 0, "practice mode must keep its background/hint visible")
    }

    func testEnabledPadStillPaintsItsBackgroundTint() throws {
        let pad = DesktopGesturePadNSView(frame: NSRect(x: 0, y: 0, width: 200, height: 26))
        let profile = DesktopGestureProfile(defaults: nil)
        profile.setEnabled(true)
        pad.profile = profile
        pad.practice = false
        let sample = try cachedPixel(pad, x: 100, y: 13)
        XCTAssertGreaterThan(sample.alphaComponent, 0, "an active (enabled) pad must keep its background tint")
    }
}

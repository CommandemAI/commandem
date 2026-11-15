import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class IconStatusBadgeReceivingTests: XCTestCase {
    private func apply(_ bar: ChatTabBarView, busy: Bool, role: String? = nil, file: String? = nil) {
        bar.apply(items: [.init(id: 0, title: "Owned fixture", agent: "codex", busy: busy,
                               filePath: file, roleID: role)],
                  selected: 0, paneKey: "owned-badge-receiver", accent: .systemBlue,
                  style: .glass, dark: false, canStartDrag: false,
                  onSelect: { _ in }, onClose: { _ in }, closable: { _ in true },
                  onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
    }

    func testRatiosPreserveTheActualTwentyEightPointReference() {
        let reference = IconStatusBadgeGeometry.metrics(for: 28)
        XCTAssertEqual(reference.diameter, 9)
        XCTAssertEqual(reference.ringWidth, 1.5)
        XCTAssertEqual(reference.offset, 2)
        for side in [CGFloat(14), 18, 20, 28] {
            let m = IconStatusBadgeGeometry.metrics(for: side)
            XCTAssertEqual(m.diameter / side, CGFloat(9) / 28, accuracy: 0.0001)
            XCTAssertEqual(m.ringWidth / side, 1.5 / 28, accuracy: 0.0001)
            XCTAssertEqual(m.offset / side, CGFloat(2) / 28, accuracy: 0.0001)
        }
    }

    func testActualBusyChipUsesTheReferenceRatioOnProviderAndRoleIdentities() throws {
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 360, height: 48),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        let content = NSView(frame: NSRect(x: 0, y: 0, width: 360, height: 48))
        let bar = ChatTabBarView(frame: NSRect(x: 8, y: 8, width: 340, height: 34))
        window.contentView = content
        content.addSubview(bar)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        for role in [nil, "developer"] as [String?] {
            apply(bar, busy: true, role: role)
            content.layoutSubtreeIfNeeded()
            let chip = try XCTUnwrap(bar.chipView(for: 0), "INSTRUMENT_INVALID: actual chip did not mount")
            let icon = chip.identityFrameForTesting
            guard icon.width > 0, abs(icon.width - icon.height) < 0.1 else {
                return XCTFail("INSTRUMENT_INVALID: actual square identity has no layout")
            }
            XCTAssertEqual(icon.width, role == nil ? 14 : 20, accuracy: 0.1)
            XCTAssertTrue(chip.workingIndicatorVisibleForTesting)
            let expected = IconStatusBadgeGeometry.frame(on: icon, flipped: chip.isFlipped)
            let actualView = chip.workingIndicatorFrameForTesting
            let actual = try XCTUnwrap(chip.workingIndicatorDrawnPathFrameForTesting,
                                      "INSTRUMENT_INVALID: actual native shape-layer path is unavailable")
            guard actual.width > 0, actual.height > 0 else {
                return XCTFail("INSTRUMENT_INVALID: actual native shape-layer path has no extent")
            }
            // Auto Layout can snap the containing NSView to backing pixels. The
            // shape itself must retain its exact metric diameter and be circular.
            XCTAssertEqual(actual.width, expected.width, accuracy: 0.0001)
            XCTAssertEqual(actual.height, expected.height, accuracy: 0.0001)
            XCTAssertEqual(actual.width, actual.height, accuracy: 0.0001)
            XCTAssertEqual(actual.width / icon.width, CGFloat(9) / 28, accuracy: 0.0001)
            let actualBacking = chip.convertToBacking(actual)
            let expectedBacking = chip.convertToBacking(expected)
            guard actualBacking.width > 0, actualBacking.height > 0 else {
                return XCTFail("INSTRUMENT_INVALID: actual native path backing conversion has no extent")
            }
            // Compare in actual backing coordinates: half one physical pixel,
            // with only floating-point epsilon. This is not a point-based waiver.
            XCTAssertEqual(actualBacking.minX, expectedBacking.minX, accuracy: 0.5001)
            XCTAssertEqual(actualBacking.minY, expectedBacking.minY, accuracy: 0.5001)
            print("NATIVE_BADGE_PATH role=\(role ?? "provider") icon=\(icon) view=\(actualView) path=\(actual) expected=\(expected) actualBacking=\(actualBacking) expectedBacking=\(expectedBacking)")
            XCTAssertTrue(actual.intersects(icon), "The state mark belongs on the identity, not in a separate column")
            if let layer = chip.subviews.compactMap({ $0 as? NativeIconStatusBadge }).first {
                XCTAssertEqual(layer.ringWidthForTesting / icon.width, 1.5 / 28, accuracy: 0.001)
                if let fill = layer.fillColorForTesting,
                   let actualColour = NSColor(cgColor: fill)?.usingColorSpace(.sRGB),
                   let expectedColour = NativeIconStatusColours.resolve(style: .standard, theme: ThemeStore.current, dark: false).ink(.working).usingColorSpace(.sRGB) {
                    XCTAssertEqual(actualColour.redComponent, expectedColour.redComponent, accuracy: 0.0001)
                    XCTAssertEqual(actualColour.greenComponent, expectedColour.greenComponent, accuracy: 0.0001)
                    XCTAssertEqual(actualColour.blueComponent, expectedColour.blueComponent, accuracy: 0.0001)
                    XCTAssertEqual(actualColour.alphaComponent, expectedColour.alphaComponent, accuracy: 0.0001)
                } else { XCTFail("Actual native badge fill is unavailable") }
            } else {
                XCTFail("The actual working mark must use the shared ratio-scaled native layer")
            }
            XCTAssertTrue(chip.accessibilityLabel()?.contains("Working") == true)
            if let close = chip.closeFrameForTesting {
                XCTAssertFalse(actual.intersects(close), "Badge must not cover the independent close target")
                XCTAssertFalse(actualView.intersects(close), "The containing badge view must not cover the independent close target")
            }
        }
    }

    func testActualIdleChatAndFileHaveNoStateMark() throws {
        let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 340, height: 34))
        apply(bar, busy: false)
        bar.layoutSubtreeIfNeeded()
        XCTAssertFalse(try XCTUnwrap(bar.chipView(for: 0)).workingIndicatorVisibleForTesting)
        apply(bar, busy: true, file: "fixture.swift")
        bar.layoutSubtreeIfNeeded()
        XCTAssertFalse(try XCTUnwrap(bar.chipView(for: 0)).workingIndicatorVisibleForTesting)
    }
}

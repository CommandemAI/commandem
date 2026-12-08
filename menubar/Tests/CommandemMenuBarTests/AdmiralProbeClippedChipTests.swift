import AppKit
import XCTest
@testable import CommandemMenuBar

/// Trigger: `make live-snapshots-vm` failed the Admiral click-through in the
/// wide size three times: `button ? owner=ChatTabChipView hit=HoverTextView`.
/// Mechanism: the probe aims at the center of a chip's UNCLIPPED accessibility
/// frame. A chip scrolled out of its tab strip keeps that frame, so the point
/// lies over the transcript beneath, which correctly takes the click. The
/// overlay is not eating anything; the probe aimed at a chip no one can click.
@MainActor
final class AdmiralProbeClippedChipTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
    }

    func testProbeSkipsClippedChipAndAimsPartialChipAtItsVisiblePart() throws {
        _ = NSApplication.shared
        // Equal-width chips fit the old five-tab fixture. Crowd the strip past its floor.
        let width: CGFloat = 180
        let content = NSView(frame: NSRect(x: 0, y: 0, width: width, height: 200))
        let window = OffscreenWindow(contentRect: content.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = content
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let container = ChatTabBarContainerView()
        container.frame = NSRect(x: 0, y: 152, width: width, height: ChatTabBarView.barHeight)
        // The transcript stand-in: a view under the strip that takes any click outside it.
        let below = NSTextView(frame: NSRect(x: 0, y: 0, width: width, height: 200))
        content.addSubview(below)
        content.addSubview(container)
        window.setIsVisible(true)
        let items: [ChatTabStrip.Item] = (0..<12).map { .init(id: $0, title: "Codex Sol \($0)", agent: "codex", busy: false) }
        container.apply(items: items, selected: 0, paneKey: "probe-clip", accent: .systemPurple, style: .glass, dark: true,
                        canStartDrag: false, onSelect: { _ in }, onClose: { _ in }, onAdd: {}, closable: { _ in true },
                        onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
        content.layoutSubtreeIfNeeded()
        container.layoutSubtreeIfNeeded()

        let chips = (0..<12).compactMap { container.bar.chipView(for: $0) }
        XCTAssertEqual(chips.count, 12)
        var sawClipped = false
        for chip in chips {
            let frame = chip.convert(chip.bounds, to: content)
            let point = LiveSnapshot.admiralProbePoint(frame: frame, owner: chip, root: content)
            let center = CGPoint(x: frame.midX, y: frame.midY)
            let real = content.hitTest(content.convert(center, to: content.superview))
            let centerHitsChip = real === chip || real?.isDescendant(of: chip) == true
            if chip.visibleRect.isEmpty || !centerHitsChip {
                sawClipped = true
                XCTAssertFalse(centerHitsChip, "fixture: a clipped chip's center must not reach the chip")
                if chip.visibleRect.isEmpty {
                    XCTAssertNil(point, "a fully clipped chip is not a click target")
                }
            }
            if let point {
                let hit = content.hitTest(content.convert(point, to: content.superview))
                XCTAssertTrue(hit === chip || hit?.isDescendant(of: chip) == true,
                              "aim point \(point) must hit the chip, got \(String(describing: hit))")
            }
        }
        XCTAssertTrue(sawClipped, "fixture must scroll at least one chip out of the strip")
    }
}

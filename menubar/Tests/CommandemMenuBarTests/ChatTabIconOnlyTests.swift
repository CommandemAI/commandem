import AppKit
import XCTest
@testable import CommandemMenuBar

/// Trigger: owner report 2026-12-05 with a screenshot, Chrome as the
/// reference. The strip kept an 11-character caption floor, so a handful of
/// chats already scrolled and the fifth tab was cut after its icon beside the
/// search chevron. Decision: tabs shrink to the agent icon alone (about 28pt)
/// before anything scrolls; the selected tab always keeps icon and close; the
/// search chevron and "+" live in a fixed trailing slot no tab is drawn under.
@MainActor
final class ChatTabIconOnlyTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
    }

    private func items(_ n: Int) -> [ChatTabStrip.Item] {
        let agents = ["claude", "codex", "gemini", "antigravity"]
        return (0..<n).map { i in
            ChatTabStrip.Item(id: i, title: i == 0 ? "Admiral" : "Task \(i) review notes", agent: agents[i % 4], busy: false)
        }
    }

    private func mount(_ view: ChatTabBarContainerView, width: CGFloat) -> NSWindow {
        _ = NSApplication.shared
        let content = NSView(frame: NSRect(x: 0, y: 0, width: width, height: 48))
        let window = OffscreenWindow(contentRect: content.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = content
        content.addSubview(view)
        NSLayoutConstraint.activate([
            view.leadingAnchor.constraint(equalTo: content.leadingAnchor),
            view.topAnchor.constraint(equalTo: content.topAnchor),
            view.widthAnchor.constraint(equalToConstant: width),
            view.heightAnchor.constraint(equalToConstant: ChatTabBarView.barHeight),
        ])
        window.setIsVisible(true)
        content.layoutSubtreeIfNeeded()
        return window
    }

    private func apply(_ c: ChatTabBarContainerView, _ items: [ChatTabStrip.Item], selected: Int) {
        c.apply(items: items, selected: selected, paneKey: "icon-only-fixture", accent: .systemPurple, style: .glass,
                dark: true, canStartDrag: false, onSelect: { _ in }, onClose: { _ in }, onAdd: {},
                closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
    }

    private func drain() {
        let e = expectation(description: "main drained")
        DispatchQueue.main.async { e.fulfill() }
        wait(for: [e], timeout: 2)
    }

    /// A container width at which the viewport holds exactly the icon-only
    /// floors of `n` tabs (selected one wider) plus `extra` points.
    private func widthFitting(_ n: Int, extra: CGFloat) -> CGFloat {
        let probe = ChatTabBarContainerView()
        let w = mount(probe, width: 700)
        defer { w.orderOut(nil); w.contentView = nil; w.close() }
        apply(probe, items(n), selected: 0)
        probe.layoutSubtreeIfNeeded()
        let slot = 700 - probe.scrollViewFrameForTesting.width
        let floors = ChatTabWidthPlan.defaultMinWidth * CGFloat(n - 1) + ChatTabWidthPlan.defaultSelectedMinWidth
        let insets = probe.bar.edgeInsets.left + probe.bar.edgeInsets.right
        return ceil(slot + floors + probe.bar.spacing * CGFloat(n - 1) + insets + extra)
    }

    /// The floor: crowded tabs whose icon-only widths fit must not overflow,
    /// and unselected tabs sit at the icon-only width with the caption gone.
    /// Mutation controls (recorded in the commit body): iconOnlyWidth = 12
    /// clips the icon box (frame check goes red); defaultMinWidth = 120 makes
    /// this fixture overflow.
    func testCrowdedTabsShrinkToIconOnlyWithoutScrolling() throws {
        let n = 14
        let width = widthFitting(n, extra: 2)
        let container = ChatTabBarContainerView()
        let window = mount(container, width: width)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, items(n), selected: 4)
        container.layoutSubtreeIfNeeded(); drain(); container.layoutSubtreeIfNeeded()

        XCTAssertFalse(container.overflowing, "icon-only tabs fit, so the strip must not scroll")
        for item in items(n) {
            let chip = try XCTUnwrap(container.bar.chipView(for: item.id))
            let selected = item.id == 4
            let floor = selected ? ChatTabWidthPlan.selectedIconOnlyWidth : ChatTabWidthPlan.iconOnlyWidth
            XCTAssertEqual(chip.frame.width, floor, accuracy: 1.5, "tab \(item.id) width")
            XCTAssertTrue(chip.narrowForTesting, "tab \(item.id) is icon-only")
            XCTAssertTrue(chip.titleHiddenForTesting, "tab \(item.id) caption is gone")
            let icon = chip.identityFrameForTesting
            XCTAssertTrue(chip.bounds.insetBy(dx: -0.01, dy: -0.01).contains(icon),
                          "tab \(item.id) icon \(icon) stays inside the chip \(chip.bounds)")
            XCTAssertEqual(chip.identityAlphaForTesting, 1, "tab \(item.id) keeps its icon")
            if selected {
                let close = try XCTUnwrap(chip.closeFrameForTesting)
                XCTAssertGreaterThan(try XCTUnwrap(chip.closeAlphaForTesting), 0.4, "selected keeps its close button")
                XCTAssertTrue(chip.bounds.contains(close), "selected close \(close) inside \(chip.bounds)")
                XCTAssertFalse(close.intersects(icon), "selected icon and close do not overlap")
            } else {
                XCTAssertEqual(chip.closeAlphaForTesting, 0, "unselected icon-only tab hides its close button")
                XCTAssertEqual(icon.midX, chip.bounds.midX, accuracy: 1.0, "tab \(item.id) icon is centered")
            }
        }
        // Hover brings the close button to an unselected icon-only tab.
        let other = try XCTUnwrap(container.bar.chipView(for: 7))
        other.setPointerInsideForTesting(true)
        container.layoutSubtreeIfNeeded()
        XCTAssertGreaterThan(try XCTUnwrap(other.closeAlphaForTesting), 0.4)
        XCTAssertTrue(other.closeHitDeliveredForTesting, "the hovered close is clickable")
        other.setPointerInsideForTesting(false)
        container.layoutSubtreeIfNeeded()
        XCTAssertEqual(other.closeAlphaForTesting, 0)
        XCTAssertFalse(other.closeHitDeliveredForTesting, "a hidden close must not eat the tab click")

        // One point short of the icon-only total: scrolling starts, not before.
        let tight = ChatTabBarContainerView()
        let w2 = mount(tight, width: widthFitting(n, extra: -6))
        defer { w2.orderOut(nil); w2.contentView = nil; w2.close() }
        apply(tight, items(n), selected: 4)
        tight.layoutSubtreeIfNeeded(); drain(); tight.layoutSubtreeIfNeeded()
        XCTAssertTrue(tight.overflowing)
    }

    /// The selected tab (close button included) is scrolled clear of the edge
    /// fades. Mutation control: revealing with `scrollToVisible(chip.bounds)`
    /// leaves the close button under the trailing fade (red).
    func testSelectedTabAndCloseAreClearOfTheEdgeFades() throws {
        for selected in [9, 15] {
            let container = ChatTabBarContainerView()
            let window = mount(container, width: 520)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            apply(container, items(30), selected: selected)
            container.layoutSubtreeIfNeeded(); drain(); container.layoutSubtreeIfNeeded()
            let chip = try XCTUnwrap(container.bar.chipView(for: selected))
            let close = container.convert(try XCTUnwrap(chip.closeFrameForTesting), from: chip)
            XCTAssertTrue(container.scrollViewFrameForTesting.contains(close), "close \(close) inside the viewport")
            let fades = container.visibleFadeFramesForTesting
            XCTAssertFalse(fades.isEmpty, "a mid-strip selection has a fade on at least one side")
            for fade in fades {
                XCTAssertFalse(fade.intersects(close), "selected close \(close) must not sit under fade \(fade)")
            }
        }
    }

    /// The fades take the strip's own ground, not the ambient system color: a
    /// dark strip must not fade through a light window background. Mutation
    /// control: ignoring `dark` (always the light ground) goes red.
    func testEdgeFadeGroundFollowsTheDarkMode() throws {
        func luminance(_ c: NSColor) -> CGFloat {
            let s = c.usingColorSpace(.sRGB) ?? c
            return 0.2126 * s.redComponent + 0.7152 * s.greenComponent + 0.0722 * s.blueComponent
        }
        let dark = ChatTabEdgeFadeView.ground(theme: nil, dark: true)
        let light = ChatTabEdgeFadeView.ground(theme: nil, dark: false)
        XCTAssertLessThan(luminance(dark), 0.3, "dark ground is dark")
        XCTAssertGreaterThan(luminance(light), 0.7, "light ground is light")
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 520)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        container.apply(items: items(30), selected: 9, paneKey: "fade-ground", accent: .systemPurple, style: .glass,
                        dark: true, canStartDrag: false, onSelect: { _ in }, onClose: { _ in }, onAdd: {},
                        closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
        let ground = try XCTUnwrap(container.fadeGroundForTesting)
        XCTAssertLessThan(luminance(ground), 0.5, "the mounted dark strip's fade is dark, not the light window color")
    }

    /// Wider strips keep captions (truncating) before they vanish.
    func testRoomyStripKeepsCaptions() throws {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 1400)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, items(4), selected: 0)
        container.layoutSubtreeIfNeeded(); drain(); container.layoutSubtreeIfNeeded()
        for item in items(4) {
            let chip = try XCTUnwrap(container.bar.chipView(for: item.id))
            XCTAssertFalse(chip.narrowForTesting)
            XCTAssertFalse(chip.titleHiddenForTesting)
        }
    }

    /// Nothing is ever drawn under the trailing slot (search chevron + "+"),
    /// including after scrolling to either end. Mutation control: making the
    /// viewport extend under the slot (viewportWidth = beforeAdd) goes red.
    func testNoTabIsDrawnUnderTheTrailingSlot() throws {
        for width in [520.0, 980.0] {
            let container = ChatTabBarContainerView()
            let window = mount(container, width: width)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            apply(container, items(30), selected: 9)
            container.layoutSubtreeIfNeeded(); drain(); container.layoutSubtreeIfNeeded()
            XCTAssertTrue(container.overflowing, "30 tabs overflow at \(width)")
            let scroll = try XCTUnwrap(container.subviews.compactMap { $0 as? NSScrollView }.first)
            for target in [0, 29] {
                if let chip = container.bar.chipView(for: target) { chip.scrollToVisible(chip.bounds) }
                container.layoutSubtreeIfNeeded()
                let slot = container.overflowButtonFrameForTesting.union(container.addButtonFrameForTesting)
                XCTAssertLessThanOrEqual(container.scrollViewFrameForTesting.maxX, slot.minX + 0.01,
                                         "the scrolling viewport ends before the slot at \(width)")
                var checked = 0
                for chip in container.bar.arrangedSubviews.compactMap({ $0 as? ChatTabChipView }) {
                    let inContainer = container.convert(chip.frame, from: container.bar)
                    let drawn = inContainer.intersection(container.convert(scroll.documentVisibleRect, from: container.bar))
                    guard !drawn.isNull, drawn.width > 0 else { continue }
                    checked += 1
                    XCTAssertFalse(drawn.intersects(slot),
                                   "tab \(chip.item.id) drawn \(drawn) must not meet the slot \(slot) at \(width)")
                }
                XCTAssertGreaterThan(checked, 0)
            }
        }
    }
}

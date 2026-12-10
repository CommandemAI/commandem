import AppKit
import XCTest
@testable import CommandemMenuBar

/// Trigger: owner screenshot 2026-10-31 -- five chat tabs ran the whole bar
/// off the right edge, with the trailing "+" button itself clipped in half
/// and no fade/overflow affordance. `ChatTabWidthPlanTests` pins the pure
/// width-allocation math; these tests mount the real
/// `ChatTabBarContainerView` (ChatTabBarAppKit.swift) in an off-screen
/// window -- the same technique `ChatTabRefinementPresentationTests` uses --
/// to prove the AppKit wiring actually applies that plan: the "+" button
/// never leaves the container's bounds and tab search keeps its fixed slot
/// as the row transitions between fitting and overflowing.
@MainActor
final class ChatTabBarOverflowTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
    }
    /// The owner's exact five-tab shape (screenshot 2026-10-31): a long
    /// Claude caption, two identically-titled "Codex Sol" tabs, a long local
    /// model path, and a long Antigravity caption.
    private func ownerScreenshotItems() -> [ChatTabStrip.Item] {
        [
            .init(id: 0, title: "Claude Opus 5.5", agent: "claude", busy: false),
            .init(id: 1, title: "Codex Sol", agent: "codex", busy: false),
            .init(id: 2, title: "Codex Sol", agent: "codex", busy: false),
            .init(id: 3, title: "Local qwen3-coder:30b", agent: "local", busy: false),
            .init(id: 4, title: "Antigravity Default", agent: "antigravity", busy: false),
        ] + (5..<20).map { .init(id: $0, title: "Claude Task \($0)", agent: "claude", busy: false) }
        // Fifteen more: icon-only tabs (28pt) fit a 320pt strip for five
        // tabs, so overflow needs a genuinely crowded strip (owner 2026-12-05).
    }

    /// Mounts `view` in an off-screen, never-key window at exactly `width`,
    /// forces one real Auto Layout pass, and returns the window so the
    /// caller can keep it alive (and order it out) for the test's duration.
    private func mount(_ view: ChatTabBarContainerView, width: CGFloat) -> NSWindow {
        _ = NSApplication.shared
        let content = NSView(frame: NSRect(x: 0, y: 0, width: width, height: 48))
        let window = OffscreenWindow(contentRect: content.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        XCTAssertLessThan(window.frame.maxX, 0)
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

    private func apply(_ container: ChatTabBarContainerView, items: [ChatTabStrip.Item], selected: Int) {
        container.apply(items: items, selected: selected, paneKey: "overflow-fixture", accent: .systemPurple,
                        style: .glass, dark: true, canStartDrag: false,
                        onSelect: { _ in }, onClose: { _ in }, onAdd: {}, closable: { _ in true },
                        onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
    }

    /// Opposed control for the resize reveal: ordinary reflow at the same
    /// viewport size must preserve a user's manual scroll away from selection.
    /// Synthetic clip scrolling affects this off-screen fixture only.
    func testManualScrollAwayFromSelectionSurvivesUnchangedWidthLayout() throws {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 320)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        var selectedCallbacks: [Int] = []
        let items = ownerScreenshotItems()
        container.apply(items: items, selected: 19, paneKey: "manual-scroll-fixture", accent: .systemPurple,
                        style: .glass, dark: true, canStartDrag: false,
                        onSelect: { selectedCallbacks.append($0) }, onClose: { _ in }, onAdd: {},
                        closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
                        moveAction: { _, _ in nil })
        container.layoutSubtreeIfNeeded()

        func drainPreviouslyQueuedMainWork(_ phase: String) {
            let drained = expectation(description: "Manual-scroll control main queue drained after \(phase)")
            DispatchQueue.main.async { drained.fulfill() }
            wait(for: [drained], timeout: 2)
        }

        let scroll = try XCTUnwrap(container.subviews.compactMap { $0 as? NSScrollView }.first)
        let selected = try XCTUnwrap(container.bar.chipView(for: 19))
        func recordGeometry(_ phase: String) {
            print("TABFIT_MANUAL_SCROLL_GEOMETRY phase=\(phase) container_bounds=\(NSStringFromRect(container.bounds)) clip_bounds=\(NSStringFromRect(scroll.contentView.bounds)) visible_rect=\(NSStringFromRect(scroll.documentVisibleRect)) selected_frame=\(NSStringFromRect(selected.frame)) selected_id=\(container.bar.selectedID) callback_count=\(selectedCallbacks.count)")
        }

        // First finish the existing selection/rebuild reveal. Without this
        // delivered initial state, a late initial scroll could be mistaken
        // for a resize fix overriding the deliberate manual scroll below.
        drainPreviouslyQueuedMainWork("initial selection layout")
        container.layoutSubtreeIfNeeded()
        drainPreviouslyQueuedMainWork("settled initial layout")
        recordGeometry("initial_selection_visible")
        XCTAssertTrue(container.overflowing)
        XCTAssertEqual(container.bounds.width, 320, accuracy: 0.5)
        XCTAssertGreaterThan(scroll.documentVisibleRect.width, 0)
        XCTAssertTrue(scroll.documentVisibleRect.contains(selected.frame),
                      "Initial selected-tab reveal must be delivered before the opposed control")
        XCTAssertGreaterThan(scroll.contentView.bounds.minX, 0,
                             "The later scroll to zero must actually change the viewport")
        XCTAssertTrue(selectedCallbacks.isEmpty, "Programmatic reveal must not synthesize selection callbacks")

        // This is the viewport change produced by a user scroll, not a new
        // selection or resize. Force normal same-width layout afterwards to
        // discriminate a resize-only reveal from an unconditional reveal.
        scroll.contentView.scroll(to: .zero)
        scroll.reflectScrolledClipView(scroll.contentView)
        XCTAssertEqual(scroll.contentView.bounds.minX, 0, accuracy: 0.5)
        recordGeometry("manual_scroll_delivered")
        container.needsLayout = true
        window.contentView?.layoutSubtreeIfNeeded()
        container.layoutSubtreeIfNeeded()
        drainPreviouslyQueuedMainWork("same-width reflow")
        container.layoutSubtreeIfNeeded()
        drainPreviouslyQueuedMainWork("settled same-width layout")
        recordGeometry("manual_scroll_preserved")

        XCTAssertEqual(container.bounds.width, 320, accuracy: 0.5)
        XCTAssertEqual(scroll.contentView.bounds.minX, 0, accuracy: 0.5,
                       "Same-width reflow must not undo the user's scroll to the leading edge")
        XCTAssertFalse(scroll.documentVisibleRect.contains(selected.frame),
                       "The selected tab may remain off-screen after a deliberate manual scroll")
        XCTAssertEqual(container.bar.selectedID, 19)
        XCTAssertTrue(selectedCallbacks.isEmpty, "Scroll and layout must not invoke onSelect")
        XCTAssertFalse(container.addButtonHiddenForTesting)
        XCTAssertTrue(container.bounds.contains(container.addButtonFrameForTesting))
    }

    func testNarrowWidthOverflowsAndKeepsAddButtonFullyVisible() throws {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 320)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, items: ownerScreenshotItems(), selected: 0)
        container.layoutSubtreeIfNeeded()

        XCTAssertTrue(container.overflowing, "Twenty tabs at 320pt must not all fit even icon-only")
        XCTAssertFalse(container.addButtonHiddenForTesting)
        let addFrame = container.addButtonFrameForTesting
        // The direct regression this file fixes: "+" must be entirely
        // within the container's own bounds -- never run off the trailing
        // edge, never partially clipped.
        XCTAssertTrue(container.bounds.contains(addFrame),
                      "add button \(addFrame) must stay inside container bounds \(container.bounds)")
        XCTAssertEqual(addFrame.maxX, container.bounds.maxX, accuracy: 0.5)
        XCTAssertGreaterThan(addFrame.width, 0)

        // Overflow affordance: the chevron is visible and sits BEFORE "+",
        // never overlapping it.
        XCTAssertFalse(container.overflowButtonHiddenForTesting)
        let chevronFrame = container.overflowButtonFrameForTesting
        XCTAssertTrue(container.bounds.contains(chevronFrame))
        XCTAssertLessThanOrEqual(chevronFrame.maxX, addFrame.minX + 0.5)

        // Every chip stays readable, never a sliver thinner than the
        // allocation floor this fix guarantees.
        for item in ownerScreenshotItems() {
            let chip = try XCTUnwrap(container.bar.chipView(for: item.id))
            XCTAssertGreaterThanOrEqual(chip.frame.width, ChatTabWidthPlan.defaultMinWidth - 0.5,
                                        "tab \(item.id) must never shrink below the floor")
        }
    }

    func testWideWidthFitsWithPinnedTabSearch() throws {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 1200)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, items: ownerScreenshotItems(), selected: 0)
        container.layoutSubtreeIfNeeded()

        XCTAssertFalse(container.overflowing, "Five short tabs easily fit a 1200pt bar")
        XCTAssertFalse(container.overflowButtonHiddenForTesting)
        let searchFrame = container.overflowButtonFrameForTesting
        XCTAssertGreaterThan(searchFrame.width, 0)
        XCTAssertLessThanOrEqual(container.scrollViewFrameForTesting.maxX + ChatTabBarContainerView.searchLeadGap, searchFrame.minX + 0.5)
        let addFrame = container.addButtonFrameForTesting
        XCTAssertEqual(searchFrame.maxX, addFrame.minX - 2, accuracy: 0.5)
        XCTAssertTrue(container.bounds.contains(addFrame))
        XCTAssertEqual(addFrame.maxX, container.bounds.maxX, accuracy: 0.5)
    }

    /// Owner 2026-12-09: the search chip sits at the strip's Left or Right end; default Right.
    func testSearchChipSideFollowsTheSettingAndDefaultsToRight() throws {
        let suiteName = "ChatTabBarOverflowTests.searchSide.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        XCTAssertEqual(ChatTabSearchSide.current(defaults: defaults), .right, "default is Right")
        defaults.set("left", forKey: ChatTabSearchSide.key)
        XCTAssertEqual(ChatTabSearchSide.current(defaults: defaults), .left)
        defaults.set("bogus", forKey: ChatTabSearchSide.key)
        XCTAssertEqual(ChatTabSearchSide.current(defaults: defaults), .right, "unknown reads as Right")

        let container = ChatTabBarContainerView()
        let window = mount(container, width: 520)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let crowded = ChatTabSearchSnapshotCatalog.items()
        func applySide(_ side: ChatTabSearchSide) {
            container.apply(items: crowded, selected: crowded[0].id, paneKey: "overflow-fixture", accent: .systemPurple,
                            style: .glass, dark: true, canStartDrag: false,
                            onSelect: { _ in }, onClose: { _ in }, onAdd: {}, closable: { _ in true },
                            onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil }, searchSide: side)
            container.layoutSubtreeIfNeeded()
        }
        applySide(.right)
        let right = container.overflowButtonFrameForTesting
        let rightStrip = container.scrollViewFrameForTesting
        XCTAssertEqual(rightStrip.minX, 0, accuracy: 0.5)
        XCTAssertEqual(right.maxX, container.addButtonFrameForTesting.minX - 2, accuracy: 0.5, "Right: chip trails the strip")

        applySide(.left)
        let left = container.overflowButtonFrameForTesting
        XCTAssertFalse(container.overflowButtonHiddenForTesting)
        XCTAssertEqual(left.minX, 0, accuracy: 0.5, "Left: chip at the leading edge")
        XCTAssertGreaterThanOrEqual(container.scrollViewFrameForTesting.minX - left.maxX, ChatTabBarContainerView.searchLeadGap - 0.5)
        XCTAssertEqual(container.scrollViewFrameForTesting.maxX, container.addButtonFrameForTesting.minX - 2, accuracy: 0.5, "Left: the strip keeps the same 2pt gap before +")
        XCTAssertEqual(container.addButtonFrameForTesting.maxX, container.bounds.maxX, accuracy: 0.5)

        applySide(.right)
        XCTAssertEqual(container.overflowButtonFrameForTesting, right, "switching back restores today's layout")
    }

    func testTabSearchSlotStaysFixedWhenTabCountCrossesOverflow() {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 520)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let sparse = ownerScreenshotItems()[0]
        apply(container, items: [sparse], selected: sparse.id)
        container.layoutSubtreeIfNeeded()
        XCTAssertFalse(container.overflowing)
        XCTAssertFalse(container.overflowButtonHiddenForTesting)
        let searchFrame = container.overflowButtonFrameForTesting
        let addFrame = container.addButtonFrameForTesting
        let strip = container.scrollViewFrameForTesting

        let crowded = ChatTabSearchSnapshotCatalog.items()
        apply(container, items: crowded, selected: crowded[0].id)
        container.layoutSubtreeIfNeeded()
        XCTAssertTrue(container.overflowing)
        XCTAssertFalse(container.overflowButtonHiddenForTesting)
        XCTAssertEqual(container.overflowButtonFrameForTesting.maxX, searchFrame.maxX, accuracy: 0.5)
        XCTAssertGreaterThanOrEqual(container.overflowButtonFrameForTesting.width, searchFrame.width, "a count widens the chip leftward")
        XCTAssertEqual(container.addButtonFrameForTesting, addFrame)
        XCTAssertEqual(container.scrollViewFrameForTesting, strip, "the reserved slot keeps the strip still")
    }

    /// The search chip matches the strip's chrome: the same height as a tab chip, vertically
    /// centered, a capsule under the glass style, and clear of the strip's rounded end (it used
    /// to be a 6pt-rounded rectangle butting against the strip).
    func testSearchChipMatchesStripChromeAndClearsTheStrip() throws {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 520)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let crowded = ChatTabSearchSnapshotCatalog.items()
        apply(container, items: crowded, selected: crowded[0].id)
        container.layoutSubtreeIfNeeded()
        let chip = container.overflowButtonFrameForTesting
        XCTAssertFalse(container.overflowButtonHiddenForTesting)
        XCTAssertEqual(chip.height, ChatTabBarView.chipHeight, accuracy: 0.5, "same height as a tab chip")
        XCTAssertEqual(chip.midY, container.bounds.midY, accuracy: 1, "centered with the tabs")
        XCTAssertGreaterThanOrEqual(chip.minX - container.scrollViewFrameForTesting.maxX, 6,
                                    "a gap keeps it off the strip's rounded end")
        XCTAssertEqual(container.overflowButtonForTesting.layer?.cornerRadius ?? 0, chip.height / 2, accuracy: 0.5,
                       "a capsule under the glass style")
    }

    /// Chrome-style flat chip (owner 2026-12-09): transparent at rest, a hover-only fill, secondary tint,
    /// and a chevron centered in the chip when no count is shown.
    func testSearchChipIsFlatAtRestFillsOnHoverAndCentersItsChevron() throws {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 900)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let items = Array(ChatTabSearchSnapshotCatalog.items().prefix(2))
        apply(container, items: items, selected: items[0].id)
        container.layoutSubtreeIfNeeded()
        for button in [container.overflowButtonForTesting, container.addButtonForTesting] {
            XCTAssertNil(button.layer?.backgroundColor, "no resting plate")
            XCTAssertEqual(button.contentTintColor, .secondaryLabelColor)
        }
        XCTAssertEqual(container.overflowButtonForTesting.imagePosition, .imageOnly, "centered glyph with no count")
        let chip = container.overflowButtonForTesting as! ChatTabBarIconButton
        chip.setHovering(true)
        XCTAssertNotNil(chip.layer?.backgroundColor, "hover fill")
        chip.setHovering(false)
        XCTAssertNil(chip.layer?.backgroundColor)
    }

    func testAddButtonStaysPinnedAcrossASelectionChangeUnderOverflow() throws {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 320)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let items = ownerScreenshotItems()
        apply(container, items: items, selected: 0)
        container.layoutSubtreeIfNeeded()
        let before = container.addButtonFrameForTesting

        // Selecting the LAST tab (which widens ITS floor relative to the
        // others -- ChatTabWidthPlanTests.testSelectedChipKeepsALargerFloor...)
        // must never let "+" move off the trailing edge or get clipped.
        apply(container, items: items, selected: 19)
        container.layoutSubtreeIfNeeded()
        let after = container.addButtonFrameForTesting

        XCTAssertTrue(container.overflowing)
        XCTAssertEqual(before.maxX, after.maxX, accuracy: 0.5)
        XCTAssertTrue(container.bounds.contains(after))
        let selectedChip = try XCTUnwrap(container.bar.chipView(for: 19))
        XCTAssertGreaterThanOrEqual(selectedChip.frame.width, ChatTabWidthPlan.defaultSelectedMinWidth - 0.5)
    }

    func testEmptyStripNeverShowsOverflowChromeAndStillReservesAddButton() {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 320)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, items: [], selected: -1)
        container.layoutSubtreeIfNeeded()

        XCTAssertFalse(container.overflowing)
        XCTAssertTrue(container.overflowButtonHiddenForTesting)
        XCTAssertFalse(container.addButtonHiddenForTesting)
        XCTAssertTrue(container.bounds.contains(container.addButtonFrameForTesting))
    }

    /// Owner screenshot 2026-12-09: with every tab visible the search chip drew a
    /// wide empty capsule (width reserved for a "999+" count it was not showing)
    /// that read as a blank tab. With no count it hugs its chevron; the reserved
    /// slot, the strip and "+" do not move.
    func testSearchChipWithNoHiddenTabsHugsItsChevron() {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 1200)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, items: ownerScreenshotItems(), selected: 0)
        container.layoutSubtreeIfNeeded()
        XCTAssertFalse(container.overflowing)
        XCTAssertEqual(container.overflowButtonTitleForTesting, "")
        let chip = container.overflowButtonFrameForTesting
        XCTAssertEqual(chip.width, ChatTabBarContainerView.overflowButtonWidth, accuracy: 0.5,
                       "no count, so no empty space beside the chevron")
        XCTAssertEqual(chip.maxX, container.addButtonFrameForTesting.minX - 2, accuracy: 0.5)
    }
    func testOverflowControlNamesTheNumberOfHiddenTabs() throws {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 320)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, items: ownerScreenshotItems(), selected: 0)
        container.layoutSubtreeIfNeeded()
        XCTAssertEqual(ownerScreenshotItems().compactMap { container.bar.chipView(for: $0.id) }.count, 20)
        let control = try XCTUnwrap(container.subviews.compactMap { $0 as? NSButton }
            .first { $0.toolTip?.hasPrefix("Search tabs") == true })
        let scroll = try XCTUnwrap(container.subviews.compactMap { $0 as? NSScrollView }.first)
        let hidden = ownerScreenshotItems().compactMap { container.bar.chipView(for: $0.id) }
            .filter { !scroll.documentVisibleRect.contains($0.frame) }.count
        XCTAssertGreaterThan(hidden, 0)
        XCTAssertEqual(control.title, String(hidden), "Overflow must visibly count the tabs reachable through its tab search")
    }

    func testAnExtremelyNarrowViewportStillContainsTheAddControl() {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 20)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, items: ownerScreenshotItems(), selected: 0)
        container.layoutSubtreeIfNeeded()
        XCTAssertTrue(container.bounds.contains(container.addButtonFrameForTesting))
        XCTAssertGreaterThan(container.addButtonFrameForTesting.width, 0)
    }

    func testResizingToOverflowRevealsTheAlreadySelectedLastTab() throws {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 1200)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, items: ownerScreenshotItems(), selected: 19)
        container.layoutSubtreeIfNeeded()

        func drainPreviouslyQueuedMainWork(_ phase: String) {
            let drained = expectation(description: "Tab-fit main queue drained after \(phase)")
            DispatchQueue.main.async { drained.fulfill() }
            wait(for: [drained], timeout: 2)
        }

        let scroll = try XCTUnwrap(container.subviews.compactMap { $0 as? NSScrollView }.first)
        func recordGeometry(_ phase: String, selected: NSView) {
            print("TABFIT_RESIZE_GEOMETRY phase=\(phase) container_bounds=\(NSStringFromRect(container.bounds)) scroll_frame=\(NSStringFromRect(scroll.frame)) scroll_rect=\(NSStringFromRect(scroll.documentVisibleRect)) bar_frame=\(NSStringFromRect(container.bar.frame)) chip_frame=\(NSStringFromRect(selected.frame)) overflowing=\(container.overflowing)")
        }

        // Consume the rebuild's already-queued selected-tab scroll while
        // the viewport is still wide. Otherwise it could run only after
        // the resize and make an unrelated resize implementation look good.
        drainPreviouslyQueuedMainWork("wide layout")
        container.layoutSubtreeIfNeeded()
        let wideSelected = try XCTUnwrap(container.bar.chipView(for: 19))
        recordGeometry("wide_settled", selected: wideSelected)
        XCTAssertFalse(container.overflowing)
        XCTAssertEqual(container.bounds.width, 1200, accuracy: 0.5)
        XCTAssertTrue(scroll.documentVisibleRect.contains(wideSelected.frame),
                      "The selected tab must be fully visible before the resize control starts")

        let width = try XCTUnwrap(container.constraints.first {
            $0.firstAttribute == .width && $0.firstItem as? NSView === container
        })
        width.constant = 320
        window.contentView?.layoutSubtreeIfNeeded()
        container.layoutSubtreeIfNeeded()
        drainPreviouslyQueuedMainWork("narrow layout")
        container.layoutSubtreeIfNeeded()
        let selected = try XCTUnwrap(container.bar.chipView(for: 19))
        recordGeometry("narrow_settled", selected: selected)
        XCTAssertTrue(container.overflowing)
        XCTAssertEqual(container.bounds.width, 320, accuracy: 0.5)
        XCTAssertTrue(scroll.documentVisibleRect.contains(selected.frame),
                      "Resize must reveal the selected tab after allocation, without requiring a new selection")
    }

    func testEdgeFadeIsOpaqueAtTheOutsideAndClearTowardTheTabContent() throws {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 320)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, items: ownerScreenshotItems(), selected: 0)
        container.layoutSubtreeIfNeeded()
        let fades = container.subviews.compactMap { view -> (NSView, CAGradientLayer)? in
            guard let gradient = view.layer?.sublayers?.compactMap({ $0 as? CAGradientLayer }).first else { return nil }
            return (view, gradient)
        }.sorted { $0.0.frame.minX < $1.0.frame.minX }
        XCTAssertEqual(fades.count, 2, "Both horizontal edges need a fade")
        if fades.count == 2 {
            XCTAssertEqual(fades[0].1.startPoint, CGPoint(x: 0, y: 0.5))
            XCTAssertEqual(fades[0].1.endPoint, CGPoint(x: 1, y: 0.5))
            XCTAssertEqual(fades[1].1.startPoint, CGPoint(x: 1, y: 0.5))
            XCTAssertEqual(fades[1].1.endPoint, CGPoint(x: 0, y: 0.5))
        }
        for (_, gradient) in fades {
            let colors = try XCTUnwrap(gradient.colors as? [CGColor])
            XCTAssertEqual(colors.count, 2)
            XCTAssertGreaterThan(colors[0].alpha, colors[1].alpha,
                                 "Each gradient starts at the outer edge and fades into the tab content")
        }
    }

}

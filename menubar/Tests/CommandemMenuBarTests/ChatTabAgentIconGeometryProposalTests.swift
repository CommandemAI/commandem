// External source proposal only; root controls adoption and bounded execution.
import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabAgentIconGeometryProposalTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frame: NSRect, to screen: NSScreen?) -> NSRect { frame }
    }

    private func mount(_ container: ChatTabBarContainerView, width: CGFloat) -> NSWindow {
        _ = NSApplication.shared
        let content = NSView(frame: NSRect(x: 0, y: 0, width: width, height: 40))
        let window = OffscreenWindow(contentRect: content.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = content
        content.addSubview(container)
        NSLayoutConstraint.activate([
            container.leadingAnchor.constraint(equalTo: content.leadingAnchor),
            container.topAnchor.constraint(equalTo: content.topAnchor),
            container.widthAnchor.constraint(equalToConstant: width),
            container.heightAnchor.constraint(equalToConstant: 34),
        ])
        window.setIsVisible(true)
        content.layoutSubtreeIfNeeded()
        return window
    }

    private func apply(_ container: ChatTabBarContainerView, items: [ChatTabStrip.Item], iconsOnly: Bool,
                       onSelect: @escaping (Int) -> Void = { _ in }, onClose: @escaping (Int) -> Void = { _ in }) {
        container.apply(items: items, selected: 7, paneKey: "agent-icon-mode-geometry", accent: .systemPurple,
                        style: .glass, dark: true, canStartDrag: false,
                        onSelect: onSelect, onClose: onClose, onAdd: {}, closable: { _ in true },
                        onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil }, iconsOnly: iconsOnly)
    }

    /// The physical shape, not its pixel-snapped containing NSView, owns the
    /// ratio. This ports the former independent six-point status column while
    /// retaining the floor, title, close-target, callback and accessibility tests.
    private func assertBadgeOverlay(_ chip: ChatTabChipView, file: StaticString = #filePath, line: UInt = #line) throws {
        let icon = chip.identityFrameForTesting
        let actual = try XCTUnwrap(chip.workingIndicatorDrawnPathFrameForTesting, file: file, line: line)
        let expected = IconStatusBadgeGeometry.frame(on: icon, flipped: chip.isFlipped)
        XCTAssertEqual(actual.width, icon.width * 9 / 28, accuracy: 0.0001, file: file, line: line)
        XCTAssertEqual(actual.height, actual.width, accuracy: 0.0001, file: file, line: line)
        let actualPixels = chip.convertToBacking(actual)
        let expectedPixels = chip.convertToBacking(expected)
        XCTAssertEqual(actualPixels.minX, expectedPixels.minX, accuracy: 0.5001, file: file, line: line)
        XCTAssertEqual(actualPixels.minY, expectedPixels.minY, accuracy: 0.5001, file: file, line: line)
        XCTAssertTrue(actual.intersects(icon), "State belongs on the identity", file: file, line: line)
        XCTAssertTrue(chip.bounds.contains(actual), file: file, line: line)
    }

    // Diagnostic only: retain the original physical-width assertions above.
    // AppKit anchors constrain alignment rectangles, not every control's frame.
    private func recordTitleGeometry(_ chip: ChatTabChipView, arm: String) throws {
        let caption = try XCTUnwrap(chip.subviews.compactMap { $0 as? NSTextField }.first {
            $0.frame == chip.titleFrameForTesting
        })
        let frame = caption.frame
        let alignment = caption.alignmentRect(forFrame: frame)
        let inset = caption.alignmentRectInsets
        func rect(_ value: NSRect) -> [String: Double] {
            ["x": value.minX, "y": value.minY, "width": value.width, "height": value.height]
        }
        let payload: [String: Any] = [
            "arm": arm, "hidden": caption.isHidden,
            "frame": rect(frame), "alignment": rect(alignment),
            "insets": ["left": inset.left, "right": inset.right, "top": inset.top, "bottom": inset.bottom],
            "roundtrip_frame": rect(caption.frame(forAlignmentRect: alignment)),
            "active_width_constraints": caption.constraints.filter {
                $0.isActive && $0.firstAttribute == .width
            }.map { constraint -> [String: Any] in
                ["constant": constraint.constant, "relation": constraint.relation.rawValue, "priority": constraint.priority.rawValue]
            },
            "chip_frame": rect(chip.frame), "ambiguous": chip.hasAmbiguousLayout,
        ]
        var line = Data("CM_ICONS_ONLY_TITLE_GEOMETRY ".utf8)
        line.append(try JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys]))
        line.append(0x0A)
        FileHandle.standardOutput.write(line)
        XCTAssertEqual(caption.frame(forAlignmentRect: alignment), frame)
        XCTAssertEqual(frame.width, alignment.width + inset.left + inset.right, accuracy: 0.5)
        if caption.isHidden {
            XCTAssertEqual(alignment.width, 0, accuracy: 0.5, "Observe the actual alignment rectangle before changing the original fixture")
        } else {
            XCTAssertGreaterThan(alignment.width, 0, "Calibrate on a real unhidden caption")
        }
    }

    func testIconsOnlyRetainsBusyIdentityFullAccessibilityAndSixteenPointCloseTargetAtFloor() throws {
        let container = ChatTabBarContainerView()
        let items: [ChatTabStrip.Item] = (7..<17).map {
            .init(id: $0, title: "Private synthetic review \($0)", agent: "codex", busy: $0 == 7)
        }
        var closed: [Int] = []
        apply(container, items: items, iconsOnly: true, onClose: { closed.append($0) })
        let window = mount(container, width: 180)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        container.layoutSubtreeIfNeeded()
        XCTAssertTrue(container.overflowing, "Force the real 50-point allocation floor")
        let chip = try XCTUnwrap(container.bar.chipView(for: 7))
        XCTAssertEqual(chip.frame.width, 50, accuracy: 0.5)
        XCTAssertTrue(chip.titleHiddenForTesting)
        XCTAssertEqual(try XCTUnwrap(chip.subviews.compactMap { $0 as? NSTextField }.first { $0.frame == chip.titleFrameForTesting }).alignmentRect(forFrame: chip.titleFrameForTesting).width, 0, accuracy: 0.5)
        XCTAssertEqual(chip.identityFrameForTesting.width, 14, accuracy: 0.5)
        try assertBadgeOverlay(chip)
        XCTAssertTrue(chip.workingIndicatorVisibleForTesting)
        let close = try XCTUnwrap(chip.closeFrameForTesting)
        let closeAlignment = try XCTUnwrap(chip.closeAlignmentRectForTesting)
        XCTAssertEqual(closeAlignment.width, 16, accuracy: 0.5)
        XCTAssertEqual(closeAlignment.height, 16, accuracy: 0.5)
        XCTAssertGreaterThanOrEqual(close.width, 16 - 0.5)
        XCTAssertGreaterThanOrEqual(close.height, 16 - 0.5)
        XCTAssertTrue(chip.closeHitDeliveredForTesting,
                      "The native close frame must independently receive the center hit")
        XCTAssertTrue(chip.bounds.contains(close))
        XCTAssertLessThanOrEqual(chip.workingIndicatorFrameForTesting.maxX, close.minX)
        XCTAssertEqual(chip.accessibilityLabel(), items[0].accessibilityText)
        XCTAssertTrue(chip.accessibilityLabel()?.contains("Working") == true)
        chip.invokeCloseForTesting()
        XCTAssertEqual(closed, [7])
        XCTAssertFalse(container.addButtonHiddenForTesting)
        XCTAssertTrue(container.bounds.contains(container.addButtonFrameForTesting))
        try recordTitleGeometry(chip, arm: "closable-hidden")
        apply(container, items: items, iconsOnly: false)
        container.layoutSubtreeIfNeeded()
        try recordTitleGeometry(try XCTUnwrap(container.bar.chipView(for: 7)), arm: "closable-unhidden-control")
    }

    func testModeTransitionPreservesFileNamesAndUnchangedModeSkipsImageWork() throws {
        let container = ChatTabBarContainerView()
        let items: [ChatTabStrip.Item] = [
            .init(id: 7, title: "Review", agent: "acp:future", busy: false),
            .init(id: 8, title: "note.md", agent: "", busy: false, filePath: "note.md"),
        ]
        apply(container, items: items, iconsOnly: false)
        let window = mount(container, width: 800)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let normal = try XCTUnwrap(container.bar.chipView(for: 7))
        XCTAssertFalse(normal.titleHiddenForTesting)
        apply(container, items: items, iconsOnly: true)
        container.layoutSubtreeIfNeeded()
        let compact = try XCTUnwrap(container.bar.chipView(for: 7))
        XCTAssertFalse(compact === normal, "The visual mode is a structural input")
        XCTAssertTrue(compact.titleHiddenForTesting)
        XCTAssertFalse(try XCTUnwrap(container.bar.chipView(for: 8)).titleHiddenForTesting,
                       "A file keeps its filename in icons-only chat mode")
        let generation = container.bar.mountGeneration
        let lookups = AgentIconImages.lookupCountForTesting
        let creations = AgentIconImages.creationCountForTesting
        apply(container, items: items, iconsOnly: true)
        XCTAssertTrue(container.bar.chipView(for: 7) === compact)
        XCTAssertEqual(container.bar.mountGeneration, generation)
        XCTAssertEqual(AgentIconImages.lookupCountForTesting, lookups)
        XCTAssertEqual(AgentIconImages.creationCountForTesting, creations)
        apply(container, items: items, iconsOnly: false)
        XCTAssertFalse(try XCTUnwrap(container.bar.chipView(for: 7)).titleHiddenForTesting)
        XCTAssertEqual(container.bar.chipView(for: 7)?.accessibilityLabel(), items[0].accessibilityText)
    }

    func testUnclosableRootIconsOnlyChipAcceptsFiftyPointPlanAndRetainsFullMeaning() throws {
        let container = ChatTabBarContainerView()
        let items: [ChatTabStrip.Item] = (7..<17).map {
            .init(id: $0, title: "Synthetic root review \($0)", agent: "codex", busy: $0 == 7)
        }
        container.apply(items: items, selected: 7, paneKey: "agent-icon-unclosable-root", accent: .systemPurple,
                        style: .glass, dark: true, canStartDrag: false,
                        onSelect: { _ in }, onClose: { _ in }, onAdd: {}, closable: { _ in false },
                        onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil }, iconsOnly: true)
        let window = mount(container, width: 180)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        container.layoutSubtreeIfNeeded()
        XCTAssertTrue(container.overflowing, "Deliver an actual compact floor plan")
        let chip = try XCTUnwrap(container.bar.chipView(for: 7))
        XCTAssertEqual(chip.frame.width, 50, accuracy: 0.5)
        XCTAssertEqual(chip.frame.height, 28, accuracy: 0.5)
        XCTAssertNil(chip.closeFrameForTesting)
        XCTAssertTrue(chip.titleHiddenForTesting)
        XCTAssertEqual(try XCTUnwrap(chip.subviews.compactMap { $0 as? NSTextField }.first { $0.frame == chip.titleFrameForTesting }).alignmentRect(forFrame: chip.titleFrameForTesting).width, 0, accuracy: 0.5)
        XCTAssertTrue(chip.workingIndicatorVisibleForTesting)
        XCTAssertEqual(chip.identityFrameForTesting.width, 14, accuracy: 0.5)
        try assertBadgeOverlay(chip)
        XCTAssertTrue(chip.bounds.contains(chip.identityFrameForTesting))
        XCTAssertTrue(chip.bounds.contains(chip.workingIndicatorFrameForTesting))
        XCTAssertEqual(chip.toolTip, items[0].helpText)
        XCTAssertEqual(chip.accessibilityLabel(), items[0].accessibilityText)
        try recordTitleGeometry(chip, arm: "unclosable-hidden")
        apply(container, items: items, iconsOnly: false)
        container.layoutSubtreeIfNeeded()
        try recordTitleGeometry(try XCTUnwrap(container.bar.chipView(for: 7)), arm: "unhidden-control-after-unclosable")
    }

    func testMixedFileStripPreservesReadableFileFloorsWhileChatTitlesHide() throws {
        let container = ChatTabBarContainerView()
        let items: [ChatTabStrip.Item] = [
            .init(id: 7, title: "selected-note.md", agent: "", busy: false, filePath: "selected-note.md"),
            .init(id: 8, title: "other-note.md", agent: "", busy: false, filePath: "other-note.md"),
            .init(id: 9, title: "Review", agent: "codex", busy: true),
        ]
        apply(container, items: items, iconsOnly: true)
        let window = mount(container, width: 180)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        container.layoutSubtreeIfNeeded()
        XCTAssertTrue(container.overflowing, "Force the actual mixed-strip allocation floors")
        let selectedFile = try XCTUnwrap(container.bar.chipView(for: 7))
        let otherFile = try XCTUnwrap(container.bar.chipView(for: 8))
        let chat = try XCTUnwrap(container.bar.chipView(for: 9))
        XCTAssertGreaterThanOrEqual(selectedFile.frame.width, 96 - 0.5)
        XCTAssertGreaterThanOrEqual(otherFile.frame.width, 72 - 0.5)
        XCTAssertFalse(selectedFile.titleHiddenForTesting)
        XCTAssertFalse(otherFile.titleHiddenForTesting)
        XCTAssertGreaterThan(selectedFile.titleFrameForTesting.width, 0)
        XCTAssertGreaterThan(otherFile.titleFrameForTesting.width, 0)
        XCTAssertTrue(chat.titleHiddenForTesting)
        XCTAssertTrue(chat.workingIndicatorVisibleForTesting)
    }

    func testOverflowUsesSameShortCaptionAgentMarkFullHelpAndExactSelectionInBothModes() throws {
        for iconsOnly in [false, true] {
            let container = ChatTabBarContainerView()
            let items: [ChatTabStrip.Item] = (7..<19).map {
                .init(id: $0, title: "Review \($0)", agent: $0 == 7 ? "acp:future" : "codex", busy: $0 % 2 == 0)
            }
            var selected: [Int] = []
            apply(container, items: items, iconsOnly: iconsOnly, onSelect: { selected.append($0) })
            let window = mount(container, width: 180)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            container.layoutSubtreeIfNeeded()
            let menu = container.overflowMenuForTesting
            XCTAssertFalse(menu.items.isEmpty)
            for entry in menu.items {
                let id = try XCTUnwrap(entry.representedObject as? Int)
                let item = try XCTUnwrap(items.first { $0.id == id })
                XCTAssertEqual(entry.title, ChatTargetCaption.nativeLabel(item.displayTitle) + (item.busy ? " — Working" : ""))
                XCTAssertTrue(entry.image === AgentIconImages.image(for: item.agent))
                XCTAssertEqual(entry.toolTip, item.helpText)
            }
            let choice = try XCTUnwrap(menu.items.first)
            XCTAssertTrue(NSApp.sendAction(try XCTUnwrap(choice.action), to: choice.target, from: choice))
            XCTAssertEqual(selected, [try XCTUnwrap(choice.representedObject as? Int)])
        }
    }
}

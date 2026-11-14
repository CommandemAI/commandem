import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabRefinementPresentationTests: XCTestCase {
    private func apply(_ bar: ChatTabBarView, items: [ChatTabStrip.Item], selected: Int, accent: NSColor = .systemPurple) {
        bar.apply(items: items, selected: selected, paneKey: "synthetic-tab-refinement", accent: accent,
                  style: .glass, dark: true, canStartDrag: false,
                  onSelect: { _ in }, onClose: { _ in }, closable: { _ in true },
                  onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
                  colourLevel: .calm, statusStyle: .standard)
    }

    func testIdleChatHasAgentIconAndBusyUsesSeparateResolvedThemeAccentStatus() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let bar = ChatTabBarView()
        let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: "Claude", agent: "claude", busy: false, modelLabel: "Opus 5.5", effort: "high"),
            .init(id: 1, title: "Codex", agent: "codex", busy: true, modelLabel: "GPT-5.1 Codex", effort: "medium"),
            .init(id: 2, title: "note.md", agent: "", busy: false, filePath: "note.md")
        ]
        apply(bar, items: items, selected: 0)
        let idle = try XCTUnwrap(bar.chipView(for: 0))
        let busy = try XCTUnwrap(bar.chipView(for: 1))
        let file = try XCTUnwrap(bar.chipView(for: 2))
        let idleImages = idle.subviews.compactMap { $0 as? NSImageView }
            .filter { !$0.isHidden && $0.image != nil }
        XCTAssertEqual(idleImages.count, 1)
        XCTAssertNotNil(try XCTUnwrap(idleImages.first).image)
        let busyImages = busy.subviews.compactMap { $0 as? NSImageView }
            .filter { !$0.isHidden && $0.image != nil }
        XCTAssertEqual(busyImages.count, 1, "Agent identity remains its own visible template image")
        let statuses = busy.subviews.compactMap { $0 as? NativeIconStatusBadge }.filter { !$0.isHidden }
        XCTAssertEqual(statuses.count, 1, "The separate attached native status layer must be visible")
        XCTAssertEqual(busyImages.count + statuses.count, 2, "Identity and status remain two independent visible elements")
        let status = try XCTUnwrap(statuses.first)
        XCTAssertFalse(status.isHidden)
        XCTAssertTrue(busy.workingIndicatorVisibleForTesting)
        let actual = try XCTUnwrap(NSColor(cgColor: try XCTUnwrap(status.fillColorForTesting))?.usingColorSpace(.sRGB))
        // The legacy method name is retained for failure attribution. The
        // approved sidebar rule now uses standard info, not the app accent.
        let appearance = try XCTUnwrap(NSAppearance(named: .darkAqua))
        var expected: NSColor?
        appearance.performAsCurrentDrawingAppearance {
            expected = NSColor(Color.blue).usingColorSpace(.sRGB)
        }
        let target = try XCTUnwrap(expected)
        XCTAssertEqual(actual.redComponent, target.redComponent, accuracy: 0.0001)
        XCTAssertEqual(actual.greenComponent, target.greenComponent, accuracy: 0.0001)
        XCTAssertEqual(actual.blueComponent, target.blueComponent, accuracy: 0.0001)
        XCTAssertEqual(actual.alphaComponent, target.alphaComponent, accuracy: 0.0001)
        let agentImage = try XCTUnwrap(busyImages.first)
        XCTAssertNotNil(agentImage.image)
        XCTAssertNotEqual(agentImage.contentTintColor, .systemPurple, "Status must not replace or tint the agent identity")
        XCTAssertFalse(idle.workingIndicatorVisibleForTesting)
        XCTAssertEqual(file.subviews.compactMap { $0 as? NSImageView }.count, 1)
        XCTAssertEqual(file.subviews.compactMap { $0 as? NativeIconStatusBadge }.filter { !$0.isHidden }.count, 0)
    }

    func testSelectionRepaintsHierarchyAndCloseGlyphWithoutReplacingEitherChip() throws {
        let bar = ChatTabBarView()
        let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: "Claude", agent: "claude", busy: false, modelLabel: "Opus 5.5"),
            .init(id: 1, title: "Codex", agent: "codex", busy: false, modelLabel: "GPT-5.1 Codex")
        ]
        apply(bar, items: items, selected: 0)
        let first = try XCTUnwrap(bar.chipView(for: 0))
        let second = try XCTUnwrap(bar.chipView(for: 1))
        let firstText = try XCTUnwrap(first.subviews.compactMap { $0 as? NSTextField }.first)
        let secondText = try XCTUnwrap(second.subviews.compactMap { $0 as? NSTextField }.first)
        let firstClose = try XCTUnwrap(first.subviews.compactMap { $0 as? NSButton }.first)
        let secondClose = try XCTUnwrap(second.subviews.compactMap { $0 as? NSButton }.first)
        XCTAssertEqual(firstText.textColor, .labelColor)
        XCTAssertEqual(secondText.textColor, .secondaryLabelColor)
        XCTAssertGreaterThan(firstClose.alphaValue, secondClose.alphaValue)
        XCTAssertFalse(secondClose.isHidden, "Quiet does not remove the close target or accessibility control")
        apply(bar, items: items, selected: 1)
        XCTAssertTrue(bar.chipView(for: 0) === first)
        XCTAssertTrue(bar.chipView(for: 1) === second)
        XCTAssertEqual(firstText.textColor, .secondaryLabelColor)
        XCTAssertEqual(secondText.textColor, .labelColor)
        XCTAssertLessThan(firstClose.alphaValue, secondClose.alphaValue)
    }

    func testEffortChangeInvalidatesPresentationAndKeepsTabIdentity() throws {
        let bar = ChatTabBarView()
        var items = [ChatTabStrip.Item(id: 4, title: "Claude", agent: "claude", busy: false,
                                      modelLabel: "Opus 5.5", effort: "low")]
        apply(bar, items: items, selected: 4)
        let before = try XCTUnwrap(bar.chipView(for: 4))
        items[0].effort = "high"
        apply(bar, items: items, selected: 4)
        let after = try XCTUnwrap(bar.chipView(for: 4))
        XCTAssertFalse(before === after, "The redraw signature must include effort")
        XCTAssertEqual(after.item.id, 4)
        XCTAssertEqual(after.item.displayTitle, "Claude")
        XCTAssertTrue(after.item.helpText.contains("Opus 5.5"))
        XCTAssertTrue(after.item.helpText.contains("Requested effort: high"))
        XCTAssertEqual(after.item.accessibilityText, after.item.helpText)
        XCTAssertEqual(bar.selectedID, 4)
        XCTAssertEqual(ChatTabBarView.chipHeight, 28)
    }
    func testMountedCaptionAndReservedCloseTargetRemainSeparatedAndCentered() throws {
        _ = NSApplication.shared
        let content = NSView(frame: NSRect(x: 0, y: 0, width: 640, height: 48))
        let window = NSWindow(contentRect: content.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = content
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let bar = ChatTabBarView()
        content.addSubview(bar)
        NSLayoutConstraint.activate([
            bar.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 8),
            bar.topAnchor.constraint(equalTo: content.topAnchor, constant: 7),
            bar.heightAnchor.constraint(equalToConstant: 34),
        ])
        let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: "Claude", agent: "claude", busy: false, modelLabel: "Opus 5.5", effort: "high"),
            .init(id: 1, title: "Codex", agent: "codex", busy: true, modelLabel: "GPT-5.1 Codex", effort: "medium")
        ]
        apply(bar, items: items, selected: 0)
        // Match ChatTabBarRepresentable.sizeThatFits: the horizontal scroll
        // content receives its fitting width, not the viewport's width.
        let fittingWidth = bar.fittingSize.width
        let offeredWidth = try XCTUnwrap(fittingWidth.isFinite && fittingWidth > 0 ? fittingWidth : nil,
                                         "INSTRUMENT_INVALID: real-host fitting width was not admitted")
        bar.widthAnchor.constraint(equalToConstant: offeredWidth).isActive = true
        window.setIsVisible(true)
        content.layoutSubtreeIfNeeded()
        for id in [0, 1] {
            let chip = try XCTUnwrap(bar.chipView(for: id))
            let caption = try XCTUnwrap(chip.subviews.compactMap { $0 as? NSTextField }.first)
            let close = try XCTUnwrap(chip.subviews.compactMap { $0 as? NSButton }.first)
            // The retained R1 trace distinguishes alignment constraints from
            // native frames: close alignment height16 occupies a20px frame.
            // Keep both coordinate systems observed and their contracts separate.
            let captionAlignment = caption.alignmentRect(forFrame: caption.frame)
            let closeAlignment = close.alignmentRect(forFrame: close.frame)
            func rect(_ value: NSRect) -> [String: Double] {
                ["x": Double(value.minX), "y": Double(value.minY),
                 "width": Double(value.width), "height": Double(value.height)]
            }
            func insets(_ value: NSEdgeInsets) -> [String: Double] {
                ["top": Double(value.top), "left": Double(value.left),
                 "bottom": Double(value.bottom), "right": Double(value.right)]
            }
            func itemName(_ item: AnyObject?) -> String {
                if item === caption { return "caption" }
                if item === close { return "close" }
                if item === chip { return "chip" }
                return item == nil ? "none" : "other"
            }
            let constraints: [[String: Any]] = (chip.constraints + caption.constraints + close.constraints).map {
                ["first": itemName($0.firstItem as AnyObject?),
                 "first_attribute": $0.firstAttribute.rawValue,
                 "second": itemName($0.secondItem as AnyObject?),
                 "second_attribute": $0.secondAttribute.rawValue,
                 "relation": $0.relation.rawValue, "constant": Double($0.constant),
                 "multiplier": Double($0.multiplier), "priority": Double($0.priority.rawValue),
                 "active": $0.isActive]
            }
            let observedClosePoint = chip.convert(NSPoint(x: close.frame.midX, y: close.frame.midY), to: bar)
            let observation: [String: Any] = [
                "tab_id": id,
                "bar_offered_width": Double(offeredWidth),
                "bar_ambiguous": bar.hasAmbiguousLayout,
                "chip": ["frame": rect(chip.frame), "bounds": rect(chip.bounds),
                         "ambiguous": chip.hasAmbiguousLayout],
                "caption": ["frame": rect(caption.frame), "alignment": rect(captionAlignment),
                            "insets": insets(caption.alignmentRectInsets),
                            "roundtrip_frame": rect(caption.frame(forAlignmentRect: captionAlignment))],
                "close": ["frame": rect(close.frame), "alignment": rect(closeAlignment),
                          "insets": insets(close.alignmentRectInsets),
                          "roundtrip_frame": rect(close.frame(forAlignmentRect: closeAlignment))],
                "frame_gap": Double(close.frame.minX - caption.frame.maxX),
                "alignment_gap": Double(closeAlignment.minX - captionAlignment.maxX),
                "physical_overlap": caption.frame.intersects(close.frame),
                "close_hit_delivered": chip.hitTest(observedClosePoint) === close,
                "constraints": constraints,
            ]
            let observedData = try JSONSerialization.data(withJSONObject: observation, options: [.sortedKeys])
            var observationLine = Data("CM_TAB_GEOMETRY ".utf8)
            observationLine.append(observedData)
            observationLine.append(0x0A)
            FileHandle.standardError.write(observationLine)
            XCTAssertGreaterThan(chip.frame.width, 0, "Mounted layout must be observed")
            XCTAssertGreaterThan(caption.frame.width, 0)
            XCTAssertEqual(chip.frame.height, 28, accuracy: 0.5)
            XCTAssertEqual(caption.frame.midY, chip.bounds.midY, accuracy: 0.5)
            XCTAssertEqual(close.frame.midY, chip.bounds.midY, accuracy: 0.5)
            XCTAssertEqual(close.frame.width, 16, accuracy: 0.5)
            XCTAssertEqual(closeAlignment.width, 16, accuracy: 0.5)
            XCTAssertEqual(closeAlignment.height, 16, accuracy: 0.5)
            XCTAssertGreaterThanOrEqual(close.frame.height, 16,
                                        "The physical close target cannot shrink below its alignment height")
            XCTAssertLessThanOrEqual(captionAlignment.maxX + 4, closeAlignment.minX + 0.5,
                                     "Auto Layout must preserve its declared alignment-rectangle gap")
            XCTAssertLessThanOrEqual(caption.frame.maxX, close.frame.minX + 0.5,
                                     "Physical caption and close target may not overlap")
            XCTAssertFalse(caption.frame.intersects(close.frame))
            XCTAssertEqual(close.frame(forAlignmentRect: closeAlignment), close.frame)
            XCTAssertEqual(caption.frame(forAlignmentRect: captionAlignment), caption.frame)
            XCTAssertTrue(chip.bounds.contains(close.frame))
            XCTAssertEqual(caption.font?.pointSize, 12)
            let closePoint = chip.convert(NSPoint(x: close.frame.midX, y: close.frame.midY), to: bar)
            XCTAssertTrue(chip.hitTest(closePoint) === close,
                          "Reserved close target must still route independently of tab selection")
        }
    }

    func testLargeUnknownModelIsBoundedBeforeTheNativeFieldButFullEvidenceRemains() throws {
        let model = String(repeating: "x", count: 64 * 1024) + "-release-123.456"
        let item = ChatTabStrip.Item(id: 9, title: "Codex", agent: "codex", busy: false,
                                    modelLabel: model, effort: "high")
        let bar = ChatTabBarView()
        apply(bar, items: [item], selected: 9)
        let chip = try XCTUnwrap(bar.chipView(for: 9))
        let field = try XCTUnwrap(chip.subviews.compactMap { $0 as? NSTextField }.first)
        XCTAssertEqual(field.lineBreakMode, .byTruncatingTail,
                       "Chat short captions use tail truncation; file captions keep their independent middle policy")
        XCTAssertLessThanOrEqual(field.stringValue.count, 128)
        XCTAssertLessThanOrEqual(field.stringValue.utf16.count, 256)
        XCTAssertEqual(field.stringValue, "Codex")
        XCTAssertFalse(field.stringValue.contains("(H)"))
        XCTAssertEqual(item.displayTitle, "Codex")
        // Retain the defensive formatter opposite independently: model strings
        // are no longer admitted as the ordinary short tab caption.
        let admittedModel = ChatTargetCaption.nativeLabel("Codex " + model)
        XCTAssertLessThanOrEqual(admittedModel.count, 128)
        XCTAssertLessThanOrEqual(admittedModel.utf16.count, 256)
        XCTAssertTrue(admittedModel.hasPrefix("Codex "))
        XCTAssertTrue(admittedModel.contains("…"))
        XCTAssertTrue(admittedModel.contains("release-123.456"))
        XCTAssertTrue(item.helpText.contains(model))
        XCTAssertEqual(chip.accessibilityLabel(), item.helpText)
        XCTAssertEqual(ChatTargetCaption.nativeLabel("Claude Opus 5.5", effortBadge: "H"),
                       "Claude Opus 5.5", "Ordinary appearance still uses pixel layout, not the generous admission ceiling")
    }

    func testSingleHugeCombiningGraphemeCannotEvadeNativeShapingAdmission() throws {
        let model = "a" + String(repeating: "\u{301}", count: 64 * 1024)
        XCTAssertEqual(model.count, 1, "The synthetic opposite must exercise the physical limit")
        let admittedModel = ChatTargetCaption.nativeLabel("Codex " + model)
        XCTAssertLessThanOrEqual(admittedModel.count, 128)
        XCTAssertLessThanOrEqual(admittedModel.utf16.count, 256)
        XCTAssertTrue(admittedModel.contains("…"))
        let item = ChatTabStrip.Item(id: 10, title: "Codex", agent: "codex", busy: false,
                                    modelLabel: model, effort: "high")
        let bar = ChatTabBarView()
        apply(bar, items: [item], selected: 10)
        let chip = try XCTUnwrap(bar.chipView(for: 10))
        let field = try XCTUnwrap(chip.subviews.compactMap { $0 as? NSTextField }.first)
        XCTAssertLessThanOrEqual(field.stringValue.count, 128)
        XCTAssertLessThanOrEqual(field.stringValue.utf16.count, 256)
        XCTAssertFalse(field.stringValue.contains("(H)"))
        XCTAssertTrue(item.helpText.contains(model))
        XCTAssertEqual(chip.accessibilityLabel(), item.helpText)
    }

    func testHugeCustomTitleStillPassesThroughPhysicalNativeShapingAdmission() throws {
        let title = "a" + String(repeating: "\u{301}", count: 64 * 1024)
        let model = "custom-model-8.2"
        XCTAssertEqual(title.count, 1, "Character clipping alone must not hide the physical opposite")
        let item = ChatTabStrip.Item(id: 12, title: title, agent: "local", busy: false,
                                    modelLabel: model)
        XCTAssertEqual(item.displayTitle, title, "Direct custom titles retain their full single grapheme before native admission")
        let bar = ChatTabBarView()
        apply(bar, items: [item], selected: 12)
        let chip = try XCTUnwrap(bar.chipView(for: 12))
        let field = try XCTUnwrap(chip.subviews.compactMap { $0 as? NSTextField }.first)
        XCTAssertLessThanOrEqual(field.stringValue.count, 128)
        XCTAssertLessThanOrEqual(field.stringValue.utf16.count, 256)
        XCTAssertTrue(field.stringValue.contains("…"))
        XCTAssertTrue(item.helpText.contains(title))
        XCTAssertTrue(item.helpText.contains(model))
        XCTAssertEqual(chip.accessibilityLabel(), item.helpText)
        XCTAssertEqual(bar.selectedID, 12)
    }

}

import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabIconBaselineTests: XCTestCase {
    private func apply(_ items: [ChatTabStrip.Item], to bar: ChatTabBarView) {
        bar.apply(items: items, selected: 7, paneKey: "synthetic-agent-icon-baseline",
                  accent: .systemPurple, style: .glass, dark: true, canStartDrag: false,
                  onSelect: { _ in }, onClose: { _ in }, closable: { _ in true },
                  onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
                  colourLevel: .calm, statusStyle: .standard)
    }

    func testIdleKnownAgentHasAnIdentifyingImage() throws {
        let bar = ChatTabBarView()
        apply([.init(id: 7, title: "Claude", agent: "claude", busy: false)], to: bar)
        let chip = try XCTUnwrap(bar.chipView(for: 7))
        let images = chip.subviews.compactMap { $0 as? NSImageView }.filter { $0.image != nil }
        XCTAssertEqual(images.count, 1, "An idle chat still needs its agent identity mark")
        XCTAssertEqual(chip.item.id, 7)
    }

    func testAgentOnlyChangeInvalidatesTheNativeChip() throws {
        let bar = ChatTabBarView()
        apply([.init(id: 7, title: "Review", agent: "claude", busy: false)], to: bar)
        let before = try XCTUnwrap(bar.chipView(for: 7))
        apply([.init(id: 7, title: "Review", agent: "codex", busy: false)], to: bar)
        let after = try XCTUnwrap(bar.chipView(for: 7))
        XCTAssertFalse(after === before, "Agent identity is a visible native rendering input")
        XCTAssertEqual(after.item.agent, "codex", "A stable title cannot retain the previous agent")
        XCTAssertEqual(after.item.id, 7)
        XCTAssertEqual(bar.selectedID, 7)
    }

    func testWorkingStatusAndFileIdentityRemainPresent() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let bar = ChatTabBarView()
        apply([.init(id: 7, title: "Codex", agent: "codex", busy: true),
               .init(id: 12, title: "note.md", agent: "", busy: false, filePath: "note.md")], to: bar)
        let busy = try XCTUnwrap(bar.chipView(for: 7))
        let file = try XCTUnwrap(bar.chipView(for: 12))
        let badge = try XCTUnwrap(busy.subviews.compactMap { $0 as? NativeIconStatusBadge }.first)
        XCTAssertFalse(badge.isHidden, "The independent working badge must remain visible")
        let fill = try XCTUnwrap(badge.fillColorForTesting)
        let actual = try XCTUnwrap(NSColor(cgColor: fill)?.usingColorSpace(.sRGB))
        // Standard working uses the sidebar's info role, independently of
        // the purple app accent. The owned fixture has no status overrides.
        let appearance = try XCTUnwrap(NSAppearance(named: .darkAqua))
        var resolvedExpected: NSColor?
        appearance.performAsCurrentDrawingAppearance {
            resolvedExpected = NSColor(Color.blue).usingColorSpace(.sRGB)
        }
        let expected = try XCTUnwrap(resolvedExpected)
        XCTAssertEqual(actual.redComponent, expected.redComponent, accuracy: 0.0001)
        XCTAssertEqual(actual.greenComponent, expected.greenComponent, accuracy: 0.0001)
        XCTAssertEqual(actual.blueComponent, expected.blueComponent, accuracy: 0.0001)
        XCTAssertEqual(actual.alphaComponent, expected.alphaComponent, accuracy: 0.0001)
        XCTAssertEqual(file.subviews.compactMap { $0 as? NSImageView }.filter { $0.image != nil }.count, 1)
        XCTAssertEqual(file.item.filePath, "note.md")
        XCTAssertTrue(busy.item.helpText.contains("Working"))
    }
}

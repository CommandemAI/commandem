// Source proposal only. Root owns integration and controlled RED/GREEN execution.
import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabAgentIconIntegrationProposalTests: XCTestCase {
    private func apply(_ items: [ChatTabStrip.Item], to bar: ChatTabBarView,
                       selected: Int = 7, onSelect: @escaping (Int) -> Void = { _ in }) {
        bar.apply(items: items, selected: selected, paneKey: "agent-icon-integration",
                  accent: .systemPurple, style: .glass, dark: true, canStartDrag: false,
                  onSelect: onSelect, onClose: { _ in }, closable: { _ in true },
                  onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
    }

    private func images(in chip: ChatTabChipView) -> [NSImageView] {
        chip.subviews.compactMap { $0 as? NSImageView }.filter { $0.image != nil && !$0.isHidden }
    }

    func testWorkingChatKeepsAgentMarkAndSeparateStatus() throws {
        let mark = AgentIconImages.image(for: .codex)
        let bar = ChatTabBarView()
        apply([.init(id: 7, title: "Review", agent: "codex", busy: true)], to: bar)
        let chip = try XCTUnwrap(bar.chipView(for: 7))
        let views = images(in: chip)
        XCTAssertEqual(views.count, 1, "Agent identity remains the one visible template image")
        let identity = try XCTUnwrap(views.first { $0.image === mark })
        let status = try XCTUnwrap(chip.subviews.compactMap { $0 as? NativeIconStatusBadge }.first)
        XCTAssertFalse(status.isHidden, "The independent native state layer must be visible")
        XCTAssertTrue(chip.workingIndicatorVisibleForTesting)
        let fill = try XCTUnwrap(status.fillColorForTesting)
        let actualColour = try XCTUnwrap(NSColor(cgColor: fill)?.usingColorSpace(.sRGB))
        let expectedColour = try XCTUnwrap(NativeIconStatusColours.resolve(style: .standard, theme: ThemeStore.current, dark: true).ink(.working).usingColorSpace(.sRGB))
        XCTAssertEqual(actualColour.redComponent, expectedColour.redComponent, accuracy: 0.0001)
        XCTAssertEqual(actualColour.greenComponent, expectedColour.greenComponent, accuracy: 0.0001)
        XCTAssertEqual(actualColour.blueComponent, expectedColour.blueComponent, accuracy: 0.0001)
        XCTAssertEqual(actualColour.alphaComponent, expectedColour.alphaComponent, accuracy: 0.0001)
        XCTAssertNotEqual(identity.contentTintColor, .systemPurple, "Working status must not replace/tint the identity layer")
        XCTAssertTrue(chip.item.helpText.contains("Working"))

        apply([.init(id: 7, title: "Review", agent: "codex", busy: false)], to: bar)
        let idle = try XCTUnwrap(bar.chipView(for: 7))
        XCTAssertFalse(idle.workingIndicatorVisibleForTesting)
        XCTAssertEqual(images(in: idle).count, 1)
        XCTAssertTrue(images(in: idle)[0].image === mark)
        XCTAssertFalse(idle.item.helpText.contains("Working"))
    }

    func testKnownACPUnknownACPAndUnknownAgentRenderTheirFiniteFallbacks() throws {
        let fixtures: [(String, AgentIconKind)] = [
            ("acp:codex", .codex), ("acp:future", .acp), ("future", .unknown),
            ("local", .local), ("acp:claude --other", .acp),
        ]
        for (agent, kind) in fixtures {
            let expected = AgentIconImages.image(for: kind)
            let bar = ChatTabBarView()
            apply([.init(id: 7, title: "Review", agent: agent, busy: false,
                         modelLabel: kind == .local ? "fixture:8b" : nil)], to: bar)
            let views = images(in: try XCTUnwrap(bar.chipView(for: 7)))
            XCTAssertEqual(views.count, 1, agent)
            XCTAssertTrue(views.first?.image === expected, agent)
        }
    }

    func testEqualValueAndCallbackOnlyReapplyDoNoImageWorkAndUseFreshCallback() throws {
        let items: [ChatTabStrip.Item] = [
            .init(id: 7, title: "Review", agent: "codex", busy: true),
            .init(id: 8, title: "Write", agent: "claude", busy: false),
        ]
        let bar = ChatTabBarView()
        var calls: [String] = []
        apply(items, to: bar, onSelect: { calls.append("old:\($0)") })
        let chip = try XCTUnwrap(bar.chipView(for: 7))
        let generation = bar.mountGeneration
        let lookupCount = AgentIconImages.lookupCountForTesting
        let creationCount = AgentIconImages.creationCountForTesting
        apply(Array(items), to: bar, onSelect: { calls.append("new:\($0)") })
        XCTAssertTrue(bar.chipView(for: 7) === chip)
        XCTAssertEqual(bar.mountGeneration, generation)
        XCTAssertEqual(AgentIconImages.lookupCountForTesting, lookupCount)
        XCTAssertEqual(AgentIconImages.creationCountForTesting, creationCount)
        bar.selectChip(7)
        XCTAssertEqual(calls, ["new:7"])

        apply(items, to: bar, selected: 8)
        XCTAssertTrue(bar.chipView(for: 7) === chip, "Selection repaint preserves pressed/drag source identity")
        XCTAssertEqual(bar.mountGeneration, generation)
        XCTAssertEqual(AgentIconImages.lookupCountForTesting, lookupCount)
        XCTAssertEqual(AgentIconImages.creationCountForTesting, creationCount)
    }

    func testAgentOnlyChangeRebuildsAndFileTabKeepsDocumentIdentity() throws {
        let bar = ChatTabBarView()
        apply([.init(id: 7, title: "Review", agent: "claude", busy: false)], to: bar)
        let original = try XCTUnwrap(bar.chipView(for: 7))
        let codex = AgentIconImages.image(for: .codex)
        apply([.init(id: 7, title: "Review", agent: "codex", busy: false)], to: bar)
        let changed = try XCTUnwrap(bar.chipView(for: 7))
        XCTAssertFalse(changed === original)
        XCTAssertTrue(images(in: changed).first?.image === codex)
        let lookups = AgentIconImages.lookupCountForTesting
        apply([.init(id: 7, title: "note.md", agent: "codex", busy: false, filePath: "note.md")], to: bar)
        let file = try XCTUnwrap(bar.chipView(for: 7))
        XCTAssertEqual(images(in: file).count, 1)
        XCTAssertFalse(images(in: file).first?.image === codex)
        XCTAssertEqual(AgentIconImages.lookupCountForTesting, lookups,
                       "File tab preserves existing document icon rather than looking up an agent")
    }
}

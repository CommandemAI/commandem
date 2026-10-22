import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabHoverCardHostedTests: XCTestCase {
    private func snapshot(_ project: String = "Fixture") -> ChatTabHoverSnapshot {
        ChatTabHoverSnapshot(project: project, agentLabel: "Fixture engine",
            modelLabel: "Fixture model 5.1", resolvedModelID: "fixture-model-5.1",
            effortLabel: "High", account: "fixture-profile", stateLabel: "Idle",
            contextDetail: "Context 12%", turnCount: 4, pendingApprovals: 0)
    }

    private func mount(provider: ((Int) async -> ChatTabHoverSnapshot?)?,
                       hoverScope: String = "fixture-project",
                       onSelect: @escaping (Int) -> Void = { _ in }) -> (NSWindow, ChatTabBarView) {
        _ = NSApplication.shared
        let bar = ChatTabBarView()
        bar.apply(items: [.init(id: 0, title: "Fixture", agent: "local", busy: false,
                                modelLabel: "Fixture model 5.1")], selected: 0,
                  paneKey: "fixture-hover", accent: .controlAccentColor, style: .glass,
                  dark: false, canStartDrag: false, onSelect: onSelect, onClose: { _ in },
                  onAdd: {}, closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
                  moveAction: { _, _ in nil }, hoverSnapshot: provider, hoverScope: hoverScope)
        bar.frame = NSRect(x: 0, y: 0, width: 300, height: 40)
        let window = NSWindow(contentRect: bar.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = bar
        window.orderFront(nil)
        bar.layoutSubtreeIfNeeded()
        return (window, bar)
    }

    private func event(_ window: NSWindow, type: NSEvent.EventType) -> NSEvent {
        NSEvent.enterExitEvent(with: type, location: .zero, modifierFlags: [], timestamp: 0,
                              windowNumber: window.windowNumber, context: nil,
                              eventNumber: 0, trackingNumber: 0, userData: nil)!
    }

    func testNativeHoverIsLazyAndPublishesReadOnlyCardAfterDwell() async throws {
        var calls = 0
        var selected: [Int] = []
        let (window, bar) = mount(provider: { _ in calls += 1; return self.snapshot() },
                                  onSelect: { selected.append($0) })
        defer { window.close(); ChatTabHoverCardController.shared.hideAll() }
        let chip = try XCTUnwrap(bar.chipView(for: 0), "Native chip is the observer's positive control")
        XCTAssertEqual(calls, 0, "Mount/render must not collect telemetry")
        chip.mouseEntered(with: event(window, type: .mouseEntered))
        XCTAssertEqual(calls, 0, "Pointer entry alone must not collect telemetry")
        try await Task.sleep(nanoseconds: 850_000_000)
        XCTAssertEqual(calls, 1)
        let panel = try XCTUnwrap(ChatTabHoverCardController.shared.debugPanel)
        XCTAssertTrue(panel.isVisible)
        XCTAssertTrue(panel.ignoresMouseEvents, "Card cannot steal tab clicks or drags")
        XCTAssertEqual(ChatTabHoverCardController.shared.debugSnapshot?.resolvedModelID, "fixture-model-5.1")
        XCTAssertEqual(chip.accessibilityLabel(), chip.item.accessibilityText)
        XCTAssertNil(chip.accessibilityHelp(), "Card capability suppresses duplicate native help")
        XCTAssertNil(chip.toolTip, "Rich card must not race a native duplicate tooltip")
        XCTAssertTrue(chip.accessibilityPerformPress())
        XCTAssertEqual(selected, [0], "The mounted native action must still select the same tab")
        chip.mouseExited(with: event(window, type: .mouseExited))
        XCTAssertFalse(panel.isVisible)
    }

    func testExitBeforeDwellDoesNotInvokeProvider() async throws {
        var calls = 0
        let (window, bar) = mount(provider: { _ in calls += 1; return self.snapshot() })
        defer { window.close(); ChatTabHoverCardController.shared.hideAll() }
        let chip = try XCTUnwrap(bar.chipView(for: 0))
        chip.mouseEntered(with: event(window, type: .mouseEntered))
        chip.mouseExited(with: event(window, type: .mouseExited))
        try await Task.sleep(nanoseconds: 800_000_000)
        XCTAssertEqual(calls, 0)
    }

    func testAsyncResultCannotShowAfterTheChipWasUnmounted() async throws {
        var completion: CheckedContinuation<ChatTabHoverSnapshot?, Never>?
        let (window, bar) = mount(provider: { _ in
            await withCheckedContinuation { completion = $0 }
        })
        defer { window.close(); ChatTabHoverCardController.shared.hideAll() }
        let chip = try XCTUnwrap(bar.chipView(for: 0))
        chip.mouseEntered(with: event(window, type: .mouseEntered))
        try await Task.sleep(nanoseconds: 800_000_000)
        let pending = try XCTUnwrap(completion, "Dwell must reach the real async provider")
        window.contentView = nil
        pending.resume(returning: snapshot("Retired fixture"))
        await Task.yield()
        XCTAssertFalse(ChatTabHoverCardController.shared.debugPanel?.isVisible ?? false)
    }

    func testFallbackNativeHelpAndAccessibilityRemainAvailableWithoutCard() throws {
        let (window, bar) = mount(provider: nil)
        defer { window.close() }
        let chip = try XCTUnwrap(bar.chipView(for: 0))
        XCTAssertEqual(chip.toolTip, chip.item.helpText)
        XCTAssertEqual(chip.accessibilityHelp(), chip.item.helpText)
    }

    func testChangedHoverScopeRejectsInflightCardWithoutCancellingUnrelatedRender() async throws {
        var completion: CheckedContinuation<ChatTabHoverSnapshot?, Never>?
        let provider: (Int) async -> ChatTabHoverSnapshot? = { _ in
            await withCheckedContinuation { completion = $0 }
        }
        let (window, bar) = mount(provider: provider, hoverScope: "project-a")
        defer { window.close(); ChatTabHoverCardController.shared.hideAll() }
        let oldChip = try XCTUnwrap(bar.chipView(for: 0))
        let originalMount = bar.mountGeneration
        oldChip.mouseEntered(with: event(window, type: .mouseEntered))
        try await Task.sleep(nanoseconds: 800_000_000)
        let pending = try XCTUnwrap(completion, "The real async provider must be in flight")
        func apply(scope: String) {
            bar.apply(items: bar.items, selected: bar.selectedID, paneKey: bar.paneKey,
                      accent: .controlAccentColor, style: .glass, dark: false,
                      canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                      onAdd: {}, closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
                      moveAction: { _, _ in nil }, hoverSnapshot: provider, hoverScope: scope)
        }
        apply(scope: "project-a")
        XCTAssertEqual(bar.mountGeneration, originalMount, "Rebinding callbacks is not a new hover owner")
        XCTAssertTrue(bar.chipView(for: 0) === oldChip)
        apply(scope: "project-b")
        XCTAssertNotEqual(bar.mountGeneration, originalMount, "Scope alone must invalidate ownership")
        XCTAssertFalse(bar.chipView(for: 0) === oldChip)
        pending.resume(returning: snapshot("Retired project-a"))
        try await Task.sleep(nanoseconds: 100_000_000)
        XCTAssertFalse(ChatTabHoverCardController.shared.debugPanel?.isVisible ?? false)
    }

    func testFileKeepsNativeHelpEvenWhenConversationCardsAreAvailable() throws {
        let (window, bar) = mount(provider: { _ in self.snapshot() })
        defer { window.close() }
        let file = ChatTabStrip.Item(id: 0, title: "readme.md", agent: "", busy: false,
                                     filePath: "docs/readme.md")
        bar.apply(items: [file], selected: 0, paneKey: bar.paneKey,
                  accent: .controlAccentColor, style: .glass, dark: false,
                  canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                  onAdd: {}, closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
                  moveAction: { _, _ in nil }, hoverSnapshot: { _ in self.snapshot() })
        let chip = try XCTUnwrap(bar.chipView(for: 0))
        XCTAssertEqual(chip.toolTip, "docs/readme.md")
        XCTAssertEqual(chip.accessibilityHelp(), "docs/readme.md")
    }

    func testAnOldOwnersExitCannotDismissAnotherTabsCard() throws {
        _ = NSApplication.shared
        let controller = ChatTabHoverCardController.shared
        defer { controller.hideAll() }
        let old = UUID(), current = UUID()
        controller.show(snapshot("First"), owner: old, near: .zero)
        controller.show(snapshot("Second"), owner: current, near: .zero)
        controller.hide(owner: old)
        XCTAssertTrue(try XCTUnwrap(controller.debugPanel).isVisible)
        XCTAssertEqual(controller.debugSnapshot?.project, "Second")
        controller.hide(owner: current)
        XCTAssertFalse(try XCTUnwrap(controller.debugPanel).isVisible)
    }
}

import AppKit
import XCTest
@testable import CommandemMenuBar

/// Trigger: owner screenshots 2026-11-25 -- the strip squeezed every tab to a
/// letter ("A...") and the overflow control was easy to miss, so the Admiral
/// tab could not be found. Decision: do what Chrome does. Tabs keep a
/// readable minimum and overflow instead of shrinking; the overflow control
/// opens a searchable list of every tab.
@MainActor
final class ChatTabSearchTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
    }

    private func crowded(_ n: Int = 14) -> [ChatTabStrip.Item] {
        let agents = ["claude", "codex", "gemini", "antigravity"]
        return (0..<n).map { i in
            ChatTabStrip.Item(id: i, title: i == 0 ? "Admiral" : "Task \(i) review notes", agent: agents[i % 4],
                              busy: i == 3, modelLabel: i % 2 == 0 ? "Opus 5.5" : "GPT-5.1 Codex",
                              needsYou: i == 5, failed: i == 7,
                              lastActive: Date(timeIntervalSinceNow: -Double(i) * 700))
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

    private func apply(_ c: ChatTabBarContainerView, _ items: [ChatTabStrip.Item], selected: Int,
                       pane: String = "tabsearch-fixture",
                       onSelect: @escaping (Int) -> Void = { _ in }, onClose: @escaping (Int) -> Void = { _ in }) {
        c.apply(items: items, selected: selected, paneKey: pane, accent: .systemPurple, style: .glass, dark: true,
                canStartDrag: false, onSelect: onSelect, onClose: onClose, onAdd: {}, closable: { _ in true },
                onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
    }

    private func drain() {
        let e = expectation(description: "main drained")
        DispatchQueue.main.async { e.fulfill() }
        wait(for: [e], timeout: 2)
    }

    // MARK: readable tabs

    func testCrowdedStripOverflowsInsteadOfShrinkingCaptionsBelowTheMinimum() throws {
        for width in [980.0, 520.0] {
            let container = ChatTabBarContainerView()
            let window = mount(container, width: width)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            apply(container, crowded(), selected: 9)
            container.layoutSubtreeIfNeeded()
            drain()
            container.layoutSubtreeIfNeeded()
            XCTAssertTrue(container.overflowing, "14 tabs at \(width)pt overflow")
            let ten = ("nnnnnnnnnn" as NSString).size(withAttributes: [.font: NSFont.systemFont(ofSize: 12)]).width
            for item in crowded() {
                let chip = try XCTUnwrap(container.bar.chipView(for: item.id))
                XCTAssertGreaterThanOrEqual(chip.frame.width, ChatTabWidthPlan.defaultMinWidth - 0.5, "tab \(item.id) at \(width)")
                let shown = ChatTargetCaption.nativeLabel(item.displayTitle) as NSString
                let want = min(ten, shown.size(withAttributes: [.font: NSFont.systemFont(ofSize: 12)]).width)
                XCTAssertGreaterThanOrEqual(chip.titleFrameForTesting.width, want - 1,
                                            "tab \(item.id) keeps room for ten characters at \(width)pt, not \"A...\"")
            }
            let scroll = try XCTUnwrap(container.subviews.compactMap { $0 as? NSScrollView }.first)
            let selected = try XCTUnwrap(container.bar.chipView(for: 9))
            XCTAssertTrue(scroll.documentVisibleRect.contains(selected.frame), "the selected tab stays visible at \(width)")
        }
    }

    // MARK: search

    func testSearchFiltersByCaptionAgentAndModel() {
        let rows = ChatTabSearch.rows(items: crowded(), selected: 0)
        XCTAssertEqual(ChatTabSearch.filter(rows, query: "").count, 14)
        XCTAssertEqual(ChatTabSearch.filter(rows, query: "admiral").map(\.id), [0], "caption")
        XCTAssertEqual(ChatTabSearch.filter(rows, query: "REVIEW NOTES 12").map(\.id), [12], "every term, any case")
        let gemini = ChatTabSearch.filter(rows, query: "gemini").map(\.id)
        XCTAssertEqual(gemini, [2, 6, 10], "agent")
        let model = ChatTabSearch.filter(rows, query: "gpt-5.1").map(\.id)
        XCTAssertEqual(model, [1, 3, 5, 7, 9, 11, 13], "model")
        XCTAssertTrue(ChatTabSearch.filter(rows, query: "nope").isEmpty)
    }

    func testRowsCarryFullCaptionSubtitleStatusAndTime() throws {
        let rows = ChatTabSearch.rows(items: crowded(), selected: 0)
        XCTAssertEqual(rows[3].status, .working)
        XCTAssertEqual(rows[5].status, .needsYou)
        XCTAssertEqual(rows[7].status, .failed)
        XCTAssertEqual(rows[1].status, .idle)
        XCTAssertEqual(rows[5].status.label, "Waiting on you")
        XCTAssertEqual(rows[1].caption, "Task 1 review notes", "the full caption, not the strip's short one")
        XCTAssertTrue(rows[1].subtitle.contains("GPT-5.1 Codex"), rows[1].subtitle)
        XCTAssertEqual(ChatTabSearch.since(Date(timeIntervalSinceNow: -30)), "now")
        XCTAssertEqual(ChatTabSearch.since(Date(timeIntervalSinceNow: -300)), "5m ago")
        XCTAssertEqual(ChatTabSearch.since(Date(timeIntervalSinceNow: -7300)), "2h ago")
        XCTAssertEqual(ChatTabSearch.since(Date(timeIntervalSinceNow: -200_000)), "2d ago")
        XCTAssertEqual(ChatTabSearch.since(nil), "not started")
    }

    private func model(selected: Int = 0, selects: @escaping (Int) -> Void = { _ in },
                       closes: @escaping (Int) -> Void = { _ in },
                       dismissed: @escaping () -> Void = {}) -> ChatTabSearchModel {
        ChatTabSearchModel(rows: ChatTabSearch.rows(items: crowded(), selected: selected), icons: [:],
                           onSelect: selects, onClose: closes, onDismiss: dismissed)
    }

    func testArrowKeysAndReturnSwitchTheTab() {
        var selected: [Int] = []
        var dismissed = 0
        let m = model(selected: 0, selects: { selected.append($0) }, dismissed: { dismissed += 1 })
        XCTAssertEqual(m.highlighted, 0, "starts on the selected tab")
        m.move(1); m.move(1)
        XCTAssertEqual(m.highlighted, 2)
        m.move(-1)
        XCTAssertEqual(m.highlighted, 1)
        m.move(-1); m.move(-1)
        XCTAssertEqual(m.highlighted, 13, "wraps at the top")
        m.query = "task 4"
        XCTAssertEqual(m.visible.map(\.id), [4])
        XCTAssertEqual(m.highlighted, 4, "typing moves the highlight into the filtered list")
        m.commit()
        XCTAssertEqual(selected, [4])
        XCTAssertEqual(dismissed, 1, "Return closes the list")
        m.dismiss()
        XCTAssertEqual(dismissed, 2, "Escape closes it too")
    }

    func testCloseFromTheListClosesTheTabAndKeepsTheListOpen() {
        var closed: [Int] = []
        var dismissed = 0
        let m = model(closes: { closed.append($0) }, dismissed: { dismissed += 1 })
        m.close(3)
        XCTAssertEqual(closed, [3])
        XCTAssertEqual(m.visible.count, 13)
        XCTAssertFalse(m.visible.contains { $0.id == 3 })
        XCTAssertEqual(dismissed, 0)
    }

    // MARK: control and shortcut

    func testOverflowControlIsAVisibleChevronWithCountThatOpensTheList() throws {
        let container = ChatTabBarContainerView()
        let window = mount(container, width: 520)
        defer { container.closeTabSearchForTesting(); window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, crowded(), selected: 0)
        container.layoutSubtreeIfNeeded()
        XCTAssertFalse(container.overflowButtonHiddenForTesting)
        XCTAssertGreaterThan(Int(container.overflowButtonTitleForTesting) ?? 0, 0, "the count is shown")
        let button = try XCTUnwrap(container.subviews.compactMap { $0 as? NSButton }.first { $0.toolTip?.hasPrefix("Search tabs") == true })
        button.performClick(nil)
        XCTAssertTrue(container.tabSearchShownForTesting)
        XCTAssertEqual(container.tabSearchModelForTesting?.visible.count, 14, "every tab, hidden or not")
    }

    func testShortcutOpensThePanesTabSearch() throws {
        let chord = try XCTUnwrap(KBCommandAction.navigation.first { $0.command == "chatTab:search" }?.defaultBinding)
        XCTAssertEqual(chord, KeyBinding(key: "a", cmd: true, opt: true))
        // Cmd-Shift-A is Home's "focus first approval"; the default must not reuse it.
        XCTAssertNotEqual(chord, KeyBinding(key: "a", cmd: true, shift: true))
        let others = KBCommandAction.all.filter { $0.command != "chatTab:search" }.compactMap(\.defaultBinding)
        XCTAssertFalse(others.contains(chord), "no other default uses the chord")

        let container = ChatTabBarContainerView()
        let window = mount(container, width: 980)
        defer { container.closeTabSearchForTesting(); window.orderOut(nil); window.contentView = nil; window.close() }
        apply(container, crowded(4), selected: 0, pane: "shortcut-pane")
        XCTAssertFalse(container.tabSearchShownForTesting)
        XCTAssertFalse(ChatTabSearchRegistry.open(pane: "no-such-pane"))
        XCTAssertTrue(ChatTabSearchRegistry.open(pane: "shortcut-pane"))
        XCTAssertTrue(container.tabSearchShownForTesting)
    }
}

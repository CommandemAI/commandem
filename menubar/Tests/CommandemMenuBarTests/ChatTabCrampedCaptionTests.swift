import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner decision 2026-11-27 for the cramped tab strip: when a chip is too
/// narrow for brand plus family it shows the family alone ("Sonnet", "Flash",
/// "Coder"), and the full caption stays in the hover text and the hover card.
@MainActor
final class ChatTabCrampedCaptionTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
    }

    private func items(_ rows: [(String, String?)], names: [Int: ChatTabShortLabel.Name] = [:]) -> [ChatTabStrip.Item] {
        ChatTabStrip.items(ids: Array(rows.indices), agent: { rows[$0].0 }, busy: { _ in false },
                           modelLabel: { rows[$0].1 }, name: { names[$0] ?? .automatic })
    }

    func testFamilyAloneForBrandPlusFamilyCaptions() {
        let result = items([("claude", "claude-sonnet-5-5"), ("gemini", "gemini-2.5-flash"),
                            ("local", "qwen3-coder:30b"), ("antigravity", "gemini-3.8-flash-medium"),
                            ("claude", "claude-opus-5-5"), ("claude", "claude-opus-4-1")])
        XCTAssertEqual(result.map(\.displayTitle),
                       ["Claude Sonnet", "Gemini Flash", "Qwen Coder", "Antigravity Flash", "Claude Opus", "Claude Opus 2"])
        XCTAssertEqual(result.map(\.familyTitle), ["Sonnet", "Flash", "Coder", "Flash", "Opus", "Opus 2"])
    }

    func testNoFamilyAloneForOneWordCustomOrUnknownCaptions() {
        let result = items([("codex", "gpt-5.1-codex"), ("claude", "claude-opus-5-5"), ("local", nil), ("claude", "default")],
                           names: [1: .custom("Release plan")])
        XCTAssertNil(result[0].familyTitle, "Codex is one word")
        XCTAssertNil(result[1].familyTitle, "a custom caption is never shortened")
        XCTAssertNil(result[2].familyTitle, "\(result[2].displayTitle) is not brand plus family")
        XCTAssertNil(result[3].familyTitle, "no model: the agent name alone")
        XCTAssertNil(ChatTabStrip.familyCaption("Qwen\u{2026}", custom: false))
    }

    func testHoverTextKeepsTheFullCaptionFirst() {
        let sonnet = items([("claude", "claude-sonnet-5-5")])[0]
        XCTAssertTrue(sonnet.helpText.hasPrefix("Claude Sonnet\n"), sonnet.helpText)
        XCTAssertTrue(sonnet.helpText.contains("Model: claude-sonnet-5-5"))
        let codex = items([("codex", "gpt-5.1-codex")])[0]
        XCTAssertFalse(codex.helpText.hasPrefix("Codex\n"), "an unshortened caption adds nothing")
    }

    func testHoverCardLeadsWithTheFullCaption() {
        let snap = ChatTabHoverSnapshot(project: "P", agentLabel: "Claude", modelLabel: "Sonnet 5.5", effortLabel: "high",
                                        stateLabel: "Idle")
        XCTAssertNil(snap.caption)
        XCTAssertEqual(snap.withCaption("Claude Sonnet").caption, "Claude Sonnet")
        XCTAssertEqual(snap.withCaption("Claude Sonnet").modelLabel, "Sonnet 5.5", "everything else is copied")
    }

    private func mount(_ container: ChatTabBarContainerView, width: CGFloat) -> NSWindow {
        _ = NSApplication.shared
        let content = NSView(frame: NSRect(x: 0, y: 0, width: width, height: 48))
        let window = OffscreenWindow(contentRect: content.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = content
        content.addSubview(container)
        NSLayoutConstraint.activate([
            container.leadingAnchor.constraint(equalTo: content.leadingAnchor),
            container.topAnchor.constraint(equalTo: content.topAnchor),
            container.widthAnchor.constraint(equalToConstant: width),
            container.heightAnchor.constraint(equalToConstant: ChatTabBarView.barHeight),
        ])
        window.setIsVisible(true)
        content.layoutSubtreeIfNeeded()
        return window
    }

    private func titles(width: CGFloat, count: Int) -> [String] {
        let rows: [(String, String)] = [("claude", "claude-opus-5-5"), ("claude", "claude-sonnet-5-5"),
            ("antigravity", "gemini-3.8-flash-medium"), ("gemini", "gemini-3-pro"), ("codex", "gpt-5.1-codex"),
            ("claude", "claude-haiku-4-5"), ("local", "qwen3-coder:30b"), ("claude", "claude-fable-5-0")]
        let list = items(Array(rows.prefix(count)))
        let container = ChatTabBarContainerView()
        let window = mount(container, width: width)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        container.apply(items: list, selected: 0, paneKey: "cramped-" + UUID().uuidString, accent: .systemPurple,
                        style: .glass, dark: true, canStartDrag: false, onSelect: { _ in }, onClose: { _ in }, onAdd: {},
                        closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
        container.layoutSubtreeIfNeeded()
        let e = expectation(description: "main drained")
        DispatchQueue.main.async { e.fulfill() }
        wait(for: [e], timeout: 2)
        container.layoutSubtreeIfNeeded()
        return list.compactMap { container.bar.chipView(for: $0.id)?.titleStringForTesting }
    }

    func testACrampedStripShowsTheFamilyAloneAndARoomyOneShowsBrandPlusFamily() {
        // At the floor width "Claude Sonnet" and "Antigravity Flash" do not fit; the others do.
        let cramped = titles(width: 520, count: 8)
        XCTAssertEqual(cramped.count, 8)
        XCTAssertEqual(cramped[1], "Sonnet", "brand plus family does not fit: \(cramped)")
        XCTAssertEqual(cramped[2], "Flash", "never an Antigravity cut to \"Antigravity...\": \(cramped)")
        XCTAssertFalse(cramped.contains("Antigravity Flash"))
        let roomy = titles(width: 980, count: 3)
        XCTAssertEqual(roomy, ["Claude Opus", "Claude Sonnet", "Antigravity Flash"], "with room the full caption shows")
    }
}

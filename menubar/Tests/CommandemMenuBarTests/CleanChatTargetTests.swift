import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class CleanChatTargetTests: XCTestCase {
    func testChatTargetsKeepModelIdentityWithoutEffortDecorations() {
        let targets = [("codex", "gpt-6.1-sol", "Codex Sol"),
                       ("codex", "gpt-6-astra", "Codex Astra"),
                       ("codex", "gpt-6-luna", "Codex Luna"),
                       ("claude", "claude-opus-5-5", "Claude Opus 5.5")]
        for (agent, model, caption) in targets {
            for effort in ["default", "low", "high", "xhigh", "max"] {
                let item = ChatTabStrip.Item(id: 7, title: agent.capitalized, agent: agent,
                    busy: false, modelLabel: model, effort: effort)
                // Slice 1 keeps the chip short; full model identity remains in detail.
                XCTAssertEqual(item.displayTitle, agent.capitalized, "SHORT_CHIP_EXPECTATION")
                XCTAssertEqual(ChatTargetCaption.label(agent: agent, model: model), caption,
                    "CLEAN_TARGET_EXPECTATION")
                XCTAssertEqual(item.id, 7)
                XCTAssertTrue(item.helpText.contains(model), "the full selected model remains evidence")
                XCTAssertTrue(item.helpText.contains("Requested effort:"))
            }
        }
        XCTAssertEqual(ChatTargetCaption.label(agent: "codex", model: "private-sol-research"),
                       "Codex private-sol-research", "arbitrary aliases must not be rewritten")
    }

    func testComposerSpellsOutRequestedReasoningAndPreservesDefault() {
        for compact in [false, true] {
            let high = ComposerProviderPill.visibleLabel(agent: "codex", model: "gpt-6.1-sol",
                                                         effort: "high", compact: compact)
            XCTAssertEqual(high, "Codex GPT-6.1-Sol · High", "FULL_MODEL_EXPECTATION")
            XCTAssertTrue(high.hasSuffix(" · High"), "FULL_REASONING_EXPECTATION")
            XCTAssertFalse(high.contains("(H)"))
            XCTAssertTrue(ComposerProviderPill.visibleLabel(agent: "claude", model: "opus",
                effort: "xhigh", compact: compact).hasSuffix(" · Extra high"), "FULL_REASONING_EXPECTATION")
            XCTAssertTrue(ComposerProviderPill.visibleLabel(agent: "codex", model: "default",
                effort: "default", compact: compact).hasSuffix(" · Default reasoning"), "FULL_REASONING_EXPECTATION")
            let unsupported = ComposerProviderPill.visibleLabel(agent: "gemini", model: "default",
                                                                 effort: "high", compact: compact)
            XCTAssertEqual(unsupported, "Gemini Default model", "do not invent a provider control")
        }
    }

    func testThinkingVisibilityIsDiscoverableBesideReasoningAndChangesOnlyDisplay() throws {
        _ = NSApplication.shared
        let suite = "clean-target-thinking-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        var agent = "claude", model = "opus", effort = "high", targetWrites = 0
        let pill = ComposerProviderPill(
            agent: Binding(get: { agent }, set: { agent = $0; targetWrites += 1 }),
            model: Binding(get: { model }, set: { model = $0; targetWrites += 1 }),
            effort: Binding(get: { effort }, set: { effort = $0; targetWrites += 1 }))
        let host = NSHostingView(rootView: pill.defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: 360, height: 48)
        let window = NSWindow(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.contentView = nil; window.orderOut(nil); window.close() }
        host.layoutSubtreeIfNeeded()
        func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
        let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }.first {
            ($0.accessibilityLabel()?.hasPrefix("Agent, ") ?? false) && $0.target is DeferredMenu.Coordinator
        })
        let coordinator = try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
        let menu = coordinator.makePrimaryMenu()
        XCTAssertTrue(menu.items.contains { $0.title == "Model" })
        XCTAssertTrue(menu.items.contains { $0.view is ComposerEffortSliderView })
        XCTAssertEqual(targetWrites, 0)
        XCTAssertTrue(ChatAppearancePrefs.showThinking)
        guard let index = menu.items.firstIndex(where: { $0.title == "Show thinking updates" }) else {
            return XCTFail("THINKING_DISCOVERY_EXPECTATION: the agent/model picker must expose thinking visibility beside reasoning")
        }
        XCTAssertEqual(menu.items[index].state, .on)
        XCTAssertTrue(menu.items[index].toolTip?.contains("does not turn model reasoning") == true)
        menu.performActionForItem(at: index)
        XCTAssertFalse(ChatAppearancePrefs.showThinking)
        let second = coordinator.makePrimaryMenu()
        let secondIndex = try XCTUnwrap(second.items.firstIndex { $0.title == "Show thinking updates" })
        XCTAssertEqual(second.items[secondIndex].state, .off)
        second.performActionForItem(at: secondIndex)
        XCTAssertTrue(ChatAppearancePrefs.showThinking)
        XCTAssertEqual(targetWrites, 0, "visibility must never change model or reasoning configuration")
        XCTAssertEqual([agent, model, effort], ["claude", "opus", "high"])
    }

    func testFileTabIdentityAndLiteralParenthesesRemainUntouched() {
        var modelReads = 0, effortReads = 0
        let items = ChatTabStrip.items(ids: [9],
            file: { ChatFileTab(id: $0, project: "Synthetic", path: "docs/plan (H).md") },
            agent: { _ in "codex" }, busy: { _ in false },
            modelLabel: { _ in modelReads += 1; return "gpt-6.1-sol" },
            effort: { _ in effortReads += 1; return "high" })
        XCTAssertEqual(items.first?.id, 9)
        XCTAssertEqual(items.first?.displayTitle, "plan (H).md")
        XCTAssertEqual(items.first?.helpText, "docs/plan (H).md")
        XCTAssertEqual(modelReads, 0)
        XCTAssertEqual(effortReads, 0)
    }
}

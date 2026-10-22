import AppKit
import XCTest
@testable import CommandemMenuBar

/// Candidate-only controls: the types below intentionally do not exist on
/// untreated f14ebae7. Never include this file in the baseline invocation.
@MainActor
final class ComposerRefinementCandidateTests: XCTestCase {
    private func commit(_ view: ComposerEffortSliderView, index: Int) {
        view.slider.integerValue = index
        _ = view.slider.sendAction(view.slider.action, to: view.slider.target)
    }

    func testNativeSliderKeepsProviderVocabularyAndDoesNotWriteWhenBuilt() {
        _ = NSApplication.shared
        let expected: [(String, [String])] = [
            ("claude", ["default", "low", "medium", "high", "xhigh", "max"]),
            ("codex", ["default", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"]),
            ("antigravity", ["default", "low", "medium", "high"]),
        ]
        for (agent, levels) in expected {
            var commits: [String] = []
            let view = ComposerEffortSliderView(agent: agent, selected: "high") { commits.append($0) }
            view.layoutSubtreeIfNeeded()
            XCTAssertEqual(view.levels, levels)
            XCTAssertEqual(view.slider.numberOfTickMarks, levels.count)
            XCTAssertEqual(view.slider.minValue, 0)
            XCTAssertEqual(view.slider.maxValue, Double(levels.count - 1))
            XCTAssertEqual(view.slider.integerValue, levels.firstIndex(of: "high"))
            XCTAssertTrue(view.slider.allowsTickMarkValuesOnly)
            XCTAssertFalse(view.slider.isContinuous, "changing the knob must commit only when tracking finishes")
            XCTAssertEqual(view.slider.accessibilityLabel(), "Reasoning effort")
            XCTAssertEqual(view.slider.accessibilityValueDescription(), "High")
            XCTAssertEqual(view.valueLabel.stringValue, "High")
            XCTAssertTrue(commits.isEmpty, "building a menu must not change selected effort")
        }
    }

    func testEveryNativeTickCommitsItsExactValueOnceWithoutAProviderCall() {
        _ = NSApplication.shared
        for agent in ["claude", "codex", "antigravity"] {
            var commits: [String] = []
            let view = ComposerEffortSliderView(agent: agent, selected: "default") { commits.append($0) }
            for (index, level) in view.levels.enumerated() {
                let before = commits.count
                commit(view, index: index)
                XCTAssertEqual(commits.count, before + (index == 0 ? 0 : 1))
                if index > 0 { XCTAssertEqual(commits.last, level) }
                let after = commits.count
                commit(view, index: index)
                XCTAssertEqual(commits.count, after, "repeating the same selected tick must not replay the action")
                XCTAssertEqual(view.valueLabel.stringValue,
                               ComposerEffortSliderView.label(level, agent: agent))
                XCTAssertEqual(view.slider.accessibilityValueDescription(), view.valueLabel.stringValue)
            }
        }
    }

    func testUnsupportedAndUnknownSelectionsAreNotSilentlyRewrittenOnOpen() {
        _ = NSApplication.shared
        for agent in ["gemini", "local", "api:synthetic"] {
            var commits: [String] = []
            let view = ComposerEffortSliderView(agent: agent, selected: "default") { commits.append($0) }
            XCTAssertEqual(view.levels, ["default"])
            XCTAssertFalse(ComposerEffortSliderView.supports(agent: agent))
            XCTAssertTrue(view.slider.isHidden)
            XCTAssertFalse(view.slider.isEnabled)
            XCTAssertTrue(commits.isEmpty)
        }
        var commits: [String] = []
        let unknown = ComposerEffortSliderView(agent: "claude", selected: "future-level") { commits.append($0) }
        XCTAssertEqual(unknown.valueLabel.stringValue, "future-level")
        XCTAssertTrue(commits.isEmpty, "opening a menu is not consent to replace an unknown setting")
    }

    func testModelAdmittedSubsetCannotReintroduceOtherProviderLevels() {
        _ = NSApplication.shared
        var commits: [String] = []
        let view = ComposerEffortSliderView(agent: "codex", selected: "high",
            levels: ["default", "low", "high"]) { commits.append($0) }
        XCTAssertEqual(view.levels, ["default", "low", "high"])
        XCTAssertEqual(view.slider.numberOfTickMarks, 3)
        XCTAssertEqual(view.slider.maxValue, 2)
        for index in view.levels.indices { commit(view, index: index) }
        XCTAssertFalse(commits.contains("max"))
        XCTAssertFalse(commits.contains("ultra"))
        let unsupported = ComposerEffortSliderView(agent: "codex", selected: "default",
            levels: []) { commits.append($0) }
        XCTAssertEqual(unsupported.levels, ["default"])
        XCTAssertFalse(unsupported.slider.isEnabled)
        XCTAssertFalse(ComposerEffortSliderView.supports(agent: "codex", levels: []))
    }

    func testCommitReadsCurrentBindingInsteadOfTheDisplayedOpeningValue() throws {
        _ = NSApplication.shared
        var current = "high", commits: [String] = []
        let view = ComposerEffortSliderView(agent: "claude", selected: current,
            readCurrentValue: { current }) { value in current = value; commits.append(value) }
        XCTAssertTrue(commits.isEmpty)
        current = "low" // unrelated existing control changed the same binding
        commit(view, index: try XCTUnwrap(view.levels.firstIndex(of: "high")))
        XCTAssertEqual(current, "high")
        XCTAssertEqual(commits, ["high"], "an old displayed value is not the current preference")
        commit(view, index: try XCTUnwrap(view.levels.firstIndex(of: "high")))
        XCTAssertEqual(commits, ["high"], "the same-current-value opposite remains a no-op")
    }

    func testCustomMenuViewsAreBuiltOnlyWhenOpenedAndRebuiltFresh() throws {
        _ = NSApplication.shared
        var lists = 0, factories = 0, commits: [String] = []
        var selected = "high"
        let coordinator = DeferredMenu.Coordinator(items: {
            lists += 1
            return [.custom(title: "Reasoning effort", builder: {
                factories += 1
                return ComposerEffortSliderView(agent: "claude", selected: selected) {
                    commits.append($0)
                }
            })]
        }, contextItems: nil)
        XCTAssertEqual(lists, 0)
        XCTAssertEqual(factories, 0)
        let firstMenu = coordinator.makePrimaryMenu()
        let first = try XCTUnwrap(firstMenu.items.first?.view as? ComposerEffortSliderView)
        XCTAssertEqual(lists, 1)
        XCTAssertEqual(factories, 1)
        XCTAssertEqual(first.valueLabel.stringValue, "High")
        XCTAssertTrue(commits.isEmpty)
        selected = "low"
        let secondMenu = coordinator.makePrimaryMenu()
        let second = try XCTUnwrap(secondMenu.items.first?.view as? ComposerEffortSliderView)
        XCTAssertFalse(first === second)
        XCTAssertEqual(lists, 2)
        XCTAssertEqual(factories, 2)
        XCTAssertEqual(second.valueLabel.stringValue, "Low")
        XCTAssertTrue(commits.isEmpty, "opening either native menu must not invoke a preference action")
    }

    func testTargetCaptionKeepsVersionsAndUsesExplicitEffortWithoutDotSeparators() {
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "claude-opus-5-5", effort: "high"),
                       "Claude Opus 5.5 (H)")
        XCTAssertEqual(ChatTargetCaption.label(agent: "codex", model: "gpt-5.1-codex", effort: "xhigh"),
                       "Codex GPT-5.1 (XH)")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "Opus 5.5", effort: "high"),
                       "Claude Opus 5.5 (H)")
        XCTAssertEqual(ChatTargetCaption.label(agent: "codex", model: "GPT-5.1 Codex"), "Codex GPT-5.1")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "opus"), "Claude Opus",
                       "an unversioned configured alias must not invent the resolved version")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "default"), "Claude Default")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: nil), "Claude")
    }

    func testUnsupportedEffortAndUnknownModelTextDoNotBecomeClaimedCapabilities() {
        for effort in ["default", "minimal", "ultra", "future"] {
            XCTAssertNil(ChatTargetCaption.effortBadge(agent: "claude", effort: effort))
        }
        XCTAssertNil(ChatTargetCaption.effortBadge(agent: "gemini", effort: "high"))
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "claude-opus-next", effort: "default"),
                       "Claude claude-opus-next")
        XCTAssertEqual(ChatTargetCaption.label(agent: "codex", model: "gpt-5.1-codex-preview"),
                       "Codex gpt-5.1-codex-preview")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "Claude Experimental"),
                       "Claude Claude Experimental", "arbitrary model text must not be silently reinterpreted")
    }
}

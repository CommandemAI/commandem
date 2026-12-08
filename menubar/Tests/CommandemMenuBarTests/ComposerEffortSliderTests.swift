import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Candidate-only controls for the native stepped effort editor. These do not
/// change owner preferences, start a provider or enter modal menu tracking.
@MainActor
final class ComposerEffortSliderTests: XCTestCase {
    func testLongConfiguredModelReservesTheSupportedEffortSuffix() {
        let model = String(repeating: "synthetic-model-", count: 12)
        for compact in [false, true] {
            let label = ComposerProviderPill.visibleLabel(agent: "claude", model: model,
                                                        effort: "high", compact: compact)
            XCTAssertTrue(label.hasSuffix(" · High"))
            XCTAssertLessThanOrEqual(label.count, compact ? 40 : 56)
            XCTAssertTrue(label.contains("…"))
            XCTAssertTrue(label.contains(" · "))
            XCTAssertFalse(label.contains(" • "))
        }
        XCTAssertEqual(ComposerProviderPill.visibleLabel(agent: "claude", model: nil,
                                                        effort: "high", compact: true), "Claude Default model · High")
        XCTAssertEqual(ComposerProviderPill.visibleLabel(agent: "gemini", model: "synthetic (H)",
                                                        effort: "high", compact: true), "synthetic (H)",
                       "raw model parentheses stay model text, never an inferred effort setting")
        XCTAssertEqual(ComposerProviderPill.visibleLabel(agent: "claude", model: "opus",
                                                        effort: "unknown", compact: true), "Opus")
    }

    func testLongVisibleCaptionKeepsTheFullModelAndPendingProfileAccessible() throws {
        _ = NSApplication.shared
        let suite = "composer-long-target-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let model = String(repeating: "synthetic-model-", count: 12)
        for compact in [false, true] {
            let pill = ComposerProviderPill(agent: .constant("claude"), model: .constant(model),
                account: "fixture-active", profileItems: { [] }, compact: compact,
                effort: .constant("high"), pendingProfile: "fixture-pending")
            let host = NSHostingView(rootView: pill.defaultAppStorage(defaults))
            host.frame = NSRect(x: 0, y: 0, width: compact ? 360 : 820, height: 48)
            let window = NSWindow(contentRect: host.frame, styleMask: .borderless,
                                  backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            defer { window.contentView = nil; window.orderOut(nil); window.close() }
            host.layoutSubtreeIfNeeded()
            func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
            let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }.first {
                ($0.accessibilityLabel()?.hasPrefix("Agent, ") ?? false)
                    && $0.target is DeferredMenu.Coordinator
            })
            let full = try XCTUnwrap(button.accessibilityLabel())
            XCTAssertTrue(full.contains(model))
            // The accessibility description now follows the Account picker label.
            XCTAssertTrue(full.contains("Account fixture-active"))
            XCTAssertTrue(full.contains("switching to fixture-pending after the current turn"))
            XCTAssertTrue(full.contains("Effort High"))
            XCTAssertFalse(full.contains("Reasoning effort"), "the spoken description says Effort, as the menu does")
            XCTAssertTrue(button.title.hasSuffix(" · High"))
            XCTAssertLessThanOrEqual(button.title.count, compact ? 40 : 56)
        }
    }

    func testConstructionUsesExactSupportedLevelsWithoutCommitting() {
        _ = NSApplication.shared
        for agent in ["claude", "codex", "antigravity"] {
            var writes: [String] = []
            let view = ComposerEffortSliderView(agent: agent, selected: "high") { writes.append($0) }
            XCTAssertEqual(view.levels, ChatEffortPrefs.all(for: agent))
            XCTAssertEqual(view.levels.first, "default")
            XCTAssertEqual(view.slider.numberOfTickMarks, view.levels.count)
            XCTAssertTrue(view.slider.allowsTickMarkValuesOnly)
            XCTAssertFalse(view.slider.isContinuous, "mouse tracking must not commit every intermediate step")
            XCTAssertEqual(view.slider.doubleValue, Double(view.levels.firstIndex(of: "high")!))
            XCTAssertEqual(view.valueLabel.stringValue, "High")
            XCTAssertTrue(writes.isEmpty, "opening the menu is inspection, not a preference mutation")
        }
    }

    func testNativeActionCommitsOnlyExactLevelAndSuppressesUnchangedValue() throws {
        _ = NSApplication.shared
        var writes: [String] = []
        let view = ComposerEffortSliderView(agent: "codex", selected: "default") { writes.append($0) }
        let action = try XCTUnwrap(view.slider.action)
        for (index, value) in view.levels.enumerated() {
            let count = writes.count
            view.slider.doubleValue = Double(index)
            XCTAssertTrue(view.slider.sendAction(action, to: view.slider.target))
            XCTAssertEqual(view.valueLabel.stringValue, ComposerEffortSliderView.label(value, agent: "codex"))
            XCTAssertEqual(writes.count, count + (index == 0 ? 0 : 1))
            if index > 0 { XCTAssertEqual(writes.last, value) }
            let settledCount = writes.count
            XCTAssertTrue(view.slider.sendAction(action, to: view.slider.target))
            XCTAssertEqual(writes.count, settledCount, "repeating an unchanged value must not rewrite the setting")
        }
        XCTAssertEqual(writes, Array(ChatEffortPrefs.all(for: "codex").dropFirst()))
    }

    func testAccessibilityDescribesTheNamedSettingInsteadOfOnlyItsIndex() {
        _ = NSApplication.shared
        let view = ComposerEffortSliderView(agent: "claude", selected: "high", onCommit: { _ in })
        XCTAssertEqual(view.slider.accessibilityLabel(), "Reasoning effort")
        XCTAssertEqual(view.slider.accessibilityValueDescription(), "High")
        view.slider.doubleValue = 0
        XCTAssertEqual(view.slider.accessibilityValueDescription(), "Provider default")
        XCTAssertNotNil(view.slider.target)
        XCTAssertNotNil(view.slider.action)
    }

    func testUnsupportedProvidersDoNotOfferAnEffortEditor() {
        for agent in ["gemini", "local", "api:synthetic", "acp:synthetic"] {
            XCTAssertFalse(ComposerEffortSliderView.supports(agent: agent))
            XCTAssertEqual(ChatEffortPrefs.all(for: agent), ["default"])
        }
        for agent in ["claude", "codex", "antigravity"] {
            XCTAssertTrue(ComposerEffortSliderView.supports(agent: agent))
        }
    }

    func testSuppliedModelLevelsCannotWidenTheProviderVocabulary() {
        _ = NSApplication.shared
        var writes: [String] = []
        let view = ComposerEffortSliderView(agent: "codex", selected: "low",
            levels: ["low", "low", "unrecognized", "ultra"]) { writes.append($0) }
        XCTAssertEqual(view.levels, ["default", "low", "ultra"])
        XCTAssertTrue(writes.isEmpty)
        XCTAssertFalse(ComposerEffortSliderView.supports(agent: "codex", levels: ["default"]))
        XCTAssertFalse(ComposerEffortSliderView.supports(agent: "gemini", levels: ["high"]))
    }

    func testAnOpenSliderComparesAnAdjustmentWithTheLiveBinding() throws {
        _ = NSApplication.shared
        var current = "low", writes: [String] = []
        let view = ComposerEffortSliderView(agent: "claude", selected: "low",
                                           readCurrentValue: { current }) { value in
            current = value
            writes.append(value)
        }
        XCTAssertTrue(writes.isEmpty)
        current = "high"
        view.slider.doubleValue = Double(try XCTUnwrap(view.levels.firstIndex(of: "low")))
        let action = try XCTUnwrap(view.slider.action)
        XCTAssertTrue(view.slider.sendAction(action, to: view.slider.target))
        XCTAssertEqual(current, "low", "an actual adjustment back to the old menu value must not be suppressed")
        XCTAssertEqual(writes, ["low"])
        XCTAssertTrue(view.slider.sendAction(action, to: view.slider.target))
        XCTAssertEqual(writes, ["low"], "the now-unchanged live value must not be written twice")
    }

    func testAnOpenOldAgentSliderCannotChangeTheNewAgentEffort() throws {
        _ = NSApplication.shared
        let suite = "composer-stale-effort-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        final class Values {
            var agent = "claude"
            var effort = "high"
            var writes = 0
        }
        for replacement in ["gemini", "codex"] {
            let values = Values()
            let pill = ComposerProviderPill(
                agent: Binding(get: { values.agent }, set: { values.agent = $0 }),
                model: .constant("opus"),
                effort: Binding(get: { values.effort }, set: {
                    values.effort = $0; values.writes += 1
                }))
            let host = NSHostingView(rootView: pill.defaultAppStorage(defaults))
            host.frame = NSRect(x: 0, y: 0, width: 400, height: 48)
            let window = NSWindow(contentRect: host.frame, styleMask: .borderless,
                                  backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            defer { window.contentView = nil; window.orderOut(nil); window.close() }
            host.layoutSubtreeIfNeeded()
            func descendants(_ view: NSView) -> [NSView] {
                [view] + view.subviews.flatMap(descendants)
            }
            let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }.first {
                ($0.accessibilityLabel()?.hasPrefix("Agent, ") ?? false)
                    && $0.target is DeferredMenu.Coordinator
            })
            let coordinator = try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
            let menu = coordinator.makePrimaryMenu()
            let oldView = try XCTUnwrap(menu.allItems.compactMap { $0.view as? ComposerEffortSliderView }.first)
            XCTAssertEqual(oldView.levels, ChatEffortPrefs.all(for: "claude"))
            XCTAssertEqual(values.writes, 0)
            values.agent = replacement
            oldView.slider.doubleValue = 0
            XCTAssertTrue(oldView.slider.sendAction(try XCTUnwrap(oldView.slider.action), to: oldView.slider.target))
            XCTAssertEqual(values.effort, "high", "a stale Claude menu must not write another agent's effort")
            XCTAssertEqual(values.writes, 0)
        }
    }

    private func withOpenEffortMenu(agent: Binding<String>, model: Binding<String>,
                                    account: String = "default", effort: Binding<String>,
                                    accountSelection: Binding<String>? = nil,
                                    check: (NSMenu) throws -> Void) throws {
        _ = NSApplication.shared
        let suite = "composer-catalog-effort-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let pill = ComposerProviderPill(agent: agent, model: model, account: account,
                                       effort: effort, accountSelection: accountSelection)
        let host = NSHostingView(rootView: pill.defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: 400, height: 48)
        let window = NSWindow(contentRect: host.frame, styleMask: .borderless,
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.contentView = nil; window.orderOut(nil); window.close() }
        host.layoutSubtreeIfNeeded()
        func descendants(_ view: NSView) -> [NSView] {
            [view] + view.subviews.flatMap(descendants)
        }
        let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }.first {
            ($0.accessibilityLabel()?.hasPrefix("Agent, ") ?? false)
                && $0.target is DeferredMenu.Coordinator
        })
        let coordinator = try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
        try check(coordinator.makePrimaryMenu())
    }

    func testSuppliedAccountBindingInvalidatesAnOldOpenSlider() throws {
        var selectedAccount = "fixture-first", currentEffort = "high", writes: [String] = []
        try withOpenEffortMenu(agent: .constant("claude"), model: .constant("opus"),
            account: "fixture-first",
            effort: Binding(get: { currentEffort }, set: { currentEffort = $0; writes.append($0) }),
            accountSelection: Binding(get: { selectedAccount }, set: { selectedAccount = $0 })) { menu in
                let old = try XCTUnwrap(menu.allItems.compactMap { $0.view as? ComposerEffortSliderView }.first)
                let low = try XCTUnwrap(old.levels.firstIndex(of: "low"))
                old.slider.doubleValue = Double(low)
                let action = try XCTUnwrap(old.slider.action)
                XCTAssertTrue(old.slider.sendAction(action, to: old.slider.target))
                XCTAssertEqual(currentEffort, "low")
                XCTAssertEqual(writes, ["low"], "unchanged supplied account admits exactly one adjustment")
                selectedAccount = "fixture-second"
                old.slider.doubleValue = 0
                XCTAssertTrue(old.slider.sendAction(action, to: old.slider.target))
                XCTAssertEqual(currentEffort, "low")
                XCTAssertEqual(writes, ["low"], "the old menu cannot write after its supplied account binding changes")
            }
    }

    func testAnOpenOldModelSliderCannotChangeTheNewModelEffort() throws {
        var selectedModel = "opus", currentEffort = "high", writes = 0
        try withOpenEffortMenu(agent: .constant("claude"),
            model: Binding(get: { selectedModel }, set: { selectedModel = $0 }),
            effort: Binding(get: { currentEffort }, set: { currentEffort = $0; writes += 1 })) { menu in
                let old = try XCTUnwrap(menu.allItems.compactMap { $0.view as? ComposerEffortSliderView }.first)
                selectedModel = "sonnet"
                old.slider.doubleValue = 0
                XCTAssertTrue(old.slider.sendAction(try XCTUnwrap(old.slider.action), to: old.slider.target))
                XCTAssertEqual(currentEffort, "high")
                XCTAssertEqual(writes, 0, "a model change must invalidate the old menu's adjustment")
            }
    }

    func testNativeSliderKeepsFakeCatalogModelAndProfileRestrictions() async throws {
        let saved = ChatProviderModels.snapshotCodexForTesting()
        ChatProviderModels.resetCodexForTesting()
        defer { ChatProviderModels.restoreCodexForTesting(saved) }
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("composer-effort-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let shim = root.appendingPathComponent("fake-commandem")
        let argvRecord = root.appendingPathComponent("argv.tsv")
        let responseRecord = root.appendingPathComponent("responses.jsonl")
        let replyMode = root.appendingPathComponent("reply-mode")
        let quotedArgv = "'" + argvRecord.path.replacingOccurrences(of: "'", with: "'\\''") + "'"
        let quotedResponses = "'" + responseRecord.path.replacingOccurrences(of: "'", with: "'\\''") + "'"
        let quotedMode = "'" + replyMode.path.replacingOccurrences(of: "'", with: "'\\''") + "'"
        try "normal\n".write(to: replyMode, atomically: true, encoding: .utf8)
        try """
        #!/bin/sh
        [ "$#" -eq 6 ] && [ "$1" = model ] && [ "$2" = --agent ] && [ "$3" = codex ] && [ "$4" = --json ] && [ "$5" = --account ] || exit 41
        printf '%s\\t%s\\t%s\\t%s\\t%s\\t%s\\n' "$@" >> \(quotedArgv)
        account="$6"
        response_agent=codex
        response_account="$account"
        IFS= read -r mode < \(quotedMode) || exit 42
        case "$mode" in
          wrong-provider) response_agent=claude ;;
          wrong-account) response_account=owned-wrong-account ;;
          normal) ;;
          *) exit 43 ;;
        esac
        case "$account" in
          *-second) payload='"models":["target","other"],"efforts":{"target":["ultra"],"other":["ultra","high"]}' ;;
          *-defaultonly) payload='"models":["target"],"efforts":{"target":[]}' ;;
          *) payload='"models":["target","other"],"efforts":{"target":["low"],"other":["low","high"]}' ;;
        esac
        if [ "$mode" != normal ]; then payload='"models":["owned-rejected-model"],"efforts":{"target":["ultra"]}'; fi
        response=$(printf '{"agent":"%s","account":"%s",%s}' "$response_agent" "$response_account" "$payload")
        printf '%s\\n' "$response" >> \(quotedResponses)
        printf '%s\\n' "$response"
        """.write(to: shim, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: shim.path)
        let token = UUID().uuidString
        let first = token + "-first", second = token + "-second", defaultOnly = token + "-defaultonly"
        for account in [first, second, defaultOnly] {
            await ChatProviderModels.refreshCodex(commandemPath: shim.path, account: account, force: true)
        }
        let cases: [(String, String, [String])] = [
            (first, "target", ["default", "low"]),
            (first, "other", ["default", "low", "high"]),
            (second, "target", ["default", "ultra"]),
            (defaultOnly, "target", ["default"]),
        ]
        for (account, model, expected) in cases {
            XCTAssertEqual(ChatProviderModels.efforts(for: "codex", model: model, account: account), expected,
                           "the real fake-CLI catalog must be admitted before inspecting the picker")
            try withOpenEffortMenu(agent: .constant("codex"), model: .constant(model),
                                  account: account, effort: .constant("default")) { menu in
                let editors = menu.allItems.compactMap { $0.view as? ComposerEffortSliderView }
                if expected.count == 1 {
                    XCTAssertTrue(editors.isEmpty, "a default-only model must not display a fake choice")
                } else {
                    XCTAssertEqual(editors.count, 1)
                    XCTAssertEqual(try XCTUnwrap(editors.first).levels, expected)
                }
            }
        }
        for mode in ["wrong-provider", "wrong-account"] {
            try (mode + "\n").write(to: replyMode, atomically: true, encoding: .utf8)
            await ChatProviderModels.refreshCodex(commandemPath: shim.path, account: first, force: true)
            XCTAssertEqual(ChatProviderModels.codexModels(for: first), ["target", "other"])
            XCTAssertEqual(ChatProviderModels.efforts(for: "codex", model: "target", account: first), ["default", "low"],
                           "a reply for another provider or account must keep the last admitted model restrictions")
        }
        let requests = try String(contentsOf: argvRecord, encoding: .utf8).split(separator: "\n").map {
            $0.split(separator: "\t", omittingEmptySubsequences: false).map(String.init)
        }
        XCTAssertEqual(requests, [first, second, defaultOnly, first, first].map {
            ["model", "--agent", "codex", "--json", "--account", $0]
        }, "the actual owned CLI must receive the selected provider and each exact account")
        let responses = try String(contentsOf: responseRecord, encoding: .utf8).split(separator: "\n").map {
            try XCTUnwrap(JSONSerialization.jsonObject(with: Data($0.utf8)) as? [String: Any])
        }
        XCTAssertEqual(responses.compactMap { $0["agent"] as? String }, ["codex", "codex", "codex", "claude", "codex"])
        XCTAssertEqual(responses.compactMap { $0["account"] as? String }, [first, second, defaultOnly, first, "owned-wrong-account"])
        XCTAssertEqual(responses.compactMap { $0["models"] as? [String] },
                       [["target", "other"], ["target", "other"], ["target"], ["owned-rejected-model"], ["owned-rejected-model"]])
    }

    func testCustomMenuViewDoesNotExistUntilTheNativeMenuIsBuilt() throws {
        _ = NSApplication.shared
        var listBuilds = 0, viewBuilds = 0, writes = 0
        let menu = DeferredMenu(title: "Claude Opus", accessibilityLabel: "Synthetic model selector") {
            listBuilds += 1
            return [.custom(title: "Reasoning effort", builder: {
                viewBuilds += 1
                return ComposerEffortSliderView(agent: "claude", selected: "high") { _ in writes += 1 }
            })]
        }
        let coordinator = menu.makeCoordinator()
        XCTAssertEqual(listBuilds, 0)
        XCTAssertEqual(viewBuilds, 0)
        let first = coordinator.makePrimaryMenu()
        XCTAssertEqual(listBuilds, 1)
        XCTAssertEqual(viewBuilds, 1)
        XCTAssertTrue(try XCTUnwrap(first.items.first).view is ComposerEffortSliderView)
        XCTAssertEqual(writes, 0)
        let second = coordinator.makePrimaryMenu()
        XCTAssertEqual(listBuilds, 2)
        XCTAssertEqual(viewBuilds, 2)
        XCTAssertTrue(try XCTUnwrap(second.items.first).view is ComposerEffortSliderView)
        XCTAssertEqual(writes, 0)
    }
    /// Failing-first geometry control: label columns must follow the actual
    /// native cell ticks, not an assumed equal-width column arrangement.
    func testNamedTickLabelsAlignWithActualNativeSliderCellTicks() throws {
        _ = NSApplication.shared
        let configurations: [(agent: String, admitted: [String]?, levels: [String], names: [String])] = [
            ("claude", nil, ["default", "low", "medium", "high", "xhigh", "max"],
             ["Default", "Low", "Med", "High", "XHigh", "Max"]),
            ("codex", nil, ["default", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"],
             ["Default", "Min", "Low", "Med", "High", "XHigh", "Max", "Ultra"]),
            ("antigravity", nil, ["default", "low", "medium", "high"],
             ["Default", "Low", "Med", "High"]),
            ("codex", ["default", "low", "high"], ["default", "low", "high"],
             ["Default", "Low", "High"]),
        ]
        for configuration in configurations {
            for width: CGFloat in [320, 360] {
                var writes: [String] = []
                let view = ComposerEffortSliderView(agent: configuration.agent, selected: "high",
                                                       levels: configuration.admitted) { writes.append($0) }
                let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: width, height: 86),
                                      styleMask: [.borderless], backing: .buffered, defer: false)
                window.isReleasedWhenClosed = false
                window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
                window.contentView = view
                defer { window.orderOut(nil); window.contentView = nil; window.close() }
                window.setIsVisible(true)
                view.layoutSubtreeIfNeeded()
                let names = configuration.names
                XCTAssertEqual(view.levels, configuration.levels,
                               "The exact provider/subset vocabulary must reach the measured control")
                let cell = try XCTUnwrap(view.slider.cell as? NSSliderCell,
                                         "INSTRUMENT_INVALID: the production native slider cell is required")
                XCTAssertTrue(cell.controlView === view.slider)
                guard view.slider.numberOfTickMarks == names.count else {
                    return XCTFail("INSTRUMENT_INVALID: the seeded provider/subset vocabulary did not reach the native cell")
                }
                func descendants(_ root: NSView) -> [NSView] { [root] + root.subviews.flatMap(descendants) }
                let fields = descendants(view).compactMap { $0 as? NSTextField }.filter { $0.font?.pointSize == 9 }
                XCTAssertEqual(fields.count, names.count,
                               "INSTRUMENT_INVALID: every named production tick must be observable")
                XCTAssertEqual(view.bounds.width, width, accuracy: 0.5,
                               "INSTRUMENT_INVALID: the requested menu width must reach the custom view")
                var observations: [[String: Any]] = []
                var previousLabel: NSRect?
                for (index, name) in names.enumerated() {
                    let matches = fields.filter { $0.stringValue == name }
                    guard matches.count == 1, let label = matches.first else {
                        return XCTFail("INSTRUMENT_INVALID: named tick label is missing or ambiguous: " + name)
                    }
                    let nativeTick = cell.rectOfTickMark(at: index)
                    guard nativeTick.width > 0, nativeTick.height > 0,
                          [nativeTick.minX, nativeTick.minY, nativeTick.width, nativeTick.height].allSatisfy({ $0.isFinite }) else {
                        return XCTFail("INSTRUMENT_INVALID: native cell did not expose a finite tick rectangle")
                    }
                    let tick = view.slider.convert(nativeTick, to: view)
                    let text = label.convert(label.bounds, to: view)
                    XCTAssertEqual(label.alignment, .center,
                                   "A named tick's frame center must represent its centered text")
                    XCTAssertGreaterThan(text.width, 0, "INSTRUMENT_INVALID: tick label layout was not delivered")
                    XCTAssertGreaterThanOrEqual(text.minX, view.bounds.minX - 0.5,
                                                "Endpoint captions must stay within the whole menu view")
                    XCTAssertLessThanOrEqual(text.maxX, view.bounds.maxX + 0.5,
                                             "Endpoint captions must stay within the whole menu view")
                    XCTAssertGreaterThanOrEqual(text.minY, view.bounds.minY - 0.5)
                    XCTAssertLessThanOrEqual(text.maxY, view.bounds.maxY + 0.5)
                    if let previousLabel {
                        XCTAssertLessThanOrEqual(previousLabel.maxX, text.minX + 0.5,
                                                 "Adjacent named levels must not overlap")
                        XCTAssertFalse(previousLabel.intersects(text))
                    }
                    previousLabel = text
                    observations.append(["index": index, "name": name,
                                         "tick_center_x": Double(tick.midX), "label_center_x": Double(text.midX),
                                         "delta_x": Double(text.midX - tick.midX),
                                         "tick_width": Double(tick.width), "tick_height": Double(tick.height),
                                         "label_width": Double(text.width), "label_height": Double(text.height)])
                    XCTAssertEqual(text.midX, tick.midX, accuracy: 1,
                                   "NAMED_TICK_ALIGNMENT: " + name + " must label its actual native tick")
                }
                let observation: [String: Any] = ["agent": configuration.agent, "levels": view.levels,
                    "view_width": Double(view.bounds.width), "view_height": Double(view.bounds.height),
                    "observations": observations]
                let raw = try JSONSerialization.data(withJSONObject: observation, options: [.sortedKeys])
                var line = Data("CM_EFFORT_TICK_GEOMETRY ".utf8)
                line.append(raw); line.append(0x0A)
                FileHandle.standardError.write(line)
                XCTAssertEqual(view.slider.integerValue, try XCTUnwrap(configuration.levels.firstIndex(of: "high")))
                XCTAssertEqual(view.valueLabel.stringValue, "High")
                XCTAssertTrue(writes.isEmpty, "Constructing and observing the menu must never change effort")
            }
        }
    }

}

import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Existing-API acceptance controls: copy unchanged onto untreated f14ebae7.
/// Only the header subtree is mounted, so no ChatPane lifecycle starts a proxy.
@MainActor
final class ComposerRefinementBaselineTests: XCTestCase {
    private final class Values { var effort = "high" }

    private struct Header: View {
        let model: CommandemModel
        let chat: CommandemChat
        let values: Values
        let namedProfile: Bool

        var body: some View {
            ChatPaneView(project: "Synthetic composer refinement", model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant("opus"),
                chatEffort: Binding(get: { values.effort }, set: { values.effort = $0 }),
                chatAgent: .constant("claude"), chatWorkbench: .constant(false),
                pick: .constant(.auto), reloadNonce: .constant(0), findRequest: .constant(0),
                agentAccount: namedProfile ? "fixture-profile" : "default",
                agentAccounts: [.init(name: "default", managed: false),
                                .init(name: "fixture-profile", managed: false)])
                .chatContextHeader
        }
    }

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    private func withHeader(width: CGFloat, namedProfile: Bool = false,
                            check: ([NSButton], Values) throws -> Void) throws {
        _ = NSApplication.shared
        let suiteName = "composer-refinement-baseline-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suiteName))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        let privateRoot = FileManager.default.temporaryDirectory
            .appendingPathComponent("composer-refinement-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: privateRoot, withIntermediateDirectories: false,
            attributes: [.posixPermissions: 0o700])
        let previousSupport = ProcessInfo.processInfo.environment["COMMANDEM_HOME"]
        let previousJournal = InteractionEventJournal.pathOverride
        setenv("COMMANDEM_HOME", privateRoot.path, 1)
        InteractionEventJournal.pathOverride = privateRoot.appendingPathComponent("interaction_events.jsonl")
        InteractionEventJournal.resetForTesting()
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = previousJournal
            InteractionEventJournal.resetForTesting()
            if let previousSupport { setenv("COMMANDEM_HOME", previousSupport, 1) }
            else { unsetenv("COMMANDEM_HOME") }
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: privateRoot)
        }
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let chat = CommandemChat(), values = Values()
        let host = NSHostingView(rootView: Header(model: model, chat: chat, values: values,
            namedProfile: namedProfile).defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 50)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 100),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.contentView = nil; window.orderOut(nil); window.close() }
        host.layoutSubtreeIfNeeded()
        try check(descendants(host).compactMap { $0 as? NSButton }, values)
        XCTAssertNil(model.commandemPath)
        XCTAssertFalse(chat.connected, "synthetic header must never start a provider")
    }

    private func picker(in buttons: [NSButton]) throws -> NSButton {
        let matches = buttons.filter {
            $0.accessibilityLabel()?.hasPrefix("Agent, ") == true
                && $0.target is DeferredMenu.Coordinator
        }
        XCTAssertEqual(matches.count, 1, "exactly one execution selector must own the routing choices")
        return try XCTUnwrap(matches.first)
    }

    private func menu(for button: NSButton) throws -> NSMenu {
        try XCTUnwrap(button.target as? DeferredMenu.Coordinator).makePrimaryMenu()
    }

    func testUnifiedPickerOwnsAgentProfileModelAndEffortAtWideAndNarrowWidths() throws {
        for width: CGFloat in [820, 360] {
            try withHeader(width: width) { buttons, _ in
                let rows = try self.menu(for: self.picker(in: buttons)).items
                XCTAssertEqual(rows.filter { $0.isSectionHeader && $0.title == "Model (this chat)" }.count, 1,
                    "Model must be reachable in the one selector at width \(width)")
                for section in ["Agent:", "Account:", "Effort:"] {
                    XCTAssertEqual(rows.filter { $0.title.hasPrefix(section) && $0.submenu != nil }.count, 1,
                        "\(section) must be reachable in the one selector at width \(width)")
                }
            }
        }
    }

    func testNarrowPickerKeepsAReadableSelectionInsteadOfAnUnlabeledIcon() throws {
        try withHeader(width: 360) { buttons, _ in
            let button = try self.picker(in: buttons)
            XCTAssertFalse(button.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                "the current agent/model must remain visible in a narrow pane")
            // Narrow tier (owner 2026-11-29): no agent name once a model is set.
            XCTAssertFalse(button.title.hasPrefix("Claude "), button.title)
            XCTAssertTrue(button.title.contains(" · "), "owner now prefers a dot before the full effort name")
        }
    }

    func testNamedProfileUsesOnlyTheUnifiedSelector() throws {
        try withHeader(width: 820, namedProfile: true) { buttons, _ in
            let execution = try self.picker(in: buttons)
            let rows = try self.menu(for: execution).allItems
            XCTAssertTrue(rows.contains { $0.title == "fixture-profile" && $0.state == .on },
                "positive control: the seeded nondefault Profile must actually reach the native menu")
            XCTAssertEqual(buttons.filter {
                $0.accessibilityLabel()?.hasPrefix("Agent account ") == true
            }.count, 0, "the same Profile must not need a second visible selector")
        }
    }

    func testNativeEffortSliderHasSupportedTicksAndChangesTheExistingBinding() throws {
        try withHeader(width: 820) { buttons, values in
            let rows = try self.menu(for: self.picker(in: buttons)).allItems
            for row in rows { row.view?.layoutSubtreeIfNeeded() }
            let sliders = rows.compactMap(\.view).flatMap(self.descendants)
                .compactMap { $0 as? NSSlider }
            XCTAssertEqual(sliders.count, 1, "one native effort slider must be in the execution menu")
            let slider = try XCTUnwrap(sliders.first)
            let levels = ChatEffortPrefs.all(for: "claude")
            XCTAssertEqual(slider.sliderType, .linear)
            XCTAssertGreaterThan(slider.frame.width, slider.frame.height)
            XCTAssertEqual(slider.numberOfTickMarks, levels.count)
            XCTAssertTrue(slider.allowsTickMarkValuesOnly)
            XCTAssertEqual(slider.minValue, 0)
            XCTAssertEqual(slider.maxValue, Double(levels.count - 1))
            XCTAssertEqual(slider.integerValue, try XCTUnwrap(levels.firstIndex(of: "high")))
            slider.integerValue = levels.count - 1
            XCTAssertNotNil(slider.action)
            XCTAssertNotNil(slider.target)
            _ = slider.sendAction(slider.action, to: slider.target)
            XCTAssertEqual(values.effort, levels.last,
                "the native slider action must update the pane's existing effort binding")
        }
    }

    func testProviderLabelUsesPlainSpaces() {
        XCTAssertEqual(ComposerProviderPill.combinedLabel(agentLabel: "Claude", modelLabel: "Opus 5.5"),
                       "Claude Opus 5.5")
    }

    func testChatTabCaptionUsesSpacesAndDoesNotRepeatTheProvider() {
        let claude = ChatTabStrip.Item(id: 0, title: "Claude", agent: "claude", busy: false,
                                      modelLabel: "Opus 5.5")
        // The short chip shows the agent; the retained target formatter keeps model detail.
        XCTAssertEqual(claude.displayTitle, "Claude")
        XCTAssertEqual(ChatTargetCaption.label(agent: claude.agent, model: claude.modelLabel),
                       "Claude Opus 5.5")
        let codex = ChatTabStrip.Item(id: 3, title: "Codex", agent: "codex", busy: false,
                                     modelLabel: "GPT-5.1 Codex")
        XCTAssertEqual(codex.displayTitle, "Codex")
        XCTAssertEqual(ChatTargetCaption.label(agent: codex.agent, model: codex.modelLabel),
                       "Codex GPT-5.1")
        XCTAssertEqual(codex.id, 3)
        XCTAssertTrue(codex.accessibilityText.contains("GPT-5.1 Codex"),
            "the full original model detail remains available to accessibility")
    }

    func testFileCaptionAndOrdinaryDeferredCallbackRemainHealthy() throws {
        let file = ChatTabStrip.Item(id: 7, title: "readme.md", agent: "", busy: false,
                                    filePath: "docs/readme.md")
        XCTAssertEqual(file.displayTitle, "readme.md")
        XCTAssertEqual(file.helpText, "docs/readme.md")
        var builds = 0, calls = 0
        let coordinator = DeferredMenu.Coordinator(items: {
            builds += 1
            return [.init(title: "Ordinary fixture action") { calls += 1 }]
        }, contextItems: nil)
        XCTAssertEqual(builds, 0, "a closed ordinary menu remains lazy")
        let row = try XCTUnwrap(coordinator.makePrimaryMenu().items.first)
        XCTAssertEqual(builds, 1)
        let target = try XCTUnwrap(row.target as? NSObject)
        _ = target.perform(try XCTUnwrap(row.action), with: row)
        XCTAssertEqual(calls, 1)
        XCTAssertEqual(file.id, 7)
    }
}

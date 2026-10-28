import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatOptionsMenuTests: XCTestCase {
    func testEditPolicyNeverPromisesARewindForAnEphemeralOrUnsupportedConversation() {
        for privacy in [PrivacyMode.standard, .strict, .incognito] {
            for supportsFork in [false, true] {
                let allowed = ChatEditPolicy.canRewind(privacy: privacy, supportsFork: supportsFork)
                XCTAssertEqual(allowed, supportsFork && !privacy.usesEphemeralRetention)
                let notice = ChatEditPolicy.notice(message: 3, canRewind: allowed)
                XCTAssertEqual(notice.contains("send to rewind"), allowed)
                XCTAssertEqual(notice.contains("Earlier history is unchanged"), !allowed)
                let message = CommandemChat.ChatMessage(role: "user", text: "Original prompt")
                let line = TranscriptDoc.actionLine(message, style: .init(bodySize: 13, designName: "System"),
                    policy: .init(canRetry: true, canRewind: allowed, expanded: [], expandedTools: []))
                XCTAssertEqual(line.string.contains("Edit (resend)"), !allowed)
            }
        }
    }

    func testClaudeRichActionsFollowAdvertisedCapabilities() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"hello","provider":"claude","capabilities":["interrupt","images","compact","fork","quick_answer"]}"#.utf8))
        for action in ["images", "compact", "fork", "quick_answer"] {
            XCTAssertTrue(chat.supportsAction(action, agent: "claude"), action)
        }
        XCTAssertFalse(chat.supportsAction("unknown", agent: "claude"))
        XCTAssertTrue(ChatPaneView.quickAnswerHelp(supported: true, provider: "Claude")
            .contains("use plain Send"))
    }

    func testAntigravitySignInHandoffAndCatalog() {
        XCTAssertEqual(ProviderAccountView.launchArguments("antigravity"), ["model", "--agent", "antigravity", "--sign-in", "--embedded"])
        XCTAssertEqual(ProviderAccountView.checkArguments("antigravity"), ["model", "--agent", "antigravity", "--json"])
        XCTAssertEqual(ProviderAccountView.decodeCatalog(#"{"agent":"antigravity","catalog_text":"model-a  High reasoning"}"#), "model-a  High reasoning")
        XCTAssertNil(ProviderAccountView.decodeCatalog("Please sign in"))
        let host = NSHostingView(rootView: ProviderAccountView(commandemPath: nil))
        host.layoutSubtreeIfNeeded()
        XCTAssertLessThanOrEqual(host.fittingSize.width, 610)
        XCTAssertGreaterThan(host.fittingSize.height, 100)
    }

    func testEmbeddedAccountTerminalPersistsAndClosesIndependently() throws {
        let old = ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT"]
        setenv("COMMANDEM_SNAPSHOT", "1", 1)
        defer { if let old { setenv("COMMANDEM_SNAPSHOT", old, 1) } else { unsetenv("COMMANDEM_SNAPSHOT") } }
        XCTAssertTrue(isSnapshotting)
        let registry = TerminalRegistry.shared
        let key = "account-test-" + UUID().uuidString
        let id = registry.newSession(for: key, workingDir: "", executable: "/fixture", arguments: ["login"])
        defer { registry.close(project: key, session: id) }
        let original = try XCTUnwrap(registry.view(project: key, session: id))
        XCTAssertEqual(registry.selectedSession(for: key), id)
        let terminal = CommandemTerminal(project: key, sessionID: id, isDark: true,
                                        accent: .controlAccentColor, cbSafe: false, fontSize: 13)
        let host = NSHostingView(rootView: terminal.frame(width: 720, height: 300))
        host.layoutSubtreeIfNeeded()
        XCTAssertEqual(host.fittingSize.width, 720)
        XCTAssertEqual(host.fittingSize.height, 300)
        XCTAssertTrue(registry.view(project: key, session: id) === original)
        registry.close(project: key, session: id)
        XCTAssertNil(registry.selectedSession(for: key))
        XCTAssertTrue(registry.ids(for: key).isEmpty)
    }

    func testClaudeCodexAndGeminiAccountControls() {
        for provider in ["claude", "codex", "gemini"] {
            XCTAssertEqual(ProviderAccountView.launchArguments(provider), ["model", "--agent", provider, "--sign-in", "--embedded"])
            if provider != "gemini" {
                XCTAssertEqual(ProviderAccountView.checkArguments(provider), ["model", "--agent", provider, "--check-account"])
            }
            let host = NSHostingView(rootView: ProviderAccountView(provider: provider, commandemPath: nil))
            host.layoutSubtreeIfNeeded()
            XCTAssertLessThanOrEqual(host.fittingSize.width, 610)
        }
        XCTAssertEqual(ProviderAccountView.accountSummary(#"{"logged_in":true,"method":"oauth","plan":"pro","token":"not-for-display"}"#), "Signed in · oauth · pro")
        XCTAssertNil(ProviderAccountView.accountSummary(#"{"logged_in":false}"#))
        XCTAssertNil(ProviderAccountView.accountSummary("malformed"))
    }

    func testGroupedMenuUsesExistingSettingsAndCapabilities() throws {
        _ = NSApplication.shared
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"hello","provider":"antigravity","capabilities":["interrupt"]}"#.utf8))
        XCTAssertFalse(chat.supportsAction("images", agent: "antigravity"))
        XCTAssertFalse(chat.supportsAction("quick_answer", agent: "antigravity"))
        XCTAssertEqual(ChatPaneView.quickAnswerHelp(supported: false, provider: "Antigravity"),
                       "Quick Answer is unavailable for Antigravity. Use Send to queue the question for the running agent.")
        var mode = "default"
        let binding = Binding<String>(get: { mode }, set: { mode = $0 })
        var effort = "high"
        let effortBinding = Binding<String>(get: { effort }, set: { effort = $0 })
        let menu = ComposerCommandMenu(project: "menu-fixture", chat: chat,
            state: ComposerChatState(chat), model: CommandemModel(),
            chatAgent: .constant("antigravity"), chatModel: .constant("default"),
            chatEffort: effortBinding, switchOnFlag: .constant(false),
            flagFallbackModel: .constant("default"), pick: .constant(.auto),
            models: [], efforts: ["default", "low", "medium", "high"],
            attachImage: {}, forkConversation: {}, exportConversation: {}, mode: binding)
        let items = menu.menuItems()
        // The owner's Oct22 consolidation moves Effort into the unified
        // agent/model selector. Slash keeps Session info and all five groups
        // exactly once in their established relative order.
        let groupNames = ["Model & reasoning", "Permissions", "Prompt review",
                          "Conversation", "Tools & context"]
        let groups = items.filter { $0.submenu != nil && groupNames.contains($0.title) }
        XCTAssertEqual(groups.map(\.title), groupNames)
        let modelSettings = try XCTUnwrap(groups.first { $0.title == "Model & reasoning" }?.submenu)
        XCTAssertTrue(modelSettings.contains { $0.title == "Account & sign-in…" })
        let permissions = try XCTUnwrap(groups.first { $0.title == "Permissions" }?.submenu)
        XCTAssertTrue(permissions.contains {
            $0.disabled && $0.title.contains("approval cards")
        })
        try XCTUnwrap(permissions.first { $0.title.hasPrefix("Plan —") }?.action)()
        XCTAssertEqual(mode, "plan", "Menu and quick control must share the binding")
        XCTAssertTrue(permissions.contains { $0.disabled && $0.title.contains("unavailable") })
        XCTAssertFalse(permissions.contains { $0.title.contains("Guarded auto") })
        XCTAssertEqual(items.first?.title, "Session info…")
        XCTAssertFalse(items.contains { $0.title == "Effort" && $0.isHeader },
                       "the slash menu must not duplicate the unified selector's effort editor")
        XCTAssertEqual(effort, "high", "opening the slash menu must not change reasoning effort")
        XCTAssertNotNil(items.first { $0.title == "Session info…" }?.action)
        // ISOLATION: the menu action toggles the GLOBAL showThinkingKey via
        // ChatComposerClusters' production code, which has no injectable
        // `defaults` parameter -- redirected through TestPrefsOverride into
        // an isolated suite instead of the real, shared UserDefaults.standard.
        let suiteName = "commandem-chat-options-menu-test-\(UUID().uuidString)"
        let isolatedDefaults = UserDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = isolatedDefaults
        defer {
            TestPrefsOverride.active = nil
            isolatedDefaults.removePersistentDomain(forName: suiteName)
        }
        // Keep the original exact effort values and binding action checks,
        // now through the native slider in their owner-selected location.
        let effortPicker = ComposerProviderPill(agent: .constant("antigravity"),
            model: .constant("default"), effort: effortBinding)
        let pickerHost = NSHostingView(rootView: effortPicker.defaultAppStorage(isolatedDefaults))
        pickerHost.frame = NSRect(x: 0, y: 0, width: 360, height: 48)
        let pickerWindow = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 360, height: 48),
            styleMask: .borderless, backing: .buffered, defer: false)
        pickerWindow.isReleasedWhenClosed = false
        pickerWindow.contentView = pickerHost
        defer { pickerWindow.contentView = nil; pickerWindow.orderOut(nil); pickerWindow.close() }
        pickerHost.layoutSubtreeIfNeeded()
        func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
        let pickerButton = try XCTUnwrap(descendants(pickerHost).compactMap { $0 as? NSButton }.first {
            ($0.accessibilityLabel()?.hasPrefix("Agent, ") ?? false) && $0.target is DeferredMenu.Coordinator
        })
        let pickerCoordinator = try XCTUnwrap(pickerButton.target as? DeferredMenu.Coordinator)
        let effortMenu = pickerCoordinator.makePrimaryMenu()
        let editor = try XCTUnwrap(effortMenu.items.compactMap { $0.view as? ComposerEffortSliderView }.first)
        XCTAssertEqual(editor.levels, ["default", "low", "medium", "high"])
        XCTAssertEqual(editor.valueLabel.stringValue, "High")
        XCTAssertTrue(editor.slider.isEnabled)
        editor.slider.doubleValue = Double(try XCTUnwrap(editor.levels.firstIndex(of: "low")))
        XCTAssertTrue(editor.slider.sendAction(try XCTUnwrap(editor.slider.action), to: editor.slider.target))
        XCTAssertEqual(effort, "low", "the unified Effort control must use the same pane binding")
        let rebuiltEfforts = pickerCoordinator.makePrimaryMenu()
        let rebuiltEditor = try XCTUnwrap(rebuiltEfforts.items.compactMap { $0.view as? ComposerEffortSliderView }.first)
        XCTAssertEqual(rebuiltEditor.valueLabel.stringValue, "Low")
        XCTAssertEqual(rebuiltEditor.slider.doubleValue, 1)
        let before = ChatAppearancePrefs.showThinking
        let thinking = try XCTUnwrap(modelSettings.first { $0.title == "Show thinking updates" })
        try XCTUnwrap(thinking.action)()
        XCTAssertEqual(ChatAppearancePrefs.showThinking, !before)
        let promptReview = try XCTUnwrap(groups.first { $0.title == "Prompt review" }?.submenu)
        XCTAssertTrue(promptReview.contains { $0.title.hasPrefix("Effective:") })
        XCTAssertTrue(promptReview.contains { $0.title == "This project" })
        XCTAssertTrue(promptReview.contains { $0.title.hasPrefix("Profile:") })
        let conversation = try XCTUnwrap(groups.first { $0.title == "Conversation" }?.submenu)
        XCTAssertTrue(conversation.contains { $0.title == "Auto-continue settings" })
        let context = try XCTUnwrap(groups.first { $0.title == "Tools & context" }?.submenu)
        XCTAssertTrue(context.contains { $0.disabled && $0.title.contains("Images unavailable") })
        let host = NSHostingView(rootView: menu)
        host.layoutSubtreeIfNeeded()
        XCTAssertLessThanOrEqual(host.fittingSize.width, 30)
        XCTAssertLessThanOrEqual(host.fittingSize.height, 30)
    }

    func testAntigravityPermissionDisclosureNamesHookBackedApprovalsAndPlanBoundary() {
        // Default/acceptEdits/bypassPermissions all now go through Commandem's
        // installed PreToolUse hook (internal/agents/antigravityapproval.go),
        // so they share one disclosure; Plan alone keeps the old
        // "no enforcement" language since no hook runs there.
        XCTAssertTrue(
            ProviderPermissionDisclosure.menuNotice(agent: "antigravity", mode: "default")?
                .contains("approval cards") == true)
        XCTAssertTrue(
            ProviderPermissionDisclosure.detail(agent: "antigravity", mode: "default")?
                .contains("PreToolUse hook") == true)
        XCTAssertTrue(
            ProviderPermissionDisclosure.menuNotice(agent: "antigravity", mode: "bypassPermissions")?
                .contains("approval cards") == true)
        XCTAssertTrue(
            ProviderPermissionDisclosure.detail(agent: "antigravity", mode: "bypassPermissions")?
                .contains("PreToolUse hook") == true)
        XCTAssertEqual(
            ProviderPermissionDisclosure.menuNotice(agent: "antigravity", mode: "plan"),
            "Plan is a planning instruction, not a read-only boundary")
        XCTAssertTrue(
            ProviderPermissionDisclosure.detail(agent: "antigravity", mode: "plan")?
                .contains("No Commandem approval hook runs in plan mode") == true)
        XCTAssertNil(ProviderPermissionDisclosure.detail(agent: "codex", mode: "default"))
    }
}

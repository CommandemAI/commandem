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
        // Composer v2 adds Effort and Session info before the existing
        // groups. Locate groups by identity, while still requiring all five
        // exactly once and in their established relative order.
        let groupNames = ["Model & reasoning", "Permissions", "Prompt review",
                          "Conversation", "Tools & context"]
        let groups = items.filter { $0.submenu != nil && groupNames.contains($0.title) }
        XCTAssertEqual(groups.map(\.title), groupNames)
        let modelSettings = try XCTUnwrap(groups.first { $0.title == "Model & reasoning" }?.submenu)
        XCTAssertTrue(modelSettings.contains { $0.title == "Account & sign-in…" })
        let permissions = try XCTUnwrap(groups.first { $0.title == "Permissions" }?.submenu)
        XCTAssertTrue(permissions.contains {
            $0.disabled && $0.title == "No approval cards: tools needing confirmation are denied"
        })
        try XCTUnwrap(permissions.first { $0.title.hasPrefix("Plan —") }?.action)()
        XCTAssertEqual(mode, "plan", "Menu and quick control must share the binding")
        XCTAssertTrue(permissions.contains { $0.disabled && $0.title.contains("unavailable") })
        XCTAssertFalse(permissions.contains { $0.title.contains("Guarded auto") })
        XCTAssertEqual(items.first?.title, "Effort")
        XCTAssertTrue(items.first?.isHeader == true)
        let effortItems = Array(items.dropFirst().prefix { !$0.isSeparator && !$0.isHeader })
        XCTAssertEqual(effortItems.map(\.title), ["Provider default", "Low", "Medium", "High"])
        XCTAssertEqual(effortItems.filter(\.checked).map(\.title), ["High"])
        let low = try XCTUnwrap(effortItems.first { $0.title == "Low" })
        XCTAssertFalse(low.disabled)
        try XCTUnwrap(low.action)()
        XCTAssertEqual(effort, "low", "The first-class Effort control must use the pane binding")
        let rebuiltEfforts = Array(menu.menuItems().dropFirst().prefix { !$0.isSeparator && !$0.isHeader })
        XCTAssertEqual(rebuiltEfforts.filter(\.checked).map(\.title), ["Low"])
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

    func testAntigravityPermissionDisclosureNamesBothNativePostures() {
        XCTAssertEqual(
            ProviderPermissionDisclosure.menuNotice(agent: "antigravity", mode: "default"),
            "No approval cards: tools needing confirmation are denied")
        XCTAssertTrue(
            ProviderPermissionDisclosure.detail(agent: "antigravity", mode: "default")?
                .contains("cannot return approval prompts") == true)
        XCTAssertEqual(
            ProviderPermissionDisclosure.menuNotice(agent: "antigravity", mode: "bypassPermissions"),
            "Full access: every tool is auto-approved; terminal sandbox off")
        XCTAssertTrue(
            ProviderPermissionDisclosure.detail(agent: "antigravity", mode: "bypassPermissions")?
                .contains("cannot show live approval cards") == true)
        XCTAssertNil(ProviderPermissionDisclosure.detail(agent: "codex", mode: "default"))
    }
}

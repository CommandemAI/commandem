import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatAccessSwitchTests: XCTestCase {
    private var suiteName = ""
    private var defaults: UserDefaults!
    private var savedDefaults: UserDefaults?
    private var tempDir: URL!
    private var savedHome: String?
    private var savedAgentRun: String?

    override func setUp() async throws {
        try await super.setUp()
        suiteName = "commandem-access-switch-tests-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        savedDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        tempDir = FileManager.default.temporaryDirectory.appendingPathComponent(suiteName, isDirectory: true)
        try FileManager.default.createDirectory(at: tempDir, withIntermediateDirectories: true)
        savedHome = ProcessInfo.processInfo.environment["COMMANDEM_HOME"]
        setenv("COMMANDEM_HOME", tempDir.path, 1)
        savedAgentRun = ProcessInfo.processInfo.environment["COMMANDEM_AGENT_RUN"]
        unsetenv("COMMANDEM_AGENT_RUN")
    }

    override func tearDown() async throws {
        if let savedHome {
            setenv("COMMANDEM_HOME", savedHome, 1)
        } else {
            unsetenv("COMMANDEM_HOME")
        }
        if let savedAgentRun {
            setenv("COMMANDEM_AGENT_RUN", savedAgentRun, 1)
        } else {
            unsetenv("COMMANDEM_AGENT_RUN")
        }
        TestPrefsOverride.active = savedDefaults
        defaults.removePersistentDomain(forName: suiteName)
        try? FileManager.default.removeItem(at: tempDir)
        try await super.tearDown()
    }

    private func makeFakeCommandemBinary(argsLog: URL) throws -> URL {
        let logPath = argsLog.path.replacingOccurrences(of: "'", with: "'\\''")
        let script = #"""
        #!/bin/sh
        umask 077
        [ "$1" = chat ] || { printf '%s\n' '{}'; exit 0; }
        printf '%s\n' "$*" >> '\#(logPath)'
        agent=claude; account=default; resumed=""; prev=""
        for a in "$@"; do
          [ "$prev" = "--agent" ] && agent="$a"
          [ "$prev" = "--account" ] && account="$a"
          [ "$prev" = "--resume" ] && resumed="$a"
          prev="$a"
        done
        printf '{"event":"hello","provider":"%s","account":"%s","resumed":"%s","capabilities":[]}\n' "$agent" "$account" "$resumed"
        printf '{"event":"session","session_id":"%s"}\n' "${resumed:-access-switch-session}"
        printf '%s\n' '{"event":"ready"}'
        while IFS= read -r line; do
          printf '%s\n' '{"event":"result"}'
        done
        """#
        let bin = tempDir.appendingPathComponent("fake-commandem-access")
        try script.write(to: bin, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: bin.path)
        return bin
    }

    private func descendants(_ v: NSView) -> [NSView] { [v] + v.subviews.flatMap(descendants) }

    func testAccessRowInProviderMenuShowsEffectiveRunningModeAndRestartsImmediatelyWithBypassPermissions() async throws {
        let argsLog = tempDir.appendingPathComponent("args.log")
        let bin = try makeFakeCommandemBinary(argsLog: argsLog)
        let project = "access-project-\(UUID().uuidString)"
        let tabKey = ChatRegistry.chatTabKey(paneKey: project, tab: 2)

        let chat = CommandemChat()
        chat.registryProject = project
        chat.registryPreferenceKey = tabKey
        chat.start(commandemPath: bin.path, project: project, mode: "default",
                   resume: "access-switch-session", model: "default", effort: "medium",
                   agent: "antigravity", account: "default")
        defer { chat.stop() }

        for _ in 0..<80 where !chat.connected || chat.loading {
            try? await Task.sleep(nanoseconds: 25_000_000)
        }
        XCTAssertTrue(chat.connected)

        // Flipping global default must NOT change what the running tab reports as effective mode.
        ChatModePrefs.setGlobalMode("bypassPermissions", for: "antigravity")
        XCTAssertEqual(chat.effectiveAccessMode(fallback: "bypassPermissions", agent: "antigravity"), "default")

        var modeValue = "default"
        let pill = ComposerProviderPill(
            agent: .constant("antigravity"),
            model: .constant("default"),
            account: "default",
            mode: Binding(get: { modeValue }, set: { modeValue = $0 }),
            chat: chat
        )
        let host = NSHostingView(rootView: pill.defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: 360, height: 48)
        host.layoutSubtreeIfNeeded()
        let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }.first)
        let coord = try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
        let menu = coord.makePrimaryMenu()

        // The root keeps one "Access: X" row; the modes live in its submenu.
        XCTAssertEqual(menu.items.filter { $0.title == "Access: Default" && $0.submenu != nil }.count, 1)
        XCTAssertNil(menu.items.first { $0.title == "Custom auto (Preview)" }, "mode rows are not on the short root")
        let access = try XCTUnwrap(menu.submenu("Access: Default"))
        let fullItem: NSMenuItem = try XCTUnwrap(access.items.first(where: { $0.title == "Custom auto (Preview)" }))
        let defaultItem: NSMenuItem = try XCTUnwrap(access.items.first(where: { $0.title == "Default" }))
        XCTAssertEqual(defaultItem.state, NSControl.StateValue.on)
        XCTAssertEqual(fullItem.state, NSControl.StateValue.off)

        // Picking Full auto sets the per-project ChatModePrefs storage (same as Settings)
        // because no per-tab key existed yet, appends the system chat line, and restarts with --mode bypassPermissions.
        _ = fullItem.target?.perform(fullItem.action, with: fullItem)
        XCTAssertEqual(modeValue, "bypassPermissions")
        XCTAssertEqual(chat.effectiveAccessMode(fallback: modeValue, agent: "antigravity"), "bypassPermissions")
        XCTAssertEqual(ChatModePrefs.explicitMode(for: project, agent: "antigravity"), "bypassPermissions")
        XCTAssertNil(ChatModePrefs.explicitMode(for: tabKey, agent: "antigravity"))
        XCTAssertTrue(chat.messages.contains { $0.role == "system" && $0.text == "Access changed to Custom auto (Preview)" })

        for _ in 0..<40 {
            let logText = (try? String(contentsOf: argsLog, encoding: .utf8)) ?? ""
            if logText.components(separatedBy: "\n").filter({ !$0.isEmpty }).count >= 2 { break }
            try? await Task.sleep(nanoseconds: 25_000_000)
        }
        let launches = ((try? String(contentsOf: argsLog, encoding: .utf8)) ?? "")
            .components(separatedBy: "\n").filter { !$0.isEmpty }
        XCTAssertEqual(launches.count, 2)
        XCTAssertTrue(launches.last?.contains("--mode bypassPermissions") == true)

        // When a per-tab key already exists, picking a mode updates that per-tab key.
        ChatModePrefs.setMode("default", for: tabKey, agent: "antigravity")
        chat.requestAccessModeSwitch(to: "plan", agent: "antigravity", project: project, preferenceKey: tabKey)
        XCTAssertEqual(ChatModePrefs.explicitMode(for: tabKey, agent: "antigravity"), "plan")
        XCTAssertEqual(ChatModePrefs.explicitMode(for: project, agent: "antigravity"), "bypassPermissions")
    }

    func testTurnInProgressStagesAccessModeAndAppliesAfterTheTurn() async throws {
        let argsLog = tempDir.appendingPathComponent("busy-args.log")
        let bin = try makeFakeCommandemBinary(argsLog: argsLog)
        let project = "busy-access-project-\(UUID().uuidString)"

        let sessionID = "busy-access-session-\(UUID().uuidString)"
        let chat = CommandemChat()
        chat.registryProject = project
        chat.start(commandemPath: bin.path, project: project, mode: "default",
                   resume: sessionID, model: "default", effort: "medium",
                   agent: "claude", account: "default")
        defer { chat.stop() }

        for _ in 0..<80 where !chat.connected || chat.loading {
            try? await Task.sleep(nanoseconds: 25_000_000)
        }
        XCTAssertTrue(chat.connected)
        chat.busy = true

        let appliedImmediate = chat.requestAccessModeSwitch(to: "bypassPermissions", agent: "claude", project: project)
        XCTAssertFalse(appliedImmediate)
        XCTAssertEqual(chat.pendingAccessSwitch?.promptText, "Access will change to Custom auto after this turn.")
        XCTAssertEqual(chat.notice, "Access set to Custom auto. Applies on your next message.")
        XCTAssertEqual(chat.effectiveAccessMode(fallback: "default", agent: "claude"), "default")
        XCTAssertFalse(chat.messages.contains { $0.role == "system" && $0.text == "Access changed to Custom auto" })

        // Never stops a running reply: no confirm path applies while busy.
        XCTAssertFalse(chat.confirmPendingAccessSwitch())
        XCTAssertFalse(chat.settlePendingAccessSwitchIfIdle())
        XCTAssertTrue(chat.isRunning, "the running chat is not stopped by an Access pick")
        XCTAssertNotNil(chat.pendingAccessSwitch, "still staged")
        XCTAssertEqual(chat.effectiveAccessMode(fallback: "default", agent: "claude"), "default")

        chat.busy = false
        XCTAssertTrue(chat.settlePendingAccessSwitchIfIdle())
        XCTAssertNil(chat.pendingAccessSwitch)
        XCTAssertEqual(chat.effectiveAccessMode(fallback: "default", agent: "claude"), "bypassPermissions")
        XCTAssertTrue(chat.messages.contains { $0.role == "system" && $0.text == "Access changed to Custom auto" })
    }

    func testProfileMenuRowOnlyChangesNewChatsAndLabelsAreUpdated() throws {
        XCTAssertEqual(AgentModelCatalogConfig.accessPickerLabel, "Access")

        var state = ProfileMenuInput(rows: [], now: Date(timeIntervalSince1970: 1_800_000_000),
                                     timeZone: TimeZone(identifier: "UTC")!)
        state.agentMode = ProfilePosture(current: "plan", options: [
            .init(id: "plan", label: "Plan"),
            .init(id: "default", label: "Ask each"),
        ])
        let rows = ProfileMenuBuilder.rows(state)
        XCTAssertTrue(rows.contains { $0.title == "Agent mode for new chats: Plan" })
        XCTAssertFalse(rows.contains { $0.title == "Agent mode: Plan" })

        // Running chat in default mode stays in default mode when profile menu changes default for new chats.
        let chat = CommandemChat()
        chat.start(commandemPath: nil, project: "running-project", mode: "default",
                   resume: nil, model: "default", effort: "medium", agent: "claude", account: "default")
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        ProfileMenuState.applyAgentModeForNewChats("plan", model: model)
        XCTAssertEqual(defaults.string(forKey: ChatModePrefs.defaultKey), "plan")
        XCTAssertEqual(chat.effectiveAccessMode(fallback: "plan", agent: "claude"), "default")
    }

    func testClaudeAutoUsesDecisionLabelInPickerAndBadge() {
        let items = ComposerProviderPill.accessMenuItems(agent: "claude", mode: .constant("auto"), chat: nil)
        // A stored Auto still names itself in the header, but the contract keeps
        // Auto unverified for Claude, so its row is disabled, not selectable.
        XCTAssertEqual(items.first?.title, "Access: Auto (Claude decides)")
        XCTAssertTrue(items.contains { $0.title == "Auto (Claude decides) unavailable" && $0.disabled && $0.action == nil })
        XCTAssertEqual(ChatModePrefs.badgeLabel("auto", agent: "claude"), "Auto (Claude decides)")
    }

    func testGeminiPickerUsesNativeModeNames() {
        let items = ComposerProviderPill.accessMenuItems(agent: "gemini", mode: .constant("default"), chat: nil)
        XCTAssertEqual(items.filter { $0.action != nil }.map { $0.title },
                       ["Default", "Auto Edit", "YOLO"])
    }

    func testGeminiPlanIsUnavailableWithoutChangingStoredAccess() throws {
        let reason = try XCTUnwrap(ChatModePrefs.unavailableReason(for: "plan", agent: "gemini"))
        let items = ComposerProviderPill.accessMenuItems(agent: "gemini", mode: .constant("plan"), chat: nil)
        XCTAssertTrue(items.contains { $0.title == "Plan unavailable" && $0.disabled && $0.action == nil })
        XCTAssertTrue(items.contains { $0.title == reason && $0.disabled })
        XCTAssertFalse(items.contains { $0.title == "Plan" && $0.action != nil })
        XCTAssertEqual(ChatModePrefs.effective("plan", agent: "gemini"), "plan")
        let claudeItems = ComposerProviderPill.accessMenuItems(agent: "claude", mode: .constant("plan"), chat: nil)
        XCTAssertTrue(claudeItems.contains { $0.title == "Plan" && $0.action != nil })
    }

    func testGeminiAccessCaptionsAppearBelowEachAffectedMode() throws {
        let expected = [
            ("Default", "Gemini can skip your Ask and Deny rules for commands or edits it trusts or runs through helper agents."),
            ("Auto Edit", "Gemini can skip your Ask and Deny rules for commands it trusts, edits it accepts, or actions run by helper agents."),
            ("YOLO", "In YOLO, Gemini can run commands and change files without checking your Ask and Deny rules."),
        ]
        let rows = ComposerProviderPill.accessMenuItems(agent: "gemini", mode: .constant("default"), chat: nil)
        let coordinator = DeferredMenu.Coordinator(items: { rows }, contextItems: nil)
        let menu = coordinator.makePrimaryMenu()
        for (label, caption) in expected {
            let index = try XCTUnwrap(menu.items.firstIndex { $0.title == label })
            XCTAssertLessThan(index + 1, menu.items.count)
            let item = try XCTUnwrap(menu.items.dropFirst(index + 1).first)
            XCTAssertEqual(item.title, caption)
            XCTAssertFalse(item.isEnabled)
            XCTAssertNotNil(item.view)
        }

        let claudeRows = ComposerProviderPill.accessMenuItems(agent: "claude", mode: .constant("default"), chat: nil)
        XCTAssertFalse(claudeRows.contains { $0.title.contains("Gemini") || $0.customView != nil })
    }

    func testUnattendedAgentRunRefusesAccessModeFlip() throws {
        let project = "unattended-access-\(UUID().uuidString)"
        let chat = CommandemChat()
        chat.registryProject = project
        chat.start(commandemPath: nil, project: project, mode: "default",
                   resume: nil, model: "default", effort: "medium", agent: "antigravity", account: "default")

        setenv("COMMANDEM_AGENT_RUN", "1", 1)
        let changed = chat.requestAccessModeSwitch(to: "bypassPermissions", agent: "antigravity", project: project)
        XCTAssertFalse(changed)
        XCTAssertEqual(chat.effectiveAccessMode(fallback: "default", agent: "antigravity"), "default")
        XCTAssertNil(ChatModePrefs.explicitMode(for: project, agent: "antigravity"))
        XCTAssertFalse(chat.messages.contains { $0.text.contains("Access changed") })
    }

    func testComposerShowsAccessBadgeAndNamedLoadoutWithNarrowFallback() throws {
        _ = NSApplication.shared
        let project = "loadout-chip-project"
        let custom = WorkMode(id: "antigravity-builder", name: "Antigravity builder",
                              symbol: "hammer.fill", summary: "Builder loadout",
                              builtIn: false, agent: "antigravity", model: "default",
                              effort: "medium", permissionMode: "bypassPermissions")
        WorkModeStore.saveCustom([custom], defaults: defaults)
        defaults.set("antigravity-builder", forKey: WorkModeStore.projectActiveKey(project))

        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let chat = CommandemChat()
        chat.registryProject = project
        chat.registryPreferenceKey = project
        chat.start(commandemPath: nil, project: project, mode: "bypassPermissions",
                   resume: nil, model: "default", effort: "medium", agent: "antigravity", account: "default")

        func mountComposer(width: CGFloat) -> (NSHostingView<AnyView>, NSWindow, [NSButton]) {
            let pane = ChatPaneView(
                project: project, model: model, chat: chat,
                mode: .constant("bypassPermissions"), chatModel: .constant("default"),
                chatEffort: .constant("medium"), chatAgent: .constant("antigravity"),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0),
                agentAccounts: [.init(name: "default", managed: false)]
            )
            let host = NSHostingView(rootView: AnyView(pane.composerBox.defaultAppStorage(defaults)))
            host.frame = NSRect(x: 0, y: 0, width: width, height: 220)
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 240),
                                  styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            host.layoutSubtreeIfNeeded()
            let buttons = descendants(host).compactMap { $0 as? NSButton }
            return (host, window, buttons)
        }

        // Wide composer (820pt): shows full Loadout name "Antigravity builder" + Access badge "Full".
        do {
            let (_, window, buttons) = mountComposer(width: 820)
            defer { window.contentView = nil; window.orderOut(nil); window.close() }
            let loadout = try XCTUnwrap(buttons.first { $0.accessibilityLabel()?.hasPrefix("Loadout:") == true })
            XCTAssertEqual(loadout.title, "Antigravity builder")
            XCTAssertNotNil(loadout.image)
            XCTAssertEqual(loadout.toolTip, "Loadout: Antigravity builder. Switch agent, model, effort, account and tool permissions together. Right-click for Loadout Settings.")

            let badge = try XCTUnwrap(buttons.first { $0.accessibilityLabel()?.hasPrefix("Access:") == true })
            XCTAssertEqual(badge.title, "Custom auto (Preview)")
            let badgeMenu = try XCTUnwrap(badge.target as? DeferredMenu.Coordinator).makePrimaryMenu()
            XCTAssertTrue(badgeMenu.items.contains { $0.isSectionHeader && $0.title == "Access: Custom auto (Preview)" })
        }

        // Narrow composer (360pt): Loadout chip falls back cleanly to icon-only.
        do {
            let (_, window, buttons) = mountComposer(width: 360)
            defer { window.contentView = nil; window.orderOut(nil); window.close() }
            let loadout = try XCTUnwrap(buttons.first { $0.accessibilityLabel()?.hasPrefix("Loadout:") == true })
            XCTAssertEqual(loadout.title, "")
            XCTAssertNotNil(loadout.image)
        }

        // Medium composer (430pt) with a long Loadout name truncates gracefully with ellipsis.
        let longCustom = WorkMode(id: "antigravity-builder", name: "Antigravity builder extended profile",
                                  symbol: "hammer.fill", summary: "Builder loadout",
                                  builtIn: false, agent: "antigravity", model: "default",
                                  effort: "medium", permissionMode: "bypassPermissions")
        WorkModeStore.saveCustom([longCustom], defaults: defaults)
        do {
            let (_, window, buttons) = mountComposer(width: 430)
            defer { window.contentView = nil; window.orderOut(nil); window.close() }
            let loadout = try XCTUnwrap(buttons.first { $0.accessibilityLabel()?.hasPrefix("Loadout:") == true })
            XCTAssertTrue(loadout.title.hasPrefix("Antigrav"), "got: \(loadout.title)")
            XCTAssertTrue(loadout.title.hasSuffix("…"), "got: \(loadout.title)")
        }

        // Capture light and dark PNG snapshots of the composer (badge + named Loadout chip) and narrow fallback.
        WorkModeStore.saveCustom([custom], defaults: defaults)
        let snapDir = URL(fileURLWithPath: "/tmp/commandem-access-switch-snapshots", isDirectory: true)
        try FileManager.default.createDirectory(at: snapDir, withIntermediateDirectories: true)
        for (schemeName, appearanceName, scheme) in [
            ("light", NSAppearance.Name.aqua, ColorScheme.light),
            ("dark", NSAppearance.Name.darkAqua, ColorScheme.dark),
        ] {
            for (sizeLabel, width) in [("wide-820", CGFloat(820)), ("narrow-360", CGFloat(360))] {
                let pane = ChatPaneView(
                    project: project, model: model, chat: chat,
                    mode: .constant("bypassPermissions"), chatModel: .constant("default"),
                    chatEffort: .constant("medium"), chatAgent: .constant("antigravity"),
                    chatWorkbench: .constant(false), pick: .constant(.fresh),
                    reloadNonce: .constant(0), findRequest: .constant(0),
                    agentAccounts: [.init(name: "default", managed: false)]
                )
                let host = NSHostingView(rootView: AnyView(
                    pane.composerBox
                        .defaultAppStorage(defaults)
                        .preferredColorScheme(scheme)
                ))
                host.appearance = NSAppearance(named: appearanceName)
                host.frame = NSRect(x: 0, y: 0, width: width, height: 180)
                let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 180),
                                      styleMask: [.borderless], backing: .buffered, defer: false)
                window.isReleasedWhenClosed = false
                window.appearance = NSAppearance(named: appearanceName)
                window.contentView = host
                defer { window.contentView = nil; window.orderOut(nil); window.close() }
                host.layoutSubtreeIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
                host.layoutSubtreeIfNeeded()
                let rep = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
                host.cacheDisplay(in: host.bounds, to: rep)
                let png = try XCTUnwrap(rep.representation(using: .png, properties: [:]))
                let outURL = snapDir.appendingPathComponent("composer-access-loadout-\(sizeLabel)-\(schemeName).png")
                try png.write(to: outURL)
                XCTAssertGreaterThan(png.count, 1000)
            }
        }
    }
}

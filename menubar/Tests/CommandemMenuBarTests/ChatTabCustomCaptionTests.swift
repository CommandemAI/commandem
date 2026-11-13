import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor final class ChatTabCustomCaptionTests: XCTestCase {
    private func items(_ ids: [Int], pane: String) -> [ChatTabStrip.Item] {
        ChatTabStrip.items(ids: ids, agent: { _ in "claude" }, busy: { _ in false },
            label: { _, _ in "Claude" }, name: { ChatTabCaptionPrefs.name(for: ChatRegistry.chatTabKey(paneKey: pane, tab: $0)) })
    }
    func testCustomCaptionPersistsAndAutomaticCaptionsStayUnchanged() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        XCTAssertEqual(items([0, 1], pane: "Caption fixture").map(\.displayTitle), ["Claude", "Claude 2"])
        XCTAssertTrue(ChatTabCaptionPrefs.set("Plan", for: "Caption fixture"))
        XCTAssertEqual(items([0, 1], pane: "Caption fixture").map(\.displayTitle), ["Plan", "Claude"])
        XCTAssertEqual(TestPrefsOverride.defaults.string(forKey: ChatTabCaptionPrefs.key("Caption fixture")), "Plan")
        XCTAssertTrue(ChatTabCaptionPrefs.set(nil, for: "Caption fixture"))
        XCTAssertEqual(items([0, 1], pane: "Caption fixture").map(\.displayTitle), ["Claude", "Claude 2"])
    }
    func testLongCaptionIsBoundedButFullNameAndAgentRemainInTooltip() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let caption = "Plan the fictional equipment reservation handoff"
        XCTAssertTrue(ChatTabCaptionPrefs.set(caption, for: "Long fixture"))
        let item = try XCTUnwrap(items([0], pane: "Long fixture").first)
        XCTAssertLessThanOrEqual(item.displayTitle.count, 20)
        XCTAssertTrue(item.helpText.contains(caption))
        XCTAssertTrue(item.helpText.contains("Claude"))
    }
    func testDuplicateCustomNamesRemainDistinguishable() {
        let result = ChatTabStrip.items(ids: [0, 3], agent: { _ in "codex" }, busy: { _ in false }, name: { _ in .custom("Build") })
        XCTAssertNotEqual(result[0].displayTitle, result[1].displayTitle)
        XCTAssertTrue(result.allSatisfy { $0.helpText.contains("Build") })
    }
    func testDisplayRenameHasItsOwnExplicitMenuAction() {
        XCTAssertNotNil(ChatTabContextMenu.Action(rawValue: "renameCaption"))
    }
    func testCaptionOwnershipSurvivesMovesAndCanBeSweptOnClose() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let namespace = "Caption fixture\u{1}tab:4"
        XCTAssertTrue(ChatTabCaptionPrefs.set("Review", for: namespace))
        XCTAssertTrue(ChatTabStore.key(ChatTabCaptionPrefs.key(namespace), belongsTo: namespace))
        XCTAssertFalse(ChatTabStore.key(ChatTabCaptionPrefs.key(namespace), belongsTo: "Caption fixture\u{1}tab:40"))
        ChatTabStore.purgePreferences(namespace: namespace)
        XCTAssertEqual(ChatTabCaptionPrefs.name(for: namespace), .automatic)
    }
    func testSuggestionsAndCardsKeepCaptionAndHandleSeparate() {
        let target = OpenChatTabName(project: "Harbor", preferenceKey: "tab-key", agent: "codex", commandemPath: "/fixture/commandem")
        let entries = MentionDirectory.build(names: [("harbor-build", "tab-key")], targets: [target], caption: { _ in "Build" })
        XCTAssertEqual(entries.first?.caption, "Build")
        XCTAssertEqual(entries.first?.handle, "harbor-build")
        XCTAssertEqual(entries.first?.insertion, "@harbor-build ")
        let sender = OperatorNoteSender(handle: "@harbor-build", provider: "codex", roleID: "developer",
            tab: .init(project: "Harbor", preferenceKey: "tab-key", caption: "Build"))
        XCTAssertTrue(sender.title.hasPrefix("Build"))
        XCTAssertTrue(sender.title.contains("@harbor-build"))
        XCTAssertNotEqual(sender.cacheToken, OperatorNoteSender(handle: "@harbor-build", provider: "codex", roleID: "developer").cacheToken)
    }

    func testRealCaptionDialogShowsRouteAndNeverRenamesIt() async throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 500, height: 32))
        let window = NSWindow(contentRect: bar.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = bar
        defer { window.contentView = nil }
        let shown = expectation(description: "local caption editor")
        let saved = expectation(description: "caption saved")
        bar.nameEditorForTesting = { alert, _, finish in
            XCTAssertEqual(alert.messageText, "Rename Tab")
            let controls = alert.accessoryView?.subviews ?? []
            let field = controls.compactMap { $0 as? NSTextField }.first { $0.isEditable }
            XCTAssertNotNil(field)
            XCTAssertTrue(controls.compactMap { $0 as? NSTextField }.contains { $0.stringValue == "Notes reach this tab as @harbor-plan" })
            XCTAssertTrue(controls.compactMap { $0 as? NSButton }.contains { $0.title == "Rename @name…" })
            field?.stringValue = "Plan"
            shown.fulfill(); finish(.alertFirstButtonReturn)
        }
        let item = ChatTabStrip.Item(id: 0, title: "Claude", agent: "claude", busy: false)
        bar.apply(items: [item], selected: 0, paneKey: "Caption dialog", accent: .systemBlue,
            style: .underline, dark: false, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
            closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
            tabNameLookup: { _ in .available(["harbor-plan"]) },
            tabNameIdentity: { _ in [Data("Harbor".utf8), Data("Caption dialog".utf8), Data("claude".utf8), Data("/must/not/run".utf8)] },
            nameCopyFeedback: { _ in saved.fulfill() })
        let chip = try XCTUnwrap(bar.chipView(for: 0))
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: .zero, modifierFlags: [], timestamp: 0,
            windowNumber: window.windowNumber, context: nil, eventNumber: 0, clickCount: 1, pressure: 1))
        let menu = try XCTUnwrap(chip.menu(for: event))
        let rename = try XCTUnwrap(menu.items.first { $0.title == "Rename Tab…" })
        let action = try XCTUnwrap(rename.action)
        let owner = try XCTUnwrap(rename.target as? NSObject)
        owner.perform(action, with: rename)
        await fulfillment(of: [shown, saved], timeout: 3)
        XCTAssertEqual(ChatTabCaptionPrefs.name(for: "Caption dialog"), .custom("Plan"))
    }

    private final class Background: NSView {
        override var isOpaque: Bool { true }
        override func draw(_ rect: NSRect) { NSColor.windowBackgroundColor.setFill(); rect.fill() }
    }
    func testCustomCaptionSnapshotsInBothThemes() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let cases: [(String, [ChatTabShortLabel.Name])] = [
            ("harbor", [.custom("Plan"), .custom("Build"), .custom("Review")]),
            ("long-duplicate", [.custom("A long fictional reservation plan"), .custom("Build"), .custom("Build")]),
            ("automatic", [.automatic, .automatic, .automatic])]
        for dark in [false, true] { for (name, names) in cases {
            let background = Background(frame: NSRect(x: 0, y: 0, width: 660, height: 56))
            let window = NSWindow(contentRect: background.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.contentView = background
            defer { window.contentView = nil }
            let bar = ChatTabBarView(frame: NSRect(x: 8, y: 12, width: 644, height: 32))
            background.addSubview(bar)
            let items = ChatTabStrip.items(ids: [0, 1, 2], agent: { ["claude", "codex", "gemini"][$0] }, busy: { _ in false },
                name: { names[$0] }, roleID: { ["planner", "developer", "reviewer"][$0] })
            bar.apply(items: items, selected: 0, paneKey: "Caption snapshot", accent: .systemBlue,
                style: .underline, dark: dark, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
            background.layoutSubtreeIfNeeded()
            let image = try XCTUnwrap(background.bitmapImageRepForCachingDisplay(in: background.bounds))
            window.effectiveAppearance.performAsCurrentDrawingAppearance { background.cacheDisplay(in: background.bounds, to: image) }
            XCTAssertGreaterThanOrEqual(WindowSelfCapture.opaqueSampleFraction(image), 0.95)
            for item in items {
                let chip = try XCTUnwrap(bar.chipView(for: item.id))
                XCTAssertEqual(chip.item.displayTitle, item.displayTitle)
                if item.customCaption { XCTAssertTrue(chip.toolTip?.contains(item.title) == true) }
            }
            if let path = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] {
                let file = URL(fileURLWithPath: path).appendingPathComponent("custom-caption-" + name + (dark ? "-dark.png" : "-light.png"))
                try XCTUnwrap(image.representation(using: .png, properties: [:])).write(to: file)
            }
        } }
    }

}

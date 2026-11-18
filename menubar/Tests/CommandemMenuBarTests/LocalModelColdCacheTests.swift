import AppKit
import XCTest
@testable import CommandemMenuBar

/// A session model is stronger evidence than a catalog that has not refreshed.
/// The opposite control has the same configured id but no received session.
/// No discovery, provider process, or network request runs in these fixtures.
@MainActor final class LocalModelColdCacheTests: XCTestCase {
    private let project = "Local cold catalog fixture"

    private func receive(_ model: String, namespace: String) throws -> CommandemChat {
        let chat = CommandemChat()
        chat.registryProject = project
        chat.registryPreferenceKey = namespace
        chat.registryAgent = "local"
        chat.setLastStartArgsForTesting(project: project, agent: "local")
        let data = try JSONSerialization.data(withJSONObject: [
            "event": "session", "session_id": "cold-catalog-session", "model": model])
        chat.handle(data)
        XCTAssertEqual(chat.sessionModel, model, "The real session decoder received the treatment")
        return chat
    }

    /// Mirrors production chatTabItems, preserving the explicit turn identity.
    private func item(configured: String = "default", chat: CommandemChat? = nil,
                      name: ChatTabShortLabel.Name = .automatic) throws -> ChatTabStrip.Item {
        try XCTUnwrap(ChatTabStrip.items(ids: [0], agent: { _ in "local" }, busy: { _ in false },
            modelLabel: { _ in ChatTabStrip.modelCaption(agent: "local", configured: configured,
                                                        reported: chat?.sessionModel ?? "") },
            localIdentity: { _ in LocalModelTabCache.shared.identity(configured: configured,
                reported: chat?.sessionModel ?? "", namespace: chat?.registryPreferenceKey) },
            label: { _, _ in "Local" }, name: { _ in name }).first)
    }

    private func assertNative(_ item: ChatTabStrip.Item, title: String,
                              file: StaticString = #filePath, line: UInt = #line) throws {
        let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 560, height: 32))
        bar.apply(items: [item], selected: 0, paneKey: "Local cold catalog native control", accent: .systemBlue,
            style: .underline, dark: false, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
            closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
            hoverSnapshot: { _ in nil })
        bar.layoutSubtreeIfNeeded()
        let chip = try XCTUnwrap(bar.chipView(for: 0), file: file, line: line)
        XCTAssertEqual(chip.item.displayTitle, title, file: file, line: line)
        let nativeTitles = chip.subviews.compactMap { $0 as? NSTextField }.filter { !$0.isHidden }.map(\.stringValue)
        XCTAssertEqual(nativeTitles, [title], file: file, line: line)
        XCTAssertEqual(chip.toolTip, item.helpText, file: file, line: line)
        XCTAssertEqual(chip.accessibilityLabel(), item.helpText, file: file, line: line)
    }

    func testJustReceivedModelSurvivesColdCatalogThroughNativeTab() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let previous = ChatProviderModels.localCatalog
        defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(.init(server: nil, state: "unreachable", models: [], evidence: []))
        let namespace = project + "\u{1}tab:1"
        defer { LocalModelTabCache.shared.forget(namespace: namespace) }
        let chat = try receive("qwen3:8b", namespace: namespace)
        let identity = LocalModelTabCache.shared.identity(reported: chat.sessionModel, namespace: namespace)
        XCTAssertEqual(identity.model, "qwen3:8b")
        XCTAssertNil(identity.server)
        XCTAssertNil(identity.tier)
        let value = try item(chat: chat)
        try assertNative(value, title: "qwen3:8b")
        XCTAssertTrue(value.helpText.contains("qwen3:8b"))
        XCTAssertTrue(value.helpText.contains("unknown"), "No catalog means no claimed server or tier")
        XCTAssertFalse(value.helpText.contains("Local (no model)"))
        XCTAssertEqual(ChatTabCaptionPrefs.presentationCaption(project: project, namespace: namespace, agent: "local"), "qwen3:8b")
    }

    func testJustReceivedModelOutranksUnreachableCatalogWithoutHidingItsAge() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let previous = ChatProviderModels.localCatalog
        defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(.init(server: "http://localhost:11434", state: "unreachable", models: [], evidence: []))
        let namespace = project + "\u{1}tab:2"
        defer { LocalModelTabCache.shared.forget(namespace: namespace) }
        let chat = try receive("granite3.3:8b", namespace: namespace)
        let value = try item(chat: chat)
        try assertNative(value, title: "granite3.3:8b")
        XCTAssertTrue(value.helpText.contains("granite3.3:8b"))
        XCTAssertTrue(value.helpText.contains("Last catalog"))
        XCTAssertTrue(value.helpText.contains("unreachable"))
        XCTAssertTrue(value.helpText.contains("unknown"))
        XCTAssertFalse(value.helpText.contains("Local (no model)"))
    }

    // Owner decision (local-model-label unit, batch 29): a CONFIGURED model
    // shows its name even on a cold catalog; "Local (no model)" is reserved
    // for a tab with no model configured. Both sides are asserted per state.
    func testConfiguredModelShowsItsNameOnColdCatalogAndNoModelOnlyWhenUnconfigured() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let previous = ChatProviderModels.localCatalog
        defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        let catalogs: [(server: String?, state: String)] = [
            (nil, "unreachable"), ("http://localhost:11434", "unreachable"), ("http://localhost:11434", "no_models")]
        for catalog in catalogs {
            ChatProviderModels.installLocalCatalogFixture(.init(server: catalog.server, state: catalog.state, models: [], evidence: []))
            try assertNative(try item(configured: "qwen3:8b"), title: "qwen3:8b")
            let unconfigured = try item(configured: "default")
            try assertNative(unconfigured, title: "Local (no model)")
            XCTAssertNil(unconfigured.modelLabel, "No configured and no reported model means no model caption")
        }
    }

    func testColdNamespaceEvidenceFeedsSuggestionsAndNotesWhileCustomNameWins() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let previous = ChatProviderModels.localCatalog
        defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(.init(server: nil, state: "unreachable", models: [], evidence: []))
        let namespaces = [project + "\u{1}tab:3", project + "\u{1}tab:4", project + "\u{1}tab:5"]
        defer { namespaces.forEach { LocalModelTabCache.shared.forget(namespace: $0) } }
        let oldEntries = MentionDirectory.shared.tabEntries(project: project)
        defer { MentionDirectory.shared.setTabEntries(oldEntries, project: project) }
        let targets = namespaces.map { OpenChatTabName(project: project, preferenceKey: $0, agent: "local", commandemPath: "/must/not/run") }
        MentionDirectory.shared.setTabEntries(MentionDirectory.build(names: zip(["local-one", "local-two", "local-empty"], namespaces).map { ($0.0, $0.1) }, targets: targets), project: project)
        let first = try receive("qwen3:8b", namespace: namespaces[0])
        let second = try receive("granite3.3:8b", namespace: namespaces[1])
        XCTAssertEqual(MentionDirectory.shared.tabEntries(project: project).map(\.caption), ["qwen3:8b", "granite3.3:8b", "Local (no model)"])
        try assertNative(try item(chat: first), title: "qwen3:8b")
        try assertNative(try item(chat: second), title: "granite3.3:8b")
        try assertNative(try item(configured: "qwen3:8b"), title: "qwen3:8b")
        try assertNative(try item(configured: "default"), title: "Local (no model)")
        let caption = ChatTabCaptionPrefs.presentationCaption(project: project, namespace: namespaces[1], agent: "local")
        let sender = OperatorNoteSender(handle: "@local-two", provider: "local", tab: .init(project: project, preferenceKey: namespaces[1], caption: caption))
        XCTAssertTrue(sender.title.contains("granite3.3:8b"))
        XCTAssertTrue(ChatTabCaptionPrefs.set("Build", for: namespaces[1]))
        XCTAssertEqual(MentionDirectory.shared.tabEntries(project: project).map(\.caption), ["qwen3:8b", "Build", "Local (no model)"])
        let custom = try item(chat: second, name: .custom("Build"))
        try assertNative(custom, title: "Build")
        XCTAssertTrue(custom.helpText.contains("granite3.3:8b"))
        LocalModelTabCache.shared.forget(namespace: namespaces[0])
        XCTAssertEqual(ChatTabCaptionPrefs.presentationCaption(project: project, namespace: namespaces[0], agent: "local"), "Local (no model)")
        XCTAssertEqual(ChatTabCaptionPrefs.presentationCaption(project: project, namespace: namespaces[1], agent: "local"), "Build")
    }
}

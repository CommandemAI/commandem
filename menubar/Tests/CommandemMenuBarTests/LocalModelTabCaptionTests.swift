import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor final class LocalModelTabCaptionTests: XCTestCase {
    private func catalog(server: String? = "http://localhost:11434", models: [String] = ["qwen3:8b", "granite3.3:8b"]) throws -> ChatProviderModels.LocalCatalog {
        let data = try JSONSerialization.data(withJSONObject: ["server": server as Any? ?? NSNull(),
            "state": models.isEmpty ? "no_models" : "ready", "models": models,
            "evidence": models.enumerated().map { i, m in ["model": m, "tier": "small", "tier_source": "inferred", "conformance": "unknown", "use": "chat", "is_default": i == 0] as [String: Any] }])
        return try XCTUnwrap(ChatProviderModels.decodeLocalWire(data))
    }

    private func items(_ models: [String], names: [ChatTabShortLabel.Name]? = nil) -> [ChatTabStrip.Item] {
        ChatTabStrip.items(ids: Array(models.indices), agent: { _ in "local" }, busy: { _ in false },
            modelLabel: { models[$0] }, label: { _, _ in "Local" }, name: { names?[$0] ?? .automatic })
    }

    func testAutomaticLocalCaptionNamesEachTabsOwnModel() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(try catalog())
        XCTAssertEqual(items(["qwen3:8b", "granite3.3:8b"]).map(\.displayTitle), ["qwen3:8b", "granite3.3:8b"])
    }

    func testCustomCaptionWinsAndFullLocalIdentityStaysInTooltip() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(try catalog())
        let item = try XCTUnwrap(items(["qwen3:8b"], names: [.custom("Build")]).first)
        XCTAssertEqual(item.displayTitle, "Build")
        XCTAssertTrue(item.helpText.contains("Local model · qwen3:8b · served by http://localhost:11434 · small tier"))
        XCTAssertTrue(item.helpText.contains("Build"))
    }

    func testDefaultUsesPersistedCatalogSelectionAndReportedTurnWins() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(try catalog())
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "local", configured: "default"), "qwen3:8b")
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "local", configured: "default", reported: "granite3.3:8b"), "granite3.3:8b")
    }

    func testMissingServerOrModelSaysWhatIsMissing() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(try catalog(server: nil))
        var item = try XCTUnwrap(items(["qwen3:8b"]).first)
        XCTAssertEqual(item.displayTitle, "Local (no model)")
        XCTAssertTrue(item.helpText.contains("No local server"))
        ChatProviderModels.installLocalCatalogFixture(try catalog(models: []))
        item = try XCTUnwrap(items(["default"]).first)
        XCTAssertEqual(item.displayTitle, "Local (no model)")
        XCTAssertTrue(item.helpText.contains("No local model"))
    }

    func testCachedUnreachableServerDoesNotImplyAUsableModel() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(.init(server: "http://localhost:11434", state: "unreachable", models: [], evidence: []))
        let item = try XCTUnwrap(items(["qwen3:8b"]).first)
        XCTAssertEqual(item.displayTitle, "Local (no model)")
        XCTAssertTrue(item.helpText.contains("server is unreachable"))
        XCTAssertEqual(AgentPickerMenu.subtitle(for: "local", installed: nil), AgentDisplay.summary(for: "local"))
    }

    func testLongModelMiddleTruncatesAndRetainsFullTooltip() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        let model = "harbor-code-instruct-very-long-name:8b-Q4_K_M"
        ChatProviderModels.installLocalCatalogFixture(try catalog(models: [model]))
        let item = try XCTUnwrap(items([model]).first)
        XCTAssertLessThanOrEqual(item.displayTitle.count, 20)
        XCTAssertTrue(item.displayTitle.hasPrefix("harbor"))
        XCTAssertTrue(item.displayTitle.hasSuffix("Q4_K_M"))
        XCTAssertTrue(item.helpText.contains(model))
    }

    func testLocalPickerNamesCachedModelAndServerWithoutSignIn() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(try catalog())
        XCTAssertEqual(AgentPickerMenu.subtitle(for: "local", installed: nil), "qwen3:8b on http://localhost:11434. No sign-in.")
        ChatProviderModels.installLocalCatalogFixture(try catalog(server: nil, models: []))
        XCTAssertEqual(AgentPickerMenu.subtitle(for: "local", installed: nil), AgentDisplay.summary(for: "local"))
    }

    func testNextTurnUpdatesCaptionAndSuggestionsWhileCustomNameStillWins() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(try catalog())
        let project = "Local identity fixture", namespace = project + "\u{1}tab:3"
        defer { LocalModelTabCache.shared.forget(namespace: namespace) }
        let chat = CommandemChat()
        chat.registryProject = project; chat.registryPreferenceKey = namespace; chat.registryAgent = "local"
        chat.setLastStartArgsForTesting(project: project, agent: "local")
        chat.handle(Data(#"{"event":"session","session_id":"fixture-chat","model":"qwen3:8b"}"#.utf8))
        XCTAssertEqual(ChatTabCaptionPrefs.presentationCaption(project: project, namespace: namespace, agent: "local"), "qwen3:8b")
        ChatModelPrefs.setModel("granite3.3:8b", for: project, agent: "local", preferenceKey: namespace)
        XCTAssertEqual(ChatTabCaptionPrefs.presentationCaption(project: project, namespace: namespace, agent: "local"), "qwen3:8b", "A picker change is pending until the next actual turn")
        chat.handle(Data(#"{"event":"session","session_id":"fixture-chat","model":"granite3.3:8b"}"#.utf8))
        XCTAssertEqual(chat.sessionModel, "granite3.3:8b")
        let target = OpenChatTabName(project: project, preferenceKey: namespace, agent: "local", commandemPath: "/must/not/run")
        let previousEntries = MentionDirectory.shared.tabEntries(project: project)
        defer { MentionDirectory.shared.setTabEntries(previousEntries, project: project) }
        MentionDirectory.shared.setTabEntries(MentionDirectory.build(names: [("local-build", namespace)], targets: [target]), project: project)
        MentionDirectory.shared.refreshCaptions()
        XCTAssertEqual(MentionDirectory.shared.tabEntries(project: project).first?.caption, "granite3.3:8b")
        let caption = ChatTabCaptionPrefs.presentationCaption(project: project, namespace: namespace, agent: "local")
        let sender = OperatorNoteSender(handle: "@local-build", provider: "local", tab: .init(project: project, preferenceKey: namespace, caption: caption))
        XCTAssertTrue(sender.title.contains("granite3.3:8b"))
        XCTAssertTrue(ChatTabCaptionPrefs.set("Build", for: namespace))
        XCTAssertEqual(MentionDirectory.shared.tabEntries(project: project).first?.caption, "Build")
        ChatTabStore.purgePreferences(namespace: namespace)
        XCTAssertEqual(ChatTabCaptionPrefs.presentationCaption(project: project, namespace: namespace, agent: "local"), "qwen3:8b", "Closing the namespace discards its reported model")
    }

    func testServerTooltipDropsCredentialsAndUnknownTierIsHonest() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(try catalog(server: "https://fixture-user:fixture-password@localhost:11434/private?fixture-token=hidden"))
        let item = try XCTUnwrap(items(["unmeasured:8b"]).first)
        XCTAssertTrue(item.helpText.contains("served by https://localhost:11434 · unknown tier"))
        for secret in ["fixture-user", "fixture-password", "private", "fixture-token"] { XCTAssertFalse(item.helpText.contains(secret)) }
    }

    private final class Background: NSView {
        override var isOpaque: Bool { true }
        override func draw(_ rect: NSRect) { NSColor.windowBackgroundColor.setFill(); rect.fill() }
    }

    func testLocalModelNativeSnapshotsInBothThemes() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        let long = "harbor-code-instruct-very-long-name:8b-Q4_K_M"
        let scenarios: [(String, [String], [ChatTabShortLabel.Name])] = [
            ("models", ["qwen3:8b", "granite3.3:8b", "qwen3:8b"], [.automatic, .automatic, .custom("Build")]),
            ("long", [long, long], [.automatic, .automatic]),
            ("missing", ["default"], [.automatic]),
            ("unreachable", ["qwen3:8b"], [.automatic])]
        for dark in [false, true] { for (name, models, names) in scenarios {
            if name == "unreachable" {
                ChatProviderModels.installLocalCatalogFixture(.init(server: "http://localhost:11434", state: "unreachable", models: [], evidence: []))
            } else {
                ChatProviderModels.installLocalCatalogFixture(try catalog(server: name == "missing" ? nil : "http://localhost:11434", models: name == "missing" ? [] : models))
            }
            let background = Background(frame: NSRect(x: 0, y: 0, width: 760, height: 56))
            let window = NSWindow(contentRect: background.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.contentView = background
            defer { window.contentView = nil }
            let bar = ChatTabBarView(frame: NSRect(x: 8, y: 12, width: 744, height: 32))
            background.addSubview(bar)
            let values = items(models, names: names)
            bar.apply(items: values, selected: 0, paneKey: "Local caption snapshot", accent: .systemBlue,
                style: .underline, dark: dark, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
                hoverSnapshot: { _ in nil })
            background.layoutSubtreeIfNeeded()
            let image = try XCTUnwrap(background.bitmapImageRepForCachingDisplay(in: background.bounds))
            window.effectiveAppearance.performAsCurrentDrawingAppearance { background.cacheDisplay(in: background.bounds, to: image) }
            XCTAssertGreaterThanOrEqual(WindowSelfCapture.opaqueSampleFraction(image), 0.95)
            for item in values {
                let chip = try XCTUnwrap(bar.chipView(for: item.id))
                XCTAssertEqual(chip.toolTip, item.helpText, "Local detail stays available alongside rich hover")
            }
            if let output = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] {
                let file = URL(fileURLWithPath: output).appendingPathComponent("local-captions-" + name + (dark ? "-dark.png" : "-light.png"))
                try XCTUnwrap(image.representation(using: .png, properties: [:])).write(to: file)
            }
        } }
    }
}

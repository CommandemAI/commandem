import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectSavedViewsTests: XCTestCase {
    private func preferences() -> UserDefaults {
        let name = "saved-views-test-" + UUID().uuidString
        let preferences = UserDefaults(suiteName: name)!
        addTeardownBlock { preferences.removePersistentDomain(forName: name) }
        return preferences
    }
    private func view(project: String = "Demo") -> ProjectSavedView {
        ProjectSavedView(name: "Two agents", primary: .init(project: project, tab: ProjectDetailView.Tab.chat.rawValue,
            chat: .init(agent: "codex", account: "work", model: "gpt-custom",
                        effort: "high", mode: "plan")),
            secondary: .init(project: project, tab: ProjectDetailView.Tab.chat.rawValue,
                chat: .init(agent: "claude", account: "default", model: "opus",
                            effort: "max", mode: "acceptEdits", workbench: true)),
            vertical: true, fraction: 0.65, followsSelection: false)
    }
    func testCompleteTwoPaneRoundTripAndProjectDefault() throws {
        let preferences = preferences()
        let store = ProjectSavedViewsStore(preferences: preferences)
        let view = view()
        try store.save(view)
        try store.setDefault(view, for: "Demo")
        let loaded = ProjectSavedViewsStore(preferences: preferences)
        XCTAssertEqual(loaded.defaultView(for: "Demo"), view)
        XCTAssertEqual(loaded.views(for: "Other"), [])
        XCTAssertEqual(loaded.defaultView(for: "Demo")?.secondary?.chat?.account, "default")
        XCTAssertEqual(loaded.defaultView(for: "Demo")?.primary.chat?.account, "work")
    }
    func testResaveKeepsDefaultIdentityAndUpdatesConfiguration() throws {
        let store = ProjectSavedViewsStore(preferences: preferences())
        let original = view()
        try store.save(original); try store.setDefault(original, for: "Demo")
        var updated = original; updated.id = UUID(); updated.fraction = 0.4
        updated.secondary?.chat?.model = "sonnet"
        try store.save(updated)
        XCTAssertEqual(store.document.views.count, 1)
        XCTAssertEqual(store.defaultView(for: "Demo")?.id, original.id)
        XCTAssertEqual(store.defaultView(for: "Demo")?.secondary?.chat?.model, "sonnet")
    }
    func testDeleteClearsDefaultAndDoesNotResurrectLegacy() throws {
        let preferences = preferences()
        preferences.set(["Old": "Demo\u{1}Chat\u{1}\u{1}h"], forKey: ProjectSavedViewsStore.legacyKey)
        let store = ProjectSavedViewsStore(preferences: preferences)
        let old = try XCTUnwrap(store.document.views.first)
        try store.delete(old.id)
        let new = view(); try store.save(new); try store.setDefault(new, for: "Demo")
        try store.delete(new.id)
        XCTAssertNil(store.defaultView(for: "Demo"))
        XCTAssertTrue(ProjectSavedViewsStore(preferences: preferences).document.views.isEmpty)
        XCTAssertNotNil(preferences.dictionary(forKey: ProjectSavedViewsStore.legacyKey))
    }
    func testOtherProjectCannotUseViewAsDefaultAndOrdinaryDefaultClears() throws {
        let store = ProjectSavedViewsStore(preferences: preferences())
        let view = view(); try store.save(view)
        XCTAssertThrowsError(try store.setDefault(view, for: "Other"))
        try store.setDefault(view, for: "Demo")
        try store.setDefault(nil, for: "Demo")
        XCTAssertNil(store.defaultView(for: "Demo"))
    }
    func testCorruptAndFutureStorageCannotBeOverwritten() throws {
        for data in [Data("bad json".utf8), Data("{\"version\":2,\"views\":[],\"defaults\":{}}".utf8)] {
            let preferences = preferences()
            preferences.set(data, forKey: ProjectSavedViewsStore.key)
            let store = ProjectSavedViewsStore(preferences: preferences)
            XCTAssertNotNil(store.loadError)
            XCTAssertThrowsError(try store.save(view()))
            XCTAssertThrowsError(try store.setDefault(nil, for: "Demo"))
            XCTAssertEqual(preferences.data(forKey: ProjectSavedViewsStore.key), data)
        }
    }
    func testLegacyDelimiterInsideSecondaryContentIsDecodedWithoutInventedConfig() throws {
        let records = ["Split": "Demo\u{1}Chat\u{1}project\u{1}Other\u{1}v",
                       "File": "Demo\u{1}Files\u{1}file\u{1}Other\u{1}notes.md\u{1}h",
                       "Bad": "Demo\u{1}Chat\u{1}invalid\u{1}h"]
        let preferences = preferences()
        preferences.set(records, forKey: ProjectSavedViewsStore.legacyKey)
        let store = ProjectSavedViewsStore(preferences: preferences)
        let split = try XCTUnwrap(store.document.views.first { $0.name == "Split" })
        XCTAssertEqual(split.secondary?.project, "Other")
        XCTAssertTrue(split.vertical); XCTAssertTrue(split.isLegacy)
        XCTAssertNil(split.primary.chat)
        XCTAssertThrowsError(try store.setDefault(split, for: "Demo"))
        XCTAssertEqual(store.document.views.count, 2)
        XCTAssertEqual(preferences.dictionary(forKey: ProjectSavedViewsStore.legacyKey) as? [String: String], records)
    }
    func testValidationRefusesMissingAccountWithoutFallback() {
        XCTAssertThrowsError(try view().validate(projects: ["Demo"], agents: ["codex", "claude"],
            accounts: ["codex": ["default"], "claude": ["default"]], busyPanes: [])) { error in
                XCTAssertTrue(error.localizedDescription.contains("No fallback"))
            }
    }
    func testValidationAcceptsBothAccountsAndRefusesBusySecondary() throws {
        let accounts: [String: Set<String>] = ["codex": ["work", "default"], "claude": ["default"]]
        try view().validate(projects: ["Demo"], agents: ["codex", "claude"], accounts: accounts, busyPanes: [])
        XCTAssertThrowsError(try view().validate(projects: ["Demo"], agents: ["codex", "claude"],
            accounts: accounts, busyPanes: [ChatRegistry.storageKey(for: "Demo", secondary: true)]))
    }
    func testMissingProjectProviderOrInvalidGeometryRefused() {
        let accounts: [String: Set<String>] = ["codex": ["work"], "claude": ["default"]]
        XCTAssertThrowsError(try view().validate(projects: [], agents: ["codex", "claude"], accounts: accounts, busyPanes: []))
        XCTAssertThrowsError(try view().validate(projects: ["Demo"], agents: ["claude"], accounts: accounts, busyPanes: []))
        var invalid = view(); invalid.fraction = .nan
        XCTAssertThrowsError(try invalid.validate(projects: ["Demo"], agents: ["codex", "claude"], accounts: accounts, busyPanes: []))
    }
    func testFileCompanionRoundTripAndPathValidation() throws {
        var file = view(); file.secondary = nil
        file.secondaryFile = PaneContent.file("Demo", "docs/notes.md").encoded
        let store = ProjectSavedViewsStore(preferences: preferences())
        try store.save(file)
        XCTAssertEqual(store.document.views.first?.secondaryFile, file.secondaryFile)
        try file.validate(projects: ["Demo"], agents: ["codex"], accounts: ["codex": ["work"]], busyPanes: [])
        file.secondaryFile = PaneContent.file("Demo", "../outside.md").encoded
        XCTAssertThrowsError(try file.validate(projects: ["Demo"], agents: ["codex"], accounts: ["codex": ["work"]], busyPanes: []))
    }
    func testSameProviderPanesKeepIndependentModelsEffortAndAccounts() {
        let project = "saved-view-isolation-" + UUID().uuidString
        let secondaryKey = ChatRegistry.storageKey(for: project, secondary: true)
        let keysBefore = Set(UserDefaults.standard.dictionaryRepresentation().keys)
        defer {
            for key in UserDefaults.standard.dictionaryRepresentation().keys
                where !keysBefore.contains(key) && key.contains(project) {
                UserDefaults.standard.removeObject(forKey: key)
            }
        }
        let primary = ProjectViewState(project: project)
        let secondary = ProjectViewState(project: project, prefKey: secondaryKey)
        let first = SavedChatConfiguration(agent: "codex", account: "work", model: "gpt-first",
                                           effort: "high", mode: "plan")
        let second = SavedChatConfiguration(agent: "codex", account: "default", model: "gpt-second",
                                            effort: "low", mode: "default")
        first.apply(to: primary); second.apply(to: secondary)
        XCTAssertEqual(SavedChatConfiguration(state: primary), first)
        XCTAssertEqual(SavedChatConfiguration(state: secondary), second)
        let restoredPrimary = ProjectViewState(project: project)
        let restoredSecondary = ProjectViewState(project: project, prefKey: secondaryKey)
        XCTAssertEqual(SavedChatConfiguration(state: restoredPrimary), first)
        XCTAssertEqual(SavedChatConfiguration(state: restoredSecondary), second)
        // Configuration application never copies an account's session identity.
        XCTAssertEqual(restoredSecondary.chatPick, .fresh)
    }
    func testSecondaryWithoutOverrideInheritsExistingProjectPreferences() {
        let project = "saved-view-inherit-" + UUID().uuidString
        defer {
            ChatModelPrefs.clearModel(for: project, agent: "codex")
            ChatEffortPrefs.clearEffort(for: project, agent: "codex")
        }
        ChatModelPrefs.setModel("legacy-project-model", for: project, agent: "codex")
        ChatEffortPrefs.setEffort("medium", for: project, agent: "codex")
        let secondaryKey = ChatRegistry.storageKey(for: project, secondary: true)
        XCTAssertEqual(ChatModelPrefs.model(for: project, agent: "codex", preferenceKey: secondaryKey), "legacy-project-model")
        XCTAssertEqual(ChatEffortPrefs.effort(for: project, agent: "codex", preferenceKey: secondaryKey), "medium")
    }
    func testSerializedConfigurationContainsNoSessionOrTranscript() throws {
        let string = String(decoding: try JSONEncoder().encode(view()), as: UTF8.self)
        for field in ["session", "transcript", "prompt", "credential"] {
            XCTAssertFalse(string.contains(field))
        }
    }

    func testFailedCatalogReadDoesNotCountAsFreshAccountVerification() async {
        let failed = await AgentAccountProfiles.refreshVerified("codex", commandemPath: "/usr/bin/false")
        XCTAssertFalse(failed, "A populated cache must not turn a failed current read into a verified restore")
        let unsupported = await AgentAccountProfiles.refreshVerified("local", commandemPath: "/usr/bin/false")
        XCTAssertFalse(unsupported)
    }

    func testSavedGeometryUsesTheActualSplitBounds() throws {
        var saved = view()
        let accounts: [String: Set<String>] = ["codex": ["work"], "claude": ["default"]]
        saved.fraction = PaneSplitGeometry.defaultMinFraction
        try saved.validate(projects: ["Demo"], agents: ["codex", "claude"], accounts: accounts, busyPanes: [])
        saved.fraction -= 0.01
        XCTAssertThrowsError(try saved.validate(projects: ["Demo"], agents: ["codex", "claude"], accounts: accounts, busyPanes: []))
    }
}

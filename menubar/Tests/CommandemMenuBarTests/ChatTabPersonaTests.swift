import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabPersonaTests: XCTestCase {
    private var defaults: UserDefaults!
    private var suite = ""
    private let ns = "P\u{1}tab:2"

    override func setUp() {
        super.setUp()
        suite = "ChatTabPersonaTests-\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suite)
        TestPrefsOverride.active = defaults
    }
    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    private let dev = ChatPersonaOption(slug: "developer", name: "Developer", role: "developer", source: "template")
    private let rev = ChatPersonaOption(slug: "my-reviewer", name: "Strict Reviewer", role: "reviewer", source: "project")

    // MARK: storage

    func testSlugPersistsPerTabAndRejectsJunk() {
        XCTAssertNil(ChatTabPersonaPrefs.slug(project: "P", preferenceKey: ns))
        ChatTabPersonaPrefs.setSlug("developer", project: "P", preferenceKey: ns)
        XCTAssertEqual(ChatTabPersonaPrefs.slug(project: "P", preferenceKey: ns), "developer")
        XCTAssertNil(ChatTabPersonaPrefs.slug(project: "P", preferenceKey: "P\u{1}tab:3"), "another tab is unaffected")
        ChatTabPersonaPrefs.setSlug("../etc/passwd", project: "P", preferenceKey: ns)
        XCTAssertNil(ChatTabPersonaPrefs.slug(project: "P", preferenceKey: ns), "an invalid slug clears")
        defaults.set("Bad Slug", forKey: ChatTabPersonaPrefs.key(project: "P", preferenceKey: "P\u{1}tab:4"))
        XCTAssertNil(ChatTabPersonaPrefs.slug(project: "P", preferenceKey: "P\u{1}tab:4"), "hand-edited junk is none")
    }

    func testPersonaKeyIsPurgedWithTheTabsOwnPrefs() {
        ChatTabPersonaPrefs.setSlug("developer", project: "P", preferenceKey: ns)
        ChatTabStore.purgePreferences(namespace: ns)
        XCTAssertNil(ChatTabPersonaPrefs.slug(project: "P", preferenceKey: ns))
    }

    func testPersonaKeyIsClassifiedForReset() {
        let key = ChatTabPersonaPrefs.key(project: "P", preferenceKey: ns)
        XCTAssertTrue(SettingsWindowView.resetKeepPrefixes.contains(where: { key.hasPrefix($0) }),
                      "per-tab identity: kept by an appearance reset, purged with the tab")
    }

    func testChatExportsThePersonaAndRemovesAStaleOne() {
        var env = ["COMMANDEM_CHAT_PERSONA": "stale"]
        ChatTabPersonaPrefs.export(into: &env, project: "P", preferenceKey: ns)
        XCTAssertNil(env["COMMANDEM_CHAT_PERSONA"])
        ChatTabPersonaPrefs.setSlug("my-reviewer", project: "P", preferenceKey: ns)
        ChatTabPersonaPrefs.export(into: &env, project: "P", preferenceKey: ns)
        XCTAssertEqual(env["COMMANDEM_CHAT_PERSONA"], "my-reviewer")
    }

    // MARK: selecting a persona sets the Role

    func testPickingAPersonaSetsTheTabRoleSoRobotAndExportFollow() {
        ChatTabPersonaPrefs.apply(rev, project: "P", preferenceKey: ns)
        XCTAssertEqual(ChatTabPersonaPrefs.slug(project: "P", preferenceKey: ns), "my-reviewer")
        XCTAssertEqual(ChatTabRolePrefs.role(project: "P", preferenceKey: ns), "reviewer")
        var env: [String: String] = [:]
        ChatTabRolePrefs.export(into: &env, project: "P", preferenceKey: ns)
        XCTAssertEqual(env["COMMANDEM_CHAT_ROLE"], "reviewer")
        ChatTabPersonaPrefs.apply(dev, project: "P", preferenceKey: ns)
        XCTAssertEqual(ChatTabRolePrefs.role(project: "P", preferenceKey: ns), "developer", "a second pick replaces the role")
    }

    func testClearingThePersonaKeepsTheRoleTheUserSees() {
        ChatTabPersonaPrefs.apply(dev, project: "P", preferenceKey: ns)
        ChatTabPersonaPrefs.apply(nil, project: "P", preferenceKey: ns)
        XCTAssertNil(ChatTabPersonaPrefs.slug(project: "P", preferenceKey: ns))
        XCTAssertEqual(ChatTabRolePrefs.role(project: "P", preferenceKey: ns), "developer")
    }

    // MARK: catalog

    func testCatalogMergeKeepsOnlyRoleCarryingDefinitionsAndProjectShadowsTemplate() {
        let templates = #"{"templates":[{"slug":"developer","name":"Developer","persona_role":"developer"},{"slug":"blank","name":"Blank"},{"slug":"reviewer","name":"Reviewer","persona_role":"reviewer"}]}"#
        let project = #"[{"project":"P","dir":"/x","agents":[],"definitions":[{"slug":"reviewer","name":"Strict Reviewer","persona_role":"reviewer"},{"slug":"norole","name":"No Role"}]}]"#
        let out = ChatPersonaCatalog.merge(templatesJSON: templates, projectJSON: project)
        XCTAssertEqual(out.map(\.slug), ["developer", "reviewer"], "role order, no role-less rows")
        XCTAssertEqual(out.last?.name, "Strict Reviewer")
        XCTAssertEqual(out.last?.source, "project")
        XCTAssertEqual(ChatPersonaCatalog.merge(templatesJSON: "garbage", projectJSON: nil), [])
    }

    // MARK: menu

    func testMenuListsNoneThenPersonasWithCurrentChecked() {
        var picked: [ChatPersonaOption?] = []
        guard case .submenu(let title, let items) = ChatTabPersonaMenu.entry(
            current: "my-reviewer", options: [dev, rev], select: { picked.append($0) }) else {
            return XCTFail("expected a submenu")
        }
        XCTAssertEqual(title, "Persona")
        var rows: [(String, Bool)] = []
        for case .action(let a) in items { rows.append((a.title, a.checked == true)) }
        XCTAssertEqual(rows.map(\.0), ["None", "Developer", "Strict Reviewer \u{00B7} Reviewer"])
        XCTAssertEqual(rows.map(\.1), [false, false, true])
        for case .action(let a) in items where a.title == "Developer" { a.perform() }
        XCTAssertEqual(picked.compactMap { $0?.slug }, ["developer"])
    }

    func testEmptyCatalogShowsADisabledLoadingRow() {
        guard case .submenu(_, let items) = ChatTabPersonaMenu.entry(current: nil, options: [], select: { _ in }) else {
            return XCTFail()
        }
        var loading: ContextMenuAction<ChatTabPersonaMenu.ID>?
        for case .action(let a) in items where a.title.hasPrefix("Loading") { loading = a }
        XCTAssertNotNil(loading)
        XCTAssertFalse(loading?.isEnabled ?? true)
    }

    func testFeedbackStatesTheNextTurnContract() {
        XCTAssertTrue(ChatTabPersonaMenu.feedback(dev, queued: true).contains("next message"))
        XCTAssertTrue(ChatTabPersonaMenu.feedback(dev, queued: true).contains("history is kept"))
        XCTAssertTrue(ChatTabPersonaMenu.feedback(nil, queued: false).contains("cleared"))
    }

    func testQueueingAPersonaSwitchWithNoLiveChatIsANoOp() {
        XCTAssertFalse(ChatRegistry.shared.queuePersonaSwitch(project: "NoSuch", preferenceKey: "NoSuch\u{1}tab:9"))
    }
}

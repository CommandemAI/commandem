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
        defaults = ScratchDefaults(suiteName: suite)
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

    /// The Admiral chat was launched as a plain claude session: no slug was
    /// ever stored for its namespace, so no --append-system-prompt, and the
    /// persona only existed as a sub-agent the session might spawn (owner
    /// 2026-12-11, third-person replies). Its process must carry the persona.
    func testAdmiralChatAlwaysExportsTheAdmiralPersona() {
        let adm = "Commandem\u{1}admiral"
        defaults.set(adm, forKey: AdmiralTab.namespaceKey)
        var env: [String: String] = [:]
        ChatTabPersonaPrefs.export(into: &env, project: "Commandem", preferenceKey: adm)
        // The built-in template's frozen slug; "admiral" would refuse the start.
        XCTAssertEqual(env["COMMANDEM_CHAT_PERSONA"], "commander")
        XCTAssertEqual(env["COMMANDEM_CHAT_PERSONA_PROMPT_ONLY"], "1")
        // Any other tab without a pick still gets none, and no prompt-only flag.
        ChatTabPersonaPrefs.export(into: &env, project: "Commandem", preferenceKey: ns)
        XCTAssertNil(env["COMMANDEM_CHAT_PERSONA"])
        XCTAssertNil(env["COMMANDEM_CHAT_PERSONA_PROMPT_ONLY"])
        // A persona the owner picked keeps its own limits.
        ChatTabPersonaPrefs.setSlug("my-reviewer", project: "Commandem", preferenceKey: ns)
        ChatTabPersonaPrefs.export(into: &env, project: "Commandem", preferenceKey: ns)
        XCTAssertNil(env["COMMANDEM_CHAT_PERSONA_PROMPT_ONLY"])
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

    func testClaudeSwapNoticeIsHonestAndOffersTheCleanAlternative() {
        let n = ChatTabPersonaMenu.feedback(dev, queued: true, engine: "claude")
        XCTAssertTrue(n.contains("Applies on your next message"))
        XCTAssertTrue(n.contains("Tool limits are enforced"))
        XCTAssertTrue(n.contains("added to the conversation as a message"))
        XCTAssertTrue(n.contains("earlier persona's instructions remain in history"))
        XCTAssertTrue(n.contains("start a new chat with this persona"))
        XCTAssertTrue(n.contains("history is not carried over"))
        // Not queued (no live process): the plain start-time wording stays.
        XCTAssertFalse(ChatTabPersonaMenu.feedback(dev, queued: false, engine: "claude").contains("added to the conversation"))
        // Other engines keep their own notices.
        XCTAssertFalse(ChatTabPersonaMenu.feedback(dev, queued: true, engine: "codex").contains("remain in history"))
        XCTAssertTrue(ChatTabPersonaMenu.swapsByMessage(engine: "claude"))
        XCTAssertFalse(ChatTabPersonaMenu.swapsByMessage(engine: "gemini"))
    }

    func testClaudeSwapChoiceTextNamesBothChoices() {
        XCTAssertEqual(ChatTabPersonaMenu.newChatStart, "Start a new chat")
        XCTAssertEqual(ChatTabPersonaMenu.newChatKeep, "Keep this chat")
        let d = ChatTabPersonaMenu.newChatDetail(personaTitle: "Strict Reviewer")
        XCTAssertTrue(d.contains("Strict Reviewer"))
        XCTAssertTrue(d.contains("earlier persona's instructions remain in the history"))
        XCTAssertTrue(d.contains("history is not carried over"))
    }

    func testPartialHelloLabelAfterASwapDecodesAndShowsInTheStartNotice() throws {
        let label = "Persona: partly enforced. Tool limits enforced. New instructions were added to the conversation; the earlier persona's instructions remain in history."
        let json = #"{"event":"hello","ts":"t","provider":"claude","persona":"strict-reviewer","persona_enforcement":"partial","persona_label":""# + label + #""}"#
        let ev = try decodeHello(json)
        XCTAssertEqual(ev.personaEnforcement, "partial")
        XCTAssertEqual(ChatTabPersonaMenu.startNotice(title: "Strict Reviewer", label: ev.personaLabel ?? ""),
                       "Strict Reviewer. " + label)
    }

    // MARK: per-engine enforcement label (Go-computed, carried on the hello)

    private func decodeHello(_ json: String) throws -> ChatEvent {
        try JSONDecoder().decode(ChatEvent.self, from: Data(json.utf8))
    }

    func testHelloCarriesThePersonaSlugGradeAndLabel() throws {
        let ev = try decodeHello(#"{"event":"hello","ts":"t","provider":"gemini","persona":"strict-reviewer","persona_enforcement":"enforced","persona_label":"Persona: enforced. Gemini removes the tools."}"#)
        XCTAssertEqual(ev.persona, "strict-reviewer")
        XCTAssertEqual(ev.personaEnforcement, "enforced")
        XCTAssertTrue(ev.personaLabel?.hasPrefix("Persona: enforced.") == true)
        XCTAssertNotNil(PersonaEnforcementVocab(rawValue: ev.personaEnforcement ?? ""), "the grade is a WireVocab value")
        // Red control: a hello without a persona decodes to none.
        let bare = try decodeHello(#"{"event":"hello","ts":"t","provider":"gemini"}"#)
        XCTAssertNil(bare.persona); XCTAssertNil(bare.personaLabel)
    }

    func testStartNoticeAndChipDetailShowTheEnginesOwnLabel() {
        let label = "Persona: instructions only, not enforced. Gemini receives the instructions every turn and can ignore them."
        XCTAssertEqual(ChatTabPersonaMenu.startNotice(title: "Developer", label: label), "Developer. " + label)
        XCTAssertEqual(ChatTabPersonaMenu.chipDetail(title: "Developer", label: label), "Persona: Developer\n" + label)
        XCTAssertEqual(ChatTabPersonaMenu.chipDetail(title: "Developer", label: nil),
                       "Persona: Developer. Applies when the chat starts.", "no hello yet: no claim about enforcement")
        XCTAssertNil(ChatTabPersonaMenu.chipDetail(title: nil, label: label), "no persona, no chip detail")
    }

    func testTabTooltipIncludesThePersonaLabel() {
        var item = ChatTabStrip.Item(id: 1, title: "Gemini", agent: "gemini", busy: false)
        XCTAssertFalse(item.helpText.contains("Persona"))
        item.personaDetail = "Persona: Developer\nPersona: enforced. Gemini removes the tools."
        XCTAssertTrue(item.helpText.contains("Persona: enforced. Gemini removes the tools."))
    }

    func testFeedbackIsPerEngine() {
        XCTAssertTrue(ChatTabPersonaMenu.feedback(dev, queued: true, engine: "gemini").contains("next message"))
        let roleOnly = ChatTabPersonaMenu.feedback(dev, queued: false, engine: "local")
        XCTAssertTrue(roleOnly.contains("Role only"), roleOnly)
        XCTAssertFalse(roleOnly.contains("Applies"), "must not imply instructions apply on an engine that gets only the Role")
        XCTAssertTrue(ChatTabPersonaMenu.restartsForPersona(engine: "gemini"))
        XCTAssertTrue(ChatTabPersonaMenu.restartsForPersona(engine: "codex"))
        XCTAssertFalse(ChatTabPersonaMenu.restartsForPersona(engine: "local"))
    }

    // MARK: Antigravity fixes a persona at conversation creation

    func testAntigravityPickNeverClaimsToApplyAndOffersTheNewConversation() {
        let text = ChatTabPersonaMenu.feedback(dev, queued: true, engine: "antigravity")
        XCTAssertTrue(text.contains("fixes a persona when a conversation is created"), text)
        XCTAssertTrue(text.contains("history is not carried"), text)
        XCTAssertFalse(text.contains("Applies on your next message"), "must not pretend it applied")
        let cleared = ChatTabPersonaMenu.feedback(nil, queued: false, engine: "antigravity")
        XCTAssertTrue(cleared.contains("keeps the persona this conversation was created with"), cleared)
        let detail = ChatTabPersonaMenu.newConversationDetail(personaTitle: "Developer", engine: "antigravity")
        XCTAssertTrue(detail.contains("history is not carried over") && detail.contains("Keeping this conversation"), detail)
        XCTAssertTrue(ChatTabPersonaMenu.fixesPersonaAtCreation(engine: "antigravity"))
        XCTAssertFalse(ChatTabPersonaMenu.fixesPersonaAtCreation(engine: "gemini"))
        XCTAssertTrue(ChatTabPersonaMenu.restartsForPersona(engine: "antigravity"))
    }

    func testNewConversationChoiceIsAOneShotExportedOnlyWithAPersona() {
        var env = ["COMMANDEM_CHAT_PERSONA_NEW_CONVERSATION": "stale"]
        ChatTabPersonaPrefs.export(into: &env, project: "P", preferenceKey: ns)
        XCTAssertNil(env["COMMANDEM_CHAT_PERSONA_NEW_CONVERSATION"], "a stale inherited value is removed")
        ChatTabPersonaPrefs.setSlug("developer", project: "P", preferenceKey: ns)
        ChatTabPersonaPrefs.setNewConversation(true, project: "P", preferenceKey: ns)
        ChatTabPersonaPrefs.export(into: &env, project: "P", preferenceKey: ns)
        XCTAssertEqual(env["COMMANDEM_CHAT_PERSONA_NEW_CONVERSATION"], "1")
        XCTAssertEqual(env["COMMANDEM_CHAT_PERSONA"], "developer")
        env = [:]
        ChatTabPersonaPrefs.export(into: &env, project: "P", preferenceKey: ns)
        XCTAssertNil(env["COMMANDEM_CHAT_PERSONA_NEW_CONVERSATION"], "consumed by the first start")
        // Red control: the choice is not left behind by the tab, and the key
        // is covered by the keep-on-reset class like the slug.
        ChatTabPersonaPrefs.setNewConversation(true, project: "P", preferenceKey: ns)
        let key = ChatTabPersonaPrefs.newConversationKey(project: "P", preferenceKey: ns)
        XCTAssertTrue(SettingsWindowView.resetKeepPrefixes.contains(where: { key.hasPrefix($0) }))
        ChatTabStore.purgePreferences(namespace: ns)
        XCTAssertFalse(TestPrefsOverride.defaults.bool(forKey: key), "purged with the tab")
    }

    func testQueueingAPersonaSwitchWithNoLiveChatIsANoOp() {
        XCTAssertFalse(ChatRegistry.shared.queuePersonaSwitch(project: "NoSuch", preferenceKey: "NoSuch\u{1}tab:9"))
    }
}

@MainActor
final class ChatTabPersonaLoadoutTests: XCTestCase {
    private var defaults: UserDefaults!
    private var suite = ""
    private let ns = "P\u{1}tab:2"
    private let modes = WorkModeStore.builtIns

    override func setUp() {
        super.setUp()
        suite = "ChatTabPersonaLoadoutTests-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)
    }
    override func tearDown() {
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    private func option(_ loadout: String) -> ChatPersonaOption {
        ChatPersonaOption(slug: "reviewer", name: "Reviewer", role: "reviewer", source: "template", defaultLoadout: loadout)
    }

    func testAppliesTheDefaultLoadoutWhenTheTabHasNoneChosen() throws {
        let first = try XCTUnwrap(modes.first(where: { $0.supportsPaneApplication }))
        let name = ChatTabPersonaLoadout.request(for: option(first.name), project: "P", preferenceKey: ns,
                                                 defaults: defaults, modes: modes)
        XCTAssertEqual(name, first.name, "resolves by (case-insensitive) name")
        let taken = ChatTabPersonaLoadout.consume(namespace: ns, defaults: defaults, modes: modes)
        XCTAssertEqual(taken?.id, first.id)
        XCTAssertNil(ChatTabPersonaLoadout.consume(namespace: ns, defaults: defaults, modes: modes), "consumed once")
    }

    func testResolvesByIdToo() throws {
        let first = try XCTUnwrap(modes.first(where: { $0.supportsPaneApplication }))
        XCTAssertNotNil(ChatTabPersonaLoadout.request(for: option(first.id), project: "P", preferenceKey: ns,
                                                      defaults: defaults, modes: modes))
    }

    func testNeverOverridesALoadoutTheOwnerChose() throws {
        let supported = modes.filter { $0.supportsPaneApplication }
        let owner = try XCTUnwrap(supported.first), other = try XCTUnwrap(supported.dropFirst().first)
        defaults.set(owner.id, forKey: WorkModeStore.paneActiveKey(ns))   // owner chose this
        XCTAssertNil(ChatTabPersonaLoadout.request(for: option(other.id), project: "P", preferenceKey: ns,
                                                   defaults: defaults, modes: modes))
        XCTAssertNil(defaults.string(forKey: ChatTabPersonaLoadout.pendingPrefix + ns), "nothing queued")
    }

    func testAPersonaMayReplaceTheLoadoutAPersonaAppliedButNotAnOwnerPickAfterIt() throws {
        let supported = modes.filter { $0.supportsPaneApplication }
        let a = try XCTUnwrap(supported.first), b = try XCTUnwrap(supported.dropFirst().first)
        // persona 1 applies A (pane key is written by the pane, markers by consume)
        ChatTabPersonaLoadout.request(for: option(a.id), project: "P", preferenceKey: ns, defaults: defaults, modes: modes)
        _ = ChatTabPersonaLoadout.consume(namespace: ns, defaults: defaults, modes: modes)
        defaults.set(a.id, forKey: WorkModeStore.paneActiveKey(ns))
        // persona 2 may replace it: the active Loadout is the persona's own
        XCTAssertNotNil(ChatTabPersonaLoadout.request(for: option(b.id), project: "P", preferenceKey: ns,
                                                      defaults: defaults, modes: modes))
        _ = ChatTabPersonaLoadout.consume(namespace: ns, defaults: defaults, modes: modes)
        defaults.set(a.id, forKey: WorkModeStore.paneActiveKey(ns)) // owner then picks A explicitly (differs from applied B)
        XCTAssertNil(ChatTabPersonaLoadout.request(for: option(b.id), project: "P", preferenceKey: ns,
                                                   defaults: defaults, modes: modes),
                     "an owner pick after the persona's is respected")
    }

    func testNoDefaultOrUnknownOrRoutingOnlyLoadoutDoesNothing() {
        XCTAssertNil(ChatTabPersonaLoadout.request(for: option(""), project: "P", preferenceKey: ns, defaults: defaults, modes: modes))
        XCTAssertNil(ChatTabPersonaLoadout.request(for: option("no-such-loadout"), project: "P", preferenceKey: ns,
                                                   defaults: defaults, modes: modes))
        var routing = modes[0]; routing.applicationPolicy = .routingOnly
        XCTAssertNil(ChatTabPersonaLoadout.request(for: option(routing.id), project: "P", preferenceKey: ns,
                                                   defaults: defaults, modes: [routing]))
    }

    func testCatalogDecodesPersonaLoadoutAdditively() {
        let t = #"{"templates":[{"slug":"reviewer","name":"Reviewer","persona_role":"reviewer","persona_loadout":"deep-research"},{"slug":"developer","name":"Developer","persona_role":"developer"}]}"#
        let out = ChatPersonaCatalog.merge(templatesJSON: t, projectJSON: nil)
        XCTAssertEqual(out.first(where: { $0.slug == "reviewer" })?.defaultLoadout, "deep-research")
        XCTAssertEqual(out.first(where: { $0.slug == "developer" })?.defaultLoadout, "")
    }

    func testMarkerKeysAreClassifiedForReset() {
        for p in [ChatTabPersonaLoadout.pendingPrefix, ChatTabPersonaLoadout.appliedPrefix] {
            XCTAssertTrue(SettingsWindowView.resetKeepPrefixes.contains(where: { (p + "x").hasPrefix($0) }))
        }
    }
}

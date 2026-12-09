import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class OperatorNoteIdentityTests: XCTestCase {
    private let marker = ChatAutomaticReason.operatorNote.wirePrefix
    private let addr = "codex@8a60477f-1111-2222-3333-444455556666"
    private var defaults: UserDefaults!
    private var suite = ""

    override func setUp() {
        super.setUp()
        suite = "OperatorNoteIdentityTests-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)
        TestPrefsOverride.active = defaults
        HarnessLookSwitch.note = .today // pins the legacy note card; the shipped look is in NoteThinkLookVariantTests
    }
    override func tearDown() {
        HarnessLookSwitch.note = .shipped
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    private let noLive = OperatorNoteSender.Directory(lookupAddress: { _ in nil })

    // MARK: header parse

    func testHeaderWithRoleParsesRoleAndKeepsLabel() throws {
        let c = try XCTUnwrap(OperatorNoteCard.parse("[operator from @side-lane as developer] Gates passed."))
        XCTAssertEqual(c.roleID, "developer")
        XCTAssertEqual(c.senderLabel, "@side-lane")
        XCTAssertEqual(c.message, "Gates passed.")
        let addrCard = try XCTUnwrap(OperatorNoteCard.parse("[operator from \(addr) as reviewer] hi"))
        XCTAssertEqual(addrCard.roleID, "reviewer")
        XCTAssertEqual(addrCard.senderLabel, addr)
    }

    func testHeaderWithoutRoleIsUnchanged() throws {
        let c = try XCTUnwrap(OperatorNoteCard.parse("[operator from @side-lane] Gates passed."))
        XCTAssertNil(c.roleID)
        XCTAssertEqual(c.senderLabel, "@side-lane")
    }

    func testUnknownOrMalformedRoleFallsBackToPlainText() {
        for bad in ["[operator from @x as wizard] hi", "[operator from @x as ] hi",
                    "[operator from @x as Developer] hi", "[operator from @x as developer as tester] hi"] {
            XCTAssertNil(OperatorNoteCard.parse(bad), bad)
        }
    }

    func testOwnerStyleMarkerStaysPlainAndAutomaticReasonStaysVisible() {
        // An "[operator] ..." note carries no sender: it is NOT claimed as the owner's (see
        // NamedAnnounceTransportTests). The strict parse refuses it; with automatic provenance it is a
        // system notice from Commandem (SystemNoticeCardTests), and without provenance it stays plain.
        XCTAssertNil(OperatorNoteCard.parse("[operator] hold"))
        XCTAssertNil(OperatorNoteCard.card(for: CommandemChat.ChatMessage(role: "user", text: "[operator] hold")))
        let m = CommandemChat.ChatMessage(role: "user", text: marker + "[operator] hold", automaticReason: .operatorNote)
        XCTAssertEqual(OperatorNoteCard.card(for: m)?.isSystem, true)
    }

    // MARK: composed wire

    func testComposedHeaderCarriesRoleOnlyWhenKnown() {
        var rec = AnnounceRecord(id: "a", project: "P", message: "m", draft: nil, created_at: nil,
                                 from: addr, from_name: "side-lane", role: "developer")
        XCTAssertTrue(AnnounceWatch.composed(rec, availableAgents: ["codex"])
            .hasPrefix("[note from @side-lane as developer] " + AnnounceWatch.peerNotice + "\n\nm"))
        rec.role = nil
        XCTAssertTrue(AnnounceWatch.composed(rec, availableAgents: ["codex"]).hasPrefix("[note from @side-lane] " + AnnounceWatch.peerNotice + "\n\nm"))
        rec.role = "wizard"
        XCTAssertTrue(AnnounceWatch.composed(rec, availableAgents: ["codex"]).hasPrefix("[note from @side-lane] " + AnnounceWatch.peerNotice + "\n\nm"),
                      "an unknown role id must never reach the header")
        rec.role = "developer"; rec.from = nil
        XCTAssertEqual(AnnounceWatch.composed(rec, availableAgents: ["codex"]), "[note] m",
                       "owner notes carry no role")
    }

    func testAbsentRoleIsByteIdenticalToTheLegacyWire() {
        let legacy = AnnounceRecord(id: "a", project: "P", message: "m", draft: nil, created_at: nil,
                                    from: addr, from_name: "side-lane")
        let text = AnnounceWatch.composed(legacy, availableAgents: ["codex"])
        XCTAssertEqual(text.components(separatedBy: "\n\n")[0], "[note from @side-lane] " + AnnounceWatch.peerNotice)
        XCTAssertFalse(text.contains(" as "))
    }

    func testRoleRoundTripsThroughTheComposedHeaderIntoTheCard() throws {
        let rec = AnnounceRecord(id: "a", project: "P", message: "ship it", draft: nil, created_at: nil,
                                 from: addr, from_name: "side-lane", role: "orchestrator")
        let card = try XCTUnwrap(OperatorNoteCard.parse(AnnounceWatch.composed(rec, availableAgents: ["codex"])))
        XCTAssertEqual(card.roleID, "orchestrator")
        XCTAssertEqual(card.message, "ship it")
        XCTAssertEqual(card.laneAddress, addr)
    }

    func testNamedRecordDecodesRoleAndRejectsUnknown() throws {
        let json = #"{"schema_version":1,"id":"1-x","name":"t","project":"P","preference_key":"P","message":"m","from":"\#(addr)","from_name":"side","role":"tester","created_at":"2026-11-01T00:00:00Z","expires_at":"2026-11-08T00:00:00Z","outcome":"stored"}"#
        var rec = try JSONDecoder().decode(NamedAnnounceRecord.self, from: Data(json.utf8))
        XCTAssertEqual(rec.role, "tester")
        XCTAssertTrue(rec.valid())
        XCTAssertTrue(NamedAnnounceWatch.composed(rec).hasPrefix("[note from @side as tester] " + AnnounceWatch.peerNotice + "\n\nm"))
        rec.role = "wizard"
        XCTAssertFalse(rec.valid())
    }

    // MARK: tab Role persistence + export

    func testTabRolePersistsPerTabAndOnlyKnownIds() {
        XCTAssertNil(ChatTabRolePrefs.role(project: "P", preferenceKey: "P\u{1}tab:2"))
        ChatTabRolePrefs.setRole("reviewer", project: "P", preferenceKey: "P\u{1}tab:2")
        XCTAssertEqual(ChatTabRolePrefs.role(project: "P", preferenceKey: "P\u{1}tab:2"), "reviewer")
        XCTAssertNil(ChatTabRolePrefs.role(project: "P", preferenceKey: "P\u{1}tab:3"), "another tab is unaffected")
        ChatTabRolePrefs.setRole("wizard", project: "P", preferenceKey: "P\u{1}tab:2")
        XCTAssertNil(ChatTabRolePrefs.role(project: "P", preferenceKey: "P\u{1}tab:2"), "unknown clears")
        defaults.set("wizard", forKey: ChatTabRolePrefs.key(project: "P", preferenceKey: "P\u{1}tab:4"))
        XCTAssertNil(ChatTabRolePrefs.role(project: "P", preferenceKey: "P\u{1}tab:4"), "hand-edited junk is none")
        ChatTabRolePrefs.setRole("tester", project: "Solo", preferenceKey: "")
        XCTAssertEqual(ChatTabRolePrefs.role(project: "Solo", preferenceKey: "Solo"), "tester",
                       "a single-tab pane keys on the project")
    }

    func testRoleKeyIsPurgedWithTheTabsOwnPrefs() {
        let ns = "P\u{1}tab:2"
        ChatTabRolePrefs.setRole("planner", project: "P", preferenceKey: ns)
        ChatTabStore.purgePreferences(namespace: ns)
        XCTAssertNil(ChatTabRolePrefs.role(project: "P", preferenceKey: ns))
    }

    func testChatExportsTheTabRoleIntoItsProcessEnvironment() {
        var env = ["COMMANDEM_CHAT_ROLE": "stale-from-parent"]
        ChatTabRolePrefs.export(into: &env, project: "P", preferenceKey: "P\u{1}tab:2")
        XCTAssertNil(env["COMMANDEM_CHAT_ROLE"], "no role set: not exported, inherited value removed")
        ChatTabRolePrefs.setRole("debugger", project: "P", preferenceKey: "P\u{1}tab:2")
        ChatTabRolePrefs.export(into: &env, project: "P", preferenceKey: "P\u{1}tab:2")
        XCTAssertEqual(env["COMMANDEM_CHAT_ROLE"], "debugger")
    }

    func testRoleMenuListsNoneAndSevenRolesWithCurrentChecked() {
        var picked: [String?] = []
        guard case .submenu(let title, let items) = ChatTabRoleMenu.entry(current: "reviewer", select: { picked.append($0) }) else {
            return XCTFail("expected a submenu")
        }
        XCTAssertEqual(title, "Role")
        var actions: [ContextMenuAction<ChatTabRoleMenu.ID>] = []
        for case .action(let a) in items { actions.append(a) }
        XCTAssertEqual(actions.map(\.title), ["None", "Orchestrator", "Developer", "Debugger", "Reviewer",
                                              "Planner", "Tester", "Researcher"])
        XCTAssertEqual(actions.filter { $0.checked == true }.map(\.title), ["Reviewer"])
        actions[2].perform(); actions[0].perform()
        XCTAssertEqual(picked.count, 2)
        XCTAssertEqual(picked[0], "developer")
        XCTAssertNil(picked[1] ?? nil)
    }

    // MARK: sender + avatar

    func testRoleTitleAndFaceWithProviderBadge() throws {
        let card = try XCTUnwrap(OperatorNoteCard.parse("[operator from @side-lane as developer] hi"
            + "\n\n(To reply to @side-lane only: commandem announce --to @side-lane --yes -- P \"<your reply>\"; its current lane address is \(addr))"))
        let s = OperatorNoteSender.resolve(card: card, directory: noLive)
        XCTAssertEqual(s.title, "Developer \u{00B7} @side-lane")
        XCTAssertEqual(s.providerKind, .codex)
        XCTAssertEqual(OperatorNoteAvatar.face(for: s), .role("developer"))
    }

    func testNoRoleFallsBackToProviderIconThenNeutral() throws {
        let withProvider = OperatorNoteSender.resolve(
            card: try XCTUnwrap(OperatorNoteCard.parse("[operator from \(addr)] hi")), directory: noLive)
        XCTAssertEqual(withProvider.title, "codex 8a60477f")
        XCTAssertEqual(OperatorNoteAvatar.face(for: withProvider), .provider(.codex))
        let bare = OperatorNoteSender.resolve(
            card: try XCTUnwrap(OperatorNoteCard.parse("[operator from @side-lane] hi")), directory: noLive)
        XCTAssertEqual(bare.title, "@side-lane", "no role and no provider: just the handle")
        XCTAssertEqual(OperatorNoteAvatar.face(for: bare), .neutral)
    }

    func testSystemNotesResolveToTheCommandemMarkNotTheTerminalGlyph() throws {
        let card = try XCTUnwrap(OperatorNoteCard.parseMarked("[operator] Detached slot job finished with exit code 1"))
        let s = OperatorNoteSender.resolve(card: card, directory: noLive)
        XCTAssertTrue(s.isSystem)
        XCTAssertEqual(OperatorNoteAvatar.face(for: s), .system)
        XCTAssertNotEqual(OperatorNoteAvatar.face(for: s), .neutral, "the terminal glyph face is for unknown agents only")
        let img = OperatorNoteAvatar.image(for: s, px: 30, dark: true)
        XCTAssertEqual(img.size.width, 30)
        XCTAssertTrue(OperatorNoteAvatar.image(for: s, px: 30, dark: true) === img, "cached, not redrawn per render")
    }

    func testRoleIsNeverGuessedFromTheHandle() throws {
        // A handle that merely equals the orchestrator's agent name carries no role.
        let card = try XCTUnwrap(OperatorNoteCard.parse("[operator from @commander] hi"))
        XCTAssertNil(OperatorNoteSender.resolve(card: card, directory: noLive).roleID)
    }

    func testAvatarIsCachedPerConfigurationNotPerRender() throws {
        let card = try XCTUnwrap(OperatorNoteCard.parse("[operator from @side-lane as reviewer] hi"))
        let s = OperatorNoteSender.resolve(card: card, directory: noLive)
        _ = OperatorNoteAvatar.image(for: s, px: 20, dark: false)
        let before = OperatorNoteAvatar.drawCountForTesting
        for _ in 0..<50 { _ = OperatorNoteAvatar.image(for: s, px: 20, dark: false) }
        XCTAssertEqual(OperatorNoteAvatar.drawCountForTesting, before, "repeat lookups must not redraw")
        _ = OperatorNoteAvatar.image(for: s, px: 20, dark: true)
        XCTAssertEqual(OperatorNoteAvatar.drawCountForTesting, before + 1, "dark is its own cached bitmap")
    }

    func testRoleChangeRepaintsTheCachedFragment() throws {
        let style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        func key(_ role: String?) -> String {
            let header = "[operator from @side-lane" + (role.map { " as " + $0 } ?? "") + "] hi"
            let m = CommandemChat.ChatMessage(role: "user", text: marker + header, automaticReason: .operatorNote)
            return TranscriptDoc.fragmentKey(m, style: style)
        }
        XCTAssertNotEqual(key("developer"), key(nil))
        XCTAssertNotEqual(key("developer"), key("reviewer"))
    }

    func testDocumentHeaderStartsWithAnAvatarAttachmentAndRoleTitle() throws {
        let style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        let m = CommandemChat.ChatMessage(role: "user",
            text: marker + "[operator from @side-lane as reviewer] looks good", automaticReason: .operatorNote)
        let card = try XCTUnwrap(OperatorNoteCard.card(for: m))
        let frag = TranscriptDoc.operatorNoteFragment(card, m: m, style: style, grouped: false, expanded: false)
        XCTAssertNotNil(frag.attribute(.attachment, at: 0, effectiveRange: nil), "avatar leads the header")
        XCTAssertTrue(frag.string.contains("Reviewer \u{00B7} @side-lane"), frag.string)
    }

    func testShippedDocumentHeaderStartsWithAnAvatarAttachmentAndRoleTitle() throws {
        let priorNote = HarnessLookSwitch.note
        HarnessLookSwitch.note = .shipped
        defer { HarnessLookSwitch.note = priorNote }
        let style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        let m = CommandemChat.ChatMessage(role: "user",
            text: marker + "[operator from @side-lane as reviewer] looks good", automaticReason: .operatorNote)
        let card = try XCTUnwrap(OperatorNoteCard.card(for: m))
        let frag = TranscriptDoc.operatorNoteFragment(card, m: m, style: style, grouped: false, expanded: false)
        let text = frag.string as NSString
        let title = text.range(of: "Reviewer \u{00B7} @side-lane")
        XCTAssertNotEqual(title.location, NSNotFound, frag.string)
        let avatar = text.range(of: "\u{FFFC}")
        XCTAssertNotEqual(avatar.location, NSNotFound, "the avatar attachment is in the header")
        XCTAssertLessThan(avatar.location, title.location, "the avatar leads the title")
    }

    // MARK: owner cards

    func testOwnerHeaderParsesAsOwnerCardAndAgentLabelsStayAgents() throws {
        let c = try XCTUnwrap(OperatorNoteCard.parse("[operator from the owner] Hold the land."))
        XCTAssertTrue(c.fromOwner)
        XCTAssertEqual(c.message, "Hold the land.")
        XCTAssertNil(c.roleID)
        XCTAssertFalse(try XCTUnwrap(OperatorNoteCard.parse("[operator from @owner] x")).fromOwner)
        XCTAssertFalse(try XCTUnwrap(OperatorNoteCard.parse("[operator from owner] x")).fromOwner)
        // An owner header may not carry a role or a reply hint.
        XCTAssertNil(OperatorNoteCard.parse("[operator from the owner as developer] x"))
        XCTAssertNil(OperatorNoteCard.parse("[operator from the owner] x\n\n(To reply to @a only: commandem announce --to @a --yes -- P \"<your reply>\")"))
    }

    func testOwnerWireTextRoundTripAndUnsignedStaysAutomatic() throws {
        var rec = AnnounceRecord(id: "1", project: "P", message: "hello", draft: nil, created_at: nil)
        XCTAssertEqual(AnnounceWatch.composed(rec), "[note] hello", "unsigned note unchanged")
        rec.from_owner = true
        let text = AnnounceWatch.composed(rec)
        XCTAssertEqual(text, "[operator from the owner] hello")
        XCTAssertTrue(try XCTUnwrap(OperatorNoteCard.parse(text)).fromOwner)
        // A marker beside an agent sender is never honored.
        rec.from = "codex"
        XCTAssertFalse(AnnounceWatch.composed(rec).contains("[operator"))
    }

    func testUnsignedOperatorNoteIsNotAnOwnerCard() {
        let m = CommandemChat.ChatMessage(role: "user", text: marker + "[operator] hello", automaticReason: .operatorNote)
        XCTAssertEqual(OperatorNoteCard.card(for: m)?.fromOwner, false)
        XCTAssertEqual(OperatorNoteCard.card(for: m)?.isSystem, true)
        XCTAssertEqual(ChatAutomaticReason.operatorNote.caption, "Automatic \u{00B7} operator note")
    }

    func testOwnerSenderUsesProfileNameInitialsOrYou() throws {
        let card = try XCTUnwrap(OperatorNoteCard.parse("[operator from the owner] hi"))
        func sender(_ p: OperatorNoteSender.OwnerProfile) -> OperatorNoteSender {
            OperatorNoteSender.resolve(card: card, directory: .init(lookupAddress: { _ in nil }, ownerProfile: { p }))
        }
        XCTAssertEqual(sender(.init()).title, "You")
        XCTAssertEqual(sender(.init(name: "Alex Rivera", emoji: "", colorHex: "")).title, "Alex Rivera (you)")
        XCTAssertEqual(sender(.init(name: "Alex Rivera")).owner?.initials, "AR")
        XCTAssertEqual(sender(.init(name: "alex")).owner?.initials, "A")
        XCTAssertEqual(OperatorNoteAvatar.face(for: sender(.init())), .owner)
        XCTAssertNotEqual(sender(.init()).cacheToken, sender(.init(name: "Alex")).cacheToken)
    }

    func testCardAvatarIsThirtyPointsAndCachedPerSize() throws {
        XCTAssertEqual(OperatorNoteAvatar.cardSide, 30)
        let s = OperatorNoteSender(handle: "@a", roleID: "developer")
        let a = OperatorNoteAvatar.image(for: s, px: 30, dark: false)
        let b = OperatorNoteAvatar.image(for: s, px: 30, dark: false)
        XCTAssertTrue(a === b)
        XCTAssertEqual(a.size.width, 30)
        XCTAssertFalse(OperatorNoteAvatar.image(for: s, px: 26, dark: false) === a)
    }

    func testOwnerDocumentFragmentRendersHeaderWithoutAgentSender() throws {
        defaults.set("Alex Rivera", forKey: UserProfilePrefs.nameKey)
        let card = try XCTUnwrap(OperatorNoteCard.parse("[operator from the owner] hi"))
        let m = CommandemChat.ChatMessage(role: "user", text: "x", automaticReason: .operatorNote)
        let out = TranscriptDoc.operatorNoteFragment(card, m: m, style: .init(bodySize: 13, designName: "System"),
                                                     grouped: false, expanded: false)
        XCTAssertTrue(out.string.contains("Alex Rivera (you)"))
        XCTAssertTrue(out.string.contains("you \u{00B7}"))
    }

    func testShippedOwnerDocumentFragmentRendersTheOwnerTitle() throws {
        let priorNote = HarnessLookSwitch.note
        HarnessLookSwitch.note = .shipped
        defer { HarnessLookSwitch.note = priorNote }
        defaults.set("Fixture", forKey: UserProfilePrefs.nameKey)
        let card = try XCTUnwrap(OperatorNoteCard.parse("[operator from the owner] hi"))
        let m = CommandemChat.ChatMessage(role: "user", text: "x", automaticReason: .operatorNote)
        let out = TranscriptDoc.operatorNoteFragment(card, m: m, style: .init(bodySize: 13, designName: "System"),
                                                     grouped: false, expanded: false)
        XCTAssertTrue(out.string.contains("Fixture (you)"), out.string)
    }
}

// A bare `[operator]` header on automatic provenance is a system notice from Commandem (2026-11-19).
final class SystemNoticeCardTests: XCTestCase {
    private let marker = ChatAutomaticReason.operatorNote.wirePrefix
    private let notice = "[operator] @a is now @b; @a still reaches it.\n\nLane instructions: ~/Library/Application Support/commandem/orchestration/lane-rules.md"

    func testProvenanceMarkedBareHeaderBecomesCommandemSystemCard() throws {
        let m = CommandemChat.ChatMessage(role: "user", text: marker + notice, automaticReason: .operatorNote)
        let card = try XCTUnwrap(OperatorNoteCard.card(for: m))
        XCTAssertTrue(card.isSystem)
        XCTAssertEqual(card.senderLabel, "Commandem")
        XCTAssertEqual(card.message, "@a is now @b; @a still reaches it.")
        XCTAssertFalse(card.message.contains("[operator]"), "the raw marker is not shown")
        XCTAssertEqual(card.laneInstructions, OperatorNoteCard.laneRulesPath)
        XCTAssertEqual(OperatorNoteSender.resolve(card: card, directory: .init(lookupAddress: { _ in nil })).title, "Commandem")
    }

    func testHistoricalWirePrefixAlsoBecomesSystemCard() {
        var m = CommandemChat.ChatMessage(role: "user", text: marker + notice)
        m.historical = true
        XCTAssertEqual(OperatorNoteCard.card(for: m)?.isSystem, true)
    }

    func testOwnerTextContainingOperatorMarkerStaysPlain() {
        let m = CommandemChat.ChatMessage(role: "user", text: notice)
        XCTAssertNil(OperatorNoteCard.card(for: m), "no provenance, no card")
        XCTAssertNil(OperatorNoteCard.parse(notice), "strict parse still refuses a bare header")
    }

    func testSystemCardDisclosesLiveAndReportedOriginWhenSenderIsHidden() {
        for historical in [false, true] {
            let m = CommandemChat.ChatMessage(role: "user", text: marker + notice,
                historical: historical, automaticReason: historical ? nil : .operatorNote)
            let caption = ChatAutomaticReason.operatorNote.caption
            let expected = historical ? caption + " (reported, unverified)" : caption
            for look in NoteLookVariant.allCases {
                var style = TranscriptDoc.Style(bodySize: 13, designName: "System")
                style.noteLook = look
                style.showSender = false
                let text = TranscriptDoc.fragment(m, style: style).string
                XCTAssertEqual(text.components(separatedBy: caption).count - 1, 1, "\(look)")
                XCTAssertTrue(text.contains(expected), "\(look)")
                XCTAssertEqual(text.contains("(reported, unverified)"), historical, "\(look)")
            }
        }
    }

    func testSystemCardRendersLaneRulesAsFileLinkAndNoRawMarker() throws {
        let m = CommandemChat.ChatMessage(role: "user", text: marker + notice, automaticReason: .operatorNote)
        for look in [NoteLookVariant.today, .shipped, .card] {
            var style = TranscriptDoc.Style(bodySize: 13, designName: "System")
            style.noteLook = look
            let out = TranscriptDoc.fragment(m, style: style)
            XCTAssertFalse(out.string.contains("[operator]"), "\(look)")
            XCTAssertTrue(out.string.contains("Commandem"), "\(look)")
            var linked = false
            out.enumerateAttribute(.link, in: NSRange(location: 0, length: out.length)) { v, r, _ in
                if let u = v as? URL, u.isFileURL, u.path.hasSuffix("orchestration/lane-rules.md"),
                   (out.string as NSString).substring(with: r).contains("lane-rules.md") { linked = true }
            }
            XCTAssertTrue(linked, "lane-rules path is a file link (\(look))")
        }
    }
}

import XCTest
@testable import CommandemMenuBar

// Tests for the per-project UserDefaults wrappers declared in
// CommandemWindow.swift: ChatModePrefs, ChatModelPrefs, ChatEffortPrefs,
// ChatPickPrefs, ChatDraftPrefs, plus HiddenProjects's
// parse/serialize. These hold the per-project state that survives
// window close/reopen and app relaunch.
//
// Each test uses a unique project name so concurrent runs don't
// collide on the same UserDefaults key -- but ChatModePrefs/ChatPickPrefs
// have no injectable `defaults` parameter, and unique keys alone still
// write into the real, shared UserDefaults.standard domain. Routed through
// TestPrefsOverride into a per-test isolated suite for full isolation.
final class WindowPrefsTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-window-prefs-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    // MARK: - ChatModePrefs

    func testChatModePrefsDefaultsToDefaultWhenUnset() {
        let p = projName()
        XCTAssertEqual(ChatModePrefs.mode(for: p, agent: "claude"), "bypassPermissions",
                       "unset project must return the global default (Guarded auto)")
    }

    func testChatModePrefsRoundTripsValidMode() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatMode.\(p).claude") }
        ChatModePrefs.setMode("plan", for: p, agent: "claude")
        XCTAssertEqual(ChatModePrefs.mode(for: p, agent: "claude"), "plan")
    }

    func testChatModePrefsIgnoresInvalidStoredMode() {
        // Defense against a hand-edited UserDefaults: an invalid
        // mode must NOT slip through; it falls back to the default.
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatMode.\(p)") }
        defaults.set("garbage", forKey: "commandem.chatMode.\(p)")
        XCTAssertEqual(ChatModePrefs.mode(for: p, agent: "claude"), "bypassPermissions")
    }

    // MARK: - ChatPickPrefs (new today — load-bearing for the
    // "select a chat, return to window, selection preserved" fix)

    func testChatPickPrefsAutoIsDefault() {
        let p = projName()
        if case .auto = ChatPickPrefs.pick(for: p) {} else {
            XCTFail("default must be .auto")
        }
    }

    func testChatPickPrefsRoundTripsResume() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatPick.\(p)") }
        let sid = "984e7201-0cdc-4b87-abec-51366108a006"
        ChatPickPrefs.setPick(.resume(sid), for: p)
        if case .resume(let id) = ChatPickPrefs.pick(for: p) {
            XCTAssertEqual(id, sid)
        } else {
            XCTFail("expected .resume after persist + read")
        }
    }

    func testChatPickPrefsRoundTripsFresh() {
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatPick.\(p)") }
        ChatPickPrefs.setPick(.fresh, for: p)
        if case .fresh = ChatPickPrefs.pick(for: p) {} else {
            XCTFail("expected .fresh after persist + read")
        }
    }

    func testChatPickPrefsSettingAutoClearsKey() {
        // .auto is the default; persisting it should REMOVE the key
        // so a future global-default change picks up cleanly.
        let p = projName()
        defer { defaults.removeObject(forKey: "commandem.chatPick.\(p)") }
        ChatPickPrefs.setPick(.fresh, for: p)
        XCTAssertNotNil(defaults.string(forKey: "commandem.chatPick.\(p)"))
        ChatPickPrefs.setPick(.auto, for: p)
        XCTAssertNil(defaults.string(forKey: "commandem.chatPick.\(p)"))
    }

    // MARK: - ChatDraftPrefs

    func testChatDraftPrefsRoundTrip() {
        let p = projName()
        defer { ChatDraftPrefs.setDraft("", for: p) }
        ChatDraftPrefs.setDraft("an unsent draft", for: p)
        XCTAssertEqual(ChatDraftPrefs.draft(for: p), "an unsent draft")
    }

    func testChatDraftPrefsEmptyClearsKey() {
        let p = projName()
        ChatDraftPrefs.setDraft("foo", for: p)
        ChatDraftPrefs.setDraft("", for: p)
        XCTAssertEqual(ChatDraftPrefs.draft(for: p), "",
                       "setting empty must read back as empty (key removed)")
    }

    // MARK: - HiddenProjects

    func testHiddenProjectsRoundTripsNonEmpty() {
        let s: Set<String> = ["A", "Demo Bot", "Z"]
        let raw = HiddenProjects.serialize(s)
        let back = HiddenProjects.parse(raw)
        XCTAssertEqual(back, s)
    }

    func testHiddenProjectsSerializesEmpty() {
        XCTAssertEqual(HiddenProjects.serialize([]), "")
        XCTAssertEqual(HiddenProjects.parse(""), [])
    }

    func testHiddenProjectsSerializeIsDeterministic() {
        // Sorted serialization makes diffing UserDefaults stable.
        let raw1 = HiddenProjects.serialize(["B", "A", "C"])
        let raw2 = HiddenProjects.serialize(["A", "C", "B"])
        XCTAssertEqual(raw1, raw2)
    }

    // MARK: - ChatAppearancePrefs lookups

    func testChatAppearancePrefsColorMap() {
        XCTAssertNotNil(ChatAppearancePrefs.color("Blue"))
        // Unknown name falls back to the simple default (no crash).
        XCTAssertNotNil(ChatAppearancePrefs.color("Unknown"))
    }

    func testChatAppearancePrefsFontSize() {
        let small = ChatAppearancePrefs.size("Small")
        let medium = ChatAppearancePrefs.size("Medium")
        let large = ChatAppearancePrefs.size("Large")
        XCTAssertLessThan(small, medium)
        XCTAssertLessThan(medium, large)
        // Unknown falls back to medium-ish (~.body)
        let fallback = ChatAppearancePrefs.size("Garbage")
        XCTAssertEqual(fallback, medium,
                       "unknown size falls back to medium")
    }

    // MARK: - helper

    private func projName() -> String {
        "TestProject-\(UUID().uuidString.prefix(8))"
    }
}

// ISOLATION: see WindowPrefsTests' header comment.
final class ProviderSessionPickTests: XCTestCase {
    private var suiteName: String!
    private var isolatedDefaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-provider-session-pick-test-\(UUID().uuidString)"
        isolatedDefaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = isolatedDefaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        isolatedDefaults.removePersistentDomain(forName: suiteName)
        isolatedDefaults = nil
        super.tearDown()
    }

    func testQualifiedPickSurvivesReloadWithoutBecomingClaude() {
        let project = "provider-history-" + UUID().uuidString
        defer { ChatPickPrefs.setPick(.auto, for: project) }
        ChatPickPrefs.setPick(.providerResume("codex", "selected-thread"), for: project)
        XCTAssertEqual(ChatPickPrefs.pick(for: project), .providerResume("codex", "selected-thread"))
        ChatPickPrefs.setPick(.resume("legacy-thread"), for: project)
        XCTAssertEqual(ChatPickPrefs.pick(for: project), .resume("legacy-thread"))
    }

    func testLocalQualifiedPickSurvivesReload() {
        let project = "provider-history-local-" + UUID().uuidString
        defer { ChatPickPrefs.setPick(.auto, for: project) }
        ChatPickPrefs.setPick(.providerResume("local", "local-thread"), for: project)
        XCTAssertEqual(ChatPickPrefs.pick(for: project), .providerResume("local", "local-thread"))
    }

    func testSessionCacheIncludesProviderAndBackend() {
        let key = CommandemSessions.cacheKey(commandemPath: "/cli", project: "p", agent: "codex")
        XCTAssertNotEqual(key, CommandemSessions.cacheKey(commandemPath: "/cli", project: "p", agent: "claude"))
        XCTAssertNotEqual(key, CommandemSessions.cacheKey(commandemPath: "/other-cli", project: "p", agent: "codex"))
    }
}

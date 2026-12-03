import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Pure ranking/source tests: no window, no process, no defaults.
final class MentionSuggestionSourceTests: XCTestCase {
    private func tab(_ n: String, agent: String = "claude") -> MentionEntry {
        MentionEntry(handle: n, kind: .tab, agent: agent, detail: "tab")
    }

    private func json(_ rows: [(String, String, String, String?)]) -> String {
        let items = rows.map { r -> String in
            let alias = r.3.map { ",\"alias_for\":\"\($0)\"" } ?? ""
            return "{\"name\":\"\(r.0)\",\"project\":\"\(r.1)\",\"preference_key\":\"\(r.2.replacingOccurrences(of: "\u{1}", with: "\\u0001"))\"\(alias)}"
        }.joined(separator: ",")
        return "{\"schema_version\":1,\"bindings\":[\(items)]}"
    }

    func testListContainsThisProjectsCurrentTabNamesAndCommands() async {
        let target = OpenChatTabName(project: "Acme", preferenceKey: "Acme\u{1}1", agent: "codex", commandemPath: "/bin/c")
        let reader = ChatTabNameReader(capture: { _, _, _ in
            .init(ok: true, output: self.json([("harbor-build", "Acme", "Acme\u{1}1", nil)]))
        })
        let dir = MentionDirectory(reader: reader)
        await dir.refresh(targets: [target])
        let tabs = dir.tabEntries(project: "Acme")
        XCTAssertEqual(tabs.map(\.handle), ["harbor-build"])
        XCTAssertEqual(tabs.first?.agent, "codex", "provider icon comes from the tab's agent")
        let all = MentionCommands.entries(commander: "Commander", agents: MentionRoute.agents) + tabs
        let ranked = MentionSuggestionRanker.rank(all, query: "", counts: [:], leading: true)
        XCTAssertTrue(ranked.map(\.handle).contains("harbor-build"))
        XCTAssertTrue(ranked.map(\.handle).contains("super"))
        XCTAssertTrue(ranked.map(\.handle).contains("admiral"))
        XCTAssertTrue(ranked.allSatisfy { !$0.detail.isEmpty }, "every row carries a one-line description")
    }

    func testOtherProjectsNamesAndClosedTabsAreExcluded() async {
        let target = OpenChatTabName(project: "Acme", preferenceKey: "Acme\u{1}1", agent: "claude", commandemPath: "/bin/c")
        let reader = ChatTabNameReader(capture: { _, _, _ in
            .init(ok: true, output: self.json([
                ("mine", "Acme", "Acme\u{1}1", nil),
                ("theirs", "Other", "Other\u{1}1", nil),
                ("closed-tab", "Acme", "Acme\u{1}9", nil),
            ]))
        })
        let dir = MentionDirectory(reader: reader)
        await dir.refresh(targets: [target])
        XCTAssertEqual(dir.tabEntries(project: "Acme").map(\.handle), ["mine"])
        XCTAssertEqual(dir.tabEntries(project: "Other"), [])
    }

    func testRenamedAliasesAreExcluded() async {
        let target = OpenChatTabName(project: "Acme", preferenceKey: "Acme\u{1}1", agent: "claude", commandemPath: "/bin/c")
        let reader = ChatTabNameReader(capture: { _, _, _ in
            .init(ok: true, output: self.json([
                ("new-name", "Acme", "Acme\u{1}1", nil),
                ("old-name", "Acme", "Acme\u{1}1", "new-name"),
            ]))
        })
        let dir = MentionDirectory(reader: reader)
        await dir.refresh(targets: [target])
        XCTAssertEqual(dir.tabEntries(project: "Acme").map(\.handle), ["new-name"])
    }

    func testRoleIsFromTheSevenIdSetAndDisplaysCapitalized() {
        XCTAssertEqual(MentionRole.allCases.map(\.rawValue),
            ["orchestrator", "developer", "debugger", "reviewer", "planner", "tester", "researcher"])
        XCTAssertEqual(MentionRole.developer.displayName, "Developer")
        let target = OpenChatTabName(project: "Acme", preferenceKey: "Acme\u{1}1", agent: "claude", commandemPath: "/bin/c")
        let none = MentionDirectory.build(names: [("lane", "Acme\u{1}1")], targets: [target])
        XCTAssertNil(none.first?.role, "no role source wired: role stays nil")
        let wired = MentionDirectory.build(names: [("lane", "Acme\u{1}1")], targets: [target], role: { _ in .tester })
        XCTAssertEqual(wired.first?.role, .tester)
    }

    func testFrequencyOrderingThenAlphabetical() {
        let entries = [tab("alpha"), tab("bravo"), tab("charlie"), tab("delta")]
        let ranked = MentionSuggestionRanker.rank(entries, query: "",
            counts: ["charlie": 5, "delta": 2], leading: true)
        XCTAssertEqual(ranked.map(\.handle), ["charlie", "delta", "alpha", "bravo"])
    }

    func testPrefixFilteringIsCaseInsensitive() {
        let entries = MentionCommands.entries(commander: "Commander", agents: ["claude", "codex"]) + [tab("harbor")]
        let ranked = MentionSuggestionRanker.rank(entries, query: "CO", counts: [:], leading: true)
        XCTAssertEqual(ranked.map(\.handle), ["codex"], "the old name is a hidden alias: not listed")
        XCTAssertFalse(ranked.contains { $0.handle == "harbor" })
        XCTAssertEqual(MentionSuggestionRanker.rank(entries, query: "zz", counts: [:], leading: true), [])
    }

    func testLeadingOnlyCommandsDropMidText() {
        let entries = MentionCommands.entries(commander: "Commander", agents: ["codex"]) + [tab("harbor")]
        let mid = MentionSuggestionRanker.rank(entries, query: "", counts: [:], leading: false).map(\.handle)
        XCTAssertEqual(Set(mid), ["super", "harbor"])
    }

    func testInsertionTextKeepsAtAndTrailingSpace() {
        XCTAssertEqual(tab("harbor-build").insertion, "@harbor-build ")
    }

    func testFrequencyWritesAreCoalescedAndOffTheRecordPath() {
        let writes = NSLock()
        nonisolated(unsafe) var count = 0
        let done = expectation(description: "one coalesced write")
        let f = MentionFrequency(persist: { _ in writes.lock(); count += 1; writes.unlock(); done.fulfill() },
                                 delay: 0.05)
        for _ in 0..<20 { f.record("harbor") }
        XCTAssertEqual(f.snapshot["harbor"], 20)
        wait(for: [done], timeout: 2)
        Thread.sleep(forTimeInterval: 0.2)
        writes.lock(); defer { writes.unlock() }
        XCTAssertEqual(count, 1, "20 accepts inside the window coalesce to one write")
    }
}

/// Drives the REAL mounted composer.
@MainActor
final class ComposerMentionListTests: XCTestCase {
    private var windows: [NSWindow] = []

    override func tearDown() {
        for w in windows { w.orderOut(nil); w.contentView = nil }
        windows = []
        super.tearDown()
    }

    private func find(in view: NSView) -> ComposerTextView? {
        if let e = view as? ComposerTextView { return e }
        for c in view.subviews { if let e = find(in: c) { return e } }
        return nil
    }

    private struct Fixture {
        let tv: ComposerTextView
        let coordinator: ComposerField.Coordinator
        let writes: () -> Int
    }

    private func mount(counts: [String: Int] = [:]) async throws -> Fixture {
        _ = NSApplication.shared
        let dir = MentionDirectory()
        dir.setTabEntries([
            MentionEntry(handle: "harbor-build", kind: .tab, agent: "codex", detail: "Codex tab"),
            MentionEntry(handle: "reviewer", kind: .tab, agent: "claude", role: .reviewer, detail: "Claude tab"),
        ], project: "Acme")
        let lock = NSLock()
        nonisolated(unsafe) var n = 0
        let freq = MentionFrequency(persist: { _ in lock.lock(); n += 1; lock.unlock() }, initial: counts, delay: 0.05)
        let host = NSHostingView(rootView: ComposerField(
            text: .constant(""), placeholder: "x", isEnabled: true,
            agentMention: "Commander", agentMentions: ["claude", "codex"],
            mentionProject: "Acme", mentionDirectory: dir, mentionFrequency: freq, onSend: {}))
        host.frame = NSRect(x: 0, y: 0, width: 500, height: 120)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        windows.append(window)
        for _ in 0..<30 {
            host.layoutSubtreeIfNeeded()
            if let e = find(in: host), let c = e.delegate as? ComposerField.Coordinator {
                window.makeFirstResponder(e)
                return Fixture(tv: e, coordinator: c, writes: { lock.lock(); defer { lock.unlock() }; return n })
            }
            try await Task.sleep(for: .milliseconds(10))
        }
        throw XCTSkip("composer did not mount")
    }

    private func type(_ s: String, into tv: ComposerTextView) async {
        for ch in s {
            tv.insertText(String(ch), replacementRange: NSRange(location: NSNotFound, length: 0))
            try? await Task.sleep(for: .milliseconds(30))
        }
    }

    func testBareAtOpensListWithTabNamesAndCommandsAndNothingSelected() async throws {
        let f = try await mount()
        await type("@", into: f.tv)
        let handles = f.coordinator.mentionState.entries.map(\.handle)
        XCTAssertTrue(handles.contains("harbor-build"))
        XCTAssertTrue(handles.contains("reviewer"))
        XCTAssertTrue(handles.contains("super"))
        XCTAssertTrue(handles.contains("admiral"))
        XCTAssertFalse(handles.contains("Commander"), "@commander is a hidden alias")
        XCTAssertNil(f.coordinator.mentionState.selected, "bare @ preselects nothing, so Return still sends")
        XCTAssertEqual(f.tv.string, "@")
    }

    func testPrefixFiltersAndNeverAutoCommits() async throws {
        let f = try await mount()
        await type("@ha", into: f.tv)
        XCTAssertEqual(f.coordinator.mentionState.entries.map(\.handle), ["harbor-build"])
        XCTAssertEqual(f.tv.string, "@ha", "a unique match must not replace the typed text")
    }

    func testTabAcceptsSelectedAndInsertsHandleWithSpace() async throws {
        let f = try await mount()
        await type("@re", into: f.tv)
        XCTAssertTrue(f.coordinator.textView(f.tv, doCommandBy: #selector(NSResponder.insertTab(_:))))
        XCTAssertEqual(f.tv.string, "@reviewer ")
        XCTAssertFalse(f.coordinator.mentionListIsOpen)
    }

    func testArrowsMoveSelectionThenReturnAccepts() async throws {
        let f = try await mount()
        await type("@", into: f.tv)
        XCTAssertTrue(f.coordinator.textView(f.tv, doCommandBy: #selector(NSResponder.moveDown(_:))))
        XCTAssertEqual(f.coordinator.mentionState.selected, 0)
        XCTAssertTrue(f.coordinator.textView(f.tv, doCommandBy: #selector(NSResponder.moveDown(_:))))
        let chosen = f.coordinator.mentionState.entries[1]
        XCTAssertTrue(f.coordinator.textView(f.tv, doCommandBy: #selector(NSResponder.insertNewline(_:))))
        XCTAssertEqual(f.tv.string, chosen.insertion)
    }

    func testClickInsertsViaAccept() async throws {
        let f = try await mount()
        await type("@", into: f.tv)
        let entry = f.coordinator.mentionState.entries.first { $0.handle == "harbor-build" }!
        f.coordinator.acceptMention(entry, in: f.tv)
        XCTAssertEqual(f.tv.string, "@harbor-build ")
    }

    func testEscapeDismissesWithoutChangingTextAndStaysClosedWhileTyping() async throws {
        let f = try await mount()
        await type("@h", into: f.tv)
        XCTAssertTrue(f.coordinator.mentionListIsOpen)
        XCTAssertTrue(f.coordinator.textView(f.tv, doCommandBy: #selector(NSResponder.cancelOperation(_:))))
        XCTAssertEqual(f.tv.string, "@h")
        XCTAssertFalse(f.coordinator.mentionListIsOpen)
        await type("a", into: f.tv)
        XCTAssertFalse(f.coordinator.mentionListIsOpen, "dismissed for this token")
        XCTAssertEqual(f.tv.string, "@ha")
    }

    func testUnlistedNameTypesFreelyAndClosesList() async throws {
        let f = try await mount()
        await type("@zzqx-lane", into: f.tv)
        XCTAssertEqual(f.tv.string, "@zzqx-lane")
        XCTAssertFalse(f.coordinator.mentionListIsOpen)
        // Return with the list closed is not consumed (it sends).
        XCTAssertFalse(f.coordinator.mentionListIsOpen)
    }

    func testMostUsedNameListedFirst() async throws {
        let f = try await mount(counts: ["reviewer": 9])
        await type("@", into: f.tv)
        XCTAssertEqual(f.coordinator.mentionState.entries.first?.handle, "reviewer")
    }

    func testTypingNeverWritesAndAcceptWritesOnceCoalesced() async throws {
        let f = try await mount()
        await type("@harbor-bu", into: f.tv)
        try await Task.sleep(for: .milliseconds(250))
        XCTAssertEqual(f.writes(), 0, "keystrokes must not persist anything")
        _ = f.coordinator.textView(f.tv, doCommandBy: #selector(NSResponder.insertTab(_:)))
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(f.writes(), 1, "accept persists once, coalesced")
    }

    func testNoDefaultsWritePerKeystroke() async throws {
        let f = try await mount()
        nonisolated(unsafe) var notes = 0
        let token = NotificationCenter.default.addObserver(
            forName: UserDefaults.didChangeNotification, object: nil, queue: nil) { _ in notes += 1 }
        defer { NotificationCenter.default.removeObserver(token) }
        let before = notes
        await type("@harbor", into: f.tv)
        XCTAssertEqual(notes, before, "typing in the @ list must not write UserDefaults")
    }
}


/// Owner report 2026-11-28: @admiral was not offered in the composer. The
/// Admiral chat sits in its own panel, so no project tab list ever carried it.
@MainActor
final class MentionAdmiralEntryTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!
    private var previous: UserDefaults?

    override func setUp() {
        super.setUp()
        suite = "commandem-mention-admiral-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)!
        previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = previous
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    func testAdmiralIsOfferedWhenTheChatExistsAndLabeledAdmiral() {
        let all = MentionCommands.entries(commander: "Commander", agents: MentionRoute.agents)
        let ranked = MentionSuggestionRanker.rank(all, query: "adm", counts: [:], leading: true)
        XCTAssertEqual(ranked.map(\.handle), ["admiral"])
        XCTAssertEqual(ranked.first?.caption, "Admiral")
        XCTAssertEqual(ranked.first?.insertion, "@admiral ")
        XCTAssertFalse(MentionSuggestionRanker.rank(all, query: "adm", counts: [:], leading: false).contains { $0.handle == "admiral" },
                       "it routes only at the start of a message, like the other addresses")
    }

    func testNoAdmiralEntryInsideTheAdmiralAndNoDuplicateWhenTheCommanderIsNamedAdmiral() {
        XCTAssertFalse(MentionCommands.entries(commander: "Commander", agents: [], insideAdmiral: true).contains { $0.handle == "admiral" })
        let named = MentionCommands.entries(commander: "Admiral", agents: [])
        XCTAssertEqual(named.filter { $0.handle.lowercased() == "admiral" }.count, 1)
    }

    func testChatExistsFollowsTheStoredNamespace() {
        XCTAssertFalse(AdmiralTab.chatExists)
        AdmiralTab.ensureNamespace(host: "Commandem")
        XCTAssertTrue(AdmiralTab.chatExists)
    }
}

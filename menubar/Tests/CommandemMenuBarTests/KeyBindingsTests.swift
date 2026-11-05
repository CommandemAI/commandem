import XCTest
@testable import CommandemMenuBar

// ISOLATION: KeyBindingsPrefs/KBCommandPrefs have no injectable `defaults`
// parameter -- routed through TestPrefsOverride into a per-test isolated
// suite instead of racing other `swift test` processes on the real, shared
// defaults domain (these are GLOBAL keys, e.g. .ackSelected's
// own shortcut, not per-project).
final class KeyBindingsTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-key-bindings-test-\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    func testSerializeParseRoundTrip() {
        let b = KeyBinding(key: "d", cmd: true, opt: true)
        XCTAssertEqual(b.serialized, "cmd+opt+d")
        let parsed = KeyBinding.parse(b.serialized)
        XCTAssertEqual(parsed, b)
    }

    func testParseHandlesAllModifiers() {
        let b = KeyBinding.parse("cmd+opt+ctrl+shift+x")
        XCTAssertEqual(b, KeyBinding(key: "x", cmd: true, opt: true, ctrl: true, shift: true))
    }

    func testParseRejectsEmpty() {
        XCTAssertNil(KeyBinding.parse(""))
        XCTAssertNil(KeyBinding.parse("cmd+"))
    }

    func testDisplayGlyphs() {
        XCTAssertEqual(KeyBinding(key: "o", cmd: true).display, "⌘O")
        XCTAssertEqual(KeyBinding(key: "return", cmd: true).display, "⌘⏎")
        XCTAssertEqual(KeyBinding(key: "d", cmd: true, shift: true).display, "⇧⌘D")
    }

    func testHasModifierFlagsBareKeys() {
        XCTAssertFalse(KeyBinding(key: "j").hasModifier)
        XCTAssertTrue(KeyBinding(key: "j", ctrl: true).hasModifier)
    }

    func testDefaultsAreModifierGuarded() {
        // Every default must carry a modifier so it can't fire while
        // typing in a text field.
        for a in KBAction.allCases {
            XCTAssertTrue(a.defaultBinding.hasModifier, "\(a.rawValue) default has no modifier")
        }
    }

    func testPrefsFallBackToDefaultWhenUnset() {
        // With nothing stored, the binding is the action's default.
        defaults.removeObject(forKey: KeyBindingsPrefs.storeKey(.ackSelected))
        XCTAssertEqual(KeyBindingsPrefs.binding(for: .ackSelected), KBAction.ackSelected.defaultBinding)
    }

    func testEveryCommandDefaultUsesAModifier() {
        for action in KBCommandAction.all {
            if let binding = action.defaultBinding {
                XCTAssertTrue(binding.hasModifier, "\(action.id) default has no modifier")
            }
        }
    }

    func testUnassignedCommandCanBeEnabledDisabledAndReset() {
        let action = try! XCTUnwrap(KBCommandAction.palette.first { $0.id == "usage" })
        let key = KBCommandPrefs.storeKey(action)
        defaults.removeObject(forKey: key)
        XCTAssertNil(KBCommandPrefs.binding(for: action))
        let assigned = KeyBinding(key: "u", cmd: true, opt: true)
        KBCommandPrefs.set(assigned, for: action)
        XCTAssertEqual(KBCommandPrefs.binding(for: action), assigned)
        KBCommandPrefs.set(nil, for: action)
        XCTAssertNil(KBCommandPrefs.binding(for: action))
        KBCommandPrefs.reset(action)
        XCTAssertNil(KBCommandPrefs.binding(for: action))
    }

    func testAllDetailTabsHaveShortcutEntries() {
        // Every destination, once, in toolbar order (not enum order).
        XCTAssertEqual(KBCommandAction.tabs.map(\.command),
                       ToolbarShortcuts.menuOrder.map { "tab:\($0.rawValue)" })
        XCTAssertEqual(Set(KBCommandAction.tabs.map(\.command)),
                       Set(ProjectDetailView.Tab.allCases.map { "tab:\($0.rawValue)" }))
        XCTAssertEqual(KBCommandAction.tabs.count, ProjectDetailView.Tab.allCases.count)
    }

    private func tabAction(_ raw: String) -> KBCommandAction? {
        KBCommandAction.tabs.first { $0.id == "tab\(raw)" }
    }

    // CHANGED 2026-11-05 (seven direct buttons): a plain group's digit still sits
    // on its first tab; Plan, Monitor and Review carry theirs on a
    // `section<Title>` action, because Plan and Review both start on Roadmap.
    func testDefaultDigitMapFollowsToolbarGroups() {
        for (index, group) in ProjectTabBar.groups.enumerated() {
            let first = group.tabs[0]
            let expected = KeyBinding(key: String(index + 1), cmd: true)
            if let section = group.section {
                let action = try! XCTUnwrap(KBCommandAction.sections.first { $0.id == "section\(section.title)" })
                XCTAssertEqual(action.defaultBinding, expected, group.title)
                XCTAssertEqual(action.command, "section:\(section.title.lowercased())")
                XCTAssertNil(tabAction(first.rawValue)?.defaultBinding,
                             "\(group.title): its first tab carries no digit (a section action does)")
            } else {
                let action = try! XCTUnwrap(tabAction(first.rawValue))
                XCTAssertEqual(action.defaultBinding, expected, group.title)
            }
            // Non-first members have no default.
            for t in group.tabs.dropFirst() { XCTAssertNil(tabAction(t.rawValue)?.defaultBinding, t.rawValue) }
        }
        let digits = (KBCommandAction.tabs + KBCommandAction.sections).compactMap { $0.defaultBinding?.key }
        XCTAssertFalse(digits.contains("9"), "Cmd-9 is unassigned by default")
        XCTAssertFalse(digits.contains("8"), "Cmd-8 is unassigned by default")
        XCTAssertEqual(digits.sorted(), ["1", "2", "3", "4", "5", "6", "7"])
        XCTAssertEqual(digits.count, Set(digits).count, "a digit is bound to one action only")
        // Old index-based defaults are gone: Search was Cmd-3, Diff Cmd-4.
        XCTAssertNil(tabAction("Search")?.defaultBinding)
        XCTAssertNil(tabAction("Diff")?.defaultBinding)
        // Tabs that left the toolbar menus keep a Tab-menu/palette entry but no digit.
        for raw in ["Config", "Stats", "History", "Activity", "Log", "Graph", "Actions", "Board", "Roadmap"] {
            XCTAssertNotNil(tabAction(raw), raw)
            XCTAssertNil(tabAction(raw)?.defaultBinding, raw)
        }
    }

    func testCmd5To7DoNotCollideWithAnyOtherDefaultBinding() {
        for key in ["5", "6", "7"] {
            let claimants = KBCommandAction.all.filter {
                $0.defaultBinding == KeyBinding(key: key, cmd: true)
            }.map(\.id)
            XCTAssertEqual(claimants.count, 1, "Cmd-\(key) is claimed by exactly one action: \(claimants)")
            for a in KBAction.allCases {
                XCTAssertNotEqual(a.defaultBinding, KeyBinding(key: key, cmd: true), "\(a)")
            }
        }
        XCTAssertEqual(KBCommandAction.sections.map(\.defaultBinding?.display), ["⌘3", "⌘4", "⌘5"])
        XCTAssertEqual(tabAction("Files")?.defaultBinding?.display, "⌘6")
        XCTAssertEqual(tabAction("Shell")?.defaultBinding?.display, "⌘7")
    }

    func testHelpSummaryComesFromTheGroupTable() {
        let summary = ToolbarShortcuts.helpSummary
        for (i, g) in ProjectTabBar.groups.prefix(8).enumerated() {
            XCTAssertTrue(summary.contains("\(g.title) ⌘\(i + 1)"))
        }
        XCTAssertEqual(summary, "Chat ⌘1, Overview ⌘2, Plan ⌘3, Monitor ⌘4, Review ⌘5, Code ⌘6, Terminal ⌘7")
    }

    func testCustomizedTabBindingsSurviveTheDefaultChange() {
        // Storage keys are tab<RawValue>: a binding saved before the move still applies.
        let search = try! XCTUnwrap(tabAction("Search"))
        XCTAssertEqual(KBCommandPrefs.storeKey(search), "commandem.kb.command.tabSearch")
        let custom = KeyBinding(key: "3", cmd: true, opt: true)
        KBCommandPrefs.set(custom, for: search)
        XCTAssertEqual(KBCommandPrefs.binding(for: search), custom)
        // An explicit "cleared" stays cleared even where a new default exists.
        let shell = try! XCTUnwrap(tabAction("Shell"))
        KBCommandPrefs.set(nil, for: shell)
        XCTAssertNil(KBCommandPrefs.binding(for: shell))
        KBCommandPrefs.reset(shell)
        XCTAssertEqual(KBCommandPrefs.binding(for: shell), KeyBinding(key: "7", cmd: true))  // was 4 before the seven-button bar
        // Raw values (the persisted identifiers) did not change.
        XCTAssertEqual(ProjectDetailView.Tab.shell.rawValue, "Shell")
        XCTAssertEqual(ProjectDetailView.Tab.board.rawValue, "Board")
        XCTAssertEqual(ProjectDetailView.Tab.actions.rawValue, "Actions")
    }

    func testDisplayNames() {
        XCTAssertEqual(ProjectDetailView.Tab.board.displayName, "Messages")
        XCTAssertEqual(ProjectDetailView.Tab.shell.displayName, "Terminal")
        XCTAssertEqual(ProjectDetailView.Tab.activity.displayName, "Checks")
        XCTAssertEqual(ProjectDetailView.Tab.activity.rawValue, "Activity")
        XCTAssertEqual(tabAction("Board")?.title, "Open Messages tab")
        XCTAssertEqual(tabAction("Shell")?.title, "Open Terminal tab")
        XCTAssertEqual(KBCommandAction.palette.first { $0.id == "roadmapBoard" }?.title, "Plan")
        XCTAssertEqual(KBCommandAction.palette.first { $0.id == "roadmapBoard" }?.command, "roadmapBoard")
    }

    func testCycleOrderFollowsVisibleToolbarOrder() {
        let all = ToolbarShortcuts.cycleOrder(hiddenRaw: "", orderRaw: "")
        // Roadmap sits in Plan and Review: it appears once, at its first position.
        var seen = Set<ProjectDetailView.Tab>()
        XCTAssertEqual(all, ProjectTabBar.groups.flatMap(\.tabs).filter { seen.insert($0).inserted })
        XCTAssertEqual(all.count, Set(all).count)
        // Hidden tabs are skipped.
        let hidden = ToolbarShortcuts.cycleOrder(hiddenRaw: "Search\nLog", orderRaw: "")
        XCTAssertFalse(hidden.contains(.search))
        XCTAssertFalse(hidden.contains(.log))
        // A saved group order is honored.
        let titles = ProjectTabBar.groups.map(\.title)
        let reversed = titles.reversed().joined(separator: "\n")
        let rev = ToolbarShortcuts.cycleOrder(hiddenRaw: "", orderRaw: reversed)
        XCTAssertEqual(rev.first, ProjectTabBar.groups.last?.tabs.first)
        // The enum order differs from the toolbar order (the bug this fixes).
        XCTAssertNotEqual(all, ProjectDetailView.Tab.allCases)
    }

    func testTabMenuAndPlanMenuItemInTheAppCommands() throws {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/CommandemApp.swift")
        let src = try String(contentsOf: url, encoding: .utf8)
        XCTAssertTrue(src.contains("ForEach(ToolbarShortcuts.menuOrder"))
        XCTAssertTrue(src.contains(#"Button("Plan…") { run("roadmapBoard") }"#))
        XCTAssertFalse(src.contains("Roadmap Board…"))
        XCTAssertFalse(src.contains(#"Button("Shell")"#))
    }

    func testShortcutHintForUnknownCommandIDReturnsNil() {
        XCTAssertNil(KBShortcutHint.display(forCommandID: "not-a-real-command"))
    }

    func testShortcutHintForUnassignedCommandReturnsSentinel() {
        let action = try! XCTUnwrap(KBCommandAction.palette.first { $0.id == "usage" })
        let key = KBCommandPrefs.storeKey(action)
        defaults.removeObject(forKey: key)
        defer { defaults.removeObject(forKey: key) }
        XCTAssertEqual(KBShortcutHint.display(forCommandID: action.id), KBShortcutHint.unassigned)
    }

    func testShortcutHintForAssignedCommandReturnsItsGlyph() {
        let action = try! XCTUnwrap(KBCommandAction.palette.first { $0.id == "usage" })
        let key = KBCommandPrefs.storeKey(action)
        defer { defaults.removeObject(forKey: key) }
        let binding = KeyBinding(key: "u", cmd: true, opt: true)
        KBCommandPrefs.set(binding, for: action)
        XCTAssertEqual(KBShortcutHint.display(forCommandID: action.id), binding.display)
    }

    func testShortcutHintForUnknownActionIDReturnsNil() {
        XCTAssertNil(KBShortcutHint.display(forActionID: "not-a-real-action"))
    }

    func testShortcutHintForActionIDReturnsItsCurrentBinding() {
        let key = KeyBindingsPrefs.storeKey(.ackSelected)
        defaults.removeObject(forKey: key)
        defer { defaults.removeObject(forKey: key) }
        XCTAssertEqual(KBShortcutHint.display(forActionID: KBAction.ackSelected.rawValue),
                       KBAction.ackSelected.defaultBinding.display)
    }
}

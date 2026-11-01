import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChromeContextMenuTests: XCTestCase {
    private func invoke(_ item: NSMenuItem) throws {
        let target = try XCTUnwrap(item.target as? NSObject)
        let action = try XCTUnwrap(item.action)
        XCTAssertTrue(target.responds(to: action))
        _ = target.perform(action, with: item)
    }

    // Override the effects, not validation. These fixture instances never
    // call startProcess, the general clipboard, or the owner's TerminalRegistry.
    private final class SpyTerminal: CommandemTerminalMenuView {
        var copies: [String] = []
        var pasteCalls = 0
        var findTags: [Int] = []
        override func copy(_ sender: Any) { copies.append(getSelection() ?? "") }
        override func paste(_ sender: Any) { pasteCalls += 1 }
        override func performTextFinderAction(_ sender: Any?) {
            findTags.append((sender as? NSMenuItem)?.tag ?? -1)
        }
    }

    private func withTerminal(_ body: (SpyTerminal, NSWindow) throws -> Void) throws {
        let _ = NSApplication.shared
        let view = SpyTerminal(frame: NSRect(x: 0, y: 0, width: 640, height: 300))
        let window = NSWindow(contentRect: view.frame, styleMask: .borderless,
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = view
        view.contextMenuIsCurrent = { true }
        defer { window.contentView = nil; window.close() }
        XCTAssertFalse(window.isVisible)
        XCTAssertFalse(view.process.running, "fixture must never start a terminal process")
        try body(view, window)
        XCTAssertFalse(view.process.running)
    }

    private func requestMenu(_ view: SpyTerminal, window: NSWindow) throws -> NSMenu {
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown,
            location: NSPoint(x: 10, y: 10), modifierFlags: [], timestamp: 0,
            windowNumber: window.windowNumber, context: nil, eventNumber: 1,
            clickCount: 1, pressure: 1))
        return try XCTUnwrap(view.menu(for: event))
    }

    func testProductionTerminalMenuUsesVendorSelectionValidationAndDoesNotDispatch() throws {
        try withTerminal { view, window in
            let empty = try requestMenu(view, window: window)
            let copyID = NSUserInterfaceItemIdentifier(TerminalMenuActionID.copy.menuIdentifier)
            XCTAssertFalse(try XCTUnwrap(empty.items.first { $0.identifier == copyID }).isEnabled)
            view.feed(text: "synthetic terminal selection")
            view.selectAll(nil)
            let selection = view.getSelection()
            XCTAssertTrue(selection?.contains("synthetic terminal selection") == true,
                          "INSTRUMENT_INVALID unless the real vendor selection received fixture text")
            let selected = try requestMenu(view, window: window)
            XCTAssertTrue(try XCTUnwrap(selected.items.first { $0.identifier == copyID }).isEnabled,
                          "opposed nonempty selection must enable Copy through vendor validation")
            XCTAssertEqual(view.getSelection(), selection, "construction must preserve native selection")
            XCTAssertEqual(view.copies, [])
            XCTAssertEqual(view.pasteCalls, 0)
            XCTAssertEqual(view.findTags, [])
        }
    }

    func testTerminalAugmentationPreservesNativeRowsAndAvoidsDuplicatesAcrossRequests() throws {
        try withTerminal { view, _ in
            let inherited = NSMenu()
            inherited.autoenablesItems = true
            let nativeCopy = NSMenuItem(title: "Native copy sentinel", action: NSSelectorFromString("copy:"), keyEquivalent: "c")
            let services = NSMenuItem(title: "Services sentinel", action: nil, keyEquivalent: "")
            let servicesMenu = NSMenu()
            services.submenu = servicesMenu
            let next = NSMenuItem(title: "Find next sentinel", action: #selector(NSResponder.performTextFinderAction(_:)), keyEquivalent: "")
            next.tag = NSTextFinder.Action.nextMatch.rawValue
            inherited.addItem(nativeCopy); inherited.addItem(services); inherited.addItem(next)
            let result = view.augmentContextMenu(inherited)
            XCTAssertTrue(result === inherited)
            XCTAssertTrue(result.items[0] === nativeCopy)
            XCTAssertTrue(result.items[1] === services)
            XCTAssertTrue(services.submenu === servicesMenu)
            XCTAssertTrue(result.autoenablesItems)
            XCTAssertNil(nativeCopy.target)
            XCTAssertEqual(nativeCopy.keyEquivalent, "c")
            XCTAssertFalse(result.items.contains { $0.identifier?.rawValue == TerminalMenuActionID.copy.menuIdentifier })
            XCTAssertTrue(result.items.contains { $0.identifier?.rawValue == TerminalMenuActionID.find.menuIdentifier },
                          "Find Next and Show Find have distinct responder tags")
            let before = result.items.count
            _ = view.augmentContextMenu(result)
            XCTAssertEqual(result.items.count, before)
            XCTAssertEqual(result.items.filter { $0.identifier?.rawValue == "terminal.menu.separator" }.count, 1)
        }
    }

    func testTerminalRetainedMenuRevalidatesSelectionAndExactCurrentViewBeforeEffect() throws {
        try withTerminal { view, window in
            var current = true
            view.contextMenuIsCurrent = { current }
            view.feed(text: "synthetic copy target")
            view.selectAll(nil)
            let menu = try requestMenu(view, window: window)
            func row(_ id: TerminalMenuActionID) throws -> NSMenuItem {
                try XCTUnwrap(menu.items.first { $0.identifier?.rawValue == id.menuIdentifier })
            }
            let copy = try row(.copy)
            view.selectNone()
            try invoke(copy)
            XCTAssertEqual(view.copies, [], "retained enabled snapshot cannot bypass current selection validation")
            view.selectAll(nil)
            try invoke(copy)
            XCTAssertEqual(view.copies.count, 1, "current selected fixture must show the guard can admit")
            XCTAssertTrue(view.copies[0].contains("synthetic copy target"))
            try invoke(row(.paste))
            try invoke(row(.find))
            XCTAssertEqual(view.pasteCalls, 1)
            XCTAssertEqual(view.findTags, [NSTextFinder.Action.showFindInterface.rawValue])
            current = false
            try invoke(copy)
            try invoke(row(.paste))
            try invoke(row(.find))
            XCTAssertEqual(view.copies.count, 1)
            XCTAssertEqual(view.pasteCalls, 1)
            XCTAssertEqual(view.findTags.count, 1, "stale exact view must reject every retained app command")
        }
    }

    func testTerminalLazyTriggerBuildsOnlyOnExplicitMenuRequest() throws {
        try withTerminal { view, _ in
            var builds = 0
            let build: () -> [DeferredMenu.Item] = {
                builds += 1
                return ContextMenuPresentation.deferredItems(view.contextMenuEntries())
            }
            let coordinator = DeferredMenu.Coordinator(items: build, contextItems: build)
            XCTAssertEqual(builds, 0)
            XCTAssertEqual(view.pasteCalls, 0)
            let menu = try XCTUnwrap(coordinator.makeContextMenu())
            XCTAssertEqual(builds, 1)
            XCTAssertEqual(view.pasteCalls, 0)
            try invoke(menu.items[1])
            XCTAssertEqual(view.pasteCalls, 1, "only explicit selection reaches the synthetic effect")
        }
    }

    func testDiffMenuReflectsCanonicalModesAndDispatchesOnlySelectedSetters() throws {
        let model = CommandemDiff() // lastDir is nil; no refresh can be triggered.
        model.mode = .staged; model.displayMode = .split
        var modeCalls = 0, displayCalls = 0, filters = 0
        let entries = DiffMenuActions.entries(mode: model.mode, display: model.displayMode,
            setMode: { modeCalls += 1; model.mode = $0 },
            setDisplay: { displayCalls += 1; model.displayMode = $0 },
            filterPaths: { filters += 1 })
        let menu = ContextMenuPresentation.nativeMenu(entries)
        let comparisons = try XCTUnwrap(menu.items[0].submenu)
        let displays = try XCTUnwrap(menu.items[1].submenu)
        XCTAssertEqual(comparisons.items.map(\.state), [.off, .on, .off])
        XCTAssertEqual(displays.items.map(\.state), [.off, .on])
        XCTAssertEqual(modeCalls + displayCalls + filters, 0)
        try invoke(comparisons.items[0])
        XCTAssertEqual(model.mode, .worktree)
        XCTAssertEqual(modeCalls, 1)
        let coordinator = DeferredMenu.Coordinator(items: {
            ContextMenuPresentation.deferredItems(entries)
        }, contextItems: nil)
        let deferred = coordinator.makePrimaryMenu()
        try invoke(try XCTUnwrap(deferred.items[1].submenu).items[0])
        try invoke(deferred.items[3])
        XCTAssertEqual(model.displayMode, .unified)
        XCTAssertEqual(displayCalls, 1)
        XCTAssertEqual(filters, 1)
        XCTAssertEqual(model.output, "")
        XCTAssertEqual(model.rawOutput, "")
        XCTAssertFalse(model.loading)
    }

    func testInboxActionsMatchFocusedBarPolicyAcrossKinds() {
        let expected: [(String, [InboxMenuActionID], [String], InboxMenuActionID)] = [
            ("approval", [.deny, .allow], ["Deny", "Allow"], .allow),
            ("plan", [.approveRun], ["Approve run"], .approveRun),
            ("review", [.openProject, .openPR], ["Open project", "Open PR"], .openPR),
            ("killed", [.openProject, .reviewChanges], ["Open project", "Review changes"], .reviewChanges),
            ("run", [.openProject, .reviewChanges], ["Open project", "Review changes"], .reviewChanges),
            ("unknown", [.openProject], ["Open project"], .openProject)
        ]
        var dispatched: [InboxMenuActionID] = []
        for (kind, ids, labels, primary) in expected {
            let actions = InboxFocusedActions.actions(kind: kind, isCurrent: { true }, perform: { dispatched.append($0) })
            XCTAssertEqual(actions.map { $0.action.id }, ids)
            XCTAssertEqual(actions.map { $0.action.title }, labels)
            XCTAssertEqual(actions.filter(\.prominent).map { $0.action.id }, [primary])
            XCTAssertEqual(actions.filter(\.destructive).map { $0.action.id }, kind == "approval" ? [.deny] : [])
        }
        XCTAssertEqual(dispatched, [], "policy construction must never approve, open or refresh")
    }

    func testInboxLazyMenuAndStaleObservationGuardHaveOpposedControls() throws {
        var builds = 0
        var focusedObservation = "synthetic original observation"
        let captured = focusedObservation
        var calls: [InboxMenuActionID] = []
        let coordinator = DeferredMenu.Coordinator(items: { [] }, contextItems: {
            builds += 1
            let actions = InboxFocusedActions.actions(kind: "approval", isCurrent: {
                focusedObservation == captured
            }, perform: { calls.append($0) })
            return ContextMenuPresentation.deferredItems(actions.map { .action($0.action) })
        })
        XCTAssertEqual(builds, 0)
        let menu = try XCTUnwrap(coordinator.makeContextMenu())
        XCTAssertEqual(builds, 1)
        XCTAssertEqual(calls, [])
        focusedObservation = "synthetic changed observation"
        try invoke(menu.items[1])
        XCTAssertEqual(calls, [], "stale menu cannot approve the replacement/focused observation")
        focusedObservation = captured
        try invoke(menu.items[1])
        XCTAssertEqual(calls, [.allow], "same target must demonstrate that valid selection can dispatch")
        focusedObservation = "synthetic changed observation"
        let stale = InboxFocusedActions.actions(kind: "approval", isCurrent: { focusedObservation == captured },
                                                perform: { calls.append($0) })
        XCTAssertTrue(stale.allSatisfy { !$0.action.isEnabled && $0.action.disabledReason != nil })
        stale[1].action.perform()
        XCTAssertEqual(calls, [.allow])
    }
}

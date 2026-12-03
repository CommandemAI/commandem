import AppKit
import XCTest
@testable import CommandemMenuBar

/// Presentation controls use inert canonical callback recorders. They perform
/// no editor launch, clipboard write, path lookup, session fetch or input.
/// Captured-target tests establish closure binding only; production owner
/// admission/freshness and row wiring require separate integration evidence.
@MainActor
final class SurfaceContextMenuTests: XCTestCase {
    private func leaves<ID: ContextMenuActionID>(_ entries: [ContextMenuEntry<ID>]) -> [ContextMenuAction<ID>] {
        entries.flatMap { entry in
            switch entry {
            case .action(let action): return [action]
            case .submenu(_, let children): return leaves(children)
            case .separator: return []
            }
        }
    }

    private func invoke(_ item: NSMenuItem) throws {
        let target = try XCTUnwrap(item.target as? NSObject)
        let action = try XCTUnwrap(item.action)
        XCTAssertTrue(target.responds(to: action))
        _ = target.perform(action, with: item)
    }

    func testFileAndSidebarKeepExactLegacyLabelsOrderAndTypedActionIdentity() throws {
        let expected: [FileContextMenu.Action] = [.openInVSCode, .revealInFinder, .copyPath]
        for surface in [FileContextMenu.Surface.files] {
            var calls: [FileContextMenu.Action] = []
            let entries = FileContextMenu.entries(for: surface) { calls.append($0) }
            let actions = leaves(entries)
            XCTAssertEqual(actions.map(\.id), expected)
            XCTAssertEqual(actions.map(\.title), ["Open in VS Code", "Reveal in Finder", "Copy Path"])
            XCTAssertEqual(entries.count, 3, "no fabricated submenu, export, relative-path or destructive row")
            XCTAssertEqual(Set(actions.map { $0.id.menuIdentifier }).count, expected.count)
            XCTAssertEqual(calls, [], "construction must not invoke any canonical operation")
            actions.forEach { $0.perform() }
            XCTAssertEqual(calls, expected)
            let menu = ContextMenuPresentation.nativeMenu(entries)
            XCTAssertEqual(menu.items.map { $0.identifier?.rawValue }, expected.map { Optional($0.menuIdentifier) })
            for item in menu.items { try invoke(item) }
            XCTAssertEqual(calls, expected + expected, "native selection keeps each supplied operation")
        }
    }

    func testSearchKeepsPathLineAndMatchActionsDistinctAndMatchesTheFileMenuLabelsAndOrder() throws {
        let expected: [FileContextMenu.Action] = [.openInVSCode, .revealInFinder, .copyPath, .copyPathLine, .copyMatchText]
        var calls: [FileContextMenu.Action] = []
        let entries = FileContextMenu.entries(for: .searchResult) { calls.append($0) }
        let actions = leaves(entries)
        XCTAssertEqual(actions.map(\.id), expected)
        XCTAssertEqual(actions.map(\.title), ["Open in VS Code", "Reveal in Finder", "Copy Path", "Copy Path:Line", "Copy Match Text"],
                       "same first three rows, labels and order as the Files and sidebar menus")
        let menu = ContextMenuPresentation.nativeMenu(entries)
        XCTAssertEqual(calls, [], "building real native adapters must not perform the operations")
        for item in menu.items { try invoke(item) }
        XCTAssertEqual(calls, expected)
        XCTAssertNotEqual(actions[2].id.menuIdentifier, actions[3].id.menuIdentifier)
        XCTAssertNotEqual(actions[3].id.menuIdentifier, actions[4].id.menuIdentifier)
        XCTAssertEqual(Set(FileContextMenu.Action.allCases),
                       Set(expected + [.newFile, .newFolder, .rename, .moveToTrash]),
                       "search rows gain none of the sidebar-only edit actions; export stays excluded")
        XCTAssertTrue(Set(leaves(entries).map(\.id)).isDisjoint(with: [.newFile, .newFolder, .rename, .moveToTrash]))
    }

    func testTwoSearchRowsWithSameLabelsRetainTheirExactCapturedOwnerTarget() throws {
        let firstTarget = "synthetic-row-one|first.swift|7"
        let secondTarget = "synthetic-row-two|second.swift|11"
        var calls: [String] = []
        let first = FileContextMenu.entries(for: .searchResult) { action in
            calls.append(firstTarget + "|" + action.rawValue)
        }
        let second = FileContextMenu.entries(for: .searchResult) { action in
            calls.append(secondTarget + "|" + action.rawValue)
        }
        XCTAssertEqual(leaves(first).map(\.title), leaves(second).map(\.title))
        let firstMenu = ContextMenuPresentation.nativeMenu(first)
        let secondMenu = ContextMenuPresentation.nativeMenu(second)
        XCTAssertEqual(calls, [])
        try invoke(secondMenu.items[3])
        try invoke(firstMenu.items[0])
        XCTAssertEqual(calls, [secondTarget + "|copyPathLine", firstTarget + "|openInVSCode"])
        XCTAssertFalse(firstMenu.items.contains { $0.identifier?.rawValue.contains("first.swift") == true },
                       "identifiers describe operations and never row text or paths")
    }

    func testFileOwnerDisabledReasonsSurviveAllAdaptersAndCannotCreateAbsentCapabilities() throws {
        for surface in FileContextMenu.Surface.allCases {
            let supported = leaves(FileContextMenu.entries(for: surface, dispatch: { _ in })).map(\.id)
            for action in supported {
                var calls: [FileContextMenu.Action] = []
                let entries = FileContextMenu.entries(for: surface,
                    capabilities: .init(disabledReasons: [action: "Synthetic owner admission denied"])) { calls.append($0) }
                let descriptor = try XCTUnwrap(leaves(entries).first { $0.id == action })
                XCTAssertFalse(descriptor.isEnabled)
                descriptor.perform()
                let menu = ContextMenuPresentation.nativeMenu(entries)
                let item = try XCTUnwrap(menu.items.first { $0.identifier?.rawValue == action.menuIdentifier })
                XCTAssertFalse(item.isEnabled)
                XCTAssertEqual(item.toolTip, "Synthetic owner admission denied")
                XCTAssertNil(item.action)
                let deferred = ContextMenuPresentation.deferredItems(entries)
                let row = try XCTUnwrap(deferred.first { $0.title == descriptor.title })
                XCTAssertTrue(row.disabled)
                row.action?() // adversarial direct call still respects descriptor admission
                XCTAssertEqual(calls, [])
                let enabled = leaves(FileContextMenu.entries(for: surface) { calls.append($0) })
                try XCTUnwrap(enabled.first { $0.id == action }).perform()
                XCTAssertEqual(calls, [action], "opposite admitted callback must actually execute")
            }
        }
        let fileOnly = leaves(FileContextMenu.entries(for: .files,
            capabilities: .init(disabledReasons: [.copyPathLine: "Absent", .copyMatchText: "Absent"]), dispatch: { _ in }))
        XCTAssertEqual(fileOnly.map(\.id), [.openInVSCode, .revealInFinder, .copyPath],
                       "reason maps cannot synthesize unsupported Search-only capabilities")
    }

    func testSessionKeepsExistingSummaryOnlyActionsLabelsAndSeparator() throws {
        var calls: [SessionContextMenu.Action] = []
        let entries = SessionContextMenu.entries { calls.append($0) }
        let actions = leaves(entries)
        let expected: [SessionContextMenu.Action] = [.resumeInChat, .copySessionID, .copySummaryJSON]
        XCTAssertEqual(entries.count, 4)
        guard case .separator = entries[1] else { return XCTFail("resume remains separated from copy actions") }
        XCTAssertEqual(actions.map(\.id), expected)
        XCTAssertEqual(actions.map(\.title), ["Resume in Chat", "Copy Session ID", "Copy Summary as JSON"])
        XCTAssertEqual(SessionContextMenu.Action.allCases, expected,
                       "no full-session export, session delete, transcript copy or unsupported other-pane operation")
        let menu = ContextMenuPresentation.nativeMenu(entries)
        XCTAssertTrue(menu.items[1].isSeparatorItem)
        XCTAssertEqual(calls, [], "summary serialization/fetch/copy begins only in the selected owner callback")
        for item in menu.items where !item.isSeparatorItem { try invoke(item) }
        XCTAssertEqual(calls, expected)
        XCTAssertEqual(menu.items.filter { !$0.isSeparatorItem }.map { $0.identifier?.rawValue },
                       expected.map { Optional($0.menuIdentifier) })
    }

    func testTwoSessionMenusRetainExactSummaryCallbackWithoutFetchingAnotherSession() throws {
        let firstSummary = "synthetic-session-one|provider-one|account-one"
        let secondSummary = "synthetic-session-two|provider-two|account-two"
        var calls: [String] = []
        let first = SessionContextMenu.entries { action in calls.append(firstSummary + "|" + action.rawValue) }
        let second = SessionContextMenu.entries { action in calls.append(secondSummary + "|" + action.rawValue) }
        let firstMenu = ContextMenuPresentation.nativeMenu(first)
        let secondMenu = ContextMenuPresentation.nativeMenu(second)
        XCTAssertEqual(calls, [])
        try invoke(firstMenu.items[3])
        try invoke(secondMenu.items[0])
        try invoke(secondMenu.items[2])
        XCTAssertEqual(calls, [firstSummary + "|copySummaryJSON", secondSummary + "|resumeInChat",
                               secondSummary + "|copySessionID"])
        XCTAssertFalse(firstMenu.items.contains { $0.identifier?.rawValue.contains("synthetic-session") == true })
        // There is no fabricated serialized JSON here: the test records exactly
        // which prebound summary callback fired, not its production serializer.
    }

    func testSessionDisabledReasonsBlockDirectAndNativeDispatchWhileOtherActionsRemainAdmitted() throws {
        for denied in SessionContextMenu.Action.allCases {
            var calls: [SessionContextMenu.Action] = []
            let entries = SessionContextMenu.entries(
                capabilities: .init(disabledReasons: [denied: "Synthetic session is unavailable"])) { calls.append($0) }
            let actions = leaves(entries)
            let blocked = try XCTUnwrap(actions.first { $0.id == denied })
            blocked.perform()
            let native = ContextMenuPresentation.nativeMenu(entries)
            let item = try XCTUnwrap(native.items.first { $0.identifier?.rawValue == denied.menuIdentifier })
            XCTAssertFalse(item.isEnabled)
            XCTAssertNil(item.action)
            XCTAssertEqual(item.toolTip, "Synthetic session is unavailable")
            XCTAssertEqual(calls, [])
            for allowed in actions where allowed.id != denied {
                XCTAssertTrue(allowed.isEnabled)
                allowed.perform()
            }
            XCTAssertEqual(calls, SessionContextMenu.Action.allCases.filter { $0 != denied })
        }
    }
}

import XCTest
@testable import CommandemMenuBar

/// The static palette is one table. A pane or sheet that has no row is a
/// feature reachable only from a menu (the gap this test closes: Discover,
/// What's new, New group and Manage groups had none).
final class PaletteTableTests: XCTestCase {
    private var commands: Set<String> { Set(PaletteTable.rows.map(\.command)) }

    private func windowSource() throws -> String {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/CommandemWindow.swift")
        return try String(contentsOf: url, encoding: .utf8)
    }

    func testEveryRoutablePaneHasAPaletteRow() {
        for pane in WorkPane.presentable where PaletteTable.paneExemptions[pane] == nil {
            XCTAssertTrue(commands.contains(pane.command),
                          "WorkPane.\(pane.rawValue) (\(pane.command)) has no palette row")
        }
    }

    func testPaneExemptionsAreRealAndStillNeeded() {
        for (pane, reason) in PaletteTable.paneExemptions {
            XCTAssertFalse(reason.isEmpty)
            XCTAssertTrue(WorkPane.presentable.contains(pane))
            XCTAssertFalse(commands.contains(pane.command),
                           "\(pane.rawValue) now has a row: delete its exemption")
        }
    }

    func testEverySheetCommandHasAPaletteRowAndAHandler() throws {
        let w = try windowSource()
        for c in PaletteTable.sheetCommands {
            XCTAssertTrue(commands.contains(c), "sheet command \(c) has no palette row")
            let literal = "case \"\(c)\""
            let viaConfig = ConfigurationDestination.allCases.contains { $0.windowCommand == c }
            XCTAssertTrue(viaConfig || w.contains(literal), "no window handler for \(c)")
        }
    }

    func testRowsAreUniqueAndNamedWithoutRetiredLabels() {
        let titles = PaletteTable.rows.map(\.title)
        XCTAssertEqual(titles.count, Set(titles).count, "duplicate palette title")
        let cmds = PaletteTable.rows.map(\.command)
        XCTAssertEqual(cmds.count, Set(cmds).count, "two rows send one command")
        for banned in ["Team", "Swarm", "Runs", "Monitor "] {
            XCTAssertFalse(titles.contains(banned), banned)
        }
    }

    func testFrozenCommandIdsStayInThePaletteAndShortcutLists() {
        for id in ["automations", "experiments", "runner", "discover", "gitRollup", "brief", "allGraph"] {
            XCTAssertTrue(commands.contains(id), id)
            XCTAssertTrue(KBCommandAction.all.contains { $0.command == id }, "shortcut for \(id)")
        }
    }

    /// Every static palette row has a place in the shortcut editor.
    func testEveryPaletteRowHasAShortcutSlot() {
        let known = Set(KBCommandAction.all.map(\.command))
        for row in PaletteTable.rows {
            XCTAssertTrue(known.contains(row.command), "\(row.title): no KBCommandAction for \(row.command)")
        }
    }

    func testWindowBuildsItsPaletteFromTheTable() throws {
        let w = try windowSource()
        XCTAssertTrue(w.contains("PaletteTable.rows.map"))
        XCTAssertFalse(w.contains(#"PaletteCommand(title: "Plan")"#), "rows live in the table only")
    }
}

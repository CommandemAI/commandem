import XCTest
@testable import CommandemMenuBar

/// One name per pane. The menu item, the pane title and the shortcut-list row
/// for "Git across projects" and "Standing Directives" all read
/// ProductPaneName, so the three spellings that had drifted cannot return.
final class ProductPaneNameTests: XCTestCase {
    private func source(_ file: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/" + file), encoding: .utf8)
    }

    func testNamesAreTheOwnerPicks() {
        XCTAssertEqual(ProductPaneName.gitAcrossProjects, "Git across projects")
        XCTAssertEqual(ProductPaneName.standingDirectives, "Standing Directives")
    }

    func testPaneTitleAndShortcutTitleComeFromTheOneSource() {
        XCTAssertEqual(WorkPane.gitRollup.title, ProductPaneName.gitAcrossProjects)
        XCTAssertEqual(WorkPane.brief.title, ProductPaneName.standingDirectives)
        let shortcuts = Dictionary(KBCommandAction.palette.map { ($0.id, $0.title) }, uniquingKeysWith: { a, _ in a })
        XCTAssertEqual(shortcuts["gitRollup"], ProductPaneName.gitAcrossProjects)
        XCTAssertEqual(shortcuts["brief"], ProductPaneName.standingDirectives)
    }

    func testMenuItemsReadTheConstant() throws {
        // Both menus read the one Advanced list, which reads the constants.
        let app = try source("CommandemApp.swift")
        XCTAssertTrue(app.contains("AdvancedToolsSubmenu { run($0) }"))
        let window = try source("CommandemWindow.swift")
        XCTAssertTrue(window.contains("AdvancedOverflowSubmenu { openWorkPane($0) }"))
        let advanced = try source("AdvancedMenu.swift")
        XCTAssertTrue(advanced.contains("Item(pane: .gitRollup, title: ProductPaneName.gitAcrossProjects)"))
        XCTAssertTrue(advanced.contains("Item(pane: .brief, title: ProductPaneName.standingDirectives)"))
        XCTAssertTrue(PaletteTable.rows.contains(PaletteRow(title: ProductPaneName.gitAcrossProjects, command: "gitRollup")))
        XCTAssertTrue(PaletteTable.rows.contains(PaletteRow(title: ProductPaneName.standingDirectives, command: "brief")))
    }

    /// No file but the table may spell either name, in any casing, as a literal.
    func testNoStrayLiteralSpellings() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let banned = ["\"git rollup", "\"git across projects", "\"standing directives", "\"directives\"",
                      "\"directives applied", "\"directives synced", "open the git rollup"]
        var hits: [String] = []
        for name in try FileManager.default.contentsOfDirectory(atPath: root.path).sorted()
        where name.hasSuffix(".swift") && name != "ProductLanguage.swift" {
            let text = try String(contentsOf: root.appendingPathComponent(name), encoding: .utf8)
            for (i, line) in text.components(separatedBy: "\n").enumerated() {
                let code = line.trimmingCharacters(in: .whitespaces)
                if code.hasPrefix("//") { continue }
                let lower = code.lowercased()
                for term in banned where lower.contains(term) { hits.append("\(name):\(i + 1): \(code.prefix(90))") }
            }
        }
        XCTAssertEqual(hits, [], "render these from ProductPaneName")
    }

    func testOverflowTooltipNamesTheMenuItemsAndNotMonitor() throws {
        let window = try source("CommandemWindow.swift")
        let help = try XCTUnwrap(window.components(separatedBy: "\n").first { $0.contains(".help(\"Settings, All projects") })
        XCTAssertFalse(help.contains("Monitor"))
        XCTAssertFalse(help.contains(" Directives,") && !help.contains("standingDirectives"))
        XCTAssertTrue(help.contains("ProductPaneName.standingDirectives") && help.contains("ProductPaneName.gitAcrossProjects"))
    }
}

/// (owner request) is the owner. A provider login is an "account" in the menus that
/// switch one: the footer menu, the chat account menu, the Dock menu, the tray.
final class ProfileAccountVocabularyTests: XCTestCase {
    private func source(_ file: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/" + file), encoding: .utf8)
    }

    func testFooterMenuUsesProfileOnlyForTheOwner() {
        var input = ProfileMenuInput(ownerName: "", rows: [], now: Date(timeIntervalSince1970: 1_800_000_000),
                                     timeZone: TimeZone(identifier: "UTC")!)
        input.accounts = ["claude": ["default", "work"]]
        func flatten(_ rows: [ProfileMenuRow]) -> [ProfileMenuRow] { rows.flatMap { [$0] + flatten($0.submenu) } }
        let titles = flatten(ProfileMenuBuilder.rows(input)).map(\.title)
        XCTAssertEqual(titles.filter { $0.localizedCaseInsensitiveContains("profile") }, ["Profile", "Edit profile…"])
        XCTAssertTrue(titles.contains("Manage accounts…"))
        XCTAssertTrue(titles.contains("Account & sign-in…"))
    }

    func testAccountMenusDoNotCallAProviderLoginAProfile() throws {
        let dock = try source("DockMenu.swift")
        XCTAssertFalse(dock.contains("\"Profiles\""))
        XCTAssertFalse(dock.contains("Manage Profiles"))
        let chat = try source("CommandemChatPane.swift")
        for old in ["Agent Profile ", "Profile queued", "Profile will switch", "active Profile", "selected Profile", "global default\""] {
            XCTAssertFalse(chat.contains(old), old)
        }
    }

    func testTrayHasOneAccountsRowAndNoClaudeOnlySignIn() throws {
        let app = try source("CommandemApp.swift")
        XCTAssertFalse(app.contains("Profiles & Loadouts"))
        XCTAssertFalse(app.contains("Sign in or switch…"))
        XCTAssertFalse(app.contains("session\") {"), "the Default Claude session submenu is gone")
        XCTAssertTrue(app.contains("Button(\"Accounts and Usage…\")"))
    }

    func testWorkspaceTitleIsNoLongerMonitor() {
        XCTAssertFalse(ProductWorkspace.allCases.map(\.title).contains("Monitor"))
    }
}

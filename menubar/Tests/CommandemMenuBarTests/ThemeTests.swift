import XCTest
@testable import CommandemMenuBar

@MainActor
final class ThemeTests: XCTestCase {
    func testNormalizedThemeDecodesEveryAppPaletteRole() throws {
        let json = #"""
        {
          "name":"Audit Light","appearance":"light",
          "background":"#ffffff","foreground":"#202124","accent":"#356ae6",
          "editor_background":"#fafafa","editor_foreground":"#202124",
          "terminal_background":"#ffffff","terminal_foreground":"#202124",
          "ansi":["#000000","#a00000","#008000","#806000","#0040a0","#700080","#007070","#c0c0c0","#606060","#d00000","#00a000","#a08000","#0060d0","#a000b0","#009090","#ffffff"],
          "status":{"good":"#008000","warn":"#806000","bad":"#a00000","info":"#007070"},
          "syntax":{"comment":"#606060","string":"#008000","keyword":"#700080","number":"#806000","function":"#0040a0","type":"#007070","variable":"#202124","constant":"#806000"},
          "surfaces":{"base":"#ffffff","surface":"#f2f2f2","elevated":"#e5e5e5","sidebar":"#f8f8f8","inset":"#f0f0f0"}
        }
        """#
        let theme = try JSONDecoder().decode(LoadedTheme.self, from: Data(json.utf8))
        XCTAssertFalse(theme.isDark)
        XCTAssertEqual(theme.status?.good, "#008000")
        XCTAssertEqual(theme.surfaces?.sidebar, "#f8f8f8")
        XCTAssertEqual(theme.ansi.count, 16)

        ThemeStore.verificationOverride = theme
        defer { ThemeStore.verificationOverride = nil }
        XCTAssertEqual(ThemeStore.current, theme)
        XCTAssertNotNil(Surface.base.color)
        XCTAssertNotNil(Surface.sidebar.color)
    }

    func testThemeChoiceDistinguishesIncludedAndImportedPalettes() {
        let included = ThemeStore.Choice(id: "commandem-paper", name: "Commandem Paper",
                                         appearance: "light", accent: "#356ae6",
                                         source: "commandem:builtin")
        let imported = ThemeStore.Choice(id: "quiet-light", name: "Quiet Light",
                                         appearance: "light", accent: "#0066bf",
                                         source: "vscode:Quiet Light")
        XCTAssertTrue(included.isBuiltin)
        XCTAssertFalse(imported.isBuiltin)
    }
}

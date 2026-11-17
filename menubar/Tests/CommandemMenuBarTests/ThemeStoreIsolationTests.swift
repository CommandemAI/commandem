import XCTest
@testable import CommandemMenuBar

/// The owner's saved theme must never leak into tests. Midnight active in the
/// real support directory made ChatPaletteTests (code colors after an appearance
/// flip) and ProjectStatusBadgeReceivingTests (reused row) fail on main, because
/// ThemeStore.active read the real directory at first use.
final class ThemeStoreIsolationTests: XCTestCase {
    private func fixtureSupportDir() throws -> URL {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("theme-store-isolation-" + UUID().uuidString, isDirectory: true)
        let themes = dir.appendingPathComponent("themes", isDirectory: true)
        try FileManager.default.createDirectory(at: themes, withIntermediateDirectories: true)
        let ansi = (0..<16).map { _ in "\"#808080\"" }.joined(separator: ",")
        let json = """
        {"name":"Synthetic Dark","appearance":"dark","background":"#102030","foreground":"#eeeeee",
         "accent":"#ff0066","editor_background":"#102030","editor_foreground":"#eeeeee",
         "terminal_background":"#102030","terminal_foreground":"#eeeeee","ansi":[\(ansi)],
         "syntax":{"comment":"#7a7a7a","string":"#00ff00","keyword":"#ff00ff","number":"#ffaa00",
                   "function":"#00aaff","type":"#00ffff","variable":"#ffffff","constant":"#ffffff"}}
        """
        try json.write(to: themes.appendingPathComponent("synthetic.json"), atomically: true, encoding: .utf8)
        try "synthetic".write(to: themes.appendingPathComponent(".active"), atomically: true, encoding: .utf8)
        return dir
    }

    func testATestProcessWithoutAnOverrideNeverReadsTheDefaultSupportDirectory() throws {
        let realLooking = try fixtureSupportDir()
        defer { try? FileManager.default.removeItem(at: realLooking) }
        XCTAssertNil(ThemeStore.load(from: realLooking, underTests: true, supportDirOverridden: false),
                     "an active theme in the default support directory must be ignored under test")
    }

    func testAnExplicitSupportDirectoryOverrideStillLoadsItsTheme() throws {
        let dir = try fixtureSupportDir()
        defer { try? FileManager.default.removeItem(at: dir) }
        XCTAssertEqual(ThemeStore.load(from: dir, underTests: true, supportDirOverridden: true)?.name, "Synthetic Dark")
    }

    func testTheAppItselfStillReadsTheSavedTheme() throws {
        let dir = try fixtureSupportDir()
        defer { try? FileManager.default.removeItem(at: dir) }
        XCTAssertEqual(ThemeStore.load(from: dir, underTests: false, supportDirOverridden: false)?.name, "Synthetic Dark")
    }
}

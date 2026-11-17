import XCTest
@testable import CommandemMenuBar

/// A harness render (make snapshots, live-snapshots, soak) must never read the
/// owner's real support directory. On 2026-11-16 the saved Midnight theme in
/// the real themes/.active turned the light usage render's cards dark.
final class HarnessSupportIsolationTests: XCTestCase {
    private let harness = ["COMMANDEM_SNAPSHOT": "/tmp/out"]

    func testAHarnessRunWithoutAnOverrideGetsAFreshPrivateSupportDirectory() throws {
        let fresh = "/private/tmp/harness-support-fixture"
        let vars = try XCTUnwrap(HarnessPrefsIsolation.supportEnvironment(environment: harness) { fresh })
        XCTAssertEqual(vars["COMMANDEM_SUPPORT_DIR"], fresh)
        XCTAssertEqual(vars["COMMANDEM_HOME"], fresh)
    }

    func testAnExplicitOverrideIsKept() {
        for key in HarnessPrefsIsolation.supportOverrideKeys {
            var env = harness; env[key] = "/tmp/chosen"
            XCTAssertNil(HarnessPrefsIsolation.supportEnvironment(environment: env) { "/tmp/unused" }, key)
        }
    }

    func testANormalLaunchIsLeftAlone() {
        XCTAssertNil(HarnessPrefsIsolation.supportEnvironment(environment: [:]) { "/tmp/unused" })
    }

    func testARenderNeverResolvesTheRealThemeDirectory() throws {
        // A (owner request) Application Support with an active theme, as on the owner's Mac.
        let real = FileManager.default.temporaryDirectory
            .appendingPathComponent("real-support-" + UUID().uuidString, isDirectory: true)
        let themes = real.appendingPathComponent("commandem/themes", isDirectory: true)
        try FileManager.default.createDirectory(at: themes, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: real) }
        let ansi = (0..<16).map { _ in "\"#808080\"" }.joined(separator: ",")
        let json = """
        {"name":"Real Midnight","appearance":"dark","background":"#102030","foreground":"#eeeeee",
         "accent":"#ff0066","editor_background":"#102030","editor_foreground":"#eeeeee",
         "terminal_background":"#102030","terminal_foreground":"#eeeeee","ansi":[\(ansi)],
         "syntax":{"comment":"#7a7a7a","string":"#00ff00","keyword":"#ff00ff","number":"#ffaa00",
                   "function":"#00aaff","type":"#00ffff","variable":"#ffffff","constant":"#ffffff"}}
        """
        try json.write(to: themes.appendingPathComponent("midnight.json"), atomically: true, encoding: .utf8)
        try "midnight".write(to: themes.appendingPathComponent(".active"), atomically: true, encoding: .utf8)

        let fresh = FileManager.default.temporaryDirectory
            .appendingPathComponent("fresh-support-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: fresh, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: fresh) }

        var env = harness
        if let vars = HarnessPrefsIsolation.supportEnvironment(environment: harness, makeSupportDirectory: { fresh.path }) {
            env.merge(vars) { _, new in new }
        }
        let resolved = CommandemSupportDir.resolve(environment: env, applicationSupport: real)
        XCTAssertNotEqual(resolved.path, real.appendingPathComponent("commandem").path,
                          "the render resolves the real support directory")
        XCTAssertNil(ThemeStore.load(from: resolved, underTests: false, supportDirOverridden: true),
                     "the render would load the owner's saved theme")
    }
}

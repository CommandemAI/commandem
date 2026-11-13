import AppKit
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Synchronous, per-test isolation for native tab-menu regressions.
/// No external launcher, HOME/support path, on-disk active theme or theme reload.
/// Tests in one XCTest worker must keep the existing serialized override contract.
@MainActor
final class ChatTabMenuTestIsolation {
    private enum Invalid: Error { case isolation }
    private let suiteName: String
    private let defaults: UserDefaults
    private let priorDefaults: UserDefaults?
    private let priorTheme: LoadedTheme?
    private var restored = false

    init() throws {
        // Refuse accidental live-input/capture test modes; never change process
        // environment or repair already-initialized statics in the worker.
        let env = ProcessInfo.processInfo.environment
        for key in ["COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT",
            "COMMANDEM_SOAK", "POLARIS_SOAK", "COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT",
            "COMMANDEM_TABCLICK_ONLY", "COMMANDEM_TABDRAG_ONLY", "COMMANDEM_TAB_CLICK_SNAPSHOT"] {
            guard env[key] == nil else {
                XCTFail("TAB_MENU_FIXTURE_INVALID: live-input/capture flag present: " + key)
                throw Invalid.isolation
            }
        }
        guard !LiveSnapshot.enabled && !LiveSoak.enabled
            && !ChatTabClickLiveProbe.enabled && !ChatTabDragLiveProbe.enabled else {
            XCTFail("TAB_MENU_FIXTURE_INVALID: actual live probes must be disabled")
            throw Invalid.isolation
        }
        let suite = "tab-menu-fixture-" + UUID().uuidString
        let privateDefaults = try XCTUnwrap(ScratchDefaults(suiteName: suite),
            "TAB_MENU_FIXTURE_INVALID: private defaults suite unavailable")
        let syntax = SyntaxColors(comment: "#777777", string: "#777777", keyword: "#777777",
            number: "#777777", function: "#777777", type: "#777777", variable: "#777777", constant: "#777777")
        let theme = LoadedTheme(name: "fixture", appearance: "dark", background: "#111111",
            foreground: "#eeeeee", accent: "#777777", editorBackground: "#111111",
            editorForeground: "#eeeeee", terminalBackground: "#111111", terminalForeground: "#eeeeee",
            ansi: Array(repeating: "#777777", count: 16), status: nil, syntax: syntax, surfaces: nil, chrome: nil)
        suiteName = suite
        defaults = privateDefaults
        priorDefaults = TestPrefsOverride.active
        priorTheme = ThemeStore.verificationOverride
        TestPrefsOverride.active = privateDefaults
        ThemeStore.verificationOverride = theme
        guard TestPrefsOverride.defaults === privateDefaults && ThemeStore.current == theme else {
            restore()
            XCTFail("TAB_MENU_FIXTURE_INVALID: private defaults/theme route not installed")
            throw Invalid.isolation
        }
    }

    /// Called by each method's defer while its synchronous fixture owns the
    /// worker hooks. Restore exact prior values, not assumptions about nil.
    func restore() {
        guard !restored else { return }
        restored = true
        ThemeStore.verificationOverride = priorTheme
        TestPrefsOverride.active = priorDefaults
        defaults.removePersistentDomain(forName: suiteName)
    }
}

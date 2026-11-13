import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class WorkbenchChatTests: XCTestCase {
    func testLaunchRoutesWorkbenchBeforeProjectPositional() {
        let args = CommandemChat.launchArguments(
            project: "Commandem", mode: "default", resume: "thread-1",
            fork: false, model: "", effort: "high", agent: "codex",
            workbench: true)
        XCTAssertEqual(args, ["chat", "--agent", "codex", "--mode", "default",
                              "--effort", "high", "--resume", "thread-1",
                              "--workbench", "Commandem"])
    }

    func testPreferenceIsScopedByPaneAndProvider() {
        // ISOLATION: ChatWorkbenchPrefs/ProjectViewState have no
        // injectable `defaults` parameter -- routed through
        // TestPrefsOverride into an isolated suite instead of racing other
        // `swift test` processes on the real, shared UserDefaults.standard
        // domain.
        let suiteName = "commandem-workbench-chat-test-\(UUID().uuidString)"
        let isolatedDefaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = isolatedDefaults
        defer {
            TestPrefsOverride.active = nil
            isolatedDefaults.removePersistentDomain(forName: suiteName)
        }
        let project = "workbench-pref-" + UUID().uuidString
        let primary = project
        let secondary = project + "\u{1}secondary"
        ChatWorkbenchPrefs.setEnabled(true, for: project, prefKey: primary, agent: "codex")
        XCTAssertTrue(ChatWorkbenchPrefs.enabled(for: project, prefKey: primary, agent: "codex"))
        XCTAssertFalse(ChatWorkbenchPrefs.enabled(for: project, prefKey: secondary, agent: "codex"))
        XCTAssertFalse(ChatWorkbenchPrefs.enabled(for: project, prefKey: primary, agent: "gemini"))

        let state = ProjectViewState(project: project)
        state.chatAgent = "codex"
        XCTAssertTrue(state.chatWorkbench)
        state.chatAgent = "gemini"
        XCTAssertFalse(state.chatWorkbench)
        state.chatWorkbench = true
        state.chatAgent = "codex"
        XCTAssertTrue(state.chatWorkbench)
        state.chatAgent = "gemini"
        XCTAssertTrue(state.chatWorkbench)
    }

    func testWorkbenchJSONBridgePreservesDriftAndBranch() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let shim = root.appendingPathComponent("commandem")
        try """
        #!/bin/sh
        printf '%s\n' '{"project":"Commandem","workbenches":[{"agent":"codex","branch":"agent/codex","dir":"/tmp/wt","trunk":"main","dirty":false,"ahead":2,"behind":1,"summary":"2 to land, 1 behind"}]}'
        """.write(to: shim, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: shim.path)

        let loaded = await CommandemWorkbench.list(
            commandemPath: shim.path, project: "Commandem")
        let rows = try XCTUnwrap(loaded)
        let info = try XCTUnwrap(rows.first)
        XCTAssertEqual(info.branch, "agent/codex")
        XCTAssertEqual(info.ahead, 2)
        XCTAssertEqual(info.behind, 1)
        XCTAssertTrue(info.canLand)
        XCTAssertTrue(info.detail.contains("/tmp/wt"))
    }
}

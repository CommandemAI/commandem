import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class CodexRelaunchPaneTests: XCTestCase {
    private struct RestoredPane: View {
        @ObservedObject var state: ProjectViewState
        let model: CommandemModel
        let chat: CommandemChat

        var body: some View {
            ChatPaneView(project: state.project, model: model, chat: chat,
                         mode: $state.chatMode, chatModel: $state.chatModel,
                         chatEffort: $state.chatEffort, chatAgent: $state.chatAgent,
                         chatWorkbench: $state.chatWorkbench, pick: $state.chatPick,
                         reloadNonce: $state.chatReloadNonce,
                         findRequest: $state.findRequest)
        }
    }

    /// Mount the production pane after rebuilding its persisted state. The
    /// transport fixture replays history only when the pane actually supplies
    /// --resume; no vendor process or model request is involved.
    func testMountedColdStartRequestsSavedCodexThreadAndDisplaysItsHistory() async throws {
        let project = "codex-pane-relaunch-" + UUID().uuidString
        let namespace = ChatRegistry.storageKey(for: project, secondary: true)
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(project)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        // ISOLATION: the prefs this pane reads/writes have no injectable
        // `defaults` parameter -- routed through TestPrefsOverride into an
        // isolated suite instead of racing other `swift test` processes on
        // the real, shared UserDefaults.standard domain.
        let suiteName = "commandem-codex-relaunch-pane-test-\(UUID().uuidString)"
        let isolatedDefaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = isolatedDefaults
        defer {
            try? FileManager.default.removeItem(at: root)
            TestPrefsOverride.active = nil
            isolatedDefaults.removePersistentDomain(forName: suiteName)
        }
        let arguments = root.appendingPathComponent("arguments")
        let fixture = root.appendingPathComponent("commandem")
        try """
        #!/bin/sh
        [ "$1" = chat ] || exit 0
        printf '%s\\n' "$@" > '\(arguments.path)'
        sid=''
        previous=''
        for arg in "$@"; do
            [ "$previous" = --resume ] && sid="$arg"
            previous="$arg"
        done
        if [ "$sid" = saved-thread ]; then
            printf '%s\\n' '{"event":"hello","provider":"codex","resumed":"saved-thread"}'
            printf '%s\\n' '{"event":"session","session_id":"saved-thread"}'
            printf '%s\\n' '{"event":"message","role":"user","text":"Remember this conversation","historical":true}'
            printf '%s\\n' '{"event":"message","role":"assistant","text":"Saved Codex reply","historical":true}'
        else
            printf '%s\\n' '{"event":"hello","provider":"codex"}'
            printf '%s\\n' '{"event":"session","session_id":"fresh-thread"}'
        fi
        printf '%s\\n' '{"event":"ready"}'
        while IFS= read -r line; do :; done
        """.write(to: fixture, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: fixture.path)

        ChatAgentPrefs.setAgent("codex", for: namespace)
        AgentAccountPrefs.set("default", agent: "codex", for: project, preferenceKey: namespace)
        ChatLiveSessionPrefs.set("saved-thread", for: project, agent: "codex", preferenceKey: namespace)
        let restored = ProjectViewState(project: project, prefKey: namespace)
        let chat = CommandemChat()
        chat.registryPreferenceKey = namespace
        defer { chat.stop() }
        let model = CommandemModel()
        model.commandemPath = fixture.path
        _ = NSApplication.shared
        let hosting = NSHostingView(rootView: RestoredPane(state: restored, model: model, chat: chat))
        hosting.frame = NSRect(x: 0, y: 0, width: 900, height: 700)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        defer { window.contentView = nil }
        hosting.layoutSubtreeIfNeeded()

        for _ in 0..<100 {
            if chat.connected && !chat.loading { break }
            try await Task.sleep(nanoseconds: 50_000_000)
        }
        hosting.layoutSubtreeIfNeeded()
        let sent = try String(contentsOf: arguments, encoding: .utf8).split(separator: "\n").map(String.init)
        XCTAssertTrue(sent.contains("--resume"), "the mounted pane must request a resume")
        XCTAssertTrue(sent.contains("saved-thread"))
        XCTAssertEqual(chat.sessionID, "saved-thread")
        XCTAssertTrue(chat.connected)
        XCTAssertFalse(chat.loading)
        XCTAssertTrue(chat.messages.contains { $0.role == "assistant" && $0.text == "Saved Codex reply" })
    }
}

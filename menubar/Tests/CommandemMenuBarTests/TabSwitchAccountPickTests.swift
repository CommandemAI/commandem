import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Switching between two chat tabs pinned to DIFFERENT Profiles of the same
/// provider must not touch the arriving tab's session pick. The pane's
/// account onChange read the switch as an in-conversation account change,
/// resolved a key from the tab being left plus the new account, fell back to
/// "New conversation" and cleared the arriving tab's transcript (owner
/// 2026-10-08: a 44-message Codex conversation disappeared on a tab switch).
///
/// HONEST LIMIT: this mount does NOT reproduce the field failure -- it passes
/// with and without the accountMovedBySwitch guard, so it is a regression
/// check on the production host's switch path, not proof of the fix. The
/// field writer is convicted by the key it wrote (the left tab's namespace
/// under the arriving tab's Profile, which only the account onChange builds);
/// ChatPickPrefs now traces every pick write with its caller so a recurrence
/// names its writer.
@MainActor
final class TabSwitchAccountPickTests: XCTestCase {
    private final class Selection: ObservableObject {
        @Published var namespace: String
        init(_ namespace: String) { self.namespace = namespace }
    }

    /// The production tab host, switched the way the strip switches it: the
    /// namespace and its ProjectViewState change together, and ChatTabHost
    /// swaps its provider chat in its own onChange on the following pass.
    private struct SwitchingHost: View {
        @ObservedObject var selection: Selection
        let project: String
        let model: CommandemModel

        var body: some View {
            ChatTabHost(project: project, model: model, paneChat: nil,
                        chatState: ChatRegistry.shared.viewState(project: project, key: selection.namespace),
                        chatRegistry: ChatRegistry.shared,
                        namespace: selection.namespace, openRoadmapRef: nil)
        }
    }

    func testSwitchingToATabOnAnotherProfileKeepsItsPinnedConversation() async throws {
        let project = "tab-account-switch-" + UUID().uuidString
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(project)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer {
            try? FileManager.default.removeItem(at: root)
            for key in UserDefaults.standard.dictionaryRepresentation().keys where key.contains(project) {
                UserDefaults.standard.removeObject(forKey: key)
            }
        }
        // A quiet transport: answers hello/ready and idles. No vendor process.
        let fixture = root.appendingPathComponent("commandem")
        try """
        #!/bin/sh
        [ "$1" = chat ] || exit 0
        printf '%s\\n' '{"event":"hello","provider":"codex"}'
        printf '%s\\n' '{"event":"ready"}'
        while IFS= read -r line; do :; done
        """.write(to: fixture, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: fixture.path)

        let firstNS = ChatRegistry.storageKey(for: project, secondary: true)
        let otherNS = ChatRegistry.chatTabKey(paneKey: firstNS, tab: 1)
        let named = "work-profile"
        for (ns, account) in [(firstNS, "default"), (otherNS, named)] {
            ChatAgentPrefs.setAgent("codex", for: ns)
            AgentAccountPrefs.set(account, agent: "codex", for: project, preferenceKey: ns)
        }
        let otherSlot = AgentAccountPrefs.sessionPreferenceKey(otherNS, agent: "codex", account: named)
        ChatLiveSessionPrefs.set("thread-b", for: project, agent: "codex", preferenceKey: otherSlot)
        ChatPickPrefs.setPick(.providerResume("codex", "thread-b"), for: otherSlot, agent: "codex")

        let other = ChatRegistry.shared.viewState(project: project, key: otherNS)
        XCTAssertEqual(other.chatPick, .providerResume("codex", "thread-b"), "fixture precondition")
        let model = CommandemModel()
        model.commandemPath = fixture.path
        // The strip creates the target chat in its click handler before
        // switching, so ChatPaneView stays mounted across the switch.
        let firstChat = ChatRegistry.shared.chat(project: project, key: firstNS, agent: "codex")
        let otherChat = ChatRegistry.shared.chat(project: project, key: otherNS, agent: "codex")
        defer { firstChat.stop(); otherChat.stop() }
        let selection = Selection(firstNS)

        _ = NSApplication.shared
        let hosting = NSHostingView(rootView: SwitchingHost(
            selection: selection, project: project, model: model))
        hosting.frame = NSRect(x: 0, y: 0, width: 900, height: 700)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        defer { window.contentView = nil }

        func settle() async throws {
            for _ in 0..<10 {
                hosting.layoutSubtreeIfNeeded()
                try await Task.sleep(nanoseconds: 50_000_000)
            }
        }
        try await settle()
        selection.namespace = otherNS
        try await settle()

        XCTAssertEqual(other.chatPick, .providerResume("codex", "thread-b"),
                       "a tab switch must not re-resolve the arriving tab's pick")
        XCTAssertEqual(ChatPickPrefs.pick(for: otherSlot, agent: "codex"),
                       .providerResume("codex", "thread-b"))
        XCTAssertNil(UserDefaults.standard.string(forKey:
            "commandem.chatPickByProvider.codex." + AgentAccountPrefs.sessionPreferenceKey(
                firstNS, agent: "codex", account: named)),
            "no pick may be written for the tab being left under the arriving tab's Profile")
    }
}

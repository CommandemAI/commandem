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
/// The Profile-only case still passes with and without accountMovedBySwitch.
/// The cross-provider case reproduces the later field writer: switching to
/// Claude replaces the departing Codex pin with fresh, and returning replaces
/// Claude's pin too (four failed assertions before the namespace guard).
/// Transport fixtures replay exact threads; no vendor process is invoked.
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
                        namespace: selection.namespace, openRoadmapRef: nil,
                        onOpenCrossSearchResult: nil)
        }
    }

    private func renderedText(in view: NSView) -> String {
        ((view as? NSTextView)?.string ?? "")
            + view.subviews.map { renderedText(in: $0) }.joined(separator: "\n")
    }

    func testSwitchingToATabOnAnotherProfileKeepsItsPinnedConversation() async throws {
        try await checkTabSwitch(firstAgent: "codex", otherAgent: "codex", otherAccount: "work-profile")
    }

    func testSwitchingBetweenCodexAndClaudeTabsKeepsBothPinnedConversations() async throws {
        try await checkTabSwitch(firstAgent: "codex", otherAgent: "claude", otherAccount: "default")
    }

    private func checkTabSwitch(firstAgent: String, otherAgent: String, otherAccount named: String) async throws {
        // ISOLATION: AppKitTranscriptView.defaultsKey is a GLOBAL key with no
        // injectable `defaults` parameter -- routed through TestPrefsOverride
        // into an isolated suite instead of racing other `swift test`
        // processes on the real, shared UserDefaults.standard domain.
        let suiteName = "commandem-tab-switch-account-pick-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defaults.set(true, forKey: AppKitTranscriptView.defaultsKey)
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        let project = "tab-account-switch-" + UUID().uuidString
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(project)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer {
            try? FileManager.default.removeItem(at: root)
        }
        // Replay only the exact requested thread. A fresh start has no rows,
        // so clearing the pin must visibly empty the returning tab.
        let fixture = root.appendingPathComponent("commandem")
        let starts = root.appendingPathComponent("starts")
        try """
        #!/bin/sh
        [ "$1" = chat ] || exit 0
        sid=''
        provider=''
        previous=''
        for arg in "$@"; do
            [ "$previous" = --resume ] && sid="$arg"
            [ "$previous" = --agent ] && provider="$arg"
            previous="$arg"
        done
        printf '%s|%s\\n' "$provider" "${sid:-fresh}" >> '\(starts.path)'
        printf '{"event":"hello","provider":"%s","resumed":"%s"}\\n' "$provider" "$sid"
        if [ -n "$sid" ]; then
            printf '{"event":"session","session_id":"%s"}\\n' "$sid"
            printf '{"event":"message","role":"user","text":"Remember %s","historical":true}\\n' "$sid"
            printf '{"event":"message","role":"assistant","text":"Saved reply from %s","historical":true}\\n' "$sid"
        fi
        printf '%s\\n' '{"event":"ready"}'
        while IFS= read -r line; do :; done
        """.write(to: fixture, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: fixture.path)

        let firstNS = ChatRegistry.storageKey(for: project, secondary: true)
        let otherNS = ChatRegistry.chatTabKey(paneKey: firstNS, tab: 1)
        for (ns, agent, account) in [(firstNS, firstAgent, "default"), (otherNS, otherAgent, named)] {
            ChatAgentPrefs.setAgent(agent, for: ns)
            AgentAccountPrefs.set(account, agent: agent, for: project, preferenceKey: ns)
        }
        let firstPick = SessionPick.providerResume(firstAgent, "thread-a")
        ChatLiveSessionPrefs.set("thread-a", for: project, agent: firstAgent, preferenceKey: firstNS)
        ChatPickPrefs.setPick(firstPick, for: firstNS, agent: firstAgent)
        let otherSlot = AgentAccountPrefs.sessionPreferenceKey(otherNS, agent: otherAgent, account: named)
        let otherPick = otherAgent == "claude" ? SessionPick.resume("thread-b")
            : .providerResume(otherAgent, "thread-b")
        ChatLiveSessionPrefs.set("thread-b", for: project, agent: otherAgent, preferenceKey: otherSlot)
        ChatPickPrefs.setPick(otherPick, for: otherSlot, agent: otherAgent)

        let first = ChatRegistry.shared.viewState(project: project, key: firstNS)
        let other = ChatRegistry.shared.viewState(project: project, key: otherNS)
        XCTAssertEqual(first.chatPick, firstPick, "fixture precondition")
        XCTAssertEqual(other.chatPick, otherPick, "fixture precondition")
        let model = CommandemModel()
        model.commandemPath = fixture.path
        // The strip creates the target chat in its click handler before
        // switching, so ChatPaneView stays mounted across the switch.
        let firstChat = ChatRegistry.shared.chat(project: project, key: firstNS, agent: firstAgent)
        let otherChat = ChatRegistry.shared.chat(project: project, key: otherNS, agent: otherAgent)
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
            for _ in 0..<20 {
                hosting.layoutSubtreeIfNeeded()
                try await Task.sleep(nanoseconds: 50_000_000)
            }
        }
        try await settle()
        XCTAssertTrue(firstChat.messages.contains { $0.text == "Saved reply from thread-a" })
        XCTAssertTrue(renderedText(in: hosting).contains("Saved reply from thread-a"),
                      "the saved transcript must reach the mounted native document")
        selection.namespace = otherNS
        try await settle()

        XCTAssertEqual(first.chatPick, firstPick, "the tab being left must keep its pin")
        XCTAssertEqual(ChatPickPrefs.pick(for: firstNS, agent: firstAgent), firstPick,
                       "a different tab's provider must not overwrite the departing tab's pick")
        XCTAssertEqual(other.chatPick, otherPick,
                       "a tab switch must not re-resolve the arriving tab's pick")
        XCTAssertEqual(ChatPickPrefs.pick(for: otherSlot, agent: otherAgent), otherPick)
        XCTAssertTrue(otherChat.messages.contains { $0.text == "Saved reply from thread-b" })
        XCTAssertTrue(renderedText(in: hosting).contains("Saved reply from thread-b"))
        if named != "default" {
            XCTAssertNil(defaults.string(forKey:
                "commandem.chatPickByProvider.codex." + AgentAccountPrefs.sessionPreferenceKey(
                    firstNS, agent: "codex", account: named)),
                "no pick may be written for the tab being left under the arriving tab's Profile")
        } else if otherAgent != firstAgent {
            XCTAssertNil(defaults.string(forKey:
                "commandem.chatPickByProvider.\(otherAgent).\(firstNS)"),
                "a tab switch must not create a provider pick in the departing namespace")
        }

        selection.namespace = firstNS
        try await settle()
        XCTAssertEqual(first.chatPick, firstPick, "returning to the tab must keep its conversation")
        XCTAssertEqual(other.chatPick, otherPick, "the second departure must keep the other pin")
        XCTAssertTrue(firstChat.messages.contains { $0.text == "Saved reply from thread-a" },
                      "returning to the saved thread must not paint an empty conversation")
        XCTAssertTrue(renderedText(in: hosting).contains("Saved reply from thread-a"),
                      "the returning tab's native transcript must remain visible")
        let launches = try String(contentsOf: starts, encoding: .utf8)
        XCTAssertFalse(launches.contains("|fresh"), "a tab switch must never start a fresh conversation: \(launches)")
    }
}

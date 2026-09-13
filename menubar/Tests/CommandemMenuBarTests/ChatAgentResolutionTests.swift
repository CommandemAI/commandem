import XCTest

@testable import CommandemMenuBar

/// The desktop's chat-agent resolution must match cmdChat's documented
/// precedence for an omitted --agent (provider-audit finding 3 / 395.1):
/// explicit per-project pick > project manifest `agent =` (mirrored from the
/// snapshot) > global default (PrefsSync-reconciled with settings.toml
/// `agent`) > claude. Before this, the manifest tier did not exist desktop-
/// side, so the picker could show a default the CLI would never launch.
final class ChatAgentResolutionTests: XCTestCase {
    private let project = "agent-res-test-" + UUID().uuidString

    override func tearDown() {
        let d = UserDefaults.standard
        for key in d.dictionaryRepresentation().keys where key.contains(project) {
            d.removeObject(forKey: key)
        }
        d.removeObject(forKey: ChatAgentPrefs.defaultKey)
        super.tearDown()
    }

    func testResolutionPrecedence() {
        let d = UserDefaults.standard
        // Nothing set -> claude.
        XCTAssertEqual(ChatAgentPrefs.agent(for: project), "claude")
        // Global default applies when nothing narrower exists.
        d.set("gemini", forKey: ChatAgentPrefs.defaultKey)
        XCTAssertEqual(ChatAgentPrefs.agent(for: project), "gemini")
        // Project manifest outranks the global default (the CLI's own order).
        ChatAgentPrefs.syncManifestMirrors([(name: project, agentCli: "codex")])
        XCTAssertEqual(ChatAgentPrefs.agent(for: project), "codex")
        // An explicit in-app pick is the user's newest word and wins.
        ChatAgentPrefs.setAgent("claude", for: project)
        XCTAssertEqual(ChatAgentPrefs.agent(for: project), "claude")
    }

    func testManifestMirrorIsChangeGatedAndValidated() {
        let d = UserDefaults.standard
        let key = ChatAgentPrefs.manifestKey(project)
        // An unroutable chat agent (open-only CLIs like aider) never enters
        // CHAT resolution.
        ChatAgentPrefs.syncManifestMirrors([(name: project, agentCli: "aider")])
        XCTAssertNil(d.string(forKey: key))
        // Case-normalized adoption.
        ChatAgentPrefs.syncManifestMirrors([(name: project, agentCli: "Codex")])
        XCTAssertEqual(d.string(forKey: key), "codex")
        // A manifest that drops the field clears the mirror.
        ChatAgentPrefs.syncManifestMirrors([(name: project, agentCli: nil)])
        XCTAssertNil(d.string(forKey: key))
    }
}

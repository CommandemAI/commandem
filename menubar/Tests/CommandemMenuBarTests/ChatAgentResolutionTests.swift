import XCTest

@testable import CommandemMenuBar

/// The desktop's chat-agent resolution must match cmdChat's documented
/// precedence for an omitted --agent (provider-audit finding 3 / 395.1):
/// explicit per-project pick > project manifest `agent =` (mirrored from the
/// snapshot) > global default (PrefsSync-reconciled with settings.toml
/// `agent`) > claude. Before this, the manifest tier did not exist desktop-
/// side, so the picker could show a default the CLI would never launch.
// ISOLATION: ChatAgentPrefs.defaultKey is GLOBAL with no injectable
// `defaults` parameter -- routed through TestPrefsOverride into a per-test
// isolated suite instead of racing other `swift test` processes on the
// real, shared UserDefaults.standard domain.
final class ChatAgentResolutionTests: XCTestCase {
    private let project = "agent-res-test-" + UUID().uuidString
    private var suiteName: String!
    private var isolatedDefaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-agent-resolution-test-\(UUID().uuidString)"
        isolatedDefaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = isolatedDefaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        isolatedDefaults.removePersistentDomain(forName: suiteName)
        isolatedDefaults = nil
        super.tearDown()
    }

    func testResolutionPrecedence() {
        let d = TestPrefsOverride.defaults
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
        let d = TestPrefsOverride.defaults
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

import XCTest
@testable import CommandemMenuBar

@MainActor
final class CodexAccountProfilesTests: XCTestCase {
    func testModelAndEffortCatalogsRemainAccountIsolated() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let shim = root.appendingPathComponent("commandem")
        try """
        #!/bin/sh
        case "$*" in
          *"--account second"*)
            printf '%s\n' '{"agent":"codex","account":"second","models":["second-model"],"efforts":{"second-model":["xhigh"]}}'
            ;;
          *)
            printf '%s\n' '{"agent":"codex","account":"first","models":["first-model"],"efforts":{"first-model":["low"]}}'
            ;;
        esac
        """.write(to: shim, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700],
                                              ofItemAtPath: shim.path)

        await ChatProviderModels.refreshCodex(commandemPath: shim.path,
                                              account: "first", force: true)
        await ChatProviderModels.refreshCodex(commandemPath: shim.path,
                                              account: "second", force: true)
        XCTAssertEqual(ChatProviderModels.codexModels(for: "first"), ["first-model"])
        XCTAssertEqual(ChatProviderModels.codexModels(for: "second"), ["second-model"])
        XCTAssertEqual(ChatProviderModels.efforts(
            for: "codex", model: "first-model", account: "first"), ["default", "low"])
        XCTAssertEqual(ChatProviderModels.efforts(
            for: "codex", model: "second-model", account: "second"), ["default", "xhigh"])
    }

    func testNamedAccountRoutesEveryProviderCommand() {
        XCTAssertEqual(
            ProviderAccountView.launchArguments("codex", account: "second"),
            ["model", "--agent", "codex", "--sign-in", "--embedded", "--account", "second"])
        XCTAssertEqual(
            ProviderAccountView.checkArguments("codex", account: "second"),
            ["model", "--agent", "codex", "--check-account", "--account", "second"])

        let args = CommandemChat.launchArguments(
            project: "Commandem", mode: "default", resume: "thread-2",
            fork: false, model: "", effort: "high", agent: "codex",
            account: "second")
        XCTAssertEqual(args, ["chat", "--agent", "codex", "--mode", "default",
                              "--account", "second", "--effort", "high",
                              "--resume", "thread-2", "Commandem"])
    }

    func testDefaultAccountPreservesExistingCommandContract() {
        XCTAssertFalse(ProviderAccountView.launchArguments("codex").contains("--account"))
        XCTAssertFalse(CommandemChat.launchArguments(
            project: "Commandem", mode: "default", resume: nil,
            fork: false, model: "", effort: "", agent: "codex")
            .contains("--account"))
    }

    func testAccountNamespacesSessionAndPickState() {
        let project = "codex-account-pref-" + UUID().uuidString
        let second = CodexAccountPrefs.sessionPreferenceKey(
            project, agent: "codex", account: "second")
        defer {
            for key in UserDefaults.standard.dictionaryRepresentation().keys
                where key.contains(project) {
                UserDefaults.standard.removeObject(forKey: key)
            }
        }

        XCTAssertEqual(CodexAccountPrefs.sessionPreferenceKey(
            project, agent: "codex", account: "default"), project)
        XCTAssertNotEqual(second, project)
        ChatPickPrefs.setPick(.providerResume("codex", "second-thread"),
                              for: second, agent: "codex")
        ChatLiveSessionPrefs.set("default-thread", for: project, agent: "codex",
                                 preferenceKey: project)
        ChatLiveSessionPrefs.set("second-thread", for: project, agent: "codex",
                                 preferenceKey: second)
        XCTAssertEqual(ChatPickPrefs.pick(for: second, agent: "codex"),
                       .providerResume("codex", "second-thread"))
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "codex",
                                               preferenceKey: project), "default-thread")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "codex",
                                               preferenceKey: second), "second-thread")
    }

    func testAccountPreferenceSupportsGlobalAndPaneOverride() {
        let project = "codex-account-scope-" + UUID().uuidString
        let pane = project + "\u{1}secondary"
        let oldGlobal = CodexAccountPrefs.global
        defer {
            CodexAccountPrefs.setGlobal(oldGlobal)
            CodexAccountPrefs.clear(for: project)
            CodexAccountPrefs.clear(for: project, preferenceKey: pane)
        }
        CodexAccountPrefs.setGlobal("work")
        XCTAssertEqual(CodexAccountPrefs.account(for: project, preferenceKey: pane), "work")
        CodexAccountPrefs.set("project-account", for: project)
        XCTAssertEqual(CodexAccountPrefs.account(for: project, preferenceKey: pane), "project-account")
        CodexAccountPrefs.set("personal", for: project, preferenceKey: pane)
        XCTAssertEqual(CodexAccountPrefs.account(for: project, preferenceKey: pane), "personal")
        CodexAccountPrefs.clear(for: project, preferenceKey: pane)
        XCTAssertEqual(CodexAccountPrefs.account(for: project, preferenceKey: pane), "project-account")
        CodexAccountPrefs.clear(for: project)
        XCTAssertEqual(CodexAccountPrefs.account(for: project, preferenceKey: pane), "work")
    }

    func testRemovingProfileClearsGlobalProjectAndPaneReferences() {
        let project = "codex-account-remove-" + UUID().uuidString
        let pane = project + "\u{1}secondary"
        let oldGlobal = CodexAccountPrefs.global
        defer {
            CodexAccountPrefs.setGlobal(oldGlobal)
            CodexAccountPrefs.clear(for: project)
            CodexAccountPrefs.clear(for: project, preferenceKey: pane)
        }
        CodexAccountPrefs.setGlobal("retired")
        CodexAccountPrefs.set("retired", for: project)
        CodexAccountPrefs.set("retired", for: project, preferenceKey: pane)
        CodexAccountPrefs.removeReferences(to: "retired")
        XCTAssertEqual(CodexAccountPrefs.global, "default")
        XCTAssertFalse(CodexAccountPrefs.hasOverride(for: project))
        XCTAssertFalse(CodexAccountPrefs.hasOverride(for: project, preferenceKey: pane))
        XCTAssertEqual(CodexAccountPrefs.account(for: project, preferenceKey: pane), "default")
    }

    func testSessionCacheSeparatesCodexAccounts() {
        let first = CommandemSessions.cacheKey(
            commandemPath: "/cli", project: "p", agent: "codex", account: "default")
        let second = CommandemSessions.cacheKey(
            commandemPath: "/cli", project: "p", agent: "codex", account: "second")
        XCTAssertNotEqual(first, second)
    }
}

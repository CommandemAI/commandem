import Foundation
import XCTest
@testable import CommandemMenuBar

/// A transport-adopted chat must keep the tab's saved account, so a later
/// restart carries `--account <name>` (it recorded "default" before).
@MainActor
final class AdoptedChatAccountTests: XCTestCase {
    private func adopt(agent: String, saved: String?, ledgerAccount: String? = nil, prepare: (String, String) -> Void = { _, _ in }, _ body: (CommandemChat) -> Void) throws {
        let suite = "adopt-acct-defaults-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let old = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        let project = "adopt-acct-" + UUID().uuidString
        let chat = CommandemChat()
        chat.registryPreferenceKey = project + "\u{1}tab:3"
        let input = Pipe(), output = Pipe()
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/bin/cat")
        process.standardInput = input; process.standardOutput = output
        process.standardError = FileHandle.nullDevice
        defer {
            chat.stop()
            try? input.fileHandleForWriting.close()
            process.terminate()
            TestPrefsOverride.active = old
            defaults.removePersistentDomain(forName: suite)
        }
        if let saved {
            AgentAccountPrefs.set(saved, agent: agent, for: project, preferenceKey: chat.registryPreferenceKey)
        }
        prepare(project, chat.registryPreferenceKey)
        XCTAssertNoThrow(try process.run())
        chat.adoptTransportProcess(process, inPipe: input, outPipe: output, project: project, agent: agent,
            transportDir: FileManager.default.temporaryDirectory.appendingPathComponent("adopt-no-dial-" + UUID().uuidString).path,
            transportGeneration: 1, commandemPath: nil, ledgerAccount: ledgerAccount)
        body(chat)
    }

    func testAdoptedChatKeepsTheTabsNamedAccountForRestart() throws {
        try adopt(agent: "antigravity", saved: "example-account") { chat in
            XCTAssertEqual(chat.startedAccount?.account, "example-account")
            let args = CommandemChat.launchArguments(project: "p", mode: "default", resume: "s", fork: false,
                model: "", effort: "", agent: "antigravity", account: chat.startedAccount?.account ?? "")
            XCTAssertEqual(args.firstIndex(of: "--account").map { args[$0 + 1] }, "example-account", "\(args)")
        }
    }

    func testAdoptedMeterUsesLedgerAccountOverTabPreference() throws {
        try adopt(agent: "claude", saved: "share", ledgerAccount: "default") { chat in
            XCTAssertEqual(chat.composerProcessAccount?.account, "default")
            XCTAssertEqual(chat.startedAccount?.account, "default")
        }
    }

    /// Control: a tab with no saved account still adopts as default.
    func testAdoptedChatWithNoSavedAccountStaysDefault() throws {
        try adopt(agent: "antigravity", saved: nil) { chat in
            XCTAssertEqual(chat.startedAccount?.account, "default")
        }
    }

    /// A restart of an adopted chat keeps all four: account, mode, model, effort.
    func testAdoptedChatKeepsSavedModeModelAndEffortForRestart() throws {
        try adopt(agent: "antigravity", saved: "example-account", prepare: { project, key in
            ChatModePrefs.setMode("bypassPermissions", for: project, agent: "antigravity", preferenceKey: key)
            ChatModelPrefs.setModel("gemini-4-carbon-low", for: project, agent: "antigravity", preferenceKey: key)
            ChatEffortPrefs.setEffort("high", for: project, agent: "antigravity", preferenceKey: key)
        }) { chat in
            let a = chat.startArgsForRestart
            XCTAssertEqual(a?.account, "example-account")
            XCTAssertEqual(a?.mode, "bypassPermissions")
            XCTAssertEqual(a?.model, "gemini-4-carbon-low")
            XCTAssertEqual(a?.effort, "high")
        }
    }
}

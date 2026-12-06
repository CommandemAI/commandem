import Foundation
import XCTest
@testable import CommandemMenuBar

/// A transport-adopted chat must keep the tab's saved account, so a later
/// restart carries `--account <name>` (it recorded "default" before).
@MainActor
final class AdoptedChatAccountTests: XCTestCase {
    private func adopt(agent: String, saved: String?, _ body: (CommandemChat) -> Void) throws {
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
        XCTAssertNoThrow(try process.run())
        chat.adoptTransportProcess(process, inPipe: input, outPipe: output, project: project, agent: agent,
            transportDir: FileManager.default.temporaryDirectory.appendingPathComponent("adopt-no-dial-" + UUID().uuidString).path,
            transportGeneration: 1, commandemPath: nil)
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

    /// Control: a tab with no saved account still adopts as default.
    func testAdoptedChatWithNoSavedAccountStaysDefault() throws {
        try adopt(agent: "antigravity", saved: nil) { chat in
            XCTAssertEqual(chat.startedAccount?.account, "default")
        }
    }
}

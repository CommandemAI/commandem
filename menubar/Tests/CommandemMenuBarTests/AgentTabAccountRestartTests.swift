import Foundation
import XCTest
@testable import CommandemMenuBar

/// An Antigravity tab on a named account must keep it across every restart
/// (beta report: restart ran `commandem chat --agent antigravity ...` with no
/// `--account`, so agy used the default home and the conversation was "not
/// found"). Throwaway defaults only.
@MainActor
final class AgentTabAccountRestartTests: XCTestCase {
    private func withScratch(_ body: (String, String) throws -> Void) throws {
        let project = "agy-acct-" + UUID().uuidString
        let key = project + "\u{1}tab:29"
        let suite = "agy-acct-defaults-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let old = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = old
            defaults.removePersistentDomain(forName: suite)
        }
        AgentAccountPrefs.setGlobal("example-account", agent: "antigravity")
        try body(project, key)
    }

    /// Every restart path resolves the account through the pane and hands it to
    /// launchArguments; this pins the argv for each restart-shaped input.
    func testLaunchArgumentsCarryNamedAccountOnEveryRestartShape() {
        for (model, effort, mode) in [("gemini-4-carbon-low", "default", "bypassPermissions"),
                                      ("gemini-4-carbon-low", "high", "bypassPermissions"),
                                      ("default", "default", "plan")] {
            let args = CommandemChat.launchArguments(project: "p", mode: mode, resume: "sess-1", fork: false,
                                                     model: model, effort: effort, agent: "antigravity",
                                                     account: "example-account")
            XCTAssertEqual(args.firstIndex(of: "--account").map { args[$0 + 1] }, "example-account", "\(args)")
        }
    }

    /// A Loadout that names no specific account ("default" = inherit) must not
    /// rewrite a tab that inherits a named account into an explicit "default".
    func testLoadoutWithInheritedAccountKeepsTabsNamedAccount() throws {
        try withScratch { project, key in
            let r = ChatPaneView.loadoutPaneAccount(requested: "default", agent: "antigravity", project: project,
                                                    preferenceKey: key, catalogLoaded: true,
                                                    known: ["default", "example-account"])
            XCTAssertEqual(r.account, "example-account")
            XCTAssertFalse(r.commit, "inheriting must not write a per-tab override")
            XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "antigravity", for: project, preferenceKey: key))
        }
    }

    /// Before the account catalog loads, `known` is only the placeholder list.
    /// A named Loadout account must not collapse to "default" and be saved.
    func testNamedLoadoutAccountSurvivesAnUnloadedCatalog() throws {
        try withScratch { project, key in
            let r = ChatPaneView.loadoutPaneAccount(requested: "example-account", agent: "antigravity",
                                                    project: project, preferenceKey: key,
                                                    catalogLoaded: false, known: ["default"])
            XCTAssertEqual(r.account, "example-account")
        }
    }

    /// Control: a named, known account is still an explicit saved choice.
    func testNamedKnownLoadoutAccountIsStillCommitted() throws {
        try withScratch { project, key in
            let r = ChatPaneView.loadoutPaneAccount(requested: "other", agent: "antigravity", project: project,
                                                    preferenceKey: key, catalogLoaded: true,
                                                    known: ["default", "example-account", "other"])
            XCTAssertEqual(r.account, "other")
            XCTAssertTrue(r.commit)
        }
    }
}

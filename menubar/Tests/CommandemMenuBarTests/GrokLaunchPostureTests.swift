import XCTest
@testable import CommandemMenuBar

/// Grok Build has one qualified posture (default mode, standard autonomy, no
/// elevation/override, live approval). The Grok tab must reach it whatever
/// mode the user stored for another agent or an older Grok selection.
@MainActor
final class GrokLaunchPostureTests: XCTestCase {
    func testGrokAsksEverythingUnlessFullIsExplicit() {
        for stored in ["bypassPermissions", "acceptEdits", "plan", "default", ""] {
            let args = CommandemChat.launchArguments(project: "p", mode: stored, resume: nil,
                                                     fork: false, model: "", effort: "default", agent: "grok")
            XCTAssertEqual(args, ["chat", "--agent", "grok", "--mode", "default", "--approve", "p"],
                           "stored mode \(stored)")
        }
    }

    func testGrokNeverCarriesAutonomyOrElevationFlags() {
        let args = CommandemChat.launchArguments(project: "p", mode: "bypassPermissions", resume: nil,
                                                 fork: false, model: "", effort: "high", agent: "grok")
        // Bypass mode without the full tier is guarded bypass: unsupported, so it asks.
        XCTAssertEqual(args, ["chat", "--agent", "grok", "--mode", "default", "--approve", "p"])
        for banned in ["--autonomy", "--allow-elevated", "--allow-override", "--effort"] {
            XCTAssertFalse(args.contains(banned), banned)
        }
    }

    func testGrokAndMuseFullIsExplicitAndStillWatched() {
        for agent in ["grok", "muse"] {
            let full = CommandemChat.launchArguments(project: "p", mode: "bypassPermissions", resume: nil,
                fork: false, model: "", effort: "high", agent: agent, autonomy: "full")
            XCTAssertEqual(full, ["chat", "--agent", agent, "--mode", "bypassPermissions", "--autonomy", "full", "--approve", "p"], agent)
            for guarded in ["guarded", "guarded-web", "standard"] {
                let args = CommandemChat.launchArguments(project: "p", mode: "bypassPermissions", resume: nil,
                    fork: false, model: "", effort: "default", agent: agent, autonomy: guarded)
                XCTAssertEqual(args, ["chat", "--agent", agent, "--mode", "default", "--approve", "p"], "\(agent) \(guarded)")
            }
            // Ask-everything stays ask-everything even with the full tier stored.
            let ask = CommandemChat.launchArguments(project: "p", mode: "default", resume: nil,
                fork: false, model: "", effort: "default", agent: agent, autonomy: "full")
            XCTAssertFalse(ask.contains("--autonomy"), agent)
        }
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "grok", configured: "full"), "full")
    }

    func testOtherAgentsUnchanged() {
        let args = CommandemChat.launchArguments(project: "p", mode: "plan", resume: nil,
                                                 fork: false, model: "", effort: "default", agent: "codex")
        XCTAssertEqual(args, ["chat", "--agent", "codex", "--mode", "plan", "p"])
    }
    func testSettingsDisclosureMatchesTheQualifiedGrokChatLaunch() {
        let args = CommandemChat.launchArguments(project: "p", mode: "default", resume: nil,
            fork: false, model: "", effort: "default", agent: "grok")
        XCTAssertTrue(args.contains("--approve"), "The disclosure is checked against the actual watched route")
        let text = SettingsWindowView.grokSupportSummary.lowercased()
        XCTAssertFalse(text.contains("experimental"), "Grok is no longer a preview agent (owner, 2026-12-10)")
        XCTAssertTrue(text.contains("chat"))
        XCTAssertTrue(text.contains("approval"))
        XCTAssertFalse(text.contains("not a chat provider"))
        XCTAssertFalse(text.contains("terminal dispatch only"))
        XCTAssertFalse(text.contains("no model catalog"), "a model list is read from Grok now")
        XCTAssertTrue(text.contains("model"))
        XCTAssertTrue(text.contains("named accounts"))
        XCTAssertTrue(text.contains("not verified"))
    }

}

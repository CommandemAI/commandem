import XCTest
@testable import CommandemMenuBar

/// Grok Build has one qualified posture (default mode, standard autonomy, no
/// elevation/override, live approval). The Grok tab must reach it whatever
/// mode the user stored for another agent or an older Grok selection.
@MainActor
final class GrokLaunchPostureTests: XCTestCase {
    func testGrokAlwaysLaunchesDefaultModeWithApproval() {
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
        for banned in ["--autonomy", "--allow-elevated", "--allow-override", "--effort"] {
            XCTAssertFalse(args.contains(banned), banned)
        }
        XCTAssertNil(CommandemChat.launchAutonomy(agent: "grok", configured: "full"))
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
        XCTAssertTrue(text.contains("experimental"))
        XCTAssertTrue(text.contains("chat"))
        XCTAssertTrue(text.contains("approval"))
        XCTAssertFalse(text.contains("not a chat provider"))
        XCTAssertFalse(text.contains("terminal dispatch only"))
        XCTAssertTrue(text.contains("no model catalog"))
        XCTAssertTrue(text.contains("account profiles"))
    }

}

import XCTest
@testable import CommandemMenuBar

final class QuitSweepSkipListTests: XCTestCase {
    func testPrivacySkipsOnlyEligibleProjectHistory() {
        let name = "commandem.test.terminal-history.\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: name)!
        defer { defaults.removePersistentDomain(forName: name) }
        defaults.set("incognito", forKey: PrivacyModePrefs.projectKey("Private"))
        defaults.set("strict", forKey: PrivacyModePrefs.projectKey("Strict"))
        XCTAssertEqual(TerminalPersistence.quitArguments(projects: ["Strict", "Open", "Private"], defaults: defaults),
                       TerminalPersistence.closeAllArguments + ["--save-scrollback", "--skip-project", "Private", "--skip-project", "Strict"])
        defaults.set(false, forKey: TerminalHistoryPreference.key)
        XCTAssertEqual(TerminalPersistence.quitArguments(projects: ["Open"], defaults: defaults),
                       TerminalPersistence.closeAllArguments)
    }

    func testQuitSkipsProjectThatWasPrivateMidSession() {
        for mode: PrivacyMode in [.incognito, .strict] {
            let name = "commandem.test.terminal-history.\(UUID().uuidString)"
            let defaults = ScratchDefaults(suiteName: name)!
            defer { defaults.removePersistentDomain(forName: name) }
            PrivacyModePrefs.set(mode, project: "Private", defaults: defaults)
            PrivacyModePrefs.set(.standard, project: "Private", defaults: defaults)

            var args: [String] = []
            XCTAssertTrue(TerminalPersistence.sweepUnlessKept(defaults: defaults, projects: ["Private", "Open"]) {
                args = $0
                return true
            })
            XCTAssertEqual(args, TerminalPersistence.closeAllArguments
                           + ["--save-scrollback", "--skip-project", "Private"])
        }
    }
}

import Foundation
import XCTest
@testable import CommandemMenuBar

/// Precedence at launch: explicit app key, then the CLI pref (settings.toml
/// `autonomy`), then the shipped default. Throwaway defaults suite only.
@MainActor
final class PrefsSyncLaunchAutonomyTests: XCTestCase {
    private func withDefaults(_ body: (UserDefaults) throws -> Void) throws {
        let suite = "launch-autonomy-" + UUID().uuidString
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        try body(defaults)
    }

    func testUnsetAppKeyAdoptsTheCLIPrefAndTheSettingsValueFollows() throws {
        try withDefaults { defaults in
            let sync = PrefsSync()
            XCTAssertEqual(ChatAutonomyPrefs.effective(defaults), ChatAutonomyPrefs.defaultTier)
            let json = Data(#"{"settings":{"autonomy":"guarded"}}"#.utf8)
            let configured = PrefsSync.launchAutonomy(fromPrefsJSON: json)
            XCTAssertEqual(configured, "guarded")
            XCTAssertTrue(sync.adoptLaunchAutonomy(configured, expectedRevision: sync.autoResumeAfterLimitRevision, defaults: defaults))
            XCTAssertEqual(ChatAutonomyPrefs.effective(defaults), "guarded")
            XCTAssertEqual(ChatAutonomyPrefs.effective(agent: "codex", defaults: defaults), "guarded")
        }
    }

    func testAnExplicitAppChoiceWinsOverTheCLIPref() throws {
        try withDefaults { defaults in
            defaults.set("full", forKey: ChatAutonomyPrefs.key)
            let sync = PrefsSync()
            XCTAssertFalse(sync.adoptLaunchAutonomy("guarded", expectedRevision: sync.autoResumeAfterLimitRevision, defaults: defaults))
            XCTAssertEqual(ChatAutonomyPrefs.effective(defaults), "full")
        }
    }

    func testNoCLIPrefOrAnInvalidOneKeepsTheShippedDefault() throws {
        try withDefaults { defaults in
            let sync = PrefsSync()
            let revision = sync.autoResumeAfterLimitRevision
            XCTAssertFalse(sync.adoptLaunchAutonomy(nil, expectedRevision: revision, defaults: defaults))
            XCTAssertFalse(sync.adoptLaunchAutonomy("", expectedRevision: revision, defaults: defaults))
            XCTAssertFalse(sync.adoptLaunchAutonomy("yolo", expectedRevision: revision, defaults: defaults))
            XCTAssertNil(defaults.object(forKey: ChatAutonomyPrefs.key))
            XCTAssertEqual(ChatAutonomyPrefs.effective(defaults), ChatAutonomyPrefs.defaultTier)
            XCTAssertNil(PrefsSync.launchAutonomy(fromPrefsJSON: Data(#"{"settings":{}}"#.utf8)))
        }
    }
}

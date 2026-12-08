import Foundation
import XCTest
@testable import CommandemMenuBar

/// Precedence at launch: explicit app key, then the CLI pref (settings.toml
/// `autonomy`), then the shipped default. Throwaway defaults suite only.
@MainActor
final class PrefsSyncLaunchAutonomyTests: XCTestCase {
    private func withDefaults(_ body: (UserDefaults) throws -> Void) throws {
        let suite = "launch-autonomy-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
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

    /// The real launch entry: start(commandemPath:) fetches prefs (faked here),
    /// decodes the envelope and adopts. No CLI is run and the real defaults
    /// domain is never touched.
    func testLaunchEntryAdoptsTheFetchedAutonomyIntoTheSuite() async throws {
        let suite = "launch-entry-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let sync = PrefsSync()
        sync.defaults = defaults
        var fetches = 0
        sync.fetchPrefs = { _ in
            fetches += 1
            return (true, #"{"settings":{"autonomy":"guarded"}}"#)
        }
        let launch = try XCTUnwrap(sync.start(commandemPath: { nil }))
        await launch.value
        XCTAssertEqual(fetches, 1)
        XCTAssertEqual(defaults.string(forKey: ChatAutonomyPrefs.key), "guarded")
        XCTAssertEqual(ChatAutonomyPrefs.effective(agent: "claude", defaults: defaults), "guarded")
    }

    func testLaunchEntryKeepsAnExplicitAppChoice() async throws {
        let suite = "launch-entry-keep-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set("full", forKey: ChatAutonomyPrefs.key)
        let sync = PrefsSync()
        sync.defaults = defaults
        sync.fetchPrefs = { _ in (true, #"{"settings":{"autonomy":"guarded"}}"#) }
        await (try XCTUnwrap(sync.start(commandemPath: { nil }))).value
        XCTAssertEqual(defaults.string(forKey: ChatAutonomyPrefs.key), "full")
    }
}

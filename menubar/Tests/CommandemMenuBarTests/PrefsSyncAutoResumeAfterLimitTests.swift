import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class PrefsSyncAutoResumeAfterLimitTests: XCTestCase {
    private final class RecordingDefaults: UserDefaults {
        var changes: [String] = []
        private var apiDepth = 0
        override func set(_ value: Any?, forKey key: String) {
            let topLevel = apiDepth == 0
            apiDepth += 1
            defer { apiDepth -= 1 }
            if topLevel { changes.append(key) }
            super.set(value, forKey: key)
        }
    }

    private func withDefaults(_ body: (RecordingDefaults) throws -> Void) throws {
        let suite = "limit-resume-adoption-" + UUID().uuidString
        let defaults = try XCTUnwrap(RecordingDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        try body(defaults)
    }

    private func json(_ value: Any? = nil) throws -> Data {
        let settings = value.map { ["auto_resume_after_limit": $0] } ?? [:]
        return try JSONSerialization.data(withJSONObject: ["settings": settings])
    }

    func testLaunchNilDefaultsOnAndCompareGatesOnlyTheCanonicalMirror() throws {
        try withDefaults { defaults in
            let sync = PrefsSync()
            let revision = sync.autoResumeAfterLimitRevision
            XCTAssertTrue(sync.adoptLaunchAutoResumeAfterLimit(nil, expectedRevision: revision, defaults: defaults))
            XCTAssertTrue(defaults.changes.isEmpty, "an absent mirror already resolves on")
            XCTAssertNil(defaults.object(forKey: ChatLimitResumePrefs.defaultKey))
            XCTAssertTrue(sync.adoptLaunchAutoResumeAfterLimit(false, expectedRevision: revision, defaults: defaults))
            XCTAssertEqual(defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool, false)
            XCTAssertEqual(defaults.changes, [ChatLimitResumePrefs.defaultKey])
            XCTAssertTrue(sync.adoptLaunchAutoResumeAfterLimit(false, expectedRevision: revision, defaults: defaults))
            XCTAssertEqual(defaults.changes.count, 1, "equal adoption must be quiet")
            XCTAssertTrue(sync.adoptLaunchAutoResumeAfterLimit(nil, expectedRevision: revision, defaults: defaults))
            XCTAssertEqual(defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool, true)
            XCTAssertEqual(Set(defaults.changes), [ChatLimitResumePrefs.defaultKey])
        }
    }

    func testAcknowledgedToggleRetiresOlderLaunchAndStaleAcknowledgements() throws {
        try withDefaults { defaults in
            let sync = PrefsSync()
            let older = sync.autoResumeAfterLimitRevision
            XCTAssertTrue(sync.acknowledgeAutoResumeAfterLimit(false, expectedRevision: older, defaults: defaults))
            XCTAssertFalse(sync.adoptLaunchAutoResumeAfterLimit(true, expectedRevision: older, defaults: defaults))
            XCTAssertFalse(sync.acknowledgeAutoResumeAfterLimit(true, expectedRevision: older, defaults: defaults))
            XCTAssertEqual(defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool, false)
            XCTAssertEqual(defaults.changes, [ChatLimitResumePrefs.defaultKey])
            let latest = sync.autoResumeAfterLimitRevision
            XCTAssertTrue(sync.acknowledgeAutoResumeAfterLimit(false, expectedRevision: latest, defaults: defaults))
            XCTAssertGreaterThan(sync.autoResumeAfterLimitRevision, latest)
            XCTAssertEqual(defaults.changes.count, 1, "equal acknowledged value retires old reads without a write")
        }
    }

    func testSavedJSONAdoptsEffectiveChangesAndClearRestoresOn() throws {
        try withDefaults { defaults in
            let sync = PrefsSync()
            _ = try sync.adoptSavedSettingsJSON(json(false), previousJSON: json(), defaults: defaults)
            XCTAssertEqual(defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool, false)
            _ = try sync.adoptSavedSettingsJSON(json(), previousJSON: json(false), defaults: defaults)
            XCTAssertEqual(defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool, true)
            XCTAssertEqual(defaults.changes, [ChatLimitResumePrefs.defaultKey, ChatLimitResumePrefs.defaultKey])
        }
    }

    func testEquivalentSavedJSONPreservesDriftingMirrorAndRetiresLaunch() throws {
        try withDefaults { defaults in
            defaults.set(false, forKey: ChatLimitResumePrefs.defaultKey)
            defaults.changes.removeAll()
            let sync = PrefsSync()
            let older = sync.autoResumeAfterLimitRevision
            _ = try sync.adoptSavedSettingsJSON(json(true), previousJSON: json(), defaults: defaults)
            XCTAssertTrue(defaults.changes.isEmpty, "nil and explicit true have the same configured effect")
            XCTAssertEqual(defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool, false)
            XCTAssertFalse(sync.adoptLaunchAutoResumeAfterLimit(true, expectedRevision: older, defaults: defaults))
            defaults.set(true, forKey: ChatLimitResumePrefs.defaultKey)
            defaults.changes.removeAll()
            _ = try sync.adoptSavedSettingsJSON(json(false), previousJSON: json(false), defaults: defaults)
            XCTAssertTrue(defaults.changes.isEmpty, "unchanged configured off must not reset a drifting mirror")
        }
    }

    func testInvalidSavedBooleanCannotMutateOrRetireValidLaunch() throws {
        try withDefaults { defaults in
            let sync = PrefsSync()
            let older = sync.autoResumeAfterLimitRevision
            XCTAssertThrowsError(try sync.adoptSavedSettingsJSON(json("false"), previousJSON: json(), defaults: defaults))
            XCTAssertTrue(defaults.changes.isEmpty)
            XCTAssertEqual(sync.autoResumeAfterLimitRevision, older)
            XCTAssertTrue(sync.adoptLaunchAutoResumeAfterLimit(false, expectedRevision: older, defaults: defaults))
        }
    }
}

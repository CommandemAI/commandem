import XCTest
@testable import CommandemMenuBar

// The second-pane pin default (owner feedback 2026-08-14: "the code diff
// pane should not be prioritized so heavily"). The pin lands on Roadmap for
// a project with a manifest, Chat otherwise -- NEVER silently Diff; and the
// one-time migration forgets the Diff tabs the OLD forced default persisted,
// exactly once, without touching explicit per-project default views.
@MainActor
final class PinDefaultTabTests: XCTestCase {

    func testPinDefaultNeverDiff() {
        XCTAssertEqual(CommandemWindowView.pinDefaultTab(hasManifest: true), .overview)
        XCTAssertEqual(CommandemWindowView.pinDefaultTab(hasManifest: false), .chat)
    }

    func testDiffTabMigrationRunsExactlyOnce() {
        // ISOLATION: ChatTabPrefs.migrateAwayFromDiffOnce reads its
        // `diffMigrationFlag` via the injectable `defaults:` parameter,
        // defaulting to TestPrefsOverride.defaults -- armed here so this
        // one-time sweep's flag lives in an isolated suite instead of
        // racing other `swift test` processes on the real, shared
        // UserDefaults.standard domain.
        let suiteName = "commandem-pin-default-tab-test-\(UUID().uuidString)"
        let d = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = d
        let keys = ["commandem.tab.migrate-proj-a",
                    "commandem.tab.migrate-proj-b\u{1}secondary",
                    "commandem.tab.migrate-proj-c",
                    "commandem.defaultView.migrate-proj-a"]
        defer {
            TestPrefsOverride.active = nil
            d.removePersistentDomain(forName: suiteName)
        }
        d.set("Diff", forKey: keys[0])       // old forced default: reset
        d.set("Diff", forKey: keys[1])       // secondary pane too: reset
        d.set("Roadmap", forKey: keys[2])    // non-Diff: untouched
        d.set("Diff", forKey: keys[3])       // EXPLICIT default view: untouched

        let reset = ChatTabPrefs.migrateAwayFromDiffOnce()
        XCTAssertGreaterThanOrEqual(reset, 2, "both persisted Diff tabs reset")
        XCTAssertNil(d.string(forKey: keys[0]))
        XCTAssertNil(d.string(forKey: keys[1]))
        XCTAssertEqual(d.string(forKey: keys[2]), "Roadmap", "non-Diff tabs survive")
        XCTAssertEqual(d.string(forKey: keys[3]), "Diff",
                       "an explicit per-project default view is a choice; never reset")

        // Once-ness: a Diff tab persisted AFTER the sweep is a choice.
        d.set("Diff", forKey: keys[0])
        XCTAssertEqual(ChatTabPrefs.migrateAwayFromDiffOnce(), 0,
                       "the sweep must never run twice")
        XCTAssertEqual(d.string(forKey: keys[0]), "Diff")
    }
}

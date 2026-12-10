import XCTest
@testable import CommandemMenuBar

final class FreshInstallDefaultsTests: XCTestCase {
    private var suite: String!
    private var d: UserDefaults!
    override func setUp() {
        suite = "fresh-install-defaults-\(UUID().uuidString)"
        d = ScratchDefaults(suiteName: suite)!
    }
    override func tearDown() { d.removePersistentDomain(forName: suite) }

    func testFreshInstallGetsEachNewDefault() {
        FreshInstallDefaults.seedIfFresh(d, existingKeys: [])
        XCTAssertEqual(d.string(forKey: ThemePrefs.presetKey), "midnight")
        XCTAssertEqual(d.string(forKey: ThemePrefs.modeKey), AppearanceMode.dark.rawValue)
        XCTAssertEqual(d.string(forKey: TranscriptLookPrefs.densityKey), "relaxed")
        XCTAssertEqual(d.string(forKey: TranscriptLookPrefs.columnKey), "leading")
        XCTAssertEqual(d.integer(forKey: TranscriptLookPrefs.measureKey), 0)
        XCTAssertNotNil(d.object(forKey: TranscriptLookPrefs.measureKey))
        XCTAssertEqual(d.string(forKey: TranscriptLookPrefs.userFillKey), "solid")
        XCTAssertEqual(d.string(forKey: TranscriptLookPrefs.agentFillKey), "none")
        XCTAssertEqual(d.string(forKey: "commandem.sidebarGroup"), "groups")
        XCTAssertEqual(d.string(forKey: "commandem.sortMode"), "recent")
        XCTAssertEqual(d.object(forKey: "commandem.tabBarIconsOnly") as? Bool, true)
        XCTAssertEqual(d.string(forKey: "commandem.plan.view"), "Timeline")
        XCTAssertEqual(d.string(forKey: "commandem.defaultChatModel"), "opus")
        XCTAssertEqual(d.string(forKey: "commandem.defaultChatEffort"), "high")
        // Owner 2026-12-10: a flagged Opus turn retries on Sonnet. The fallback
        // must differ from the default model or retryFlaggedOnFallback is a no-op.
        XCTAssertEqual(d.string(forKey: "commandem.flagFallbackModel"), "sonnet")
        // Effective value: the @AppStorage fallback literal is "opus" when unset.
        XCTAssertNotEqual(d.string(forKey: "commandem.flagFallbackModel") ?? "opus",
                          d.string(forKey: "commandem.defaultChatModel"))
        XCTAssertEqual(d.object(forKey: "commandem.chatAutoContinueDefaultOn") as? Bool, false)
        XCTAssertEqual(d.object(forKey: "commandem.chat.autoContinueDelaySec") as? Double, 600)
        XCTAssertEqual(d.string(forKey: "commandem.notifications.delivery.plan"), "silent")
        XCTAssertEqual(d.string(forKey: "commandem.notifications.delivery.blocked"), "critical")
        for k in FreshInstallDefaults.neverSeeded { XCTAssertNil(d.object(forKey: k), k) }
        // Full auto with the sandbox: already the code default, not seeded.
        XCTAssertNil(d.object(forKey: ChatModePrefs.defaultKey))
        XCTAssertEqual(ChatAutonomyPrefs.effective(d), "full")
    }

    func testExistingUserIsUntouched() {
        d.set("system", forKey: ThemePrefs.presetKey)
        let written = FreshInstallDefaults.seedIfFresh(d, existingKeys: ["commandem.themePreset"])
        XCTAssertEqual(written, [])
        XCTAssertEqual(d.string(forKey: ThemePrefs.presetKey), "system")
        XCTAssertNil(d.object(forKey: "commandem.sortMode"))
        XCTAssertEqual(FreshInstallDefaults.seedIfFresh(d, existingKeys: ["firstRun.setupProgress"]), [])
    }

    func testPresentKeyIsNeverOverwritten() {
        d.set("name", forKey: "commandem.sortMode")
        FreshInstallDefaults.seedIfFresh(d, existingKeys: [])
        XCTAssertEqual(d.string(forKey: "commandem.sortMode"), "name")
    }
}

final class FirstRunTourTests: XCTestCase {
    func testTourIsShortAndEnds() {
        XCTAssertEqual(FirstRunTour.pages.count, 3)
        XCTAssertEqual(FirstRunTour.next(after: 0), 1)
        XCTAssertNil(FirstRunTour.next(after: 2))
        XCTAssertEqual(FirstRunTour.skipLabel, "Skip tour")
    }

    func testTourStepComesAfterSignInAndDecodes() throws {
        let p = FirstRunSetupProgress(step: .tour)
        let back = try JSONDecoder().decode(FirstRunSetupProgress.self, from: JSONEncoder().encode(p))
        XCTAssertEqual(back.step, .tour)
        XCTAssertEqual(FirstRunSetupProgress.Step.tour.rawValue, "tour")
    }
}

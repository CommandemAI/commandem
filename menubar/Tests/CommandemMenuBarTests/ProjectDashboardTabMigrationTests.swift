import XCTest
@testable import CommandemMenuBar

/// Approved Overview migration: untouched projects adopt Overview while explicit
/// saved choices keep their meaning. Pure string inputs; no preference writes.
final class ProjectDashboardTabMigrationTests: XCTestCase {
    func testUnsavedProjectWithNoGlobalChoiceAdoptsOverview() {
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "Fixture", mapRaw: "", defaultRaw: "").rawValue,
                       "overview")
    }

    func testMalformedUnsavedInputsUseOverviewWithoutChangingTheirBytes() {
        let projectRaw = "{invalid"
        let globalRaw = "future-tab"
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "Fixture", mapRaw: projectRaw,
                                              defaultRaw: globalRaw).rawValue, "overview")
        XCTAssertEqual(projectRaw, "{invalid")
        XCTAssertEqual(globalRaw, "future-tab")
    }

    func testEveryExistingSavedProjectChoiceWinsOverGlobal() {
        for tab in [RoadmapTab.missions, .campaigns, .news] {
            let saved = RoadmapTabPrefs.serialize(["Fixture": tab, "Other": .news])
            XCTAssertEqual(RoadmapTabPrefs.resolve(project: "Fixture", mapRaw: saved,
                                                  defaultRaw: "campaigns"), tab)
            XCTAssertEqual(RoadmapTabPrefs.parse(saved)["Other"], .news)
        }
    }

    func testEveryExistingExplicitGlobalChoiceIsPreserved() {
        for tab in [RoadmapTab.missions, .campaigns, .news] {
            XCTAssertEqual(RoadmapTabPrefs.resolve(project: "Fixture", mapRaw: "",
                                                  defaultRaw: tab.rawValue), tab)
        }
    }

    func testUnknownProjectChoiceStillHonorsRecognizedSavedGlobal() {
        let raw = #"{"Fixture":"future-tab","Other":"missions"}"#
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "Fixture", mapRaw: raw, defaultRaw: "news"), .news)
        XCTAssertEqual(RoadmapTabPrefs.parse(raw)["Other"], .missions)
    }

    func testOverviewHasNamedNavigationIdentityAndRoundTripsAsSavedChoice() {
        let overview = RoadmapTab(rawValue: "overview")
        XCTAssertEqual(overview?.label, "Overview")
        XCTAssertFalse(overview?.systemImage.isEmpty ?? true, "Overview needs a visible navigation symbol")
        guard let overview else { return XCTFail("Overview must be a recognized saved tab") }
        let saved = RoadmapTabPrefs.updating("", project: "Fixture", tab: overview)
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "Fixture", mapRaw: saved, defaultRaw: "missions"), overview)
    }
}

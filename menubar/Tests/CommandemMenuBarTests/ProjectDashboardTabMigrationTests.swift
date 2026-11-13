import XCTest
@testable import CommandemMenuBar

/// Approved Overview migration: untouched projects adopt Overview while explicit
/// saved choices keep their meaning. Overview is now a project-level tab, so the
/// landing is asserted where it happens: a restored Roadmap pane for a project
/// with no recognized choice of its own opens Overview (`restoringRetiredSubTab`),
/// and a NEW project with a manifest starts on it (`pinDefaultTab`). The pane's
/// own `resolve` no longer returns the retired sub-tab; that is asserted too.
@MainActor
final class ProjectDashboardTabMigrationTests: XCTestCase {
    private func withDefaults(_ values: [String: String], _ body: () throws -> Void) rethrows {
        let name = "dashboard-migration-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: name)!
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil; defaults.removePersistentDomain(forName: name) }
        for (k, v) in values { defaults.set(v, forKey: k) }
        try body()
    }

    func testUnsavedProjectWithNoGlobalChoiceAdoptsOverview() {
        withDefaults([:]) {
            XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "Fixture"), .overview,
                           "an untouched project's restored Roadmap pane lands on Overview")
        }
        XCTAssertEqual(RoadmapTabPrefs.landingSubTab(project: "Fixture", mapRaw: "", defaultRaw: "").rawValue, "overview")
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "Fixture", mapRaw: "", defaultRaw: "").rawValue, "missions",
                       "a pane that IS Roadmap opens its first real sub-tab")
        XCTAssertEqual(CommandemWindowView.pinDefaultTab(hasManifest: true), .overview,
                       "a new project with a manifest starts on Overview")
    }

    func testMalformedUnsavedInputsUseOverviewWithoutChangingTheirBytes() {
        let projectRaw = "{invalid"
        let globalRaw = "future-tab"
        withDefaults([RoadmapTabPrefs.perProjectKey: projectRaw, RoadmapTabPrefs.defaultTabKey: globalRaw]) {
            XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "Fixture"), .overview)
            XCTAssertEqual(TestPrefsOverride.defaults.string(forKey: RoadmapTabPrefs.perProjectKey), projectRaw)
            XCTAssertEqual(TestPrefsOverride.defaults.string(forKey: RoadmapTabPrefs.defaultTabKey), globalRaw)
        }
        XCTAssertEqual(RoadmapTabPrefs.landingSubTab(project: "Fixture", mapRaw: projectRaw,
                                                     defaultRaw: globalRaw).rawValue, "overview")
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "Fixture", mapRaw: projectRaw, defaultRaw: globalRaw).rawValue, "missions")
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
        // The stored value still means Overview at project level...
        XCTAssertEqual(RoadmapTabPrefs.landingSubTab(project: "Fixture", mapRaw: saved, defaultRaw: "missions"), overview)
        withDefaults([RoadmapTabPrefs.perProjectKey: #"{"Fixture":"overview"}"#]) {
            XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "Fixture"), .overview)
        }
        // ...while Roadmap itself no longer offers it as a sub-tab (it shows Missions).
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "Fixture", mapRaw: #"{"Fixture":"overview"}"#,
                                               defaultRaw: "missions"), .missions)
    }
}

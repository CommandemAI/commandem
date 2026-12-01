import Foundation
import XCTest
@testable import CommandemMenuBar

final class SidebarProjectSectionsTests: XCTestCase {
    func testCondensedRailRetainsNamedBoundariesAndOneAvatarPerProject() throws {
        let projects = try JSONDecoder().decode([CommandemProject].self, from: Data("""
        [
          {"name":"Pin","working_dir":"/fixture/pin","smart_groups":["Dirty"]},
          {"name":"Smart","working_dir":"/fixture/smart","smart_groups":["Dirty","Overlap"]},
          {"name":"Wait","working_dir":"/fixture/wait"},
          {"name":"Run","working_dir":"/fixture/run"},
          {"name":"Hidden","working_dir":"/fixture/hidden","smart_groups":["Hidden only"]},
          {"name":"Rest","working_dir":"/fixture/rest"}
        ]
        """.utf8))
        let full = SidebarProjectSection.status(
            projects: projects, pinned: ["Pin"],
            waiting: projects.filter { ["Smart", "Wait"].contains($0.name) },
            active: projects.filter { $0.name == "Run" },
            idle: projects.filter { ["Hidden", "Rest"].contains($0.name) },
            arrange: { $0 })
        XCTAssertEqual(full.map(\.title), [
            "Pinned", "◈ Dirty", "◈ Hidden only", "◈ Overlap", "Waiting on you", "Active", "Idle"
        ])
        XCTAssertEqual(full.first { $0.title == "◈ Dirty" }?.projects.map(\.name), ["Pin", "Smart"])

        // Plant the old flat-rail behavior while keeping the same avatars.
        // The boundary assertion must fail even though the row assertion passes.
        let plantFlatRail = ProcessInfo.processInfo.environment["COMMANDEM_TEST_PLANT_FLAT_SIDEBAR"] == "1"
        let source = plantFlatRail
            ? [SidebarProjectSection("Projects", projects: full.flatMap(\.projects))]
            : full
        let rail = SidebarProjectSection.compact(source) { $0.name != "Hidden" }

        XCTAssertEqual(rail.flatMap(\.projects).map(\.name), ["Pin", "Smart", "Wait", "Run", "Rest"])
        XCTAssertEqual(rail.map(\.title), ["Pinned", "◈ Dirty", "Waiting on you", "Active", "Idle"])
    }
}

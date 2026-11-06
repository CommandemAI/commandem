import XCTest
@testable import CommandemMenuBar

final class MonitorsWidgetTests: XCTestCase {
    func testStoredChecksDiscloseTheirRecordedTime() throws {
        let raw = #"{"results":[{"project":"API","url":"local","status":"down","latency_ms":23,"checked_at":"2026-11-05T10:00:00Z"},{"project":"New","url":"local","status":"unknown","latency_ms":0}]}"#
        let env = try JSONDecoder().decode(MonitorsWidgetEnvelope.self, from: Data(raw.utf8))
        let text = String(MonitorsWidgetDocument.render(.init(checks: env.results, deploys: [])).characters)
        XCTAssertTrue(text.contains("last recorded 2026-11-05T10:00:00Z"))
        XCTAssertTrue(text.contains("no recorded check time"))
        XCTAssertTrue(text.contains("down"))
        XCTAssertTrue(text.contains("unknown"))
    }
    func testDocumentAndNavigation() {
        let rows = HomeFleetFixture().monitors
        let doc = MonitorsWidgetDocument.render(rows)
        let text = String(doc.characters)
        for key in ["API Server", "up", "42 ms", "v1.4", "12.5s"] { XCTAssertTrue(text.contains(key), key) }
        XCTAssertEqual(doc.runs.compactMap(\.link), [HomeWidgetLink.url("monitors", 0, "open"), HomeWidgetLink.url("monitors", 1, "open")])
        XCTAssertEqual(rows.projects, ["API Server", "API Server"])
    }
    func testLatestDeployAndProjectSelection() throws {
        let raw = #"{"deploys":[{"ts":"2026-09-18T13:00:00Z","project":"API","version":"old","ok":true,"duration_s":2},{"ts":"2026-09-18T10:00:00-04:00","project":"API","version":"latest","ok":false,"duration_s":3}]}"#
        let history = try JSONDecoder().decode(MonitorsDeployEnvelope.self, from: Data(raw.utf8))
        XCTAssertEqual(history.latest?.version, "latest")
        let wire = try JSONDecoder().decode(MonitorsProjectsEnvelope.self, from: Data(#"{"projects":[{"Name":"API","DeployCommand":"make deploy"},{"Name":"Library","DeployCommand":""}]}"#.utf8))
        XCTAssertEqual(wire.deployProjects, ["API"])
        let projects = MonitorsProjectsEnvelope(projects: (0..<8).map { .init(Name: "P\($0)", DeployCommand: "deploy") })
        XCTAssertEqual(projects.deployProjects, ["P0", "P1", "P2", "P3", "P4"])
    }
    func testPartialAndEmptyData() throws {
        let env = try JSONDecoder().decode(MonitorsWidgetEnvelope.self, from: Data(#"{"results":null}"#.utf8))
        XCTAssertNil(env.results)
        let doc = MonitorsWidgetDocument.render(.init(checks: nil, deploys: HomeFleetFixture().monitors.deploys, unavailableDeploys: ["Mobile"]))
        XCTAssertTrue(String(doc.characters).contains("v1.4"))
        XCTAssertTrue(String(doc.characters).contains("Mobile · deploy history unavailable"))
        XCTAssertFalse(MonitorsWidgetDocument.render(.init(checks: [], deploys: [])).characters.isEmpty)
    }
}

import XCTest
@testable import CommandemMenuBar

final class RoadmapDesignDocTests: XCTestCase {
    func testLinkedDesignHeadingAndStatusInMissionDocument() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let file = dir.appendingPathComponent("design.md")
        try "# Linked mission design\n\nEvidence for the change.\n".write(to: file, atomically: true, encoding: .utf8)
        // The CLI supplies the body, resolved path and computed status. Swift
        // consumes that wire payload; it never derives approval from the file.
        let payload: [String: String] = [
            "title": "Design mission", "status": "next", "design": "design.md",
            "design_resolved": file.path, "design_status": "draft",
            "design_body": try String(contentsOf: file, encoding: .utf8),
        ]
        var mission = try JSONDecoder().decode(RoadmapMission.self, from: JSONSerialization.data(withJSONObject: payload))
        let draft = RoadmapView.missionDetailDoc(mission, index: 0, campaigns: []).string
        XCTAssertTrue(draft.contains("Linked mission design"))  // rendered as a heading, not raw "#"
        XCTAssertTrue(draft.contains(RoadmapDesignDocument.statusLabel(mission)))
        XCTAssertEqual(RoadmapDesignDocument.statusLabel(mission), "draft")
        mission.design_status = "approved"
        let approved = RoadmapView.missionDetailDoc(mission, index: 0, campaigns: []).string
        XCTAssertTrue(approved.contains("approved"))
        XCTAssertTrue(approved.contains("Linked mission design"))
    }

    func testByteCapEndsOnLineBoundaryAndOffersEditor() {
        var mission = RoadmapMission(title: "Large design", status: "next")
        mission.design_resolved = "/tmp/design.md"
        mission.design_status = "draft"
        mission.design_body = "# Large design\n" + String(repeating: "Evidence ééé\n", count: 10_000)
        let body = RoadmapDesignDocument.body(mission)
        XCTAssertLessThanOrEqual(body.utf8.count, 48 * 1024)
        XCTAssertTrue(body.hasSuffix("\n"))
        XCTAssertFalse(body.contains("�"))
        XCTAssertTrue(RoadmapDesignDocument.isTruncated(mission))
        XCTAssertTrue(RoadmapView.missionDetailDoc(mission, index: 0, campaigns: []).string.contains("Open in editor"))
        mission.design_body = String(repeating: "x", count: 50_000)
        XCTAssertEqual(RoadmapDesignDocument.body(mission), "")
    }

    func testOlderCLIAndUnknownStatusRemainDraft() throws {
        let mission = try JSONDecoder().decode(RoadmapMission.self, from: Data(#"{"title":"Old mission","status":"next"}"#.utf8))
        XCTAssertEqual(RoadmapDesignDocument.statusLabel(mission), "draft")
        XCTAssertEqual(RoadmapDesignDocument.body(mission), "")
        XCTAssertFalse(RoadmapDesignDocument.isTruncated(mission))
    }

    // The roadmap list carries status + path only; the body arrives through
    // the per-mission `--design N --json` payload the detail sheet fetches.
    func testBodyRidesOnThePerMissionPayloadNotTheList() throws {
        let list = try JSONDecoder().decode(RoadmapMission.self, from: Data(#"{"title":"P","status":"next","design_resolved":"/tmp/d.md","design_status":"draft"}"#.utf8))
        XCTAssertNil(list.design_body)
        XCTAssertEqual(RoadmapDesignDocument.body(list), "")
        let json = "{\"mission\":3,\"design\":{\"design_status\":\"approved\",\"design_resolved\":\"/tmp/d.md\",\"design_body\":\"# Title\\nbody\\n\",\"design_truncated\":false}}"
        let payload = try JSONDecoder().decode(RoadmapDesignPayload.self, from: Data(json.utf8))
        XCTAssertEqual(payload.mission, 3)
        XCTAssertEqual(payload.design.design_body, "# Title\nbody\n")
        XCTAssertEqual(payload.design.design_status, "approved")
    }
}

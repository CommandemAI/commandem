import XCTest
@testable import CommandemMenuBar

final class RoadmapDesignDocTests: XCTestCase {
    func testLinkedDesignHeadingAndStatusInPhaseDocument() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let file = dir.appendingPathComponent("design.md")
        try "# Linked phase design\n\nEvidence for the change.\n".write(to: file, atomically: true, encoding: .utf8)
        // The CLI supplies the body, resolved path and computed status. Swift
        // consumes that wire payload; it never derives approval from the file.
        let payload: [String: String] = [
            "title": "Design phase", "status": "next", "design": "design.md",
            "design_resolved": file.path, "design_status": "draft",
            "design_body": try String(contentsOf: file, encoding: .utf8),
        ]
        var phase = try JSONDecoder().decode(RoadmapPhase.self, from: JSONSerialization.data(withJSONObject: payload))
        let draft = RoadmapView.phaseDetailDoc(phase, index: 0, milestones: []).string
        XCTAssertTrue(draft.contains("Linked phase design"))  // rendered as a heading, not raw "#"
        XCTAssertTrue(draft.contains(RoadmapDesignDocument.statusLabel(phase)))
        XCTAssertEqual(RoadmapDesignDocument.statusLabel(phase), "draft")
        phase.design_status = "approved"
        let approved = RoadmapView.phaseDetailDoc(phase, index: 0, milestones: []).string
        XCTAssertTrue(approved.contains("approved"))
        XCTAssertTrue(approved.contains("Linked phase design"))
    }

    func testByteCapEndsOnLineBoundaryAndOffersEditor() {
        var phase = RoadmapPhase(title: "Large design", status: "next")
        phase.design_resolved = "/tmp/design.md"
        phase.design_status = "draft"
        phase.design_body = "# Large design\n" + String(repeating: "Evidence ééé\n", count: 10_000)
        let body = RoadmapDesignDocument.body(phase)
        XCTAssertLessThanOrEqual(body.utf8.count, 48 * 1024)
        XCTAssertTrue(body.hasSuffix("\n"))
        XCTAssertFalse(body.contains("�"))
        XCTAssertTrue(RoadmapDesignDocument.isTruncated(phase))
        XCTAssertTrue(RoadmapView.phaseDetailDoc(phase, index: 0, milestones: []).string.contains("Open in editor"))
        phase.design_body = String(repeating: "x", count: 50_000)
        XCTAssertEqual(RoadmapDesignDocument.body(phase), "")
    }

    func testOlderCLIAndUnknownStatusRemainDraft() throws {
        let phase = try JSONDecoder().decode(RoadmapPhase.self, from: Data(#"{"title":"Old phase","status":"next"}"#.utf8))
        XCTAssertEqual(RoadmapDesignDocument.statusLabel(phase), "draft")
        XCTAssertEqual(RoadmapDesignDocument.body(phase), "")
        XCTAssertFalse(RoadmapDesignDocument.isTruncated(phase))
    }

    // The roadmap list carries status + path only; the body arrives through
    // the per-phase `--design N --json` payload the detail sheet fetches.
    func testBodyRidesOnThePerPhasePayloadNotTheList() throws {
        let list = try JSONDecoder().decode(RoadmapPhase.self, from: Data(#"{"title":"P","status":"next","design_resolved":"/tmp/d.md","design_status":"draft"}"#.utf8))
        XCTAssertNil(list.design_body)
        XCTAssertEqual(RoadmapDesignDocument.body(list), "")
        let json = "{\"phase\":3,\"design\":{\"design_status\":\"approved\",\"design_resolved\":\"/tmp/d.md\",\"design_body\":\"# Title\\nbody\\n\",\"design_truncated\":false}}"
        let payload = try JSONDecoder().decode(RoadmapDesignPayload.self, from: Data(json.utf8))
        XCTAssertEqual(payload.phase, 3)
        XCTAssertEqual(payload.design.design_body, "# Title\nbody\n")
        XCTAssertEqual(payload.design.design_status, "approved")
    }
}

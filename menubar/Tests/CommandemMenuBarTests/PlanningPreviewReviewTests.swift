import Foundation
import PlanningSyncContract
import XCTest
@testable import CommandemMenuBar

final class PlanningPreviewReviewTests: XCTestCase {
    private func fixturePreview() throws -> [String: Any] {
        var root = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { root.deleteLastPathComponent() }
        let data = try Data(contentsOf: root.appendingPathComponent("testdata/planning-sync-surface-v1.json"))
        let envelope = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        let snapshot = try XCTUnwrap(envelope["planning_sync"] as? [String: Any])
        return try XCTUnwrap((snapshot["previews"] as? [[String: Any]])?.first)
    }

    private func selection(_ preview: [String: Any], source: [String: Any]? = nil,
                           sourceKey: String = "mission_source") throws -> PlanningPreviewSelection {
        var envelope: [String: Any] = ["schema_version": 1, "action": "preview", "preview": preview]
        if let source { envelope[sourceKey] = source }
        return try PlanningPreviewFile.decode(JSONSerialization.data(withJSONObject: envelope))
    }

    func testRemoteIdentityRepresentationAndPrivateSupportSurviveDecoding() throws {
        var preview = try fixturePreview()
        preview["remote_object"] = ["source": preview["source"]!, "remote_kind": "issue", "remote_id": "42"]
        preview["projection_mode"] = "managed_block"
        preview["container"] = ["project": "Commandem", "kind": "mission", "id": "m-parent00"]
        preview["container_field"] = "body"
        let decoded = try selection(preview)
        XCTAssertEqual(decoded.preview.remoteObject?.remoteID, "42")
        XCTAssertEqual(decoded.preview.projectionMode, "managed_block")
        XCTAssertEqual(decoded.preview.container?.id, "m-parent00")
        XCTAssertEqual(decoded.preview.containerField, "body")
        XCTAssertEqual(decoded.preview.privateResources?.support, "supported")
        let text = String(PlanningPreviewDocument.build(decoded).characters)
        for expected in ["Exact remote object: issue · 42", "managed_block", "m-parent00", "Container field: body", "supported", "Inspection only. Sending requires approval."] {
            XCTAssertTrue(text.contains(expected), expected)
        }
    }

    func testWritesRelationshipsCoercionsLossesAndAuthoredOmissionsRemainInspectable() throws {
        var preview = try fixturePreview()
        let target: [String: Any] = ["project": "Commandem", "kind": "mission", "id": "m-target00"]
        preview["relations"] = [["local_relation": "depends_on", "remote_type": "blocks", "target": target]]
        preview["losses"] = [["field": "design", "relation": "depends_on", "target": target,
                               "severity": "blocking", "reason": "Provider has no design field"]]
        preview["blocked"] = true
        let source: [String: Any] = [
            "source": ["ref": preview["source"]!, "revision": preview["source_revision"]!],
            "omissions": [["kind": "mission_comments", "count": 3, "reason": "Comments belong to collaboration"]],
        ]
        let text = String(PlanningPreviewDocument.build(try selection(preview, source: source)).characters)
        for expected in ["Blocked by the planner", "status → state", "Ready", "depends_on → blocks",
                         "m-target00", "done → Ready", "saved status mapping", "blocking · design",
                         "Provider has no design field", "mission_comments · 3", "Comments belong to collaboration"] {
            XCTAssertTrue(text.contains(expected), expected)
        }
    }

    func testMissingSourceEvidenceIsNotReportedAsZeroOmissions() throws {
        let text = String(PlanningPreviewDocument.build(try selection(fixturePreview())).characters)
        XCTAssertTrue(text.contains("Do not interpret this as zero omissions"))
        XCTAssertFalse(text.contains("Authored-source omissions (0)"))
    }

    func testForeignOrStaleAuthoredSourceAndWrongKindAreRejected() throws {
        let preview = try fixturePreview()
        let source = ["ref": preview["source"]!, "revision": "stale"]
        XCTAssertThrowsError(try selection(preview, source: ["source": source, "omissions": []]))
        XCTAssertThrowsError(try selection(preview, source: [
            "source": ["ref": ["project": "Other", "kind": "mission", "id": "m-fdfba2a1"],
                       "revision": preview["source_revision"]!], "omissions": [],
        ]))
        XCTAssertThrowsError(try selection(preview, source: [
            "source": ["ref": preview["source"]!, "revision": preview["source_revision"]!], "omissions": [],
        ], sourceKey: "campaign_source"))
    }

    func testCampaignOmissionsDecodeAndOldPreviewWithoutAdditiveFieldsStillWorks() throws {
        var preview = try fixturePreview()
        preview["source"] = ["project": "Commandem", "kind": "campaign", "id": "c-campaign"]
        let source: [String: Any] = [
            "source": ["ref": preview["source"]!, "revision": preview["source_revision"]!],
            "omissions": [["kind": "campaign_comments", "count": 1, "reason": "Thread stays local"]],
        ]
        XCTAssertEqual(try selection(preview, source: source, sourceKey: "campaign_source").authored?.omissions.first?.count, 1)
        for key in ["projection_mode", "private_resources", "remote_object", "container", "container_field"] {
            preview.removeValue(forKey: key)
        }
        XCTAssertNoThrow(try selection(preview))
    }

    func testTwoAuthoredSourcesCannotSilentlyChooseOneOmissionReport() throws {
        let preview = try fixturePreview()
        let source: [String: Any] = [
            "source": ["ref": preview["source"]!, "revision": preview["source_revision"]!], "omissions": [],
        ]
        let bytes = try JSONSerialization.data(withJSONObject: [
            "schema_version": 1, "action": "preview", "preview": preview,
            "mission_source": source, "campaign_source": source,
        ])
        XCTAssertThrowsError(try PlanningPreviewFile.decode(bytes)) {
            XCTAssertEqual($0 as? PlanningSyncContractError, .inconsistentAuthoredSource)
        }
    }

    func testFileLimitsRefuseWrongEnvelopeAndBoundReadsWithoutWriting() throws {
        XCTAssertThrowsError(try PlanningPreviewFile.decode(Data(repeating: 32, count: PlanningPreviewFile.maxBytes + 1)))
        XCTAssertThrowsError(try PlanningPreviewFile.decode(Data("{\"schema_version\":1,\"action\":\"contract\"}".utf8)))
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let url = dir.appendingPathComponent("preview.json")
        let bytes = try JSONSerialization.data(withJSONObject: ["schema_version": 1, "action": "preview", "preview": fixturePreview()])
        try bytes.write(to: url)
        _ = try PlanningPreviewFile.read(url)
        XCTAssertEqual(try Data(contentsOf: url), bytes)
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: dir.path), ["preview.json"])
    }

    func testLongValuesAndManyRowsProduceExplicitBoundedDisplay() throws {
        var preview = try fixturePreview()
        preview["writes"] = Array(repeating: ["local_field": "description", "remote_field": "body",
                                              "value": String(repeating: "長", count: 100_000)], count: 90)
        let decoded = try JSONDecoder().decode(PlanningSyncPreview.self, from: JSONSerialization.data(withJSONObject: preview))
        let doc = PlanningPreviewDocument.build(.init(preview: decoded, authored: nil))
        let text = String(doc.characters)
        XCTAssertLessThan(text.utf8.count, PlanningPreviewDocument.maxBytes + 200)
        XCTAssertTrue(text.contains("Display shortened"))
        XCTAssertTrue(text.contains("Display budget reached"))
        let index = PlanningPreviewDocument.index(Array(repeating: decoded, count: 45))
        XCTAssertTrue(String(index.characters).contains("5 more previews"))
        XCTAssertEqual(index.runs.filter { $0.link != nil }.count, 40)
    }

    func testOneHugeCombiningCharacterCannotBypassRenderByteBudget() {
        let value = "a" + String(repeating: "\u{0301}", count: 100_000)
        XCTAssertEqual(value.count, 1)
        let clipped = PlanningPreviewDocument.clip(value)
        XCTAssertLessThan(clipped.utf8.count, PlanningPreviewDocument.maxFieldBytes + 100)
        XCTAssertTrue(clipped.contains("Display shortened"))
        XCTAssertFalse(clipped.contains("\u{FFFD}"))
    }
}

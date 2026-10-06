import AppKit
import CollaborationSyncContract
import XCTest
@testable import CommandemMenuBar

final class CollaborationDestinationManagementIntegrationTests: XCTestCase {
    private let digest = "sha256:" + String(repeating: "a", count: 64)

    func testAdditiveDigestPreservesLegacyAndMalformedRecords() throws {
        var missing = record()
        missing.removeValue(forKey: "contract_digest")
        var malformed = record()
        malformed["contract_digest"] = 7
        let decoded = try decode([record(), missing, malformed])
        XCTAssertEqual(decoded.count, 3)
        XCTAssertEqual(decoded[0].contractDigest, digest)
        XCTAssertNil(decoded[1].contractDigest)
        XCTAssertNil(decoded[2].contractDigest)
        XCTAssertEqual(decoded.map { $0.binding?.id }, ["fixture-binding", "fixture-binding", "fixture-binding"])
    }

    func testInspectionCapturesOnlyExactUniqueProof() throws {
        let inventory = CollaborationSavedDestinations(bindings: try decode([record()]))
        let inspected = try first(inventory)
        let request = try XCTUnwrap(inspected.removalRequest)
        XCTAssertEqual(request.bindingID, "fixture-binding")
        XCTAssertEqual(request.contractDigest, digest)
        XCTAssertTrue(request.valid)
        XCTAssertTrue(inspected.text.contains("Recorded contract proof: " + digest))
    }

    func testUnknownOrInvalidProofCannotOfferRemoval() throws {
        let proofs: [Any?] = [nil, false, "", "sha256:short", "sha256:" + String(repeating: "A", count: 64)]
        for proof in proofs {
            var value = record()
            value["contract_digest"] = proof
            XCTAssertNil(try first(CollaborationSavedDestinations(bindings: decode([value]))).removalRequest)
        }
    }

    func testBlankControlAndOversizedIdentityCannotOfferRemoval() throws {
        for identity in ["", " padded ", "line\nbreak", String(repeating: "x", count: 4097)] {
            XCTAssertNil(try first(CollaborationSavedDestinations(bindings: decode([record(id: identity)]))).removalRequest)
        }
    }

    func testDuplicateIDsNeverBorrowAnAvailableProof() throws {
        var unknownProof = record()
        unknownProof.removeValue(forKey: "contract_digest")
        var partial: [String: Any] = ["binding": ["id": "fixture-binding", "connection": false]]
        partial["contract_digest"] = digest
        for records in [[record(), unknownProof], [record(), partial]] {
            let inventory = CollaborationSavedDestinations(bindings: try decode(records))
            for link in links(inventory) {
                XCTAssertNil(try XCTUnwrap(inventory.inspect(link)).removalRequest)
            }
        }
    }

    func testHiddenDuplicateBeyondRenderedLimitStillBlocksRemoval() throws {
        var records = [record()]
        records += (1...80).map { record(id: "fixture-\($0)") }
        records.append(record())
        let inventory = CollaborationSavedDestinations(bindings: try decode(records))
        XCTAssertTrue(inventory.bounded)
        XCTAssertNil(try first(inventory).removalRequest)
    }

    func testSelectedIdentityBytesAndCapturedLinksDoNotRetarget() throws {
        for name in ["Café", "Cafe\u{301}", "fixture:<>&"] {
            let old = CollaborationSavedDestinations(bindings: try decode([record(id: name)]))
            let inspected = try first(old)
            XCTAssertEqual(Array(try XCTUnwrap(inspected.removalRequest).bindingID.utf8), Array(name.utf8))
            let newer = CollaborationSavedDestinations(bindings: try decode([record(id: "replacement")]))
            XCTAssertNil(newer.inspect(try XCTUnwrap(links(old).first)))
            XCTAssertEqual(Array(try XCTUnwrap(old.inspect(try XCTUnwrap(links(old).first))?.removalRequest).bindingID.utf8), Array(name.utf8))
        }
    }

    func testUIWiringUsesCapturedProofAndCoalescedReload() throws {
        let saved = try source("CollaborationSavedDestinations.swift")
        XCTAssertTrue(saved.contains("inspection.removalRequest"))
        XCTAssertTrue(saved.contains(".disabled(commandemPath.isEmpty || inspection.removalRequest == nil)"))
        XCTAssertTrue(saved.contains("commandemPath: commandemPath, request: request"))
        let panel = try source("CollaborationAdaptersPanel.swift")
        XCTAssertTrue(panel.contains("onRemoved: { Task { await model.reloadAfterRecovery() } }"))
        XCTAssertTrue(panel.contains("profileReferences: model.snapshot.map"))
        XCTAssertTrue(panel.contains("record.binding?.connection?.provider == \"local_markdown\""))
        let roadmap = try source("RoadmapView.swift")
        XCTAssertTrue(roadmap.contains("model.lastUpdated == nil ? nil : model.projects"))
        XCTAssertTrue(roadmap.contains(".filter { !SidebarTree.isWorkbench($0) }.map(\\.name)"))
        XCTAssertFalse(panel.contains("AgentAccountProfiles"))
    }

    private func record(id: String = "fixture-binding") -> [String: Any] {
        ["binding": ["id": id, "connection": ["provider": "local_markdown", "account": "fixture-account", "profile": "fixture-profile"],
                     "local_project_id": "fixture-project", "remote_container": "/fixture/path", "direction": "push", "authority": "local_primary"],
         "contract_digest": digest]
    }

    private func decode(_ records: [[String: Any]]) throws -> [CollaborationSyncBindingRecord] {
        try JSONDecoder().decode([CollaborationSyncBindingRecord].self,
            from: JSONSerialization.data(withJSONObject: records))
    }

    private func first(_ inventory: CollaborationSavedDestinations) throws -> CollaborationSavedDestinations.Inspection {
        try XCTUnwrap(inventory.inspect(try XCTUnwrap(links(inventory).first)))
    }

    private func links(_ inventory: CollaborationSavedDestinations) -> [URL] {
        var result: [URL] = []
        inventory.text.enumerateAttribute(.link, in: NSRange(location: 0, length: inventory.text.length)) { value, _, _ in
            if let link = value as? URL { result.append(link) }
        }
        return result
    }

    private func source(_ name: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/" + name), encoding: .utf8)
    }
}

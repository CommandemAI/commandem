import CryptoKit
import Darwin
import CollaborationSyncContract
import Foundation
import XCTest
@testable import CommandemMenuBar

final class SavedCommentDeliveryTests: XCTestCase {
    private typealias Fixture = SavedCommentDeliveryFixtures

    func testRequestSelectsStoredIdentityWithoutReconstructingContent() throws {
        let request = Fixture.request
        let raw = try request.json()
        let wire = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(raw.utf8)) as? [String: Any])
        XCTAssertEqual(Set(wire.keys), ["schema_version", "binding_id", "contract_digest", "native_source", "acknowledged", "private_sync_enabled"])
        let selector = try XCTUnwrap(wire["native_source"] as? [String: Any])
        XCTAssertEqual(selector["artifact_kind"] as? String, "comment")
        XCTAssertEqual(selector["artifact_id"] as? String, request.selection.commentID)
        XCTAssertEqual(selector["expected_revision"] as? String, request.selection.revision)
        XCTAssertNil(selector["body"])
        let target = try XCTUnwrap(selector["target"] as? [String: Any])
        XCTAssertNil(target["display_path"])
        XCTAssertFalse(raw.contains("Stored Comment body"))
        for mode in ["incognito", "unknown", "", "STANDARD"] {
            let invalid = SavedCommentDeliveryRequest(selection: Fixture.selection, choice: Fixture.choice,
                privacyMode: mode, acknowledged: true, privateSyncEnabled: false)
            XCTAssertThrowsError(try invalid.json(), mode)
        }
    }

    func testCatalogCountsDuplicatesAcrossAllRecordsAndUsesExactUnicodeIDs() throws {
        let composed = "saved-\u{e9}", decomposed = "saved-e\u{301}"
        XCTAssertEqual(composed, decomposed) // Swift equality alone would conflate them.
        let records = try decodeRecords([Fixture.record(id: composed), Fixture.record(id: decomposed),
            Fixture.record(id: "duplicate"), ["binding": ["id": "duplicate"]]])
        let choices = SavedCommentDeliveryChoice.choices(records: records, project: Fixture.choice.project)
        XCTAssertEqual(choices.count, 2)
        XCTAssertTrue(choices[0].bindingID.utf8.elementsEqual(composed.utf8))
        XCTAssertTrue(choices[1].bindingID.utf8.elementsEqual(decomposed.utf8))
        var many = (0..<81).map { Fixture.record(id: "saved-\($0)") }
        many.append(["binding": ["id": "saved-0"]])
        let bounded = SavedCommentDeliveryChoice.choices(records: try decodeRecords(many), project: Fixture.choice.project)
        XCTAssertEqual(bounded.count, 80)
        XCTAssertFalse(bounded.contains { $0.bindingID == "saved-0" })
    }

    func testCatalogRefusesIncompleteWrongProjectAndUnsupportedConfigurations() throws {
        var records: [[String: Any]] = []
        for (key, value) in [("local_project_id", "other"), ("direction", "bidirectional"),
                             ("authority", "external_primary"), ("remote_container", "relative")] {
            var record = Fixture.record(id: key)
            var binding = try XCTUnwrap(record["binding"] as? [String: Any])
            binding[key] = value; record["binding"] = binding; records.append(record)
        }
        var provider = Fixture.record(id: "provider")
        var binding = try XCTUnwrap(provider["binding"] as? [String: Any])
        binding["connection"] = ["provider": "other", "account": "a", "profile": "p"]
        provider["binding"] = binding; records.append(provider)
        var proof = Fixture.record(id: "proof"); proof["contract_digest"] = "invalid"; records.append(proof)
        records.append(["binding": ["id": "incomplete"]])
        records.append(Fixture.record(id: "valid"))
        let choices = SavedCommentDeliveryChoice.choices(records: try decodeRecords(records), project: Fixture.choice.project)
        XCTAssertEqual(choices.map(\.bindingID), ["valid"])
        XCTAssertTrue(SavedCommentDeliveryChoice.choices(records: try decodeRecords([Fixture.record()]),
                                                       project: " " + Fixture.choice.project).isEmpty)
    }

    func testCompleteMetadataInt64AndOriginalPlanBytesAreRetained() throws {
        let object = Fixture.previewObject()
        let rawPlan = Fixture.json(try XCTUnwrap(object["saved_local_markdown_comment_delivery_plan"] as? [String: Any]), pretty: true)
        var raw = Fixture.preview()
        let compact = Fixture.json(try XCTUnwrap(object["saved_local_markdown_comment_delivery_plan"] as? [String: Any]))
        raw = raw.replacingOccurrences(of: compact, with: rawPlan)
        let plan = try SavedCommentDeliveryPlan(response: raw, expected: Fixture.request)
        XCTAssertTrue(plan.rawPlan.utf8.elementsEqual(rawPlan.utf8))
        XCTAssertTrue(plan.allowed)
        XCTAssertEqual(plan.sourceBody, Fixture.body)
        for value in ["9007199254740995", "fixture-provider", "fixture-reviewer-account", "Stored label",
                      "Evidence.txt", "eyes", "native-origin-account", "native-origin-remote",
                      "local_filesystem", "Coercions", "Losses", "not an atomic cross-store snapshot",
                      "without rechecking native currentness", "Delivery approval"] {
            XCTAssertTrue(plan.reviewText.contains(value), value)
        }
        XCTAssertFalse(plan.reviewText.contains("\nStored label"))
        XCTAssertLessThanOrEqual(plan.reviewText.utf8.count, SavedCommentDeliveryPlan.reviewByteLimit)
        XCTAssertEqual(plan.approvalDigest, Fixture.proof("d"))
        XCTAssertEqual(plan.reviewDigest, Fixture.proof("r"))
        XCTAssertNotEqual(plan.approvalDigest, plan.reviewDigest)
        try assertPublicCLIWireIfSupplied()
    }

    func testAdjacentAttachmentIntegersAboveFloatPrecisionNeverCorrelate() throws {
        let good = Fixture.preview()
        XCTAssertNoThrow(try SavedCommentDeliveryPlan(response: good, expected: Fixture.request))
        var object = Fixture.previewObject()
        var capture = try XCTUnwrap(object["native_source_capture"] as? [String: Any])
        var source = try XCTUnwrap(capture["source"] as? [String: Any])
        var attachments = try XCTUnwrap(source["attachments"] as? [[String: Any]])
        attachments[0]["size_bytes"] = Int64(9007199254740996)
        source["attachments"] = attachments; capture["source"] = source; object["native_source_capture"] = capture
        XCTAssertThrowsError(try SavedCommentDeliveryPlan(response: Fixture.json(object), expected: Fixture.request))
        XCTAssertThrowsError(try SavedCommentDeliveryPlan(response:
            good.replacingOccurrences(of: "9007199254740995", with: "9223372036854775808"), expected: Fixture.request))
        XCTAssertThrowsError(try SavedCommentDeliveryPlan(response:
            good.replacingOccurrences(of: "9007199254740995", with: "9.007199254740995e15"), expected: Fixture.request))
    }

    func testEveryRepresentedSourceMetadataMismatchRefuses() throws {
        let mutations: [(String, [String], Any)] = [
            ("body", ["body"], "Substituted body"), ("id", ["id"], "other"),
            ("revision", ["revision"], "other"), ("visibility", ["visibility"], "private"),
            ("target kind", ["target", "kind"], "mission"),
            ("target project", ["target", "project_id"], "other"),
            ("target object", ["target", "object_id"], "other"),
            ("stored display", ["target", "display_path"], "other"),
            ("provenance origin", ["provenance", "origin"], "provider"),
            ("provenance provider", ["provenance", "provider"], "other"),
            ("provenance account", ["provenance", "account"], "other"),
            ("provenance remote", ["provenance", "remote_id"], "other"),
            ("mentions", ["mentions"], []), ("attachments", ["attachments"], []),
            ("reactions", ["reactions"], []), ("resolved", ["resolved"], false),
            ("parent", ["parent_id"], "reply-parent"), ("tombstone", ["tombstone"], true),
            ("title", ["title"], "Unexpected Note title"),
        ]
        for (name, path, value) in mutations {
            var object = Fixture.previewObject()
            Fixture.set(&object, path: ["saved_local_markdown_comment_delivery_plan", "inspection", "request", "source"] + path, value: value)
            XCTAssertThrowsError(try SavedCommentDeliveryPlan(response: Fixture.json(object), expected: Fixture.request), name)
        }
        for (name, key, value) in [("mention author", "mentions", [["id": "mention", "author": ["kind": "human", "id": "different"]]]),
                                   ("reaction actor", "reactions", [["key": "eyes", "actor": ["kind": "human", "id": "different"]]])] {
            var object = Fixture.previewObject()
            Fixture.set(&object, path: ["saved_local_markdown_comment_delivery_plan", "inspection", "request", "source", key], value: value)
            XCTAssertThrowsError(try SavedCommentDeliveryPlan(response: Fixture.json(object), expected: Fixture.request), name)
        }
    }

    func testDuplicateEscapedMembersMalformedUnicodeAndNonJSONRefuse() throws {
        let good = Fixture.preview()
        let mutations = [
            good.replacingOccurrences(of: "\"native_schema_version\":2", with: "\"native_schema_version\":2,\"native_schema_version\":2"),
            good.replacingOccurrences(of: "\"native_schema_version\":2", with: "\"native_schema_version\":2,\"native_schema_\\u0076ersion\":2"),
            good.replacingOccurrences(of: "\"size_bytes\":9007199254740995", with: "\"size_bytes\":9007199254740995,\"size_bytes\":9007199254740995"),
            good.replacingOccurrences(of: "Stored label", with: "\\ud800"),
            good.replacingOccurrences(of: "Stored label", with: "\\udc00"),
            good.replacingOccurrences(of: "Stored label", with: "\\ud800\\u0041"),
            good.replacingOccurrences(of: "Stored label", with: "\\uZZZZ"),
            good.replacingOccurrences(of: "Stored label", with: "\\q"),
            good.replacingOccurrences(of: "\"native_schema_version\":2", with: "\"native_schema_version\":true"),
            good.replacingOccurrences(of: "\"native_schema_version\":2", with: "\"native_schema_version\":2.0"),
            good.replacingOccurrences(of: "\"native_schema_version\":2", with: "\"native_schema_version\":02"),
            good + " {}", String(good.dropLast()), "[]", good.replacingOccurrences(of: "\"created_at\":", with: "\"Created_at\":"),
        ]
        for (index, raw) in mutations.enumerated() {
            XCTAssertThrowsError(try SavedCommentDeliveryPlan(response: raw, expected: Fixture.request), "mutation \(index)")
        }
    }

    func testEnvelopeUnknownPayloadPrivacyBindingAndProofRoleMismatchesRefuse() throws {
        let cases: [([String], Any)] = [
            (["schema_version"], true), (["action"], "apply"), (["collaboration_sync"], [:]),
            (["local_markdown_plan"], [:]), (["native_source_capture", "native_schema_version"], 3),
            (["saved_local_markdown_comment_delivery_plan", "kind"], "preview"),
            (["saved_local_markdown_comment_delivery_plan", "digest"], Fixture.proof("s")),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "request", "privacy_mode"], "strict"),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "request", "acknowledged"], false),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "request", "private_sync_enabled"], true),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "binding", "account"], "different"),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "binding", "push_enabled"], false),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "binding", "pull_enabled"], true),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "binding", "credential", "reference"], "env:CREDENTIAL"),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "review", "privacy_mode"], "strict"),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "review", "audit", "privacy_mode"], "strict"),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "review", "audience", "account"], "different"),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "review", "writes"], []),
            (["saved_local_markdown_comment_delivery_plan", "inspection", "preview", "target", "display_path"], "different"),
        ]
        for (path, value) in cases {
            var object = Fixture.previewObject(); Fixture.set(&object, path: path, value: value)
            XCTAssertThrowsError(try SavedCommentDeliveryPlan(response: Fixture.json(object), expected: Fixture.request), path.joined(separator: "."))
        }
        let denied = try SavedCommentDeliveryPlan(response: Fixture.preview(allowed: false), expected: Fixture.request)
        XCTAssertFalse(denied.allowed)
        XCTAssertTrue(denied.reviewText.contains("Fixture privacy denial"))
    }

    func testAllowedReviewCannotContainBlockingDecision() throws {
        let healthy = try SavedCommentDeliveryPlan(response: Fixture.preview(), expected: Fixture.request)
        XCTAssertTrue(healthy.allowed)
        let denied = try SavedCommentDeliveryPlan(response: Fixture.preview(allowed: false), expected: Fixture.request)
        XCTAssertFalse(denied.allowed)

        var contradictory = Fixture.previewObject()
        let reviewPath = ["saved_local_markdown_comment_delivery_plan", "inspection", "review"]
        Fixture.set(&contradictory, path: reviewPath + ["decision", "decision"], value: "block")
        Fixture.set(&contradictory, path: reviewPath + ["audit", "decision"], value: "block")
        // Preserve allowed=true, denials=[], and preview.blocked=false. Merely
        // making the decision and its audit agree cannot authorize a block.
        XCTAssertThrowsError(try SavedCommentDeliveryPlan(response: Fixture.json(contradictory),
                                                         expected: Fixture.request))
    }

    func testExactUnicodeSourceAndSelectorComparisonsRefuseCanonicalSubstitution() throws {
        let target = LocalCommentTarget.project("fixture-\u{e9}")
        let selection = SavedCommentDeliverySelection(target: target, commentID: "comment-\u{e9}", revision: "revision-\u{e9}")
        let choice = SavedCommentDeliveryChoice(bindingID: "saved-\u{e9}", contractDigest: Fixture.proof("b"),
            project: target.project, provider: "local_markdown", account: "account-\u{e9}", profile: "profile-\u{e9}", directory: "/private/tmp/saved-\u{e9}")
        let request = SavedCommentDeliveryRequest(selection: selection, choice: choice, privacyMode: "standard", acknowledged: true, privateSyncEnabled: false)
        let good = Fixture.preview(request: request)
        XCTAssertNoThrow(try SavedCommentDeliveryPlan(response: good, expected: request))
        let substituted = good.replacingOccurrences(of: "\u{e9}", with: "e\u{301}")
        XCTAssertEqual(good, substituted) // A Swift String == gate would accept it.
        XCTAssertThrowsError(try SavedCommentDeliveryPlan(response: substituted, expected: request))
        var object = Fixture.previewObject()
        Fixture.set(&object, path: ["saved_local_markdown_comment_delivery_plan", "inspection", "request", "source", "provenance", "account"], value: "native-origin-e\u{301}")
        Fixture.set(&object, path: ["native_source_capture", "source", "provenance", "account"], value: "native-origin-\u{e9}")
        XCTAssertThrowsError(try SavedCommentDeliveryPlan(response: Fixture.json(object), expected: Fixture.request))
    }

    func testResponseRawPlanDepthAndReviewDisplayHaveIndependentBudgets() throws {
        XCTAssertGreaterThanOrEqual(SavedCommentDeliveryPlan.responseByteLimit, 8 * 1024 * 1024)
        XCTAssertThrowsError(try SavedCommentDeliveryPlan(response:
            String(repeating: " ", count: SavedCommentDeliveryPlan.responseByteLimit + 1), expected: Fixture.request))
        let good = Fixture.preview()
        let padded = good.replacingOccurrences(of: "\"kind\":\"saved_local_markdown_comment_delivery\"",
            with: "\"kind\":\"saved_local_markdown_comment_delivery\"," + String(repeating: " ", count: SavedCommentDeliveryPlan.rawPlanByteLimit) + "\"padding\":false")
        XCTAssertLessThan(padded.utf8.count, SavedCommentDeliveryPlan.responseByteLimit)
        XCTAssertThrowsError(try SavedCommentDeliveryPlan(response: padded, expected: Fixture.request))
        var object = Fixture.previewObject()
        Fixture.set(&object, path: ["saved_local_markdown_comment_delivery_plan", "inspection", "disclosures"],
            value: [String(repeating: "x", count: 80 * 1024)])
        let bounded = try SavedCommentDeliveryPlan(response: Fixture.json(object), expected: Fixture.request)
        XCTAssertLessThanOrEqual(bounded.reviewText.utf8.count, SavedCommentDeliveryPlan.reviewByteLimit)
        XCTAssertTrue(bounded.reviewText.contains("Display bounded"))
        let nested = String(repeating: "[", count: 66) + "0" + String(repeating: "]", count: 66)
        XCTAssertThrowsError(try SavedCommentDeliveryPlan(response: "{\"nested\":\(nested)}", expected: Fixture.request))
    }

    func testOnlyCompleteContentFreeDoneResultConfirmsOuterDeliveryApproval() throws {
        let plan = try SavedCommentDeliveryPlan(response: Fixture.preview(), expected: Fixture.request)
        let result = try SavedCommentDeliveryResult(response: Fixture.receipt(plan: plan), plan: plan)
        XCTAssertEqual(result.operationID, "capability-operation-fixture")
        XCTAssertEqual(result.remoteID, "markdown-fixture-comment")
        XCTAssertEqual(result.remoteRevision, "revision-fixture")
        let mutations: [([String], Any)] = [
            (["schema_version"], true), (["action"], "preview"), (["collaboration_sync"], [:]),
            (["native_source_capture"], [:]), (["local_markdown_write", "schema_version"], true),
            (["local_markdown_write", "state"], "queued"), (["local_markdown_write", "state"], "retry"),
            (["local_markdown_write", "state"], "executing"), (["local_markdown_write", "state"], "failed"),
            (["local_markdown_write", "operation_id"], ""), (["local_markdown_write", "binding_id"], "different"),
            (["local_markdown_write", "preview_digest"], Fixture.proof("s")),
            (["local_markdown_write", "review_digest"], plan.reviewDigest),
            (["local_markdown_write", "created"], 1), (["local_markdown_write", "remote_id"], ""),
            (["local_markdown_write", "remote_revision"], ""), (["local_markdown_write", "body"], "content-canary"),
        ]
        for (path, value) in mutations {
            var object = Fixture.receiptObject(plan: plan); Fixture.set(&object, path: path, value: value)
            XCTAssertThrowsError(try SavedCommentDeliveryResult(response: Fixture.json(object), plan: plan), path.joined(separator: "."))
        }
        let incomplete = Fixture.receipt(plan: plan).replacingOccurrences(of: "\"remote_revision\":\"revision-fixture\",", with: "")
        XCTAssertThrowsError(try SavedCommentDeliveryResult(response: incomplete, plan: plan))
        let duplicate = Fixture.receipt(plan: plan).replacingOccurrences(of: "\"created\":true", with: "\"created\":true,\"created\":false")
        XCTAssertThrowsError(try SavedCommentDeliveryResult(response: duplicate, plan: plan))
        var replay = Fixture.receiptObject(plan: plan)
        Fixture.set(&replay, path: ["local_markdown_write", "created"], value: false)
        XCTAssertNoThrow(try SavedCommentDeliveryResult(response: Fixture.json(replay), plan: plan))
    }

    // Optional explicit private evidence, not a replacement for synthetic full
    // metadata above. A completed marker needs the whole test PASS and the
    // separately verified producer exit0 to qualify basic real-wire coverage.
    private func assertPublicCLIWireIfSupplied() throws {
        enum InvalidFixture: Error { case refused(String) }
        func require(_ condition: Bool, _ cause: String) throws {
            guard condition else { throw InvalidFixture.refused(cause) }
        }
        func hexDigest(_ value: String) -> Bool {
            value.utf8.count == 64 && value.utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
        }
        func digest(_ data: Data) -> String {
            SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
        }
        func attributes(_ path: String) throws -> Darwin.stat {
            var info = Darwin.stat()
            let result = path.withCString { Darwin.lstat($0, &info) }
            try require(result == 0, "missing or unreadable private artifact")
            return info
        }
        func read(_ path: String, limit: Int, mode: Int? = nil) throws -> Data {
            let info = try attributes(path)
            try require(info.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG), "nonregular or symlink artifact")
            try require(info.st_size >= 0 && info.st_size <= Int64(limit), "artifact read budget")
            if let mode {
                try require(Int(info.st_mode & mode_t(0o7777)) == mode, "private wire artifact mode")
            }
            do {
                guard let handle = FileHandle(forReadingAtPath: path) else {
                    throw InvalidFixture.refused("private artifact open failed")
                }
                defer { try? handle.close() }
                let data = try handle.read(upToCount: limit + 1) ?? Data()
                let extra = try handle.read(upToCount: 1) ?? Data()
                try require(data.count == Int(info.st_size) && data.count <= limit && extra.isEmpty, "changed or oversized artifact")
                return data
            } catch let error as InvalidFixture { throw error }
            catch { throw InvalidFixture.refused("private artifact read failed") }
        }
        func object(_ data: Data) throws -> [String: Any] {
            guard String(data: data, encoding: .utf8) != nil else { throw InvalidFixture.refused("non-UTF8 fixture JSON") }
            do {
                guard let value = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
                    throw InvalidFixture.refused("fixture JSON is not an object")
                }
                return value
            } catch let error as InvalidFixture { throw error }
            catch { throw InvalidFixture.refused("malformed fixture JSON") }
        }
        func canonical(_ value: Any) throws -> Data {
            try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys, .withoutEscapingSlashes])
        }

        let environment = ProcessInfo.processInfo.environment
        let suppliedPath = environment["COMMANDEM_615_REAL_WIRE_MANIFEST"]
        let suppliedDigest = environment["COMMANDEM_615_REAL_WIRE_SHA256"]
        if suppliedPath == nil && suppliedDigest == nil { return }
        guard let path = suppliedPath, let pinnedDigest = suppliedDigest,
              path.hasPrefix("/"), !path.utf8.contains(0), hexDigest(pinnedDigest) else {
            throw InvalidFixture.refused("both explicit private fixture inputs are required")
        }
        let absoluteComponents = path.split(separator: "/", omittingEmptySubsequences: false)
        try require(absoluteComponents.count >= 3 && absoluteComponents.first == "" &&
            absoluteComponents.last == "manifest.json" && absoluteComponents.dropFirst().allSatisfy {
                !$0.isEmpty && $0 != "." && $0 != ".."
            }, "noncanonical private manifest path")
        var literalPath = ""
        for (index, component) in absoluteComponents.dropFirst().enumerated() {
            literalPath += "/" + String(component)
            let info = try attributes(literalPath)
            let expectedType = index == absoluteComponents.count - 2 ? mode_t(S_IFREG) : mode_t(S_IFDIR)
            try require(info.st_mode & mode_t(S_IFMT) == expectedType, "manifest path contains symlink or wrong file type")
        }
        let root = "/" + absoluteComponents.dropFirst().dropLast().joined(separator: "/")
        let rootInfo = try attributes(root)
        try require(rootInfo.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR) &&
            Int(rootInfo.st_mode & mode_t(0o7777)) == 0o700, "private fixture root mode")
        let manifestData = try read(path, limit: 64 * 1024, mode: 0o600)
        try require(digest(manifestData) == pinnedDigest, "manifest SHA mismatch")
        let manifest = try object(manifestData)
        let manifestKeys: Set<String> = ["schema_version", "state", "source_base", "source_base_verification",
            "cli_relative_to_evidence_root", "cli_sha256", "coverage", "expected_source_body",
            "native_selector_request", "choice", "wire_files", "sha256_by_path", "preservation", "qualification"]
        let schema = manifest["schema_version"] as? NSNumber
        let schemaType = schema.map { String(cString: $0.objCType) } ?? ""
        try require(Set(manifest.keys) == manifestKeys && schema?.int64Value == 1 &&
            !["c", "B", "d", "f"].contains(schemaType) &&
            manifest["state"] as? String == "READY_FOR_SWIFT_READER_NOT_TESTED" &&
            manifest["source_base"] as? String == "87ccb9271a0504205bc45408694d56ddd1b82414" &&
            manifest["coverage"] as? String == "PUBLIC_ONLY_BASIC_SOURCE_NOT_FULL_METADATA" &&
            manifest["expected_source_body"] as? String == "PUBLIC_ONLY_REAL_CLI_COMMENT_WIRE_CANARY_615",
            "unsupported public-only evidence manifest")
        guard let cliDigest = manifest["cli_sha256"] as? String, hexDigest(cliDigest),
              let cliRelative = manifest["cli_relative_to_evidence_root"] as? String, !cliRelative.isEmpty,
              manifest["source_base_verification"] as? String == "External current-source build review required; SHA binds supplied binary only",
              manifest["qualification"] as? String == "Externally verify producer natural exit0, manifest hash and current Swift real-wire branch before claiming reader coverage",
              let fileMap = manifest["wire_files"] as? [String: String],
              let hashes = manifest["sha256_by_path"] as? [String: String],
              let manifestChoice = manifest["choice"] as? [String: String],
              let preservation = manifest["preservation"] as? [String: Any],
              let manifestSelector = manifest["native_selector_request"] as? [String: Any] else {
            throw InvalidFixture.refused("incomplete fixture manifest")
        }
        let expectedPreservation = ["native": true, "saved_binding": true, "unrelated_note": true,
            "replay_destination_inventory": true, "provider_tripwire_absent": true]
        let preservationBytes = try canonical(preservation)
        let expectedPreservationBytes = try canonical(expectedPreservation)
        try require(preservationBytes == expectedPreservationBytes, "unsupported producer preservation declaration")
        let expectedFiles = ["preview": "native-preview.json", "raw_plan": "delivery-plan.raw.json",
            "receipt": "apply-receipt.json", "replay_receipt": "replay-receipt.json",
            "selector": "native-selector-request.json", "catalog": "05-catalog.stdout"]
        try require(fileMap == expectedFiles && (1...128).contains(hashes.count), "unsupported wire files or hash census")
        let privateFiles = Set(fileMap.values)
        var files: [String: Data] = [:]
        var totalBytes = 0
        for relative in hashes.keys.sorted() {
            let components = relative.split(separator: "/", omittingEmptySubsequences: false)
            try require(!components.isEmpty && components.allSatisfy { part in
                !part.isEmpty && part != "." && part != ".." && part.utf8.allSatisfy {
                    (48...57).contains($0) || (65...90).contains($0) || (97...122).contains($0) || [45, 46, 95].contains($0)
                }
            }, "unsafe relative artifact path")
            guard let expectedHash = hashes[relative], hexDigest(expectedHash) else {
                throw InvalidFixture.refused("malformed artifact SHA")
            }
            var artifactPath = root
            for (index, component) in components.enumerated() {
                artifactPath += "/" + String(component)
                let info = try attributes(artifactPath)
                let expectedType = index == components.count - 1 ? mode_t(S_IFREG) : mode_t(S_IFDIR)
                try require(info.st_mode & mode_t(S_IFMT) == expectedType, "artifact path contains symlink or wrong file type")
            }
            let data = try read(artifactPath, limit: SavedCommentDeliveryPlan.responseByteLimit,
                                mode: privateFiles.contains(relative) ? 0o600 : nil)
            totalBytes += data.count
            try require(totalBytes <= 64 * 1024 * 1024 && digest(data) == expectedHash, "artifact budget or SHA mismatch")
            files[relative] = data
        }
        try require(privateFiles.isSubset(of: Set(files.keys)), "missing required wire artifact")
        let selectorData = try XCTUnwrap(files[expectedFiles["selector"]!])
        let selector = try object(selectorData)
        guard let native = selector["native_source"] as? [String: Any],
              let commentID = native["artifact_id"] as? String,
              let revision = native["expected_revision"] as? String else {
            throw InvalidFixture.refused("incomplete native selector")
        }
        let catalog = try CollaborationSyncEnvelope.decode(try XCTUnwrap(files[expectedFiles["catalog"]!]))
        let snapshot = try XCTUnwrap(catalog.collaborationSync)
        let choices = SavedCommentDeliveryChoice.choices(records: snapshot.bindings, project: "saved-wire-fixture")
        try require(snapshot.bindings.count == 1 && choices.count == 1, "unexpected public-only catalog")
        let choice = choices[0]
        let actualChoice = ["binding_id": choice.bindingID, "contract_digest": choice.contractDigest,
            "project": choice.project, "provider": choice.provider, "account": choice.account,
            "profile": choice.profile, "directory": choice.directory]
        let choiceBytes = try canonical(actualChoice)
        let manifestChoiceBytes = try canonical(manifestChoice)
        try require(choiceBytes == manifestChoiceBytes && choice.bindingID == "public-wire-binding" &&
            choice.account == "fixture-local-account" && choice.profile == "Fixture Profile" &&
            Data(choice.directory.utf8) == Data((root + "/destination").utf8), "catalog and manifest choice mismatch")
        let request = SavedCommentDeliveryRequest(selection: .init(target: .project(choice.project),
            commentID: commentID, revision: revision), choice: choice, privacyMode: "standard",
            acknowledged: true, privateSyncEnabled: false)
        let requestBytes = try canonical(object(Data(try request.json().utf8)))
        let selectorBytes = try canonical(selector)
        let manifestSelectorBytes = try canonical(manifestSelector)
        try require(requestBytes == selectorBytes && requestBytes == manifestSelectorBytes, "selector and expected request mismatch")
        let previewData = try XCTUnwrap(files[expectedFiles["preview"]!])
        let rawPlanData = try XCTUnwrap(files[expectedFiles["raw_plan"]!])
        try require(rawPlanData.count <= SavedCommentDeliveryPlan.rawPlanByteLimit, "raw plan budget")
        let preview = try XCTUnwrap(String(data: previewData, encoding: .utf8))
        let plan = try SavedCommentDeliveryPlan(response: preview, expected: request)
        XCTAssertTrue(plan.allowed)
        XCTAssertEqual(plan.sourceBody, "PUBLIC_ONLY_REAL_CLI_COMMENT_WIRE_CANARY_615")
        XCTAssertEqual(Data(plan.rawPlan.utf8), rawPlanData)
        XCTAssertNotEqual(plan.approvalDigest, plan.reviewDigest)
        let previewObject = try object(previewData)
        let capture = try XCTUnwrap(previewObject["native_source_capture"] as? [String: Any])
        let source = try XCTUnwrap(capture["source"] as? [String: Any])
        try require(Set(source.keys) == ["kind", "id", "target", "revision", "body", "visibility", "provenance"],
            "real fixture is not the reviewed basic Source")
        let receiptData = try XCTUnwrap(files[expectedFiles["receipt"]!])
        let replayData = try XCTUnwrap(files[expectedFiles["replay_receipt"]!])
        let receipt = try XCTUnwrap(String(data: receiptData, encoding: .utf8))
        let replay = try XCTUnwrap(String(data: replayData, encoding: .utf8))
        let delivered = try SavedCommentDeliveryResult(response: receipt, plan: plan)
        let replayed = try SavedCommentDeliveryResult(response: replay, plan: plan)
        for (first, second) in [(delivered.operationID, replayed.operationID), (delivered.remoteID, replayed.remoteID),
                                (delivered.remoteRevision, replayed.remoteRevision)] {
            XCTAssertTrue(first.utf8.elementsEqual(second.utf8))
        }
        let receiptObject = try object(receiptData)
        let replayObject = try object(replayData)
        XCTAssertEqual((receiptObject["local_markdown_write"] as? [String: Any])?["created"] as? Bool, true)
        XCTAssertEqual((replayObject["local_markdown_write"] as? [String: Any])?["created"] as? Bool, false)
        var mismatchedBody = previewObject
        Fixture.set(&mismatchedBody, path: ["native_source_capture", "source", "body"], value: "PUBLIC_ONLY_BODY_MISMATCH_615")
        XCTAssertThrowsError(try SavedCommentDeliveryPlan(response: Fixture.json(mismatchedBody), expected: request))
        var mismatchedRole = receiptObject
        Fixture.set(&mismatchedRole, path: ["local_markdown_write", "review_digest"], value: plan.reviewDigest)
        XCTAssertThrowsError(try SavedCommentDeliveryResult(response: Fixture.json(mismatchedRole), plan: plan))
        print("SAVED_COMMENT_DELIVERY_PUBLIC_WIRE_BRANCH_COMPLETED manifest_sha256=\(pinnedDigest) coverage=BASIC_SOURCE")
    }

    private func decodeRecords(_ value: [[String: Any]]) throws -> [CollaborationSyncBindingRecord] {
        try JSONDecoder().decode([CollaborationSyncBindingRecord].self, from: Data(Fixture.json(value).utf8))
    }
}

/// Shared synthetic wire fixtures exercise the desktop contract without a
/// compiler subprocess, provider, real state, or a claimed digest recomputation.
/// The root's isolated Go integration fixture owns real digest/runtime coverage.
enum SavedCommentDeliveryFixtures {
    static let selection = SavedCommentDeliverySelection(target: .project("fixture-project"),
                                                         commentID: "comment-fixture", revision: "comment-revision")
    static let choice = SavedCommentDeliveryChoice(bindingID: "saved-fixture", contractDigest: proof("b"),
        project: "fixture-project", provider: "local_markdown", account: "fixture-account", profile: "fixture-profile",
        directory: "/private/tmp/saved-comment-fixture")
    static let request = SavedCommentDeliveryRequest(selection: selection, choice: choice,
        privacyMode: "standard", acknowledged: true, privateSyncEnabled: false)
    static let body = "Stored Comment body.\nA second line with <review> & exact UTF-8."

    static func proof(_ role: String) -> String {
        // Every role remains visibly distinct, using only valid hexadecimal.
        let hex = ["b": "b", "d": "d", "i": "1", "p": "2", "r": "3", "s": "4", "t": "5", "a": "6", "u": "7", "x": "8"][role] ?? "9"
        return "sha256:" + String(repeating: hex, count: 64)
    }
    static func record(id: String = "saved-fixture") -> [String: Any] {
        ["binding": ["id": id, "local_project_id": choice.project, "remote_container": choice.directory,
                     "direction": "push", "authority": "local_primary",
                     "connection": ["provider": choice.provider, "account": choice.account, "profile": choice.profile]],
         "contract_digest": choice.contractDigest, "credential_configured": false,
         "capability_revision": "local-markdown/v1"]
    }
    static func preview(request: SavedCommentDeliveryRequest = SavedCommentDeliveryFixtures.request,
                        allowed: Bool = true) -> String { json(previewObject(request: request, allowed: allowed)) }
    static func previewObject(request: SavedCommentDeliveryRequest = SavedCommentDeliveryFixtures.request,
                              allowed: Bool = true) -> [String: Any] {
        let choice = request.choice, selection = request.selection
        let target: [String: Any] = ["kind": selection.target.kind.rawValue, "project_id": selection.target.project,
            "object_id": selection.target.objectID, "display_path": "Stored label\nDisplay path"]
        let source: [String: Any] = [
            "kind": "comment", "id": selection.commentID, "revision": selection.revision, "target": target,
            "body": body, "visibility": "project", "resolved": true,
            "mentions": [["id": "mention-fixture", "label": "Stored reviewer label", "author": [
                "kind": "provider_user", "id": "reviewer", "display_name": "Reviewer label",
                "provider": "fixture-provider", "account": "fixture-reviewer-account"]]],
            "attachments": [["id": "attachment-fixture", "name": "Evidence.txt", "media_type": "text/plain",
                             "size_bytes": Int64(9007199254740995), "digest": "sha256:artifact-reference"]],
            "reactions": [["key": "eyes", "actor": ["kind": "human", "id": "reactor", "display_name": "Actor label"]]],
            "provenance": ["origin": "local", "provider": "native-origin-provider",
                           "account": "native-origin-account", "remote_id": "native-origin-remote"],
        ]
        let connection: [String: Any] = ["provider": choice.provider, "account": choice.account, "profile": choice.profile]
        let contract: [String: Any] = ["id": choice.bindingID, "connection": connection,
            "local_project_id": choice.project, "remote_container": choice.directory, "direction": "push", "authority": "local_primary",
            "mapping": ["version": "local-markdown/v1", "kinds": [
                "comment": ["remote_kind": "markdown_comment", "fields": ["body": "body", "visibility": "visibility",
                    "mentions": "mentions", "attachments": "attachments", "reactions": "reactions", "resolved": "resolved", "parent": "parent"]],
                "note": ["remote_kind": "markdown_note", "fields": ["title": "title", "body": "body", "visibility": "visibility",
                    "mentions": "mentions", "attachments": "attachments"]]]]]
        let binding: [String: Any] = ["id": choice.bindingID, "capability": "collaboration", "provider": choice.provider,
            "account": choice.account, "profile": choice.profile, "local_project": choice.project,
            "remote_container": choice.directory, "direction": "push", "authority": "local_primary",
            "push_enabled": true, "pull_enabled": false, "mapping_version": "local-markdown/v1",
            "capability_revision": "local-markdown/v1", "credential": ["profile": choice.profile], "contract": contract,
            "contract_digest": choice.contractDigest, "created_at": "2026-10-06T10:00:00Z", "updated_at": "2026-10-06T10:00:00Z"]
        let writes: [[String: Any]] = [
            ["local_field": "body", "remote_field": "body", "value": body],
            ["local_field": "visibility", "remote_field": "visibility", "value": "project"],
            ["local_field": "mentions", "remote_field": "mentions", "value": json(source["mentions"]!)],
            ["local_field": "attachments", "remote_field": "attachments", "value": json(source["attachments"]!)],
            ["local_field": "reactions", "remote_field": "reactions", "value": json(source["reactions"]!)],
            ["local_field": "resolved", "remote_field": "resolved", "value": "true"],
        ]
        let preview: [String: Any] = ["schema_version": 1, "binding_id": choice.bindingID, "connection": connection,
            "source_kind": "comment", "source_id": selection.commentID, "source_revision": selection.revision,
            "target": target, "operation": "create", "remote_kind": "markdown_comment", "remote_container": choice.directory,
            "direction": "push", "authority": "local_primary", "mapping_version": "local-markdown/v1",
            "writes": writes, "coercions": [], "losses": [], "blocked": false, "digest": proof("p"),
            "egress": ["provider": choice.provider, "account": choice.account, "profile": choice.profile,
                "project_id": choice.project, "artifact_kind": "comment", "visibility": "project", "has_attachments": true, "has_mentions": true]]
        let retention: [String: Any] = ["provider": "local_filesystem", "local_payload": "mode_0600_until_explicit_deletion", "audit_receipt": "content_free_durable"]
        let decision: [String: Any] = ["decision": allowed ? "allow" : "block", "classification": "internal", "observed_posture": "local",
            "required_posture": "unknown", "reason": "Fixture local review", "finding_count": 0, "restricted_context": false]
        let review: [String: Any] = ["schema_version": 1, "sync_posture": "bound", "privacy_mode": request.privacyMode,
            "binding_id": choice.bindingID, "source_kind": "comment", "source_id": selection.commentID,
            "source_revision": selection.revision, "operation": "create", "preview_digest": proof("p"),
            "audience": ["provider": choice.provider, "account": choice.account, "profile": choice.profile,
                         "remote_container": choice.directory, "visibility": "project"],
            "direction": "push", "authority": "local_primary", "mapping_version": "local-markdown/v1",
            "capability_evidence": "local-markdown/v1", "private_resources": ["support": "supported"],
            "source_visibility": "project", "writes": writes, "decision": decision, "acknowledged": request.acknowledged,
            "private_sync_enabled": request.privateSyncEnabled, "retention": retention, "allowed": allowed,
            "denials": allowed ? [] : ["Fixture privacy denial"], "digest": proof("r"),
            "audit": ["schema_version": 1, "privacy_mode": request.privacyMode, "decision": allowed ? "allow" : "block",
                "classification": "internal", "finding_count": 0, "restricted_context": false,
                "audience_digest": proof("u"), "retention": retention, "digest": proof("a")]]
        let savedRequest: [String: Any] = ["schema_version": 1, "binding_id": choice.bindingID,
            "contract_digest": choice.contractDigest, "source": source, "privacy_mode": request.privacyMode,
            "acknowledged": request.acknowledged, "private_sync_enabled": request.privateSyncEnabled]
        let inspection: [String: Any] = ["schema_version": 1, "request": savedRequest, "binding": binding,
            "binding_snapshot_digest": proof("x"), "preview": preview, "review": review,
            "digest": proof("i"), "apply_available": false, "disclosures": ["Inspection only; delivery requires its separate approval."]]
        return ["schema_version": 1, "action": "preview", "collaboration_sync": NSNull(),
            "native_source_capture": ["schema_version": 1, "native_schema_version": 2, "source": source,
                                      "source_digest": proof("s"), "state_digest": proof("t")],
            "saved_local_markdown_comment_delivery_plan": ["schema_version": 1, "kind": "saved_local_markdown_comment_delivery",
                "inspection": inspection, "digest": proof("d"), "disclosures": ["Apply sends the reviewed snapshot without rechecking native currentness."]]]
    }
    static func receipt(plan: SavedCommentDeliveryPlan) -> String { json(receiptObject(plan: plan)) }
    static func receiptObject(plan: SavedCommentDeliveryPlan) -> [String: Any] {
        ["schema_version": 1, "action": "apply", "collaboration_sync": NSNull(),
         "local_markdown_write": ["schema_version": 1, "operation_id": "capability-operation-fixture",
            "binding_id": plan.bindingID, "state": "done", "preview_digest": plan.previewDigest,
            "review_digest": plan.approvalDigest, "remote_id": "markdown-fixture-comment",
            "remote_revision": "revision-fixture", "created": true]]
    }
    static func json(_ value: Any, pretty: Bool = false) -> String {
        let options: JSONSerialization.WritingOptions = pretty ? [.sortedKeys, .prettyPrinted, .withoutEscapingSlashes] : [.sortedKeys, .withoutEscapingSlashes]
        return String(decoding: try! JSONSerialization.data(withJSONObject: value, options: options), as: UTF8.self)
    }
    static func set(_ object: inout [String: Any], path: [String], value: Any) {
        guard let key = path.first else { return }
        if path.count == 1 { object[key] = value; return }
        var child = object[key] as? [String: Any] ?? [:]
        set(&child, path: Array(path.dropFirst()), value: value); object[key] = child
    }
}

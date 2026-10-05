import AppKit
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Complete wire shape from PrepareLocalMarkdownWrite. These synthetic digests
/// are stable correlation labels; only the backend verifies approval hashes.
enum LocalMarkdownReviewFixture {
    static let previewDigest = "sha256:" + String(repeating: "a", count: 64)
    static let reviewDigest = "sha256:" + String(repeating: "b", count: 64)
    static let approvalDigest = reviewDigest

    static func preview(
        request: String, mutate: ((inout [String: Any]) -> Void)? = nil
    ) throws -> String {
        var requestObject = try object(request)
        let source = try XCTUnwrap(requestObject["source"] as? [String: Any])
        let target = try XCTUnwrap(source["target"] as? [String: Any])
        let directory = NSString(string: try XCTUnwrap(requestObject["directory"] as? String)
            .trimmingCharacters(in: .whitespacesAndNewlines)).standardizingPath
        let account = try XCTUnwrap(requestObject["account"] as? String)
        let profile = try XCTUnwrap(requestObject["profile"] as? String)
        let binding = try XCTUnwrap(requestObject["binding_id"] as? String)
        let sourceID = try XCTUnwrap(source["id"] as? String)
        let revision = try XCTUnwrap(source["revision"] as? String)
        let body = try XCTUnwrap(source["body"] as? String)
        let project = try XCTUnwrap(target["project_id"] as? String)
        let mode = (requestObject["privacy_mode"] as? String).flatMap { $0.isEmpty ? nil : $0 } ?? "standard"
        let acknowledged = requestObject["acknowledged"] as? Bool ?? false
        let privateSync = requestObject["private_sync_enabled"] as? Bool ?? false
        requestObject["directory"] = directory
        requestObject["privacy_mode"] = mode
        if requestObject["obsidian_vault"] as? String == "" { requestObject.removeValue(forKey: "obsidian_vault") }
        if !privateSync { requestObject.removeValue(forKey: "private_sync_enabled") }
        let connection: [String: Any] = ["provider": "local_markdown", "account": account, "profile": profile]
        let writes: [[String: Any]] = [
            ["local_field": "body", "remote_field": "body", "value": body],
            ["local_field": "visibility", "remote_field": "visibility", "value": "project"],
        ]
        let retention: [String: Any] = [
            "provider": "local_filesystem", "local_payload": "mode_0600_until_explicit_deletion",
            "audit_receipt": "content_free_durable",
        ]
        let denied = mode == "incognito"
        let preview: [String: Any] = [
            "schema_version": 1, "binding_id": binding, "connection": connection,
            "source_kind": "comment", "source_id": sourceID, "source_revision": revision,
            "target": target, "operation": "create", "remote_kind": "markdown_comment",
            "remote_container": directory, "direction": "both", "authority": "local_primary",
            "mapping_version": "local-markdown/v1", "writes": writes,
            "coercions": [] as [Any], "losses": [] as [Any],
            "egress": [
                "provider": "local_markdown", "account": account, "profile": profile,
                "project_id": project, "artifact_kind": "comment", "visibility": "project",
                "has_attachments": false, "has_mentions": false,
            ] as [String: Any],
            "blocked": false, "digest": previewDigest,
        ]
        let review: [String: Any] = [
            "schema_version": 1, "sync_posture": "bound", "privacy_mode": mode,
            "binding_id": binding, "source_kind": "comment", "source_id": sourceID,
            "source_revision": revision, "operation": "create", "preview_digest": previewDigest,
            "audience": [
                "provider": "local_markdown", "account": account, "profile": profile,
                "remote_container": directory, "visibility": "project",
            ] as [String: Any],
            "direction": "both", "authority": "local_primary", "mapping_version": "local-markdown/v1",
            "capability_evidence": "local-markdown/v1", "private_resources": ["support": "supported"],
            "source_visibility": "project", "writes": writes,
            "decision": [
                "decision": "allow", "classification": "internal", "observed_posture": "local",
                "required_posture": "unknown", "reason": "project posture requirement satisfied",
                "finding_count": 0, "restricted_context": false,
            ] as [String: Any],
            "acknowledged": acknowledged, "private_sync_enabled": privateSync,
            "retention": retention,
            "audit": [
                "schema_version": 1, "privacy_mode": mode, "decision": "allow", "classification": "internal",
                "finding_count": 0, "restricted_context": false,
                "audience_digest": "sha256:" + String(repeating: "c", count: 64),
                "retention": retention, "digest": "sha256:" + String(repeating: "d", count: 64),
            ] as [String: Any],
            "allowed": !denied,
            "denials": denied ? ["Incognito refuses collaboration persistence and synchronization"] : [] as [String],
            "digest": reviewDigest,
        ]
        var root: [String: Any] = [
            "schema_version": 1, "action": "preview", "collaboration_sync": NSNull(),
            "local_markdown_plan": [
                "schema_version": 1, "request": requestObject, "preview": preview, "review": review,
            ] as [String: Any],
        ]
        mutate?(&root)
        return try json(root)
    }

    static func approvedReceipt(
        plan: LocalMarkdownDesktopPlan, state: String = "done", created: Bool = true
    ) throws -> String {
        try approvedReceipt(bindingID: plan.bindingID, previewDigest: plan.previewDigest,
                            reviewDigest: plan.approvalDigest, state: state, created: created)
    }

    static func approvedReceipt(
        bindingID: String, previewDigest: String = LocalMarkdownReviewFixture.previewDigest,
        reviewDigest: String = LocalMarkdownReviewFixture.reviewDigest, state: String = "done", created: Bool = true
    ) throws -> String {
        try json([
            "schema_version": 1, "action": "apply", "collaboration_sync": NSNull(),
            "local_markdown_write": [
                "schema_version": 1, "operation_id": "operation-reviewed", "binding_id": bindingID,
                "state": state, "preview_digest": previewDigest, "review_digest": reviewDigest,
                "remote_id": "comments/comment-reviewed.md", "remote_revision": "revision-delivered",
                "created": created,
            ] as [String: Any],
        ])
    }

    static func object(_ text: String) throws -> [String: Any] {
        guard let data = text.data(using: .utf8),
              let result = try JSONSerialization.jsonObject(with: data) as? [String: Any]
        else { throw LocalMarkdownDesktopError.invalidPreview }
        return result
    }

    static func json(_ value: [String: Any]) throws -> String {
        let data = try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])
        return try XCTUnwrap(String(data: data, encoding: .utf8))
    }

    static func set(_ value: Any?, path: [String], in root: inout [String: Any]) {
        guard let key = path.first else { return }
        if path.count == 1 { root[key] = value; return }
        guard var child = root[key] as? [String: Any] else { return }
        set(value, path: Array(path.dropFirst()), in: &child)
        root[key] = child
    }
}

final class LocalMarkdownDesktopReviewTests: XCTestCase {
    func testActualGoWireFixtureShowsExactOperationAndRetainsBackendDigests() throws {
        let request = try fixture("local-markdown-review-request-v1.json")
        let plan = try LocalMarkdownDesktopPlan(
            response: fixture("local-markdown-review-preview-v1.json"), expectedRequest: request)
        XCTAssertEqual(plan.bindingID, "local-markdown-review-fixture")
        XCTAssertEqual(plan.directory, "/tmp/commandem-review-fixture")
        XCTAssertEqual(plan.previewDigest, "sha256:1bcac271849bf2a69ff62fb0871c65bb78ad0cdb4bc6661e8069dbb547e90c33")
        XCTAssertEqual(plan.approvalDigest, "sha256:a2b282fe9e02407c3ebcb5f4ab046e05692900e6c1115892515b8673d9454208")
        XCTAssertEqual(plan.evidence.sourceID, "comment-review-fixture")
        XCTAssertEqual(plan.evidence.sourceRevision, "revision-review-fixture")
        XCTAssertEqual(plan.evidence.provider, "local_markdown")
        XCTAssertEqual(plan.evidence.account, "local-folder")
        XCTAssertEqual(plan.evidence.profile, "commandem-review-fixture")
        XCTAssertEqual(plan.evidence.direction, "both")
        XCTAssertEqual(plan.evidence.authority, "local_primary")
        XCTAssertEqual(plan.evidence.visibility, "project")
        XCTAssertEqual(plan.evidence.localPayloadRetention, "mode_0600_until_explicit_deletion")
        XCTAssertTrue(plan.allowed)
    }

    func testCompleteFixtureAcceptsOnlyCapturedRequestAndNormalizedDefaults() throws {
        let captured = try request(directory: "/tmp/review/child/../files")
        let response = try LocalMarkdownReviewFixture.preview(request: captured)
        let plan = try LocalMarkdownDesktopPlan(response: response, expectedRequest: captured)
        XCTAssertEqual(plan.directory, "/tmp/review/files")
        XCTAssertEqual(plan.evidence.privacyMode, "standard")
        XCTAssertFalse(plan.evidence.privateSyncEnabled)
        XCTAssertTrue(plan.evidence.acknowledged)
        XCTAssertEqual(plan.approvalDigest, LocalMarkdownReviewFixture.reviewDigest)
        let raw = try LocalMarkdownReviewFixture.object(plan.rawPlan)
        let original = try LocalMarkdownReviewFixture.object(response)
        XCTAssertTrue(NSDictionary(dictionary: raw).isEqual(to: try XCTUnwrap(original["local_markdown_plan"] as? [String: Any])))
    }

    func testCoherentReturnedPlanForDifferentRequestIsRefused() throws {
        let captured = try request()
        let mutations: [([String], Any)] = [
            (["source", "id"], "another-comment"), (["source", "revision"], "another-revision"),
            (["source", "body"], "Another exact comment"), (["source", "target", "object_id"], "m-87654321"),
            (["source", "target", "project_id"], "Other"), (["source", "target", "kind"], "campaign"),
            (["binding_id"], "another-binding"), (["account"], "another-account"),
            (["profile"], "another-profile"), (["directory"], "/tmp/other-folder"),
            (["acknowledged"], false), (["private_sync_enabled"], true), (["privacy_mode"], "strict"),
        ]
        for (path, value) in mutations {
            var changed = try LocalMarkdownReviewFixture.object(captured)
            LocalMarkdownReviewFixture.set(value, path: path, in: &changed)
            let otherRequest = try LocalMarkdownReviewFixture.json(changed)
            let response = try LocalMarkdownReviewFixture.preview(request: otherRequest)
            XCTAssertThrowsError(try LocalMarkdownDesktopPlan(response: response, expectedRequest: captured), path.joined(separator: "."))
        }
    }

    func testReturnedRequestProvenanceMustMatchCapturedRequest() throws {
        let captured = try request()
        // Only the returned request changes. All preview/review source tuples,
        // writes and digests stay intact, isolating captured-request correlation.
        let response = try LocalMarkdownReviewFixture.preview(request: captured) { root in
            LocalMarkdownReviewFixture.set("legacy", path: ["local_markdown_plan", "request", "source", "provenance", "origin"], in: &root)
        }
        XCTAssertThrowsError(try LocalMarkdownDesktopPlan(response: response, expectedRequest: captured))
    }

    func testCanonicallyEquivalentUnicodeCannotSubstituteExactSourceIdentity() throws {
        var value = try LocalMarkdownReviewFixture.object(request())
        LocalMarkdownReviewFixture.set("caf\u{00E9}", path: ["source", "id"], in: &value)
        let captured = try LocalMarkdownReviewFixture.json(value)
        let response = try LocalMarkdownReviewFixture.preview(request: captured) { root in
            for section in ["preview", "review"] {
                LocalMarkdownReviewFixture.set("cafe\u{0301}", path: ["local_markdown_plan", section, "source_id"], in: &root)
            }
        }
        XCTAssertThrowsError(try LocalMarkdownDesktopPlan(response: response, expectedRequest: captured))
    }

    func testPreviewReviewAudienceWritesAndPolicyMustCorrelate() throws {
        let captured = try request()
        let mutations: [([String], Any)] = [
            (["preview", "source_id"], "other"), (["preview", "source_revision"], "other"),
            (["preview", "connection", "provider"], "other"), (["preview", "connection", "account"], "other"),
            (["preview", "connection", "profile"], "other"), (["preview", "remote_container"], "/tmp/other"),
            (["preview", "operation"], "edit"), (["preview", "direction"], "push"),
            (["preview", "authority"], "external_primary"), (["preview", "egress", "visibility"], "shared"),
            (["preview", "target", "object_id"], "other"), (["preview", "remote_kind"], "markdown_note"),
            (["preview", "mapping_version"], "other"), (["preview", "blocked"], true),
            (["preview", "coercions"], ["unexpected"]), (["preview", "losses"], ["unexpected"]),
            (["preview", "writes"], [["local_field": "body", "remote_field": "body", "value": "substituted"]]),
            (["preview", "egress", "has_attachments"], true), (["preview", "egress", "has_mentions"], true),
            (["review", "audience", "provider"], "other"), (["review", "audience", "account"], "other"),
            (["review", "audience", "profile"], "other"), (["review", "audience", "remote_container"], "/tmp/other"),
            (["review", "audience", "visibility"], "shared"), (["review", "direction"], "pull"),
            (["review", "authority"], "external_primary"), (["review", "preview_digest"], LocalMarkdownReviewFixture.reviewDigest),
            (["review", "writes"], [] as [Any]), (["review", "private_resources", "support"], "unsupported"),
            (["review", "source_visibility"], "private"), (["review", "sync_posture"], "local_only"),
            (["review", "capability_evidence"], "other"), (["review", "acknowledged"], false),
            (["review", "private_sync_enabled"], true), (["review", "privacy_mode"], "incognito"),
            (["review", "decision", "classification"], "public"), (["review", "decision", "observed_posture"], "unknown"),
            (["review", "decision", "required_posture"], "local"), (["review", "decision", "finding_count"], -1),
            (["review", "audit", "decision"], "block"), (["review", "audit", "finding_count"], 1),
            (["review", "retention", "provider"], "provider_managed"),
            (["review", "retention", "local_payload"], "not-retained"),
            (["review", "audit", "retention", "audit_receipt"], "unknown"),
            (["review", "allowed"], false), (["review", "denials"], ["blocked"]),
        ]
        for (path, value) in mutations {
            let response = try LocalMarkdownReviewFixture.preview(request: captured) { root in
                LocalMarkdownReviewFixture.set(value, path: ["local_markdown_plan"] + path, in: &root)
            }
            XCTAssertThrowsError(try LocalMarkdownDesktopPlan(response: response, expectedRequest: captured), path.joined(separator: "."))
        }
    }

    func testAbsentNullSparseWrongTypesAndMalformedProofsAreRefused() throws {
        let captured = try request()
        for text in ["{}", "null", "[]", "not JSON"] {
            XCTAssertThrowsError(try LocalMarkdownDesktopPlan(response: text, expectedRequest: captured))
        }
        let required: [[String]] = [
            ["request"], ["preview"], ["review"], ["preview", "connection"], ["preview", "egress"],
            ["preview", "writes"], ["review", "audience"], ["review", "decision"], ["review", "retention"],
            ["review", "audit"], ["review", "denials"], ["review", "allowed"],
        ]
        let invalid: [Any?] = [nil, NSNull(), "wrong shape"]
        for path in required {
            for value in invalid {
                let response = try LocalMarkdownReviewFixture.preview(request: captured) { root in
                    LocalMarkdownReviewFixture.set(value, path: ["local_markdown_plan"] + path, in: &root)
                }
                XCTAssertThrowsError(try LocalMarkdownDesktopPlan(response: response, expectedRequest: captured), path.joined(separator: "."))
            }
        }
        for path in [["preview", "digest"], ["review", "digest"], ["review", "audit", "digest"], ["review", "audit", "audience_digest"]] {
            for digest in ["", "sha256:preview", "sha256:" + String(repeating: "G", count: 64)] {
                let response = try LocalMarkdownReviewFixture.preview(request: captured) { root in
                    LocalMarkdownReviewFixture.set(digest, path: ["local_markdown_plan"] + path, in: &root)
                }
                XCTAssertThrowsError(try LocalMarkdownDesktopPlan(response: response, expectedRequest: captured))
            }
        }
        let numericBoolean = try LocalMarkdownReviewFixture.preview(request: captured) { root in
            LocalMarkdownReviewFixture.set(1, path: ["local_markdown_plan", "review", "allowed"], in: &root)
        }
        XCTAssertThrowsError(try LocalMarkdownDesktopPlan(response: numericBoolean, expectedRequest: captured))
    }

    func testConsistentDeniedReviewIsInspectableAndNeverAllowed() throws {
        let captured = try request()
        let response = try LocalMarkdownReviewFixture.preview(request: captured) { root in
            for section in ["decision", "audit"] {
                LocalMarkdownReviewFixture.set("block", path: ["local_markdown_plan", "review", section, "decision"], in: &root)
                LocalMarkdownReviewFixture.set(1, path: ["local_markdown_plan", "review", section, "finding_count"], in: &root)
            }
            LocalMarkdownReviewFixture.set("blocked by synthetic control", path: ["local_markdown_plan", "review", "decision", "reason"], in: &root)
            LocalMarkdownReviewFixture.set(false, path: ["local_markdown_plan", "review", "allowed"], in: &root)
            LocalMarkdownReviewFixture.set(["blocked by synthetic control"], path: ["local_markdown_plan", "review", "denials"], in: &root)
        }
        let plan = try LocalMarkdownDesktopPlan(response: response, expectedRequest: captured)
        XCTAssertFalse(plan.allowed)
        XCTAssertEqual(plan.denials, ["blocked by synthetic control"])
        XCTAssertEqual(plan.evidence.decision, "block")
    }

    func testCapturedIncognitoDenialRetainsActualReasonAndPrivacyEvidence() throws {
        var value = try LocalMarkdownReviewFixture.object(request())
        value["privacy_mode"] = "incognito"
        let captured = try LocalMarkdownReviewFixture.json(value)
        let plan = try LocalMarkdownDesktopPlan(
            response: LocalMarkdownReviewFixture.preview(request: captured), expectedRequest: captured)
        XCTAssertFalse(plan.allowed)
        XCTAssertEqual(plan.evidence.privacyMode, "incognito")
        XCTAssertEqual(plan.denials, ["Incognito refuses collaboration persistence and synchronization"])
    }

    func testPresentationShowsActualAuthorityRetentionAndBindingEffects() throws {
        let captured = try request()
        let plan = try LocalMarkdownDesktopPlan(response: LocalMarkdownReviewFixture.preview(request: captured), expectedRequest: captured)
        let text = LocalMarkdownDesktopReviewPresentation.document(review: review(), plan: plan)
        XCTAssertTrue(text.complete)
        for expected in [
            "Requested intent", "Actual reviewed operation", "Provider: local_markdown", "Logical account: local-folder",
            "Profile: review", "Authority: local_primary", "Direction: both", "Audience visibility label: project",
            "local_filesystem", "mode_0600_until_explicit_deletion", "content_free_durable",
            "Apply saves a two-way binding", "can poll and import", "watcher health is unverified", "collaborator ACLs",
        ] { XCTAssertTrue(text.text.string.contains(expected), expected) }
        XCTAssertFalse(text.text.string.contains("Exact preview approved"))
    }

    func testUnsupportedAndUnpreparedReviewNeverInventActualEvidence() throws {
        let unprepared = LocalMarkdownDesktopReviewPresentation.document(review: review(), plan: nil)
        XCTAssertTrue(unprepared.text.string.contains("No operation has been prepared"))
        XCTAssertFalse(unprepared.text.string.contains("Authority: local_primary"))
        let unsupported = review(mode: .trackerOnly)
        XCTAssertFalse(unsupported.supportsLocalMarkdown)
        XCTAssertNotNil(unsupported.localMarkdownRefusal)
        let document = LocalMarkdownDesktopReviewPresentation.document(review: unsupported, plan: nil)
        XCTAssertTrue(document.text.string.contains("requires external-primary delivery"))
        XCTAssertFalse(document.text.string.contains("Commandem is primary"))
    }

    func testUnsupportedReviewShowsOneRefusalAndRetainsDistinctErrors() throws {
        let unsupported = review(mode: .trackerOnly)
        let refusal = try XCTUnwrap(unsupported.localMarkdownRefusal)
        let repeated = LocalMarkdownDesktopReviewPresentation.document(
            review: unsupported, plan: nil, error: refusal)
        XCTAssertEqual(repeated.text.string.components(separatedBy: refusal).count - 1, 1)
        XCTAssertFalse(repeated.text.string.contains("Delivery / preview unavailable:"))

        let separate = LocalMarkdownDesktopReviewPresentation.document(
            review: unsupported, plan: nil, error: "A distinct cancellation error")
        XCTAssertTrue(separate.text.string.contains("Delivery / preview unavailable: A distinct cancellation error"))
    }

    func testMetadataControlsAreEscapedAndLongEvidenceCannotHideApproval() throws {
        var captured = try LocalMarkdownReviewFixture.object(request())
        captured["profile"] = "review\nAuthority: forged\u{202E}"
        let requestText = try LocalMarkdownReviewFixture.json(captured)
        let plan = try LocalMarkdownDesktopPlan(response: LocalMarkdownReviewFixture.preview(request: requestText), expectedRequest: requestText)
        let document = LocalMarkdownDesktopReviewPresentation.document(review: review(), plan: plan)
        XCTAssertTrue(document.text.string.contains("review\\u{000A}Authority: forged\\u{202E}"))
        XCTAssertFalse(document.text.string.contains("\nAuthority: forged"))
        XCTAssertFalse(document.text.string.contains("\u{202E}"))
        let giant = CommentDestinationReview(target: review().target, body: String(repeating: "é", count: 100_000), plan: review().plan)
        let bounded = LocalMarkdownDesktopReviewPresentation.document(review: giant, plan: plan)
        XCTAssertFalse(bounded.complete)
        XCTAssertLessThanOrEqual(bounded.text.string.utf8.count, LocalMarkdownDesktopReviewPresentation.maxDocumentBytes)
        XCTAssertTrue(bounded.text.string.contains("Review display bounded"))
    }

    private func request(directory: String = "/tmp/review") throws -> String {
        try LocalMarkdownDesktopRequest.payload(
            target: review().target, body: review().body, sourceID: "comment-reviewed",
            revision: "revision-reviewed", directory: directory, bindingID: "binding-reviewed")
    }

    private func review(mode: CommentDestinationMode = .localAndTracker) -> CommentDestinationReview {
        CommentDestinationReview(
            target: LocalCommentTarget(kind: .mission, project: "Demo", objectID: "m-12345678", title: "Review the operation"),
            body: "Review the exact synthetic comment.", plan: .safeFallback(for: mode))
    }

    private func fixture(_ name: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("testdata/" + name), encoding: .utf8)
    }
}

import XCTest
@testable import CommandemMenuBar

private actor RetryCalls {
    var calls: [([String], String)] = []
    func add(_ args: [String], _ input: String) { calls.append((args, input)) }
    func read() -> [([String], String)] { calls }
}

@MainActor
final class CollaborationDeliveryRetryTests: XCTestCase {
    func testFreshModelReopensByOperationThenForwardsExactReviewedBytes() async throws {
        let calls = RetryCalls()
        let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { args, input in
            await calls.add(args, input)
            return .init(ok: true, output: args.contains("--preview-delivery-retry") ? Self.preview() : Self.receipt(), stderr: "", exitCode: 0)
        })
        await model.preview(operationID: "operation-1")
        let reviewed = try XCTUnwrap(model.plan)
        let previewCalls = await calls.read()
        XCTAssertEqual(previewCalls.count, 1)
        XCTAssertEqual(previewCalls[0].0, ["sync", "collaboration", "--preview-delivery-retry", "-", "--json"])
        XCTAssertFalse(previewCalls[0].0.contains("--approve-digest"))
        let confirmed = await model.apply()
        XCTAssertTrue(confirmed)
        let all = await calls.read()
        XCTAssertEqual(all.count, 2)
        XCTAssertEqual(all[1].1, reviewed.rawJSON)
        XCTAssertEqual(all[1].0, ["sync", "collaboration", "--apply-delivery-retry", "-", "--approve-digest", reviewed.id, "--json"])
        XCTAssertNil(model.plan)
        XCTAssertNil(model.error)
    }

    func testWrongOperationCannotBeReviewed() async {
        let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { _, _ in
            .init(ok: true, output: Self.preview().replacingOccurrences(of: "operation-1", with: "other"), stderr: "", exitCode: 0)
        })
        await model.preview(operationID: "operation-1")
        XCTAssertNil(model.plan)
        XCTAssertNotNil(model.error)
    }

    func testUnsupportedProviderReasonIsVisibleAndNeverApplies() async {
        let calls = RetryCalls()
        let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { args, input in
            await calls.add(args, input)
            return .init(ok: false, output: "", stderr: "Local Markdown recovery only; no account inferred", exitCode: 1)
        })
        await model.preview(operationID: "operation-1")
        XCTAssertNil(model.plan)
        XCTAssertEqual(model.error, CollaborationDeliveryRetryModel.readFailure)
        let confirmed = await model.apply()
        XCTAssertFalse(confirmed)
        let all = await calls.read()
        XCTAssertEqual(all.count, 1)
    }

    func testDeadlineErrorPreservesReviewedPlanAndDoesNotConfirmDelivery() async {
        let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { args, _ in
            args.contains("--preview-delivery-retry")
                ? .init(ok: true, output: Self.preview(), stderr: "", exitCode: 0)
                : .init(ok: false, output: "", stderr: "Not due before 12:05; no retry started", exitCode: 1)
        })
        await model.preview(operationID: "operation-1")
        let confirmed = await model.apply()
        XCTAssertFalse(confirmed)
        XCTAssertNotNil(model.plan)
        XCTAssertEqual(model.error, CollaborationDeliveryRetryModel.applyFailure)
        XCTAssertFalse(model.working)
    }

    func testMismatchedReceiptDoesNotClaimOriginalDelivery() async throws {
        let changes: [(String, Any)] = [
            ("schema_version", 2), ("schema_version", true), ("operation_id", "other"),
            ("binding_id", "other"), ("state", "retry"), ("created", true), ("created", 0),
            ("preview_digest", "other"), ("review_digest", "other"), ("remote_id", ""), ("remote_revision", "")
        ]
        for (key, value) in changes {
            var root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(Self.receipt().utf8)) as? [String: Any])
            var retry = try XCTUnwrap(root["delivery_retry"] as? [String: Any])
            var delivery = try XCTUnwrap(retry["delivery"] as? [String: Any])
            delivery[key] = value; retry["delivery"] = delivery; root["delivery_retry"] = retry
            let invalid = String(decoding: try JSONSerialization.data(withJSONObject: root), as: UTF8.self)
            let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { args, _ in
                .init(ok: true, output: args.contains("--preview-delivery-retry") ? Self.preview() : invalid, stderr: "", exitCode: 0)
            })
            await model.preview(operationID: "operation-1")
            let confirmed = await model.apply()
            XCTAssertFalse(confirmed, key)
            XCTAssertNotNil(model.plan, key)
            XCTAssertNotNil(model.error, key)
        }
    }

    func testMalformedFutureOrOversizedPreviewFailsClosed() throws {
        for (old, new) in [
            ("\"schema_version\":1", "\"schema_version\":2"),
            ("\"schema_version\":1", "\"schema_version\":true"),
            ("\"attempts\":1", "\"attempts\":-1"),
            ("\"attempts\":1", "\"attempts\":true"),
            ("\"state\":\"retry\"", "\"state\":\"done\""),
            ("Original text", String(repeating: "x", count: 64001)),
            (String(repeating: "0", count: 64), String(repeating: "z", count: 64))
        ] {
            XCTAssertThrowsError(try CollaborationDeliveryRetryPlan(response: Self.preview().replacingOccurrences(of: old, with: new)))
        }
    }

    nonisolated static func preview() -> String {
        """
        {"schema_version":1,"action":"preview","delivery_retry_plan":{"schema_version":1,"request":{"schema_version":1,"operation_id":"operation-1"},"binding_id":"binding-1","account":"local-folder","profile":"Release","destination":"/fixture/Release","visibility":"project","original_privacy_mode":"standard","source_id":"comment-1","source_revision":"revision-2","operation":"create","state":"retry","attempts":1,"not_before":"2026-10-03T12:05:00Z","preview_digest":"sha256:\(String(repeating: "1", count: 64))","review_digest":"sha256:\(String(repeating: "2", count: 64))","text":"Original text","display_truncated":false,"effect":"Deliver the original revision. Later edits are not included.","digest":"\(String(repeating: "0", count: 64))"}}
        """
    }

    nonisolated static func receipt() -> String {
        """
        {"schema_version":1,"action":"apply","delivery_retry":{"schema_version":1,"retry_digest":"\(String(repeating: "0", count: 64))","delivery":{"schema_version":1,"operation_id":"operation-1","binding_id":"binding-1","state":"done","created":false,"preview_digest":"sha256:\(String(repeating: "1", count: 64))","review_digest":"sha256:\(String(repeating: "2", count: 64))","remote_id":"markdown:comment-1","remote_revision":"hash:1"}}}
        """
    }
}

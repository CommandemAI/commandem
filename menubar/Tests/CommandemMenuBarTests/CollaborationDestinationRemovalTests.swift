import CryptoKit
import Foundation
import XCTest
@testable import CommandemMenuBar

private actor DestinationRemovalCalls {
    private var values: [([String], String)] = []
    func append(_ arguments: [String], _ input: String) { values.append((arguments, input)) }
    func read() -> [([String], String)] { values }
}
private actor DestinationRemovalPending {
    private var continuation: CheckedContinuation<CommandemExec.Result, Never>?
    private var arrived = false
    func response() async -> CommandemExec.Result {
        await withCheckedContinuation { continuation = $0; arrived = true }
    }
    func hasArrived() -> Bool { arrived }
    func finish(_ response: CommandemExec.Result) { continuation?.resume(returning: response); continuation = nil }
}

@MainActor
final class CollaborationDestinationRemovalTests: XCTestCase {
    func testAuthenticGoAllowedUsedAndMissingDigestVectors() throws {
        let allowed = try Self.plan()
        XCTAssertTrue(allowed.wire.allowed)
        XCTAssertEqual(allowed.id, Self.allowedDigest)
        XCTAssertEqual(allowed.rawJSON, Self.allowedRaw)
        XCTAssertEqual(allowed.wire.checkpoint?.bindingID, "capability:collaboration:fixture-destination")
        XCTAssertEqual(allowed.wire.checkpoint?.rateLimitedUntil, "0001-01-01T00:00:00Z")
        let used = try Self.plan(raw: Self.usedRaw())
        XCTAssertFalse(used.wire.allowed)
        XCTAssertEqual(used.wire.denials, ["binding has retained receipts"])
        XCTAssertEqual(used.id, "sha256:18c1a8dcb59c40e7e42431d02d2b4c1e31f7abc743977cbeb439d4bf7078edc2")
        let missingRequest = CollaborationDestinationRemovalRequest(bindingID: "missing-fixture", contractDigest: Self.contractDigest)
        let missing = try Self.plan(raw: Self.missingRaw(), request: missingRequest)
        XCTAssertFalse(missing.wire.allowed)
        XCTAssertNil(missing.wire.binding)
        XCTAssertNil(missing.wire.checkpoint)
        XCTAssertEqual(missing.id, "sha256:d467fc605a8f6fc1f8d399aa26cf1fc0fad5d6b12c671e072ac734dcf24ccbb3")
    }

    func testPlanPreservesOriginalWhitespaceArtifactNotReencodedWire() throws {
        let raw = Self.allowedRaw.replacingOccurrences(of: ",\"", with: ",\n  \"")
        let plan = try Self.plan(raw: raw)
        XCTAssertEqual(plan.rawJSON, raw)
        XCTAssertEqual(plan.id, Self.allowedDigest)
    }

    func testTamperedDisclosureAndDigestRefuse() throws {
        for raw in [Self.allowedRaw.replacingOccurrences(of: "Preserves native content", with: "Deletes native content"),
                    Self.allowedRaw.replacingOccurrences(of: Self.allowedDigest, with: Self.contractDigest)] {
            XCTAssertThrowsError(try Self.plan(raw: raw))
        }
    }

    func testRehashedWrongRequestIdentityAndContractProofRefuse() throws {
        let changedRequest = try Self.modified { object in
            var request = object["request"] as! [String: Any]
            request["binding_id"] = "different-selected-binding"
            object["request"] = request
        }
        XCTAssertThrowsError(try Self.plan(raw: changedRequest))
        let changedContract = try Self.modified { object in
            var binding = object["binding"] as! [String: Any]
            var contract = binding["contract"] as! [String: Any]
            contract["remote_container"] = "/fixture/changed-destination"
            binding["remote_container"] = "/fixture/changed-destination"
            binding["contract"] = contract
            binding["contract_digest"] = try Self.digest(contract)
            object["binding"] = binding
        }
        XCTAssertThrowsError(try Self.plan(raw: changedContract))
    }

    func testRehashedWrongBindingMetadataAndCheckpointRefuse() throws {
        for key in ["id", "account", "profile", "local_project", "remote_container", "mapping_version"] {
            let raw = try Self.modified { object in
                var binding = object["binding"] as! [String: Any]
                binding[key] = "changed-captured-metadata"
                object["binding"] = binding
            }
            XCTAssertThrowsError(try Self.plan(raw: raw), key)
        }
        let raw = try Self.modified { object in
            var checkpoint = object["checkpoint"] as! [String: Any]
            checkpoint["binding_id"] = "capability:collaboration:another-binding"
            object["checkpoint"] = checkpoint
        }
        XCTAssertThrowsError(try Self.plan(raw: raw))
    }

    func testDeniedChangedContractDigestCanBeDisplayedWithoutAuthorizingApply() throws {
        let otherDigest = "sha256:" + String(repeating: "b", count: 64)
        let request = CollaborationDestinationRemovalRequest(bindingID: "fixture-destination", contractDigest: otherDigest)
        let raw = try Self.modified { object in
            var captured = object["request"] as! [String: Any]
            captured["contract_digest"] = otherDigest
            object["request"] = captured
            object["allowed"] = false
            object["denials"] = ["stored binding contract no longer matches the requested digest"]
        }
        let denied = try Self.plan(raw: raw, request: request)
        XCTAssertFalse(denied.wire.allowed)
        XCTAssertEqual(denied.wire.binding?.contractDigest, Self.contractDigest)
    }

    func testDuplicateUnknownTrailingAndNumericBooleanRefuse() throws {
        let responses = [
            Self.envelope(Self.allowedRaw.replacingOccurrences(of: "\"allowed\":true", with: "\"allowed\":true,\"allowed\":true")),
            Self.envelope(Self.allowedRaw.replacingOccurrences(of: "\"allowed\":true", with: "\"allowed\":1")),
            Self.envelope(Self.allowedRaw.replacingOccurrences(of: "\"push_enabled\":true", with: "\"push_enabled\":1")),
            Self.envelope(Self.allowedRaw.replacingOccurrences(of: "\"schema_version\":1", with: "\"schema_version\":2")),
            Self.envelope(Self.allowedRaw.replacingOccurrences(of: "\"allowed\":true", with: "\"future\":true,\"allowed\":true")),
            Self.envelope(Self.allowedRaw) + " {}",
            Self.envelope(Self.allowedRaw).replacingOccurrences(of: "\"action\":\"preview\"", with: "\"action\":\"apply\"")
        ]
        for response in responses {
            XCTAssertThrowsError(try CollaborationDestinationRemovalPlan(response: response, submittedRequest: Self.request))
        }
    }

    func testAllowedWithoutBindingCheckpointOrWithDenialsRefuses() throws {
        for missing in ["binding", "checkpoint"] {
            let raw = try Self.modified { $0.removeValue(forKey: missing) }
            XCTAssertThrowsError(try Self.plan(raw: raw), missing)
        }
        let raw = try Self.modified { $0["denials"] = ["binding has retained receipts"] }
        XCTAssertThrowsError(try Self.plan(raw: raw))
    }

    func testPreviewAndApplyUseExactArtifactFlagsAndRetireApproval() async throws {
        let calls = DestinationRemovalCalls()
        let raw = Self.allowedRaw.replacingOccurrences(of: ",\"", with: ",\n  \"")
        let preview = Self.envelope(raw)
        let result = Self.receipt()
        let model = CollaborationDestinationRemovalModel(commandemPath: "/fixture/commandem", runner: { arguments, input in
            await calls.append(arguments, input)
            return Self.success(arguments.contains("--preview-binding-removal") ? preview : result)
        })
        await model.preview(request: Self.request)
        XCTAssertNotNil(model.plan)
        let approved = await model.apply(request: Self.request, acknowledged: true)
        XCTAssertTrue(approved)
        XCTAssertTrue(model.result?.removed == true)
        XCTAssertNil(model.plan)
        let all = await calls.read()
        XCTAssertEqual(all.count, 2)
        XCTAssertEqual(all[0].0, ["sync", "collaboration", "--preview-binding-removal", "-", "--json"])
        XCTAssertEqual(try JSONDecoder().decode(CollaborationDestinationRemovalRequest.self, from: Data(all[0].1.utf8)), Self.request)
        XCTAssertEqual(all[1].0, ["sync", "collaboration", "--apply-binding-removal", "-", "--approve-digest", Self.allowedDigest, "--json"])
        XCTAssertEqual(all[1].1, raw)
        let replay = await model.apply(request: Self.request, acknowledged: true)
        XCTAssertFalse(replay)
        let final = await calls.read()
        XCTAssertEqual(final.count, 2)
    }

    func testUnacknowledgedDeniedAndChangedSelectionCannotStartApply() async throws {
        for raw in [Self.allowedRaw, try Self.usedRaw()] {
            let calls = DestinationRemovalCalls()
            let preview = Self.envelope(raw)
            let model = CollaborationDestinationRemovalModel(commandemPath: "/fixture", runner: { args, input in
                await calls.append(args, input)
                return Self.success(preview)
            })
            await model.preview(request: Self.request)
            let applied = await model.apply(request: Self.request, acknowledged: raw != Self.allowedRaw)
            XCTAssertFalse(applied)
            let recorded = await calls.read()
            XCTAssertEqual(recorded.count, 1)
        }
        let calls = DestinationRemovalCalls()
        let model = CollaborationDestinationRemovalModel(commandemPath: "/fixture", runner: { args, input in
            await calls.append(args, input)
            return Self.success(Self.envelope(Self.allowedRaw))
        })
        await model.preview(request: Self.request)
        let changed = CollaborationDestinationRemovalRequest(bindingID: "another-selection", contractDigest: Self.contractDigest)
        let applied = await model.apply(request: changed, acknowledged: true)
        XCTAssertFalse(applied)
        XCTAssertNil(model.plan)
        let recorded = await calls.read()
        XCTAssertEqual(recorded.count, 1)
    }

    func testInvalidAndDisconnectedSelectionDoesNotInvokeRunner() async {
        let invalids = [CollaborationDestinationRemovalRequest(bindingID: "", contractDigest: Self.contractDigest),
            CollaborationDestinationRemovalRequest(bindingID: " padded ", contractDigest: Self.contractDigest),
            CollaborationDestinationRemovalRequest(bindingID: "valid", contractDigest: "unknown")]
        for request in invalids + [Self.request] {
            let calls = DestinationRemovalCalls()
            let model = CollaborationDestinationRemovalModel(commandemPath: request == Self.request ? "" : "/fixture", runner: { args, input in
                await calls.append(args, input); return Self.success("{}")
            })
            await model.preview(request: request)
            XCTAssertNotNil(model.error)
            let recorded = await calls.read()
            XCTAssertTrue(recorded.isEmpty)
        }
    }

    func testFailedPreviewRetainsNoApprovalAndNoRemovalClaim() async {
        let model = CollaborationDestinationRemovalModel(commandemPath: "/fixture", runner: { _, _ in
            .init(ok: false, output: "", stderr: "fixture transport failure", exitCode: 1)
        })
        await model.preview(request: Self.request)
        XCTAssertNil(model.plan)
        XCTAssertNil(model.result)
        XCTAssertFalse(model.unconfirmed)
        XCTAssertTrue(model.error?.contains("No removal command was started") == true)
    }

    func testFailedOrWrongRemovalReceiptIsUnconfirmedNotUnchanged() async throws {
        let responses: [CommandemExec.Result] = [
            .init(ok: false, output: "", stderr: "fixture response lost", exitCode: 1),
            Self.success(Self.receipt().replacingOccurrences(of: "fixture-destination", with: "another-destination")),
            Self.success(Self.receipt().replacingOccurrences(of: Self.allowedDigest, with: Self.contractDigest)),
            Self.success(Self.receipt().replacingOccurrences(of: "\"removed\":true", with: "\"removed\":false")),
            Self.success(Self.receipt().replacingOccurrences(of: "\"removed\":true", with: "\"removed\":1")),
            Self.success(Self.receipt().replacingOccurrences(of: "\"schema_version\":1", with: "\"schema_version\":2"))
        ]
        for response in responses {
            let model = CollaborationDestinationRemovalModel(commandemPath: "/fixture", runner: { args, _ in
                args.contains("--preview-binding-removal") ? Self.success(Self.envelope(Self.allowedRaw)) : response
            })
            await model.preview(request: Self.request)
            let applied = await model.apply(request: Self.request, acknowledged: true)
            XCTAssertFalse(applied)
            XCTAssertNil(model.plan)
            XCTAssertNil(model.result)
            XCTAssertTrue(model.unconfirmed)
            XCTAssertTrue(model.error?.contains("refresh") == true)
        }
    }

    func testCanceledPreviewRemainsSingleFlightAndRejectsLatePublication() async {
        let pending = DestinationRemovalPending()
        let calls = DestinationRemovalCalls()
        let model = CollaborationDestinationRemovalModel(commandemPath: "/fixture", runner: { args, input in
            await calls.append(args, input); return await pending.response()
        })
        let task = Task { await model.preview(request: Self.request) }
        while !(await pending.hasArrived()) { await Task.yield() }
        model.cancel()
        await model.preview(request: Self.request)
        XCTAssertTrue(model.working)
        await pending.finish(Self.success(Self.envelope(Self.allowedRaw)))
        await task.value
        XCTAssertNil(model.plan)
        XCTAssertNil(model.error)
        XCTAssertFalse(model.working)
        let recorded = await calls.read()
        XCTAssertEqual(recorded.count, 1)
    }

    func testCanceledApplyCannotPublishLateSuccessOrStartAnotherCommand() async throws {
        let pending = DestinationRemovalPending()
        let calls = DestinationRemovalCalls()
        let model = CollaborationDestinationRemovalModel(commandemPath: "/fixture", runner: { args, input in
            await calls.append(args, input)
            if args.contains("--preview-binding-removal") { return Self.success(Self.envelope(Self.allowedRaw)) }
            return await pending.response()
        })
        await model.preview(request: Self.request)
        let task = Task { await model.apply(request: Self.request, acknowledged: true) }
        while !(await pending.hasArrived()) { await Task.yield() }
        model.cancel()
        let duplicate = await model.apply(request: Self.request, acknowledged: true)
        XCTAssertFalse(duplicate)
        await pending.finish(Self.success(Self.receipt()))
        let completed = await task.value
        XCTAssertFalse(completed)
        XCTAssertNil(model.result)
        XCTAssertNil(model.plan)
        XCTAssertFalse(model.working)
        let recorded = await calls.read()
        XCTAssertEqual(recorded.count, 2)
    }

    func testByteDistinctUnicodeRequestDoesNotAliasCanonicalEquivalentSelection() throws {
        let composed = CollaborationDestinationRemovalRequest(bindingID: "caf\u{e9}", contractDigest: Self.contractDigest)
        let decomposed = CollaborationDestinationRemovalRequest(bindingID: "cafe\u{301}", contractDigest: Self.contractDigest)
        XCTAssertTrue(composed.valid)
        XCTAssertTrue(decomposed.valid)
        XCTAssertNotEqual(composed, decomposed)
        let envelope = try Self.modified { object in
            var request = object["request"] as! [String: Any]
            request["binding_id"] = decomposed.bindingID
            object["request"] = request
        }
        XCTAssertThrowsError(try Self.plan(raw: envelope, request: composed))
    }

    func testTaskCancellationRetiresStartedApplyApprovalAndReportsUnconfirmed() async throws {
        let pending = DestinationRemovalPending()
        let calls = DestinationRemovalCalls()
        let model = CollaborationDestinationRemovalModel(commandemPath: "/fixture", runner: { args, input in
            await calls.append(args, input)
            if args.contains("--preview-binding-removal") { return Self.success(Self.envelope(Self.allowedRaw)) }
            return await pending.response()
        })
        await model.preview(request: Self.request)
        XCTAssertNotNil(model.plan)
        let task = Task { await model.apply(request: Self.request, acknowledged: true) }
        while !(await pending.hasArrived()) { await Task.yield() }
        task.cancel()
        await pending.finish(Self.success(Self.receipt()))
        let applied = await task.value
        XCTAssertFalse(applied)
        XCTAssertNil(model.plan)
        XCTAssertNil(model.result)
        XCTAssertTrue(model.unconfirmed)
        XCTAssertTrue(model.error?.contains("refresh") == true)
        // A defective implementation must fail assertions, not strand this
        // control in a second intentionally held response.
        if model.plan == nil {
            let retry = await model.apply(request: Self.request, acknowledged: true)
            XCTAssertFalse(retry)
        }
        let recorded = await calls.read()
        XCTAssertEqual(recorded.count, 2)
    }

    nonisolated static let contractDigest = "sha256:d7cab585e30b9e0aad6049c46c820b11449174c3cb3a103ff9eac89af4f11bd8"
    nonisolated static let allowedDigest = "sha256:170213b1ee9d3852eb16cffc07c9ca0d4271e65c7768b73db29cd7e981f2d860"
    nonisolated static let request = CollaborationDestinationRemovalRequest(bindingID: "fixture-destination", contractDigest: contractDigest)
    // Generated by the actual Go removal boundary's TestBindingRemovalDigestVectors,
    // with fixed synthetic configuration and no user-owned store/provider.
    nonisolated static let allowedRaw = #"{"schema_version":1,"request":{"schema_version":1,"binding_id":"fixture-destination","contract_digest":"sha256:d7cab585e30b9e0aad6049c46c820b11449174c3cb3a103ff9eac89af4f11bd8"},"binding":{"id":"fixture-destination","capability":"collaboration","provider":"local_markdown","account":"fixture-account","profile":"fixture-profile","local_project":"fixture-project","remote_container":"/fixture/saved-destination","direction":"push","authority":"local_primary","push_enabled":true,"pull_enabled":false,"mapping_version":"local-markdown/v1","capability_revision":"local-markdown/v1","credential":{"profile":"fixture-profile"},"contract":{"id":"fixture-destination","connection":{"provider":"local_markdown","account":"fixture-account","profile":"fixture-profile"},"local_project_id":"fixture-project","remote_container":"/fixture/saved-destination","direction":"push","authority":"local_primary","mapping":{"version":"local-markdown/v1","kinds":{"comment":{"remote_kind":"markdown_comment","fields":{"attachments":"attachments","body":"body","mentions":"mentions","parent":"parent","reactions":"reactions","resolved":"resolved","visibility":"visibility"}},"note":{"remote_kind":"markdown_note","fields":{"attachments":"attachments","body":"body","mentions":"mentions","title":"title","visibility":"visibility"}}}}},"contract_digest":"sha256:d7cab585e30b9e0aad6049c46c820b11449174c3cb3a103ff9eac89af4f11bd8","created_at":"2026-10-05T12:00:00Z","updated_at":"2026-10-05T12:00:00Z"},"checkpoint":{"binding_id":"capability:collaboration:fixture-destination","rate_limited_until":"0001-01-01T00:00:00Z","updated_at":"2026-10-05T12:00:00Z"},"state_digest":"sha256:4a54a192a3cdf84e2360789e26e7976232b2896556945bc584bfde3c93dc5ad3","allowed":true,"denials":[],"disclosures":["Removes only unused saved collaboration destination configuration and its empty checkpoint.","Preserves native content, destination files, provider objects, credentials and every other saved record; no provider is contacted.","Any operations-file change invalidates this review. Retained use or a touched checkpoint requires a separate recovery workflow.","This local configuration action is not content deletion, outbound approval or account authentication."],"digest":"sha256:170213b1ee9d3852eb16cffc07c9ca0d4271e65c7768b73db29cd7e981f2d860"}"#

    nonisolated static func success(_ output: String) -> CommandemExec.Result { .init(ok: true, output: output, stderr: "", exitCode: 0) }
    nonisolated static func envelope(_ raw: String) -> String {
        "{\"schema_version\":1,\"action\":\"preview\",\"collaboration_sync\":null,\"binding_removal_plan\":" + raw + "}"
    }
    nonisolated static func plan(raw: String = allowedRaw, request: CollaborationDestinationRemovalRequest = request) throws -> CollaborationDestinationRemovalPlan {
        try CollaborationDestinationRemovalPlan(response: envelope(raw), submittedRequest: request)
    }
    nonisolated static func receipt() -> String {
        "{\"schema_version\":1,\"action\":\"apply\",\"binding_removal\":{\"schema_version\":1,\"binding_id\":\"fixture-destination\",\"review_digest\":\"" + allowedDigest + "\",\"removed\":true}}"
    }
    nonisolated static func usedRaw() throws -> String {
        try modified(rehash: false) { object in
            object["allowed"] = false
            object["denials"] = ["binding has retained receipts"]
            object["state_digest"] = "sha256:4d16bcff9648e4aa13e724af178abced22c139a344b424057b3d4b968f35bd91"
            object["digest"] = "sha256:18c1a8dcb59c40e7e42431d02d2b4c1e31f7abc743977cbeb439d4bf7078edc2"
        }
    }
    nonisolated static func missingRaw() throws -> String {
        try modified(rehash: false) { object in
            var request = object["request"] as! [String: Any]
            request["binding_id"] = "missing-fixture"
            object["request"] = request
            object.removeValue(forKey: "binding"); object.removeValue(forKey: "checkpoint")
            object["allowed"] = false
            object["denials"] = ["saved collaboration binding was not found"]
            object["digest"] = "sha256:d467fc605a8f6fc1f8d399aa26cf1fc0fad5d6b12c671e072ac734dcf24ccbb3"
        }
    }
    nonisolated static func modified(rehash: Bool = true, _ change: (inout [String: Any]) throws -> Void) throws -> String {
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(allowedRaw.utf8)) as? [String: Any])
        try change(&object)
        if rehash { object["digest"] = ""; object["digest"] = try digest(object) }
        return String(decoding: try DestinationSetupJSON.canonical(object), as: UTF8.self)
    }
    nonisolated static func digest(_ object: Any) throws -> String {
        "sha256:" + SHA256.hash(data: try DestinationSetupJSON.canonical(object)).map { String(format: "%02x", $0) }.joined()
    }
}

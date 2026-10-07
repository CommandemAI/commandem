import CollaborationSyncContract
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SavedCommentDeliveryModelTests: XCTestCase {
    private typealias Fixture = SavedCommentDeliveryFixtures

    func testCatalogChoicePreviewAndCancelNeverApplyOrReconstructSource() async throws {
        let preview = Fixture.preview()
        let probe = SavedDeliveryProbe(responses: [try catalog(), success(preview)])
        let model = makeModel(probe)
        await model.loadCatalog(privacyMode: "standard")
        XCTAssertEqual(model.choices.count, 1)
        XCTAssertNil(model.selectedChoiceID, "Catalog reads do not implicitly choose a destination.")
        model.select(choiceID: try XCTUnwrap(model.choices.first).id)
        XCTAssertNil(model.plan)
        await review(model)
        let plan = try XCTUnwrap(model.plan)
        XCTAssertTrue(plan.allowed)
        XCTAssertNil(model.result)
        model.cancel()
        XCTAssertNil(model.plan)
        XCTAssertFalse(model.unconfirmed)
        let calls = await probe.calls
        XCTAssertEqual(calls.map(\.arguments), [
            ["sync", "collaboration", "--json"],
            ["sync", "collaboration", "--preview-native-local-markdown-comment-delivery", "-", "--json"],
        ])
        XCTAssertNil(calls[0].input)
        let input = try XCTUnwrap(calls[1].input)
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(input.utf8)) as? [String: Any])
        let selector = try XCTUnwrap(root["native_source"] as? [String: Any])
        XCTAssertEqual(selector["artifact_id"] as? String, Fixture.selection.commentID)
        XCTAssertEqual(selector["expected_revision"] as? String, Fixture.selection.revision)
        XCTAssertEqual(root["binding_id"] as? String, Fixture.choice.bindingID)
        XCTAssertEqual(root["contract_digest"] as? String, Fixture.choice.contractDigest)
        XCTAssertNil(root["source"], "The native selector must not be replaced with a reconstructed Source.")
    }

    func testIncognitoUnsupportedAndDisconnectedRefuseBeforeAnyCLI() async throws {
        for (path, mode) in [("/fixture/commandem", "incognito"), ("", "standard"),
                             ("/fixture/commandem", "unknown")] {
            let probe = SavedDeliveryProbe(responses: [])
            let model = makeModel(probe, path: path)
            await model.loadCatalog(privacyMode: mode)
            await model.preview(privacyMode: mode, acknowledged: true, privateSyncEnabled: false)
            let applied = await model.apply(privacyMode: mode, acknowledged: true, privateSyncEnabled: false)
            XCTAssertFalse(applied)
            XCTAssertNotNil(model.error)
            XCTAssertFalse(model.working)
            let calls = await probe.calls
            XCTAssertTrue(calls.isEmpty)
        }
    }

    func testCatalogFailureAndMalformedCatalogUseFixedMessages() async throws {
        for response in [failure(), success("PRIVATE_RESPONSE_CANARY"),
                         success(#"{"schema_version":2,"action":"contract"}"#)] {
            let probe = SavedDeliveryProbe(responses: [response])
            let model = makeModel(probe)
            await model.loadCatalog(privacyMode: "standard")
            XCTAssertTrue(model.choices.isEmpty)
            XCTAssertFalse(model.working)
            XCTAssertNotNil(model.error)
            XCTAssertFalse(model.error?.contains("PRIVATE_") ?? true)
        }
    }

    func testDeniedAndMalformedPreviewsNeverEnableApply() async throws {
        for response in [success(Fixture.preview(allowed: false)), success("{}"), failure()] {
            let probe = SavedDeliveryProbe(responses: [try catalog(), response])
            let model = makeModel(probe)
            try await loadAndSelect(model)
            await review(model)
            let applied = await approve(model)
            XCTAssertFalse(applied)
            XCTAssertNil(model.result)
            XCTAssertFalse(model.unconfirmed)
            let calls = await probe.calls
            XCTAssertEqual(calls.count, 2)
            XCTAssertFalse(calls.contains { $0.arguments.contains("--apply-saved-local-markdown-comment-delivery") })
        }
    }

    func testOnlyExplicitApprovalSendsExactRawPlanAndOuterDigest() async throws {
        let response = Fixture.preview()
        let fixturePlan = try SavedCommentDeliveryPlan(response: response, expected: Fixture.request)
        let probe = SavedDeliveryProbe(responses: [try catalog(), success(response),
            success(Fixture.receipt(plan: fixturePlan))])
        let model = makeModel(probe)
        try await loadAndSelect(model)
        await review(model)
        let reviewed = try XCTUnwrap(model.plan)
        let beforeApproval = await probe.calls
        XCTAssertEqual(beforeApproval.count, 2)
        XCTAssertNil(model.result)
        XCTAssertNotEqual(reviewed.approvalDigest, reviewed.reviewDigest)
        XCTAssertNotEqual(reviewed.approvalDigest, reviewed.previewDigest)
        let applied = await approve(model)
        XCTAssertTrue(applied)
        XCTAssertNotNil(model.result)
        XCTAssertFalse(model.unconfirmed)
        XCTAssertNil(model.error)
        let calls = await probe.calls
        XCTAssertEqual(calls[2].arguments, ["sync", "collaboration",
            "--apply-saved-local-markdown-comment-delivery", "-", "--approve-digest",
            reviewed.approvalDigest, "--json"])
        XCTAssertEqual(Array(try XCTUnwrap(calls[2].input).utf8), Array(reviewed.rawPlan.utf8))
        let repeated = await approve(model)
        XCTAssertFalse(repeated)
        let afterRepeat = await probe.calls
        XCTAssertEqual(afterRepeat.count, 3)
    }

    func testChangedFlagsOrSourceRequireNewReviewAndDoNotApply() async throws {
        for change in 0..<4 {
            let probe = SavedDeliveryProbe(responses: [try catalog(), success(Fixture.preview())])
            let model = makeModel(probe)
            try await loadAndSelect(model)
            await review(model)
            let applied: Bool
            switch change {
            case 0:
                applied = await model.apply(privacyMode: "strict", acknowledged: true, privateSyncEnabled: false)
            case 1:
                applied = await model.apply(privacyMode: "standard", acknowledged: false, privateSyncEnabled: false)
            case 2:
                applied = await model.apply(privacyMode: "standard", acknowledged: true, privateSyncEnabled: true)
            default:
                model.update(selection: SavedCommentDeliverySelection(target: Fixture.selection.target,
                    commentID: Fixture.selection.commentID, revision: "later-revision"))
                applied = await approve(model)
            }
            XCTAssertFalse(applied)
            XCTAssertNil(model.plan)
            let restoredFlags = await approve(model)
            XCTAssertFalse(restoredFlags, "Returning settings to A cannot revive a retired review.")
            let calls = await probe.calls
            XCTAssertEqual(calls.count, 2)
        }
    }

    func testUnconfirmedApplyRetainsExactOperationAndRetriesIdempotently() async throws {
        let response = Fixture.preview()
        let fixturePlan = try SavedCommentDeliveryPlan(response: response, expected: Fixture.request)
        for rejectedReply in [failure(), success("{}"), success("not JSON"),
                              success(Fixture.receipt(plan: fixturePlan).replacingOccurrences(
                                of: fixturePlan.approvalDigest, with: String(repeating: "0", count: 64)))] {
            let probe = SavedDeliveryProbe(responses: [try catalog(), success(response), rejectedReply,
                success(Fixture.receipt(plan: fixturePlan))])
            let model = makeModel(probe)
            try await loadAndSelect(model)
            await review(model)
            let reviewed = try XCTUnwrap(model.plan)
            let first = await approve(model)
            XCTAssertFalse(first)
            XCTAssertNil(model.result)
            XCTAssertTrue(model.unconfirmed)
            XCTAssertTrue(model.reviewActive, "An unchanged failed operation can be explicitly retried.")
            XCTAssertEqual(model.plan?.rawPlan, reviewed.rawPlan)
            XCTAssertTrue(model.error?.contains("may already be durable") ?? false)
            XCTAssertFalse(model.error?.contains("PRIVATE_") ?? true)
            model.select(choiceID: nil)
            XCTAssertNotNil(model.selectedChoiceID)
            model.update(selection: SavedCommentDeliverySelection(target: Fixture.selection.target,
                commentID: "other-comment", revision: "other-revision"))
            XCTAssertEqual(model.selection, Fixture.selection)
            await review(model)
            await model.loadCatalog(privacyMode: "standard")
            let second = await approve(model)
            XCTAssertTrue(second)
            XCTAssertFalse(model.unconfirmed)
            let calls = await probe.calls
            XCTAssertEqual(calls.count, 4)
            XCTAssertEqual(calls[2].arguments, calls[3].arguments)
            XCTAssertEqual(calls[2].input, calls[3].input)
        }
    }

    func testDuplicateCatalogIdentityCannotBeSelected() async throws {
        let probe = SavedDeliveryProbe(responses: [try catalog(duplicate: true)])
        let model = makeModel(probe)
        await model.loadCatalog(privacyMode: "standard")
        XCTAssertTrue(model.choices.isEmpty)
        model.select(choiceID: UUID())
        await review(model)
        let applied = await approve(model)
        XCTAssertFalse(applied)
        let calls = await probe.calls
        XCTAssertEqual(calls.count, 1)
    }

    func testSelectionABAAndLatePreviewCannotPublishOrEndNewPreview() async throws {
        let probe = SavedDeliveryProbe(responses: [try catalog(secondChoice: true),
            success(Fixture.preview()), success(Fixture.preview())], heldCalls: [1, 2])
        let model = makeModel(probe)
        try await loadAndSelect(model)
        let firstChoice = try XCTUnwrap(model.selectedChoiceID)
        let secondChoice = try XCTUnwrap(model.choices.first { $0.id != firstChoice }).id
        let oldPreview = Task { await review(model) }
        await probe.waitForCallCount(2)
        model.select(choiceID: secondChoice)
        model.select(choiceID: firstChoice)
        let newPreview = Task { await review(model) }
        await probe.waitForCallCount(3)
        await probe.release(call: 1)
        await oldPreview.value
        XCTAssertNil(model.plan)
        XCTAssertTrue(model.working, "An obsolete reply cannot finish the new operation.")
        XCTAssertEqual(model.phase, .preview)
        await probe.release(call: 2)
        await newPreview.value
        XCTAssertNotNil(model.plan)
        XCTAssertFalse(model.working)
        let calls = await probe.calls
        XCTAssertEqual(calls.count, 3)
    }

    func testLateCatalogAfterCancelIsDiscarded() async throws {
        let probe = SavedDeliveryProbe(responses: [try catalog()], heldCalls: [0])
        let model = makeModel(probe)
        let loading = Task { await model.loadCatalog(privacyMode: "standard") }
        await probe.waitForCallCount(1)
        model.cancel()
        await probe.release(call: 0)
        await loading.value
        XCTAssertTrue(model.choices.isEmpty)
        XCTAssertNil(model.plan)
        XCTAssertFalse(model.working)
        XCTAssertFalse(model.unconfirmed)
    }

    func testApplyBusyCancelAndLateReceiptKeepDurableUncertainty() async throws {
        let preview = Fixture.preview()
        let fixturePlan = try SavedCommentDeliveryPlan(response: preview, expected: Fixture.request)
        let probe = SavedDeliveryProbe(responses: [try catalog(), success(preview),
            success(Fixture.receipt(plan: fixturePlan))], heldCalls: [2])
        let model = makeModel(probe)
        try await loadAndSelect(model)
        await review(model)
        let reviewed = try XCTUnwrap(model.plan)
        let applying = Task { await approve(model) }
        await probe.waitForCallCount(3)
        XCTAssertEqual(model.phase, .apply)
        XCTAssertTrue(model.working)
        model.select(choiceID: nil)
        XCTAssertNotNil(model.selectedChoiceID)
        let duplicateApproval = await approve(model)
        XCTAssertFalse(duplicateApproval)
        model.cancel()
        XCTAssertTrue(model.working, "Closing cannot claim a durable request was undone.")
        XCTAssertTrue(model.unconfirmed)
        XCTAssertEqual(model.plan?.rawPlan, reviewed.rawPlan)
        XCTAssertFalse(model.reviewActive, "Retained uncertain evidence is not an active approval.")
        await probe.release(call: 2)
        let completion = await applying.value
        XCTAssertFalse(completion)
        XCTAssertNil(model.result)
        XCTAssertTrue(model.unconfirmed)
        XCTAssertFalse(model.working)
        XCTAssertTrue(model.error?.contains("Closing does not undo") ?? false)
        let retryAfterCancellation = await approve(model)
        XCTAssertFalse(retryAfterCancellation, "Cancellation retires the approval generation.")
        let calls = await probe.calls
        XCTAssertEqual(calls.count, 3)
    }

    func testCancelledApplyTaskRetiresApprovalWithoutClaimingRollback() async throws {
        let preview = Fixture.preview()
        let fixturePlan = try SavedCommentDeliveryPlan(response: preview, expected: Fixture.request)
        let probe = SavedDeliveryProbe(responses: [try catalog(), success(preview),
            success(Fixture.receipt(plan: fixturePlan))], heldCalls: [2])
        let model = makeModel(probe)
        try await loadAndSelect(model)
        await review(model)
        let applying = Task { await approve(model) }
        await probe.waitForCallCount(3)
        applying.cancel()
        await probe.release(call: 2)
        let completion = await applying.value
        XCTAssertFalse(completion)
        XCTAssertTrue(model.unconfirmed)
        XCTAssertNotNil(model.plan)
        XCTAssertFalse(model.reviewActive)
        XCTAssertNil(model.result)
        let retry = await approve(model)
        XCTAssertFalse(retry)
        let calls = await probe.calls
        XCTAssertEqual(calls.count, 3)
    }

    private func makeModel(_ probe: SavedDeliveryProbe, path: String = "/fixture/commandem") -> SavedCommentDeliveryModel {
        SavedCommentDeliveryModel(selection: Fixture.selection, commandemPath: path,
            runner: { arguments, input in await probe.run(arguments, input) })
    }

    private func loadAndSelect(_ model: SavedCommentDeliveryModel) async throws {
        await model.loadCatalog(privacyMode: "standard")
        let choice = try XCTUnwrap(model.choices.first { $0.bindingID == Fixture.choice.bindingID })
        model.select(choiceID: choice.id)
    }

    private func review(_ model: SavedCommentDeliveryModel) async {
        await model.preview(privacyMode: "standard", acknowledged: true, privateSyncEnabled: false)
    }

    private func approve(_ model: SavedCommentDeliveryModel) async -> Bool {
        await model.apply(privacyMode: "standard", acknowledged: true, privateSyncEnabled: false)
    }

    private func catalog(duplicate: Bool = false, secondChoice: Bool = false) throws -> CommandemExec.Result {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        var envelope = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf:
            root.appendingPathComponent("testdata/collaboration-sync-surface-v1.json"))) as? [String: Any])
        var snapshot = try XCTUnwrap(envelope["collaboration_sync"] as? [String: Any])
        let choice = Fixture.choice
        let record: [String: Any] = ["binding": ["id": choice.bindingID,
            "connection": ["provider": choice.provider, "account": choice.account, "profile": choice.profile],
            "local_project_id": choice.project, "remote_container": choice.directory,
            "direction": "push", "authority": "local_primary"],
            "contract_digest": choice.contractDigest, "credential_configured": false]
        var records = [record]
        if duplicate { records.append(record) }
        if secondChoice {
            var other = record
            var binding = try XCTUnwrap(other["binding"] as? [String: Any])
            binding["id"] = "second-saved-destination"
            other["binding"] = binding
            records.append(other)
        }
        snapshot["bindings"] = records
        envelope["collaboration_sync"] = snapshot
        return success(String(decoding: try JSONSerialization.data(withJSONObject: envelope), as: UTF8.self))
    }

    private func success(_ output: String) -> CommandemExec.Result {
        .init(ok: true, output: output, stderr: "", exitCode: 0)
    }

    private func failure() -> CommandemExec.Result {
        .init(ok: false, output: "PRIVATE_OUTPUT_CANARY", stderr: "PRIVATE_STDERR_CANARY", exitCode: 1)
    }
}

/// Calls are released by continuations, so stale-reply and busy controls do not
/// guess subprocess timing or use sleeps. These fakes never persist or execute.
private actor SavedDeliveryProbe {
    struct Call {
        let arguments: [String]
        let input: String?
    }

    private(set) var calls: [Call] = []
    private let responses: [CommandemExec.Result]
    private let heldCalls: Set<Int>
    private var held: [Int: (CheckedContinuation<CommandemExec.Result, Never>, CommandemExec.Result)] = [:]
    private var waiters: [(Int, CheckedContinuation<Void, Never>)] = []

    init(responses: [CommandemExec.Result], heldCalls: Set<Int> = []) {
        self.responses = responses
        self.heldCalls = heldCalls
    }

    func run(_ arguments: [String], _ input: String?) async -> CommandemExec.Result {
        let index = calls.count
        calls.append(Call(arguments: arguments, input: input))
        let response = index < responses.count ? responses[index]
            : CommandemExec.Result(ok: false, output: "", stderr: "unexpected fixture call", exitCode: 1)
        if heldCalls.contains(index) {
            return await withCheckedContinuation { continuation in
                held[index] = (continuation, response)
                announceCalls()
            }
        }
        announceCalls()
        return response
    }

    func waitForCallCount(_ count: Int) async {
        guard calls.count < count else { return }
        await withCheckedContinuation { waiters.append((count, $0)) }
    }

    func release(call: Int) {
        guard let (continuation, response) = held.removeValue(forKey: call) else { return }
        continuation.resume(returning: response)
    }

    private func announceCalls() {
        let ready = waiters.filter { $0.0 <= calls.count }
        waiters.removeAll { $0.0 <= calls.count }
        for (_, continuation) in ready { continuation.resume() }
    }
}

import XCTest
@testable import CommandemMenuBar

private actor NoteResolutionCalls {
    var calls: [([String], String)] = []
    func add(_ args: [String], _ input: String) { calls.append((args, input)) }
    func read() -> [([String], String)] { calls }
}

@MainActor
final class CollaborationNoteResolutionTests: XCTestCase {
    func testPreviewNeverAppliesAndExactReviewIsForwardedVerbatim() async throws {
        let calls = NoteResolutionCalls()
        let preview = Self.preview()
        let model = CollaborationNoteResolutionModel(commandemPath: "/fixture", runner: { args, input in
            await calls.add(args, input)
            return .init(ok: true, output: args.contains("--preview-note-resolution") ? preview : Self.receipt(), stderr: "", exitCode: 0)
        })
        await model.preview(conflictID: "conflict-1", choice: "use_remote")
        let reviewed = try XCTUnwrap(model.plan)
        let first = await calls.read()
        XCTAssertEqual(first.count, 1)
        XCTAssertEqual(first[0].0, ["sync", "collaboration", "--preview-note-resolution", "-", "--json"])
        XCTAssertFalse(first[0].0.contains("--approve-digest"))
        let confirmed = await model.apply()
        XCTAssertTrue(confirmed)
        let all = await calls.read()
        XCTAssertEqual(all.count, 2)
        XCTAssertEqual(all[1].1, reviewed.rawJSON)
        XCTAssertEqual(all[1].0, ["sync", "collaboration", "--apply-note-resolution", "-", "--approve-digest", reviewed.id, "--json"])
        XCTAssertNil(model.plan)
    }

    func testDifferentConflictOrChoiceCannotBecomeTheReviewedPlan() async {
        for preview in [Self.preview(choice: "keep_local"), Self.preview(conflict: "different")] {
            let model = CollaborationNoteResolutionModel(commandemPath: "/fixture", runner: { _, _ in
                .init(ok: true, output: preview, stderr: "", exitCode: 0)
            })
            await model.preview(conflictID: "conflict-1", choice: "use_remote")
            XCTAssertNil(model.plan)
            XCTAssertNotNil(model.error)
        }
    }

    func testMismatchedSuccessReceiptRetainsReviewAndDoesNotClaimDelivery() async {
        let preview = Self.preview()
        let model = CollaborationNoteResolutionModel(commandemPath: "/fixture", runner: { args, _ in
            .init(ok: true, output: args.contains("--preview-note-resolution") ? preview : "{\"schema_version\":1,\"action\":\"apply\",\"note_resolution\":{}}", stderr: "", exitCode: 0)
        })
        await model.preview(conflictID: "conflict-1", choice: "use_remote")
        let confirmed = await model.apply()
        XCTAssertFalse(confirmed)
        XCTAssertNotNil(model.plan)
        XCTAssertTrue(model.error?.contains("not confirmed") == true)
        XCTAssertFalse(model.working)
    }

    func testFutureOrOversizedPreviewFailsClosed() {
        XCTAssertThrowsError(try CollaborationNoteResolutionPlan(response: Self.preview().replacingOccurrences(of: "\"schema_version\":1", with: "\"schema_version\":2")))
        XCTAssertThrowsError(try CollaborationNoteResolutionPlan(response: Self.preview().replacingOccurrences(of: "Remote text", with: String(repeating: "x", count: 64001))))
        XCTAssertThrowsError(try CollaborationNoteResolutionPlan(response: Self.preview().replacingOccurrences(of: String(repeating: "0", count: 64), with: String(repeating: "z", count: 64))))
    }

    func testCompleteProofHealthyKeepLocalReceiptConfirmsExactDelivery() async throws {
        let calls = NoteResolutionCalls()
        let preview = Self.preview(choice: "keep_local")
        let receipt = Self.receipt(choice: "keep_local", revision: "local-2")
        let model = CollaborationNoteResolutionModel(commandemPath: "/fixture", runner: { args, input in
            await calls.add(args, input)
            return .init(ok: true, output: args.contains("--preview-note-resolution") ? preview : receipt, stderr: "", exitCode: 0)
        })
        await model.preview(conflictID: "conflict-1", choice: "keep_local")
        let reviewed = try XCTUnwrap(model.plan)
        let first = await calls.read()
        assertPreviewDelivery(first, choice: "keep_local")
        let confirmed = await model.apply()
        XCTAssertTrue(confirmed, "healthy-local-receipt")
        let all = await calls.read()
        XCTAssertEqual(all.count, 2, "healthy-local-call-count")
        guard all.count == 2 else { return }
        XCTAssertEqual(all[1].0, ["sync", "collaboration", "--apply-note-resolution", "-", "--approve-digest", reviewed.id, "--json"], "healthy-local-apply-argv")
        XCTAssertEqual(all[1].1, reviewed.rawJSON, "healthy-local-apply-stdin")
        XCTAssertNil(model.plan)
        XCTAssertNil(model.error)
        XCTAssertFalse(model.working)
    }

    func testKeepLocalReceiptMustConfirmReviewedLocalRevision() async throws {
        try await assertReceiptRefused(Self.receipt(choice: "keep_local", revision: "different-local-revision"), label: "wrong-local-revision")
    }

    func testPreviewAdmissionRequiresIntegerVersions() async {
        let preview = Self.preview(choice: "keep_local")
        let controls = [
            ("boolean-envelope-schema", Self.replacingFirst(preview, "\"schema_version\":1", with: "\"schema_version\":true")),
            ("boolean-plan-schema", preview.replacingOccurrences(of: "\"note_resolution_plan\":{\n  \"schema_version\":1", with: "\"note_resolution_plan\":{\n  \"schema_version\":true")),
            ("boolean-request-schema", preview.replacingOccurrences(of: "\"request\":{\"schema_version\":1", with: "\"request\":{\"schema_version\":true")),
            ("future-request-schema", preview.replacingOccurrences(of: "\"request\":{\"schema_version\":1", with: "\"request\":{\"schema_version\":2")),
            ("missing-request-schema", preview.replacingOccurrences(of: "\"request\":{\"schema_version\":1,", with: "\"request\":{"))
        ]
        for (label, response) in controls {
            XCTAssertNotEqual(response, preview, "version-control-delivered-\(label)")
            await assertPreviewRefused(response, label: label)
        }
    }

    func testPreviewAdmissionRequiresCapturedProofIdentity() async {
        let preview = Self.preview(choice: "keep_local")
        let evidence = String(repeating: "1", count: 64)
        let controls = [
            ("missing-binding", preview.replacingOccurrences(of: "\"binding_id\":\"binding-1\",", with: "")),
            ("empty-binding", preview.replacingOccurrences(of: "\"binding_id\":\"binding-1\"", with: "\"binding_id\":\"\"")),
            ("wrong-binding-type", preview.replacingOccurrences(of: "\"binding_id\":\"binding-1\"", with: "\"binding_id\":true")),
            ("missing-evidence-digest", preview.replacingOccurrences(of: "\"evidence_digest\":\"\(evidence)\",", with: "")),
            ("empty-evidence-digest", preview.replacingOccurrences(of: evidence, with: "")),
            ("malformed-evidence-digest", preview.replacingOccurrences(of: evidence, with: String(repeating: "z", count: 64)))
        ]
        for (label, response) in controls {
            XCTAssertNotEqual(response, preview, "proof-control-delivered-\(label)")
            await assertPreviewRefused(response, label: label)
        }
    }

    func testPreviewAdmissionRejectsDuplicateMembers() async {
        let preview = Self.preview(choice: "keep_local")
        let controls = [
            ("duplicate-envelope-schema", Self.replacingFirst(preview, "\"schema_version\":1", with: "\"schema_version\":1,\"schema_version\":1")),
            ("duplicate-plan-binding", preview.replacingOccurrences(of: "\"binding_id\":\"binding-1\"", with: "\"binding_id\":\"binding-1\",\"binding_id\":\"binding-1\"")),
            ("duplicate-request-conflict", preview.replacingOccurrences(of: "\"conflict_id\":\"conflict-1\"", with: "\"conflict_id\":\"conflict-1\",\"conflict_id\":\"conflict-1\""))
        ]
        for (label, response) in controls {
            XCTAssertNotEqual(response, preview, "duplicate-control-delivered-\(label)")
            await assertPreviewRefused(response, label: label)
        }
    }

    func testOriginalReviewPayloadBytesAreForwardedToApply() async throws {
        let calls = NoteResolutionCalls()
        let payload = Self.payload(choice: "keep_local", conflict: "conflict-1")
        let preview = Self.preview(choice: "keep_local")
        let receipt = Self.receipt(choice: "keep_local", revision: "local-2")
        let model = CollaborationNoteResolutionModel(commandemPath: "/fixture", runner: { args, input in
            await calls.add(args, input)
            return .init(ok: true, output: args.contains("--preview-note-resolution") ? preview : receipt, stderr: "", exitCode: 0)
        })
        await model.preview(conflictID: "conflict-1", choice: "keep_local")
        let reviewed = try XCTUnwrap(model.plan)
        XCTAssertTrue(reviewed.rawJSON.utf8.elementsEqual(payload.utf8), "original-review-payload-bytes")
        let confirmed = await model.apply()
        XCTAssertTrue(confirmed, "original-review-healthy-receipt")
        let all = await calls.read()
        XCTAssertEqual(all.count, 2, "original-review-call-count")
        guard all.count == 2 else { return }
        XCTAssertTrue(all[1].1.utf8.elementsEqual(payload.utf8), "original-review-actual-apply-stdin")
    }

    func testReceiptAdmissionRejectsBooleanSchemaAndDuplicateMembers() async throws {
        let receipt = Self.receipt(choice: "keep_local", revision: "local-2")
        let controls = [
            ("boolean-receipt-envelope-schema", Self.replacingFirst(receipt, "\"schema_version\":1", with: "\"schema_version\":true")),
            ("duplicate-receipt-revision", receipt.replacingOccurrences(of: "\"result_revision\":\"local-2\"", with: "\"result_revision\":\"local-2\",\"result_revision\":\"local-2\""))
        ]
        for (label, response) in controls {
            XCTAssertNotEqual(response, receipt, "receipt-control-delivered-\(label)")
            try await assertReceiptRefused(response, label: label)
        }
    }

    func testRunnerFailuresRemainContentFree() async throws {
        let canary = "NOTE-RESOLUTION-SYNTHETIC-CONTENT"
        let failedPreview = CollaborationNoteResolutionModel(commandemPath: "/fixture", runner: { _, _ in
            .init(ok: false, output: canary, stderr: canary, exitCode: 1)
        })
        await failedPreview.preview(conflictID: "conflict-1", choice: "keep_local")
        XCTAssertNil(failedPreview.plan)
        XCTAssertNotNil(failedPreview.error)
        XCTAssertFalse(failedPreview.error?.contains(canary) == true, "preview-error-content-free")
        let preview = Self.preview(choice: "keep_local")
        let failedApply = CollaborationNoteResolutionModel(commandemPath: "/fixture", runner: { args, _ in
            .init(ok: args.contains("--preview-note-resolution"), output: args.contains("--preview-note-resolution") ? preview : canary, stderr: canary, exitCode: args.contains("--preview-note-resolution") ? 0 : 1)
        })
        await failedApply.preview(conflictID: "conflict-1", choice: "keep_local")
        _ = try XCTUnwrap(failedApply.plan)
        let confirmed = await failedApply.apply()
        XCTAssertFalse(confirmed)
        XCTAssertNotNil(failedApply.plan)
        XCTAssertFalse(failedApply.error?.contains(canary) == true, "apply-error-content-free")
        XCTAssertFalse(failedApply.working)
    }

    func testExistingNoteConflictSnapshotFixtureRemainsAdmitted() throws {
        let package = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: package.appendingPathComponent("Sources/CommandemMenuBar/Snapshot.swift"), encoding: .utf8)
        let marker = "if let plan = try? CollaborationNoteResolutionPlan(response: #\""
        let start = try XCTUnwrap(source.range(of: marker), "existing-note-snapshot-literal")
        let end = try XCTUnwrap(source.range(of: "\"#)", range: start.upperBound..<source.endIndex), "existing-note-snapshot-literal-end")
        let response = String(source[start.upperBound..<end.lowerBound])
        let plan = try CollaborationNoteResolutionPlan(response: response)
        XCTAssertEqual(plan.choice, "use_remote", "existing-note-snapshot-choice")
        XCTAssertEqual(plan.documentID, "note:release-checklist", "existing-note-snapshot-document")
        XCTAssertEqual(plan.localRevision, "local:2", "existing-note-snapshot-local")
        XCTAssertEqual(plan.remoteRevision, "remote:2", "existing-note-snapshot-remote")
    }

    private func assertPreviewRefused(_ response: String, label: String) async {
        let calls = NoteResolutionCalls()
        let model = CollaborationNoteResolutionModel(commandemPath: "/fixture", runner: { args, input in
            await calls.add(args, input)
            return .init(ok: true, output: response, stderr: "NOTE-RESOLUTION-SYNTHETIC-CONTENT", exitCode: 0)
        })
        await model.preview(conflictID: "conflict-1", choice: "keep_local")
        let first = await calls.read()
        assertPreviewDelivery(first, choice: "keep_local")
        XCTAssertNil(model.plan, "preview-refusal-\(label)")
        XCTAssertNotNil(model.error, "preview-refusal-error-\(label)")
        XCTAssertFalse(model.error?.contains("NOTE-RESOLUTION-SYNTHETIC-CONTENT") == true, "preview-error-content-free-\(label)")
        let confirmed = await model.apply()
        XCTAssertFalse(confirmed, "preview-no-confirmation-\(label)")
        let all = await calls.read()
        XCTAssertEqual(all.count, 1, "preview-no-apply-\(label)")
        XCTAssertFalse(model.working, "preview-working-closed-\(label)")
    }

    private func assertReceiptRefused(_ receipt: String, label: String) async throws {
        let calls = NoteResolutionCalls()
        let preview = Self.preview(choice: "keep_local")
        let model = CollaborationNoteResolutionModel(commandemPath: "/fixture", runner: { args, input in
            await calls.add(args, input)
            return .init(ok: true, output: args.contains("--preview-note-resolution") ? preview : receipt, stderr: "NOTE-RESOLUTION-SYNTHETIC-CONTENT", exitCode: 0)
        })
        await model.preview(conflictID: "conflict-1", choice: "keep_local")
        let reviewed = try XCTUnwrap(model.plan)
        let confirmed = await model.apply()
        XCTAssertFalse(confirmed, "receipt-refusal-\(label)")
        XCTAssertEqual(model.plan?.id, reviewed.id, "receipt-review-retained-\(label)")
        XCTAssertTrue(model.error?.contains("not confirmed") == true, "receipt-fixed-refusal-\(label)")
        XCTAssertFalse(model.error?.contains("NOTE-RESOLUTION-SYNTHETIC-CONTENT") == true, "receipt-error-content-free-\(label)")
        XCTAssertFalse(model.working, "receipt-working-closed-\(label)")
        let all = await calls.read()
        XCTAssertEqual(all.count, 2, "receipt-call-count-\(label)")
        guard all.count == 2 else { return }
        assertPreviewDelivery(Array(all.prefix(1)), choice: "keep_local")
        XCTAssertEqual(all[1].0, ["sync", "collaboration", "--apply-note-resolution", "-", "--approve-digest", reviewed.id, "--json"], "receipt-apply-argv-\(label)")
        XCTAssertEqual(all[1].1, reviewed.rawJSON, "receipt-apply-stdin-\(label)")
    }

    private func assertPreviewDelivery(_ calls: [([String], String)], choice: String) {
        XCTAssertEqual(calls.count, 1, "preview-call-count")
        guard calls.count == 1 else { return }
        XCTAssertEqual(calls[0].0, ["sync", "collaboration", "--preview-note-resolution", "-", "--json"], "preview-argv")
        XCTAssertEqual(calls[0].1, "{\"choice\":\"\(choice)\",\"conflict_id\":\"conflict-1\",\"schema_version\":1}", "preview-stdin")
    }

    nonisolated static func replacingFirst(_ input: String, _ target: String, with replacement: String) -> String {
        guard let range = input.range(of: target) else { return input }
        var output = input
        output.replaceSubrange(range, with: replacement)
        return output
    }

    nonisolated static func preview(choice: String = "use_remote", conflict: String = "conflict-1") -> String {
        "{\"schema_version\":1,\"action\":\"preview\",\"note_resolution_plan\":\(payload(choice: choice, conflict: conflict))}"
    }

    nonisolated static func payload(choice: String, conflict: String) -> String {
        """
        {
          "schema_version":1,
          "request":{"schema_version":1,"conflict_id":"\(conflict)","choice":"\(choice)"},
          "binding_id":"binding-1",
          "document_id":"note-1",
          "local_revision":"local-2",
          "remote_revision":"remote-2",
          "evidence_digest":"\(String(repeating: "1", count: 64))",
          "local_text":"Local text",
          "remote_text":"Remote text",
          "display_truncated":false,
          "effect":"Local only. Both branches preserved. No provider write.",
          "digest":"\(String(repeating: "0", count: 64))"
        }
        """
    }

    nonisolated static func receipt(choice: String = "use_remote", revision: String = "result-1") -> String {
        """
        {"schema_version":1,"action":"apply","note_resolution":{"review_digest":"\(String(repeating: "0", count: 64))","choice":"\(choice)","result_revision":"\(revision)","resolved_at":"2026-10-03T12:00:00Z"}}
        """
    }
}

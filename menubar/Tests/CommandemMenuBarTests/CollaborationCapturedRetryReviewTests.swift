import AppKit
import CollaborationSyncContract
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class CollaborationCapturedRetryReviewTests: XCTestCase {
    func testExactSelectionBracketsProofThenApprovesOriginalBytesAndRefreshesOnce() async throws {
        let selected = try Self.selection()
        let probe = CapturedRetryProbe(outputs: [try Self.plan(), try Self.proof(), try Self.plan(), CollaborationDeliveryRetryTests.receipt()])
        let delivery = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { await probe.read($0, $1) })
        let preview = CollaborationRecoveryRetryPreviewModel(commandemPath: "/fixture")
        XCTAssertTrue(preview.capture(try Self.inbox()))
        let capturedGeneration = preview.generation
        await delivery.preview(selection: selected)
        let review = try XCTUnwrap(delivery.presentation)
        let reads = await probe.calls
        XCTAssertEqual(reads.count, 3)
        XCTAssertEqual(reads.map(\.args), [Self.planArguments, CollaborationRecoveryRetryPreviewModel.arguments, Self.planArguments])
        let singleton = try CollaborationRecoveryRetryPreviewRequest(selection: selected)
        XCTAssertEqual(reads[1].input, try singleton.encoded())
        XCTAssertEqual(singleton.selections, [selected])
        XCTAssertEqual(reads[0].input, reads[2].input)
        XCTAssertTrue(reads.allSatisfy { !$0.args.contains("--apply-delivery-retry") && !$0.args.contains("--approve-digest") })
        var refreshes = 0
        let accepted = await delivery.apply(review, capturedPreview: preview, captureGeneration: capturedGeneration) { refreshes += 1 }
        XCTAssertTrue(accepted)
        XCTAssertNil(delivery.plan); XCTAssertNil(preview.request)
        let duplicate = await delivery.apply(review, capturedPreview: preview, captureGeneration: capturedGeneration) { refreshes += 1 }
        XCTAssertFalse(duplicate); XCTAssertEqual(refreshes, 1)
        let all = await probe.calls
        XCTAssertEqual(all.count, 4)
        XCTAssertEqual(all[3].input, review.plan.rawJSON)
        XCTAssertEqual(all[3].args, ["sync", "collaboration", "--apply-delivery-retry", "-", "--approve-digest", review.plan.id, "--json"])
    }

    func testWrongOriginalIdentityRevisionProofOrMissingFullEvidenceCannotOpenReview() async throws {
        for mode in ["operation", "binding", "revision", "preview", "review", "missing-evidence", "bad-evidence", "state"] {
            let first = try Self.plan { plan in
                switch mode {
                case "operation": plan["request"] = ["schema_version": 1, "operation_id": "other"]
                case "binding": plan["binding_id"] = "other"
                case "revision": plan["source_revision"] = "other"
                case "preview": plan["preview_digest"] = Self.digest("4", prefixed: true)
                case "review": plan["review_digest"] = Self.digest("4", prefixed: true)
                case "missing-evidence": plan.removeValue(forKey: "evidence_digest")
                case "bad-evidence": plan["evidence_digest"] = "private-invalid-canary"
                default: plan["state"] = "queued"
                }
            }
            let probe = CapturedRetryProbe(outputs: [first])
            let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { await probe.read($0, $1) })
            await model.preview(selection: try Self.selection())
            XCTAssertNil(model.presentation, mode)
            XCTAssertEqual(model.error, CollaborationDeliveryRetryModel.capturedReviewFailure, mode)
            let applied = await model.apply(); XCTAssertFalse(applied, mode)
            let calls = await probe.calls; XCTAssertEqual(calls.count, 1, mode)
        }
    }

    func testSingletonRejectsAllSixProofSubstitutionsStalePayloadAndDeadlineOrAttemptsDrift() async throws {
        let modes = ["operation_id", "binding_id", "local_revision", "preview_digest", "review_digest", "payload_digest",
                     "stale-payload", "unavailable", "attempts", "deadline"]
        for mode in modes {
            let proof = try Self.proof { entry in
                switch mode {
                case "stale-payload", "unavailable":
                    entry["disposition"] = mode == "stale-payload" ? "stale_evidence" : "review_unavailable"
                    entry["mechanism"] = mode == "stale-payload" ? "selected_proof_disagrees_with_retained_operation" : "existing_delivery_review_engine_refused"
                    entry["deadline"] = "unknown"; entry.removeValue(forKey: "not_before")
                case "attempts": entry["attempts"] = 2
                case "deadline": entry["not_before"] = "2026-10-03T12:06:00Z"
                default:
                    var selected = entry["selection"] as! [String: Any]
                    selected[mode] = mode.hasSuffix("digest") ? Self.digest("4", prefixed: true) : "other"
                    entry["selection"] = selected
                }
            }
            let probe = CapturedRetryProbe(outputs: [try Self.plan(), proof])
            let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { await probe.read($0, $1) })
            await model.preview(selection: try Self.selection())
            XCTAssertNil(model.plan, mode)
            XCTAssertEqual(model.error, CollaborationDeliveryRetryModel.capturedReviewFailure, mode)
            let applied = await model.apply(); XCTAssertFalse(applied, mode)
            let calls = await probe.calls; XCTAssertEqual(calls.count, 2, mode)
        }
    }

    func testWholeRebuiltPlanEqualityRejectsEvidenceAttemptsDeadlineAndOtherChanges() async throws {
        for (key, value) in [("evidence_digest", Self.digest("5")), ("attempts", 2),
                             ("not_before", "2026-10-03T12:06:00Z"), ("destination", "/other"),
                             ("text", "Changed redacted fields"), ("display_truncated", true),
                             ("effect", "Changed effect"), ("future_field", "changed")] as [(String, Any)] {
            let final = try Self.plan { $0[key] = value }
            let probe = CapturedRetryProbe(outputs: [try Self.plan(), try Self.proof(), final])
            let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { await probe.read($0, $1) })
            await model.preview(selection: try Self.selection())
            XCTAssertNil(model.presentation, key)
            XCTAssertEqual(model.error, CollaborationDeliveryRetryModel.capturedReviewFailure, key)
            let applied = await model.apply(); XCTAssertFalse(applied, key)
            let calls = await probe.calls; XCTAssertEqual(calls.count, 3, key)
        }
    }

    func testZeroDeadlineAndFutureEffectiveLeaseRemainReviewOnly() async throws {
        for deadline in ["0001-01-01T00:00:00Z", "2099-10-09T12:05:00Z"] {
            let plan = try Self.plan { $0["not_before"] = deadline }
            let proof = try Self.proof {
                $0["not_before"] = deadline; $0["deadline"] = deadline.hasPrefix("0001-") ? "elapsed" : "waiting"
            }
            let probe = CapturedRetryProbe(outputs: [plan, proof, plan], failApply: true)
            let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { await probe.read($0, $1) })
            await model.preview(selection: try Self.selection())
            XCTAssertEqual(model.plan?.wire.notBefore, deadline)
            let reads = await probe.calls; XCTAssertEqual(reads.count, 3)
            let accepted = await model.apply()
            XCTAssertFalse(accepted); XCTAssertNotNil(model.plan)
            XCTAssertEqual(model.error, CollaborationDeliveryRetryModel.applyFailure)
            XCTAssertFalse(model.error?.contains("private-deadline-canary") == true)
        }
    }

    func testCloseAtEachReadDiscardsCallbacksAndOldCloseCannotCancelNewReview() async throws {
        for stage in 1...3 {
            let probe = CapturedRetryProbe(outputs: [try Self.plan(), try Self.proof(), try Self.plan()], held: [stage])
            let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { await probe.read($0, $1) })
            let pending = Task { await model.preview(selection: try Self.selection()) }
            let reached = await probe.waitFor(stage)
            XCTAssertTrue(reached, "call \(stage) never reached the runner within the bound")
            guard reached else { return } // fail, never hang the batch
            let oldGeneration = model.generation
            await model.preview(selection: try Self.selection())
            let duplicate = await probe.calls; XCTAssertEqual(duplicate.count, stage)
            model.cancel(generation: oldGeneration)
            await probe.release(stage); try await pending.value
            XCTAssertNil(model.plan); XCTAssertNil(model.error); XCTAssertFalse(model.working)
            let applied = await model.apply(); XCTAssertFalse(applied)
            let calls = await probe.calls; XCTAssertEqual(calls.count, stage)
        }
        let probe = CapturedRetryProbe(outputs: [try Self.plan(), try Self.plan(), try Self.proof(), try Self.plan()], held: [1])
        let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { await probe.read($0, $1) })
        let oldRead = Task { await model.preview(selection: try Self.selection()) }
        let reached = await probe.waitFor(1)
        XCTAssertTrue(reached, "call \(1) never reached the runner within the bound")
        guard reached else { return } // fail, never hang the batch
        let oldGeneration = model.generation; model.cancel()
        await model.preview(selection: try Self.selection())
        let fresh = try XCTUnwrap(model.presentation)
        model.cancel(generation: oldGeneration)
        await probe.release(1); try await oldRead.value
        XCTAssertEqual(model.presentation?.id, fresh.id)
        let staleApproval = await model.apply(reviewID: fresh.plan.id, generation: oldGeneration)
        XCTAssertFalse(staleApproval)
        let calls = await probe.calls; XCTAssertEqual(calls.count, 4)
    }

    func testLateAcceptedReceiptCannotRefreshClosedOrNewCapturedSelection() async throws {
        for replace in [false, true] {
            let probe = CapturedRetryProbe(outputs: [try Self.plan(), try Self.proof(), try Self.plan(), CollaborationDeliveryRetryTests.receipt()], held: [4])
            let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { await probe.read($0, $1) })
            let preview = CollaborationRecoveryRetryPreviewModel(commandemPath: "/fixture")
            XCTAssertTrue(preview.capture(try Self.inbox()))
            let capturedGeneration = preview.generation
            await model.preview(selection: try Self.selection())
            let review = try XCTUnwrap(model.presentation)
            var refreshes = 0
            let pending = Task { await model.apply(review, capturedPreview: preview, captureGeneration: capturedGeneration) { refreshes += 1 } }
            let reached = await probe.waitFor(4)
            XCTAssertTrue(reached, "call \(4) never reached the runner within the bound")
            guard reached else { return } // fail, never hang the batch
            let duplicate = await model.apply(review, capturedPreview: preview, captureGeneration: capturedGeneration) { refreshes += 1 }
            XCTAssertFalse(duplicate)
            preview.cancel(); model.cancel(generation: review.generation)
            if replace { XCTAssertTrue(preview.capture(try Self.inbox())) }
            let newerGeneration = preview.generation
            await probe.release(4)
            let accepted = await pending.value
            XCTAssertFalse(accepted); XCTAssertEqual(refreshes, 0)
            XCTAssertEqual(preview.generation, newerGeneration)
            XCTAssertEqual(preview.request != nil, replace)
            XCTAssertNil(model.plan); XCTAssertNil(model.error)
            let calls = await probe.calls; XCTAssertEqual(calls.count, 4)
        }
    }

    func testWrongReceiptsCannotConsumeSelectionOrRefreshInbox() async throws {
        for mode in ["retry", "operation", "binding", "preview", "review", "done", "created", "remote"] {
            var root = try Self.object(CollaborationDeliveryRetryTests.receipt())
            var retry = root["delivery_retry"] as! [String: Any]
            var delivery = retry["delivery"] as! [String: Any]
            switch mode {
            case "retry": retry["retry_digest"] = Self.digest("4")
            case "operation": delivery["operation_id"] = "other"
            case "binding": delivery["binding_id"] = "other"
            case "preview": delivery["preview_digest"] = Self.digest("4", prefixed: true)
            case "review": delivery["review_digest"] = Self.digest("4", prefixed: true)
            case "done": delivery["state"] = "retry"
            case "created": delivery["created"] = true
            default: delivery["remote_revision"] = ""
            }
            retry["delivery"] = delivery; root["delivery_retry"] = retry
            let probe = CapturedRetryProbe(outputs: [try Self.plan(), try Self.proof(), try Self.plan(), try Self.json(root)])
            let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { await probe.read($0, $1) })
            let preview = CollaborationRecoveryRetryPreviewModel(commandemPath: "/fixture")
            XCTAssertTrue(preview.capture(try Self.inbox()))
            let capturedGeneration = preview.generation
            await model.preview(selection: try Self.selection())
            let review = try XCTUnwrap(model.presentation)
            var refreshes = 0
            let accepted = await model.apply(review, capturedPreview: preview, captureGeneration: capturedGeneration) { refreshes += 1 }
            XCTAssertFalse(accepted, mode); XCTAssertEqual(refreshes, 0, mode)
            XCTAssertNotNil(model.plan, mode); XCTAssertNotNil(preview.request, mode)
            XCTAssertEqual(model.error, CollaborationDeliveryRetryModel.receiptFailure, mode)
        }
    }

    func testDisconnectedCapturedReviewDoesNotRead() async throws {
        let probe = CapturedRetryProbe(outputs: [])
        let model = CollaborationDeliveryRetryModel(commandemPath: "", runner: { await probe.read($0, $1) })
        await model.preview(selection: try Self.selection())
        XCTAssertEqual(model.error, CollaborationDeliveryRetryModel.disconnected)
        let calls = await probe.calls; XCTAssertTrue(calls.isEmpty)
    }

    func testCanceledPreviewReadCannotPublishOverNewCaptureOrConsumeIt() async throws {
        let probe = CapturedRetryProbe(outputs: [try Self.proof(), try Self.proof()], held: [1])
        let model = CollaborationRecoveryRetryPreviewModel(commandemPath: "/fixture", runner: { await probe.read($0, $1) })
        let old = Task { await model.select(try Self.inbox()) }
        let reached = await probe.waitFor(1)
        XCTAssertTrue(reached, "call \(1) never reached the runner within the bound")
        guard reached else { return } // fail, never hang the batch
        let oldGeneration = model.generation
        model.cancel(generation: oldGeneration)
        await model.select(try Self.inbox())
        let fresh = try XCTUnwrap(model.preview)
        let freshGeneration = model.generation
        model.cancel(generation: oldGeneration)
        XCTAssertFalse(model.consume(generation: oldGeneration))
        await probe.release(1); try await old.value
        XCTAssertEqual(model.preview, fresh)
        XCTAssertEqual(model.generation, freshGeneration)
        XCTAssertFalse(model.working); XCTAssertNil(model.error)
        XCTAssertTrue(model.consume(generation: freshGeneration))
        XCTAssertFalse(model.consume(generation: freshGeneration))
    }

    func testPresentationBindingDismissesOnlyItsCapturedGeneration() async throws {
        let probe = CapturedRetryProbe(outputs: [try Self.plan(), try Self.proof(), try Self.plan(),
                                               try Self.plan(), try Self.proof(), try Self.plan()])
        let model = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { await probe.read($0, $1) })
        await model.preview(selection: try Self.selection())
        let oldBinding = model.presentationBinding()
        let old = try XCTUnwrap(oldBinding.wrappedValue)
        oldBinding.wrappedValue = nil
        XCTAssertNil(model.plan); XCTAssertGreaterThan(model.generation, old.generation)
        await model.preview(selection: try Self.selection())
        let current = try XCTUnwrap(model.presentation)
        oldBinding.wrappedValue = nil
        XCTAssertEqual(model.presentation?.id, current.id)
        model.presentationBinding().wrappedValue = nil
        XCTAssertNil(model.plan)
        let calls = await probe.calls
        XCTAssertEqual(calls.count, 6); XCTAssertTrue(calls.allSatisfy { !$0.args.contains("--apply-delivery-retry") })
    }

    func testProductionNestedSheetsCancelCloseAndReopenWithoutDelivery() async throws {
        let inboxProbe = CapturedRetryProbe(outputs: [try Self.inboxResponse()])
        let previewProbe = CapturedRetryProbe(outputs: [try Self.proof()])
        let reviewProbe = CapturedRetryProbe(outputs: [try Self.plan(), try Self.proof(), try Self.plan(),
                                                     try Self.plan(), try Self.proof(), try Self.plan()])
        let inbox = CollaborationRecoveryInboxModel(commandemPath: "/fixture", inbox: try Self.inbox(),
            runner: { await inboxProbe.read($0, "") })
        let preview = CollaborationRecoveryRetryPreviewModel(commandemPath: "/fixture", runner: { await previewProbe.read($0, $1) })
        let delivery = CollaborationDeliveryRetryModel(commandemPath: "/fixture", runner: { await reviewProbe.read($0, $1) })
        let host = CapturedRetrySheetHost(content: CollaborationRecoveryInboxSheet(
            model: inbox, retryModel: preview, delivery: delivery, close: {}))
        defer { host.close() }
        let entryReady = await waitFor { host.control("collaboration.recovery-inbox.preview-retries", in: host.window) != nil && !inbox.loading }
        XCTAssertTrue(entryReady)
        try host.press("collaboration.recovery-inbox.preview-retries", in: host.window)
        let previewReady = await waitFor {
            preview.preview != nil && host.window.attachedSheet.map {
                host.control("collaboration.retry-batch.review-original", in: $0) != nil
            } == true
        }
        XCTAssertTrue(previewReady)
        let previewWindow = try XCTUnwrap(host.window.attachedSheet)
        try host.press("collaboration.retry-batch.review-original", in: previewWindow)
        let reviewReady = await waitFor {
            delivery.presentation != nil && previewWindow.attachedSheet.map {
                host.control("collaboration.delivery-retry.cancel", in: $0) != nil
            } == true
        }
        XCTAssertTrue(reviewReady)
        let approval = try XCTUnwrap(previewWindow.attachedSheet)
        XCTAssertNotNil(host.control("collaboration.delivery-retry.apply", in: approval))
        try host.press("collaboration.delivery-retry.cancel", in: approval)
        let reviewCleared = await waitFor { previewWindow.attachedSheet == nil && delivery.plan == nil }
        XCTAssertTrue(reviewCleared, "The rendered Cancel must clear the reviewed generation and dismiss its sheet.")
        XCTAssertNotNil(preview.request, "Canceling review retains the captured read-only preview.")
        try host.press("collaboration.retry-batch.review-original", in: previewWindow)
        let reopened = await waitFor {
            delivery.plan != nil && previewWindow.attachedSheet.map {
                host.control("collaboration.delivery-retry.cancel", in: $0) != nil
            } == true
        }
        XCTAssertTrue(reopened, "Dismissed review must be reopenable.")
        let reopenedApproval = try XCTUnwrap(previewWindow.attachedSheet)
        try host.press("collaboration.delivery-retry.cancel", in: reopenedApproval)
        let canceled = await waitFor { previewWindow.attachedSheet == nil && delivery.plan == nil }
        XCTAssertTrue(canceled)
        try host.press("collaboration.retry-batch.close", in: previewWindow)
        let previewCleared = await waitFor { host.window.attachedSheet == nil && preview.request == nil }
        XCTAssertTrue(previewCleared, "The rendered Close must invalidate the captured selection and dismiss its sheet.")
        try host.press("collaboration.recovery-inbox.preview-retries", in: host.window)
        let recaptured = await waitFor {
            preview.preview != nil && host.window.attachedSheet.map {
                host.control("collaboration.retry-batch.close", in: $0) != nil
            } == true
        }
        XCTAssertTrue(recaptured)
        try host.press("collaboration.retry-batch.close", in: XCTUnwrap(host.window.attachedSheet))
        let closed = await waitFor { host.window.attachedSheet == nil && preview.request == nil }
        XCTAssertTrue(closed)
        let calls = await reviewProbe.calls
        XCTAssertEqual(calls.count, 6)
        XCTAssertTrue(calls.allSatisfy { !$0.args.contains("--apply-delivery-retry") })
        let inboxCalls = await inboxProbe.calls
        XCTAssertEqual(inboxCalls.count, 1, "Review, Cancel and Close never refresh without an accepted receipt.")
        XCTAssertEqual(host.window.frame.origin, .init(x: -10000, y: -10000))
    }

    private func waitFor(_ condition: () -> Bool) async -> Bool {
        for _ in 0..<200 {
            if condition() { return true }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        return condition()
    }

    func testWorkingApprovalDisclosesThatClosingCannotCancelSubmittedDelivery() async throws {
        let host = CapturedRetrySheetHost(content: CollaborationDeliveryRetrySheet(
            plan: try CollaborationDeliveryRetryPlan(response: Self.plan()), working: true,
            error: nil, close: {}, apply: {}))
        defer { host.close() }
        let ready = await waitFor {
            host.control("collaboration.delivery-retry.cancel", in: host.window) != nil
        }
        XCTAssertTrue(ready)
        let close = try XCTUnwrap(host.control("collaboration.delivery-retry.cancel", in: host.window))
        XCTAssertTrue(host.labels(close).contains("Close review"))
        XCTAssertEqual(host.enabled(close), true)
        let apply = try XCTUnwrap(host.control("collaboration.delivery-retry.apply", in: host.window))
        XCTAssertEqual(host.enabled(apply), false)
        XCTAssertTrue(host.objects(in: host.window).flatMap(host.labels).joined(separator: "\n")
            .contains("Closing this review does not cancel a submitted delivery. Refresh Sync Activity for its outcome."))
        XCTAssertEqual(host.window.frame.origin, .init(x: -10000, y: -10000))
    }

    func testSelectorActionAndApprovalRenderOffScreenAsSingleDocuments() throws {
        let request = try CollaborationRecoveryRetryPreviewRequest(selection: Self.selection())
        let preview = try CollaborationRecoveryRetryPreviewEnvelope.decode(Data(Self.proof().utf8), expected: request).preview
        let plan = try CollaborationDeliveryRetryPlan(response: Self.plan())
        let views: [(String, AnyView, NSSize)] = [
            ("selector", AnyView(CollaborationRecoveryRetryPreviewContent(preview: preview, working: false,
                error: nil, canReload: true, reload: {}, close: {}, review: { _ in })), .init(width: 660, height: 740)),
            ("approval", AnyView(CollaborationDeliveryRetrySheet(plan: plan, working: false,
                error: nil, close: {}, apply: {})), .init(width: 600, height: 600)),
            ("submitted", AnyView(CollaborationDeliveryRetrySheet(plan: plan, working: true,
                error: nil, close: {}, apply: {})), .init(width: 600, height: 600)),
            ("refused", AnyView(CollaborationRecoveryRetryPreviewContent(preview: preview, working: false,
                error: nil, canReload: true, reload: {}, close: {}, review: { _ in },
                reviewError: CollaborationDeliveryRetryModel.capturedReviewFailure)), .init(width: 660, height: 740)),
        ]
        for (name, view, size) in views {
            let host = NSHostingView(rootView: view.frame(width: size.width, height: size.height)
                .background(Color(nsColor: .windowBackgroundColor)))
            host.frame = NSRect(origin: .zero, size: size)
            let window = NSWindow(contentRect: NSRect(origin: .init(x: -10000, y: -10000), size: size),
                styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.contentView = host
            defer { window.close() }
            window.initialFirstResponder = nil; window.setIsVisible(true); window.makeFirstResponder(nil)
            RunLoop.current.run(until: Date().addingTimeInterval(0.5))
            host.layoutSubtreeIfNeeded()
            func documents(_ view: NSView) -> [NSTextView] {
                (view as? NSTextView).map { [$0] } ?? view.subviews.flatMap(documents)
            }
            let docs = documents(host)
            XCTAssertEqual(docs.count, 1, name)
            XCTAssertTrue(docs.allSatisfy { $0.isSelectable && !$0.isEditable && $0.enclosingScrollView != nil })
            XCTAssertEqual(window.frame.origin, .init(x: -10000, y: -10000))
            let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: bitmap)
            let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            XCTAssertGreaterThan(png.count, 5000, name)
            if let directory = ProcessInfo.processInfo.environment["COMMANDEM_ORIGINAL_REVIEW_SNAPSHOT_DIR"] {
                try FileManager.default.createDirectory(atPath: directory, withIntermediateDirectories: true)
                try png.write(to: URL(fileURLWithPath: directory).appendingPathComponent("original-review-\(name).png"))
            }
        }
        let label = CollaborationRecoveryRetryPreviewContent.selectionLabel(try Self.selection(operation: "operation-1\nforged\u{202e}"))
        XCTAssertEqual(label, "operation-1\\nforged\\u{202e}")
    }

    private nonisolated static var planArguments: [String] { ["sync", "collaboration", "--preview-delivery-retry", "-", "--json"] }
    private nonisolated static func digest(_ digit: String, prefixed: Bool = false) -> String {
        (prefixed ? "sha256:" : "") + String(repeating: digit, count: 64)
    }
    private nonisolated static func object(_ text: String) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any])
    }
    private nonisolated static func json(_ object: [String: Any]) throws -> String {
        String(decoding: try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys]), as: UTF8.self)
    }
    private nonisolated static func selection(operation: String = "operation-1") throws -> CollaborationRecoveryRetrySelection {
        try JSONDecoder().decode(CollaborationRecoveryRetrySelection.self, from: Data(json([
            "operation_id": operation, "binding_id": "binding-1", "local_revision": "revision-2",
            "preview_digest": digest("1", prefixed: true), "review_digest": digest("2", prefixed: true),
            "payload_digest": digest("3", prefixed: true),
        ]).utf8))
    }
    private nonisolated static func plan(_ change: (inout [String: Any]) -> Void = { _ in }) throws -> String {
        var root = try object(CollaborationDeliveryRetryTests.preview())
        var plan = root["delivery_retry_plan"] as! [String: Any]
        plan["evidence_digest"] = digest("8"); change(&plan)
        root["delivery_retry_plan"] = plan; return try json(root)
    }
    private nonisolated static func proof(_ change: (inout [String: Any]) -> Void = { _ in }) throws -> String {
        let request = try CollaborationRecoveryRetryPreviewRequest(selection: selection())
        let selected = try object(request.encoded())["selections"] as! [[String: Any]]
        var entry: [String: Any] = ["selection": selected[0], "disposition": "review_available",
            "mechanism": "existing_delivery_review_reconstructed", "attempts": 1,
            "not_before": "2026-10-03T12:05:00Z", "deadline": "elapsed"]
        change(&entry)
        return try json(["schema_version": 1, "recovery_retry_preview": ["schema_version": 1,
            "observed_at": "2026-10-09T12:00:00Z", "selected": 1, "inspected": 1, "omitted": 0, "entries": [entry]]])
    }
    private nonisolated static func inbox() throws -> CollaborationRecoveryInbox {
        try CollaborationRecoveryInboxEnvelope.decode(Data(inboxResponse().utf8)).recoveryInbox
    }
    private nonisolated static func inboxResponse() throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        var object = try self.object(String(decoding: Data(contentsOf: root.appendingPathComponent("testdata/collaboration-recovery-inbox-v1.json")), as: UTF8.self))
        var inbox = object["recovery_inbox"] as! [String: Any]
        var first = (inbox["retries"] as! [[String: Any]])[0]
        first["id"] = "operation-1"; first["binding_id"] = "binding-1"; first["local_revision"] = "revision-2"
        first["evidence"] = [("preview_digest", "1"), ("review_digest", "2"), ("payload_digest", "3")].map {
            ["name": $0.0, "value": digest($0.1, prefixed: true)]
        }
        inbox["retries"] = [first]; object["recovery_inbox"] = inbox
        return try json(object)
    }
}

@MainActor
private final class CapturedRetrySheetHost {
    let window: NSWindow
    init<Content: View>(content: Content) {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: content.environment(\.accessibilityEnabled, true))
        host.frame = .init(x: 0, y: 0, width: 660, height: 740)
        window = CapturedRetryOffscreenWindow(contentRect: .init(x: -10000, y: -10000, width: 660, height: 740),
            styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.contentView = host
        window.initialFirstResponder = nil; window.setIsVisible(true); window.makeFirstResponder(nil)
        host.layoutSubtreeIfNeeded()
    }
    func control(_ identifier: String, in window: NSWindow) -> NSObject? {
        objects(in: window).first { object in
            if let accessible = object as? any NSAccessibilityProtocol {
                return accessible.accessibilityIdentifier() == identifier
            } else if (object as AnyObject).accessibilityRole != nil {
                return (object as AnyObject).accessibilityIdentifier?() == identifier
            }
            return object.accessibilityAttributeValue(.identifier) as? String == identifier
        }
    }
    func labels(_ object: NSObject) -> [String] {
        if let accessible = object as? any NSAccessibilityProtocol {
            return [accessible.accessibilityTitle(), accessible.accessibilityLabel(), accessible.accessibilityValue() as? String].compactMap { $0 }
        } else if (object as AnyObject).accessibilityRole != nil {
            let dynamic: AnyObject = object
            return [dynamic.accessibilityTitle?(), dynamic.accessibilityLabel?()].compactMap { $0 }
        }
        return [object.accessibilityAttributeValue(.title), object.accessibilityAttributeValue(.value)].compactMap { $0 as? String }
    }
    func enabled(_ object: NSObject) -> Bool? {
        if let accessible = object as? any NSAccessibilityProtocol { return accessible.isAccessibilityEnabled() }
        if (object as AnyObject).accessibilityRole != nil { return (object as AnyObject).isAccessibilityEnabled?() }
        return object.accessibilityAttributeValue(.enabled) as? Bool
    }
    func objects(in window: NSWindow) -> [NSObject] {
        guard let content = window.contentView else { return [] }
        content.layoutSubtreeIfNeeded()
        var queue: [Any] = [content], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !queue.isEmpty, seen.count < 1000 {
            guard let object = queue.removeFirst() as? NSObject, seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                queue += accessible.accessibilityChildren() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                let dynamic: AnyObject = object
                queue += dynamic.accessibilityChildren?() ?? []
            } else {
                queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            }
            if let view = object as? NSView { queue += view.subviews }
        }
        return result
    }
    func press(_ identifier: String, in window: NSWindow) throws {
        let object = try XCTUnwrap(control(identifier, in: window), identifier)
        if let accessible = object as? any NSAccessibilityProtocol {
            XCTAssertTrue(accessible.isAccessibilityEnabled(), identifier)
            _ = accessible.accessibilityPerformPress()
        } else if (object as AnyObject).accessibilityPerformPress != nil {
            let dynamic: AnyObject = object
            XCTAssertEqual(dynamic.isAccessibilityEnabled?(), true, identifier)
            _ = dynamic.accessibilityPerformPress?()
        } else {
            XCTAssertEqual(object.accessibilityAttributeValue(.enabled) as? Bool, true, identifier)
            object.accessibilityPerformAction(.press)
        }
    }
    func close() {
        while let sheet = window.attachedSheet {
            if let nested = sheet.attachedSheet { sheet.endSheet(nested); nested.orderOut(nil) }
            window.endSheet(sheet); sheet.orderOut(nil)
        }
        window.orderOut(nil); window.contentView = nil; window.close()
    }
}

private final class CapturedRetryOffscreenWindow: NSWindow {
    override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
        NSRect(origin: .init(x: -10000, y: -10000), size: frameRect.size)
    }
}

private actor CapturedRetryProbe {
    struct Call: Sendable { let args: [String]; let input: String }
    private(set) var calls: [Call] = []
    let outputs: [String]
    let held: Set<Int>
    let failApply: Bool
    private var waits: [Int: CheckedContinuation<Bool, Never>] = [:]
    private var reads: [Int: CheckedContinuation<CommandemExec.Result, Never>] = [:]
    init(outputs: [String], held: Set<Int> = [], failApply: Bool = false) {
        self.outputs = outputs; self.held = held; self.failApply = failApply
    }
    func read(_ args: [String], _ input: String) async -> CommandemExec.Result {
        calls.append(.init(args: args, input: input))
        let index = calls.count
        waits.removeValue(forKey: index)?.resume(returning: true)
        if held.contains(index) { return await withCheckedContinuation { reads[index] = $0 } }
        if failApply && args.contains("--apply-delivery-retry") {
            return .init(ok: false, output: "private-stdout-canary", stderr: "private-deadline-canary", exitCode: 1)
        }
        return result(index)
    }
    /// Waits until call `index` has reached the runner. Bounded: a call that
    /// never arrives (seen in the Tart guest, docs/testing.md 2026-12-01) fails
    /// the test after `timeout` instead of hanging the batch watchdog.
    func waitFor(_ index: Int, timeout: Duration = .seconds(10)) async -> Bool {
        if calls.count >= index { return true }
        return await withCheckedContinuation { continuation in
            waits[index] = continuation
            Task { [weak self] in
                try? await Task.sleep(for: timeout)
                await self?.expire(index)
            }
        }
    }
    private func expire(_ index: Int) { waits.removeValue(forKey: index)?.resume(returning: false) }
    func release(_ index: Int) { reads.removeValue(forKey: index)?.resume(returning: result(index)) }
    private func result(_ index: Int) -> CommandemExec.Result {
        .init(ok: true, output: outputs.isEmpty ? "" : outputs[min(index - 1, outputs.count - 1)], stderr: "", exitCode: 0)
    }
}

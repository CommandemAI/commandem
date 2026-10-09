import AppKit
import CollaborationSyncContract
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class CollaborationRecoveryRetryPreviewTests: XCTestCase {
    func testPrefixSelectionForwardsExactProofWithoutSilentSkipping() throws {
        let inbox = try inboxFixture(count: 25)
        let request = try CollaborationRecoveryRetryPreviewRequest(inbox: inbox)
        XCTAssertEqual(request.selections.count, 20)
        XCTAssertEqual(request.limit, 20)
        XCTAssertEqual(request.selections.map(\.operationID), (0..<20).map { "operation-\($0)" })
        for (selection, entry) in zip(request.selections, inbox.retries) {
            XCTAssertEqual(selection.bindingID, entry.bindingID)
            XCTAssertEqual(selection.localRevision, entry.localRevision)
            XCTAssertEqual(selection.payloadDigest, entry.evidence.first { $0.name == "payload_digest" }?.value)
        }
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(request.encoded().utf8)) as? [String: Any])
        XCTAssertEqual(Set(object.keys), ["schema_version", "limit", "selections"])
        for mode in ["missing", "duplicate", "invalid", "revision"] {
            var object = try inboxObject(count: 2)
            var payload = try XCTUnwrap(object["recovery_inbox"] as? [String: Any])
            var retries = try XCTUnwrap(payload["retries"] as? [[String: Any]])
            var proof = try XCTUnwrap(retries[1]["evidence"] as? [[String: Any]])
            switch mode {
            case "missing": proof.removeLast()
            case "duplicate": proof.append(proof[0])
            case "invalid": proof[0]["value"] = "unknown-proof"
            default: retries[1]["local_revision"] = ""
            }
            retries[1]["evidence"] = proof; payload["retries"] = retries; object["recovery_inbox"] = payload
            let inbox = try CollaborationRecoveryInboxEnvelope.decode(JSONSerialization.data(withJSONObject: object)).recoveryInbox
            XCTAssertThrowsError(try CollaborationRecoveryRetryPreviewRequest(inbox: inbox), mode)
        }
    }

    func testResponseRejectsSubstitutionUnknownStatesAndInconsistentEvidence() throws {
        let request = try CollaborationRecoveryRetryPreviewRequest(inbox: inboxFixture(count: 2))
        let original = try responseObject(request)
        for mode in ["schema", "type", "count", "omitted", "substitution", "reorder", "mechanism", "disposition", "deadline", "time", "negative", "missing-deadline"] {
            var object = original
            var preview = try XCTUnwrap(object["recovery_retry_preview"] as? [String: Any])
            var entries = try XCTUnwrap(preview["entries"] as? [[String: Any]])
            switch mode {
            case "schema": object["schema_version"] = 2
            case "type": preview["selected"] = true
            case "count": preview["inspected"] = 1
            case "omitted": preview["omitted"] = 1
            case "substitution":
                var selection = try XCTUnwrap(entries[0]["selection"] as? [String: Any])
                selection["payload_digest"] = "sha256:" + String(repeating: "0", count: 64)
                entries[0]["selection"] = selection
            case "reorder": entries.reverse()
            case "mechanism": entries[0]["mechanism"] = "unknown-mechanism"
            case "disposition": entries[0]["disposition"] = "delivered"
            case "deadline": entries[0]["deadline"] = "ready"
            case "time": preview["observed_at"] = "tomorrow"
            case "negative": entries[0]["attempts"] = -1
            default: entries[0].removeValue(forKey: "not_before")
            }
            preview["entries"] = entries; object["recovery_retry_preview"] = preview
            XCTAssertThrowsError(try decode(object, request), mode)
        }
        XCTAssertThrowsError(try CollaborationRecoveryRetryPreviewEnvelope.decode(
            Data(repeating: 32, count: CollaborationRecoveryRetryPreviewEnvelope.byteLimit + 1), expected: request))
        var contentful = original
        contentful["private_body"] = "private-content-canary"
        var preview = try XCTUnwrap(contentful["recovery_retry_preview"] as? [String: Any])
        preview["effect"] = "private-content-canary"
        contentful["recovery_retry_preview"] = preview
        let decoded = try decode(contentful, request)
        XCTAssertFalse(String(reflecting: decoded).contains("private-content-canary"))
        XCTAssertFalse(CollaborationRecoveryRetryPreviewDocument(decoded).text.string.contains("private-content-canary"))
    }

    func testEveryOwnerDispositionPreservesUnknownRatherThanInventingDeadline() throws {
        let request = try CollaborationRecoveryRetryPreviewRequest(inbox: inboxFixture())
        for (disposition, mechanism) in [
            ("not_found", "selected_operation_not_retained"),
            ("no_longer_pending", "selected_operation_not_in_retry_inbox"),
            ("stale_evidence", "selected_proof_disagrees_with_retained_operation"),
            ("review_unavailable", "existing_delivery_review_engine_refused"),
        ] {
            var object = try responseObject(request)
            var preview = try XCTUnwrap(object["recovery_retry_preview"] as? [String: Any])
            var entries = try XCTUnwrap(preview["entries"] as? [[String: Any]])
            entries[0]["disposition"] = disposition; entries[0]["mechanism"] = mechanism
            entries[0]["deadline"] = "unknown"; entries[0].removeValue(forKey: "not_before")
            if disposition == "not_found" { entries[0].removeValue(forKey: "attempts") }
            preview["entries"] = entries; object["recovery_retry_preview"] = preview
            let decoded = try decode(object, request)
            let text = CollaborationRecoveryRetryPreviewDocument(decoded).text.string
            XCTAssertTrue(text.contains("Disposition: \(disposition)"))
            XCTAssertTrue(text.contains("Effective not before: Unknown"))
            entries[0]["not_before"] = "2026-10-09T12:05:00Z"
            preview["entries"] = entries; object["recovery_retry_preview"] = preview
            XCTAssertThrowsError(try decode(object, request), "non-review invented deadline")
        }
    }

    func testModelFailureClearsOldResultAndRetryOnlyRepeatsFrozenRequest() async throws {
        let inbox = try inboxFixture()
        let request = try CollaborationRecoveryRetryPreviewRequest(inbox: inbox)
        let good = try JSONSerialization.data(withJSONObject: responseObject(request))
        let probe = RetryBatchReadProbe(results: [
            .init(ok: true, output: String(decoding: good, as: UTF8.self), stderr: "", exitCode: 0),
            .init(ok: false, output: "private-stdout-canary", stderr: "private-stderr-canary", exitCode: 1),
            .init(ok: true, output: "private-malformed-canary", stderr: "", exitCode: 0),
            .init(ok: true, output: String(decoding: good, as: UTF8.self), stderr: "", exitCode: 0),
        ])
        let model = CollaborationRecoveryRetryPreviewModel(commandemPath: "/fixture/commandem", runner: { await probe.read($0, $1) })
        await model.select(inbox)
        XCTAssertEqual(model.preview?.inspected, 1)
        await model.reload()
        XCTAssertNil(model.preview)
        XCTAssertEqual(model.error, CollaborationRecoveryRetryPreviewModel.readFailure)
        await model.reload()
        XCTAssertNil(model.preview)
        XCTAssertEqual(model.error, CollaborationRecoveryRetryPreviewModel.contractFailure)
        await model.reload()
        XCTAssertNotNil(model.preview)
        XCTAssertNil(model.error)
        let calls = await probe.calls
        XCTAssertEqual(calls.count, 4)
        for call in calls {
            XCTAssertEqual(call.args, CollaborationRecoveryRetryPreviewModel.arguments)
            XCTAssertEqual(call.input, try request.encoded())
        }
        // Synchronous capture clears the old result before a new sheet can mount.
        var invalid = try inboxObject()
        var payload = try XCTUnwrap(invalid["recovery_inbox"] as? [String: Any])
        var retries = try XCTUnwrap(payload["retries"] as? [[String: Any]])
        retries[0]["evidence"] = [] as [String]; payload["retries"] = retries; invalid["recovery_inbox"] = payload
        let missing = try CollaborationRecoveryInboxEnvelope.decode(JSONSerialization.data(withJSONObject: invalid)).recoveryInbox
        XCTAssertTrue(model.capture(missing))
        XCTAssertNil(model.preview)
        XCTAssertNil(model.request)
        XCTAssertEqual(model.error, CollaborationRecoveryRetryPreviewModel.selectionFailure)
        await model.reload()
        let finalCalls = await probe.calls
        XCTAssertEqual(finalCalls.count, 4)
    }

    func testSingleFlightAndDisconnectedRunNoExtraRead() async throws {
        let inbox = try inboxFixture()
        let request = try CollaborationRecoveryRetryPreviewRequest(inbox: inbox)
        let good = try JSONSerialization.data(withJSONObject: responseObject(request))
        let probe = RetryBatchReadProbe(results: [.init(ok: true, output: String(decoding: good, as: UTF8.self), stderr: "", exitCode: 0)], holdFirst: true)
        let model = CollaborationRecoveryRetryPreviewModel(commandemPath: "/fixture/commandem", runner: { await probe.read($0, $1) })
        let first = Task { await model.select(inbox) }
        await probe.waitForRead()
        await model.select(try inboxFixture(count: 2))
        await model.reload()
        XCTAssertTrue(model.working)
        XCTAssertEqual(model.request, request)
        let calls = await probe.calls
        XCTAssertEqual(calls.count, 1)
        await probe.release(); await first.value
        XCTAssertFalse(model.working)
        let disconnected = CollaborationRecoveryRetryPreviewModel(commandemPath: "", runner: { await probe.read($0, $1) })
        await disconnected.select(inbox)
        XCTAssertNil(disconnected.preview)
        XCTAssertEqual(disconnected.error, CollaborationRecoveryRetryPreviewModel.disconnected)
        let finalCalls = await probe.calls
        XCTAssertEqual(finalCalls.count, 1)
    }

    func testRenderCapsAndOffScreenOneSelectableDocument() throws {
        let request = try CollaborationRecoveryRetryPreviewRequest(inbox: inboxFixture())
        let preview = try decode(responseObject(request), request)
        let content = CollaborationRecoveryRetryPreviewContent(preview: preview, working: false,
            error: nil, canReload: true, reload: {}, close: {})
        let hosting = NSHostingView(rootView: content)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 660, height: 740),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.contentView = hosting
        defer { window.close() }
        hosting.layoutSubtreeIfNeeded()
        func textViews(_ view: NSView) -> [NSTextView] {
            (view as? NSTextView).map { [$0] } ?? view.subviews.flatMap(textViews)
        }
        let documents = textViews(hosting)
        XCTAssertEqual(documents.count, 1)
        let document = try XCTUnwrap(documents.first)
        XCTAssertTrue(document.isSelectable); XCTAssertFalse(document.isEditable)
        XCTAssertNotNil(document.enclosingScrollView)
        XCTAssertTrue(document.string.contains("Disposition: review_available"))
        XCTAssertTrue(document.string.contains("Effective not before: 2026-10-09T12:05:00Z"))
        document.setSelectedRange(NSRange(location: 0, length: 30))
        XCTAssertEqual(document.selectedRange().length, 30)
        XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
        let object = try responseObject(request)
        var payload = try XCTUnwrap(object["recovery_retry_preview"] as? [String: Any])
        var entry = try XCTUnwrap((payload["entries"] as? [[String: Any]])?.first)
        var selection = try XCTUnwrap(entry["selection"] as? [String: Any])
        let huge = "a" + String(repeating: "\u{0301}", count: 4000)
        for key in ["binding_id", "local_revision", "preview_digest", "review_digest", "payload_digest"] { selection[key] = huge }
        entry["selection"] = selection
        payload["entries"] = (0..<21).map { i -> [String: Any] in
            var row = entry
            var chosen = selection
            chosen["operation_id"] = "operation-\(i)\nDisposition: delivered\u{202e}"
            row["selection"] = chosen
            return row
        }
        let unchecked = try JSONDecoder().decode(CollaborationRecoveryRetryPreview.self, from: JSONSerialization.data(withJSONObject: payload))
        let bounded = CollaborationRecoveryRetryPreviewDocument(unchecked)
        XCTAssertTrue(bounded.bounded)
        XCTAssertLessThanOrEqual(bounded.text.string.utf8.count, CollaborationRecoveryRetryPreviewDocument.byteLimit)
        XCTAssertTrue(bounded.text.string.contains("operation-0\\nDisposition: delivered\\u{202e}"))
        XCTAssertFalse(bounded.text.string.contains("operation-20"))
        XCTAssertFalse(bounded.text.string.contains(huge)); XCTAssertFalse(bounded.text.string.contains("�"))
    }

    func testNewSnapshotStatesRenderNonBlankOffScreen() throws {
        let request = try CollaborationRecoveryRetryPreviewRequest(inbox: inboxFixture())
        let preview = try decode(responseObject(request), request)
        for mode in ["preview", "unavailable"] {
            let content = CollaborationRecoveryRetryPreviewContent(preview: mode == "preview" ? preview : nil,
                working: false, error: mode == "preview" ? nil : CollaborationRecoveryRetryPreviewModel.readFailure,
                canReload: true, reload: {}, close: {})
            let host = NSHostingView(rootView: content.frame(width: 660, height: 740)
                .background(Color(nsColor: .windowBackgroundColor)))
            host.frame = CGRect(x: 0, y: 0, width: 660, height: 740)
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 660, height: 740),
                styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.contentView = host
            defer { window.close() }
            window.initialFirstResponder = nil
            window.setIsVisible(true)
            window.makeFirstResponder(nil)
            RunLoop.current.run(until: Date().addingTimeInterval(0.8))
            window.makeFirstResponder(nil)
            host.layoutSubtreeIfNeeded()
            let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: bitmap)
            let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            XCTAssertGreaterThan(png.count, 5000, "New UI state rendered blank")
            XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
            if let dir = ProcessInfo.processInfo.environment["COMMANDEM_RETRY_PREVIEW_SNAPSHOT_DIR"] {
                try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
                try png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("retry-batch-\(mode).png"))
            }
        }
    }

    private var fixtureRoot: URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
    }
    private func inboxObject(count: Int = 1) throws -> [String: Any] {
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: fixtureRoot.appendingPathComponent("testdata/collaboration-recovery-inbox-v1.json"))) as? [String: Any])
        var payload = try XCTUnwrap(object["recovery_inbox"] as? [String: Any])
        let first = try XCTUnwrap((payload["retries"] as? [[String: Any]])?.first)
        payload["retries"] = (0..<count).map { i -> [String: Any] in
            var entry = first; entry["id"] = "operation-\(i)"; return entry
        }
        object["recovery_inbox"] = payload; return object
    }
    private func inboxFixture(count: Int = 1) throws -> CollaborationRecoveryInbox {
        try CollaborationRecoveryInboxEnvelope.decode(JSONSerialization.data(withJSONObject: inboxObject(count: count))).recoveryInbox
    }
    private func responseObject(_ request: CollaborationRecoveryRetryPreviewRequest) throws -> [String: Any] {
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: fixtureRoot.appendingPathComponent("testdata/collaboration-recovery-retry-preview-v1.json"))) as? [String: Any])
        var preview = try XCTUnwrap(object["recovery_retry_preview"] as? [String: Any])
        let template = try XCTUnwrap((preview["entries"] as? [[String: Any]])?.first)
        let encoded = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(request.encoded().utf8)) as? [String: Any])
        let selections = try XCTUnwrap(encoded["selections"] as? [[String: Any]])
        preview["selected"] = selections.count; preview["inspected"] = selections.count
        preview["entries"] = selections.map { selection -> [String: Any] in
            var entry = template; entry["selection"] = selection; return entry
        }
        object["recovery_retry_preview"] = preview; return object
    }
    private func decode(_ object: [String: Any], _ request: CollaborationRecoveryRetryPreviewRequest) throws -> CollaborationRecoveryRetryPreview {
        try CollaborationRecoveryRetryPreviewEnvelope.decode(JSONSerialization.data(withJSONObject: object), expected: request).preview
    }
}

private actor RetryBatchReadProbe {
    struct Call: Sendable { let args: [String]; let input: String }
    private(set) var calls: [Call] = []
    let results: [CommandemExec.Result]
    let holdFirst: Bool
    private var started = false
    private var waiter: CheckedContinuation<Void, Never>?
    private var read: CheckedContinuation<CommandemExec.Result, Never>?
    init(results: [CommandemExec.Result], holdFirst: Bool = false) { self.results = results; self.holdFirst = holdFirst }
    func read(_ args: [String], _ input: String) async -> CommandemExec.Result {
        calls.append(.init(args: args, input: input))
        if calls.count == 1 && holdFirst {
            started = true; waiter?.resume(); waiter = nil
            return await withCheckedContinuation { read = $0 }
        }
        return results[min(calls.count - 1, results.count - 1)]
    }
    func waitForRead() async { if started { return }; await withCheckedContinuation { waiter = $0 } }
    func release() { read?.resume(returning: results[0]); read = nil }
}

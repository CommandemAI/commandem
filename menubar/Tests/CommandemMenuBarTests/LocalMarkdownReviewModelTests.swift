import Foundation
import XCTest
@testable import CommandemMenuBar

private enum MarkdownPreviewMutation: String, CaseIterable, Sendable {
    case sourceID, body, targetKind, targetProject, targetObject, revision
    case bindingID, account, profile, directory, operation, visibility
    case provider, audience, direction, authority, retention, acknowledged, missingEvidence

    func response(request: String) throws -> String {
        var captured = try Self.object(request)
        let requestPath: [String]?
        let replacement: Any
        switch self {
        case .sourceID: requestPath = ["source", "id"]; replacement = "other-comment"
        case .body: requestPath = ["source", "body"]; replacement = "Different outbound body"
        case .targetKind: requestPath = ["source", "target", "kind"]; replacement = "campaign"
        case .targetProject: requestPath = ["source", "target", "project_id"]; replacement = "Other project"
        case .targetObject: requestPath = ["source", "target", "object_id"]; replacement = "m-other"
        case .revision: requestPath = ["source", "revision"]; replacement = "other-revision"
        case .bindingID: requestPath = ["binding_id"]; replacement = "other-binding"
        case .account: requestPath = ["account"]; replacement = "other-folder-account"
        case .profile: requestPath = ["profile"]; replacement = "other-profile"
        case .directory: requestPath = ["directory"]; replacement = "/tmp/other-markdown-review"
        case .operation: requestPath = ["operation"]; replacement = "edit"
        case .visibility: requestPath = ["source", "visibility"]; replacement = "public"
        case .acknowledged: requestPath = ["acknowledged"]; replacement = false
        default: requestPath = nil; replacement = ""
        }
        if let requestPath {
            Self.replace(&captured, path: requestPath, value: replacement)
            // Rebuild a coherent returned plan. Matching its own request is
            // insufficient; it must match the original stdin capture too.
            return try LocalMarkdownReviewFixture.preview(request: Self.json(captured))
        }
        return try LocalMarkdownReviewFixture.preview(request: request) { envelope in
            let base = ["local_markdown_plan"]
            switch self {
            case .provider:
                Self.replace(&envelope, path: base + ["preview", "connection", "provider"], value: "other_provider")
                Self.replace(&envelope, path: base + ["review", "audience", "provider"], value: "other_provider")
            case .audience:
                Self.replace(&envelope, path: base + ["review", "audience", "visibility"], value: "public")
            case .direction:
                Self.replace(&envelope, path: base + ["preview", "direction"], value: "push")
                Self.replace(&envelope, path: base + ["review", "direction"], value: "push")
            case .authority:
                Self.replace(&envelope, path: base + ["preview", "authority"], value: "external_primary")
                Self.replace(&envelope, path: base + ["review", "authority"], value: "external_primary")
            case .retention:
                Self.replace(&envelope, path: base + ["review", "retention", "provider"], value: "provider_managed")
            case .missingEvidence:
                Self.replace(&envelope, path: base + ["preview", "connection"], value: NSNull())
            default: break
            }
        }
    }

    static func object(_ json: String) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: Data(json.utf8)) as? [String: Any])
    }

    static func json(_ object: [String: Any]) throws -> String {
        String(decoding: try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys]), as: UTF8.self)
    }

    static func replace(_ object: inout [String: Any], path: [String], value: Any) {
        guard let key = path.first else { return }
        if path.count == 1 { object[key] = value; return }
        var child = object[key] as? [String: Any] ?? [:]
        replace(&child, path: Array(path.dropFirst()), value: value)
        object[key] = child
    }
}

private enum MarkdownPreviewResponse: Sendable {
    case valid, failure, invalid, denied, blocked, held
    case mismatch(MarkdownPreviewMutation)
}

private enum MarkdownApplyResponse: Sendable {
    case confirmed, failure, unconfirmed, held
}

private actor ExactMarkdownReviewRunner {
    struct SyncCall: Sendable {
        let arguments: [String]
        let stdin: String?
    }

    private var localResponse: String
    private var holdLocalSave: Bool
    private var previews: [MarkdownPreviewResponse]
    private var applies: [MarkdownApplyResponse]
    private(set) var localCalls: [[String]] = []
    private(set) var syncCalls: [SyncCall] = []
    private var continuation: CheckedContinuation<CommandemExec.Result, Never>?
    private var heldResult: CommandemExec.Result?
    private var releaseRequested = false
    var waiting: Bool { continuation != nil }

    init(localResponse: String, previews: [MarkdownPreviewResponse], applies: [MarkdownApplyResponse],
         holdLocalSave: Bool) {
        self.localResponse = localResponse
        self.previews = previews
        self.applies = applies
        self.holdLocalSave = holdLocalSave
    }

    func local(_ arguments: [String]) async -> CommandemExec.Result {
        localCalls.append(arguments)
        if holdLocalSave {
            holdLocalSave = false
            return await hold(Self.result(true, output: localResponse))
        }
        return Self.result(true, output: localResponse)
    }

    func sync(_ arguments: [String], stdin: String?) async -> CommandemExec.Result {
        syncCalls.append(.init(arguments: arguments, stdin: stdin))
        guard let stdin else { return Self.result(false, stderr: "Missing captured stdin") }
        do {
            if arguments.contains("--preview-local-markdown") {
                guard !previews.isEmpty else { return Self.result(false, stderr: "Unexpected preview") }
                let response = previews.removeFirst()
                switch response {
                case .failure: return Self.result(false, stderr: "Preview unavailable")
                case .invalid: return Self.result(true, output: "{\"schema_version\":1,\"action\":\"preview\"}")
                case .mismatch(let mutation): return Self.result(true, output: try mutation.response(request: stdin))
                case .denied, .blocked:
                    let output = try LocalMarkdownReviewFixture.preview(request: stdin) { envelope in
                        MarkdownPreviewMutation.replace(&envelope,
                            path: ["local_markdown_plan", "review", "allowed"], value: false)
                        MarkdownPreviewMutation.replace(&envelope,
                            path: ["local_markdown_plan", "review", "denials"], value: ["Classification blocks outbound review."])
                        MarkdownPreviewMutation.replace(&envelope,
                            path: ["local_markdown_plan", "review", "decision", "decision"], value: "block")
                        MarkdownPreviewMutation.replace(&envelope,
                            path: ["local_markdown_plan", "review", "decision", "reason"], value: "Classification blocks outbound review.")
                        MarkdownPreviewMutation.replace(&envelope,
                            path: ["local_markdown_plan", "review", "decision", "finding_count"], value: 1)
                        MarkdownPreviewMutation.replace(&envelope,
                            path: ["local_markdown_plan", "review", "audit", "decision"], value: "block")
                        MarkdownPreviewMutation.replace(&envelope,
                            path: ["local_markdown_plan", "review", "audit", "finding_count"], value: 1)
                        if case .blocked = response {
                            MarkdownPreviewMutation.replace(&envelope,
                                path: ["local_markdown_plan", "preview", "blocked"], value: true)
                        }
                    }
                    return Self.result(true, output: output)
                case .valid: return Self.result(true, output: try LocalMarkdownReviewFixture.preview(request: stdin))
                case .held:
                    return await hold(Self.result(true, output: try LocalMarkdownReviewFixture.preview(request: stdin)))
                }
            }
            guard arguments.contains("--apply-local-markdown"), !applies.isEmpty else {
                return Self.result(false, stderr: "Unexpected apply")
            }
            let response = applies.removeFirst()
            if case .failure = response { return Self.result(false, stderr: "Delivery unavailable") }
            let plan = try MarkdownPreviewMutation.object(stdin)
            let request = try XCTUnwrap(plan["request"] as? [String: Any])
            let preview = try XCTUnwrap(plan["preview"] as? [String: Any])
            let review = try XCTUnwrap(plan["review"] as? [String: Any])
            let state: String
            if case .unconfirmed = response { state = "queued" } else { state = "done" }
            let output = try LocalMarkdownReviewFixture.approvedReceipt(
                bindingID: XCTUnwrap(request["binding_id"] as? String),
                previewDigest: XCTUnwrap(preview["digest"] as? String),
                reviewDigest: XCTUnwrap(review["digest"] as? String), state: state)
            if case .held = response {
                return await hold(Self.result(true, output: output))
            }
            return Self.result(true, output: output)
        } catch {
            return Self.result(false, stderr: "Test response construction failed: \(error.localizedDescription)")
        }
    }

    func release() {
        // A failed scheduling assertion must not leave the test suspended.
        guard continuation != nil else { releaseRequested = true; return }
        continuation?.resume(returning: heldResult ?? Self.result(false, stderr: "Missing held response"))
        continuation = nil
        heldResult = nil
    }

    func replaceLocalResponse(_ response: String) { localResponse = response }

    private func hold(_ result: CommandemExec.Result) async -> CommandemExec.Result {
        if releaseRequested { releaseRequested = false; return result }
        heldResult = result
        return await withCheckedContinuation { continuation = $0 }
    }

    private static func result(_ ok: Bool, output: String = "", stderr: String = "") -> CommandemExec.Result {
        .init(ok: ok, output: output, stderr: stderr, exitCode: ok ? 0 : 1)
    }
}

@MainActor
private struct MarkdownReviewModelHarness {
    static let body = "Exact reviewed body"
    let model: LocalCommentThreadModel
    let runner: ExactMarkdownReviewRunner
    let defaults: UserDefaults
    let suite: String
    let directory: URL
    let unrelated: [LocalCommentEntry]

    init(previews: [MarkdownPreviewResponse] = [.valid],
         applies: [MarkdownApplyResponse] = [.confirmed],
         mode: CommentDestinationMode = .localAndTracker,
         holdLocalSave: Bool = false, explicitlySelectMode: Bool = true,
         savedDestination: CommentDestinationResolution? = nil,
         commentBody: String? = nil) throws {
        let body = commentBody ?? Self.body
        suite = "LocalMarkdownReviewModelTests-\(UUID().uuidString)"
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("LocalMarkdownReviewModelTests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        unrelated = (1...2).map { index in
            LocalCommentEntry(id: "unrelated-\(index)", threadID: "thread-fixture", parentID: nil,
                revision: "revision-\(index)", body: "Keep unrelated comment \(index)",
                author: .init(kind: "human", id: "local-owner", displayName: nil),
                createdAt: "2026-10-05T12:00:00Z", editedAt: nil, tombstone: false)
        }
        let saved = LocalCommentEntry(id: "comment-reviewed", threadID: "thread-fixture", parentID: nil,
            revision: "revision-reviewed", body: body,
            author: .init(kind: "human", id: "local-owner", displayName: nil),
            createdAt: "2026-10-05T12:01:00Z", editedAt: nil, tombstone: false)
        let savedThread = LocalCommentThreadView(exists: true, comments: unrelated + [saved], revisions: [])
        let encodedThread = try JSONSerialization.jsonObject(with: JSONEncoder().encode(savedThread))
        var response: [String: Any] = ["local_comments": encodedThread]
        if let savedDestination {
            response["comment_destination"] = try JSONSerialization.jsonObject(with: JSONEncoder().encode(savedDestination))
        }
        let localResponse = String(decoding: try JSONSerialization.data(withJSONObject: response), as: UTF8.self)
        let runner = ExactMarkdownReviewRunner(localResponse: localResponse, previews: previews,
                                              applies: applies, holdLocalSave: holdLocalSave)
        self.runner = runner
        model = LocalCommentThreadModel(
            target: .init(kind: .mission, project: "Review fixture", objectID: "m-review-fixture", title: "Review"),
            commandemPath: nil, defaults: defaults, runner: { await runner.local($0) },
            syncRunner: { await runner.sync($0, stdin: $1) },
            preview: .init(exists: true, comments: unrelated, revisions: []),
            destinationPreview: .init(project: "Review fixture", mode: mode,
                source: "project", plan: .safeFallback(for: mode)),
            plansPreview: [.safeFallback(for: .localAndTracker), .safeFallback(for: .trackerOnly)])
        if explicitlySelectMode { model.selectDestination(mode) }
        model.draft = body
    }

    func cleanup() {
        defaults.removePersistentDomain(forName: suite)
        try? FileManager.default.removeItem(at: directory)
    }

    var draftKey: String { "commandem.local-comment-draft.\(model.target.id)" }
}

@MainActor
final class LocalMarkdownReviewModelTests: XCTestCase {
    func testLocalAndMirrorAcceptsExactCapturedPlanAndPreservesUnrelatedComments() async throws {
        let harness = try MarkdownReviewModelHarness()
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        await model.prepareLocalMarkdown(directory: harness.directory.path + "/./")
        let plan = try XCTUnwrap(model.pendingMarkdownPlan)
        XCTAssertNil(model.externalWriteError)
        XCTAssertEqual(model.draft, MarkdownReviewModelHarness.body)
        XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
        let raw = try MarkdownPreviewMutation.object(plan.rawPlan)
        let preview = try XCTUnwrap(raw["preview"] as? [String: Any])
        XCTAssertEqual(preview["authority"] as? String, "local_primary")
        XCTAssertEqual(preview["direction"] as? String, "both")
        XCTAssertEqual(plan.directory, harness.directory.standardizedFileURL.path)
        await model.applyLocalMarkdown()
        XCTAssertEqual(model.destinationStatus, "Written to Local Markdown")
        XCTAssertEqual(model.draft, "")
        XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
        XCTAssertEqual(model.comments.filter { $0.id == "comment-reviewed" }.count, 1)
        let calls = await harness.runner.syncCalls
        XCTAssertEqual(calls.count, 2)
        XCTAssertEqual(calls.last?.stdin, plan.rawPlan)
        XCTAssertTrue(calls.last?.arguments.contains(plan.approvalDigest) == true)
    }

    func testReturnedRequestAndAudienceMismatchesAreRejectedBeforeApply() async throws {
        for mutation in MarkdownPreviewMutation.allCases {
            let harness = try MarkdownReviewModelHarness(previews: [.mismatch(mutation)])
            defer { harness.cleanup() }
            let model = harness.model
            await model.submit()
            await model.prepareLocalMarkdown(directory: harness.directory.path)
            XCTAssertNil(model.pendingMarkdownPlan, mutation.rawValue)
            XCTAssertNotNil(model.externalWriteError, mutation.rawValue)
            XCTAssertEqual(model.draft, MarkdownReviewModelHarness.body, mutation.rawValue)
            XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated, mutation.rawValue)
            XCTAssertEqual(model.comments.filter { $0.id == "comment-reviewed" }.count, 1, mutation.rawValue)
            await model.applyLocalMarkdown()
            let calls = await harness.runner.syncCalls
            XCTAssertEqual(calls.count, 1, "\(mutation.rawValue): rejected evidence cannot reach Apply")
            XCTAssertTrue(calls.allSatisfy { $0.arguments.contains("--preview-local-markdown") }, mutation.rawValue)
        }
    }

    func testTrackerOnlyIsUnsupportedBeforeLocalSaveOrPreview() async throws {
        let harness = try MarkdownReviewModelHarness(mode: .trackerOnly)
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        await model.prepareLocalMarkdown(directory: harness.directory.path)
        await model.applyLocalMarkdown()
        XCTAssertEqual(model.comments, harness.unrelated)
        XCTAssertEqual(model.draft, MarkdownReviewModelHarness.body)
        XCTAssertNil(model.pendingMarkdownPlan)
        XCTAssertNotNil(model.externalWriteError)
        let localCalls = await harness.runner.localCalls
        let syncCalls = await harness.runner.syncCalls
        XCTAssertTrue(localCalls.isEmpty)
        XCTAssertTrue(syncCalls.isEmpty)
    }

    func testCancellationDuringPreviewCannotAdoptLateResponse() async throws {
        let harness = try MarkdownReviewModelHarness(previews: [.held])
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        let preparation = Task { await model.prepareLocalMarkdown(directory: harness.directory.path) }
        let waiting = await waitForHeld(harness.runner)
        XCTAssertTrue(waiting)
        model.dismissDestinationReview()
        model.draft = "New draft after cancellation"
        await harness.runner.release()
        await preparation.value
        XCTAssertNil(model.pendingDestinationReview)
        XCTAssertNil(model.pendingMarkdownPlan)
        XCTAssertNil(model.externalWriteError)
        XCTAssertEqual(model.draft, "New draft after cancellation")
        XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
        await model.applyLocalMarkdown()
        let calls = await harness.runner.syncCalls
        XCTAssertEqual(calls.count, 1)
    }

    func testCancellationDuringLocalSaveCachesCanonicalCommentForReopenedReview() async throws {
        let harness = try MarkdownReviewModelHarness(holdLocalSave: true)
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        let preparation = Task { await model.prepareLocalMarkdown(directory: harness.directory.path) }
        let waiting = await waitForHeld(harness.runner)
        XCTAssertTrue(waiting)
        model.dismissDestinationReview()
        await harness.runner.release()
        await preparation.value
        XCTAssertNil(model.pendingDestinationReview)
        XCTAssertNil(model.pendingMarkdownPlan)
        XCTAssertEqual(model.comments.filter { $0.id == "comment-reviewed" }.count, 1)
        await model.submit()
        await model.prepareLocalMarkdown(directory: harness.directory.path)
        XCTAssertNotNil(model.pendingMarkdownPlan)
        let localCalls = await harness.runner.localCalls
        let syncCalls = await harness.runner.syncCalls
        XCTAssertEqual(localCalls.count, 1, "A confirmed local save survives cancellation and must not be repeated.")
        XCTAssertEqual(syncCalls.count, 1, "Only the reopened review may preview the saved source.")
        XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
    }

    func testCanceledNFCSaveCannotBeReusedForReopenedNFDBody() async throws {
        let nfc = "caf\u{00E9}"
        let nfd = "cafe\u{0301}"
        XCTAssertEqual(nfc, nfd, "Swift considers these canonically equivalent strings equal.")
        XCTAssertNotEqual(Array(nfc.utf8), Array(nfd.utf8), "The reviewed bytes differ.")
        let harness = try MarkdownReviewModelHarness(holdLocalSave: true, commentBody: nfc)
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        let preparation = Task { await model.prepareLocalMarkdown(directory: harness.directory.path) }
        let waiting = await waitForHeld(harness.runner)
        XCTAssertTrue(waiting)
        model.dismissDestinationReview()
        await harness.runner.release()
        await preparation.value
        XCTAssertNil(model.pendingMarkdownPlan)
        let nfcComment = try XCTUnwrap(model.comments.first(where: { $0.id == "comment-reviewed" }))
        XCTAssertEqual(Array(nfcComment.body.utf8), Array(nfc.utf8))

        var nfdComment = nfcComment
        nfdComment.id = "comment-reviewed-nfd"
        nfdComment.revision = "revision-reviewed-nfd"
        nfdComment.body = nfd
        let thread = LocalCommentThreadView(exists: true, comments: model.comments + [nfdComment], revisions: [])
        let encoded = try JSONSerialization.jsonObject(with: JSONEncoder().encode(thread))
        let response = String(decoding: try JSONSerialization.data(withJSONObject: ["local_comments": encoded]), as: UTF8.self)
        await harness.runner.replaceLocalResponse(response)
        model.draft = nfd
        await model.submit()
        await model.prepareLocalMarkdown(directory: harness.directory.path)

        let plan = try XCTUnwrap(model.pendingMarkdownPlan)
        XCTAssertNil(model.externalWriteError)
        let raw = try MarkdownPreviewMutation.object(plan.rawPlan)
        let request = try XCTUnwrap(raw["request"] as? [String: Any])
        let source = try XCTUnwrap(request["source"] as? [String: Any])
        XCTAssertEqual(source["id"] as? String, nfdComment.id)
        let body = try XCTUnwrap(source["body"] as? String)
        XCTAssertEqual(Array(body.utf8), Array(nfd.utf8), "The reopened review must send NFD bytes, not reuse the NFC source.")
        let localCalls = await harness.runner.localCalls
        XCTAssertEqual(localCalls.count, 2, "Different UTF-8 bodies require a distinct canonical save.")
        let lastLocalCall = try XCTUnwrap(localCalls.last)
        let addIndex = try XCTUnwrap(lastLocalCall.firstIndex(of: "--add"))
        XCTAssertEqual(Array(lastLocalCall[addIndex + 1].utf8), Array(nfd.utf8))
        let syncCalls = await harness.runner.syncCalls
        XCTAssertEqual(syncCalls.count, 1, "The canceled NFC review must never preview.")
        let captured = try MarkdownPreviewMutation.object(try XCTUnwrap(syncCalls.first?.stdin))
        let capturedSource = try XCTUnwrap(captured["source"] as? [String: Any])
        XCTAssertEqual(Array(try XCTUnwrap(capturedSource["body"] as? String).utf8), Array(nfd.utf8))
        XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
        let retainedNFC = try XCTUnwrap(model.comments.first(where: { $0.id == nfcComment.id }))
        XCTAssertEqual(Array(retainedNFC.body.utf8), Array(nfc.utf8))
        XCTAssertEqual(model.comments.filter { $0.id == nfdComment.id }.count, 1)
    }

    func testResolvedDefaultChangeDuringLocalSaveInvalidatesReviewBeforePreview() async throws {
        let harness = try MarkdownReviewModelHarness(holdLocalSave: true, explicitlySelectMode: false,
            savedDestination: .init(project: "Review fixture", mode: .localOnly,
                                    source: "global", plan: .safeLocal))
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        let preparation = Task { await model.prepareLocalMarkdown(directory: harness.directory.path) }
        let waiting = await waitForHeld(harness.runner)
        XCTAssertTrue(waiting)
        await harness.runner.release()
        await preparation.value
        XCTAssertEqual(model.destinationMode, .localOnly)
        XCTAssertNil(model.pendingDestinationReview)
        XCTAssertNil(model.pendingMarkdownPlan)
        let syncCalls = await harness.runner.syncCalls
        XCTAssertTrue(syncCalls.isEmpty, "The resolved default changed while saving; the old mirror intent is stale.")
        XCTAssertEqual(model.comments.filter { $0.id == "comment-reviewed" }.count, 1)
        XCTAssertEqual(model.draft, MarkdownReviewModelHarness.body)
        XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
    }

    func testLaterDestinationIntentInvalidatesHeldPreview() async throws {
        let harness = try MarkdownReviewModelHarness(previews: [.held])
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        let preparation = Task { await model.prepareLocalMarkdown(directory: harness.directory.path) }
        let waiting = await waitForHeld(harness.runner)
        XCTAssertTrue(waiting)
        model.selectDestination(.localOnly)
        await harness.runner.release()
        await preparation.value
        XCTAssertEqual(model.destinationMode, .localOnly)
        XCTAssertNil(model.pendingDestinationReview)
        XCTAssertNil(model.pendingMarkdownPlan)
        XCTAssertEqual(model.draft, MarkdownReviewModelHarness.body)
        await model.applyLocalMarkdown()
        let calls = await harness.runner.syncCalls
        XCTAssertEqual(calls.count, 1)
    }

    func testPreparingTwiceUsesOneLocalSaveAndOnePreview() async throws {
        let harness = try MarkdownReviewModelHarness(previews: [.held])
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        let preparation = Task { await model.prepareLocalMarkdown(directory: harness.directory.path) }
        let waiting = await waitForHeld(harness.runner)
        XCTAssertTrue(waiting)
        await model.prepareLocalMarkdown(directory: harness.directory.path + "/other")
        await model.submit()
        await model.applyLocalMarkdown()
        await harness.runner.release()
        await preparation.value
        XCTAssertNotNil(model.pendingMarkdownPlan)
        let localCalls = await harness.runner.localCalls
        let syncCalls = await harness.runner.syncCalls
        XCTAssertEqual(localCalls.count, 1)
        XCTAssertEqual(syncCalls.count, 1)
        XCTAssertEqual(model.comments.filter { $0.id == "comment-reviewed" }.count, 1)
    }

    func testFailedOrInvalidReplacementPreviewCannotLeaveOldApprovedPlan() async throws {
        let replacements: [MarkdownPreviewResponse] = [.failure, .invalid, .mismatch(.body), .denied]
        for replacement in replacements {
            let harness = try MarkdownReviewModelHarness(previews: [.valid, replacement])
            defer { harness.cleanup() }
            let model = harness.model
            await model.submit()
            await model.prepareLocalMarkdown(directory: harness.directory.path)
            XCTAssertNotNil(model.pendingMarkdownPlan)
            await model.prepareLocalMarkdown(directory: harness.directory.path)
            XCTAssertNil(model.pendingMarkdownPlan)
            XCTAssertNotNil(model.externalWriteError)
            await model.applyLocalMarkdown()
            let calls = await harness.runner.syncCalls
            XCTAssertEqual(calls.count, 2, "The obsolete approval cannot be replayed after a failed new review.")
            let localCalls = await harness.runner.localCalls
            XCTAssertEqual(localCalls.count, 1)
            XCTAssertEqual(model.draft, MarkdownReviewModelHarness.body)
            XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
        }
    }

    func testExactRetryReusesBytesAndDigestsWithoutDuplicatingLocalComment() async throws {
        let harness = try MarkdownReviewModelHarness(previews: [.failure, .valid],
                                                     applies: [.failure, .unconfirmed, .confirmed])
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        await model.prepareLocalMarkdown(directory: harness.directory.path)
        XCTAssertNil(model.pendingMarkdownPlan)
        await model.prepareLocalMarkdown(directory: harness.directory.path)
        let plan = try XCTUnwrap(model.pendingMarkdownPlan)
        for _ in 0..<2 {
            await model.applyLocalMarkdown()
            XCTAssertEqual(model.pendingMarkdownPlan, plan)
            XCTAssertNotNil(model.externalWriteError)
            XCTAssertEqual(model.draft, MarkdownReviewModelHarness.body)
        }
        await model.applyLocalMarkdown()
        XCTAssertNil(model.pendingMarkdownPlan)
        XCTAssertNil(model.pendingDestinationReview)
        XCTAssertNil(model.externalWriteError)
        XCTAssertEqual(model.draft, "")
        let calls = await harness.runner.syncCalls
        let writes = calls.filter { $0.arguments.contains("--apply-local-markdown") }
        XCTAssertEqual(writes.count, 3)
        XCTAssertEqual(writes.map { $0.stdin ?? "Missing applied plan" }, Array(repeating: plan.rawPlan, count: 3))
        XCTAssertTrue(writes.allSatisfy { $0.arguments.contains(plan.approvalDigest) })
        let previews = calls.filter { $0.arguments.contains("--preview-local-markdown") }
        let firstPreview = try XCTUnwrap(previews.first)
        let payload = try XCTUnwrap(firstPreview.stdin)
        XCTAssertEqual(previews.map { $0.stdin ?? "Missing preview request" }, Array(repeating: payload, count: 2))
        let localCalls = await harness.runner.localCalls
        XCTAssertEqual(localCalls.count, 1)
        XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
        XCTAssertEqual(model.comments.filter { $0.id == "comment-reviewed" }.count, 1)
    }

    func testPrivacyDenialsAndBlockedProjectionNeverReachApply() async throws {
        let responses: [MarkdownPreviewResponse] = [.denied, .blocked]
        for response in responses {
            let harness = try MarkdownReviewModelHarness(previews: [response])
            defer { harness.cleanup() }
            let model = harness.model
            await model.submit()
            await model.prepareLocalMarkdown(directory: harness.directory.path)
            XCTAssertNil(model.pendingMarkdownPlan)
            XCTAssertNotNil(model.externalWriteError)
            if case .denied = response {
                XCTAssertTrue(model.externalWriteError?.contains("Classification blocks outbound review.") == true)
            }
            await model.applyLocalMarkdown()
            let calls = await harness.runner.syncCalls
            XCTAssertEqual(calls.count, 1)
            XCTAssertEqual(model.draft, MarkdownReviewModelHarness.body)
            XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
        }
    }

    func testSuccessfulEarlierReviewPreservesNewerDraftAndItsPersistedValue() async throws {
        let harness = try MarkdownReviewModelHarness()
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        await model.prepareLocalMarkdown(directory: harness.directory.path)
        let plan = try XCTUnwrap(model.pendingMarkdownPlan)
        model.draft = "New thought after reviewing earlier comment"
        await model.applyLocalMarkdown()
        XCTAssertEqual(model.destinationStatus, "Written to Local Markdown")
        XCTAssertEqual(model.draft, "New thought after reviewing earlier comment")
        XCTAssertEqual(harness.defaults.string(forKey: harness.draftKey), model.draft)
        XCTAssertNil(model.pendingMarkdownPlan)
        let calls = await harness.runner.syncCalls
        XCTAssertEqual(calls.last?.stdin, plan.rawPlan)
        XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
    }

    func testWhitespaceOnlyDraftEditSurvivesEarlierReviewedSuccess() async throws {
        let harness = try MarkdownReviewModelHarness()
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        await model.prepareLocalMarkdown(directory: harness.directory.path)
        let revisedDraft = MarkdownReviewModelHarness.body + " \n\t"
        model.draft = revisedDraft
        await model.applyLocalMarkdown()
        XCTAssertEqual(model.destinationStatus, "Written to Local Markdown")
        XCTAssertEqual(model.draft, revisedDraft, "Equal trimmed bodies do not establish that the raw composer draft is unchanged.")
        XCTAssertEqual(harness.defaults.string(forKey: harness.draftKey), revisedDraft)
    }

    func testNFDDraftSurvivesConfirmedApplyOfCapturedNFCBytes() async throws {
        let nfc = "caf\u{00E9}"
        let nfd = "cafe\u{0301}"
        XCTAssertEqual(nfc, nfd, "Swift String equality cannot prove exact UTF-8 draft identity.")
        XCTAssertNotEqual(Array(nfc.utf8), Array(nfd.utf8))
        let harness = try MarkdownReviewModelHarness(commentBody: nfc)
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        await model.prepareLocalMarkdown(directory: harness.directory.path)
        let plan = try XCTUnwrap(model.pendingMarkdownPlan)
        model.draft = nfd
        await model.applyLocalMarkdown()

        XCTAssertEqual(model.destinationStatus, "Written to Local Markdown")
        XCTAssertNil(model.pendingMarkdownPlan)
        XCTAssertEqual(Array(model.draft.utf8), Array(nfd.utf8), "Confirmed NFC delivery must preserve the newer NFD draft bytes.")
        let persistedDraft = try XCTUnwrap(harness.defaults.string(forKey: harness.draftKey))
        XCTAssertEqual(Array(persistedDraft.utf8), Array(nfd.utf8))
        let calls = await harness.runner.syncCalls
        let applied = try XCTUnwrap(calls.last?.stdin)
        XCTAssertEqual(Array(applied.utf8), Array(plan.rawPlan.utf8))
        let raw = try MarkdownPreviewMutation.object(applied)
        let request = try XCTUnwrap(raw["request"] as? [String: Any])
        let source = try XCTUnwrap(request["source"] as? [String: Any])
        XCTAssertEqual(Array(try XCTUnwrap(source["body"] as? String).utf8), Array(nfc.utf8))
        XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
    }

    func testChangedCanonicalSourceRefusesStaleApplyAndNewReviewRecapturesRevision() async throws {
        let harness = try MarkdownReviewModelHarness(previews: [.valid, .valid])
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        await model.prepareLocalMarkdown(directory: harness.directory.path)
        XCTAssertNotNil(model.pendingMarkdownPlan)
        var revisedComments = model.comments
        let index = try XCTUnwrap(revisedComments.firstIndex(where: { $0.id == "comment-reviewed" }))
        revisedComments[index].revision = "revision-after-local-edit"
        let thread = LocalCommentThreadView(exists: true, comments: revisedComments, revisions: [])
        let encoded = try JSONSerialization.jsonObject(with: JSONEncoder().encode(thread))
        let response = String(decoding: try JSONSerialization.data(withJSONObject: ["local_comments": encoded]), as: UTF8.self)
        await harness.runner.replaceLocalResponse(response)
        model.beginEdit("comment-reviewed")
        await model.submit()
        await model.applyLocalMarkdown()
        let beforeNewReview = await harness.runner.syncCalls
        XCTAssertEqual(beforeNewReview.count, 1, "A prepared source revision cannot authorize a later canonical revision.")
        model.draft = MarkdownReviewModelHarness.body
        await model.submit()
        await model.prepareLocalMarkdown(directory: harness.directory.path)
        let plan = try XCTUnwrap(model.pendingMarkdownPlan)
        let raw = try MarkdownPreviewMutation.object(plan.rawPlan)
        let request = try XCTUnwrap(raw["request"] as? [String: Any])
        let source = try XCTUnwrap(request["source"] as? [String: Any])
        XCTAssertEqual(source["revision"] as? String, "revision-after-local-edit")
        let localCalls = await harness.runner.localCalls
        XCTAssertEqual(localCalls.count, 2, "One initial save and one edit suffice; recapturing the existing source adds no duplicate.")
        XCTAssertEqual(model.comments.filter { $0.id == "comment-reviewed" }.count, 1)
        XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
    }

    func testCancellationDuringApplyCannotClearNewDraftWhenLateReceiptArrives() async throws {
        let harness = try MarkdownReviewModelHarness(applies: [.held])
        defer { harness.cleanup() }
        let model = harness.model
        await model.submit()
        await model.prepareLocalMarkdown(directory: harness.directory.path)
        let delivery = Task { await model.applyLocalMarkdown() }
        let waiting = await waitForHeld(harness.runner)
        XCTAssertTrue(waiting)
        model.dismissDestinationReview()
        model.draft = "New draft after canceled delivery review"
        await harness.runner.release()
        await delivery.value
        XCTAssertEqual(model.draft, "New draft after canceled delivery review")
        XCTAssertEqual(harness.defaults.string(forKey: harness.draftKey), model.draft)
        XCTAssertNil(model.pendingDestinationReview)
        XCTAssertNil(model.pendingMarkdownPlan)
        XCTAssertNotEqual(model.destinationStatus, "Written to Local Markdown")
        XCTAssertEqual(Array(model.comments.prefix(2)), harness.unrelated)
    }

    private func waitForHeld(_ runner: ExactMarkdownReviewRunner) async -> Bool {
        for _ in 0..<1000 {
            if await runner.waiting { return true }
            await Task.yield()
        }
        return await runner.waiting
    }
}

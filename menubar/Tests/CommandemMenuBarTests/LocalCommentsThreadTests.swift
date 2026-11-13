import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class LocalCommentsThreadTests: XCTestCase {
    actor ResultQueue {
        private var results: [CommandemExec.Result]
        private(set) var calls: [[String]] = []

        init(_ results: [CommandemExec.Result]) { self.results = results }

        func run(_ args: [String]) -> CommandemExec.Result {
            calls.append(args)
            guard !results.isEmpty else {
                return .init(ok: false, output: "", stderr: "unexpected call", exitCode: 1)
            }
            return results.removeFirst()
        }
    }

    actor SyncResultQueue {
        private var results: [CommandemExec.Result]
        private(set) var calls: [([String], String?)] = []

        init(_ results: [CommandemExec.Result]) { self.results = results }

        func run(_ args: [String], stdin: String?) -> CommandemExec.Result {
            calls.append((args, stdin))
            guard !results.isEmpty else {
                return .init(ok: false, output: "", stderr: "unexpected sync call", exitCode: 1)
            }
            let result = results.removeFirst()
            // The old fixture used a fixed binding even though the model
            // captures a generated one. Echo the actual request into a complete
            // wire plan; explicit malformed result overrides stay malformed.
            if result.ok, args.contains("--preview-local-markdown"),
               result.output == LocalCommentsThreadTests.markdownPreview,
               let stdin, let response = try? LocalMarkdownReviewFixture.preview(request: stdin) {
                return .init(ok: true, output: response, stderr: "", exitCode: 0)
            }
            if result.ok, args.contains("--apply-local-markdown"), let stdin,
               let plan = try? JSONSerialization.jsonObject(with: Data(stdin.utf8)) as? [String: Any],
               let request = plan["request"] as? [String: Any],
               let binding = request["binding_id"] as? String,
               var root = try? JSONSerialization.jsonObject(with: Data(result.output.utf8)) as? [String: Any],
               var receipt = root["local_markdown_write"] as? [String: Any],
               receipt["binding_id"] as? String == "binding-test" {
                receipt["binding_id"] = binding
                root["local_markdown_write"] = receipt
                if let bytes = try? JSONSerialization.data(withJSONObject: root) {
                    return .init(ok: true, output: String(decoding: bytes, as: UTF8.self), stderr: "", exitCode: 0)
                }
            }
            return result
        }
    }

    actor HeldRefresh {
        private let initial: String
        private var pending: CheckedContinuation<CommandemExec.Result, Never>?
        private(set) var calls = 0
        var waiting: Bool { pending != nil }
        init(initial: String) { self.initial = initial }
        func run(_ args: [String]) async -> CommandemExec.Result {
            calls += 1
            if calls == 1 { return .init(ok: true, output: initial, stderr: "", exitCode: 0) }
            return await withCheckedContinuation { pending = $0 }
        }
        func fail() {
            pending?.resume(returning: .init(ok: false, output: "", stderr: "read failed", exitCode: 1))
            pending = nil
        }
    }

    nonisolated private static func result(_ ok: Bool, output: String = "",
                                           stderr: String = "") -> CommandemExec.Result {
        .init(ok: ok, output: output, stderr: stderr, exitCode: ok ? 0 : 1)
    }

    nonisolated private static let oneComment = """
    {"local_comments":{"exists":true,"comments":[{
      "id":"comment-1","thread_id":"thread-1","revision":"revision-1",
      "body":"Keep this local","author":{"kind":"human","id":"local-owner"},
      "created_at":"2026-09-28T02:00:00Z","tombstone":false
    }],"revisions":[]}}
    """

    nonisolated private static let mirroredComment = """
    {"local_comments":{"exists":true,"comments":[{
      "id":"comment-mirror","thread_id":"thread-1","revision":"revision-mirror",
      "body":"Mirror this exact body","author":{"kind":"human","id":"local-owner"},
      "created_at":"2026-09-29T15:00:00Z","tombstone":false
    }],"revisions":[]}}
    """

    nonisolated private static let markdownRequest = """
    {"schema_version":1,"binding_id":"binding-test","account":"local-folder",
        "profile":"shared","directory":"/tmp/shared","source":{"kind":"comment",
          "id":"comment-mirror","target":{"kind":"mission","project_id":"Demo","object_id":"m-12345678"},
          "revision":"revision-mirror","body":"Mirror this exact body","visibility":"project",
          "provenance":{"origin":"local"}},"operation":"create","acknowledged":true}
    """

    nonisolated private static let markdownPreview = try! LocalMarkdownReviewFixture.preview(request: markdownRequest)

    nonisolated private static func markdownWrite(_ overrides: [String: Any] = [:],
                                                  envelopeOverrides: [String: Any] = [:]) -> String {
        var write: [String: Any] = [
            "schema_version": 1, "operation_id": "operation-test", "binding_id": "binding-test",
            "state": "done", "preview_digest": LocalMarkdownReviewFixture.previewDigest,
            "review_digest": LocalMarkdownReviewFixture.reviewDigest,
            "remote_id": "comment-mirror.md", "remote_revision": "revision-written", "created": true,
        ]
        write.merge(overrides) { _, replacement in replacement }
        var root: [String: Any] = ["schema_version": 1, "action": "apply", "local_markdown_write": write]
        root.merge(envelopeOverrides) { _, replacement in replacement }
        return String(decoding: try! JSONSerialization.data(withJSONObject: root), as: UTF8.self)
    }

    func testTargetsUseStableIdentitiesAndProjectNeedsNoSyntheticSelector() {
        let project = LocalCommentTarget(kind: .project, project: "Demo",
                                         objectID: "Demo", title: "Demo")
        let campaign = LocalCommentTarget(kind: .campaign, project: "Demo",
                                          objectID: "m-campaign", title: "Release")
        let mission = LocalCommentTarget(kind: .mission, project: "Demo",
                                         objectID: "m-mission", title: "Audit")
        XCTAssertEqual(project.targetArguments, [])
        XCTAssertEqual(campaign.targetArguments, ["--campaign-id", "m-campaign"])
        XCTAssertEqual(mission.targetArguments, ["--mission-id", "m-mission"])
        XCTAssertNotEqual(campaign.id, mission.id)
    }

    func testBatchCountProjectionIsContentFreeAndKeyedByKindAndIdentity() throws {
        let data = Data("""
        {"local_comment_counts":[
          {"target":{"kind":"project","project_id":"Demo","object_id":"Demo"},"count":2},
          {"target":{"kind":"campaign","project_id":"Demo","object_id":"m-c"},"count":3},
          {"target":{"kind":"mission","project_id":"Demo","object_id":"m-m"},"count":4}
        ],"recovery":{"quarantined":false}}
        """.utf8)
        let index = try LocalCommentCountIndex(data: data)
        XCTAssertEqual(index[.init(kind: .project, project: "Demo", objectID: "Demo", title: "Demo")], 2)
        XCTAssertEqual(index[.init(kind: .campaign, project: "Demo", objectID: "m-c", title: "C")], 3)
        XCTAssertEqual(index[.init(kind: .mission, project: "Demo", objectID: "m-m", title: "M")], 4)
        XCTAssertFalse(String(decoding: data, as: UTF8.self).contains("body"))
    }

    func testFailedOptimisticAddRestoresExactHistoryDraftAndCount() async {
        let queue = ResultQueue([
            Self.result(true, output: Self.oneComment),
            Self.result(false, stderr: "native store write refused"),
        ])
        let suite = "LocalCommentsThreadTests-\(UUID().uuidString)"
        let defaults = try! XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let target = LocalCommentTarget(kind: .mission, project: "Demo",
                                        objectID: "m-12345678", title: "Audit")
        var counts: [Int] = []
        let model = LocalCommentThreadModel(
            target: target, commandemPath: nil, defaults: defaults,
            runner: { await queue.run($0) }, onCountChange: { counts.append($0) })

        await model.load()
        model.draft = "new local evidence"
        await model.submit()

        XCTAssertEqual(model.comments.map(\.body), ["Keep this local"])
        XCTAssertEqual(model.draft, "new local evidence")
        XCTAssertEqual(model.error, "native store write refused")
        XCTAssertEqual(counts, [1, 2, 1], "paint optimistic count, then restore exact count")
        XCTAssertEqual(defaults.string(forKey: "commandem.local-comment-draft.\(target.id)"),
                       "new local evidence")
        let calls = await queue.calls
        XCTAssertEqual(calls, [
            ["comment", "thread", "Demo", "--mission-id", "m-12345678", "--json"],
            ["comment", "thread", "Demo", "--mission-id", "m-12345678", "--json",
             "--add", "new local evidence"],
        ])
    }

    func testDocumentKeepsHistoryAndExposesDistinctEditDeleteActions() {
        let entry = LocalCommentEntry(
            id: "comment-1", threadID: "thread-1", parentID: nil,
            revision: "revision-1", body: "Release evidence",
            author: .init(kind: "human", id: "local-owner", displayName: nil),
            createdAt: "2026-09-28T02:00:00Z", editedAt: nil, tombstone: false)
        let deleted = LocalCommentEntry(
            id: "comment-2", threadID: "thread-1", parentID: nil,
            revision: "revision-2", body: "", author: entry.author,
            createdAt: entry.createdAt, editedAt: nil, tombstone: true)
        let document = LocalCommentThreadDocument.render([entry, deleted])
        XCTAssertTrue(document.string.contains("Release evidence"))
        XCTAssertTrue(document.string.contains("Edit"))
        XCTAssertTrue(document.string.contains("Delete"))
        XCTAssertTrue(document.string.contains("Deleted comment"))
        var links: [String] = []
        document.enumerateAttribute(.link, in: NSRange(location: 0, length: document.length)) {
            value, _, _ in
            if let url = value as? URL { links.append(url.absoluteString) }
        }
        XCTAssertEqual(Set(links), [
            "commandem://local-comment-edit/comment-1",
            "commandem://local-comment-delete/comment-1",
            "commandem://local-comment-saved-delivery/comment-1",
        ])
    }

    func testDocumentShowsCanonicalAuthorTimeAndReplyContext() {
        let parent = LocalCommentEntry(
            id: "comment-parent", threadID: "thread-1", parentID: nil,
            revision: "revision-parent", body: "Review the release criteria.",
            author: .init(kind: "human", id: "local-owner", displayName: "Reviewer"),
            createdAt: "2026-09-28T02:00:00Z", editedAt: nil, tombstone: false)
        let reply = LocalCommentEntry(
            id: "comment-reply", threadID: "thread-1", parentID: parent.id,
            revision: "revision-reply", body: "The evidence is attached to the Mission.",
            author: .init(kind: "agent", id: "agent-fixture", displayName: "Assistant"),
            createdAt: "2026-09-28T02:01:00Z", editedAt: nil, tombstone: false)
        let text = LocalCommentThreadDocument.render([parent, reply]).string
        XCTAssertTrue(text.contains("Reviewer (Human)"))
        XCTAssertTrue(text.contains("Assistant (Agent)"))
        XCTAssertTrue(text.contains("2026-09-28T02:01:00Z"))
        XCTAssertTrue(text.contains("Reply to Reviewer (Human)"))
    }

    func testFailedReadOnlyRefreshPreservesDraftHistoryAndNeverReplaysMutation() async {
        let queue = ResultQueue([
            Self.result(true, output: Self.oneComment),
            Self.result(false, stderr: "untrusted subprocess diagnostic"),
            Self.result(true, output: Self.oneComment),
        ])
        let suite = "LocalCommentsThreadTests-refresh-\(UUID().uuidString)"
        let defaults = try! XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let target = LocalCommentTarget.project("Demo")
        let model = LocalCommentThreadModel(target: target, commandemPath: nil,
                                            defaults: defaults,
                                            runner: { await queue.run($0) })
        await model.load()
        model.draft = "Keep this exact unsent draft"
        await model.load()
        XCTAssertEqual(model.comments.map(\.body), ["Keep this local"])
        XCTAssertEqual(model.draft, "Keep this exact unsent draft")
        XCTAssertEqual(model.error,
                       "Could not refresh comments. Your draft and previously loaded comments are kept.")
        await model.load()
        XCTAssertNil(model.error)
        XCTAssertEqual(model.draft, "Keep this exact unsent draft")
        let calls = await queue.calls
        XCTAssertEqual(calls, Array(repeating: ["comment", "thread", "Demo", "--json"], count: 3))
    }

    func testFailedInitialLoadIsUnavailableUntilAConfirmedEmptyThreadArrives() async {
        let queue = ResultQueue([
            Self.result(false, stderr: "untrusted provider detail"),
            Self.result(true, output: "{\"local_comments\":{\"exists\":false,\"comments\":[],\"revisions\":[]}}"),
        ])
        let suite = "LocalCommentsThreadTests-empty-\(UUID().uuidString)"
        let defaults = try! XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = LocalCommentThreadModel(target: .project("Demo"), commandemPath: nil,
                                            defaults: defaults,
                                            runner: { await queue.run($0) })
        model.draft = "Unsent evidence"
        await model.load()
        XCTAssertTrue(model.unavailable)
        XCTAssertFalse(model.hasLoaded)
        XCTAssertFalse(model.loading)
        XCTAssertEqual(model.draft, "Unsent evidence")
        XCTAssertFalse(model.error?.contains("untrusted provider detail") ?? true)
        await model.load()
        XCTAssertFalse(model.unavailable)
        XCTAssertTrue(model.hasLoaded)
        XCTAssertTrue(model.comments.isEmpty)
        XCTAssertNil(model.error)
        XCTAssertEqual(model.draft, "Unsent evidence")
    }

    func testDocumentDisclosesDeletedAndUnloadedParentsWithoutInventingIdentity() {
        let author = LocalCommentAuthor(kind: "unexpected-kind", id: "opaque", displayName: nil)
        let deleted = LocalCommentEntry(id: "deleted", threadID: "thread", parentID: nil,
                                        revision: "r1", body: "", author: author,
                                        createdAt: "", editedAt: nil, tombstone: true)
        let reply = LocalCommentEntry(id: "reply", threadID: "thread", parentID: "deleted",
                                      revision: "r2", body: "Retain the decision.", author: author,
                                      createdAt: "", editedAt: nil, tombstone: false)
        var missing = reply
        missing.id = "missing-reply"
        missing.parentID = "not-loaded"
        let document = LocalCommentThreadDocument.render([deleted, reply, missing])
        XCTAssertTrue(document.string.contains("Unknown author · Time unavailable"))
        XCTAssertTrue(document.string.contains("Reply to a deleted comment"))
        XCTAssertTrue(document.string.contains("Reply to an earlier comment (not loaded)"))
        XCTAssertFalse(document.string.contains("opaque"))
        XCTAssertFalse(document.string.contains("unexpected-kind"))
        // Duplicate old ids must not crash the presentation's first-id index.
        _ = LocalCommentThreadDocument.render([deleted, deleted, reply])
    }

    func testAuthorMetadataIsBoundedBeforeWhitespaceNormalizationAndMarksTruncation() {
        let hostile = LocalCommentAuthor(kind: "agent", id: "unused",
                                         displayName: "Assistant\n\t" + String(repeating: "x", count: 100_000))
        let label = LocalCommentThreadDocument.authorLabel(hostile)
        XCTAssertLessThanOrEqual(label.count, 89)
        XCTAssertFalse(label.contains("\n"))
        XCTAssertFalse(label.contains("\t"))
        XCTAssertTrue(label.hasSuffix("… (Agent)"))
        XCTAssertEqual(LocalCommentThreadDocument.authorLabel(
            .init(kind: "provider_user", id: "id", displayName: "Reviewer")),
                       "Reviewer (Provider user)")
    }

    func testOneHugeCombiningGraphemeCannotBypassTheMetadataBudget() {
        let author = LocalCommentAuthor(kind: "agent", id: "unused",
                                        displayName: "A" + String(repeating: "\u{301}", count: 100_000))
        let label = LocalCommentThreadDocument.authorLabel(author)
        XCTAssertLessThanOrEqual(label.utf8.count, 330)
        XCTAssertTrue(label.hasSuffix("… (Agent)"))
    }

    func testPreviewFailureDoesNotReadUserStateOrInvokeRunner() async {
        let queue = ResultQueue([])
        let suite = "LocalCommentsThreadTests-preview-\(UUID().uuidString)"
        let defaults = try! XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = LocalCommentThreadModel(target: .project("Fixture"), commandemPath: nil,
                                            defaults: defaults, runner: { await queue.run($0) },
                                            previewError: "Could not refresh comments.")
        await model.load()
        XCTAssertTrue(model.unavailable)
        XCTAssertFalse(model.canRefresh)
        let calls = await queue.calls
        XCTAssertTrue(calls.isEmpty)
    }

    func testRefreshingKeepsHistoryVisibleAndExcludesWritesWithoutBlockingDraftEdits() async {
        let held = HeldRefresh(initial: Self.oneComment)
        let suite = "LocalCommentsThreadTests-held-\(UUID().uuidString)"
        let defaults = try! XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = LocalCommentThreadModel(target: .project("Demo"), commandemPath: nil,
                                            defaults: defaults, runner: { await held.run($0) })
        await model.load()
        model.draft = "Before refresh"
        let refresh = Task { await model.load() }
        for _ in 0..<1000 {
            if await held.waiting { break }
            await Task.yield()
        }
        let waiting = await held.waiting
        XCTAssertTrue(waiting)
        guard waiting else { refresh.cancel(); return }
        XCTAssertTrue(model.refreshing)
        XCTAssertFalse(model.loading, "only the first read replaces history with a spinner")
        XCTAssertFalse(model.canRefresh)
        XCTAssertEqual(model.comments.map(\.body), ["Keep this local"])
        model.draft = "Edited while reading"
        await model.load()
        await model.submit()
        await model.delete("comment-1")
        model.beginEdit("comment-1")
        let calls = await held.calls
        XCTAssertEqual(calls, 2, "refresh cannot overlap a second read or a mutation")
        XCTAssertNil(model.editingID)
        await held.fail()
        await refresh.value
        XCTAssertFalse(model.refreshing)
        XCTAssertTrue(model.canRefresh)
        XCTAssertEqual(model.draft, "Edited while reading")
        XCTAssertEqual(model.comments.map(\.body), ["Keep this local"])
    }

    func testEditingDoesNotOverwriteUnsentNewCommentDraft() async {
        let queue = ResultQueue([Self.result(true, output: Self.oneComment)])
        let suite = "LocalCommentsThreadTests-edit-\(UUID().uuidString)"
        let defaults = try! XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let target = LocalCommentTarget(kind: .mission, project: "Demo",
                                        objectID: "m-12345678", title: "Audit")
        let model = LocalCommentThreadModel(target: target, commandemPath: nil,
                                            defaults: defaults,
                                            runner: { await queue.run($0) })
        await model.load()
        model.draft = "unsent new thought"
        model.beginEdit("comment-1")
        XCTAssertEqual(model.draft, "Keep this local")
        XCTAssertEqual(defaults.string(forKey: "commandem.local-comment-draft.\(target.id)"),
                       "unsent new thought")
        model.cancelEdit()
        XCTAssertEqual(model.draft, "unsent new thought")
        XCTAssertNil(model.editingID)
    }

    func testExternalDestinationRequiresReviewAndRetainsExactDraftWithoutWriting() async throws {
        let response = """
        {"local_comments":{"exists":true,"comments":[],"revisions":[]},
         "comment_destination":{"project":"Demo","mode":"local_and_tracker","source":"project",
          "plan":{"mode":"local_and_tracker","sync_posture":"bound","authority":"local_primary",
           "persist_local":true,"requires_binding":true,"requires_outbound_review":true,
           "creates_remote_object":false}},
         "comment_destinations":[
          {"mode":"local_only","sync_posture":"local_only","persist_local":true,
           "requires_binding":false,"requires_outbound_review":false,"creates_remote_object":false},
          {"mode":"local_and_tracker","sync_posture":"bound","authority":"local_primary",
           "persist_local":true,"requires_binding":true,"requires_outbound_review":true,
           "creates_remote_object":false},
          {"mode":"tracker_only","sync_posture":"bound","authority":"external_primary",
           "persist_local":false,"requires_binding":true,"requires_outbound_review":true,
           "creates_remote_object":false}]}
        """
        let queue = ResultQueue([Self.result(true, output: response)])
        let suite = "LocalCommentsThreadTests-review-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let target = LocalCommentTarget(kind: .mission, project: "Demo",
                                        objectID: "m-12345678", title: "Audit")
        let model = LocalCommentThreadModel(target: target, commandemPath: nil,
                                            defaults: defaults,
                                            runner: { await queue.run($0) })
        await model.load()
        XCTAssertEqual(model.destinationMode, .localAndTracker)
        XCTAssertEqual(model.destinationResolution.sourceLabel, "Project default")
        model.draft = "exact reviewed body"

        await model.submit()

        XCTAssertEqual(model.pendingDestinationReview?.body, "exact reviewed body")
        XCTAssertEqual(model.pendingDestinationReview?.plan.authority, "local_primary")
        XCTAssertEqual(model.draft, "exact reviewed body")
        XCTAssertTrue(model.comments.isEmpty)
        let calls = await queue.calls
        XCTAssertEqual(calls, [["comment", "thread", "Demo", "--mission-id", "m-12345678", "--json"]],
                       "review must precede both local persistence and provider egress")
    }

    func testDestinationDefaultWritesOnlyTheSelectedScope() async throws {
        let response = """
        {"comment_destination":{"project":"Demo","mode":"tracker_only","source":"project",
          "plan":{"mode":"tracker_only","sync_posture":"bound","authority":"external_primary",
           "persist_local":false,"requires_binding":true,"requires_outbound_review":true,
           "creates_remote_object":false}},"comment_destinations":[]}
        """
        let queue = ResultQueue([Self.result(true, output: response)])
        let suite = "LocalCommentsThreadTests-default-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = LocalCommentThreadModel(
            target: .init(kind: .project, project: "Demo", objectID: "Demo", title: "Demo"),
            commandemPath: nil, defaults: defaults, runner: { await queue.run($0) },
            preview: .init(exists: false, comments: [], revisions: []))
        model.selectDestination(.trackerOnly)

        await model.saveDestinationDefault(projectScoped: true)

        XCTAssertEqual(model.destinationResolution.source, "project")
        XCTAssertEqual(model.destinationStatus, "Project default saved")
        let calls = await queue.calls
        XCTAssertEqual(calls, [["comment", "destination", "Demo", "--destination-set",
                                "tracker_only", "--json"]])
    }

    func testLocalMarkdownMirrorPersistsLocalOnceAndRetainsRetryableExactPlan() async {
        let comments = ResultQueue([Self.result(true, output: Self.mirroredComment)])
        let sync = SyncResultQueue([
            Self.result(false, stderr: "preview unavailable"),
            Self.result(true, output: Self.markdownPreview),
            Self.result(false, stderr: "destination unavailable"),
            Self.result(true, output: Self.markdownWrite()),
        ])
        let plan = CommentDestinationPlan.safeFallback(for: .localAndTracker)
        let model = LocalCommentThreadModel(
            target: .init(kind: .mission, project: "Demo", objectID: "m-12345678", title: "Audit"),
            commandemPath: nil, runner: { await comments.run($0) },
            syncRunner: { await sync.run($0, stdin: $1) },
            preview: .init(exists: false, comments: [], revisions: []), plansPreview: [plan])
        model.selectDestination(.localAndTracker)
        model.draft = "Mirror this exact body"
        await model.submit()

        await model.prepareLocalMarkdown(directory: "/tmp/shared")
        XCTAssertEqual(model.comments.map(\.id), ["comment-mirror"])
        XCTAssertEqual(model.draft, "Mirror this exact body")
        XCTAssertEqual(model.externalWriteError, "preview unavailable")

        await model.prepareLocalMarkdown(directory: "/tmp/shared")
        XCTAssertEqual(model.pendingMarkdownPlan?.approvalDigest, LocalMarkdownReviewFixture.reviewDigest)
        let localCalls = await comments.calls
        XCTAssertEqual(localCalls.count, 1, "preview retry must not duplicate local comment")
        await model.applyLocalMarkdown()
        XCTAssertEqual(model.externalWriteError, "destination unavailable")
        XCTAssertEqual(model.draft, "Mirror this exact body")
        XCTAssertEqual(model.comments.map(\.id), ["comment-mirror"])

        await model.applyLocalMarkdown()
        XCTAssertEqual(model.draft, "")
        XCTAssertNil(model.pendingDestinationReview)
        let syncCalls = await sync.calls
        XCTAssertEqual(syncCalls.map(\.0), [
            ["sync", "collaboration", "--preview-local-markdown", "-", "--json"],
            ["sync", "collaboration", "--preview-local-markdown", "-", "--json"],
            ["sync", "collaboration", "--apply-local-markdown", "-", "--approve-digest", LocalMarkdownReviewFixture.reviewDigest, "--json"],
            ["sync", "collaboration", "--apply-local-markdown", "-", "--approve-digest", LocalMarkdownReviewFixture.reviewDigest, "--json"],
        ])
        XCTAssertEqual(syncCalls[2].1, syncCalls[3].1, "retry must use the exact reviewed plan")
        XCTAssertTrue(syncCalls[2].1?.contains("Mirror this exact body") == true)
    }

    func testExternalOnlyIntentRefusedBeforeLocalSaveOrPreviewAndRetainsDraft() async {
        let comments = ResultQueue([])
        let sync = SyncResultQueue([
            Self.result(true, output: Self.markdownPreview),
            Self.result(false, stderr: "write refused"),
        ])
        let plan = CommentDestinationPlan.safeFallback(for: .trackerOnly)
        let model = LocalCommentThreadModel(
            target: .init(kind: .mission, project: "Demo", objectID: "m-12345678", title: "Audit"),
            commandemPath: nil, runner: { await comments.run($0) },
            syncRunner: { await sync.run($0, stdin: $1) },
            preview: .init(exists: false, comments: [], revisions: []), plansPreview: [plan])
        model.selectDestination(.trackerOnly)
        model.draft = "Mirror this exact body"
        await model.submit()

        await model.prepareLocalMarkdown(directory: "/tmp/shared")
        await model.applyLocalMarkdown()

        XCTAssertTrue(model.comments.isEmpty)
        let localCalls = await comments.calls
        let syncCalls = await sync.calls
        XCTAssertTrue(localCalls.isEmpty)
        XCTAssertTrue(syncCalls.isEmpty)
        XCTAssertNil(model.pendingMarkdownPlan)
        XCTAssertEqual(model.draft, "Mirror this exact body")
        XCTAssertTrue(model.externalWriteError?.contains("external-primary") == true)
    }

    func testSuccessfulCLIExitRequiresExactCompletedReceiptBeforeClearingDraft() async {
        let unconfirmed = [
            "{\"action\":\"apply\"}",
            Self.markdownWrite(["state": "queued"]),
            Self.markdownWrite(["state": "executing"]),
            Self.markdownWrite(["state": "retry"]),
            Self.markdownWrite(["state": "failed"]),
            Self.markdownWrite(["state": "future-state"]),
            Self.markdownWrite(["binding_id": "other-binding"]),
            Self.markdownWrite(["preview_digest": "other-preview"]),
            Self.markdownWrite(["review_digest": "other-review"]),
            Self.markdownWrite(["schema_version": 2]),
            Self.markdownWrite(["operation_id": ""]),
            Self.markdownWrite(["remote_id": ""]),
            Self.markdownWrite(["remote_revision": ""]),
            Self.markdownWrite(envelopeOverrides: ["schema_version": 2]),
            Self.markdownWrite(envelopeOverrides: ["schema_version": true]),
            Self.markdownWrite(envelopeOverrides: ["action": "preview"]),
            Self.markdownWrite(["state": "retry", "remote_id": NSNull(), "remote_revision": NSNull()]),
        ]
        let comments = ResultQueue([Self.result(true, output: Self.mirroredComment)])
        let sync = SyncResultQueue([Self.result(true, output: Self.markdownPreview)]
            + unconfirmed.map { Self.result(true, output: $0) }
            + [Self.result(true, output: Self.markdownWrite())])
        let model = LocalCommentThreadModel(
            target: .init(kind: .mission, project: "Demo", objectID: "m-12345678", title: "Audit"),
            commandemPath: nil, runner: { await comments.run($0) },
            syncRunner: { await sync.run($0, stdin: $1) },
            preview: .init(exists: false, comments: [], revisions: []),
            plansPreview: [.safeFallback(for: .localAndTracker)])
        model.selectDestination(.localAndTracker)
        model.draft = "Mirror this exact body"
        await model.submit()
        await model.prepareLocalMarkdown(directory: "/tmp/shared")
        let exactPlan = model.pendingMarkdownPlan
        XCTAssertNotNil(exactPlan)
        for (index, _) in unconfirmed.enumerated() {
            await model.applyLocalMarkdown()
            XCTAssertEqual(model.draft, "Mirror this exact body", "unconfirmed result \(index)")
            XCTAssertEqual(model.pendingMarkdownPlan, exactPlan, "unconfirmed result \(index)")
            XCTAssertNotNil(model.pendingDestinationReview)
            XCTAssertNotNil(model.externalWriteError)
            XCTAssertEqual(model.comments.map(\.id), ["comment-mirror"])
            XCTAssertNotEqual(model.destinationStatus, "Written to Local Markdown")
        }
        await model.applyLocalMarkdown()
        XCTAssertEqual(model.destinationStatus, "Written to Local Markdown")
        XCTAssertEqual(model.draft, "")
        XCTAssertNil(model.pendingMarkdownPlan)
        XCTAssertNil(model.pendingDestinationReview)
        XCTAssertNil(model.externalWriteError)
        let localCalls = await comments.calls
        XCTAssertEqual(localCalls.count, 1, "receipt retry must not duplicate the local comment")
    }

    func testMarkdownPreviewRequiresVersionAndExactBindingProof() throws {
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(Self.markdownPreview.utf8)) as? [String: Any])
        for replacement in [2 as Any, true as Any, "1" as Any] {
            var invalid = root
            invalid["schema_version"] = replacement
            let response = String(decoding: try JSONSerialization.data(withJSONObject: invalid), as: UTF8.self)
            XCTAssertThrowsError(try LocalMarkdownDesktopPlan(response: response, expectedRequest: Self.markdownRequest))
        }
        for field in ["binding_id", "digest"] {
            var invalid = root
            var plan = try XCTUnwrap(invalid["local_markdown_plan"] as? [String: Any])
            var preview = try XCTUnwrap(plan["preview"] as? [String: Any])
            preview[field] = field == "binding_id" ? "other-binding" : ""
            plan["preview"] = preview
            invalid["local_markdown_plan"] = plan
            let response = String(decoding: try JSONSerialization.data(withJSONObject: invalid), as: UTF8.self)
            XCTAssertThrowsError(try LocalMarkdownDesktopPlan(response: response, expectedRequest: Self.markdownRequest))
        }
    }
}

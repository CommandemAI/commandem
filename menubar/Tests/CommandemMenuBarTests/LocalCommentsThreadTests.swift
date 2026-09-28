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
        let defaults = try! XCTUnwrap(UserDefaults(suiteName: suite))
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
        ])
    }

    func testEditingDoesNotOverwriteUnsentNewCommentDraft() async {
        let queue = ResultQueue([Self.result(true, output: Self.oneComment)])
        let suite = "LocalCommentsThreadTests-edit-\(UUID().uuidString)"
        let defaults = try! XCTUnwrap(UserDefaults(suiteName: suite))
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
}

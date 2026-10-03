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

    nonisolated static func preview(choice: String = "use_remote", conflict: String = "conflict-1") -> String {
        """
        {"schema_version":1,"action":"preview","note_resolution_plan":{"schema_version":1,"request":{"schema_version":1,"conflict_id":"\(conflict)","choice":"\(choice)"},"digest":"\(String(repeating: "0", count: 64))","document_id":"note-1","local_revision":"local-2","remote_revision":"remote-2","local_text":"Local text","remote_text":"Remote text","display_truncated":false,"effect":"Local only. Both branches preserved. No provider write."}}
        """
    }

    nonisolated static func receipt() -> String {
        """
        {"schema_version":1,"action":"apply","note_resolution":{"review_digest":"\(String(repeating: "0", count: 64))","choice":"use_remote","result_revision":"result-1","resolved_at":"2026-10-03T12:00:00Z"}}
        """
    }
}

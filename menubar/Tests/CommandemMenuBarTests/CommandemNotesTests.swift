import XCTest
@testable import CommandemMenuBar

private actor NotesResults {
    private var results: [CommandemExec.Result]
    private var calls: [[String]] = []
    private var started = false
    private var release: CheckedContinuation<Void, Never>?
    private var startWaiters: [CheckedContinuation<Void, Never>] = []
    private let pauseAppend: Bool

    init(_ results: [CommandemExec.Result], pauseAppend: Bool = false) {
        self.results = results; self.pauseAppend = pauseAppend
    }
    func run(_ args: [String]) async -> CommandemExec.Result {
        calls.append(args)
        if pauseAppend && args.count >= 3 && args[2] == "--" {
            started = true
            startWaiters.forEach { $0.resume() }; startWaiters = []
            await withCheckedContinuation { release = $0 }
        }
        guard !results.isEmpty else { return .init(ok: false, output: "", stderr: "unexpected call", exitCode: 1) }
        return results.removeFirst()
    }
    func waitForAppend() async {
        if started { return }
        await withCheckedContinuation { startWaiters.append($0) }
    }
    func releaseAppend() { release?.resume(); release = nil }
    func readCalls() -> [[String]] { calls }
}

@MainActor
final class CommandemNotesTests: XCTestCase {
    nonisolated private static func result(_ ok: Bool, _ output: String = "") -> CommandemExec.Result {
        .init(ok: ok, output: output, stderr: ok ? "" : "private diagnostic must not be displayed", exitCode: ok ? 0 : 1)
    }
    nonisolated private static let saved = #"{"schema_version":1,"project":"Demo","notes":[{"ts":"2026-10-03","text":"Previously saved"}]}"#

    private func model(_ results: NotesResults) -> CommandemNotes {
        CommandemNotes(project: "Demo", commandemPath: "/fixture", runner: { args in await results.run(args) })
    }

    func testFailedAppendRetainsDraftHistoryAndNeverReplaysMutationOnRefresh() async throws {
        let queue = NotesResults([Self.result(true, Self.saved), Self.result(false), Self.result(true, Self.saved)])
        let notes = model(queue)
        await notes.reload()
        notes.draft = "  Keep my draft  "
        let work = try XCTUnwrap(notes.add())
        XCTAssertTrue(notes.busy)
        XCTAssertNil(notes.add())
        XCTAssertNil(notes.clear())
        await work.value
        XCTAssertEqual(notes.draft, "  Keep my draft  ")
        XCTAssertEqual(notes.notes.first?.text, "Previously saved")
        XCTAssertEqual(notes.error, CommandemNotes.saveFailure)
        XCTAssertFalse(notes.busy)
        await notes.reload()
        XCTAssertEqual(notes.draft, "  Keep my draft  ")
        XCTAssertNil(notes.error)
        let calls = await queue.readCalls()
        XCTAssertEqual(calls, [["notes", "Demo", "--json"], ["notes", "Demo", "--", "Keep my draft"], ["notes", "Demo", "--json"]])
    }

    func testConfirmedAppendConsumesOnlyUnchangedSubmittedDraft() async throws {
        let queue = NotesResults([Self.result(true), Self.result(true, Self.saved)])
        let notes = model(queue)
        notes.draft = "Submit"
        let work = try XCTUnwrap(notes.add())
        await work.value
        XCTAssertEqual(notes.draft, "")
        XCTAssertEqual(notes.notes.first?.text, "Previously saved")
        XCTAssertTrue(notes.loaded)
        XCTAssertNil(notes.error)
    }

    func testFlagShapedDraftsAreLiteralAppendArguments() async throws {
        for draft in ["--clear", "--json"] {
            let queue = NotesResults([Self.result(true), Self.result(true, Self.saved)])
            let notes = model(queue)
            notes.draft = draft
            let work = try XCTUnwrap(notes.add())
            await work.value
            let calls = await queue.readCalls()
            XCTAssertEqual(calls, [["notes", "Demo", "--", draft], ["notes", "Demo", "--json"]])
            XCTAssertEqual(notes.draft, "")
            XCTAssertEqual(notes.notes.first?.text, "Previously saved")
            XCTAssertNil(notes.error)
        }
    }

    func testEditsAndEditThenRevertDuringAppendAreNotConsumed() async throws {
        for revert in [false, true] {
            let queue = NotesResults([Self.result(true), Self.result(true, Self.saved)], pauseAppend: true)
            let notes = model(queue)
            notes.draft = "Submit"
            let work = try XCTUnwrap(notes.add())
            await queue.waitForAppend()
            notes.draft = "New in-flight draft"
            if revert { notes.draft = "Submit" }
            await queue.releaseAppend()
            await work.value
            XCTAssertEqual(notes.draft, revert ? "Submit" : "New in-flight draft")
            XCTAssertFalse(notes.busy)
        }
    }

    func testFailedClearRetainsLoadedNotesAndDraft() async throws {
        let queue = NotesResults([Self.result(true, Self.saved), Self.result(false)])
        let notes = model(queue)
        await notes.reload()
        notes.draft = "Unsubmitted"
        let work = try XCTUnwrap(notes.clear())
        XCTAssertTrue(notes.busy)
        XCTAssertNil(notes.clear())
        await work.value
        XCTAssertEqual(notes.notes.first?.text, "Previously saved")
        XCTAssertEqual(notes.draft, "Unsubmitted")
        XCTAssertEqual(notes.error, CommandemNotes.clearFailure)
    }

    func testFailedReloadRetainsLastGoodDataAndDoesNotInventEmptySuccess() async {
        for bad in [Self.result(false), Self.result(true, "broken"),
                    Self.result(true, Self.saved.replacingOccurrences(of: "schema_version\":1", with: "schema_version\":2")),
                    Self.result(true, Self.saved.replacingOccurrences(of: "Demo", with: "Other")),
                    Self.result(true, #"{"schema_version":1,"project":"Demo","notes":null}"#)] {
            let notes = model(NotesResults([Self.result(true, Self.saved), bad]))
            await notes.reload()
            notes.draft = "Draft"
            await notes.reload()
            XCTAssertEqual(notes.notes.first?.text, "Previously saved")
            XCTAssertEqual(notes.draft, "Draft")
            XCTAssertNotNil(notes.error)
            XCTAssertTrue(notes.loaded)
            XCTAssertFalse(notes.busy)
            XCTAssertFalse(notes.error?.contains("private diagnostic") == true)
        }
    }

    func testUnresolvedCLIRecoveryKeepsDraftAndUsesResolvedPath() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let fixture = root.appendingPathComponent("fixture-notes")
        try "#!/bin/sh\nprintf '%s\\n' '{\"schema_version\":1,\"project\":\"Demo\",\"notes\":[]}'\n"
            .write(to: fixture, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: fixture.path)
        let notes = CommandemNotes(project: "Demo", commandemPath: nil)
        notes.draft = "Keep this draft"
        await notes.reload()
        XCTAssertFalse(notes.loaded)
        XCTAssertEqual(notes.error, CommandemNotes.loadFailure)
        let work = try XCTUnwrap(notes.add())
        await work.value
        XCTAssertEqual(notes.error, CommandemNotes.saveFailure)
        notes.updateCommandemPath(fixture.path)
        await notes.reload()
        XCTAssertTrue(notes.loaded)
        XCTAssertNil(notes.error)
        XCTAssertEqual(notes.draft, "Keep this draft")
    }

    func testInitialLoadFailureIsNotEmptyStateSuccess() async {
        let notes = model(NotesResults([Self.result(false)]))
        await notes.reload()
        XCTAssertFalse(notes.loaded)
        XCTAssertEqual(notes.error, CommandemNotes.loadFailure)
    }

    func testConfirmedAppendWithFailedRefreshDoesNotKeepSubmittedDraftForDuplicate() async throws {
        let notes = model(NotesResults([Self.result(true), Self.result(false)]))
        notes.draft = "Submit"
        let work = try XCTUnwrap(notes.add())
        await work.value
        XCTAssertEqual(notes.draft, "")
        XCTAssertEqual(notes.error, CommandemNotes.loadFailure)
    }

    func testConfirmedClearDoesNotPresentDeletedHistoryWhenRefreshFails() async throws {
        let notes = model(NotesResults([Self.result(true, Self.saved), Self.result(true), Self.result(false)]))
        await notes.reload()
        notes.draft = "Unsubmitted"
        let work = try XCTUnwrap(notes.clear())
        await work.value
        XCTAssertTrue(notes.notes.isEmpty)
        XCTAssertEqual(notes.draft, "Unsubmitted")
        XCTAssertEqual(notes.error, CommandemNotes.loadFailure)
    }

    func testBlankDraftDoesNotStartCommand() async {
        let queue = NotesResults([])
        let notes = model(queue)
        notes.draft = " \n "
        XCTAssertNil(notes.add())
        XCTAssertFalse(notes.busy)
        let calls = await queue.readCalls()
        XCTAssertTrue(calls.isEmpty)
    }
}

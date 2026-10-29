import Foundation
import XCTest
@testable import CommandemMenuBar

/// Pure controller checks: injected completions, no windows, processes or sleeps.
@MainActor
final class OperationPlanControllerTests: XCTestCase {
    private typealias Controller = CommandemOperationPlan
    private let previewID = "op-1761230000-0123456789ab"
    private let savedID = "op-1761230001-abcdef012345"

    private var alpha: OperationPlanSelection.Item {
        .init(project: "Atlas", root: "/synthetic/atlas", missionID: "m-0123abcd", title: "Retain draft identity")
    }
    private var beta: OperationPlanSelection.Item {
        .init(project: "Tide", root: "/synthetic/tide", missionID: "m-9876abcd", title: "Bound preview output")
    }
    private func context(_ items: [OperationPlanSelection.Item]? = nil,
                         path: String = "/synthetic/bin/commandem", scope: String = "all",
                         theater: String = "") -> Controller.Context {
        .init(items: items ?? [alpha], commandemPath: path, scope: scope, theater: theater)
    }

    @MainActor
    private final class FakeRunner {
        struct Call { let path: String; let arguments: [String]; let timeout: TimeInterval }
        private(set) var calls: [Call] = []
        private var immediate: [CommandemExec.Result]
        private var suspendNext = false
        private var pending: [Int: CheckedContinuation<CommandemExec.Result, Never>] = [:]
        private var observers: [Int: [CheckedContinuation<Void, Never>]] = [:]
        init(_ immediate: [CommandemExec.Result] = []) { self.immediate = immediate }
        func suspendNextCall() { suspendNext = true }
        func run(_ path: String, _ arguments: [String], _ timeout: TimeInterval) async -> CommandemExec.Result {
            let index = calls.count
            calls.append(Call(path: path, arguments: arguments, timeout: timeout))
            let listeners = observers.removeValue(forKey: index) ?? []
            for listener in listeners { listener.resume() }
            if !immediate.isEmpty { return immediate.removeFirst() }
            if suspendNext {
                suspendNext = false
                return await withCheckedContinuation { pending[index] = $0 }
            }
            return .init(ok: false, output: "", stderr: "Unexpected injected invocation.", exitCode: 91)
        }
        func waitForCall(_ index: Int) async {
            if calls.count > index { return }
            await withCheckedContinuation { observers[index, default: []].append($0) }
        }
        func finish(_ index: Int, with result: CommandemExec.Result) {
            guard let continuation = pending.removeValue(forKey: index) else {
                XCTFail("INSTRUMENT_INVALID: no pending owned invocation at \(index)")
                return
            }
            continuation.resume(returning: result)
        }
    }

    private func controller(_ runner: FakeRunner) -> Controller {
        Controller(runner: { path, arguments, timeout in await runner.run(path, arguments, timeout) })
    }

    /// Mirrors the returned nested Go plan shape, not an arbitrary UI-only object.
    private func success(_ items: [OperationPlanSelection.Item]? = nil, staged: Bool = false,
                         id: String? = nil) throws -> CommandemExec.Result {
        let selection = items ?? [alpha]
        let lanes: [[String: Any]] = selection.enumerated().map { index, item in [
            "id": "lane-\(index + 1)", "project": item.project, "mission_ref": item.ref,
            "title": item.title, "task": "Inspect the selected Mission", "state": "planned",
            "max_turns": 8, "max_budget_usd": 2.0, "est_cost_usd": 0.25,
        ] }
        let routes: [[String: Any]] = selection.map { item in [
            "mission_ref": item.ref, "configured_agent": "", "configured_model": "",
            "configured_account": "", "resolution": "resolved_at_dispatch", "editable": false,
        ] }
        let value: [String: Any] = ["plan": [
            "staged": staged,
            "operation": [
                "schema_version": 5, "id": id ?? previewID, "status": "draft", "route_version": 0,
                "spent_usd": 0, "auto_integrate": false,
                "caps": ["max_turns": 8, "max_budget_usd": 2.0, "fanout": 1],
                "stages": [["index": 0, "status": "pending", "lanes": lanes]],
            ],
            "sizing": ["runs_per_week": 0, "assumed_cost_per_lane_usd": 0.25,
                       "operation_budget_usd": 2.0, "budgets": []],
            "routing": routes, "warnings": [], "excluded": [], "deferred": [],
        ]]
        let data = try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])
        return .init(ok: true, output: String(decoding: data, as: UTF8.self), stderr: "", exitCode: 0)
    }

    func testConfigureNeverExecutesAndPreviewUsesExactSortedReferencesWithoutExecute() async throws {
        let fake = FakeRunner([try success([alpha, beta])])
        let subject = controller(fake)
        XCTAssertEqual(subject.phase, .idle)
        XCTAssertFalse(subject.canPreview)
        subject.configure(context([beta, alpha], scope: ""))
        XCTAssertTrue(subject.canPreview, "empty UI scope is not an authority switch")
        XCTAssertTrue(fake.calls.isEmpty, "selection must never auto-preview or save")
        await subject.save()
        XCTAssertTrue(fake.calls.isEmpty, "Save needs a successful current preview")
        await subject.preview()
        XCTAssertEqual(subject.phase, .preview)
        XCTAssertTrue(subject.canSave)
        XCTAssertEqual(fake.calls.count, 1)
        XCTAssertEqual(fake.calls[0].path, "/synthetic/bin/commandem")
        XCTAssertEqual(fake.calls[0].arguments, ["op", "plan", "--json", "--mission", alpha.ref, "--mission", beta.ref])
        XCTAssertEqual(fake.calls[0].timeout, 30)
        XCTAssertFalse(fake.calls[0].arguments.contains("--execute"))
        XCTAssertFalse(fake.calls[0].arguments.contains("--stage"))
    }

    func testSaveRendersFreshReturnedIDAndCannotSaveSamePreviewTwice() async throws {
        let fake = FakeRunner([try success(), try success(staged: true, id: savedID)])
        let subject = controller(fake)
        subject.configure(context())
        await subject.preview()
        XCTAssertEqual(subject.response?.operationID, previewID)
        await subject.save()
        XCTAssertEqual(subject.phase, .saved)
        XCTAssertEqual(subject.response?.operationID, savedID)
        XCTAssertTrue(subject.response?.document.string.contains(savedID) == true)
        XCTAssertFalse(subject.canSave)
        await subject.save()
        XCTAssertEqual(fake.calls.count, 2)
        XCTAssertEqual(fake.calls[1].arguments, fake.calls[0].arguments + ["--stage"])
        XCTAssertTrue(fake.calls.allSatisfy { Array($0.arguments.prefix(3)) == ["op", "plan", "--json"] })
        XCTAssertTrue(fake.calls.allSatisfy { !$0.arguments.contains("--execute") && !$0.arguments.contains("start") })
    }

    func testSingleInFlightRejectsDuplicatePreviewAndDuplicateSave() async throws {
        let fake = FakeRunner()
        let subject = controller(fake)
        subject.configure(context())
        fake.suspendNextCall()
        let preview = Task { await subject.preview() }
        await fake.waitForCall(0)
        XCTAssertTrue(subject.isBusy)
        await subject.preview()
        await subject.save()
        XCTAssertEqual(fake.calls.count, 1)
        fake.finish(0, with: try success())
        await preview.value
        fake.suspendNextCall()
        let save = Task { await subject.save() }
        await fake.waitForCall(1)
        XCTAssertTrue(subject.isSaving)
        await subject.save()
        await subject.preview()
        XCTAssertEqual(fake.calls.count, 2)
        fake.finish(1, with: try success(staged: true, id: savedID))
        await save.value
        XCTAssertFalse(subject.isBusy)
        XCTAssertEqual(subject.phase, .saved)
    }

    func testRootChangeDropsOldPreviewAndRequiresAnotherExplicitRequest() async throws {
        let fake = FakeRunner()
        let subject = controller(fake)
        subject.configure(context())
        fake.suspendNextCall()
        let first = Task { await subject.preview() }
        await fake.waitForCall(0)
        let moved = OperationPlanSelection.Item(project: alpha.project, root: "/synthetic/atlas-moved",
            missionID: alpha.missionID, title: alpha.title)
        subject.configure(context([moved]))
        XCTAssertTrue(subject.isBusy, "invalidating presentation must not free the transport slot")
        XCTAssertFalse(subject.canPreview)
        XCTAssertFalse(subject.canSave)
        await subject.preview()
        XCTAssertEqual(fake.calls.count, 1)
        fake.finish(0, with: try success())
        await first.value
        XCTAssertNil(subject.response)
        XCTAssertEqual(subject.phase, .idle)
        XCTAssertTrue(subject.canPreview)
        XCTAssertEqual(fake.calls.count, 1, "stale completion must not automatically request a replacement")
        fake.suspendNextCall()
        let second = Task { await subject.preview() }
        await fake.waitForCall(1)
        fake.finish(1, with: try success([moved]))
        await second.value
        XCTAssertTrue(subject.canSave)
    }

    func testEveryRetainedContextIdentityChangeInvalidatesSuccessfulPreview() async throws {
        let changedTitle = OperationPlanSelection.Item(project: alpha.project, root: alpha.root,
            missionID: alpha.missionID, title: "New exact title")
        let changes = [context([beta]), context([changedTitle]), context(path: "/synthetic/new/commandem"),
                       context(scope: "active"), context(theater: "clients")]
        for change in changes {
            let fake = FakeRunner([try success()])
            let subject = controller(fake)
            subject.configure(context())
            await subject.preview()
            XCTAssertTrue(subject.canSave)
            subject.configure(change)
            XCTAssertNil(subject.response)
            XCTAssertFalse(subject.canSave)
            await subject.save()
            XCTAssertEqual(fake.calls.count, 1)
        }
    }

    func testSameContextWithReorderedSelectionDoesNotInvalidatePreview() async throws {
        let fake = FakeRunner([try success([alpha, beta])])
        let subject = controller(fake)
        subject.configure(context([beta, alpha]))
        await subject.preview()
        subject.configure(context([alpha, beta]))
        XCTAssertTrue(subject.canSave)
        XCTAssertEqual(subject.response?.operationID, previewID)
        XCTAssertEqual(fake.calls.count, 1)
    }

    /// Theater is threaded into Context for staleness-tracking parity with
    /// `scope` (see Context.theater's doc comment in CommandemOperationPlan.swift):
    /// a change invalidates a stale preview (asserted above), but it is
    /// deliberately NEVER spent as a CLI argument -- the explicit Mission
    /// selection stays this preview's one source of request authority. Pin
    /// that directly: the SAME items under two different theater values must
    /// produce byte-identical argv.
    func testTheaterNeverReachesThePreviewArgumentsRegardlessOfItsContextValue() async throws {
        let fake = FakeRunner([try success(), try success()])
        let subject = controller(fake)
        subject.configure(context(theater: "clients"))
        await subject.preview()
        subject.configure(context(theater: "internal-tools"))
        await subject.preview()
        XCTAssertEqual(fake.calls.count, 2)
        XCTAssertEqual(fake.calls[0].arguments, fake.calls[1].arguments)
        XCTAssertTrue(fake.calls.allSatisfy { !$0.arguments.contains("--theater") })
    }

    func testDismissalClearsContextAndCannotRefreshOldSelection() async throws {
        let fake = FakeRunner([try success()])
        let subject = controller(fake)
        subject.configure(context())
        await subject.preview()
        subject.invalidate()
        XCTAssertFalse(subject.canPreview)
        XCTAssertFalse(subject.canSave)
        XCTAssertNil(subject.response)
        XCTAssertTrue(subject.message?.contains("previous selection") == true)
        await subject.preview()
        await subject.save()
        XCTAssertEqual(fake.calls.count, 1)
        subject.configure(context())
        XCTAssertTrue(subject.canPreview)
        XCTAssertFalse(subject.canSave, "reopening requires explicit new Preview before Save")
        XCTAssertEqual(fake.calls.count, 1)
    }

    func testInvalidContextNeverExecutesIncludingDuplicateAndAmbiguousReferences() async {
        let badID = OperationPlanSelection.Item(project: alpha.project, root: alpha.root,
            missionID: "not-a-stable-id", title: alpha.title)
        let movedSameRef = OperationPlanSelection.Item(project: alpha.project, root: "/synthetic/other",
            missionID: alpha.missionID, title: alpha.title)
        let values = [context([], path: "/synthetic/bin/commandem"), context(path: "commandem"),
                      context(path: "/synthetic/bin/commandem\n"), context([badID]), context([alpha, alpha]),
                      context([alpha, movedSameRef]), context(scope: "all\n"), context(theater: "clients\n")]
        let fake = FakeRunner()
        let subject = controller(fake)
        for value in values {
            subject.configure(value)
            XCTAssertFalse(subject.canPreview)
            XCTAssertFalse(subject.canSave)
            await subject.preview()
            await subject.save()
        }
        XCTAssertTrue(fake.calls.isEmpty)
        XCTAssertEqual(subject.phase, .failure)
        XCTAssertLessThan(subject.message?.utf8.count ?? Int.max, 512)
    }

    func testGoPreviewRefusalDisplaysCauseButNeverStdoutOrPermitsSave() async {
        let cause = "Mission Atlas@m-0123abcd cannot plan: gate build-check is missing."
        let fake = FakeRunner([.init(ok: false, output: "STDOUT_PRIVATE_CANARY", stderr: cause, exitCode: 23)])
        let subject = controller(fake)
        subject.configure(context())
        await subject.preview()
        XCTAssertEqual(subject.phase, .failure)
        XCTAssertNil(subject.response)
        XCTAssertFalse(subject.canSave)
        XCTAssertTrue(subject.message?.contains("No Save draft was requested") == true)
        XCTAssertTrue(subject.message?.contains(cause) == true, "render the actual Go refusal rather than a generic dead end")
        XCTAssertFalse(subject.message?.contains("STDOUT_PRIVATE_CANARY") == true)
        await subject.save()
        XCTAssertEqual(fake.calls.count, 1)
        let silent = FakeRunner([.init(ok: false, output: "SPAWN_STDOUT_CANARY", stderr: "", exitCode: -1)])
        let noDiagnostic = controller(silent)
        noDiagnostic.configure(context())
        await noDiagnostic.preview()
        XCTAssertEqual(noDiagnostic.phase, .failure)
        XCTAssertTrue(noDiagnostic.message?.contains("without a usable CLI diagnostic") == true)
        XCTAssertTrue(noDiagnostic.message?.contains("Check the commandem path") == true)
        XCTAssertFalse(noDiagnostic.message?.contains("CANARY") == true)
    }

    func testStderrDiagnosticIsBoundedAndStripsUnsafeDisplayControls() async {
        let cause = "Selected Mission has no compatible gate."
        let diagnostic = cause + "\u{0}\u{1B}\u{202E}\t\n" + String(repeating: "x", count: 5000) + "TAIL_CANARY"
        let fake = FakeRunner([.init(ok: false, output: "STDOUT_PRIVATE_CANARY", stderr: diagnostic, exitCode: 23)])
        let subject = controller(fake)
        subject.configure(context())
        await subject.preview()
        let message = subject.message ?? ""
        XCTAssertEqual(subject.phase, .failure)
        XCTAssertTrue(message.contains(cause))
        XCTAssertTrue(message.contains("diagnostic truncated"))
        XCTAssertFalse(message.contains("STDOUT_PRIVATE_CANARY"))
        XCTAssertFalse(message.contains("TAIL_CANARY"))
        XCTAssertFalse(message.unicodeScalars.contains { [0, 0x1B, 0x202E].contains($0.value) })
        XCTAssertLessThan(message.utf8.count, 1600)
        XCTAssertFalse(subject.canSave)
        XCTAssertEqual(fake.calls.count, 1)
    }

    func testMalformedPreviewOffersCLIRecoveryWithoutEchoingEitherChannel() async {
        let fake = FakeRunner([.init(ok: true, output: "MALFORMED_PRIVATE_CANARY", stderr: "UNRELATED_STDERR_CANARY", exitCode: 0)])
        let subject = controller(fake)
        subject.configure(context())
        await subject.preview()
        XCTAssertEqual(subject.phase, .failure)
        XCTAssertNil(subject.response)
        XCTAssertFalse(subject.canSave)
        XCTAssertTrue(subject.message?.contains("unavailable or incompatible") == true)
        XCTAssertTrue(subject.message?.contains("Update commandem") == true)
        XCTAssertTrue(subject.message?.contains("op plan --json") == true)
        XCTAssertFalse(subject.message?.contains("CANARY") == true)
        XCTAssertEqual(fake.calls.count, 1)
    }

    func testTimeoutNonzeroAndMalformedSaveAreUnknownWithoutAutomaticRetry() async throws {
        let failures: [CommandemExec.Result] = [
            .init(ok: false, output: "", stderr: "Subprocess exceeded its capture timeout.", exitCode: -1),
            .init(ok: false, output: "STDOUT_PRIVATE_CANARY", stderr: "STDERR_PRIVATE_CANARY", exitCode: 23),
            .init(ok: true, output: "MALFORMED_PRIVATE_CANARY", stderr: "", exitCode: 0),
            try success(staged: false),
        ]
        for failure in failures {
            let fake = FakeRunner([try success(), failure])
            let subject = controller(fake)
            subject.configure(context())
            await subject.preview()
            await subject.save()
            XCTAssertEqual(subject.phase, .unknown)
            XCTAssertNil(subject.response)
            XCTAssertFalse(subject.canSave)
            XCTAssertFalse(subject.isBusy)
            XCTAssertTrue(subject.message?.contains("result is unknown") == true)
            XCTAssertFalse(subject.message?.contains("STDOUT_PRIVATE_CANARY") == true)
            XCTAssertFalse(subject.message?.contains("MALFORMED_PRIVATE_CANARY") == true)
            if failure.exitCode == 23 {
                XCTAssertTrue(subject.message?.contains(failure.stderr) == true, "a known CLI refusal cause remains visible beside the unknown-Save warning")
            }
            XCTAssertLessThan(subject.message?.utf8.count ?? Int.max, 2048)
            await subject.save()
            XCTAssertEqual(fake.calls.count, 2)
        }
    }

    func testInvalidatedSaveRetainsUnknownAcrossReopenAndIgnoresLateSuccess() async throws {
        let fake = FakeRunner([try success()])
        let subject = controller(fake)
        subject.configure(context())
        await subject.preview()
        fake.suspendNextCall()
        let firstSave = Task { await subject.save() }
        await fake.waitForCall(1)
        subject.invalidate()
        XCTAssertEqual(subject.phase, .unknown)
        XCTAssertTrue(subject.isSaving)
        XCTAssertFalse(subject.canPreview)
        subject.configure(context([beta], scope: "active"))
        XCTAssertTrue(subject.message?.contains("result is unknown") == true)
        await subject.preview()
        await subject.save()
        XCTAssertEqual(fake.calls.count, 2)
        fake.finish(1, with: try success(staged: true, id: savedID))
        await firstSave.value
        XCTAssertEqual(subject.phase, .unknown)
        XCTAssertNil(subject.response, "old Save identity must not attach to a new selection")
        XCTAssertFalse(subject.isBusy)
        XCTAssertTrue(subject.canPreview)
        XCTAssertFalse(subject.canSave)
        XCTAssertEqual(fake.calls.count, 2, "settling a dismissed Save never retries it")
        fake.suspendNextCall()
        let newPreview = Task { await subject.preview() }
        await fake.waitForCall(2)
        fake.finish(2, with: try success([beta]))
        await newPreview.value
        XCTAssertTrue(subject.canSave, "a disclosed warning permits an explicitly reviewed new plan")
        XCTAssertTrue(subject.message?.contains("result is unknown") == true)
        fake.suspendNextCall()
        let newSave = Task { await subject.save() }
        await fake.waitForCall(3)
        fake.finish(3, with: try success([beta], staged: true, id: "op-1761230002-001122334455"))
        await newSave.value
        XCTAssertEqual(subject.phase, .saved)
        XCTAssertEqual(subject.response?.operationID, "op-1761230002-001122334455")
        XCTAssertTrue(subject.message?.contains("result is unknown") == true, "a later success cannot resolve the earlier uncertain mutation")
    }

    func testConfigureNilWhileSavingIsUnknownAndNeverRecapturesOldContext() async throws {
        let fake = FakeRunner([try success()])
        let subject = controller(fake)
        subject.configure(context())
        await subject.preview()
        fake.suspendNextCall()
        let save = Task { await subject.save() }
        await fake.waitForCall(1)
        subject.configure(nil)
        XCTAssertEqual(subject.phase, .unknown)
        fake.finish(1, with: try success(staged: true, id: savedID))
        await save.value
        XCTAssertFalse(subject.canPreview)
        XCTAssertFalse(subject.canSave)
        XCTAssertNil(subject.response)
        XCTAssertTrue(subject.message?.contains("result is unknown") == true)
        XCTAssertEqual(fake.calls.count, 2)
    }

    func testCancelledSaveBecomesUnknownEvenWhenRunnerLaterReturnsSuccess() async throws {
        let fake = FakeRunner([try success()])
        let subject = controller(fake)
        subject.configure(context())
        await subject.preview()
        fake.suspendNextCall()
        let save = Task { await subject.save() }
        await fake.waitForCall(1)
        save.cancel()
        fake.finish(1, with: try success(staged: true, id: savedID))
        await save.value
        XCTAssertEqual(subject.phase, .unknown)
        XCTAssertNil(subject.response)
        XCTAssertFalse(subject.canSave)
        XCTAssertEqual(fake.calls.count, 2)
    }

    func testCancelledPreviewCannotPublishOrEnableSave() async throws {
        let fake = FakeRunner()
        let subject = controller(fake)
        subject.configure(context())
        fake.suspendNextCall()
        let preview = Task { await subject.preview() }
        await fake.waitForCall(0)
        preview.cancel()
        fake.finish(0, with: try success())
        await preview.value
        XCTAssertEqual(subject.phase, .failure)
        XCTAssertNil(subject.response)
        XCTAssertFalse(subject.canSave)
        XCTAssertFalse(subject.isBusy)
        XCTAssertTrue(subject.message?.contains("interrupted") == true)
    }
}

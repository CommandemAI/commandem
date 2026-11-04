import XCTest
@testable import CommandemMenuBar

final class ProgressWatchTests: XCTestCase {
    // The queue --json shape drift (CLI emits {"runs":[...]}, older app code
    // decoded a bare array) must not blind the watcher: decode BOTH.
    func testDecodeRunsEnvelope() {
        let env = #"{"runs":[{"run_id":"r1","project":"P","task":"t","phase":"executing"}],"schema_version":1}"#
        let runs = ProgressWatch.decodeRuns(env)
        XCTAssertEqual(runs?.count, 1)
        XCTAssertEqual(runs?.first?.project, "P")
        XCTAssertTrue(runs?.first?.isInFlight ?? false)
    }

    func testDecodeRunsBareArray() {
        let arr = #"[{"run_id":"r1","project":"P","task":"t","phase":"queued"}]"#
        let runs = ProgressWatch.decodeRuns(arr)
        XCTAssertEqual(runs?.count, 1)
        XCTAssertFalse(runs?.first?.isInFlight ?? true) // queued is pending, not in-flight
    }

    func testDecodeRunsGarbage() {
        XCTAssertNil(ProgressWatch.decodeRuns("not json"))
    }

    // `queue --json` already carries the AgentRun `kind` field verbatim (it
    // embeds *agents.AgentRun directly) -- this was a Swift decode gap, not
    // a Go one. ProgressWatchTests pins the decode half; NotificationClassification
    // below pins the gating decision it feeds.
    func testDecodeRunsCarriesKind() {
        let env = #"{"runs":[{"run_id":"r1","project":"P","task":"t","phase":"failed","kind":"orchestrate"}]}"#
        let runs = ProgressWatch.decodeRuns(env)
        XCTAssertEqual(runs?.first?.kind, "orchestrate")
    }

    // docs/design-notification-center.md, deferred Phase 4 item 4: the
    // blanket "Agent run finished" post must gate the same way the Go
    // inbox classification does -- a killed run never, a failed
    // conduct/orchestrate fan-out SUBTASK never (reviewed via its batch's
    // own receipt), everything else (done, or a failed single command) yes.
    func testClassifyKilledRunNeverNotifies() {
        XCTAssertFalse(NotificationClassification.classifyKilledRun())
        XCTAssertFalse(NotificationClassification.shouldNotifyRunCompletion(
            phase: "killed", kind: "autopilot"))
        XCTAssertFalse(NotificationClassification.shouldNotifyRunCompletion(
            phase: "killed", kind: nil))
    }

    func testClassifyFailedRunBySubtaskKind() {
        XCTAssertTrue(NotificationClassification.classifyFailedRun(nil))
        XCTAssertTrue(NotificationClassification.classifyFailedRun(""))
        XCTAssertTrue(NotificationClassification.classifyFailedRun("autopilot"))
        XCTAssertFalse(NotificationClassification.classifyFailedRun("conduct"))
        XCTAssertFalse(NotificationClassification.classifyFailedRun("orchestrate"))
    }

    func testShouldNotifyRunCompletionGatesByPhaseAndKind() {
        XCTAssertTrue(NotificationClassification.shouldNotifyRunCompletion(phase: "done", kind: nil))
        XCTAssertTrue(NotificationClassification.shouldNotifyRunCompletion(phase: "failed", kind: "autopilot"))
        XCTAssertFalse(NotificationClassification.shouldNotifyRunCompletion(phase: "failed", kind: "orchestrate"))
        XCTAssertFalse(NotificationClassification.shouldNotifyRunCompletion(phase: "killed", kind: "conduct"))
    }

    // Status line is the FREE ping: names project/phase/tokens, clamps to 3 with
    // a "+N more" tail (no model call anywhere).
    func testStatusLineFormat() {
        let runs = (1...5).map {
            AgentRunJSON(run_id: "r\($0)", project: "P\($0)", task: "t",
                         phase: "executing", model: nil, out_tokens: $0 * 10,
                         started_at: nil, live: nil)
        }
        let line = ProgressWatch.statusLine(runs)
        XCTAssertTrue(line.hasPrefix("5 fleet run(s) in flight:"), line)
        XCTAssertTrue(line.contains("P1 [executing] 10tok"), line)
        XCTAssertTrue(line.contains("+2 more"), line) // 5 runs, 3 shown
        XCTAssertFalse(line.contains("P4"), line)      // clamped
    }

    // Go's AgentRun.StartedAt is a `time.Time` tagged `omitempty`, which
    // `encoding/json` does not actually suppress for a zero struct -- a
    // queued run's wire JSON carries "0001-01-01T00:00:00Z" literally. RED
    // before the guard: reading started_at through the ungated ISODateCache
    // parser returns a real (year 1) Date instead of nil.
    func testAgentRunJSONStartedDateNilsOutGoZeroTimestamp() {
        let queued = AgentRunJSON(run_id: "r1", project: "P", task: "t", phase: "queued",
                                  model: nil, out_tokens: nil,
                                  started_at: "0001-01-01T00:00:00Z", live: nil)
        XCTAssertNil(queued.startedDate, "a queued run has not actually started")

        let running = AgentRunJSON(run_id: "r2", project: "P", task: "t", phase: "executing",
                                   model: nil, out_tokens: nil,
                                   started_at: "2026-07-21T17:29:20Z", live: nil)
        XCTAssertEqual(running.startedDate?.timeIntervalSince1970,
                       ISODateCache.parse("2026-07-21T17:29:20Z")?.timeIntervalSince1970)

        let absent = AgentRunJSON(run_id: "r3", project: "P", task: "t", phase: "queued",
                                  model: nil, out_tokens: nil, started_at: nil, live: nil)
        XCTAssertNil(absent.startedDate)
    }

    // A2: the run-finished notification used to carry no destination, so a
    // click went nowhere. It must carry the run id and the run destination.
    func testFinishedNotificationCarriesRunIDAndDestination() throws {
        let env = #"{"runs":[{"run_id":"r-42","project":"P","task":"t","phase":"done"}]}"#
        let run = try XCTUnwrap(ProgressWatch.decodeRuns(env)?.first)
        let note = ProgressWatch.finishedNotification(for: run)
        XCTAssertEqual(note.destination, NotificationDestination.run)
        XCTAssertEqual(note.reference, "r-42")
        XCTAssertEqual(note.body, "P agent run finished (done)")
    }
}

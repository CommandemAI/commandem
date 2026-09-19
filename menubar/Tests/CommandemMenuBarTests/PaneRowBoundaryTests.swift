import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Tests for the polling panes' Equatable row boundaries (MissionStageRow /
// MissionApprovalRow / AgentRunRow / ReceiptRow) --
// the same contract ChatMessageRowTests pins for the chat transcript
// (d278211): a row whose VALUE data didn't change must compare equal even
// though its action closures are freshly-built on every parent body eval;
// that equality is what lets SwiftUI skip the row body when the pane's
// frequently-changing state (a poll tick, the inlet/filter TextField,
// dispatch progress) invalidates the pane.
final class PaneRowBoundaryTests: XCTestCase {

    // MARK: fixtures

    static func run(_ id: String = "r1", phase: String = "executing",
                    tokens: Int? = 12, live: String? = "compiling") -> AgentRunJSON {
        AgentRunJSON(run_id: id, project: "demo", task: "fix the flaky test",
                     phase: phase, model: nil, out_tokens: tokens,
                     started_at: nil, live: live)
    }

    static func receipt(reason: String = "done",
                        finishedAt: String = "2026-07-05T10:00:00Z") -> ReceiptJSON {
        ReceiptJSON(project: "demo", task: "fix the flaky test", kind: "autopilot",
                    model: nil, reason: reason, turns: 3, cost_usd: nil,
                    duration_s: 92, verify_fails: nil,
                    run_id: "run-demo-42",
                    branch: "commandem/agent-x", diff_stat: "1 file changed",
                    finished_at: finishedAt)
    }

    static func project(_ name: String = "demo",
                        suggest: String? = "check failing") -> CommandemProject {
        CommandemProject(
            name: name, workingDir: "/tmp/\(name)", isPeriodic: true,
            checkOK: false, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "attention",
            suggest: suggest, links: nil)
    }

    static func approval(_ id: String = "a1",
                         preview: String = "rm -rf build") -> ApprovalEntryJSON {
        ApprovalEntryJSON(id: id, project: "demo", tool: "Bash", preview: preview)
    }

    static func lesson(_ id: String = "m1", project: String = "demo",
                       text: String = "unset core.hooksPath after a rename",
                       age: String = "2d ago") -> RecentLesson {
        RecentLesson(id: id, project: project, kind: "fix", text: text,
                     tags: ["git"], source: "manual", age: age)
    }

    static func fleetItem(run: String = "box:1", phase: String = "failed",
                          reason: String = "failed") -> FleetAttnItem {
        FleetAttnItem(run: run, node: "box", project: "demo", task: "ship it",
                      phase: phase, reason: reason, err: nil)
    }

    // MARK: == excludes closures, compares value data

    func testAgentRunRowEquality() {
        let r = Self.run()
        XCTAssertEqual(AgentRunRow(run: r, live: true, onKill: {}),
                       AgentRunRow(run: r, live: true, onKill: { _ = 1 }),
                       "identical value data must compare equal even with different closures")
        XCTAssertNotEqual(AgentRunRow(run: r, live: true, onKill: {}),
                          AgentRunRow(run: r, live: false, onKill: {}))
        XCTAssertNotEqual(AgentRunRow(run: Self.run(live: "compiling"), live: true, onKill: {}),
                          AgentRunRow(run: Self.run(live: "running tests"), live: true, onKill: {}),
                          "a run's live-activity line moving must re-render its row")
        XCTAssertNotEqual(AgentRunRow(run: Self.run(tokens: 12), live: true, onKill: {}),
                          AgentRunRow(run: Self.run(tokens: 99), live: true, onKill: {}))
    }

    func testMissionStageRowEquality() {
        let r = Self.run()
        XCTAssertEqual(MissionStageRow(run: r, live: true, onKill: {}),
                       MissionStageRow(run: r, live: true, onKill: { _ = 1 }))
        XCTAssertNotEqual(MissionStageRow(run: r, live: true, onKill: {}),
                          MissionStageRow(run: r, live: false, onKill: {}))
        XCTAssertNotEqual(MissionStageRow(run: Self.run(phase: "executing"), live: true, onKill: {}),
                          MissionStageRow(run: Self.run(phase: "planning"), live: true, onKill: {}))
    }

    func testMissionApprovalRowEquality() {
        let a = Self.approval()
        XCTAssertEqual(MissionApprovalRow(approval: a, onDecide: { _ in }),
                       MissionApprovalRow(approval: a, onDecide: { _ = $0 }))
        XCTAssertNotEqual(
            MissionApprovalRow(approval: Self.approval(preview: "rm -rf build"), onDecide: { _ in }),
            MissionApprovalRow(approval: Self.approval(preview: "git push"), onDecide: { _ in }))
    }

    func testReceiptRowEquality() {
        XCTAssertEqual(ReceiptRow(receipt: Self.receipt()),
                       ReceiptRow(receipt: Self.receipt()))
        XCTAssertNotEqual(ReceiptRow(receipt: Self.receipt(reason: "done")),
                          ReceiptRow(receipt: Self.receipt(reason: "error")))
    }

    func testMemoryLessonRowEquality() {
        let l = Self.lesson()
        XCTAssertEqual(MemoryLessonRow(lesson: l, onOpen: {}),
                       MemoryLessonRow(lesson: l, onOpen: { _ = 1 }),
                       "identical value data must compare equal despite different closures")
        XCTAssertNotEqual(MemoryLessonRow(lesson: Self.lesson(text: "a"), onOpen: {}),
                          MemoryLessonRow(lesson: Self.lesson(text: "b"), onOpen: {}))
        // A density change must re-render the row (it's in ==, passed from the pane).
        XCTAssertNotEqual(MemoryLessonRow(lesson: l, density: "compact", onOpen: {}),
                          MemoryLessonRow(lesson: l, density: "large", onOpen: {}))
    }

    // The Mission rows gained a density field (phase 184 S2): a density change
    // must re-render, an unchanged density must still skip.
    func testMissionRowDensityInEquality() {
        let r = Self.run()
        XCTAssertNotEqual(MissionStageRow(run: r, live: true, onKill: {}, density: "compact"),
                          MissionStageRow(run: r, live: true, onKill: {}, density: "large"))
        let a = Self.approval()
        XCTAssertNotEqual(MissionApprovalRow(approval: a, onDecide: { _ in }, density: "compact"),
                          MissionApprovalRow(approval: a, onDecide: { _ in }, density: "large"))
    }

    // ReceiptJSON.timestamp goes through the shared formatter statics now;
    // pin the output shape so the formatter swap can't silently change it.
    func testReceiptTimestampFormat() {
        let r = Self.receipt(finishedAt: "2026-07-05T10:00:00Z")
        XCTAssertEqual(r.timestamp.count, "MM-dd HH:mm".count)
        XCTAssertTrue(r.timestamp.hasPrefix("07-05"), "got \(r.timestamp)")
        let frac = Self.receipt(finishedAt: "2026-07-05T10:00:00.123Z")
        XCTAssertTrue(frac.timestamp.hasPrefix("07-05"),
                      "fractional-seconds RFC3339 must still parse; got \(frac.timestamp)")
        XCTAssertEqual(Self.receipt(finishedAt: "not-a-date").timestamp, "not-a-date")
    }

    func testReceiptFilterFindsRunAndBranchEvidence() {
        let r = Self.receipt()
        XCTAssertTrue(r.matches("run-demo-42"))
        XCTAssertTrue(r.matches("agent-x"))
        XCTAssertTrue(r.matches("flaky"))
        XCTAssertFalse(r.matches("another-run"))
    }

    func testActivityEventRowEquality() {
        func ev(comments: [CommandemActivity.Comment]? = nil) -> CommandemActivity.Event {
            CommandemActivity.Event(id: "commit:demo:abc", kind: "commit", project: "demo",
                                  ts: "2026-07-08T10:00:00Z", title: "feat: thing",
                                  detail: "abc", ok: nil, url: nil, comments: comments)
        }
        let e = ev()
        let av = AvatarFields(emoji: nil, colorHex: "3B6EF5", monogram: "D")
        // Same value + avatar + compose state, different closures -> equal (closures excluded).
        XCTAssertEqual(
            ActivityEventRow(event: e, avatar: av, isComposing: false, onOpenDetail: {}, onStartComment: {}, onCancelComment: {}, onSubmitComment: { _ in }),
            ActivityEventRow(event: e, avatar: av, isComposing: false, onOpenDetail: {}, onStartComment: { _ = 1 }, onCancelComment: { _ = 2 }, onSubmitComment: { _ = $0 }))
        // Opening the composer re-renders THIS row.
        XCTAssertNotEqual(
            ActivityEventRow(event: e, avatar: av, isComposing: false, onOpenDetail: {}, onStartComment: {}, onCancelComment: {}, onSubmitComment: { _ in }),
            ActivityEventRow(event: e, avatar: av, isComposing: true, onOpenDetail: {}, onStartComment: {}, onCancelComment: {}, onSubmitComment: { _ in }))
        // A new comment on the event re-renders it.
        let commented = ev(comments: [CommandemActivity.Comment(id: "c1", text: "hi", project: "demo", ts: "2026-07-08T10:01:00Z")])
        XCTAssertNotEqual(
            ActivityEventRow(event: e, avatar: av, isComposing: false, onOpenDetail: {}, onStartComment: {}, onCancelComment: {}, onSubmitComment: { _ in }),
            ActivityEventRow(event: commented, avatar: av, isComposing: false, onOpenDetail: {}, onStartComment: {}, onCancelComment: {}, onSubmitComment: { _ in }))
        // A changed project identity (avatar) also re-renders the row.
        let av2 = AvatarFields(emoji: "🚀", colorHex: nil, monogram: "D")
        XCTAssertNotEqual(
            ActivityEventRow(event: e, avatar: av, isComposing: false, onOpenDetail: {}, onStartComment: {}, onCancelComment: {}, onSubmitComment: { _ in }),
            ActivityEventRow(event: e, avatar: av2, isComposing: false, onOpenDetail: {}, onStartComment: {}, onCancelComment: {}, onSubmitComment: { _ in }))
    }
}

// Runtime body-eval probes (the ChatMessageRowBodyEval pattern), with an
// AUDIT CAVEAT this file must not paper over:
//
// Instrumenting `==` during this audit (2026-07-05) showed that on this
// SwiftUI/AttributeGraph, `.equatable()`'s `==` is NEVER CONSULTED under an
// NSHostingView test host -- eqCalls stayed 0 both for rows that skipped and
// rows that re-evaluated. The skip that DOES happen is the engine's own
// bytewise/structural compare, which is defeated by (a) Int?/Bool padding
// bytes in small row values and (b) fresh CAPTURING closures (new context
// pointer per parent body eval -- the production shape; the reference
// ChatMessageRowBodyEvalTests passes because its Host stores the actions
// struct ONCE, making the closure pointers byte-stable). Consequently an
// "unrelated parent change causes zero row evals" assertion is NOT decidable
// for these row types in this harness, and asserting it would be a false
// proof. What IS decidable at runtime -- and asserted here -- is the
// re-evaluation direction: a genuine row-input change must re-run the body.
// The skip direction is pinned at the contract level by the == tests above
// (SwiftUI's documented EquatableView contract), and the engine-reality gap
// is a REPORTED audit finding against the whole d278211 pattern, not
// something a unit test can wish away.
@MainActor
final class PaneRowBodyEvalTests: XCTestCase {

    final class Driver: ObservableObject {
        @Published var unrelated = 0
        @Published var variant = false
    }

    struct Host<Row: View & Equatable>: View {
        @ObservedObject var driver: Driver
        let make: (Bool) -> Row
        var body: some View {
            VStack {
                // The poll-tick stand-in: text that changes with `unrelated`,
                // forcing this parent body to re-evaluate.
                Text("unrelated \(driver.unrelated)")
                make(driver.variant).equatable()
            }
        }
    }

    private func pump(_ seconds: TimeInterval = 0.05) {
        RunLoop.main.run(until: Date().addingTimeInterval(seconds))
    }

    // Runtime harness: mounts the row off-screen (never ordered front -- the
    // snapshot-harness discipline) and drives the probe counter.
    private func probeEvals<Row: View & Equatable>(
        _ label: String,
        evals: () -> Int,
        make: @escaping (Bool) -> Row) throws {
        let driver = Driver()
        let hosting = NSHostingView(rootView: Host(driver: driver, make: make))
        hosting.frame = NSRect(x: 0, y: 0, width: 560, height: 240)
        let window = NSWindow(contentRect: hosting.frame,
                              styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        pump()

        let initial = evals()
        guard initial > 0 else {
            throw XCTSkip("NSHostingView did not evaluate SwiftUI bodies in this environment")
        }

        // Unrelated parent change. NOT asserted to be zero-eval (see the
        // engine-reality caveat above); recorded so a future SwiftUI that
        // honors == shows up as a behavior change in the assertion below.
        driver.unrelated += 1
        hosting.layoutSubtreeIfNeeded()
        pump()
        let afterUnrelated = evals()

        // A genuine row-input change must re-render -- this direction is the
        // stale-UI guard (a row that never re-evaluates would freeze its
        // content) and is decidable regardless of the engine's skip strategy.
        driver.variant = true
        hosting.layoutSubtreeIfNeeded()
        pump()
        XCTAssertGreaterThan(evals(), afterUnrelated,
                             "\(label): row body must re-evaluate when its own value data changes")
    }

    func testAgentRunRowReevaluatesOnInputChange() throws {
        var count = 0
        AgentRunRow.bodyEvalProbe = { _ in count += 1 }
        defer { AgentRunRow.bodyEvalProbe = nil }
        let r = PaneRowBoundaryTests.run()
        try probeEvals("AgentRunRow", evals: { count }) { variant in
            AgentRunRow(run: r, live: variant, onKill: {})
        }
    }

    func testMissionStageRowReevaluatesOnInputChange() throws {
        var count = 0
        MissionStageRow.bodyEvalProbe = { _ in count += 1 }
        defer { MissionStageRow.bodyEvalProbe = nil }
        let r = PaneRowBoundaryTests.run()
        try probeEvals("MissionStageRow", evals: { count }) { variant in
            MissionStageRow(run: r, live: variant, onKill: {})
        }
    }

    func testReceiptRowReevaluatesOnInputChange() throws {
        var count = 0
        ReceiptRow.bodyEvalProbe = { _ in count += 1 }
        defer { ReceiptRow.bodyEvalProbe = nil }
        let a = PaneRowBoundaryTests.receipt(reason: "done")
        let b = PaneRowBoundaryTests.receipt(reason: "error")
        try probeEvals("ReceiptRow", evals: { count }) { variant in
            ReceiptRow(receipt: variant ? b : a)
        }
    }

    // S4: the fleet-node attention chip is a live home row, so it holds the
    // same Equatable boundary -- the path/onFlash closure are excluded from ==,
    // and a change to the run's own value data (its reason/phase) re-renders it.
    func testFleetNodeChipEquality() {
        let a = PaneRowBoundaryTests.fleetItem()
        XCTAssertEqual(FleetNodeChip(item: a, commandemPath: nil, onFlash: { _ in }),
                       FleetNodeChip(item: a, commandemPath: "/x", onFlash: { _ in _ = 1 }),
                       "identical item compares equal even with a different path/closure")
        XCTAssertNotEqual(
            FleetNodeChip(item: PaneRowBoundaryTests.fleetItem(phase: "failed", reason: "failed"), commandemPath: nil),
            FleetNodeChip(item: PaneRowBoundaryTests.fleetItem(phase: "awaiting-approval", reason: "awaiting approval"), commandemPath: nil),
            "a run moving from failed to awaiting-approval must re-render its chip")
    }

    func testFleetNodeChipReevaluatesOnInputChange() throws {
        var count = 0
        FleetNodeChip.bodyEvalProbe = { _ in count += 1 }
        defer { FleetNodeChip.bodyEvalProbe = nil }
        let a = PaneRowBoundaryTests.fleetItem(reason: "failed")
        let b = PaneRowBoundaryTests.fleetItem(reason: "awaiting approval")
        try probeEvals("FleetNodeChip", evals: { count }) { variant in
            FleetNodeChip(item: variant ? b : a, commandemPath: nil)
        }
    }
}

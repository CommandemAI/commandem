import XCTest
@testable import CommandemMenuBar

/// The Plan's typed mutation layer (design-521 slice item 3): every edit maps to
/// one existing CLI argv, projects optimistically, rolls back exactly with a
/// causal error, serializes per project, and resolves the mission index from
/// its durable id at execution time. All CLI access is a fake closure.
@MainActor
final class PlanMutationTests: XCTestCase {
    private func mission(_ project: String, _ index: Int, id: String? = nil,
                         title: String = "T", status: String = "next",
                         due: String? = nil) -> CommandemRoadmapBoard.Mission {
        CommandemRoadmapBoard.Mission(project: project, workingDir: "/tmp/\(project)", missionID: id,
                                      index: index, title: title, status: status, note: nil,
                                      issue: nil, tasksDone: nil, tasksTotal: nil, due: due)
    }

    nonisolated private static func result(_ ok: Bool, _ stderr: String = "") -> CommandemExec.Result {
        CommandemExec.Result(ok: ok, output: "", stderr: stderr, exitCode: ok ? 0 : 1)
    }

    /// Records every argv plus the max number of in-flight calls per project.
    actor Recorder {
        var calls: [[String]] = []
        var inFlight: [String: Int] = [:]
        var maxInFlight: [String: Int] = [:]
        var globalInFlight = 0
        var maxGlobal = 0
        func begin(_ argv: [String]) {
            calls.append(argv)
            let p = argv[0] == "week" ? String(argv[2].split(separator: "#")[0]) : argv[1]
            inFlight[p, default: 0] += 1
            maxInFlight[p] = max(maxInFlight[p] ?? 0, inFlight[p]!)
            globalInFlight += 1
            maxGlobal = max(maxGlobal, globalInFlight)
        }
        func end(_ argv: [String]) {
            let p = argv[0] == "week" ? String(argv[2].split(separator: "#")[0]) : argv[1]
            inFlight[p, default: 0] -= 1
            globalInFlight -= 1
        }
    }

    func testEachMutationMapsToOneExistingArgv() {
        XCTAssertEqual(PlanMutation.title("New").argv(project: "A", index: 3),
                       ["roadmap", "A", "--set", "3", "--title", "New"])
        XCTAssertEqual(PlanMutation.status("now").argv(project: "A", index: 3),
                       ["roadmap", "A", "--set", "3", "--status", "now"])
        XCTAssertEqual(PlanMutation.due("2026-10-01").argv(project: "A", index: 3),
                       ["roadmap", "A", "--set", "3", "--due", "2026-10-01"])
        XCTAssertEqual(PlanMutation.due(nil).argv(project: "A", index: 3),
                       ["roadmap", "A", "--set", "3", "--due", ""])
        XCTAssertEqual(PlanMutation.supports("2").argv(project: "A", index: 3),
                       ["roadmap", "A", "--set", "3", "--supports", "2"])
        XCTAssertEqual(PlanMutation.supports(nil).argv(project: "A", index: 3),
                       ["roadmap", "A", "--set", "3", "--supports", ""])
        XCTAssertEqual(PlanMutation.commitment(true).argv(project: "A", index: 3),
                       CommandemWeek.mutationArgs(ref: "A#3", committed: false))
        XCTAssertEqual(PlanMutation.commitment(false).argv(project: "A", index: 3),
                       CommandemWeek.mutationArgs(ref: "A#3", committed: true))
        XCTAssertFalse(PlanMutation.due("next week").isValid)
        XCTAssertTrue(PlanMutation.due(nil).isValid)
    }

    func testOptimisticApplyProjectsEveryCarriedField() {
        let m = mission("A", 1, id: "m-00000001")
        let s = PlanState(missions: [m, mission("A", 2)], committed: [])
        XCTAssertEqual(PlanMutation.title("X").apply(to: s, missionKey: m.id).missions[0].title, "X")
        XCTAssertEqual(PlanMutation.status("done").apply(to: s, missionKey: m.id).missions[0].status, "done")
        XCTAssertEqual(PlanMutation.due("2026-10-01").apply(to: s, missionKey: m.id).missions[0].due, "2026-10-01")
        XCTAssertEqual(PlanMutation.commitment(true).apply(to: s, missionKey: m.id).committed, ["A#1"])
        let applied = PlanMutation.status("done").apply(to: s, missionKey: m.id)
        XCTAssertEqual(applied.missions[1], s.missions[1], "only the target mission changes")
        XCTAssertEqual(applied.missions[0].missionID, "m-00000001")
    }

    func testFailureRollsBackExactPriorValueWithCausalError() async {
        let m = mission("A", 4, id: "m-0000000a", due: "2026-09-30")
        let initial = PlanState(missions: [m], committed: ["A#4"])
        var seen: [PlanState] = []
        let mutator = PlanMutator(state: initial,
                                  run: { _ in Self.result(false, "commandem: roadmap write refused") },
                                  resolveIndex: { _, _ in 4 })
        mutator.onStateChange = { seen.append($0) }
        let err = await mutator.submit(.due("2026-10-15"), to: m)
        XCTAssertEqual(seen.first?.missions[0].due, "2026-10-15", "optimistic value shown first")
        XCTAssertEqual(mutator.state, initial, "prior value restored exactly")
        let e = try! XCTUnwrap(err)
        XCTAssertEqual(e.project, "A")
        XCTAssertEqual(e.field, "due")
        XCTAssertEqual(e.command, ["roadmap", "A", "--set", "4", "--due", "2026-10-15"])
        XCTAssertTrue(e.message.contains("commandem roadmap A --set 4 --due 2026-10-15"))
        XCTAssertTrue(e.message.contains("roadmap write refused"))

        let err2 = await mutator.submit(.commitment(false), to: m)
        XCTAssertNotNil(err2)
        XCTAssertEqual(mutator.state.committed, ["A#4"])
    }

    func testSuccessKeepsProjection() async {
        let m = mission("A", 1)
        let mutator = PlanMutator(state: PlanState(missions: [m], committed: []),
                                  run: { _ in Self.result(true) }, resolveIndex: { _, _ in nil })
        let err = await mutator.submit(.status("now"), to: m)
        XCTAssertNil(err)
        XCTAssertEqual(mutator.state.missions[0].status, "now")
    }

    private func slowRunner(_ rec: Recorder) -> PlanMutator.Runner {
        { argv in
            await rec.begin(argv)
            try? await Task.sleep(nanoseconds: 40_000_000)
            await rec.end(argv)
            return Self.result(true)
        }
    }

    func testSameProjectWritesSerializeInOrder() async {
        let rec = Recorder()
        let a1 = mission("A", 1), a2 = mission("A", 2)
        let mutator = PlanMutator(state: PlanState(missions: [a1, a2], committed: []),
                                  run: slowRunner(rec), resolveIndex: { _, _ in nil })
        async let x = mutator.submit(.status("now"), to: a1)
        async let y = mutator.submit(.title("Second"), to: a2)
        async let z = mutator.submit(.commitment(true), to: a1)
        _ = await (x, y, z)
        let maxA = await rec.maxInFlight["A"]
        XCTAssertEqual(maxA, 1, "writes to one project never overlap")
        let calls = await rec.calls
        XCTAssertEqual(calls.count, 3)
    }

    func testDifferentProjectsRunConcurrently() async {
        let rec = Recorder()
        let a = mission("A", 1), b = mission("B", 1)
        let mutator = PlanMutator(state: PlanState(missions: [a, b], committed: []),
                                  run: slowRunner(rec), resolveIndex: { _, _ in nil })
        async let x = mutator.submit(.status("now"), to: a)
        async let y = mutator.submit(.status("now"), to: b)
        _ = await (x, y)
        let overlap = await rec.maxGlobal
        XCTAssertEqual(overlap, 2, "independent projects may write at the same time")
    }

    func testIndexResolvedFromDurableIDAtExecution() async {
        let rec = Recorder()
        let m = mission("A", 5, id: "m-12345678")
        let mutator = PlanMutator(state: PlanState(missions: [m], committed: []),
                                  run: slowRunner(rec),
                                  resolveIndex: { p, id in p == "A" && id == "m-12345678" ? 2 : nil })
        let err = await mutator.submit(.status("now"), to: m)
        XCTAssertNil(err)
        let calls = await rec.calls
        XCTAssertEqual(calls, [["roadmap", "A", "--set", "2", "--status", "now"]],
                       "the reordered mission's current index is written, never the stale one")
    }

    func testStaleIDRefusesAndNeverRetargets() async {
        let rec = Recorder()
        let m = mission("A", 5, id: "m-deadbeef", status: "next")
        let initial = PlanState(missions: [m], committed: [])
        let mutator = PlanMutator(state: initial, run: slowRunner(rec), resolveIndex: { _, _ in nil })
        let err = await mutator.submit(.status("done"), to: m)
        let calls = await rec.calls
        XCTAssertTrue(calls.isEmpty, "no write runs against an unresolved id")
        XCTAssertEqual(mutator.state, initial)
        XCTAssertTrue(try XCTUnwrap(err).message.contains("m-deadbeef no longer resolves"))
    }
}

import XCTest
@testable import CommandemMenuBar

/// The Plan's typed mutation layer (design-521 slice item 3): every edit maps to
/// one existing CLI argv, projects optimistically, rolls back exactly with a
/// causal error, serializes per project, and resolves the mission index from
/// its durable id at execution time. All CLI access is a fake closure.
@MainActor
final class PlanMutationTests: XCTestCase {
    private func mission(_ project: String, _ index: Int, id: String? = "auto",
                         title: String = "T", status: String = "next",
                         due: String? = nil) -> CommandemRoadmapBoard.Mission {
        CommandemRoadmapBoard.Mission(project: project, workingDir: "/tmp/\(project)",
                                      missionID: id == "auto" ? String(format: "m-%08x", index) : id,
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
            let p = argv[0] == "week" ? String(argv[2].split(separator: "@")[0]) : argv[1]
            inFlight[p, default: 0] += 1
            maxInFlight[p] = max(maxInFlight[p] ?? 0, inFlight[p]!)
            globalInFlight += 1
            maxGlobal = max(maxGlobal, globalInFlight)
        }
        func end(_ argv: [String]) {
            let p = argv[0] == "week" ? String(argv[2].split(separator: "@")[0]) : argv[1]
            inFlight[p, default: 0] -= 1
            globalInFlight -= 1
        }
    }

    /// Holds the first write until the test has submitted and observed the
    /// newer optimistic edit. This names the ordering the regression needs;
    /// sibling `async let`s do not guarantee which child starts first.
    actor OrderedFailureGate {
        private var firstStarted = false
        private var firstReleased = false
        private var startWaiters: [CheckedContinuation<Void, Never>] = []
        private var releaseWaiters: [CheckedContinuation<Void, Never>] = []

        func run() async -> Bool {
            guard !firstStarted else { return true }
            firstStarted = true
            startWaiters.forEach { $0.resume() }
            startWaiters.removeAll()
            if !firstReleased {
                await withCheckedContinuation { releaseWaiters.append($0) }
            }
            return false
        }

        func waitForFirstStart() async {
            guard !firstStarted else { return }
            await withCheckedContinuation { startWaiters.append($0) }
        }

        func releaseFirst() {
            firstReleased = true
            releaseWaiters.forEach { $0.resume() }
            releaseWaiters.removeAll()
        }
    }

    func testEachMutationMapsToOneExistingArgv() {
        XCTAssertEqual(PlanMutation.title("New").argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       ["roadmap", "A", "--set", "3", "--title", "New"])
        XCTAssertEqual(PlanMutation.status("now").argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       ["roadmap", "A", "--set", "3", "--status", "now"])
        XCTAssertEqual(PlanMutation.due("2026-10-01").argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       ["roadmap", "A", "--set", "3", "--due", "2026-10-01"])
        XCTAssertEqual(PlanMutation.due(nil).argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       ["roadmap", "A", "--set", "3", "--due", ""])
        XCTAssertEqual(PlanMutation.supports("2").argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       ["roadmap", "A", "--set", "3", "--supports", "2"])
        XCTAssertEqual(PlanMutation.supports(nil).argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       ["roadmap", "A", "--set", "3", "--supports", ""])
        XCTAssertEqual(PlanMutation.priority(2).argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       ["roadmap", "A", "--set", "3", "--priority", "2"])
        XCTAssertEqual(PlanMutation.estimate("M").argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       ["roadmap", "A", "--set", "3", "--estimate", "M"])
        XCTAssertEqual(PlanMutation.plannedStart("2026-10-01").argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       ["roadmap", "A", "--set", "3", "--planned-start", "2026-10-01"])
        XCTAssertEqual(PlanMutation.dependencies(["B@m-12345678", "C@m-abcdef12"]).argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       ["roadmap", "A", "--set", "3", "--depends-on", "B@m-12345678,C@m-abcdef12"])
        XCTAssertEqual(PlanMutation.commitment(true).argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       CommandemWeek.mutationArgs(ref: "A@m-0000abcd", committed: false))
        XCTAssertEqual(PlanMutation.commitment(false).argv(project: "A", index: 3, missionID: "m-0000abcd"),
                       CommandemWeek.mutationArgs(ref: "A@m-0000abcd", committed: true))
        XCTAssertFalse(PlanMutation.due("next week").isValid)
        XCTAssertTrue(PlanMutation.due(nil).isValid)
        XCTAssertFalse(PlanMutation.estimate("XXL").isValid)
        XCTAssertFalse(PlanMutation.plannedEnd("next week").isValid)
    }

    func testDependencyInputTrimsAndDropsEmptySegments() {
        XCTAssertEqual(PlanDependencyInput.refs(from: " B@m-12345678, ,C@m-abcdef12 "),
                       ["B@m-12345678", "C@m-abcdef12"])
        XCTAssertEqual(PlanDependencyInput.refs(from: ""), [])
    }

    func testOptimisticApplyProjectsEveryCarriedField() {
        let m = mission("A", 1, id: "m-00000001")
        let s = PlanState(missions: [m, mission("A", 2)], committed: [])
        XCTAssertEqual(PlanMutation.title("X").apply(to: s, missionKey: m.id).missions[0].title, "X")
        XCTAssertEqual(PlanMutation.status("done").apply(to: s, missionKey: m.id).missions[0].status, "done")
        XCTAssertEqual(PlanMutation.due("2026-10-01").apply(to: s, missionKey: m.id).missions[0].due, "2026-10-01")
        XCTAssertEqual(PlanMutation.priority(3).apply(to: s, missionKey: m.id).missions[0].priority, 3)
        XCTAssertEqual(PlanMutation.estimate("s").apply(to: s, missionKey: m.id).missions[0].estimate, "S")
        XCTAssertEqual(PlanMutation.plannedStart("2026-09-28").apply(to: s, missionKey: m.id).missions[0].plannedStart, "2026-09-28")
        XCTAssertEqual(PlanMutation.dependencies(["B@m-12345678"]).apply(to: s, missionKey: m.id).missions[0].dependsOn, ["B@m-12345678"])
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
                                  run: { _ in Self.result(true) }, resolveIndex: { _, _ in 1 })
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
                                  run: slowRunner(rec), resolveIndex: { _, id in id == a2.missionID ? 2 : 1 })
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
                                  run: slowRunner(rec), resolveIndex: { _, _ in 1 })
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

    func testIndexComesFromStoredManifestIndexNotArrayPosition() throws {
        // A group-shared roadmap: two shared-source missions merged ahead of the
        // local ones, and the local ones emitted out of manifest order.
        let json = """
        {"project":"A","shared_source":"Base","local_mission_count":2,"missions":[
          {"id":"m-00000b01","index":1,"title":"shared one"},
          {"id":"m-00000b02","index":2,"title":"shared two"},
          {"id":"m-000000a2","index":2,"title":"local second"},
          {"id":"m-000000a1","index":1,"title":"local first"}]}
        """.data(using: .utf8)!
        XCTAssertEqual(PlanMutator.manifestIndex(fromRoadmapJSON: json, id: "m-000000a2"), 2,
                       "array position is 3; the stored manifest index is 2")
        XCTAssertEqual(PlanMutator.manifestIndex(fromRoadmapJSON: json, id: "m-000000a1"), 1)
        XCTAssertNil(PlanMutator.manifestIndex(fromRoadmapJSON: json, id: "m-00000b01"),
                     "a shared-source mission lives in another manifest and is never a local --set target")
        let plain = """
        {"project":"A","missions":[{"id":"m-000000c3","index":3},{"id":"m-000000c1","index":1}]}
        """.data(using: .utf8)!
        XCTAssertEqual(PlanMutator.manifestIndex(fromRoadmapJSON: plain, id: "m-000000c1"), 1)
    }

    func testStoredIndexFlowsIntoArgv() async throws {
        let rec = Recorder()
        let json = """
        {"project":"A","missions":[{"id":"m-000000a2","index":2},{"id":"m-000000a1","index":1}]}
        """.data(using: .utf8)!
        let m = mission("A", 1, id: "m-000000a2")  // displayed first; manifest index 2
        let mutator = PlanMutator(state: PlanState(missions: [m], committed: []),
                                  run: slowRunner(rec),
                                  resolveIndex: { _, id in PlanMutator.manifestIndex(fromRoadmapJSON: json, id: id) })
        _ = await mutator.submit(.title("Renamed"), to: m)
        let calls = await rec.calls
        XCTAssertEqual(calls, [["roadmap", "A", "--set", "2", "--title", "Renamed"]])
    }

    func testNilIDRefusesWithCausalErrorAndRunsNothing() async throws {
        let rec = Recorder()
        let m = mission("A", 3, id: nil, title: "Legacy", status: "next")
        let initial = PlanState(missions: [m], committed: [])
        let mutator = PlanMutator(state: initial, run: slowRunner(rec), resolveIndex: { _, _ in 3 })
        let result = await mutator.submit(.status("now"), to: m)
        let err = try XCTUnwrap(result)
        let calls = await rec.calls
        XCTAssertTrue(calls.isEmpty, "no argv runs for a mission without a durable id")
        XCTAssertEqual(mutator.state, initial, "nothing projected")
        XCTAssertEqual(err.project, "A")
        XCTAssertEqual(err.field, "status")
        XCTAssertTrue(err.message.contains("no durable id"))
        XCTAssertTrue(err.message.contains("Legacy"))
    }

    func testNewerSameFieldEditSurvivesOlderFailure() async {
        let m = mission("A", 1, id: "m-000000f1", title: "Original")
        let gate = OrderedFailureGate()
        let mutator = PlanMutator(state: PlanState(missions: [m], committed: []),
                                  run: { _ in
                                      await gate.run()
                                          ? Self.result(true)
                                          : Self.result(false, "write refused")
                                  },
                                  resolveIndex: { _, _ in 1 })
        let older = Task { await mutator.submit(.title("Older"), to: m) }
        await gate.waitForFirstStart()

        let projected = expectation(description: "newer edit projected while older write is in flight")
        mutator.onStateChange = { state in
            if state.missions.first?.title == "Newer" { projected.fulfill() }
        }
        let newer = Task { await mutator.submit(.title("Newer"), to: m) }
        await fulfillment(of: [projected], timeout: 1)
        await gate.releaseFirst()

        let (e1, e2) = await (older.value, newer.value)
        XCTAssertNotNil(e1, "the older failure is still reported")
        XCTAssertNil(e2)
        XCTAssertEqual(mutator.state.missions[0].title, "Newer",
                       "rollback of the older write must not clobber the newer optimistic value")
    }

    func testFailedEditRestoresWhenNoNewerEdit() {
        let m = mission("A", 1, id: "m-000000f2", title: "Original")
        let prior = PlanState(missions: [m], committed: [])
        let opt = PlanMutation.title("Mine").apply(to: prior, missionKey: m.id)
        let newer = PlanMutation.title("Theirs").apply(to: opt, missionKey: m.id)
        XCTAssertEqual(PlanMutator.revert(.title("Mine"), key: m.id, prior: prior, optimistic: opt, into: opt)
                        .missions[0].title, "Original")
        XCTAssertEqual(PlanMutator.revert(.title("Mine"), key: m.id, prior: prior, optimistic: opt, into: newer)
                        .missions[0].title, "Theirs")
    }

    func testCommitmentRunsExactlyOneArgvWithoutResolving() async {
        let rec = Recorder()
        actor Count { var n = 0; func bump() { n += 1 } }
        let resolves = Count()
        let m = mission("A", 7, id: "m-0000beef")
        let mutator = PlanMutator(state: PlanState(missions: [m], committed: []),
                                  run: slowRunner(rec),
                                  resolveIndex: { _, _ in await resolves.bump(); return 7 })
        let err = await mutator.submit(.commitment(true), to: m)
        XCTAssertNil(err)
        let calls = await rec.calls
        XCTAssertEqual(calls, [CommandemWeek.mutationArgs(ref: "A@m-0000beef", committed: false)])
        let n = await resolves.n
        XCTAssertEqual(n, 0, "the Week commit takes the durable ref; no roadmap --json lookup")
    }
}

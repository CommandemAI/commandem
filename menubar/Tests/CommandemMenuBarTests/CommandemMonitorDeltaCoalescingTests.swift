import XCTest
@testable import CommandemMenuBar

// Mechanism 3 ($HOME/Library/Application Support/commandem/orchestration/
// evidence/roadmap-stall-20261029/FINDINGS.md): two hang samples caught
// CommandemMonitor.applying(_:to:) spending ~87-90% of main-thread time in a
// full dictionary rebuild + full stable sort run SYNCHRONOUSLY on every
// single `monitor_delta` stream line, with no coalescing of a backlog. The
// fix batches a run of consecutive monitor_delta lines (CommandemStream's
// pendingMonitorDeltas -> flushMonitorDeltas) and applies the whole batch in
// one CommandemMonitor.applying(_:to:) BATCH call (one dictionary rebuild,
// one final sort).
//
// This file proves two things with COUNTS, not timing (the dev machine is
// loaded by parallel lanes -- timing is not evidence here, per CLAUDE.md's
// "a soak rate measured on a busy machine is not evidence" lesson):
//   1. Correctness: a property-style test comparing the new batch applying
//      against an independent oracle that reproduces the exact PRE-FIX
//      per-delta algorithm, over many random delta sequences.
//   2. The actual cost reduction, and a regression probe: CommandemMonitor's
//      own DEBUG-only sortInvocations/dictionaryRebuilds counters, and a
//      CommandemStream-level probe asserting a run of N monitor_delta LINES
//      costs exactly one sort/rebuild -- which fails the moment a future
//      change reverts to applying each line immediately.
@MainActor
final class CommandemMonitorDeltaCoalescingTests: XCTestCase {

    // MARK: - Fixtures

    private func signalJSON(id: String, severity: String, observedAt: String) -> String {
        """
        {"id":"\(id)","source":"runs","kind":"run","state":"executing","severity":"\(severity)",\
        "summary":"s","evidence":"e","observed_at":"\(observedAt)","fresh_until":"2099-01-01T00:00:00Z",\
        "project":"P","references":[],"actions":[]}
        """
    }

    private func snapshotJSON(generation: String, signals: [(id: String, severity: String, observedAt: String)]) -> String {
        let sigs = signals.map { signalJSON(id: $0.id, severity: $0.severity, observedAt: $0.observedAt) }
            .joined(separator: ",")
        return """
        {"schema_version":1,"generation":"\(generation)","generated_at":"2026-10-29T00:00:00Z",\
        "signals":[\(sigs)],"sources":{}}
        """
    }

    private func makeSnapshot(generation: String,
                              signals: [(id: String, severity: String, observedAt: String)]) throws -> CommandemMonitor.Snapshot {
        try JSONDecoder().decode(CommandemMonitor.Snapshot.self,
                                 from: Data(snapshotJSON(generation: generation, signals: signals).utf8))
    }

    private func deltaJSON(base: String, generation: String,
                           upsert: [(id: String, severity: String, observedAt: String)],
                           remove: [String]) -> String {
        let ups = upsert.map { signalJSON(id: $0.id, severity: $0.severity, observedAt: $0.observedAt) }
            .joined(separator: ",")
        let rem = remove.map { "\"\($0)\"" }.joined(separator: ",")
        return """
        {"schema_version":1,"base_generation":"\(base)","generation":"\(generation)",\
        "generated_at":"2026-10-29T00:00:00Z","upsert":[\(ups)],"remove":[\(rem)],"sources":{}}
        """
    }

    private func makeDelta(base: String, generation: String,
                           upsert: [(id: String, severity: String, observedAt: String)] = [],
                           remove: [String] = []) throws -> CommandemMonitor.Delta {
        try JSONDecoder().decode(CommandemMonitor.Delta.self,
                                 from: Data(deltaJSON(base: base, generation: generation,
                                                      upsert: upsert, remove: remove).utf8))
    }

    // MARK: - Independent oracle (the exact PRE-FIX algorithm, kept here as
    // ground truth; do not "simplify" this to call production code).

    private func oracleApplySingle(_ delta: CommandemMonitor.Delta,
                                   to snapshot: CommandemMonitor.Snapshot) -> CommandemMonitor.Snapshot? {
        guard delta.schemaVersion == snapshot.schemaVersion,
              let generation = snapshot.generation,
              generation == delta.baseGeneration else { return nil }
        var byID = Dictionary(uniqueKeysWithValues: snapshot.signals.map { ($0.id, $0) })
        for id in delta.remove { byID.removeValue(forKey: id) }
        for signal in delta.upsert { byID[signal.id] = signal }
        let rank = ["critical": 0, "warning": 1, "info": 2, "healthy": 3]
        let signals = byID.values.sorted {
            let left = rank[$0.severity] ?? 4, right = rank[$1.severity] ?? 4
            if left != right { return left < right }
            if $0.observedAt != $1.observedAt { return $0.observedAt > $1.observedAt }
            return $0.id < $1.id
        }
        return CommandemMonitor.Snapshot(schemaVersion: snapshot.schemaVersion, generation: delta.generation,
                                         generatedAt: delta.generatedAt, signals: signals, sources: delta.sources)
    }

    private func oracleApplySequentially(_ deltas: [CommandemMonitor.Delta],
                                         to snapshot: CommandemMonitor.Snapshot) -> CommandemMonitor.Snapshot? {
        var current = snapshot
        for delta in deltas {
            guard let next = oracleApplySingle(delta, to: current) else { return nil }
            current = next
        }
        return current
    }

    // Deterministic RNG so the property test is reproducible, not flaky.
    private struct SeededGenerator: RandomNumberGenerator {
        private var state: UInt64
        init(seed: UInt64) { state = seed == 0 ? 0xdead_beef : seed }
        mutating func next() -> UInt64 {
            state ^= state << 13
            state ^= state >> 7
            state ^= state << 17
            return state
        }
    }

    // MARK: - Property test: batch applying == oracle's sequential fold

    func testBatchApplyingMatchesOracleOverRandomDeltaSequences() throws {
        let severities = ["critical", "warning", "info", "healthy", "unknown"]
        let idPool = (0..<8).map { "sig:\($0)" }

        for seed: UInt64 in 1...200 {
            var rng = SeededGenerator(seed: seed)
            let base = try makeSnapshot(generation: "g0", signals: [
                ("sig:0", "info", "2026-10-29T00:00:00Z"),
                ("sig:1", "warning", "2026-10-29T00:00:01Z"),
            ])
            var deltas: [CommandemMonitor.Delta] = []
            var currentGen = "g0"
            let count = Int.random(in: 1...10, using: &rng)
            for i in 0..<count {
                let nextGen = "g\(i + 1)"
                let upsertCount = Int.random(in: 0...3, using: &rng)
                let upsert = (0..<upsertCount).map { j -> (id: String, severity: String, observedAt: String) in
                    let id = idPool[Int.random(in: 0..<idPool.count, using: &rng)]
                    let sev = severities[Int.random(in: 0..<severities.count, using: &rng)]
                    return (id, sev, "2026-10-29T00:0\((i + j) % 6):00Z")
                }
                let removeCount = Int.random(in: 0...2, using: &rng)
                let remove = (0..<removeCount).map { _ in idPool[Int.random(in: 0..<idPool.count, using: &rng)] }
                let delta = try makeDelta(base: currentGen, generation: nextGen, upsert: upsert, remove: remove)
                deltas.append(delta)
                currentGen = nextGen
            }

            let oracleResult = oracleApplySequentially(deltas, to: base)
            let batchResult = CommandemMonitor.applying(deltas, to: base)
            XCTAssertEqual(batchResult, oracleResult,
                           "seed \(seed): batch applying diverged from the sequential oracle")
        }
    }

    func testBatchApplyingRejectsABrokenChainLikeTheOracleDoes() throws {
        let base = try makeSnapshot(generation: "g0", signals: [("sig:0", "info", "2026-10-29T00:00:00Z")])
        let good = try makeDelta(base: "g0", generation: "g1", upsert: [("sig:1", "warning", "2026-10-29T00:00:01Z")])
        // Second delta's base_generation ("wrong") does not chain off "g1" --
        // a corrupted/out-of-order backlog. Both the oracle and the batch
        // path must refuse rather than silently apply a mismatched delta.
        let broken = try makeDelta(base: "wrong", generation: "g2", remove: ["sig:0"])
        XCTAssertNil(oracleApplySequentially([good, broken], to: base))
        XCTAssertNil(CommandemMonitor.applying([good, broken], to: base))
    }

    // MARK: - Counts, not timing

    func testBatchingNDeltasCostsOneSortNotN() throws {
        let base = try makeSnapshot(generation: "g0", signals: [
            ("sig:0", "info", "2026-10-29T00:00:00Z"),
            ("sig:1", "warning", "2026-10-29T00:00:01Z"),
        ])
        var deltas: [CommandemMonitor.Delta] = []
        var gen = "g0"
        for i in 1...20 {
            let next = "g\(i)"
            deltas.append(try makeDelta(base: gen, generation: next,
                                        upsert: [("sig:\(i % 4)", "critical", "2026-10-29T00:00:0\(i % 6):00Z")]))
            gen = next
        }

        // BEFORE (today's pre-coalescing shape): N sequential single-delta
        // calls, exactly as CommandemStream used to make once per LINE.
        CommandemMonitor.resetApplyProbe()
        var sequential = base
        for delta in deltas {
            sequential = try XCTUnwrap(CommandemMonitor.applying(delta, to: sequential))
        }
        let beforeSorts = CommandemMonitor.sortInvocations
        let beforeRebuilds = CommandemMonitor.dictionaryRebuilds
        XCTAssertEqual(beforeSorts, deltas.count,
                       "N sequential single-delta applies must cost N sorts (this is the backlog-amplified shape being fixed)")
        XCTAssertEqual(beforeRebuilds, deltas.count)

        // AFTER: the same N deltas applied as one batch.
        CommandemMonitor.resetApplyProbe()
        let batched = try XCTUnwrap(CommandemMonitor.applying(deltas, to: base))
        let afterSorts = CommandemMonitor.sortInvocations
        let afterRebuilds = CommandemMonitor.dictionaryRebuilds
        XCTAssertEqual(afterSorts, 1, "batching \(deltas.count) deltas must cost exactly one sort")
        XCTAssertEqual(afterRebuilds, 1, "batching \(deltas.count) deltas must cost exactly one dictionary rebuild")

        // Reported counts (visible in test output / CI log): the actual
        // reduction measured by this probe, for this dispatch's report.
        print("CommandemMonitor applying counts for N=\(deltas.count) deltas: " +
              "sequential sorts=\(beforeSorts) rebuilds=\(beforeRebuilds) -> " +
              "batched sorts=\(afterSorts) rebuilds=\(afterRebuilds)")

        XCTAssertEqual(batched, sequential, "batched result must equal the sequential result byte-for-byte")
    }

    // MARK: - Stream-level regression probe: a run of N monitor_delta LINES
    // must coalesce into one flush, not N. Reverting CommandemStream to
    // apply each monitor_delta line immediately (the pre-fix shape) makes
    // this fail.

    private func fixture() -> (CommandemModel, CommandemStream) {
        let suite = "test.monitor-coalescing." + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false,
            manifestMirrorSync: { _ in })
        return (model, CommandemStream(model: model, diagnosticsSink: { _ in }))
    }

    private func monitorSnapshotLine(generation: String,
                                     signals: [(id: String, severity: String, observedAt: String)]) -> Data {
        Data("""
        {"event":"monitor_snapshot","generation":"\(generation)",\
        "snapshot":\(snapshotJSON(generation: generation, signals: signals))}
        """.utf8)
    }

    private func monitorDeltaLine(base: String, generation: String,
                                  upsert: [(id: String, severity: String, observedAt: String)] = [],
                                  remove: [String] = []) -> Data {
        Data("""
        {"event":"monitor_delta","delta":\(deltaJSON(base: base, generation: generation, upsert: upsert, remove: remove))}
        """.utf8)
    }

    func testStreamCoalescesARunOfMonitorDeltaLinesIntoOneSort() throws {
        let (model, stream) = fixture()
        stream.handle(line: monitorSnapshotLine(generation: "g0", signals: [
            ("sig:0", "info", "2026-10-29T00:00:00Z"),
        ]))
        XCTAssertNotNil(model.monitorSnapshot)

        CommandemMonitor.resetApplyProbe()
        var gen = "g0"
        let deltaCount = 15
        for i in 1...deltaCount {
            let next = "g\(i)"
            stream.handle(line: monitorDeltaLine(
                base: gen, generation: next,
                upsert: [("sig:\(i % 3)", "critical", "2026-10-29T00:00:0\(i % 6):00Z")]))
            gen = next
            // Nothing has forced a flush yet (no non-monitor_delta line has
            // arrived): the real fix must not sort per line.
            XCTAssertEqual(CommandemMonitor.sortInvocations, 0,
                           "monitor_delta line \(i) must not sort immediately -- it should accumulate")
        }

        // A non-monitor_delta line (e.g. the next keepalive snapshot) is
        // what flushes the accumulated run -- exactly once.
        stream.handle(line: monitorSnapshotLine(generation: gen, signals: [
            ("sig:0", "info", "2026-10-29T00:00:00Z"),
        ]))
        XCTAssertEqual(CommandemMonitor.sortInvocations, 1,
                       "a run of \(deltaCount) monitor_delta lines must flush as exactly ONE sort, " +
                       "not \(deltaCount) -- a regression here is the Mechanism 3 bug returning")
    }

    func testStreamFlushesTrailingPendingDeltasAtEndOfHandling() throws {
        // Even with no FOLLOWING line to trigger a flush, the pending batch
        // must still land in model.monitorSnapshot once explicitly flushed
        // (runOnce calls this at EOF; this test calls the same production
        // entry point a line-ending flush would use).
        let (model, stream) = fixture()
        stream.handle(line: monitorSnapshotLine(generation: "g0", signals: [
            ("sig:0", "info", "2026-10-29T00:00:00Z"),
        ]))
        stream.handle(line: monitorDeltaLine(base: "g0", generation: "g1",
                                             upsert: [("sig:1", "critical", "2026-10-29T00:00:01Z")]))
        stream.handle(line: monitorDeltaLine(base: "g1", generation: "g2", remove: ["sig:0"]))
        // Nothing has flushed yet.
        XCTAssertEqual(model.monitorSnapshot?.generation, "g0")

        stream.flushMonitorDeltas()

        XCTAssertEqual(model.monitorSnapshot?.generation, "g2")
        XCTAssertFalse(model.monitorSnapshot?.signals.contains { $0.id == "sig:0" } ?? true)
        XCTAssertTrue(model.monitorSnapshot?.signals.contains { $0.id == "sig:1" } ?? false)
    }
}

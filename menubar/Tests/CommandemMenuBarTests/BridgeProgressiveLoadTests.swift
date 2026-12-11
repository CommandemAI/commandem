import XCTest
@testable import CommandemMenuBar

/// Mission 1374: the first Bridge paint must not wait on the slowest read.
/// Under load the full `squadron ls --json` took 76 s while `--brief` took 0.67 s.
final class BridgeProgressiveLoadTests: XCTestCase {
    private final class Gate: @unchecked Sendable {
        private let lock = NSLock()
        private var open = false
        func release() { lock.lock(); open = true; lock.unlock() }
        func wait() async {
            while true {
                lock.lock(); let o = open; lock.unlock()
                if o { return }
                try? await Task.sleep(nanoseconds: 10_000_000)
            }
        }
    }

    private final class Log: @unchecked Sendable {
        private let lock = NSLock()
        private(set) var verbs: [String] = []
        func add(_ v: String) { lock.lock(); verbs.append(v); lock.unlock() }
    }

    private func ok(_ s: String) -> CommandemExec.Result { .init(ok: true, output: s, stderr: "", exitCode: 0) }

    private func reads(gate: Gate, log: Log) -> BridgeLive.Reads {
        BridgeLive.Reads(capture: { [self] args, _ in
            log.add(args.joined(separator: " "))
            switch args.first ?? "" {
            case "squadron":
                if args.contains("--brief") { return ok(#"{"squadrons":[{"id":"sq-brief","title":"brief"}]}"#) }
                await gate.wait()
                return ok(#"{"squadrons":[{"id":"sq-full","title":"full"}]}"#)
            case "queue":
                return args.contains("--receipts") ? ok(#"{"receipts":[]}"#) : ok("[]")
            default:
                return ok("{}")
            }
        }, snapshot: { nil })
    }

    /// A slow full squadron read must not hold back the other sections: the
    /// first publish carries the brief squadrons while the full read is gated.
    func testFirstPublishDoesNotWaitOnTheSlowSquadronRead() async throws {
        let gate = Gate(), log = Log()
        let first = expectation(description: "a publish arrives while the full squadron read is still blocked")
        first.assertForOverFulfill = false
        let seen = SeenBox()
        let task = Task {
            await BridgeLive.load(reads: reads(gate: gate, log: log), firstLoad: true, publish: { snap in
                let r = snap.result
                seen.add(r)
                if r.input.squadrons?.first?.id == "sq-brief" { first.fulfill() }
            })
        }
        await fulfillment(of: [first], timeout: 3)
        gate.release()
        let final = await task.value
        XCTAssertEqual(final.input.squadrons?.first?.id, "sq-full", "full details land after the first paint")
        XCTAssertTrue(log.verbs.contains { $0.hasPrefix("squadron ls --json --brief") }, "first load reads brief")
    }

    private func seedResult() -> BridgeLive.Result {
        var input = BridgeInput()
        input.squadrons = [try! JSONDecoder().decode(SquadronJSON.self, from: Data(#"{"id":"sq-seed"}"#.utf8))]
        return BridgeLive.Result(input: input, runProjects: [:])
    }

    private func failingFull(log: Log) -> BridgeLive.Reads {
        BridgeLive.Reads(capture: { [self] args, _ in
            log.add(args.joined(separator: " "))
            switch args.first ?? "" {
            case "squadron":
                if args.contains("--brief") { return ok(#"{"squadrons":[{"id":"sq-brief"}]}"#) }
                return .init(ok: false, output: "", stderr: "timed out", exitCode: 1)
            case "queue":
                return args.contains("--receipts") ? ok(#"{"receipts":[]}"#) : ok("[]")
            default:
                return ok("{}")
            }
        }, snapshot: { nil })
    }

    /// Review fix 3: a refresh whose full read fails keeps the seeded rows.
    func testFailedFullReadOnRefreshKeepsSeededSquadrons() async {
        let final = await BridgeLive.load(reads: failingFull(log: Log()), firstLoad: false, seed: seedResult(), publish: { _ in })
        XCTAssertEqual(final.input.squadrons?.first?.id, "sq-seed")
    }

    /// Review fix 4: a failed full read keeps the brief rows on the first load.
    func testFailedFullReadKeepsBriefRows() async {
        let final = await BridgeLive.load(reads: failingFull(log: Log()), firstLoad: true, publish: { _ in })
        XCTAssertEqual(final.input.squadrons?.first?.id, "sq-brief")
    }

    /// Review fix 1: snapshot numbers rise with every publish.
    func testSnapshotsCarryRisingSequence() async {
        let seqs = SeqBox()
        _ = await BridgeLive.load(reads: failingFull(log: Log()), firstLoad: true, publish: { seqs.add($0.sequence) })
        XCTAssertGreaterThan(seqs.values.count, 2)
        XCTAssertEqual(Set(seqs.values).count, seqs.values.count, "every snapshot has its own number")
        XCTAssertEqual(seqs.values.last, seqs.values.max(), "the final snapshot is the newest")
    }

    /// Review fix 1: an older snapshot that lands last must not replace a newer one.
    @MainActor func testStaleSnapshotCannotOverwriteANewerOne() {
        let sections = BridgeSections()
        var newer = BridgeInput(); newer.runs = []; newer.signals = []
        var older = BridgeInput(); older.squadronsFailure = "older"
        XCTAssertTrue(sections.accept(.init(sequence: 5, result: .init(input: newer, runProjects: [:]))))
        XCTAssertFalse(sections.accept(.init(sequence: 3, result: .init(input: older, runProjects: [:]))))
        XCTAssertNil(sections.base?.input.squadronsFailure, "the newer snapshot survives")
    }

    /// Review fix 2: only the newest reload may write the pane.
    func testOlderReloadIsNotCurrent() {
        let gate = BridgeReloadGate()
        let first = gate.begin()
        let second = gate.begin()
        XCTAssertFalse(gate.isCurrent(first))
        XCTAssertTrue(gate.isCurrent(second))
    }

    private final class SeqBox: @unchecked Sendable {
        private let lock = NSLock()
        private(set) var values: [Int] = []
        func add(_ v: Int) { lock.lock(); values.append(v); lock.unlock() }
    }

    private final class SeenBox: @unchecked Sendable {
        private let lock = NSLock()
        private var items: [BridgeLive.Result] = []
        func add(_ r: BridgeLive.Result) { lock.lock(); items.append(r); lock.unlock() }
    }
}

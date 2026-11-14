import XCTest
@testable import CommandemMenuBar

@MainActor
final class AccountUsageStoreTests: XCTestCase {
    private actor Script {
        var results: [CommandemExec.Result]
        var calls: [[String]] = []
        init(_ results: [CommandemExec.Result]) { self.results = results }
        func next(_ args: [String]) -> CommandemExec.Result {
            calls.append(args)
            return results.isEmpty
                ? CommandemExec.Result(ok: false, output: "", stderr: "script exhausted", exitCode: 1)
                : results.removeFirst()
        }
    }

    private static let good = """
    {"schema_version":1,"demotions":0,"escalations":0,
     "cache":{"state":"stale","as_of":"2026-11-13T14:05:00Z","stale_after_seconds":900,"detail":"old"},
     "lanes_at_limit":[{"provider":"codex","account":"work","tabs":2}],"lanes_at_limit_status":"available",
     "rows":[{"provider":"codex","account":"work","kind":"subscription","window":"7d","evidence":"reported",
              "used_pct":97,"amount_usd":null,"freshness":1200,"source":"s","limit_state":"at","cache_state":"stale"}]}
    """
    private func ok(_ text: String) -> CommandemExec.Result {
        CommandemExec.Result(ok: true, output: text, stderr: "", exitCode: 0)
    }
    private func failed(_ reason: String) -> CommandemExec.Result {
        CommandemExec.Result(ok: false, output: "", stderr: reason, exitCode: 1)
    }
    private func makeStore(_ script: Script) -> AccountUsageStore {
        AccountUsageStore(fetch: { _, args in await script.next(args) })
    }

    func testFailedReadKeepsPreviousRowsAndSetsError() async {
        let script = Script([ok(Self.good), failed("commandem: boom"), ok(Self.good)])
        let store = makeStore(script)
        XCTAssertNil(store.snapshot, "nothing is shown as loaded before the first read")
        await store.refresh()
        XCTAssertEqual(store.rows?.count, 1)
        XCTAssertNil(store.lastError)
        let first = store.snapshot

        await store.refresh()
        XCTAssertEqual(store.snapshot, first, "a failed read must keep the previous rows")
        XCTAssertEqual(store.lastError, "commandem: boom")

        await store.refresh()
        XCTAssertNil(store.lastError, "the next success clears the error")
    }

    func testStaleAndEmptyLabelsSurviveDecoding() {
        guard case .snapshot(let snap) = AccountUsageStore.decode(ok: true, output: Self.good, stderr: "") else {
            return XCTFail("did not decode")
        }
        XCTAssertEqual(snap.cache?.cacheState, .stale)
        XCTAssertEqual(snap.rows[0].cacheState, .stale)
        XCTAssertEqual(snap.rows[0].limitState, .at)
        XCTAssertEqual(snap.lanesAtLimit, [FleetLanesAtLimit(provider: "codex", account: "work", tabs: 2)])

        let empty = """
        {"schema_version":1,"cache":{"state":"empty","stale_after_seconds":900,"detail":"none"},"lanes_at_limit":[],
         "rows":[{"provider":"claude","account":"default","kind":"subscription","window":"7d","used_pct":null,
                  "amount_usd":null,"freshness":null,"source":"s","limit_state":"unknown","cache_state":"empty"}]}
        """
        guard case .snapshot(let none) = AccountUsageStore.decode(ok: true, output: empty, stderr: "") else {
            return XCTFail("did not decode")
        }
        XCTAssertEqual(none.cache?.cacheState, .empty)
        XCTAssertNil(none.rows[0].used_pct, "an empty cache is a label, never a zero")
        XCTAssertEqual(none.rows[0].limitState, .unknown)
    }

    func testOlderBinaryWithoutNewFieldsStillDecodesAsUnknown() {
        let old = #"{"schema_version":1,"rows":[{"provider":"claude","kind":"subscription","window":"5h","used_pct":97,"source":"s"}]}"#
        guard case .snapshot(let snap) = AccountUsageStore.decode(ok: true, output: old, stderr: "") else {
            return XCTFail("did not decode")
        }
        XCTAssertEqual(snap.rows[0].limitState, .unknown, "Swift never derives a threshold itself")
        XCTAssertNil(snap.cache)
        XCTAssertEqual(snap.lanesAtLimit, [])
    }

    func testUndecodableAndUnknownSchemaAreFailuresNotEmptyLists() {
        XCTAssertEqual(AccountUsageStore.decode(ok: true, output: "not json", stderr: ""),
                       .failure("The usage read returned output that could not be decoded."))
        guard case .failure = AccountUsageStore.decode(ok: true, output: #"{"schema_version":2,"rows":[]}"#, stderr: "") else {
            return XCTFail("an unknown schema must not decode as rows")
        }
    }

    func testRefreshCallsOnlyTheCachedVerbAndWarmProbesThenRereads() async {
        let script = Script([ok(Self.good), ok("{}"), ok(Self.good)])
        let store = makeStore(script)
        await store.refresh()
        var calls = await script.calls
        XCTAssertEqual(calls, [["usage", "--fleet", "--json", "--cached"]])
        await store.warm()
        calls = await script.calls
        XCTAssertEqual(Array(calls.suffix(2)), [["usage", "--fleet", "--json"], ["usage", "--fleet", "--json", "--cached"]])
    }

    /// The Home widget no longer owns a private fetch of the usage rows.
    func testHomeReadsTheSharedStore() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let home = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/HomeCommandCenter.swift"), encoding: .utf8)
        XCTAssertFalse(home.contains("as: FleetUsageEnvelope.self"))
        XCTAssertTrue(home.contains("AccountUsageStore.shared"))
    }
}

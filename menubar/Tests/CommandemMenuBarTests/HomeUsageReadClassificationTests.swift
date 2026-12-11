import XCTest
@testable import CommandemMenuBar

@MainActor
final class HomeUsageReadClassificationTests: XCTestCase {
    func testSuccessfulUnreportedAndNotApplicableQuotaIsNotAReadFailure() async {
        let source = """
        {"schema_version":1,"lanes_at_limit_coverage":"partial","rows":[
          {"provider":"local","kind":"local","window":"plan","evidence":"not_applicable","used_pct":null,"source":"owned fixture"},
          {"provider":"codex","kind":"subscription","window":"5h","evidence":"unreported","used_pct":null,"source":"owned fixture"}]}
        """
        let store = AccountUsageStore(fetch: { _, _ in
            .init(ok: true, output: source, stderr: "", exitCode: 0)
        })
        await store.refresh()
        XCTAssertNotNil(store.snapshot, "a successful typed read is data even without a quota percentage")
        XCTAssertNil(store.lastError, "unsupported quota/partial lane coverage is not a failed read")
        XCTAssertEqual(store.rows?.count, 2)
        XCTAssertTrue(store.rows?.allSatisfy { $0.used_pct == nil } == true)
        XCTAssertEqual(HomeQuotaState.from(rows: store.rows, loaded: store.lastError != nil), .unreported,
                       "unknown quota must not become0% or a CLI-read failure")
    }

    /// Mission m-bd04e4a5. A cache read that fails after a good read keeps the
    /// old rows (the store marks them stale). Home must not draw that kept
    /// percentage as a current quota.
    func testRetainedQuotaAfterReadFailureIsLabeledStaleNotFresh() async {
        let good = """
        {"schema_version":1,"rows":[
          {"provider":"claude","kind":"subscription","window":"5h","evidence":"measured","used_pct":91,"freshness":0,"cache_state":"fresh","source":"owned fixture"}]}
        """
        final class Script: @unchecked Sendable { var calls = 0 }
        let script = Script()
        let store = AccountUsageStore(fetch: { _, _ in
            script.calls += 1
            return script.calls == 1
                ? .init(ok: true, output: good, stderr: "", exitCode: 0)
                : .init(ok: false, output: "", stderr: "cache unreadable", exitCode: 1)
        })
        await store.refresh()
        XCTAssertEqual(HomeQuotaState.from(rows: store.rows, loaded: store.lastError != nil),
                       .reported(label: "claude 5h", pct: 91), "a good read is shown as current")
        await store.refresh()
        XCTAssertNotNil(store.lastError)
        let state = HomeQuotaState.from(rows: store.rows, loaded: store.lastError != nil)
        XCTAssertTrue(state.text.contains("stale"), "a retained percentage after a failed read must say it is stale, got \(state.text)")
        XCTAssertNil(state.fraction, "a stale percentage must not drive a fresh-looking meter")
        XCTAssertNotEqual(state.tone, .needsYou, "a stale reading must not raise a current alarm")
    }
}

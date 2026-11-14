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
}

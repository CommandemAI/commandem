import XCTest
@testable import CommandemMenuBar

@MainActor
final class UsageLaneCoverageWireSemanticsTests: XCTestCase {
    private func rows(source: String, coverage: String?) throws -> [ProfileMenuRow] {
        let extra = coverage.map { ",\"lanes_at_limit_coverage\":\"\($0)\"" } ?? ""
        let raw = """
        {"schema_version":1,"rows":[],"lanes_at_limit_status":"\(source)","lanes_at_limit":[{"provider":"codex","account":"work","tabs":2}]\(extra)}
        """
        guard case .snapshot(let snapshot) = AccountUsageStore.decode(ok: true, output: raw, stderr: "") else {
            XCTFail("owned wire fixture did not decode")
            return []
        }
        var input = ProfileMenuInput(rows: snapshot.rows)
        input.lanesAtLimit = snapshot.lanesAtLimit
        // This local name is legacy from the candidate, not the frozen wire
        // contract. The decoder must now populate it from the NEW coverage key.
        input.lanesAtLimitStatus = snapshot.lanesAtLimitStatus
        return ProfileMenuBuilder.rows(input)
    }

    func testLegacyReadableLedgerWithoutCoverageCannotClaimExactLimitedCount() throws {
        let row = try XCTUnwrap(rows(source: "available", coverage: nil).first { $0.action == .openLimitedChats })
        XCTAssertTrue(row.title.contains("Last recorded"), "LEGACY_SOURCE_READABILITY_IS_NOT_JOIN_COVERAGE")
        XCTAssertTrue(row.title.contains("2 chats"), "unknown coverage must retain the known positive")
    }

    func testAdditiveCoverageRatherThanLegacySourceStatusControlsExactness() throws {
        let partial = try XCTUnwrap(rows(source: "available", coverage: "partial").first { $0.action == .openLimitedChats })
        XCTAssertTrue(partial.title.contains("Last recorded"), "NEW_COVERAGE_WAS_IGNORED")
        let future = try XCTUnwrap(rows(source: "available", coverage: "future-coverage").first { $0.action == .openLimitedChats })
        XCTAssertTrue(future.title.contains("Last recorded"))
        // Independent parser control: do not treat the legacy field as an alias
        // or fall back to it when a newer producer explicitly reports coverage.
        let available = try XCTUnwrap(rows(source: "invalid", coverage: "available").first { $0.action == .openLimitedChats })
        XCTAssertEqual(available.title, ProfileMenuBuilder.limitedChatsTitle(2))
    }
}

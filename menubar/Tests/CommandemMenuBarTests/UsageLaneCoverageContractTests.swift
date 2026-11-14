import Foundation
import XCTest
@testable import CommandemMenuBar

/// Compile-valid before the new mirror exists: the raw contract is the red
/// gate; existing UI APIs prove unknown coverage stays conservative.
final class UsageLaneCoverageContractTests: XCTestCase {
    func testPassiveLaneCoverageHasItsOwnCanonicalDomain() throws {
        var path = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { path.deleteLastPathComponent() }
        let data = try Data(contentsOf: path.appendingPathComponent("contract/vocab.json"))
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        let states = try XCTUnwrap(object["usage_lane_coverage_states"] as? [String],
                                  "LANE_COVERAGE_DOMAIN_MISSING: cache age is not passive lane coverage")
        XCTAssertEqual(Set(states), Set(["available", "missing", "invalid", "partial", "stale"]))
        XCTAssertEqual(states.count, Set(states).count, "a canonical vocabulary cannot duplicate members")
    }

    func testMissingInvalidPartialStaleAndFutureCoverageNeverMakeAnExactCount() {
        for raw in [nil, "missing", "invalid", "partial", "stale", "future-coverage"] as [String?] {
            var input = ProfileMenuInput(rows: [])
            input.lanesAtLimitStatus = raw
            input.lanesAtLimit = [.init(provider: "codex", account: "work", tabs: 2)]
            let rows = ProfileMenuBuilder.rows(input)
            let row = rows.first { $0.action == .openLimitedChats }
            XCTAssertTrue(row?.title.contains("Last recorded") == true, "uncertain \(raw ?? "legacy nil") coverage needs a qualified positive")
            XCTAssertTrue(row?.title.contains("2 chats") == true, "a known positive cannot be hidden")
            XCTAssertNotEqual(row?.title, ProfileMenuBuilder.limitedChatsTitle(2))
            input.lanesAtLimit = []
            XCTAssertTrue(ProfileMenuBuilder.rows(input).contains { $0.title.contains("count is unknown") })
        }
        var healthy = ProfileMenuInput(rows: [])
        healthy.lanesAtLimitStatus = "available"
        healthy.lanesAtLimit = [.init(provider: "codex", account: "work", tabs: 2)]
        XCTAssertTrue(ProfileMenuBuilder.rows(healthy).contains { $0.title == ProfileMenuBuilder.limitedChatsTitle(2) },
                      "the available healthy opposite must remain exact")
    }
}

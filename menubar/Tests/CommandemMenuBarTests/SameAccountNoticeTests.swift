import XCTest
@testable import CommandemMenuBar

// `usage --fleet --json` may carry `same_account` (additive). The app shows the
// warning beside an account that shares its sign-in with another named account.
final class SameAccountNoticeTests: XCTestCase {
    private let withGroup = """
    {"schema_version":1,"rows":[],"same_account":[
      {"provider":"codex","accounts":["default","reg"],"fingerprint":"abc123def456",
       "owner_step":"Sign reg in as its own account (commandem model --agent codex --sign-in --account reg)."}]}
    """
    private let withoutGroup = #"{"schema_version":1,"rows":[]}"#

    func testEnvelopeDecodesTheAdditiveFieldAndIgnoresItsAbsence() throws {
        let a = try JSONDecoder().decode(FleetUsageEnvelope.self, from: Data(withGroup.utf8))
        XCTAssertEqual(a.same_account?.count, 1)
        XCTAssertEqual(a.same_account?.first?.accounts, ["default", "reg"])
        let b = try JSONDecoder().decode(FleetUsageEnvelope.self, from: Data(withoutGroup.utf8))
        XCTAssertNil(b.same_account, "an older binary (no field) must decode as no duplicate")
    }

    func testNoticeNamesTheOtherAccountAndTheOwnerStepOnlyForMembers() throws {
        let group = try XCTUnwrap(JSONDecoder().decode(FleetUsageEnvelope.self, from: Data(withGroup.utf8)).same_account?.first)
        let notice = try XCTUnwrap(group.notice(for: "reg"))
        XCTAssertTrue(notice.contains("same account as default"), notice)
        XCTAssertTrue(notice.contains("--sign-in --account reg"), notice)
        XCTAssertTrue(notice.contains("no headroom"), notice)
        XCTAssertNotNil(group.notice(for: "DEFAULT"), "account names compare case-insensitively")
        XCTAssertNil(group.notice(for: "other"), "an account outside the group gets no warning")
    }

    func testNoFingerprintOrIdentifierIsShownToTheOwner() throws {
        let group = try XCTUnwrap(JSONDecoder().decode(FleetUsageEnvelope.self, from: Data(withGroup.utf8)).same_account?.first)
        XCTAssertFalse(try XCTUnwrap(group.notice(for: "reg")).contains("abc123def456"))
    }
}

import XCTest
@testable import CommandemMenuBar

final class ManifestPrivacyTests: XCTestCase {
    func testLegacyManifestPayloadGetsSafePrivacyDefaults() throws {
        let fields = try JSONDecoder().decode(
            ManifestFields.self,
            from: Data(#"{"name":"Demo","working_dir":"/tmp/demo"}"#.utf8)
        )
        XCTAssertEqual(fields.privacy.classification, "")
        XCTAssertTrue(fields.privacy.restricted_paths.isEmpty)
		XCTAssertEqual(fields.budget_tokens_week, 0)
		XCTAssertEqual(fields.limits.on_exhausted, "")
		XCTAssertTrue(fields.limits.failover.isEmpty)
    }

    func testPrivacyFieldsRoundTripThroughAppPayload() throws {
        var fields = ManifestFields()
        fields.name = "Demo"
        fields.privacy.classification = "restricted"
        fields.privacy.minimum_posture = "local"
        fields.privacy.restricted_paths = ["private/**"]
        let data = try JSONEncoder().encode(fields)
        let decoded = try JSONDecoder().decode(ManifestFields.self, from: data)
        XCTAssertEqual(decoded, fields)
    }

	func testLimitFieldsRoundTripThroughAppPayload() throws {
		var fields = ManifestFields()
		fields.limits.on_exhausted = "failover"
		fields.limits.wait_max = "6h"
		fields.limits.failover = ["model:small", "account:personal"]
		fields.limits.then = "queue"
		fields.limits.notify = false
		fields.limits.windows = ["seven_day": "wait"]
		let data = try JSONEncoder().encode(fields)
		let decoded = try JSONDecoder().decode(ManifestFields.self, from: data)
		XCTAssertEqual(decoded, fields)
	}

	func testTokenBudgetRoundTripsThroughAppPayload() throws {
		var fields = ManifestFields()
		fields.budget_tokens_week = 2_500_000
		let data = try JSONEncoder().encode(fields)
		let decoded = try JSONDecoder().decode(ManifestFields.self, from: data)
		XCTAssertEqual(decoded.budget_tokens_week, 2_500_000)
	}
}

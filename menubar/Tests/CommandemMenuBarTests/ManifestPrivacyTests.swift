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
}

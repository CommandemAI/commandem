import XCTest
import AgentCatalogContract

final class AgentCatalogDecodingTests: XCTestCase {
    private func decode(_ json: String) throws -> AgentCatalogResponse {
        try JSONDecoder().decode(AgentCatalogResponse.self, from: Data(json.utf8))
    }

    func testEmptyCatalog() throws {
        let value = try decode(#"{"schema_version":1,"catalog":[]}"#)
        XCTAssertEqual(value.schemaVersion, 1)
        XCTAssertEqual(value.catalog, [])
    }

    func testOrderedDiscoveryAndEscapedWireField() throws {
        let value = try decode(#"{"schema_version":1,"catalog":[{"id":"antigravity","label":"Antigravity","models":{"static":[{"id":"model-a","label":"Model A"}],"discover_cmd":["model","--agent","antigravity","--json"],"effort_levels":["low","medium","high"]}}]}"#)
        let row = try XCTUnwrap(value.catalog?.first)
        XCTAssertEqual(row.id, "antigravity")
        XCTAssertEqual(row.models.static?.first?.id, "model-a")
        XCTAssertEqual(row.models.discoverCmd, ["model", "--agent", "antigravity", "--json"])
        XCTAssertEqual(row.models.effortLevels, ["low", "medium", "high"])
    }

    func testPresentNullCatalogIsDistinctFromMissing() throws {
        XCTAssertNil(try decode(#"{"schema_version":1,"catalog":null}"#).catalog)
        XCTAssertThrowsError(try decode(#"{"schema_version":1}"#))
    }

    func testPresentNullModelArraysAreDistinctFromMissing() throws {
        let prefix = #"{"schema_version":1,"catalog":[{"id":"test","label":"Test","models":"#
        let suffix = "}]}"
        let value = try decode(prefix + #"{"static":null,"discover_cmd":null,"effort_levels":null}"# + suffix)
        let models = try XCTUnwrap(value.catalog?.first?.models)
        XCTAssertNil(models.static)
        XCTAssertNil(models.discoverCmd)
        XCTAssertNil(models.effortLevels)
        for missing in ["static", "discover_cmd", "effort_levels"] {
            var fields: [String: Any] = ["static": [], "discover_cmd": [], "effort_levels": []]
            fields.removeValue(forKey: missing)
            let data = try JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys])
            let body = try XCTUnwrap(String(data: data, encoding: .utf8))
            XCTAssertThrowsError(try decode(prefix + body + suffix), missing)
        }
    }

    func testMalformedArrayElementsRefuse() throws {
        for (field, invalid) in [("static", "[false]"), ("discover_cmd", "[42]"), ("effort_levels", "[null]")] {
            var fields = ["static": "[]", "discover_cmd": "[]", "effort_levels": "[]"]
            fields[field] = invalid
            let body = fields.keys.sorted().map { "\"\($0)\":\(fields[$0]!)" }.joined(separator: ",")
            let json = #"{"schema_version":1,"catalog":[{"id":"test","label":"Test","models":{"# + body + "}}]}"
            XCTAssertThrowsError(try decode(json), field)
        }
    }
}

import XCTest
@testable import CommandemMenuBar

final class DecodingTests: XCTestCase {

    // A lossy array drops a single malformed element (one bad project =>
    // one missing sidebar row) instead of failing the whole decode.
    private struct LossyWrap: Decodable {
        let items: [CommandemProject]
        let dropped: Int
        enum CodingKeys: String, CodingKey { case items }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            var arr = try c.nestedUnkeyedContainer(forKey: .items)
            (items, dropped) = try decodeLossyArray(CommandemProject.self, from: &arr)
        }
    }

    func testLossyArrayDropsMalformedElement() throws {
        // Middle element is missing the required `name` -> dropped.
        let json = """
        {"items":[
          {"name":"a","working_dir":"/a"},
          {"working_dir":"/b"},
          {"name":"c","working_dir":"/c"}
        ]}
        """
        let w = try JSONDecoder().decode(LossyWrap.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(w.items.map(\.name), ["a", "c"], "good projects survive")
        XCTAssertEqual(w.dropped, 1, "one malformed project counted as dropped")
    }

    func testLossyArrayAllGood() throws {
        let json = #"{"items":[{"name":"a","working_dir":"/a"}]}"#
        let w = try JSONDecoder().decode(LossyWrap.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(w.dropped, 0)
        XCTAssertEqual(w.items.count, 1)
    }

    // A renamed/dropped numeric field defaults to 0 rather than failing
    // the whole usage Report decode (which would blank the pane).
    func testUsageTolerantToRenamedNumeric() throws {
        // "output_tokens" renamed to "out_tokens" (a Go-side drift).
        let json = """
        {"total":{"sessions":2,"user_messages":5,"assistant_messages":5,
                  "input_tokens":100,"out_tokens":200},
         "projects":[]}
        """
        let r = try JSONDecoder().decode(CommandemUsage.Report.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(r.total.sessions, 2, "present fields still decode")
        XCTAssertEqual(r.total.outputTokens, 0, "the renamed field degrades to 0, not a decode failure")
    }
}

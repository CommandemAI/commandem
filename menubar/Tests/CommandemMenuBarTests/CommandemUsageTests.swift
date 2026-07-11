import XCTest
@testable import CommandemMenuBar

// Tests for CommandemUsage: decodes `commandem usage --json` for the
// toolbar Usage sheet. Pure data shape; the Go side owns
// aggregation.
final class CommandemUsageTests: XCTestCase {

    func testDecodeReportWithProjects() throws {
        // `commandem usage --json` shape: a top-level total plus
        // per-project array. Pinning both ends.
        let json = """
        {
          "total":{"sessions":12,"user_messages":300,"assistant_messages":300,
                   "input_tokens":4096000,"output_tokens":1024000},
          "projects":[
            {"name":"Commandem","sessions":7,"user_messages":120,
             "assistant_messages":120,"input_tokens":1024000,"output_tokens":512000},
            {"name":"Claimer","sessions":5,"user_messages":180,
             "assistant_messages":180,"input_tokens":3072000,"output_tokens":512000}
          ]
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemUsage.Report.self, from: json)
        XCTAssertEqual(r.total.sessions, 12)
        XCTAssertEqual(r.projects.count, 2)
        XCTAssertEqual(r.projects[0].name, "Commandem")
        XCTAssertEqual(r.projects[1].inputTokens, 3_072_000)
    }

    func testDecodeReportEmptyProjects() throws {
        // No claude usage at all yet -- zeros across the board, empty
        // projects array.
        let json = """
        {
          "total":{"sessions":0,"user_messages":0,"assistant_messages":0,
                   "input_tokens":0,"output_tokens":0},
          "projects":[]
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemUsage.Report.self, from: json)
        XCTAssertEqual(r.total.sessions, 0)
        XCTAssertEqual(r.projects.count, 0)
    }
}

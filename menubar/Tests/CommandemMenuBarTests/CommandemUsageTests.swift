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
            {"name":"Climber","sessions":5,"user_messages":180,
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

    func testDecodeBothTrafficLightWindows() throws {
        // The live headless signal: 5h + 7d windows with status + resets_at.
        let json = """
        {
          "total":{"sessions":1,"user_messages":1,"assistant_messages":1,
                   "input_tokens":1,"output_tokens":1},
          "windows":[
            {"type":"five_hour","status":"allowed_warning","overage":false,
             "resets_at":"2026-08-23T02:50:00Z","stale":true},
            {"type":"seven_day","status":"rejected","overage":true,
             "resets_at":"2026-08-25T19:00:00Z","stale":false}
          ],
          "projects":[]
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemUsage.Report.self, from: json)
        XCTAssertEqual(r.windows?.count, 2)
        XCTAssertEqual(r.windows?[0].type, "five_hour")
        XCTAssertEqual(r.windows?[0].status, "allowed_warning")
        XCTAssertTrue(r.windows?[0].stale ?? false)
        XCTAssertEqual(r.windows?[1].type, "seven_day")
        XCTAssertTrue(r.windows?[1].overage ?? false)
        XCTAssertEqual(r.windows?[1].id, "seven_day")
    }

    func testDecodeReportWithoutWindowsIsNil() throws {
        // Additive/back-compat: an older payload with no `windows` key decodes.
        let json = """
        {"total":{"sessions":0,"user_messages":0,"assistant_messages":0,
                  "input_tokens":0,"output_tokens":0},"projects":[]}
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemUsage.Report.self, from: json)
        XCTAssertNil(r.windows)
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

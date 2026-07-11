import XCTest
@testable import CommandemMenuBar

// Tests for CommandemStats: decodes `commandem stats --json`. The struct
// is a thin mirror of the Go side, so the test pins the wire schema
// (snake_case -> Swift camelCase) and the nested Git/Claude shape.
final class CommandemStatsTests: XCTestCase {

    func testDecodeStatsFull() throws {
        let json = """
        {
          "project":"Commandem",
          "git":{"is_repo":true,"branch":"master","commits":42,"tracked_files":91},
          "claude":{"sessions":7,"user_messages":120,"assistant_messages":120,
                    "input_tokens":1024000,"output_tokens":512000}
        }
        """.data(using: .utf8)!
        let s = try JSONDecoder().decode(CommandemStats.Stats.self, from: json)
        XCTAssertEqual(s.project, "Commandem")
        XCTAssertTrue(s.git.isRepo)
        XCTAssertEqual(s.git.branch, "master")
        XCTAssertEqual(s.git.commits, 42)
        XCTAssertEqual(s.git.trackedFiles, 91)
        XCTAssertEqual(s.claude.sessions, 7)
        XCTAssertEqual(s.claude.userMessages, 120)
        XCTAssertEqual(s.claude.assistantMessages, 120)
        XCTAssertEqual(s.claude.inputTokens, 1_024_000)
        XCTAssertEqual(s.claude.outputTokens, 512_000)
    }

    func testDecodeStatsNonRepo() throws {
        // A project that isn't a git repo: is_repo=false + zero counts.
        // Branch is empty string in that case (not nil) per Go's
        // omitempty-on-numbers-only convention.
        let json = """
        {"project":"Tmp","git":{"is_repo":false,"branch":"","commits":0,"tracked_files":0},
         "claude":{"sessions":0,"user_messages":0,"assistant_messages":0,
                   "input_tokens":0,"output_tokens":0}}
        """.data(using: .utf8)!
        let s = try JSONDecoder().decode(CommandemStats.Stats.self, from: json)
        XCTAssertFalse(s.git.isRepo)
        XCTAssertEqual(s.git.branch, "")
        XCTAssertEqual(s.claude.sessions, 0)
    }
}

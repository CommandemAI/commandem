import XCTest
@testable import CommandemMenuBar

// Tests for CommandemConfig.Entry: decodes `commandem config --json`.
// The Config tab depends on this shape both to list files and to
// gate edit-mode (only the polaris.toml entry is writeable).
final class CommandemConfigTests: XCTestCase {

    func testDecodeEntryExisting() throws {
        let json = """
        {"name":"polaris.toml","path":"/Users/x/Code/p/polaris.toml",
         "exists":true,"size":487}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(CommandemConfig.Entry.self, from: json)
        XCTAssertEqual(e.name, "polaris.toml")
        XCTAssertEqual(e.path, "/Users/x/Code/p/polaris.toml")
        XCTAssertTrue(e.exists)
        XCTAssertEqual(e.size, 487)
        XCTAssertEqual(e.id, e.name,
                       "Identifiable id must equal name (each project has at most one of each kind)")
    }

    func testDecodeEntryAbsent() throws {
        let json = """
        {"name":".mcp.json","path":"/Users/x/Code/p/.mcp.json",
         "exists":false,"size":0}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(CommandemConfig.Entry.self, from: json)
        XCTAssertFalse(e.exists)
        XCTAssertEqual(e.size, 0)
    }

    func testDecodeEntryList() throws {
        // The Go side returns a JSON array; the decoder must handle
        // the typical 4-entry shape (CLAUDE.md, settings.json,
        // .mcp.json, polaris.toml) without issue.
        let json = """
        [{"name":"CLAUDE.md","path":"/p/CLAUDE.md","exists":true,"size":1024},
         {"name":"polaris.toml","path":"/p/polaris.toml","exists":true,"size":487},
         {"name":".mcp.json","path":"/p/.mcp.json","exists":false,"size":0}]
        """.data(using: .utf8)!
        let entries = try JSONDecoder().decode(
            [CommandemConfig.Entry].self, from: json)
        XCTAssertEqual(entries.count, 3)
        XCTAssertEqual(entries[1].name, "polaris.toml")
        XCTAssertFalse(entries[2].exists)
    }
}

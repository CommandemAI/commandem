import XCTest
@testable import CommandemMenuBar

// Tests for CommandemMonitor: decodes `commandem monitor --json` for
// the toolbar Monitor sheet. Pure data shape; the Go side owns
// the health checking and state persistence.
final class CommandemMonitorTests: XCTestCase {

    func testDecodeReportWithResults() throws {
        let json = """
        {
          "results": [
            {
              "project": "beacon",
              "url": "https://beacon.example.com/health",
              "status": "up",
              "status_code": 200,
              "latency_ms": 142,
              "checked_at": "2026-05-22T10:30:00Z"
            },
            {
              "project": "commandem",
              "url": "https://commandem.example.com/health",
              "status": "down",
              "status_code": 503,
              "latency_ms": 3012,
              "error": "HTTP 503",
              "checked_at": "2026-05-22T10:30:01Z"
            }
          ]
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemMonitor.Report.self, from: json)
        XCTAssertEqual(r.results.count, 2)
        XCTAssertEqual(r.results[0].project, "beacon")
        XCTAssertEqual(r.results[0].status, "up")
        XCTAssertEqual(r.results[0].latencyMS, 142)
        XCTAssertEqual(r.results[0].statusCode, 200)
        XCTAssertNil(r.results[0].error)
        XCTAssertEqual(r.results[1].project, "commandem")
        XCTAssertEqual(r.results[1].status, "down")
        XCTAssertEqual(r.results[1].error, "HTTP 503")
        XCTAssertEqual(r.results[1].checkedAt, "2026-05-22T10:30:01Z")
    }

    func testDecodeReportEmptyResults() throws {
        // No projects with health_url -- empty results array.
        let json = """
        {
          "results": []
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemMonitor.Report.self, from: json)
        XCTAssertEqual(r.results.count, 0)
    }

    func testDecodeResultWithoutOptionalFields() throws {
        // Minimal result: no status_code, no error (a successful up
        // check may omit error entirely).
        let json = """
        {
          "results": [
            {
              "project": "app",
              "url": "https://app.test/health",
              "status": "up",
              "latency_ms": 55,
              "checked_at": "2026-05-22T12:00:00Z"
            }
          ]
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemMonitor.Report.self, from: json)
        XCTAssertEqual(r.results.count, 1)
        XCTAssertNil(r.results[0].statusCode)
        XCTAssertNil(r.results[0].error)
    }

    func testMonitorStatusColor() {
        XCTAssertEqual(monitorStatusColor("up"), .up)
        XCTAssertEqual(monitorStatusColor("down"), .down)
        XCTAssertEqual(monitorStatusColor("unknown"), .unknown)
        XCTAssertEqual(monitorStatusColor("anything"), .unknown)
    }

    func testCheckResultIdentifiable() throws {
        let json = """
        {
          "results": [
            {
              "project": "myapp",
              "url": "https://myapp.test/health",
              "status": "up",
              "latency_ms": 10,
              "checked_at": "2026-05-22T09:00:00Z"
            }
          ]
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemMonitor.Report.self, from: json)
        // id == project for ForEach usage.
        XCTAssertEqual(r.results[0].id, "myapp")
    }
}

import XCTest
@testable import CommandemMenuBar

// Tests for CommandemHealth: decodes `commandem health --json` -- the
// cross-project engineering hygiene audit. Pure data shape; the Go
// side owns the checks and this file verifies the Swift decode layer.
final class CommandemHealthTests: XCTestCase {

    func testDecodeFullReport() throws {
        let json = """
        {
          "projects": [
            {
              "name": "commandem",
              "working_dir": "/Users/dev/Code/commandem",
              "passed": 5,
              "total": 7,
              "checks": [
                {
                  "name": "pre-commit",
                  "status": "pass",
                  "message": "hooks installed"
                },
                {
                  "name": "linter",
                  "status": "fail",
                  "message": "ruff.toml missing",
                  "fixable": true,
                  "fix_hint": "commandem health --apply"
                }
              ]
            },
            {
              "name": "beacon",
              "working_dir": "/Users/dev/Code/beacon",
              "passed": 4,
              "total": 4,
              "checks": [
                {
                  "name": "tests",
                  "status": "pass",
                  "message": "test files present"
                }
              ]
            }
          ]
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemHealth.Report.self, from: json)
        XCTAssertEqual(r.projects.count, 2)

        let p0 = r.projects[0]
        XCTAssertEqual(p0.name, "commandem")
        XCTAssertEqual(p0.workingDir, "/Users/dev/Code/commandem")
        XCTAssertEqual(p0.passed, 5)
        XCTAssertEqual(p0.total, 7)
        XCTAssertEqual(p0.checks.count, 2)

        let p1 = r.projects[1]
        XCTAssertEqual(p1.name, "beacon")
        XCTAssertEqual(p1.workingDir, "/Users/dev/Code/beacon")
        XCTAssertEqual(p1.passed, 4)
        XCTAssertEqual(p1.total, 4)
        XCTAssertEqual(p1.checks.count, 1)
    }

    func testDecodeCheckPassWithOptionals() throws {
        // A passing check with no fixable/fix_hint fields.
        let json = """
        {
          "name": "trunk-based",
          "status": "pass",
          "message": "default branch is master"
        }
        """.data(using: .utf8)!
        let c = try JSONDecoder().decode(CommandemHealth.Check.self, from: json)
        XCTAssertEqual(c.name, "trunk-based")
        XCTAssertEqual(c.status, "pass")
        XCTAssertEqual(c.message, "default branch is master")
        XCTAssertNil(c.fixable)
        XCTAssertNil(c.fixHint)
    }

    func testDecodeCheckFailWithFixHint() throws {
        let json = """
        {
          "name": "gitignore",
          "status": "fail",
          "message": ".build/ not in .gitignore",
          "fixable": true,
          "fix_hint": "commandem health --apply"
        }
        """.data(using: .utf8)!
        let c = try JSONDecoder().decode(CommandemHealth.Check.self, from: json)
        XCTAssertEqual(c.name, "gitignore")
        XCTAssertEqual(c.status, "fail")
        XCTAssertEqual(c.message, ".build/ not in .gitignore")
        XCTAssertEqual(c.fixable, true)
        XCTAssertEqual(c.fixHint, "commandem health --apply")
    }

    func testDecodeCheckSkipStatus() throws {
        let json = """
        {
          "name": "brief",
          "status": "skip",
          "message": "no directives.md found"
        }
        """.data(using: .utf8)!
        let c = try JSONDecoder().decode(CommandemHealth.Check.self, from: json)
        XCTAssertEqual(c.status, "skip")
    }

    func testDecodeCheckFixableExplicitlyFalse() throws {
        // fixable is present but false; fix_hint absent.
        let json = """
        {
          "name": "tests",
          "status": "fail",
          "message": "no test files found",
          "fixable": false
        }
        """.data(using: .utf8)!
        let c = try JSONDecoder().decode(CommandemHealth.Check.self, from: json)
        XCTAssertEqual(c.fixable, false)
        XCTAssertNil(c.fixHint)
    }

    func testDecodeReportEmptyProjects() throws {
        // No registered projects -- empty array.
        let json = """
        {
          "projects": []
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemHealth.Report.self, from: json)
        XCTAssertEqual(r.projects.count, 0)
    }

    func testDecodeProjectHealthEmptyChecks() throws {
        // A project where all checks were filtered out.
        let json = """
        {
          "projects": [
            {
              "name": "empty",
              "working_dir": "/tmp/empty",
              "passed": 0,
              "total": 0,
              "checks": []
            }
          ]
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemHealth.Report.self, from: json)
        XCTAssertEqual(r.projects.count, 1)
        XCTAssertEqual(r.projects[0].passed, 0)
        XCTAssertEqual(r.projects[0].total, 0)
        XCTAssertEqual(r.projects[0].checks.count, 0)
    }

    func testCheckIdentifiable() throws {
        let json = """
        {
          "name": "pre-commit",
          "status": "pass",
          "message": "hooks installed"
        }
        """.data(using: .utf8)!
        let c = try JSONDecoder().decode(CommandemHealth.Check.self, from: json)
        // id == name for ForEach usage.
        XCTAssertEqual(c.id, "pre-commit")
    }

    func testProjectHealthIdentifiable() throws {
        let json = """
        {
          "projects": [
            {
              "name": "myapp",
              "working_dir": "/Users/dev/Code/myapp",
              "passed": 3,
              "total": 5,
              "checks": []
            }
          ]
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemHealth.Report.self, from: json)
        // id == name for ForEach usage.
        XCTAssertEqual(r.projects[0].id, "myapp")
    }
}

import XCTest
@testable import CommandemMenuBar

// Phase 153: check output -> file:line findings, matched to the open file.
final class CheckFindingsTests: XCTestCase {

    func testParsesCompilerAndTestGrammar() {
        let text = """
        # github.com/x/y
        cmd/commandem/verbs.go:705:20: store.Reports undefined
        --- FAIL: TestThing (0.01s)
            verbs_test.go:42: expected 3, got 4
        internal/rules/urgency.go:12: something else
        prose with a colon: not a finding
        """
        let f = CheckFindings.parseText(text)
        XCTAssertEqual(f.count, 3, "\(f)")
        XCTAssertEqual(f[0].file, "cmd/commandem/verbs.go")
        XCTAssertEqual(f[0].line, 705)
        XCTAssertTrue(f[0].message.contains("store.Reports undefined"))
        XCTAssertEqual(f[1].file, "verbs_test.go")
        XCTAssertEqual(f[1].line, 42)
    }

    func testParseFromReportJSONFailingResultsOnly() {
        let json = Data("""
        {"report":{"results":[
          {"name":"go_build","ok":false,"msg":"pkg/a.go:7:2: undefined: X"},
          {"name":"go_vet","ok":true,"msg":"clean/never.go:1: should not appear"}
        ],"raw_output":"extra.go:9: raw finding"}}
        """.utf8)
        let f = CheckFindings.parse(reportJSON: json)
        let files = f.map(\.file)
        XCTAssertTrue(files.contains("pkg/a.go"), "\(files)")
        XCTAssertTrue(files.contains("extra.go"), "\(files)")
        XCTAssertFalse(files.contains("clean/never.go"), "passing result's msg leaked: \(files)")
    }

    func testMatchingBySuffixComponentsNotBasenameAlone() {
        let f = [
            CheckFindings.Finding(file: "pkg/a/util.go", line: 3, message: "m"),
            CheckFindings.Finding(file: "util.go", line: 9, message: "bare"),
        ]
        // Open pkg/b/util.go: the pkg/a one must NOT match; the bare-basename
        // one may (the tool gave no path to contradict).
        let m = CheckFindings.matching(f, openRelativePath: "pkg/b/util.go")
        XCTAssertEqual(m.map(\.line), [9], "\(m)")
        // Open pkg/a/util.go: both match.
        XCTAssertEqual(CheckFindings.matching(f, openRelativePath: "pkg/a/util.go").count, 2)
    }

    func testDedupes() {
        let text = "a.go:1: dup\na.go:1: dup\n"
        XCTAssertEqual(CheckFindings.parseText(text).count, 1)
    }
}

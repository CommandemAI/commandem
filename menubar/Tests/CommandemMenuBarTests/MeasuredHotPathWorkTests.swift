import Foundation
import XCTest
@testable import CommandemMenuBar

/// Structural gates for sampled hot paths. These count source constructor/
/// filesystem-resolution sites, not runtime allocations, syscalls or hang time.
final class MeasuredHotPathWorkTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        return try String(contentsOf: root.appendingPathComponent(name), encoding: .utf8)
    }
    private func section(_ source: String, from start: String, until end: String) throws -> String {
        let first = try XCTUnwrap(source.range(of: start), "HOT_PATH_INSTRUMENT_INVALID: missing start marker")
        let last = try XCTUnwrap(source.range(of: end, range: first.upperBound..<source.endIndex), "HOT_PATH_INSTRUMENT_INVALID: missing end marker")
        return String(source[first.lowerBound..<last.lowerBound])
    }
    private func code(_ source: String) -> String {
        source.split(separator: "\n", omittingEmptySubsequences: false)
            .filter { !$0.trimmingCharacters(in: .whitespaces).hasPrefix("//") }.joined(separator: "\n")
    }
    private func formatterConstructors(_ source: String) -> Int {
        code(source).components(separatedBy: "ISO8601DateFormatter(").count - 1
    }
    private func filesystemResolutionSites(_ source: String) -> [String] {
        let forbidden = ["URL(fileURLWithPath:", ".standardizedFileURL", ".resolvingSymlinksInPath(",
                         ".resourceValues(", ".attributesOfItem(", "lstat(", "stat("]
        return forbidden.filter { code(source).contains($0) }
    }
    func testStructuralInstrumentDetectsBadWorkAndAcceptsSharedPureControls() {
        XCTAssertEqual(formatterConstructors("let f = ISO8601DateFormatter()\nreturn f.date(from: text)"), 1)
        XCTAssertEqual(formatterConstructors("return ISODateCache.parse(text)"), 0)
        XCTAssertEqual(formatterConstructors("// ISO8601DateFormatter() is forbidden here"), 0)
        XCTAssertFalse(filesystemResolutionSites("return URL(fileURLWithPath: dir).standardizedFileURL").isEmpty)
        XCTAssertFalse(filesystemResolutionSites("let result = lstat(path, &info)").isEmpty)
        XCTAssertTrue(filesystemResolutionSites("return projection.workbenchNames.contains(project.name)").isEmpty)
    }
    func testOverviewParserReachedByMainRenderingAndCommitBatchConstructsNoPerCallFormatter() throws {
        let text = try section(source("ProjectOverviewModel.swift"), from: "enum OverviewDates {", until: "    /// Start-of-day")
        XCTAssertEqual(formatterConstructors(text), 0, "OVERVIEW_PARSER_STILL_CONSTRUCTS_FORMATTERS_PER_CALL")
        // The real batch must still route through the same parser whose
        // construction budget this gate checks, rather than a hidden copy.
        let batch = try section(source("ProjectOverviewTab.swift"), from: "    static func loadCommits(", until: "\n}\n")
        XCTAssertEqual(formatterConstructors(batch), 0)
        XCTAssertTrue(batch.contains("OverviewDates.parse") || batch.contains("ISODateCache.parse"), "HOT_PATH_INSTRUMENT_INVALID: review the changed commit parser receiver")
    }
    func testSidebarFooterDoesNotConstructAnISOParserForEachValue() throws {
        let text = try section(source("ProfileMenuBuilder.swift"), from: "enum ProfileUsageText {", until: "enum ProfileMenuBuilder {")
        XCTAssertEqual(formatterConstructors(text), 0, "SIDEBAR_FOOTER_STILL_CONSTRUCTS_AN_ISO_PARSER_PER_VALUE")
    }
    func testSidebarClassificationDoesNoFilesystemResolutionDuringRender() throws {
        let text = try section(source("SidebarTree.swift"), from: "enum SidebarTree {", until: "enum SidebarWorkbenchCounts {")
        XCTAssertTrue(filesystemResolutionSites(text).isEmpty,
                      "SIDEBAR_RENDER_REACHES_FILESYSTEM_NORMALIZATION: \(filesystemResolutionSites(text))")
    }
    func testExistingDateParserRetainsValidPlainFractionalOffsetAndInvalidControls() throws {
        let plain = try XCTUnwrap(OverviewDates.parse("2026-11-16T12:00:00Z"))
        XCTAssertEqual(OverviewDates.parse("2026-11-16T07:00:00-05:00"), plain)
        let fractional = try XCTUnwrap(OverviewDates.parse("2026-11-16T12:00:00.125Z"))
        XCTAssertEqual(fractional.timeIntervalSince(plain), 0.125, accuracy: 0.000_001,
                       "PERF_TREATMENT_MUST_NOT_FLOOR_FRACTIONAL_SECONDS")
        XCTAssertEqual(OverviewDates.parse("2026-11-16T07:00:00.125-05:00"), fractional)
        // Compare higher precision to the existing shared, non-normalizing
        // parser so platform-supported fractional resolution is preserved.
        for text in ["2026-11-16T12:00:00.123456789Z", "2026-11-16T07:00:00.123456789-05:00",
                     "1999-12-31T23:59:59Z", "0001-01-01T00:00:00Z"] {
            let literal = try XCTUnwrap(parseISO8601(text), "DATE_CONTROL_INSTRUMENT_INVALID: shared literal parser refused control")
            XCTAssertEqual(OverviewDates.parse(text), literal,
                           "shared performance helper must retain literal dates and platform fractional resolution")
        }
        XCTAssertNil(OverviewDates.parse(nil))
        XCTAssertNil(OverviewDates.parse("not-a-date"))
    }
    func testExistingSidebarClassifierKeepsTagBranchAndLexicalPathOpposites() throws {
        func project(_ path: String, tags: [String] = [], branch: String? = nil) throws -> CommandemProject {
            var wire: [String: Any] = ["name": "owned-classification", "working_dir": path, "tags": tags]
            if let branch { wire["git"] = ["branch": branch] }
            return try JSONDecoder().decode(CommandemProject.self, from: JSONSerialization.data(withJSONObject: wire))
        }
        XCTAssertTrue(SidebarTree.isWorkbench(try project("/owned/plain/project", tags: ["agent-worktree"])))
        XCTAssertTrue(SidebarTree.isWorkbench(try project("/owned/plain/project", branch: "agent/owned")))
        XCTAssertTrue(SidebarTree.isWorkbench(try project("/owned/worktrees/lane")))
        XCTAssertTrue(SidebarTree.isWorkbench(try project("/owned/worktrees/./lane/")))
        XCTAssertFalse(SidebarTree.isWorkbench(try project("/owned/worktrees")))
        XCTAssertFalse(SidebarTree.isWorkbench(try project("/owned/worktrees/nested/project")))
        XCTAssertFalse(SidebarTree.isWorkbench(try project("/owned/worktrees/../ordinary")))
        XCTAssertFalse(SidebarTree.isWorkbench(try project("")))
    }
}

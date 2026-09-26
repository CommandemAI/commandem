import XCTest
@testable import CommandemMenuBar

// The approval row's disclosure contract (home review C1): the pattern the
// Always menu SHOWS is the pattern that gets WRITTEN, it is the Go gate's
// derivation whenever the entry carries one, and the fallback is the FULL
// normalized command -- never token one. `rm -rf build/ && npm run docs`
// must never become an `rm` allow.
final class FleetRowsTests: XCTestCase {

    private func entry(tool: String = "Bash", preview: String,
                       pattern: String? = nil, kind: String? = nil) -> ApprovalEntryJSON {
        ApprovalEntryJSON(id: "a1", project: "p", tool: tool, preview: preview,
                          pattern: pattern, kind: kind)
    }

    func testCarriedPatternWinsVerbatim() {
        let e = entry(preview: "git push origin main", pattern: "git push")
        XCTAssertEqual(MissionApprovalRow.allowPattern(for: e), "git push")
    }

    func testFallbackIsFullCommandNeverTokenOne() {
        // The C1 case, pinned Swift-side too (an older Go core sends no
        // pattern; the fallback must still not widen the grant).
        let e = entry(preview: "rm -rf build/ && npm run docs")
        XCTAssertEqual(MissionApprovalRow.allowPattern(for: e),
                       "rm -rf build/ && npm run docs")
        // Whitespace-normalized, matching the Go gate's stored form.
        let e2 = entry(preview: "rm  -rf   build/")
        XCTAssertEqual(MissionApprovalRow.allowPattern(for: e2), "rm -rf build/")
    }

    func testNonBashFallsBackToToolName() {
        let e = entry(tool: "WebFetch", preview: "https://example.com")
        XCTAssertEqual(MissionApprovalRow.allowPattern(for: e), "WebFetch")
    }

    func testEmptyPatternStringFallsThrough() {
        let e = entry(preview: "go test ./...", pattern: "")
        XCTAssertEqual(MissionApprovalRow.allowPattern(for: e), "go test ./...")
    }

    func testStandingGrantSuppressedOnPerCallCards() {
        // Floor/elevated calls are per-call by construction (audit C3): the
        // home card must suppress Always exactly like the chat card does.
        XCTAssertFalse(MissionApprovalRow.standingGrantAllowed(
            entry(preview: "aws s3 ls", kind: "override")))
        XCTAssertFalse(MissionApprovalRow.standingGrantAllowed(
            entry(preview: "git push", kind: "elevated")))
        XCTAssertFalse(MissionApprovalRow.standingGrantAllowed(
            entry(preview: "git push origin main", kind: "cap")))
        XCTAssertTrue(MissionApprovalRow.standingGrantAllowed(
            entry(preview: "go test ./...", kind: "gate")))
        // An older core sends no kind: the ordinary-gate default applies.
        XCTAssertTrue(MissionApprovalRow.standingGrantAllowed(
            entry(preview: "go test ./...")))
    }
}

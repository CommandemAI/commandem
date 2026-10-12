import XCTest
@testable import CommandemMenuBar

// Pins ImportSelection's pure logic -- the Import-projects review sheet's
// selection model -- independent of SwiftUI rendering: search filtering,
// "Select all"/"Deselect all" acting on only the currently FILTERED rows
// (never a row hidden by the search box), already-registered rows staying
// permanently excluded from selection, and the "N of M selected" count.
final class ImportSelectionTests: XCTestCase {

    private func candidate(_ name: String, path: String? = nil, kind: String = "git",
                           alreadyRegistered: Bool = false, defaultSelected: Bool = true,
                           language: String? = nil) -> ScanCandidate {
        ScanCandidate(path: path ?? "/code/\(name)", name: name, kind: kind,
                     alreadyRegistered: alreadyRegistered,
                     detected: .init(checkCommand: nil, language: language),
                     defaultSelected: defaultSelected, reason: "git repository")
    }

    // MARK: filtering

    func testFilteredMatchesNameCaseInsensitive() {
        let candidates = [candidate("Alpha"), candidate("Beta"), candidate("Gamma")]
        let got = ImportSelection.filtered(candidates, query: "alp")
        XCTAssertEqual(got.map(\.name), ["Alpha"])
    }

    func testFilteredMatchesPath() {
        let candidates = [
            candidate("widget", path: "/code/teamA/widget"),
            candidate("widget", path: "/code/teamB/widget"),
        ]
        let got = ImportSelection.filtered(candidates, query: "teamB")
        XCTAssertEqual(got.map(\.path), ["/code/teamB/widget"])
    }

    func testFilteredEmptyQueryReturnsEverything() {
        let candidates = [candidate("Alpha"), candidate("Beta")]
        XCTAssertEqual(ImportSelection.filtered(candidates, query: "").count, 2)
        XCTAssertEqual(ImportSelection.filtered(candidates, query: "   ").count, 2)
    }

    func testFilteredNoMatchReturnsEmpty() {
        let candidates = [candidate("Alpha"), candidate("Beta")]
        XCTAssertTrue(ImportSelection.filtered(candidates, query: "zzz").isEmpty)
    }

    // MARK: select all / deselect all act on the FILTERED set only

    func testSelectAllActsOnlyOnFilteredRows() {
        let alpha = candidate("Alpha", path: "/code/alpha")
        let beta = candidate("Beta", path: "/code/beta")
        let all = [alpha, beta]
        let filteredToAlpha = ImportSelection.filtered(all, query: "alpha")

        let next = ImportSelection.selectAll(current: [], filtered: filteredToAlpha)

        XCTAssertEqual(next, ["/code/alpha"])
        XCTAssertFalse(next.contains("/code/beta"),
                       "selectAll must never select a row hidden by the current filter")
    }

    func testSelectAllPreservesSelectionOutsideTheFilter() {
        let alpha = candidate("Alpha", path: "/code/alpha")
        let beta = candidate("Beta", path: "/code/beta")
        let filteredToAlpha = ImportSelection.filtered([alpha, beta], query: "alpha")

        // Beta was already selected from a PRIOR, wider filter state.
        let next = ImportSelection.selectAll(current: ["/code/beta"], filtered: filteredToAlpha)

        XCTAssertEqual(next, ["/code/alpha", "/code/beta"])
    }

    func testSelectAllExcludesAlreadyRegisteredRows() {
        let newOne = candidate("Alpha", path: "/code/alpha", alreadyRegistered: false)
        let existing = candidate("Beta", path: "/code/beta", alreadyRegistered: true)
        let filtered = [newOne, existing]

        let next = ImportSelection.selectAll(current: [], filtered: filtered)

        XCTAssertEqual(next, ["/code/alpha"],
                       "an already-registered row must never become selected via Select all")
    }

    func testDeselectAllActsOnlyOnFilteredRows() {
        let alpha = candidate("Alpha", path: "/code/alpha")
        let beta = candidate("Beta", path: "/code/beta")
        let filteredToAlpha = ImportSelection.filtered([alpha, beta], query: "alpha")

        let next = ImportSelection.deselectAll(current: ["/code/alpha", "/code/beta"], filtered: filteredToAlpha)

        XCTAssertEqual(next, ["/code/beta"],
                       "deselectAll must leave a selected row outside the current filter untouched")
    }

    func testDeselectAllOnEmptyFilterIsANoOp() {
        let alpha = candidate("Alpha", path: "/code/alpha")
        let next = ImportSelection.deselectAll(current: ["/code/alpha"], filtered: [])
        XCTAssertEqual(next, ["/code/alpha"])
    }

    // MARK: default selection (right after a scan completes)

    func testDefaultSelectionIsExactlyTheGoComputedFlag() {
        let a = candidate("Alpha", path: "/code/alpha", defaultSelected: true)
        let b = candidate("Beta", path: "/code/beta", alreadyRegistered: true, defaultSelected: false)
        let c = candidate("Workspace", path: "/code/ws", kind: "workspace", defaultSelected: false)

        let selection = ImportSelection.defaultSelection([a, b, c])

        XCTAssertEqual(selection, ["/code/alpha"])
    }

    // MARK: "N of M selected" count

    func testSelectedCountOnlyCountsCandidatesThatStillExist() {
        let a = candidate("Alpha", path: "/code/alpha")
        let b = candidate("Beta", path: "/code/beta")
        // A stale path left over from a previous scan must not inflate the count.
        let selected: Set<String> = ["/code/alpha", "/code/stale-from-old-scan"]

        XCTAssertEqual(ImportSelection.selectedCount(selected, among: [a, b]), 1)
    }

    func testSelectedCountZeroWhenNothingSelected() {
        let a = candidate("Alpha", path: "/code/alpha")
        XCTAssertEqual(ImportSelection.selectedCount([], among: [a]), 0)
    }

    // MARK: relative-path display helper

    func testImportRelativePathStripsRootAndLeadingSlash() {
        XCTAssertEqual(importRelativePath("/code/teamA/widget", root: "/code"), "teamA/widget")
    }

    func testImportRelativePathRootItselfReturnsDot() {
        XCTAssertEqual(importRelativePath("/code", root: "/code"), ".")
    }

    func testImportRelativePathFallsBackToFullPathWhenNotUnderRoot() {
        XCTAssertEqual(importRelativePath("/elsewhere/widget", root: "/code"), "/elsewhere/widget")
    }

    // MARK: decoding the CLI's wire shapes (cmd/commandem/scan.go)

    func testScanDiscoveryResponseDecodesGoJSONShape() throws {
        let json = """
        {
          "schema_version": 1,
          "root": "/code",
          "candidates": [
            {
              "path": "/code/alpha",
              "name": "alpha",
              "kind": "git",
              "already_registered": false,
              "detected": {"check_command": "go test ./...", "language": "go"},
              "default_selected": true,
              "reason": "git repository"
            },
            {
              "path": "/code/ws",
              "name": "ws",
              "kind": "workspace",
              "already_registered": false,
              "detected": {},
              "default_selected": false,
              "reason": "possible project folder (no .git) -- review before adding"
            }
          ]
        }
        """
        let decoded = try JSONDecoder().decode(ScanDiscoveryResponse.self, from: Data(json.utf8))
        XCTAssertEqual(decoded.schemaVersion, 1)
        XCTAssertEqual(decoded.root, "/code")
        XCTAssertEqual(decoded.candidates.count, 2)
        XCTAssertEqual(decoded.candidates[0].detected.checkCommand, "go test ./...")
        XCTAssertNil(decoded.candidates[1].detected.checkCommand)
        XCTAssertEqual(decoded.candidates[1].kind, "workspace")
    }

    func testScanApplyResponseDecodesGoJSONShapeIncludingFailed() throws {
        let json = """
        {"schema_version":1,"registered":["/code/alpha"],"failed":["/code/beta"],"with_check_command":1}
        """
        let decoded = try JSONDecoder().decode(ScanApplyResponse.self, from: Data(json.utf8))
        XCTAssertEqual(decoded.registered, ["/code/alpha"])
        XCTAssertEqual(decoded.failed, ["/code/beta"])
        XCTAssertEqual(decoded.withCheckCommand, 1)
    }
}

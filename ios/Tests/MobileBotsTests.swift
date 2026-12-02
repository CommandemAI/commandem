import XCTest
@testable import Commandem

// The read-only Bots screen: GET /api/bots decoded as the Go handler writes it
// (cmd/commandem/web_bots.go on the web Bots branch), and the screen model that
// words it. Same rules as web/src/screens/BotsScreen.tsx: a failed read never
// looks like an empty list, and an unreadable Loadouts file never hides the
// templates.
final class MobileBotsTests: XCTestCase {
    private static let okJSON = #"""
    {
      "templates": [
        {"name": "review-pair", "description": "Two reviewers", "version": 1, "builtin": true},
        {"name": "nightly", "description": "My nightly sweep", "version": 3, "builtin": false},
        {"name": "audit", "version": 2, "builtin": false, "shadows_builtin": true}
      ],
      "loadouts": [
        {"id": "l1", "name": "Careful", "agent": "claude"},
        {"id": "l2", "name": "Fast", "built_in": true}
      ]
    }
    """#

    private func decode(_ json: String) throws -> BotsResponse {
        try JSONDecoder().decode(BotsResponse.self, from: Data(json.utf8))
    }

    func testDecodesTemplatesAndLoadoutsFromGoShape() throws {
        let r = try decode(Self.okJSON)
        XCTAssertEqual(r.templates.map(\.name), ["review-pair", "nightly", "audit"])
        XCTAssertEqual(r.templates[1].version, 3)
        XCTAssertTrue(r.templates[0].builtin)
        XCTAssertEqual(r.templates[2].shadowsBuiltin, true)
        XCTAssertEqual(r.loadouts.map(\.name), ["Careful", "Fast"])
        XCTAssertEqual(r.loadouts[1].builtIn, true)
        XCTAssertNil(r.loadoutsError)
    }

    func testDecodesNullListsAndUnknownFieldsLeniently() throws {
        let r = try decode(#"{"templates":null,"loadouts":null,"loadouts_error":"unreadable","future":1}"#)
        XCTAssertEqual(r.templates, [])
        XCTAssertEqual(r.loadouts, [])
        XCTAssertEqual(r.loadoutsError, "unreadable")
    }

    func testTemplateRowsCarryVersionBadgeAndShadowNote() throws {
        let screen = MobileBotsScreen(data: try decode(Self.okJSON), error: nil)
        XCTAssertEqual(screen.phase, .ok)
        let rows = screen.templateRows
        XCTAssertEqual(rows[0].versionLine, "Version 1 · Built-in")
        XCTAssertEqual(rows[0].badge, "Built-in")
        XCTAssertEqual(rows[1].versionLine, "Version 3 · Yours")
        XCTAssertEqual(rows[1].badge, "Yours")
        XCTAssertEqual(rows[1].description, "My nightly sweep")
        XCTAssertEqual(rows[2].versionLine, "Version 2 · Yours (replaces the built-in)")
        XCTAssertNil(rows[2].description)
        XCTAssertEqual(screen.loadoutRows.map(\.name), ["Careful", "Fast"])
        XCTAssertNil(screen.loadoutRows[0].badge)
        XCTAssertEqual(screen.loadoutRows[1].badge, "Built-in")
    }

    func testPhaseMapping() throws {
        let data = try decode(Self.okJSON)
        XCTAssertEqual(MobileBotsScreen(data: nil, error: nil).phase, .loading)
        XCTAssertEqual(MobileBotsScreen(data: nil, error: "boom").phase, .failed)
        XCTAssertEqual(MobileBotsScreen(data: data, error: nil).phase, .ok)
        XCTAssertEqual(MobileBotsScreen(data: data, error: "boom").phase, .stale)
    }

    func testFailureIsNotAnEmptyList() {
        let screen = MobileBotsScreen(data: nil, error: "boom")
        XCTAssertEqual(screen.failureMessage, "Could not reach your Mac: boom")
        XCTAssertNil(screen.templatesEmptyMessage)
        XCTAssertNil(screen.loadoutsEmptyMessage)
        XCTAssertTrue(screen.templateRows.isEmpty)
    }

    func testLoadingShowsNeitherListNorError() {
        let screen = MobileBotsScreen(data: nil, error: nil)
        XCTAssertNil(screen.failureMessage)
        XCTAssertNil(screen.templatesEmptyMessage)
        XCTAssertFalse(screen.hasData)
    }

    func testEmptyListsSayEmpty() throws {
        let screen = MobileBotsScreen(data: try decode(#"{"templates":[],"loadouts":[]}"#), error: nil)
        XCTAssertEqual(screen.templatesEmptyMessage, "No squadron templates yet.")
        XCTAssertEqual(screen.loadoutsEmptyMessage, "No Loadouts yet.")
        XCTAssertNil(screen.failureMessage)
    }

    func testUnreadableLoadoutsKeepTemplates() throws {
        let data = try decode(#"{"templates":[{"name":"review-pair","version":1,"builtin":true}],"loadouts":[],"loadouts_error":"loadouts file is unreadable"}"#)
        let screen = MobileBotsScreen(data: data, error: nil)
        XCTAssertEqual(screen.templateRows.count, 1)
        XCTAssertEqual(screen.loadoutsEmptyMessage, "Loadouts could not be read: loadouts file is unreadable")
    }

    func testStaleKeepsRowsAndExplains() throws {
        let screen = MobileBotsScreen(data: try decode(Self.okJSON), error: "offline")
        XCTAssertEqual(screen.templateRows.count, 3)
        XCTAssertEqual(screen.staleMessage, "The last refresh failed (offline). Showing the last list that was read.")
        XCTAssertNil(screen.failureMessage)
    }

    func testDemoDataDecodesAndHasBothBadges() {
        let screen = MobileBotsScreen(data: DemoData.bots, error: nil)
        XCTAssertEqual(Set(screen.templateRows.map(\.badge)), ["Built-in", "Yours"])
        XCTAssertFalse(screen.loadoutRows.isEmpty)
    }

    func testCopyHasNoEmDash() {
        let screen = MobileBotsScreen(data: DemoData.bots, error: "x")
        let all = screen.templateRows.map(\.versionLine) + [screen.failureMessage, screen.staleMessage].compactMap { $0 }
        for s in all { XCTAssertFalse(s.contains("\u{2014}"), s) }
    }
}

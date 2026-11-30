import XCTest
@testable import CommandemMenuBar

final class CoordinationTileTests: XCTestCase {
    // Reflection lets this wire-contract check execute on the unchanged build.
    // It fails on lost CLI facts, even before the new document API exists.
    private func field(_ value: Any, _ name: String) -> Any? {
        guard let raw = Mirror(reflecting: value).children.first(where: { $0.label == name })?.value else { return nil }
        let reflected = Mirror(reflecting: raw)
        return reflected.displayStyle == .optional ? reflected.children.first?.value : raw
    }

    func testRetainsWorkbenchLeaseFactsFromCLI() throws {
        let data = Data(#"""
        {"agent":"codex-1","branch":"agent/codex-1","dir":"/tmp/fixture","trunk":"main",
         "dirty":false,"ahead":1,"behind":0,"summary":"1 ahead",
         "owner":{"agent":"codex","account":"work"},"task":"Verify the change","state":"ready","age_seconds":420}
        """#.utf8)
        let slot = try JSONDecoder().decode(WorkbenchLane.self, from: data)
        XCTAssertEqual(field(slot, "state") as? String, "ready")
        XCTAssertEqual(field(slot, "task") as? String, "Verify the change")
        XCTAssertEqual(field(slot, "age_seconds") as? Int, 420)
        let owner = try XCTUnwrap(field(slot, "owner"))
        XCTAssertEqual(field(owner, "agent") as? String, "codex")
        XCTAssertEqual(field(owner, "account") as? String, "work")
    }

    func testRetainsSquadronGitStateAndClosureFromExactDetail() throws {
        let json = #"""
        {"squadron":{"id":"sq-1234abcd","project":"Fixture","open":true,"auto_close_ready":false,
          "auto_close_blockers":[{"member":"builder","reason":"workbench head is not on main or a keep branch"}],
          "members":[{"id":"builder","status":"done","last_commit":{"sha":"a12c4ef"},
          "workspace":{"branch":"agent/codex-1","state":"ready"}}]}}
        """#
        let squadron = try XCTUnwrap(SquadronStore.decodeDetail(json, project: "Fixture", id: "sq-1234abcd"))
        let member = try XCTUnwrap(squadron.members.first)
        XCTAssertEqual(member.last_commit?.sha, "a12c4ef")
        XCTAssertEqual(field(try XCTUnwrap(member.workspace), "state") as? String, "ready")
        let blockers = try XCTUnwrap(field(squadron, "auto_close_blockers") as? [Any])
        XCTAssertEqual(blockers.count, 1)
        XCTAssertEqual(field(try XCTUnwrap(blockers.first), "member") as? String, "builder")
    }
}

extension CoordinationTileTests {
    func testLegacyUnknownFactsAndUnavailableSourcesStayDistinct() throws {
        let data = Data(#"""
        {"agent":"legacy-1","branch":"agent/legacy-1","dir":"/tmp/legacy","trunk":"main",
         "dirty":false,"ahead":0,"behind":0,"summary":""}
        """#.utf8)
        let slot = try JSONDecoder().decode(WorkbenchLane.self, from: data)
        let squadron = try XCTUnwrap(SquadronStore.decodeDetail(
            #"{"squadron":{"id":"sq-old","project":"Old","open":true,"members":[{"id":"old","status":"done"}]}}"#,
            project: "Old", id: "sq-old"))
        let lines = CoordinationDocument.lines(.init(project: "Old", slots: [slot], squadron: .observed(squadron)))
        XCTAssertTrue(lines.contains("legacy-1 · owner unknown · state unknown · task and age unavailable"))
        XCTAssertTrue(lines.contains("old · head unknown · workbench unknown"))
        XCTAssertTrue(lines.contains("Auto-close status unknown"))

        let unavailable = CoordinationDocument.lines(.init(project: "Old", slots: nil))
        XCTAssertTrue(unavailable.contains("Workbench details unavailable"))
        XCTAssertTrue(unavailable.contains("Squadron status unknown"))
        let absent = CoordinationDocument.lines(.init(project: "Old", slots: [], squadron: .none))
        XCTAssertTrue(absent.contains("No workbenches"))
        XCTAssertTrue(absent.contains("No open or recently closed squadron found"))
    }

    func testEachLeaseStateRendersAndKnownOwnerDoesNotMaskUnknownOwner() {
        XCTAssertEqual(Set(CoordinationTileFixture.states),
                       Set(["abandoned", "blocked", "landed", "stale", "ready", "active", "unknown"]))
        for state in CoordinationTileFixture.states {
            let lines = CoordinationDocument.lines(CoordinationTileFixture.row(state: state))
            XCTAssertTrue(lines.contains(where: { $0.contains(" · state \(state) · ") }), state)
        }
        let lines = CoordinationDocument.lines(CoordinationTileFixture.live)
        XCTAssertTrue(lines.contains("codex-1 · owner codex (work) · state ready · age 7m · task Check release notes"))
        XCTAssertTrue(lines.contains("codex-2 · owner unknown · state unknown · task and age unavailable"))
        XCTAssertTrue(lines.contains("builder · head a12c4ef · workbench ready"))
        XCTAssertTrue(lines.contains("reviewer · head 568b3ab · workbench landed"))
        XCTAssertTrue(lines.contains(where: { $0.hasPrefix("Auto-close waiting · builder · ") }))
    }

    func testShowsLoadDeferralOnlyForAReadySquadron() throws {
        for (wholeTick, load) in [(false, 3.2), (true, 6.5)] {
            let tickLimit = wholeTick ? #","tick_limit_per_core":6.0"# : ""
            let json = """
            {"squadron":{"id":"sq-load","project":"Fixture","open":true,"auto_close_ready":true,
              "auto_close_deferred":{"at":"2026-11-26T20:00:00Z","whole_tick":\(wholeTick),
                "load_per_core":\(load),"reconciliation_limit_per_core":2.5\(tickLimit)}}}
            """
            var board = try XCTUnwrap(SquadronStore.decodeDetail(json, project: "Fixture", id: "sq-load"))
            func lines() -> [String] {
                CoordinationDocument.lines(.init(project: "Fixture", slots: [], squadron: .observed(board)))
            }

            let reason = wholeTick ? "Lookout skipped the tick due to load" : "deferred by Lookout load"
            XCTAssertTrue(lines().contains("Auto-close ready · \(reason) (\(load) per core, reconciliation limit 2.5)"))
            board.open = false
            XCTAssertTrue(lines().contains("Squadron closed"))
            XCTAssertFalse(lines().contains(where: { $0.hasPrefix("Auto-close ready") }))
        }
    }

    func testDistinguishesReadyClosedAndQueuedSquadrons() throws {
        let json = #"{"squadron":{"id":"sq-1234abcd","project":"Fixture","open":true,"auto_close_ready":true}}"#
        var board = try XCTUnwrap(SquadronStore.decodeDetail(json, project: "Fixture", id: "sq-1234abcd"))
        func lines(_ board: SquadronJSON) -> [String] {
            CoordinationDocument.lines(.init(project: "Fixture", slots: [], squadron: .observed(board)))
        }
        XCTAssertTrue(lines(board).contains("Auto-close ready"))
        board.auto_close_queue_pending = true
        XCTAssertTrue(lines(board).contains("Auto-close waiting · unfinished planned tasks"))
        board.open = false
        XCTAssertTrue(lines(board).contains("Squadron closed"))
        XCTAssertFalse(lines(board).contains("Auto-close ready"))
        XCTAssertNil(SquadronStore.decodeDetail(json, project: "Elsewhere", id: "sq-1234abcd"))
    }
}

extension CoordinationTileTests {
    func testLoadsMostRecentlyClosedSquadronInTheExactProject() async throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        let binary = folder.appendingPathComponent("fixture-commandem")
        let script = #"""
        #!/bin/sh
        if [ "$#" = 8 ] && [ "$*" = 'squadron ls Fixture Scope --json --brief --all --closed-limit 1' ]; then
          printf '%s\n' '{"squadrons":[{"id":"sq-foreign","project":"Foreign","open":true},{"id":"sq-closed","project":"Fixture Scope","open":false}]}'
        elif [ "$#" = 5 ] && [ "$*" = 'squadron show Fixture Scope sq-closed --json' ]; then
          printf '%s\n' '{"squadron":{"id":"sq-closed","project":"Fixture Scope","open":false}}'
        else
          exit 2
        fi
        """#
        try script.write(to: binary, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)

        let result = await CoordinationTileData.loadSquadron(
            commandemPath: binary.path, project: "Fixture Scope", activeID: nil)
        guard case .observed(let board) = result else {
            XCTFail("Expected the exact closed squadron, got \(result)")
            return
        }
        XCTAssertEqual(board.id, "sq-closed")
        XCTAssertEqual(board.open, false)
    }
}

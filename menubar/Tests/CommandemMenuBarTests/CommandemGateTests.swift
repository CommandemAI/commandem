import XCTest
@testable import CommandemMenuBar

final class CommandemGateTests: XCTestCase {
    func testCatalogSelectsDurableMissionAttachmentAndPreservesCausalFields() throws {
        let json = """
        {"schema_version":1,"project":"Commandem","contracts":[{
          "schema_version":1,"action":"list","project":"Commandem","working_directory":"/tmp/Commandem",
          "path":".commandem/gates/m-014dd7ae.json","readiness":"preflighted","issues":[],"written":false,
          "contract":{"format":"commandem.gate.contract","schema_version":1,"id":"m-014dd7ae","revision":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","title":"Gate Composer","project":"Commandem","mission_ref":"Commandem@m-014dd7ae","goal":"Prove completion","claims":[{"id":"completion","statement":"The feature works.","evidence":[{"id":"proof","kind":"test","description":"Focused tests pass."}],"checks":[{"id":"verify","kind":"command","evidence_ids":["proof"],"command":"go test ./...","working_directory":".","timeout_seconds":600,"expected":{"exit_code":0}}]}],"mutation_policy":{"change":["**"]},"aggregation":"all","failure_policy":"stop-honestly","limitations":["Does not prove production behavior."],"provenance":{"source":"user-authored","reviewed":true},"protected_inputs":[],"preflight":{"schema_version":1,"contract_id":"m-014dd7ae","contract_revision":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","check_set_hash":"sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","status":"passed","started_at":"2026-09-23T12:00:00Z","finished_at":"2026-09-23T12:00:01Z","checks":[]}}
        }]}
        """
        let catalog = try JSONDecoder().decode(CommandemGate.Catalog.self, from: Data(json.utf8))
        let mission = CommandemRoadmapBoard.Mission(project: "Commandem", workingDir: "/tmp/Commandem",
            missionID: "m-014dd7ae", index: 526, title: "Gate Composer", status: "now",
            note: nil, issue: nil, tasksDone: 4, tasksTotal: 6, due: nil)
        let entry = try XCTUnwrap(CommandemGate.attachedEntry(catalog, to: mission))
        XCTAssertEqual(entry.readiness, "preflighted")
        XCTAssertEqual(entry.contract?.claims.first?.checks.first?.command, "go test ./...")
        XCTAssertEqual(entry.contract?.limitations, ["Does not prove production behavior."])
        let contract = try XCTUnwrap(entry.contract)
        XCTAssertEqual(CommandemGate.dispatchArgs(for: mission, contract: contract), [
            "enqueue", "--gate", "m-014dd7ae", "--gate-revision",
            "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
            "--role", "worker",
            "Commandem", "Gate Composer",
        ])
        XCTAssertEqual(CommandemGate.shortRevision(contract.revision), "aaaaaaaaaaaa")
    }

    func testLoadoutResolvesToExactGuardedDispatchRoute() {
        let loadout = WorkMode(name: "Review", agent: "claude", model: "opus", effort: "high",
            account: "default", providerAccounts: ["codex": "work"],
            roleBindings: ["worker": "codex/gpt-6@xhigh"], taskRoles: ["implement": "worker"])
        let route = CommandemGate.DispatchRoute.resolved(from: loadout)
        XCTAssertEqual(route.role, "worker")
        XCTAssertEqual(route.agent, "codex")
        XCTAssertEqual(route.model, "gpt-6")
        XCTAssertEqual(route.effort, "xhigh")
        XCTAssertEqual(route.account, "work")
        XCTAssertEqual(route.arguments, ["--role", "worker", "--agent", "codex",
                                         "--model", "gpt-6", "--effort", "xhigh",
                                         "--account", "work"])
        XCTAssertTrue(route.summary.contains("codex / gpt-6"))
    }

    func testMonitorDecodesEveryGateOutcomeWithoutCollapsingTaxonomy() throws {
        let statuses = ["passed", "rejected", "tampered", "vacuous", "inconclusive", "infrastructure-error"]
        for status in statuses {
            let json = """
            {"schema_version":1,"generated_at":"2026-09-23T12:00:00Z","signals":[{
              "id":"receipt:r-\(status)","source":"receipts","kind":"receipt","state":"gate-\(status)","severity":"critical","summary":"Gate result","evidence":"typed result","observed_at":"2026-09-23T12:00:00Z","fresh_until":"2026-10-23T12:00:00Z","project":"Commandem","references":[],"actions":["open"],
              "gate":{"format":"commandem.gate.result","schema_version":1,"contract_id":"release","contract_revision":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","status":"\(status)","aggregation":"all","claims":[{"claim_id":"ship","statement":"The release is sound.","status":"\(status)","checks":[{"check_id":"verify","check_hash":"sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","status":"\(status)","duration_ms":12,"evidence_ids":["tests"]}]}],"protected_inputs":[{"kind":"test","path":"tests/release","status":"unchanged"}],"evidence":[{"id":"tests","kind":"test","path":"tests/release","redacted":false}],"limitations":["Does not prove deployment health."],"started_at":"2026-09-23T11:59:59Z","finished_at":"2026-09-23T12:00:00Z"}
            }],"sources":{"receipts":{"captured_at":"2026-09-23T12:00:00Z","fresh_until":"2026-09-23T12:00:45Z","duration_ms":1,"count":1}}}
            """
            let snapshot = try JSONDecoder().decode(CommandemMonitor.Snapshot.self, from: Data(json.utf8))
            XCTAssertEqual(snapshot.signals.first?.gate?.status, status)
            XCTAssertEqual(snapshot.signals.first?.gate?.claims.first?.status, status)
            XCTAssertEqual(snapshot.signals.first?.gate?.limitations.first, "Does not prove deployment health.")
        }
    }
}

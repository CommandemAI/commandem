import XCTest
@testable import CommandemMenuBar

// Tests for CommandemMonitor: keeps the legacy HTTP-check decoder compatible
// while pinning the fleet-wide `commandem observe --json` workspace contract.
final class CommandemMonitorTests: XCTestCase {

    private let observeJSON = """
    {
      "schema_version": 1,
      "generated_at": "2026-09-22T12:00:00Z",
      "signals": [
        {"id":"run:live","source":"runs","kind":"run","state":"executing","severity":"info","summary":"Build release","evidence":"queue phase executing","observed_at":"2026-09-22T11:59:00Z","fresh_until":"2026-09-22T12:10:00Z","project":"Commandem","correlation_key":"project:Commandem","references":[{"kind":"run","id":"live"}],"actions":["open","stop"]},
        {"id":"approval:a1","source":"approvals","kind":"approval","state":"waiting","severity":"warning","summary":"Approval required","evidence":"Bash: make install","observed_at":"2026-09-22T11:58:00Z","fresh_until":"2026-09-22T12:10:00Z","project":"Commandem","references":[{"kind":"approval","id":"a1"}],"actions":["approve","deny"]},
        {"id":"run:failed","source":"runs","kind":"run","state":"failed","severity":"critical","summary":"Tests failed","evidence":"exit 1","observed_at":"2026-09-22T11:57:00Z","fresh_until":"2026-09-22T12:10:00Z","project":"App","references":[{"kind":"run","id":"failed"}],"actions":["retry"]},
        {"id":"node:lab","source":"fleet","kind":"node","state":"offline","severity":"critical","summary":"lab is offline","evidence":"timeout","observed_at":"2026-09-22T11:56:00Z","fresh_until":"2026-09-22T12:10:00Z","node":"lab","references":[{"kind":"node","id":"lab","url":"https://lab.test"}],"actions":["open"]},
        {"id":"service:web","source":"services","kind":"service","state":"down","severity":"critical","summary":"web service is down","evidence":"3 consecutive down","observed_at":"2026-09-22T11:55:00Z","fresh_until":"2026-09-22T12:10:00Z","project":"Web","references":[],"actions":["retry"]},
        {"id":"capacity:codex","source":"capacity","kind":"capacity","state":"limited","severity":"critical","summary":"codex work 5-hour","evidence":"99% used","observed_at":"2026-09-22T11:54:00Z","fresh_until":"2026-09-22T12:10:00Z","provider":"codex","account":"work","references":[],"actions":["open"]},
        {"id":"quota:codex:work:5-hour","source":"runs","kind":"quota","state":"failed","severity":"critical","summary":"Continue release","evidence":"Profile work exhausted 5-hour provider quota","observed_at":"2026-09-22T11:53:00Z","fresh_until":"2026-09-22T12:10:00Z","project":"Commandem","agent":"codex","provider":"codex","account":"work","correlation_key":"quota:codex:work:5-hour","references":[{"kind":"run","id":"quota-run"}],"actions":["open","retry","reroute"]},
        {"id":"health:old","source":"health","kind":"project-health","state":"fail","severity":"warning","summary":"Old audit","evidence":"missing hook","observed_at":"2026-09-20T11:00:00Z","fresh_until":"2026-09-22T11:59:00Z","project":"Old","references":[],"actions":["open"]}
      ],
      "sources": {
        "runs":{"captured_at":"2026-09-22T12:00:00Z","fresh_until":"2026-09-22T12:00:15Z","duration_ms":4,"count":2},
        "fleet":{"captured_at":"2026-09-22T12:00:00Z","fresh_until":"2026-09-22T12:00:30Z","duration_ms":85,"count":1,"error":"one node unavailable"}
      }
    }
    """

    func testDecodeObserveSnapshotPreservesEvidenceFreshnessAndSourceErrors() throws {
        let snapshot = try JSONDecoder().decode(CommandemMonitor.Snapshot.self,
                                                from: Data(observeJSON.utf8))
        XCTAssertEqual(snapshot.schemaVersion, 1)
        XCTAssertEqual(snapshot.signals.count, 8)
        XCTAssertEqual(snapshot.signals[0].references.first?.kind, "run")
        XCTAssertEqual(snapshot.signals[0].actions, ["open", "stop"])
        XCTAssertEqual(snapshot.sources["fleet"]?.durationMS, 85)
        XCTAssertEqual(snapshot.sources["fleet"]?.error, "one node unavailable")
    }

    func testObserveScopesMetricsSearchAndStalenessReconcileToSignals() throws {
        let snapshot = try JSONDecoder().decode(CommandemMonitor.Snapshot.self,
                                                from: Data(observeJSON.utf8))
        let now = try XCTUnwrap(ISODateCache.parse("2026-09-22T12:05:00Z"))
        let counts = CommandemMonitor.operationalCounts(snapshot.signals, now: now)
        XCTAssertEqual(counts, .init(running: 1, queued: 0, approval: 1, failed: 2,
                                     offline: 1, down: 1, limited: 2, stale: 1))
        XCTAssertEqual(CommandemMonitor.scoped(snapshot.signals, scope: .providers, now: now).map(\.id),
                       ["capacity:codex", "quota:codex:work:5-hour"])
        XCTAssertEqual(CommandemMonitor.scoped(snapshot.signals, scope: .runs, now: now).map(\.id),
                       ["run:live", "run:failed", "quota:codex:work:5-hour"])
        XCTAssertEqual(CommandemMonitor.scoped(snapshot.signals, scope: .all, quickFilter: .stale,
                                                now: now).map(\.id), ["health:old"])
        XCTAssertEqual(CommandemMonitor.scoped(snapshot.signals, scope: .all, query: "make install",
                                                now: now).map(\.id), ["approval:a1"])
    }

    func testMonitorAgeUsesInjectedClock() throws {
        let now = try XCTUnwrap(ISODateCache.parse("2026-09-22T12:05:00Z"))
        XCTAssertEqual(monitorAge("2026-09-22T12:03:00Z", now: now), "2m")
        XCTAssertEqual(monitorAgo("2026-09-22T12:03:00Z", now: now), "2m ago")
        XCTAssertEqual(monitorAgo("2026-09-22T12:05:00Z", now: now), "now")
        XCTAssertEqual(monitorAge("not-a-date", now: now), "?")
    }

    func testTypedDeltaRequiresExactBaseAndPreservesRecoveryTransition() throws {
        let withGeneration = observeJSON.replacingOccurrences(
            of: "\"generated_at\":", with: "\"generation\":\"g1\",\"generated_at\":")
        let base = try JSONDecoder().decode(CommandemMonitor.Snapshot.self,
                                            from: Data(withGeneration.utf8))
        let deltaJSON = """
        {"schema_version":1,"base_generation":"g1","generation":"g2","generated_at":"2026-09-22T12:00:30Z","upsert":[],"remove":["run:failed"],"sources":{}}
        """
        let delta = try JSONDecoder().decode(CommandemMonitor.Delta.self,
                                             from: Data(deltaJSON.utf8))
        let next = try XCTUnwrap(CommandemMonitor.applying(delta, to: base))
        XCTAssertEqual(next.generation, "g2")
        XCTAssertFalse(next.signals.contains { $0.id == "run:failed" })
        XCTAssertEqual(CommandemMonitor.transitions(for: delta).first?.operation, "remove")
        let wrongJSON = deltaJSON.replacingOccurrences(of: "g1", with: "wrong")
        let wrong = try JSONDecoder().decode(CommandemMonitor.Delta.self,
                                             from: Data(wrongJSON.utf8))
        XCTAssertNil(CommandemMonitor.applying(wrong, to: base))
    }

    func testTypedActionsResolveExactExistingCommandTargets() throws {
        let snapshot = try JSONDecoder().decode(CommandemMonitor.Snapshot.self,
                                                from: Data(observeJSON.utf8))
        let live = try XCTUnwrap(snapshot.signals.first { $0.id == "run:live" })
        let livePlans = CommandemMonitor.actionPlans(for: live, snoozeDuration: "24h")
        XCTAssertEqual(livePlans.map(\.action), [.open, .stop])
        XCTAssertEqual(livePlans.last?.effect, .command(["kill", "--run", "live"]))
        XCTAssertEqual(livePlans.last?.target, "live")

        let approval = try XCTUnwrap(snapshot.signals.first { $0.id == "approval:a1" })
        let approvalPlans = CommandemMonitor.actionPlans(for: approval, snoozeDuration: "24h")
        XCTAssertEqual(approvalPlans.map(\.action), [.approve, .deny])
        XCTAssertEqual(approvalPlans.first?.effect,
                       .command(["approve-tool", "--allow", "--source", "macos_app", "a1"]))
        XCTAssertEqual(approvalPlans.last?.effect,
                       .command(["approve-tool", "--deny", "--source", "macos_app", "a1"]))

        let failed = try XCTUnwrap(snapshot.signals.first { $0.id == "run:failed" })
        XCTAssertEqual(CommandemMonitor.actionPlans(for: failed, snoozeDuration: "24h").first?.effect,
                       .command(["retry", "--run", "failed", "--json"]))

        let service = try XCTUnwrap(snapshot.signals.first { $0.id == "service:web" })
        XCTAssertEqual(CommandemMonitor.actionPlans(for: service, snoozeDuration: "24h").first?.effect,
                       .command(["monitor", "--json", "Web"]))
    }

    func testTypedActionsRefuseMissingTargetsAndUnknownActions() throws {
        let snapshot = try JSONDecoder().decode(CommandemMonitor.Snapshot.self,
                                                from: Data(observeJSON.utf8))
        let failed = try XCTUnwrap(snapshot.signals.first { $0.id == "run:failed" })
        let targetless = CommandemMonitor.Signal(
            id: failed.id, source: failed.source, kind: failed.kind, state: failed.state,
            severity: failed.severity, summary: failed.summary, evidence: failed.evidence,
            observedAt: failed.observedAt, freshUntil: failed.freshUntil, project: nil,
            agent: nil, provider: nil, account: nil, node: nil, correlationKey: nil,
            references: [], actions: ["retry", "reroute", "invented"])
        XCTAssertTrue(CommandemMonitor.actionPlans(for: targetless, snoozeDuration: "24h").isEmpty)
    }

    func testContextReviewActionsRequireExactRunAndCarryExplicitDecision() throws {
        let signal = CommandemMonitor.Signal(
            id: "run:review", source: "runs", kind: "agent-run", state: "awaiting_context_review",
            severity: "warning", summary: "Context review required", evidence: "Exact bridge changed",
            observedAt: "2026-09-29T12:00:00Z", freshUntil: "2026-09-30T12:00:00Z", project: "Commandem",
            agent: "codex", provider: "codex", account: "backup", node: nil, correlationKey: nil,
            references: [.init(kind: "run", id: "review", url: nil)],
            actions: ["context-task-only", "context-reviewed", "context-cancel"])
        let plans = CommandemMonitor.actionPlans(for: signal, snoozeDuration: "24h")
        let actions: [CommandemMonitor.ActionID] = plans.map { $0.action }
        XCTAssertEqual(actions, [.contextTaskOnly, .contextReviewed, .contextCancel])
        let effects: [CommandemMonitor.ActionEffect] = plans.map { $0.effect }
        XCTAssertEqual(effects, [
            .command(["approve", "--run", "review", "--context", "task_only"]),
            .command(["approve", "--run", "review", "--context", "reviewed_matrix"]),
            .command(["approve", "--run", "review", "--context", "cancel"]),
        ])
        XCTAssertEqual(plans.map { $0.destructive }, [false, false, true])
    }

    func testSourceRoutesPreferExactObjectsOverProjectFallback() throws {
        let snapshot = try JSONDecoder().decode(CommandemMonitor.Snapshot.self,
                                                from: Data(observeJSON.utf8))
        let live = try XCTUnwrap(snapshot.signals.first { $0.id == "run:live" })
        XCTAssertEqual(CommandemMonitor.sourceRoute(for: live), .replay("live"))
        let approval = try XCTUnwrap(snapshot.signals.first { $0.id == "approval:a1" })
        XCTAssertEqual(CommandemMonitor.sourceRoute(for: approval), .approvals)
        let node = try XCTUnwrap(snapshot.signals.first { $0.id == "node:lab" })
        XCTAssertEqual(CommandemMonitor.sourceRoute(for: node), .externalURL("https://lab.test"))
        let service = try XCTUnwrap(snapshot.signals.first { $0.id == "service:web" })
        XCTAssertEqual(CommandemMonitor.sourceRoute(for: service), .project("Web"))
    }

    func testIndividualReferencesRouteToTheirExactCanonicalSurface() throws {
        let snapshot = try JSONDecoder().decode(CommandemMonitor.Snapshot.self,
                                                from: Data(observeJSON.utf8))
        let approval = try XCTUnwrap(snapshot.signals.first { $0.id == "approval:a1" })
        let approvalRef = try XCTUnwrap(approval.references.first)
        XCTAssertEqual(CommandemMonitor.sourceRoute(for: approvalRef, project: approval.project),
                       .approvals)

        let node = try XCTUnwrap(snapshot.signals.first { $0.id == "node:lab" })
        let nodeRef = try XCTUnwrap(node.references.first)
        XCTAssertEqual(CommandemMonitor.sourceRoute(for: nodeRef, project: node.project),
                       .externalURL("https://lab.test"))

        let unknown = CommandemMonitor.Reference(kind: "trace", id: "t1", url: nil)
        XCTAssertEqual(CommandemMonitor.sourceRoute(for: unknown, project: "Web"), .unavailable,
                       "unknown references must not silently route to a project")
        let emptyReceipt = CommandemMonitor.Reference(kind: "receipt", id: "   ", url: nil)
        XCTAssertEqual(CommandemMonitor.sourceRoute(for: emptyReceipt, project: "Web"), .unavailable)
        let projectRef = CommandemMonitor.Reference(kind: "project", id: "Web", url: nil)
        XCTAssertEqual(CommandemMonitor.sourceRoute(for: projectRef, project: "  "), .unavailable)
    }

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

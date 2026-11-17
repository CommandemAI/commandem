import XCTest
@testable import CommandemMenuBar

// Stale signals (past their freshness deadline) rank below current ones, never
// display or count as critical, and stay reachable. Go computes `stale` and
// `effective_severity`; Swift renders them and falls back to the deadline when
// an older binary omits them.
final class MonitorStaleRankingTests: XCTestCase {
    private func signal(_ id: String, kind: String = "quota", state: String = "failed",
                        severity: String = "critical", stale: Bool?, observed: String = "2026-09-25T14:47:55Z",
                        fresh: String = "2099-01-01T00:00:00Z") -> String {
        let flag = stale.map { ",\"stale\":\($0),\"effective_severity\":\"\($0 ? "stale" : severity)\"" } ?? ""
        return """
        {"id":"\(id)","source":"runs","kind":"\(kind)","state":"\(state)","severity":"\(severity)","summary":"\(id)","evidence":"e","observed_at":"\(observed)","fresh_until":"\(fresh)","references":[],"actions":[]\(flag)}
        """
    }

    private func snapshot(_ signals: [String]) throws -> CommandemMonitor.Snapshot {
        let json = "{\"schema_version\":1,\"generation\":\"g1\",\"generated_at\":\"2026-11-04T12:00:00Z\",\"signals\":[\(signals.joined(separator: ","))],\"sources\":{}}"
        return try JSONDecoder().decode(CommandemMonitor.Snapshot.self, from: Data(json.utf8))
    }

    func testStaleSignalsLeaveHeadlineCountsAndNeedsActionButStayReachable() throws {
        let snap = try snapshot([
            signal("quota:old", stale: true),
            signal("run:old-failed", kind: "run", stale: true),
            signal("run:new-failed", kind: "run", stale: false),
            signal("capacity:codex", kind: "capacity", state: "constrained", severity: "warning", stale: false),
        ])
        let now = try XCTUnwrap(ISODateCache.parse("2026-11-04T12:00:00Z"))
        let counts = CommandemMonitor.operationalCounts(snap.signals, now: now)
        XCTAssertEqual(counts.failed, 1, "only the current failed run counts")
        XCTAssertEqual(counts.limited, 1, "a stale quota failure is not 'limited' now")
        XCTAssertEqual(counts.stale, 2, "stale stays available, as its own filter")
        XCTAssertEqual(CommandemMonitor.scoped(snap.signals, scope: .action, now: now).map(\.id),
                       ["run:new-failed", "capacity:codex"])
        XCTAssertEqual(CommandemMonitor.scoped(snap.signals, scope: .providers, now: now).count, 2,
                       "stale items stay in their own scope")
        XCTAssertEqual(CommandemMonitor.scoped(snap.signals, scope: .all, quickFilter: .stale, now: now).map(\.id),
                       ["quota:old", "run:old-failed"])
        let old = try XCTUnwrap(snap.signals.first { $0.id == "quota:old" })
        XCTAssertEqual(old.severity, "critical", "original severity is kept in the data")
        XCTAssertEqual(old.displaySeverity, "stale")
    }

    func testOlderBinaryWithoutFlagFallsBackToTheDeadline() throws {
        let snap = try snapshot([signal("a", stale: nil, fresh: "2026-11-04T11:00:00Z"),
                                 signal("b", stale: nil)])
        let now = try XCTUnwrap(ISODateCache.parse("2026-11-04T12:00:00Z"))
        XCTAssertTrue(snap.signals[0].isStaleNow(at: now))
        XCTAssertFalse(snap.signals[1].isStaleNow(at: now))
    }

    func testDeltaApplicationRanksStaleBelowCurrentWithinEachGroup() throws {
        let base = try snapshot([signal("current-info", severity: "info", stale: false)])
        let delta = try JSONDecoder().decode(CommandemMonitor.Delta.self, from: Data("""
        {"schema_version":1,"base_generation":"g1","generation":"g2","generated_at":"2026-11-04T12:00:30Z","upsert":[\(signal("stale-critical", stale: true)),\(signal("current-warning", severity: "warning", stale: false))],"remove":[],"sources":{}}
        """.utf8))
        let next = try XCTUnwrap(CommandemMonitor.applying(delta, to: base))
        XCTAssertEqual(next.signals.map(\.id), ["current-warning", "current-info", "stale-critical"])
    }

    func testSignalLineLabelsStaleWithAgeAndNeverLeadsWithCritical() throws {
        let snap = try snapshot([signal("quota:old", stale: true)])
        let now = try XCTUnwrap(ISODateCache.parse("2026-11-04T12:00:00Z"))
        let text = String(SignalsDoc.line(snap.signals[0], index: 0, now: now).characters)
        XCTAssertTrue(text.hasPrefix("stale (was critical) · quota · failed"), text)
        XCTAssertTrue(text.contains("stale, observed 39d ago"), text)
    }

    func testSourceBannerOnlyCallsMonitorPartialForRealErrors() throws {
        let now = try XCTUnwrap(ISODateCache.parse("2026-11-04T12:03:00Z"))
        let title: (String) -> String = { $0.capitalized }
        let aged = CommandemMonitor.sourceHealth(errors: [], staleSources: ["runs", "fleet"],
                                                 generatedAt: "2026-11-04T12:00:00Z", now: now, title: title)
        let message = try XCTUnwrap(aged?.banner)
        XCTAssertFalse(message.contains("partial"), message)
        XCTAssertFalse(message.contains(": stale"), message)
        XCTAssertTrue(message.contains("3m old") && message.contains("Runs, Fleet"), message)
        let broken = CommandemMonitor.sourceHealth(errors: [("fleet", "timed out")], staleSources: ["runs"],
                                                   generatedAt: "2026-11-04T12:00:00Z", now: now, title: title)
        XCTAssertEqual(broken?.banner, "All signals are incomplete: Fleet: timed out")
        XCTAssertFalse(broken?.banner.contains("\u{2014}") ?? true)
        XCTAssertNil(CommandemMonitor.sourceHealth(errors: [], staleSources: [],
                                                   generatedAt: "2026-11-04T12:00:00Z", now: now, title: title))
    }

    func testNeedsActionCountsDistinctProjectsNotEveryHealthFinding() throws {
        func health(_ id: String, project: String, state: String = "fail") -> String {
            signal(id, kind: "project-health", state: state, severity: state == "fail" ? "critical" : "warning", stale: false)
                .replacingOccurrences(of: "\"references\"", with: "\"project\":\"\(project)\",\"references\"")
        }
        let snap = try snapshot([
            health("h1", project: "A"), health("h2", project: "A"), health("h3", project: "A"),
            health("h4", project: "B"), health("h5", project: "C", state: "skip"),
            signal("run:new-failed", kind: "run", stale: false),
        ])
        let now = try XCTUnwrap(ISODateCache.parse("2026-11-04T12:00:00Z"))
        XCTAssertEqual(CommandemMonitor.scoped(snap.signals, scope: .action, now: now).map(\.id),
                       ["run:new-failed"],
                       "hygiene findings are not actionable needs; they stay in the Projects scope")
        XCTAssertEqual(CommandemMonitor.scoped(snap.signals, scope: .projects, now: now).count, 5,
                       "every finding stays reachable in its own scope")
    }

    func testUnknownCapacityIsNeutralNotNeedsAction() throws {
        let snap = try snapshot([
            signal("capacity:local", kind: "capacity", state: "unknown", severity: "warning", stale: false),
            signal("run:new-failed", kind: "run", stale: false),
        ])
        let now = try XCTUnwrap(ISODateCache.parse("2026-11-04T12:00:00Z"))
        XCTAssertEqual(CommandemMonitor.scoped(snap.signals, scope: .action, now: now).map(\.id), ["run:new-failed"])
    }

    func testSourceStatusDecodesHiddenWorkbenchCount() throws {
        let json = """
        {"schema_version":1,"generated_at":"2026-11-04T12:00:00Z","signals":[],"sources":{"health":{"captured_at":"2026-11-04T12:00:00Z","fresh_until":"2026-11-04T12:15:00Z","duration_ms":3,"count":0,"hidden_workbenches":78,"hidden_unregistered":960,"invalid_configs":2}}}
        """
        let snap = try JSONDecoder().decode(CommandemMonitor.Snapshot.self, from: Data(json.utf8))
        XCTAssertEqual(snap.sources["health"]?.hiddenWorkbenches, 78)
        XCTAssertEqual(snap.sources["health"]?.hiddenUnregistered, 960)
        let line = try XCTUnwrap(CommandemMonitor.hiddenLine(snap.sources))
        XCTAssertTrue(line.contains("78") && line.contains("960"), line)
        XCTAssertTrue(line.contains("no longer registered"), line)
        XCTAssertEqual(CommandemMonitor.invalidConfigLine(snap.sources), "2 project configs unreadable")
        XCTAssertFalse(CommandemMonitor.hiddenHelp.contains("--"), "the tooltip says it in words; flags live in --help")
        XCTAssertNil(CommandemMonitor.hiddenLine([:]))
    }

    func testUnconfirmedConditionsStayCountedAndSayLastKnown() throws {
        func cond(_ id: String, kind: String, state: String, severity: String) -> String {
            signal(id, kind: kind, state: state, severity: severity, stale: false)
                .replacingOccurrences(of: "\"actions\":[]", with: "\"actions\":[],\"unconfirmed\":true")
        }
        let snap = try snapshot([
            cond("service:web", kind: "service", state: "down", severity: "critical"),
            cond("capacity:codex", kind: "capacity", state: "limited", severity: "critical"),
        ])
        let now = try XCTUnwrap(ISODateCache.parse("2026-11-04T18:00:00Z"))
        let counts = CommandemMonitor.operationalCounts(snap.signals, now: now)
        XCTAssertEqual(counts.down, 1, "a service last known down is still down")
        XCTAssertEqual(counts.limited, 1)
        XCTAssertEqual(counts.stale, 0)
        XCTAssertEqual(CommandemMonitor.scoped(snap.signals, scope: .action, now: now).count, 2)
        let line = String(SignalsDoc.line(snap.signals[0], index: 0, now: now).characters)
        XCTAssertTrue(line.hasPrefix("critical · service · down"), line)
        XCTAssertTrue(line.contains("last known down, checked"), line)
    }

    func testUndatedSignalReadsAgeUnknownAndAgedOutEventReevaluatesInAnOldSnapshot() throws {
        let undated = try snapshot([signal("run:u", kind: "run", stale: false)
            .replacingOccurrences(of: "\"actions\":[]", with: "\"actions\":[],\"age_unknown\":true")])
        let now = try XCTUnwrap(ISODateCache.parse("2026-11-04T18:00:00Z"))
        XCTAssertFalse(undated.signals[0].isStaleNow(at: now))
        XCTAssertTrue(String(SignalsDoc.line(undated.signals[0], index: 0, now: now).characters).contains("age unknown"))
        let event = try snapshot([signal("run:old", kind: "run", stale: false)
            .replacingOccurrences(of: "\"actions\":[]", with: "\"actions\":[],\"ages_out_at\":\"2026-11-04T17:00:00Z\"")])
        XCTAssertTrue(event.signals[0].isStaleNow(at: now), "Go said current, but the event's own deadline has passed")
    }
}

import XCTest
@testable import CommandemMenuBar

// ONE answer to "what needs me": Home's card, the title-bar badge, the sidebar
// line, the Inbox tab and a project's Overview all read `model.needsYou`.
// Trigger: five surfaces showed five numbers (8 / 10 / 8 / "nothing" / 82).
// docs/design-needs-you-count.md has the convicted mapping.
@MainActor
final class NeedsYouSingleSourceTests: XCTestCase {
    private func wire(_ id: String, _ kind: String, _ project: String, _ reason: String) -> NextItemWire {
        NextItemWire(id: id, source: "snapshot", kind: kind, project: project, reason: reason)
    }

    private func modelWith(_ items: [NextItemWire]) -> CommandemModel {
        let model = CommandemModel()
        model.needsYouStore.source = .next(items, failed: [], muted: 0, otherWorkspaces: 0)
        return model
    }

    private let fixture = [
        NextItemWire(id: "stalled:A:claude:1", source: "stalled", kind: "stalled", project: "A", reason: "session went quiet"),
        NextItemWire(id: "stalled:A:claude:2", source: "stalled", kind: "stalled", project: "A", reason: "session went quiet"),
        NextItemWire(id: "check:B", source: "snapshot", kind: "check", project: "B", reason: "2 checks failing"),
        NextItemWire(id: "attention:C", source: "snapshot", kind: "attention", project: "C", reason: "the last run ended with an error"),
    ]

    func testHomeBadgeSidebarAndInboxTabDeriveFromOneValue() {
        let model = modelWith(fixture)
        let s = model.needsYou
        XCTAssertEqual(s.itemCount, 4)
        XCTAssertEqual(s.projectCount, 3)
        XCTAssertEqual(model.needsYouBadgeCount, s.itemCount, "badge is the item count, not a second count")
        XCTAssertEqual(model.needsYouProjects.map(\.name).count, 0, "no registered projects in this fixture; names come from the list")
        XCTAssertEqual(s.sidebarLine, "4 items across 3 projects need you")
        XCTAssertEqual(s.itemsLabel, "4 items")
        XCTAssertEqual(s.projectsLabel, "3 projects")
    }

    func testAnAddedItemMovesEverySurfaceTogether() {
        let model = modelWith(fixture)
        let before = model.needsYou.itemCount
        model.needsYouStore.source = .next(fixture + [wire("check:D", "check", "D", "1 check failing")],
                                           failed: [], muted: 0, otherWorkspaces: 0)
        XCTAssertEqual(model.needsYou.itemCount, before + 1)
        XCTAssertEqual(model.needsYouBadgeCount, before + 1)
        XCTAssertEqual(model.needsYou.projectCount, 4)
    }

    func testProjectOverviewNeverSaysNothingWhileItsProjectIsCounted() {
        let model = modelWith(fixture)
        guard case .ok(let rows)? = OverviewNeeds.live(model.needsYou, project: "B") else {
            return XCTFail("a known list must produce this project's rows")
        }
        XCTAssertEqual(rows.count, 1, "project B has a failing check and the Overview must list it")
        XCTAssertEqual(rows.first?.detail, "2 checks failing")
        XCTAssertEqual(rows.first?.destination, .monitor)
        guard case .ok(let none)? = OverviewNeeds.live(model.needsYou, project: "Z") else { return XCTFail() }
        XCTAssertTrue(none.isEmpty, "a project with nothing waiting is honestly empty")
        XCTAssertNil(OverviewNeeds.live(.empty, project: "B"), "unknown is not 'nothing'")
    }

    func testBadgeFallsBackOnlyWhileTheListIsUnknown() {
        let model = CommandemModel()
        XCTAssertFalse(model.needsYou.isKnown)
        XCTAssertEqual(model.needsYouBadgeCount, 0)
    }

    /// A guard that fails if someone adds a separate count under the "needs you"
    /// name: no source file may label a per-project attention count "Attn", and
    /// no Text may print attentionProjects.count. Counts come from NeedsYouSummary.
    func testNoSeparateNeedsYouCountExistsInSources() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let files = try FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 100, "scan must actually see the sources")
        var offenders: [String] = []
        for f in files where f.lastPathComponent != "Snapshot.swift" {
            let text = try String(contentsOf: f, encoding: .utf8)
            for (i, line) in text.split(separator: "\n", omittingEmptySubsequences: false).enumerated() {
                let l = String(line)
                if l.trimmingCharacters(in: .whitespaces).hasPrefix("//") { continue }
                if l.contains("\"Attn") || (l.contains("Text(") && l.contains("attentionProjects") && l.contains(".count")) {
                    offenders.append("\(f.lastPathComponent):\(i + 1): \(l.trimmingCharacters(in: .whitespaces))")
                }
            }
        }
        XCTAssertEqual(offenders, [], "derive every needs-you count from model.needsYou (NeedsYouSummary)")
    }

    func testMonitorNeedsActionCountsOnlyActionableItems() throws {
        func sig(_ id: String, kind: String, state: String, sev: String) -> String {
            "{\"id\":\"\(id)\",\"source\":\"s\",\"kind\":\"\(kind)\",\"state\":\"\(state)\",\"severity\":\"\(sev)\",\"summary\":\"\(id)\",\"evidence\":\"e\",\"observed_at\":\"2026-11-04T11:59:00Z\",\"fresh_until\":\"2099-01-01T00:00:00Z\",\"references\":[],\"actions\":[]}"
        }
        let json = "{\"schema_version\":1,\"generation\":\"g\",\"generated_at\":\"2026-11-04T12:00:00Z\",\"signals\":[\(sig("h", kind: "project-health", state: "warn", sev: "warning")),\(sig("c", kind: "capacity", state: "unknown", sev: "warning")),\(sig("r", kind: "run", state: "failed", sev: "critical")),\(sig("a", kind: "attention", state: "needs-action", sev: "warning"))],\"sources\":{}}"
        let snap = try JSONDecoder().decode(CommandemMonitor.Snapshot.self, from: Data(json.utf8))
        let now = try XCTUnwrap(ISODateCache.parse("2026-11-04T12:00:00Z"))
        XCTAssertEqual(CommandemMonitor.scoped(snap.signals, scope: .action, now: now).map(\.id), ["r", "a"])
    }
}

import XCTest
@testable import CommandemMenuBar

final class UsageTokensTests: XCTestCase {
    private let tz = "UTC"
    private func date(_ s: String) -> Date {
        let f = ISO8601DateFormatter(); f.formatOptions = [.withInternetDateTime]
        return f.date(from: s)!
    }

    func testFixtureDecodesAndKeepsUnknownUnknown() throws {
        let r = UsageFixtures.report()
        XCTAssertEqual(r.allAgents?.total?.tokens, 83_119_965_483)
        // Codex dollars are unknown (nil), never 0.
        let codex = try XCTUnwrap(r.allAgents?.byModel?.first { $0.provider == "codex" })
        XCTAssertNil(codex.estCost)
        // A run that reported nothing is nil, not 0.
        let untied = try XCTUnwrap(r.receipts?.byMission?.first { $0.missionRef.isEmpty })
        XCTAssertNil(untied.tokens)
        XCTAssertNil(untied.costUSD)
        XCTAssertEqual(untied.turns, 40)
    }

    func testDriftedFieldsDegradeInsteadOfBlanking() {
        // A string where a number belongs, and a missing array: one number
        // shows unknown/empty, the report still decodes.
        let r = UsageTokens.decode(#"{"all_agents":{"total":{"tokens":"many","transcripts":3},"by_project":[{"project":"P","tokens":5}]}}"#)
        XCTAssertNil(r?.allAgents?.total?.tokens)
        XCTAssertEqual(r?.allAgents?.total?.transcripts, 3)
        XCTAssertEqual(r?.allAgents?.byProject?.first?.tokens, 5)
        XCTAssertNil(r?.allAgents?.daily)
    }

    func testArgumentsPerPeriodAndScope() {
        XCTAssertEqual(UsageTokens.arguments(period: .week, project: nil, cacheOnly: false),
                       ["tokens", "--all-agents", "--archive-only", "--period", "7d", "--json"])
        XCTAssertEqual(UsageTokens.arguments(period: .today, project: "Pathem", cacheOnly: true),
                       ["tokens", "Pathem", "--all-agents", "--archive-only", "--cache-only", "--period", "today", "--json"])
        XCTAssertFalse(UsageTokens.arguments(period: .all, project: nil, cacheOnly: false).contains("--period"))
        XCTAssertEqual(UsageTokens.Period.allCases.map(\.label), ["Today", "7 days", "30 days", "All"])
    }

    func testChartDaysAreContiguousAndZeroFilled() {
        let daily = [
            UsageTokens.Day(day: "2026-11-03", tokens: 10, cacheRead: 5, byAgent: [.init(provider: "claude", tokens: 10, cacheRead: 5)]),
            UsageTokens.Day(day: "2026-11-05", tokens: 7, cacheRead: 0, byAgent: [.init(provider: "codex", tokens: 7, cacheRead: 0)]),
        ]
        let days = UsageChart.days(daily, period: .week, tz: tz, now: date("2026-11-05T15:00:00Z"))
        XCTAssertEqual(days.first?.key, "2026-10-29")
        XCTAssertEqual(days.last?.key, "2026-11-05")
        XCTAssertEqual(days.count, 8)
        XCTAssertEqual(days.first { $0.key == "2026-11-04" }?.total, 0, "a day with no usage is drawn empty")
        XCTAssertEqual(days.first { $0.key == "2026-11-03" }?.perAgent["claude"], 10)
        XCTAssertEqual(UsageChart.days(daily, period: .today, tz: tz, now: date("2026-11-05T15:00:00Z")).map(\.key), ["2026-11-05"])
    }

    func testLongRangesGroupByWeekAndKeepTotals() {
        var cal = Calendar(identifier: .gregorian); cal.timeZone = TimeZone(identifier: "UTC")!
        let start = cal.date(from: DateComponents(year: 2026, month: 7, day: 1))!
        let f = DateFormatter(); f.dateFormat = "yyyy-MM-dd"; f.timeZone = cal.timeZone
        var daily: [UsageTokens.Day] = []
        for i in 0..<120 {
            let d = cal.date(byAdding: .day, value: i, to: start)!
            daily.append(.init(day: f.string(from: d), tokens: 100, cacheRead: 0, byAgent: [.init(provider: "claude", tokens: 100, cacheRead: 0)]))
        }
        let days = UsageChart.days(daily, period: .all, tz: tz, now: date("2026-10-28T12:00:00Z"))
        XCTAssertLessThanOrEqual(days.count, 62)
        XCTAssertTrue(days.allSatisfy { $0.label.hasSuffix("week") })
        XCTAssertEqual(days.reduce(Int64(0)) { $0 + $1.total }, 120 * 100, "grouping must not lose or invent tokens")
    }

    func testAgentOrderIsFixedAndUnknownAgentsAreNeverRecoloured() {
        let d = UsageChartDay(key: "2026-11-05", label: "Nov 5", perAgent: ["gemini": 1, "claude": 2, "zed": 3], cacheRead: 0)
        XCTAssertEqual(UsageChart.agents(in: [d]), ["claude", "gemini", "zed"])
        let only = UsageChartDay(key: "2026-11-05", label: "Nov 5", perAgent: ["gemini": 1], cacheRead: 0)
        XCTAssertEqual(UsageChart.agents(in: [only]), ["gemini"], "an absent agent does not shift another agent's slot")
        // Colour follows the entity: the same agent gets the same colour whatever else is shown.
        XCTAssertEqual(UsagePalette.color("claude", dark: false), UsagePalette.color("claude", dark: false))
        XCTAssertNotEqual(UsagePalette.color("claude", dark: false), UsagePalette.color("codex", dark: false))
    }

    func testNiceMax() {
        XCTAssertEqual(UsageChart.niceMax(0), 1)
        XCTAssertEqual(UsageChart.niceMax(3_700_000_000), 5_000_000_000)
        XCTAssertEqual(UsageChart.niceMax(2_000_000_000), 2_000_000_000)
        XCTAssertEqual(UsageChart.niceMax(2_100_000_000), 2_500_000_000)
    }

    func testFormats() {
        XCTAssertEqual(UsageFormat.tokens(1_284), "1,284")
        XCTAssertEqual(UsageFormat.tokens(12_900), "12.9K")
        XCTAssertEqual(UsageFormat.tokens(83_119_965_483), "83.1B")
        XCTAssertEqual(UsageFormat.tokensOrUnknown(nil), "unknown")
        XCTAssertEqual(UsageFormat.model(""), "Model not recorded")
        XCTAssertEqual(UsageFormat.duration(250), "4m 10s")
    }

    func testTilesLabelClaudeDollarsAndNeverShowUnknownAsZero() {
        let tiles = UsageTiles.make(UsageFixtures.report())
        XCTAssertEqual(tiles.map(\.label), ["All-agents tokens", "Cache share", "Agent runs", "Claude list-price estimate"])
        XCTAssertEqual(tiles[0].value, "83.1B")
        XCTAssertTrue(tiles[3].note.contains("Codex and Gemini dollars are unknown"))
        let none = UsageTiles.make(UsageTokens.Report(allAgents: nil, receipts: nil))
        XCTAssertEqual(none.map(\.value), ["unknown", "unknown", "unknown", "unknown"])
    }

    func testTableRowsPerDimension() throws {
        let r = UsageFixtures.report()
        let projects = UsageTable.rows(.project, report: r)
        XCTAssertEqual(projects.first?.name, "Commandem")
        XCTAssertEqual(projects.first?.destination?.absoluteString, "commandem://open/Commandem")
        XCTAssertNil(projects.first { $0.name == "leakcheck" }?.cost, "a zero Claude estimate is not shown as a cost")
        XCTAssertTrue(projects.first?.detail.contains("23 runs") == true)

        let models = UsageTable.rows(.model, report: r)
        XCTAssertNil(models.first { $0.subtitle == "Codex" }?.cost)
        XCTAssertEqual(models.first { $0.subtitle == "Gemini CLI" }?.name, "Model not recorded")

        let accounts = UsageTable.rows(.account, report: r)
        XCTAssertEqual(accounts.filter { $0.subtitle == "Codex" }.map(\.name).sorted(), ["default", "work"])

        let missions = UsageTable.rows(.mission, report: r)
        let untied = try XCTUnwrap(missions.first { $0.name == "Not tied to a Mission" })
        XCTAssertNil(untied.tokens)
        XCTAssertNil(untied.destination)
        XCTAssertTrue(untied.detail.contains("14 reported no tokens"))
        let tied = try XCTUnwrap(missions.first { $0.name == "Home redesign" })
        XCTAssertEqual(tied.destination?.absoluteString, "commandem://roadmap/Commandem/m-3e8cf49c")

        let runs = UsageTable.rows(.run, report: r)
        XCTAssertEqual(runs.first?.destination?.absoluteString, "commandem://debrief/run-1a2b")
        let noID = try XCTUnwrap(runs.first { $0.name == "Ship the parser" })
        XCTAssertNil(noID.destination, "a run with no id has no Debrief to open")
        XCTAssertNil(noID.cost)
        XCTAssertTrue(noID.detail.contains("not recorded"))
    }

    func testSortPutsUnknownLastInBothDirections() {
        let rows = UsageTable.rows(.mission, report: UsageFixtures.report())
        for desc in [true, false] {
            let sorted = UsageTable.sorted(rows, by: .tokens, descending: desc)
            XCTAssertNil(sorted.last?.tokens, "unknown is not a small number (descending=\(desc))")
        }
        XCTAssertEqual(UsageTable.sorted(rows, by: .tokens, descending: true).first?.name, "Home redesign")
        XCTAssertEqual(UsageTable.sorted(rows, by: .tokens, descending: false).first?.name, "Pathem@m-5aa0c0de")
        XCTAssertEqual(UsageTable.sorted(rows, by: .name, descending: false).first?.name, "Home redesign")
    }

    func testTableDocumentIsOneBoundedTextWithLinkRuns() {
        let rows = UsageTable.rows(.project, report: UsageFixtures.report())
        let doc = UsageTableDoc.attributed(rows: rows, dimension: .project)
        let text = String(doc.characters)
        XCTAssertEqual(text.split(separator: "\n").count, rows.count + 1, "a header line plus one line per row")
        XCTAssertTrue(text.contains("unknown"), "an unknown cost reads unknown")
        XCTAssertEqual(doc.runs.filter { $0.link != nil }.count, rows.count, "each row with a destination carries one link run")
        // Names are clipped, never allowed to push the columns off.
        let long = UsageRow(id: "x", name: String(repeating: "n", count: 90), subtitle: "", tokens: 1, cacheShare: nil, cost: nil, detail: "", destination: nil)
        let line = String(UsageTableDoc.attributed(rows: [long], dimension: .project).characters).split(separator: "\n")[1]
        XCTAssertTrue(line.hasPrefix(String(repeating: "n", count: UsageTableDoc.nameWidth - 1) + "…"))
    }

    func testNoticesNameUnreadAgentsAndPendingFiles() {
        let lines = UsageNotices.lines(UsageFixtures.report())
        XCTAssertTrue(lines[0].hasPrefix("Not read: "))
        XCTAssertTrue(lines[0].contains("Antigravity") || lines[0].contains("antigravity"))
        XCTAssertTrue(lines[0].contains("unknown, not zero"))
        XCTAssertTrue(lines.contains { $0.contains("not in these totals") })
        let pending = UsageTokens.decode(#"{"all_agents":{"coverage":[{"provider":"codex","profile":"default","evidence":"reported","files_pending":12,"partial":true}]}}"#)!
        XCTAssertTrue(UsageNotices.lines(pending).contains { $0.contains("12 transcripts are still being read") })
        let failed = UsageTokens.decode(#"{"all_agents":{"coverage":[{"provider":"gemini","profile":"team","evidence":"unknown","partial":true}]}}"#)!
        XCTAssertTrue(UsageNotices.lines(failed).contains { $0.contains("Gemini CLI (team) could not be read") })
    }

    func testLoadErrorNamesAnOlderCommandLine() {
        let m = UsageLoadError.explain(stderr: "Error: unknown flag: --archive-only", output: "", sawPartial: false)
        XCTAssertTrue(m.contains("older than this app"))
        let n = UsageLoadError.explain(stderr: "boom", output: "", sawPartial: true)
        XCTAssertTrue(n.contains("boom") && n.contains("removed"))
    }

    func testDecodeRejectsAReportWithoutAllAgents() {
        XCTAssertNil(UsageTokens.decode("not json"))
        XCTAssertNil(UsageTokens.decode(#"{"total":{}}"#)?.allAgents)
    }

    func testEmptyFixtureHasNoRows() {
        let r = UsageFixtures.empty()
        XCTAssertEqual(UsageTable.rows(.project, report: r).count, 0)
        XCTAssertEqual(UsageChart.agents(in: UsageChart.days(r.allAgents?.daily ?? [], period: .week, tz: tz, now: Date())), [])
    }
}

import Foundation
@testable import CommandemMenuBar

/// Fictional recorded facts only; never the owner's registry or a CLI fetch.
@MainActor
enum OverviewPolishFixtures {
    enum State: String, CaseIterable { case needsYou = "needs-you", healthy = "all-healthy", noData = "no-data" }
    static let now = Date(timeIntervalSince1970: 1794571200)
    static func model(_ state: State) throws -> ProjectOverviewModel {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(secondsFromGMT: 0)!
        if state == .needsYou {
            let sample = ProjectOverviewSnapshotData.samples(now: now).first { $0.name == "busy" }!
            return ProjectOverviewModel.make(sample.inputs, now: now, calendar: calendar)
        }
        let reason = "This fixture has no recorded data yet"
        if state == .noData {
            return ProjectOverviewModel.make(ProjectOverviewInputs(project: "Harbor", dashboard: .unavailable(reason),
                receipts: .unavailable(reason), missionCounts: .unavailable(reason), tokens: .unavailable(reason),
                commitDates: .unavailable(reason), checks: .unavailable(reason), agentActivity: .unavailable(reason)),
                now: now, calendar: calendar)
        }
        // Independent healthy input: unlike the old calm sample this has no
        // busy tracker, dirty files, pending cache or partial token coverage.
        let json = #"""
        {"schema_version":1,"project":{"name":"Harbor","working_dir":"/tmp/harbor-fixture"},
         "observed_at":"2026-11-13T12:00:00Z",
         "tracker":{"status":"available","reason":"Recorded empty","rows":[],"has_more":false},
         "account_slots":{"status":"unavailable","reason":"Not measured","used":null,"limit":null},
         "missions":{"status":"available","reason":"Recorded empty","rows":[],"has_more":false},
         "news":{"status":"available","reason":"Recorded empty","rows":[],"has_more":false},
         "needs_you":{"status":"available","reason":"Recorded empty","rows":[],"has_more":false},
         "health":{"status":"available","reason":"Recorded","project":{"git":{"branch":"main","dirty":false,"dirty_file_count":0,"ahead":0,"behind":0,"fetched_at":"2026-11-13T12:00:00Z"},"monitor":{"url":"https://example.test","status":"up","latency_ms":120,"last_checked":null,"consecutive_down":0},"last_action":"","last_action_time":null,"workbench_count":0}},
         "usage":{"status":"unavailable","reason":"No separate usage row","rows":[],"has_more":false},"limits":[],"sources":{}}
        """#
        let dashboard = try ProjectDashboardSnapshot.decode(Data(json.utf8), expectedProject: "Harbor")
        let tokens = OverviewTokens(total: 0, perAgent: [], cacheReadShare: nil, claudeEstUSD: nil, notRead: [])
        return ProjectOverviewModel.make(ProjectOverviewInputs(project: "Harbor", dashboard: .ok(dashboard),
            receipts: .ok([]), missionCounts: .ok(.init(done: 0, now: 0, next: 0, later: 0)), tokens: .ok(tokens),
            commitDates: .ok([]), checks: .ok([OverviewCheck(name: "fixture-check", ok: true)]), newsUnread: 0,
            agentActivity: .ok(OverviewActivity(days: [], timeZone: "UTC", notes: []))), now: now, calendar: calendar)
    }
}

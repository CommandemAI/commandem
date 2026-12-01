import Foundation
import SwiftUI

/// Prepared off the main thread from Usage's decoded report. No independent
/// reader or cache: the same report supplies the token tile and daily chart.
struct OverviewActivity: Equatable, Sendable {
    let days: [UsageChartDay]
    let timeZone: String
    let notes: [String]

    static func make(_ report: UsageTokens.Report, now: Date) -> OverviewSource<Self> {
        guard let archive = report.allAgents else { return .unavailable("Daily activity was not reported by this CLI.") }
        let unread = Array(Set((archive.coverage ?? []).filter {
            $0.evidence == "not_read" || $0.evidence == "unknown"
        }.map { OverviewTokensParse.agentName($0.provider) })).sorted()
        // Keep the complete disclosure beside the chart, once. A bounded
        // token tile can truncate a long list of unsupported agents.
        let unreadLine = !unread.isEmpty ? ["Not read: " + unread.joined(separator: ", ")] : []
        func unavailable(_ reason: String) -> OverviewSource<Self> {
            .unavailable(([reason] + unreadLine).joined(separator: " "))
        }
        guard let pending = archive.cache?.filesPending else { return unavailable("Daily activity is unknown; the token cache state was not reported.") }
        guard pending == 0 else {
            return unavailable("Pending: \(pending) transcripts are not cached yet. Daily activity is incomplete while the cache warms.")
        }
        if (archive.coverage ?? []).contains(where: {
            $0.evidence != "not_read" && ($0.partial || $0.evidence == "unknown" || $0.filesUnreadable > 0 || $0.linesSkipped > 0)
        }) {
            return unavailable("Daily activity is incomplete because some agent archives could not be read in full.")
        }
        if let reason = UsageChart.numericIssue(archive.daily) { return unavailable(reason) }
        guard let daily = archive.daily else { return unavailable("Daily activity is unknown.") }
        guard daily.allSatisfy({ day in
            guard day.day.count == 10, OverviewDates.parse(day.day + "T00:00:00Z") != nil,
                  let tokens = day.tokens else { return false }
            let agents = day.byAgent ?? []
            return agents.allSatisfy { !$0.provider.isEmpty } && agents.reduce(Int64(0)) { $0 + ($1.tokens ?? 0) } == tokens
        }) else { return unavailable("Daily activity is unknown; dates or per-agent counts could not be read.") }
        if daily.isEmpty && (archive.total?.tokens ?? 0) > 0 {
            return unavailable("Tokens were recorded, but daily activity was not reported.")
        }
        let days = Array(UsageChart.days(daily, period: .month, tz: archive.dailyTZ, now: now).suffix(30))
        let notes = (archive.notes ?? []).prefix(3).map {
            String($0.split(whereSeparator: { $0.isNewline || $0 == "\t" }).joined(separator: " ").prefix(240))
        }
        return .ok(Self(days: days, timeZone: archive.dailyTZ, notes: notes + unreadLine))
    }
}

struct OverviewActivityCard: View {
    @Environment(\.renderContext) private var renderContext
    let source: OverviewSource<OverviewActivity>

    var body: some View {
        let _ = RenderWatch.tick("OverviewActivityCard", context: renderContext)
        OverviewSectionCard("Agent activity per day", systemImage: "chart.bar.xaxis", accessory: {
            Text("Last 30 days").font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
        }, content: {
            switch source {
            case .unavailable(let reason):
                Text(reason).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            case .ok(let activity):
                let agents = UsageChart.agents(in: activity.days)
                if agents.isEmpty {
                    Text("No dated activity was found in the readable archives.")
                        .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                } else {
                    UsageLegend(agents: agents).equatable()
                    // Hover state and readout stay inside Usage's Canvas leaf.
                    UsageBarChart(days: activity.days, agents: agents).equatable().frame(height: 210)
                }
                ForEach(activity.notes, id: \.self) { note in
                    Text(note).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                }
            }
            Text("Recorded tokens across agent archives, including chats and subagents. Volume measures activity, not quality.")
                .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
        })
        .providerColourPreference()
    }
}

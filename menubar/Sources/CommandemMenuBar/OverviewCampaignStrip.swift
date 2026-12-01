import SwiftUI

// Campaign progress strip for the project Bridge Overview. Mission m-8ec4342f.
// Source: the Roadmap view's own `roadmap <p> --json` load (campaigns[]), handed
// in as values: no second read, no polling, nothing here touches a file or
// process. "Active" means not done, closed or archived, with at least one open
// Mission (missions_done < missions_total). Totals not reported cannot prove a
// Campaign finished, so such a Campaign stays listed as "Missions not reported".

struct OverviewCampaignRow: Equatable, Identifiable {
    let id: String
    let title: String
    let status: String
    let done: Int?
    let total: Int?
    let due: String?

    init(id: String, title: String, status: String, done: Int?, total: Int?, due: String?) {
        self.id = id; self.title = title; self.status = status; self.done = done; self.total = total; self.due = due
    }
    init(_ c: RoadmapCampaign) {
        self.init(id: c.stableID ?? c.title, title: c.title, status: c.status ?? "",
                  done: c.missions_done, total: c.missions_total,
                  due: c.due?.trimmingCharacters(in: .whitespaces).isEmpty == false ? c.due : nil)
    }

    var fraction: Double? {
        guard let done, let total, total > 0 else { return nil }
        return min(1, Double(done) / Double(total))
    }
    var progressLine: String {
        guard let total else { return "Missions not reported" }
        if total == 0 { return "No Missions yet" }
        return "\(done ?? 0) of \(total) Missions"
    }
    var dueLine: String? { due.map { "Due " + $0 } }

    /// Not done/closed/archived, with at least one open Mission.
    var isActive: Bool {
        if ["done", "closed", "archived"].contains(status.lowercased()) { return false }
        guard let total else { return true }
        return total > 0 && (done ?? 0) < total
    }
}

struct OverviewCampaignStrip: Equatable {
    var rows: [OverviewCampaignRow]
    var activeCount: Int
    var totalCount: Int
    // No at-risk figure: Plan's rule works over board Mission
    // cards (landing and verified-check facts) this read does not carry, and a
    // Campaign-level copy would be a second definition. Omitted, not approximated.
    var emptyLine: String? {
        if activeCount > 0 { return nil }
        return totalCount == 0 ? "No Campaigns yet" : "No active Campaigns"
    }
}

enum OverviewCampaigns {
    static let cap = 3
    static func build(_ source: OverviewSource<[OverviewCampaignRow]>) -> OverviewSource<OverviewCampaignStrip> {
        switch source {
        case .unavailable(let why): return .unavailable(why)
        case .ok(let all):
            let active = all.filter(\.isActive)
            return .ok(OverviewCampaignStrip(rows: Array(active.prefix(cap)), activeCount: active.count, totalCount: all.count))
        }
    }
}

struct OverviewCampaignStripCard: View {
    @Environment(\.renderContext) private var renderContext
    let source: OverviewSource<OverviewCampaignStrip>
    let open: (OverviewDestination) -> Void
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        let _ = RenderWatch.tick("OverviewCampaignStripCard", context: renderContext)
        switch source {
        case .unavailable(let why):
            OverviewQuietLine(systemImage: "flag.checkered", title: "Campaigns", detail: "Reading. " + why, tone: .neutral)
        case .ok(let s):
            OverviewSectionCard("Campaigns", systemImage: "flag.checkered", count: s.activeCount > 0 ? s.activeCount : nil, accessory: {
                Button(s.totalCount == 0 ? "Open Plan" : "All Campaigns") { open(.campaigns) }
                    .buttonStyle(.link).font(HomeType.secondary)
                    .accessibilityIdentifier("combined.overview.campaigns.all")
            }, content: {
                if let empty = s.emptyLine {
                    Text(empty).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                } else {
                    VStack(alignment: .leading, spacing: Space.md) {
                        ForEach(s.rows) { r in row(r) }
                    }
                }
            })
        }
    }

    private func row(_ r: OverviewCampaignRow) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                Text(r.title).font(Typography.projectName).lineLimit(1).truncationMode(.tail)
                Spacer(minLength: Space.sm)
                if let due = r.dueLine { Text(due).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor) }
                Text(r.progressLine).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            }
            if let f = r.fraction {
                GeometryReader { g in
                    ZStack(alignment: .leading) {
                        Capsule().fill(appearance.secondary.opacity(0.22))
                        Capsule().fill(Color.accentColor).frame(width: max(4, g.size.width * f))
                    }
                }
                .frame(height: 6)
                .accessibilityHidden(true)
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(r.title), \(r.progressLine)\(r.dueLine.map { ", " + $0 } ?? "")")
    }
}

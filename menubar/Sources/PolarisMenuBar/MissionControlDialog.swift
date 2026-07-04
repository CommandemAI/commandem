import SwiftUI

// MissionControlView is the command-center home: one at-a-glance pane that
// composes what the detail views show in full -- attention projects, in-flight
// agent runs, cross-project git state, and recent finished runs. It's read-only
// situational awareness; drill into any area via the toolbar (Agent runs,
// Review & merge, Git rollup). Pure transport over the model + a few polaris
// shells.
struct MissionControlView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss

    @State private var runs: [AgentRunJSON] = []
    @State private var receipts: [AgentReceipt] = []
    @State private var git: ReposSummary? = nil
    @State private var briefing = ""
    @State private var loaded = false

    private var running: [AgentRunJSON] { runs.filter { $0.isInFlight } }
    private var queued: [AgentRunJSON] { runs.filter { $0.isPending } }
    private var reviewBranches: Int {
        var seen = Set<String>()
        for r in receipts where !(r.branch ?? "").isEmpty {
            seen.insert(r.project + "\t" + (r.branch ?? ""))
        }
        return seen.count
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Mission Control", systemImage: "scope").font(.title2).bold()
                Spacer()
                Button { Task { await loadAll() } } label: { Image(systemName: "arrow.clockwise") }
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()

            if !briefing.isEmpty {
                HStack(alignment: .top, spacing: 6) {
                    Image(systemName: "sparkles").foregroundStyle(StatusPalette.info)
                    Text(briefing).font(.callout).fixedSize(horizontal: false, vertical: true)
                    Spacer()
                }
                .padding(.horizontal).padding(.vertical, 8)
                .background(StatusPalette.info.opacity(0.08))
            }

            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    attentionCard
                    agentsCard
                    gitCard
                    recentCard
                }
                .padding()
            }
        }
        .frame(minWidth: 560, idealWidth: 640, minHeight: 520, idealHeight: 640)
        .task { await loadAll() }
    }

    // MARK: cards

    private var attentionCard: some View {
        card("Attention", "exclamationmark.triangle", StatusPalette.warn) {
            let attn = model.attentionProjects
            if attn.isEmpty {
                Text("All clear.").font(.callout).foregroundStyle(.secondary)
            } else {
                Text("\(attn.count) project(s) need attention").font(.callout)
                ForEach(attn.prefix(6)) { p in
                    HStack(alignment: .top, spacing: 6) {
                        Text(p.name).font(.caption.weight(.semibold)).frame(width: 150, alignment: .leading)
                            .lineLimit(1).truncationMode(.tail)
                        Text(p.suggest ?? "needs attention").font(.caption).foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.tail)
                    }
                }
            }
        }
    }

    private var agentsCard: some View {
        card("Agents", "gauge.with.dots.needle.67percent", StatusPalette.info) {
            if !loaded {
                ProgressView().controlSize(.small)
            } else {
                Text("\(running.count) running · \(queued.count) queued · \(reviewBranches) branch(es) to review")
                    .font(.callout)
                ForEach(running.prefix(5)) { r in
                    HStack(spacing: 6) {
                        Circle().fill(StatusPalette.info).frame(width: 6, height: 6)
                        Text(r.project).font(.caption.weight(.semibold))
                        Text(r.live ?? r.phase).font(.caption).foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.tail)
                    }
                }
                if running.isEmpty && queued.isEmpty {
                    Text("No agents running. Launch a goal from the Command Center.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                if reviewBranches > 0 {
                    Text("Toolbar -> Review & merge to land the branches.")
                        .font(.caption2).foregroundStyle(.secondary)
                }
            }
        }
    }

    private var gitCard: some View {
        card("Git across projects", "point.3.connected.trianglepath.dotted", StatusPalette.info) {
            if let s = git {
                HStack(spacing: 8) {
                    miniStat("\(s.dirty)", "dirty", s.dirty > 0 ? StatusPalette.warn : StatusPalette.good)
                    miniStat("\(s.ahead)", "ahead", s.ahead > 0 ? StatusPalette.info : StatusPalette.good)
                    miniStat("\(s.behind)", "behind", s.behind > 0 ? StatusPalette.bad : StatusPalette.good)
                    miniStat("\(s.extra_branches)", "extra br", s.extra_branches > 0 ? StatusPalette.info : StatusPalette.good)
                    Spacer()
                    Text("\(s.git)/\(s.total) repos").font(.caption2).foregroundStyle(.secondary)
                }
            } else {
                ProgressView().controlSize(.small)
            }
        }
    }

    private var recentCard: some View {
        card("Recent runs", "clock.arrow.circlepath", StatusPalette.good) {
            let recent = Array(receipts.reversed().prefix(5))
            if !loaded {
                ProgressView().controlSize(.small)
            } else if recent.isEmpty {
                Text("No finished runs yet.").font(.caption).foregroundStyle(.secondary)
            } else {
                ForEach(Array(recent.enumerated()), id: \.offset) { _, r in
                    HStack(spacing: 6) {
                        Text(r.project).font(.caption.weight(.semibold)).frame(width: 150, alignment: .leading)
                            .lineLimit(1).truncationMode(.tail)
                        Text(r.reason ?? "").font(.caption).foregroundStyle(.secondary)
                        Spacer()
                        if let c = r.cost_usd, c > 0 {
                            Text(String(format: "~$%.2f", c)).font(.caption2).foregroundStyle(.secondary)
                        }
                    }
                }
            }
        }
    }

    private func miniStat(_ value: String, _ label: String, _ color: Color) -> some View {
        VStack(spacing: 0) {
            Text(value).font(.title3.weight(.semibold)).foregroundStyle(color)
            Text(label).font(.caption2).foregroundStyle(.secondary)
        }
        .frame(minWidth: 54)
    }

    private func card<Content: View>(_ title: String, _ icon: String, _ accent: Color,
                                     @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: icon).foregroundStyle(accent)
                Text(title).font(.headline)
            }
            content()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(12)
        .background(Color.secondary.opacity(0.05), in: RoundedRectangle(cornerRadius: Radius.md))
    }

    // MARK: data

    private func loadAll() async {
        async let r = fetchRuns()
        async let rec = fetchReceipts()
        async let g = fetchGit()
        runs = await r
        receipts = await rec
        git = await g
        loaded = true
        await generateBriefing()
    }

    // generateBriefing writes a one-line "what matters now" gloss from the
    // aggregated state via the on-device model (free, private, display-only).
    // No-op when Apple Intelligence isn't available -- the cards stand alone.
    private func generateBriefing() async {
        guard FoundationModelSummarizer.isAvailable else { return }
        var parts: [String] = []
        let attn = model.attentionProjects
        if attn.isEmpty {
            parts.append("No projects need attention.")
        } else {
            let items = attn.prefix(5)
                .map { "\($0.name) (\($0.suggest ?? "needs attention"))" }
                .joined(separator: "; ")
            parts.append("Needs attention: \(items).")
        }
        if !running.isEmpty { parts.append("\(running.count) agent run(s) in flight.") }
        if reviewBranches > 0 { parts.append("\(reviewBranches) agent branch(es) awaiting review.") }
        if let s = git { parts.append("Git: \(s.dirty) dirty, \(s.ahead) ahead of origin, \(s.behind) behind.") }
        if let gloss = await FoundationModelSummarizer.summarize(
            parts.joined(separator: " "),
            instruction: "Write a one-sentence status briefing for a developer's command center. Lead with what most needs action. No preamble") {
            briefing = gloss
        }
    }

    private func fetchRuns() async -> [AgentRunJSON] {
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, ["queue", "--json"])
        guard let d = r.output.data(using: .utf8),
              let v = try? JSONDecoder().decode([AgentRunJSON].self, from: d) else { return [] }
        return v
    }

    private func fetchReceipts() async -> [AgentReceipt] {
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, ["queue", "--receipts", "--json"])
        guard let d = r.output.data(using: .utf8),
              let v = try? JSONDecoder().decode(ReceiptEnvelope.self, from: d) else { return [] }
        return v.receipts
    }

    private func fetchGit() async -> ReposSummary? {
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, ["repos", "--json"])
        guard let d = r.output.data(using: .utf8),
              let v = try? JSONDecoder().decode(ReposEnvelope.self, from: d) else { return nil }
        return v.summary
    }
}

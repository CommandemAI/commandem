import SwiftUI

// HomeSaturatePanel surfaces the quota-maximizing worker (`commandem saturate`)
// on the Home command center -- a notable, differentiated feature that turns
// UNUSED weekly Claude allowance into a reviewable batch of roadmap work.
//
// Button-triggered on purpose (NOT auto-polled like the fleet feed): proposing
// spawns `saturate --json`, so it runs only when the user asks -- the home view
// stays spawn-free on open. Dry-run first (Propose), then an explicit Stage that
// enqueues plan-only; nothing executes until the runner. The honest framing
// (heuristic sizing, plan-only) rides along in the captions.
struct HomeSaturatePanel: View {
    let model: CommandemModel

    @State private var result: SaturateResult?
    @State private var busy = false
    @State private var staged = false

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                SectionHeader("Quota worker")
                Spacer()
                if let r = result {
                    Text("\(r.headroom_pct)% weekly headroom")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            Text("Turn your unused weekly Claude allowance into a reviewable batch of roadmap work.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            if let r = result {
                let props = r.proposed ?? []
                if props.isEmpty {
                    Text("No Now/Next roadmap missions to propose right now.")
                        .font(.caption).foregroundStyle(.secondary)
                } else {
                    ForEach(props.prefix(6)) { p in SaturateProposalRow(p: p).equatable() }
                    if props.count > 6 {
                        Text("+\(props.count - 6) more").font(.caption2).foregroundStyle(.secondary)
                    }
                    HStack {
                        Text("\(r.count) task(s) - est ~$\(r.est_total_usd, specifier: "%.2f")")
                            .font(.caption).foregroundStyle(.secondary)
                        Spacer()
                        if staged {
                            Label("Staged", systemImage: "checkmark.circle.fill")
                                .font(.caption).foregroundStyle(StatusPalette.good)
                        } else {
                            Button("Stage \(r.count) plan-only") { Task { await stage() } }
                                .controlSize(.small).disabled(busy)
                        }
                    }
                    Text("Plan-only: staged to the queue for review. Nothing runs until you start `commandem runner`. Sizing is a flat-plan heuristic, not an invoice.")
                        .font(.caption2).foregroundStyle(.tertiary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }

            HStack(spacing: Space.sm) {
                Button(busy && result == nil ? "Proposing..." : (result == nil ? "Propose roadmap work" : "Refresh")) {
                    Task { await propose() }
                }
                .controlSize(.small).disabled(busy)
            }
        }
        .padding(Space.md)
        .background(StatusPalette.info.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.md))
        .overlay(RoundedRectangle(cornerRadius: Radius.md).stroke(StatusPalette.info.opacity(0.15)))
    }

    private func propose() async {
        busy = true; staged = false
        defer { busy = false }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["saturate", "--json"])
        if let d = r.output.data(using: .utf8),
           let decoded = try? JSONDecoder().decode(SaturateResult.self, from: d) {
            result = decoded
        }
    }

    private func stage() async {
        guard let r = result else { return }
        busy = true
        defer { busy = false }
        let res = await CommandemExec.capture(commandemPath: model.commandemPath, ["saturate", "--stage", "--json"])
        if let d = res.output.data(using: .utf8),
           let decoded = try? JSONDecoder().decode(SaturateResult.self, from: d) {
            staged = true
            model.flash("Staged \(decoded.staged ?? r.count) plan-only task(s). Review in the queue; run with the runner.")
        } else {
            model.flash("Staged \(r.count) plan-only task(s).")
        }
    }
}

struct SaturateProposalRow: View, Equatable {
    let p: SaturateProposal
    var body: some View {
        HStack(spacing: Space.sm) {
            // Routes through the ONE shared MissionStatusPalette
            // (AppTheme.swift, Mission m-fed79cd3) -- this view used to
            // special-case only "now", one of five mutually inconsistent
            // per-view mappings the design doc's audit found.
            Text(p.status.uppercased())
                .font(.system(size: 9, weight: .bold))
                .foregroundStyle(MissionStatusPalette.color(p.status))
                .frame(width: 34, alignment: .leading)
            Text(p.project).font(.caption.weight(.semibold))
            Text(p.mission).font(.caption).foregroundStyle(.secondary)
                .lineLimit(1).truncationMode(.tail)
            Spacer()
            Text("~$\(p.est_cost_usd, specifier: "%.2f")")
                .font(.caption2).foregroundStyle(.secondary)
        }
    }
}

// Matches `commandem saturate --json`.
struct SaturateResult: Decodable {
    let headroom_pct: Int
    let headroom_src: String
    let fit_runs: Int
    let count: Int
    let est_total_usd: Double
    let proposed: [SaturateProposal]?
    let staged: Int?
}

struct SaturateProposal: Decodable, Identifiable, Equatable {
    let project: String
    let mission: String
    let status: String
    let est_cost_usd: Double
    var id: String { project + "\u{1}" + mission }
}

extension SaturateProposal {
    private enum CodingKeys: String, CodingKey {
        case project, mission, legacyMission = "phase", status, est_cost_usd
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decode(String.self, forKey: .project)
        mission = try c.decodeIfPresent(String.self, forKey: .mission)
            ?? c.decode(String.self, forKey: .legacyMission)
        status = try c.decode(String.self, forKey: .status)
        est_cost_usd = try c.decode(Double.self, forKey: .est_cost_usd)
    }
}

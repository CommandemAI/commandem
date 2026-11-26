import SwiftUI

// Views of the Bridge command view (Mission m-e1371166). BridgeDashboard
// decides the items; these draw them with the shared dashboard parts
// (DashActionCard, DashChip, DashActions, DashSectionHeader, DashShowAllButton).
// Rules: no I/O, no subprocess, no preference access in a body. Each list is
// at most six flat cards; the expanded list and the updates are each ONE Text.

enum BridgeCommandLook {
    static func of(_ section: BridgeCommandSection) -> (icon: String, tone: DashTone) {
        switch section {
        case .lanes: return ("person.2.wave.2", .info)
        case .campaigns: return ("flag.2.crossed", .neutral)
        case .missions: return ("target", .neutral)
        case .updates: return ("clock.arrow.circlepath", .neutral)
        }
    }
}

/// A flat progress meter over a track. Drawn in one Canvas, so it costs one view.
struct DashProgressBar: View {
    let fraction: Double
    var tone: DashTone = .info
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        Canvas { context, size in
            let track = Path(roundedRect: CGRect(origin: .zero, size: size), cornerRadius: size.height / 2)
            context.fill(track, with: .color(appearance.secondary.opacity(0.22)))
            let f = min(1, max(0, fraction))
            guard f > 0 else { return }
            let width = max(size.height, size.width * CGFloat(f))
            let fill = Path(roundedRect: CGRect(x: 0, y: 0, width: width, height: size.height), cornerRadius: size.height / 2)
            context.fill(fill, with: .color(appearance.dash(tone)))
        }
        .frame(height: 6)
        .accessibilityHidden(true)
    }
}

struct BridgeLaneCard: View {
    let row: BridgeLaneRow
    let now: Date
    let avatar: ProjectAvatar?
    let openPlan: () -> Void
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        DashActionCard(project: row.project, avatar: avatar, note: row.age,
                       headline: BridgeDoc.clip(row.task, BridgeDoc.taskCap), tone: row.status.tone,
                       identifier: "bridge.card.lane",
                       chips: {
                           OverviewFlowLayout(spacing: 6) {
                               DashChip(text: row.status.label, tone: row.status.tone)
                               DashChip(text: BridgeDoc.clip(row.shownName, 44), systemImage: "person.crop.square", help: row.tagHelp)
                               DashChip(text: row.agentLine, systemImage: "cpu")
                               if let ref = row.missionRef {
                                   DashChip(text: "Mission " + (ref.split(separator: "@").last.map(String.init) ?? ref),
                                            systemImage: "target")
                               }
                           }
                       },
                       detail: {
                           Text("Last result: " + row.result)
                               .font(.system(size: 11)).foregroundStyle(appearance.secondary).lineLimit(2)
                       },
                       footer: {
                           HStack(spacing: Space.sm) {
                               if !row.actions.isEmpty { DashActions(actions: row.actions, subject: row.shownName) }
                               if row.missionRef != nil {
                                   Button("Plan", action: openPlan).buttonStyle(.link).font(.system(size: 11))
                                       .accessibilityIdentifier("bridge.lane.plan")
                               }
                           }.padding(.top, 2)
                       })
    }
}

struct BridgeCampaignCard: View {
    let row: BridgeCampaignRow
    let avatar: ProjectAvatar?
    let openPlan: () -> Void
    @Environment(\.overviewAppearance) private var appearance

    private var tone: DashTone {
        switch row.risk {
        case .late: return .failed
        case .atRisk: return .needsYou
        default: return .neutral
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                Text(row.project).font(.system(size: 12, weight: .medium)).foregroundStyle(appearance.secondary).lineLimit(1)
                Spacer(minLength: Space.sm)
                Text(row.dueText).font(.system(size: 11).monospacedDigit()).foregroundStyle(appearance.secondary)
            }
            Text(row.title).font(.system(size: 13, weight: .semibold)).foregroundStyle(appearance.primary)
                .lineLimit(2).fixedSize(horizontal: false, vertical: true)
            DashProgressBar(fraction: row.fraction, tone: row.risk == .none ? .info : tone)
            HStack(spacing: Space.sm) {
                Text(row.progressText).font(.system(size: 11)).foregroundStyle(appearance.secondary)
                switch row.risk {
                case .atRisk: DashChip(text: "At risk", systemImage: "exclamationmark.triangle.fill", tone: .needsYou)
                case .late: DashChip(text: "Late", systemImage: "exclamationmark.octagon.fill", tone: .failed)
                case .notReported: DashChip(text: "Risk not reported", systemImage: "questionmark.circle")
                case .none: EmptyView()
                }
                Spacer(minLength: Space.sm)
                Button("Plan", action: openPlan).buttonStyle(.link).font(.system(size: 11))
                    .accessibilityIdentifier("bridge.campaign.plan")
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface(tone: tone.home)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("bridge.card.campaign")
    }
}

struct BridgeMissionCard: View {
    let row: BridgeMissionRow
    let avatar: ProjectAvatar?
    let openPlan: () -> Void
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                Text(row.project).font(.system(size: 12, weight: .medium)).foregroundStyle(appearance.secondary).lineLimit(1)
                Spacer(minLength: Space.sm)
                Text(row.updateText).font(.system(size: 11).monospacedDigit()).foregroundStyle(appearance.secondary)
            }
            Text(row.title).font(.system(size: 13, weight: .semibold)).foregroundStyle(appearance.primary)
                .lineLimit(2).fixedSize(horizontal: false, vertical: true)
            DashProgressBar(fraction: row.fraction)
            HStack(spacing: Space.sm) {
                Text(row.progressText).font(.system(size: 11)).foregroundStyle(appearance.secondary)
                DashChip(text: row.ownerText, systemImage: "person.crop.square")
                Spacer(minLength: Space.sm)
                Button("Plan", action: openPlan).buttonStyle(.link).font(.system(size: 11))
                    .accessibilityIdentifier("bridge.mission.plan")
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("bridge.card.mission")
    }
}

/// The expanded Show all list: one Text, one line per row.
struct BridgeCommandDocument: View {
    let lines: [String]
    @Environment(\.overviewAppearance) private var appearance
    var body: some View {
        Text(lines.joined(separator: "\n"))
            .font(.system(size: 11.5)).foregroundStyle(appearance.primary)
            .lineSpacing(5).textSelection(.enabled)
            .frame(maxWidth: .infinity, alignment: .leading)
            .overviewCardSurface()
            .accessibilityIdentifier("bridge.command.document")
    }
}

/// Updates, newest first, as one document.
struct BridgeUpdatesDocument: View {
    let rows: [BridgeUpdateRow]
    let hasMore: Bool
    @Environment(\.overviewAppearance) private var appearance

    private var attributed: AttributedString {
        var out = AttributedString()
        for (i, row) in rows.enumerated() {
            var head = AttributedString(row.age + "  " + row.project + "  " + row.kind + "  ")
            head.foregroundColor = appearance.secondary
            var body = AttributedString(row.summary)
            body.foregroundColor = appearance.primary
            out += head
            out += body
            if i < rows.count - 1 { out += AttributedString("\n") }
        }
        return out
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Text(attributed)
                .font(.system(size: 11.5)).lineSpacing(5).textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
            if hasMore {
                Text("Older updates are in the Log.").font(.system(size: 11)).foregroundStyle(appearance.secondary)
            }
        }
        .overviewCardSurface()
        .accessibilityIdentifier("bridge.command.updates")
    }
}

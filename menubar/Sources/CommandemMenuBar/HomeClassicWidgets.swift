import SwiftUI

// Pieces the all-projects Home redesign (Mission m-3e8cf49c, phase 1) took off
// the default page, kept as opt-in widgets so no capability is deleted. Both
// are the previous inline code, moved: the four bucket tiles and the bottom
// Usage block. Enable them through Home's Edit layout / Customize menu.

/// The old four stat tiles (Needs attention, Active, Idle, Projects).
struct HomeBucketTiles: View {
    let model: CommandemModel
    let onSelect: (String) -> Void

    var body: some View {
        LazyVGrid(columns: [GridItem(.adaptive(minimum: 140), spacing: Space.md)], spacing: Space.md) {
            tile("Projects needing attention", model.attentionProjects.count, StatusPalette.warn) {
                if let p = model.attentionProjects.first { onSelect(p.name) }
            }
            tile("Active", model.activeProjects.count, .primary) {
                if let p = model.activeProjects.first { onSelect(p.name) }
            }
            tile("Idle", model.quietProjects.count, .secondary) {
                if let p = model.quietProjects.first { onSelect(p.name) }
            }
            tile("Projects", model.projects.count, .primary) {}
        }
    }

    @ViewBuilder
    private func tile(_ label: String, _ n: Int, _ color: Color, _ tap: @escaping () -> Void) -> some View {
        Button(action: tap) {
            VStack(alignment: .leading, spacing: Space.xs) {
                Text("\(n)").font(.system(.title, weight: .bold).monospacedDigit())
                    .foregroundStyle(n == 0 ? Color.secondary : color)
                Text(label).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .homeCardSurface()
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(label): \(n)")
    }
}

/// The old bottom Usage block (sessions, messages, tokens, the real
/// subscription bars and the rolling-window meter). Fetches only while it is
/// mounted, once, so a Home without it spawns nothing for it.
struct HomeUsageBlock: View {
    let model: CommandemModel
    let onUsage: () -> Void
    @State private var report: CommandemUsage.Report?
    @State private var failed = false

    var body: some View {
        HomeCard("Usage", systemImage: "chart.bar", accessory: {
            Button("Details", action: onUsage).controlSize(.small)
        }, content: {
            if let u = report?.total {
                Text("\(dialogsGrouped(u.sessions)) sessions · you \(dialogsGrouped(u.userMessages)) / agent \(dialogsGrouped(u.assistantMessages)) · \(dialogsGrouped(u.outputTokens)) output tokens")
                    .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                if let r = report?.real { RealUsageBars(real: r) }
                if let w = report?.window, let pct = w.pctUsed {
                    HStack {
                        Text("Window: \(w.type.replacingOccurrences(of: "_", with: " "))")
                            .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                        Spacer()
                        Text("~\(pct)% used (estimate)").font(HomeType.number)
                            .foregroundStyle(pct > 85 ? HomeTone.needsYou.color : HomeType.secondaryColor)
                    }
                    HomeMeter(fraction: Double(pct) / 100, width: 160)
                }
            } else if failed {
                HomeFailureLine(source: "usage totals", onRetry: nil)
            } else {
                Text("Reading usage…").font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            }
        })
        .task {
            let r = await CommandemUsage.fetch(commandemPath: model.commandemPath)
            if r == nil { failed = true } else { report = r }
        }
    }
}

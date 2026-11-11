import SwiftUI

// "Active now": the Missions with agent work in flight, as a short band at
// the top of Plan. The data is the additive `active_now` / `mission_last_run`
// fields on `commandem plan --json` (cmd/commandem/plan_active.go), joined
// Go-side from the queue's runs and the receipts' Mission refs, so Swift only
// renders it and the refresh Plan already performs carries it (no new poll).
//
// Render doctrine: the section is bounded by in-flight work (capped at
// `maxRows`, the remainder named, never silently dropped) and each row is an
// Equatable child over value inputs, so a Plan refresh that changes nothing
// re-renders nothing here. It is NOT a scrolled list and reads no hot
// @Observable state or @AppStorage.

/// One Mission with work in flight, as `plan --json` reports it.
struct ActiveNowItem: Decodable, Equatable, Identifiable {
    let project: String
    let missionID: String?
    let index: Int
    let title: String
    /// awaiting_approval | running | queued | failed_check
    let state: String
    let agent: String?
    let runID: String
    let sinceSeconds: Int
    /// approve | watch | debrief (each an existing route)
    let action: String

    var id: String { missionID.map { "\(project)@\($0)" } ?? "\(project)#\(index)" }

    private enum CodingKeys: String, CodingKey {
        case project, index, title, state, agent, action
        case missionID = "mission_id", runID = "run_id", sinceSeconds = "since_seconds"
    }
}

enum ActiveNow {
    static let maxRows = 6

    static func stateLabel(_ state: String) -> String {
        switch state {
        case "awaiting_approval": return "Waiting for your approval"
        case "running": return "Running"
        case "queued": return "Queued"
        case "failed_check": return "Stopped on a failed check"
        default: return state
        }
    }

    static func actionLabel(_ action: String) -> String {
        switch action {
        case "approve": return "Approve"
        case "debrief": return "Debrief"
        default: return "Watch"
        }
    }

    /// 0 approval, 1 running, 2 queued, 3 failed check; nil when not in flight.
    static func rank(_ state: String) -> Int? {
        switch state {
        case "awaiting_approval": return 0
        case "running": return 1
        case "queued": return 2
        case "failed_check": return 3
        default: return nil
        }
    }

    static func durationLabel(_ seconds: Int) -> String {
        let s = max(0, seconds)
        if s < 60 { return "\(s)s" }
        if s < 3600 { return "\(s / 60)m" }
        if s < 86400 { return "\(s / 3600)h \((s % 3600) / 60)m" }
        return "\(s / 86400)d"
    }

    /// The canonical Mission ref the Go side keys `mission_last_run` by.
    static func missionRef(project: String, missionID: String?, index: Int) -> String {
        missionID.map { "\(project)@\($0)" } ?? "\(project)#\(index)"
    }

    /// Rank by Mission ref, for the Activity sort.
    static func ranks(_ items: [ActiveNowItem]) -> [String: Int] {
        var out: [String: Int] = [:]
        for item in items { if let r = rank(item.state) { out[item.id] = r } }
        return out
    }

    static func color(_ state: String) -> Color {
        switch state {
        case "awaiting_approval": return .orange
        case "running": return .green
        case "failed_check": return .red
        default: return .secondary
        }
    }
}

private struct ActiveNowRow: View, Equatable {
    let item: ActiveNowItem
    let onAction: (ActiveNowItem) -> Void
    static func == (a: Self, b: Self) -> Bool { a.item == b.item } // closure excluded by design

    var body: some View {
        HStack(spacing: Space.sm) {
            Circle().fill(ActiveNow.color(item.state)).frame(width: 8, height: 8)
                .accessibilityHidden(true)
            Text(item.title).font(.callout.weight(.semibold)).lineLimit(1).truncationMode(.tail)
                .layoutPriority(1)
            Text(item.project).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            Spacer(minLength: Space.sm)
            Text(ActiveNow.stateLabel(item.state)).font(.caption)
                .foregroundStyle(ActiveNow.color(item.state)).lineLimit(1)
            if let agent = item.agent, !agent.isEmpty {
                Text(agent).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
            Text(ActiveNow.durationLabel(item.sinceSeconds)).font(.caption.monospacedDigit())
                .foregroundStyle(.secondary).frame(minWidth: 44, alignment: .trailing)
            Button(ActiveNow.actionLabel(item.action)) { onAction(item) }
                .controlSize(.small)
                .accessibilityIdentifier("plan.activeNow.action")
        }
        .accessibilityElement(children: .combine)
    }
}

/// Hidden entirely when nothing is in flight.
struct ActiveNowSection: View {
    let items: [ActiveNowItem]
    let onAction: (ActiveNowItem) -> Void

    var body: some View {
        if !items.isEmpty {
            let shown = Array(items.prefix(ActiveNow.maxRows))
            VStack(alignment: .leading, spacing: Space.xs) {
                Text("Active now · \(items.count)").font(.caption.weight(.bold))
                    .foregroundStyle(.secondary)
                ForEach(shown) { item in
                    ActiveNowRow(item: item, onAction: onAction).equatable()
                }
                if items.count > shown.count {
                    Text("+\(items.count - shown.count) more in Agents").font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            .padding(Space.sm)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.secondary.opacity(0.075), in: RoundedRectangle(cornerRadius: 10))
            .accessibilityIdentifier("plan.activeNow")
        }
    }
}

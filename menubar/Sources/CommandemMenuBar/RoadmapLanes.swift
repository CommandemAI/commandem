import SwiftUI

/// The project's own missions as STATUS LANES -- a kanban that lives inside the
/// Roadmap pane.
///
/// A board existed already, but only as a CROSS-PROJECT overlay reached from
/// the command palette, so a single project's roadmap had exactly one view and
/// no way to see where its work was piling up. That is the question a board
/// answers and a list cannot: a list shows order, a board shows DISTRIBUTION.
/// On this project it makes the seven-in-flight problem visible as a column
/// that is visibly too tall rather than as a number you have to notice.
///
/// Render shape follows the pane doctrine: this is a BOUNDED grid of small
/// cards (four lanes, each capped), not a scrolled region, so composed SwiftUI
/// views are the right tool here -- the document rule governs scrolled regions
/// whose length grows without bound, which is the LIST, not this.
struct RoadmapLanes: View {
    let missions: [RoadmapMission]
    var onCycle: (Int) -> Void = { _ in }
    var onOpen: (Int) -> Void = { _ in }
    /// Set a mission's status DIRECTLY -- what a drop means, as distinct from
    /// onCycle's step-through-the-cycle.
    var onSetStatus: (Int, String) -> Void = { _, _ in }

    /// Which lane is under a drag right now, for the drop highlight.
    @State private var targeted: String?

    /// Done grows without bound (154 on this repo) and is the one lane nobody
    /// scans, so it shows the most recent few and says how many it hid. The
    /// open lanes are never truncated -- hiding open work is how a board
    /// starts lying about capacity.
    static let doneCap = 8

    private static let lanes: [(id: String, title: String)] = [
        ("now", "Now"), ("next", "Next"), ("later", "Later"), ("done", "Done"),
    ]

    /// Missions carrying their STORED index, so a card can address
    /// `roadmap --set N` exactly like the list does.
    private func inLane(_ id: String) -> [(idx: Int, mission: RoadmapMission)] {
        let all = missions.enumerated()
            .filter { normalized($0.element.status) == id }
            .map { (idx: $0.offset, mission: $0.element) }
        return id == "done" ? Self.visibleDone(all) : all
    }

    /// Lane for a stored status. Static + pure so the coverage contract (every
    /// mission lands in exactly one lane) is testable without mounting a view.
    static func laneOf(_ s: String) -> String {
        switch s {
        case "now", "next", "done": return s
        default: return "later"   // unknown statuses land somewhere visible
        }
    }

    /// The done lane's visible tail: the most recent doneCap entries. Trimming
    /// the OLDEST is deliberate -- cutting the newest would hide what you just
    /// shipped, which is the half of Done anyone actually looks at.
    static func visibleDone<T>(_ all: [T]) -> [T] {
        all.count > doneCap ? Array(all.suffix(doneCap)) : all
    }

    private func normalized(_ s: String) -> String { Self.laneOf(s) }

    private func hiddenDone() -> Int {
        max(0, missions.filter { normalized($0.status) == "done" }.count - Self.doneCap)
    }

    var body: some View {
        LazyVGrid(columns: [GridItem(.adaptive(minimum: 190, maximum: 340),
                                     spacing: Space.sm, alignment: .top)],
                  alignment: .leading, spacing: Space.sm) {
            ForEach(Self.lanes, id: \.id) { lane in
                laneColumn(lane.id, lane.title)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func laneColumn(_ id: String, _ title: String) -> some View {
        // DRAG TO RESTATUS. The cross-project board already worked this way;
        // these lanes did not, which made them look like a board and behave
        // like a table. The drag payload is the mission's STORED INDEX as a
        // string -- the same address `roadmap --set N` uses -- so a drop is
        // one CLI call and no new identifier had to be invented.
        laneBody(id, title)
            .dropDestination(for: String.self) { items, _ in
                guard let raw = items.first, let idx = Int(raw),
                      idx >= 0, idx < missions.count else { return false }
                // Dropping into the lane a card already sits in is a no-op
                // rather than a write: it would spend a CLI call and a reload
                // to change nothing, and the reload is visible.
                guard Self.laneOf(missions[idx].status) != id else { return false }
                onSetStatus(idx, id)
                return true
            } isTargeted: { hit in
                if hit { targeted = id } else if targeted == id { targeted = nil }
            }
    }

    @ViewBuilder
    private func laneBody(_ id: String, _ title: String) -> some View {
        let items = inLane(id)
        let total = missions.filter { normalized($0.status) == id }.count
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Circle().fill(laneColor(id)).frame(width: 7, height: 7)
                Text(title).font(.caption.bold())
                Text("\(total)").font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
                Spacer(minLength: 0)
                // The WIP signal, stated where the work is rather than only in
                // the summary strip: a Now lane over the soft limit is the
                // thing a board is supposed to make obvious.
                if id == "now" && total > RoadmapPulse.wipSoftLimit {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .font(.caption2).foregroundStyle(StatusPalette.warn)
                        .help("Over the soft WIP limit of \(RoadmapPulse.wipSoftLimit). Finish work before starting more.")
                }
            }
            if items.isEmpty {
                Text("-").font(.caption2).foregroundStyle(.tertiary)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            ForEach(items, id: \.idx) { item in
                LaneCard(index: item.idx, mission: item.mission,
                         tint: laneColor(id),
                         onCycle: { onCycle(item.idx) },
                         onOpen: { onOpen(item.idx) })
                    .draggable(String(item.idx))
            }
            if id == "done", hiddenDone() > 0 {
                Text("+\(hiddenDone()) earlier").font(.caption2).foregroundStyle(.tertiary)
            }
        }
        .padding(8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: Radius.sm)
            .fill(targeted == id
                  ? Color.secondary.opacity(0.16)
                  : (Surface.elevated.color ?? Color.secondary.opacity(0.06))))
        .overlay(RoundedRectangle(cornerRadius: Radius.sm)
            .strokeBorder(laneColor(id).opacity(targeted == id ? 0.65 : 0), lineWidth: 1.5))
    }

    // Routes through the ONE shared MissionStatusPalette (AppTheme.swift,
    // Mission m-fed79cd3) -- this mapping happens to already match it
    // (now=info/next=warn), so this view's appearance is unchanged; it is
    // the OTHER four views (RoadmapView, RoadmapBoardView, HomeRoadmapSummary,
    // WeekView, SaturatePanel) that converge onto THIS one.
    private func laneColor(_ id: String) -> Color {
        MissionStatusPalette.color(id)
    }
}

/// One card. An Equatable child struct over value data, per the render
/// doctrine -- a lane is rebuilt whenever the roadmap reloads, and a card that
/// inherits the pane's every invalidation is how the roadmap wedged before.
private struct LaneCard: View, Equatable {
    let index: Int
    let mission: RoadmapMission
    let tint: Color
    var onCycle: () -> Void = {}
    var onOpen: () -> Void = {}

    static func == (l: LaneCard, r: LaneCard) -> Bool {
        l.index == r.index && l.mission == r.mission && l.tint == r.tint
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 5) {
                // The stored index, which is the address `roadmap --set N`
                // uses -- the same affordance the list keeps.
                Text("#\(index + 1)")
                    .font(.caption2.monospacedDigit()).foregroundStyle(.tertiary)
                Spacer(minLength: 0)
                Button(action: onCycle) {
                    Circle().fill(tint).frame(width: 8, height: 8)
                }
                .buttonStyle(.plain)
                .help("Cycle status: now → next → later → done")
            }
            Text(String(mission.title.prefix(120)))
                .font(.caption).lineLimit(3)
                .fixedSize(horizontal: false, vertical: true)
            if let tasks = mission.tasks, !tasks.isEmpty {
                let done = tasks.filter { $0.effectiveState == "done" }.count
                Text("\(done)/\(tasks.count) tasks")
                    .font(.caption2).foregroundStyle(.secondary)
            }
        }
        .padding(7)
        .frame(maxWidth: .infinity, alignment: .leading)
        .themedSurface(.elevated,
                       fallback: Color(nsColor: .textBackgroundColor).opacity(0.5),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
        .overlay(RoundedRectangle(cornerRadius: Radius.sm)
            .strokeBorder(Color.secondary.opacity(0.15), lineWidth: 1))
        .contentShape(Rectangle())
        .onTapGesture(perform: onOpen)
        .help("Open #\(index + 1) in the list to edit it")
    }
}

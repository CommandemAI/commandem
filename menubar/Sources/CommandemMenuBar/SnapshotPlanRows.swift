#if DEBUG
import Foundation
import SwiftUI

/// Fixture for the Plan > Missions row snapshot (21r). Hermetic: no CLI, no registry.
enum SnapshotPlanRows {
    private static func tasks(_ rows: [(String, String?)]) -> [RoadmapTask] {
        rows.map { RoadmapTask(title: $0.0, done: $0.1 == "done" ? true : nil, state: $0.1 == "done" ? nil : $0.1) }
    }

    private static func mission(_ id: String, _ title: String, _ status: String, step: String, index: Int,
                                trust: MissionTrustVocab, tasks t: [RoadmapTask]) -> RoadmapMission {
        RoadmapMission(stableID: id, title: title, status: status, note: nil, campaign: nil, tasks: t,
                       step: MissionStepJSON(step: step, step_index: index, trust: trust.rawValue))
    }

    static let missions: [RoadmapMission] = [
        mission("m-h2", "Explain a desk checkout", "now", step: "shape", index: 0, trust: .unknown,
                tasks: tasks([("Show the return date", nil), ("Review staff wording", "ask"),
                              ("Avoid collecting borrower identity", nil)])),
        mission("m-h7", "Link the Pocket pickup", "now", step: "build", index: 1, trust: .unverified,
                tasks: tasks([("Show the pickup window", "done"), ("Match Pocket terminology", nil),
                              ("Review unavailable equipment", nil)])),
        mission("m-h3", "Add a reservation handoff", "next", step: "shape", index: 0, trust: .unknown,
                tasks: tasks([("Show availability from API", nil), ("Link the Pocket pickup", "ask")])),
        mission("m-h4", "Explore a kiosk layout", "later", step: "shape", index: 0, trust: .unknown,
                tasks: tasks([("Sketch a large-text screen", nil)])),
        mission("m-h9", "Sort equipment by location", "done", step: "land", index: 3, trust: .verified, tasks: []),
    ]
}

extension Snapshot {
    /// The Plan > Missions Kanban page: board lanes, then one decorated document of
    /// Mission rows. Board mode is the stored `commandem.roadmapPhaseView`, so the
    /// view reads a throwaway defaults suite (never the real preferences).
    /// 21r-plan-missions-rows is the before/after evidence for the row cleanup;
    /// the -selected variant shows the revealed action strip.
    static func renderPlanRowSamples(model: CommandemModel, into dir: String) {
        let suite = "plan-rows-snapshot-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { return }
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set("board", forKey: "commandem.roadmapPhaseView")
        let rows = SnapshotPlanRows.missions
        func view(select: Int?, dark: Bool) -> some View {
            let preview = RoadmapPreview(missions: rows, passed: 7, total: 9, failing: [],
                                         next: "Finish \"Explain a desk checkout\".")
            return RoadmapView(project: "Harbor Desk", model: model, preview: preview, previewSelect: select)
                .defaultAppStorage(defaults)
                .preferredColorScheme(dark ? .dark : .light)
        }
        shot("21r-plan-missions-rows", into: dir, size: CGSize(width: 900, height: 760)) {
            view(select: nil, dark: true)
        }
        shot("21r-plan-missions-rows-selected", into: dir, size: CGSize(width: 900, height: 760)) {
            view(select: 1, dark: true)
        }
        shot("21r-plan-missions-rows-light", into: dir, size: CGSize(width: 900, height: 760)) {
            view(select: nil, dark: false)
        }
    }
}
#endif

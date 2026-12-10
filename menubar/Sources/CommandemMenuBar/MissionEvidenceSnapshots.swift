#if DEBUG
import AppKit
import SwiftUI

/// Done Mission page with one task per grade plus one unrecorded, rendered through
/// the real `missionDetailDoc` (no CLI, no reads).
@MainActor
enum MissionEvidenceFixture {
    static func mission() -> RoadmapMission {
        RoadmapMission(stableID: "m-0e1d2c3b", title: "Reservation expiry stays visible", status: "done",
            note: "Shipped with checks recorded per task.", tasks: [
                RoadmapTask(title: "Hold the slot until the check passes", done: true,
                            note: "run r-4f9a21c7 passed the outcome gate", grade: "check"),
                RoadmapTask(title: "Owner confirms the wording", done: true,
                            note: "accepted in chat, commit 9c1e7ab", closed_by: "answer"),
                RoadmapTask(title: "Judge reviews the empty state", done: true,
                            note: "judge pass on 3f2a8d1e04", grade: "judge"),
                RoadmapTask(title: "Tidy the legacy copy", done: true),
                RoadmapTask(title: "Follow-up still open", done: false),
            ])
    }

    static func render(into dir: String) {
        let doc = RoadmapView.missionDetailDoc(mission(), index: 0, campaigns: [])
        Snapshot.shot("mission-evidence-rows", into: dir, size: CGSize(width: 620, height: 360)) {
            DecoratedDocView(text: doc, onLink: nil)
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
        }
    }
}
#endif

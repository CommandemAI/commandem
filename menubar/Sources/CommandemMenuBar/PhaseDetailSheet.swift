import SwiftUI
import AppKit

/// The PHASE DETAIL sheet (owner: "being able to double click on a roadmap
/// item to view a more detailed phase").
///
/// The phase LIST has to stay scannable at ~190 phases, so it truncates hard:
/// a 280-char title slice, a clipped note, a task COUNT, a comment COUNT. This
/// is where the untruncated content lives -- full title and note, every task
/// with its real state, and the whole comment thread. One document, for the
/// same reason as every other scrolled region on this surface.
struct PhaseDetailSheet: View {
    let phase: RoadmapPhase
    let index: Int
    let milestones: [RoadmapMilestone]
    var onWorkOnIt: () -> Void
    var onClose: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Phase detail").font(.headline)
                Spacer()
                Button("Work on it in chat", action: onWorkOnIt)
                    .buttonStyle(.borderless)
                Button("Done", action: onClose)
                    .keyboardShortcut(.defaultAction)
            }
            .padding(.horizontal, 16)
            .padding(.top, 14)
            .padding(.bottom, 8)

            Divider()

            DecoratedDocView(
                text: RoadmapView.phaseDetailDoc(phase, index: index, milestones: milestones),
                onLink: { _ in false })
        }
        .frame(width: 620, height: 560)
    }
}

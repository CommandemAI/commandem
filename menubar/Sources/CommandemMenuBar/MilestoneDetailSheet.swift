import SwiftUI
import AppKit

/// The MILESTONE DETAIL sheet (owner, 2026-09-06: "if i double click on a
/// milestone that i should be able to view all of the phases associated with
/// it, completed phases associated with it, and a lot more detail").
///
/// The body is ONE document (RoadmapView.milestoneDetailDoc) rather than a
/// ForEach of composed rows: a milestone can carry dozens of phases, which is
/// exactly the scrolled-region case the render doctrine binds. Each phase entry
/// is a link run, so clicking one closes the sheet and selects that phase --
/// per-row navigation without per-row views.
struct MilestoneDetailSheet: View {
    let milestone: RoadmapMilestone
    let index: Int
    let phases: [RoadmapPhase]
    var onOpenPhase: (Int) -> Void
    var onClose: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Milestone detail").font(.headline)
                Spacer()
                Button("Done") { onClose() }
                    .keyboardShortcut(.defaultAction)
            }
            .padding(.horizontal, 16)
            .padding(.top, 14)
            .padding(.bottom, 8)

            Divider()

            DecoratedDocView(
                text: RoadmapView.milestoneDetailDoc(milestone, index: index, phases: phases),
                onLink: { url in
                    guard url.scheme == "commandem", url.host == "phase",
                          let i = Int(url.pathComponents.filter({ $0 != "/" }).first ?? "")
                    else { return false }
                    onOpenPhase(i)
                    return true
                })
        }
        .frame(width: 620, height: 560)
    }
}

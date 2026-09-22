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
    var onSaveWhy: (String) -> Void
    var onOpenPhase: (Int) -> Void
    var onClose: () -> Void
    @State private var whyDraft: String

    init(milestone: RoadmapMilestone, index: Int, phases: [RoadmapPhase],
         onSaveWhy: @escaping (String) -> Void,
         onOpenPhase: @escaping (Int) -> Void, onClose: @escaping () -> Void) {
        self.milestone = milestone
        self.index = index
        self.phases = phases
        self.onSaveWhy = onSaveWhy
        self.onOpenPhase = onOpenPhase
        self.onClose = onClose
        _whyDraft = State(initialValue: milestone.why ?? "")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Campaign detail").font(.headline)
                Spacer()
                Button("Done") { onClose() }
                    .keyboardShortcut(.defaultAction)
            }
            .padding(.horizontal, 16)
            .padding(.top, 14)
            .padding(.bottom, 8)

            Divider()

            VStack(alignment: .leading, spacing: 6) {
                Text("Definition of done").font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
                TextEditor(text: $whyDraft)
                    .font(.callout)
                    .frame(height: 72)
                    .overlay(RoundedRectangle(cornerRadius: 6)
                        .strokeBorder(Color.secondary.opacity(0.25)))
                HStack {
                    Spacer()
                    Button("Save definition") {
                        onSaveWhy(whyDraft.trimmingCharacters(in: .whitespacesAndNewlines))
                    }
                    .disabled(whyDraft == (milestone.why ?? ""))
                }
            }
            .padding(.horizontal, 16).padding(.vertical, 10)

            Divider()

            DecoratedDocView(
                text: RoadmapView.milestoneDetailDoc(milestone, index: index, phases: phases),
                onLink: { url in
                    guard url.scheme == "commandem",
                          url.host == "mission" || url.host == "phase",
                          let i = Int(url.pathComponents.filter({ $0 != "/" }).first ?? "")
                    else { return false }
                    onOpenPhase(i)
                    return true
                })
        }
        .frame(width: 620, height: 560)
    }
}

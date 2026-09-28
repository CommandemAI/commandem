import SwiftUI
import AppKit

/// The PHASE DETAIL sheet (owner: "being able to double click on a roadmap
/// item to view a more detailed mission").
///
/// The mission LIST has to stay scannable at ~190 missions, so it truncates hard:
/// a 280-char title slice, a clipped note, a task COUNT, a comment COUNT. This
/// is where the untruncated content lives -- full title and note, every task
/// with its real state, and the whole comment thread. One document, for the
/// same reason as every other scrolled region on this surface.
struct MissionDetailSheet: View {
    let mission: RoadmapMission
    let index: Int
    let campaigns: [RoadmapCampaign]
    var project: String = ""
    var commandemPath: String? = nil
    var localCommentCount: Int = 0
    var onOpenLocalComments: () -> Void = {}
    var onWorkOnIt: () -> Void
    var onClose: () -> Void

    // The design BODY is fetched here, for this one mission, when the sheet
    // opens (`roadmap <project> --design N --json`): the roadmap list never
    // carries bodies (mission 488 audit: ~500 missions x 48 KB per tab open).
    // Assigned only on change; rendered inside the document below.
    @State private var design: RoadmapDesignPayload.Info? = nil

    private var missionWithDesign: RoadmapMission {
        guard let d = design else { return mission }
        var p = mission
        p.design_body = d.design_body
        p.design_truncated = d.design_truncated
        if let st = d.design_status { p.design_status = st }
        if let path = d.design_resolved, !path.isEmpty { p.design_resolved = path }
        return p
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Mission detail").font(.headline)
                Spacer()
                Button(action: onOpenLocalComments) {
                    Label(localCommentCount == 0 ? "Comment" : "Comments \(localCommentCount)",
                          systemImage: "text.bubble")
                }
                .buttonStyle(.borderless)
                .help("Open durable local comments; no agent or tracker write")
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
                text: RoadmapView.missionDetailDoc(missionWithDesign, index: index, campaigns: campaigns),
                onLink: { _ in false })
        }
        .frame(width: 620, height: 560)
        .task(id: index) {
            // Reset first: a sheet re-pointed at a mission WITHOUT a design must
            // not keep the previous mission's body (the guard below returns early).
            if design != nil { design = nil }
            guard !project.isEmpty, let path = mission.design_resolved, !path.isEmpty else { return }
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                                                ["roadmap", project, "--design", "\(index + 1)", "--json"])
            guard r.ok, let data = r.output.data(using: .utf8),
                  let payload = try? JSONDecoder().decode(RoadmapDesignPayload.self, from: data) else { return }
            if payload.design.design_body != design?.design_body { design = payload.design }
        }
    }
}

import SwiftUI
import AppKit

/// The MILESTONE DETAIL sheet (owner, 2026-09-06: "if i double click on a
/// campaign that i should be able to view all of the missions associated with
/// it, completed missions associated with it, and a lot more detail").
///
/// The body is ONE document (RoadmapView.campaignDetailDoc) rather than a
/// ForEach of composed rows: a campaign can carry dozens of missions, which is
/// exactly the scrolled-region case the render doctrine binds. Each mission entry
/// is a link run, so clicking one closes the sheet and selects that mission --
/// per-row navigation without per-row views.
struct CampaignDetailSheet: View {
    let campaign: RoadmapCampaign
    let index: Int
    let missions: [RoadmapMission]
    var localCommentCount: Int = 0
    var onOpenLocalComments: () -> Void = {}
    var onSaveWhy: (String) -> Void
    var onOpenMission: (Int) -> Void
    var onClose: () -> Void
    @State private var whyDraft: String

    init(campaign: RoadmapCampaign, index: Int, missions: [RoadmapMission],
         localCommentCount: Int = 0, onOpenLocalComments: @escaping () -> Void = {},
         onSaveWhy: @escaping (String) -> Void,
         onOpenMission: @escaping (Int) -> Void, onClose: @escaping () -> Void) {
        self.campaign = campaign
        self.index = index
        self.missions = missions
        self.localCommentCount = localCommentCount
        self.onOpenLocalComments = onOpenLocalComments
        self.onSaveWhy = onSaveWhy
        self.onOpenMission = onOpenMission
        self.onClose = onClose
        _whyDraft = State(initialValue: campaign.why ?? "")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Campaign detail").font(.headline)
                Spacer()
                Button(action: onOpenLocalComments) {
                    Label(localCommentCount == 0 ? "Comment" : "Comments \(localCommentCount)",
                          systemImage: ConversationLanguage.commentsIcon)
                }
                .buttonStyle(.borderless)
                .help("Open durable local comments; no agent or tracker write")
                // Names the campaign so VoiceOver reads an unambiguous target,
                // consistent with LocalCommentButton's labeling elsewhere.
                .accessibilityLabel(ConversationLanguage.commentsAccessibilityLabel(
                    count: localCommentCount, target: campaign.title))
                .accessibilityIdentifier("campaign-detail.comment")
                Button("Done") { onClose() }
                    .keyboardShortcut(.defaultAction)
            }
            .padding(.horizontal, 16)
            .padding(.top, 14)
            .padding(.bottom, 8)

            Divider()

            VStack(alignment: .leading, spacing: 6) {
                Text("Objectives").font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
                TextEditor(text: $whyDraft)
                    .font(.callout)
                    .frame(height: 72)
                    .overlay(RoundedRectangle(cornerRadius: 6)
                        .strokeBorder(Color.secondary.opacity(0.25)))
                HStack {
                    Spacer()
                    Button("Save objectives") {
                        onSaveWhy(whyDraft.trimmingCharacters(in: .whitespacesAndNewlines))
                    }
                    .disabled(whyDraft == (campaign.why ?? ""))
                }
            }
            .padding(.horizontal, 16).padding(.vertical, 10)

            Divider()

            DecoratedDocView(
                text: RoadmapView.campaignDetailDoc(campaign, index: index, missions: missions),
                onLink: { url in
                    guard url.scheme == "commandem",
                          url.host == "mission" || url.host == "phase",
                          let i = Int(url.pathComponents.filter({ $0 != "/" }).first ?? "")
                    else { return false }
                    onOpenMission(i)
                    return true
                })
        }
        .frame(width: 620, height: 560)
    }
}

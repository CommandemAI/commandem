import SwiftUI

enum CommentDestinationMode: String, Codable, CaseIterable, Identifiable {
    case localOnly = "local_only"
    case localAndTracker = "local_and_tracker"
    case trackerOnly = "tracker_only"

    var id: String { rawValue }

    var title: String {
        switch self {
        case .localOnly: "Local only"
        case .localAndTracker: "Local + linked tracker"
        case .trackerOnly: "Linked tracker only"
        }
    }

    var detail: String {
        switch self {
        case .localOnly: "Save to Commandem only"
        case .localAndTracker: "Save locally, then mirror after review"
        case .trackerOnly: "Keep an external-primary draft until review"
        }
    }
}

struct CommentDestinationPlan: Codable, Equatable {
    let mode: CommentDestinationMode
    let syncPosture: String
    let authority: String?
    let persistLocal: Bool
    let requiresBinding: Bool
    let requiresOutboundReview: Bool
    let createsRemoteObject: Bool

    enum CodingKeys: String, CodingKey {
        case mode, authority
        case syncPosture = "sync_posture"
        case persistLocal = "persist_local"
        case requiresBinding = "requires_binding"
        case requiresOutboundReview = "requires_outbound_review"
        case createsRemoteObject = "creates_remote_object"
    }

    static let safeLocal = CommentDestinationPlan(
        mode: .localOnly, syncPosture: "local_only", authority: nil,
        persistLocal: true, requiresBinding: false,
        requiresOutboundReview: false, createsRemoteObject: false)

    static func safeFallback(for mode: CommentDestinationMode) -> CommentDestinationPlan {
        switch mode {
        case .localOnly: safeLocal
        case .localAndTracker:
            CommentDestinationPlan(
                mode: mode, syncPosture: "bound", authority: "local_primary",
                persistLocal: true, requiresBinding: true,
                requiresOutboundReview: true, createsRemoteObject: false)
        case .trackerOnly:
            CommentDestinationPlan(
                mode: mode, syncPosture: "bound", authority: "external_primary",
                persistLocal: false, requiresBinding: true,
                requiresOutboundReview: true, createsRemoteObject: false)
        }
    }
}

struct CommentDestinationResolution: Codable, Equatable {
    let project: String?
    let mode: CommentDestinationMode
    let source: String
    let plan: CommentDestinationPlan

    static func local(project: String) -> CommentDestinationResolution {
        CommentDestinationResolution(
            project: project, mode: .localOnly, source: "built_in", plan: .safeLocal)
    }

    var sourceLabel: String {
        switch source {
        case "project": "Project default"
        case "global": "Global default"
        default: "Built-in default"
        }
    }
}

struct CommentDestinationEnvelope: Codable {
    let commentDestination: CommentDestinationResolution
    let commentDestinations: [CommentDestinationPlan]?

    enum CodingKeys: String, CodingKey {
        case commentDestination = "comment_destination"
        case commentDestinations = "comment_destinations"
    }
}

struct CommentDestinationReview: Identifiable, Equatable {
    let id = UUID()
    let target: LocalCommentTarget
    let body: String
    let plan: CommentDestinationPlan

    static func == (lhs: CommentDestinationReview, rhs: CommentDestinationReview) -> Bool {
        lhs.target == rhs.target && lhs.body == rhs.body && lhs.plan == rhs.plan
    }
}

struct CommentDestinationReviewSheet: View {
    let review: CommentDestinationReview
    let close: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Label("Review external destination", systemImage: ConversationLanguage.trackerIcon)
                    .font(.headline)
                Spacer()
                Button("Close", action: close).keyboardShortcut(.cancelAction)
            }

            VStack(alignment: .leading, spacing: 7) {
                reviewRow("Destination", review.plan.mode.title)
                reviewRow("Target", review.target.contextLabel)
                reviewRow("Local copy", review.plan.persistLocal ? "Saved before mirroring" : "Not canonical until external approval")
                reviewRow("Authority", review.plan.authority == "external_primary" ? "Linked tracker is primary" : "Commandem is primary")
                reviewRow("Remote object", review.plan.createsRemoteObject ? "Would create one" : "Must already be linked")
            }
            .padding(12)
            .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.md))

            VStack(alignment: .leading, spacing: 5) {
                Text("Exact comment").font(.caption.weight(.semibold))
                ScrollView { Text(review.body).frame(maxWidth: .infinity, alignment: .leading) }
                    .frame(height: 110)
                    .padding(10)
                    .background(Color(nsColor: .textBackgroundColor), in: RoundedRectangle(cornerRadius: Radius.sm))
                    .overlay(RoundedRectangle(cornerRadius: Radius.sm)
                        .strokeBorder(Color.secondary.opacity(0.25)))
            }

            Label("No compatible linked tracker adapter is available for this project. The reviewed draft remains in the composer; nothing was written or promoted.",
                  systemImage: "link.badge.plus")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            Spacer()
            HStack {
                Text("A provider write requires the saved binding, privacy decision, audience, retention, and exact preview digest.")
                    .font(.caption2).foregroundStyle(.tertiary)
                Spacer()
                Button("Post comment") { }
                    .buttonStyle(.borderedProminent)
                    .disabled(true)
                    .help("Configure a compatible linked tracker adapter first.")
            }
        }
        .padding(18)
        .frame(width: 560, height: 430)
    }

    @ViewBuilder
    private func reviewRow(_ label: String, _ value: String) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(label).foregroundStyle(.secondary).frame(width: 100, alignment: .leading)
            Text(value).frame(maxWidth: .infinity, alignment: .leading)
        }
        .font(.caption)
    }
}

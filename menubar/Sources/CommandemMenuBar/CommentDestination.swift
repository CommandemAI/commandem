import Foundation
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

/// Content-bearing CLI preview kept only in memory. Apply sends the exact
/// reviewed fields back with their digest; the durable runtime stores only
/// content-free operation state.
struct LocalMarkdownDesktopPlan: Equatable {
    let rawPlan: String
    let approvalDigest: String
    let previewDigest: String
    let allowed: Bool
    let denials: [String]
    let bindingID: String
    let directory: String

    init(rawPlan: String, approvalDigest: String, previewDigest: String, allowed: Bool = true,
         denials: [String] = [], bindingID: String, directory: String) {
        self.rawPlan = rawPlan
        self.approvalDigest = approvalDigest
        self.previewDigest = previewDigest
        self.allowed = allowed
        self.denials = denials
        self.bindingID = bindingID
        self.directory = directory
    }

    init(response: String) throws {
        guard let data = response.data(using: .utf8),
              let version = try? JSONDecoder().decode(CollaborationContractVersion.self, from: data),
              version.schemaVersion == 1,
              let root = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              root["action"] as? String == "preview",
              let plan = root["local_markdown_plan"] as? [String: Any],
              let raw = try? JSONSerialization.data(withJSONObject: plan, options: [.sortedKeys]),
              let planVersion = try? JSONDecoder().decode(CollaborationContractVersion.self, from: raw),
              planVersion.schemaVersion == 1,
              let review = plan["review"] as? [String: Any],
              let preview = plan["preview"] as? [String: Any],
              let request = plan["request"] as? [String: Any],
              let digest = review["digest"] as? String,
              !digest.isEmpty,
              let previewDigest = preview["digest"] as? String,
              !previewDigest.isEmpty,
              let allowed = review["allowed"] as? Bool,
              let bindingID = request["binding_id"] as? String,
              !bindingID.isEmpty,
              preview["binding_id"] as? String == bindingID,
              let directory = request["directory"] as? String
        else { throw LocalMarkdownDesktopError.invalidPreview }
        guard let rawPlan = String(data: raw, encoding: .utf8) else {
            throw LocalMarkdownDesktopError.invalidPreview
        }
        self.rawPlan = rawPlan
        approvalDigest = digest
        self.previewDigest = previewDigest
        self.allowed = allowed
        denials = review["denials"] as? [String] ?? []
        self.bindingID = bindingID
        self.directory = directory
    }
}

enum LocalMarkdownDesktopError: LocalizedError {
    case invalidPreview

    var errorDescription: String? {
        "The Local Markdown preview did not match the versioned write contract."
    }
}

enum LocalMarkdownDesktopRequest {
    static func payload(target: LocalCommentTarget, body: String,
                        sourceID: String, revision: String,
                        directory: String, bindingID: String) throws -> String {
        let request: [String: Any] = [
            "schema_version": 1,
            "binding_id": bindingID,
            "account": "local-folder",
            "profile": URL(fileURLWithPath: directory).lastPathComponent,
            "directory": directory,
            "source": [
                "kind": "comment",
                "id": sourceID,
                "target": [
                    "kind": target.kind.rawValue,
                    "project_id": target.project,
                    "object_id": target.objectID,
                ],
                "revision": revision,
                "body": body,
                "visibility": "project",
                "provenance": ["origin": "local"],
            ],
            "operation": "create",
            "acknowledged": true,
        ]
        let data = try JSONSerialization.data(withJSONObject: request, options: [.sortedKeys])
        guard let payload = String(data: data, encoding: .utf8) else {
            throw LocalMarkdownDesktopError.invalidPreview
        }
        return payload
    }
}

struct CommentDestinationReviewSheet: View {
    let review: CommentDestinationReview
    let close: () -> Void
    let chooseDirectory: (String, @escaping (String) -> Void) -> Void
    let prepare: (String) async -> Void
    let apply: () async -> Void
    let plan: LocalMarkdownDesktopPlan?
    let error: String?
    let working: Bool
    @State private var directory = ""

    init(
        review: CommentDestinationReview,
        close: @escaping () -> Void,
        chooseDirectory: @escaping (String, @escaping (String) -> Void) -> Void = { _, _ in },
        prepare: @escaping (String) async -> Void = { _ in },
        apply: @escaping () async -> Void = {},
        plan: LocalMarkdownDesktopPlan? = nil,
        error: String? = nil,
        working: Bool = false
    ) {
        self.review = review
        self.close = close
        self.chooseDirectory = chooseDirectory
        self.prepare = prepare
        self.apply = apply
        self.plan = plan
        self.error = error
        self.working = working
    }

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
                reviewRow("External action", "Create or update one Markdown file")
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

            VStack(alignment: .leading, spacing: 7) {
                Text("Local Markdown destination").font(.caption.weight(.semibold))
                HStack {
                    Text((plan?.directory ?? directory).isEmpty
                         ? "Choose a folder…" : (plan?.directory ?? directory))
                        .font(.caption.monospaced())
                        .lineLimit(1).truncationMode(.middle)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Button("Choose…") {
                        chooseDirectory("Choose the folder that will hold reviewed Markdown comments.") {
                            directory = $0
                        }
                    }
                    .disabled(plan != nil)
                }
                if let plan {
                    reviewRow("Binding", plan.bindingID)
                    Text("Exact preview approved · apply requires \(plan.approvalDigest)")
                        .font(.caption2.monospaced()).foregroundStyle(.tertiary)
                        .lineLimit(2).truncationMode(.middle)
                } else {
                    Text(review.plan.persistLocal
                         ? "Save the local comment first, then prepare an exact provider-neutral preview."
                         : "The draft stays in Commandem until the exact external write succeeds.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                if let error {
                    Label(error, systemImage: "exclamationmark.triangle.fill")
                        .font(.caption).foregroundStyle(.red)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .padding(10)
            .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.sm))

            Spacer()
            VStack(alignment: .leading, spacing: 6) {
                Text("No credentials or comment content enter metrics. A failed write retains the local comment or external draft for retry.")
                    .font(.caption2).foregroundStyle(.tertiary)
                    .fixedSize(horizontal: false, vertical: true)
                HStack {
                    Spacer()
                    if working { ProgressView().controlSize(.small) }
                    if plan == nil {
                        Button(review.plan.persistLocal ? "Save locally & preview" : "Preview write") {
                            Task { await prepare(directory) }
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(working || directory.isEmpty)
                    } else {
                        Button(error == nil ? "Write reviewed comment" : "Retry reviewed write") {
                            Task { await apply() }
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(working)
                    }
                }
            }
        }
        .padding(18)
        .frame(width: 600, height: 620)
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

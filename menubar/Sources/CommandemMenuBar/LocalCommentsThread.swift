import AppKit
import Foundation
import SwiftUI

/// A stable, provider-neutral coding-object target for the local collaboration
/// store. Titles are presentation only; every CLI mutation uses the durable id.
struct LocalCommentTarget: Identifiable, Hashable {
    enum Kind: String, Codable { case project, campaign, mission }

    let kind: Kind
    let project: String
    let objectID: String
    let title: String

    var id: String { "\(kind.rawValue):\(project):\(objectID)" }
    var countKey: String { "\(kind.rawValue):\(objectID)" }
    var contextLabel: String {
        switch kind {
        case .project: return project
        case .campaign: return "\(project) / Campaign / \(title)"
        case .mission: return "\(project) / Mission / \(title)"
        }
    }

    var targetArguments: [String] {
        switch kind {
        case .project: return []
        case .campaign: return ["--campaign-id", objectID]
        case .mission: return ["--mission-id", objectID]
        }
    }
}

extension LocalCommentTarget {
    static func project(_ project: String) -> LocalCommentTarget {
        LocalCommentTarget(kind: .project, project: project, objectID: project, title: project)
    }

    static func mission(_ card: CommandemRoadmapBoard.Mission) -> LocalCommentTarget? {
        guard let id = card.missionID, !id.isEmpty else { return nil }
        return LocalCommentTarget(kind: .mission, project: card.project,
                                  objectID: id, title: card.title)
    }

    static func campaign(_ card: CommandemRoadmapBoard.Campaign) -> LocalCommentTarget? {
        guard let id = card.campaignID, !id.isEmpty else { return nil }
        return LocalCommentTarget(kind: .campaign, project: card.project,
                                  objectID: id, title: card.title)
    }

    static func searchHit(_ hit: CommandemRoadmapBoard.SearchHit) -> LocalCommentTarget? {
        switch hit.kind {
        case .mission:
            guard let id = hit.missionID, !id.isEmpty else { return nil }
            return LocalCommentTarget(kind: .mission, project: hit.project,
                                      objectID: id, title: hit.title)
        case .campaign:
            guard let id = hit.campaignID, !id.isEmpty else { return nil }
            return LocalCommentTarget(kind: .campaign, project: hit.project,
                                      objectID: id, title: hit.title)
        }
    }
}

struct LocalCommentAuthor: Codable, Equatable {
    let kind: String
    let id: String
    let displayName: String?

    enum CodingKeys: String, CodingKey {
        case kind, id
        case displayName = "display_name"
    }
}

struct LocalCommentEntry: Codable, Identifiable, Equatable {
    var id: String
    var threadID: String
    var parentID: String?
    var revision: String
    var body: String
    var author: LocalCommentAuthor
    var createdAt: String
    var editedAt: String?
    var tombstone: Bool?

    enum CodingKeys: String, CodingKey {
        case id, revision, body, author, tombstone
        case threadID = "thread_id"
        case parentID = "parent_id"
        case createdAt = "created_at"
        case editedAt = "edited_at"
    }
}

struct LocalCommentRevision: Codable, Identifiable, Equatable {
    let id: String
    let commentID: String
    let parentRevision: String?
    let body: String
    let author: LocalCommentAuthor
    let createdAt: String
    let tombstone: Bool?

    enum CodingKeys: String, CodingKey {
        case id, body, author, tombstone
        case commentID = "comment_id"
        case parentRevision = "parent_revision"
        case createdAt = "created_at"
    }
}

struct LocalCommentThreadView: Codable, Equatable {
    var exists: Bool
    var comments: [LocalCommentEntry]
    var revisions: [LocalCommentRevision]?
}

private struct LocalCommentThreadEnvelope: Codable {
    let localComments: LocalCommentThreadView
    let commentDestination: CommentDestinationResolution?
    let commentDestinations: [CommentDestinationPlan]?
    enum CodingKeys: String, CodingKey {
        case localComments = "local_comments"
        case commentDestination = "comment_destination"
        case commentDestinations = "comment_destinations"
    }
}

struct LocalCommentCountIndex: Equatable {
    struct Count: Decodable, Equatable {
        struct Target: Decodable, Equatable {
            let kind: String
            let projectID: String
            let objectID: String
            enum CodingKeys: String, CodingKey {
                case kind
                case projectID = "project_id"
                case objectID = "object_id"
            }
        }
        let target: Target
        let count: Int
    }

    private struct Envelope: Decodable {
        let counts: [Count]
        enum CodingKeys: String, CodingKey { case counts = "local_comment_counts" }
    }

    var counts: [String: Int] = [:]

    init(counts: [String: Int] = [:]) { self.counts = counts }

    init(data: Data) throws {
        let envelope = try JSONDecoder().decode(Envelope.self, from: data)
        counts = Dictionary(envelope.counts.map {
            ("\($0.target.kind):\($0.target.objectID)", $0.count)
        }, uniquingKeysWith: { first, _ in first })
    }

    subscript(target: LocalCommentTarget) -> Int { counts[target.countKey] ?? 0 }

    static func load(commandemPath: String?, project: String) async -> LocalCommentCountIndex? {
        let result = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["comment", "thread", project, "--counts", "--json"])
        guard result.ok, let data = result.output.data(using: .utf8) else { return nil }
        return try? LocalCommentCountIndex(data: data)
    }
}

typealias LocalCommentRunner = @Sendable ([String]) async -> CommandemExec.Result
typealias LocalCommentSyncRunner = @Sendable ([String], String?) async -> CommandemExec.Result

/// One local thread's observable state. Every mutation projects immediately,
/// then replaces that projection with the CLI's canonical response or restores
/// the exact previous snapshot on failure. The Go NativeStore remains the only
/// persistence path.
@MainActor
final class LocalCommentThreadModel: ObservableObject {
    @Published private(set) var comments: [LocalCommentEntry] = []
    @Published private(set) var loading = true
    @Published private(set) var refreshing = false
    @Published private(set) var hasLoaded = false
    @Published private(set) var working = false
    @Published var error: String?
    @Published var draft: String {
        didSet {
            // Editing temporarily reuses the composer without replacing an
            // unsent new-comment draft. Only the new-comment state is durable.
            if editingID == nil { defaults.set(draft, forKey: draftKey) }
        }
    }
    @Published var editingID: String?
    @Published private(set) var destinationMode: CommentDestinationMode
    @Published private(set) var destinationResolution: CommentDestinationResolution
    @Published private(set) var pendingDestinationReview: CommentDestinationReview?
    @Published private(set) var pendingMarkdownPlan: LocalMarkdownDesktopPlan?
    @Published private(set) var externalWriteError: String?
    @Published private(set) var destinationStatus: String?

    let target: LocalCommentTarget
    private let runner: LocalCommentRunner
    private let syncRunner: LocalCommentSyncRunner
    private let defaults: UserDefaults
    private let draftKey: String
    private let onCountChange: (Int) -> Void
    private let loadEnabled: Bool
    private var newCommentDraft: String?
    private var destinationPlans: [CommentDestinationMode: CommentDestinationPlan]
    private var destinationWasSelected = false
    private var pendingMirrorSource: LocalCommentEntry?
    private var pendingBindingID: String?
    private var pendingReviewDraft: String?

    init(target: LocalCommentTarget, commandemPath: String?,
         defaults: UserDefaults = .standard,
         runner: LocalCommentRunner? = nil,
         syncRunner: LocalCommentSyncRunner? = nil,
         preview: LocalCommentThreadView? = nil,
         previewError: String? = nil,
         destinationPreview: CommentDestinationResolution? = nil,
         plansPreview: [CommentDestinationPlan] = [],
         onCountChange: @escaping (Int) -> Void = { _ in }) {
        self.target = target
        self.defaults = defaults
        draftKey = "commandem.local-comment-draft.\(target.id)"
        draft = defaults.string(forKey: draftKey) ?? ""
        self.runner = runner ?? { args in
            await CommandemExec.capture(commandemPath: commandemPath, args)
        }
        self.syncRunner = syncRunner ?? { args, stdin in
            await CommandemExec.capture(commandemPath: commandemPath, args, stdin: stdin)
        }
        self.onCountChange = onCountChange
        let initialDestination = destinationPreview ?? .local(project: target.project)
        destinationMode = initialDestination.mode
        destinationResolution = initialDestination
        destinationPlans = Dictionary(plansPreview.map { ($0.mode, $0) }, uniquingKeysWith: { first, _ in first })
        loadEnabled = preview == nil && previewError == nil
        if let preview {
            comments = preview.comments
            loading = false
            hasLoaded = true
        }
        if let previewError { error = previewError; loading = false }
    }

    var visibleCount: Int { comments.filter { $0.tombstone != true }.count }
    var canRefresh: Bool { loadEnabled && !working && !refreshing }
    var unavailable: Bool { !loading && !hasLoaded && error != nil }
    var editingComment: LocalCommentEntry? { comments.first { $0.id == editingID } }
    var selectedDestinationPlan: CommentDestinationPlan {
        destinationPlans[destinationMode] ?? .safeFallback(for: destinationMode)
    }

    func selectDestination(_ mode: CommentDestinationMode) {
        if destinationMode != mode { dismissDestinationReview() }
        destinationMode = mode
        destinationWasSelected = true
        destinationStatus = nil
    }

    func dismissDestinationReview() {
        pendingDestinationReview = nil
        pendingMarkdownPlan = nil
        pendingBindingID = nil
        pendingReviewDraft = nil
        externalWriteError = nil
    }

    /// Save a local-primary comment before previewing its optional mirror.
    /// Failed preview/apply cannot erase that canonical entry or its draft;
    /// retry reuses the same source revision and binding identity.
    func prepareLocalMarkdown(directory rawDirectory: String) async {
        guard !working, !refreshing, let review = pendingDestinationReview else { return }
        pendingMarkdownPlan = nil
        guard review.supportsLocalMarkdown, destinationMode == review.plan.mode else {
            externalWriteError = review.localMarkdownRefusal
            return
        }
        let expanded = NSString(
            string: rawDirectory.trimmingCharacters(in: .whitespacesAndNewlines))
            .expandingTildeInPath
        guard expanded.hasPrefix("/") else {
            externalWriteError = "Choose an absolute Local Markdown folder."
            return
        }
        let directory = NSString(string: expanded).standardizingPath
        working = true
        externalWriteError = nil
        defer { working = false }

        let source: LocalCommentEntry
        if let existing = pendingMirrorSource, existing.body.utf8.elementsEqual(review.body.utf8) {
            guard comments.contains(where: {
                $0.id.utf8.elementsEqual(existing.id.utf8)
                    && $0.revision.utf8.elementsEqual(existing.revision.utf8)
                    && $0.body.utf8.elementsEqual(existing.body.utf8) && $0.tombstone != true
            }) else {
                externalWriteError = "The saved local comment changed or was removed. Review its current revision before writing."
                return
            }
            source = existing
        } else {
            let knownIDs = Set(comments.map { Data($0.id.utf8) })
            let result = await runner(arguments() + ["--add", review.body])
            guard apply(result),
                  let saved = comments.last(where: {
                      !knownIDs.contains(Data($0.id.utf8))
                          && $0.body.utf8.elementsEqual(review.body.utf8) && $0.tombstone != true
                  }) else {
                if error == nil { error = "The local comment was not returned after saving." }
                return
            }
            // Reconcile a completed local save even if its sheet was closed.
            // A later review can reuse that revision without saving it twice.
            pendingMirrorSource = saved
            guard pendingDestinationReview?.id == review.id else { return }
            source = saved
            destinationStatus = "Saved locally · mirror pending"
        }

        let bindingID = pendingBindingID ?? "local-markdown-\(UUID().uuidString.lowercased())"
        pendingBindingID = bindingID
        do {
            let payload = try LocalMarkdownDesktopRequest.payload(
                target: target, body: source.body, sourceID: source.id,
                revision: source.revision, directory: directory, bindingID: bindingID)
            let result = await syncRunner(
                ["sync", "collaboration", "--preview-local-markdown", "-", "--json"], payload)
            guard pendingDestinationReview?.id == review.id else { return }
            guard result.ok else {
                externalWriteError = result.combined.isEmpty
                    ? "Local Markdown preview failed. The draft remains available to retry."
                    : result.combined
                return
            }
            let plan = try LocalMarkdownDesktopPlan(response: result.output, expectedRequest: payload)
            guard plan.allowed else {
                externalWriteError = plan.denials.isEmpty
                    ? "The outbound privacy review blocked this write."
                    : plan.denials.joined(separator: " · ")
                return
            }
            pendingMarkdownPlan = plan
        } catch {
            guard pendingDestinationReview?.id == review.id else { return }
            externalWriteError = error.localizedDescription
        }
    }

    /// Apply only the exact plan/digest returned by preview. Delivery failure
    /// leaves the same retryable plan, draft, and any local canonical comment.
    func applyLocalMarkdown() async {
        guard !working, !refreshing, let review = pendingDestinationReview,
              review.supportsLocalMarkdown, let plan = pendingMarkdownPlan,
              plan.allowed, destinationMode == review.plan.mode else { return }
        guard let source = pendingMirrorSource, comments.contains(where: {
            $0.id.utf8.elementsEqual(source.id.utf8)
                && $0.revision.utf8.elementsEqual(source.revision.utf8)
                && $0.body.utf8.elementsEqual(source.body.utf8) && $0.tombstone != true
        }) else {
            pendingMarkdownPlan = nil
            externalWriteError = "The saved local comment changed or was removed. Review its current revision before writing."
            return
        }
        working = true
        externalWriteError = nil
        let capturedDraft = pendingReviewDraft
        defer { working = false }
        let result = await syncRunner([
            "sync", "collaboration", "--apply-local-markdown", "-",
            "--approve-digest", plan.approvalDigest, "--json",
        ], plan.rawPlan)
        guard pendingDestinationReview?.id == review.id else { return }
        guard result.ok else {
            externalWriteError = result.combined.isEmpty
                ? "Local Markdown delivery failed. Retry uses the same reviewed plan."
                : result.combined
            return
        }
        do {
            _ = try ReviewedCollaborationDelivery.confirmed(
                response: result.output, resultKey: "local_markdown_write",
                bindingID: plan.bindingID, previewDigest: plan.previewDigest,
                reviewDigest: plan.approvalDigest)
        } catch {
            externalWriteError = error.localizedDescription
            return
        }
        destinationStatus = "Written to Local Markdown"
        if let capturedDraft, editingID == nil, draft.utf8.elementsEqual(capturedDraft.utf8) {
            draft = ""
        }
        pendingDestinationReview = nil
        pendingMarkdownPlan = nil
        pendingMirrorSource = nil
        pendingBindingID = nil
        pendingReviewDraft = nil
        externalWriteError = nil
    }

    func saveDestinationDefault(projectScoped: Bool) async {
        guard !working, !refreshing else { return }
        working = true
        destinationStatus = nil
        var args = ["comment", "destination"]
        if projectScoped { args.append(target.project) }
        args += ["--destination-set", destinationMode.rawValue, "--json"]
        let result = await runner(args)
        if applyDestination(result) {
            destinationStatus = projectScoped
                ? "Project default saved"
                : "Global default saved"
        }
        working = false
    }

    func clearProjectDestinationDefault() async {
        guard !working, !refreshing else { return }
        working = true
        destinationStatus = nil
        let result = await runner([
            "comment", "destination", target.project, "--destination-clear", "--json",
        ])
        if applyDestination(result) { destinationStatus = "Using the global default" }
        working = false
    }

    func load() async {
        guard canRefresh else { return }
        refreshing = true
        loading = !hasLoaded
        defer { loading = false; refreshing = false }
        let result = await runner(arguments())
        guard apply(result) else {
            error = "Could not refresh comments. Your draft and previously loaded comments are kept."
            return
        }
    }

    func beginEdit(_ id: String) {
        guard !working, !refreshing else { return }
        guard let comment = comments.first(where: { $0.id == id && $0.tombstone != true }) else { return }
        if editingID == nil { newCommentDraft = draft }
        editingID = id
        draft = comment.body
        error = nil
    }

    func cancelEdit() {
        editingID = nil
        draft = newCommentDraft ?? ""
        newCommentDraft = nil
        error = nil
    }

    func submit() async {
        let body = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !body.isEmpty, !working, !refreshing else { return }
        if editingID == nil, selectedDestinationPlan.requiresOutboundReview {
            dismissDestinationReview()
            if let cached = pendingMirrorSource,
               let current = comments.first(where: {
                   $0.id.utf8.elementsEqual(cached.id.utf8)
                       && $0.body.utf8.elementsEqual(body.utf8) && $0.tombstone != true
               }) {
                // A fresh review may recapture a newer canonical revision.
                // Never alter the source behind an already-prepared approval.
                pendingMirrorSource = current
            }
            pendingDestinationReview = CommentDestinationReview(
                target: target, body: body, plan: selectedDestinationPlan)
            pendingReviewDraft = draft
            if let review = pendingDestinationReview, !review.supportsLocalMarkdown {
                externalWriteError = review.localMarkdownRefusal
            }
            return
        }
        let before = comments
        let previousDraft = draft
        let editing = editingID
        working = true
        error = nil

        if let editing, let index = comments.firstIndex(where: { $0.id == editing }) {
            comments[index].body = body
            comments[index].editedAt = ISO8601DateFormatter().string(from: Date())
        } else {
            comments.append(LocalCommentEntry(
                id: "optimistic-\(UUID().uuidString)", threadID: "pending", parentID: nil,
                revision: "pending", body: body,
                author: LocalCommentAuthor(kind: "human", id: "local-owner", displayName: nil),
                createdAt: ISO8601DateFormatter().string(from: Date()), editedAt: nil,
                tombstone: false))
        }
        draft = ""
        onCountChange(visibleCount)

        var args = arguments()
        if let editing { args += ["--edit", editing, "--body", body] }
        else { args += ["--add", body] }
        let result = await runner(args)
        if apply(result) {
            if editing != nil {
                editingID = nil
                draft = newCommentDraft ?? ""
                newCommentDraft = nil
            } else {
                editingID = nil
            }
        } else {
            comments = before
            draft = previousDraft
            editingID = editing
            onCountChange(visibleCount)
        }
        working = false
    }

    func delete(_ id: String) async {
        guard !working, !refreshing, let index = comments.firstIndex(where: { $0.id == id }) else { return }
        let before = comments
        working = true
        error = nil
        comments[index].body = ""
        comments[index].tombstone = true
        onCountChange(visibleCount)
        let result = await runner(arguments() + ["--delete", id])
        if !apply(result) {
            comments = before
            onCountChange(visibleCount)
        } else if editingID == id {
            editingID = nil
            draft = newCommentDraft ?? ""
            newCommentDraft = nil
        }
        working = false
    }

    private func arguments() -> [String] {
        ["comment", "thread", target.project] + target.targetArguments + ["--json"]
    }

    @discardableResult
    private func apply(_ result: CommandemExec.Result) -> Bool {
        guard result.ok, let data = result.output.data(using: .utf8),
              let envelope = try? JSONDecoder().decode(LocalCommentThreadEnvelope.self, from: data)
        else {
            let detail = result.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            error = detail.isEmpty ? "Comments could not be updated." : detail
            return false
        }
        comments = envelope.localComments.comments
        hasLoaded = true
        if let plans = envelope.commentDestinations {
            destinationPlans = Dictionary(plans.map { ($0.mode, $0) }, uniquingKeysWith: { first, _ in first })
        }
        if let resolution = envelope.commentDestination {
            destinationResolution = resolution
            if !destinationWasSelected { destinationMode = resolution.mode }
        }
        if let review = pendingDestinationReview, selectedDestinationPlan != review.plan {
            dismissDestinationReview()
        }
        error = nil
        onCountChange(visibleCount)
        return true
    }

    @discardableResult
    private func applyDestination(_ result: CommandemExec.Result) -> Bool {
        guard result.ok, let data = result.output.data(using: .utf8),
              let envelope = try? JSONDecoder().decode(CommentDestinationEnvelope.self, from: data)
        else {
            let detail = result.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            error = detail.isEmpty ? "Comment destination default could not be updated." : detail
            return false
        }
        destinationResolution = envelope.commentDestination
        destinationMode = envelope.commentDestination.mode
        destinationWasSelected = false
        if let plans = envelope.commentDestinations {
            destinationPlans = Dictionary(plans.map { ($0.mode, $0) }, uniquingKeysWith: { first, _ in first })
        }
        if let review = pendingDestinationReview, selectedDestinationPlan != review.plan {
            dismissDestinationReview()
        }
        error = nil
        return true
    }
}

enum LocalCommentThreadDocument {
    static func render(_ comments: [LocalCommentEntry]) -> NSAttributedString {
        let output = NSMutableAttributedString()
        let body = NSFont.systemFont(ofSize: 13)
        let meta = NSFont.systemFont(ofSize: 10)
        let parents = Dictionary(comments.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        for (offset, comment) in comments.enumerated() {
            if offset > 0 { output.append(NSAttributedString(string: "\n")) }
            let start = output.length
            let author = authorLabel(comment.author)
            let time = singleLine(comment.createdAt, limit: 40)
            output.append(NSAttributedString(string: "\(author) · \(time.isEmpty ? "Time unavailable" : time)\n", attributes: [
                .font: meta, .foregroundColor: NSColor.secondaryLabelColor,
            ]))
            if let parentID = comment.parentID {
                let parent = parents[parentID]
                let context: String
                if let parent {
                    context = parent.tombstone == true
                        ? "Reply to a deleted comment" : "Reply to \(authorLabel(parent.author))"
                } else { context = "Reply to an earlier comment (not loaded)" }
                output.append(NSAttributedString(string: context + "\n", attributes: [
                    .font: meta, .foregroundColor: NSColor.secondaryLabelColor,
                ]))
            }
            if comment.tombstone == true {
                output.append(NSAttributedString(string: "Deleted comment\n", attributes: [
                    .font: NSFont.systemFont(ofSize: 12, weight: .medium),
                    .foregroundColor: NSColor.tertiaryLabelColor,
                ]))
            } else {
                output.append(NSAttributedString(string: comment.body + "\n", attributes: [
                    .font: body, .foregroundColor: NSColor.labelColor,
                ]))
                output.append(action("Edit", host: "edit", id: comment.id, font: meta))
                output.append(NSAttributedString(string: "   ", attributes: [.font: meta]))
                output.append(action("Delete", host: "delete", id: comment.id, font: meta,
                                     color: .systemRed))
                if comment.parentID == nil, let url = savedDeliveryURL(commentID: comment.id) {
                    output.append(NSAttributedString(string: "   ", attributes: [.font: meta]))
                    output.append(NSAttributedString(string: "Review saved delivery", attributes: [
                        .font: meta, .foregroundColor: NSColor.controlAccentColor, .link: url,
                    ]))
                }
                if comment.editedAt != nil {
                    output.append(NSAttributedString(string: "   Edited", attributes: [
                        .font: meta, .foregroundColor: NSColor.tertiaryLabelColor,
                    ]))
                }
                output.append(NSAttributedString(string: "\n", attributes: [.font: meta]))
            }
            DocDecor.applyCard(output,
                               CardDecoration(fill: NSColor.adaptive(.textBackgroundColor, alpha: 0.48),
                                              stroke: NSColor.adaptive(.separatorColor, alpha: 0.5),
                                              edge: comment.tombstone == true
                                                ? NSColor.tertiaryLabelColor : NSColor.controlAccentColor),
                               range: NSRange(location: start, length: output.length - start))
            output.append(NSAttributedString(string: "\n", attributes: [.font: NSFont.systemFont(ofSize: 6)]))
        }
        return output
    }

    /// Encode one opaque ID component, not an interpolated URL or normalized ID.
    static func savedDeliveryURL(commentID: String) -> URL? {
        guard !commentID.isEmpty,
              let encoded = commentID.addingPercentEncoding(withAllowedCharacters:
                CharacterSet(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~"))
        else { return nil }
        var components = URLComponents()
        components.scheme = "commandem"
        components.host = "local-comment-saved-delivery"
        components.percentEncodedPath = "/" + encoded
        return components.url
    }

    /// Resolve only the displayed snapshot. A later native edit is refused by
    /// its expected-revision capture; it must not substitute a newer revision.
    static func savedDeliverySelection(url: URL, target: LocalCommentTarget,
                                       displayedComments: [LocalCommentEntry]) -> SavedCommentDeliverySelection? {
        guard let components = URLComponents(url: url, resolvingAgainstBaseURL: false),
              components.scheme == "commandem", components.host == "local-comment-saved-delivery",
              components.user == nil, components.password == nil, components.port == nil,
              components.query == nil, components.fragment == nil,
              components.percentEncodedPath.hasPrefix("/") else { return nil }
        let encodedID = String(components.percentEncodedPath.dropFirst())
        guard !encodedID.isEmpty, !encodedID.contains("/"),
              let id = encodedID.removingPercentEncoding,
              let canonical = savedDeliveryURL(commentID: id),
              canonical.absoluteString.utf8.elementsEqual(url.absoluteString.utf8) else { return nil }
        let matches = displayedComments.filter { $0.id.utf8.elementsEqual(id.utf8) }
        guard matches.count == 1, let comment = matches.first,
              comment.parentID == nil, comment.tombstone != true,
              !comment.revision.isEmpty else { return nil }
        return SavedCommentDeliverySelection(target: target, commentID: comment.id, revision: comment.revision)
    }

    /// Preserve supplied provenance; opaque ids are not invented friendly names.
    static func authorLabel(_ author: LocalCommentAuthor) -> String {
        let kind: String
        switch author.kind {
        case "human": kind = "Human"
        case "agent": kind = "Agent"
        case "provider_user": kind = "Provider user"
        default: kind = "Unknown author"
        }
        let name = singleLine(author.displayName ?? "", limit: 80)
        return name.isEmpty ? kind : "\(name) (\(kind))"
    }

    private static func singleLine(_ value: String, limit: Int) -> String {
        // Bound before normalization: provenance is display data, not a reason
        // to split/copy an arbitrary-length provider string on every render.
        // Scalar bounds also cap a single grapheme containing thousands of
        // combining marks; a Character-count prefix would not bound its bytes.
        let prefix = value.unicodeScalars.prefix(limit + 1)
        let shortened = prefix.count > limit
        let bounded = String(String.UnicodeScalarView(prefix.prefix(limit)))
        let text = bounded.split(whereSeparator: { $0.isWhitespace }).joined(separator: " ")
        return shortened ? text + "…" : text
    }

    private static func action(_ label: String, host: String, id: String, font: NSFont,
                               color: NSColor = .controlAccentColor) -> NSAttributedString {
        NSAttributedString(string: label, attributes: [
            .font: font, .foregroundColor: color,
            .link: URL(string: "commandem://local-comment-\(host)/\(id)")!,
        ])
    }
}

struct LocalCommentButton: View {
    let count: Int
    let targetLabel: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 4) {
                Image(systemName: ConversationLanguage.commentsIcon)
                if count > 0 { Text("\(count)").monospacedDigit() }
            }
        }
        .buttonStyle(.borderless)
        .help(count == 0
              ? "Open Comments for \(targetLabel)"
              : "Open \(count) comment\(count == 1 ? "" : "s") for \(targetLabel)")
        .accessibilityLabel("Comments for \(targetLabel), \(count)")
    }
}

#if DEBUG
/// Immutable fixture inputs; the existing StateObject model remains the owner.
/// Supplied explicitly by a private preview host, never installed globally.
struct LocalCommentThreadFixtureDependencies {
    let defaults: UserDefaults
    let runner: LocalCommentRunner
    let syncRunner: LocalCommentSyncRunner
}
#endif

struct LocalCommentThreadSheet: View {
    @Environment(\.dismiss) private var dismiss
    @StateObject private var model: LocalCommentThreadModel
    @State private var showingCollaborationAdapters = false
    @State private var savedDeliverySelection: SavedCommentDeliverySelection?
    private let collaborationCommandemPath: String
    private let savedDeliveryRunner: LocalCommentSyncRunner?

    init(target: LocalCommentTarget, commandemPath: String?,
         preview: LocalCommentThreadView? = nil,
         previewError: String? = nil,
         destinationPreview: CommentDestinationResolution? = nil,
         plansPreview: [CommentDestinationPlan] = [],
         savedDeliveryRunner: LocalCommentSyncRunner? = nil,
         onCountChange: @escaping (Int) -> Void = { _ in }) {
        collaborationCommandemPath = commandemPath ?? ""
        self.savedDeliveryRunner = savedDeliveryRunner
        _model = StateObject(wrappedValue: LocalCommentThreadModel(
            target: target, commandemPath: commandemPath, preview: preview, previewError: previewError,
            destinationPreview: destinationPreview, plansPreview: plansPreview,
            onCountChange: onCountChange))
    }

#if DEBUG
    /// Exercises the ordinary sheet body/task/model callbacks with owned stores
    /// and fake existing CLI transport. No alternate model or action policy.
    init(target: LocalCommentTarget, commandemPath: String?,
         fixture: LocalCommentThreadFixtureDependencies,
         onCountChange: @escaping (Int) -> Void = { _ in }) {
        collaborationCommandemPath = commandemPath ?? ""
        savedDeliveryRunner = fixture.syncRunner
        _model = StateObject(wrappedValue: LocalCommentThreadModel(
            target: target, commandemPath: commandemPath, defaults: fixture.defaults,
            runner: fixture.runner, syncRunner: fixture.syncRunner,
            onCountChange: onCountChange))
    }
#endif

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 3) {
                    Label(ConversationLanguage.comments,
                          systemImage: ConversationLanguage.commentsIcon)
                        .font(.headline)
                    Text(model.target.contextLabel).font(.caption).foregroundStyle(.secondary)
                    Text(destinationDisclosure)
                        .font(.caption2).foregroundStyle(.tertiary)
                }
                Spacer()
                if model.working || model.refreshing { ProgressView().controlSize(.small) }
                Button(model.unavailable ? "Retry refresh" : "Refresh", systemImage: "arrow.clockwise") {
                    Task { await model.load() }
                }
                .disabled(!model.canRefresh)
                .accessibilityLabel(model.unavailable ? "Retry reading comments" : "Refresh comments")
                .help("Read local comments again without posting or retrying a write")
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding(16)
            Divider()

            Group {
                if model.loading {
                    ProgressView("Loading comments…")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if model.unavailable {
                    ContentUnavailableCompat(
                        title: "Comments unavailable",
                        systemImage: "exclamationmark.bubble",
                        description: "The thread could not be read. Your draft is kept. Retry refresh reads local comments only.")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if model.comments.isEmpty {
                    ContentUnavailableCompat(
                        title: "No comments yet",
                        systemImage: ConversationLanguage.commentsIcon,
                        description: "Start a durable discussion attached to this \(model.target.kind.rawValue).")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    let displayedComments = model.comments
                    let displayedTarget = model.target
                    DecoratedDocView(text: LocalCommentThreadDocument.render(displayedComments)) { url in
                        guard url.scheme == "commandem" else { return false }
                        let id = url.pathComponents.filter { $0 != "/" }.first ?? ""
                        switch url.host {
                        case "local-comment-edit": model.beginEdit(id)
                        case "local-comment-delete": Task { await model.delete(id) }
                        case "local-comment-saved-delivery":
                            guard let selection = LocalCommentThreadDocument.savedDeliverySelection(
                                url: url, target: displayedTarget, displayedComments: displayedComments)
                            else { return true }
                            savedDeliverySelection = selection
                        default: return false
                        }
                        return true
                    }
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .padding(.horizontal, 12).padding(.top, 10)

            Divider()
            VStack(alignment: .leading, spacing: 7) {
                if let error = model.error {
                    Label(error, systemImage: "exclamationmark.triangle.fill")
                        .font(.caption).foregroundStyle(StatusPalette.bad)
                        .fixedSize(horizontal: false, vertical: true)
                }
                HStack {
                    Text(model.editingID == nil ? "New comment" : "Edit comment")
                        .font(.caption.weight(.semibold))
                    Spacer()
                    if model.editingID != nil {
                        Button("Cancel edit") { model.cancelEdit() }.buttonStyle(.borderless)
                    }
                }
                TextEditor(text: $model.draft)
                    .font(.callout)
                    .frame(minHeight: 62, maxHeight: 100)
                    .overlay(RoundedRectangle(cornerRadius: Radius.sm)
                        .strokeBorder(Color.secondary.opacity(0.25)))
                    .accessibilityLabel(model.editingID == nil ? "New comment" : "Edited comment")
                if model.editingID == nil {
                    HStack(spacing: 8) {
                        Picker("Destination", selection: Binding(
                            get: { model.destinationMode },
                            set: { model.selectDestination($0) })) {
                            ForEach(CommentDestinationMode.allCases) { mode in
                                Text(mode.title).tag(mode)
                            }
                        }
                        .pickerStyle(.menu)
                        .frame(maxWidth: 230)
                        Menu("Set default") {
                            Button("Use for \(model.target.project)") {
                                Task { await model.saveDestinationDefault(projectScoped: true) }
                            }
                            Button("Use globally") {
                                Task { await model.saveDestinationDefault(projectScoped: false) }
                            }
                            if model.destinationResolution.source == "project" {
                                Divider()
                                Button("Clear project default") {
                                    Task { await model.clearProjectDestinationDefault() }
                                }
                            }
                        }
                        .menuStyle(.borderlessButton)
                        Button("Adapters", systemImage: "externaldrive.connected.to.line.below") {
                            showingCollaborationAdapters = true
                        }
                        .buttonStyle(.borderless)
                        .disabled(collaborationCommandemPath.isEmpty)
                        .help("View available Notes and Comments adapters")
                        Spacer()
                        Text(model.destinationStatus ?? model.destinationResolution.sourceLabel)
                            .font(.caption2).foregroundStyle(.tertiary)
                    }
                    Text(model.destinationMode.detail)
                        .font(.caption2).foregroundStyle(.secondary)
                }
                HStack {
                    Text(model.selectedDestinationPlan.requiresOutboundReview
                         ? "Draft is preserved · review required before any tracker write"
                         : "Draft is preserved · ⌘↩ to save")
                        .font(.caption2).foregroundStyle(.tertiary)
                    Spacer()
                    Button(submitLabel) {
                        Task { await model.submit() }
                    }
                    .keyboardShortcut(.return, modifiers: [.command])
                    .disabled(model.working || model.refreshing || model.draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    .buttonStyle(.borderedProminent)
                }
            }
            .padding(14)
        }
        .frame(width: 620, height: 590)
        .task { await model.load() }
        .sheet(item: Binding(
            get: { model.pendingDestinationReview },
            set: { if $0 == nil { model.dismissDestinationReview() } })) { review in
            CommentDestinationReviewSheet(
                review: review,
                close: { model.dismissDestinationReview() },
                chooseDirectory: { message, completion in
                    chooseDirectory(message: message, completion: completion)
                },
                prepare: { directory in
                    await model.prepareLocalMarkdown(directory: directory)
                },
                apply: { await model.applyLocalMarkdown() },
                plan: model.pendingMarkdownPlan,
                error: model.externalWriteError,
                working: model.working)
        }
        .sheet(isPresented: $showingCollaborationAdapters) {
            CollaborationAdaptersPanel(commandemPath: collaborationCommandemPath)
        }
        .sheet(item: $savedDeliverySelection) { selection in
            SavedCommentDeliverySheet(selection: selection, commandemPath: collaborationCommandemPath,
                runner: savedDeliveryRunner, close: { savedDeliverySelection = nil })
        }
    }

    private var submitLabel: String {
        if model.editingID != nil { return "Save edit" }
        return model.selectedDestinationPlan.requiresOutboundReview ? "Review comment" : "Add comment"
    }

    private var destinationDisclosure: String {
        if model.selectedDestinationPlan.requiresOutboundReview {
            return "\(model.destinationMode.title) · explicit review required · no Mission promotion"
        }
        return "Stored locally · does not start agent chat · does not write to a tracker"
    }
}

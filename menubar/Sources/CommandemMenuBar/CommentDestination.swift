import AppKit
import CoreFoundation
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

    var supportsLocalMarkdown: Bool {
        plan.mode == .localAndTracker && plan.persistLocal
            && plan.syncPosture == "bound" && plan.authority == "local_primary"
            && plan.requiresBinding && plan.requiresOutboundReview && !plan.createsRemoteObject
    }

    var localMarkdownRefusal: String? {
        guard !supportsLocalMarkdown else { return nil }
        if plan.mode == .trackerOnly {
            return "Linked tracker only requires external-primary delivery. This Local Markdown flow supports Local + linked tracker. Your draft remains unsaved."
        }
        return "This destination intent does not support the reviewed Local Markdown flow. Your draft is preserved."
    }
}

/// Actual returned operation evidence, kept separate from requested intent.
/// No default authority or audience is inferred for an unprepared review.
struct LocalMarkdownDesktopEvidence: Equatable {
    let provider: String
    let account: String
    let profile: String
    let sourceID: String
    let sourceRevision: String
    let targetKind: String
    let projectID: String
    let objectID: String
    let operation: String
    let direction: String
    let authority: String
    let visibility: String
    let privacyMode: String
    let decision: String
    let decisionReason: String
    let classification: String
    let observedPosture: String
    let requiredPosture: String
    let findingCount: Int
    let restrictedContext: Bool
    let acknowledged: Bool
    let privateSyncEnabled: Bool
    let providerRetention: String
    let localPayloadRetention: String
    let auditReceiptRetention: String
    let mappingVersion: String
    let capabilityEvidence: String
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
    let evidence: LocalMarkdownDesktopEvidence

    init(rawPlan: String, approvalDigest: String, previewDigest: String, allowed: Bool = true,
         denials: [String] = [], bindingID: String, directory: String,
         evidence: LocalMarkdownDesktopEvidence) {
        self.rawPlan = rawPlan
        self.approvalDigest = approvalDigest
        self.previewDigest = previewDigest
        self.allowed = allowed
        self.denials = denials
        self.bindingID = bindingID
        self.directory = directory
        self.evidence = evidence
    }

    init(response: String, expectedRequest: String) throws {
        let wire = LocalMarkdownDesktopWire.self
        let root = try wire.object(response, maxBytes: 1024 * 1024)
        let captured = try wire.object(expectedRequest, maxBytes: 256 * 1024)
        let plan = try wire.object(root, "local_markdown_plan")
        let request = try wire.object(plan, "request")
        let preview = try wire.object(plan, "preview")
        let review = try wire.object(plan, "review")
        guard try wire.integer(root, "schema_version") == 1,
              try wire.text(root, "action") == "preview",
              try wire.integer(plan, "schema_version") == 1,
              try wire.integer(captured, "schema_version") == 1,
              try wire.integer(preview, "schema_version") == 1,
              try wire.integer(review, "schema_version") == 1
        else { throw LocalMarkdownDesktopError.invalidPreview }

        let bindingID = try wire.text(captured, "binding_id")
        let account = try wire.text(captured, "account")
        let profile = try wire.text(captured, "profile")
        let chosen = try wire.text(captured, "directory")
        let directory = NSString(string: chosen.trimmingCharacters(in: .whitespacesAndNewlines)).standardizingPath
        let source = try wire.object(captured, "source")
        let target = try wire.object(source, "target")
        let body = try wire.text(source, "body", maxBytes: 128 * 1024)
        let sourceID = try wire.text(source, "id")
        let revision = try wire.text(source, "revision")
        let targetKind = try wire.text(target, "kind")
        let project = try wire.text(target, "project_id")
        let objectID = try wire.text(target, "object_id")
        let acknowledged = try wire.boolean(captured, "acknowledged")
        let privateSync = try wire.boolean(captured, "private_sync_enabled", fallback: false)
        let privacyMode = try wire.optionalText(captured, "privacy_mode").flatMap { $0.isEmpty ? nil : $0 } ?? "standard"
        guard NSString(string: directory).isAbsolutePath,
              (try wire.optionalText(captured, "obsidian_vault") ?? "").isEmpty,
              ["standard", "strict", "incognito"].contains(privacyMode),
              ["project", "campaign", "mission"].contains(targetKind),
              try wire.text(source, "kind") == "comment",
              try wire.text(source, "visibility") == "project",
              try wire.text(captured, "operation") == "create",
              wire.equal(try wire.object(source, "provenance"), ["origin": "local"]),
              Set(source.keys) == Set(["kind", "id", "target", "revision", "body", "visibility", "provenance"]),
              Set(target.keys) == Set(["kind", "project_id", "object_id"])
        else { throw LocalMarkdownDesktopError.invalidPreview }

        // Go cleans the absolute folder and fills the empty privacy default.
        // Compare every captured field, including omitted false privacy flags.
        var normalized = captured
        normalized["directory"] = directory
        normalized["privacy_mode"] = privacyMode
        normalized.removeValue(forKey: "obsidian_vault")
        if !privateSync { normalized.removeValue(forKey: "private_sync_enabled") }
        guard wire.equal(normalized, request) else { throw LocalMarkdownDesktopError.invalidPreview }

        let connection: [String: Any] = ["provider": "local_markdown", "account": account, "profile": profile]
        let writes: [[String: Any]] = [
            ["local_field": "body", "remote_field": "body", "value": body],
            ["local_field": "visibility", "remote_field": "visibility", "value": "project"],
        ]
        let egress: [String: Any] = [
            "provider": "local_markdown", "account": account, "profile": profile,
            "project_id": project, "artifact_kind": "comment", "visibility": "project",
            "has_attachments": false, "has_mentions": false,
        ]
        let audience: [String: Any] = [
            "provider": "local_markdown", "account": account, "profile": profile,
            "remote_container": directory, "visibility": "project",
        ]
        let retention: [String: Any] = [
            "provider": "local_filesystem", "local_payload": "mode_0600_until_explicit_deletion",
            "audit_receipt": "content_free_durable",
        ]
        let previewDigest = try wire.digest(preview, "digest")
        let approvalDigest = try wire.digest(review, "digest")
        guard try wire.same(wire.text(preview, "binding_id"), bindingID),
              try wire.text(preview, "source_kind") == "comment",
              try wire.same(wire.text(preview, "source_id"), sourceID),
              try wire.same(wire.text(preview, "source_revision"), revision),
              try wire.text(preview, "operation") == "create",
              try wire.text(preview, "remote_kind") == "markdown_comment",
              try wire.same(wire.text(preview, "remote_container"), directory),
              try wire.text(preview, "direction") == "both",
              try wire.text(preview, "authority") == "local_primary",
              try wire.text(preview, "mapping_version") == "local-markdown/v1",
              try !wire.boolean(preview, "blocked"),
              wire.equal(try wire.object(preview, "connection"), connection),
              wire.equal(try wire.object(preview, "target"), target),
              wire.equal(try wire.array(preview, "writes"), writes),
              wire.equal(try wire.array(preview, "coercions"), [] as [Any]),
              wire.equal(try wire.array(preview, "losses"), [] as [Any]),
              wire.equal(try wire.object(preview, "egress"), egress)
        else { throw LocalMarkdownDesktopError.invalidPreview }
        for key in ["binding_id", "source_kind", "source_id", "source_revision", "operation", "direction", "authority", "mapping_version"] {
            guard try wire.same(wire.text(review, key), wire.text(preview, key)) else {
                throw LocalMarkdownDesktopError.invalidPreview
            }
        }
        guard try wire.text(review, "sync_posture") == "bound",
              try wire.text(review, "privacy_mode") == privacyMode,
              try wire.text(review, "preview_digest") == previewDigest,
              try wire.text(review, "source_visibility") == "project",
              try wire.text(review, "capability_evidence") == "local-markdown/v1",
              try wire.boolean(review, "acknowledged") == acknowledged,
              try wire.boolean(review, "private_sync_enabled") == privateSync,
              wire.equal(try wire.object(review, "audience"), audience),
              wire.equal(try wire.object(review, "retention"), retention),
              wire.equal(try wire.object(review, "private_resources"), ["support": "supported"]),
              wire.equal(try wire.array(review, "writes"), writes)
        else { throw LocalMarkdownDesktopError.invalidPreview }

        let decision = try wire.object(review, "decision")
        let audit = try wire.object(review, "audit")
        let decisionName = try wire.text(decision, "decision")
        let decisionReason = try wire.text(decision, "reason")
        let findingCount = try wire.integer(decision, "finding_count")
        let restrictedContext = try wire.boolean(decision, "restricted_context")
        let allowed = try wire.boolean(review, "allowed")
        let denials = try wire.strings(review, "denials", maxCount: 16)
        guard ["allow", "require_ack", "block"].contains(decisionName),
              try wire.text(decision, "classification") == "internal",
              try wire.text(decision, "observed_posture") == "local",
              try wire.text(decision, "required_posture") == "unknown",
              findingCount >= 0, !restrictedContext,
              try wire.integer(audit, "schema_version") == 1,
              try wire.text(audit, "privacy_mode") == privacyMode,
              try wire.text(audit, "decision") == decisionName,
              try wire.text(audit, "classification") == wire.text(decision, "classification"),
              try wire.integer(audit, "finding_count") == findingCount,
              try wire.boolean(audit, "restricted_context") == restrictedContext,
              wire.equal(try wire.object(audit, "retention"), retention),
              (try? wire.digest(audit, "audience_digest")) != nil,
              (try? wire.digest(audit, "digest")) != nil,
              Set(denials).count == denials.count,
              allowed == denials.isEmpty,
              !allowed || (decisionName != "block" && privacyMode != "incognito"
                  && (decisionName != "require_ack" || acknowledged)),
              decisionName != "allow" || findingCount == 0,
              decisionName == "allow" || findingCount > 0
        else { throw LocalMarkdownDesktopError.invalidPreview }

        let raw = try JSONSerialization.data(withJSONObject: plan, options: [.sortedKeys])
        guard let rawPlan = String(data: raw, encoding: .utf8) else { throw LocalMarkdownDesktopError.invalidPreview }
        self.init(rawPlan: rawPlan, approvalDigest: approvalDigest, previewDigest: previewDigest,
                  allowed: allowed, denials: denials, bindingID: bindingID, directory: directory,
                  evidence: LocalMarkdownDesktopEvidence(
                    provider: "local_markdown", account: account, profile: profile,
                    sourceID: sourceID, sourceRevision: revision, targetKind: targetKind,
                    projectID: project, objectID: objectID, operation: "create",
                    direction: "both", authority: "local_primary", visibility: "project",
                    privacyMode: privacyMode, decision: decisionName, decisionReason: decisionReason,
                    classification: "internal", observedPosture: "local", requiredPosture: "unknown",
                    findingCount: findingCount, restrictedContext: restrictedContext,
                    acknowledged: acknowledged, privateSyncEnabled: privateSync,
                    providerRetention: "local_filesystem", localPayloadRetention: "mode_0600_until_explicit_deletion",
                    auditReceiptRetention: "content_free_durable", mappingVersion: "local-markdown/v1",
                    capabilityEvidence: "local-markdown/v1"))
    }
}

private enum LocalMarkdownDesktopWire {
    static func object(_ text: String, maxBytes: Int) throws -> [String: Any] {
        guard text.utf8.count <= maxBytes, let data = text.data(using: .utf8),
              let result = try JSONSerialization.jsonObject(with: data) as? [String: Any]
        else { throw LocalMarkdownDesktopError.invalidPreview }
        return result
    }
    static func object(_ value: [String: Any], _ key: String) throws -> [String: Any] {
        guard let result = value[key] as? [String: Any] else { throw LocalMarkdownDesktopError.invalidPreview }
        return result
    }
    static func array(_ value: [String: Any], _ key: String) throws -> [Any] {
        guard let result = value[key] as? [Any] else { throw LocalMarkdownDesktopError.invalidPreview }
        return result
    }
    static func text(_ value: [String: Any], _ key: String, maxBytes: Int = 4096) throws -> String {
        guard let result = value[key] as? String, !result.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              result.utf8.count <= maxBytes else { throw LocalMarkdownDesktopError.invalidPreview }
        return result
    }
    static func optionalText(_ value: [String: Any], _ key: String) throws -> String? {
        guard let item = value[key] else { return nil }
        guard let result = item as? String, result.utf8.count <= 4096 else { throw LocalMarkdownDesktopError.invalidPreview }
        return result
    }
    static func integer(_ value: [String: Any], _ key: String) throws -> Int {
        guard let result = value[key] as? NSNumber, CFGetTypeID(result) != CFBooleanGetTypeID(),
              result.doubleValue == Double(result.intValue) else { throw LocalMarkdownDesktopError.invalidPreview }
        return result.intValue
    }
    static func boolean(_ value: [String: Any], _ key: String, fallback: Bool? = nil) throws -> Bool {
        if value[key] == nil, let fallback { return fallback }
        guard let result = value[key] as? NSNumber, CFGetTypeID(result) == CFBooleanGetTypeID()
        else { throw LocalMarkdownDesktopError.invalidPreview }
        return result.boolValue
    }
    static func strings(_ value: [String: Any], _ key: String, maxCount: Int) throws -> [String] {
        guard let result = value[key] as? [String], result.count <= maxCount,
              result.allSatisfy({ !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && $0.utf8.count <= 4096 })
        else { throw LocalMarkdownDesktopError.invalidPreview }
        return result
    }
    static func digest(_ value: [String: Any], _ key: String) throws -> String {
        let result = try text(value, key, maxBytes: 71)
        let hex = result.dropFirst(7)
        guard result.hasPrefix("sha256:"), hex.utf8.count == 64,
              hex.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) })
        else { throw LocalMarkdownDesktopError.invalidPreview }
        return result
    }
    static func equal(_ lhs: Any, _ rhs: Any) -> Bool {
        guard let left = try? JSONSerialization.data(withJSONObject: lhs, options: [.sortedKeys]),
              let right = try? JSONSerialization.data(withJSONObject: rhs, options: [.sortedKeys])
        else { return false }
        return left == right
    }
    static func same(_ lhs: String, _ rhs: String) -> Bool {
        lhs.utf8.elementsEqual(rhs.utf8)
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

enum LocalMarkdownDesktopReviewPresentation {
    static let maxDocumentBytes = 48 * 1024
    static let maxFieldBytes = 16 * 1024

    struct Document {
        let text: NSAttributedString
        let complete: Bool
    }

    static func escaped(_ value: String) -> String {
        var out = ""
        for scalar in value.unicodeScalars {
            switch scalar.properties.generalCategory {
            case .control, .format, .lineSeparator, .paragraphSeparator:
                out += String(format: "\\u{%04X}", scalar.value)
            default: out.unicodeScalars.append(scalar)
            }
        }
        return out
    }

    static func document(
        review: CommentDestinationReview, plan: LocalMarkdownDesktopPlan?,
        directory: String = "", error: String? = nil
    ) -> Document {
        let out = NSMutableAttributedString()
        var complete = true
        // Reserve a visible disclosure if any field or the full document is cut.
        var remaining = maxDocumentBytes - 256
        func add(_ text: String, heading: Bool = false, warning: Bool = false) {
            let bounded = CollaborationCatalogBrowserContent.prefixUTF8(text, limit: max(0, remaining - 1))
            if bounded != text { complete = false }
            guard !bounded.isEmpty else { return }
            let line = bounded + "\n"
            remaining -= line.utf8.count
            out.append(NSAttributedString(string: line, attributes: [
                .font: NSFont.systemFont(ofSize: heading ? 12 : 11, weight: heading ? .semibold : .regular),
                .foregroundColor: warning ? NSColor.systemRed : (heading ? NSColor.labelColor : NSColor.secondaryLabelColor),
            ]))
        }
        func field(_ value: String) -> String {
            let safe = escaped(value)
            let bounded = CollaborationCatalogBrowserContent.prefixUTF8(safe, limit: maxFieldBytes)
            if bounded != safe { complete = false }
            return bounded
        }
        add("Requested intent", heading: true)
        add("Destination: \(review.plan.mode.title)")
        add("Target: \(field(review.target.contextLabel))")
        if let refusal = review.localMarkdownRefusal {
            add(refusal, warning: true)
            add("No local save, preview, binding, or Markdown write is available for this intent.")
        } else if let plan {
            let evidence = plan.evidence
            add("\nActual reviewed operation", heading: true)
            add(plan.allowed ? "Prepared for your review. Apply performs the action below." : "The returned privacy review blocks this action.", warning: !plan.allowed)
            add("Action: \(field(evidence.operation)) one Markdown comment file")
            add("Provider: \(field(evidence.provider))")
            add("Logical account: \(field(evidence.account))")
            add("Profile: \(field(evidence.profile))")
            add("Folder / container: \(field(plan.directory))")
            add("Binding: \(field(plan.bindingID))")
            add("Authority: \(field(evidence.authority)) (Commandem is primary)")
            add("Direction: \(field(evidence.direction)) (two-way)")
            add("Audience visibility label: \(field(evidence.visibility))")
            add("Local files use filesystem-owner permissions. This label does not establish collaborator ACLs.")
            add("Source: comment \(field(evidence.sourceID)) · revision \(field(evidence.sourceRevision))")
            add("Exact target: \(field(evidence.targetKind)) / \(field(evidence.projectID)) / \(field(evidence.objectID))")
            add("Mapping: \(field(evidence.mappingVersion)) · capability evidence: \(field(evidence.capabilityEvidence))")
            add("\nPrivacy and retention", heading: true)
            add("Privacy mode: \(field(evidence.privacyMode)) · decision: \(field(evidence.decision))")
            add("Policy: \(field(evidence.classification)) · provider posture: \(field(evidence.observedPosture)) · required: \(field(evidence.requiredPosture))")
            add("Decision reason: \(field(evidence.decisionReason))")
            add("Findings: \(evidence.findingCount) · restricted context: \(evidence.restrictedContext ? "yes" : "no")")
            add("Acknowledged: \(evidence.acknowledged ? "yes" : "no") · private sync enabled: \(evidence.privateSyncEnabled ? "yes" : "no")")
            add("Provider retention: \(field(evidence.providerRetention)) (ordinary local files)")
            add("Queued local payload: \(field(evidence.localPayloadRetention))")
            add("Audit receipts: \(field(evidence.auditReceiptRetention))")
            add("\nWhat Apply changes", heading: true)
            add("Apply saves a two-way binding and delivers the exact reviewed Markdown file. The local comment is already saved as the primary copy.")
            add("Enabled collaboration daemon work can poll and import changes through this binding. Active watcher health is unverified.")
            add("This file write does not establish Obsidian application, Properties, plugin, or Sync integration.")
            add("Approval digest: \(field(plan.approvalDigest))")
            add("Preview digest: \(field(plan.previewDigest))")
            for denial in plan.denials { add("Blocked: \(field(denial))", warning: true) }
        } else {
            add("No operation has been prepared. Provider, audience, authority, direction, and retention remain unreviewed.")
            add("Save the local-primary comment, then prepare an exact Local Markdown preview. Preparation does not save a binding or write a Markdown file.")
            if !directory.isEmpty { add("Requested folder: \(field(directory))") }
        }
        if let error, error != review.localMarkdownRefusal {
            add("\nDelivery / preview unavailable: \(field(error))", warning: true)
        }
        add("\nExact comment", heading: true)
        add("Control and format characters are shown as literal escapes.")
        add(escaped(review.body))
        if !complete {
            out.append(NSAttributedString(string: "\nReview display bounded. Close and shorten the comment or destination metadata before applying.", attributes: [
                .font: NSFont.systemFont(ofSize: 11, weight: .semibold), .foregroundColor: NSColor.systemRed,
            ]))
        }
        return Document(text: out, complete: complete)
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
        let disclosure = LocalMarkdownDesktopReviewPresentation.document(
            review: review, plan: plan, directory: directory, error: error)
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Label("Review Local Markdown write", systemImage: ConversationLanguage.trackerIcon)
                    .font(.headline)
                Spacer()
                Button("Close", action: close).keyboardShortcut(.cancelAction)
            }

            if plan == nil && review.supportsLocalMarkdown {
                Text("Local Markdown destination").font(.caption.weight(.semibold))
                HStack {
                    Text(directory.isEmpty ? "Choose a folder…"
                         : LocalMarkdownDesktopReviewPresentation.escaped(directory))
                        .font(.caption.monospaced())
                        .lineLimit(3).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Button("Choose…") {
                        chooseDirectory("Choose the folder that will hold reviewed Markdown comments.") {
                            directory = $0
                        }
                    }
                    .disabled(working)
                }
            }
            DecoratedDocView(text: disclosure.text)
                .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.sm))
            VStack(alignment: .leading, spacing: 6) {
                Text("Close cancels this review. It cannot roll back a local save or write that has already started.")
                    .font(.caption2).foregroundStyle(.secondary)
                Text("A failed or unconfirmed write preserves the local comment and reviewed plan for retry. Metrics do not retain comment content or credentials.")
                    .font(.caption2).foregroundStyle(.tertiary)
                    .fixedSize(horizontal: false, vertical: true)
                HStack {
                    Spacer()
                    if working { ProgressView().controlSize(.small) }
                    if review.supportsLocalMarkdown && plan == nil {
                        Button("Save locally & preview") {
                            Task { await prepare(directory) }
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(working || directory.isEmpty || !disclosure.complete)
                    } else if review.supportsLocalMarkdown, let plan {
                        Button(error == nil ? "Save binding & write" : "Retry reviewed write") {
                            Task { await apply() }
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(working || !plan.allowed || !disclosure.complete)
                    }
                }
            }
        }
        .padding(18)
        .frame(width: 600, height: 820)
    }
}

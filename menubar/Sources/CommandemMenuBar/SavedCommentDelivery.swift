import CollaborationSyncContract
import Foundation

/// A document action captures durable identity, never a reconstructed body.
struct SavedCommentDeliverySelection: Identifiable, Equatable {
    let id: UUID
    let target: LocalCommentTarget
    let commentID: String
    let revision: String

    init(target: LocalCommentTarget, commentID: String, revision: String) {
        id = UUID(); self.target = target; self.commentID = commentID; self.revision = revision
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.id == rhs.id && lhs.target.kind == rhs.target.kind &&
            savedDeliveryBytesEqual(lhs.target.project, rhs.target.project) &&
            savedDeliveryBytesEqual(lhs.target.objectID, rhs.target.objectID) &&
            savedDeliveryBytesEqual(lhs.commentID, rhs.commentID) &&
            savedDeliveryBytesEqual(lhs.revision, rhs.revision)
    }
}

/// A captured catalog choice is a convenience, not authorization or a current
/// binding check. Count duplicates over the entire catalog before display caps.
struct SavedCommentDeliveryChoice: Identifiable, Equatable {
    let id: UUID
    let bindingID: String
    let contractDigest: String
    let project: String
    let provider: String
    let account: String
    let profile: String
    let directory: String
    static let maximumChoices = 80

    init(bindingID: String, contractDigest: String, project: String, provider: String,
         account: String, profile: String, directory: String) {
        id = UUID(); self.bindingID = bindingID; self.contractDigest = contractDigest
        self.project = project; self.provider = provider; self.account = account
        self.profile = profile; self.directory = directory
    }

    static func choices(records: [CollaborationSyncBindingRecord], project: String) -> [Self] {
        var counts: [Data: Int] = [:]
        for record in records {
            if let id = record.binding?.id { counts[Data(id.utf8), default: 0] += 1 }
        }
        var choices: [Self] = []
        for record in records {
            guard let binding = record.binding, let id = binding.id,
                  counts[Data(id.utf8)] == 1, let digest = record.contractDigest,
                  let localProject = binding.localProjectID,
                  let provider = binding.connection?.provider,
                  let account = binding.connection?.account, let profile = binding.connection?.profile,
                  let directory = binding.remoteContainer,
                  savedDeliveryBytesEqual(localProject, project), provider == "local_markdown",
                  binding.direction == "push", binding.authority == "local_primary",
                  [id, localProject, account, profile, directory].allSatisfy(savedDeliveryIdentity),
                  directory.hasPrefix("/"), savedDeliveryDigest(digest)
            else { continue }
            choices.append(Self(bindingID: id, contractDigest: digest, project: localProject,
                                provider: provider, account: account, profile: profile, directory: directory))
            if choices.count == maximumChoices { break }
        }
        return choices
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.id == rhs.id && zip(
            [lhs.bindingID, lhs.contractDigest, lhs.project, lhs.provider, lhs.account, lhs.profile, lhs.directory],
            [rhs.bindingID, rhs.contractDigest, rhs.project, rhs.provider, rhs.account, rhs.profile, rhs.directory]
        ).allSatisfy { savedDeliveryBytesEqual($0, $1) }
    }
}

struct SavedCommentDeliveryRequest: Equatable {
    let selection: SavedCommentDeliverySelection
    let choice: SavedCommentDeliveryChoice
    let privacyMode: String
    let acknowledged: Bool
    let privateSyncEnabled: Bool

    init(selection: SavedCommentDeliverySelection, choice: SavedCommentDeliveryChoice,
         privacyMode: String, acknowledged: Bool, privateSyncEnabled: Bool) {
        self.selection = selection; self.choice = choice; self.privacyMode = privacyMode
        self.acknowledged = acknowledged; self.privateSyncEnabled = privateSyncEnabled
    }

    var valid: Bool {
        ["standard", "strict"].contains(privacyMode) && choice.provider == "local_markdown" &&
            savedDeliveryBytesEqual(selection.target.project, choice.project) &&
            savedDeliveryDigest(choice.contractDigest) && choice.directory.hasPrefix("/") &&
            [selection.target.project, selection.target.objectID, selection.commentID, selection.revision,
             choice.bindingID, choice.account, choice.profile, choice.directory].allSatisfy(savedDeliveryIdentity)
    }

    func json() throws -> String {
        guard valid else { throw SavedCommentDeliveryError.invalidContract }
        struct Target: Encodable {
            let kind: String
            let project_id: String
            let object_id: String
        }
        struct Selector: Encodable {
            let schema_version = 1
            let artifact_kind = "comment"
            let artifact_id: String
            let target: Target
            let expected_revision: String
            let privacy_mode: String
        }
        struct Wire: Encodable {
            let schema_version = 1
            let binding_id: String
            let contract_digest: String
            let native_source: Selector
            let acknowledged: Bool
            let private_sync_enabled: Bool
        }
        let wire = Wire(binding_id: choice.bindingID, contract_digest: choice.contractDigest,
            native_source: Selector(artifact_id: selection.commentID,
                target: Target(kind: selection.target.kind.rawValue, project_id: selection.target.project,
                               object_id: selection.target.objectID),
                expected_revision: selection.revision, privacy_mode: privacyMode),
            acknowledged: acknowledged, private_sync_enabled: privateSyncEnabled)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return String(decoding: try encoder.encode(wire), as: UTF8.self)
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.selection == rhs.selection && lhs.choice == rhs.choice &&
            savedDeliveryBytesEqual(lhs.privacyMode, rhs.privacyMode) &&
            lhs.acknowledged == rhs.acknowledged && lhs.privateSyncEnabled == rhs.privateSyncEnabled
    }
}

/// The original plan object is forwarded unchanged. This reader checks shape
/// and correlations; it does not authenticate digests or reimplement policy.
/// Go apply recomputes the complete plan and checks the current saved binding.
struct SavedCommentDeliveryPlan {
    static let responseByteLimit = 12 * 1024 * 1024
    static let rawPlanByteLimit = 2 * 1024 * 1024
    static let reviewByteLimit = 64 * 1024
    let submittedRequest: SavedCommentDeliveryRequest
    let rawPlan: String
    let approvalDigest: String
    let bindingID: String
    let previewDigest: String
    /// The inner content/privacy review. The apply receipt's review_digest
    /// instead names approvalDigest, the complete outer delivery approval.
    let reviewDigest: String
    let sourceBody: String
    let reviewText: String
    let allowed: Bool

    init(response: String, expected: SavedCommentDeliveryRequest) throws {
        guard expected.valid else { throw SavedCommentDeliveryError.invalidContract }
        let document = try SavedDeliveryJSON(response, limit: Self.responseByteLimit)
        let root = document.root
        try root.members(["schema_version", "action", "collaboration_sync", "native_source_capture",
                          "saved_local_markdown_comment_delivery_plan"])
        try root.version(); try root.match("action", "preview"); try root.null("collaboration_sync")
        let capture = try root.field("native_source_capture")
        try capture.members(["schema_version", "native_schema_version", "source", "source_digest", "state_digest"])
        try capture.version(); try capture.integer("native_schema_version", equals: 2)
        let source = try capture.field("source")
        try Self.source(source, selection: expected.selection)
        let sourceDigest = try capture.proof("source_digest"), stateDigest = try capture.proof("state_digest")
        let plan = try root.field("saved_local_markdown_comment_delivery_plan")
        guard plan.range.count <= Self.rawPlanByteLimit else { throw SavedCommentDeliveryError.invalidContract }
        try plan.members(["schema_version", "kind", "inspection", "digest", "disclosures"])
        try plan.version(); try plan.match("kind", "saved_local_markdown_comment_delivery")
        let approval = try plan.proof("digest")
        try plan.stringArray("disclosures", nonempty: true)
        let inspection = try plan.field("inspection")
        try inspection.members(["schema_version", "request", "binding", "binding_snapshot_digest", "preview",
                                "review", "digest", "apply_available", "disclosures"])
        try inspection.version(); try inspection.boolean("apply_available", equals: false)
        let inspectionDigest = try inspection.proof("digest")
        _ = try inspection.proof("binding_snapshot_digest")
        try inspection.stringArray("disclosures", nonempty: true)
        let request = try inspection.field("request")
        try request.members(["schema_version", "binding_id", "contract_digest", "source", "privacy_mode",
                             "acknowledged", "private_sync_enabled"])
        try request.version(); try request.match("binding_id", expected.choice.bindingID)
        try request.match("contract_digest", expected.choice.contractDigest)
        try request.match("privacy_mode", expected.privacyMode)
        try request.boolean("acknowledged", equals: expected.acknowledged)
        try request.boolean("private_sync_enabled", equals: expected.privateSyncEnabled)
        // Recursive comparison uses decoded string bytes and Int64 values. In
        // particular, adjacent sizes above 2^53 never pass through Double.
        guard source.sameValue(as: try request.field("source")) else {
            throw SavedCommentDeliveryError.invalidContract
        }
        let binding = try inspection.field("binding")
        try Self.binding(binding, choice: expected.choice)
        let preview = try inspection.field("preview")
        try Self.preview(preview, source: source, choice: expected.choice)
        let review = try inspection.field("review")
        try Self.review(review, preview: preview, source: source, request: expected, binding: binding)
        let privacyDigest = try review.proof("digest")
        // These fields have different roles even though each uses sha256 text.
        guard ![sourceDigest, stateDigest, inspectionDigest, privacyDigest].contains(where: {
            savedDeliveryBytesEqual($0, approval)
        }) else { throw SavedCommentDeliveryError.invalidContract }
        submittedRequest = expected
        rawPlan = document.raw(plan)
        approvalDigest = approval; bindingID = expected.choice.bindingID
        previewDigest = try preview.proof("digest"); reviewDigest = privacyDigest
        sourceBody = try source.string("body")
        allowed = try review.bool("allowed")
        reviewText = try Self.reviewDocument(source: source, binding: binding, preview: preview,
            review: review, inspection: inspection, plan: plan, capture: capture)
    }

    private static func source(_ source: SavedDeliveryJSON.Node, selection: SavedCommentDeliverySelection) throws {
        try source.members(["kind", "id", "target", "revision", "body", "visibility", "provenance"],
            optional: ["title", "parent_id", "mentions", "attachments", "reactions", "resolved", "tombstone"])
        try source.match("kind", "comment"); try source.match("id", selection.commentID)
        try source.match("revision", selection.revision); _ = try source.string("body")
        try source.oneOf("visibility", ["private", "project", "shared"])
        try source.optionalString("title", equals: ""); try source.optionalString("parent_id", equals: "")
        try source.optionalBoolean("tombstone", equals: false)
        try source.optionalBoolean("resolved")
        let target = try source.field("target")
        try target.members(["kind", "project_id", "object_id"], optional: ["display_path"])
        try target.match("kind", selection.target.kind.rawValue)
        try target.match("project_id", selection.target.project); try target.match("object_id", selection.target.objectID)
        try target.optionalString("display_path") // Stored presentation, never caller replacement.
        let provenance = try source.field("provenance")
        try provenance.members(["origin"], optional: ["provider", "account", "remote_id"])
        try provenance.match("origin", "local")
        for key in ["provider", "account", "remote_id"] { try provenance.optionalString(key) }
        for mention in try source.optionalArray("mentions") {
            try mention.members(["id", "author"], optional: ["label"])
            _ = try mention.identity("id"); try mention.optionalString("label")
            try author(mention.field("author"))
        }
        for attachment in try source.optionalArray("attachments") {
            try attachment.members(["id", "name", "digest"], optional: ["media_type", "size_bytes"])
            _ = try attachment.identity("id"); _ = try attachment.string("name"); _ = try attachment.string("digest")
            try attachment.optionalString("media_type")
            if let size = attachment.optional("size_bytes") { guard try size.int64() >= 0 else { throw SavedCommentDeliveryError.invalidContract } }
        }
        for reaction in try source.optionalArray("reactions") {
            try reaction.members(["key", "actor"]); _ = try reaction.identity("key")
            try author(reaction.field("actor"))
        }
    }

    private static func author(_ author: SavedDeliveryJSON.Node) throws {
        try author.members(["kind", "id"], optional: ["display_name", "provider", "account"])
        try author.oneOf("kind", ["human", "agent", "provider_user", "unknown"])
        _ = try author.identity("id")
        for key in ["display_name", "provider", "account"] { try author.optionalString(key) }
        if try author.string("kind") == "provider_user" {
            _ = try author.identity("provider"); _ = try author.identity("account")
        }
    }

    private static func binding(_ binding: SavedDeliveryJSON.Node, choice: SavedCommentDeliveryChoice) throws {
        try binding.members(["id", "capability", "provider", "account", "profile", "local_project", "remote_container",
            "direction", "authority", "push_enabled", "pull_enabled", "mapping_version", "capability_revision",
            "credential", "contract", "contract_digest", "created_at", "updated_at"])
        for (key, value) in [("id", choice.bindingID), ("capability", "collaboration"), ("provider", choice.provider),
            ("account", choice.account), ("profile", choice.profile), ("local_project", choice.project),
            ("remote_container", choice.directory), ("direction", "push"), ("authority", "local_primary"),
            ("contract_digest", choice.contractDigest)] { try binding.match(key, value) }
        try binding.boolean("push_enabled", equals: true); try binding.boolean("pull_enabled", equals: false)
        _ = try binding.identity("mapping_version"); _ = try binding.identity("capability_revision")
        _ = try binding.identity("created_at"); _ = try binding.identity("updated_at")
        let credential = try binding.field("credential")
        try credential.members(["profile"], optional: ["reference"])
        try credential.match("profile", choice.profile); try credential.optionalString("reference", equals: "")
        let contract = try binding.field("contract")
        try contract.members(["id", "connection", "local_project_id", "remote_container", "direction", "authority", "mapping"])
        for (key, value) in [("id", choice.bindingID), ("local_project_id", choice.project),
            ("remote_container", choice.directory), ("direction", "push"), ("authority", "local_primary")] {
            try contract.match(key, value)
        }
        try connection(contract.field("connection"), choice: choice)
        let mapping = try contract.field("mapping")
        try mapping.members(["version", "kinds"]); try mapping.match("version", binding.string("mapping_version"))
        let kinds = try mapping.field("kinds")
        try kinds.members(["note", "comment"])
        for (_, kind) in try kinds.object() {
            try kind.members(["remote_kind"], optional: ["fields", "value_mappings", "required"])
            _ = try kind.identity("remote_kind")
            if let fields = kind.optional("fields") {
                for (_, value) in try fields.object() { _ = try value.text() }
            }
            if let values = kind.optional("value_mappings") {
                for (_, mapping) in try values.object() {
                    for (_, value) in try mapping.object() { _ = try value.text() }
                }
            }
            if kind.optional("required") != nil { try kind.stringArray("required") }
        }
    }

    private static func connection(_ connection: SavedDeliveryJSON.Node, choice: SavedCommentDeliveryChoice) throws {
        try connection.members(["provider", "account", "profile"], optional: ["endpoint"])
        try connection.match("provider", choice.provider); try connection.match("account", choice.account)
        try connection.match("profile", choice.profile); try connection.optionalString("endpoint", equals: "")
    }

    private static func preview(_ preview: SavedDeliveryJSON.Node, source: SavedDeliveryJSON.Node,
                                choice: SavedCommentDeliveryChoice) throws {
        try preview.members(["schema_version", "binding_id", "connection", "source_kind", "source_id", "source_revision",
            "target", "operation", "remote_kind", "remote_container", "direction", "authority", "mapping_version",
            "writes", "coercions", "losses", "egress", "blocked", "digest"])
        try preview.version(); try preview.match("binding_id", choice.bindingID)
        try connection(preview.field("connection"), choice: choice)
        for (key, sourceKey) in [("source_kind", "kind"), ("source_id", "id"), ("source_revision", "revision")] {
            try preview.match(key, source.string(sourceKey))
        }
        guard try preview.field("target").sameValue(as: source.field("target")) else { throw SavedCommentDeliveryError.invalidContract }
        try preview.match("operation", "create"); try preview.match("remote_kind", "markdown_comment")
        try preview.match("remote_container", choice.directory); try preview.match("direction", "push")
        try preview.match("authority", "local_primary"); _ = try preview.identity("mapping_version")
        _ = try preview.proof("digest"); _ = try preview.bool("blocked")
        for write in try preview.array("writes") {
            try write.members(["local_field", "remote_field", "value"])
            _ = try write.identity("local_field"); _ = try write.identity("remote_field"); _ = try write.string("value")
        }
        for coercion in try preview.array("coercions") {
            try coercion.members(["field", "from", "to", "reason"])
            for key in ["field", "from", "to", "reason"] { _ = try coercion.string(key) }
        }
        for loss in try preview.array("losses") {
            try loss.members(["severity", "loss_class", "reason"], optional: ["field", "operation"])
            try loss.oneOf("severity", ["advisory", "blocking"])
            _ = try loss.identity("loss_class"); _ = try loss.identity("reason")
            try loss.optionalString("field"); try loss.optionalString("operation")
        }
        let egress = try preview.field("egress")
        try egress.members(["provider", "account", "profile", "project_id", "artifact_kind", "visibility", "has_attachments", "has_mentions"])
        for (key, value) in [("provider", choice.provider), ("account", choice.account), ("profile", choice.profile),
            ("project_id", choice.project), ("artifact_kind", "comment"), ("visibility", try source.string("visibility"))] {
            try egress.match(key, value)
        }
        try egress.boolean("has_attachments", equals: !source.optionalArray("attachments").isEmpty)
        try egress.boolean("has_mentions", equals: !source.optionalArray("mentions").isEmpty)
    }

    private static func review(_ review: SavedDeliveryJSON.Node, preview: SavedDeliveryJSON.Node,
                               source: SavedDeliveryJSON.Node, request: SavedCommentDeliveryRequest,
                               binding: SavedDeliveryJSON.Node) throws {
        try review.members(["schema_version", "sync_posture", "privacy_mode", "binding_id", "source_kind", "source_id",
            "source_revision", "operation", "preview_digest", "audience", "direction", "authority", "mapping_version",
            "capability_evidence", "private_resources", "source_visibility", "writes", "decision", "acknowledged",
            "private_sync_enabled", "retention", "audit", "allowed", "denials", "digest"])
        try review.version(); try review.match("sync_posture", "bound"); try review.match("privacy_mode", request.privacyMode)
        for key in ["binding_id", "source_kind", "source_id", "source_revision", "operation", "direction", "authority", "mapping_version"] {
            try review.match(key, preview.string(key))
        }
        try preview.match("mapping_version", binding.string("mapping_version"))
        try review.match("capability_evidence", binding.string("capability_revision"))
        try review.match("preview_digest", preview.proof("digest")); _ = try review.proof("digest")
        try review.match("source_visibility", source.string("visibility"))
        try review.boolean("acknowledged", equals: request.acknowledged)
        try review.boolean("private_sync_enabled", equals: request.privateSyncEnabled)
        guard try review.field("writes").sameValue(as: preview.field("writes")) else { throw SavedCommentDeliveryError.invalidContract }
        let audience = try review.field("audience")
        try audience.members(["provider", "account", "profile", "remote_container", "visibility"])
        for (key, value) in [("provider", request.choice.provider), ("account", request.choice.account),
            ("profile", request.choice.profile), ("remote_container", request.choice.directory),
            ("visibility", try source.string("visibility"))] { try audience.match(key, value) }
        let resources = try review.field("private_resources")
        try resources.members(["support"], optional: ["reason"])
        try resources.oneOf("support", ["supported", "partial", "read_only", "write_only", "unsupported"])
        try resources.optionalString("reason")
        let decision = try review.field("decision")
        try decision.members(["decision", "classification", "observed_posture", "required_posture", "reason", "finding_count", "restricted_context"])
        try decision.oneOf("decision", ["allow", "require_ack", "block"])
        for key in ["classification", "observed_posture", "required_posture", "reason"] { _ = try decision.identity(key) }
        try decision.nonnegative("finding_count"); _ = try decision.bool("restricted_context")
        let retention = try review.field("retention")
        try retention.members(["provider", "local_payload", "audit_receipt"])
        try retention.match("provider", "local_filesystem")
        _ = try retention.identity("local_payload"); _ = try retention.identity("audit_receipt")
        let audit = try review.field("audit")
        try audit.members(["schema_version", "privacy_mode", "decision", "classification", "finding_count",
                           "restricted_context", "audience_digest", "retention", "digest"])
        try audit.version(); try audit.match("privacy_mode", request.privacyMode)
        for key in ["decision", "classification"] { try audit.match(key, decision.string(key)) }
        guard try audit.field("finding_count").sameValue(as: decision.field("finding_count")),
              try audit.field("restricted_context").sameValue(as: decision.field("restricted_context")),
              try audit.field("retention").sameValue(as: retention) else { throw SavedCommentDeliveryError.invalidContract }
        _ = try audit.proof("audience_digest"); _ = try audit.proof("digest")
        try review.stringArray("denials")
        let allowed = try review.bool("allowed")
        let blocked = try preview.bool("blocked")
        let denials = try review.array("denials")
        let decisionName = try decision.string("decision")
        guard allowed == denials.isEmpty, !allowed || !blocked,
              !allowed || decisionName != "block" else {
            throw SavedCommentDeliveryError.invalidContract
        }
    }

    private static func reviewDocument(source: SavedDeliveryJSON.Node, binding: SavedDeliveryJSON.Node,
        preview: SavedDeliveryJSON.Node, review: SavedDeliveryJSON.Node, inspection: SavedDeliveryJSON.Node,
        plan: SavedDeliveryJSON.Node, capture: SavedDeliveryJSON.Node) throws -> String {
        var rows: [(String, String)] = [
            ("Review", "One stored Comment snapshot to the exact saved push-only local Markdown destination."),
            ("Catalog scope", "Catalog labels select evidence, not authorization. Backend apply validates the saved binding."),
            ("Saved binding", try binding.string("id")),
            ("Saved project", try binding.string("local_project")),
            ("Provider", try binding.string("provider")),
            ("Account", try binding.string("account")),
            ("Profile", try binding.string("profile")),
            ("Folder", try binding.string("remote_container")),
            ("Direction / authority", "push / local_primary"),
            ("Captured Comment", try source.string("id")),
            ("Captured revision", try source.string("revision")),
            ("Privacy review", try review.string("privacy_mode")),
            ("Acknowledged", String(try review.bool("acknowledged"))),
            ("Private sync enabled", String(try review.bool("private_sync_enabled"))),
            ("Allowed", String(try review.bool("allowed"))),
            ("Stored contract proof (not approval)", try binding.proof("contract_digest")),
            ("Binding snapshot proof (not approval)", try inspection.proof("binding_snapshot_digest")),
            ("Native source proof (not approval)", try capture.proof("source_digest")),
            ("Native state proof (not approval)", try capture.proof("state_digest")),
            ("Inspection proof (not approval)", try inspection.proof("digest")),
            ("Projection proof (not approval)", try preview.proof("digest")),
            ("Privacy review proof (not delivery approval)", try review.proof("digest")),
            ("Delivery approval", try plan.proof("digest")),
            ("Capture scope", "Point-in-time read, not an atomic cross-store snapshot, signature, account authorization or future currentness proof. Author, timestamps and watchers absent from Source are native-only metadata bound by the state proof."),
            ("Apply scope", "Apply delivers the reviewed snapshot without rechecking native currentness. Preview again to send later edits. Authorization is captured at claim; cancellation is not rollback."),
            ("Evidence scope", "Proof strings were shape-checked and correlated, not authenticated or rehashed by this desktop. Backend apply recomputes the complete delivery plan."),
            ("Display limits", "Review metadata is bounded to 64 KiB. Body rendering has a separate display limit; the retained raw plan includes complete content. Review artifacts contain private Comment content."),
            ("Audience", try review.field("audience").display()),
            ("Retention", try review.field("retention").display()),
            ("Decision", try review.field("decision").display()),
            ("Denials", try review.field("denials").display()),
            ("Coercions", try preview.field("coercions").display()),
            ("Losses", try preview.field("losses").display()),
            ("Represented Source", "Full body is shown separately. Every represented metadata member follows."),
        ]
        for (key, node) in try source.object() where !savedDeliveryBytesEqual(key, "body") {
            rows.append(("Source " + key, node.display()))
        }
        rows += [
            ("Selected complete configuration", binding.display()),
            ("Mapped fields", try preview.array("writes").filter {
                try $0.string("local_field") != "body"
            }.map { $0.display() }.joined(separator: "\n")),
            ("Body mapping", "The complete projected body remains in the retained plan. Coercions and losses are displayed above."),
            ("Inspection disclosures", try inspection.field("disclosures").display()),
            ("Delivery disclosures", try plan.field("disclosures").display()),
        ]
        var text = ""
        // Reserve the clipping explanation so even a single large field cannot
        // consume the entire document and silently hide the display boundary.
        let clipped = "\nDisplay bounded at 64 KiB. The retained plan is complete; use a private CLI review for metadata omitted from this display.\n"
        for (label, value) in rows {
            let available = Self.reviewByteLimit - clipped.utf8.count - text.utf8.count
            let heading = label + ": "
            guard available > heading.utf8.count else { return text + clipped }
            let escaped = CollaborationOperationEvidence.escaped(value,
                limit: available - heading.utf8.count - 1)
            text += heading + escaped.0 + "\n"
            if escaped.1 {
                text += clipped
                return text
            }
        }
        return text
    }
}

/// Only this closed result shape can confirm delivery. It contains identities
/// and proofs, never body text, paths, a captured plan or imported diagnostics.
struct SavedCommentDeliveryResult {
    let operationID: String
    let remoteID: String
    let remoteRevision: String

    init(response: String, plan: SavedCommentDeliveryPlan) throws {
        let document = try SavedDeliveryJSON(response, limit: 64 * 1024)
        let root = document.root
        try root.members(["schema_version", "action", "collaboration_sync", "local_markdown_write"])
        try root.version(); try root.match("action", "apply"); try root.null("collaboration_sync")
        let result = try root.field("local_markdown_write")
        try result.members(["schema_version", "operation_id", "binding_id", "state", "preview_digest", "review_digest", "created"],
                           optional: ["remote_id", "remote_revision"])
        try result.version(); try result.match("state", "done")
        try result.match("binding_id", plan.bindingID); try result.match("preview_digest", plan.previewDigest)
        // The durable review is the complete delivery approval, not the inner
        // privacy review or native capture proof.
        try result.match("review_digest", plan.approvalDigest); _ = try result.bool("created")
        operationID = try result.identity("operation_id")
        remoteID = try result.identity("remote_id"); remoteRevision = try result.identity("remote_revision")
    }
}

enum SavedCommentDeliveryError: Error { case invalidContract }

private func savedDeliveryBytesEqual(_ lhs: String, _ rhs: String) -> Bool { lhs.utf8.elementsEqual(rhs.utf8) }
private func savedDeliveryIdentity(_ value: String) -> Bool {
    !value.isEmpty && value.utf8.count <= 4096 &&
        savedDeliveryBytesEqual(value, value.trimmingCharacters(in: .whitespacesAndNewlines)) &&
        !value.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains)
}
private func savedDeliveryDigest(_ value: String) -> Bool {
    value.utf8.count == 71 && value.hasPrefix("sha256:") &&
        value.dropFirst(7).utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
}

/// A dedicated scanner owns the raw ranges and exact numeric values. No
/// JSONSerialization dictionary can collapse duplicate/Unicode member names,
/// bridge true into 1, or round an Int64 during plan extraction.
struct SavedDeliveryJSON {
    // Existing delivery/archive readers retain their signed grammar and range.
    // Recovery counters explicitly opt into the full UInt64 domain.
    enum NumberDomain { case signedInt64, unsignedUInt64 }
    indirect enum Value {
        case object([(String, Node)]), array([Node]), string(String), integer(Int64), boolean(Bool), null
        case unsignedInteger(UInt64)
    }
    struct Node {
        let value: Value
        let range: Range<Int>
        func object() throws -> [(String, Node)] {
            guard case let .object(members) = value else { throw SavedCommentDeliveryError.invalidContract }
            return members
        }
        func optional(_ key: String) -> Node? {
            guard case let .object(members) = value else { return nil }
            return members.first { savedDeliveryBytesEqual($0.0, key) }?.1
        }
        func field(_ key: String) throws -> Node {
            guard let result = optional(key) else { throw SavedCommentDeliveryError.invalidContract }
            return result
        }
        func members(_ required: [String], optional: [String] = []) throws {
            let keys = Set(try object().map { Data($0.0.utf8) })
            let needed = Set(required.map { Data($0.utf8) })
            let permitted = needed.union(optional.map { Data($0.utf8) })
            guard needed.isSubset(of: keys), keys.isSubset(of: permitted) else { throw SavedCommentDeliveryError.invalidContract }
        }
        func text() throws -> String {
            guard case let .string(result) = value else { throw SavedCommentDeliveryError.invalidContract }
            return result
        }
        func string(_ key: String) throws -> String { try field(key).text() }
        func identity(_ key: String) throws -> String {
            let result = try string(key)
            guard savedDeliveryIdentity(result) else { throw SavedCommentDeliveryError.invalidContract }
            return result
        }
        func proof(_ key: String) throws -> String {
            let result = try string(key)
            guard savedDeliveryDigest(result) else { throw SavedCommentDeliveryError.invalidContract }
            return result
        }
        func match(_ key: String, _ expected: String) throws {
            guard savedDeliveryBytesEqual(try string(key), expected) else { throw SavedCommentDeliveryError.invalidContract }
        }
        func oneOf(_ key: String, _ choices: [String]) throws {
            let actual = try string(key)
            guard choices.contains(where: { savedDeliveryBytesEqual($0, actual) }) else { throw SavedCommentDeliveryError.invalidContract }
        }
        func int64() throws -> Int64 {
            guard case let .integer(result) = value else { throw SavedCommentDeliveryError.invalidContract }
            return result
        }
        func uint64() throws -> UInt64 {
            guard case let .unsignedInteger(result) = value else { throw SavedCommentDeliveryError.invalidContract }
            return result
        }
        func integer(_ key: String, equals: Int64) throws {
            guard try field(key).int64() == equals else { throw SavedCommentDeliveryError.invalidContract }
        }
        func version() throws { try integer("schema_version", equals: 1) }
        func nonnegative(_ key: String) throws {
            guard try field(key).int64() >= 0 else { throw SavedCommentDeliveryError.invalidContract }
        }
        func bool(_ key: String) throws -> Bool {
            guard case let .boolean(result) = try field(key).value else { throw SavedCommentDeliveryError.invalidContract }
            return result
        }
        func boolean(_ key: String, equals: Bool) throws {
            guard try bool(key) == equals else { throw SavedCommentDeliveryError.invalidContract }
        }
        func optionalString(_ key: String, equals: String? = nil) throws {
            if let result = optional(key) {
                let string = try result.text()
                if let equals, !savedDeliveryBytesEqual(string, equals) { throw SavedCommentDeliveryError.invalidContract }
            }
        }
        func optionalBoolean(_ key: String, equals: Bool? = nil) throws {
            if optional(key) != nil {
                let value = try bool(key)
                if let equals, value != equals { throw SavedCommentDeliveryError.invalidContract }
            }
        }
        func array(_ key: String) throws -> [Node] {
            guard case let .array(result) = try field(key).value else { throw SavedCommentDeliveryError.invalidContract }
            return result
        }
        func optionalArray(_ key: String) throws -> [Node] { optional(key) == nil ? [] : try array(key) }
        func stringArray(_ key: String, nonempty: Bool = false) throws {
            let nodes = try array(key)
            guard !nonempty || !nodes.isEmpty else { throw SavedCommentDeliveryError.invalidContract }
            for node in nodes { _ = try node.text() }
        }
        func null(_ key: String) throws {
            guard case .null = try field(key).value else { throw SavedCommentDeliveryError.invalidContract }
        }
        func sameValue(as other: Node) -> Bool {
            switch (value, other.value) {
            case let (.string(left), .string(right)): return savedDeliveryBytesEqual(left, right)
            case let (.integer(left), .integer(right)): return left == right
            case let (.unsignedInteger(left), .unsignedInteger(right)): return left == right
            case let (.boolean(left), .boolean(right)): return left == right
            case (.null, .null): return true
            case let (.array(left), .array(right)):
                return left.count == right.count && zip(left, right).allSatisfy { $0.sameValue(as: $1) }
            case let (.object(left), .object(right)):
                guard left.count == right.count else { return false }
                let keyed = Dictionary(uniqueKeysWithValues: right.map { (Data($0.0.utf8), $0.1) })
                return left.allSatisfy { key, value in keyed[Data(key.utf8)].map { value.sameValue(as: $0) } == true }
            default: return false
            }
        }
        func display() -> String {
            func quote(_ text: String) -> String {
                let encoded = try? JSONEncoder().encode(text)
                return encoded.map { String(decoding: $0, as: UTF8.self) } ?? "\"\""
            }
            switch value {
            case let .object(members): return "{" + members.map { quote($0.0) + ":" + $0.1.display() }.joined(separator: ",") + "}"
            case let .array(nodes): return "[" + nodes.map { $0.display() }.joined(separator: ",") + "]"
            case let .string(text): return quote(text)
            case let .integer(number): return String(number)
            case let .unsignedInteger(number): return String(number)
            case let .boolean(value): return value ? "true" : "false"
            case .null: return "null"
            }
        }
    }
    let bytes: [UInt8]
    let root: Node
    init(_ input: String, limit: Int, numberDomain: NumberDomain = .signedInt64) throws {
        guard input.utf8.count <= limit else { throw SavedCommentDeliveryError.invalidContract }
        try self.init(data: Data(input.utf8), limit: limit, numberDomain: numberDomain)
    }
    init(data: Data, limit: Int, numberDomain: NumberDomain = .signedInt64) throws {
        guard data.count <= limit, String(data: data, encoding: .utf8) != nil else {
            throw SavedCommentDeliveryError.invalidContract
        }
        let bytes = Array(data)
        var scanner = Scanner(bytes: bytes, numberDomain: numberDomain)
        let root = try scanner.node(depth: 0)
        scanner.whitespace()
        guard scanner.index == bytes.count, case .object = root.value else { throw SavedCommentDeliveryError.invalidContract }
        self.bytes = bytes; self.root = root
    }
    func raw(_ node: Node) -> String { String(decoding: bytes[node.range], as: UTF8.self) }

    private struct Scanner {
        let bytes: [UInt8]
        let numberDomain: NumberDomain
        var index = 0
        var nodes = 0
        mutating func whitespace() { while index < bytes.count && [9, 10, 13, 32].contains(bytes[index]) { index += 1 } }
        mutating func take(_ byte: UInt8) throws {
            guard index < bytes.count, bytes[index] == byte else { throw SavedCommentDeliveryError.invalidContract }
            index += 1
        }
        mutating func node(depth: Int) throws -> Node {
            nodes += 1
            guard depth <= 64, nodes <= 200000 else { throw SavedCommentDeliveryError.invalidContract }
            whitespace()
            let start = index
            guard index < bytes.count else { throw SavedCommentDeliveryError.invalidContract }
            let value: Value
            switch bytes[index] {
            case 123:
                index += 1; whitespace()
                var members: [(String, Node)] = []; var seen = Set<Data>()
                if index < bytes.count, bytes[index] != 125 {
                    while true {
                        let key = try string()
                        guard seen.insert(Data(key.utf8)).inserted else { throw SavedCommentDeliveryError.invalidContract }
                        whitespace(); try take(58)
                        members.append((key, try node(depth: depth + 1)))
                        whitespace()
                        guard index < bytes.count else { throw SavedCommentDeliveryError.invalidContract }
                        if bytes[index] == 125 { break }
                        try take(44); whitespace()
                    }
                }
                try take(125); value = .object(members)
            case 91:
                index += 1; whitespace()
                var values: [Node] = []
                if index < bytes.count, bytes[index] != 93 {
                    while true {
                        values.append(try node(depth: depth + 1)); whitespace()
                        guard index < bytes.count else { throw SavedCommentDeliveryError.invalidContract }
                        if bytes[index] == 93 { break }
                        try take(44)
                    }
                }
                try take(93); value = .array(values)
            case 34: value = .string(try string())
            case 116: try literal("true"); value = .boolean(true)
            case 102: try literal("false"); value = .boolean(false)
            case 110: try literal("null"); value = .null
            default:
                if bytes[index] == 45 {
                    guard case .signedInt64 = numberDomain else { throw SavedCommentDeliveryError.invalidContract }
                    index += 1
                }
                guard index < bytes.count, (48...57).contains(bytes[index]) else { throw SavedCommentDeliveryError.invalidContract }
                if bytes[index] == 48 { index += 1 }
                else { while index < bytes.count && (48...57).contains(bytes[index]) { index += 1 } }
                let token = String(decoding: bytes[start..<index], as: UTF8.self)
                switch numberDomain {
                case .signedInt64:
                    guard let integer = Int64(token) else { throw SavedCommentDeliveryError.invalidContract }
                    value = .integer(integer)
                case .unsignedUInt64:
                    guard let integer = UInt64(token) else { throw SavedCommentDeliveryError.invalidContract }
                    value = .unsignedInteger(integer)
                }
            }
            return Node(value: value, range: start..<index)
        }
        mutating func literal(_ literal: String) throws {
            for byte in literal.utf8 { try take(byte) }
        }
        mutating func hex() throws -> UInt16 {
            var value: UInt16 = 0
            for _ in 0..<4 {
                guard index < bytes.count else { throw SavedCommentDeliveryError.invalidContract }
                let byte = bytes[index]; index += 1
                let nibble: UInt16
                switch byte {
                case 48...57: nibble = UInt16(byte - 48)
                case 65...70: nibble = UInt16(byte - 55)
                case 97...102: nibble = UInt16(byte - 87)
                default: throw SavedCommentDeliveryError.invalidContract
                }
                value = value * 16 + nibble
            }
            return value
        }
        mutating func string() throws -> String {
            let start = index
            try take(34)
            while index < bytes.count {
                let byte = bytes[index]; index += 1
                if byte == 34 {
                    return try JSONDecoder().decode(String.self, from: Data(bytes[start..<index]))
                }
                guard byte >= 32 else { throw SavedCommentDeliveryError.invalidContract }
                if byte == 92 {
                    guard index < bytes.count else { throw SavedCommentDeliveryError.invalidContract }
                    let escape = bytes[index]; index += 1
                    if escape == 117 {
                        let scalar = try hex()
                        if (0xD800...0xDBFF).contains(scalar) {
                            try take(92); try take(117)
                            guard (0xDC00...0xDFFF).contains(try hex()) else { throw SavedCommentDeliveryError.invalidContract }
                        } else if (0xDC00...0xDFFF).contains(scalar) { throw SavedCommentDeliveryError.invalidContract }
                    } else if ![34, 92, 47, 98, 102, 110, 114, 116].contains(escape) {
                        throw SavedCommentDeliveryError.invalidContract
                    }
                }
            }
            throw SavedCommentDeliveryError.invalidContract
        }
    }
}

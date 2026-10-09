import AppKit
import CollaborationSyncContract
import SwiftUI

struct CollaborationDeliveryRetryPlan: Identifiable {
    struct Request: Decodable {
        let schemaVersion: Int
        let operationID: String
        enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", operationID = "operation_id" }
    }
    struct Wire: Decodable {
        let schemaVersion: Int
        let request: Request
        let bindingID: String
        let account: String
        let profile: String
        let visibility: String
        let originalPrivacyMode: String
        let destination: String
        let sourceID: String
        let sourceRevision: String
        let operation: String
        let state: String
        let attempts: Int
        let notBefore: String
        let previewDigest: String
        let reviewDigest: String
        let evidenceDigest: String?
        let text: String
        let displayTruncated: Bool
        let effect: String
        let digest: String
        enum CodingKeys: String, CodingKey {
            case schemaVersion = "schema_version", bindingID = "binding_id", sourceID = "source_id"
            case sourceRevision = "source_revision", notBefore = "not_before", previewDigest = "preview_digest"
            case reviewDigest = "review_digest", displayTruncated = "display_truncated"
            case evidenceDigest = "evidence_digest"
            case originalPrivacyMode = "original_privacy_mode"
            case request, account, profile, visibility, destination, operation, state, attempts, text, effect, digest
        }
    }
    let wire: Wire
    let rawJSON: String
    var id: String { wire.digest }

    init(response: String) throws {
        let data = Data(response.utf8)
        guard data.count <= CollaborationRecoveryRetryPreviewEnvelope.byteLimit,
              try JSONDecoder().decode(CollaborationContractVersion.self, from: data).schemaVersion == 1,
              let root = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              root["action"] as? String == "preview",
              let plan = root["delivery_retry_plan"] as? [String: Any] else { throw RetryError.invalidContract }
        let raw = try JSONSerialization.data(withJSONObject: plan, options: [.sortedKeys])
        let decoded = try JSONDecoder().decode(Wire.self, from: raw)
        guard decoded.schemaVersion == 1, decoded.request.schemaVersion == 1,
              ["queued", "retry", "executing"].contains(decoded.state), decoded.attempts >= 0,
              ["create", "edit", "delete", "reply", "react", "resolve"].contains(decoded.operation),
              ["private", "project", "shared"].contains(decoded.visibility),
              ["standard", "strict"].contains(decoded.originalPrivacyMode),
              Self.isDigest(decoded.digest, prefixed: false),
              Self.isDigest(decoded.previewDigest, prefixed: true), Self.isDigest(decoded.reviewDigest, prefixed: true),
              !decoded.request.operationID.isEmpty, !decoded.bindingID.isEmpty,
              !decoded.account.isEmpty, !decoded.profile.isEmpty, decoded.destination.hasPrefix("/"),
              !decoded.sourceID.isEmpty, !decoded.sourceRevision.isEmpty, !decoded.notBefore.isEmpty,
              decoded.notBefore.utf8.count <= 64,
              decoded.text.utf8.count <= 64000, !decoded.effect.isEmpty,
              [decoded.request.operationID, decoded.bindingID, decoded.account, decoded.profile,
               decoded.destination, decoded.sourceID, decoded.sourceRevision, decoded.effect].allSatisfy({ $0.utf8.count <= 4096 }) else { throw RetryError.invalidContract }
        wire = decoded
        rawJSON = String(decoding: raw, as: UTF8.self)
    }

    static func isDigest(_ value: String, prefixed: Bool) -> Bool {
        let raw = prefixed ? String(value.dropFirst(7)) : value
        return (!prefixed || value.hasPrefix("sha256:")) && raw.count == 64 && raw.allSatisfy { "0123456789abcdef".contains($0) }
    }
    enum RetryError: Error { case invalidContract }
}

private struct RetryCreation: Decodable { let created: Bool }

@MainActor
final class CollaborationDeliveryRetryModel: ObservableObject {
    static let capturedReviewFailure = "The fresh original-delivery review no longer matches this captured retry. Refresh the inbox and select again. No delivery was attempted."
    static let disconnected = "A connected Commandem CLI is required to review the original delivery."
    static let readFailure = "The original-delivery review could not be read. Refresh and review again. No delivery was attempted."
    static let contractFailure = "The retry review did not match this operation. No delivery was attempted."
    static let applyFailure = "Delivery was not confirmed. The original operation remains retained; refresh and review again. Retry deadlines and leases still apply."
    static let receiptFailure = "The receipt did not confirm this original delivery. Refresh before reviewing again."
    struct Presentation: Identifiable {
        let plan: CollaborationDeliveryRetryPlan
        let generation: UInt64
        var id: String { "\(generation):\(plan.id)" }
    }
    @Published var plan: CollaborationDeliveryRetryPlan?
    @Published private(set) var working = false
    @Published private(set) var error: String?
    let commandemPath: String
    private let runner: CollaborationResolutionRunner
    private(set) var generation: UInt64 = 0
    var presentation: Presentation? { plan.map { .init(plan: $0, generation: generation) } }

    func presentationBinding() -> Binding<Presentation?> {
        let presentedGeneration = generation
        return Binding(get: { self.presentation }, set: { value in
            if value == nil { self.cancel(generation: presentedGeneration) }
        })
    }

    init(commandemPath: String, runner: CollaborationResolutionRunner? = nil) {
        self.commandemPath = commandemPath
        self.runner = runner ?? { args, input in
            await CommandemExec.capture(commandemPath: commandemPath, args, stdin: input)
        }
    }

    func preview(operationID: String) async {
        guard !working, !operationID.isEmpty else { return }
        generation &+= 1
        let token = generation
        working = true; error = nil; plan = nil
        defer { if generation == token { working = false } }
        guard !commandemPath.isEmpty else { error = Self.disconnected; return }
        let request: [String: Any] = ["schema_version": 1, "operation_id": operationID]
        guard let data = try? JSONSerialization.data(withJSONObject: request, options: [.sortedKeys]) else { return }
        let result = await runner(["sync", "collaboration", "--preview-delivery-retry", "-", "--json"], String(decoding: data, as: UTF8.self))
        guard isCurrent(token) else { return }
        guard result.ok else {
            error = Self.readFailure
            return
        }
        do {
            let reviewed = try CollaborationDeliveryRetryPlan(response: result.output)
            guard reviewed.wire.request.operationID == operationID else { throw CollaborationDeliveryRetryPlan.RetryError.invalidContract }
            plan = reviewed
        } catch { self.error = Self.contractFailure }
    }

    /// Bracket the exact payload-proof observation with two identical rebuilt
    /// reviews. The Go apply engine still owns atomic freshness under its lock.
    func preview(selection: CollaborationRecoveryRetrySelection) async {
        guard !working else { return }
        generation &+= 1
        let token = generation
        working = true; error = nil; plan = nil
        defer { if generation == token { working = false } }
        guard !commandemPath.isEmpty else { error = Self.disconnected; return }
        do {
            let request = try CollaborationRecoveryRetryPreviewRequest(selection: selection)
            let first = try await rebuild(selection.operationID)
            guard isCurrent(token) else { return }
            guard matches(first, selection) else { throw CollaborationDeliveryRetryPlan.RetryError.invalidContract }
            let result = await runner(CollaborationRecoveryRetryPreviewModel.arguments, try request.encoded())
            guard isCurrent(token) else { return }
            guard result.ok else { throw CollaborationDeliveryRetryPlan.RetryError.invalidContract }
            let proof = try CollaborationRecoveryRetryPreviewEnvelope.decode(Data(result.output.utf8), expected: request).preview
            guard let entry = proof.entries.first, entry.disposition == "review_available",
                  entry.attempts == first.wire.attempts,
                  let deadline = entry.notBefore, Self.deadline(deadline) == Self.deadline(first.wire.notBefore),
                  Self.deadline(deadline) != nil else { throw CollaborationDeliveryRetryPlan.RetryError.invalidContract }
            let final = try await rebuild(selection.operationID)
            guard isCurrent(token) else { return }
            guard matches(final, selection), final.rawJSON == first.rawJSON else {
                throw CollaborationDeliveryRetryPlan.RetryError.invalidContract
            }
            plan = final
        } catch {
            if isCurrent(token) { self.error = Self.capturedReviewFailure }
        }
    }

    private func rebuild(_ operationID: String) async throws -> CollaborationDeliveryRetryPlan {
        let request: [String: Any] = ["schema_version": 1, "operation_id": operationID]
        let input = try JSONSerialization.data(withJSONObject: request, options: [.sortedKeys])
        let result = await runner(["sync", "collaboration", "--preview-delivery-retry", "-", "--json"], String(decoding: input, as: UTF8.self))
        guard result.ok else { throw CollaborationDeliveryRetryPlan.RetryError.invalidContract }
        return try CollaborationDeliveryRetryPlan(response: result.output)
    }

    private func matches(_ reviewed: CollaborationDeliveryRetryPlan, _ selected: CollaborationRecoveryRetrySelection) -> Bool {
        let wire = reviewed.wire
        return wire.request.operationID == selected.operationID && wire.bindingID == selected.bindingID
            && wire.sourceRevision == selected.localRevision && wire.previewDigest == selected.previewDigest
            && wire.reviewDigest == selected.reviewDigest && wire.state == "retry"
            && wire.evidenceDigest.map { CollaborationDeliveryRetryPlan.isDigest($0, prefixed: false) } == true
    }

    private static func deadline(_ value: String) -> Date? {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let date = formatter.date(from: value) { return date }
        formatter.formatOptions = [.withInternetDateTime]
        return formatter.date(from: value)
    }

    private func isCurrent(_ token: UInt64) -> Bool { generation == token && !Task.isCancelled }

    func cancel(generation expected: UInt64? = nil) {
        guard expected == nil || expected == generation else { return }
        generation &+= 1
        plan = nil; error = nil; working = false
    }

    /// The captured preview, approval and receipt must all still belong to
    /// this open selection before the inbox may refresh.
    @discardableResult
    func apply(_ review: Presentation, capturedPreview: CollaborationRecoveryRetryPreviewModel,
               captureGeneration: UInt64, onConfirmed: @MainActor () async -> Void) async -> Bool {
        guard capturedPreview.generation == captureGeneration else { return false }
        guard await apply(reviewID: review.plan.id, generation: review.generation),
              capturedPreview.consume(generation: captureGeneration) else { return false }
        await onConfirmed()
        return true
    }

    func apply(reviewID: String? = nil, generation approvedGeneration: UInt64? = nil) async -> Bool {
        guard !working, let reviewed = plan,
              reviewID == nil || reviewed.id == reviewID,
              approvedGeneration == nil || generation == approvedGeneration else { return false }
        let token = generation
        working = true; error = nil
        defer { if generation == token { working = false } }
        let result = await runner(["sync", "collaboration", "--apply-delivery-retry", "-", "--approve-digest", reviewed.id, "--json"], reviewed.rawJSON)
        guard isCurrent(token), plan?.id == reviewed.id else { return false }
        guard result.ok else {
            error = Self.applyFailure
            return false
        }
        guard let data = result.output.data(using: .utf8),
              let version = try? JSONDecoder().decode(CollaborationContractVersion.self, from: data), version.schemaVersion == 1,
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any], root["action"] as? String == "apply",
              let retry = root["delivery_retry"] as? [String: Any],
              let retryData = try? JSONSerialization.data(withJSONObject: retry),
              let retryVersion = try? JSONDecoder().decode(CollaborationContractVersion.self, from: retryData), retryVersion.schemaVersion == 1,
              retry["retry_digest"] as? String == reviewed.id,
              let delivery = retry["delivery"] as? [String: Any],
              let deliveryData = try? JSONSerialization.data(withJSONObject: delivery),
              let deliveryVersion = try? JSONDecoder().decode(CollaborationContractVersion.self, from: deliveryData), deliveryVersion.schemaVersion == 1,
              delivery["operation_id"] as? String == reviewed.wire.request.operationID,
              delivery["binding_id"] as? String == reviewed.wire.bindingID,
              delivery["preview_digest"] as? String == reviewed.wire.previewDigest,
              delivery["review_digest"] as? String == reviewed.wire.reviewDigest,
              delivery["state"] as? String == "done",
              let creation = try? JSONDecoder().decode(RetryCreation.self, from: deliveryData), !creation.created,
              let remoteID = delivery["remote_id"] as? String, !remoteID.isEmpty,
              let remoteRevision = delivery["remote_revision"] as? String, !remoteRevision.isEmpty else {
            error = Self.receiptFailure
            return false
        }
        plan = nil
        return true
    }
}

struct CollaborationDeliveryRetrySheet: View {
    let plan: CollaborationDeliveryRetryPlan
    let working: Bool
    let error: String?
    let close: () -> Void
    let apply: () -> Void

    private func field(_ value: String, limit: Int = 128) -> String {
        let (text, clipped) = CollaborationOperationEvidence.escaped(value, limit: limit)
        return text + (clipped ? "… [bounded]" : "")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Review original delivery").font(.headline)
            Text("Local Markdown · \(plan.wire.operation.capitalized) · \(plan.wire.attempts) prior \(plan.wire.attempts == 1 ? "attempt" : "attempts")")
                .font(.subheadline.weight(.semibold))
            Text("Account: \(field(plan.wire.account)) · Profile: \(field(plan.wire.profile))").font(.caption)
            Text("Audience: \(plan.wire.visibility.capitalized) · Original privacy: \(plan.wire.originalPrivacyMode.capitalized) · No provider network")
                .font(.caption).foregroundStyle(.secondary)
            Text("Folder: \(field(plan.wire.destination, limit: 256))").font(.caption.monospaced()).fixedSize(horizontal: false, vertical: true)
            Text("Source: \(field(plan.wire.sourceID)) · Revision: \(field(plan.wire.sourceRevision))").font(.caption.monospaced())
            Text("Not before: \(plan.wire.notBefore.hasPrefix("0001-") ? "Ready if the original lease is available" : plan.wire.notBefore)").font(.caption.monospaced())
            Text("Original approved fields · Redacted display").font(.caption.weight(.semibold))
            DecoratedDocView(text: NSAttributedString(string: plan.wire.text, attributes: [
                .font: NSFont.systemFont(ofSize: 12), .foregroundColor: NSColor.labelColor]))
                .frame(height: 150)
            Text(field(plan.wire.effect, limit: 512)).font(.caption).foregroundStyle(.secondary)
            if plan.wire.displayTruncated {
                Text("Display is redacted and limited to 16,000 characters. The exact review binds the complete original payload; cancel if you need more evidence.")
                    .font(.caption).foregroundStyle(.orange)
            }
            if let error { Text(error).font(.caption).foregroundStyle(.red).fixedSize(horizontal: false, vertical: true) }
            if working {
                Text("Closing this review does not cancel a submitted delivery. Refresh Sync Activity for its outcome.")
                    .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("collaboration.delivery-retry.submitted-disclosure")
            }
            HStack {
                Button(working ? "Close review" : "Cancel", action: close).keyboardShortcut(.cancelAction)
                    .accessibilityIdentifier("collaboration.delivery-retry.cancel")
                Spacer()
                if working { ProgressView().controlSize(.small) }
                Button("Retry original delivery", action: apply).buttonStyle(.borderedProminent).disabled(working)
                    .accessibilityIdentifier("collaboration.delivery-retry.apply")
            }
        }
        .padding(18).frame(width: 600).textSelection(.enabled)
    }
}

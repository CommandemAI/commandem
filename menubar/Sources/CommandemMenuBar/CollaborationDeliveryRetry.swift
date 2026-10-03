import AppKit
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
        let text: String
        let displayTruncated: Bool
        let effect: String
        let digest: String
        enum CodingKeys: String, CodingKey {
            case schemaVersion = "schema_version", bindingID = "binding_id", sourceID = "source_id"
            case sourceRevision = "source_revision", notBefore = "not_before", previewDigest = "preview_digest"
            case reviewDigest = "review_digest", displayTruncated = "display_truncated"
            case originalPrivacyMode = "original_privacy_mode"
            case request, account, profile, visibility, destination, operation, state, attempts, text, effect, digest
        }
    }
    let wire: Wire
    let rawJSON: String
    var id: String { wire.digest }

    init(response: String) throws {
        let data = Data(response.utf8)
        guard try JSONDecoder().decode(CollaborationContractVersion.self, from: data).schemaVersion == 1,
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
    @Published var plan: CollaborationDeliveryRetryPlan?
    @Published private(set) var working = false
    @Published private(set) var error: String?
    let commandemPath: String
    private let runner: CollaborationResolutionRunner

    init(commandemPath: String, runner: CollaborationResolutionRunner? = nil) {
        self.commandemPath = commandemPath
        self.runner = runner ?? { args, input in
            await CommandemExec.capture(commandemPath: commandemPath, args, stdin: input)
        }
    }

    func preview(operationID: String) async {
        guard !working, !operationID.isEmpty else { return }
        working = true; error = nil; plan = nil
        defer { working = false }
        let request: [String: Any] = ["schema_version": 1, "operation_id": operationID]
        guard let data = try? JSONSerialization.data(withJSONObject: request, options: [.sortedKeys]) else { return }
        let result = await runner(["sync", "collaboration", "--preview-delivery-retry", "-", "--json"], String(decoding: data, as: UTF8.self))
        guard result.ok else {
            error = result.stderr.isEmpty ? "Recovery preview failed. No delivery was attempted. Update the CLI or refresh Sync Activity." : String(result.stderr.prefix(2000))
            return
        }
        do {
            let reviewed = try CollaborationDeliveryRetryPlan(response: result.output)
            guard reviewed.wire.request.operationID == operationID else { throw CollaborationDeliveryRetryPlan.RetryError.invalidContract }
            plan = reviewed
        } catch { self.error = "The retry review did not match this operation. No delivery was attempted." }
    }

    func apply() async -> Bool {
        guard !working, let reviewed = plan else { return false }
        working = true; error = nil
        defer { working = false }
        let result = await runner(["sync", "collaboration", "--apply-delivery-retry", "-", "--approve-digest", reviewed.id, "--json"], reviewed.rawJSON)
        guard result.ok else {
            error = result.stderr.isEmpty ? "Delivery was not confirmed. The original operation remains in Sync Activity; refresh and review again." : String(result.stderr.prefix(2000))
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
            error = "The receipt did not confirm this original delivery. Refresh Sync Activity before reviewing again."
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

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Review original delivery").font(.headline)
            Text("Local Markdown · \(plan.wire.operation.capitalized) · \(plan.wire.attempts) prior \(plan.wire.attempts == 1 ? "attempt" : "attempts")")
                .font(.subheadline.weight(.semibold))
            Text("Account: \(plan.wire.account) · Profile: \(plan.wire.profile)").font(.caption)
            Text("Audience: \(plan.wire.visibility.capitalized) · Original privacy: \(plan.wire.originalPrivacyMode.capitalized) · No provider network")
                .font(.caption).foregroundStyle(.secondary)
            Text("Folder: \(plan.wire.destination)").font(.caption.monospaced()).fixedSize(horizontal: false, vertical: true)
            Text("Source: \(plan.wire.sourceID) · Revision: \(plan.wire.sourceRevision)").font(.caption.monospaced())
            Text("Not before: \(plan.wire.notBefore.hasPrefix("0001-") ? "Ready if the original lease is available" : plan.wire.notBefore)").font(.caption.monospaced())
            Text("Original approved fields · Redacted display").font(.caption.weight(.semibold))
            DecoratedDocView(text: NSAttributedString(string: plan.wire.text, attributes: [
                .font: NSFont.systemFont(ofSize: 12), .foregroundColor: NSColor.labelColor]))
                .frame(height: 150)
            Text(plan.wire.effect).font(.caption).foregroundStyle(.secondary)
            if plan.wire.displayTruncated {
                Text("Display is redacted and limited to 16,000 characters. The exact review binds the complete original payload; cancel if you need more evidence.")
                    .font(.caption).foregroundStyle(.orange)
            }
            if let error { Text(error).font(.caption).foregroundStyle(.red).fixedSize(horizontal: false, vertical: true) }
            HStack {
                Button("Cancel", action: close).keyboardShortcut(.cancelAction).disabled(working)
                Spacer()
                if working { ProgressView().controlSize(.small) }
                Button("Retry original delivery", action: apply).buttonStyle(.borderedProminent).disabled(working)
            }
        }
        .padding(18).frame(width: 600).textSelection(.enabled)
    }
}

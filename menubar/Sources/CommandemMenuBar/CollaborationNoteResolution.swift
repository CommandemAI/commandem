import AppKit
import SwiftUI

struct CollaborationNoteResolutionPlan: Identifiable {
    let id: String
    let rawJSON: String
    let choice: String
    let conflictID: String
    let documentID: String
    let localRevision: String
    let remoteRevision: String
    let localText: String
    let remoteText: String
    let truncated: Bool
    let effect: String

    init(response: String) throws {
        let document = try DestinationSetupJSON(response, payloadKey: "note_resolution_plan", action: "preview")
        try DestinationSetupJSON.members(document.payload, required: ["schema_version", "request", "binding_id", "document_id", "local_revision", "remote_revision", "evidence_digest", "local_text", "remote_text", "display_truncated", "effect", "digest"])
        let request = try DestinationSetupJSON.object(document.payload["request"])
        try DestinationSetupJSON.members(request, required: ["schema_version", "conflict_id", "choice"], optional: ["privacy_mode"])
        let wire = try JSONDecoder().decode(Wire.self, from: Data(document.rawPayload.utf8))
        guard wire.schemaVersion == 1, wire.request.schemaVersion == 1,
              ["keep_local", "use_remote"].contains(wire.request.choice),
              !wire.request.conflictID.isEmpty, !wire.bindingID.isEmpty,
              !wire.documentID.isEmpty, !wire.localRevision.isEmpty, !wire.remoteRevision.isEmpty,
              Self.validDigest(wire.digest), Self.validDigest(wire.evidenceDigest),
              wire.localText.utf8.count <= 64000, wire.remoteText.utf8.count <= 64000
        else { throw ResolutionError.invalidPreview }
        id = wire.digest
        rawJSON = document.rawPayload
        choice = wire.request.choice
        conflictID = wire.request.conflictID
        documentID = wire.documentID
        localRevision = wire.localRevision
        remoteRevision = wire.remoteRevision
        localText = wire.localText
        remoteText = wire.remoteText
        truncated = wire.displayTruncated
        effect = wire.effect
    }

    private static func validDigest(_ value: String) -> Bool {
        value.count == 64 && value.allSatisfy { "0123456789abcdef".contains($0) }
    }

    private struct Request: Decodable {
        let schemaVersion: Int
        let conflictID: String
        let choice: String
        let privacyMode: String?
        enum CodingKeys: String, CodingKey {
            case schemaVersion = "schema_version", conflictID = "conflict_id", choice
            case privacyMode = "privacy_mode"
        }
    }

    private struct Wire: Decodable {
        let schemaVersion: Int
        let request: Request
        let bindingID: String
        let documentID: String
        let localRevision: String
        let remoteRevision: String
        let evidenceDigest: String
        let localText: String
        let remoteText: String
        let displayTruncated: Bool
        let effect: String
        let digest: String
        enum CodingKeys: String, CodingKey {
            case schemaVersion = "schema_version", request, bindingID = "binding_id", documentID = "document_id"
            case localRevision = "local_revision", remoteRevision = "remote_revision", evidenceDigest = "evidence_digest"
            case localText = "local_text", remoteText = "remote_text", displayTruncated = "display_truncated", effect, digest
        }
    }

    enum ResolutionError: Error { case invalidPreview }
}

typealias CollaborationResolutionRunner = @Sendable ([String], String) async -> CommandemExec.Result

@MainActor
final class CollaborationNoteResolutionModel: ObservableObject {
    @Published var plan: CollaborationNoteResolutionPlan?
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

    func preview(conflictID: String, choice: String) async {
        guard !working, ["keep_local", "use_remote"].contains(choice) else { return }
        working = true; error = nil
        defer { working = false }
        let request: [String: Any] = ["schema_version": 1, "conflict_id": conflictID, "choice": choice]
        guard let data = try? JSONSerialization.data(withJSONObject: request, options: [.sortedKeys]),
              let input = String(data: data, encoding: .utf8) else { return }
        let result = await runner(["sync", "collaboration", "--preview-note-resolution", "-", "--json"], input)
        guard result.ok else {
            error = "Could not prepare the Note choice. Refresh Sync Activity and use a CLI with Note resolution support. Nothing was selected."
            return
        }
        do {
            let reviewed = try CollaborationNoteResolutionPlan(response: result.output)
            guard reviewed.choice == choice, reviewed.conflictID == conflictID else {
                error = "The Note review named a different conflict or choice. No resolution was applied."
                return
            }
            plan = reviewed
        }
        catch { self.error = "The Note review contract did not match. No resolution was applied." }
    }

    func apply() async -> Bool {
        guard !working, let reviewed = plan else { return false }
        working = true; error = nil
        defer { working = false }
        let result = await runner(["sync", "collaboration", "--apply-note-resolution", "-",
                                   "--approve-digest", reviewed.id, "--json"], reviewed.rawJSON)
        guard result.ok, Self.confirms(result.output, reviewed: reviewed) else {
            error = "Resolution was not confirmed. Both branches remain in the durable evidence; refresh before retrying. No external delivery was requested."
            return false
        }
        plan = nil
        return true
    }

    private static func confirms(_ response: String, reviewed: CollaborationNoteResolutionPlan) -> Bool {
        do {
            let document = try DestinationSetupJSON(response, payloadKey: "note_resolution", action: "apply")
            try DestinationSetupJSON.members(document.payload, required: ["review_digest", "choice", "result_revision", "resolved_at"])
            let receipt = try JSONDecoder().decode(Receipt.self, from: Data(document.rawPayload.utf8))
            return receipt.reviewDigest == reviewed.id && receipt.choice == reviewed.choice && !receipt.resultRevision.isEmpty
                && (reviewed.choice != "keep_local" || receipt.resultRevision.utf8.elementsEqual(reviewed.localRevision.utf8))
        }
        catch { return false }
    }

    private struct Receipt: Decodable {
        let reviewDigest: String
        let choice: String
        let resultRevision: String
        let resolvedAt: String
        enum CodingKeys: String, CodingKey {
            case reviewDigest = "review_digest", choice, resultRevision = "result_revision", resolvedAt = "resolved_at"
        }
    }
}

struct CollaborationNoteResolutionSheet: View {
    let plan: CollaborationNoteResolutionPlan
    let working: Bool
    let error: String?
    let close: () -> Void
    let apply: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Review Note conflict").font(.headline)
            Text(plan.choice == "keep_local" ? "Keep the local revision" : "Use the remote text as a new local revision")
                .font(.subheadline.weight(.semibold))
            Text("Note: \(plan.documentID)").font(.caption.monospaced())
            branch("Local · \(plan.localRevision)", plan.localText)
            branch("Remote · \(plan.remoteRevision)", plan.remoteText)
            Text(plan.effect).font(.caption).foregroundStyle(.secondary)
            if plan.truncated {
                Text("Display is truncated to 16,000 characters per branch. The exact review binds the full records; cancel if you need to inspect more before choosing.")
                    .font(.caption).foregroundStyle(.orange)
            }
            if let error { Text(error).font(.caption).foregroundStyle(.red) }
            HStack {
                Button("Cancel", action: close).keyboardShortcut(.cancelAction).disabled(working)
                Spacer()
                if working { ProgressView().controlSize(.small) }
                Button("Resolve locally", action: apply).buttonStyle(.borderedProminent).disabled(working)
            }
        }
        .padding(18).frame(width: 600)
    }

    private func branch(_ label: String, _ body: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label).font(.caption.weight(.semibold))
            // Native text hosting bounds layout work within the review.
            DecoratedDocView(text: NSAttributedString(string: body, attributes: [
                .font: NSFont.systemFont(ofSize: 12), .foregroundColor: NSColor.labelColor]))
                .frame(height: 120)
        }
    }
}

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
        guard let data = response.data(using: .utf8),
              let envelope = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              envelope["schema_version"] as? Int == 1,
              envelope["action"] as? String == "preview",
              let plan = envelope["note_resolution_plan"] as? [String: Any],
              plan["schema_version"] as? Int == 1,
              let request = plan["request"] as? [String: Any],
              let choice = request["choice"] as? String,
              let conflictID = request["conflict_id"] as? String, !conflictID.isEmpty,
              ["keep_local", "use_remote"].contains(choice),
              let digest = plan["digest"] as? String, digest.count == 64,
              digest.allSatisfy({ "0123456789abcdef".contains($0) }),
              let documentID = plan["document_id"] as? String, !documentID.isEmpty,
              let localRevision = plan["local_revision"] as? String, !localRevision.isEmpty,
              let remoteRevision = plan["remote_revision"] as? String, !remoteRevision.isEmpty,
              let localText = plan["local_text"] as? String,
              let remoteText = plan["remote_text"] as? String,
              localText.utf8.count <= 64000, remoteText.utf8.count <= 64000,
              let truncated = plan["display_truncated"] as? Bool,
              let effect = plan["effect"] as? String,
              let raw = String(data: try JSONSerialization.data(withJSONObject: plan, options: [.sortedKeys]), encoding: .utf8)
        else { throw ResolutionError.invalidPreview }
        self.id = digest
        rawJSON = raw
        self.choice = choice
        self.conflictID = conflictID
        self.documentID = documentID
        self.localRevision = localRevision
        self.remoteRevision = remoteRevision
        self.localText = localText
        self.remoteText = remoteText
        self.truncated = truncated
        self.effect = effect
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
        guard result.ok, let data = result.output.data(using: .utf8),
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              root["schema_version"] as? Int == 1, root["action"] as? String == "apply",
              let receipt = root["note_resolution"] as? [String: Any],
              receipt["review_digest"] as? String == reviewed.id,
              receipt["choice"] as? String == reviewed.choice,
              let revision = receipt["result_revision"] as? String, !revision.isEmpty,
              receipt["resolved_at"] as? String != nil else {
            error = "Resolution was not confirmed. Both branches remain in the durable evidence; refresh before retrying. No external delivery was requested."
            return false
        }
        plan = nil
        return true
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

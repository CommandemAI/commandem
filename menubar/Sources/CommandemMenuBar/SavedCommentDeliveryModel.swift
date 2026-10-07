import CollaborationSyncContract
import Combine
import Foundation

enum SavedCommentDeliveryPhase: Equatable {
    case idle, catalog, preview, apply
}

/// Coordinates a review of one exact stored Comment. The CLI owns source
/// capture, mapping, privacy decisions and durable delivery. A UUID retires
/// old reviews even when the visible selection changes A, B, then A again.
@MainActor
final class SavedCommentDeliveryModel: ObservableObject {
    @Published private(set) var selection: SavedCommentDeliverySelection
    @Published private(set) var choices: [SavedCommentDeliveryChoice] = []
    @Published private(set) var selectedChoiceID: UUID?
    @Published private(set) var plan: SavedCommentDeliveryPlan?
    @Published private(set) var result: SavedCommentDeliveryResult?
    @Published private(set) var working = false
    @Published private(set) var phase: SavedCommentDeliveryPhase = .idle
    @Published private(set) var error: String?
    @Published private(set) var unconfirmed = false

    private let commandemPath: String
    private let runner: LocalCommentSyncRunner
    private var generation = UUID()
    private var reviewedGeneration: UUID?
    private var activeOperation: UUID?

    init(selection: SavedCommentDeliverySelection, commandemPath: String,
         runner: LocalCommentSyncRunner? = nil) {
        self.selection = selection
        self.commandemPath = commandemPath
        self.runner = runner ?? { arguments, input in
            await CommandemExec.capture(commandemPath: commandemPath, arguments,
                                        stdin: input, timeout: 30)
        }
    }

    var selectedChoice: SavedCommentDeliveryChoice? {
        choices.first { $0.id == selectedChoiceID }
    }

    /// A retained uncertain plan may remain readable after its approval was
    /// retired. The sheet must distinguish that evidence from an active review.
    var reviewActive: Bool {
        plan != nil && reviewedGeneration == generation && result == nil
    }

    func update(selection: SavedCommentDeliverySelection) {
        guard phase != .apply, !unconfirmed, self.selection != selection else { return }
        invalidate()
        self.selection = selection
        choices = []
        selectedChoiceID = nil
    }

    func select(choiceID: UUID?) {
        guard phase != .apply, !unconfirmed, selectedChoiceID != choiceID else { return }
        invalidate()
        selectedChoiceID = choices.contains { $0.id == choiceID } ? choiceID : nil
    }

    /// Closing or changing any review input retires permission. An in-flight
    /// apply is not cancelled at the backend and must remain visibly uncertain.
    func invalidate() {
        generation = UUID()
        reviewedGeneration = nil
        result = nil
        if phase == .apply || unconfirmed {
            unconfirmed = true
            error = Self.uncertainMessage
        } else {
            plan = nil
            error = nil
            activeOperation = nil
            working = false
            phase = .idle
        }
    }

    func cancel() { invalidate() }

    func loadCatalog(privacyMode: String) async {
        guard !working, !unconfirmed else { return }
        invalidate()
        choices = []
        selectedChoiceID = nil
        guard available(privacyMode: privacyMode) else { return }
        let token = generation
        let operation = begin(.catalog)
        let response = await runner(["sync", "collaboration", "--json"], nil)
        defer { finish(operation) }
        guard token == generation, !Task.isCancelled else { return }
        guard response.ok else {
            error = "Saved destinations could not be read. Check the connected CLI and try again."
            return
        }
        do {
            guard response.output.utf8.count <= 12 * 1024 * 1024,
                  let snapshot = try CollaborationSyncEnvelope.decode(
                    Data(response.output.utf8)).collaborationSync else {
                throw CatalogError.invalid
            }
            choices = SavedCommentDeliveryChoice.choices(
                records: snapshot.bindings, project: selection.target.project)
            if choices.isEmpty {
                error = "No unambiguous saved local Markdown destination is available for this project."
            }
        } catch {
            self.error = "The saved destination catalog is unsupported or incomplete. Update the CLI and try again."
        }
    }

    func preview(privacyMode: String, acknowledged: Bool, privateSyncEnabled: Bool) async {
        guard !working, !unconfirmed else { return }
        invalidate()
        guard available(privacyMode: privacyMode) else { return }
        guard let choice = selectedChoice else {
            error = "Choose a saved destination before reviewing this Comment."
            return
        }
        let request = SavedCommentDeliveryRequest(selection: selection, choice: choice,
            privacyMode: privacyMode, acknowledged: acknowledged,
            privateSyncEnabled: privateSyncEnabled)
        let input: String
        do { input = try request.json() }
        catch {
            self.error = "The stored Comment selector or saved destination is incomplete. Review the source again."
            return
        }
        let token = generation
        let operation = begin(.preview)
        let response = await runner(["sync", "collaboration",
            "--preview-native-local-markdown-comment-delivery", "-", "--json"], input)
        defer { finish(operation) }
        guard token == generation, !Task.isCancelled else { return }
        guard response.ok else {
            error = "Comment preview failed. Check the stored revision, destination and privacy settings, then review again."
            return
        }
        do {
            plan = try SavedCommentDeliveryPlan(response: response.output, expected: request)
            reviewedGeneration = token
        } catch {
            self.error = "The Comment review did not match the captured source, destination or privacy settings. Review again."
        }
    }

    /// Calling this method is the explicit approval. The reviewed raw plan and
    /// outer delivery digest are the only apply input, including every retry.
    func apply(privacyMode: String, acknowledged: Bool, privateSyncEnabled: Bool) async -> Bool {
        guard !working, result == nil, let reviewed = plan,
              reviewedGeneration == generation else { return false }
        guard available(privacyMode: privacyMode) else {
            let refusal = error
            invalidate()
            if !unconfirmed { error = refusal }
            return false
        }
        guard let choice = selectedChoice else { return false }
        let current = SavedCommentDeliveryRequest(selection: selection, choice: choice,
            privacyMode: privacyMode, acknowledged: acknowledged,
            privateSyncEnabled: privateSyncEnabled)
        guard current == reviewed.submittedRequest else {
            invalidate()
            error = unconfirmed ? Self.uncertainMessage
                : "The selection or privacy settings changed. Review this Comment again before approving."
            return false
        }
        guard reviewed.allowed, acknowledged else {
            error = "Delivery is blocked by this review. Check the acknowledgement and privacy settings."
            return false
        }
        let token = generation
        let operation = begin(.apply)
        error = nil
        // A subprocess failure or lost/malformed reply cannot prove that the
        // durable writer did nothing. Preserve its exact operation for retry.
        unconfirmed = true
        let response = await runner(["sync", "collaboration",
            "--apply-saved-local-markdown-comment-delivery", "-",
            "--approve-digest", reviewed.approvalDigest, "--json"], reviewed.rawPlan)
        defer { finish(operation) }
        guard token == generation, !Task.isCancelled else {
            if token == generation { invalidate() }
            error = Self.uncertainMessage
            return false
        }
        guard response.ok else {
            error = Self.uncertainMessage
            return false
        }
        do {
            result = try SavedCommentDeliveryResult(response: response.output, plan: reviewed)
            unconfirmed = false
            reviewedGeneration = nil
            return true
        } catch {
            self.error = Self.uncertainMessage
            return false
        }
    }

    private func available(privacyMode: String) -> Bool {
        guard privacyMode == "standard" || privacyMode == "strict" else {
            error = privacyMode == "incognito"
                ? "Incognito refuses saved Comment delivery and destination reads."
                : "This privacy mode is unsupported. Choose a supported mode before reviewing."
            return false
        }
        guard !commandemPath.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            error = "Saved Comment delivery requires a connected Commandem CLI."
            return false
        }
        return true
    }

    private func begin(_ phase: SavedCommentDeliveryPhase) -> UUID {
        let operation = UUID()
        activeOperation = operation
        self.phase = phase
        working = true
        return operation
    }

    private func finish(_ operation: UUID) {
        guard activeOperation == operation else { return }
        activeOperation = nil
        working = false
        phase = .idle
    }

    private enum CatalogError: Error { case invalid }
    private static let uncertainMessage = "Delivery was not confirmed and may already be durable. Retry only this exact reviewed operation, or inspect Sync Activity before starting a new review. Closing does not undo delivery."
}

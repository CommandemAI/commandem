import Combine
import Foundation

@MainActor
protocol MobileOwnerStepsServing: AnyObject {
    func ownerSteps() async throws -> OwnerStepsResponse
    func answerOwnerStep(_ step: OwnerStep, optionIndex: Int) async throws -> OwnerStepActionResult
    func markOwnerStepDone(id: String) async throws -> OwnerStepActionResult
}

extension CommandemAPI: MobileOwnerStepsServing {}

/// The "Your steps" list on Needs you. It keeps the server's order (oldest
/// first, the same `next_id` the Mac queue uses) and decides nothing else: an
/// answer is an option index plus the hash the phone read, so a changed option
/// list comes back as a 409 and the model reloads the step instead of retrying.
@MainActor
final class MobileOwnerStepsModel: ObservableObject {
    @Published private(set) var steps: [OwnerStep] = []
    /// Step ids answered or closed this session, shown as "Answered" until the next read drops them.
    @Published private(set) var answered: [String: String] = [:]
    @Published private(set) var inFlight: Set<String> = []
    /// Per-step notice: the server's refusal text, or "options changed".
    @Published private(set) var notices: [String: String] = [:]
    /// Why the last read failed, with the previous steps kept on screen.
    @Published private(set) var loadError: String?
    @Published private(set) var loaded = false

    /// Steps still waiting on the owner; feeds the Needs you badge.
    var pendingCount: Int { steps.filter { answered[$0.id] == nil && !$0.isAnswered }.count }

    func reset() {
        steps = []; answered = [:]; inFlight = []; notices = [:]; loadError = nil; loaded = false
    }

    func refresh(_ service: any MobileOwnerStepsServing) async {
        do {
            let response = try await service.ownerSteps()
            guard !Task.isCancelled else { return }
            steps = response.steps
            let open = Set(steps.map(\.id))
            answered = answered.filter { open.contains($0.key) }
            notices = notices.filter { open.contains($0.key) }
            loadError = nil
            loaded = true
        } catch {
            guard !Task.isCancelled, !(error is CancellationError) else { return }
            // A 404 is an older Mac without the steps route: show nothing, not a failure.
            if case APIError.status(404) = error { steps = []; loadError = nil; loaded = true; return }
            loadError = Self.words(for: error)
        }
    }

    func answer(_ step: OwnerStep, optionIndex: Int, service: any MobileOwnerStepsServing) async {
        guard !inFlight.contains(step.id), step.options.indices.contains(optionIndex - 1) else { return }
        inFlight.insert(step.id); notices[step.id] = nil
        defer { inFlight.remove(step.id) }
        do {
            _ = try await service.answerOwnerStep(step, optionIndex: optionIndex)
            answered[step.id] = "Answered: \(step.options[optionIndex - 1])"
        } catch OwnerStepError.optionsChanged(let message) {
            notices[step.id] = message
            await refresh(service)
        } catch {
            notices[step.id] = Self.words(for: error)
        }
    }

    func done(_ step: OwnerStep, service: any MobileOwnerStepsServing) async {
        guard !inFlight.contains(step.id) else { return }
        inFlight.insert(step.id); notices[step.id] = nil
        defer { inFlight.remove(step.id) }
        do {
            _ = try await service.markOwnerStepDone(id: step.id)
            answered[step.id] = "Done"
        } catch {
            notices[step.id] = Self.words(for: error)
        }
    }

    /// A refusal carries the server's own message; anything else uses the shared plain words.
    private static func words(for error: Error) -> String {
        if let refusal = error as? OwnerStepError { return refusal.errorDescription ?? MobileReadFailure.words["unknown"]! }
        return MobileReadFailure.reason(for: error)
    }
}

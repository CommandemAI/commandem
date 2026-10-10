import Foundation
import SwiftUI

/// One request's measured generation evidence, including backward-compatible
/// unknowns. A model's response length is not a token count or billing receipt.
struct ReplyGenerationEvidence: Decodable, Equatable {
    var generationPath: String = "unknown"
    var scorer: String?
    var elapsedMS: Int64?
    var tokensKnown = false
    var costKnown = false
    var inputTokens: Int64?
    var outputTokens: Int64?
    var costMicros: Int64?

    enum CodingKeys: String, CodingKey {
        case generationPath = "generation_path", scorer
        case elapsedMS = "elapsed_ms", tokensKnown = "tokens_known"
        case costKnown = "cost_known", inputTokens = "input_tokens"
        case outputTokens = "output_tokens", costMicros = "cost_micros"
    }
}

extension ReplyGenerationEvidence {
    init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        self.init(generationPath: try values.decodeIfPresent(String.self, forKey: .generationPath) ?? "unknown",
                  scorer: try values.decodeIfPresent(String.self, forKey: .scorer),
                  elapsedMS: try values.decodeIfPresent(Int64.self, forKey: .elapsedMS),
                  tokensKnown: try values.decodeIfPresent(Bool.self, forKey: .tokensKnown) ?? false,
                  costKnown: try values.decodeIfPresent(Bool.self, forKey: .costKnown) ?? false,
                  inputTokens: try values.decodeIfPresent(Int64.self, forKey: .inputTokens),
                  outputTokens: try values.decodeIfPresent(Int64.self, forKey: .outputTokens),
                  costMicros: try values.decodeIfPresent(Int64.self, forKey: .costMicros))
    }
}

/// Additional recommendation identities share ONE transient composer draft.
/// This contains no text, account, source transcript, or second outcome store.
struct SuggestionAttribution: Equatable {
    let impressionID: String
    let suggestionID: String
    let family: String
    let generationPath: String
    let source: String
    let rank: Int
}

struct SuggestionProducerContext: Equatable {
    let project: String
    let provider: String
    let account: String
    let model: String
    let privacy: PrivacyMode
}

/// Created at the real request seam, never during body evaluation. Request and
/// candidate identities survive rendering, selection, and the existing seed.
@MainActor
final class SuggestionProducerEvidence {
    let id = UUID().uuidString.lowercased()
    let family: String
    let context: SuggestionProducerContext
    private let source: String
    private let started = ContinuousClock.now
    private var generation: ReplyGenerationEvidence
    private(set) var candidateIDs: [String] = []
    private var finished = false
    private var seen: Set<String> = []

    init(family: String, context: SuggestionProducerContext, path: String,
         source: String, scorer: String) {
        self.family = family
        self.context = context
        self.source = source
        generation = ReplyGenerationEvidence(generationPath: path, scorer: scorer)
        if path == "deterministic" {
            generation.tokensKnown = true
            generation.costKnown = true
            generation.inputTokens = 0
            generation.outputTokens = 0
            generation.costMicros = 0
        }
        record("eligible")
    }

    static func modelEffortEvidence(_ context: SuggestionProducerContext) -> SuggestionProducerEvidence {
        .init(family: "model_effort", context: context, path: "deterministic",
              source: "complexity_estimate", scorer: "complexity_v1")
    }

    static func promptQualityEvidence(_ context: SuggestionProducerContext) -> SuggestionProducerEvidence {
        .init(family: "prompt_quality", context: context, path: "deterministic",
              source: "specificity_estimate", scorer: "specificity_v1")
    }

    func complete(candidateIDs: [String], generation upstream: ReplyGenerationEvidence? = nil,
                  failure: String? = nil) {
        guard !finished else { return }
        finished = true
        if let upstream { generation = upstream }
        // Native request latency is known even with an older CLI envelope.
        if generation.elapsedMS == nil { generation.elapsedMS = elapsedMS() }
        self.candidateIDs = failure == nil ? candidateIDs : []
        record("generated", outcome: failure == nil ? "completed" : "failed", failure: failure)
    }

    func completeModel(_ estimate: ComplexityEstimate, model: String, effort: String) -> ChatModelNudge.Suggestion? {
        let result = ChatModelNudge.decide(estimate: estimate, currentModel: model, currentEffort: effort)
        complete(candidateIDs: result == nil ? [] : [UUID().uuidString.lowercased()])
        return result
    }

    func completeQuality(_ estimate: SpecificityEstimate) -> ChatPromptQuality.Warning? {
        let result = ChatPromptQuality.warning(for: estimate)
        complete(candidateIDs: result == nil ? [] : [UUID().uuidString.lowercased()])
        return result
    }

    /// Called only after a continuously rendered view's cancellable 400ms task.
    func impressed(rank: Int = 1) { recordCandidate("impressed", rank: rank) }
    func dismissed(rank: Int = 1) { recordCandidate("dismissed", rank: rank) }

    func insert(text: String, rank: Int = 1, linked: SuggestionProducerEvidence? = nil) -> SuggestionSeed? {
        guard let attribution = attribution(rank: rank) else { return nil }
        recordCandidate("inserted", rank: rank)
        var extra: [SuggestionAttribution] = []
        if let linked, let other = linked.attribution(rank: 1) {
            linked.recordCandidate("inserted", rank: 1)
            extra = [other]
        }
        return SuggestionSeed(
            impressionID: attribution.impressionID, suggestionID: attribution.suggestionID,
            family: family, generationPath: attribution.generationPath, source: source,
            project: context.project, provider: context.provider, account: context.account,
            model: context.model, privacyMode: context.privacy, rank: rank, text: text,
            linkedAttributions: extra)
    }

    private func attribution(rank: Int) -> SuggestionAttribution? {
        guard rank > 0, rank <= candidateIDs.count else { return nil }
        return SuggestionAttribution(impressionID: id, suggestionID: candidateIDs[rank - 1],
                                     family: family, generationPath: generation.generationPath,
                                     source: source, rank: rank)
    }

    private func recordCandidate(_ stage: String, rank: Int) {
        guard attribution(rank: rank) != nil else { return }
        record(stage, rank: rank)
    }

    private func record(_ stage: String, rank: Int? = nil, outcome: String? = nil,
                        failure: String? = nil) {
        let key = stage + ":" + String(rank ?? 0)
        guard !context.project.isEmpty, seen.insert(key).inserted else { return }
        let candidate = rank.flatMap { attribution(rank: $0) }
        InteractionEventJournal.append(InteractionEventRecord(
            eventID: id, family: "suggestion", stage: stage, outcome: outcome,
            failureClass: failure, elapsedMS: stage == "eligible" ? nil : generation.elapsedMS,
            projectID: ChatSuggestionEvidence.projectToken(context.project),
            provider: context.provider.isEmpty ? nil : context.provider,
            accountID: context.account.isEmpty ? nil : context.account,
            model: context.model.isEmpty ? nil : context.model, surface: "chat", source: source,
            suggestionID: candidate?.suggestionID, impressionID: id,
            privacyMode: context.privacy.rawValue, suggestionFamily: family,
            generationPath: generation.generationPath, cacheState: "none",
            scorer: generation.scorer, scorerVersion: "v1", rank: rank,
            candidateCount: finished ? candidateIDs.count : nil,
            inputTokens: generation.tokensKnown ? generation.inputTokens : nil,
            outputTokens: generation.tokensKnown ? generation.outputTokens : nil,
            costMicros: generation.costKnown ? generation.costMicros : nil,
            tokensKnown: generation.tokensKnown, costKnown: generation.costKnown),
            incognito: context.privacy.usesEphemeralRetention)
    }

    private func elapsedMS() -> Int64 {
        let components = started.duration(to: .now).components
        return max(0, components.seconds * 1_000 + components.attoseconds / 1_000_000_000_000_000)
    }
}

extension View {
    /// SwiftUI cancels the task when this exact rendered candidate disappears.
    /// Request completion alone can never manufacture an impression.
    func suggestionImpression(_ evidence: SuggestionProducerEvidence?,
                              linked: SuggestionProducerEvidence? = nil) -> some View {
        task(id: evidence?.id) { @MainActor in
            guard let evidence else { return }
            do { try await Task.sleep(for: .milliseconds(400)) } catch { return }
            guard !Task.isCancelled else { return }
            evidence.impressed()
            linked?.impressed()
        }
    }
}

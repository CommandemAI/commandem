import Foundation
#if canImport(FoundationModels)
import FoundationModels
#endif

// FoundationModelSummarizer is the first on-device Foundation-Models feature: a
// private, free, no-network summarizer for render-side niceties (a one-line
// "what changed" from a diff, a chat title, a status gloss). It is deliberately
// scoped to DISPLAY text -- it must never feed attention policy or any state the
// Go core owns (that stays deterministic Go); it's the same carve-out that lets
// syntax highlighting + markdown rendering live Swift-side.
//
// Every entry point is gated on FoundationModelSupport (SDK + macOS 26 + the
// model's own availability) and returns nil rather than throwing, so a caller
// always has a clean fallback to the cloud/heuristic path. Safe to call on any
// macOS: the FM code is excluded at compile time without the SDK and skipped at
// runtime below macOS 26.
enum FoundationModelSummarizer {

    /// Summarize text on-device. Returns nil when FM is unavailable (caller
    /// falls back) or on any error -- never throws, never blocks policy.
    static func summarize(
        _ text: String,
        instruction: String = "Summarize this in one concise sentence, no preamble"
    ) async -> String? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty { return nil }
        #if canImport(FoundationModels)
        if #available(macOS 26, *), FoundationModelSupport.isAvailable {
            do {
                let session = LanguageModelSession()
                let response = try await session.respond(to: "\(instruction):\n\n\(trimmed)")
                let out = response.content.trimmingCharacters(in: .whitespacesAndNewlines)
                return out.isEmpty ? nil : out
            } catch {
                return nil // model busy / guardrail / any failure -> fall back
            }
        }
        #endif
        return nil
    }

    /// True when summarization will actually run on-device (else callers should
    /// not show the FM-powered affordance). Mirrors the support gate.
    static var isAvailable: Bool { FoundationModelSupport.isAvailable }
}

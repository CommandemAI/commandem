import SwiftUI

/// Specificity fields from `commandem complexity --json`. The classifier is in the
/// Go core so every client sees one calibrated decision; Swift only owns the
/// non-blocking presentation.
struct SpecificityEstimate: Decodable, Equatable {
    let vague: Bool
    let score: Int
    let reason: String

    enum CodingKeys: String, CodingKey {
        case vague
        case score = "specificity_score"
        case reason = "specificity_reason"
    }
}

enum ChatPromptQuality {
    struct Warning: Equatable {
        let score: Int
        let reason: String

        var message: String { "Add a little more detail — \(reason)" }
    }

    static func warning(for estimate: SpecificityEstimate) -> Warning? {
        guard estimate.vague, estimate.score > 0, !estimate.reason.isEmpty else { return nil }
        return Warning(score: estimate.score, reason: estimate.reason)
    }

    static func wordCount(_ text: String) -> Int {
        text.split(whereSeparator: { $0.isWhitespace || $0.isNewline }).count
    }

    // Avoid judging an unfinished first word while preserving the classifier's
    // important two-word cases such as "fix it".
    static let minimumWords = 2
}

/// A quiet review cue, not a gate: Send remains available and dismissing the
/// row has no side effect beyond this exact draft.
struct ChatPromptQualityChip: View {
    let warning: ChatPromptQuality.Warning
    let onDismiss: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "exclamationmark.bubble.fill")
                .font(.caption2)
                .foregroundStyle(StatusPalette.warn)
                .accessibilityHidden(true)
            Text(warning.message)
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.tail)
            Spacer(minLength: 6)
            Button(action: onDismiss) {
                Image(systemName: "xmark")
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
            }
            .buttonStyle(.borderless)
            .help("Dismiss for this draft")
            .accessibilityLabel("Dismiss prompt detail suggestion")
        }
        .padding(.horizontal, Space.md)
        .padding(.bottom, 3)
        .help(warning.message)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Review before sending: \(warning.reason)")
    }
}

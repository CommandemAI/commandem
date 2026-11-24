import SwiftUI

// ChatModelNudge: the pure decision logic + presentation for the composer's
// "cheaper model" nudge. The judgment (is this task simple?) is done by the
// Go core's FREE `commandem complexity --json "<draft>"` estimator; this file
// only (1) decodes that estimate, (2) decides -- deterministically, storm-
// safe, unit-tested -- whether it points at something STRICTLY CHEAPER than
// the user's CURRENT model/effort, and (3) renders a single quiet, dismissible
// chip. It never nudges UP.
//
// Weight order mirrors claude's tiers: haiku < sonnet < opus < fable-5, and
// effort low < medium < high < xhigh < max. "default" (let claude pick) is
// deliberately weight 0 -- treated as NOT heavier than any concrete hint, so a
// user who delegated the choice to claude is never second-guessed (claude's
// own auto-selection already scales down for simple prompts, and the CLI can't
// see which model it actually chose). Unknown values also weigh 0 (fail safe:
// never nudge on a value we don't understand). Consequence: the nudge targets
// users who made an EXPLICIT heavy choice (opus/fable, or high/xhigh/max);
// a default/default user is left alone.

// ComplexityEstimate decodes `commandem complexity --json "<draft>"`. FREE (no
// LLM). model_hint / effort_hint are empty for a `hard` tier (no downgrade
// offered) -- decode() treats an empty hint as "no suggestion on that axis".
struct ComplexityEstimate: Decodable, Equatable {
    let tier: String
    let score: Int
    let reason: String
    let modelHint: String
    let effortHint: String

    enum CodingKeys: String, CodingKey {
        case tier, score, reason
        case modelHint = "model_hint"
        case effortHint = "effort_hint"
    }
}

enum ChatModelNudge {
    // A concrete cheaper suggestion the chip renders. At least one of model /
    // effort is non-nil (guaranteed by decide()).
    struct Suggestion: Equatable {
        let model: String?   // e.g. "haiku" / "sonnet" (a ChatModelPrefs value)
        let effort: String?  // e.g. "low" / "medium" (a ChatEffortPrefs value)
        let tier: String     // the estimator's tier, for the lead phrase
    }

    // modelWeight orders the claude model tiers. "default" and any unknown
    // value weigh 0 so they are never treated as heavier than a concrete hint.
    static func modelWeight(_ m: String) -> Int {
        switch m {
        case "haiku": return 1
        case "sonnet": return 2
        case "opus": return 3
        case "claude-fable-5": return 4
        default: return 0 // "default" (claude picks) + unknown: never heavier
        }
    }

    // effortWeight orders the reasoning-effort tiers, same convention.
    static func effortWeight(_ e: String) -> Int {
        switch e {
        case "low": return 1
        case "medium": return 2
        case "high": return 3
        case "xhigh": return 4
        case "max": return 5
        default: return 0 // "default" + unknown: never heavier
        }
    }

    // couldNudge is the cheap pre-gate: with the current selection, is there
    // ANY room to go cheaper? (The lightest hints are haiku / low, weight 1.)
    // If not, the composer skips the subprocess entirely -- so a user already
    // on default/haiku AND default/low never even shells `commandem complexity`.
    static func couldNudge(currentModel: String, currentEffort: String) -> Bool {
        modelWeight(currentModel) > 1 || effortWeight(currentEffort) > 1
    }

    // decide is the whole policy: return a Suggestion ONLY when the estimate
    // points at something STRICTLY cheaper than the current selection, on
    // either axis. Hard tasks carry empty hints -> nil. Never nudges up.
    static func decide(estimate: ComplexityEstimate,
                       currentModel: String, currentEffort: String) -> Suggestion? {
        var model: String?
        if !estimate.modelHint.isEmpty,
           modelWeight(estimate.modelHint) < modelWeight(currentModel) {
            model = estimate.modelHint
        }
        var effort: String?
        if !estimate.effortHint.isEmpty,
           effortWeight(estimate.effortHint) < effortWeight(currentEffort) {
            effort = estimate.effortHint
        }
        guard model != nil || effort != nil else { return nil }
        return Suggestion(model: model, effort: effort, tier: estimate.tier)
    }

    // wordCount is the composer's fire gate: only estimate once the draft is a
    // real instruction (>= minWords), not a one- or two-word fragment.
    static func wordCount(_ s: String) -> Int {
        s.split(whereSeparator: { $0.isWhitespace || $0.isNewline }).count
    }
    static let minWords = 4
}

extension ChatModelNudge.Suggestion {
    // lead phrase, keyed to the estimator's tier.
    var lead: String {
        switch tier {
        case "trivial": return "This looks trivial"
        case "simple": return "This looks simple"
        case "moderate": return "This looks routine"
        default: return "A lighter setting would do"
        }
    }

    // Friendly, prose-cased model name (fable 5 -> "Fable 5"), or nil.
    private var modelName: String? {
        model.map { ChatModelPrefs.label($0).capitalized }
    }

    // message: the single quiet line shown in the chip.
    var message: String {
        switch (modelName, effort) {
        case let (m?, e?): return "\(lead). \(m) at \(e) effort would be faster."
        case let (m?, nil): return "\(lead). \(m) would be faster."
        case let (nil, e?): return "\(lead). The \(e) effort setting would be enough."
        default: return lead
        }
    }

    // buttonTitle: the inline switch action.
    var buttonTitle: String {
        switch (modelName, effort) {
        case let (m?, e?): return "Use \(m) · \(e)"
        case let (m?, nil): return "Use \(m)"
        case let (nil, e?): return "Use \(e) effort"
        default: return "Use lighter setting"
        }
    }

    // appliedNotice: the transient flash after the user taps the switch.
    var appliedNotice: String {
        switch (modelName, effort) {
        case let (m?, e?): return "Switched to \(m) · \(e) effort for this chat"
        case let (m?, nil): return "Switched to \(m) for this chat"
        case let (nil, e?): return "Switched to \(e) effort for this chat"
        default: return "Switched to a lighter setting"
        }
    }
}

// ChatModelNudgeChip is pure presentation: a single quiet line (wand glyph +
// message), an inline switch button, and a dismiss (x). No @State, no timer,
// no implicit animation -- it appears once when the pane publishes a
// Suggestion and reports taps back via the two closures.
struct ChatModelNudgeChip: View {
    let suggestion: ChatModelNudge.Suggestion
    let onUse: () -> Void
    let onDismiss: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "wand.and.stars")
                .font(.caption2)
                .foregroundStyle(StatusPalette.info)
            Text(suggestion.message)
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.tail)
            Spacer(minLength: 6)
            Button(suggestion.buttonTitle, action: onUse)
                .buttonStyle(.borderless)
                .font(.caption.weight(.medium))
                .foregroundStyle(StatusPalette.info)
                .help("Switch this chat to the lighter model/effort")
            Button(action: onDismiss) {
                Image(systemName: "xmark")
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
            }
            .buttonStyle(.borderless)
            .help("Dismiss (keeps your current model)")
            .accessibilityLabel("Dismiss model suggestion")
        }
        .padding(.horizontal, Space.md)
        .padding(.bottom, 3)
        .help(suggestion.message)
    }
}

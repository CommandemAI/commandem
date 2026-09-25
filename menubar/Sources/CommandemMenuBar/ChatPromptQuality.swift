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

/// Scope-aware policy for the local prompt review cue. A project override is
/// the most specific choice, followed by the selected provider Profile, then
/// the app-wide default. Optional overrides make "inherit" a real state rather
/// than copying today's parent value and silently drifting later.
enum ChatPromptQualityPrefs {
    static let globalKey = "commandem.chatPromptQuality"

    private static func profileKey(agent: String, account: String) -> String {
        // Length-prefix both user-controlled components so names containing
        // punctuation cannot alias another agent/account pair.
        "commandem.chatPromptQuality.profile.\(agent.utf8.count):\(agent).\(account.utf8.count):\(account)"
    }

    private static func projectKey(_ project: String) -> String {
        "commandem.chatPromptQuality.project.\(project)"
    }

    static func global(defaults: UserDefaults = .standard) -> Bool {
        defaults.object(forKey: globalKey) == nil ? true : defaults.bool(forKey: globalKey)
    }

    static func profileOverride(agent: String, account: String,
                                defaults: UserDefaults = .standard) -> Bool? {
        let key = profileKey(agent: agent, account: account)
        guard defaults.object(forKey: key) != nil else { return nil }
        return defaults.bool(forKey: key)
    }

    static func projectOverride(_ project: String,
                                defaults: UserDefaults = .standard) -> Bool? {
        let key = projectKey(project)
        guard defaults.object(forKey: key) != nil else { return nil }
        return defaults.bool(forKey: key)
    }

    static func effective(agent: String, account: String, project: String,
                          defaults: UserDefaults = .standard) -> Bool {
        projectOverride(project, defaults: defaults)
            ?? profileOverride(agent: agent, account: account, defaults: defaults)
            ?? global(defaults: defaults)
    }

    static func setProfile(_ enabled: Bool?, agent: String, account: String,
                           defaults: UserDefaults = .standard) {
        let key = profileKey(agent: agent, account: account)
        if let enabled { defaults.set(enabled, forKey: key) }
        else { defaults.removeObject(forKey: key) }
        NotificationCenter.default.post(name: .commandemPromptQualityChanged, object: nil)
    }

    static func setProject(_ enabled: Bool?, project: String,
                           defaults: UserDefaults = .standard) {
        let key = projectKey(project)
        if let enabled { defaults.set(enabled, forKey: key) }
        else { defaults.removeObject(forKey: key) }
        NotificationCenter.default.post(name: .commandemPromptQualityChanged, object: nil)
    }
}

extension Notification.Name {
    static let commandemPromptQualityChanged = Notification.Name("CommandemPromptQualityChanged")
}

enum ChatPromptQuality {
    struct Warning: Equatable {
        let score: Int
        let reason: String

        var message: String { "Add a little more detail — \(reason)" }
        var accessibilityLabel: String {
            "Review before sending: \(reason). Add details or dismiss this suggestion."
        }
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

    /// Deterministic, editable scaffolds rather than a hidden model call. The
    /// classifier's reason selects the missing-context shape; the user's draft
    /// stays first and byte-for-byte intact after trimming outer whitespace.
    static func improvedDraft(_ draft: String, warning: Warning) -> String {
        let scaffold: String
        switch warning.reason {
        case let reason where reason.contains("coding ask"):
            scaffold = """
            Context to add:
            - File or component:
            - Exact error or observed behavior:
            - Expected behavior:
            """
        case let reason where reason.contains("research ask"):
            scaffold = """
            Research question:
            Scope or constraints:
            Decision this should support:
            """
        case let reason where reason.contains("antecedent"):
            scaffold = """
            What “this” refers to:
            Expected outcome:
            """
        default:
            scaffold = """
            Relevant context:
            Expected outcome:
            """
        }
        return draft.trimmingCharacters(in: .whitespacesAndNewlines)
            + "\n\n" + scaffold
    }
}

/// A quiet review cue, not a gate: Send remains available and dismissing the
/// row has no side effect beyond this exact draft.
struct ChatPromptQualityChip: View {
    let warning: ChatPromptQuality.Warning
    let project: String
    let profile: String
    let onImprove: () -> Void
    let onDismiss: () -> Void
    let onDisableProject: () -> Void
    let onDisableProfile: () -> Void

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
            Button("Add details", action: onImprove)
                .buttonStyle(.borderless)
                .font(.caption.weight(.medium))
                .foregroundStyle(StatusPalette.warn)
                .help("Add an editable context checklist to this draft")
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
        .contextMenu {
            Button("Dismiss for this draft", action: onDismiss)
            Divider()
            Button("Turn off for \(project)", action: onDisableProject)
            Button("Turn off for Profile \(profile)", action: onDisableProfile)
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(warning.accessibilityLabel)
    }
}

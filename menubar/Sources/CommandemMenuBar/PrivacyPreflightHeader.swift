import AppKit
import SwiftUI

/// The production privacy chip, isolated so native controls can observe the
/// same label, menu and warning rendering without launching a chat.
struct PrivacyPreflightHeader: View {
    let status: PrivacyPreflight
    let mode: PrivacyMode
    let agent: String
    let busy: Bool
    /// Composer redesign narrow-width collapse: truncates the trigger label
    /// further at a narrow strip width. Default false preserves the prior
    /// label length for every other call site.
    var compact: Bool = false
    let onSelect: (PrivacyMode) -> Void
    let onSettings: () -> Void

    var modeItems: [DeferredMenu.Item] {
        PrivacyMode.allCases.map { candidate in
            DeferredMenu.Item(title: candidate.label, checked: candidate == mode,
                disabled: busy || !status.menuAllows(candidate, agent: agent)) {
                    onSelect(candidate)
                }
        }
    }

    /// The pill's own icon already says "privacy" -- `toolbarLabel`'s
    /// "Privacy: " prefix was redundant chrome. Round 2 (coordinator
    /// review, 2026-10-20): the caller now shows this pill ONLY while
    /// `status.availability == .checked` (an unavailable/checking/failed
    /// state is hidden outright, not merely shortened), so the label here
    /// is ALWAYS one of two short, NEUTRAL, meaningful forms: "Blocked"
    /// when this turn would actually be blocked, else the active
    /// `PrivacyMode`'s own name ("Incognito", "Strict Privacy" -- never
    /// "Standard", since the caller also only shows this pill on a
    /// non-default mode or a block). Orange is reserved for the ONE state
    /// that needs the user to act -- blocked -- never for "ambiguous" or
    /// "still checking," because those no longer reach this view at all.
    static func pillLabel(mode: PrivacyMode, blocked: Bool) -> String {
        blocked ? "Blocked" : mode.label
    }

    var body: some View {
        let full = status.toolbarLabel(for: mode)
        let blocked = status.availability == .checked && !status.allows(mode)
        let label = Self.pillLabel(mode: mode, blocked: blocked)
        return DeferredMenu(title: compact ? "" : ChatPaneView.compactHeaderValue(label, cap: 14),
            symbolName: "lock.shield",
            accessibilityLabel: "Privacy: \(full)",
            tint: blocked ? NSColor.systemOrange : ComposerChip.foreground,
            density: ControlDensityPrefs.current,
            contextItems: { [.init(title: "Privacy Settings…", action: onSettings)] }) {
                modeItems
            }
            .fixedSize()
            .composerChip()
            .help("Privacy preflight: \(status.compactLabel). \(status.explanation(for: mode)) Right-click for Privacy settings.")
    }
}

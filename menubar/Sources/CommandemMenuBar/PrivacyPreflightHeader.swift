import AppKit
import SwiftUI

/// The production privacy chip, isolated so native controls can observe the
/// same label, menu and warning rendering without launching a chat.
struct PrivacyPreflightHeader: View {
    let status: PrivacyPreflight
    let mode: PrivacyMode
    let agent: String
    let busy: Bool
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

    var body: some View {
        DeferredMenu(title: status.toolbarLabel(for: mode), symbolName: "lock.shield",
            accessibilityLabel: "Privacy preflight",
            tint: status.showsWarning(for: mode) ? NSColor.systemOrange : ComposerChip.foreground,
            contextItems: { [.init(title: "Privacy Settings…", action: onSettings)] }) {
                modeItems
            }
            .fixedSize()
            .composerChip()
            .help("Privacy preflight: \(status.compactLabel). \(status.explanation(for: mode)) Right-click for Privacy settings.")
    }
}

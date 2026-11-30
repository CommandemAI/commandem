import SwiftUI

/// Replaces the quota row while one interrupted reply owns a pending resume.
/// A typed follow-up cancels that intent and restores the held-message controls;
/// the provider picker remains available above. Rendered value data only.
struct ChatLimitResumeCard: View, Equatable {
    let pending: ChatLimitResumeController.Pending
    let onCancel: () -> Void
    let onDisableForTab: () -> Void
    /// Docked in the bottom limit bar: the bar owns the status text, so only
    /// the controls render here.
    var compact = false

    static func == (lhs: Self, rhs: Self) -> Bool { lhs.pending == rhs.pending && lhs.compact == rhs.compact }

    var body: some View {
        if compact {
            HStack(spacing: Space.sm) { cancelButton; preferencesMenu }
        } else {
            fullBody
        }
    }

    private var cancelButton: some View {
        Button(pending.phase == .cancelFailed ? "Retry cancel" : "Cancel") { onCancel() }
            .font(.caption)
            .disabled(pending.phase == .cancelling)
    }

    private var preferencesMenu: some View {
        Menu {
            Button("Turn off for this tab") { onDisableForTab() }
        } label: {
            Image(systemName: "ellipsis")
                .accessibilityLabel("Resume preferences")
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
    }

    private var fullBody: some View {
        HStack(alignment: .top, spacing: Space.sm) {
            Image(systemName: "clock.arrow.circlepath")
                .foregroundStyle(.secondary)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: Space.xs) {
                Text("Resume after this usage limit")
                    .font(.caption.weight(.semibold))
                Text(pending.detail)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Text("\(ChatAgentPrefs.label(pending.agent)) · reset \(pending.resetAt.formatted(date: .abbreviated, time: .shortened))")
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
            }
            Spacer(minLength: Space.sm)
            cancelButton
            preferencesMenu
        }
        .padding(Space.sm)
        .background(Color.secondary.opacity(0.06),
                    in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Resume after usage limit. \(pending.detail)")
    }
}

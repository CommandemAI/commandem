import SwiftUI

/// Replaces the quota row while one interrupted reply owns a pending resume.
/// A typed follow-up cancels that intent and restores the held-message controls;
/// the provider picker remains available above. Rendered value data only.
struct ChatLimitResumeCard: View, Equatable {
    let pending: ChatLimitResumeController.Pending
    let onCancel: () -> Void
    let onDisableForTab: () -> Void

    static func == (lhs: Self, rhs: Self) -> Bool { lhs.pending == rhs.pending }

    var body: some View {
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
            Button(pending.phase == .cancelFailed ? "Retry cancel" : "Cancel") { onCancel() }
                .font(.caption)
                .disabled(pending.phase == .cancelling)
            Menu {
                Button("Turn off for this tab") { onDisableForTab() }
            } label: {
                Image(systemName: "ellipsis")
                    .accessibilityLabel("Resume preferences")
            }
            .menuStyle(.borderlessButton)
            .fixedSize()
        }
        .padding(Space.sm)
        .background(Color.secondary.opacity(0.06),
                    in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Resume after usage limit. \(pending.detail)")
    }
}

import SwiftUI

/// A first-chat invitation only. The owner decides when to offer or dismiss it;
/// this card does not inspect setup state or persist an onboarding preference.
struct AgentSetupFirstChatCard: View {
    let provider: String
    let onSetup: () -> Void
    let onLater: () -> Void

    var body: some View {
        // Preserve the prose's ideal width before choosing the horizontal
        // arrangement. Narrow panes put the actions below the full-width text.
        ViewThatFits(in: .horizontal) {
            HStack(alignment: .center, spacing: Space.md) {
                introduction.fixedSize(horizontal: true, vertical: false)
                Spacer(minLength: 0)
                actions
            }
            VStack(alignment: .leading, spacing: Space.sm) {
                introduction
                actions.padding(.leading, 18 + Space.sm)
            }
        }
        .font(.callout)
        .buttonStyle(.bordered)
        .padding(Space.sm)
        .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    private var introduction: some View {
        HStack(alignment: .top, spacing: Space.sm) {
            Image(systemName: "person.crop.circle.badge.checkmark")
                .frame(width: 18)
                .foregroundStyle(.secondary)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: Space.xs) {
                Text("Set up \(ChatAgentPrefs.label(provider)) for this chat")
                    .fontWeight(.medium)
                    .accessibilityIdentifier("agent.setup.first-chat.title")
                Text("Review installation, account and model choices before your first message.")
                    .foregroundStyle(.secondary)
                    .accessibilityIdentifier("agent.setup.first-chat.description")
            }
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private var actions: some View {
        HStack(spacing: Space.sm) {
            Button("Set up agent", action: onSetup)
                .accessibilityIdentifier("agent.setup.first-chat.open")
            Button("Later", action: onLater)
                .accessibilityIdentifier("agent.setup.first-chat.later")
        }
        .fixedSize()
    }
}

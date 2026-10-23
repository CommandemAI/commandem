import SwiftUI

/// Informational presentation only. Dismissal neither grants permission nor
/// changes request, retry, or delivery state.
struct ChatPrivacyOverrideBanner: View, Equatable {
    let use: ChatPrivacyOverrideUse
    let onDismiss: () -> Void

    static func == (lhs: Self, rhs: Self) -> Bool { lhs.use == rhs.use }

    var body: some View {
        HStack(alignment: .top, spacing: Space.sm) {
            VStack(alignment: .leading, spacing: Space.xs) {
                Text("Project privacy override")
                    .fontWeight(.medium)
                    .padding(.horizontal, Space.sm)
                    .padding(.vertical, Space.xs)
                    .background(Color.orange.opacity(0.12), in: Capsule())
                    .accessibilityIdentifier("chat.privacyOverride.label")
                Text(use.summary)
                    .foregroundStyle(.secondary)
                    .accessibilityIdentifier("chat.privacyOverride.summary")
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button("Dismiss", action: onDismiss)
                .help("Hide this attempt disclosure without changing chat permissions or delivery state")
                .accessibilityIdentifier("chat.privacyOverride.dismiss")
        }
        .font(.caption)
        .padding(.horizontal, Space.sm)
        .padding(.vertical, Space.xs)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("chat.privacyOverride.banner")
    }
}

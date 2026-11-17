import SwiftUI

/// Recovery for a per-model limit ("You've reached your Fable limit"). The
/// account still has headroom on other models, so the fix is another model;
/// an account-wide limit is ChatQuotaHoldBanner's. Shown when automatic
/// fallback is off, was already used this turn, or had no model left.
struct ChatModelLimitBanner: View, Equatable {
    let limit: CommandemChat.ModelLimitState
    let agent: String
    let onRetry: (String) -> Void
    let onUsage: () -> Void

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.limit == rhs.limit && lhs.agent == rhs.agent
    }

    private func label(_ model: String) -> String {
        CommandemChat.modelNoticeName(model, agent: agent, account: limit.account)
    }

    private var title: String {
        limit.named ? "\(limit.model) could not answer" : "\(limit.model) limit reached"
    }

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "gauge.with.dots.needle.100percent")
                .foregroundStyle(.orange)
                .accessibilityHidden(true)
            Text(title)
                .font(.caption)
                .lineLimit(1)
                .help(limit.detail)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let primary = limit.primary {
                Button("Retry on \(label(primary))") { onRetry(primary) }
                    .font(.caption)
                    .buttonStyle(.bordered)
                    .help("Resend this message on \(label(primary)) and keep it selected")
                    .accessibilityLabel("Retry this message on \(label(primary))")
            }
            if !limit.others.isEmpty {
                Menu("Retry on another model") {
                    ForEach(limit.others, id: \.self) { model in
                        Button(label(model)) { onRetry(model) }
                    }
                }
                .font(.caption)
                .fixedSize()
                .help("Choose a different model for this message")
                .accessibilityLabel("Retry this message on another model")
            }
            Button("Usage") { onUsage() }
                .font(.caption)
                .buttonStyle(.link)
                .help("Open usage to see what is left on this account")
                .accessibilityLabel("Open usage")
        }
        .padding(.horizontal, Space.sm)
        .padding(.vertical, Space.xs)
        .background(Color.orange.opacity(0.08))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("\(title). Choose another model to retry.")
    }
}

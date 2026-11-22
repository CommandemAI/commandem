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
    var onSwitchAccount: ((String) -> Void)? = nil

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.limit == rhs.limit && lhs.agent == rhs.agent
    }

    private func label(_ model: String) -> String {
        CommandemChat.modelNoticeName(model, agent: agent, account: limit.account)
    }

    var title: String {
        limit.bannerTitle(agent: agent)
    }

    @ViewBuilder private var choices: some View {
        if limit.requested != nil {
            if let otherAccount = limit.availableOnAccount, !otherAccount.isEmpty, otherAccount != limit.account {
                Button("Switch account") { onSwitchAccount?(otherAccount) }
                    .font(.caption)
                    .buttonStyle(.borderedProminent)
                    .help("Switch this chat to \(otherAccount) and send your held message")
                    .accessibilityLabel("Switch account to \(otherAccount)")
            } else {
                let closest = limit.closestModel ?? limit.others.first ?? "default"
                Button("Switch to \(label(closest))") { onRetry(closest) }
                    .font(.caption)
                    .buttonStyle(.borderedProminent)
                    .lineLimit(1)
                    .fixedSize()
                    .help("Switch this chat to \(label(closest)) and send your held message")
                    .accessibilityLabel("Switch to \(label(closest))")
            }
        }
        if let primary = limit.primary {
            Button("Retry on \(label(primary))") { onRetry(primary) }
                .font(.caption)
                .buttonStyle(.bordered)
                .help("Resend this message on \(label(primary)) and keep it selected")
                .accessibilityLabel("Retry this message on \(label(primary))")
        }
        // An unrecognized selector lists what the account offers:
        // show the remaining choices as one-tap buttons.
        let promotedClosest = (limit.requested != nil && limit.availableOnAccount == nil)
            ? (limit.closestModel ?? limit.others.first) : nil
        let direct = limit.requested != nil
            ? Array(limit.others.filter { $0 != promotedClosest }.prefix(3)) : []
        ForEach(direct, id: \.self) { model in
            Button("Retry on \(label(model))") { onRetry(model) }
                .font(.caption)
                .buttonStyle(.bordered)
                .lineLimit(1)
                .fixedSize()
                .accessibilityLabel("Retry this message on \(label(model))")
        }
        let rest = limit.others.filter { $0 != promotedClosest && !direct.contains($0) }
        if !rest.isEmpty {
            Menu("Retry on another model") {
                ForEach(rest, id: \.self) { model in
                    Button(label(model)) { onRetry(model) }
                }
            }
            .font(.caption)
            .fixedSize()
            .help("Choose a different model for this message")
            .accessibilityLabel("Retry this message on another model")
        }
    }

    private var usage: some View {
        Button("Usage") { onUsage() }
            .font(.caption)
            .buttonStyle(.link)
            .help("Open usage to see what is left on this account")
            .accessibilityLabel("Open usage")
    }

    private var heading: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "gauge.with.dots.needle.100percent")
                .foregroundStyle(StatusPalette.warn)
                .accessibilityHidden(true)
            Text(title)
                .font(.caption)
                .lineLimit(limit.requested != nil ? 2 : 1)
                .help(limit.detail)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    var body: some View {
        Group {
            if limit.requested != nil {
                // Several long selectors do not fit beside the title: two rows.
                VStack(alignment: .leading, spacing: Space.xs) {
                    HStack(spacing: Space.sm) { heading; usage }
                    HStack(spacing: Space.sm) { choices; Spacer(minLength: 0) }
                }
            } else {
                HStack(spacing: Space.sm) { heading; choices; usage }
            }
        }
        .padding(.horizontal, Space.sm)
        .padding(.vertical, Space.xs)
        .background(Color.orange.opacity(0.08))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("\(title). Choose another model to retry.")
    }
}

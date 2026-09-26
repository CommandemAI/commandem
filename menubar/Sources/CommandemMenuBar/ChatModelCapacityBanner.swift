import SwiftUI

/// Recovery for a provider refusing only the selected model. This stays
/// separate from ChatQuotaHoldBanner because no account quota window or reset
/// has been observed.
struct ChatModelCapacityBanner: View, Equatable {
    let detail: String
    let alternatives: [String]
    let agent: String
    let onRetry: (String) -> Void
    let onReconnect: () -> Void

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.detail == rhs.detail && lhs.alternatives == rhs.alternatives
            && lhs.agent == rhs.agent
    }

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "server.rack")
                .foregroundStyle(.orange)
                .accessibilityHidden(true)
            Text("Model temporarily at capacity")
                .font(.caption)
                .lineLimit(1)
                .help(detail)
                .frame(maxWidth: .infinity, alignment: .leading)
            if alternatives.isEmpty {
                Button("Reconnect") { onReconnect() }
                    .font(.caption)
                    .help("Retry the current model, or choose another model in the chat header")
            } else {
                Menu("Retry on another model") {
                    ForEach(alternatives, id: \.self) { model in
                        Button(ChatProviderModels.label(model, agent: agent)) {
                            onRetry(model)
                        }
                    }
                }
                .font(.caption)
                .fixedSize()
                .help("Resume this conversation and retry the interrupted prompt once")
            }
        }
        .padding(.horizontal, Space.sm)
        .padding(.vertical, Space.xs)
        .background(Color.orange.opacity(0.08))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Model temporarily at capacity. Choose another model to retry.")
    }
}

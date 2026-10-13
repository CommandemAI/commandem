import SwiftUI

/// Recovery banner for a Transient infrastructure failure (DNS/connection/
/// timeout/5xx -- see agents.IsTransientChatError) while the Go proxy backs
/// off and respawns claude to resume THIS session. Deliberately honest and
/// non-alarming (owner report, 2026-10-13: a real ~80-minute DNS outage
/// stranded every chat with a plain red error and no recovery) -- this is
/// NOT an error state, it is a visible, cancellable IN-PROGRESS recovery.
///
/// Unlike ChatQuotaHoldBanner there is no held-message queue to manage and no
/// process to respawn from this side: the proxy process never died, so
/// "Retry now" just short-circuits its backoff wait (CommandemChat.
/// retryReconnectNow) and "Cancel" ends the chat the ordinary way (the same
/// ChatActions.stop() any other cancel uses).
struct ChatReconnectingBanner: View, Equatable {
    let status: CommandemChat.ReconnectStatus
    let onRetryNow: () -> Void
    let onCancel: () -> Void

    static func == (lhs: Self, rhs: Self) -> Bool { lhs.status == rhs.status }

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "wifi.exclamationmark")
                .foregroundStyle(.orange)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 1) {
                headlineText
                    .font(.caption)
                    .lineLimit(1)
                    .help(status.reason)
                Text("Attempt \(status.attempt) of \(status.maxAttempts)")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button("Retry now") { onRetryNow() }
                .font(.caption)
                .help("Skip the wait and reconnect immediately")
            Button("Cancel") { onCancel() }
                .font(.caption)
                .help("Stop trying to reconnect and end this chat")
        }
        .padding(.horizontal, Space.sm)
        .padding(.vertical, Space.xs)
        .background(Color.orange.opacity(0.08))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Connection lost. Reconnecting. Attempt \(status.attempt) of \(status.maxAttempts).")
    }

    // A native, self-updating countdown (Text's own internal timer driven by
    // the system, not a hand-rolled Timer/poll loop mutating @Published
    // state) -- the render-perf doctrine's "no manual per-second render"
    // class is avoided for free. Falls back to a static line once the
    // window has elapsed (a respawn is already underway) or never had one.
    @ViewBuilder
    private var headlineText: some View {
        let now = Date()
        if status.retryAt > now {
            Text("Connection lost. Retrying in ") + Text(timerInterval: now...status.retryAt, countsDown: true)
        } else {
            Text("Connection lost. Reconnecting...")
        }
    }
}

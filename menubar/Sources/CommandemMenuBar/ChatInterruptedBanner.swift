import SwiftUI

/// The chip/banner for "this tab's previous subprocess was found alive and
/// reconciled as a crash orphan at this launch" (ChatInterruptedPrefs,
/// session-restore reliability 2026-10-12) -- i.e. a kill -9, an OS-killed
/// wedge, or a power loss plausibly cut a turn off mid-response, skipping
/// the graceful quit path that would otherwise have paused/persisted it
/// (mission m-1066c30f). Shown once a chat's session is live again
/// (CommandemChat.applyInterruptedNoticeIfAny). Every affordance here is a
/// decision the user makes explicitly: Continue sends one ordinary turn
/// asking the model to pick its response back up, Dismiss sends nothing.
/// Reconnecting itself NEVER auto-sends -- that invariant is the entire
/// point of this banner existing instead of a silent auto-continue.
struct ChatInterruptedBanner: View, Equatable {
    let onContinue: () -> Void
    let onDismiss: () -> Void

    static func == (a: Self, b: Self) -> Bool { true }

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "exclamationmark.arrow.triangle.2.circlepath")
                .accessibilityHidden(true)
            Text("Interrupted mid-response (a previous run ended without quitting cleanly)")
                .font(.caption)
                .lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button("Continue") { onContinue() }
                .font(.caption)
                .help("Ask the model to pick its cut-off response back up")
            Button("Dismiss") { onDismiss() }
                .font(.caption)
                .help("Clear this notice without sending anything")
        }
        .foregroundStyle(.secondary)
        .padding(.horizontal, Space.sm)
        .accessibilityLabel("Interrupted mid-response: a previous run ended without quitting cleanly")
    }
}

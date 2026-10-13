import SwiftUI

/// The chip/banner for "this tab's previous subprocess was found alive and
/// reconciled as a crash orphan at this launch", or a freeze-recovery
/// cleanup found that proxy alive (ChatInterruptedPrefs). Neither receipt
/// proves a response was actively generating, so the notice describes a
/// possible interruption. Shown once a chat's session is live again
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
            Text("A previous chat may have been interrupted")
                .accessibilityLabel("A previous chat may have been interrupted")
                .font(.caption)
                .lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button("Continue") { onContinue() }
                .font(.caption)
                .help("Ask the model to continue its previous response")
            Button("Dismiss") { onDismiss() }
                .font(.caption)
                .help("Clear this notice without sending anything")
        }
        .foregroundStyle(.secondary)
        .padding(.horizontal, Space.sm)
        .accessibilityElement(children: .contain)
    }
}

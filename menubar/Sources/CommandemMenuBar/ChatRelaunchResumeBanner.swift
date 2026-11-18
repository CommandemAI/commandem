import SwiftUI

/// The notice strip for a relaunch: the automatic resume with its Undo, the Stop that follows it, the one-tap
/// Continue when the setting is off, and the plain line with Reopen for a tab that could not reattach.
/// Words only, no color-only state; the countdown is text, ticked only inside RelaunchBannerClockText.
struct ChatRelaunchResumeBanner: View {
    let state: RelaunchResumeBanner
    var onUndo: () -> Void = {}
    var onContinue: () -> Void = {}
    var onDismiss: () -> Void = {}
    var onReopen: (() -> Void)? = nil
    /// Called when a reconnecting banner appears: the owner is looking at this tab, so it goes first.
    var onVisible: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: symbol).accessibilityHidden(true)
            message
                .font(.caption)
                .lineLimit(2)
                .frame(maxWidth: .infinity, alignment: .leading)
            actions.font(.caption)
        }
        .foregroundStyle(.secondary)
        .padding(.horizontal, Space.sm)
        .accessibilityElement(children: .contain)
        .onAppear { if case .reconnecting = state { onVisible?() } }
    }

    private var symbol: String {
        switch state {
        case .pending, .sent, .manualOffer, .reconnecting: return "arrow.triangle.2.circlepath"
        case .reattachFailed: return "exclamationmark.triangle"
        }
    }

    @ViewBuilder private var message: some View {
        switch state {
        case .pending(let deadline):
            RelaunchBannerClockText(anchor: deadline) { now in
                let left = max(0, Int(deadline.timeIntervalSince(now).rounded(.up)))
                return "The app restarted during your last reply. Continuing where it left off in \(left) s."
            }
        case .sent:
            Text("Continued after the app restarted. Stop if you do not want it to go on.")
        case .manualOffer:
            Text("The app restarted during your last reply. Continue where it left off?")
        case .reattachFailed(let line):
            Text(line)
        case .reconnecting(let since):
            RelaunchBannerClockText(anchor: since) { now in
                RelaunchReconnectingText.line(elapsed: now.timeIntervalSince(since))
            }
        }
    }

    @ViewBuilder private var actions: some View {
        switch state {
        case .pending:
            Button("Undo", action: onUndo)
                .help("Cancel the automatic note. Nothing is sent.")
        case .sent:
            Button("Stop", action: onUndo)
                .help("Stop the reply that was started after the restart")
        case .manualOffer:
            Button("Continue", action: onContinue)
            Button("Dismiss", action: onDismiss)
        case .reattachFailed:
            if let onReopen { Button("Reopen", action: onReopen) }
            Button("Dismiss", action: onDismiss)
        case .reconnecting:
            EmptyView()
        }
    }
}

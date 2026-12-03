import SwiftUI

/// The one read-failure block: title, reason, Try again. Replaces the
/// per-screen ContentUnavailableView error copy so every screen reads alike.
struct ReadFailureView: View {
    let reason: String
    let onRetry: () -> Void

    var body: some View {
        ContentUnavailableView {
            Label(MobileReadFailure.title, systemImage: "wifi.exclamationmark")
        } description: {
            Text(reason)
        } actions: {
            Button(MobileReadFailure.retryLabel, action: onRetry)
                .buttonStyle(.bordered)
                .accessibilityIdentifier("error.retry")
        }
    }
}

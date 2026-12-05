import SwiftUI

/// A failed refresh with data still on screen: the reason in the shared words plus Try again, without
/// replacing the data (the blocking case uses ReadFailureView).
struct StaleDataBanner: View {
    let reason: String
    let onRetry: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "wifi.exclamationmark").foregroundStyle(.orange)
            VStack(alignment: .leading, spacing: 2) {
                Text("Showing the last data we had").font(.footnote).fontWeight(.medium)
                Text(reason).font(.caption).foregroundStyle(.secondary)
            }
            Spacer(minLength: 8)
            Button(MobileReadFailure.retryLabel, action: onRetry)
                .buttonStyle(.bordered)
                .accessibilityIdentifier("stale.retry")
        }
        .padding(10)
        .background(.orange.opacity(0.12), in: RoundedRectangle(cornerRadius: 10))
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("stale.banner")
    }
}

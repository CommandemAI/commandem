import SwiftUI

// Counts from an incomplete source are lower bounds. Keep that evidence in
// the Home summary itself so an unavailable refresh cannot look all clear.
struct PrivacyRecoveryReviewSummary: View {
    let countLabel: String
    let status: String?
    let onOpen: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack {
                VStack(alignment: .leading, spacing: Space.xs) {
                    Text("Review queue").font(.caption).foregroundStyle(.secondary)
                    Text(countLabel).font(.title2.weight(.semibold))
                        .accessibilityLabel("Known review items: " + countLabel)
                }
                Spacer(minLength: Space.sm)
                Button("Open inbox", action: onOpen)
            }
            if let status {
                Text(status).font(.caption).foregroundStyle(StatusPalette.warn)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(Space.md)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.08),
                       in: RoundedRectangle(cornerRadius: Radius.md))
    }
}

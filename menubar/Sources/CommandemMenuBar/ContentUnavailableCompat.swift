import SwiftUI

// ContentUnavailableCompat backports a minimal ContentUnavailableView
// (macOS 14+) so the package keeps its macOS 13 deployment target.
// An optional `actions` builder lets an error state carry a Retry (or any
// affordance) without every caller re-implementing the centered layout.
struct ContentUnavailableCompat<Actions: View>: View {
    let title: String
    let systemImage: String
    let description: String
    @ViewBuilder var actions: () -> Actions

    var body: some View {
        VStack(spacing: 10) {
            // The static icon + title + description read as ONE VoiceOver label;
            // the actions stay individually accessible (a combined group would
            // swallow a Retry button's tap).
            VStack(spacing: 10) {
                Image(systemName: systemImage)
                    .font(.largeTitle).foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                Text(title).font(.title3)
                Text(description).font(.callout).foregroundStyle(.secondary)
            }
            .accessibilityElement(children: .combine)
            actions()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding()
    }
}

// Convenience init for the common no-actions case, so existing call sites
// (title/systemImage/description only) keep working unchanged.
extension ContentUnavailableCompat where Actions == EmptyView {
    init(title: String, systemImage: String, description: String) {
        self.init(title: title, systemImage: systemImage,
                  description: description, actions: { EmptyView() })
    }
}

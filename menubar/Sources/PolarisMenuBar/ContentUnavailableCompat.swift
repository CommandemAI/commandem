import SwiftUI

// ContentUnavailableCompat backports a minimal ContentUnavailableView
// (macOS 14+) so the package keeps its macOS 13 deployment target.
struct ContentUnavailableCompat: View {
    let title: String
    let systemImage: String
    let description: String

    var body: some View {
        VStack(spacing: 10) {
            Image(systemName: systemImage)
                .font(.system(size: 36)).foregroundStyle(.secondary)
                .accessibilityHidden(true)
            Text(title).font(.title3)
            Text(description).font(.callout).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding()
        .accessibilityElement(children: .combine)
    }
}

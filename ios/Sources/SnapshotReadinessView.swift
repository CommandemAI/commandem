import SwiftUI

extension View {
    /// Marks a route as loaded for the snapshot harness (SnapshotReadiness).
    /// Once `loaded` is true a 1 pt clear element carrying `id` as its
    /// accessibility identifier appears and records itself. It paints nothing,
    /// takes no hits and sits in an overlay, so layout is unchanged.
    func loadedMarker(_ id: String, when loaded: Bool) -> some View {
        overlay(alignment: .topLeading) {
            if loaded {
                Color.clear
                    .frame(width: 1, height: 1)
                    .allowsHitTesting(false)
                    .accessibilityElement(children: .ignore)
                    .accessibilityIdentifier(id)
                    .onAppear { SnapshotReadiness.shared.mark(id) }
            }
        }
    }
}

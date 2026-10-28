import Foundation

/// A reference lease shared by the default transcript and its hot follow leaf.
/// Semantic navigation only: no defaults, observation or per-pixel mutations.
@MainActor
final class ChatHistoryNavigationGate {
    struct Lease: Equatable { fileprivate let epoch: UUID }
    private var epoch = UUID()
    private var presented = true
    private var reading = false

    func capture() -> Lease? {
        presented && !reading ? Lease(epoch: epoch) : nil
    }
    func permits(_ lease: Lease) -> Bool {
        presented && !reading && epoch == lease.epoch
    }
    func enterReading() {
        guard !reading else { return }
        epoch = UUID(); reading = true
    }
    func latest() { epoch = UUID(); reading = false }
    func deactivate() { epoch = UUID(); presented = false }
    func activateLatest() { epoch = UUID(); presented = true; reading = false }
}

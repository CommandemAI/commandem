import Foundation

/// Holds the iOS StatusView's running-queue state across refreshes so a failed
/// `/api/queue` poll never silently wipes previously loaded runs to nil.
/// On failure, the last known `queue` is preserved and `error` carries a
/// plain-language reason via `MobileReadFailure`.
struct StatusQueueState {
    var queue: QueueResponse?
    var error: String?

    mutating func apply(_ result: Result<QueueResponse, Error>) {
        switch result {
        case .success(let fresh):
            queue = fresh
            error = nil
        case .failure(let err):
            error = MobileReadFailure.reason(for: err)
        }
    }
}

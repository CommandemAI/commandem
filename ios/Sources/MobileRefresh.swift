import Foundation

/// What a screen does with one read result (mobile audit items 3 and 4, Mission m-10ee9e67).
/// A failed refresh never discards the data already on screen: the previous good value stays, and the
/// failure is reported in the shared plain words (`MobileReadFailure`). With nothing to fall back to the
/// failure is blocking (the full ReadFailureView); with data on screen it is a stale notice (banner + Try again).
struct MobileRefreshOutcome<Value> {
    /// The value to show: the fresh one on success, otherwise the previous good one.
    var value: Value?
    /// Set when the read failed and there is nothing to show.
    var blockingReason: String?
    /// Set when the read failed but earlier data stays on screen.
    var staleReason: String?
}

enum MobileRefresh {
    static func apply<Value>(current: Value?, result: Result<Value, Error>) -> MobileRefreshOutcome<Value> {
        switch result {
        case .success(let fresh):
            return .init(value: fresh)
        case .failure(let error):
            let reason = MobileReadFailure.reason(for: error)
            return current == nil ? .init(value: nil, blockingReason: reason)
                                  : .init(value: current, staleReason: reason)
        }
    }

    /// For screens that hold an array (chat sessions, transcript): an empty array means nothing on screen,
    /// so a failure is blocking only then; with rows showing it is a stale notice and the rows stay.
    static func applyList<Element>(current: [Element], result: Result<[Element], Error>) -> MobileRefreshOutcome<[Element]> {
        switch result {
        case .success(let fresh):
            return .init(value: fresh)
        case .failure(let error):
            let reason = MobileReadFailure.reason(for: error)
            return current.isEmpty ? .init(value: current, blockingReason: reason)
                                   : .init(value: current, staleReason: reason)
        }
    }
}

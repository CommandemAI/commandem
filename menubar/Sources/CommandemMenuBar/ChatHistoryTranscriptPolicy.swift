import Foundation

// EXTERNAL source proposal: pure projection and semantic follow lease only.
@MainActor
enum ChatHistoryTranscriptPolicy {
    static func messages(saved: [CommandemChat.ChatMessage]?,
                         latest: @autoclosure () -> [CommandemChat.ChatMessage],
                         fastFirstPaint: Bool, firstPaintCount: Int) -> [CommandemChat.ChatMessage] {
        if let saved { return saved } // including an intentionally empty saved window
        let current = latest()
        return fastFirstPaint && current.count > firstPaintCount ? Array(current.suffix(firstPaintCount)) : current
    }
    static func settledCount(browsing: Bool, count: Int, latest: @autoclosure () -> Int) -> Int {
        browsing ? count : latest()
    }
    struct Controls: Equatable { let older: Bool; let newer: Bool; let retry: Bool }
    static func controls(_ batch: ChatHistoryPaging.Batch?) -> Controls {
        guard let batch, !batch.loading, !batch.restorePending, !batch.restoreFailed else {
            return .init(older: false, newer: false, retry: false)
        }
        return controls(availability: batch.availability, cachedBefore: batch.hasCachedBefore,
                        cachedAfter: batch.hasCachedAfter, failed: batch.failure != nil)
    }
    static func controls(availability: HistoryPageStore.Availability,
                         cachedBefore: Bool, cachedAfter: Bool, failed: Bool) -> Controls {
        let ready = availability == .ready
        // Manual Retry is honest only for an open retryable cursor. No hidden
        // local-limit rearm/fresh-tail read is invented by the view.
        return .init(older: cachedBefore || ready, newer: cachedAfter, retry: ready && failed)
    }
    static func showsPreviewDisclosure(_ message: CommandemChat.ChatMessage) -> Bool {
        message.messageBodyTruncated && message.role != "history_activity"
    }
}

@MainActor
struct ChatHistoryTranscriptDelivery {
    private let navigation: ChatHistoryNavigationGate?
    private let lease: ChatHistoryNavigationGate.Lease?
    init(_ navigation: ChatHistoryNavigationGate?) {
        self.navigation = navigation; lease = navigation?.capture()
    }
    var permitted: Bool {
        guard let navigation else { return true } // unchanged fixture/default path
        return lease.map(navigation.permits) == true
    }
}

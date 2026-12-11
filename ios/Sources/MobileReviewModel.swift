import Foundation
import Combine

// The review queue belongs to the configured app connection, not to the
// lifetime of one tab. Keeping it here lets the root view poll while another
// tab is selected and gives the tab bar a truthful pending count.
@MainActor
protocol MobileReviewServing: AnyObject {
    func approvals() async throws -> [RemoteApproval]
    func inbox() async throws -> [RemoteInboxItem]
}

extension CommandemAPI: MobileReviewServing {}

@MainActor
final class MobileReviewModel: ObservableObject {
    @Published private(set) var approvals: [RemoteApproval] = []
    @Published private(set) var inbox: [RemoteInboxItem] = []
    @Published private(set) var loading = true
    @Published private(set) var approvalError: String?
    @Published private(set) var inboxError: String?
    @Published private(set) var lastRefresh: Date?

    var visibleInbox: [RemoteInboxItem] {
        // Owner steps also ride /api/inbox, but Your steps shows them from
        // /api/steps; counting both would double the badge and repeat the row.
        inbox.filter { $0.kind != "approval" && $0.kind != "owner_step" }
    }

    var pendingCount: Int { approvals.count + visibleInbox.count }

    var errorMessage: String? {
        [approvalError, inboxError].compactMap { $0 }.joined(separator: " ").nilIfEmpty
    }

    var statusMessage: String {
        if loading && lastRefresh == nil { return "Checking the paired Mac…" }
        if let errorMessage {
            return pendingCount == 0
                ? "Review check failed: \(errorMessage)"
                : "Showing \(pendingCount) saved; latest check failed: \(errorMessage)"
        }
        let noun = pendingCount == 1 ? "item" : "items"
        let checked = lastRefresh?.formatted(date: .omitted, time: .shortened) ?? "now"
        return "Checked \(checked) · \(pendingCount) \(noun) waiting"
    }

    func refresh(_ service: any MobileReviewServing) async {
        // Only the FIRST load shows a loading state. The 5s poll loop calls
        // this repeatedly; flipping `loading` true on every tick re-rendered
        // ApprovalsView's whole list back to "Loading review queue..." every
        // 5 seconds even when the data was already on screen and unchanged.
        if lastRefresh == nil { loading = true }
        do {
            approvals = try await service.approvals()
            approvalError = nil
        } catch {
            approvalError = MobileReadFailure.reason(for: error)
        }
        do {
            inbox = try await service.inbox()
            inboxError = nil
        } catch {
            inboxError = MobileReadFailure.reason(for: error)
        }
        lastRefresh = Date()
        loading = false
    }

    func poll(_ service: any MobileReviewServing) async {
        while !Task.isCancelled {
            await refresh(service)
            do {
                try await Task.sleep(for: .seconds(5))
            } catch {
                return
            }
        }
    }

    func reset() {
        approvals = []
        inbox = []
        loading = true
        approvalError = nil
        inboxError = nil
        lastRefresh = nil
    }

    func removeApproval(id: String) {
        approvals.removeAll { $0.id == id }
    }

    func removeInboxItem(id: String) {
        inbox.removeAll { $0.id == id }
    }
}

private extension String {
    var nilIfEmpty: String? { isEmpty ? nil : self }
}

import Foundation

/// Gates only the first automatic pane starts in an app launch. Recovery opens
/// it when the dedicated Admiral attempt has been dispatched or refused.
@MainActor
final class AdmiralPaneStartupGate {
    static let shared = AdmiralPaneStartupGate {
        Task.detached(priority: .utility) {
            ChatTrace.note("ADMIRAL-BOOTSTRAP order=1 tab=unavailable session=unavailable outcome=pane_fallback_timeout")
        }
    }

    private let timeout: Duration
    private let onTimeout: () -> Void
    private var timer: Task<Void, Never>?
    private var waiters: [UUID: CheckedContinuation<Void, Never>] = [:]
    private(set) var isOpen = false

    init(timeout: Duration = .seconds(8), onTimeout: @escaping () -> Void = {}) {
        self.timeout = timeout
        self.onTimeout = onTimeout
    }

    func wait() async {
        guard !isOpen, !Task.isCancelled else { return }
        let id = UUID()
        await withTaskCancellationHandler {
            await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
                guard !isOpen, !Task.isCancelled else {
                    continuation.resume()
                    return
                }
                waiters[id] = continuation
                if timer == nil {
                    timer = Task { [weak self, timeout] in
                        do { try await Task.sleep(for: timeout) }
                        catch { return }
                        guard let self, !self.isOpen else { return }
                        self.onTimeout()
                        self.open()
                    }
                }
            }
        } onCancel: {
            Task { @MainActor [weak self] in
                self?.waiters.removeValue(forKey: id)?.resume()
            }
        }
    }

    func open() {
        guard !isOpen else { return }
        isOpen = true
        timer?.cancel()
        timer = nil
        let pending = waiters.values
        waiters.removeAll()
        for continuation in pending { continuation.resume() }
    }
}

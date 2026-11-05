import Foundation

/// One pane's selected Claude Profile read. The task supplies its request
/// identity so the presentation and asynchronous completion share one owner.
struct UsageQuotaState {
    private(set) var account: String
    private(set) var report: CommandemUsage.Report?
    private(set) var failed = false
    var loading: Bool
    private var request: UUID?

    init(account: String, report: CommandemUsage.Report? = nil) {
        self.account = account; self.report = report; loading = report == nil
    }
    mutating func begin(account: String) -> UUID {
        let id = UUID(); request = id; self.account = account
        report = nil; failed = false; loading = true
        return id
    }
    mutating func finish(_ value: CommandemUsage.Report?, request id: UUID) {
        guard request == id else { return }
        report = value; failed = value == nil
        loading = false
    }
    func report(for selected: String) -> CommandemUsage.Report? { account.utf8.elementsEqual(selected.utf8) ? report : nil }
    func isLoading(for selected: String) -> Bool { !account.utf8.elementsEqual(selected.utf8) || loading }
    func didFail(for selected: String) -> Bool { account.utf8.elementsEqual(selected.utf8) && failed }
}

import Foundation
import Observation

/// One freshest Claude usage reading per account, shared by every chat on it.
///
/// Trigger: two chats on the same account showed 69% and 52%. Mechanism: each
/// pane held its own `usage` report, fetched at mount and re-fetched only when
/// THAT chat's rate-limit event arrived, so an idle tab kept an older capture.
/// Change: panes offer every report they fetch here and read the freshest back.
/// Reads are memory-only (render paths never block).
@MainActor
@Observable
final class ClaudeAccountReadings {
    static let shared = ClaudeAccountReadings()

    private var reports: [String: CommandemUsage.Report] = [:]

    private static func key(_ account: String) -> String {
        let a = account.trimmingCharacters(in: .whitespaces).lowercased()
        return a.isEmpty ? "default" : a
    }

    /// Epoch seconds of a report's exact capture, or nil when it has none.
    static func capturedAt(_ r: CommandemUsage.Report?) -> Date? {
        r?.real?.capturedAt.flatMap { ISO8601DateFormatter().date(from: $0) }
    }

    /// The fresher of two reports: newer capture wins; with no comparable
    /// capture the later arrival (`incoming`) wins.
    static func fresher(_ current: CommandemUsage.Report?, _ incoming: CommandemUsage.Report) -> CommandemUsage.Report {
        guard let current else { return incoming }
        switch (capturedAt(current), capturedAt(incoming)) {
        case let (c?, i?): return i >= c ? incoming : current
        case (nil, _?): return incoming
        case (_?, nil): return incoming
        case (nil, nil): return incoming
        }
    }

    func offer(account: String, report: CommandemUsage.Report) {
        let k = Self.key(account)
        let winner = Self.fresher(reports[k], report)
        // Only publish a change when the winner is a different reading. With no
        // capture on either side the later arrival replaces the earlier one.
        let held = capturedAt(reports[k])
        if reports[k] == nil || held != Self.capturedAt(winner) || held == nil {
            reports[k] = winner
        }
    }

    /// The reading every tab on `account` shows: the shared freshest, or the
    /// pane's own report when that is newer (not yet offered).
    func freshest(account: String, local: CommandemUsage.Report?) -> CommandemUsage.Report? {
        let shared = reports[Self.key(account)]
        guard let local else { return shared }
        guard let shared else { return local }
        // The store holds the later arrival: it is `incoming`, so with no
        // comparable capture it beats the pane's own (older) report.
        return Self.fresher(local, shared)
    }

    private func capturedAt(_ r: CommandemUsage.Report?) -> Date? { Self.capturedAt(r) }
}

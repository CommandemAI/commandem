import SwiftUI

struct CodexQuotaReport: Decodable {
    struct Window: Decodable {
        let usedPercent: Double
        let windowDurationMins: Int?
        let resetsAt: Double?

        var label: String {
            guard let minutes = windowDurationMins, minutes > 0 else { return "Quota" }
            if minutes % 1440 == 0 { return "\(minutes / 1440)d" }
            if minutes % 60 == 0 { return "\(minutes / 60)h" }
            return "\(minutes)m"
        }
        func status(now: Date) -> String {
            if let reset = resetsAt, reset <= now.timeIntervalSince1970 { return "\(label): refreshing" }
            return "\(label): \(Int(usedPercent.rounded()))% used"
        }
    }
    struct Snapshot: Decodable {
        let limitId: String?
        let limitName: String?
        let primary: Window?
        let secondary: Window?
        var windows: [Window] { [primary, secondary].compactMap { $0 } }
    }
    let rateLimits: Snapshot?
    let rateLimitsByLimitId: [String: Snapshot]?
    let checkedAt: String

    // Prefer the Codex bucket. Never substitute an unrelated model's allowance.
    var main: Snapshot? {
        if let codex = rateLimitsByLimitId?["codex"] { return codex }
        if let limits = rateLimits, limits.limitId == nil || limits.limitId == "codex" { return limits }
        return nil
    }
    func label(now: Date) -> String {
        let windows = main?.windows ?? []
        guard !windows.isEmpty else { return "Codex: quota unavailable" }
        return "Codex · " + windows.map { window in
            var text = window.status(now: now)
            if let reset = window.resetsAt, reset > now.timeIntervalSince1970 {
                let date = Date(timeIntervalSince1970: reset)
                let sameDay = Calendar.current.isDate(date, inSameDayAs: now)
                text += " (resets " + date.formatted(date: sameDay ? .omitted : .abbreviated, time: .shortened) + ")"
            }
            return text
        }.joined(separator: " · ")
    }
    func detail(now: Date) -> String {
        var lines = ["Codex subscription quota (account-wide)."]
        let buckets = rateLimitsByLimitId?.sorted { $0.key < $1.key }.map { ($0.key, $0.value) }
            ?? rateLimits.map { [($0.limitId ?? "codex", $0)] } ?? []
        for (id, bucket) in buckets {
            for window in bucket.windows {
                var line = "\(bucket.limitName ?? id) · \(window.status(now: now))"
                if let reset = window.resetsAt {
                    line += " · resets \(Date(timeIntervalSince1970: reset).formatted(date: .abbreviated, time: .shortened))"
                }
                lines.append(line)
            }
        }
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let date = formatter.date(from: checkedAt) ?? ISO8601DateFormatter().date(from: checkedAt) {
            lines.append("Checked \(date.formatted(date: .omitted, time: .standard)). Refreshes every 30 seconds while visible.")
        }
        return lines.joined(separator: "\n")
    }
}

// Shared, bounded cache coalesces account reads across project tabs/windows.
// Failures also get a short TTL so missing login doesn't spawn a request storm.
actor CodexQuotaReader {
    static let shared = CodexQuotaReader()
    private var cached: (path: String, date: Date, report: CodexQuotaReport?)?
    private var pending: (path: String, task: Task<CodexQuotaReport?, Never>)?
    func fetch(path: String?) async -> CodexQuotaReport? {
        guard let path else { return nil }
        if let cached, cached.path == path, Date().timeIntervalSince(cached.date) < 25 { return cached.report }
        if let pending, pending.path == path { return await pending.task.value }
        let task = Task<CodexQuotaReport?, Never> {
            let result = await CommandemExec.capture(commandemPath: path, ["usage", "--agent", "codex", "--json"])
            guard result.exitCode == 0, let data = result.output.data(using: .utf8) else { return nil }
            return try? JSONDecoder().decode(CodexQuotaReport.self, from: data)
        }
        pending = (path, task)
        let report = await task.value
        cached = (path, Date(), report)
        if pending?.path == path { pending = nil }
        return report
    }
}

struct CodexQuotaIndicator: View {
    let commandemPath: String?
    let inputTokens: Int
    let outputTokens: Int
    let tokensReported: Bool
    @State private var report: CodexQuotaReport?
    @State private var checked = false

    static func tokenDetail(input: Int, output: Int, reported: Bool) -> String {
        reported ? "Latest reported tokens: \(input) in · \(output) out" : "Tokens: usage unavailable (not reported by Codex yet)."
    }
    var body: some View {
        Text(report?.label(now: Date()) ?? (checked ? "Codex: quota unavailable" : "Codex: checking quota…"))
            .font(.caption2).foregroundStyle(.secondary)
            .lineLimit(1)
            .help((report?.detail(now: Date()) ?? "Quota unavailable. Check Codex login; account quota requires supported authentication. Retrying every 30 seconds while visible.")
                  + "\n" + Self.tokenDetail(input: inputTokens, output: outputTokens, reported: tokensReported))
            .task(id: commandemPath) {
                report = nil; checked = false
                while !Task.isCancelled {
                    let next = await CodexQuotaReader.shared.fetch(path: commandemPath)
                    guard !Task.isCancelled else { return }
                    report = next; checked = true
                    do { try await Task.sleep(nanoseconds: 30_000_000_000) } catch { return }
                }
            }
    }
}

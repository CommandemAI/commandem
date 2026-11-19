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
    let account: String?

    // Prefer the Codex bucket. Never substitute an unrelated model's allowance.
    var main: Snapshot? {
        if let codex = rateLimitsByLimitId?["codex"] { return codex }
        if let limits = rateLimits, limits.limitId == nil || limits.limitId == "codex" { return limits }
        return nil
    }

    func presentationWindows(now: Date) -> [ProviderQuotaWindow] {
        (main?.windows ?? []).map { window in
            let tag = window.label
            let title: String
            switch window.windowDurationMins {
            case 300?: title = "Session (5h)"
            case 10_080?: title = "Weekly (7d)"
            default: title = "Quota (\(tag))"
            }
            let reset = window.resetsAt.map { Date(timeIntervalSince1970: $0) }
            return ProviderQuotaWindow(tag: tag, title: title,
                                       usedPercentage: window.usedPercent,
                                       status: reset.map { $0 <= now ? "" : "allowed" } ?? "allowed",
                                       overage: false, stale: reset.map { $0 <= now } ?? false,
                                       resetsAt: reset)
        }
    }
}

// Shared, bounded cache coalesces account reads across project tabs/windows.
// Failures also get a short TTL so missing login doesn't spawn a request storm.
actor CodexQuotaReader {
    static let shared = CodexQuotaReader()
    /// Harness-only: the click-window capture decodes a fixture file with the same
    /// CodexQuotaReport decoder and serves it here. Nil (always) in the shipped app.
    nonisolated(unsafe) static var fixture: (@Sendable (String) -> CodexQuotaReport?)?
    private var cached: [String: (date: Date, report: CodexQuotaReport?)] = [:]
    private var pending: [String: Task<CodexQuotaReport?, Never>] = [:]
    func fetch(path: String?, account: String = "default", force: Bool = false) async -> CodexQuotaReport? {
        if let fixture = Self.fixture, let report = fixture(account) { return report }
        guard let path else { return nil }
        let key = path + "\u{0}" + account
        if !force, let hit = cached[key], Date().timeIntervalSince(hit.date) < 25 {
            return hit.report
        }
        if let task = pending[key] { return await task.value }
        let task = Task<CodexQuotaReport?, Never> {
            var args = ["usage", "--agent", "codex", "--json"]
            if account != "default", !account.isEmpty { args += ["--account", account] }
            let result = await CommandemExec.capture(commandemPath: path, args)
            guard result.exitCode == 0, let data = result.output.data(using: .utf8) else { return nil }
            return try? JSONDecoder().decode(CodexQuotaReport.self, from: data)
        }
        pending[key] = task
        let report = await task.value
        cached[key] = (Date(), report)
        pending.removeValue(forKey: key)
        return report
    }
}

struct CodexQuotaIndicator: View {
    let commandemPath: String?
    let inputTokens: Int
    let outputTokens: Int
    let tokensReported: Bool
    var account: String = "default"
    /// When set, the detail popover offers "See usage details" (nil in Settings,
    /// where the link would have nowhere to go: Settings is not a pane host).
    var model: CommandemModel? = nil
    @State private var report: CodexQuotaReport?
    @State private var checked = false
    @State private var showDetail = false

    static func tokenDetail(input: Int, output: Int, reported: Bool) -> String {
        ProviderQuotaPresentation.tokenDetail(input: input, output: output, reported: reported)
    }

    var body: some View {
        let now = Date()
        let windows = report?.presentationWindows(now: now) ?? []
        Button { showDetail.toggle() } label: {
            HStack(spacing: 6) {
                if windows.isEmpty {
                    Text("quota").font(.system(size: 9, weight: .semibold)).foregroundStyle(.secondary)
                    if !checked {
                        ProgressView().controlSize(.mini).scaleEffect(0.5)
                    } else {
                        Circle().fill(ProviderQuotaTone.unavailable.color).frame(width: 6, height: 6)
                    }
                } else {
                    ForEach(windows) { ProviderQuotaChip(window: $0) }
                }
            }
        }
        .buttonStyle(.plain)
        .opacity(windows.isEmpty ? 0.35 : 1)
        .help(helpText(windows: windows, now: now))
        .accessibilityLabel("Codex quota. \(helpText(windows: windows, now: now))")
        .popover(isPresented: $showDetail, arrowEdge: .bottom) {
            Self.detailPopover(account: account, windows: windows, checked: checked, now: now,
                               inputTokens: inputTokens, outputTokens: outputTokens,
                               tokensReported: tokensReported,
                               model: model, isPresented: $showDetail)
        }
            .task(id: (commandemPath ?? "") + "|" + account) {
                report = nil; checked = false
                while !Task.isCancelled {
                    let next = await CodexQuotaReader.shared.fetch(path: commandemPath, account: account)
                    guard !Task.isCancelled else { return }
                    report = next; checked = true
                    do { try await Task.sleep(nanoseconds: 30_000_000_000) } catch { return }
                }
            }
    }

    private func helpText(windows: [ProviderQuotaWindow], now: Date) -> String {
        Self.help(report: report, windows: windows, now: now, inputTokens: inputTokens,
                 outputTokens: outputTokens, tokensReported: tokensReported)
    }

    /// Pure, static sibling of `helpText` so another caller (the composer
    /// status strip's HOVER tooltip, `ChatHeaderTelemetry`) builds the exact
    /// same Codex quota text from the same `CodexQuotaReader.shared`-sourced
    /// report, rather than forking this logic. `helpText` above delegates
    /// here unchanged.
    static func help(report: CodexQuotaReport?, windows: [ProviderQuotaWindow], now: Date,
                     inputTokens: Int, outputTokens: Int, tokensReported: Bool) -> String {
        var footer: [String] = []
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let checkedAt = report?.checkedAt,
           let date = formatter.date(from: checkedAt) ?? ISO8601DateFormatter().date(from: checkedAt) {
            footer.append("Checked \(date.formatted(date: .omitted, time: .standard)); refreshes every 30 seconds while visible.")
        }
        return ProviderQuotaPresentation.help(provider: "Codex", windows: windows, now: now,
                                              inputTokens: inputTokens, outputTokens: outputTokens,
                                              tokensReported: tokensReported, footer: footer)
    }

    /// Existing detail content, shared with the visible weekly-meter leaf.
    /// Ownership/fetching remains with each caller; opening this adds no reader.
    static func detailPopover(account: String, windows: [ProviderQuotaWindow], checked: Bool,
                              now: Date, inputTokens: Int, outputTokens: Int,
                              tokensReported: Bool, model: CommandemModel? = nil,
                              isPresented: Binding<Bool> = .constant(false)) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(account == "default" ? "Codex subscription quota" : "Codex quota · \(account)").font(.headline)
            Text("Not the conversation context (that's the token meter, top-right).")
                .font(.caption2).foregroundStyle(.secondary)
            Divider()
            if windows.isEmpty {
                Text(checked ? "Quota unavailable. Check Codex sign-in." : "Checking quota…")
                    .font(.caption).foregroundStyle(.secondary)
            } else {
                ForEach(windows) { ProviderQuotaWindowRow(window: $0, now: now) }
            }
            Divider()
            Text(Self.tokenDetail(input: inputTokens, output: outputTokens, reported: tokensReported))
                .font(.caption2).foregroundStyle(.secondary)
            Text("Refreshes every 30 seconds while this chat is visible.")
                .font(.caption2).foregroundStyle(.secondary)
            SeeUsageDetailsButton(model: model, isPresented: isPresented)
        }
        .padding(14)
        .frame(width: 300)
    }
}

/// The way from a quota popover to the Usage pane: closes the popover and asks
/// the window to open `WorkPane.usage` through its one command route
/// (`usageDetails`; the bare `usage` command goes to Monitor's Providers). The
/// pane opens on the selected project's own provider (the window's
/// `preferredUsageProvider`). Writes one model field and reads nothing, so it
/// adds no subscription to the popover.
struct SeeUsageDetailsButton: View {
    let model: CommandemModel?
    @Binding var isPresented: Bool

    @MainActor static func open(on model: CommandemModel) {
        model.pendingWindowCommand = WorkPane.usage.command
    }

    var body: some View {
        if let model {
            Divider()
            Button("See usage details") {
                isPresented = false
                Self.open(on: model)
            }
            .buttonStyle(.link)
            .font(.caption)
            .accessibilityIdentifier("quota.seeUsageDetails")
            .help("Open the Usage pane")
        }
    }
}

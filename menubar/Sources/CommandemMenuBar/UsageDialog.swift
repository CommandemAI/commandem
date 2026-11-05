import SwiftUI

// RealUsageBars renders the GROUND-TRUTH subscription windows harvested by
// `commandem statusline` from Claude Code's statusLine rate_limits -- the same
// 5h / 7d / per-model numbers Claude's own /usage shows. Standalone so it
// stays off UsageView's already-large body.
//
// Access is internal (module-visible) because OverviewView (OverviewDialog.swift)
// also embeds RealUsageBars; it was `private` when everything lived in one file.
struct RealUsageBars: View {
    let real: CommandemUsage.Real
    var body: some View {
        let bars: [(String, Double)] = [
            ("5-hour", real.fiveHour?.usedPercentage),
            ("7-day", real.sevenDay?.usedPercentage),
            ("7-day Opus", real.sevenDayOpus?.usedPercentage),
            ("7-day Sonnet", real.sevenDaySonnet?.usedPercentage),
        ].compactMap { label, p in p.map { (label, $0) } }
        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 5) {
                Image(systemName: "checkmark.seal.fill").foregroundStyle(StatusPalette.good).font(.caption2)
                Text("Claude subscription: live (from /usage)")
                    .font(.caption).foregroundStyle(.secondary)
            }
            ForEach(bars, id: \.0) { label, pct in
                VStack(alignment: .leading, spacing: 2) {
                    HStack {
                        Text(label).font(.caption)
                        Spacer()
                        Text("\(Int(pct.rounded()))%")
                            .font(.caption.monospacedDigit())
                            .foregroundStyle(pct > 80 ? StatusPalette.warn : .secondary)
                    }
                    GeometryReader { geo in
                        ZStack(alignment: .leading) {
                            RoundedRectangle(cornerRadius: Radius.sm).fill(Color.secondary.opacity(0.15))
                            RoundedRectangle(cornerRadius: Radius.sm)
                                .fill(pct > 80 ? StatusPalette.warn : StatusPalette.good)
                                .frame(width: geo.size.width * CGFloat(min(pct, 100)) / 100)
                        }
                    }
                    .frame(height: 8)
                    .accessibilityLabel("\(label): \(Int(pct.rounded())) percent used")
                }
            }
        }
        .padding(10)
        .background(StatusPalette.good.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.lg))
    }
}

// UsageView is the provider-neutral header surface. Claude retains its richer
// local-history + web detail; Codex uses its live quota feed; providers whose
// CLIs expose no subscription feed get an explicit explanation instead of a
// misleading Claude fallback.
struct UsageView: View {
    let model: CommandemModel
    private let codexPreview: CodexQuotaReport?
    /// Set when hosted as a main-window work pane: the chrome owns the title
    /// and the close control, and the fixed sheet frame becomes flexible.
    private let paneHost: WorkPaneHost?
    @Environment(\.dismiss) private var dismiss
    private var inPane: Bool { paneHost != nil }
    @State private var provider: String
    @State private var account: String
    @State private var accounts: [AgentAccountProfiles.Account]
    @State private var report: CommandemUsage.Report?
    @State private var loading = true
    @State private var reload = 0
    @State private var seg = 0  // 0 = local (commandem), 1 = claude.ai live

    init(model: CommandemModel, initialProvider: String = "claude",
         initialAccount: String = "default",
         codexPreview: CodexQuotaReport? = nil,
         paneHost: WorkPaneHost? = nil) {
        self.model = model
        self.paneHost = paneHost
        self.codexPreview = codexPreview
        _provider = State(initialValue: Self.normalizedProvider(initialProvider))
        let selected = initialAccount.isEmpty ? "default" : initialAccount
        _account = State(initialValue: selected)
        _accounts = State(initialValue: [.init(name: selected, managed: false)])
    }

    static func normalizedProvider(_ provider: String) -> String {
        ChatAgentPrefs.all.contains(provider) ? provider : "claude"
    }

    static func preferredProvider(selected: String?, configuredDefault: String?) -> String {
        normalizedProvider(selected ?? configuredDefault ?? "claude")
    }

    private var headerRow: some View {
        HStack {
                if !inPane { Text("Usage").font(.title2).bold() }
                Picker("Provider", selection: $provider) {
                    ForEach(ChatAgentPrefs.all, id: \.self) { agent in
                        Text(ChatAgentPrefs.label(agent)).tag(agent)
                    }
                }
                .pickerStyle(.segmented).labelsHidden().frame(width: 440)
                if AgentAccountProfiles.supports(provider),
                   provider != "claude" || seg == 0 {
                    Picker("Profile", selection: $account) {
                        ForEach(accounts) { profile in
                            Text(profile.name == "default" ? "Default Profile" : profile.name)
                                .tag(profile.name)
                        }
                    }
                    .labelsHidden()
                    .frame(width: 150)
                    .help("Usage is scoped to this (ChatAgentPrefs.label(provider)) Profile")
                }
                if provider == "claude" {
                    Picker("Source", selection: $seg) {
                        Text("Local").tag(0)
                        Text("claude.ai").tag(1)
                    }
                    .pickerStyle(.segmented).labelsHidden().frame(width: 180)
                }
                Spacer()
                if !inPane { Button("Done") { dismiss() }.keyboardShortcut(.defaultAction) }
            }
    }

    var body: some View {
        let _ = RenderWatch.tick("UsageView")
        VStack(alignment: .leading, spacing: 0) {
            // Provider + Profile + Source pickers are ~800pt wide: scroll
            // them in a narrow pane rather than clipping.
            headerRow.padding()
                .paneHorizontallyScrollable(minWidth: 820, enabled: inPane, showsIndicators: false)
            Divider()
            if provider == "codex" {
                CodexUsagePane(commandemPath: model.commandemPath, account: account,
                               previewReport: codexPreview)
            } else if provider != "claude" {
                ProviderUsageUnavailable(provider: provider, account: account)
            } else if seg == 1 {
                ClaudeUsagePane()
            } else if loading {
                ProgressView().controlSize(.small).frame(maxWidth: .infinity).padding(40)
            } else if let r = report {
                ScrollView {
                    VStack(alignment: .leading, spacing: 14) {
                        if let w = r.window {
                            let win = w.type == "five_hour" ? "5-hour" : w.type
                            let reset: String = {
                                guard let d = dialogsISOPlain.date(from: w.resetsAt) else { return "" }
                                return dialogsResetTimeFmt.string(from: d)
                            }()
                            HStack(spacing: 6) {
                                Image(systemName: w.overage ? "bolt.fill"
                                      : (w.stale ? "clock.badge.exclamationmark" : "clock"))
                                Text(w.stale
                                     ? "Last \(win) window (rolled - run a chat to refresh)"
                                     : "Current \(win) window · resets \(reset)")
                                    .font(.headline)
                                if w.overage {
                                    Text("ON OVERAGE").font(.caption2).bold()
                                        .padding(.horizontal, 5).padding(.vertical, 1)
                                        .background(StatusPalette.warn.opacity(0.25),
                                                    in: Capsule())
                                }
                            }
                            .foregroundStyle(w.overage ? StatusPalette.warn : .primary)
                            VStack(alignment: .leading, spacing: 5) {
                                row("Your messages", dialogsGrouped(w.consumed.userMessages))
                                row("Agent messages", dialogsGrouped(w.consumed.assistantMessages))
                                row("Input tokens", dialogsGrouped(w.consumed.inputTokens))
                                row("Output tokens", dialogsGrouped(w.consumed.outputTokens))
                            }
                            if let e = w.estimate, let p = w.pctUsed {
                                let tone: Color = w.overage || p >= 100 ? StatusPalette.bad
                                    : (p >= 80 ? StatusPalette.warn : .secondary)
                                HStack(spacing: 6) {
                                    Image(systemName: "gauge.medium")
                                    Text("est. headroom ≈ ≥\(p)% used")
                                        .bold()
                                    Text("· median limit-hit ~\(dialogsGrouped(e.medianOut)) out-tok over \(e.samples) window\(e.samples == 1 ? "" : "s") (range \(dialogsGrouped(e.minOut))–\(dialogsGrouped(e.maxOut)))")
                                        .foregroundStyle(.secondary)
                                }
                                .font(.caption)
                                .foregroundStyle(tone)
                            } else {
                                Text("est. headroom: unknown (no observed limit-hit yet)")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                            Text("Estimate is a commandem-observed proxy (upper-bound %), not ground truth - claude.ai / other CLI draws the same quota uncounted; that page is authoritative.")
                                .font(.caption2).foregroundStyle(.secondary)
                            Divider()
                        }
                        Text("Total · \(r.projects.count) projects")
                            .font(.headline)
                        VStack(alignment: .leading, spacing: 5) {
                            row("Sessions", dialogsGrouped(r.total.sessions))
                            row("Your messages", dialogsGrouped(r.total.userMessages))
                            row("Agent messages", dialogsGrouped(r.total.assistantMessages))
                            row("Input tokens", dialogsGrouped(r.total.inputTokens))
                            row("Output tokens", dialogsGrouped(r.total.outputTokens))
                        }
                        Text("Consumption across all registered projects. Anthropic exposes no subscription-quota/headroom API - this is what's used, not what's left.")
                            .font(.caption2).foregroundStyle(.secondary)

                        if let a = r.activity {
                            Divider()
                            Text("Claude activity · as of \(a.asOf)").font(.headline)
                            VStack(alignment: .leading, spacing: 5) {
                                row("This week", weekLine(a))
                                if a.busiestHour >= 0 {
                                    row("Busiest hour", String(format: "%02d:00", a.busiestHour))
                                }
                                if !a.busiestWeekday.isEmpty {
                                    row("Busiest day", a.busiestWeekday)
                                }
                                if let top = a.models.first {
                                    row("Top model", "\(shortModelName(top.model)) · \(humanTokens(top.usage.outputTokens)) out")
                                }
                                row("Lifetime", "\(dialogsGrouped(a.lifetimeSessions)) sessions · \(dialogsGrouped(a.lifetimeMessages)) messages")
                            }
                            Text("From claude's own usage history (stats-cache.json); the data behind its in-app /usage.")
                                .font(.caption2).foregroundStyle(.secondary)
                        }

                        Divider()
                        Text("By project (busiest first)").font(.headline)
                        ForEach(r.projects) { p in
                            if p.sessions > 0 {
                                HStack {
                                    Text(p.name)
                                    Spacer()
                                    Text("\(dialogsGrouped(p.sessions)) sess · you \(dialogsGrouped(p.userMessages)) / agent \(dialogsGrouped(p.assistantMessages)) · \(dialogsGrouped(p.outputTokens)) out")
                                        .font(.caption.monospacedDigit())
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                    .padding()
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            } else {
                ContentUnavailableCompat(
                    title: "No usage data",
                    systemImage: "chart.bar",
                    description: "Couldn't read usage.") {
                    Button("Retry") { loading = true; reload += 1 }
                        .buttonStyle(.borderedProminent)
                }
            }
        }
        .frame(minWidth: inPane ? nil : 920, idealWidth: inPane ? nil : 920,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? nil : 700, idealHeight: inPane ? nil : 700,
               maxHeight: inPane ? .infinity : nil)
        .onChange(of: provider) { _, selectedProvider in
            account = AgentAccountPrefs.supports(selectedProvider)
                ? AgentAccountPrefs.global(agent: selectedProvider) : "default"
            accounts = [.init(name: account, managed: false)]
        }
        .task(id: "profiles|\(provider)") {
            guard AgentAccountProfiles.supports(provider) else { return }
            await AgentAccountProfiles.refresh(provider, commandemPath: model.commandemPath)
            let loaded = AgentAccountProfiles.accounts(for: provider)
            guard !Task.isCancelled else { return }
            accounts = loaded.contains(where: { $0.name == account })
                ? loaded : loaded + [.init(name: account, managed: false)]
        }
        .task(id: "\(provider)|\(account)|\(reload)") {
            guard provider == "claude" else { return }
            loading = true
            // A Retry (reload > 0) forces past the fetch cache in case the first
            // attempt cached a miss.
            report = await CommandemUsage.fetch(commandemPath: model.commandemPath,
                                                 account: account, force: reload > 0)
            loading = false
        }
    }

    @ViewBuilder private func row(_ label: String, _ value: String) -> some View {
        HStack {
            Text(label).foregroundStyle(.secondary)
            Spacer()
            Text(value).font(.body.monospacedDigit())
        }
        .frame(maxWidth: 380)
    }

    // weekLine: the week's message/session totals + a week-over-week trend.
    private func weekLine(_ a: CommandemUsage.Activity) -> String {
        var s = "\(dialogsGrouped(a.week.messages)) msgs · \(a.week.sessions) sessions"
        if a.priorWeek.messages > 0 {
            let delta = (a.week.messages - a.priorWeek.messages) * 100 / a.priorWeek.messages
            s += "  (\(delta >= 0 ? "+" : "")\(delta)% vs prior)"
        }
        return s
    }

    // shortModelName: claude-opus-4-6-20251101 -> opus-4-6.
    private func shortModelName(_ m: String) -> String {
        var s = m.replacingOccurrences(of: "claude-", with: "")
        if let r = s.range(of: "-2025") ?? s.range(of: "-2026") {
            s = String(s[..<r.lowerBound])
        }
        return s
    }

    private func humanTokens(_ n: Int64) -> String {
        if n >= 1_000_000_000 { return String(format: "%.1fB", Double(n) / 1e9) }
        if n >= 1_000_000 { return String(format: "%.1fM", Double(n) / 1e6) }
        if n >= 1_000 { return String(format: "%.1fK", Double(n) / 1e3) }
        return "\(n)"
    }
}

struct CodexUsagePane: View {
    let commandemPath: String?
    let account: String
    private let isPreview: Bool
    @State private var report: CodexQuotaReport?
    @State private var loading = true
    @State private var reload = 0

    init(commandemPath: String?, account: String = "default",
         previewReport: CodexQuotaReport? = nil) {
        self.commandemPath = commandemPath
        self.account = account
        isPreview = previewReport != nil
        _report = State(initialValue: previewReport)
        _loading = State(initialValue: previewReport == nil)
    }

    var body: some View {
        let now = Date()
        let windows = report?.presentationWindows(now: now) ?? []
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                Text(account == "default" ? "Codex subscription quota" : "Codex quota · \(account)")
                    .font(.headline)
                Text("Live account windows reported by Codex. These percentages are subscription allowance, separate from a conversation's context-token meter.")
                    .font(.caption).foregroundStyle(.secondary)
                if loading {
                    ProgressView().controlSize(.small).padding(.vertical, 20)
                } else if windows.isEmpty {
                    ContentUnavailableCompat(
                        title: "Codex quota unavailable",
                        systemImage: "chart.bar",
                        description: "Commandem could not read a Codex allowance. Check Codex sign-in, then retry.") {
                            Button("Retry") { reload += 1 }.buttonStyle(.borderedProminent)
                        }
                } else {
                    VStack(alignment: .leading, spacing: 14) {
                        ForEach(windows) { ProviderQuotaWindowRow(window: $0, now: now) }
                    }
                    .padding(14)
                    .background(Surface.elevated.color ?? Color.secondary.opacity(0.06),
                                in: RoundedRectangle(cornerRadius: Radius.lg))
                    if let checked = Self.checkedDescription(report?.checkedAt) {
                        Text(checked).font(.caption2).foregroundStyle(.secondary)
                    }
                    Button("Refresh") { reload += 1 }
                }
                Spacer(minLength: 0)
            }
            .padding()
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .task(id: "\(account)|\(reload)") {
            guard !isPreview else { return }
            loading = true
            report = await CodexQuotaReader.shared.fetch(path: commandemPath,
                                                         account: account, force: reload > 0)
            loading = false
        }
    }

    static func checkedDescription(_ checkedAt: String?) -> String? {
        guard let checkedAt else { return nil }
        let fractional = ISO8601DateFormatter()
        fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        guard let date = fractional.date(from: checkedAt) ?? ISO8601DateFormatter().date(from: checkedAt) else {
            return "Last checked: \(checkedAt)"
        }
        return "Last checked \(date.formatted(date: .abbreviated, time: .standard))"
    }
}

struct ProviderUsageUnavailable: View {
    let provider: String
    var account: String = "default"

    static func description(for provider: String) -> String {
        switch provider {
        case "local":
            return "Local models have no subscription quota. Capacity and limits are controlled by the local model server."
        case "gemini":
            return "Gemini does not expose a subscription-quota feed through Commandem's current CLI integration. Latest-turn tokens remain visible inside each chat."
        case "antigravity":
            return "Antigravity does not currently expose a subscription-quota feed to Commandem. Latest-turn tokens remain visible inside each chat."
        default:
            return "This provider does not expose subscription usage to Commandem."
        }
    }

    var body: some View {
        VStack {
            Spacer()
            VStack(spacing: 10) {
                Image(systemName: provider == "local" ? "desktopcomputer" : "chart.bar")
                    .font(.largeTitle).foregroundStyle(.secondary)
                Text(account == "default"
                     ? "\(ChatAgentPrefs.label(provider)) usage unavailable"
                     : "\(ChatAgentPrefs.label(provider)) · \(account) usage unavailable")
                    .font(.title3)
                Text(Self.description(for: provider))
                    .font(.callout).foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }
            .padding()
            .accessibilityElement(children: .combine)
            Spacer()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

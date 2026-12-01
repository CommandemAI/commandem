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

// UsageView is the Usage pane. Its top is the ALL-AGENTS section (tokens per
// day, per project, Mission, run, model and account, from every agent archive
// Commandem can read; see UsageDashboard.swift). Below it, in a compact card,
// are the live subscription quota windows and the provider/Profile access the
// pane always had: Claude keeps its richer local-history + web detail, Codex
// uses its live quota feed, and providers whose CLIs expose no subscription
// feed get an explicit explanation instead of a misleading Claude fallback.
struct UsageView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    private let codexPreview: CodexQuotaReport?
    private let claudePreview: CommandemUsage.Report?
    private let tokensFixture: UsageTokens.Load?
    private let initialProject: String?
    private let initialPeriod: UsageTokens.Period
    /// Set when hosted as a main-window work pane: the chrome owns the title
    /// and the close control, and the fixed sheet frame becomes flexible.
    private let paneHost: WorkPaneHost?
    @Environment(\.dismiss) private var dismiss
    private var inPane: Bool { paneHost != nil }
    @State private var provider: String
    @State private var account: String
    @State private var accounts: [AgentAccountProfiles.Account]
    @State private var quota: UsageQuotaState
    private var report: CommandemUsage.Report? { quota.report(for: account) }
    private var quotaFailed: Bool { quota.didFail(for: account) }
    private var loading: Bool { quota.isLoading(for: account) }
    @State private var reload = 0
    @State private var seg = 0  // 0 = local (commandem), 1 = claude.ai live

    init(model: CommandemModel, initialProvider: String = "claude",
         initialAccount: String = "default",
         codexPreview: CodexQuotaReport? = nil,
         claudePreview: CommandemUsage.Report? = nil,
         tokensFixture: UsageTokens.Load? = nil,
         initialProject: String? = nil,
         initialPeriod: UsageTokens.Period = .week,
         paneHost: WorkPaneHost? = nil) {
        self.model = model
        self.paneHost = paneHost
        self.codexPreview = codexPreview
        self.claudePreview = claudePreview
        self.tokensFixture = tokensFixture
        self.initialProject = initialProject
        self.initialPeriod = initialPeriod
        _provider = State(initialValue: Self.normalizedProvider(initialProvider))
        let selected = initialAccount.isEmpty ? "default" : initialAccount
        _account = State(initialValue: selected)
        _accounts = State(initialValue: [.init(name: selected, managed: false)])
        _quota = State(initialValue: UsageQuotaState(account: selected, report: claudePreview))
    }

    static func normalizedProvider(_ provider: String) -> String {
        ChatAgentPrefs.all.contains(provider) ? provider : "claude"
    }

    static func preferredProvider(selected: String?, configuredDefault: String?) -> String {
        normalizedProvider(selected ?? configuredDefault ?? "claude")
    }

    var body: some View {
        let _ = RenderWatch.tick("UsageView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            if !inPane {
                HStack {
                    Text("Usage").font(.title2).bold()
                    Spacer()
                    Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
                }
                .padding()
                Divider()
            }
            ScrollView {
                VStack(alignment: .leading, spacing: Space.md) {
                    UsageDashboard(model: model, initialProject: initialProject,
                                   initialPeriod: initialPeriod, fixture: tokensFixture)
                    quotaCard
                }
                .padding()
                .frame(maxWidth: .infinity, alignment: .leading)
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
            guard provider == "claude", claudePreview == nil else { return }
            let ticket = quota.begin(account: account)
            let r = await CommandemUsage.fetch(commandemPath: model.commandemPath,
                                               account: account, force: reload > 0)
            guard !Task.isCancelled else { return }
            quota.finish(r, request: ticket)
        }
    }

    // MARK: Quota section

    /// Provider and Profile pickers, then the live windows for the selected
    /// provider, in one compact card.
    private var quotaCard: some View {
        HomeCard("Live quota windows", systemImage: "gauge.medium") {
            HStack(spacing: Space.sm) {
                Picker("Provider", selection: $provider) {
                    ForEach(ChatAgentPrefs.all.filter { !ACPPresetAgents.isPreset($0) }, id: \.self) { agent in
                        Text(ChatAgentPrefs.label(agent)).tag(agent)
                    }
                }
                .pickerStyle(.menu).labelsHidden().frame(width: 130)
                .accessibilityLabel("Provider")
                if AgentAccountProfiles.supports(provider), provider != "claude" || seg == 0 {
                    Picker("Profile", selection: $account) {
                        ForEach(accounts) { profile in
                            Text(profile.name == "default" ? "Default Profile" : profile.name).tag(profile.name)
                        }
                    }
                    .pickerStyle(.menu).labelsHidden().frame(width: 140)
                    .accessibilityLabel("Profile")
                    .help("Usage is scoped to this \(ChatAgentPrefs.label(provider)) Profile")
                }
                if provider == "claude" {
                    Picker("Source", selection: $seg) {
                        Text("Local").tag(0)
                        Text("claude.ai").tag(1)
                    }
                    .pickerStyle(.segmented).labelsHidden().frame(width: 150)
                    .accessibilityLabel("Source")
                }
                Spacer(minLength: 0)
            }
            if provider == "codex" {
                CodexUsagePane(commandemPath: model.commandemPath, account: account,
                               previewReport: codexPreview, embedded: true)
            } else if provider != "claude" {
                ProviderUsageUnavailable(provider: provider, account: account, embedded: true,
                                         activity: ProviderUsageUnavailable.activity(rows: AccountUsageStore.shared.rows, provider: provider, account: account))
            } else if seg == 1 {
                ClaudeUsagePane().frame(height: 420)
            } else {
                claudeQuota
            }
        }
    }

    @ViewBuilder private var claudeQuota: some View {
        if loading {
            ProgressView().controlSize(.small)
        } else if quotaFailed && report == nil {
            HomeFailureLine(source: "Claude quota", onRetry: { quota.loading = true; reload += 1 })
        } else if let r = report {
            let now = Date()
            let windows = ClaudeQuotaPresentation.windows(usage: r, rateLimit: nil)
            if let real = r.real, !windows.isEmpty {
                VStack(alignment: .leading, spacing: 10) {
                    ForEach(windows) { ProviderQuotaWindowRow(window: $0, now: now) }
                }
                Text(real.capturedAt == nil ? "Exact percentages come from Claude's own /usage."
                     : "Exact percentages from Claude's own /usage, read \(real.ageShort).")
                    .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            } else if !windows.isEmpty {
                VStack(alignment: .leading, spacing: 10) {
                    ForEach(windows) { ProviderQuotaWindowRow(window: $0, now: now) }
                }
                Text("No exact percentage is cached for this Profile yet, so only the limit state is shown.")
                    .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            } else {
                Text("No quota window has been reported yet. Run a Claude chat to record one.")
                    .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            }
            if let w = r.window, let e = w.estimate, let p = w.pctUsed {
                let tone: Color = w.overage || p >= 100 ? StatusPalette.bad
                    : (p >= 80 ? StatusPalette.warn : HomeType.secondaryColor)
                Text("Estimated headroom: at least \(p)% used, from \(e.samples) observed limit hit\(e.samples == 1 ? "" : "s"). An estimate from Commandem's own runs, not the account's figure.")
                    .font(HomeType.secondary).foregroundStyle(tone)
            }
        }
    }
}

struct CodexUsagePane: View {
    let commandemPath: String?
    let account: String
    /// Inside the Usage pane's quota card: no ScrollView of its own, no
    /// duplicate title.
    private let embedded: Bool
    private let isPreview: Bool
    @State private var report: CodexQuotaReport?
    @State private var loading = true
    @State private var reload = 0

    init(commandemPath: String?, account: String = "default",
         previewReport: CodexQuotaReport? = nil, embedded: Bool = false) {
        self.commandemPath = commandemPath
        self.account = account
        self.embedded = embedded
        isPreview = previewReport != nil
        _report = State(initialValue: previewReport)
        _loading = State(initialValue: previewReport == nil)
    }

    var body: some View {
        let now = Date()
        let windows = report?.presentationWindows(now: now) ?? []
        let content = VStack(alignment: .leading, spacing: 14) {
            if !embedded {
                Text(account == "default" ? "Codex subscription quota" : "Codex quota · \(account)")
                    .font(.headline)
            }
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
            if !embedded { Spacer(minLength: 0) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        Group {
            if embedded { content } else { ScrollView { content.padding() } }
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
    /// Inside the Usage pane's quota card: a compact line, not a centred page.
    var embedded: Bool = false
    /// What the provider's own local log says this account did (Antigravity only), from the fleet row.
    var activity: String? = nil

    /// The activity half of an Antigravity fleet row's source text, or nil when there is no such row.
    static func activity(rows: [FleetUsageRow]?, provider: String, account: String) -> String? {
        guard provider == "antigravity",
              let row = ProfileUsageText.subscriptionRows(rows ?? [], provider: provider, account: account).first else { return nil }
        let marker = "; quota percentage and reset are not reported"
        let text = row.source.components(separatedBy: marker).first ?? row.source
        return text.isEmpty ? nil : text
    }

    static func description(for provider: String) -> String {
        switch provider {
        case "local":
            return "Local models have no subscription quota. Capacity and limits are controlled by the local model server."
        case "gemini":
            return "Gemini does not expose a subscription-quota feed through Commandem's current CLI integration. Latest-turn tokens remain visible inside each chat."
        case "antigravity":
            return "Antigravity does not currently expose a subscription-quota feed to Commandem, so there is no percentage or reset to show. Latest-turn tokens remain visible inside each chat."
        default:
            return "This provider does not expose subscription usage to Commandem."
        }
    }

    var body: some View {
        if embedded {
            HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                Image(systemName: provider == "local" ? "desktopcomputer" : "chart.bar")
                    .foregroundStyle(HomeType.secondaryColor).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(account == "default"
                         ? "\(ChatAgentPrefs.label(provider)) usage unavailable"
                         : "\(ChatAgentPrefs.label(provider)) · \(account) usage unavailable")
                        .font(.callout.weight(.semibold))
                    Text(Self.description(for: provider))
                        .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    if let activity {
                        Text(activity).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    }
                }
            }
            .accessibilityElement(children: .combine)
        } else { fullBody }
    }

    private var fullBody: some View {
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
                if let activity {
                    Text(activity).font(.callout).foregroundStyle(.secondary).multilineTextAlignment(.center)
                }
            }
            .padding()
            .accessibilityElement(children: .combine)
            Spacer()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

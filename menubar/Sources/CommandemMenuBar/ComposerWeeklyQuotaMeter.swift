import SwiftUI

/// Owner SPEC composer-strip-v2: weekly thresholds deliberately differ from the
/// older multi-window chips. Keep this pure so the tab hover can share them.
struct ComposerWeeklyQuotaPresentation {
    enum Tone: Equatable {
        case good, warn, bad, unavailable

        var color: Color {
            switch self {
            case .good: return StatusPalette.good
            case .warn: return StatusPalette.warn
            case .bad: return StatusPalette.bad
            case .unavailable: return .secondary
            }
        }
    }

    let tone: Tone
    let percentageText: String
    let fillFraction: Double
    let stale: Bool

    init(window: ProviderQuotaWindow?) {
        stale = window?.stale ?? false
        guard let window else {
            tone = .unavailable; percentageText = "?"; fillFraction = 0
            return
        }
        guard let value = window.usedPercentage else {
            // A fresh overage signal is evidence even without an exact percent.
            tone = window.overage && !window.stale ? .bad : .unavailable
            percentageText = "?"; fillFraction = 0
            return
        }
        guard value.isFinite, value >= 0 else {
            tone = .unavailable; percentageText = "?"; fillFraction = 0
            return
        }
        // Bound before integer formatting/conversion, including enormous finite values.
        percentageText = value > 999 ? "999+%" : "\(Int(value.rounded()))%"
        fillFraction = min(value / 100, 1)
        if window.stale { tone = .unavailable }
        else if window.overage || value >= 90 { tone = .bad }
        else if value >= 70 { tone = .warn }
        else { tone = .good }
    }

    /// Missing reports are unknown, not proof of a provider without a weekly
    /// allowance. Once Codex supplies a report, absence of 7d hides the meter.
    /// Claude's shared builder always supplies its known 7d window, even when
    /// its exact percentage is unavailable. Other providers have no such contract.
    static func select(agent: String, claudeWindows: [ProviderQuotaWindow],
                       codexWindows: [ProviderQuotaWindow], hasCodexReport: Bool) -> Self? {
        switch agent {
        case "claude": return Self(window: claudeWindows.first { $0.tag == "7d" })
        case "codex":
            let weekly = codexWindows.first { $0.tag == "7d" }
            guard weekly != nil || !hasCodexReport else { return nil }
            return Self(window: weekly)
        default: return nil
        }
    }

    /// Whose number the chip shows. An empty or "default" account is the
    /// default Claude/Codex profile, named so two panes on different logins
    /// never read as one account (2026-11-30: 11% vs 4% taken as the same).
    static func accountLabel(_ account: String) -> String {
        let trimmed = account.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? "default" : trimmed
    }

    /// Second chip line. A stale reading says so instead of posing as current.
    static func chipSubtitle(account: String, stale: Bool) -> String {
        let label = accountLabel(account)
        return stale ? "stale \u{B7} \(label)" : label
    }

    private static let stamp: DateFormatter = {
        let f = DateFormatter()
        f.dateStyle = .medium; f.timeStyle = .short
        return f
    }()

    /// Tooltip lead: account, window, as-of and reset, each stated or "unknown".
    static func hoverContext(account: String, asOf: Date?, resetsAt: Date?,
                             stale: Bool, now: Date) -> String {
        let label = accountLabel(account)
        let who = label == "default" ? "default profile" : label
        func when(_ date: Date?) -> String {
            guard let date, date.timeIntervalSince1970.isFinite,
                  abs(date.timeIntervalSince1970) < 10_000_000_000 else { return "unknown" }
            return stamp.string(from: date)
        }
        var lines = ["Account: \(who)", "Window: weekly (7 days)",
                     "As of: \(when(asOf))", "Resets: \(when(resetsAt))"]
        if stale { lines.append("This reading is stale; it is not the current value.") }
        return lines.joined(separator: "\n")
    }

    /// Existing tooltip/detail builders convert numbers to Int. Validate before
    /// reuse so malformed provider values cannot trap on this new render path.
    static func canUseExistingDetails(_ windows: [ProviderQuotaWindow]) -> Bool {
        windows.allSatisfy { window in
            let percentageSafe = window.usedPercentage.map {
                $0.isFinite && $0 >= 0 && $0 < Double(Int.max) / 2
            } ?? true
            let resetSafe = window.resetsAt.map {
                $0.timeIntervalSince1970.isFinite && abs($0.timeIntervalSince1970) < 10_000_000_000
            } ?? true
            return percentageSafe && resetSafe
        }
    }

    /// The supplied Claude callback also formats model-specific raw values
    /// absent from the shared 5h/7d windows. Admit all four before invoking it.
    static func canUseClaudeDetails(real: CommandemUsage.Real?, windows: [ProviderQuotaWindow]) -> Bool {
        let rawValues = [real?.fiveHour?.usedPercentage, real?.sevenDay?.usedPercentage,
                         real?.sevenDayOpus?.usedPercentage, real?.sevenDaySonnet?.usedPercentage]
        return canUseExistingDetails(windows) && rawValues.compactMap { $0 }.allSatisfy {
            $0.isFinite && $0 >= 0 && $0 < Double(Int.max) / 2
        }
    }

    static func safeDetailWindows(_ windows: [ProviderQuotaWindow]) -> [ProviderQuotaWindow] {
        windows.map { window in
            guard !canUseExistingDetails([window]) else { return window }
            return ProviderQuotaWindow(tag: window.tag, title: window.title, usedPercentage: nil,
                                       status: "", overage: window.overage, stale: window.stale,
                                       resetsAt: nil)
        }
    }
}

/// All rate-limit/token reads stay in this isolated leaf. It borrows reports
/// already fetched by ChatPaneView; no task, timer, preferences or provider work.
struct ComposerWeeklyQuotaMeter: View {
    static let maxWidth: CGFloat = 64

    /// Visible chip is a gauge plus the percent. Account, window, reset and
    /// context tokens stay on the hover, because the word Weekly plus the
    /// account line was cut off in the strip-width panel (2026-11-27).
    struct VisibleChip: Equatable {
        let percentageText: String
        let fillFraction: Double
        let showsWeeklyWord: Bool
        let showsAccountLine: Bool
    }

    static func visibleChip(percentageText: String, fillFraction: Double) -> VisibleChip {
        VisibleChip(percentageText: percentageText, fillFraction: min(max(fillFraction, 0), 1),
                    showsWeeklyWord: false, showsAccountLine: false)
    }

    static func contextTokenLine(promptTokens: Int, contextWindow: Int) -> String? {
        guard contextWindow > 0, promptTokens >= 0 else { return nil }
        return "Context: \(promptTokens) of \(contextWindow) tokens."
    }

    static func percentageLabel(_ percentageText: String) -> Text {
        Text(percentageText).font(Typography.compactQuotaValue)
    }

    let chat: CommandemChat
    let agent: String
    let claudeUsage: CommandemUsage.Report?
    let codexQuota: CodexQuotaReport?
    /// The pane's provider account; empty or "default" is the default profile.
    var account: String = "default"
    /// Secondary line when this tab works on a different account than the one shown.
    var otherTabAccount: String? = nil
    var claudeDetail: () -> AnyView = { AnyView(EmptyView()) }
    /// Enables the popover's "See usage details" link (nil: no link).
    var model: CommandemModel? = nil
    @State private var showDetail = false

    var body: some View {
        let now = Date()
        let claudeWindows = agent == "claude"
            ? ClaudeQuotaPresentation.windows(usage: claudeUsage, rateLimit: chat.rateLimit) : []
        // Reuse reset-based stale flags. checkedAt is displayed by existing help;
        // it supplies no age-based stale contract, so do not invent one here.
        let codexWindows = codexQuota?.presentationWindows(now: now) ?? []
        if let meter = ComposerWeeklyQuotaPresentation.select(agent: agent, claudeWindows: claudeWindows,
                                                              codexWindows: codexWindows,
                                                              hasCodexReport: codexQuota != nil) {
            let chip = Self.visibleChip(percentageText: meter.percentageText, fillFraction: meter.fillFraction)
            Button { showDetail.toggle() } label: {
                HStack(spacing: 4) {
                    CompactFillGauge(fraction: chip.fillFraction, color: meter.tone.color)
                    if chip.showsWeeklyWord {
                        Text("Weekly").foregroundStyle(.secondary)
                    }
                    Self.percentageLabel(chip.percentageText).foregroundStyle(meter.tone.color)
                    if chip.showsAccountLine {
                        Text(ComposerWeeklyQuotaPresentation.chipSubtitle(account: account, stale: meter.stale))
                            .foregroundStyle(.secondary).lineLimit(1)
                    }
                }
                .font(.system(size: 9, weight: .semibold))
                .frame(width: Self.maxWidth, height: 16)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(hoverHelp(meter: meter, claudeWindows: claudeWindows, codexWindows: codexWindows, now: now))
            .accessibilityLabel("Weekly quota: \(chip.percentageText) used, \(ComposerWeeklyQuotaPresentation.chipSubtitle(account: account, stale: meter.stale))")
            .accessibilityIdentifier("composer.weeklyQuota")
            .popover(isPresented: $showDetail, arrowEdge: .bottom) {
                if showDetail {
                    VStack(alignment: .leading, spacing: 8) {
                    if agent == "claude" {
                        if ComposerWeeklyQuotaPresentation.canUseClaudeDetails(
                            real: claudeUsage?.real, windows: claudeWindows) {
                            claudeDetail()
                        } else {
                            Text("Quota details unavailable: invalid provider percentages or reset data.")
                                .font(.caption).foregroundStyle(.secondary)
                                .padding(14).frame(width: 300)
                        }
                    }
                    else {
                        CodexQuotaIndicator.detailPopover(
                            account: codexQuota?.account ?? "default",
                            windows: ComposerWeeklyQuotaPresentation.safeDetailWindows(codexWindows),
                            checked: codexQuota != nil, now: now,
                            inputTokens: chat.promptTokens, outputTokens: chat.outputTokens,
                            tokensReported: chat.tokenUsageReported)
                    }
                    SeeUsageDetailsButton(model: model, isPresented: $showDetail)
                        .padding(.horizontal, 14).padding(.bottom, 10)
                    }
                }
            }
        }
    }

    private func hoverHelp(meter: ComposerWeeklyQuotaPresentation,
                           claudeWindows: [ProviderQuotaWindow], codexWindows: [ProviderQuotaWindow],
                           now: Date) -> String {
        let safe = ComposerWeeklyQuotaPresentation.canUseExistingDetails(
            agent == "claude" ? claudeWindows : codexWindows)
        let text = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: agent, claudeUsage: safe ? claudeUsage : nil, codexQuota: safe ? codexQuota : nil,
            rateLimit: safe ? chat.rateLimit : nil, promptTokens: chat.promptTokens,
            outputTokens: chat.outputTokens, tokenUsageReported: chat.tokenUsageReported,
            contextLabel: "", hasContext: false, now: now)
        let headline = meter.percentageText == "?"
            ? "Weekly quota: exact percentage unavailable."
            : "Weekly \(meter.percentageText) used\(meter.stale ? " (stale)" : "")."
        let asOf: Date? = agent == "claude"
            ? claudeUsage?.real?.capturedAt.flatMap { ISO8601DateFormatter().date(from: $0) }
            : codexQuota.flatMap { ISO8601DateFormatter().date(from: $0.checkedAt) }
        let reset = (agent == "claude" ? claudeWindows : codexWindows).first { $0.tag == "7d" }?.resetsAt
        let context = ComposerWeeklyQuotaPresentation.hoverContext(
            account: account, asOf: asOf, resetsAt: reset, stale: meter.stale, now: now)
        var detail = headline + "\n" + context
        if let line = Self.contextTokenLine(promptTokens: chat.promptTokens, contextWindow: chat.contextWindow) {
            detail += "\n" + line
        }
        if let otherTabAccount, !otherTabAccount.isEmpty {
            detail += "\n" + otherTabAccount
        }
        return detail + "\n\n" + text
            + (safe ? "" : "\nInvalid quota detail values are unavailable.")
    }
}

/// A 14-point fill, not a word. The percent sits beside it.
private struct CompactFillGauge: View {
    let fraction: Double
    let color: Color
    var body: some View {
        let width: CGFloat = 14
        let clamped = min(max(fraction, 0), 1)
        ZStack(alignment: .leading) {
            Capsule().fill(Color.secondary.opacity(0.28))
            Capsule().fill(color).frame(width: width * clamped)
        }
        .frame(width: width, height: 6)
        .accessibilityHidden(true)
    }
}

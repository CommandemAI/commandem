import Foundation
import SwiftUI

/// Provider-neutral quota vocabulary used by every chat composer. Providers
/// still own how quota is fetched; this type owns how equal states look and
/// read once they reach the UI.
struct ProviderQuotaWindow: Identifiable, Equatable {
    let tag: String
    let title: String
    let usedPercentage: Double?
    let status: String
    let overage: Bool
    let stale: Bool
    let resetsAt: Date?

    var id: String { tag }
}

enum ProviderQuotaTone: Equatable {
    case healthy
    case caution
    case warning
    case critical
    case unavailable

    var color: Color {
        switch self {
        case .healthy: return .green
        case .caution: return .yellow
        case .warning: return .orange
        case .critical: return .red
        case .unavailable: return .secondary
        }
    }
}

enum ProviderQuotaPresentation {
    static func tone(for window: ProviderQuotaWindow) -> ProviderQuotaTone {
        if window.stale { return .unavailable }
        if window.status == "rejected" { return .critical }
        if window.overage { return .warning }
        if window.status == "allowed_warning" { return .caution }
        guard let percentage = window.usedPercentage else {
            return window.status.isEmpty ? .unavailable : .healthy
        }
        if percentage >= 100 { return .critical }
        if percentage >= 85 { return .warning }
        if percentage >= 60 { return .caution }
        return .healthy
    }

    static func statusWords(_ status: String) -> String {
        switch status {
        case "allowed": return "OK"
        case "allowed_warning": return "approaching limit"
        case "rejected": return "limit reached"
        case "": return "unavailable"
        default: return status
        }
    }

    static func resetPhrase(_ date: Date?, stale: Bool, now: Date) -> String {
        if stale { return "reset since last check" }
        guard let date else { return "" }
        let seconds = date.timeIntervalSince(now)
        if seconds <= 0 { return "resetting" }
        let hours = Int(seconds) / 3600
        let minutes = (Int(seconds) % 3600) / 60
        let relative = hours > 0 ? "in \(hours)h\(String(format: "%02d", minutes))m" : "in \(minutes)m"
        let sameDay = Calendar.current.isDate(date, inSameDayAs: now)
        let absolute = date.formatted(date: sameDay ? .omitted : .abbreviated, time: .shortened)
        return "resets \(relative) (\(absolute))"
    }

    static func windowLine(_ window: ProviderQuotaWindow, now: Date) -> String {
        var line = "\(window.title): "
        if let percentage = window.usedPercentage {
            line += "\(Int(percentage.rounded()))% used"
        } else {
            line += statusWords(window.status)
        }
        if window.overage { line += " (overage)" }
        let reset = resetPhrase(window.resetsAt, stale: window.stale, now: now)
        if !reset.isEmpty { line += " · \(reset)" }
        return line
    }

    static func tokenDetail(input: Int, output: Int, reported: Bool) -> String {
        guard reported else { return "Latest-turn tokens: unavailable (not reported by the provider yet)." }
        return "Latest-turn tokens: \(input.formatted()) input · \(output.formatted()) output"
    }

    static func help(provider: String, windows: [ProviderQuotaWindow], now: Date,
                     inputTokens: Int, outputTokens: Int, tokensReported: Bool,
                     footer: [String] = []) -> String {
        var lines = ["\(provider) subscription quota;\nnot the conversation context (token meter, top-right).", ""]
        if windows.isEmpty {
            lines.append("Quota unavailable.\nCheck \(provider) sign-in; retrying while this chat is visible.")
        } else {
            lines.append(contentsOf: windows.map { windowLine($0, now: now) })
        }
        lines.append("")
        lines.append(tokenDetail(input: inputTokens, output: outputTokens, reported: tokensReported))
        if !footer.isEmpty {
            lines.append("")
            lines.append(contentsOf: footer)
        }
        return lines.joined(separator: "\n")
    }
}

/// Claude's own two-window (5h session + 7d weekly) quota presentation,
/// factored out of ChatPaneView (ChatComposerViews.swift) so the composer's
/// click popover (`usageIndicator`/`usageHelp`, unchanged) and the status
/// strip's HOVER tooltip (ChatHeaderTelemetry.swift, added for the "usage
/// info on mouseover" request -- the composer redesign's doc comment always
/// promised "details on hover/click" but only click ever shipped) build the
/// identical windows/help text from one place, never two copies that can
/// drift apart.
///
/// Pure: every input is an explicit parameter, nothing is read off `chat`/
/// `usage` here. That is deliberate, not incidental -- `rateLimit`/
/// `promptTokens`/`outputTokens` are CommandemChat properties that update on
/// every `usage`/`result` stream event (not every streamed token, but far
/// more often than this type's own non-hot inputs), so the READ of them must
/// happen inside whichever View's own body actually needs it, to keep that
/// leaf's render-perf isolation intact (see ChatHeaderTelemetry's header
/// comment). This type only decides what the text SAYS once the caller has
/// already done that read.
enum ClaudeQuotaPresentation {
    static func lightWindow(type: String, cached: [CommandemUsage.LightWindow]?,
                            live: CommandemChat.RateLimit?) -> CommandemUsage.LightWindow? {
        if let cached = cached?.first(where: { $0.type == type }) { return cached }
        guard let live, live.type == type else { return nil }
        return .init(type: type, status: live.status, overage: live.overage,
                     resetsAt: live.resetsAt.map { ISO8601DateFormatter().string(from: $0) } ?? "",
                     stale: live.resetsAt.map { $0 < Date() } ?? false)
    }

    static func window(tag: String, title: String, exact: Double?,
                       live: CommandemUsage.LightWindow?, staleOverride: Bool) -> ProviderQuotaWindow {
        let reset = live.flatMap { ISO8601DateFormatter().date(from: $0.resetsAt) }
        return ProviderQuotaWindow(tag: tag, title: title, usedPercentage: exact,
                                   status: live?.status ?? "", overage: live?.overage ?? false,
                                   stale: (live?.stale ?? false) || staleOverride,
                                   resetsAt: reset)
    }

    static func windows(usage: CommandemUsage.Report?,
                        rateLimit: CommandemChat.RateLimit?) -> [ProviderQuotaWindow] {
        let staleOverride = usage?.real?.isStale ?? false
        let fiveLive = lightWindow(type: "five_hour", cached: usage?.windows, live: rateLimit)
        let weekly = window(tag: "7d", title: "Weekly (7d)", exact: usage?.real?.sevenDay?.usedPercentage,
                            live: lightWindow(type: "seven_day", cached: usage?.windows, live: rateLimit),
                            staleOverride: staleOverride)
        // A weekly-only plan reports no 5h window. With no 5h evidence at all
        // (no exact percentage and no live/cached limit event) there is no row:
        // an "unavailable" Session row would fabricate a window.
        guard usage?.real?.fiveHour != nil || fiveLive != nil else { return [weekly] }
        return [
            window(tag: "5h", title: "Session (5h)", exact: usage?.real?.fiveHour?.usedPercentage,
                   live: fiveLive, staleOverride: staleOverride),
            weekly,
        ]
    }

    static func help(usage: CommandemUsage.Report?, rateLimit: CommandemChat.RateLimit?,
                     promptTokens: Int, outputTokens: Int, tokenUsageReported: Bool,
                     now: Date = Date()) -> String {
        var footer: [String] = []
        if let r = usage?.real {
            let windowNames = [r.fiveHour != nil ? "5h" : nil, r.sevenDay != nil ? "7d" : nil]
                .compactMap { $0 }.joined(separator: " and ")
            if !windowNames.isEmpty, !r.ageShort.isEmpty {
                footer.append("Reading: \(windowNames) windows, captured \(r.ageShort);\nthe same for every chat on this Account.")
            }
            if r.isStale {
                footer.append("Exact percentages are \(r.ageShort) old and may be stale;\nrefresh them from an interactive terminal.")
            }
        } else if usage?.windows?.isEmpty ?? true, let w = usage?.window {
            let pct = w.pctUsed ?? 0
            footer.append("Activity estimate: ~\(pct)% of the current window;\nexact percentages need an interactive terminal.")
        } else if usage?.real == nil {
            footer.append("No exact percentage is cached for this Account yet;\nRefresh exact % runs one minimal provider turn.")
        }
        if let rl = rateLimit {
            footer.append("Live limit: \(rl.status)" + (rl.overage ? " (on overage)" : ""))
        }
        return ProviderQuotaPresentation.help(provider: "Claude",
                                              windows: windows(usage: usage, rateLimit: rateLimit),
                                              now: now, inputTokens: promptTokens,
                                              outputTokens: outputTokens,
                                              tokensReported: tokenUsageReported, footer: footer)
    }
}

struct ProviderQuotaChip: View {
    let window: ProviderQuotaWindow

    static func percentageLabel(_ percentage: Double) -> Text {
        Text(String(Int(percentage.rounded())) + "%")
            .font(Typography.compactQuotaValue)
    }

    var body: some View {
        let tone = ProviderQuotaPresentation.tone(for: window)
        HStack(spacing: 3) {
            Text(window.tag)
                .font(.system(size: 9, weight: .semibold))
                .foregroundStyle(.secondary)
            if let percentage = window.usedPercentage {
                Self.percentageLabel(percentage)
                    .foregroundStyle(tone.color)
            } else {
                Circle().fill(tone.color).frame(width: 6, height: 6)
            }
        }
    }
}

struct ProviderQuotaWindowRow: View {
    let window: ProviderQuotaWindow
    let now: Date

    var body: some View {
        let tone = ProviderQuotaPresentation.tone(for: window)
        VStack(alignment: .leading, spacing: 3) {
            HStack {
                Text(window.title).font(.subheadline.weight(.semibold))
                Spacer()
                if let percentage = window.usedPercentage {
                    Text("\(Int(percentage.rounded()))%")
                        .font(.subheadline.weight(.semibold))
                        .monospacedDigit()
                        .foregroundStyle(tone.color)
                } else {
                    Text(ProviderQuotaPresentation.statusWords(window.status))
                        .font(.caption)
                        .foregroundStyle(tone.color)
                }
            }
            if let percentage = window.usedPercentage {
                GeometryReader { geometry in
                    ZStack(alignment: .leading) {
                        Capsule().fill(Color.secondary.opacity(0.2))
                        Capsule().fill(tone.color)
                            .frame(width: geometry.size.width * min(max(percentage / 100, 0), 1))
                    }
                }
                .frame(height: 5)
            }
            let reset = ProviderQuotaPresentation.resetPhrase(window.resetsAt,
                                                               stale: window.stale,
                                                               now: now)
            if !reset.isEmpty {
                Text(reset).font(.caption2).foregroundStyle(.secondary)
            }
        }
    }
}

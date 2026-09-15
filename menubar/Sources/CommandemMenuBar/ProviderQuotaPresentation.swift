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
        var lines = ["\(provider) subscription quota; not the conversation context (token meter, top-right)."]
        if windows.isEmpty {
            lines.append("Quota unavailable. Check \(provider) sign-in; retrying while this chat is visible.")
        } else {
            lines.append(contentsOf: windows.map { windowLine($0, now: now) })
        }
        lines.append(tokenDetail(input: inputTokens, output: outputTokens, reported: tokensReported))
        lines.append(contentsOf: footer)
        return lines.joined(separator: "\n")
    }
}

struct ProviderQuotaChip: View {
    let window: ProviderQuotaWindow

    var body: some View {
        let tone = ProviderQuotaPresentation.tone(for: window)
        HStack(spacing: 3) {
            Text(window.tag)
                .font(.system(size: 9, weight: .semibold))
                .foregroundStyle(.secondary)
            if let percentage = window.usedPercentage {
                Text("\(Int(percentage.rounded()))%")
                    .font(.system(size: 10, weight: .semibold))
                    .monospacedDigit()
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

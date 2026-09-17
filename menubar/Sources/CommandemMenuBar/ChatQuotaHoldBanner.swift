import SwiftUI

/// The ONE surface for a provider-limit episode (owner report 2026-09-14:
/// three stacked red lines plus a transcript bubble per retry). Replaces the
/// error row and the rate-limit headroom line while `chat.quotaHold` is set.
/// Every affordance is a decision, not a wall: switch the session to another
/// agent (held messages ride along), arm auto-send at the reset, or send
/// anyway. Pure over its inputs; the pane owns the agent binding.
struct ChatQuotaHoldBanner: View, Equatable {
    let hold: CommandemChat.QuotaHold
    let heldCount: Int
    let currentAgent: String
    let now: Date
    let onSendAtReset: (Bool) -> Void
    let onSendNow: () -> Void
    let onSwitchAgent: (String) -> Void
    let onDismiss: () -> Void

    static func == (a: Self, b: Self) -> Bool {
        a.hold == b.hold && a.heldCount == b.heldCount && a.currentAgent == b.currentAgent
            && Int(a.now.timeIntervalSince1970 / 60) == Int(b.now.timeIntervalSince1970 / 60)
    }

    static func headline(hold: CommandemChat.QuotaHold, heldCount: Int, now: Date) -> String {
        var parts: [String] = []
        parts.append(hold.kind == .credits ? "Provider out of credits" : "Session limit")
        if heldCount > 0 { parts.append("\(heldCount) held") }
        if let at = hold.resetsAt {
            let f = DateFormatter(); f.timeStyle = .short; f.dateStyle = .none
            parts.append("resets \(f.string(from: at)) (in \(relative(at, now: now)))")
        }
        if hold.hits > 1 { parts.append("hit \(hold.hits)x") }
        return parts.joined(separator: " · ")
    }

    static func relative(_ at: Date, now: Date) -> String {
        let s = max(0, at.timeIntervalSince(now))
        if s < 60 { return "<1m" }
        let h = Int(s) / 3600, m = (Int(s) % 3600) / 60
        return h > 0 ? "\(h)h \(m)m" : "\(m)m"
    }

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: hold.kind == .credits ? "creditcard.trianglebadge.exclamationmark" : "hourglass")
                .accessibilityHidden(true)
            Text(Self.headline(hold: hold, heldCount: heldCount, now: now))
                .font(.caption)
                .lineLimit(1)
                .help(hold.reason)
                .frame(maxWidth: .infinity, alignment: .leading)
            if hold.resetsAt != nil {
                Toggle("Send at reset", isOn: Binding(get: { hold.sendAtReset }, set: onSendAtReset))
                    .toggleStyle(.checkbox)
                    .font(.caption)
                    .help("Deliver the held messages automatically when the limit resets")
            }
            Menu("Switch agent") {
                ForEach(AgentModelPreferences.visibleAgents(selected: currentAgent)
                    .filter { $0 != currentAgent }, id: \.self) { a in
                    Button(ChatAgentPrefs.label(a)) { onSwitchAgent(a) }
                }
            }
            .font(.caption)
            .fixedSize()
            .help("Continue this conversation on another agent; held messages go with it")
            if heldCount > 0 {
                Button("Send anyway") { onSendNow() }
                    .font(.caption)
                    .help("Deliver the held messages now, ignoring the limit")
            }
            Button { onDismiss() } label: { Image(systemName: "xmark").font(.caption2) }
                .buttonStyle(.plain)
                .help("Dismiss the hold (held messages stay queued)")
        }
        .foregroundStyle(.orange)
        .padding(.horizontal, Space.sm)
        .accessibilityLabel("Quota hold: \(Self.headline(hold: hold, heldCount: heldCount, now: now))")
    }
}

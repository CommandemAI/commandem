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
    let window: String?
    let now: Date
    let combineCount: Int?
    var resumeDetail: String? = nil
    /// Docked in the bottom limit bar: the bar owns the headline text, so only
    /// the controls render here.
    var compact = false
    /// Another account of this provider that can take over (nil: none).
    var switchOffer: AccountSwitchOffer? = nil
    var onSwitchAccount: (AccountSwitchOffer) -> Void = { _ in }
    var onOpenUsage: (() -> Void)? = nil
    let onSendAtReset: (Bool) -> Void
    let onCombine: () -> Void
    let onSendNow: () -> Void
    let onSwitchAgent: (String) -> Void
    let onDismiss: () -> Void

    static func == (a: Self, b: Self) -> Bool {
        a.compact == b.compact && a.hold == b.hold && a.heldCount == b.heldCount && a.currentAgent == b.currentAgent
            && a.window == b.window
            && a.combineCount == b.combineCount
            && a.resumeDetail == b.resumeDetail && a.switchOffer == b.switchOffer
            && Int(a.now.timeIntervalSince1970 / 60) == Int(b.now.timeIntervalSince1970 / 60)
    }

    static func headline(hold: CommandemChat.QuotaHold, heldCount: Int, currentAgent: String,
                         window: String?, now: Date) -> String {
        var parts: [String] = []
        let provider = ChatAgentPrefs.label(currentAgent)
        if hold.kind == .credits {
            parts.append("\(provider) · out of credits")
        } else if let window, !window.isEmpty {
            parts.append("\(provider) · \(humanRateWindow(window))")
        } else {
            // A generic provider refusal does not identify a reset window.
            // Calling it a "Session limit" falsely implies a five-hour cap
            // and, without the provider, can attribute another pane's limit
            // to the agent the owner is currently watching.
            parts.append("\(provider) · usage limit")
        }
        if heldCount > 0 { parts.append("\(heldCount) held") }
        if let at = hold.resetsAt, hold.resumeSource == .recheck {
            let f = DateFormatter(); f.timeStyle = .short; f.dateStyle = .none
            parts.append("checking again \(f.string(from: at))")
        } else if let at = hold.resetsAt {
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
        if compact {
            HStack(spacing: Space.sm) { controls }
                .foregroundStyle(.orange)
        } else {
            fullBody
        }
    }

    private var fullBody: some View {
        HStack(alignment: .top, spacing: Space.sm) {
            Image(systemName: hold.kind == .credits ? "creditcard.trianglebadge.exclamationmark" : "hourglass")
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: Space.xs) {
                Text(Self.headline(hold: hold, heldCount: heldCount, currentAgent: currentAgent,
                                   window: window, now: now))
                    .font(.caption)
                    .lineLimit(1)
                    .help(hold.reason)
                if let resumeDetail {
                    Text(resumeDetail)
                        .font(.caption2)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            controls
        }
        .foregroundStyle(.orange)
        .padding(.horizontal, Space.sm)
        .accessibilityLabel("Quota hold: \(Self.headline(hold: hold, heldCount: heldCount, currentAgent: currentAgent, window: window, now: now))\(resumeDetail.map { ". " + $0 } ?? "")")
    }

    @ViewBuilder private var controls: some View {
        if compact {
            // The dock replaces the old notice row, whose primary action was
            // the account switch, else Open Usage. Keep that one tap visible.
            if let switchOffer {
                Button(switchOffer.buttonTitle) { onSwitchAccount(switchOffer) }
                    .font(.caption)
            } else if let onOpenUsage {
                Button("Open Usage") { onOpenUsage() }
                    .font(.caption)
            }
        }
        Menu("When a limit hits") {
            // The notice row carries the switch as its primary action; the
            // menu repeats it and keeps Open Usage reachable without
            // widening this row.
            if let switchOffer {
                Button(switchOffer.buttonTitle) { onSwitchAccount(switchOffer) }
                if let onOpenUsage { Button("Open Usage") { onOpenUsage() } }
                Divider()
            }
            if hold.resetsAt != nil {
                Button {
                    onSendAtReset(true)
                } label: {
						menuCheck("Wait, then send", selected: hold.sendAtReset)
                }
            }
            Button {
                onSendAtReset(false)
            } label: {
					menuCheck("Queue for me", selected: !hold.sendAtReset)
            }
            Menu("Fail over to agent") {
                ForEach(AgentModelPreferences.visibleAgents(selected: currentAgent)
                    .filter { $0 != currentAgent }, id: \.self) { a in
                    Button(ChatAgentPrefs.label(a)) { onSwitchAgent(a) }
                }
            }
            Divider()
            Button("Stop this episode") { onDismiss() }
        }
        .font(.caption)
        .fixedSize()
			.help("Choose this chat's response: wait, queue, fail over, or stop. Held messages are never discarded.")
        if let combineCount {
            Button("Combine \(combineCount)") { onCombine() }
                .font(.caption)
                .help("Load one editable, order-preserving message; nothing is replaced until you send it")
        }
        if heldCount > 0 {
            Button("Send anyway") { onSendNow() }
                .font(.caption)
                .help("Deliver the held messages now, ignoring the limit")
        }
        Button { onDismiss() } label: { Image(systemName: "xmark").font(.caption2) }
            .buttonStyle(.plain)
            .help("Dismiss the hold (held messages stay queued)")
    }
}

/// Compact state banner for the editable merge draft. The composer remains
/// the editor; this row makes its provenance and both escape routes explicit.
struct ChatHeldBurstPreviewBar: View, Equatable {
    let count: Int
    let onCancel: () -> Void
    let onKeepSeparate: () -> Void

    static func == (a: Self, b: Self) -> Bool { a.count == b.count }

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "rectangle.stack.badge.plus")
                .foregroundStyle(.tint)
                .accessibilityHidden(true)
            Text("\(count) held → 1 editable draft")
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button("Cancel") { onCancel() }
                .font(.caption)
                .fixedSize()
                .help("Return to the draft you had before opening this preview")
            Button("Keep separate") { onKeepSeparate() }
                .font(.caption)
                .fixedSize()
                .help("Keep the original held messages and hide this offer for this burst")
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 5)
        .background(Color.accentColor.opacity(0.06))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Combining \(count) held messages; edit before sending")
    }
}

import SwiftUI

/// What the bottom limit bar says: one title line and one line naming the reset
/// time and what happens at it. Pure value data so a test can pin the wording.
struct ChatLimitDockStatus: Equatable {
    var symbol: String
    var title: String
    var line: String
    /// Longer text kept behind the bar's Details disclosure.
    var details: [String]
}

enum ChatLimitDockPresentation {
    /// "5:00 PM" for a reset today, "Nov 30, 5:00 PM" otherwise.
    static func resetPhrase(_ at: Date, now: Date, calendar: Calendar = .current,
                            timeZone: TimeZone = .current) -> String {
        var cal = calendar
        cal.timeZone = timeZone
        if cal.isDate(at, inSameDayAs: now) {
            var style = Date.FormatStyle.dateTime.hour(.defaultDigits(amPM: .abbreviated)).minute()
                .locale(Locale(identifier: "en_US_POSIX"))
            style.timeZone = timeZone
            return at.formatted(style)
        }
        return ChatUsageLimitPresentation.resetLabel(at, timeZone: timeZone)
    }

    /// A resume is staged for the reset.
    static func status(pending: ChatLimitResumeController.Pending, now: Date,
                       timeZone: TimeZone = .current) -> ChatLimitDockStatus {
        let when = resetPhrase(pending.resetAt, now: now, timeZone: timeZone)
        let line: String
        switch pending.phase {
        case .cancelling: line = "Cancelling the automatic resume"
        case .cancelFailed: line = "Could not cancel. Still set to resume at \(when)"
        default: line = pending.resetAt > now ? "Resumes at \(when)" : "Resuming now"
        }
        return ChatLimitDockStatus(
            symbol: "clock.arrow.circlepath",
            title: "\(ChatAgentPrefs.label(pending.agent)) · usage limit",
            line: line,
            details: [pending.detail,
                      "\(ChatAgentPrefs.label(pending.agent)) · reset \(pending.resetAt.formatted(date: .abbreviated, time: .shortened))"])
    }

    /// No staged resume: the limit holds the chat and typed messages wait.
    static func status(hold: CommandemChat.QuotaHold, heldCount: Int, title: String,
                       resumeDetail: String?, now: Date,
                       timeZone: TimeZone = .current) -> ChatLimitDockStatus {
        let reset = ChatUsageLimitPresentation.statedReset(hold)
            ?? ChatUsageLimitPresentation.absoluteResetHint(in: hold.reason, timeZone: timeZone)
        let when = reset.map { resetPhrase($0, now: now, timeZone: timeZone) }
        let recheck = reset == nil && hold.resumeSource == .recheck
            ? hold.resetsAt.map { resetPhrase($0, now: now, timeZone: timeZone) } : nil
        let line: String
        if heldCount > 0 {
            let noun = heldCount == 1 ? "your message" : "your \(heldCount) messages"
            if hold.sendAtReset {
                line = "Paused: you typed, sending \(noun) " + (when.map { "at \($0)" } ?? "at reset")
            } else {
                line = "Paused: you typed, holding \(noun) until you send" + (when.map { ". Resets at \($0)" } ?? "")
            }
        } else if let when {
            line = "Resets at \(when). Nothing sends until you do"
        } else if let recheck {
            line = "Reset time not reported. Checking again at \(recheck). Nothing sends until you do"
        } else {
            line = "Reset time not reported. Nothing sends until you do"
        }
        var details = [hold.reason]
        if let resumeDetail { details.append(resumeDetail) }
        if hold.hits > 1 { details.append("Hit \(hold.hits) times in this episode.") }
        return ChatLimitDockStatus(
            symbol: hold.kind == .credits ? "creditcard.trianglebadge.exclamationmark" : "hourglass",
            title: title, line: line, details: details.filter { !$0.isEmpty })
    }
}

/// One compact bar docked directly above the composer while a chat is in a
/// usage-limit hold. It replaces the old top-of-chat notice so the reset time,
/// the resume controls and the limit itself sit next to where the owner types.
/// Value inputs only; the pane builds the controls from live state.
struct ChatLimitDock<Controls: View>: View {
    let status: ChatLimitDockStatus
    @ViewBuilder let controls: () -> Controls
    @State private var detailsExpanded = false

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(alignment: .center, spacing: Space.sm) {
                Image(systemName: status.symbol)
                    .foregroundStyle(.orange)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(status.title)
                        .font(.caption.weight(.semibold))
                        .lineLimit(1)
                    Text(status.line)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                controls()
                    .fixedSize(horizontal: true, vertical: false)
                    .layoutPriority(1)
                if !status.details.isEmpty {
                    Button {
                        detailsExpanded.toggle()
                    } label: {
                        Image(systemName: detailsExpanded ? "chevron.down" : "chevron.up")
                            .font(.caption2)
                            .accessibilityLabel(detailsExpanded ? "Hide limit details" : "Show limit details")
                    }
                    .buttonStyle(.plain)
                    .help("Limit details")
                }
            }
            if detailsExpanded {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(Array(status.details.enumerated()), id: \.offset) { _, line in
                        Text(line)
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .padding(.leading, Space.lg)
            }
        }
        .padding(.horizontal, Space.sm)
        .padding(.vertical, Space.xs)
        .background(Color.orange.opacity(0.08))
        .overlay(alignment: .top) { Divider() }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("chat-limit-dock")
    }
}

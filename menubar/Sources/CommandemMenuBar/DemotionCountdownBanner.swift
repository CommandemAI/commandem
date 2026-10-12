import SwiftUI

/// Pure arithmetic for the "ask"-mode demotion countdown -- deliberately
/// extracted so it is unit-testable without a live run loop, a real
/// Task.sleep, or any CommandemChat/pane state at all. The render-storm
/// doctrine (CLAUDE.md "countdown state lives in a leaf view, never by
/// mutating CommandemChat/pane state per tick") is honored by keeping ALL
/// per-second computation here and in DemotionCountdownBanner's own body --
/// nothing outside this file ticks.
enum DemotionCountdown {
    /// Seconds remaining, floored at 0, given the configured total and how
    /// much wall-clock time has elapsed since the countdown started.
    static func remaining(total: Int, elapsed: TimeInterval) -> Int {
        max(0, total - Int(elapsed.rounded(.down)))
    }
}

/// The pre-send "ask"-mode banner: "Sending on <worker> (<tier>) in Ns" with
/// a "Keep <super>" override and an immediate "Send now". Ticks via
/// TimelineView bound to ITS OWN captured start time -- never by mutating
/// CommandemChat or the hosting pane every second. A tick that reaches zero
/// calls `onExpire` exactly once (guarded by `fired`, @State local to this
/// struct so it survives across this view's own body re-evaluations
/// without touching anything outside it).
struct DemotionCountdownBanner: View {
    let pending: CommandemChat.PendingDemotion
    let onKeepSuper: () -> Void
    let onSendNow: () -> Void
    let onExpire: () -> Void
    let onCancel: () -> Void

    private let startedAt = Date()
    @State private var fired = false

    var body: some View {
        TimelineView(.periodic(from: startedAt, by: 1)) { context in
            let remaining = DemotionCountdown.remaining(
                total: pending.countdownSeconds,
                elapsed: context.date.timeIntervalSince(startedAt))
            HStack(spacing: 8) {
                Text("Sending on \(pending.workerLabel) (\(pending.tierLabel)) in \(remaining)s")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer(minLength: 4)
                Button("Keep \(pending.superLabel)", action: onKeepSuper)
                    .buttonStyle(.borderless).font(.caption)
                Button("Send now", action: onSendNow)
                    .buttonStyle(.borderless).font(.caption)
            }
            .onChange(of: remaining) { _, value in
                guard value <= 0, !fired else { return }
                fired = true
                onExpire()
            }
        }
        // Escape, per spec, cancels the pending send and hands the draft
        // back to the composer for editing.
        .onExitCommand(perform: onCancel)
    }
}

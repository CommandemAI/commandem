import SwiftUI

/// The chat header's LIVE telemetry, isolated.
///
/// Extracted 2026-08-19 after a consult pulled apart the freeze samples and
/// found the shape of the problem: one graph transaction costs ~300ms, and at
/// that unit cost no reduction in publish FREQUENCY can help -- 3 publishes a
/// second is a permanently wedged main thread. What can be driven down is pass
/// COST, which is scope times per-view tax, and scope is the dirty set one
/// publish creates.
///
/// These five properties change on every streamed token and every tool event.
/// Read in ChatPaneView.body they subscribed the pane ROOT to all of it, so a
/// token update re-entered layout for the whole header VStack, its siblings,
/// and every AppKit-backed child inside them. Read HERE they dirty one small
/// leaf whose body is four Texts.
///
/// Same extraction as StreamingTail and ConnectionStatusBar; this was the last
/// place in the pane still holding the root subscribed to streaming state.
/// Keep the reads here -- moving any of them back into the pane body restores
/// the root subscription and the class of wedge that comes with it.
struct ChatHeaderTelemetry: View {
    let chat: CommandemChat

    private func fmtTokens(_ n: Int) -> String {
        n >= 1000 ? String(format: "%.1fk", Double(n) / 1000) : "\(n)"
    }

    var body: some View {
        let _ = RenderWatch.tick("ChatHeaderTelemetry")
        HStack(spacing: 6) {
            if let continuity = chat.cacheContinuity {
                Label(continuity.shortLabel, systemImage: "arrow.triangle.2.circlepath")
                    .font(.caption2)
                    .foregroundStyle(StatusPalette.warn)
                    .lineLimit(1)
                    .fixedSize()
                    .help(continuity.explanation)
                    .accessibilityLabel("\(continuity.shortLabel). \(continuity.explanation)")
            }
            if chat.contextWindow > 0 {
                let pct = Int((Double(chat.promptTokens) / Double(chat.contextWindow) * 100).rounded())
                Text("\(fmtTokens(chat.promptTokens))/\(fmtTokens(chat.contextWindow)) · \(pct)%")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(pct >= 80 ? StatusPalette.warn : .secondary)
                    .help("Context: \(chat.promptTokens) of \(chat.contextWindow) tokens used. "
                          + "Last turn ↑\(chat.promptTokens) in, ↓\(chat.outputTokens) out.\n"
                          + "Condense it via the / menu → Compact conversation (or send /compact).")
            }
            if chat.costUSD > 0 {
                Text(String(format: "$%.4f", chat.costUSD))
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .help("Estimated cost of this session")
            }
            if chat.filesTouchedCount > 0 {
                Label("\(chat.filesTouchedCount)", systemImage: "doc.badge.gearshape")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .help("\(chat.filesTouchedCount) file(s) touched this session")
            }
            Circle()
                .fill(chat.connected ? StatusPalette.good : Color.secondary)
                .frame(width: 8, height: 8)
                .accessibilityLabel(chat.connected ? "Chat connected" : "Chat disconnected")
        }
    }
}

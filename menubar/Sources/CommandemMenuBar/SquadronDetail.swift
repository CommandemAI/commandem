import SwiftUI

/// The details remain one attributed document. The separate activity canvas
/// draws the recorded spans with blank gaps and bounded lane/span counts.
struct SquadronDetail: View {
    let squadron: BridgeSquadron
    let now: Date
    /// The decoded squadron the expanded view starts from (the poller then
    /// replaces it with `squadron show --json`, which carries workspace facts).
    var expandedView = true
    var initialMode: SquadronExpandedView.Mode = .members
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            if expandedView {
                SquadronExpandedView(seed: SquadronJSON(seedFrom: squadron), now: now, initialMode: initialMode)
                Divider().opacity(0.5)
            }
            Text(BridgeDoc.squadronText(squadron, now: now, columns: 65, expanded: true,
                                        includeHeader: false, appearance: appearance))
                .textSelection(.enabled)
            let lanes = SquadronActivity.lanes(squadron.members)
            if lanes.isEmpty {
                Text("Activity history starts when lanes report a pulse on the updated binary.")
                    .font(.caption).foregroundStyle(appearance.secondary)
            } else {
                Text("Activity in the last 8 hours").font(.subheadline)
                Text("Gaps mark periods without a recorded pulse.")
                    .font(.caption).foregroundStyle(appearance.secondary)
                activity(lanes)
            }
        }
        .accessibilityIdentifier("bridge.squadron.detail")
    }

    private func activity(_ lanes: [SquadronActivity.Lane]) -> some View {
        let rowHeight: CGFloat = 16
        return Canvas { context, size in
            let labelWidth: CGFloat = min(110, size.width / 3)
            let interval: TimeInterval = 8 * 60 * 60
            let start = now.addingTimeInterval(-interval)
            for (ordinal, lane) in lanes.enumerated() {
                let y = CGFloat(ordinal) * rowHeight
                context.draw(Text(BridgeDoc.clip(lane.id, 16)).font(.caption2).foregroundColor(appearance.secondary),
                             at: CGPoint(x: 0, y: y + rowHeight / 2), anchor: .leading)
                for span in lane.spans {
                    guard let from = ISODateCache.parse(span.from), let to = ISODateCache.parse(span.to),
                          to >= from, to >= start, from <= now else { continue }
                    let left = max(0, from.timeIntervalSince(start)) / interval
                    let right = min(interval, to.timeIntervalSince(start)) / interval
                    let width = size.width - labelWidth
                    let rect = CGRect(x: labelWidth + left * width, y: y + 4,
                                      width: max(1, (right - left) * width), height: 8)
                    let tint = appearance.dash(Self.tone(SquadronMemberStatusVocab.from(span.status)))
                    context.fill(Path(rect), with: .color(tint.opacity(0.75)))
                }
            }
        }
        .frame(height: rowHeight * CGFloat(lanes.count))
        .accessibilityLabel("Recorded squadron activity for \(lanes.count) lanes")
    }

    private static func tone(_ status: SquadronMemberStatusVocab) -> DashTone {
        switch status {
        case .running: return .info
        case .waitingOwner, .blocked: return .needsYou
        case .stopped: return .failed
        case .waitingBuildSlot, .done: return .neutral
        }
    }
}

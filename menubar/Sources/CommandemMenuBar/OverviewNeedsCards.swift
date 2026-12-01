import SwiftUI

// Needs-you action cards and the shared read-failed card for the project
// Bridge Overview. Actions are BridgeActions: the host's openURL runs them
// through BridgeActionMap (confirmations included), so this file runs nothing.

struct OverviewNeedsCards: View {
    @Environment(\.renderContext) private var renderContext
    let rows: [OverviewNeed]
    let open: (OverviewDestination) -> Void
    @State private var expanded = false
    @Environment(\.openURL) private var openURL

    var body: some View {
        let _ = RenderWatch.tick("OverviewNeedsCards", context: renderContext)
        OverviewSectionCard("Needs you", systemImage: "hand.raised.fill", count: rows.count, tone: .needsYou, prominentCount: true) {
            VStack(alignment: .leading, spacing: Space.xs) {
                ForEach(OverviewCardCap.visible(rows, expanded: expanded)) { r in card(r) }
                if OverviewCardCap.hidden(rows.count) > 0 {
                    Button(expanded ? "Show fewer" : "Show all \(rows.count)") { expanded.toggle() }
                        .buttonStyle(.link).font(HomeType.secondary)
                        .accessibilityIdentifier("combined.overview.needs.showall")
                }
            }
        }
    }

    private func card(_ r: OverviewNeed) -> some View {
        HomeRow(title: r.title, detail: r.detail, leading: {
            OverviewStateIcon(systemImage: "exclamationmark.circle.fill", tone: .needsYou, size: 13)
        }, trailing: {
            HStack(spacing: Space.xs) {
                ForEach(r.cardActions, id: \.verb) { a in
                    Button(a.label) { if let u = BridgeDoc.url(for: a) { openURL(u) } }
                        .controlSize(.small)
                        .accessibilityLabel("\(a.label): \(r.title)")
                }
                if let d = r.destination, let label = r.actionLabel {
                    Button(label) { open(d) }.controlSize(.small)
                        .accessibilityLabel("\(label): \(r.title)")
                }
            }
        })
    }
}

/// One card for a failed read: what could not be read, "Try again", and the
/// command to run by hand in a copyable line. No raw stderr as a sentence.
struct OverviewReadFailedCard: View {
    let title: String
    let systemImage: String
    let what: String
    let command: String
    let retry: () -> Void
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        OverviewSectionCard(title, systemImage: systemImage, accessory: {
            Button("Try again", action: retry).controlSize(.small)
                .accessibilityIdentifier("combined.overview.tryagain")
        }, content: {
            VStack(alignment: .leading, spacing: Space.xs) {
                Text("Could not read this. \(what)").font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                Text(command).font(.system(size: 11, design: .monospaced)).textSelection(.enabled)
                    .padding(.horizontal, 6).padding(.vertical, 3)
                    .background(appearance.secondary.opacity(0.12), in: RoundedRectangle(cornerRadius: 4))
            }
        })
    }
}

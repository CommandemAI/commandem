import SwiftUI

// Collapsible "steps" and "escalations" sections of the Admiral panel. At pane
// width the open lists used to take half the panel and squeeze the chat (owner
// report 2026-11-27), so both now start as ONE-LINE summaries and open into a
// capped, scrollable document. The state is in memory only: a toggle never
// writes a preference, and a freshly opened panel starts collapsed so the chat
// keeps the room while it is in use. Each expanded list is one Text over an
// AttributedString (the render-performance rule for a scrolled region), with
// the per-step confirmation carried as a link in that document rather than a
// stack of buttons.

@MainActor
final class AdmiralSectionsState: ObservableObject {
    @Published private(set) var stepsExpanded = false
    @Published private(set) var escalationsExpanded = false

    /// One list open at a time: with both open the lists, the header and the
    /// chat's own minimum no longer fit a pane-width window (seen live in a
    /// 680pt window: the panel overflowed and clipped its title). Opening one
    /// closes the other.
    func setSteps(_ on: Bool) { stepsExpanded = on; if on { escalationsExpanded = false } }
    func setEscalations(_ on: Bool) { escalationsExpanded = on; if on { stepsExpanded = false } }

    #if DEBUG
    /// Live-snapshot discrimination only: COMMANDEM_LIVE_ADMIRAL_BREAK_COLLAPSE=1 starts both sections
    /// expanded, which the live check must reject.
    init() {
        if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_ADMIRAL_BREAK_COLLAPSE"] == "1" {
            stepsExpanded = true
        }
    }
    #endif
}

/// Summary wording, kept pure so a test can pin it.
enum AdmiralSectionSummary {
    static func steps(_ q: AdmiralStepQueue) -> String {
        var line = q.count == 1 ? "1 step waiting" : "\(q.count) steps waiting"
        let confirm = AdmiralStepsText.confirmable(q).count
        if confirm > 0 { line += " \u{00B7} \(confirm) to confirm" }
        return line
    }

    static func escalations(_ list: [AdmiralEscalation]) -> String {
        var line = list.count == 1 ? "1 escalation" : "\(list.count) escalations"
        if let top = list.map({ min(3, max(0, $0.level)) }).max(), top > 0 { line += " \u{00B7} Level \(top)" }
        return line
    }
}

/// The one-line, tappable header of a collapsible section.
struct AdmiralSectionHeader: View {
    let title: String
    let expanded: Bool
    let toggle: () -> Void
    let identifier: String

    var body: some View {
        Button(action: toggle) {
            HStack(spacing: Space.xs) {
                Image(systemName: expanded ? "chevron.down" : "chevron.right")
                    .font(.caption2.weight(.bold)).foregroundStyle(.secondary).frame(width: 10)
                Text(title).font(.caption.bold()).lineLimit(1)
                Spacer(minLength: 0)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier(identifier)
        .accessibilityLabel(title)
        .accessibilityValue(expanded ? "expanded" : "collapsed")
        .help(expanded ? "Collapse" : "Expand")
    }
}

/// The "Your steps" section: a summary line, and when expanded a capped scrollable list.
struct AdmiralStepsSection: View {
    @ObservedObject var store: AdmiralStepsStore
    @Binding var expanded: Bool
    var maxListHeight: CGFloat = 160

    static let confirmScheme = "commandem-admiral-confirm"

    /// The step id carried by a confirm link, nil for any other URL.
    static func confirmID(from url: URL) -> String? {
        guard url.scheme == confirmScheme else { return nil }
        return URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems?
            .first(where: { $0.name == "id" })?.value
    }

    var body: some View {
        if store.queue.count > 0 || store.failure != nil {
            Divider()
            VStack(alignment: .leading, spacing: Space.xs) {
                if store.queue.count > 0 {
                    AdmiralSectionHeader(title: AdmiralSectionSummary.steps(store.queue), expanded: expanded,
                                         toggle: { expanded.toggle() }, identifier: "admiral.steps.header")
                    if expanded {
                        ScrollView {
                            Text(AdmiralStepsText.document(store.queue, linkConfirm: true))
                                .textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .frame(maxHeight: maxListHeight) // bounded scroller: one Text document, capped rows
                        .environment(\.openURL, OpenURLAction { url in
                            guard let id = Self.confirmID(from: url),
                                  let row = store.queue.rows.first(where: { $0.id == id }) else { return .discarded } // only confirm links exist here; never hand any other URL to the system
                            Task { await store.confirmDone(row) }
                            return .handled
                        })
                        .accessibilityIdentifier("admiral.steps.list")
                    }
                }
                if let f = store.failure {
                    Text(f).font(.caption).foregroundStyle(.orange).lineLimit(2)
                        .accessibilityIdentifier("admiral.steps.failure")
                }
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityIdentifier("admiral.steps")
        }
    }
}

/// The open escalations: a summary line, and when expanded a capped scrollable document.
struct AdmiralEscalationsSection: View {
    @ObservedObject var store: AdmiralStatusStore
    @Binding var expanded: Bool
    var maxListHeight: CGFloat = 150

    var body: some View {
        if case .loaded(let s) = store.phase, !s.escalations.isEmpty {
            Divider()
            VStack(alignment: .leading, spacing: Space.xs) {
                AdmiralSectionHeader(title: AdmiralSectionSummary.escalations(s.escalations), expanded: expanded,
                                     toggle: { expanded.toggle() }, identifier: "admiral.panel.escalations.header")
                if expanded {
                    ScrollView {
                        Text(AdmiralEscalationText.document(s.escalations))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(maxHeight: maxListHeight) // bounded scroller: one Text document over at most AdmiralWakePacket.maxListed rows
                    .accessibilityIdentifier("admiral.panel.escalations")
                }
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

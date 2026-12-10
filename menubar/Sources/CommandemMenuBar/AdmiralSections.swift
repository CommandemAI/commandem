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
        // The count shows once, in the status strip ("N steps waiting").
        var line = "Your steps"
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

    @AppStorage private var pageSize: AdmiralStepPageSize
    @State private var showAll = false
    @State private var detailID: String?

    init(store: AdmiralStepsStore, expanded: Binding<Bool>, maxListHeight: CGFloat = 160) {
        self.store = store
        _expanded = expanded
        self.maxListHeight = maxListHeight
        _pageSize = AdmiralStepPageSize.storage(in: TestPrefsOverride.active)
    }

    static let confirmScheme = "commandem-admiral-confirm"

    /// The step id carried by a confirm link, nil for any other URL.
    static func confirmID(from url: URL) -> String? {
        guard url.scheme == confirmScheme else { return nil }
        return URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems?
            .first(where: { $0.name == "id" })?.value
    }

    var body: some View {
        if store.queue.count > 0 {
            Divider()
            VStack(alignment: .leading, spacing: Space.xs) {
                HStack(spacing: Space.xs) {
                    AdmiralSectionHeader(title: AdmiralSectionSummary.steps(store.queue), expanded: expanded,
                                         toggle: { expanded.toggle() }, identifier: "admiral.steps.header")
                    if expanded {
                        Menu {
                            ForEach(AdmiralStepPageSize.allCases) { size in
                                Button {
                                    guard pageSize != size else { return }
                                    pageSize = size
                                } label: {
                                    menuCheck(size.label, selected: pageSize == size)
                                }
                            }
                        } label: {
                            Text("Rows \(pageSize.label)").font(.caption2)
                        }
                        .menuStyle(.borderlessButton)
                        .fixedSize()
                        .accessibilityLabel("Steps shown before Show all")
                        .accessibilityValue(pageSize.label)
                    }
                }
                if expanded { stepList }
                // The failure shows once, in the status strip's problem badge.
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityIdentifier("admiral.steps")
            .onChange(of: pageSize) { _, _ in showAll = false; detailID = nil }
        }
    }

    private var stepList: some View {
        let rows = AdmiralCompactSteps.ordered(store.queue.rows)
        let count = pageSize.visibleCount(for: rows.count, showAll: showAll)
        return VStack(alignment: .leading, spacing: Space.xs) {
            ScrollView {
                Text(AdmiralCompactSteps.document(rows.prefix(count), detailID: detailID))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(maxHeight: maxListHeight)
            .environment(\.openURL, OpenURLAction { url in
                if let id = AdmiralCompactSteps.detailID(from: url),
                   rows.prefix(count).contains(where: { $0.id == id }) {
                    detailID = detailID == id ? nil : id
                    return .handled
                }
                guard let id = Self.confirmID(from: url),
                      let row = rows.prefix(count).first(where: { $0.id == id }),
                      row.status == "answered", row.kind != "decision" else { return .discarded }
                Task { await store.confirmDone(row) }
                return .handled
            })
            .accessibilityIdentifier("admiral.steps.list")
            if pageSize.visibleCount(for: rows.count, showAll: false) < rows.count {
                Button(showAll ? "Show fewer" : "Show all \(rows.count)") {
                    showAll.toggle()
                    detailID = nil
                }
                .buttonStyle(.plain)
                .font(.caption.weight(.semibold))
                .foregroundStyle(Color.accentColor)
            }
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

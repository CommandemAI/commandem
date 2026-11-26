import SwiftUI

// The Admiral panel's three sizes (Mission m-dba62cfd, owner decision
// 2026-11-26): a narrow strip (mini), today's right drawer (pane) and the
// whole work area (wide). Pure parts first so tests pin the cycle, Escape and
// layout; the views below are kept in their own types, outside CommandemWindow
// (its body is at the type-check ceiling).

enum AdmiralPanelSize: String, CaseIterable, Equatable {
    case mini, pane, wide

    /// Cycle order for the size control and the shortcut: mini, pane, wide, mini.
    var next: AdmiralPanelSize {
        switch self {
        case .mini: return .pane
        case .pane: return .wide
        case .wide: return .mini
        }
    }

    /// One size down for Escape: wide to pane, pane to mini; mini has nothing
    /// below it and closes.
    var smaller: AdmiralPanelSize? {
        switch self {
        case .wide: return .pane
        case .pane: return .mini
        case .mini: return nil
        }
    }

    var title: String {
        switch self {
        case .mini: return "Strip"
        case .pane: return "Side pane"
        case .wide: return "Whole area"
        }
    }

    var systemImage: String {
        switch self {
        case .mini: return "sidebar.right"
        case .pane: return "rectangle.righthalf.inset.filled"
        case .wide: return "rectangle.inset.filled"
        }
    }
}

/// What each size lays out. Pure: width of the panel and which regions show.
struct AdmiralPanelLayout: Equatable {
    static let miniWidth: Double = 264
    static let wideSideWidth: Double = 340
    /// Below this the wide layout stacks the side column under the chat.
    static let wideSideBySideMinimum: Double = 700

    /// nil means "fill the work area".
    let width: Double?
    let showsChat: Bool
    let showsSteps: Bool
    let showsEscalations: Bool
    let showsMiniStrip: Bool
    let sideBySide: Bool
    let resizable: Bool

    static func make(size: AdmiralPanelSize, paneWidth: Double, containerWidth: Double) -> AdmiralPanelLayout {
        switch size {
        case .mini:
            return AdmiralPanelLayout(width: miniWidth, showsChat: false, showsSteps: false, showsEscalations: false,
                                      showsMiniStrip: true, sideBySide: false, resizable: false)
        case .pane:
            return AdmiralPanelLayout(width: min(AdmiralPanelState.maxWidth, max(AdmiralPanelState.minWidth, paneWidth)), showsChat: true, showsSteps: true,
                                      showsEscalations: true, showsMiniStrip: false, sideBySide: false, resizable: true)
        case .wide:
            return AdmiralPanelLayout(width: nil, showsChat: true, showsSteps: true, showsEscalations: true,
                                      showsMiniStrip: false, sideBySide: containerWidth >= wideSideBySideMinimum,
                                      resizable: false)
        }
    }
}

/// The three-way size control in the panel header.
struct AdmiralSizeControl: View {
    let size: AdmiralPanelSize
    let setSize: (AdmiralPanelSize) -> Void

    var body: some View {
        HStack(spacing: 2) {
            ForEach(AdmiralPanelSize.allCases, id: \.self) { s in
                Button { setSize(s) } label: { Image(systemName: s.systemImage) }
                    .buttonStyle(.borderless)
                    .foregroundStyle(s == size ? Color.accentColor : .secondary)
                    .accessibilityLabel(s.title)
                    .accessibilityIdentifier("admiral.panel.size.\(s.rawValue)")
                    .help("\(s.title). Cmd-Option-. cycles the size")
            }
        }
        .accessibilityIdentifier("admiral.panel.size")
    }
}

/// The mini strip: Lookout state, counts, the current step and a one-line
/// composer. Tapping the header grows it to the side pane. No chat is mounted
/// here; the one Admiral chat view is reused by the pane and wide sizes.
struct AdmiralMiniStrip: View {
    @ObservedObject var store: AdmiralStatusStore
    @ObservedObject var steps: AdmiralStepsStore
    let grow: () -> Void
    let send: (String) -> Void
    @State private var draft = ""

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Button(action: grow) {
                HStack(spacing: Space.xs) {
                    AdmiralBadgeView(size: 20)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(AdmiralBranding.name).font(.headline)
                        Text(AdmiralMiniText.stateLine(store.phase)).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                    }
                    Spacer(minLength: 0)
                }
            }
            .buttonStyle(.plain)
            .help("Grow to the side pane")
            .accessibilityIdentifier("admiral.mini.grow")
            Text(AdmiralMiniText.countsLine(escalations: store.openEscalationCount, steps: steps.queue.count))
                .font(.caption.bold()).accessibilityIdentifier("admiral.mini.counts")
            Text(AdmiralMiniText.currentStep(steps.queue))
                .font(.callout).lineLimit(3).frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityIdentifier("admiral.mini.step")
            Spacer(minLength: 0)
            TextField("Ask \(AdmiralBranding.name)", text: $draft)
                .textFieldStyle(.roundedBorder)
                .onSubmit {
                    let t = draft.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !t.isEmpty else { return }
                    send(t); draft = ""
                }
                .accessibilityIdentifier("admiral.mini.composer")
        }
        .padding(Space.md)
        .accessibilityIdentifier("admiral.mini")
    }
}

/// Wording for the strip, pure so a test can pin it.
enum AdmiralMiniText {
    static func stateLine(_ phase: AdmiralStatusStore.Phase) -> String {
        switch phase {
        case .loaded(let s): return AdmiralTile.stateTitle(s.state)
        case .unavailable: return "Lookout unavailable"
        case .idle, .loading: return "Checking"
        }
    }

    static func countsLine(escalations: Int, steps: Int) -> String {
        "\(escalations) escalation\(escalations == 1 ? "" : "s") · \(steps) step\(steps == 1 ? "" : "s")"
    }

    /// The step the owner is on: the asked one, else the first waiting.
    static func currentStep(_ q: AdmiralStepQueue) -> String {
        guard let r = q.rows.first(where: { $0.status == "asked" }) ?? q.rows.first else { return "No steps waiting." }
        return "\(r.project): \(r.title)"
    }
}

/// The panel's leading edge line. A bare Divider in an overlay has no stack
/// axis and drew a horizontal rule through the middle of the panel.
struct AdmiralEdgeLine: View {
    var body: some View {
        Rectangle().fill(Color.secondary.opacity(0.35)).frame(width: 1).frame(maxHeight: .infinity)
            .accessibilityHidden(true)
    }
}

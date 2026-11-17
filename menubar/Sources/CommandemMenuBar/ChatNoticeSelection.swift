import Foundation

/// Immutable notice input. IDs identify an occurrence, never a text hash.
struct ChatNoticeItem: Equatable, Identifiable, Sendable {
    enum Kind: Int, CaseIterable, Sendable {
        case privacyIssue, flaggedTurn, quotaHold, reconnect, modelCapacity
        case chatError, restoredUnsent, peerNote, interrupted, privacyOverride
        case headroom, editorSession, information, firstChatSetup, limitResume
    }
    let id: String
    let kind: Kind
    let title: String
    /// Optional bounded supporting text, independent of the raw diagnostic in Details.
    var supportingText: String? = nil
    /// Host-curated concise presentation label; original full actions remain in Details.
    var primaryActionTitle: String? = nil
    var primaryActionEnabled = true
    var primaryOpensDetails = false
    var hasDetails = false
    var hasAvailableDetailAction = false
    /// Unsupported occurrence identity remains visible, never silently hidden.
    var dismissible = true

    var isActionable: Bool {
        (primaryActionEnabled && !(primaryActionTitle?.isEmpty ?? true))
            || (hasDetails && hasAvailableDetailAction)
    }
}

/// Presentation only: no source mutation, callback, persistence or timer.
enum ChatNoticeSelection {
    struct State: Equatable {
        var hidden: Set<String> = []
        var expanded = false
    }
    enum Event {
        case toggleExpanded
        case dismiss(String)
        /// IDs captured by the displayed component, not whatever arrives before the click.
        case dismissAll(Set<String>)
        case showHidden
        case reconcile
        case changeOwner
    }
    struct Projection: Equatable {
        let primary: ChatNoticeItem?
        let remaining: [ChatNoticeItem]
        let hidden: [ChatNoticeItem]
        let expanded: Bool
        var visible: [ChatNoticeItem] {
            guard let primary else { return [] }
            return [primary] + (expanded ? remaining : [])
        }
        /// Includes the collapsed entries represented by +N more, excludes hidden entries.
        var displayedIDs: Set<String> {
            Set(((primary.map { [$0] } ?? []) + remaining).map(\.id))
        }
    }

    static func project(_ items: [ChatNoticeItem], state: State) -> Projection {
        // Source order breaks equal-priority ties deterministically.
        let ordered = items.enumerated().sorted {
            if $0.element.isActionable != $1.element.isActionable {
                return $0.element.isActionable
            }
            if $0.element.kind.rawValue != $1.element.kind.rawValue {
                return $0.element.kind.rawValue < $1.element.kind.rawValue
            }
            return $0.offset < $1.offset
        }.map(\.element)
        let shown = ordered.filter { !$0.dismissible || !state.hidden.contains($0.id) }
        return Projection(primary: shown.first, remaining: Array(shown.dropFirst()),
                          hidden: ordered.filter { $0.dismissible && state.hidden.contains($0.id) },
                          expanded: state.expanded)
    }

    static func reduce(_ state: inout State, event: Event, items: [ChatNoticeItem]) {
        let liveIDs = Set(items.map(\.id))
        let dismissibleIDs = Set(items.filter(\.dismissible).map(\.id))
        switch event {
        case .toggleExpanded: state.expanded.toggle()
        case .dismiss(let id):
            if dismissibleIDs.contains(id) { state.hidden.insert(id) }
        case .dismissAll(let capturedIDs):
            state.hidden.formIntersection(dismissibleIDs)
            state.hidden.formUnion(capturedIDs.intersection(dismissibleIDs))
            state.expanded = false
        case .showHidden:
            state.hidden.subtract(liveIDs)
            state.expanded = false
        case .reconcile:
            state.hidden.formIntersection(dismissibleIDs)
            if project(items, state: state).remaining.isEmpty { state.expanded = false }
        case .changeOwner: state = State()
        }
    }
}

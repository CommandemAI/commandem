import SwiftUI

// Squadron filters (Mission m-d7edd14b). A filter narrows which members a
// squadron card lists. It is view state only: held in a @State on the card,
// never written to a preference. What "needs me" means is decided in Go
// (`needs_owner` on each member of `squadron ls --json`); this file only
// reads it. Pure value logic, so tests assert it without a view.

struct SquadronFilter: Equatable {
    var members: Set<String> = []
    var states: Set<SquadronMemberStatusVocab> = []
    /// The member's agent (claude, codex, ...). A member with none reads "unknown".
    var kinds: Set<String> = []
    var needsMe = false

    var isActive: Bool { needsMe || !members.isEmpty || !states.isEmpty || !kinds.isEmpty }
    /// How many facets are narrowing the list (a facet with no choice is off).
    var activeCount: Int {
        [needsMe, !members.isEmpty, !states.isEmpty, !kinds.isEmpty].filter { $0 }.count
    }

    static func kind(of m: SquadronMemberJSON) -> String {
        let a = (m.agent ?? "").trimmingCharacters(in: .whitespaces)
        return a.isEmpty ? "unknown" : a
    }

    /// Facets combine with AND; the choices inside one facet combine with OR.
    func matches(_ entry: BridgeSquadronMember) -> Bool {
        let m = entry.member
        if needsMe && m.needs_owner != true { return false }
        if !members.isEmpty && !members.contains(m.id) { return false }
        if !states.isEmpty && !states.contains(m.statusVocab) { return false }
        if !kinds.isEmpty && !kinds.contains(Self.kind(of: m)) { return false }
        return true
    }

    /// The squadron with only the matching members, and how many were left out.
    func apply(to squadron: BridgeSquadron) -> (squadron: BridgeSquadron, hidden: Int) {
        guard isActive else { return (squadron, 0) }
        var out = squadron
        out.members = squadron.members.filter(matches)
        return (out, squadron.members.count - out.members.count)
    }

    static func hiddenLine(_ hidden: Int) -> String? {
        hidden > 0 ? "\(hidden) hidden by filters" : nil
    }

    static func stateLabel(_ s: SquadronMemberStatusVocab) -> String {
        switch s {
        case .running: return "Running"
        case .waitingBuildSlot: return "Waiting for a build slot"
        case .waitingOwner: return "Waiting on you"
        case .blocked: return "Blocked"
        case .done: return "Done"
        case .stopped: return "Stopped"
        }
    }
}

/// The filter row on a squadron card.
struct SquadronFilterBar: View {
    @Binding var filter: SquadronFilter
    let members: [BridgeSquadronMember]
    let hidden: Int
    @Environment(\.overviewAppearance) private var appearance

    private var ids: [String] { members.map(\.id).sorted() }
    private var kinds: [String] { Array(Set(members.map { SquadronFilter.kind(of: $0.member) })).sorted() }
    private var states: [SquadronMemberStatusVocab] {
        let present = Set(members.map { $0.member.statusVocab })
        return SquadronMemberStatusVocab.allCases.filter { present.contains($0) }
    }

    var body: some View {
        HStack(spacing: Space.sm) {
            Toggle(isOn: $filter.needsMe) {
                Label("Needs me", systemImage: "hand.raised").font(.system(size: 11))
            }
            .toggleStyle(.button).controlSize(.small)
            .accessibilityIdentifier("bridge.squadron.filter.needsMe")
            facet("Member", count: filter.members.count, id: "member") {
                ForEach(ids, id: \.self) { id in toggleItem(id, in: $filter.members) }
            }
            facet("State", count: filter.states.count, id: "state") {
                ForEach(states, id: \.self) { s in toggleItem(s, label: SquadronFilter.stateLabel(s), in: $filter.states) }
            }
            facet("Kind", count: filter.kinds.count, id: "kind") {
                ForEach(kinds, id: \.self) { k in toggleItem(k, in: $filter.kinds) }
            }
            if filter.isActive {
                Button("Clear") { filter = SquadronFilter() }
                    .buttonStyle(.link).font(.system(size: 11))
                    .accessibilityIdentifier("bridge.squadron.filter.clear")
            }
            Spacer(minLength: Space.sm)
            if let line = SquadronFilter.hiddenLine(hidden) {
                Text(line).font(.system(size: 11)).foregroundStyle(appearance.secondary)
                    .accessibilityIdentifier("bridge.squadron.filter.hidden")
            }
        }
    }

    private func facet<C: View>(_ title: String, count: Int, id: String, @ViewBuilder _ items: () -> C) -> some View {
        Menu {
            items()
        } label: {
            Text(count > 0 ? "\(title) (\(count))" : title).font(.system(size: 11))
        }
        .menuStyle(.borderlessButton).controlSize(.small).fixedSize()
        .accessibilityIdentifier("bridge.squadron.filter.\(id)")
    }

    private func toggleItem<T: Hashable>(_ value: T, label: String? = nil, in set: Binding<Set<T>>) -> some View {
        Toggle(label ?? "\(value)", isOn: Binding(
            get: { set.wrappedValue.contains(value) },
            set: { on in if on { set.wrappedValue.insert(value) } else { set.wrappedValue.remove(value) } }))
    }
}

// MARK: Admiral strip model

/// One line of the Admiral tab's squadron strip. Pure: built from the squadrons
/// the app already holds (SquadronStore), never from a subprocess.
struct SquadronStripRow: Equatable, Identifiable {
    let id: String
    let title: String
    let running: Int
    let total: Int
    let needsMe: Int
    /// The standing Admiral's Guard: its members already show as chips.
    var standing = false

    static let maxRows = 3

    /// The collapsed header: "4 squadrons · 7 need me". The Guard is not counted.
    static func summary(_ rows: [SquadronStripRow]) -> String {
        let r = rows.filter { !$0.standing }
        let need = r.reduce(0) { $0 + $1.needsMe }
        let base = r.count == 1 ? "1 squadron" : "\(r.count) squadrons"
        return need > 0 ? base + " \u{00B7} \(need) need me" : base
    }

    /// Expanded list: squadrons that need the owner, Guard excluded, capped.
    static func expanded(_ rows: [SquadronStripRow]) -> (shown: [SquadronStripRow], more: Int) {
        let need = rows.filter { !$0.standing && $0.needsMe > 0 }
        return (Array(need.prefix(maxRows)), max(0, need.count - maxRows))
    }

    static func rows(_ squadrons: [SquadronJSON]) -> [SquadronStripRow] {
        squadrons.filter { $0.open != false }.map { sq in
            let live = sq.members.filter(\.isLive)
            return SquadronStripRow(
                id: sq.id, title: sq.title.isEmpty ? sq.id : sq.title,
                running: live.filter { $0.statusVocab == .running }.count, total: live.count,
                needsMe: live.filter { $0.needs_owner == true }.count, standing: sq.standing == true)
        }
    }

    var line: String {
        let base = "\(running)/\(total) running"
        return needsMe > 0 ? base + " · \(needsMe) need\(needsMe == 1 ? "s" : "") me" : base
    }
}

/// A click on a strip row asks the Bridge to open that squadron. The Bridge
/// reads `request` when it appears and when it changes, expands the card and
/// clears it. View state only; nothing is persisted.
@MainActor @Observable
final class SquadronFocus {
    static let shared = SquadronFocus()
    var request: String?
}

extension View {
    /// Bridge side: expand the squadron the Admiral strip asked for.
    func squadronFocus(expanded: Binding<Set<String>>) -> some View {
        modifier(SquadronFocusModifier(expanded: expanded))
    }
}

private struct SquadronFocusModifier: ViewModifier {
    @Binding var expanded: Set<String>
    func body(content: Content) -> some View {
        content
            .onAppear { take() }
            .onChange(of: SquadronFocus.shared.request) { _, _ in take() }
    }
    private func take() {
        guard let id = SquadronFocus.shared.request else { return }
        expanded.insert(id)
        SquadronFocus.shared.request = nil
    }
}

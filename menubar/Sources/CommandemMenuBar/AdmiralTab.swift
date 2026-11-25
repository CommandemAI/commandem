import SwiftUI

// The pinned Admiral tab (Mission m-92ecc379, design S8). It is an ordinary
// chat tab (a chat namespace in a host project's pane, so session, drafts and
// relaunch restore all work unchanged) that this file marks as THE Admiral
// tab: its namespace is remembered, it is captioned with the Admiral name,
// closing it only closes the strip entry (opening again creates a fresh one),
// and every turn typed in it is addressed to the super binding via the
// existing CommanderSummon route. No second Admiral is built.

@MainActor
enum AdmiralTab {
    static let namespaceKey = "commandem.admiralTab.namespace"
    /// The window command the Bridge tile and any other entry point issue.
    static let windowCommand = "admiralTab"
    static let preferredHost = "Commandem"

    /// Which project's pane hosts the tab: the Commandem project when it is
    /// registered, else the first project. Nil when there are none.
    static func hostProject(in names: [String]) -> String? {
        names.first(where: { $0 == preferredHost }) ?? names.first
    }

    static var storedNamespace: String? {
        let v = TestPrefsOverride.defaults.string(forKey: namespaceKey)
        return (v?.isEmpty == false) ? v : nil
    }

    static func isTab(namespace: String) -> Bool { storedNamespace == namespace }

    /// The text to send for `text` typed in `namespace`: in the Admiral tab a
    /// turn that does not already name the agent is addressed to it.
    static func addressed(_ text: String, namespace: String) -> String {
        guard !text.isEmpty, isTab(namespace: namespace),
              CommanderSummon.parse(text, agentName: AdmiralBranding.name) == nil,
              !text.hasPrefix("@") else { return text }
        return "@\(AdmiralBranding.name) " + text
    }

    /// Finds the Admiral tab in `paneKey` or opens one, selects it and
    /// captions it. Returns the local tab id and its chat namespace.
    @discardableResult
    static func ensureSelected(paneKey: String) -> (id: Int, namespace: String) {
        let state = ChatTabStore.state(for: paneKey)
        if let stored = storedNamespace,
           let id = state.ids.first(where: { ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: paneKey) == stored }) {
            ChatTabStore.select(id, in: paneKey)
            ChatTabCaptionPrefs.set(AdmiralBranding.name, for: stored)
            return (id, stored)
        }
        let next = ChatTabStore.addTab(to: paneKey)
        let ns = ChatTabStore.resolvedNamespace(forLocalID: next.selected, inPane: paneKey)
        TestPrefsOverride.defaults.set(ns, forKey: namespaceKey)
        ChatTabCaptionPrefs.set(AdmiralBranding.name, for: ns)
        return (next.selected, ns)
    }
}

/// The strip above the Admiral tab's chat: who this is, the state, Check now.
struct AdmiralTabHeader: View {
    @ObservedObject var store: AdmiralStatusStore = .shared
    let commandemPath: String?
    let deliver: @MainActor (String) -> Void
    var now: Date = Date()

    var body: some View {
        let name = AdmiralBranding.name
        HStack(spacing: Space.sm) {
            Image(systemName: "star.circle").foregroundStyle(Color.accentColor)
            VStack(alignment: .leading, spacing: 1) {
                Text(name).font(.headline)
                Text(subtitle).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
            Spacer(minLength: Space.sm)
            Button {
                Task { await store.checkNow(commandemPath: commandemPath, delivery: AdmiralDraftDelivery(put: deliver)) }
            } label: { Label("Check now", systemImage: "arrow.clockwise") }
                .controlSize(.small)
                .accessibilityIdentifier("admiral.checkNow")
                .help("Reads the fleet status and drafts any open escalations here for you to send")
        }
        .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
        .accessibilityIdentifier("admiral.tabHeader")
    }

    private var subtitle: String {
        if let note = store.note, !note.isEmpty { return note }
        switch store.phase {
        case .idle: return "Messages here go to \(AdmiralBranding.name). Press Check now."
        case .loading: return "Checking..."
        case .unavailable(let why): return "\(AdmiralBranding.name) status unavailable: \(why)"
        case .loaded(let s):
            let open = s.escalations.count
            return AdmiralTile.stateTitle(s.state) + " · " + (open == 0 ? "no open escalations" : "\(open) open")
        }
    }
}

/// The tile's extra lines under the escalation summary.
struct AdmiralTileLines: View {
    let lines: [String]
    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                Text(line).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
        }
    }
}

import SwiftUI

/// Refuses resuming a conversation that a running chat process in ANOTHER tab
/// already holds. Trigger: the 2026-12-05 duplicate-session collisions, where
/// the history menu ran `PICK-SET ...tab:30 fresh->resume:76ca6384` for a
/// session live in another tab; both tabs then drove one conversation and
/// wrote into one transcript. The check reads the in-app registry (pure
/// in-memory scan, no subprocess), so it is safe on the main actor.
enum ChatResumeGuard {
    /// One running chat lane, reduced to what the guard needs.
    struct Lane: Equatable {
        let namespace: String
        let project: String
        let sessionID: String?
    }

    struct Refusal: Equatable {
        let sessionID: String
        let namespace: String
        let project: String
        let tabName: String
        var message: String { "This conversation is open in \(tabName)." }
    }

    /// The conversation id a pick would resume, nil for auto and fresh.
    static func resumeID(of pick: SessionPick) -> String? {
        switch pick {
        case .resume(let id), .providerResume(_, let id): return id.isEmpty ? nil : id
        case .auto, .fresh: return nil
        }
    }

    /// The lane in a namespace other than `namespace` that holds `id`.
    static func holder(of id: String, in lanes: [Lane], excluding namespace: String) -> Lane? {
        lanes.first { $0.namespace != namespace && $0.sessionID == id }
    }

    /// A tab's name as the owner sees it: the custom caption when set, else
    /// the project with its tab number.
    @MainActor static func tabName(project: String, namespace: String) -> String {
        if let caption = ChatTabCaptionPrefs.storedCaption(for: namespace) { return caption }
        if let tab = ChatRegistry.splitChatTabKey(namespace)?.tab { return "\(project) tab \(tab)" }
        return project
    }

    @MainActor static func refusal(for pick: SessionPick, lanes: [Lane],
                                   excluding namespace: String) -> Refusal? {
        guard let id = resumeID(of: pick),
              let lane = holder(of: id, in: lanes, excluding: namespace) else { return nil }
        return Refusal(sessionID: id, namespace: lane.namespace, project: lane.project,
                       tabName: tabName(project: lane.project, namespace: lane.namespace))
    }

    /// Selects the tab that holds the conversation.
    @MainActor static func goToHolder(_ refusal: Refusal) {
        let pane = ChatTabStore.currentOwner(of: refusal.namespace)
            ?? ChatRegistry.basePaneKey(refusal.namespace)
        let tabs = ChatTabStore.state(for: pane)
        if let id = tabs.ids.first(where: {
            ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: pane) == refusal.namespace
        }) {
            ChatTabStore.select(id, in: pane)
        }
    }
}

/// The plain refusal line with its one action. Equatable so it stays out of
/// per-token re-renders.
struct ChatResumeRefusalBanner: View, Equatable {
    let refusal: ChatResumeGuard.Refusal
    let onGo: () -> Void
    let onDismiss: () -> Void

    static func == (lhs: Self, rhs: Self) -> Bool { lhs.refusal == rhs.refusal }

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "lock.fill").foregroundStyle(.secondary)
            Text(refusal.message).font(.callout).lineLimit(2)
            Spacer(minLength: Space.sm)
            Button("Go to that tab") { onGo() }
                .font(.caption).buttonStyle(.borderedProminent)
                .accessibilityLabel("Go to \(refusal.tabName)")
            Button("Dismiss") { onDismiss() }
                .font(.caption).buttonStyle(.bordered)
        }
        .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
        .background(.quaternary.opacity(0.5))
        .accessibilityElement(children: .contain)
    }
}

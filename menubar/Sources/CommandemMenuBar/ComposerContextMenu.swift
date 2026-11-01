import Foundation

/// Native composer presentation only. Callback support and draft state are
/// snapshots; the editor rechecks scope, IME, enablement and native flush
/// admission at selection, before dispatching any existing owner callback.
enum ComposerContextMenu {
    enum Action: String, CaseIterable, ContextMenuActionID {
        case pastePlainText
        case attachImage
        case quickActions
        case discoverRecipes
        case recallPrevious
        case recallNext
        case cancelRecall
        case clearDraftText

        var menuIdentifier: String { "composer.context." + rawValue }
    }

    struct Scope: Equatable {
        let namespace: String?
        let registration: UUID?
        let owner: String
    }

    struct Snapshot {
        var unavailableReason: String?
        var hasText: Bool
        var isRecalling: Bool
        var canAttachImage: Bool
        var canOpenQuickActions: Bool
        var canDiscoverRecipes: Bool
        var canRecallPrevious: Bool
        var canRecallNext: Bool
        var canCancelRecall: Bool
    }

    static func entries(snapshot: Snapshot, dispatch: @escaping (Action) -> Void)
        -> [ContextMenuEntry<Action>] {
        func row(_ action: Action, _ title: String, reason: String? = nil) -> ContextMenuEntry<Action> {
            .action(ContextMenuAction(id: action, title: title,
                                      disabledReason: snapshot.unavailableReason ?? reason) { dispatch(action) })
        }
        var entries: [ContextMenuEntry<Action>] = [row(.pastePlainText, "Paste and Match Style")]
        var navigation: [ContextMenuEntry<Action>] = []
        if snapshot.canAttachImage { navigation.append(row(.attachImage, "Attach Image…")) }
        if snapshot.canOpenQuickActions { navigation.append(row(.quickActions, "Quick Actions…")) }
        if snapshot.canDiscoverRecipes { navigation.append(row(.discoverRecipes, "Discover Recipes / Plugins…")) }
        if !navigation.isEmpty { entries.append(.separator); entries += navigation }
        var recall: [ContextMenuEntry<Action>] = []
        if snapshot.canRecallPrevious { recall.append(row(.recallPrevious, "Recall Previous Draft")) }
        let noRecall = snapshot.isRecalling ? nil : "Draft recall is not active."
        if snapshot.canRecallNext { recall.append(row(.recallNext, "Recall Next Draft", reason: noRecall)) }
        if snapshot.canCancelRecall { recall.append(row(.cancelRecall, "Cancel Recall", reason: noRecall)) }
        if !recall.isEmpty { entries.append(.separator); entries += recall }
        entries.append(.separator)
        entries.append(row(.clearDraftText, "Clear Draft Text",
                           reason: snapshot.hasText ? nil : "The draft text is already empty."))
        return entries
    }
}

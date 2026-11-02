import Foundation

/// Pending-image menu presentation only. An enabled snapshot is not a retained
/// target lease: the supplied canonical owner must recheck attachment lifetime
/// and scope at selection before performing either existing inline operation.
/// Do not wire this factory to a captured array index without that owner.
enum ComposerAttachmentContextMenu {
    enum Action: String, CaseIterable, ContextMenuActionID {
        case removeAttachment
        case removeAllAttachments

        var menuIdentifier: String { "composer.attachment.context." + rawValue }
    }

    struct Snapshot {
        var unavailableReason: String?
        var hasSelectedAttachment: Bool
        var hasAttachments: Bool
    }

    static func entries(snapshot: Snapshot, dispatch: @escaping (Action) -> Void)
        -> [ContextMenuEntry<Action>] {
        func row(_ action: Action, _ title: String, reason: String?) -> ContextMenuEntry<Action> {
            .action(ContextMenuAction(id: action, title: title,
                disabledReason: snapshot.unavailableReason ?? reason) { dispatch(action) })
        }
        return [
            row(.removeAttachment, "Remove Attachment",
                reason: snapshot.hasSelectedAttachment ? nil : "This attachment is no longer available."),
            row(.removeAllAttachments, "Remove All Attachments",
                reason: snapshot.hasAttachments ? nil : "There are no pending attachments.")
        ]
    }
}

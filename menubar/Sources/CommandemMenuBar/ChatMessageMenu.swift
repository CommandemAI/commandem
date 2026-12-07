/// Shared presentation for the existing live message row's contextual menu
/// and deferred More actions popup. This type performs no history lookup or
/// preference read; canonical ChatRowActions remain the operation owners.
enum ChatMessageMenu {
    /// Action ids the AppKit hover bar already dispatches. One source so the
    /// message-view bar cannot drift from that document.
    static let notForMeActionID = "attn-notforme"
    static let missedAskActionID = "attn-missed"

    enum Action: String, CaseIterable, ContextMenuActionID {
        case copy
        case reply
        case readAloud
        case inspectContext
        case editRewind
        case copyToComposer
        case resend
        case retry
        /// "Not for me" on the flagged Needs you turn.
        case notForMe
        /// "Should have flagged me" on another assistant turn.
        case shouldHaveFlagged

        var menuIdentifier: String { "chat.message." + rawValue }
    }

    enum EntryPoint {
        case contextMenu
        case moreActions
    }

    struct Snapshot {
        let role: String
        let busy: Bool
        let hasUserIndex: Bool
        let hasContext: Bool
        let canReadAloud: Bool

        /// This assistant turn is the one the Needs you pill sits on.
        let attentionFlagged: Bool
        /// attentionFeedback is wired. Fixtures leave it nil and omit the actions.
        let attentionWired: Bool

        init(role: String, busy: Bool, userIndex: Int?, contextTurn: Int?, actions: ChatRowActions,
             attentionFlagged: Bool = false) {
            self.role = role
            self.busy = busy
            hasUserIndex = userIndex != nil
            hasContext = contextTurn != nil && actions.openContext != nil
            canReadAloud = actions.readAloud != nil
            self.attentionFlagged = attentionFlagged
            attentionWired = actions.attentionFeedback != nil
        }
    }

    /// The attention action for an assistant turn, or nil when this role
    /// never offers one or the closure is unwired. One decision for the
    /// action bar and both menus.
    static func attentionAction(role: String, flagged: Bool, wired: Bool) -> (action: Action, title: String)? {
        guard role == "assistant", wired else { return nil }
        if flagged { return (.notForMe, "Not for me") }
        return (.shouldHaveFlagged, "Should have flagged me")
    }

    /// The hover-bar item for that same decision. Nil hides the control.
    static func attentionBarItem(role: String, flagged: Bool, wired: Bool) -> HoverBarSpec.Item? {
        guard let attention = attentionAction(role: role, flagged: flagged, wired: wired) else { return nil }
        switch attention.action {
        case .notForMe:
            return .init(symbol: "bell.slash", title: attention.title, action: notForMeActionID)
        case .shouldHaveFlagged:
            return .init(symbol: "exclamationmark.bubble", title: attention.title, action: missedAskActionID)
        default:
            return nil
        }
    }

    static func entries(snapshot: Snapshot, entryPoint: EntryPoint,
                        dispatch: @escaping (Action) -> Void) -> [ContextMenuEntry<Action>] {
        let isUser = snapshot.role == "user"
        let isSystem = snapshot.role == "system"
        var rows: [(Action, String)] = [(.copy, "Copy")]
        if !isSystem { rows.append((.reply, "Reply")) }
        // Preserve the existing entry-point discrepancy for unknown roles:
        // context allowed non-user/non-system, More actions assistant only.
        // ActionPolicy has no speech admission; changing this needs evidence.
        let speechRole: Bool
        switch entryPoint {
        case .contextMenu: speechRole = !isUser && !isSystem
        case .moreActions: speechRole = snapshot.role == "assistant"
        }
        if speechRole, snapshot.canReadAloud { rows.append((.readAloud, "Read Aloud")) }
        if isUser {
            if snapshot.hasContext { rows.append((.inspectContext, "What did the model get?")) }
            if snapshot.hasUserIndex, !snapshot.busy {
                rows.append((.editRewind, "Edit & rewind to here"))
            }
            rows.append((.copyToComposer, "Copy to composer"))
            rows.append((.resend, "Resend"))
        } else if !isSystem {
            rows.append((.retry, "Retry"))
        }
        if let attention = attentionAction(role: snapshot.role, flagged: snapshot.attentionFlagged,
                                           wired: snapshot.attentionWired) {
            rows.append((attention.action, attention.title))
        }
        // Regenerate was removed deliberately after a destructive mis-click.
        // Neither entry point nor the toolbar gains a new fork shortcut here.
        return rows.map { action, title in
            .action(ContextMenuAction(id: action, title: title) { dispatch(action) })
        }
    }

    /// This dispatch table only forwards the existing exact callback values.
    /// Menu admission is the snapshot above; action-time busy/session/rewind
    /// behavior stays with the existing owner, just as for the toolbar today.
    static func perform(_ action: Action, message: CommandemChat.ChatMessage,
                        contextTurn: Int?, actions: ChatRowActions) {
        switch action {
        case .copy: actions.copy(OperatorNoteCard.readableCopy(message))
        case .reply: actions.reply(message.text)
        case .readAloud: actions.readAloud?(message.text)
        case .inspectContext:
            if let contextTurn { actions.openContext?(contextTurn) }
        case .editRewind: actions.editRewind(message)
        case .copyToComposer: actions.copyToComposer(message.text)
        case .resend: actions.resend(message.text)
        case .retry: actions.retry()
        case .notForMe: actions.attentionFeedback?(.falseFlag, message)
        case .shouldHaveFlagged: actions.attentionFeedback?(.missedAsk, message)
        }
    }
}

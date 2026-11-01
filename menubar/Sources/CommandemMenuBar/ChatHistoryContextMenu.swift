import Foundation
import SwiftUI

private struct ChatHistoryContextMenuRoutesKey: EnvironmentKey {
    static let defaultValue: ChatHistoryContextMenu.Routes? = nil
}

extension EnvironmentValues {
    /// Supplied by the pane, with the actual proxy-owned Latest callback
    /// merged by the default transcript. No observation or source lookup.
    var chatHistoryContextMenuRoutes: ChatHistoryContextMenu.Routes? {
        get { self[ChatHistoryContextMenuRoutesKey.self] }
        set { self[ChatHistoryContextMenuRoutesKey.self] = newValue }
    }
}

/// Existing navigation only. Target values never enter semantic action IDs.
enum ChatHistoryContextMenu {
    enum Action: String, CaseIterable, ContextMenuActionID {
        case findInConversation
        case goToLatest

        var menuIdentifier: String { "chat.history." + rawValue }
    }

    /// An ephemeral exact UI target, not a persisted identity or source proof.
    struct Scope: Equatable {
        let chat: ObjectIdentifier
        let project: String
        let generation: Int
    }

    struct Snapshot: Equatable {
        let isCurrent: Bool
        let canFind: Bool
        let canGoToLatest: Bool
    }

    /// Existing callback owners only, not an observer, registry or new source
    /// authority. A nil→presentation binding change retires the old native menu.
    struct CallbackIdentity: Equatable {
        let witness: ObjectIdentifier?
        let presentation: ObjectIdentifier?
        let hasFind: Bool
        let hasLatest: Bool
    }

    struct Routes {
        let scope: Scope
        let isCurrent: () -> Bool
        private let witness: ObjectIdentifier?
        private let presentation: ObjectIdentifier?
        private let find: (() -> Void)?
        private let latest: (() -> Void)?

        init(scope: Scope, isCurrent: @escaping () -> Bool,
             find: (() -> Void)?, latest: (() -> Void)? = nil,
             witness: ObjectIdentifier? = nil, presentation: ObjectIdentifier? = nil) {
            self.scope = scope
            self.isCurrent = isCurrent
            self.find = find
            self.latest = latest
            self.witness = witness
            self.presentation = presentation
        }

        var callbackIdentity: CallbackIdentity {
            .init(witness: witness, presentation: presentation, hasFind: find != nil, hasLatest: latest != nil)
        }

        /// Called at actual native menu open. Only the supplied bounded memory
        /// witness is read; no owner(), executable inspection or history read.
        func snapshot() -> Snapshot {
            .init(isCurrent: isCurrent(), canFind: find != nil, canGoToLatest: latest != nil)
        }

        /// The child adds its existing jumpToLatest(proxy) closure. Capturing
        /// it cannot change the pane's original scope/current-owner witness.
        func withLatest(presentation owner: AnyObject? = nil, _ action: @escaping () -> Void) -> Routes {
            .init(scope: scope, isCurrent: isCurrent, find: find, latest: action,
                  witness: witness, presentation: owner.map { ObjectIdentifier($0) })
        }

        /// A native view adds its own mounted-route lifetime check. Both the
        /// old route and old scope remain captured when AppKit retains a menu.
        func checking(_ additionalValidity: @escaping () -> Bool) -> Routes {
            let originalIsCurrent = isCurrent
            return .init(scope: scope, isCurrent: { additionalValidity() && originalIsCurrent() },
                         find: find, latest: latest, witness: witness, presentation: presentation)
        }

        func perform(_ action: Action) {
            guard isCurrent() else { return }
            switch action {
            case .findInConversation: find?()
            case .goToLatest: latest?()
            }
        }
    }

    static func entries(routes: Routes) -> [ContextMenuEntry<Action>] {
        let state = routes.snapshot()
        func reason(_ available: Bool, missing: String) -> String? {
            if !state.isCurrent { return "This conversation is no longer presented." }
            return available ? nil : missing
        }
        return [
            .action(ContextMenuAction(id: .findInConversation, title: "Find in Conversation…",
                disabledReason: reason(state.canFind, missing: "Find is unavailable in this view.")) {
                routes.perform(.findInConversation)
            }),
            .action(ContextMenuAction(id: .goToLatest, title: "Go to Latest",
                disabledReason: reason(state.canGoToLatest, missing: "Use the transcript’s Latest control.")) {
                routes.perform(.goToLatest)
            })
        ]
    }
}

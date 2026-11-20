import SwiftUI

/// The composer's small icon chips, in one container in the top chip row (chatContextHeader), after the
/// model/privacy/workbench controls and before the controls cluster. Probes is the first; a squadron chip is one
/// more line in `body` and touches no other file. Each chip is its own leaf view that reads only its own state,
/// so nothing here re-renders on a streaming flush. Equatable on the chat's identity for the same reason
/// ComposerControlsCluster is: a parent pass with the same chat skips this subtree.
struct ComposerChips: View, Equatable {
    let chat: CommandemChat

    static func == (lhs: ComposerChips, rhs: ComposerChips) -> Bool { lhs.chat === rhs.chat }

    var body: some View {
        HStack(spacing: 6) {
            ChatProbeBadge(chat: chat)
            // A squadron chip slots in here.
        }
    }
}

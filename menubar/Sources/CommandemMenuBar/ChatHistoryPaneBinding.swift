import SwiftUI

/// Semantic binding leaf. It observes source/generation readiness only, never
/// streaming/thinking tokens, native pixels, preference writes or file bodies.
struct ChatHistoryPaneBinding: View {
    let chat: CommandemChat
    let project: String
    let enabled: Bool
    let owner: ChatHistoryOwnerBox
    @Binding var presentation: ChatHistoryPresentation?

    private struct Identity: Hashable {
        let chat: ObjectIdentifier
        let project: String
        let generation: Int
        let sourceGeneration: Int?
        let sourceProject: String?
        let provider: String?
        let account: String?
        let session: String?
        let executable: String?
        let enabled: Bool
    }
    private var identity: Identity {
        let projection = chat.savedHistory
        return Identity(chat: ObjectIdentifier(chat), project: project,
            generation: chat.generation, sourceGeneration: projection?.generation,
            sourceProject: projection?.scope.context.project,
            provider: projection?.scope.context.provider,
            account: projection?.scope.context.account, session: projection?.scope.session,
            executable: chat.historyCommandemPath, enabled: enabled)
    }
    var body: some View {
        Color.clear.frame(width: 0, height: 0)
            .task(id: identity) {
                #if DEBUG
                LiveSnapshot.traceSeededHistoryBinding("bindingTaskEntered", chat: chat, project: project,
                    owner: owner, presentation: presentation)
                #endif
                guard !Task.isCancelled else { return }
                guard enabled else {
                    #if DEBUG
                    LiveSnapshot.unregisterSeededHistoryCapture(owner: owner)
                    #endif
                    presentation?.deactivate(); owner.deactivate(); return
                }
                owner.present(chat: chat, project: project)
                if presentation == nil {
                    let box = owner
                    presentation = ChatHistoryPresentation(navigation: box.navigation,
                        currentOwner: { [weak box] in box?.owner() },
                        validateExecutable: { [weak box] in box?.executableIsCurrent() == true })
                }
                presentation?.configure(chat: chat, project: project)
                #if DEBUG
                LiveSnapshot.traceSeededHistoryBinding("bindingConfigured", chat: chat, project: project,
                    owner: owner, presentation: presentation)
                if let presentation {
                    LiveSnapshot.registerSeededHistoryCapture(chat: chat, project: project,
                        owner: owner, presentation: presentation)
                }
                #endif
            }
            .onDisappear {
                #if DEBUG
                LiveSnapshot.unregisterSeededHistoryCapture(owner: owner)
                #endif
                presentation?.deactivate(); owner.deactivate()
            }
    }
}

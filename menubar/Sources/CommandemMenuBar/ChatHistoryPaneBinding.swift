import SwiftUI
#if DEBUG
import AppKit
#endif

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
            #if DEBUG
            .background {
                if LiveSnapshot.seededHistoryCaptureEnabled {
                    SeededHistoryCaptureAnchor(chat: chat, project: project, owner: owner,
                        presentation: presentation, sourceGeneration: chat.savedHistory?.generation)
                        .frame(width: 0, height: 0)
                }
            }
            #endif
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
                // The capture-only native anchor registers this same actual
                // configured presentation after its NSView is mounted/updated.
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

#if DEBUG
/// Instantiated only for the admitted isolated capture; zero visual footprint.
/// The actual pane host/window, not this zero frame, supplies attachment proof.
@MainActor private struct SeededHistoryCaptureAnchor: NSViewRepresentable {
    let chat: CommandemChat
    let project: String
    let owner: ChatHistoryOwnerBox
    let presentation: ChatHistoryPresentation?
    let sourceGeneration: Int?
    func makeNSView(context: Context) -> SeededHistoryCaptureAnchorView {
        let view = SeededHistoryCaptureAnchorView(frame: .zero)
        view.bind(chat: chat, project: project, owner: owner, presentation: presentation)
        return view
    }
    func updateNSView(_ view: SeededHistoryCaptureAnchorView, context: Context) {
        view.bind(chat: chat, project: project, owner: owner, presentation: presentation)
    }
    static func dismantleNSView(_ view: SeededHistoryCaptureAnchorView, coordinator: ()) { view.retire() }
}
@MainActor private final class SeededHistoryCaptureAnchorView: NSView {
    private weak var chat: CommandemChat?
    private weak var owner: ChatHistoryOwnerBox?
    private weak var presentation: ChatHistoryPresentation?
    private var project = ""
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    func bind(chat: CommandemChat, project: String, owner: ChatHistoryOwnerBox,
              presentation: ChatHistoryPresentation?) {
        if let previous = self.owner, previous !== owner { LiveSnapshot.unregisterSeededHistoryCapture(owner: previous, nativeAnchor: self) }
        self.chat = chat; self.project = project; self.owner = owner; self.presentation = presentation
        register()
    }
    override func viewDidMoveToWindow() { super.viewDidMoveToWindow(); register() }
    override func viewDidMoveToSuperview() { super.viewDidMoveToSuperview(); register() }
    private func register() {
        guard let chat, let owner, let presentation else { return }
        LiveSnapshot.registerSeededHistoryCapture(chat: chat, project: project,
            owner: owner, presentation: presentation, nativeAnchor: self)
    }
    func retire() {
        if let owner { LiveSnapshot.unregisterSeededHistoryCapture(owner: owner, nativeAnchor: self) }
        chat = nil; owner = nil; presentation = nil
    }
}
#endif

import Foundation

/// One semantic pane owner, shared from the default transcript's first mount.
/// owner() is memory-only. Executable metadata is rechecked separately at an
/// admitted read intent/adoption, never on continuous native scroll events.
@MainActor
final class ChatHistoryOwnerBox {
    let navigation = ChatHistoryNavigationGate()
    private weak var chat: CommandemChat?
    private var project = ""
    private var generation = -1
    private var presentationGeneration = 0
    private var presented = false
    private var executable: ChatHistoryExecutableIdentity.Snapshot?
    private var sourceScope: ChatHistoryReplayCohort.Scope?

    @discardableResult
    func present(chat: CommandemChat, project: String) -> Bool {
        let projection = chat.savedHistory
        let identity = projection.flatMap { _ in
            chat.permissionCommandemPath.flatMap(ChatHistoryExecutableIdentity.inspect)
        }
        let scope = identity == nil ? nil : projection?.scope
        let changed = self.chat !== chat || self.project != project
            || generation != chat.generation || sourceScope != scope
            || executable != identity || !presented
        if changed {
            presentationGeneration &+= 1
            navigation.activateLatest()
        }
        self.chat = chat; self.project = project; generation = chat.generation
        sourceScope = scope; executable = identity; presented = true
        return owner() != nil
    }

    func isPresented(chat: CommandemChat, project: String) -> Bool {
        presented && self.chat === chat && self.project == project
            && generation == chat.generation
    }

    /// UI project identity is deliberately distinct from the proxy's actual
    /// project/workbench scope, which savedHistoryScope derives from its launch.
    func owner() -> ChatHistoryPresentation.Owner? {
        guard presented, let chat, generation == chat.generation,
              let executable, chat.permissionCommandemPath == executable.path,
              let projection = chat.savedHistory, projection.scope == sourceScope,
              chat.savedHistoryScope(presentationGeneration: presentationGeneration,
                                     commandemIdentity: executable.identity) != nil else { return nil }
        return .init(chat: chat, project: project, presentationGeneration: presentationGeneration,
                     executable: executable.path, commandemIdentity: executable.identity,
                     placement: .sequentialSourceBlocks)
    }

    /// Metadata identity only, not a content hash or hostile same-inode seal.
    /// Called outside body at bounded read admission/adoption, not per pixel.
    func executableIsCurrent() -> Bool {
        guard owner() != nil, let executable else { return false }
        return ChatHistoryExecutableIdentity.inspect(executable.path) == executable
    }

    func deactivate() {
        presented = false; navigation.deactivate()
        chat = nil; executable = nil; sourceScope = nil
    }
}

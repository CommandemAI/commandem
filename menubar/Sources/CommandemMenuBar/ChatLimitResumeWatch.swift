import Foundation

enum ChatLimitResumeWatch {
    /// Called by the existing announce worker. Snapshot only on the main actor;
    /// each chat cheaply returns unless its controller has a pending operation.
    static func tick(now: Date = Date()) async {
        let chats = await MainActor.run { ChatRegistry.shared.allChats().map(\.chat) }
        for chat in chats { await chat.tickLimitResume(now: now) }
    }
}

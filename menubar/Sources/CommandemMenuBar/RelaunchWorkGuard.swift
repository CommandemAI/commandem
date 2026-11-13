import CryptoKit
import Foundation

/// Runtime facts supplied by the relaunch boundary, never inferred from labels.
struct RelaunchGuardChat: Sendable, Equatable {
    let id: String
    let label: String
    let agent: String
    let busy: Bool
    let live: Bool
    let pid: Int32?
    let willDetach: Bool
    var workUncertain = false
}

enum RelaunchWorkGuard {
    static func risks(chats: [RelaunchGuardChat], descendants: [Int32: Int]) -> [RelaunchGuardChat] {
        chats.filter { chat in
            guard !chat.willDetach else { return false }
            if chat.busy { return true }
            guard let childCount = count(chat: chat, descendants: descendants) else { return false }
            return childCount > 0
        }
    }

    /// Unknown idle liveness requires an explicit decision, never an invented
    /// zero count or a claim that work was observed. Busy rows are known risks.
    static func uncertain(chats: [RelaunchGuardChat], descendants: [Int32: Int]) -> [RelaunchGuardChat] {
        chats.filter { chat in
            !chat.willDetach && chat.live && !chat.busy
                && count(chat: chat, descendants: descendants) == nil
        }
    }

    private static func count(chat: RelaunchGuardChat, descendants: [Int32: Int]) -> Int? {
        guard let pid = chat.pid, pid > 1, let count = descendants[pid], count >= 0 else { return nil }
        return count
    }

    /// Diagnostic identity is hashed; captions, paths, names and task text never
    /// enter this line. Unknown counts remain unknown rather than becoming zero.
    static func logLine(chat: RelaunchGuardChat, descendants: [Int32: Int]) -> String {
        let id = SHA256.hash(data: Data(chat.id.utf8)).prefix(6).map { String(format: "%02x", $0) }.joined()
        let providers: Set<String> = ["claude", "codex", "gemini", "antigravity", "cursor", "local"]
        let provider = providers.contains(chat.agent) ? chat.agent : "unknown"
        let childCount = count(chat: chat, descendants: descendants).map(String.init) ?? "unknown"
        return "relaunch-work id=\(id) provider=\(provider) kind=\(chat.willDetach ? "detach" : "stop") busy=\(chat.busy ? 1 : 0) live=\(chat.live ? 1 : 0) descendants=\(childCount)"
    }
}

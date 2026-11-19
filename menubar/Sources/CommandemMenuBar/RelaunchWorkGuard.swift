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
    /// A send is waiting to go out (queued, held or pending resend). `busy` already includes it.
    var queued = false
    /// A turn is running right now (as opposed to only a queued send).
    var turnRunning = false
    /// The chat is waiting for the owner to approve a tool or plan.
    var awaitingApproval = false
    /// A busy-to-idle edge was observed at least once, so "idle" is the lane's own statement.
    var turnEverObserved = false
    /// Attached to a separate host: this process cannot certify that host's child tree.
    var attached = false
    /// Set by the admission once it has grouped the chat; the alert only formats it.
    var disposition: RelaunchDisposition? = nil
}

/// Why a chat counts as busy.
enum RelaunchBusyReason: String, Sendable, Equatable {
    case running = "turn running"
    case queued = "message queued"
    case approval = "waiting for approval"
    case background = "background process running"
}

/// Why a chat could not be checked.
enum RelaunchUnknownReason: String, Sendable, Equatable {
    case separateHost = "runs on a separate host"
}

enum RelaunchDisposition: Sendable, Equatable {
    case busy(RelaunchBusyReason)
    case idle
    /// Idle by the lane's own word, but no child census exists for it (no recorded baseline).
    /// Never asks the owner; summarized as a footnote when the dialog is shown anyway.
    case idleUnchecked
    case unknown(RelaunchUnknownReason)
}

struct RelaunchGroups: Equatable {
    struct Row: Equatable {
        let chat: RelaunchGuardChat
        let disposition: RelaunchDisposition
    }
    var busy: [Row] = []
    var idle: [Row] = []
    var unknown: [Row] = []
    /// The owner is asked only for busy or unknown chats; idle ones restart where they left off.
    var needsDecision: Bool { !busy.isEmpty || !unknown.isEmpty }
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

    /// Evidence per chat, first match wins (see docs: relaunch dialog grouping).
    static func grouped(chats: [RelaunchGuardChat], descendants: [Int32: Int]) -> RelaunchGroups {
        var groups = RelaunchGroups()
        for chat in chats {
            guard let disposition = disposition(of: chat, descendants: descendants) else { continue }
            let row = RelaunchGroups.Row(chat: chat, disposition: disposition)
            switch disposition {
            case .busy: groups.busy.append(row)
            case .idle, .idleUnchecked: groups.idle.append(row)
            case .unknown: groups.unknown.append(row)
            }
        }
        return groups
    }

    /// nil = not listed at all (detaches, or is neither live nor busy).
    static func disposition(of chat: RelaunchGuardChat, descendants: [Int32: Int]) -> RelaunchDisposition? {
        guard !chat.willDetach else { return nil }
        guard chat.live || chat.busy || chat.awaitingApproval else { return nil }
        if chat.awaitingApproval { return .busy(.approval) }
        if chat.busy { return .busy(chat.queued && !chat.turnRunning ? .queued : .running) }
        if let children = count(chat: chat, descendants: descendants) {
            return children > 0 ? .busy(.background) : .idle
        }
        // No child census. The lane's own idle statement outranks a missing count; a chat that never
        // started a turn has nothing to lose. Only an attached host that cannot be checked stays unknown.
        // Every live chat records a baseline at first live, so a missing one means a chat that was live
        // before that existed (or whose capture failed): out of the prompt, but counted in a footnote.
        if chat.turnEverObserved { return .idleUnchecked }
        return chat.attached ? .unknown(.separateHost) : .idleUnchecked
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

/// The words of the relaunch dialog, built from grouped chats. Pure; the alert only places them.
struct RelaunchConfirmationContent: Equatable {
    var title: String
    var body: String
    var document: String
    var relaunchButton: String
    var listLabel: String
    var lineCount: Int

    static let rowCap = 50

    static func make(chats: [RelaunchGuardChat]) -> RelaunchConfirmationContent {
        var busy: [(RelaunchGuardChat, RelaunchBusyReason)] = []
        var unknown: [(RelaunchGuardChat, RelaunchUnknownReason)] = []
        var idle = 0, unchecked = 0
        for chat in chats {
            switch chat.disposition ?? .busy(.running) {
            case .busy(let reason): busy.append((chat, reason))
            case .unknown(let reason): unknown.append((chat, reason))
            case .idle: idle += 1
            case .idleUnchecked: idle += 1; unchecked += 1
            }
        }
        func rows<T>(_ list: [(RelaunchGuardChat, T)], _ reason: (T) -> String) -> [String] {
            var lines = list.prefix(rowCap).map {
                "\u{2022} " + $0.0.label.replacingOccurrences(of: " \u{00B7} ", with: ", ") + ": " + reason($0.1)
            }
            if list.count > rowCap { lines.append("and \(list.count - rowCap) more") }
            return lines
        }
        var lines: [String] = []
        if !busy.isEmpty {
            lines.append("Busy (\(busy.count))")
            lines += rows(busy) { $0.rawValue }
        }
        if idle > 0 {
            if !lines.isEmpty { lines.append("") }
            lines.append(idle == 1 ? "1 idle chat will reopen when the app restarts."
                                   : "\(idle) idle chats will reopen when the app restarts.")
            if unchecked > 0 {
                lines.append(unchecked == 1 ? "1 idle chat was not checked for background work."
                                            : "\(unchecked) idle chats were not checked for background work.")
            }
        }
        if !unknown.isEmpty {
            if !lines.isEmpty { lines.append("") }
            lines.append("Could not check (\(unknown.count))")
            lines += rows(unknown) { $0.rawValue }
        }
        let title: String
        if busy.isEmpty { title = "Some chats could not be checked" }
        else { title = busy.count == 1 ? "A busy chat will stop" : "Busy chats will stop" }
        var body = "Stopping interrupts running work. Idle chats restart where they left off."
        if !unknown.isEmpty { body += "\nCommandem could not tell whether these are busy." }
        func part(_ n: Int, _ word: String) -> String { (n == 1 ? "1 \(word) chat" : "\(n) \(word) chats") }
        let button: String
        if unknown.isEmpty { button = "Relaunch, stopping " + part(busy.count, "busy") }
        else if busy.isEmpty { button = "Relaunch, stopping " + part(unknown.count, "unchecked") }
        else { button = "Relaunch, stopping " + part(busy.count, "busy") + " and " + part(unknown.count, "unchecked") }
        return RelaunchConfirmationContent(
            title: title, body: body, document: lines.joined(separator: "\n"), relaunchButton: button,
            listLabel: busy.isEmpty ? "Chats that could not be checked" : "Busy chats that will stop",
            lineCount: max(1, lines.count))
    }
}

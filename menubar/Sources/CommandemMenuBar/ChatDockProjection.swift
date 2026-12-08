import Foundation

/// The kinds of alert the chat dock above the composer can carry. Taxonomy from
/// the 2026-11-30 chat error design; classes for approvals, blocked sends,
/// sign-in and recovery join in later slices.
enum ChatDockClass: String, Equatable {
    case approval, signIn, blockedSend, limit, connection, turnFailed, recovery
}

/// Where an item came from. Each source yields at most one item.
enum ChatDockSource: String, Equatable {
    case planReady, signIn, actionFailure, limitResume, quotaHold, modelLimit, capacity, reconnect, launchFailure, lastError
    case flaggedRefusal, restoredUnsent, interrupted, peerNote, terminalHandoff
}

struct ChatDockAction: Equatable {
    enum Kind: Equatable { case approve, signIn, dismiss, review, cancelResume, openUsage, switchAccount(String), resolveModelLimit, retry, retryNow, resumeFromTerminal }
    var kind: Kind
    var title: String
}

struct ChatDockItem: Equatable, Identifiable {
    var source: ChatDockSource
    var cls: ChatDockClass
    var title: String
    var message: String
    var action: ChatDockAction?
    var id: String { source.rawValue }
}

/// Value snapshot of every alert the dock can show.
struct ChatDockInput: Equatable {
    struct ModelLimit: Equatable { var title: String; var actionTitle: String; var detail: String }
    var limitResume: ChatLimitDockStatus?
    var quotaHold: ChatLimitDockStatus?
    /// Account the owner can switch to when a usage hold is active.
    var switchAccount: String?
    var modelLimit: ModelLimit?
    var reconnectReason: String?
    var lastError: String?
    /// The proxy's classification of `lastError`, when it sent one.
    var errorClass: ChatErrorClassVocab?
    var planReady = false
    /// A side effect the owner asked for failed (rewind, branch).
    var actionFailure: String?
    /// Headline when the provider declined the turn.
    var flaggedRefusal: String?
    var restoredUnsentCount = 0
    var interrupted = false
    var peerNote = false
    /// The session this tab paused for Terminal; non-nil shows "Continuing in Terminal".
    var terminalHandoffSession: String?
    var agent: String = "claude"
}

enum ChatDockProjection {
    /// Every live alert, in the design's urgency order: limits, connection,
    /// then the failed turn. No item hides another; the dock decides how many
    /// to show. A model limit owns the error text it came with, so one error
    /// yields one item.
    static func items(_ input: ChatDockInput) -> [ChatDockItem] {
        var out: [ChatDockItem] = []
        if let session = input.terminalHandoffSession {
            out.append(.init(source: .terminalHandoff, cls: .recovery, title: ChatTerminalHandoff.title,
                             message: ChatTerminalHandoff.message(session: session),
                             action: .init(kind: .resumeFromTerminal, title: "Resume")))
        }
        if input.planReady {
            out.append(.init(source: .planReady, cls: .approval, title: "Plan ready",
                             message: "Approve it to switch to editing and send the plan.",
                             action: .init(kind: .approve, title: "Approve & proceed")))
        }
        if let failure = input.actionFailure {
            out.append(.init(source: .actionFailure, cls: .blockedSend, title: "That didn't work",
                             message: failure, action: .init(kind: .dismiss, title: "Dismiss")))
        }
        if let s = input.limitResume {
            out.append(.init(source: .limitResume, cls: .limit, title: s.title, message: s.line,
                             action: .init(kind: .cancelResume, title: "Cancel resume")))
        }
        if let s = input.quotaHold {
            let action: ChatDockAction = input.switchAccount.map {
                .init(kind: .switchAccount($0), title: "Switch account")
            } ?? .init(kind: .openUsage, title: "Open Usage")
            out.append(.init(source: .quotaHold, cls: .limit, title: s.title, message: s.line, action: action))
        }
        if let limit = input.modelLimit {
            out.append(.init(source: .modelLimit, cls: .limit, title: limit.title, message: limit.detail,
                             action: .init(kind: .resolveModelLimit, title: limit.actionTitle)))
        }
        if let reason = input.reconnectReason {
            out.append(.init(source: .reconnect, cls: .connection, title: "Connection lost. Reconnecting",
                             message: reason, action: .init(kind: .retryNow, title: "Retry now")))
        }
        if input.modelLimit == nil, let error = input.lastError, !error.isEmpty {
            let retry = ChatDockAction(kind: .retry, title: "Retry")
            if ChatCapacityError.isModelCapacity(error) {
                out.append(.init(source: .capacity, cls: .limit, title: "Model temporarily at capacity",
                                 message: error, action: retry))
            } else if input.errorClass == .signIn {
                out.append(.init(source: .signIn, cls: .signIn,
                                 title: "Sign in to \(ChatAgentPrefs.label(input.agent))",
                                 message: error, action: .init(kind: .signIn, title: "Sign in")))
            } else if let failure = launchFailure(error, agent: input.agent) {
                out.append(.init(source: .launchFailure, cls: .connection, title: failure.title,
                                 message: failure.cause,
                                 action: .init(kind: .retry, title: "Reconnect")))
            } else {
                // The proxy's class decides; with none (an older proxy) the
                // generic failure above is the fallback.
                switch input.errorClass {
                case .connection:
                    out.append(.init(source: .lastError, cls: .connection, title: "Connection problem",
                                     message: error, action: .init(kind: .retry, title: "Reconnect")))
                case .limit:
                    out.append(.init(source: .lastError, cls: .limit, title: "Limit reached",
                                     message: error, action: retry))
                case .blockedSend:
                    out.append(.init(source: .lastError, cls: .blockedSend, title: "Message not sent",
                                     message: error, action: retry))
                default:
                    out.append(.init(source: .lastError, cls: .turnFailed, title: "Chat error",
                                     message: error, action: retry))
                }
            }
        }
        if let headline = input.flaggedRefusal {
            out.append(.init(source: .flaggedRefusal, cls: .turnFailed, title: headline,
                             message: "Choose how to retry this turn.",
                             action: .init(kind: .review, title: "Review")))
        }
        if input.restoredUnsentCount > 0 {
            let n = input.restoredUnsentCount
            out.append(.init(source: .restoredUnsent, cls: .recovery,
                             title: n == 1 ? "1 unsent message from before you quit" : "\(n) unsent messages from before you quit",
                             message: "Send them or discard them.",
                             action: .init(kind: .review, title: "Review")))
        }
        if input.interrupted {
            out.append(.init(source: .interrupted, cls: .recovery, title: "A previous chat may have been interrupted",
                             message: "Continue where it stopped, or dismiss.",
                             action: .init(kind: .review, title: "Continue")))
        }
        if input.peerNote {
            out.append(.init(source: .peerNote, cls: .recovery, title: "A note from another lane is staged",
                             message: "Send it to this chat or discard it.",
                             action: .init(kind: .review, title: "Review")))
        }
        return out
    }

    /// Plain-language headline and cause for an agent that failed to start or
    /// dropped its connection; nil for any other error.
    static func launchFailure(_ error: String, agent: String) -> (title: String, cause: String)? {
        let detail = error.lowercased()
        let provider = agent == "acp:copilot" ? "Copilot" :
            (ACPPresetAgents.lookup(agent)?.shortName ?? ChatAgentPrefs.label(agent))
        let startTitle = "\(provider) couldn't start"
        if detail.contains("env: node:") && detail.contains("no such file or directory") {
            return (startTitle, "Node.js wasn't found on Commandem's search path.")
        }
        if detail.contains("was not found on commandem's search path")
            || detail.contains("not found in $path") || detail.contains("not found on path")
            || detail.contains("executable file not found") || detail.contains("executable not found") {
            return (startTitle, "The agent executable wasn't found on Commandem's search path.")
        }
        if detail.contains("disconnected during initialize") || detail.contains("failed to launch")
            || detail.contains("failed to start") || detail.contains("could not start")
            || detail.contains("failed to initialize") || detail.contains("couldn't launch")
            || detail.hasPrefix("chat spawn failed:") || detail.hasPrefix("chat: start ") {
            return (startTitle, "The agent stopped before it finished starting.")
        }
        if detail.contains("disconnected") || detail.contains("process exited without a turn result")
            || detail.trimmingCharacters(in: .whitespacesAndNewlines) == "eof" {
            return ("\(provider) disconnected", "The agent closed the connection before the reply finished.")
        }
        return nil
    }
}

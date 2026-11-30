import Foundation

/// The kinds of alert the chat dock above the composer can carry. Taxonomy from
/// the 2026-11-30 chat error design; classes for approvals, blocked sends,
/// sign-in and recovery join in later slices.
enum ChatDockClass: String, Equatable {
    case limit, connection, turnFailed
}

/// Where an item came from. Each source yields at most one item.
enum ChatDockSource: String, Equatable {
    case limitResume, quotaHold, modelLimit, capacity, reconnect, launchFailure, lastError
}

struct ChatDockAction: Equatable {
    enum Kind: Equatable { case cancelResume, openUsage, switchAccount(String), resolveModelLimit, retry, retryNow }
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
    var agent: String = "claude"
}

enum ChatDockProjection {
    /// Every live alert, in the design's urgency order: limits, connection,
    /// then the failed turn. No item hides another; the dock decides how many
    /// to show. A model limit owns the error text it came with, so one error
    /// yields one item.
    static func items(_ input: ChatDockInput) -> [ChatDockItem] {
        var out: [ChatDockItem] = []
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
            } else if let failure = launchFailure(error, agent: input.agent) {
                out.append(.init(source: .launchFailure, cls: .connection, title: failure.title,
                                 message: failure.cause,
                                 action: .init(kind: .retry, title: "Reconnect")))
            } else {
                out.append(.init(source: .lastError, cls: .turnFailed, title: "Chat error",
                                 message: error, action: retry))
            }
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
